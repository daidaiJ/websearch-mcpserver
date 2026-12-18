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

// mutatingAnnotations describes tools that write local state or remote
// resources. openWorld marks tools whose inputs touch external/unbounded
// sources; destructive marks tools that may overwrite generated files on disk;
// idempotent marks repeated calls with the same inputs that do not change state.
func mutatingAnnotations(openWorld, destructive, idempotent bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: &destructive,
		IdempotentHint:  idempotent,
		OpenWorldHint:   &openWorld,
	}
}
