package mcpserver

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"websearch/pkg/config"
)

func TestProbeRemotePDFHeaderStopsAfterRangePrefix(t *testing.T) {
	initTestLogger()
	rangeSeen := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rangeSeen <- r.Header.Get("Range")
		w.Header().Set("Content-Type", "application/pdf")
		w.WriteHeader(http.StatusOK)
		header := append([]byte("%PDF-1.4"), bytes.Repeat([]byte(" "), 1016)...)
		_, _ = w.Write(header)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer proxy.Close()
	usePDFTestProxy(t, proxy.URL)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := probeRemotePDFHeader(ctx, "http://93.184.216.34/probe.pdf"); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got := <-rangeSeen; got != "bytes=0-1023" {
		t.Fatalf("Range header = %q", got)
	}
}

func TestProbeRemotePDFHeaderRejectsHTML(t *testing.T) {
	initTestLogger()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("<html>Login here <!-- %PDF-1.4 --></html>"))
	}))
	defer proxy.Close()
	usePDFTestProxy(t, proxy.URL)
	if err := probeRemotePDFHeader(context.Background(), "http://93.184.216.34/bogus.pdf"); err == nil || !strings.Contains(err.Error(), "HTML") {
		t.Fatalf("probe error = %v", err)
	}
}

func benchmarkPDFPayload(size int) []byte {
	data := make([]byte, size)
	copy(data, "%PDF-1.4\n")
	return data
}

func setupPDFBenchProxy(b *testing.B, endpoint string) {
	old := webfetchLazyCfg
	webfetchLazyCfg = &config.Config{Proxy: config.ProxyConfig{Enabled: true, Endpoint: endpoint}}
	b.Cleanup(func() { webfetchLazyCfg = old })
}

func benchmarkPDFStreamServer(b *testing.B, payload []byte) *httptest.Server {
	b.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.WriteHeader(http.StatusOK)
		for off := 0; off < len(payload); off += 16 << 10 {
			end := min(off+16<<10, len(payload))
			if _, err := w.Write(payload[off:end]); err != nil {
				return
			}
		}
	}))
	b.Cleanup(srv.Close)
	return srv
}

func BenchmarkProbeRemotePDFHeader(b *testing.B) {
	const target = "http://93.184.216.34/probe.pdf"
	payload := benchmarkPDFPayload(2 << 20)
	srv := benchmarkPDFStreamServer(b, payload)
	setupPDFBenchProxy(b, srv.URL)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := probeRemotePDFHeader(ctx, target); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDownloadRemotePDFFull(b *testing.B) {
	const target = "http://93.184.216.34/probe.pdf"
	payload := benchmarkPDFPayload(2 << 20)
	srv := benchmarkPDFStreamServer(b, payload)
	setupPDFBenchProxy(b, srv.URL)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		path, cleanup, err := downloadPDFWithLimit(ctx, target, int64(len(payload)))
		if err != nil {
			b.Fatal(err)
		}
		cleanup()
		_ = path
	}
}
