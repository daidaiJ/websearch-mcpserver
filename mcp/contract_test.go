package mcpserver

// Standardized MCP server contract tests using the official go-sdk client.
// The same checks run over every supported transport:
//   - in-memory pipes (unit/CI baseline)
//   - Streamable HTTP stateful (Mcp-Session-Id)
//   - Streamable HTTP stateless (mcp_stateless)
//   - stdio via a helper subprocess (RunStdio + CommandTransport)

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"websearch/pkg/config"
	"websearch/pkg/fetch/webfetch"
	"websearch/pkg/i18n"
	"websearch/pkg/search"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type contractOptions struct {
	stateless      bool
	projectParam   *bool
	authToken      string
	clientHeaders  map[string]string
	largeResults   bool
	inlineMaxChars int
	dumpDir        string
}

type contractTransport struct {
	name      string
	stateless bool
	connect   func(t *testing.T, conf config.Config, opts contractOptions) *mcp.ClientSession
}

func contractBool(v bool) *bool { return &v }

func contractConfig(opts contractOptions) config.Config {
	return config.Config{
		Bing:            config.BingConfig{Enabled: true},
		Academic:        config.AcademicConfig{Enabled: true},
		PDFParser:       config.PDFParserConfig{Enabled: true},
		CleanFetch:      config.CleanFetchConfig{Enabled: false, FileOutputDir: opts.dumpDir},
		MCPStateless:    opts.stateless,
		MCPProjectParam: opts.projectParam,
		AuthToken:       opts.authToken,
	}
}

// contractSearch is a deterministic SearchInf that renders content inline, so
// the same fixture exercises normal formatting and oversized result dumping.
type contractSearch struct {
	name    string
	results []search.SearchResult
}

func (s *contractSearch) Name() string { return s.name }
func (s *contractSearch) Search(query string) (string, error) {
	results, err := s.SearchRaw(query)
	if err != nil {
		return "", err
	}
	return s.MergeContent(query, results)
}
func (s *contractSearch) SearchRaw(string) ([]search.SearchResult, error) {
	return s.results, nil
}
func (s *contractSearch) MergeContent(query string, results []search.SearchResult) (string, error) {
	var b strings.Builder
	b.WriteString("#搜索结果\n查询: " + query + "\n")
	for i, r := range results {
		fmt.Fprintf(&b, "\n## 结果 %d\n标题: %s\nURL: %s\n内容: %s\n", i+1, r.Title, r.Url, r.Content)
	}
	return b.String(), nil
}

// installContractGlobals fills the package-level search/tool state for a
// deterministic contract fixture. Callers that share a process should call
// restoreGlobals first; the stdio helper process starts from zero globals.
func installContractGlobals(opts contractOptions) {
	results := []search.SearchResult{{Title: "Go generics", Url: "https://example.com/go", Content: "body"}}
	if opts.largeResults {
		results = append(results, search.SearchResult{
			Title:   "Large result",
			Url:     "https://example.com/large",
			Content: strings.Repeat("LARGE_BODY_", 80),
		})
	}
	searchapi = &contractSearch{name: "mock", results: results}
	academicSearcher = &mockAcademic{engines: []string{"arxiv"}}
	webfetchInst = &webfetch.Fetcher{}
	searchGroup = nil
	fallbackSearch = nil
	summarizerInst = nil
	cacheInst = nil
	cacheNamespace = ""
	jinaInst = nil
	webfetchLazyCfg = nil
	historyInst = nil
	everythingInst = nil
	everythingLazyCfg = nil
	smartSearchConf = config.SmartSearchConfig{InlineMaxChars: opts.inlineMaxChars}
	searchDumpDir = opts.dumpDir
}

func setupContract(t *testing.T, opts contractOptions) {
	t.Helper()
	initTestLogger()
	restoreGlobals(t)
	oldDump := searchDumpDir
	t.Cleanup(func() { searchDumpDir = oldDump })
	installContractGlobals(opts)
}

