package mcpserver

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"websearch/pkg/config"
)

func TestArchivePaperIdentity(t *testing.T) {
	for _, tc := range []struct{ first, doi, title, authors, year, want string }{
		{"Example\nDOI: 10.1234/AbC", "10.1234/abc", "", "", "", "doi"},
		{"Other paper with 10.1234/abc in text", "10.1234/abc", "Expected paper title", "J. Name", "2024", ""},
		{"Other paper\nIntroduction\nDOI: 10.1234/abc", "10.1234/abc", "", "", "", ""},
		{"Title with enough words. J. Example\nAbstract: 10.1234/another", "10.1234/abc", "Title with enough words", "J. Example", "", "title_author"},
		{"Wrong title\nReferences\n10.1234/abc", "10.1234/abc", "", "", "", ""},
		{"Title with enough words. J. Example DOI 10.1234/other", "10.1234/abc", "Title with enough words", "J. Example", "", ""},
		{"Title with enough words. J. Example", "10.1234/abc", "Title with enough words", "J. Example", "", "title_author"},
		{"Title with enough words. J. Other", "10.1234/abc", "Title with enough words", "J. Example", "", ""},
		{"大模型赋能具身智能制造： 理论基础、关键技术与前沿展望\n王耀南 李文卿", "10.1234/abc", "大模型赋能具身智能制造:理论基础、关键技术与前沿展望", "王耀南, 李文卿", "", "title_author"},
		{"Pulse-Tube Refrigeration Author", "10.1234/abc", "Pulse-Tube Refrigeration", "", "", ""},
		{"一篇没有日期的中文论文 陈一，张二", "10.1234/a", "一篇没有日期的中文论文", "陈一，张二", "", "title_author"},
		{"一篇没有日期的中文论文 陈一", "10.1234/a", "一篇没有日期的中文论文", "陈一，张二", "", ""},
		{"Short title Author", "10.1234/abc", "Short title", "Author", "2024", ""},
	} {
		if got := archiveIdentity(tc.first, tc.doi, tc.title, tc.authors, tc.year); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.first, got, tc.want)
		}
	}
}
func TestArchivePaperPublish(t *testing.T) {
	dir := t.TempDir()
	const content = "a pdf body"
	a, err := publishArchive(strings.NewReader(content), dir)
	if err != nil || a.Reused || a.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(content))) {
		t.Fatalf("first: %+v %v", a, err)
	}
	b, err := publishArchive(strings.NewReader(content), dir)
	if err != nil || !b.Reused || b.Path != a.Path {
		t.Fatalf("reuse: %+v %v", b, err)
	}
	if err := os.WriteFile(a.Path, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := publishArchive(strings.NewReader(content), dir); err == nil {
		t.Fatal("hash collision trusted")
	}
	got, _ := os.ReadFile(a.Path)
	if string(got) != "unrelated" {
		t.Fatal("overwrote existing file")
	}
	files, _ := os.ReadDir(filepath.Dir(a.Path))
	if len(files) != 1 {
		t.Fatal("left staging files")
	}
}
func TestArchivePaperRejectTruncated(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "paper.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.4\nno body"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectArchive(t.Context(), path, dir, "", "", "", ""); err == nil || err.Error() != "missing_eof" {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("qpdf"); err != nil {
		t.Skip("qpdf not installed")
	}
	if err := os.WriteFile(path, syntheticProxyPDF(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectArchive(t.Context(), path, dir, "", "", "", ""); err == nil || err.Error() != "single_page_unconfirmed" {
		t.Fatal(err)
	}
}
func TestArchivePaperLive(t *testing.T) {
	if testing.Short() || os.Getenv("WEBSEARCH_TEST_ARCHIVE_LIVE") != "1" {
		t.Skip("opt-in live test")
	}
	restoreGlobals(t)
	webfetchLazyCfg = &config.Config{CleanFetch: config.CleanFetchConfig{MaxFetchSizeMB: 20}}
	old := searchDumpDir
	searchDumpDir = t.TempDir()
	t.Cleanup(func() { searchDumpDir = old })
	for _, tc := range []struct{ url, doi, title, authors, year string }{
		{"https://www.jstage.jst.go.jp/article/jsmeb1988/33/2/33_2_283/_pdf", "10.1299/jsmeb1988.33.2_283", "Flow and Heat Transfer Characteristics of the Stirling Engine Regenerator in an Oscillating Flow", "Makoto Tanaka", "1990"},
		{"https://www.jstage.jst.go.jp/article/jcsj/43/12/43_12_543/_pdf", "10.2221/jcsj.43.543", "Double-loop Thermoacoustic Stirling Cooler-II. Measurements of Acoustic Streaming Velocity-", "Tetsushi Biwa", "2008"},
		{"https://arxiv.org/pdf/2311.12541", "10.1017/jfm.2025.10362", "Vortical interactions in turbulent thermoacoustic systems", "Ankit Sahay", "2025"},
	} {
		a, err := archivePaper(t.Context(), tc.url, tc.doi, tc.title, tc.authors, tc.year)
		if err != nil {
			t.Errorf("%s: %v", tc.doi, err)
			continue
		}
		t.Log(tc.doi, a.Pages, a.Identity, a.Version)
	}
}

func TestArchiveTrailer(t *testing.T) {
	for _, tc := range []struct {
		tail string
		ok   bool
	}{{"%%EOF\n000 n \n0005505983 0000", true}, {"%%EOF\n", true}, {"%%EOF <html>", false}, {"%%EOF\n1 0 obj", false}, {"startxref\n123", false}} {
		if validArchiveTail([]byte(tc.tail)) != tc.ok {
			t.Errorf("bad trailer decision %q", tc.tail)
		}
	}
}
