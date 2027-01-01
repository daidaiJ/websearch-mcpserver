package academic

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"websearch/pkg/antirobot"
)

func TestRecoverExactTitleSkipsQueryWhenExactMatchExists(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
	}))
	defer srv.Close()
	old := crossrefPath
	crossrefPath = srv.URL
	defer func() { crossrefPath = old }()

	engines := []antirobot.Engine{NewCrossref(antirobot.CrossrefOpts{}, srv.Client())}
	results := []antirobot.SearchResponse{
		{Engine: "crossref", Results: []antirobot.Result{{Title: "Short title"}}},
		{Engine: "openalex", Error: "HTTP 429 cooldown"},
	}
	RecoverExactTitle(t.Context(), engines, results, "Short title", 0)
	if requests != 0 {
		t.Fatalf("unexpected extra crossref request: %d", requests)
	}
	if len(results[0].Results) != 1 || results[0].Results[0].Title != "Short title" {
		t.Fatalf("exact result lost: %+v", results[0].Results)
	}
}
