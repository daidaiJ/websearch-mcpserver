package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"websearch/pkg/antirobot"
	"websearch/pkg/client"
	"websearch/pkg/i18n"
	"websearch/pkg/search/core"
)

const (
	anysearchAPIEndpoint     = "https://api.anysearch.com/v1/search"
	anysearchExtractEndpoint = "https://api.anysearch.com/v1/extract"
	anysearchMaxResults      = 10
)

// AnysearchOptions carries optional preferences supported by the AnySearch
// v1 search API.
type AnysearchOptions struct {
	Zone     string
	Language string
}

// AnysearchSearchImpl 实现 core.SearchInf 接口，通过 AnySearch 搜索 API 搜索（https://www.anysearch.com/docs）。
// 响应为统一 envelope：code=0 成功，code=-1 失败（可能携带 error_code）；
// Key 无效/禁用/过期时网关返回 401/403，不会静默降级为匿名模式。
// 零 Key 匿名档（P0-2）：keys 为 nil 时省略 Authorization 头——上游明确以
// "无鉴权头"选择匿名 IP 限流档（上游 anysearch.py 注释；2026-10-06 本项目出口实测可用），
// 此时请求受保守固定限流钳制，失败不包装 KeyError（无 Key 可归责/失效）。
// 上游匿名档口径（2026-12-17 文档）：20 次/天、5 QPS，额度每天 00:00 UTC 重置；
// 有 Key 免费档 1000 次/天、10 QPS。本端保留 1/s（20/min）保守钳制。
type AnysearchSearchImpl struct {
	name            string
	keys            *KeyPool               // nil = 匿名档
	anonLimiter     *antirobot.RateLimiter // 仅匿名档启用（保守固定值）
	numResults      int
	excludeDomains  []string
	zone            string
	language        string
	endpoint        string // 搜索端点，默认 anysearchAPIEndpoint（测试可覆盖）
	extractEndpoint string // 抽取端点，默认 anysearchExtractEndpoint（测试可覆盖）
}

type anysearchSearchReq struct {
	Query      string `json:"query"`
	MaxResults int    `json:"max_results,omitempty"`
	Zone       string `json:"zone,omitempty"`
	Language   string `json:"language,omitempty"`
}

type anysearchResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Snippet     string `json:"snippet"`
	Content     string `json:"content"`
	PublishedAt string `json:"published_at"`
}

type anysearchSearchResp struct {
	Code      int    `json:"code"`
	RequestID string `json:"request_id"`
	ErrorCode string `json:"error_code"`
	Data      struct {
		Results []anysearchResult `json:"results"`
	} `json:"data"`
}

type anysearchExtractReq struct {
	URL string `json:"url"`
}

type anysearchExtractResp struct {
	Code      int    `json:"code"`
	RequestID string `json:"request_id"`
	ErrorCode string `json:"error_code"`
	Data      struct {
		URL     string `json:"url"`
		Title   string `json:"title"`
		Content string `json:"content"`
	} `json:"data"`
}

// NewAnysearchSearch 创建 AnySearch 搜索实例，支持 KeyPool 轮询。
// keys 为 nil 时启用零 Key 匿名档（省略 Authorization 头 + 保守限流钳制）。
// numResults <= 0 时使用默认 10，超过 10 时按上游上限钳制为 10。
func NewAnysearchSearch(keys *KeyPool, numResults int, excludeDomains []string) *AnysearchSearchImpl {
	return NewAnysearchSearchWithOptions(keys, numResults, excludeDomains, AnysearchOptions{})
}

// NewAnysearchSearchWithOptions 在基础构造之上附加可选的 zone/language 偏好。
func NewAnysearchSearchWithOptions(keys *KeyPool, numResults int, excludeDomains []string, opts AnysearchOptions) *AnysearchSearchImpl {
	if numResults <= 0 {
		numResults = anysearchMaxResults
	}
	if numResults > anysearchMaxResults {
		numResults = anysearchMaxResults
	}
	a := &AnysearchSearchImpl{
		name:            "anysearch",
		keys:            keys,
		numResults:      numResults,
		excludeDomains:  excludeDomains,
		zone:            normalizeAnysearchZone(opts.Zone),
		language:        strings.TrimSpace(opts.Language),
		endpoint:        anysearchAPIEndpoint,
		extractEndpoint: anysearchExtractEndpoint,
	}
	if keys == nil {
		a.anonLimiter = antirobot.NewRateLimiter(1, 20).WithMinInterval(time.Second)
	}
	return a
}

func normalizeAnysearchZone(zone string) string {
	switch strings.ToLower(strings.TrimSpace(zone)) {
	case "cn", "intl":
		return strings.ToLower(strings.TrimSpace(zone))
	}
	return ""
}

