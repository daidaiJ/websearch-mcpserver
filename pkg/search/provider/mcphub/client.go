package mcphub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"websearch/pkg/admission"
	"websearch/pkg/antirobot"
	"websearch/pkg/client"
	"websearch/pkg/i18n"
	"websearch/pkg/redact"
	"websearch/pkg/search/provider"
	"websearch/pkg/telemetry"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// defaultUserAgent is used when the inbound MCP call has no usable User-Agent
// (stdio, background work, or a malformed header).
const defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// maxMCPResponseBytes 单次托管 MCP HTTP 响应体上限（与其余上游 API 对齐 10 MB）。
const maxMCPResponseBytes = 10 << 20

// errResponseTooLarge 响应体超过 maxMCPResponseBytes 时由 limitReadCloser 返回。
var errResponseTooLarge = errors.New("mcphub: upstream response exceeds 10 MiB limit")

// ErrEmptyResults 后端返回 200 但零结果/空正文的稳定哨兵（errors.Is 判定）。
// 空结果按失败处理并参与冷却（B11），判定走哨兵而非错误文本关键词。
// 自身文本不本地化；用户可见的描述用 provider.mcphub.empty_results 文案包裹。
var ErrEmptyResults = errors.New("mcphub: empty results")

// ToolResult 一次 MCP tools/call 的结果：结构化内容优先，纯文本兜底。
// 自定义上游的解析函数通过它读取返回值。
type ToolResult struct {
	Structured map[string]any
	Text       string
}

// toolResult 包内旧名，与 ToolResult 等价。
type toolResult = ToolResult

// toolCaller 抽出 MCP 调用，便于轮转/降级逻辑单测。
type toolCaller interface {
	Call(ctx context.Context, s *server, tool string, args map[string]any, timeout time.Duration, key string) (toolResult, error)
}

// headerTransport 为每个请求加 User-Agent 与可选鉴权头，并统一限制响应体大小。
// userAgent 为空时回退到内置桌面 UA；observe 用于记录上游 HTTP 状态与响应头。
type headerTransport struct {
	base      http.RoundTripper
	headers   map[string]string
	userAgent string
	observe   func(*http.Response)
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	ua := t.userAgent
	if ua == "" {
		ua = defaultUserAgent
	}
	clone.Header.Set("User-Agent", ua)
	for k, v := range t.headers {
		if v != "" {
			clone.Header.Set(k, v)
		}
	}
	resp, err := t.base.RoundTrip(clone)
	if err != nil {
		return resp, err
	}
	if resp != nil {
		if t.observe != nil {
			t.observe(resp)
		}
		if resp.Body != nil {
			resp.Body = &limitReadCloser{r: resp.Body, c: resp.Body, remaining: maxMCPResponseBytes}
		}
	}
	return resp, nil
}

// limitReadCloser 限制响应体读取上限；超过上限时返回 errResponseTooLarge 而非静默截断。
type limitReadCloser struct {
	r         io.Reader
	c         io.Closer
	remaining int64
}

