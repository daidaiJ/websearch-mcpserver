package mcpserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"websearch/pkg/antirobot"
	"websearch/pkg/config"
	"websearch/pkg/fetch/mineru"

	"golang.org/x/text/unicode/norm"
)

type archiveResult struct {
	Path, SHA256, Version, Identity string
	Pages                           int
	Reused                          bool
}

// archiveOutputDir resolves cleanfetch.file_output_dir with the same default
// (exe sibling fetchdata/) used by smartsearch dumps.
func archiveOutputDir() string {
	return (config.CleanFetchConfig{FileOutputDir: searchDumpDir}).OutputDir()
}

// requireArchiveVerifier fails before downloading when the mandatory local PDF
// verification tools are unavailable, so callers get an actionable error.
func requireArchiveVerifier() error {
	for _, tool := range []string{"qpdf", "pdftotext"} {
		if _, err := exec.LookPath(tool); err != nil {
			return errors.New("verifier_unavailable")
		}
	}
	return nil
}

func archiveOCRBinary() string {
	if binary, err := exec.LookPath("tesseract"); err == nil {
		return binary
	}
	base := os.Getenv("ProgramFiles")
	if !filepath.IsAbs(base) {
		return ""
	}
	binary := filepath.Join(base, "Tesseract-OCR", "tesseract.exe")
	if _, err := os.Stat(binary); err != nil {
		return ""
	}
	return binary
}

func archiveOCRReady() bool {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		return false
	}
	return archiveOCRBinary() != ""
}

