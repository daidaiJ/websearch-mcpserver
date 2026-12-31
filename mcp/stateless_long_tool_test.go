package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"websearch/pkg/config"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStatelessLongToolResponse(t *testing.T) {
	srv := NewMCPServer(config.Config{MCPStateless: true}, &mcp.ServerOptions{KeepAlive: 10 * time.Millisecond})
	mcp.AddTool(srv, &mcp.Tool{Name: "delayed", Description: "delay across ping interval"}, func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
		time.Sleep(120 * time.Millisecond)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, nil
	})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true})
	ts := httptest.NewServer(h)
	defer ts.Close()
	code, _, msg := mcpHTTPPost(t, &http.Client{Timeout: 3 * time.Second}, ts.URL, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delayed","arguments":{}}}`)
	if code != 200 || msg["result"] == nil {
		t.Fatalf("long tool response lost: %d %v", code, msg)
	}
}
