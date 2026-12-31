package academic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"websearch/pkg/admission"
	"websearch/pkg/antirobot"
)

func TestBackoffSharedAcrossQueryAndDOI(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/crossref/") {
			fmt.Fprint(w, `{"message":{"title":["Found"],"DOI":"10.1234/test"}}`)
			return
		}
		hits.Add(1)
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	oldA, oldC, oldL := openalexAPI, crossrefPath, lookupClient
	openalexAPI, crossrefPath, lookupClient = srv.URL, srv.URL+"/crossref", srv.Client()
	t.Cleanup(func() { openalexAPI, crossrefPath, lookupClient = oldA, oldC, oldL })
	engine := NewOpenAlex(antirobot.OpenAlexOpts{}, srv.Client())
	if _, err := engine.Search("book", 1, antirobot.TimeRangeNone); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("first response: %v", err)
	}
	found, failed := LookupDOI(t.Context(), "10.1234/test", antirobot.CrossrefOpts{Enabled: true}, antirobot.OpenAlexOpts{Enabled: true})
	if len(found) != 1 || failed["openalex"] == nil || !strings.Contains(failed["openalex"].Error(), "retry_after=90") || hits.Load() != 1 {
		t.Fatalf("results=%d failures=%v hits=%d", len(found), failed, hits.Load())
	}
}

func TestBackoffPublicConcurrent(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", time.Now().Add(45*time.Second).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	var wg sync.WaitGroup
	var cold atomic.Int32
	for range 12 {
		wg.Go(func() {
			_, status := readPublic(t.Context(), server.Client(), server.URL)
			switch status {
			case "http_503":
			case "cooldown_503":
				cold.Add(1)
			default:
				t.Errorf("bad status: %s", status)
			}
		})
	}
	wg.Wait()
	if hits.Load() != 1 || cold.Load() != 11 {
		t.Fatalf("sent=%d skipped=%d", hits.Load(), cold.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, status := readPublic(ctx, server.Client(), server.URL); status != "canceled" {
		t.Fatal(status)
	}
	if _, status := readPublic(admission.WithDiagnostic(t.Context()), server.Client(), server.URL); status != "http_503" {
		t.Fatal(status)
	}
	if _, status := readPublic(t.Context(), server.Client(), server.URL); status != "cooldown_503" {
		t.Fatal(status)
	}
}

func TestBackoffRecoveryAndCancellation(t *testing.T) {
	var g = apiGate{turn: make(chan struct{}, 1)}
	status := 503
	client := &http.Client{Transport: publicRoundTrip(func(req *http.Request) (*http.Response, error) {
		resp := publicResponse(status, "")
		resp.Header = http.Header{"Retry-After": []string{time.Now().Add(2 * time.Minute).UTC().Format(http.TimeFormat)}}
		return resp, nil
	})}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api.example.org", nil)
	call := func() {
		resp, err := g.do(client, req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	call()
	if time.Until(g.until) < 110*time.Second {
		t.Fatalf("server deadline lost: %v", g.until)
	}
	g.until = time.Now().Add(-time.Second)
	status = 200
	call()
	if g.delay != 0 {
		t.Fatalf("successful probe did not reset backoff: %v", g.delay)
	}
	g.turn <- struct{}{}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	resp, err := g.do(client, req.WithContext(ctx))
	if resp != nil {
		resp.Body.Close()
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queued request ignored deadline: %v", err)
	}
	<-g.turn
}
