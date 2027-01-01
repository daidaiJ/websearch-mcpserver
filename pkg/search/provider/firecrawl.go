package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"websearch/pkg/client"
	"websearch/pkg/i18n"
	"websearch/pkg/search/core"
)

const firecrawlBaseURL = "https://api.firecrawl.dev/v2"

// FirecrawlSearchImpl 通过 Firecrawl Search API 搜索。
// keys 为 nil 时走零 Key 档（不带 Authorization，按出口 IP 每月 1000 credits）；
// 配 Key 后走 Bearer 鉴权档。零 Key 档默认不参与 hybrid，需显式开启。
type FirecrawlSearchImpl struct {
	name           string
	keys           *KeyPool
	baseURL        string
	numResults     int
	includeNews    bool
	excludeDomains []string
}

type firecrawlSearchReq struct {
	Query   string   `json:"query"`
	Limit   int      `json:"limit,omitempty"`
	Sources []string `json:"sources,omitempty"`
	TBS     string   `json:"tbs,omitempty"`
}

type firecrawlResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Snippet     string `json:"snippet"`
	Date        string `json:"date"`
}

type firecrawlSearchResp struct {
	Success bool `json:"success"`
	Data    struct {
		Web  []firecrawlResult `json:"web"`
		News []firecrawlResult `json:"news"`
	} `json:"data"`
	CreditsUsed int    `json:"creditsUsed"`
	Error       string `json:"error"`
}

// NewFirecrawlSearch 创建 Firecrawl 搜索实例；keys 为 nil 时走零 Key 档。
// numResults <= 0 时默认 5，上限 20（零 Key 额度按结果计，避免一次请求吃掉过多 credits）。
func NewFirecrawlSearch(keys *KeyPool, numResults int, includeNews bool, excludeDomains []string) *FirecrawlSearchImpl {
	if numResults <= 0 {
		numResults = 5
	}
	if numResults > 20 {
		numResults = 20
	}
	return &FirecrawlSearchImpl{
		name:           "firecrawl",
		keys:           keys,
		baseURL:        firecrawlBaseURL,
		numResults:     numResults,
		includeNews:    includeNews,
		excludeDomains: excludeDomains,
	}
}

func (f *FirecrawlSearchImpl) Name() string { return f.name }

func (f *FirecrawlSearchImpl) Search(query string) (string, error) {
	results, err := f.SearchRaw(query)
	if err != nil {
		return "", err
	}
	return f.MergeContent(query, results)
}

func (f *FirecrawlSearchImpl) SearchRaw(query string) ([]core.SearchResult, error) {
	return f.search(context.Background(), query, "")
}

func (f *FirecrawlSearchImpl) SearchRawContext(ctx context.Context, query string) ([]core.SearchResult, error) {
	return f.search(ctx, query, "")
}

func (f *FirecrawlSearchImpl) SearchRawWithTimeRange(query string, lookbackDays int) ([]core.SearchResult, error) {
	return f.search(context.Background(), query, lookbackDaysToFirecrawlTBS(lookbackDays))
}

func (f *FirecrawlSearchImpl) SearchRawWithTimeRangeContext(ctx context.Context, query string, lookbackDays int) ([]core.SearchResult, error) {
	return f.search(ctx, query, lookbackDaysToFirecrawlTBS(lookbackDays))
}

func lookbackDaysToFirecrawlTBS(days int) string {
	switch {
	case days <= 0:
		return ""
	case days <= 1:
		return "qdr:d"
	case days <= 7:
		return "qdr:w"
	case days <= 30:
		return "qdr:m"
	default:
		return "qdr:y"
	}
}

func (f *FirecrawlSearchImpl) search(ctx context.Context, query, timeRange string) ([]core.SearchResult, error) {
	body := firecrawlSearchReq{Query: query, Limit: f.numResults, TBS: timeRange}
	if f.includeNews {
		body.Sources = []string{"web", "news"}
	}

	call := client.Request(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(body)
	var key string
	finish := func(bool) {}
	if f.keys != nil {
		requestCtx, selectedKey, release, err := f.keys.searchKey(ctx, f.name, query)
		if err != nil {
			return nil, err
		}
		key, finish = selectedKey, release
		call.SetContext(requestCtx).SetHeader("Authorization", "Bearer "+key)
	}

	var resp firecrawlSearchResp
	res, err := call.SetResult(&resp).Post(f.baseURL + "/search")
	finish(res != nil && res.RawResponse != nil)
	if err != nil {
		if f.keys == nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("provider.firecrawl.call_failed"), err)
		}
		return nil, NewKeyError(KeyErrorTransport, key, fmt.Errorf("%s: %w", i18n.T("provider.firecrawl.call_failed"), err))
	}
	if res.StatusCode() != http.StatusOK {
		if f.keys == nil {
			if res.StatusCode() == http.StatusPaymentRequired {
				return nil, responseKeyErrorKind(KeyErrorQuota, "", res, errors.New(i18n.T("provider.firecrawl.keyless_quota_exhausted")))
			}
			return nil, responseKeyError("", res, errors.New(i18n.T("provider.firecrawl.bad_status", "Status", res.StatusCode())))
		}
		if res.StatusCode() == http.StatusPaymentRequired {
			return nil, responseKeyErrorKind(KeyErrorQuota, key, res, errors.New(i18n.T("provider.firecrawl.quota_exhausted")))
		}
		return nil, responseKeyError(key, res, errors.New(i18n.T("provider.firecrawl.bad_status", "Status", res.StatusCode())))
	}
	if !resp.Success {
		err := errors.New(i18n.T("provider.firecrawl.api_error"))
		if f.keys == nil {
			return nil, err
		}
		return nil, NewKeyError(KeyErrorContent, key, err)
	}

	rows := make([]firecrawlResult, 0, len(resp.Data.Web)+len(resp.Data.News))
	rows = append(rows, resp.Data.Web...)
	rows = append(rows, resp.Data.News...)
	if len(rows) == 0 {
		return nil, errors.New(i18n.T("provider.firecrawl.empty_results"))
	}

	seen := make(map[string]bool, len(rows))
	ret := make([]core.SearchResult, 0, len(rows))
	for _, val := range rows {
		url := strings.TrimSpace(val.URL)
		if url == "" || seen[url] || isBlockedHost(url, f.excludeDomains) {
			continue
		}
		seen[url] = true
		item := core.SearchResult{
			Title:   strings.TrimSpace(val.Title),
			Url:     url,
			Content: strings.TrimSpace(firstNonEmpty(val.Description, val.Snippet)),
			Engine:  f.name,
		}
		if date, ok := absoluteDate(val.Date); ok {
			item.PublishDate = date
			item.DateSource = core.DateSourceStructured
		}
		ret = append(ret, item)
	}
	if len(ret) == 0 {
		return nil, errors.New(i18n.T("provider.firecrawl.empty_results"))
	}
	return ret, nil
}

// absoluteDate 只接受可解析的绝对日期；"1 day ago" 这类相对时间
// 不写入结构化日期，避免评分与展示把它当成确定的发布日期。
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

func (f *FirecrawlSearchImpl) MergeContent(query string, results []core.SearchResult) (string, error) {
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
	_ core.SearchInf         = (*FirecrawlSearchImpl)(nil)
	_ core.ContextSearcher   = (*FirecrawlSearchImpl)(nil)
	_ core.SearchTimeRanger  = (*FirecrawlSearchImpl)(nil)
	_ core.ContextTimeRanger = (*FirecrawlSearchImpl)(nil)
)
