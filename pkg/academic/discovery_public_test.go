package academic

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type publicRoundTrip func(*http.Request) (*http.Response, error)

func (f publicRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func publicResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}
func TestDiscoveryPublic(t *testing.T) {
	client := &http.Client{Transport: publicRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.URL.Scheme != "https" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		switch r.URL.Hostname() {
		case "www.osti.gov":
			return publicResponse(200, `[{"doi":"10.1234/other","links":[{"rel":"fulltext","href":"https://wrong.test/f"}]},{"doi":"10.1234/ABC","links":[{"rel":"citation","href":"https://citation.test/c"},{"rel":"fulltext","href":"https://www.osti.gov/servlets/purl/1"}]}]`), nil
		case "api.openaire.eu":
			return publicResponse(200, `{"response":{"results":{"result":[{"metadata":{"oaf:entity":{"oaf:result":{"pid":[{"@classid":"pmid","$":123},{"@classid":"doi","$":"10.1234/abc"}],"children":{"instance":[
 {"accessright":{"@classid":"CLOSED"},"url":{"$":"https://closed.example/a.pdf"}},
 {"accessright":{"@classid":"OPEN"},"pid":{"@classid":"doi","$":"10.1234/other"},"url":{"$":"https://wrong.test/f.pdf"}},
 {"accessright":{"@classid":"OPEN"},"url":{"$":"https://doi.org/10.1234/abc"},"webresource":{"url":{"$":"https://example.org/article/_pdf"}}}
 ]}}}}}]}}}`), nil
		case "api.semanticscholar.org":
			return publicResponse(200, `{"paperId":"1","externalIds":{"DOI":"10.1234/ABC"},"openAccessPdf":{"url":"https://example.org/article/_pdf"}}`), nil
		}
		t.Errorf("unexpected endpoint %s", r.URL)
		return publicResponse(403, ""), nil
	})}
	links, s := discoverPublic(context.Background(), "https://doi.org/10.1234/ABC", client)
	if len(links) != 2 || links[0].Source != "osti" || links[1].Kind != "pdf" || links[1].Source != "openaire" || s["semantic_scholar"] != "hit" || s["openaire"] != "hit" || s["osti"] != "hit" {
		t.Fatalf("links=%v status=%v", links, s)
	}
}
func TestDiscoveryPublicFailures(t *testing.T) {
	client := &http.Client{Transport: publicRoundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Hostname() {
		case "www.osti.gov":
			return publicResponse(200, strings.Repeat(" ", publicBodyLimit+1)), nil
		case "api.openaire.eu":
			return publicResponse(200, `{"response":{"header":{"total":{"$":0}},"results":null}}`), nil
		default:
			return publicResponse(429, ""), nil
		}
	})}
	links, s := discoverPublic(context.Background(), "10.1234/test", client)
	if len(links) != 0 || s["semantic_scholar"] != "http_429" || s["openaire"] != "empty" || s["osti"] != "oversize" {
		t.Fatal(links, s)
	}
	if _, s := discoverPublic(context.Background(), "title 10.1234/test", client); s["public"] != "invalid_doi" {
		t.Fatal(s)
	}
	if links, valid := parsePublicSS([]byte(`{"paperId":"1","externalIds":{"DOI":"10.1234/other"},"openAccessPdf":{"url":"https://wrong.test/f.pdf"}}`), "10.1234/test"); !valid || len(links) != 0 {
		t.Fatal(links, valid)
	}
	if _, valid := parseOpenAIRE([]byte(`{"error":"busy"}`), "10.1234/test"); valid {
		t.Fatal("error classified as empty")
	}
}
func TestDiscoveryPublicDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	client := &http.Client{Transport: publicRoundTrip(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	_, s := discoverPublic(ctx, "10.1234/test", client)
	if len(s) != 3 {
		t.Fatal(s)
	}
	for _, v := range s {
		if v != "timeout" {
			t.Fatal(s)
		}
	}
}
func TestDiscoveryPublicLive(t *testing.T) {
	if os.Getenv("WEBSEARCH_DISCOVERY_LIVE") != "1" {
		t.Skip("explicit opt-in only")
	}
	for _, doi := range []string{"10.2221/jcsj.43.543", "10.1017/jfm.2025.10362"} {
		links, states := DiscoverPublic(context.Background(), doi)
		t.Log(doi, links, states)
		if len(links) == 0 {
			t.Error("no public location:", doi)
		}
	}
}
