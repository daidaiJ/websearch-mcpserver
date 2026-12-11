package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"websearch/pkg/search"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestProgressNotificationsCarrySearchThenFetchItems(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "progress-test", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "probe"}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		notifier := newProgressNotifier(ctx, req, 2)
		defer notifier.Close()
		notifier.list("search", []progressItem{
			{Index: 1, Title: "First", URL: "https://example.com/1", Score: 0.9, Status: "pending", Snippet: "snippet"},
		})
		notifier.item(progressItem{
			Index: 1, Title: "First", URL: "https://example.com/1", Score: 0.9, Status: "ok", Content: "body", Chars: 4,
		})
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, nil
	})

	notifications := make(chan *mcp.ProgressNotificationParams, 4)
	client := mcp.NewClient(&mcp.Implementation{Name: "progress-client", Version: "1"}, &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			notifications <- req.Params
		},
	})
	ct, st := mcp.NewInMemoryTransports()
	if _, err := server.Connect(context.Background(), st, nil); err != nil {
		t.Fatal(err)
	}
	session, err := client.Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	params := &mcp.CallToolParams{Name: "probe", Arguments: map[string]any{}}
	params.SetProgressToken("test-progress")
	if _, err := session.CallTool(context.Background(), params); err != nil {
		t.Fatal(err)
	}

	var got []progressPayload
	for len(got) < 2 {
		select {
		case n := <-notifications:
			var payload progressPayload
			if err := json.Unmarshal([]byte(n.Message), &payload); err != nil {
				t.Fatalf("progress message is not JSON: %q: %v", n.Message, err)
			}
			got = append(got, payload)
		case <-time.After(2 * time.Second):
			t.Fatalf("received %d/2 progress notifications", len(got))
		}
	}
	if got[0].Phase != "search" || len(got[0].Items) != 1 || got[0].Items[0].Snippet != "snippet" || got[0].Items[0].Score != 0.9 {
		t.Fatalf("search progress = %+v", got[0])
	}
	if got[1].Phase != "fetch" || len(got[1].Items) != 1 || got[1].Items[0].Content != "body" || got[1].Items[0].Score != 0.9 {
		t.Fatalf("fetch progress = %+v", got[1])
	}
}

func TestProgressEnqueueDoesNotBlockOnStuckWriter(t *testing.T) {
	n := &progressNotifier{
		total:      8,
		base:       context.Background(),
		queue:      make(chan progressMessage, 1),
		writerDone: make(chan struct{}),
	}
	blocked := make(chan struct{})
	n.send = func(context.Context, int, int, string) {
		<-blocked
	}
	go n.run()

	started := time.Now()
	for i := 0; i < 8; i++ {
		n.item(progressItem{Index: i + 1, URL: "https://example.com", Status: "ok", Content: "body"})
	}
	if elapsed := time.Since(started); elapsed > 200*time.Millisecond {
		t.Fatalf("enqueue blocked on the writer for %s", elapsed)
	}

	close(blocked)
	n.Close()
	n.Wait()
}

func TestEnrichTopNReportsCompletedItems(t *testing.T) {
	in := []search.SearchResult{{Title: "A", Url: "https://example.com/a", Score: 0.87, Content: "snippet"}}
	fetch := func(context.Context, string) (pageContent, error) {
		return pageContent{text: "full body"}, nil
	}
	var updates []fetchUpdate
	out := enrichTopN(context.Background(), in, 1, fetch, func(u fetchUpdate) {
		updates = append(updates, u)
	})
	if len(updates) != 1 {
		t.Fatalf("updates = %+v", updates)
	}
	got := updates[0]
	if !got.OK || got.Index != 0 || got.Result.Score != 0.87 || got.Result.Content != "full body" {
		t.Fatalf("update = %+v", got)
	}
	if out[0].Content != "full body" {
		t.Fatalf("tool result lost the fetched body: %+v", out[0])
	}
}

func TestNotifyProgressRequiresRequestedToken(t *testing.T) {
	for _, tc := range []struct {
		name string
		meta mcp.Meta
		want any
	}{
		{"missing", nil, nil},
		{"null", mcp.Meta{"progressToken": nil}, nil},
		{"string", mcp.Meta{"progressToken": "pdf-batch"}, "pdf-batch"},
		{"zero", mcp.Meta{"progressToken": 0}, float64(0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			server := mcp.NewServer(&mcp.Implementation{Name: "progress-test", Version: "1"}, nil)
			mcp.AddTool(server, &mcp.Tool{Name: "probe"}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
				notifyProgress(ctx, req, 1, 2, "batch")
				return &mcp.CallToolResult{}, nil, nil
			})
			received := make(chan *mcp.ProgressNotificationParams, 1)
			client := mcp.NewClient(&mcp.Implementation{Name: "progress-client", Version: "1"}, &mcp.ClientOptions{
				ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
					received <- req.Params
				},
			})
			t1, t2 := mcp.NewInMemoryTransports()
			ss, err := server.Connect(ctx, t1, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			cs, err := client.Connect(ctx, t2, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer cs.Close()
			if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "probe", Meta: tc.meta}); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-received:
				if tc.want == nil {
					t.Fatal("unsolicited progress notification")
				}
				if got.ProgressToken != tc.want || got.Progress != 1 || got.Total != 2 || got.Message != "batch" {
					t.Fatalf("progress = %+v, want token %v", got, tc.want)
				}
			case <-time.After(100 * time.Millisecond):
				if tc.want != nil {
					t.Fatal("requested progress not received")
				}
			}
		})
	}
}

func TestProgressOverflowPersistsFullBody(t *testing.T) {
	old := searchDumpDir
	searchDumpDir = t.TempDir()
	t.Cleanup(func() { searchDumpDir = old })

	body := strings.Repeat("x", maxProgressContentChars+128)
	item := fetchProgressItem(0, search.SearchResult{Title: "Long", Url: "https://example.com/long", Score: 0.5, Content: body}, true, nil)
	if item.Chars != len(body) {
		t.Fatalf("Chars = %d, want %d", item.Chars, len(body))
	}
	if item.FilePath == "" {
		t.Fatal("overflow body was not persisted")
	}
	saved, err := os.ReadFile(item.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != body {
		t.Fatalf("saved body length = %d, want %d", len(saved), len(body))
	}
	if len([]rune(item.Content)) > maxProgressContentChars+1 {
		t.Fatalf("progress content was not truncated: %d runes", len([]rune(item.Content)))
	}
}
