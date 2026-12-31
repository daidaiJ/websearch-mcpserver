package academic

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type cnRoundTrip func(*http.Request) (*http.Response, error)

func (f cnRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDiscoverCN(t *testing.T) {
	const doi = "10.11728/cjss2026-0089"
	const meta = `<meta name="citation_doi" content="` + doi + `">`
	const pdf = `<a href="//www.cjss.ac.cn//cn/article/pdf/preview/` + doi + `.pdf">PDF</a>`
	for _, tc := range []struct {
		name, body, status string
		code               int
	}{
		{"preview", meta + pdf, "hit", 200},
		{"wrong_article", strings.Replace(meta, doi, "10.11728/cjss2026-0001", 1) + pdf, "empty", 200},
		{"ref_only", pdf, "empty", 200},
		{"url_injection", meta + strings.Replace(pdf, "www.cjss.ac.cn", "www.cjss.ac.cn@127.0.0.1", 1), "empty", 200},
		{"wrong_preview", meta + strings.Replace(pdf, doi, "10.11728/cjss2026-0001", 1), "empty", 200},
		{"misleading_meta", meta + `<meta name="citation_pdf_url" content="https://www.cjss.ac.cn/cn/article/doi/` + doi + `">`, "empty", 200},
		{"limit", meta + pdf, "http_429", 429},
		{"redirect", "", "http_302", 302},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := *cnClient
			c.Transport = cnRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != "https://www.cjss.ac.cn/cn/article/doi/"+doi {
					t.Fatal(r.URL)
				}
				return &http.Response{StatusCode: tc.code, Header: http.Header{"Location": {"http://127.0.0.1/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			got, status := discoverCN(t.Context(), "https://doi.org/"+strings.ToUpper(doi), &c)
			if status["cjss"] != tc.status || (len(got) > 0) != (tc.status == "hit") {
				t.Fatalf("%v %v", got, status)
			}
		})
	}
	for _, d := range []string{"10.1038/20624", doi + "?url=https://example.org", doi + "/../admin"} {
		if links, status := discoverCN(t.Context(), d, nil); len(links) != 0 || len(status) != 0 {
			t.Fatal(d)
		}
	}
	for _, ip := range []string{"127.0.0.1:443", "[::1]:443", "10.0.0.1:443", "169.254.169.254:443", "[fc00::1]:443"} {
		if cnPublicAddress(context.Background(), "tcp", ip, nil) == nil {
			t.Fatal(ip)
		}
	}
}

func TestDiscoverCNLive(t *testing.T) {
	if testing.Short() || os.Getenv("WEBSEARCH_TEST_CN_LIVE") != "1" {
		t.Skip("opt-in live test")
	}
	for _, tc := range []struct{ doi, kind string }{
		{"10.11728/cjss2026-0089", "pdf"}, {"10.16383/j.aas.c250473", "pdf"}, {"10.13328/j.cnki.jos.007613", "pdf"}, {"10.12074/202612.00836", "landing"},
	} {
		t.Run(tc.doi, func(t *testing.T) {
			links, s := DiscoverCN(t.Context(), tc.doi)
			if len(links) != 1 || links[0].Kind != tc.kind {
				t.Fatalf("%v %v", links, s)
			}
			t.Log(links)
			if tc.kind == "pdf" {
				resp, err := cnClient.Get(links[0].URL)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				b, err := io.ReadAll(io.LimitReader(resp.Body, 5))
				if err != nil || string(b) != "%PDF-" {
					t.Errorf("no PDF header, status %d", resp.StatusCode)
				}
			}
		})
	}
}
