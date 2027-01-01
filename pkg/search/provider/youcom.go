package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"resty.dev/v3"

	"websearch/pkg/admission"
	"websearch/pkg/client"
	"websearch/pkg/i18n"
	"websearch/pkg/proxy"
	"websearch/pkg/search/core"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	youComRESTEndpoint   = "https://ydc-index.io/v1/search"
	youComFreeMCPTool    = "you-search"
	youComFreeMCPDefault = "https://api.you.com/mcp/free"
)

// YouComSearchImpl 通过 You.com Search 搜索。
// keys 非空走 REST（X-API-Key，https://ydc-index.io/v1/search）；
// keys 为空走免费 MCP 端点（https://api.you.com/mcp/free，按出口 IP 每天 100 次）。
// 两条路径共用同一套代理解析与快速失败策略：You.com 从国内直连通常超时，
// proxy_required 默认 true，无可用代理时直接返回明确错误。
type YouComSearchImpl struct {
	name           string
	keys           *KeyPool
	numResults     int
	excludeDomains []string
	restEndpoint   string
	freeEndpoint   string
	httpClient     *http.Client
	proxyResolver  proxy.ProxyResolver
	requireProxy   bool
}

// YouComOptions 抓取层与端点覆盖（单测注入使用）。
type YouComOptions struct {
	ProxyResolver proxy.ProxyResolver
	ProxyRequired bool
	Timeout       time.Duration
	RESTEndpoint  string
	FreeEndpoint  string
}

type youComSearchReq struct {
	Query          string   `json:"query"`
	Count          int      `json:"count,omitempty"`
	Freshness      string   `json:"freshness,omitempty"`
	ExcludeDomains []string `json:"exclude_domains,omitempty"`
	Extraction     *struct {
		Mode string `json:"extraction_mode"`
	} `json:"extraction,omitempty"`
}

type youComResult struct {
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Snippets    []string `json:"snippets"`
	PageAge     string   `json:"page_age"`
	Contents    struct {
		Highlights []string `json:"highlights"`
		Markdown   string   `json:"markdown"`
	} `json:"contents"`
}

type youComSearchResp struct {
	Results struct {
		Web  []youComResult `json:"web"`
		News []youComResult `json:"news"`
	} `json:"results"`
}