func (a *AnysearchSearchImpl) Name() string { return a.name }

func (a *AnysearchSearchImpl) Search(query string) (string, error) {
	results, err := a.SearchRaw(query)
	if err != nil {
		return "", err
	}
	return a.MergeContent(query, results)
}

func (a *AnysearchSearchImpl) SearchRaw(query string) ([]core.SearchResult, error) {
	return a.search(context.Background(), query)
}

// SearchRawContext 实现 core.ContextSearcher：ctx 下传 HTTP 请求。
func (a *AnysearchSearchImpl) SearchRawContext(ctx context.Context, query string) ([]core.SearchResult, error) {
	return a.search(ctx, query)
}

func (a *AnysearchSearchImpl) search(ctx context.Context, query string) ([]core.SearchResult, error) {
	req := anysearchSearchReq{
		Query:      query,
		MaxResults: a.numResults,
		Zone:       a.zone,
		Language:   a.language,
	}
	var resp, errResp anysearchSearchResp
	call := client.Request(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(req).
		SetResult(&resp).
		SetResultError(&errResp)

	// 认证头按 KeyPool 有无分流：有 Key 走轮转并包装 KeyError（按类处置）；
	// 匿名档省略 Authorization 头（带空 Bearer 会被上游拒绝），限流钳制前置
	var key string
	finish := func(bool) {}
	if a.keys != nil {
		requestCtx, selectedKey, release, err := a.keys.searchKey(ctx, a.name, query)
		if err != nil {
			return nil, err
		}
		key, finish = selectedKey, release
		call.SetContext(requestCtx)
		call = call.SetHeader("Authorization", fmt.Sprintf("Bearer %s", key))
	} else if !a.anonLimiter.Allow() {
		perSec, perMin := a.anonLimiter.Limits()
		return nil, errors.New(i18n.T("provider.anysearch.anon_throttled", "PerSec", perSec, "PerMin", perMin))
	}

	res, err := call.Post(a.endpoint)
	finish(res != nil && res.RawResponse != nil)
	if err != nil {
		if a.keys == nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("provider.anysearch.call_failed"), err)
		}
		// 传输层失败与 key 无关（超时/DNS/连接重置），不冷却 key
		return nil, NewKeyError(KeyErrorTransport, key, fmt.Errorf("%s: %w", i18n.T("provider.anysearch.call_failed"), err))
	}
	if res.StatusCode() != 200 {
		if res.StatusCode() == http.StatusPaymentRequired {
			// 402 body 可能带上游自动生成的凭据，只返回本地化提示，不转发 body。
			if a.keys == nil {
				return nil, responseKeyErrorKind(KeyErrorQuota, "", res, errors.New(i18n.T("provider.anysearch.quota_exhausted_anon")))
			}
			return nil, responseKeyErrorKind(KeyErrorQuota, key, res, errors.New(i18n.T("provider.anysearch.quota_exhausted_key")))
		}
		msg := appendAnysearchDiagnostics(i18n.T("provider.anysearch.bad_status", "Status", res.StatusCode()), errResp.ErrorCode, firstNonEmpty(errResp.RequestID, res.Header().Get("X-Request-ID")))
		if a.keys == nil {
			return nil, responseKeyError("", res, errors.New(msg))
		}
		return nil, responseKeyError(key, res, errors.New(msg))
	}
	if resp.Code != 0 {
		err := anysearchEnvelopeError(resp.Code, resp.ErrorCode, resp.RequestID)
		if a.keys == nil {
			return nil, err
		}
		// envelope 业务错误：与 key 无关，不冷却
		return nil, NewKeyError(KeyErrorContent, key, err)
	}
	if len(resp.Data.Results) == 0 {
		return nil, errors.New(i18n.T("provider.anysearch.empty_results"))
	}

	ret := make([]core.SearchResult, 0, len(resp.Data.Results))
	for _, r := range resp.Data.Results {
		if isBlockedHost(r.URL, a.excludeDomains) {
			continue
		}
		content := strings.TrimSpace(r.Content)
		if content == "" {
			content = strings.TrimSpace(r.Snippet)
		}
		item := core.SearchResult{
			Title:   strings.TrimSpace(r.Title),
			Url:     strings.TrimSpace(r.URL),
			Content: content,
			Engine:  a.name,
		}
		if d := strings.TrimSpace(r.PublishedAt); d != "" {
			item.PublishDate = d
			item.DateSource = core.DateSourceStructured
		}
		ret = append(ret, item)
	}
	return ret, nil
}