func connectMemoryContract(t *testing.T, conf config.Config, _ contractOptions) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	server := NewMCPServer(conf, nil)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("in-memory server connect: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	clientSession, err := mcp.NewClient(&mcp.Implementation{Name: "contract-client", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("in-memory client connect: %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })
	return clientSession
}

type contractHeaderTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t *contractHeaderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	for k, v := range t.headers {
		clone.Header.Set(k, v)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func tryConnectHTTPContract(t *testing.T, conf config.Config, opts contractOptions) (*mcp.ClientSession, error) {
	t.Helper()
	mux := http.NewServeMux()
	RegisterRouter(mux, conf)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	httpClient := &http.Client{Timeout: 10 * time.Second}
	if len(opts.clientHeaders) > 0 {
		httpClient.Transport = &contractHeaderTransport{base: http.DefaultTransport, headers: opts.clientHeaders}
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	transport := &mcp.StreamableClientTransport{
		Endpoint:             srv.URL + "/mcp",
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "contract-client", Version: "1"}, nil).Connect(ctx, transport, nil)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, nil
}

func connectHTTPContract(stateless bool) func(*testing.T, config.Config, contractOptions) *mcp.ClientSession {
	return func(t *testing.T, conf config.Config, opts contractOptions) *mcp.ClientSession {
		t.Helper()
		session, err := tryConnectHTTPContract(t, conf, opts)
		if err != nil {
			t.Fatalf("streamable HTTP (stateless=%v) connect: %v", stateless, err)
		}
		return session
	}
}

func connectStdioContract(t *testing.T, conf config.Config, opts contractOptions) *mcp.ClientSession {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPContractStdioHelperProcess$")
	cmd.Env = append(os.Environ(),
		"WS_CONTRACT_HELPER=1",
		"WS_CONTRACT_PROJECT_PARAM="+strconv.FormatBool(conf.ProjectParamEnabled()),
		"WS_CONTRACT_LARGE="+strconv.FormatBool(opts.largeResults),
		"WS_CONTRACT_INLINE_MAX="+strconv.Itoa(opts.inlineMaxChars),
		"WS_CONTRACT_DUMP_DIR="+opts.dumpDir,
	)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "contract-client", Version: "1"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("stdio connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// TestMCPContractStdioHelperProcess is the server side of the stdio contract
// transport. It returns immediately during normal test runs and only starts
// RunStdio when launched by connectStdioContract.
func TestMCPContractStdioHelperProcess(t *testing.T) {
	if os.Getenv("WS_CONTRACT_HELPER") != "1" {
		return
	}
	initTestLogger()
	opts := contractOptions{
		largeResults: os.Getenv("WS_CONTRACT_LARGE") == "true",
		dumpDir:      os.Getenv("WS_CONTRACT_DUMP_DIR"),
	}
	if v := os.Getenv("WS_CONTRACT_PROJECT_PARAM"); v != "" {
		opts.projectParam = contractBool(v == "true")
	}
	if v := os.Getenv("WS_CONTRACT_INLINE_MAX"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			opts.inlineMaxChars = n
		}
	}
	installContractGlobals(opts)
	if err := RunStdio(context.Background(), contractConfig(opts)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func contractTransports() []contractTransport {
	return []contractTransport{
		{name: "in-memory", connect: connectMemoryContract},
		{name: "streamable-http-stateful", stateless: false, connect: connectHTTPContract(false)},
		{name: "streamable-http-stateless", stateless: true, connect: connectHTTPContract(true)},
		{name: "stdio", connect: connectStdioContract},
	}
}

func contractToolText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

type contractInputSchema struct {
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties"`
	Required   []string       `json:"required"`
}

func parseContractSchema(t *testing.T, tool *mcp.Tool) contractInputSchema {
	t.Helper()
	data, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatalf("%s: marshal input schema: %v", tool.Name, err)
	}
	var schema contractInputSchema
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("%s: unmarshal input schema: %v", tool.Name, err)
	}
	if schema.Type != "object" {
		t.Fatalf("%s: input schema type = %q, want object (raw=%s)", tool.Name, schema.Type, data)
	}
	if len(schema.Properties) == 0 {
		t.Fatalf("%s: input schema has no properties (raw=%s)", tool.Name, data)
	}
	for _, name := range schema.Required {
		if _, ok := schema.Properties[name]; !ok {
			t.Fatalf("%s: required property %q missing from properties (raw=%s)", tool.Name, name, data)
		}
	}
	return schema
}

func listContractTools(t *testing.T, ctx context.Context, cs *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	out := make(map[string]*mcp.Tool, len(res.Tools))
	for _, tool := range res.Tools {
		out[tool.Name] = tool
	}
	return out
}

func runBaseContractChecks(t *testing.T, cs *mcp.ClientSession) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	initRes := cs.InitializeResult()
	if initRes == nil || initRes.ServerInfo == nil {
		t.Fatal("initialize result missing serverInfo")
	}
	if initRes.ServerInfo.Name != "websearch server" {
		t.Fatalf("server name = %q, want websearch server", initRes.ServerInfo.Name)
	}
	if strings.TrimSpace(initRes.Instructions) == "" {
		t.Fatal("initialize instructions must not be empty")
	}

	tools := listContractTools(t, ctx, cs)
	expected := []string{"smartsearch", "academicsearch", "cleanfetch", "pdf_parser"}
	if len(tools) != len(expected) {
		names := make([]string, 0, len(tools))
		for name := range tools {
			names = append(names, name)
		}
		t.Fatalf("registered tools = %v, want exactly %v", names, expected)
	}
	for _, name := range expected {
		tool := tools[name]
		if tool == nil {
			t.Fatalf("missing tool %s", name)
		}
		if strings.TrimSpace(tool.Description) == "" {
			t.Errorf("%s: description must not be empty", name)
		}
		schema := parseContractSchema(t, tool)
		if _, ok := schema.Properties["project"]; !ok {
			t.Errorf("%s: project property missing when project param is enabled", name)
		}
		if tool.Annotations == nil {
			t.Fatalf("%s: annotations missing", name)
		}
		ann := tool.Annotations
		switch name {
		case "smartsearch", "academicsearch", "cleanfetch":
			if !ann.ReadOnlyHint {
				t.Errorf("%s: ReadOnlyHint = false, want true", name)
			}
			if ann.DestructiveHint == nil || *ann.DestructiveHint {
				t.Errorf("%s: DestructiveHint = %v, want false", name, ann.DestructiveHint)
			}
			if ann.IdempotentHint {
				t.Errorf("%s: IdempotentHint = true, want false", name)
			}
			if ann.OpenWorldHint == nil || !*ann.OpenWorldHint {
				t.Errorf("%s: OpenWorldHint = %v, want true", name, ann.OpenWorldHint)
			}
		case "pdf_parser":
			if ann.ReadOnlyHint {
				t.Errorf("pdf_parser: ReadOnlyHint = true, want false")
			}
			if ann.DestructiveHint == nil || !*ann.DestructiveHint {
				t.Errorf("pdf_parser: DestructiveHint = %v, want true", ann.DestructiveHint)
			}
			if ann.IdempotentHint {
				t.Errorf("pdf_parser: IdempotentHint = true, want false")
			}
			if ann.OpenWorldHint == nil || !*ann.OpenWorldHint {
				t.Errorf("pdf_parser: OpenWorldHint = %v, want true", ann.OpenWorldHint)
			}
		}
	}

	// Successful tools/call with the schema-visible project argument.
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "smartsearch",
		Arguments: map[string]any{"query": "contract test", "depth": "fast", "project": "contract"},
	})
	if err != nil {
		t.Fatalf("smartsearch call: %v", err)
	}
	if res == nil || res.IsError {
		t.Fatalf("smartsearch returned error: %+v", res)
	}
	text := contractToolText(res)
	if !strings.Contains(text, "Go generics") || !strings.Contains(text, "https://example.com/go") {
		t.Fatalf("smartsearch response missing fixture result: %q", text)
	}

	// Explicit time_range on a provider without time support yields the notice.
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "smartsearch",
		Arguments: map[string]any{"query": "contract time", "time_range": 1, "depth": "fast"},
	})
	if err != nil || res == nil || res.IsError {
		t.Fatalf("time_range call err=%v res=%+v", err, res)
	}
	wantNotice := strings.TrimSpace(i18n.T("tool.search.time_range_not_applied", "Mode", "mock", "Months", 1))
	if got := contractToolText(res); !strings.Contains(got, wantNotice) {
		t.Fatalf("time_range notice missing; want %q in %q", wantNotice, got)
	}

	// Read-only observation resources.
	listRes, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("resources/list: %v", err)
	}
	uris := map[string]bool{}
	for _, r := range listRes.Resources {
		uris[r.URI] = true
	}
	for _, uri := range []string{"search://capabilities", "search://health"} {
		if !uris[uri] {
			t.Errorf("resources/list missing %s (got %v)", uri, uris)
		}
	}
	capRes, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "search://capabilities"})
	if err != nil || len(capRes.Contents) == 0 || !strings.Contains(capRes.Contents[0].Text, "# websearch-mcpserver") {
		t.Fatalf("resources/read capabilities failed: %v %+v", err, capRes)
	}
	healthRes, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "search://health"})
	if err != nil || len(healthRes.Contents) == 0 || !json.Valid([]byte(healthRes.Contents[0].Text)) {
		t.Fatalf("resources/read health failed: %v %+v", err, healthRes)
	}
}

