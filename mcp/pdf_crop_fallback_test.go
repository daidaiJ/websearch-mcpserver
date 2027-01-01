package mcpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"websearch/pkg/config"
	"websearch/pkg/fetch/mineru"
	"websearch/pkg/fetch/webfetch"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestPDFCropFailureFallsBackToBoundedText(t *testing.T) {
	initTestLogger()
	data := syntheticProxyPDFPages(3)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.Write(data)
	}))
	defer proxy.Close()
	usePDFTestProxy(t, proxy.URL)
	fetcher, err := webfetch.NewFromConfig(config.CleanFetchConfig{FileOutputDir: t.TempDir()},
		config.PDFParserConfig{MinerUToken: "synthetic-test-token", MinerURemotePDF: true, MinerUPageLimit: 1}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer fetcher.Close()
	fixture := filepath.Join(t.TempDir(), "reference.pdf")
	if err := os.WriteFile(fixture, data, 0600); err != nil {
		t.Fatal(err)
	}
	path, _ := resolvePDFPath(fixture)
	reference, err := fetcher.FetchPDFWithPages(context.Background(), path, []int{1, 2}, 2)
	if err != nil || reference.PageCount != 3 || reference.ParsedPages != 2 {
		t.Fatalf("upstream reference=%+v error=%v", reference, err)
	}
	webfetchInst = fetcher
	pdfMaxPages = 2
	t.Setenv("PATH", t.TempDir()) // Force a crop failure without contacting MinerU.
	for _, endpoint := range []string{"probe.pdf", "article/_pdf/-char/en", "article/_pdf"} {
		result, _, err := PDFParserHandler(context.Background(), nil, &PDFParserParams{
			Path: "http://93.184.216.34/" + endpoint, Pages: "1,2",
		})
		if err != nil {
			t.Fatal(err)
		}
		text := result.Content[0].(*mcp.TextContent).Text
		start := strings.Index(text, "# "+reference.Title+"\n\n")
		if !strings.Contains(text, "pdf-lib") || !strings.Contains(text, "MinerU") ||
			(!strings.Contains(text, "文本提取") && !strings.Contains(text, "text extraction")) || start < 0 || text[start:] != formatWebFetchResult(reference) {
			t.Fatalf("crop fallback result=%s", text)
		}
	}
}

func TestPDFRejectsHTMLWithPDFContentType(t *testing.T) {
	initTestLogger()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.Write([]byte("<html>Login here <!-- %PDF-1.4 --> </html>"))
	}))
	defer proxy.Close()
	usePDFTestProxy(t, proxy.URL)
	fetcher, err := webfetch.NewFromConfig(config.CleanFetchConfig{FileOutputDir: t.TempDir()}, config.PDFParserConfig{}, proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer fetcher.Close()
	webfetchInst = fetcher
	_, _, err = PDFParserHandler(context.Background(), nil, &PDFParserParams{Path: "http://93.184.216.34/bogus.pdf"})
	if err == nil || !strings.Contains(err.Error(), "HTML") {
		t.Fatalf("expected format rejection, got %v", err)
	}
}

func TestPDFVerifiedRetryConditions(t *testing.T) {
	failed := errors.New("Failed to read file, please check if the file is corrupted and try uploading again")
	for _, err := range []error{failed, mineru.ErrPageLimit, mineru.ErrRemoteURLRejected} {
		if !needsPDFCrop(err) {
			t.Errorf("expected crop for %v", err)
		}
	}
	for _, err := range []error{nil, errors.New("quota exceeded"), errors.Join(context.Canceled, failed), errors.Join(&mineru.TaskPendingError{}, failed)} {
		if needsPDFCrop(err) {
			t.Errorf("unexpected crop for %v", err)
		}
	}
}

func TestPDFRejectsCorruptedTextLayer(t *testing.T) {
	if !garbledPDFText("Test " + strings.Repeat("\uFFFD", 1105)) {
		t.Fatal("corrupted text accepted")
	}
	if garbledPDFText("科研数据 \uFFFD") || garbledPDFText(strings.Repeat("readable ", 200)+strings.Repeat("\uFFFD", 9)) {
		t.Fatal("readable text rejected")
	}
}
