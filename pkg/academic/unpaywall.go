package academic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"websearch/pkg/antirobot"
)

type unpaywallResp struct {
	DOI            string         `json:"doi"`
	Locations      []unpaywallLoc `json:"oa_locations"`
	IsOA           bool           `json:"is_oa"`
	BestOALocation *unpaywallLoc  `json:"best_oa_location"`
}

type unpaywallLoc struct {
	URL       string `json:"url"`
	Landing   string `json:"url_for_landing_page"`
	URLForPDF string `json:"url_for_pdf"`
}

// UnpaywallPDF 查询合法 OA PDF。email 为空时不发请求。
func UnpaywallPDF(ctx context.Context, doi, email string) (string, error) {
	links, err := UnpaywallFulltext(ctx, doi, email)
	return firstMetadataPDF(links), err
}

// UnpaywallFulltext returns OA candidates without requesting any repository contents.
func UnpaywallFulltext(ctx context.Context, doi, email string) ([]antirobot.FulltextLink, error) {
	email = strings.TrimSpace(email)
	doi = stringsTrimDOI(doi)
	if email == "" || doi == "" {
		return nil, nil
	}
	select {
	case unpaywallGate <- struct{}{}:
		defer func() { <-unpaywallGate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	u := fmt.Sprintf("%s/%s?email=%s", unpaywallAPI, url.PathEscape(doi), url.QueryEscape(email))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := academicRequest(lookupClient, req, "unpaywall")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("unpaywall HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var parsed unpaywallResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if !parsed.IsOA || (parsed.DOI != "" && antirobot.NormalizeDOI(doi) != antirobot.NormalizeDOI(parsed.DOI)) {
		return nil, nil
	}
	locations := parsed.Locations
	if parsed.BestOALocation != nil {
		locations = append([]unpaywallLoc{*parsed.BestOALocation}, locations...)
	}
	var links []antirobot.FulltextLink
	for _, loc := range locations {
		links = antirobot.AddFulltext(links, antirobot.FulltextLink{URL: loc.URLForPDF, Source: "unpaywall", Kind: "pdf"})
	}
	for _, loc := range locations {
		for _, raw := range []string{loc.Landing, loc.URL} {
			links = antirobot.AddFulltext(links, antirobot.FulltextLink{URL: raw, Source: "unpaywall", Kind: "landing"})
		}
	}
	return links, nil
}