func TestMCPContract(t *testing.T) {
	for _, tr := range contractTransports() {
		t.Run(tr.name, func(t *testing.T) {
			opts := contractOptions{stateless: tr.stateless, dumpDir: t.TempDir()}
			setupContract(t, opts)
			cs := tr.connect(t, contractConfig(opts), opts)
			runBaseContractChecks(t, cs)
		})
	}
}

// TestMCPContractToolErrors uses a fresh connection per error because the
// go-sdk Streamable HTTP client (v1.7.0) marks the connection failed after a
// non-2xx JSON-RPC error response in stateless mode.
func TestMCPContractToolErrors(t *testing.T) {
	for _, tr := range contractTransports() {
		t.Run(tr.name, func(t *testing.T) {
			opts := contractOptions{stateless: tr.stateless, dumpDir: t.TempDir()}
			setupContract(t, opts)
			conf := contractConfig(opts)
			for _, tc := range []struct {
				name   string
				params *mcp.CallToolParams
			}{
				{"missing query", &mcp.CallToolParams{Name: "smartsearch", Arguments: map[string]any{}}},
				{"wrong argument type", &mcp.CallToolParams{Name: "smartsearch", Arguments: map[string]any{"query": 42}}},
				{"unknown tool", &mcp.CallToolParams{Name: "contract_missing_tool", Arguments: map[string]any{}}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					cs := tr.connect(t, conf, opts)
					ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer cancel()
					callRes, callErr := cs.CallTool(ctx, tc.params)
					if callErr == nil && (callRes == nil || !callRes.IsError) {
						t.Fatalf("expected CallTool error or isError result, got %+v", callRes)
					}
				})
			}
		})
	}
}

