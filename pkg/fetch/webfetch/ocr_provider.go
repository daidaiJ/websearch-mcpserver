package webfetch

import (
	"context"

	"websearch/pkg/fetch/pdfocr"
)

// mineruOCRProvider adapts the existing MinerU client to pdfocr.Provider.
// Local file OCR uses the lightweight agent API (no token required); remote
// URLs use the precise API (token required).
type mineruOCRProvider struct {
	client mineruClient
	local  bool
	remote bool
}

// mineruClient is the subset used by the adapter; *mineru.Client satisfies it.
type mineruClient interface {
	HasToken() bool
	PageLimit() int
	ParseFileWithPages(ctx context.Context, filePath string, pages []int, maxPages int) (string, error)
	ParseURLWithPages(ctx context.Context, fileURL string, pages []int, maxPages int) (string, error)
}

func newMineruOCRProvider(client mineruClient, local, remote bool) *mineruOCRProvider {
	return &mineruOCRProvider{client: client, local: local, remote: remote}
}

func (p *mineruOCRProvider) Name() string { return "mineru" }

func (p *mineruOCRProvider) Available() bool {
	if p == nil || p.client == nil {
		return false
	}
	if p.local {
		return true
	}
	return p.remote && p.client.HasToken()
}

func (p *mineruOCRProvider) SupportsFile() bool { return p != nil && p.local }

func (p *mineruOCRProvider) SupportsURL() bool {
	return p != nil && p.remote && p.client != nil && p.client.HasToken()
}

func (p *mineruOCRProvider) Status() pdfocr.Status {
	status := pdfocr.Status{
		Name:         p.Name(),
		Available:    p.Available(),
		SupportsFile: p.SupportsFile(),
		SupportsURL:  p.SupportsURL(),
	}
	if p == nil || p.client == nil {
		status.Reason = "client not configured"
	} else if p.remote && !p.client.HasToken() {
		status.Reason = "token missing for remote URL"
	}
	return status
}

func (p *mineruOCRProvider) ParseFile(ctx context.Context, path string, pages []int, maxPages int) (*pdfocr.Result, error) {
	if !p.SupportsFile() {
		return nil, pdfocr.ErrUnsupported
	}
	md, err := p.client.ParseFileWithPages(ctx, path, pages, maxPages)
	if err != nil {
		return nil, err
	}
	return &pdfocr.Result{
		Markdown: md,
		Engine:   "mineru-ocr",
		Pages:    requestedPageCount(pages, maxPages),
		Preamble: mineruPageNote(pages, maxPages, true, 20),
	}, nil
}

func (p *mineruOCRProvider) ParseURL(ctx context.Context, rawURL string, pages []int, maxPages int) (*pdfocr.Result, error) {
	if !p.SupportsURL() {
		return nil, pdfocr.ErrUnsupported
	}
	md, err := p.client.ParseURLWithPages(ctx, rawURL, pages, maxPages)
	if err != nil {
		return nil, err
	}
	return &pdfocr.Result{
		Markdown: md,
		Engine:   "mineru-remote",
		Pages:    requestedPageCount(pages, maxPages),
		Preamble: mineruPageNote(pages, maxPages, false, p.client.PageLimit()),
	}, nil
}

func requestedPageCount(pages []int, maxPages int) int {
	if len(pages) > 0 {
		return len(pages)
	}
	if maxPages > 0 {
		return maxPages
	}
	return 0
}