// Fetch implements the AnySearch Extract API: it returns page content as
// markdown/text (up to 50,000 characters upstream), with configured keys or
// the anonymous tier.
func (a *AnysearchSearchImpl) Fetch(ctx context.Context, rawURL string, maxChars int) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", errors.New(i18n.T("provider.anysearch.fetch_empty_url"))
	}
	var resp, errResp anysearchExtractResp
	call := client.Request(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(anysearchExtractReq{URL: rawURL}).
		SetResult(&resp).
		SetResultError(&errResp)

	var key string
	if a.keys != nil {
		var ok bool
		key, ok = a.keys.NextUsable()
		if !ok {
			return "", a.keys.NoKeyError(a.name)
		}
		call = call.SetHeader("Authorization", fmt.Sprintf("Bearer %s", key))
	} else if !a.anonLimiter.Allow() {
		perSec, perMin := a.anonLimiter.Limits()
		return "", errors.New(i18n.T("provider.anysearch.anon_throttled", "PerSec", perSec, "PerMin", perMin))
	}

	res, err := call.Post(a.extractEndpoint)
	if err != nil {
		if a.keys == nil {
			return "", fmt.Errorf("%s: %w", i18n.T("provider.anysearch.fetch_call_failed"), err)
		}
		return "", NewKeyError(KeyErrorTransport, key, fmt.Errorf("%s: %w", i18n.T("provider.anysearch.fetch_call_failed"), err))
	}
	if res.StatusCode() != http.StatusOK {
		if res.StatusCode() == http.StatusPaymentRequired {
			if a.keys == nil {
				return "", responseKeyErrorKind(KeyErrorQuota, "", res, errors.New(i18n.T("provider.anysearch.fetch_quota_exhausted_anon")))
			}
			return "", responseKeyErrorKind(KeyErrorQuota, key, res, errors.New(i18n.T("provider.anysearch.fetch_quota_exhausted_key")))
		}
		msg := appendAnysearchDiagnostics(i18n.T("provider.anysearch.fetch_bad_status", "Status", res.StatusCode()), errResp.ErrorCode, firstNonEmpty(errResp.RequestID, res.Header().Get("X-Request-ID")))
		err := errors.New(msg)
		if a.keys == nil {
			return "", responseKeyError("", res, err)
		}
		return "", responseKeyError(key, res, err)
	}
	if resp.Code != 0 {
		err := anysearchEnvelopeError(resp.Code, resp.ErrorCode, resp.RequestID)
		if a.keys == nil {
			return "", err
		}
		return "", NewKeyError(KeyErrorContent, key, err)
	}
	text := strings.TrimSpace(resp.Data.Content)
	if text == "" {
		return "", errors.New(i18n.T("provider.anysearch.fetch_empty_body"))
	}
	if maxChars > 0 {
		if runes := []rune(text); len(runes) > maxChars {
			text = string(runes[:maxChars])
		}
	}
	if title := strings.TrimSpace(resp.Data.Title); title != "" && !strings.HasPrefix(text, "# ") {
		text = "# " + title + "\n\n" + text
	}
	return text, nil
}

// anysearchEnvelopeError keeps the stable code, error_code and request ID;
// upstream message and body are intentionally omitted because a 402 body may
// contain credentials.
func anysearchEnvelopeError(code int, errorCode, requestID string) error {
	var msg string
	if requestID != "" {
		msg = i18n.T("provider.anysearch.api_error_code_rid", "Code", code, "RequestID", requestID)
	} else {
		msg = i18n.T("provider.anysearch.api_error_code", "Code", code)
	}
	if errorCode == "" {
		return errors.New(msg)
	}
	return errors.New(msg + i18n.T("provider.anysearch.error_code_suffix", "ErrorCode", errorCode))
}

func appendAnysearchDiagnostics(msg, errorCode, requestID string) string {
	if errorCode != "" {
		msg += i18n.T("provider.anysearch.error_code_suffix", "ErrorCode", errorCode)
	}
	if requestID != "" {
		msg += i18n.T("provider.anysearch.request_id_suffix", "RequestID", requestID)
	}
	return msg
}

// isBlockedHost 本地黑名单过滤：AnySearch API 不支持 exclude_domains 参数，
// 与 bing 引擎同语义 —— host 精确匹配或子域后缀匹配（大小写不敏感）。
func isBlockedHost(rawURL string, blocked []string) bool {
	if len(blocked) == 0 || rawURL == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(rawURL))
	if parsed, err := url.Parse(rawURL); err == nil && parsed.Host != "" {
		host = strings.ToLower(parsed.Hostname())
	}
	for _, d := range blocked {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

var (
	_ core.SearchInf       = (*AnysearchSearchImpl)(nil)
	_ core.ContextSearcher = (*AnysearchSearchImpl)(nil)
	_ interface {
		Fetch(ctx context.Context, rawURL string, maxChars int) (string, error)
	} = (*AnysearchSearchImpl)(nil)
)

func (a *AnysearchSearchImpl) MergeContent(query string, results []core.SearchResult) (string, error) {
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
