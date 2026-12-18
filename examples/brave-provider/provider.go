// Package brave 示例：把 Brave Search API 实现为 core.SearchInf provider。
//
// 该包展示最小 provider 扩展形态：实现 SearchInf 及可选的请求级 context /
// 时间范围接口，用 provider.KeyPool 轮换 API Key，并通过
// mcpserver.WithCustomSearchProvider 注入 MCP 服务（见 README）。
package brave

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"websearch/pkg/i18n"
	"websearch/pkg/search/core"
	"websearch/pkg/search/provider"
)

const (
	// DefaultEndpoint 是 Brave Web Search API 端点。
	DefaultEndpoint = "https://api.search.brave.com/res/v1/web/search"
	// maxCount 是 Brave web search 的 count 上限（1..20）。
	maxCount = 20
	// maxBodyBytes 限制单次响应体读取，避免异常大包拖垮进程。
	maxBodyBytes = 8 << 20
)

var (
	_ core.SearchInf         = (*Provider)(nil)
	_ core.ContextSearcher   = (*Provider)(nil)
	_ core.SearchTimeRanger  = (*Provider)(nil)
	_ core.ContextTimeRanger = (*Provider)(nil)
)

// Options 构造 Brave provider；APIKeys 必填（一个或多个用于轮换）。
type Options struct {
	APIKeys    []string
	Endpoint   string
	Count      int
	Timeout    time.Duration
	HTTPClient *http.Client // 可注入代理/测试客户端；nil 时使用带 Timeout 的默认客户端
}

// Provider 实现 core.SearchInf 系列接口。
type Provider struct {
	keys       *provider.KeyPool
	endpoint   string
	count      int
	httpClient *http.Client
}

// New 创建 Brave 搜索 provider。
func New(opts Options) (*Provider, error) {
	pool, err := provider.NewKeyPool(opts.APIKeys)
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	count := opts.Count
	if count <= 0 {
		count = 10
	}
	if count > maxCount {
		count = maxCount
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &Provider{keys: pool, endpoint: endpoint, count: count, httpClient: client}, nil
}

func (p *Provider) Name() string { return "brave" }

func (p *Provider) Search(query string) (string, error) {
	results, err := p.SearchRaw(query)
	if err != nil {
		return "", err
	}
	return p.MergeContent(query, results)
}

func (p *Provider) SearchRaw(query string) ([]core.SearchResult, error) {
	return p.search(context.Background(), query, 0)
}

func (p *Provider) SearchRawContext(ctx context.Context, query string) ([]core.SearchResult, error) {
	return p.search(ctx, query, 0)
}

func (p *Provider) SearchRawWithTimeRange(query string, lookbackDays int) ([]core.SearchResult, error) {
	return p.search(context.Background(), query, lookbackDays)
}

func (p *Provider) SearchRawWithTimeRangeContext(ctx context.Context, query string, lookbackDays int) ([]core.SearchResult, error) {
	return p.search(ctx, query, lookbackDays)
}

func (p *Provider) MergeContent(query string, results []core.SearchResult) (string, error) {
	if len(results) == 0 {
		return "", errors.New(i18n.T("provider.merge.no_results"))
	}
	var b strings.Builder
	b.Grow(1024 * len(results))
	b.WriteString(core.MDSearchHeader(query, len(results)))
	for i, r := range results {
		if core.ShowMetaEnabled() {
			b.WriteString(core.FormatMDScore(i+1, r.Title, r.Url, r.Engine, core.FormatScore(r.Score), core.FormatDateSource(r.PublishDate, r.DateSource), r.Content))
		} else {
			b.WriteString(core.FormatMD(i+1, r.Title, r.Url, r.Content))
		}
	}
	return b.String(), nil
}

func (p *Provider) search(ctx context.Context, query string, lookbackDays int) ([]core.SearchResult, error) {
	freshness := freshnessRange(lookbackDays, time.Now().UTC())
	var lastErr error
	for range p.keys.Len() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key, ok := p.keys.NextUsable()
		if !ok {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, provider.NoKeyError(p.Name())
		}
		results, err := p.doSearch(ctx, key, query, freshness)
		if err == nil {
			return results, nil
		}
		lastErr = err
		var ke *provider.KeyError
		if !errors.As(err, &ke) {
			return nil, err
		}
		switch ke.Kind {
		case provider.KeyErrorAuth, provider.KeyErrorQuota:
			p.keys.MarkInvalid(ke.Key)
		case provider.KeyErrorRateLimit:
			p.keys.MarkInvalidFor(ke.Key, provider.KeyRateLimitCooldown)
		default:
			// 传输层/业务错误与 Key 无关，直接返回给编排层处理。
			return nil, err
		}
	}
	if lastErr == nil {
		lastErr = provider.NoKeyError(p.Name())
	}
	return nil, lastErr
}