// NewYouComSearch 创建 You.com 搜索实例；keys 为 nil 时走免费 MCP 档。
// numResults <= 0 默认 10，上限 50（免费档每天 100 次查询，避免单次过大）。
func NewYouComSearch(keys *KeyPool, numResults int, excludeDomains []string, opts YouComOptions) *YouComSearchImpl {
	if numResults <= 0 {
		numResults = 10
	}
	if numResults > 50 {
		numResults = 50
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	restEndpoint := opts.RESTEndpoint
	if restEndpoint == "" {
		restEndpoint = youComRESTEndpoint
	}
	freeEndpoint := opts.FreeEndpoint
	if freeEndpoint == "" {
		freeEndpoint = youComFreeMCPDefault
	}
	return &YouComSearchImpl{
		name:           "youcom",
		keys:           keys,
		numResults:     numResults,
		excludeDomains: excludeDomains,
		restEndpoint:   restEndpoint,
		freeEndpoint:   freeEndpoint,
		httpClient: &http.Client{
			Timeout:   timeout,
			Transport: proxy.NewUpstreamTransport(opts.ProxyResolver),
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		proxyResolver: opts.ProxyResolver,
		requireProxy:  opts.ProxyRequired,
	}
}

func (y *YouComSearchImpl) Name() string { return y.name }

func (y *YouComSearchImpl) Search(query string) (string, error) {
	results, err := y.SearchRaw(query)
	if err != nil {
		return "", err
	}
	return y.MergeContent(query, results)
}

func (y *YouComSearchImpl) SearchRaw(query string) ([]core.SearchResult, error) {
	return y.search(context.Background(), query, "")
}

func (y *YouComSearchImpl) SearchRawContext(ctx context.Context, query string) ([]core.SearchResult, error) {
	return y.search(ctx, query, "")
}

func (y *YouComSearchImpl) SearchRawWithTimeRange(query string, lookbackDays int) ([]core.SearchResult, error) {
	return y.search(context.Background(), query, lookbackDaysToYouComFreshness(lookbackDays))
}

func (y *YouComSearchImpl) SearchRawWithTimeRangeContext(ctx context.Context, query string, lookbackDays int) ([]core.SearchResult, error) {
	return y.search(ctx, query, lookbackDaysToYouComFreshness(lookbackDays))
}

func lookbackDaysToYouComFreshness(days int) string {
	switch {
	case days <= 0:
		return ""
	case days <= 1:
		return "day"
	case days <= 7:
		return "week"
	case days <= 30:
		return "month"
	case days <= 365:
		return "year"
	default:
		return ""
	}
}

func (y *YouComSearchImpl) search(ctx context.Context, query, freshness string) ([]core.SearchResult, error) {
	if y.requireProxy && !y.proxyAvailable() {
		return nil, errors.New(i18n.T("provider.youcom.proxy_required"))
	}
	if y.keys == nil {
		return y.searchFree(ctx, query, freshness)
	}
	return y.searchKeyed(ctx, query, freshness)
}

func (y *YouComSearchImpl) proxyAvailable() bool {
	return y.proxyResolver != nil && y.proxyResolver() != ""
}

func (y *YouComSearchImpl) searchKeyed(ctx context.Context, query, freshness string) ([]core.SearchResult, error) {
	requestCtx, key, release, err := y.keys.searchKey(ctx, y.name, query)
	if err != nil {
		return nil, err
	}
	body := youComSearchReq{
		Query:          query,
		Count:          y.numResults,
		Freshness:      freshness,
		ExcludeDomains: y.excludeDomains,
		Extraction: &struct {
			Mode string `json:"extraction_mode"`
		}{Mode: "highlights"},
	}

	httpClient := y.httpClient
	if admission.IsDiagnostic(ctx) {
		httpClient = client.DiagnosticHTTPClient(httpClient)
	}
	upstream := resty.NewWithClient(httpClient).SetResponseBodyLimit(10 << 20)
	if admission.IsDiagnostic(ctx) {
		upstream.SetResponseBodyLimit(4 << 20)
	}
	var resp youComSearchResp
	res, err := upstream.R().
		SetContext(requestCtx).
		SetHeader("Content-Type", "application/json").
		SetHeader("X-API-Key", key).
		SetBody(body).
		SetResult(&resp).
		Post(y.restEndpoint)
	release(res != nil && res.RawResponse != nil)
	if err != nil {
		return nil, NewKeyError(KeyErrorTransport, key, fmt.Errorf("%s: %w", i18n.T("provider.youcom.call_failed"), err))
	}
	if res.StatusCode() != http.StatusOK {
		if res.StatusCode() == http.StatusPaymentRequired {
			return nil, responseKeyErrorKind(KeyErrorQuota, key, res, errors.New(i18n.T("provider.youcom.quota_exhausted")))
		}
		return nil, responseKeyError(key, res, errors.New(i18n.T("provider.youcom.bad_status", "Status", res.StatusCode())))
	}
	rows := append(append([]youComResult{}, resp.Results.Web...), resp.Results.News...)
	return y.toSearchResults(rows)
}

func (y *YouComSearchImpl) searchFree(ctx context.Context, query, freshness string) ([]core.SearchResult, error) {
	httpClient := y.httpClient
	if admission.IsDiagnostic(ctx) {
		httpClient = client.DiagnosticHTTPClient(httpClient)
	}
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "websearch-youcom", Version: "1.0"}, nil)
	session, err := mcpClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             y.freeEndpoint,
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("provider.youcom.connect_failed"), err)
	}
	defer func() { _ = session.Close() }()

	args := map[string]any{
		"query":      shortenYouComFreeQuery(query),
		"count":      y.numResults,
		"extraction": "highlights",
	}
	if freshness != "" {
		args["freshness"] = freshness
	}
	if len(y.excludeDomains) > 0 {
		args["exclude_domains"] = y.excludeDomains
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: youComFreeMCPTool, Arguments: args})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("provider.youcom.call_failed"), err)
	}
	if res.IsError {
		return nil, fmt.Errorf("%s: %s", i18n.T("provider.youcom.returned_error"), truncateProviderError(youComContentText(res.Content)))
	}

	payload := youComContentText(res.Content)
	if payload == "" {
		return nil, errors.New(i18n.T("provider.youcom.empty_results"))
	}
	var parsed youComSearchResp
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("provider.youcom.unparsable"), err)
	}
	rows := append(append([]youComResult{}, parsed.Results.Web...), parsed.Results.News...)
	return y.toSearchResults(rows)
}

