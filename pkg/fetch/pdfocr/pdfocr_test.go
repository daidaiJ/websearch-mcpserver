package pdfocr

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeProvider struct {
	name       string
	available  bool
	file       bool
	url        bool
	reason     string
	fileErr    error
	urlErr     error
	fileCalls  int
	urlCalls   int
	result     *Result
	quotaState QuotaStatus
}

func (p *fakeProvider) Name() string    { return p.name }
func (p *fakeProvider) Available() bool { return p.available }
func (p *fakeProvider) SupportsFile() bool {
	return p.file
}
func (p *fakeProvider) SupportsURL() bool { return p.url }

func (p *fakeProvider) Status() Status {
	return Status{Name: p.name, Available: p.available, Reason: p.reason, SupportsFile: p.file, SupportsURL: p.url}
}

func (p *fakeProvider) ParseFile(ctx context.Context, path string, pages []int, maxPages int) (*Result, error) {
	p.fileCalls++
	if p.fileErr != nil {
		return nil, p.fileErr
	}
	return p.result, nil
}

func (p *fakeProvider) ParseURL(ctx context.Context, rawURL string, pages []int, maxPages int) (*Result, error) {
	p.urlCalls++
	if p.urlErr != nil {
		return nil, p.urlErr
	}
	return p.result, nil
}

func TestManagerFallsBackInOrder(t *testing.T) {
	first := &fakeProvider{name: "first", available: true, file: true, fileErr: errors.New("boom")}
	second := &fakeProvider{name: "second", available: true, file: true, result: &Result{Markdown: "# ok", Engine: "second-ocr"}}
	mgr := NewManager(first, second)
	result, err := mgr.ParseFile(context.Background(), "x.pdf", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.Engine != "second-ocr" || first.fileCalls != 1 || second.fileCalls != 1 {
		t.Fatalf("result=%+v first=%d second=%d", result, first.fileCalls, second.fileCalls)
	}
}

func TestManagerSkipsUnavailableAndExhausted(t *testing.T) {
	skipped := &fakeProvider{name: "llamaparse", available: false, file: true, reason: "monthly quota exhausted (used 10000/10000)"}
	ok := &fakeProvider{name: "mineru", available: true, file: true, result: &Result{Markdown: "# ok", Engine: "mineru-ocr"}}
	mgr := NewManager(skipped, ok)
	if !mgr.AvailableFile() {
		t.Fatal("manager should report an available file provider")
	}
	if _, err := mgr.ParseFile(context.Background(), "x.pdf", nil, 0); err != nil {
		t.Fatal(err)
	}
	if skipped.fileCalls != 0 {
		t.Fatalf("unavailable provider was called %d times", skipped.fileCalls)
	}

	only := NewManager(skipped)
	_, err := only.ParseFile(context.Background(), "x.pdf", nil, 0)
	if !errors.Is(err, ErrNoProvider) || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error chain = %v", err)
	}
	if !strings.Contains(err.Error(), "monthly quota exhausted") {
		t.Fatalf("skip reason lost: %v", err)
	}
	if only.AvailableFile() {
		t.Fatal("no provider should be available")
	}
}

func TestManagerRemoteOnlyProviders(t *testing.T) {
	localOnly := &fakeProvider{name: "local", available: true, file: true, result: &Result{Markdown: "local"}}
	remoteOnly := &fakeProvider{name: "remote", available: true, url: true, result: &Result{Markdown: "remote"}}
	mgr := NewManager(localOnly, remoteOnly)
	result, err := mgr.ParseURL(context.Background(), "https://example.com/a.pdf", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.Markdown != "remote" || localOnly.urlCalls != 0 || remoteOnly.urlCalls != 1 {
		t.Fatalf("remote routing failed: result=%+v local=%d remote=%d", result, localOnly.urlCalls, remoteOnly.urlCalls)
	}
	if !mgr.AvailableURL() {
		t.Fatal("manager should report an available URL provider")
	}
}

func TestManagerCoolsDownRateLimitedProvider(t *testing.T) {
	first := &fakeProvider{name: "llamaparse", available: true, file: true, fileErr: fmt.Errorf("%w: HTTP 429", ErrRateLimited)}
	second := &fakeProvider{name: "mineru", available: true, file: true, result: &Result{Markdown: "# ok", Engine: "mineru-ocr"}}
	mgr := NewManager(first, second)

	if _, err := mgr.ParseFile(context.Background(), "x.pdf", nil, 0); err != nil {
		t.Fatal(err)
	}
	if first.fileCalls != 1 {
		t.Fatalf("first provider calls = %d, want 1", first.fileCalls)
	}
	if _, err := mgr.ParseFile(context.Background(), "x.pdf", nil, 0); err != nil {
		t.Fatal(err)
	}
	if first.fileCalls != 1 {
		t.Fatalf("rate-limited provider was retried during cooldown: calls = %d", first.fileCalls)
	}
	statuses := mgr.Status()
	if len(statuses) != 2 || statuses[0].Available || statuses[0].CooldownUntil.IsZero() {
		t.Fatalf("cooldown status = %+v", statuses)
	}
	if statuses[0].CooldownUntil.Before(time.Now()) {
		t.Fatalf("cooldown already expired: %+v", statuses[0])
	}
}

func TestManagerHonorsCanceledContext(t *testing.T) {
	provider := &fakeProvider{name: "p", available: true, file: true}
	mgr := NewManager(provider)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := mgr.ParseFile(ctx, "x.pdf", nil, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if provider.fileCalls != 0 {
		t.Fatalf("provider called after cancellation: %d", provider.fileCalls)
	}
}

func TestManagerNoProviders(t *testing.T) {
	mgr := NewManager(nil)
	if mgr.AvailableFile() || mgr.AvailableURL() {
		t.Fatal("empty manager reported availability")
	}
	if _, err := mgr.ParseFile(context.Background(), "x.pdf", nil, 0); !errors.Is(err, ErrNoProvider) {
		t.Fatalf("err = %v", err)
	}
}
