package academic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"websearch/pkg/antirobot"
)

const publicBodyLimit = 2 << 20

// DiscoverPublic resolves one exact DOI, never a keyword query. No external
// credentials or article requests are used. A hit means an advertised location.
func DiscoverPublic(ctx context.Context, doi string) ([]antirobot.FulltextLink, map[string]string) {
	return discoverPublic(ctx, doi, lookupClient)
}

func discoverPublic(ctx context.Context, doi string, client *http.Client) ([]antirobot.FulltextLink, map[string]string) {
	kind, id := ParsePaperQuery(doi)
	if kind != "doi" {
		return nil, map[string]string{"public": "invalid_doi"}
	}
	doi = antirobot.NormalizeDOI(id)
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	providers := []struct {
		name, endpoint string
		decode         func([]byte, string) ([]antirobot.FulltextLink, bool)
	}{
		{"osti", "https://www.osti.gov/api/v1/records?rows=10&doi=" + url.QueryEscape(doi), parseOSTI},
		{"openaire", "https://api.openaire.eu/search/publications?format=json&size=5&doi=" + url.QueryEscape(doi), parseOpenAIRE},
		{"semantic_scholar", "https://api.semanticscholar.org/graph/v1/paper/DOI:" + strings.ReplaceAll(url.PathEscape(doi), "%2F", "/") + "?fields=externalIds%2CopenAccessPdf", parsePublicSS},
	}
	type response struct {
		links  []antirobot.FulltextLink
		status string
	}
	results := make([]response, len(providers))
	var wg sync.WaitGroup
	for i, p := range providers {
		wg.Go(func() {
			b, status := readPublic(ctx, client, p.endpoint)
			if status != "" {
				results[i].status = status
				return
			}
			links, valid := p.decode(b, doi)
			switch {
			case !valid:
				results[i].status = "invalid_response"
			case len(links) == 0:
				results[i].status = "empty"
			default:
				results[i] = response{links, "hit"}
			}
		})
	}
	wg.Wait()
	var links []antirobot.FulltextLink
	states := make(map[string]string, len(providers))
	for i, r := range results {
		states[providers[i].name] = r.status
		for _, l := range r.links {
			links = antirobot.AddFulltext(links, l)
		}
	}
	return links, states
}

func readPublic(ctx context.Context, client *http.Client, endpoint string) ([]byte, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "invalid_request"
	}
	req.Header.Set("User-Agent", "websearch/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := academicRequest(client, req, "public")
	if err != nil {
		return nil, publicError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && req.URL.Hostname() == "api.semanticscholar.org" {
		return nil, "empty"
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "http_" + strconv.Itoa(resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, publicBodyLimit+1))
	if err != nil {
		return nil, publicError(err)
	}
	if len(b) > publicBodyLimit {
		return nil, "oversize"
	}
	return b, ""
}

func publicError(err error) string {
	var cd *apiCooldown
	if errors.As(err, &cd) {
		return "cooldown_" + strconv.Itoa(cd.code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	return "network_error"
}

func publicLink(links []antirobot.FulltextLink, source, raw, kind string) []antirobot.FulltextLink {
	if len(links) >= 12 {
		return links
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return links
	}
	switch strings.ToLower(u.Hostname()) {
	case "doi.org", "dx.doi.org", "www.doi.org":
		return links
	}
	path := strings.ToLower(u.Path)
	if strings.HasSuffix(path, ".pdf") || strings.HasSuffix(path, "/_pdf") {
		kind = "pdf"
	}
	return antirobot.AddFulltext(links, antirobot.FulltextLink{URL: raw, Source: source, Kind: kind})
}

func parsePublicSS(b []byte, doi string) ([]antirobot.FulltextLink, bool) {
	var p ssPaper
	if json.Unmarshal(b, &p) != nil || p.PaperID == "" {
		return nil, false
	}
	if antirobot.NormalizeDOI(p.ExternalIDs.DOI) != doi || p.OpenAccess == nil {
		return nil, true
	}
	return publicLink(nil, "semantic_scholar", p.OpenAccess.URL, "pdf"), true
}

func parseOSTI(b []byte, doi string) ([]antirobot.FulltextLink, bool) {
	var records []struct {
		DOI   string
		Links []struct{ Rel, Href string }
	}
	if json.Unmarshal(b, &records) != nil || records == nil {
		return nil, false
	}
	var out []antirobot.FulltextLink
	for _, r := range records {
		if antirobot.NormalizeDOI(r.DOI) != doi {
			continue
		}
		for _, l := range r.Links {
			if l.Rel == "fulltext" {
				out = publicLink(out, "osti", l.Href, "text")
			}
		}
	}
	return out, true
}

// OpenAIRE's XML-to-JSON representation switches between a single object
// and an array. Non-DOI identifiers (e.g. PMID) may contain JSON numbers.
type aireList[T any] []T

func (a *aireList[T]) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '{' {
		var item T
		if err := json.Unmarshal(b, &item); err != nil {
			return err
		}
		*a = []T{item}
		return nil
	}
	return json.Unmarshal(b, (*[]T)(a))
}

type aireIDs = aireList[struct {
	Class string `json:"@classid"`
	Value any    `json:"$"`
}]

func aireMatch(ids aireIDs, doi string, allowMissing bool) bool {
	for _, id := range ids {
		if id.Class == "doi" {
			allowMissing = false
			if s, ok := id.Value.(string); ok && antirobot.NormalizeDOI(s) == doi {
				return true
			}
		}
	}
	return allowMissing
}

type aireURL struct {
	Value string `json:"$"`
}
type aireInstance struct {
	Access struct {
		Class string `json:"@classid"`
	} `json:"accessright"`
	PID         aireIDs
	URL         aireList[aireURL]
	WebResource aireList[struct{ URL aireList[aireURL] }]
}
type aireRecord struct {
	PID      aireIDs
	Children struct{ Instance aireList[aireInstance] }
}

func parseOpenAIRE(b []byte, doi string) ([]antirobot.FulltextLink, bool) {
	var data struct {
		Response struct {
			Header struct {
				Total struct {
					Value *int `json:"$"`
				}
			}
			Results struct {
				Result aireList[struct {
					Metadata struct {
						Entity struct {
							Result aireRecord `json:"oaf:result"`
						} `json:"oaf:entity"`
					}
				}]
			}
		}
	}
	if json.Unmarshal(b, &data) != nil {
		return nil, false
	}
	entries := data.Response.Results.Result
	if len(entries) == 0 {
		total := data.Response.Header.Total.Value
		return nil, total != nil && *total == 0
	}
	var out []antirobot.FulltextLink
	for _, e := range entries {
		r := e.Metadata.Entity.Result
		if !aireMatch(r.PID, doi, false) {
			continue
		}
		for _, instance := range r.Children.Instance {
			if instance.Access.Class != "OPEN" || !aireMatch(instance.PID, doi, true) {
				continue
			}
			urls := instance.URL
			for _, w := range instance.WebResource {
				urls = append(urls, w.URL...)
			}
			for _, u := range urls {
				out = publicLink(out, "openaire", u.Value, "landing")
			}
		}
	}
	return out, true
}