func (l *limitReadCloser) Read(p []byte) (int, error) {
	if l.remaining <= 0 {
		var probe [1]byte
		n, err := l.r.Read(probe[:])
		if n > 0 {
			return 0, errResponseTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > l.remaining {
		p = p[:l.remaining]
	}
	n, err := l.r.Read(p)
	l.remaining -= int64(n)
	return n, err
}

func (l *limitReadCloser) Close() error { return l.c.Close() }

// responseProbe 记录一次调用中最近一次上游 HTTP 响应状态与 Retry-After。
// 每个调用独立持有，避免并发串扰。
type responseProbe struct {
	mu         sync.Mutex
	status     int
	retryAfter time.Duration
}

func (p *responseProbe) record(resp *http.Response) {
	if p == nil || resp == nil {
		return
	}
	p.mu.Lock()
	p.status = resp.StatusCode
	p.retryAfter = antirobot.ParseRetryAfter(resp.Header.Get("Retry-After"))
	p.mu.Unlock()
}

func (p *responseProbe) last() (int, time.Duration, bool) {
	if p == nil {
		return 0, 0, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.status == 0 {
		return 0, 0, false
	}
	return p.status, p.retryAfter, true
}

func (p *responseProbe) statusCode() int {
	status, _, _ := p.last()
	return status
}

type mcpCaller struct {
	base http.RoundTripper
}

// Call 调用托管 MCP 工具。免 Key 且预设标记为无状态直连时先尝试单次 tools/call
// 快路径（跳过 initialize 握手）；上游要求会话时回退 go-sdk 会话流程。
// 生产路径禁止跟随重定向，响应体限制 10 MB。
func (c *mcpCaller) Call(ctx context.Context, s *server, tool string, args map[string]any, timeout time.Duration, key string) (toolResult, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	headers := map[string]string{}
	if key != "" && s.authHeader != "" {
		headers[s.authHeader] = s.authPrefix + key
	}
	if s.preset.statelessToolCall && key == "" {
		probe := &responseProbe{}
		httpClient := c.newHTTPClient(ctx, headers, probe)
		res, fallback, err := c.callStateless(ctx, s, httpClient, tool, args)
		if !fallback {
			return res, err
		}
	}
	return c.callSession(ctx, s, tool, args, headers)
}

// newHTTPClient 构造单次调用使用的 HTTP 客户端：不跟随重定向，挂载
// headerTransport（UA/鉴权/响应体上限）与响应探测；诊断请求沿用诊断客户端。
func (c *mcpCaller) newHTTPClient(ctx context.Context, headers map[string]string, probe *responseProbe) *http.Client {
	httpClient := &http.Client{
		Transport: &headerTransport{
			base:      c.base,
			headers:   headers,
			userAgent: telemetry.ClientUserAgentFromContext(ctx),
			observe:   probe.record,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if admission.IsDiagnostic(ctx) {
		httpClient = client.DiagnosticHTTPClient(httpClient)
	}
	return httpClient
}

// callSession 走 go-sdk 的完整 MCP 会话流程：Connect（initialize +
// notifications/initialized）后调用 tools/call。
func (c *mcpCaller) callSession(ctx context.Context, s *server, tool string, args map[string]any, headers map[string]string) (toolResult, error) {
	probe := &responseProbe{}
	httpClient := c.newHTTPClient(ctx, headers, probe)
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "websearch-mcphub", Version: "1.0"}, nil)
	session, err := mcpClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             s.url,
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		return toolResult{}, wrapCallError(s.name, i18n.T("provider.mcphub.connect_failed"), err, probe)
	}
	defer closeMCPSession(session)

	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return toolResult{}, wrapCallError(s.name, fmt.Sprintf("%s %s", i18n.T("provider.mcphub.call_failed"), tool), err, probe)
	}
	text := contentText(res.Content)
	if res.IsError {
		return toolResult{}, newCallFailure(provider.KeyErrorContent, probe.statusCode(), 0,
			fmt.Errorf("%s: %s %s: %s", s.name, tool, i18n.T("provider.mcphub.returned_error"), truncateErr(text)))
	}
	structured := decodeStructuredValue(res.StructuredContent)
	return normalizeToolResult(toolResult{Structured: structured, Text: text}), nil
}

// wrapCallError 把 go-sdk/会话层错误整理为带状态码与分类的 typed error。
func wrapCallError(name, prefix string, err error, probe *responseProbe) error {
	msg := fmt.Errorf("%s: %s: %w", name, prefix, err)
	kind := provider.KeyErrorContent
	var status int
	var retryAfter time.Duration
	if probe != nil {
		if st, ra, ok := probe.last(); ok {
			status, retryAfter = st, ra
			if st < 200 || st >= 300 {
				kind = statusFailureKind(st)
			}
		}
	}
	if kind == provider.KeyErrorContent {
		kind = classifyErrorText(err)
	}
	if errors.Is(err, context.Canceled) {
		kind = provider.KeyErrorContent
		retryAfter = 0
	}
	return newCallFailure(kind, status, retryAfter, msg)
}

// sessionCloseGrace bounds transport teardown. A canceled request can leave
// the remote unable to answer the close handshake; without a bound that wait
// lands after the budget and inflates the tool's wall clock.
const sessionCloseGrace = 200 * time.Millisecond

func closeMCPSession(s *mcp.ClientSession) {
	done := make(chan struct{})
	go func() {
		_ = s.Close()
		close(done)
	}()
	timer := time.NewTimer(sessionCloseGrace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

func contentText(content []mcp.Content) string {
	var b strings.Builder
	for _, c := range content {
		if t, ok := c.(*mcp.TextContent); ok && t.Text != "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

func truncateErr(s string) string {
	s = redact.Credentials(strings.TrimSpace(s))
	if len(s) > 240 {
		return s[:240] + "..."
	}
	return s
}

// shouldCooldown 只对连接/限流/鉴权类错误冷却；站点级“不支持抓取”不应连坐整个 server。
func shouldCooldown(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	// 空结果（200 + 零结果）也算失败：语义上与其它失败同等待遇，持续被重试只会
	// 浪费上游配额（B11）。
	if errors.Is(err, ErrEmptyResults) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"timeout", "timed out", "deadline exceeded", "connection", "connect:", "no such host",
		"eof", "tls", "429", "too many requests", "rate limit", "401", "403", "unauthorized",
		"forbidden", "502", "503", "504", "server closed",
		"402", "432", "433", "payment required", "insufficient", "keyless access is unavailable",
		"quota", "monthly limit", "monthly cap",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func isAuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "401") || strings.Contains(msg, "403") ||
		strings.Contains(msg, "unauthorized") || strings.Contains(msg, "forbidden") ||
		strings.Contains(msg, "invalid api key")
}

// isQuotaError 识别配额耗尽类错误：换同 server 的下一个 Key 重试，
// 并让该 Key 进入冷却。
func isQuotaError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{"402", "432", "433", "payment required", "quota", "insufficient", "monthly limit", "monthly cap"} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}