// You.com 免费档最多接受 50 个词、400 个字符，超出会被上游拒绝。
const (
	youComFreeMaxWords = 50
	youComFreeMaxChars = 400
)

// shortenYouComFreeQuery 把超长查询压到免费档上限内；截断时尽量落在词边界，
// 且只在尾部多出的片段不超过 40 字符时才回收整词。
func shortenYouComFreeQuery(query string) string {
	words := strings.Fields(query)
	if len(words) <= youComFreeMaxWords && utf8.RuneCountInString(query) <= youComFreeMaxChars {
		return query
	}
	if len(words) > youComFreeMaxWords {
		words = words[:youComFreeMaxWords]
	}
	joined := strings.Join(words, " ")
	cut := []rune(joined)
	if len(cut) <= youComFreeMaxChars {
		return joined
	}
	cut = cut[:youComFreeMaxChars]
	for i := len(cut) - 1; i >= 0; i-- {
		if cut[i] == ' ' {
			if len(cut)-i <= 40 {
				return string(cut[:i])
			}
			break
		}
	}
	return string(cut)
}

func (y *YouComSearchImpl) toSearchResults(rows []youComResult) ([]core.SearchResult, error) {
	seen := make(map[string]bool, len(rows))
	ret := make([]core.SearchResult, 0, len(rows))
	for _, val := range rows {
		url := strings.TrimSpace(val.URL)
		if url == "" || seen[url] || isBlockedHost(url, y.excludeDomains) {
			continue
		}
		seen[url] = true
		item := core.SearchResult{
			Title:   strings.TrimSpace(val.Title),
			Url:     url,
			Content: youComSnippet(val),
			Engine:  y.name,
		}
		if date, ok := absoluteDate(val.PageAge); ok {
			item.PublishDate = date
			item.DateSource = core.DateSourceStructured
		}
		ret = append(ret, item)
	}
	if len(ret) == 0 {
		return nil, errors.New(i18n.T("provider.youcom.empty_results"))
	}
	return ret, nil
}

func youComSnippet(val youComResult) string {
	if s := strings.TrimSpace(val.Description); s != "" {
		return s
	}
	snippets := val.Snippets
	if len(snippets) == 0 {
		snippets = val.Contents.Highlights
	}
	parts := make([]string, 0, len(snippets))
	for _, s := range snippets {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

func youComContentText(content []mcp.Content) string {
	for _, item := range content {
		if text, ok := item.(*mcp.TextContent); ok && strings.TrimSpace(text.Text) != "" {
			return text.Text
		}
	}
	return ""
}

func truncateProviderError(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 240 {
		return s[:240] + "..."
	}
	return s
}

func (y *YouComSearchImpl) MergeContent(query string, results []core.SearchResult) (string, error) {
	if len(results) == 0 {
		return "", errors.New(i18n.T("provider.merge.no_results"))
	}
	var buf strings.Builder
	buf.Grow(1024 * len(results))
	buf.WriteString(core.MDSearchHeader(query, len(results)))
	for i, val := range results {
		if core.ShowMetaEnabled() {
			buf.WriteString(core.FormatMDScore(i+1, val.Title, val.Url, val.Engine, core.FormatScore(val.Score), core.FormatDateSource(val.PublishDate, val.DateSource), val.Content))
		} else {
			buf.WriteString(core.FormatMD(i+1, val.Title, val.Url, val.Content))
		}
	}
	return buf.String(), nil
}

var (
	_ core.SearchInf         = (*YouComSearchImpl)(nil)
	_ core.ContextSearcher   = (*YouComSearchImpl)(nil)
	_ core.SearchTimeRanger  = (*YouComSearchImpl)(nil)
	_ core.ContextTimeRanger = (*YouComSearchImpl)(nil)
)