func (p *Provider) doSearch(ctx context.Context, key, query, freshness string) ([]core.SearchResult, error) {
	reqURL, err := url.Parse(p.endpoint)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("provider.brave.call_failed"), err)
	}
	q := reqURL.Query()
	q.Set("q", query)
	q.Set("count", fmt.Sprintf("%d", p.count))
	if freshness != "" {
		q.Set("freshness", freshness)
	}
	reqURL.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("provider.brave.call_failed"), err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", key)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, provider.NewKeyError(provider.KeyErrorTransport, key, fmt.Errorf("%s: %w", i18n.T("provider.brave.call_failed"), err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		kind := provider.KeyErrorContent
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			kind = provider.KeyErrorAuth
		case http.StatusPaymentRequired:
			kind = provider.KeyErrorQuota
		case http.StatusTooManyRequests:
			kind = provider.KeyErrorRateLimit
		default:
			if resp.StatusCode >= 500 {
				kind = provider.KeyErrorTransport
			}
		}
		return nil, provider.NewKeyError(kind, key, errors.New(i18n.T("provider.brave.bad_status", "Status", resp.StatusCode)))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, provider.NewKeyError(provider.KeyErrorTransport, key, fmt.Errorf("%s: %w", i18n.T("provider.brave.call_failed"), err))
	}
	var parsed braveResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("provider.brave.unparsable"), err)
	}
	return p.toResults(parsed)
}

type braveResponse struct {
	Web struct {
		Results []braveResult `json:"results"`
	} `json:"web"`
}

type braveResult struct {
	Title         string   `json:"title"`
	URL           string   `json:"url"`
	Description   string   `json:"description"`
	PageAge       string   `json:"page_age"`
	ExtraSnippets []string `json:"extra_snippets"`
}

func (p *Provider) toResults(resp braveResponse) ([]core.SearchResult, error) {
	rows := resp.Web.Results
	out := make([]core.SearchResult, 0, len(rows))
	for _, row := range rows {
		u := strings.TrimSpace(row.URL)
		if u == "" {
			continue
		}
		content := strings.TrimSpace(row.Description)
		if content == "" {
			content = strings.TrimSpace(strings.Join(row.ExtraSnippets, "\n\n"))
		}
		item := core.SearchResult{
			Title:   strings.TrimSpace(row.Title),
			Url:     u,
			Content: content,
			Engine:  p.Name(),
		}
		if date, ok := absoluteDate(row.PageAge); ok {
			item.PublishDate = date
			item.DateSource = core.DateSourceStructured
		}
		out = append(out, item)
		if len(out) >= p.count {
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New(i18n.T("provider.brave.empty_results"))
	}
	return out, nil
}

// freshnessRange 把 lookbackDays 转为 Brave 支持的自定义日期区间
// YYYY-MM-DDtoYYYY-MM-DD；<=0 表示不发送时间过滤。
func freshnessRange(lookbackDays int, now time.Time) string {
	if lookbackDays <= 0 {
		return ""
	}
	now = now.UTC()
	return now.AddDate(0, 0, -lookbackDays).Format("2006-01-02") + "to" + now.Format("2006-01-02")
}

func absoluteDate(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}