func TestMCPContractProjectParamDisabled(t *testing.T) {
	for _, tr := range contractTransports() {
		t.Run(tr.name, func(t *testing.T) {
			opts := contractOptions{stateless: tr.stateless, projectParam: contractBool(false), dumpDir: t.TempDir()}
			setupContract(t, opts)
			cs := tr.connect(t, contractConfig(opts), opts)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			tools := listContractTools(t, ctx, cs)
			for name, tool := range tools {
				schema := parseContractSchema(t, tool)
				if _, ok := schema.Properties["project"]; ok {
					t.Errorf("%s: project property must be hidden when disabled", name)
				}
			}
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{
				Name:      "smartsearch",
				Arguments: map[string]any{"query": "contract no project", "depth": "fast"},
			})
			if err != nil || res == nil || res.IsError {
				t.Fatalf("call without project failed: err=%v res=%+v", err, res)
			}
			res, err = cs.CallTool(ctx, &mcp.CallToolParams{
				Name:      "smartsearch",
				Arguments: map[string]any{"query": "contract reject", "project": "FP"},
			})
			if err == nil && (res == nil || !res.IsError) {
				t.Fatalf("hidden project argument must be rejected: %+v", res)
			}
		})
	}
}

func readContractSavedResult(t *testing.T, ctx context.Context, cs *mcp.ClientSession, ref string, limit int) string {
	t.Helper()
	var out strings.Builder
	offset := 0
	for i := 0; i < 100; i++ {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{
			Name: "cleanfetch",
			Arguments: map[string]any{
				"result_ref": ref,
				"offset":     offset,
				"limit":      limit,
			},
		})
		if err != nil || res == nil || res.IsError {
			t.Fatalf("cleanfetch result_ref call failed: err=%v res=%+v", err, res)
		}
		var page struct {
			Content    string `json:"content"`
			NextOffset int    `json:"next_offset"`
			EOF        bool   `json:"eof"`
		}
		if err := json.Unmarshal([]byte(contractToolText(res)), &page); err != nil {
			t.Fatalf("decode saved result page: %v (%q)", err, contractToolText(res))
		}
		out.WriteString(page.Content)
		if page.EOF {
			return out.String()
		}
		offset = page.NextOffset
	}
	t.Fatal("saved result pagination did not reach eof")
	return ""
}

