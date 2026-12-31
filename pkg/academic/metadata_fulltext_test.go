package academic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"websearch/pkg/antirobot"
)

func TestOpenAlexSecondaryRepository(t *testing.T) {
	r, err := (&openalexEngine{}).parse([]byte(`{"results":[{"title":"Study","open_access":{"is_oa":true,"oa_url":"https://archive.org/record"},"locations":[{"landing_page_url":"https://archive.org/record"},{"pdf_url":"https://archive.org/version.pdf"}]},{"title":"Page only","open_access":{"is_oa":true,"oa_url":"https://archive.org/page"}}]}`))
	if err != nil || len(r.Results) != 2 {
		t.Fatalf("parse: %+v %v", r, err)
	}
	if r.Results[0].PDFURL != "https://archive.org/version.pdf" || r.Results[1].PDFURL != "" {
		t.Fatalf("wrong PDFs: %q and %q", r.Results[0].PDFURL, r.Results[1].PDFURL)
	}
}

func TestUnpaywallSecondaryRepository(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"is_oa":true,"best_oa_location":{"url_for_landing_page":"https://archive.org/page"},"oa_locations":[{"url_for_pdf":"https://archive.org/article.pdf"}]}`)
	}))
	defer srv.Close()
	old, client := unpaywallAPI, lookupClient
	unpaywallAPI, lookupClient = srv.URL, srv.Client()
	t.Cleanup(func() { unpaywallAPI, lookupClient = old, client })
	got, err := UnpaywallPDF(context.Background(), "10.1234/work", "test@example.org")
	if err != nil || got != "https://archive.org/article.pdf" {
		t.Fatalf("secondary PDF: %q %v", got, err)
	}
}
func TestCrossrefFulltextExactDOI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"message":{"DOI":"10.1234/work","title":["Work"],"link":[
 {"URL":"https://publisher.org/article.pdf","content-type":"Application/PDF;version=1.7"},
 {"URL":"https://publisher.org/article.pdf","content-type":"application/pdf"},
 {"URL":"https://publisher.org/tdm.pdf","content-type":"application/pdf","intended-application":"text-mining"},
 {"URL":"https://publisher.org/manuscript","content-type":"text/html"},
 {"URL":"javascript:alert(1)","content-type":"application/pdf"}]}}`)
	}))
	defer srv.Close()
	old, client := crossrefPath, lookupClient
	crossrefPath, lookupClient = srv.URL, srv.Client()
	t.Cleanup(func() { crossrefPath, lookupClient = old, client })
	got, err := lookupCrossrefDOI(context.Background(), "10.1234/work")
	if err != nil || len(got) != 1 || got[0].PDFURL != "" || len(got[0].Fulltext) != 3 {
		t.Fatalf("crossref: %+v %v", got, err)
	}
	for i, want := range []string{"pdf", "tdm", "text"} {
		if link := got[0].Fulltext[i]; link.Kind != want || link.Source != "crossref" {
			t.Fatalf("candidate %d: %+v", i, link)
		}
	}
}

func TestOpenAlexLocationPrecedence(t *testing.T) {
	r, err := (&openalexEngine{}).parse([]byte(`{"results":[{"title":"Study",
 "primary_location":{"pdf_url":"https://published.org/_pdf"},
 "best_oa_location":{"pdf_url":"https://university.edu/published.pdf"},
 "locations":[{"pdf_url":"https://published.org/_pdf"},{"pdf_url":"https://archive.org/version.pdf"}]}]}`))
	if err != nil || len(r.Results) != 1 || r.Results[0].PDFURL != "https://published.org/_pdf" || len(r.Results[0].Fulltext) != 3 {
		t.Fatalf("priority/dedupe: %+v %v", r, err)
	}
}

func TestRecoverExactTitleWithThrottledPeer(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if r.URL.Query().Get("query.title") != "A sample article title" || r.URL.Query().Get("query") != "" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"message":{"items":[{"DOI":"10.1000/skip","title":["Different article"]},{"DOI":"10.1000/hit","title":["A sample article title"]}]}}`)
	}))
	defer srv.Close()
	old := crossrefPath
	crossrefPath = srv.URL
	defer func() { crossrefPath = old }()
	engines := []antirobot.Engine{NewCrossref(antirobot.CrossrefOpts{}, srv.Client())}
	results := []antirobot.SearchResponse{{Engine: "crossref", Results: []antirobot.Result{{Title: "Partial hit"}, {Title: "Previously hidden title in results"}}}, {Engine: "openalex"}}
	run := func(title string) { RecoverExactTitle(t.Context(), engines, results, title, 0) }
	run("A sample article title")
	if n != 0 {
		t.Fatal("unexpected traffic")
	}
	results[1].Error = "HTTP 429 cooldown"
	run("Previously hidden title in results")
	if n != 0 || results[0].Results[0].Title != "Previously hidden title in results" {
		t.Fatal("lost exact match")
	}
	run("A sample article title")
	if n != 1 || results[0].Results[0].DOI != "10.1000/hit" || len(results[0].Results) != 3 {
		t.Fatal(results)
	}
}
