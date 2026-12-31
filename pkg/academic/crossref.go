package academic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"websearch/pkg/antirobot"
)

// crossrefPath 单测可指向 httptest 服务。
var crossrefPath = "https://api.crossref.org/works"

// ──────────────────────────────────────────────────────────────────────────────
// Crossref 学术文献元数据（国内友好）
// ──────────────────────────────────────────────────────────────────────────────

type crossrefEngine struct {
	client *http.Client
}

// NewCrossref 创建 Crossref 引擎。client 为 nil 时使用默认客户端。
func NewCrossref(_ antirobot.CrossrefOpts, client *http.Client) antirobot.Engine {
	if client == nil {
		client = defaultHTTPClient
	}
	return &crossrefEngine{client: client}
}

func (e *crossrefEngine) Name() string                    { return "crossref" }
func (e *crossrefEngine) Region() antirobot.NetworkRegion { return antirobot.RegionChina }

func (e *crossrefEngine) Search(query string, page int, timeRange antirobot.TimeRange) (*antirobot.SearchResponse, error) {
	return e.SearchContext(context.Background(), query, page, timeRange)
}

func (e *crossrefEngine) SearchContext(ctx context.Context, query string, page int, timeRange antirobot.TimeRange) (*antirobot.SearchResponse, error) {
	offset := (page - 1) * 20
	if offset < 0 {
		offset = 0
	}

	return e.queryContext(ctx, crossrefURL(query, offset, timeRange))
}
func (e *crossrefEngine) queryContext(ctx context.Context, u string) (*antirobot.SearchResponse, error) {

	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "websearch/1.0 (mailto:search@example.com)")

	resp, err := academicRequest(e.client, req, "crossref")
	if err != nil {
		return nil, fmt.Errorf("crossref request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("crossref HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	return e.parse(body)
}

func crossrefURL(query string, offset int, timeRange antirobot.TimeRange) string {
	params := url.Values{
		"query":  {query},
		"offset": {fmt.Sprintf("%d", offset)},
	}
	if since := antirobot.TimeRangeSince(timeRange); since != "" {
		// Crossref 日期过滤必须放在 filter 参数里，不能当独立 query param。
		params.Set("filter", "from-pub-date:"+since)
	}
	return crossrefPath + "?" + params.Encode()
}

// ── JSON 解析 ──

type crossrefResp struct {
	Message crossrefMessage `json:"message"`
}

type crossrefMessage struct {
	Items []crossrefItem `json:"items"`
}

type crossrefItem struct {
	Title     []string          `json:"title"`
	Container []string          `json:"container-title"`
	DOI       string            `json:"doi"`
	URL       string            `json:"URL"`
	Abstract  string            `json:"abstract"`
	Authors   []crossrefAuthor  `json:"author"`
	Published crossrefPublished `json:"published"`
	Subject   []string          `json:"subject"`
	Type      string            `json:"type"`
	Volume    string            `json:"volume"`
	Page      string            `json:"page"`
	ISSN      []string          `json:"ISSN"`
	Publisher string            `json:"publisher"`
	Score     float64           `json:"score"`
	Links     []crossrefLink    `json:"link"`
}

type crossrefLink struct {
	URL                 string `json:"URL"`
	ContentType         string `json:"content-type"`
	IntendedApplication string `json:"intended-application"`
}

// Crossref links may require a subscription or a text-mining agreement.
// Keep these as candidates only, even when the declared media type is PDF.
func crossrefFulltext(item crossrefItem) []antirobot.FulltextLink {
	var links []antirobot.FulltextLink
	for _, link := range item.Links {
		media, _, _ := strings.Cut(link.ContentType, ";")
		kind := "landing"
		switch strings.ToLower(strings.TrimSpace(media)) {
		case "application/pdf":
			kind = "pdf"
		case "text/html", "text/plain", "text/xml", "application/xml", "application/xhtml+xml":
			kind = "text"
		}
		if u, err := url.Parse(link.URL); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			switch {
			case u.Host == "asmedigitalcollection.asme.org" && kind == "pdf":
				u.Scheme = "https"
				link.URL = u.String()
			case u.Host == "link.springer.com" && strings.HasPrefix(u.Path, "/content/pdf/"):
				u.Scheme = "https"
				link.URL = u.String()
				kind = "pdf"
			case u.Host == "harvest.aps.org" && strings.HasSuffix(u.Path, "/fulltext"):
				u.Scheme = "https"
				link.URL = u.String()
				kind = "text"
			}
		}
		if strings.EqualFold(strings.TrimSpace(link.IntendedApplication), "text-mining") {
			kind = "tdm"
		}
		links = antirobot.AddFulltext(links, antirobot.FulltextLink{URL: link.URL, Source: "crossref", Kind: kind})
	}
	return links
}

type crossrefAuthor struct {
	Given  string `json:"given"`
	Family string `json:"family"`
}

