// Package youcomhub 示例：把 You.com 免费 MCP 端点注册为 mcphub 自定义上游。
//
// 使用方式：在程序入口空白导入本包，然后在 mcp_hub.servers 中加入
// `- name: youcom`（可设 enabled: true 并放在期望的轮转顺序）。注册后它和
// 内置 preset 共用轮转、冷却、Key 轮换、代理与时间范围提示链路。
// 免费档按出口 IP 每天限 100 次查询；国内直连通常超时，需要代理时可在配置中
// 给该 server 设 requires_proxy: true。
package youcomhub

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"websearch/pkg/i18n"
	"websearch/pkg/search/core"
	"websearch/pkg/search/provider/mcphub"
)

const (
	// UpstreamName 是注册后在 mcp_hub.servers[].name 中引用的名字。
	UpstreamName = "youcom"
	// DefaultEndpoint 是 You.com 免费 MCP 端点（按出口 IP 每天 100 次）。
	DefaultEndpoint = "https://api.you.com/mcp/free"
	// ResultEngine 是写入 SearchResult.Engine 的来源标签。
	ResultEngine = "youcom_mcp"

	toolName     = "you-search"
	maxResults   = 50
	defaultCount = 10
)

func init() {
	if err := mcphub.RegisterUpstream(UpstreamName, NewUpstream(DefaultEndpoint)); err != nil {
		panic(err)
	}
}

// NewUpstream 构造可注册的 You.com 上游描述。endpoint 为空时使用 DefaultEndpoint；
// 单测可传入 httptest 地址。
func NewUpstream(endpoint string) mcphub.Upstream {
	if strings.TrimSpace(endpoint) == "" {
		endpoint = DefaultEndpoint
	}
	return mcphub.Upstream{
		URL:          endpoint,
		SearchTool:   toolName,
		ResultEngine: ResultEngine,
		SearchArgs: func(query string, max int) map[string]any {
			return map[string]any{
				"query":      query,
				"count":      clampCount(max),
				"extraction": "highlights",
			}
		},
		SearchTimeArgs: func(query string, max, lookbackDays int) map[string]any {
			args := map[string]any{
				"query":      query,
				"count":      clampCount(max),
				"extraction": "highlights",
			}
			if freshness := freshnessFor(lookbackDays); freshness != "" {
				args["freshness"] = freshness
			}
			return args
		},
		ParseSearch: ParseSearch,
	}
}

func clampCount(max int) int {
	if max <= 0 {
		return defaultCount
	}
	if max > maxResults {
		return maxResults
	}
	return max
}

// freshnessFor 把 lookbackDays 映射为 You.com 的 freshness 枚举；超出一年不筛选。
func freshnessFor(lookbackDays int) string {
	switch {
	case lookbackDays <= 0:
		return ""
	case lookbackDays <= 1:
		return "day"
	case lookbackDays <= 7:
		return "week"
	case lookbackDays <= 30:
		return "month"
	case lookbackDays <= 365:
		return "year"
	default:
		return ""
	}
}

type youComPayload struct {
	Results struct {
		Web  []youComItem `json:"web"`
		News []youComItem `json:"news"`
	} `json:"results"`
}

type youComItem struct {
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Snippets    []string `json:"snippets"`
	PageAge     string   `json:"page_age"`
	Contents    struct {
		Highlights []string `json:"highlights"`
	} `json:"contents"`
}

// ParseSearch 兼容 structuredContent 与 JSON 文本两种返回形态。
func ParseSearch(res mcphub.ToolResult, max int) ([]core.SearchResult, error) {
	var raw []byte
	if res.Structured != nil {
		var err error
		raw, err = json.Marshal(res.Structured)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("provider.youcom.unparsable"), err)
		}
	} else {
		raw = []byte(strings.TrimSpace(res.Text))
	}
	var payload youComPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("provider.youcom.unparsable"), err)
	}

	rows := append(append([]youComItem{}, payload.Results.Web...), payload.Results.News...)
	seen := make(map[string]bool, len(rows))
	out := make([]core.SearchResult, 0, len(rows))
	for _, row := range rows {
		url := strings.TrimSpace(row.URL)
		if url == "" || seen[url] {
			continue
		}
		seen[url] = true
		item := core.SearchResult{
			Title:   strings.TrimSpace(row.Title),
			Url:     url,
			Content: snippet(row),
			Engine:  ResultEngine,
		}
		if date, ok := absoluteDate(row.PageAge); ok {
			item.PublishDate = date
			item.DateSource = core.DateSourceStructured
		}
		out = append(out, item)
		if max > 0 && len(out) >= max {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: %s", mcphub.ErrEmptyResults, i18n.T("provider.youcom.empty_results"))
	}
	return out, nil
}

func snippet(row youComItem) string {
	if s := strings.TrimSpace(row.Description); s != "" {
		return s
	}
	snippets := row.Snippets
	if len(snippets) == 0 {
		snippets = row.Contents.Highlights
	}
	parts := make([]string, 0, len(snippets))
	for _, s := range snippets {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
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