// archivePaper never follows a link from a manuscript or writes to a caller-selected path.
func archivePaper(ctx context.Context, raw, doi, title, authors, year string) (archiveResult, error) {
	var zero archiveResult
	dir := archiveOutputDir()
	if strings.TrimSpace(dir) == "" {
		return zero, errors.New("archive_dir_unconfigured")
	}
	if err := requireArchiveVerifier(); err != nil {
		return zero, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil || !allowedDiscoveryURL(req.URL) {
		return zero, errors.New("unsafe_url")
	}
	client := discoveryClient() // public IP pinning plus HTTPS-only redirects
	client.Timeout = 45 * time.Second
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		return zero, errors.New("download_failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("http_%d", resp.StatusCode)
	}
	mb := 10
	if webfetchLazyCfg != nil && webfetchLazyCfg.CleanFetch.MaxFetchSizeMB > 0 {
		mb = webfetchLazyCfg.CleanFetch.MaxFetchSizeMB
	}
	// Explicit paper archiving may use the same configured remote-PDF budget
	// as pdf_parser. Cap that allowance for unattended repository candidates.
	if webfetchLazyCfg != nil && webfetchLazyCfg.PDFParser.Enabled && ensureWebFetch() {
		for _, provider := range webfetchInst.OCRProviderStatus() {
			if provider.Available && provider.SupportsURL {
				mb = max(mb, min(32, webfetchInst.RemotePDFMaxSizeMB()))
				break
			}
		}
	}
	limit := int64(mb) << 20
	if resp.ContentLength > limit {
		return zero, errors.New("too_large")
	}
	path, cleanup, err := saveLimitedPDF(resp.Body, limit)
	if err != nil {
		return zero, errors.New("incomplete_download")
	}
	defer cleanup()
	return inspectArchive(ctx, path, dir, doi, title, authors, year)
}

// Some journal PDFs leave a short residual cross-reference line after EOF.
// Preserve the exact bytes, reject arbitrary appended content and still check qpdf.
var archiveTrailer = regexp.MustCompile(`%%EOF(?:[\t\r\n ]+[0-9nf\t\r\n ]*)?$`)

func validArchiveTail(b []byte) bool { return archiveTrailer.Match(bytes.TrimSpace(b)) }
func inspectArchive(ctx context.Context, path, dir, doi, title, authors, year string) (archiveResult, error) {
	var zero archiveResult
	size, err := verifyPDFDownload(path)
	if err != nil {
		return zero, errors.New("non_pdf")
	}
	f, err := os.Open(path)
	if err != nil {
		return zero, errors.New("open_failed")
	}
	defer func() { _ = f.Close() }()
	tail := make([]byte, min(size, 1024))
	if _, err := f.ReadAt(tail, size-int64(len(tail))); err != nil || !validArchiveTail(tail) {
		return zero, errors.New("missing_eof")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	pages, err := mineru.PDFPageCount(ctx, path)
	if err != nil {
		return zero, errors.New("page_check_failed")
	}
	if pages < 2 {
		return zero, errors.New("single_page_unconfirmed")
	}
	if err := exec.CommandContext(ctx, "qpdf", "--check", path).Run(); err != nil {
		var e *exec.ExitError
		if !errors.As(err, &e) || e.ExitCode() != 3 || !bytes.HasSuffix(bytes.TrimSpace(tail), []byte("%%EOF")) {
			return zero, errors.New("invalid_pdf")
		}
	}
	first := string(archiveOutput(ctx, nil, 128<<10, "pdftotext", "-f", "1", "-l", "1", "-enc", "UTF-8", path, "-"))
	identity := archiveIdentity(first, doi, title, authors, year)
	if identity == "" && (len(strings.TrimSpace(first)) < 180 || garbledPDFText(first)) {
		if !archiveOCRReady() {
			return zero, errors.New("ocr_unavailable")
		}
		first = archiveOCR(ctx, path, 1)
		if doi == "" && pages >= 3 && archiveIdentity(first, doi, title, authors, year) == "" {
			// Scanned reports may start with an agency cover followed by a disclaimer.
			// Require all identity evidence on a single title page.
			for page := 2; page <= 3; page++ {
				candidate := archiveOCR(ctx, path, page)
				if archiveIdentity(candidate, doi, title, authors, year) != "" {
					first = candidate
					break
				}
			}
		}
		identity = archiveIdentity(first, doi, title, authors, year)
	}
	if identity == "" {
		return zero, errors.New("identity_unverified")
	}
	if len(strings.TrimSpace(first)) < 160 || archiveAbstract.MatchString(first) {
		return zero, errors.New("abstract_or_preview")
	}
	if ctx.Err() != nil {
		return zero, errors.New("check_cancelled")
	}
	result, err := publishArchive(f, dir)
	if err != nil {
		return zero, errors.New("archive_write_failed")
	}
	result.Identity = identity
	result.Pages = pages
	result.Version = "unknown"
	lower := strings.ToLower(first)
	switch {
	case strings.Contains(lower, "accepted manuscript") || strings.Contains(lower, "author accepted version"):
		result.Version = "accepted_manuscript"
	case strings.Contains(lower, "arxiv:") || strings.Contains(lower, "preprint submitted"):
		result.Version = "preprint"
	case strings.Contains(lower, "version of record"):
		result.Version = "version_of_record"
	}
	return result, nil
}

// Bound stdout and execution time even for pathological text or image layers.
func archiveOutput(ctx context.Context, in []byte, limit int64, tool string, args ...string) []byte {
	cmd := exec.CommandContext(ctx, tool, args...)
	if len(in) > 0 {
		cmd.Stdin = bytes.NewReader(in)
	}
	output, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(output, limit+1))
	if err != nil || int64(len(data)) > limit {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil
	}
	if cmd.Wait() != nil {
		return nil
	}
	return data
}
func archiveOCR(ctx context.Context, path string, page int) string {
	binary := archiveOCRBinary()
	if binary == "" {
		return ""
	}
	png := archiveOutput(ctx, nil, 12<<20, "pdftoppm", "-f", fmt.Sprint(page), "-l", fmt.Sprint(page), "-singlefile", "-scale-to", "2400", "-png", path)
	if len(png) == 0 {
		return ""
	}
	return string(archiveOutput(ctx, png, 128<<10, binary, "stdin", "stdout", "-l", "eng"))
}

var archiveDOILabel = regexp.MustCompile(`(?im)^\s*(?:doi\s*[:：]?\s*|https?://(?:dx\.)?doi\.org/)10\.\d{4,9}/`)
var archiveAbstract = regexp.MustCompile(`(?im)^\s*(abstract only|preview only|first page preview|摘要预览|仅供预览)\s*$`)
var archiveRefs = regexp.MustCompile(`(?im)^\s*(?:references|bibliography|参考文献|(?:1[.]?\s+)?introduction|abstract|synopsis|摘\s*要|引\s*言)(?:\s|[:：.—-]|$)`)

var archiveAuthorSep = strings.NewReplacer(";", ",", "，", ",", "；", ",", "、", ",")

func archiveFold(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		var b strings.Builder
		b.Grow(len(s))
		for i := 0; i < len(s); i++ {
			c := s[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
				b.WriteByte(c)
			}
		}
		return b.String()
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, norm.NFKC.String(s))
}
func archiveIdentity(first, doi, title, authors, year string) string {
	head := first
	if loc := archiveRefs.FindStringIndex(first); loc != nil {
		head = first[:loc[0]]
	}
	if garbledPDFText(head) {
		return ""
	}
	// Only use title-block evidence. A requested DOI may itself be cited by an
	// unrelated article, while the real paper may cite another DOI in the text.
	header := head
	if len(header) > 1800 {
		count := 0
		for i := range header {
			if count == 1800 {
				header = header[:i]
				break
			}
			count++
		}
	}
	text := archiveFold(header)
	if strings.HasPrefix(doi, "10.1007/978-") && strings.HasSuffix(title, ")") {
		if _, chapter, ok := strings.Cut(title, " ("); ok {
			title = strings.TrimSuffix(chapter, ")")
		}
	}
	key := archiveFold(title)
	if key != "" && !strings.Contains(text, key) {
		return ""
	}
	if found := antirobot.ExtractDOI(header); found != "" && doi != "" {
		if antirobot.NormalizeDOI(found) == antirobot.NormalizeDOI(doi) {
			if key != "" || archiveDOILabel.MatchString(header) {
				return "doi"
			}
			return ""
		}
		if !strings.HasPrefix(strings.ToLower(found), "10.48550/arxiv.") {
			return ""
		}
	}
	if utf8.RuneCountInString(key) < 8 {
		return ""
	}
	firstAuthor, _, _ := strings.Cut(archiveAuthorSep.Replace(authors), ",")
	words := strings.Fields(firstAuthor)
	if len(words) == 0 {
		return ""
	}
	surname := archiveFold(words[len(words)-1])
	if utf8.RuneCountInString(surname) < 2 || !strings.Contains(strings.Replace(text, key, "", 1), surname) {
		return ""
	}
	if (doi == "" || utf8.RuneCountInString(key) < 18) && (len(year) != 4 || !strings.Contains(head, year)) {
		// Short Chinese titles often lack a Latin date line. Require two distinct
		// author names and a DOI-bound source instead of a single surname.
		names := strings.FieldsFunc(authors, func(r rune) bool { return strings.ContainsRune(",，;；、", r) })
		if doi == "" || len(names) < 2 || strings.IndexFunc(key, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
			return ""
		}
		second := archiveFold(names[1])
		if utf8.RuneCountInString(second) < 2 || second == surname || !strings.Contains(strings.Replace(text, key, "", 1), second) {
			return ""
		}
	}
	return "title_author"
}

