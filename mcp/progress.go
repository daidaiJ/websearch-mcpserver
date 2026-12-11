package mcpserver

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"websearch/pkg/search/core"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxProgressContentChars caps the body carried by one progress notification.
// The final CallToolResult still carries the complete body; the progress copy
// exists so a client can start consuming an item before the slowest fetch ends.
const maxProgressContentChars = 32000

// progressItem is the JSON document carried in a tools/call progress message.
// Clients that render progress can consume items as they arrive; clients that
// ignore notifications still receive the complete CallToolResult.
type progressItem struct {
	Index    int     `json:"index"`
	Title    string  `json:"title,omitempty"`
	URL      string  `json:"url,omitempty"`
	Score    float64 `json:"score,omitempty"`
	Status   string  `json:"status"` // pending | ok | failed
	Chars    int     `json:"chars,omitempty"`
	Content  string  `json:"content,omitempty"`
	Snippet  string  `json:"snippet,omitempty"`
	Error    string  `json:"error,omitempty"`
	FilePath string  `json:"file_path,omitempty"`
}

type progressPayload struct {
	Phase string         `json:"phase"` // urls | search | fetch
	Items []progressItem `json:"items"`
}

// progressNotifier sends request-scoped progress notifications over the MCP
// session (the SSE stream in streamable HTTP). Clients that do not set a
// progress token cannot be addressed; the notifier is nil and every method is
// a no-op.
const (
	progressQueueSize   = 16
	progressSendTimeout = 2 * time.Second
)

type progressNotifier struct {
	total      int
	send       func(context.Context, int, int, string)
	base       context.Context
	queue      chan progressMessage
	writerDone chan struct{}
	sent       atomic.Int64
	closeOnce  sync.Once
}

type progressMessage struct {
	done    int
	total   int
	message string
}

func newProgressNotifier(ctx context.Context, req *mcp.CallToolRequest, total int) *progressNotifier {
	if req == nil || req.Session == nil || req.Params == nil || req.Params.GetProgressToken() == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	n := &progressNotifier{
		total:      total,
		base:       context.WithoutCancel(ctx),
		queue:      make(chan progressMessage, progressQueueSize),
		writerDone: make(chan struct{}),
	}
	n.send = func(sendCtx context.Context, done, total int, message string) {
		notifyProgress(sendCtx, req, float64(done), float64(total), message)
	}
	go n.run()
	return n
}

func (n *progressNotifier) run() {
	defer close(n.writerDone)
	for msg := range n.queue {
		sendCtx, cancel := context.WithTimeout(n.base, progressSendTimeout)
		n.send(sendCtx, msg.done, msg.total, msg.message)
		cancel()
	}
}

// enqueue never waits for the client. Progress is advisory: when the bounded
// queue is full the newest item is dropped, and the final CallToolResult still
// carries every body. The writer absorbs a blocked SSE write, so fetch
// goroutines and the result collector never sit on the client.
func (n *progressNotifier) enqueue(done int, message string) {
	select {
	case n.queue <- progressMessage{done: done, total: n.total, message: message}:
	default:
	}
}

// Close stops accepting notifications. Queued messages drain in the
// background; the handler does not wait for delivery.
func (n *progressNotifier) Close() {
	if n == nil {
		return
	}
	n.closeOnce.Do(func() { close(n.queue) })
}

// Wait blocks until the writer has drained the queue. Tests use it; request
// handlers call Close and return without waiting.
func (n *progressNotifier) Wait() {
	if n == nil {
		return
	}
	<-n.writerDone
}

// list publishes the fixed item set before any fetch starts, so the client can
// render search snippets without waiting for the slowest URL.
func (n *progressNotifier) list(phase string, items []progressItem) {
	if n == nil || len(items) == 0 {
		return
	}
	message, err := json.Marshal(progressPayload{Phase: phase, Items: items})
	if err != nil {
		return
	}
	n.enqueue(0, string(message))
}

// item publishes one completed fetch. The counter follows enqueue order, which
// is completion order when fetches finish in parallel.
func (n *progressNotifier) item(item progressItem) {
	if n == nil {
		return
	}
	message, err := json.Marshal(progressPayload{Phase: "fetch", Items: []progressItem{item}})
	if err != nil {
		return
	}
	n.enqueue(int(n.sent.Add(1)), string(message))
}

func searchProgressItems(results []core.SearchResult, limit int) []progressItem {
	if limit > len(results) {
		limit = len(results)
	}
	items := make([]progressItem, 0, limit)
	for i := 0; i < limit; i++ {
		r := results[i]
		items = append(items, progressItem{
			Index:   i + 1,
			Title:   r.Title,
			URL:     r.Url,
			Score:   r.Score,
			Status:  "pending",
			Snippet: truncateRunes(r.Content, 1200),
		})
	}
	return items
}

func fetchProgressItem(index int, r core.SearchResult, ok bool, err error) progressItem {
	item := progressItem{
		Index:  index + 1,
		Title:  r.Title,
		URL:    r.Url,
		Score:  r.Score,
		Chars:  len([]rune(r.Content)),
		Status: "ok",
	}
	if ok {
		item.Content, item.FilePath, item.Chars = progressContent(r.Content, r.ContentSaved)
	} else {
		item.Status = "failed"
		if err != nil {
			item.Error = truncateRunes(err.Error(), 240)
		}
	}
	return item
}

func cleanFetchProgressItem(index int, rawURL, text string, err error) progressItem {
	item := progressItem{Index: index + 1, URL: rawURL, Status: "ok", Chars: len([]rune(text))}
	if err == nil {
		item.Content, item.FilePath, item.Chars = progressContent(text, false)
	} else {
		item.Status = "failed"
		item.Error = truncateRunes(err.Error(), 240)
	}
	return item
}

// progressContent keeps the notification small without losing the body: when
// the text exceeds the notification cap, the full text is written to the
// shared fetchdata directory and the path travels with the truncated copy.
// savedToFile means the text is already a file notice, so it is not persisted
// again.
func progressContent(text string, savedToFile bool) (content, filePath string, chars int) {
	chars = len([]rune(text))
	if savedToFile || chars <= maxProgressContentChars {
		return truncateRunes(text, maxProgressContentChars), "", chars
	}
	path, err := writeSearchDump(text)
	if err != nil {
		return truncateRunes(text, maxProgressContentChars), "", chars
	}
	return truncateRunes(text, maxProgressContentChars), path, chars
}

func truncateRunes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}
