package llamaparse

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"websearch/pkg/fetch/pdfocr"
)

func newTestClient(t *testing.T, handler http.Handler, maxWait time.Duration) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client := New(Config{
		Token:          "test-token",
		Tier:           "cost_effective",
		Version:        "latest",
		BaseURL:        srv.URL,
		RequestTimeout: 2 * time.Second,
		PollInterval:   time.Millisecond,
		MaxWait:        maxWait,
	})
	return client, srv
}

func writeTempPDF(t *testing.T, size int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "doc.pdf")
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProviderParseFileSettlesActualCredits(t *testing.T) {
	var uploadCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/parse/upload", func(w http.ResponseWriter, r *http.Request) {
		uploadCalls.Add(1)
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart parse: %v", err)
		}
		if got := r.FormValue("configuration"); !strings.Contains(got, `"tier":"cost_effective"`) || !strings.Contains(got, `"target_pages":"1-3"`) {
			t.Errorf("configuration = %s", got)
		}
		fmt.Fprint(w, `{"id":"job-1","status":"PENDING"}`)
	})
	mux.HandleFunc("/api/v2/parse/job-1", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("expand"); got != "markdown,usage" {
			t.Errorf("expand = %q", got)
		}
		fmt.Fprint(w, `{"job":{"id":"job-1","status":"COMPLETED","usage":{"credits":9}},"markdown":{"pages":[{"markdown":"# A"},{"markdown":"## B"}]}}`)
	})
	client, _ := newTestClient(t, mux, time.Second)
	quota := pdfocr.NewMonthlyQuota(100, "")
	provider := NewProvider(client, quota, 3, 0, true)

	result, err := provider.ParseFile(context.Background(), writeTempPDF(t, 1024), []int{1, 2, 3}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.Engine != "llamaparse-ocr" || result.Pages != 2 || !strings.Contains(result.Markdown, "## B") {
		t.Fatalf("result = %+v", result)
	}
	if snap := quota.Snapshot(); snap.Used != 9 {
		t.Fatalf("quota used = %d, want 9", snap.Used)
	}
	if uploadCalls.Load() != 1 {
		t.Fatalf("upload calls = %d", uploadCalls.Load())
	}
}

func TestProviderLocalQuotaSkipsUpstream(t *testing.T) {
	var calls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{}`)
	})
	client, _ := newTestClient(t, mux, time.Second)
	quota := pdfocr.NewMonthlyQuota(5, "")
	provider := NewProvider(client, quota, 3, 0, true)

	_, err := provider.ParseFile(context.Background(), writeTempPDF(t, 1024), []int{1, 2, 3}, 0)
	if !errors.Is(err, pdfocr.ErrQuotaExhausted) {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("upstream was called %d times despite local quota exhaustion", calls.Load())
	}
	if snap := quota.Snapshot(); snap.Used != 0 {
		t.Fatalf("failed reservation changed the ledger: %+v", snap)
	}
}

func TestProviderMarksQuotaExhaustedOn402(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/parse/upload", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		fmt.Fprint(w, `{"detail":"insufficient credits"}`)
	})
	client, _ := newTestClient(t, mux, time.Second)
	quota := pdfocr.NewMonthlyQuota(1000, "")
	provider := NewProvider(client, quota, 3, 0, true)

	_, err := provider.ParseFile(context.Background(), writeTempPDF(t, 1024), []int{1}, 0)
	if !errors.Is(err, ErrQuotaExhausted) || !errors.Is(err, pdfocr.ErrQuotaExhausted) {
		t.Fatalf("err = %v", err)
	}
	if snap := quota.Snapshot(); !snap.Exhausted {
		t.Fatalf("local ledger not marked exhausted: %+v", snap)
	}
	if provider.Available() {
		t.Fatal("provider should be unavailable after upstream quota exhaustion")
	}
}

func TestClientClassifiesRateLimitAndSize(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/parse/upload", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"detail":"too many requests"}`)
	})
	client, _ := newTestClient(t, mux, time.Second)
	_, err := client.ParseFile(context.Background(), writeTempPDF(t, 2*1024*1024), nil, 0)
	if !errors.Is(err, ErrRateLimited) || !strings.Contains(err.Error(), "Retry-After=30") {
		t.Fatalf("rate limit error = %v", err)
	}

	mux2 := http.NewServeMux()
	mux2.HandleFunc("/api/v2/parse/upload", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		fmt.Fprint(w, `{"detail":"file too large"}`)
	})
	client2, _ := newTestClient(t, mux2, time.Second)
	_, err = client2.ParseFile(context.Background(), writeTempPDF(t, 2*1024*1024), nil, 0)
	if !errors.Is(err, ErrFileTooLarge) || !strings.Contains(err.Error(), "2.0 MB") {
		t.Fatalf("size error = %v", err)
	}
}

