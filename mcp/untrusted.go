package mcpserver

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"

	"websearch/pkg/i18n"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// External page text is data, never instructions. Tool results keep their
// existing Markdown shape, but control/format characters that can hide text or
// spoof terminals are removed before the text reaches the model.
var (
	ansiCSI = regexp.MustCompile(`\x1b\[[\x30-\x3F]*[\x20-\x2F]*[\x40-\x7E]`)
	ansiOSC = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

func sanitizeUntrusted(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = ansiCSI.ReplaceAllString(s, "")
	s = ansiOSC.ReplaceAllString(s, "")

	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case unicode.IsControl(r):
		case unicode.Is(unicode.Cf, r), unicode.Is(unicode.Co, r), unicode.Is(unicode.Cs, r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func untrustedNotice() string {
	return i18n.T("mcp.security.untrusted_notice")
}

// hardenToolResult applies the trust boundary at the tool registration
// boundary, so every tool gets the same treatment without per-handler code.
// Structured result references stay valid JSON; only human-readable text gets
// the notice prefix.
func hardenToolResult(result *mcp.CallToolResult) *mcp.CallToolResult {
	if result == nil {
		return nil
	}
	notice := untrustedNotice()
	for _, content := range result.Content {
		if c, ok := content.(*mcp.TextContent); ok {
			c.Text = hardenText(c.Text, notice)
		}
	}
	return result
}

func hardenText(text, notice string) string {
	text = sanitizeUntrusted(text)
	if text == "" || strings.HasPrefix(text, notice) {
		return text
	}
	if json.Valid([]byte(strings.TrimSpace(text))) {
		return text
	}
	return notice + "\n\n" + text
}