type crossrefPublished struct {
	DateParts [][]int `json:"date-parts"`
}

func (e *crossrefEngine) parse(data []byte) (*antirobot.SearchResponse, error) {
	var resp crossrefResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("crossref parse: %w", err)
	}

	results := make([]antirobot.Result, 0, len(resp.Message.Items))
	for _, item := range resp.Message.Items {
		if item.Type == "component" {
			continue
		}

		title := ""
		if len(item.Title) > 0 {
			title = antirobot.CollapseSpace(strings.TrimSpace(item.Title[0]))
		}
		if title == "" {
			continue
		}

		journal := ""
		if len(item.Container) > 0 {
			journal = item.Container[0]
		}

		if item.Type == "book-chapter" && journal != "" && len(item.Title) > 0 {
			title = fmt.Sprintf("%s (%s)", journal, title)
		}

		authors := make([]string, 0, len(item.Authors))
		for _, a := range item.Authors {
			name := strings.TrimSpace(a.Given + " " + a.Family)
			if name != "" {
				authors = append(authors, name)
			}
		}

		pubDate := ""
		if len(item.Published.DateParts) > 0 && len(item.Published.DateParts[0]) > 0 {
			parts := item.Published.DateParts[0]
			switch len(parts) {
			case 3:
				pubDate = fmt.Sprintf("%04d-%02d-%02d", parts[0], parts[1], parts[2])
			case 2:
				pubDate = fmt.Sprintf("%04d-%02d", parts[0], parts[1])
			case 1:
				pubDate = fmt.Sprintf("%04d", parts[0])
			}
		}

		abstract := antirobot.CollapseSpace(strings.TrimSpace(item.Abstract))
		abstract = antirobot.StripXMLTags(abstract)

		resultURL := item.URL
		if resultURL == "" && item.DOI != "" {
			resultURL = "https://doi.org/" + item.DOI
		}

		results = append(results, antirobot.Result{
			Type:        antirobot.ResultPaper,
			Title:       title,
			URL:         resultURL,
			Content:     abstract,
			Fulltext:    crossrefFulltext(item),
			Authors:     strings.Join(authors, ", "),
			PublishedAt: pubDate,
			DateSource:  antirobot.DateSourceStructured,
			DOI:         item.DOI,
			Journal:     journal,
			Score:       item.Score,
			Engine:      "crossref",
		})
	}

	return &antirobot.SearchResponse{Engine: "crossref", Results: results}, nil
}

// ExactAcademicTitle compares bibliographic titles independent of case and punctuation.
func ExactAcademicTitle(query, title string) bool {
	key := titleKey(query)
	return len([]rune(key)) >= 8 && key == titleKey(title)
}

// RecoverExactTitle promotes title matches already present in Crossref's response.
// On partial upstream failure only, a short title-specific query can recover a
// match hidden beyond the first page of a general bibliographic search.
func RecoverExactTitle(ctx context.Context, engines []antirobot.Engine, rs []antirobot.SearchResponse, query string, tr antirobot.TimeRange) {
	key := titleKey(query)
	if len([]rune(key)) < 8 || len(query) > 400 {
		return
	}
	limited := false
	idx := -1
	for i, r := range rs {
		if r.Engine == "openalex" && (strings.Contains(r.Error, "HTTP 429") || strings.Contains(r.Error, "HTTP 503")) {
			limited = true
		}
		if r.Engine == "crossref" && r.Error == "" {
			idx = i
		}
	}
	if idx < 0 || !limited {
		return
	}
	items := rs[idx].Results
	for i, item := range items {
		if titleKey(item.Title) == key {
			items = append([]antirobot.Result{item}, append(slices.Clone(items[:i]), items[i+1:]...)...)
			rs[idx].Results = items
			if len(strings.Fields(query)) > 3 {
				return
			}
			break
		}
	}
	for _, engine := range engines {
		e, ok := engine.(*crossrefEngine)
		if !ok {
			continue
		}
		u, err := url.Parse(crossrefURL(query, 0, tr))
		if err != nil {
			return
		}
		q := u.Query()
		q.Del("query")
		q.Set("query.title", query)
		u.RawQuery = q.Encode()
		ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
		defer cancel()
		response, err := e.queryContext(ctx, u.String())
		if err != nil {
			return
		}
		seen := map[string]bool{}
		var exact []antirobot.Result
		for _, item := range response.Results {
			id := antirobot.NormalizeDOI(item.DOI)
			if titleKey(item.Title) == key && id != "" && !seen[id] {
				item.Engine = "crossref"
				exact = append(exact, item)
				seen[id] = true
				if len(exact) >= 5 {
					break
				}
			}
		}
		if len(exact) > 0 {
			for _, item := range items {
				if !seen[antirobot.NormalizeDOI(item.DOI)] {
					exact = append(exact, item)
				}
			}
			rs[idx].Results = exact
		}
		return
	}
}
