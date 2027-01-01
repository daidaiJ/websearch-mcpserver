package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"websearch/pkg/academic"
	"websearch/pkg/antirobot"
	"websearch/pkg/fetch/mineru"
	"websearch/pkg/i18n"
	"websearch/pkg/search"

	"github.com/PuerkitoBio/goquery"
)

type fulltextDOIKey struct{}
type archiveDOIKey struct{}
type archivePagesKey struct{}

// Keep discovery outside the metadata cache. An old header or a throttled
// repository must not be reused as a current access decision.
func formatDiscovered(ctx context.Context, query string, res search.AcademicSearchResult) (string, error) {
	text, err := formatAcademicResults(query, res)
	doi, _ := ctx.Value(fulltextDOIKey{}).(string)
	if err != nil || doi == "" {
		return text, err
	}
	var links []antirobot.FulltextLink
	var cite academic.Citation
	for _, r := range res.Results {
		if antirobot.NormalizeDOI(r.DOI) != antirobot.NormalizeDOI(doi) {
			continue
		}
		cite = academic.Citation{Title: r.Title, Authors: r.Authors, Year: r.PublishDate}
		if len(cite.Year) > 4 {
			cite.Year = cite.Year[:4]
		}
		for _, l := range r.Fulltext {
			links = antirobot.AddFulltext(links, l)
		}
		links = antirobot.AddFulltext(links, antirobot.FulltextLink{Source: r.Engine, Kind: "pdf", URL: r.PDFURL})
	}
	report, _ := discoverReport(ctx, doi, links, cite)
	return text + "\n" + report, nil
}
func discoverReport(parent context.Context, doi string, links []antirobot.FulltextLink, cite academic.Citation) (string, bool) {
	ctx := parent
	save, _ := ctx.Value(archiveDOIKey{}).(bool)
	ctx, cancel := context.WithTimeout(ctx, 13*time.Second)
	defer cancel()
	var cn, titleLinks []antirobot.FulltextLink
	var cnCite academic.Citation
	var titleStates map[string]string
	var states map[string]string
	var publisher, repo antirobot.FulltextLink
	var ps, rs string
	var wg sync.WaitGroup
	if doi != "" {
		wg.Go(func() { publisher, ps = landingCandidate(ctx, "https://doi.org/"+doi, doi, "publisher") })
	}
	for _, l := range links {
		if l.Kind != "landing" || l.Source != "openalex" || !strings.HasPrefix(l.URL, "https://") || strings.HasPrefix(l.URL, "https://pubmed.ncbi.nlm.nih.gov/") {
			continue
		}
		wg.Go(func() { repo, rs = landingCandidate(ctx, l.URL, doi, "repository") })
		break
	}
	wg.Go(func() { cn, states = academic.DiscoverCNCitation(ctx, doi, &cnCite) })
	if cite.Title != "" && cite.Authors != "" && len(cite.Year) == 4 {
		wg.Go(func() {
			titleLinks, titleStates = academic.DiscoverTitle(ctx, doi, cite.Title, cite.Authors, cite.Year)
		})
	}
	var pub []antirobot.FulltextLink
	status := make(map[string]string)
	if doi != "" {
		pub, status = academic.DiscoverPublic(ctx, doi)
	}
	wg.Wait()
	maps.Copy(status, states)
	maps.Copy(status, titleStates)
	if cite.Title == "" {
		cite = cnCite
		if len(cite.Year) > 4 {
			cite.Year = cite.Year[:4]
		}
	}
	if doi != "" {
		status["publisher"] = ps
	}
	if rs != "" {
		status["repository"] = rs
	}
	links = antirobot.AddFulltext(links, publisher)
	links = antirobot.AddFulltext(links, repo)
	for _, group := range [][]antirobot.FulltextLink{cn, pub, titleLinks} {
		for _, link := range group {
			links = antirobot.AddFulltext(links, link)
		}
	}
	var b strings.Builder
	label := doi
	if label == "" {
		label = cite.Title
	}
	heading := i18n.T("tool.academic.discovery")
	if save {
		heading = i18n.T("tool.academic.archive_attempt")
	}
	fmt.Fprintf(&b, "\n### %s · %s\n", heading, label)
	for _, k := range slices.Sorted(maps.Keys(status)) {
		fmt.Fprintf(&b, " %s=%s", k, status[k])
	}
	b.WriteByte('\n')
	slices.SortStableFunc(links, func(a, b antirobot.FulltextLink) int { return linkRank(a.Kind) - linkRank(b.Kind) })
	var candidates []antirobot.FulltextLink
	for i, l := range links {
		if i >= 10 {
			break
		}
		state := "unchecked"
		if i < 3 && (l.Kind == "pdf" || l.Kind == "text") {
			if save {
				state = "candidate"
				candidates = append(candidates, l)
			} else {
				state = probeCandidate(ctx, l.URL)
			}
		}
		fmt.Fprintf(&b, "- [%s/%s/%s] %s\n", l.Source, l.Kind, state, l.URL)
	}
	if save {
		b.WriteString(acquireVerified(parent, doi, cite, candidates, archivePaper))
	}
	return b.String(), len(links) > 0
}
func linkRank(kind string) int {
	switch kind {
	case "pdf":
		return 0
	case "text":
		return 1
	case "landing":
		return 2
	}
	return 3
}
func probeCandidate(ctx context.Context, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !allowedDiscoveryURL(u) {
		return "unchecked"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "invalid_url"
	}
	req.Header.Set("Range", "bytes=0-1023")
	client := discoveryClient()
	resp, err := client.Do(req)
	if err != nil {
		return "unavailable"
	}
	defer resp.Body.Close()
	return classifyHeader(resp.StatusCode, resp.Body)
}
func classifyHeader(code int, r io.Reader) string {
	if code != 200 && code != 206 {
		return fmt.Sprintf("http_%d", code)
	}
	buf, err := io.ReadAll(io.LimitReader(r, 1024))
	if err != nil {
		return "read_error"
	}
	if bytes.HasPrefix(bytes.TrimSpace(bytes.TrimPrefix(buf, []byte("\xef\xbb\xbf"))), []byte("%PDF-")) {
		return "pdf_header"
	}
	return "non_pdf"
}