func TestMCPContractResultBudgetAndResultRef(t *testing.T) {
	for _, tr := range contractTransports() {
		t.Run(tr.name, func(t *testing.T) {
			opts := contractOptions{
				stateless:      tr.stateless,
				largeResults:   true,
				inlineMaxChars: 120,
				dumpDir:        t.TempDir(),
			}
			setupContract(t, opts)
			cs := tr.connect(t, contractConfig(opts), opts)
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()

			res, err := cs.CallTool(ctx, &mcp.CallToolParams{
				Name:      "smartsearch",
				Arguments: map[string]any{"query": "contract large", "depth": "fast"},
			})
			if err != nil || res == nil || res.IsError {
				t.Fatalf("large smartsearch failed: err=%v res=%+v", err, res)
			}
			text := contractToolText(res)
			if n := len([]rune(text)); n > toolResponseBudgetChars {
				t.Fatalf("response = %d runes, exceeds unified budget %d", n, toolResponseBudgetChars)
			}
			if !strings.Contains(text, "result_ref") {
				t.Fatalf("oversized response must carry result_ref notice: %q", text)
			}
			ref := resultRefFromNotice(t, text)
			body := readContractSavedResult(t, ctx, cs, ref, 256)
			if !strings.Contains(body, "LARGE_BODY_") {
				t.Fatalf("saved result body missing fixture content (len=%d)", len(body))
			}
		})
	}
}

func TestMCPContractStreamableHTTPAuth(t *testing.T) {
	for _, stateless := range []bool{false, true} {
		name := map[bool]string{false: "stateful", true: "stateless"}[stateless]
		t.Run(name, func(t *testing.T) {
			base := contractOptions{stateless: stateless, authToken: "contract-token", dumpDir: t.TempDir()}
			setupContract(t, base)
			conf := contractConfig(base)

			noAuth := base
			if _, err := tryConnectHTTPContract(t, conf, noAuth); err == nil {
				t.Fatal("missing token must be rejected")
			}
			badAuth := base
			badAuth.clientHeaders = map[string]string{"Authorization": "Bearer wrong-token"}
			if _, err := tryConnectHTTPContract(t, conf, badAuth); err == nil {
				t.Fatal("wrong token must be rejected")
			}

			for _, headers := range []map[string]string{
				{"Authorization": "Bearer contract-token"},
				{"X-API-Key": "contract-token"},
			} {
				opts := base
				opts.clientHeaders = headers
				cs, err := tryConnectHTTPContract(t, conf, opts)
				if err != nil {
					t.Fatalf("connect with %v: %v", headers, err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				tools := listContractTools(t, ctx, cs)
				cancel()
				if len(tools) != 4 {
					t.Fatalf("authenticated tools/list returned %d tools, want 4", len(tools))
				}
			}
		})
	}
}
