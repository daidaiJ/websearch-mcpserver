package mcpserver

import "github.com/modelcontextprotocol/go-sdk/mcp"

// readOnlyAnnotations describes tools that only read data. openWorld marks
// tools whose results depend on external/unbounded sources; idempotent marks
// repeat reads whose result does not change between calls.
func readOnlyAnnotations(openWorld, idempotent bool) *mcp.ToolAnnotations {
	destructive := false
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: &destructive,
		IdempotentHint:  idempotent,
		OpenWorldHint:   &openWorld,
	}
}