// The only permanent name is a content hash. Root.Link publishes a complete
// file without replacing any concurrent winner. Never trust a pre-existing name.
func publishArchive(src io.Reader, dir string) (archiveResult, error) {
	var zero archiveResult
	abs, err := filepath.Abs(dir)
	if err != nil {
		return zero, err
	}
	if err = os.MkdirAll(abs, 0700); err != nil {
		return zero, err
	}
	base, err := os.OpenRoot(abs)
	if err != nil {
		return zero, err
	}
	defer func() { _ = base.Close() }()
	if err = base.Mkdir("academic", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return zero, err
	}
	info, err := base.Lstat("academic")
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return zero, os.ErrInvalid
	}
	root, err := base.OpenRoot("academic")
	if err != nil {
		return zero, err
	}
	defer func() { _ = root.Close() }()
	actual, err := root.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		return zero, os.ErrInvalid
	}
	tmp, err := root.OpenFile(".paper-"+rand.Text(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return zero, err
	}
	staging := filepath.Base(tmp.Name())
	defer func() { _ = root.Remove(staging) }()
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(h, tmp), src)
	if err = errors.Join(copyErr, tmp.Sync(), tmp.Close()); err != nil {
		return zero, err
	}
	digest := fmt.Sprintf("%x", h.Sum(nil))
	name := digest + ".pdf"
	result := archiveResult{Path: filepath.Join(abs, "academic", name), SHA256: digest}
	if err = root.Link(staging, name); err == nil {
		return result, nil
	}
	info, err = root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return zero, os.ErrInvalid
	}
	existing, err := root.Open(name)
	if err != nil {
		return zero, err
	}
	defer func() { _ = existing.Close() }()
	actual, err = existing.Stat()
	if err != nil || !os.SameFile(actual, info) {
		return zero, os.ErrInvalid
	}
	h.Reset()
	if _, err = io.Copy(h, existing); err != nil || fmt.Sprintf("%x", h.Sum(nil)) != digest {
		return zero, os.ErrInvalid
	}
	result.Reused = true
	return result, nil
}