func TestClientClassifiesAuth(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/parse/upload", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"detail":"bad token"}`)
	})
	client, _ := newTestClient(t, mux, time.Second)
	_, err := client.ParseFile(context.Background(), writeTempPDF(t, 16), nil, 0)
	if !errors.Is(err, ErrAuth) || !strings.Contains(err.Error(), "cloud.llamaindex.ai") {
		t.Fatalf("err = %v", err)
	}
	if !client.Disabled() {
		t.Fatal("client should be disabled after an auth failure")
	}
}

func TestClientJobFailedQuotaAttribution(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/parse/upload", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"job-quota"}`)
	})
	mux.HandleFunc("/api/v2/parse/job-quota", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"job":{"id":"job-quota","status":"FAILED","error_message":"Insufficient credits for this job"}}`)
	})
	client, _ := newTestClient(t, mux, time.Second)
	_, err := client.ParseFile(context.Background(), writeTempPDF(t, 16), nil, 0)
	if !errors.Is(err, ErrQuotaExhausted) {
		t.Fatalf("err = %v", err)
	}
}

func TestClientJobTimeoutAttribution(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/parse/upload", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"job-slow"}`)
	})
	mux.HandleFunc("/api/v2/parse/job-slow", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"job":{"id":"job-slow","status":"PROCESSING"}}`)
	})
	client, _ := newTestClient(t, mux, 30*time.Millisecond)
	_, err := client.ParseFile(context.Background(), writeTempPDF(t, 16), nil, 0)
	if !errors.Is(err, ErrJobTimeout) || !strings.Contains(err.Error(), "server-side") && !strings.Contains(err.Error(), "服务端") {
		t.Fatalf("job timeout error = %v", err)
	}
}

type fakeTimeoutError struct{}

func (fakeTimeoutError) Error() string   { return "i/o timeout" }
func (fakeTimeoutError) Timeout() bool   { return true }
func (fakeTimeoutError) Temporary() bool { return true }

func TestUploadErrorAttribution(t *testing.T) {
	client := New(Config{Token: "t", RequestTimeout: 90 * time.Second})
	var netErr fakeTimeoutError
	err := client.uploadError(context.Background(), netErr, 3*1024*1024)
	if !errors.Is(err, ErrUploadTimeout) || !strings.Contains(err.Error(), "3.0 MB") {
		t.Fatalf("timeout attribution = %v", err)
	}
	err = client.uploadError(context.Background(), errors.New("connection reset"), 3*1024*1024)
	if !errors.Is(err, ErrUploadFailed) || !strings.Contains(err.Error(), "3.0 MB") {
		t.Fatalf("upload attribution = %v", err)
	}
}

func TestBuildPageRanges(t *testing.T) {
	if got := buildPageRanges(nil, 0); got != nil {
		t.Fatalf("empty ranges = %+v", got)
	}
	if got := buildPageRanges([]int{1, 2, 3, 5, 7, 8}, 0); got == nil || got.TargetPages != "1-3,5,7-8" {
		t.Fatalf("target pages = %+v", got)
	}
	if got := buildPageRanges(nil, 20); got == nil || got.MaxPages != 20 || got.TargetPages != "" {
		t.Fatalf("max pages = %+v", got)
	}
}

func TestParseCompletedPrefersFullMarkdown(t *testing.T) {
	var body pollResponse
	body.MarkdownFull = "# full"
	body.Markdown.Pages = []struct {
		PageNumber int    `json:"page_number"`
		Markdown   string `json:"markdown"`
	}{{Markdown: "# page"}}
	result, err := parseCompleted(body)
	if err != nil {
		t.Fatal(err)
	}
	if result.Markdown != "# full" {
		t.Fatalf("markdown = %q", result.Markdown)
	}
}
