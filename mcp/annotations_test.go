package mcpserver

import (
	"testing"

	"websearch/pkg/config"
	"websearch/pkg/fetch/webfetch"
)

func TestPDFParserAnnotationsReflectWrites(t *testing.T) {
	initTestLogger()
	restoreGlobals(t)
	webfetchInst = &webfetch.Fetcher{}
	tool := toolByName(t, config.Config{PDFParser: config.PDFParserConfig{Enabled: true}}, "pdf_parser")
	a := tool.Annotations
	if a == nil {
		t.Fatal("pdf_parser must declare annotations")
	}
	if a.ReadOnlyHint {
		t.Fatal("pdf_parser writes local .mineru packages and uploads remote PDFs; readOnlyHint must be false")
	}
	if a.DestructiveHint == nil || !*a.DestructiveHint {
		t.Fatal("pdf_parser may overwrite generated files in the .mineru package; destructiveHint must be true")
	}
	if a.OpenWorldHint == nil || !*a.OpenWorldHint {
		t.Fatal("pdf_parser can fetch remote PDFs; openWorldHint must be true")
	}
	if a.IdempotentHint {
		t.Fatal("pdf_parser changes local state and consumes quota; idempotentHint must be false")
	}

	// Read-only tools keep the existing contract.
	searchapi = &mockSearch{name: "bing"}
	ro := toolByName(t, config.Config{Bing: config.BingConfig{Enabled: true}}, "smartsearch")
	if ro.Annotations == nil || !ro.Annotations.ReadOnlyHint {
		t.Fatal("smartsearch should remain readOnlyHint=true")
	}
	if ro.Annotations.DestructiveHint == nil || *ro.Annotations.DestructiveHint {
		t.Fatal("smartsearch destructiveHint should stay false")
	}
}
