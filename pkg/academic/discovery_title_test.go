package academic

import (
	"context"
	"net/http"
	"os"
	"testing"
)

func TestTitleDiscovery(t *testing.T) {
	client := &http.Client{Transport: publicRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("title") == "" || r.Header.Get("Authorization") != "" {
			t.Error("missing title or unexpected credentials")
		}
		switch r.URL.Hostname() {
		case "www.osti.gov":
			return publicResponse(200, `[
    {"title":"Thermoacoustic engines","doi":"10.1111/wrong","authors":["Swift, G."],"publication_date":"1988","links":[{"rel":"fulltext","href":"https://example.com/wrong.pdf"}]},
    {"title":"Thermoacoustic engines and refrigerators","authors":["Swift, G."],"publication_date":"1988","links":[{"rel":"fulltext","href":"https://example.com/other.pdf"}]},
    {"title":"Thermoacoustic engines","authors":["Smith, G."],"publication_date":"1988","links":[{"rel":"fulltext","href":"https://example.com/smith.pdf"}]},
    {"title":"Thermoacoustic engines","authors":["Swift, G."],"publication_date":"1996","links":[{"rel":"fulltext","href":"https://example.com/later.pdf"}]},
    {"title":"Thermo-acoustic engines.","authors":["Swift, G. W. [LANL]"],"publication_date":"1988-10-01T00:00:00Z","links":[{"rel":"fulltext","href":"https://www.osti.gov/servlets/purl/1"}]}
   ]`), nil
		case "api.openaire.eu":
			return publicResponse(200, `{"response":{"results":{"result":{"metadata":{"oaf:entity":{"oaf:result":{
   "title":{"$":"Thermoacoustic engines"},"creator":{"@surname":"Swift"},"dateofacceptance":{"$":"1988-10-01"},
   "children":{"instance":[
    {"accessright":{"@classid":"OPEN"},"url":{"$":"https://archive.org/ok.pdf"}},
    {"accessright":{"@classid":"CLOSED"},"url":{"$":"https://archive.org/closed.pdf"}},
    {"accessright":{"@classid":"OPEN"},"pid":{"@classid":"doi","$":"10.5555/wrong"},"url":{"$":"https://archive.org/notmine.pdf"}}
   ]}}}}}}}}`), nil
		}
		t.Errorf("unexpected destination %s", r.URL)
		return publicResponse(500, ""), nil
	})}
	doi := "10.1121/1.396617"
	links, s := discoverTitle(t.Context(), client, doi, "Thermoacoustic engines", "G. W. Swift, Another Name", "1988-10-01")
	if len(links) != 2 || links[0].URL != "https://www.osti.gov/servlets/purl/1" || links[1].URL != "https://archive.org/ok.pdf" {
		t.Fatalf("%v %v", links, s)
	}
}
func TestTitleDiscoveryNoDOI(t *testing.T) {
	q := titleIdentity{"", titleKey("Thermoacoustic engines"), "swift", "1988"}
	if !q.matches("Thermo-acoustic engines", "Swift, G.", "1988-01-01", "") || q.matches("Thermoacoustic engines", "Smith, G.", "1988", "") || q.matches("Thermoacoustic engines", "Swift, G.", "1996", "") {
		t.Fatal("unreliable metadata identity")
	}
}
func TestTitleDiscoveryMissingIdentity(t *testing.T) {
	for _, q := range [][]string{{"", "", "G. Swift", "1988"}, {"", "Thermoacoustic engines", "", "1988"}, {"", "Thermoacoustic engines", "Swift", "not set"}} {
		if links, s := discoverTitle(context.Background(), nil, q[0], q[1], q[2], q[3]); len(links) != 0 || s["title"] != "insufficient_metadata" {
			t.Fatal(links, s)
		}
	}
}
func TestTitleDiscoveryLive(t *testing.T) {
	if testing.Short() || os.Getenv("WEBSEARCH_TEST_TITLE_LIVE") != "1" {
		t.Skip("opt-in public repositories")
	}
	for _, q := range [][]string{
		{"10.1121/1.396617", "Thermoacoustic engines", "G. W. Swift", "1988"},
		{"10.1121/1.429343", "A thermoacoustic-Stirling heat engine: Detailed study", "S. Backhaus, G. W. Swift", "2000"},
		{"10.1007/978-1-4615-5869-9_45", "DC Gas Flows in Stirling and Pulse Tube Cryocoolers", "D. Gedeon", "1997"},
		{"10.1017/jfm.2025.10362", "Vortical interactions in turbulent thermoacoustic systems", "Ankit Sahay", "2025"},
		{"", "Thermoacoustic engines and refrigerators", "G. Swift", "1996"},
	} {
		links, status := DiscoverTitle(t.Context(), q[0], q[1], q[2], q[3])
		t.Log(q[1], links, status)
		if q[0] == "" && status["osti_title"] != "hit" {
			t.Error("expected OSTI title-only report")
		}
	}
}