func discoveryClient() *http.Client {
	client := pdfHTTPClient(4 * time.Second)
	check := client.CheckRedirect
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if !allowedDiscoveryURL(r.URL) {
			return http.ErrUseLastResponse
		}
		return check(r, via)
	}
	return client
}

// Inspect only DOI-bound head metadata. Never infer a match from references or PDF-like anchors.
func landingCandidate(ctx context.Context, raw, doi, source string) (antirobot.FulltextLink, string) {
	var none antirobot.FulltextLink
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil || !allowedDiscoveryURL(req.URL) {
		return none, "unchecked"
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := discoveryClient().Do(req)
	if err != nil {
		return none, "unavailable"
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return none, fmt.Sprintf("http_%d", resp.StatusCode)
	}
	return parseLanding(io.LimitReader(resp.Body, 512<<10), resp.Request.URL, doi, source)
}
func parseLanding(body io.Reader, base *url.URL, doi, source string) (antirobot.FulltextLink, string) {
	var none antirobot.FulltextLink
	doc, err := goquery.NewDocumentFromReader(body)
	if err != nil {
		return none, "read_error"
	}
	head := doc.Find("head")
	actual := head.Find(`meta[name="citation_doi"]`).First().AttrOr("content", "")
	if actual == "" || antirobot.NormalizeDOI(actual) != antirobot.NormalizeDOI(doi) {
		return none, "unconfirmed"
	}
	raw := strings.TrimSpace(head.Find(`meta[name="citation_pdf_url"]`).First().AttrOr("content", ""))
	if raw == "" {
		return none, "empty"
	}
	u, err := base.Parse(raw)
	if err != nil || !allowedDiscoveryURL(u) || u.String() == base.String() {
		return none, "unchecked"
	}
	return antirobot.FulltextLink{URL: u.String(), Kind: "pdf", Source: source}, "hit"
}
func allowedDiscoveryURL(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && (u.Port() == "" || u.Port() == "443") && u.Hostname() != "" && !isPrivateHostFast(u.Hostname())
}

type archiveFunc func(context.Context, string, string, string, string, string) (archiveResult, error)

func acquireVerified(ctx context.Context, doi string, cite academic.Citation, links []antirobot.FulltextLink, save archiveFunc) string {
	var b strings.Builder
	dl, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	for _, l := range links {
		if dl.Err() != nil {
			break
		}
		a, err := save(dl, l.URL, doi, cite.Title, cite.Authors, cite.Year)
		if err != nil && (err.Error() == "download_failed" || err.Error() == "incomplete_download") && dl.Err() == nil {
			select {
			case <-time.After(time.Second):
				a, err = save(dl, l.URL, doi, cite.Title, cite.Authors, cite.Year)
			case <-dl.Done():
			}
		}
		if err != nil {
			fmt.Fprintf(&b, "\n%s [%s] %s\n", i18n.T("tool.academic.archive_failed"), l.Source, archiveFailureText(err))
			continue
		}
		fmt.Fprintf(&b, "\n### %s\nsource=%s\nurl=%s\npath=%s\nsha256=%s\npages=%d identity=%s version=%s reused=%t\n", i18n.T("tool.academic.archived"), l.Source, l.URL, a.Path, a.SHA256, a.Pages, a.Identity, a.Version, a.Reused)
		pages, _ := ctx.Value(archivePagesKey{}).([]int)
		if len(pages) > 0 {
			b.WriteString(archiveMinerU(ctx, a, pages))
		}
		return b.String()
	}
	return b.String() + "\n" + i18n.T("tool.academic.no_archive") + "\n"
}

func archiveFailureText(err error) string {
	code := err.Error()
	var text string
	switch code {
	case "archive_dir_unconfigured":
		text = i18n.T("tool.academic.archive_err.dir_unconfigured")
	case "verifier_unavailable":
		text = i18n.T("tool.academic.archive_err.verifier_unavailable")
	case "ocr_unavailable":
		text = i18n.T("tool.academic.archive_err.ocr_unavailable")
	case "unsafe_url":
		text = i18n.T("tool.academic.archive_err.unsafe_url")
	case "download_failed":
		text = i18n.T("tool.academic.archive_err.download_failed")
	case "too_large":
		text = i18n.T("tool.academic.archive_err.too_large")
	case "incomplete_download":
		text = i18n.T("tool.academic.archive_err.incomplete_download")
	case "non_pdf":
		text = i18n.T("tool.academic.archive_err.non_pdf")
	case "missing_eof":
		text = i18n.T("tool.academic.archive_err.missing_eof")
	case "page_check_failed":
		text = i18n.T("tool.academic.archive_err.page_check_failed")
	case "single_page_unconfirmed":
		text = i18n.T("tool.academic.archive_err.single_page_unconfirmed")
	case "invalid_pdf":
		text = i18n.T("tool.academic.archive_err.invalid_pdf")
	case "identity_unverified":
		text = i18n.T("tool.academic.archive_err.identity_unverified")
	case "abstract_or_preview":
		text = i18n.T("tool.academic.archive_err.abstract_or_preview")
	case "check_cancelled":
		text = i18n.T("tool.academic.archive_err.check_cancelled")
	case "archive_write_failed":
		text = i18n.T("tool.academic.archive_err.archive_write_failed")
	case "open_failed":
		text = i18n.T("tool.academic.archive_err.open_failed")
	}
	if text == "" {
		return code
	}
	return text + " (" + code + ")"
}

func archiveMinerU(ctx context.Context, a archiveResult, pages []int) string {
	if webfetchLazyCfg == nil || !webfetchLazyCfg.PDFParser.Enabled || !ensureWebFetch() || webfetchInst == nil {
		return "mineru=" + i18n.T("tool.academic.mineru.disabled") + "\n"
	}
	enabled := false
	for _, p := range webfetchInst.OCRProviderStatus() {
		if p.Name == "mineru" && p.Available && p.SupportsURL {
			enabled = true
		}
	}
	if !enabled {
		return "mineru=" + i18n.T("tool.academic.mineru.disabled") + "\n"
	}
	for _, p := range pages {
		if p < 1 || p > a.Pages {
			return "mineru=" + i18n.T("tool.academic.mineru.invalid_page") + "\n"
		}
	}
	ctx = mineru.WithTaskWait(ctx, 55*time.Second)
	result, err := parseRemotePDFWithCrop(ctx, nil, a.Path, a.Path, pages, len(pages))
	if err != nil {
		var pending *mineru.TaskPendingError
		if errors.As(err, &pending) {
			return "mineru=pending " + i18n.T("tool.academic.mineru.pending") + " " + pending.Error() + "\n"
		}
		return "mineru=" + i18n.T("tool.academic.mineru.failed") + "\n"
	}
	if result == nil || result.Markdown == "" {
		return "mineru=" + i18n.T("tool.academic.mineru.empty") + "\n"
	}
	return "mineru=" + i18n.T("tool.academic.mineru.ok") + "\n" + formatWebFetchResult(result)
}
