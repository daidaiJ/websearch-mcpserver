package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"websearch/pkg/config"
	"websearch/pkg/fetch/webfetch"
	"websearch/pkg/telemetry"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func listToolsWithConf(t *testing.T, conf config.Config) []*mcp.Tool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t1, t2 := mcp.NewInMemoryTransports()
	ss, err := NewMCPServer(conf, nil).Connect(ctx, t1, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res.Tools
}

func schemaProperties(t *testing.T, tool *mcp.Tool) map[string]any {
	t.Helper()
	data, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	return schema.Properties
}

func fullProjectParamConf(projectParam *bool) config.Config {
	return config.Config{
		Bing:            config.BingConfig{Enabled: true},
		Academic:        config.AcademicConfig{Enabled: true},
		PDFParser:       config.PDFParserConfig{Enabled: true},
		MCPProjectParam: projectParam,
	}
}

func TestProjectParamSchemaToggle(t *testing.T) {
	initTestLogger()
	restoreGlobals(t)
	searchapi = &mockSearch{name: "bing"}
	academicSearcher = &mockAcademic{engines: []string{"arxiv"}}
	webfetchInst = &webfetch.Fetcher{}

	for _, tc := range []struct {
		name string
		val  *bool
		want bool
	}{
		{"default", nil, true},
		{"explicit true", boolPointer(true), true},
		{"explicit false", boolPointer(false), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := listToolsWithConf(t, fullProjectParamConf(tc.val))
			if len(tools) < 4 {
				t.Fatalf("expected full tool set, got %d", len(tools))
			}
			for _, tool := range tools {
				_, hasProject := schemaProperties(t, tool)["project"]
				if hasProject != tc.want {
					t.Errorf("tool %s project property = %v, want %v", tool.Name, hasProject, tc.want)
				}
			}
		})
	}
}

func boolPointer(v bool) *bool { return &v }

func TestProjectParamDisabledRejectsArgumentButHeaderStillAttributed(t *testing.T) {
	initTestLogger()
	restoreGlobals(t)
	store, err := telemetry.Open(filepath.Join(t.TempDir(), "usage.db"), 30)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	conf := fullProjectParamConf(boolPointer(false))
	conf.MCPStateless = true
	searchapi = &mockSearch{name: "bing"}
	srv := NewMCPServer(conf, nil)
	called := 0
	addTool(srv, &mcp.Tool{Name: "probe_project"}, func(ctx context.Context, req *mcp.CallToolRequest, args projectParams) (*mcp.CallToolResult, any, error) {
		called++
		store.RecordContext(ctx, telemetry.Event{Kind: "tool", Tool: "probe_project", Success: true})
		return textResult("ok"), nil, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true})
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()
	client := &http.Client{Timeout: 5 * time.Second}

	code, _, msg := mcpHTTPPost(t, client, httpSrv.URL,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"probe_project","arguments":{}}}`,
		"X-WebSearch-Project", "FP")
	if code != 200 || msg["error"] != nil || msg["result"].(map[string]any)["isError"] == true {
		t.Fatalf("header-attributed call failed: %d %+v", code, msg)
	}
	if called != 1 {
		t.Fatalf("handler calls=%d, want 1", called)
	}
	events, err := store.RecentFiltered(telemetry.EventFilter{Kind: "tool", Limit: 5})
	if err != nil || len(events) != 1 || events[0].Project != "FP" {
		t.Fatalf("header project attribution lost after hiding schema param: %+v %v", events, err)
	}

	code, _, msg = mcpHTTPPost(t, client, httpSrv.URL,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"probe_project","arguments":{"project":"FP"}}}`)
	if code != 200 {
		t.Fatalf("schema rejection HTTP status: %d", code)
	}
	if msg["error"] == nil && msg["result"].(map[string]any)["isError"] != true {
		t.Fatalf("hidden project argument must be rejected: %+v", msg)
	}
	if called != 1 {
		t.Fatalf("handler must not run after schema rejection, called=%d", called)
	}
}
