package academic

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/PuerkitoBio/goquery"

	"websearch/pkg/antirobot"
)

// These journal platforms expose a DOI on the article itself. A DOI in the
// references, or a search-results link, is insufficient to attribute a PDF.
var cnRoutes = []struct {
	pattern      *regexp.Regexp
	source, base string
}{
	{regexp.MustCompile(`^10\.11728/cjss[0-9.-]+$`), "cjss", "https://www.cjss.ac.cn/cn/article/doi/"},
	{regexp.MustCompile(`^10\.16383/j\.aas\.[a-z0-9.-]+$`), "aas", "https://www.aas.net.cn/cn/article/doi/"},
	{regexp.MustCompile(`^10\.13328/j\.cnki\.jos\.0*([1-9][0-9]*)$`), "jos", "https://www.jos.org.cn/jos/article/abstract/"},
	{regexp.MustCompile(`^10\.12074/([0-9]{6}\.[0-9]{5})$`), "chinaxiv", "https://chinaxiv.org/abs/"},
}

// No proxies, cookies or redirects. ControlContext receives the actual resolved
// IP of each connection attempt, including retries on a second DNS address.
func cnPublicAddress(_ context.Context, _, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return net.InvalidAddrError(address)
	}
	return nil
}

var cnClient = &http.Client{
	Timeout:       6 * time.Second,
	Transport:     &http.Transport{DialContext: (&net.Dialer{ControlContext: cnPublicAddress}).DialContext, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// DiscoverCN contacts exactly one matching service, never arbitrary DOI redirects.
func DiscoverCN(ctx context.Context, doi string) ([]antirobot.FulltextLink, map[string]string) {
	return discoverCN(ctx, doi, cnClient)
}

type Citation struct{ Title, Authors, Year string }

func DiscoverCNCitation(ctx context.Context, doi string, cite *Citation) ([]antirobot.FulltextLink, map[string]string) {
	return discoverCN(ctx, doi, cnClient, cite)
}
func discoverCN(ctx context.Context, doi string, client *http.Client, citations ...*Citation) ([]antirobot.FulltextLink, map[string]string) {
	doi = antirobot.NormalizeDOI(doi)
	if len(doi) > 180 {
		return nil, nil
	}
	for _, r := range cnRoutes {
		m := r.pattern.FindStringSubmatch(doi)
		if m == nil {
			continue
		}
		link, status := cnArticle(ctx, client, r.source, r.base+m[len(m)-1], doi, citations...)
		var links []antirobot.FulltextLink
		if link.URL != "" {
			links = antirobot.AddFulltext(links, link)
		}
		return links, map[string]string{r.source: status}
	}
	return nil, nil
}

func cnArticle(ctx context.Context, client *http.Client, source, page, doi string, citations ...*Citation) (antirobot.FulltextLink, string) {
	var none antirobot.FulltextLink
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return none, "invalid"
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return none, "timeout"
		}
		return none, "unavailable"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return none, "http_" + strconv.Itoa(resp.StatusCode)
	}
	const limit = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return none, "read_error"
	}
	if len(body) > limit {
		return none, "oversize"
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return none, "invalid"
	}
	if source == "chinaxiv" {
		// Anonymous access to the download action may be restricted. Keep only
		// the official, DOI-confirmed preprint page with a PDF control.
		ref := doc.Find("li").Has(`a[href="/abs/` + strings.TrimPrefix(doi, "10.12074/") + `"]`)
		if ref.Find(`a[href="http://dx.doi.org/`+doi+`"],a[href="https://doi.org/`+doi+`"]`).Length() > 0 && doc.Find(`a[href^="/user/download.htm?uuid="][href$="&filetype=pdf"]`).Length() > 0 {
			return antirobot.FulltextLink{Source: source, Kind: "landing", URL: page}, "hit"
		}
		return none, "empty"
	}
	actual := doc.Find(`meta[name="citation_doi"]`).First().AttrOr("content", "")
	if antirobot.NormalizeDOI(actual) != doi {
		return none, "empty"
	}
	if len(citations) > 0 && citations[0] != nil {
		cite := citations[0]
		head := doc.Find("head")
		cite.Title = head.Find(`meta[name="citation_title"]`).First().AttrOr("content", "")
		cite.Authors = head.Find(`meta[name="citation_author"],meta[name="citation_authors"]`).First().AttrOr("content", "")
		cite.Year = head.Find(`meta[name="citation_publication_date"],meta[name="citation_date"]`).First().AttrOr("content", "")
	}
	if source == "jos" {
		// The same-host PDF button returns scripted HTML; only accept the
		// publishing platform's exact citation link for this article number.
		expected := "https://rjxb.alljournals.cn/jos/article/pdf/" + strings.TrimPrefix(req.URL.Path, "/jos/article/abstract/")
		if doc.Find(`meta[name="citation_pdf_url"]`).First().AttrOr("content", "") == expected {
			return antirobot.FulltextLink{Source: source, Kind: "pdf", URL: expected}, "hit"
		}
		return none, "empty"
	}
	// On CJSS and AAS citation_pdf_url is the abstract. Only DOI-specific
	// preview anchors on the original HTTPS host identify a PDF candidate.
	var link antirobot.FulltextLink
	doc.Find("a[href]").EachWithBreak(func(_ int, a *goquery.Selection) bool {
		u, err := url.Parse(a.AttrOr("href", ""))
		if err != nil {
			return true
		}
		u = req.URL.ResolveReference(u)
		if u.Scheme != "https" || u.Host != req.URL.Host || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
			return true
		}
		if strings.ToLower(strings.TrimLeft(u.Path, "/")) != "cn/article/pdf/preview/"+doi+".pdf" {
			return true
		}
		link = antirobot.FulltextLink{Source: source, Kind: "pdf", URL: u.String()}
		return false
	})
	if link.URL == "" {
		return none, "empty"
	}
	return link, "hit"
}
