package mcpserver

import (
	"context"
	"testing"
	"time"

	"websearch/pkg/trace"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestToolTraceMiddlewareTagsToolAndPassesTrace(t *testing.T) {
	var seen string
	next := func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method != "tools/call" {
			t.Fatalf("method = %q", method)
		}
		if trace.From(ctx) == nil {
			t.Fatal("trace missing from handler context")
		}
		end := trace.Begin(ctx, "stage")
		time.Sleep(time.Millisecond)
		end(nil)
		seen = toolName(req)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	}
	handler := toolTraceMiddleware()(next)
	req := &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{Name: "smartsearch"},
		Extra:  &mcp.RequestExtra{Header: map[string][]string{}},
	}
	if _, err := handler(context.Background(), "tools/call", req); err != nil {
		t.Fatal(err)
	}
	if seen != "smartsearch" {
		t.Fatalf("toolName = %q, want smartsearch", seen)
	}
}

func TestToolTraceMiddlewareSkipsNonToolMethods(t *testing.T) {
	called := false
	next := func(context.Context, string, mcp.Request) (mcp.Result, error) {
		called = true
		return nil, nil
	}
	handler := toolTraceMiddleware()(next)
	if _, err := handler(context.Background(), "tools/list", &mcp.CallToolRequest{}); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("non-tool method was not forwarded")
	}
}
