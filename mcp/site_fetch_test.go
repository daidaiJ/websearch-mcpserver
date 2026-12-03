package mcpserver

import (
	"context"
	"strings"
	"testing"
)

func TestFetchPageContentUsesSpecialist(t *testing.T) {
	oldLookup := lookupHost
	lookupHost = func(string) ([]string, error) { return []string{"93.184.216.34"}, nil }
	t.Cleanup(func() { lookupHost = oldLookup })

	oldSpecialist := siteFetchSpecialist
	called := false
	siteFetchSpecialist = func(_ context.Context, rawURL string) (string, string, bool, error) {
		called = true
		if !strings.Contains(rawURL, "stackoverflow.com") {
			t.Fatalf("unexpected specialist URL: %s", rawURL)
		}
		return "SPECIALIST BODY", "stackexchange_api", true, nil
	}
	t.Cleanup(func() { siteFetchSpecialist = oldSpecialist })

	page, err := fetchPageContent(context.Background(), "https://stackoverflow.com/questions/12345/how-to-test")
	if err != nil {
		t.Fatal(err)
	}
	if !called || page.text != "SPECIALIST BODY" {
		t.Fatalf("fetch_top_n did not use the specialist path: called=%v text=%q", called, page.text)
	}
}
