package academic

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBackoffCapsOversizedRetryAfter(t *testing.T) {
	g := apiGate{turn: make(chan struct{}, 1)}
	client := &http.Client{Transport: publicRoundTrip(func(req *http.Request) (*http.Response, error) {
		resp := publicResponse(http.StatusTooManyRequests, "")
		resp.Header = http.Header{"Retry-After": []string{"86400"}}
		return resp, nil
	})}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api.example.org", nil)
	resp, err := g.do(client, req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if left := time.Until(g.until); left > apiRetryAfterMax+time.Second || left < apiRetryAfterMax-2*time.Second {
		t.Fatalf("cooldown left = %v, want capped %v", left, apiRetryAfterMax)
	}
	resp, err = g.do(client, req)
	if resp != nil {
		resp.Body.Close()
	}
	var cd *apiCooldown
	if !errors.As(err, &cd) || cd.code != http.StatusTooManyRequests || cd.left > apiRetryAfterMax+time.Second || !strings.Contains(err.Error(), "retry_after=") {
		t.Fatalf("second call error = %v", err)
	}
}

func TestBackoffUnpaywall(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	oldAPI, oldClient := unpaywallAPI, lookupClient
	unpaywallAPI, lookupClient = server.URL, server.Client()
	t.Cleanup(func() { unpaywallAPI, lookupClient = oldAPI, oldClient })

	if _, err := UnpaywallFulltext(t.Context(), "10.1234/test", "test@example.org"); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("first call error = %v", err)
	}
	_, err := UnpaywallFulltext(t.Context(), "10.1234/test", "test@example.org")
	if err == nil || !strings.Contains(err.Error(), "cooldown") || hits.Load() != 1 {
		t.Fatalf("second call error = %v hits = %d", err, hits.Load())
	}
}
