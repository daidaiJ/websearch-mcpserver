package academic

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"websearch/pkg/antirobot"
)

// DiscoverTitle searches for repository copies even when their records lack a DOI.
// No DOI-free match is accepted without an exact normalized title, first author
// surname and publication year. A location still requires PDF identity checks.
func DiscoverTitle(ctx context.Context, doi, title, authors, year string) ([]antirobot.FulltextLink, map[string]string) {
	return discoverTitle(ctx, lookupClient, doi, title, authors, year)
}

type titleIdentity struct{ doi, title, surname, year string }

func titleKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, norm.NFKD.String(html.UnescapeString(s)))
}
func titleYear(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 4 || s[:4] < "1500" || s[:4] > "2999" {
		return ""
	}
	for _, r := range s[:4] {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return s[:4]
}
func firstSurname(name string) string {
	// Target metadata uses "Given Family, ..."; OSTI uses "Family, Initials [affiliation]".
	name, _, _ = strings.Cut(name, "[")
	name, _, _ = strings.Cut(name, ",")
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	return titleKey(fields[len(fields)-1])
}
func (q titleIdentity) matches(title, author, year, doi string) bool {
	if titleKey(title) != q.title {
		return false
	}
	doi = antirobot.NormalizeDOI(doi)
	if doi != "" && q.doi != "" {
		return doi == q.doi
	}
	return q.surname != "" && q.year != "" && q.surname == firstSurname(author) && q.year == titleYear(year)
}
func discoverTitle(ctx context.Context, client *http.Client, doi, title, authors, year string) ([]antirobot.FulltextLink, map[string]string) {
	title = strings.TrimSpace(title)
	// Crossref formats a book chapter as "Book title (Chapter title)".
	if strings.HasPrefix(antirobot.NormalizeDOI(doi), "10.1007/978-") && strings.HasSuffix(title, ")") {
		if _, chapter, ok := strings.Cut(title, " ("); ok {
			title = strings.TrimSuffix(chapter, ")")
		}
	}
	q := titleIdentity{antirobot.NormalizeDOI(doi), titleKey(title), firstSurname(authors), titleYear(year)}
	if utf8.RuneCountInString(q.surname) < 2 {
		q.surname = ""
	}
	if utf8.RuneCountInString(q.title) < 6 || len(title) > 600 || q.doi == "" && (q.surname == "" || q.year == "") {
		return nil, map[string]string{"title": "insufficient_metadata"}
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	title = strings.Join(strings.Fields(strings.ReplaceAll(title, "\"", " ")), " ")
	type route struct {
		name, endpoint string
		parse          func([]byte) ([]antirobot.FulltextLink, bool)
		links          []antirobot.FulltextLink
		status         string
	}
	routes := []route{
		{name: "osti_title", endpoint: "https://www.osti.gov/api/v1/records?rows=35&title=" + url.QueryEscape("\""+title+"\""), parse: q.osti},
		{name: "openaire_title", endpoint: "https://api.openaire.eu/search/publications?format=json&size=12&title=" + url.QueryEscape(title), parse: q.openaire},
	}
	var wg sync.WaitGroup
	for i := range routes {
		r := &routes[i]
		wg.Go(func() {
			b, status := readPublic(ctx, client, r.endpoint)
			if status != "" {
				r.status = status
				return
			}
			var ok bool
			r.links, ok = r.parse(b)
			switch {
			case !ok:
				r.status = "invalid_response"
			case len(r.links) == 0:
				r.status = "empty"
			default:
				r.status = "hit"
			}
		})
	}
	wg.Wait()
	var out []antirobot.FulltextLink
	status := make(map[string]string)
	for _, r := range routes {
		status[r.name] = r.status
		for _, l := range r.links {
			out = antirobot.AddFulltext(out, l)
		}
	}
	return out, status
}
func (q titleIdentity) osti(b []byte) ([]antirobot.FulltextLink, bool) {
	var records []struct {
		DOI, Title string
		Date       string `json:"publication_date"`
		Authors    []string
		Links      []struct{ Rel, Href string }
	}
	if json.Unmarshal(b, &records) != nil || records == nil {
		return nil, false
	}
	var out []antirobot.FulltextLink
	for _, r := range records {
		first := ""
		if len(r.Authors) > 0 {
			first = r.Authors[0]
		}
		if !q.matches(r.Title, first, r.Date, r.DOI) {
			continue
		}
		for _, l := range r.Links {
			if l.Rel == "fulltext" {
				out = publicLink(out, "osti_title", l.Href, "text")
			}
		}
	}
	return out, true
}

type titleAIRERecord struct {
	aireRecord
	Title   aireList[aireURL]
	Creator aireList[struct {
		Surname string `json:"@surname"`
		Value   string `json:"$"`
	}]
	Date aireURL `json:"dateofacceptance"`
}

func (q titleIdentity) openaire(b []byte) ([]antirobot.FulltextLink, bool) {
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
							Result titleAIRERecord `json:"oaf:result"`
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
		n := data.Response.Header.Total.Value
		return nil, n != nil && *n == 0
	}
	var out []antirobot.FulltextLink
	for _, entry := range entries {
		r := entry.Metadata.Entity.Result
		if len(r.Title) == 0 {
			continue
		}
		author := ""
		if len(r.Creator) > 0 {
			author = r.Creator[0].Surname
			if author == "" {
				author = r.Creator[0].Value
			}
		}
		doi, ok := q.oneDOI(r.PID)
		if !ok || !q.matches(r.Title[0].Value, author, r.Date.Value, doi) {
			continue
		}
		for _, inst := range r.Children.Instance {
			if inst.Access.Class != "OPEN" {
				continue
			}
			instDOI, valid := q.oneDOI(inst.PID)
			if !valid || doi != "" && instDOI != "" && doi != instDOI {
				continue
			}
			urls := inst.URL
			for _, w := range inst.WebResource {
				urls = append(urls, w.URL...)
			}
			for _, u := range urls {
				out = publicLink(out, "openaire_title", u.Value, "landing")
			}
		}
	}
	return out, true
}
func (q titleIdentity) oneDOI(ids aireIDs) (string, bool) {
	var doi string
	for _, id := range ids {
		if id.Class != "doi" {
			continue
		}
		raw, _ := id.Value.(string)
		d := antirobot.NormalizeDOI(raw)
		if d == "" || q.doi != "" && q.doi != d || doi != "" && doi != d {
			return "", false
		}
		doi = d
	}
	return doi, true
}
