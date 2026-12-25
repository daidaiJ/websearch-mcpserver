package mcpserver

import (
	"strings"
	"unicode/utf8"

	"websearch/pkg/fetch"
	"websearch/pkg/i18n"
	"websearch/pkg/log"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// toolResponseBudgetChars is the unified inline limit for tool text responses.
// Oversized output is written to a search-*.md dump and referenced through
// result_ref, keeping a head/tail preview so leading context and trailing
// failure lists stay visible. smartsearch single-query uses its own ranked
// dump (same 32768 default) and batch output is budgeted here.
const toolResponseBudgetChars = 32768

const minBudgetPreviewChars = 256

// capToolResponseText budgets every oversized text content in result in place.
// It runs before hardenToolResult so saved files keep the raw tool output.
func capToolResponseText(result *mcp.CallToolResult) {
	if result == nil {
		return
	}
	var texts []*mcp.TextContent
	total := 0
	for _, content := range result.Content {
		if c, ok := content.(*mcp.TextContent); ok {
			texts = append(texts, c)
			total += utf8.RuneCountInString(c.Text)
		}
	}
	if total <= toolResponseBudgetChars || len(texts) == 0 {
		return
	}
	if len(texts) == 1 {
		texts[0].Text = budgetToolResponseText(texts[0].Text, toolResponseBudgetChars)
		return
	}
	parts := make([]string, len(texts))
	for i, c := range texts {
		parts[i] = c.Text
	}
	texts[0].Text = budgetToolResponseText(strings.Join(parts, "\n\n"), toolResponseBudgetChars)
	drop := make(map[*mcp.TextContent]bool, len(texts)-1)
	for _, c := range texts[1:] {
		drop[c] = true
	}
	kept := result.Content[:0]
	for _, content := range result.Content {
		if c, ok := content.(*mcp.TextContent); ok && drop[c] {
			continue
		}
		kept = append(kept, content)
	}
	result.Content = kept
}

// budgetToolResponseText saves text to a dump file and returns a notice plus a
// head/tail preview bounded by limit. Persist failures fall back to inline text
// so content is never silently lost.
func budgetToolResponseText(text string, limit int) string {
	if limit <= 0 {
		limit = toolResponseBudgetChars
	}
	total := utf8.RuneCountInString(text)
	if total <= limit {
		return text
	}
	path, err := writeSearchDump(text)
	if err != nil {
		log.ErrorT("log.mcp.tool_response_persist_failed_falling_back", "err", err)
		return text
	}
	hint, err := resultFileNotice(path, fetch.SearchOutputTTL, int64(total), "markdown")
	if err != nil {
		log.ErrorT("log.mcp.tool_response_persist_failed_falling_back", "err", err)
		return text
	}
	log.InfoT("log.mcp.tool_response_persisted_over_limit", "chars", total, "limit", limit, "path", path)

	header := i18n.T("tool.response.overflow_notice", "Chars", total, "Limit", limit)
	pathLine := i18n.T("tool.dump.file_path", "Path", path)
	fixed := header + "\n\n" + pathLine + "\n\n" + hint
	marker := i18n.T("tool.response.omitted_marker")
	const previewSeparator = "\n\n---\n\n"
	avail := limit - utf8.RuneCountInString(fixed) - utf8.RuneCountInString(marker) - utf8.RuneCountInString(previewSeparator)
	if avail < minBudgetPreviewChars {
		return fixed
	}
	head, tail := budgetPreviewSlices([]rune(text), avail)
	if head == "" && tail == "" {
		return fixed
	}
	return fixed + previewSeparator + head + marker + tail
}

// budgetPreviewSlices splits avail runes into head/tail previews, snapping to
// newline boundaries when that keeps most of the allowance.
func budgetPreviewSlices(runes []rune, avail int) (string, string) {
	if avail <= 0 || len(runes) == 0 {
		return "", ""
	}
	headN := avail / 2
	tailN := avail - headN
	if headN > len(runes) {
		headN = len(runes)
	}
	if tailN > len(runes) {
		tailN = len(runes)
	}
	head := string(runes[:headN])
	if idx := strings.LastIndex(head, "\n"); idx >= headN/2 {
		head = head[:idx]
	}
	tailStart := len(runes) - tailN
	if tailStart < headN {
		tailStart = headN
	}
	tail := string(runes[tailStart:])
	if idx := strings.Index(tail, "\n"); idx >= 0 && idx <= tailN/2 {
		tail = tail[idx+1:]
	}
	return strings.TrimRight(head, "\n"), strings.TrimLeft(tail, "\n")
}
