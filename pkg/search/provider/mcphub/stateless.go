package mcphub

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"websearch/pkg/antirobot"
	"websearch/pkg/i18n"
	"websearch/pkg/search/provider"
)

const (
	jsonRPCVersion = "2.0"
	statelessRPCID = 1
)

type statelessRPCRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      int            `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

type statelessRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type statelessRPCResponse struct {
	JSONRPC string             `json:"jsonrpc"`
	ID      json.RawMessage    `json:"id"`
	Result  json.RawMessage    `json:"result"`
	Error   *statelessRPCError `json:"error"`
}

var errNoMatchingMessage = errors.New("mcphub: no matching JSON-RPC message")

// callStateless 向免 Key 无状态 MCP 端点直接 POST 一次 tools/call，跳过
// initialize / initialized 握手。fallback=true 表示上游不按无状态应答
// （如要求会话握手或响应不是 JSON-RPC），调用方应回退 go-sdk 会话流程；
// 401/402/403/429/5xx/3xx 等明确状态失败返回 typed error，不回退。
func (c *mcpCaller) callStateless(ctx context.Context, s *server, httpClient *http.Client, tool string, args map[string]any) (toolResult, bool, error) {
	reqBody, err := json.Marshal(statelessRPCRequest{
		JSONRPC: jsonRPCVersion,
		ID:      statelessRPCID,
		Method:  "tools/call",
		Params:  map[string]any{"name": tool, "arguments": args},
	})
	if err != nil {
		return toolResult{}, false, statelessFailure(s, tool, provider.KeyErrorContent, 0, 0, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(reqBody))
	if err != nil {
		return toolResult{}, false, statelessFailure(s, tool, provider.KeyErrorContent, 0, 0, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	resp, err := httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return toolResult{}, false, statelessFailure(s, tool, provider.KeyErrorContent, 0, 0, err)
		}
		return toolResult{}, false, statelessFailure(s, tool, provider.KeyErrorTransport, 0, 0, err)
	}
	defer resp.Body.Close()

	status := resp.StatusCode
	retryAfter := antirobot.ParseRetryAfter(resp.Header.Get("Retry-After"))
	if status < 200 || status >= 300 {
		if statelessShouldFallbackStatus(status) {
			return toolResult{}, true, nil
		}
		return toolResult{}, false, statelessFailure(s, tool, statusFailureKind(status), status, retryAfter,
			fmt.Errorf("HTTP %d", status))
	}

	payload, err := readStatelessPayload(resp, statelessRPCID)
	if err != nil {
		if errors.Is(err, errResponseTooLarge) {
			return toolResult{}, false, statelessFailure(s, tool, provider.KeyErrorContent, status, 0, err)
		}
		if ctx.Err() != nil {
			kind := provider.KeyErrorTransport
			if errors.Is(ctx.Err(), context.Canceled) {
				kind = provider.KeyErrorContent
			}
			return toolResult{}, false, statelessFailure(s, tool, kind, status, 0, err)
		}
		// 响应无法解析为 JSON-RPC 工具应答：回退会话流程再试一次。
		return toolResult{}, true, nil
	}

	env := decodeMatchingEnvelope(payload, statelessRPCID)
	if env == nil {
		return toolResult{}, true, nil
	}
	if env.Error != nil {
		msg := fmt.Errorf("JSON-RPC error %d: %s", env.Error.Code, truncateErr(env.Error.Message))
		return toolResult{}, false, statelessFailure(s, tool, provider.KeyErrorContent, status, 0, msg)
	}
	if len(env.Result) == 0 {
		return toolResult{}, true, nil
	}
	res, isErr, ok := decodeToolCallResult(env.Result)
	if !ok {
		return toolResult{}, true, nil
	}
	if isErr {
		msg := fmt.Errorf("%s: %s %s: %s", s.name, tool, i18n.T("provider.mcphub.returned_error"), truncateErr(res.Text))
		return toolResult{}, false, newCallFailure(provider.KeyErrorContent, status, 0, msg)
	}
	return normalizeToolResult(res), false, nil
}

// statelessFailure 组装带 server 名前缀的 typed failure。
func statelessFailure(s *server, tool string, kind provider.KeyErrorKind, status int, retryAfter time.Duration, cause error) error {
	msg := fmt.Errorf("%s: %s %s: %w", s.name, i18n.T("provider.mcphub.call_failed"), tool, cause)
	return newCallFailure(kind, status, retryAfter, msg)
}

func statelessShouldFallbackStatus(status int) bool {
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusMethodNotAllowed,
		http.StatusNotAcceptable, http.StatusUnsupportedMediaType:
		return true
	default:
		return false
	}
}

func readStatelessPayload(resp *http.Response, id int) ([]byte, error) {
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		return readSSEMatching(resp.Body, id)
	}
	return io.ReadAll(resp.Body)
}

// readSSEMatching 逐行读取 SSE 事件流，读到匹配 id 的 JSON-RPC 响应立即返回，
// 不等待长连接关闭。
func readSSEMatching(r io.Reader, id int) ([]byte, error) {
	br := bufio.NewReader(r)
	var data []string
	check := func() ([]byte, bool) {
		if len(data) == 0 {
			return nil, false
		}
		payload := []byte(strings.Join(data, "\n"))
		if decodeMatchingEnvelope(payload, id) == nil {
			return nil, false
		}
		return payload, true
	}
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				data = data[:0]
			case strings.HasPrefix(line, "data:"):
				d := strings.TrimPrefix(line, "data:")
				d = strings.TrimPrefix(d, " ")
				data = append(data, d)
				if payload, ok := check(); ok {
					return payload, nil
				}
			}
		}
		if err != nil {
			if payload, ok := check(); ok {
				return payload, nil
			}
			if errors.Is(err, io.EOF) {
				return nil, errNoMatchingMessage
			}
			return nil, err
		}
	}
}

// decodeMatchingEnvelope 解析 JSON-RPC 响应并校验 jsonrpc 版本与 id；不匹配返回 nil。
func decodeMatchingEnvelope(payload []byte, id int) *statelessRPCResponse {
	var env statelessRPCResponse
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil
	}
	if env.JSONRPC != jsonRPCVersion || !rpcIDMatches(env.ID, id) {
		return nil
	}
	if len(env.Result) == 0 && env.Error == nil {
		return nil
	}
	return &env
}

func rpcIDMatches(raw json.RawMessage, id int) bool {
	if len(raw) == 0 {
		return false
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n == float64(id)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s == strconv.Itoa(id)
	}
	return false
}

// decodeToolCallResult 解析 tools/call 的 result 对象：兼容标准 content /
// structuredContent 与（二次）JSON 编码的字符串结果。
func decodeToolCallResult(raw json.RawMessage) (toolResult, bool, bool) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return toolResult{}, false, false
	}
	for depth := 0; depth < 2; depth++ {
		s, ok := v.(string)
		if !ok {
			break
		}
		var next any
		if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &next); err != nil {
			return toolResult{}, false, false
		}
		v = next
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return toolResult{}, false, false
	}
	isErr, _ := obj["isError"].(bool)
	res := toolResult{}
	if sc, exists := obj["structuredContent"]; exists && sc != nil {
		res.Structured = decodeStructuredValue(sc)
	}
	var parts []string
	if items, ok := obj["content"].([]any); ok {
		for _, item := range items {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if typ, _ := m["type"].(string); typ != "" && typ != "text" {
				continue
			}
			if text, ok := m["text"].(string); ok && text != "" {
				parts = append(parts, text)
			}
		}
	}
	res.Text = strings.Join(parts, "\n")
	// 少数服务器把结果直接放在 result 顶层（无 content/structuredContent）。
	if len(res.Structured) == 0 && res.Text == "" {
		if _, hasContent := obj["content"]; !hasContent {
			if _, hasStructured := obj["structuredContent"]; !hasStructured {
				if _, hasResults := obj["results"]; hasResults {
					res.Structured = obj
				} else if _, hasSearch := obj["search_result"]; hasSearch {
					res.Structured = obj
				}
			}
		}
	}
	return res, isErr, true
}

// decodeStructuredValue 把 structuredContent（可能是对象、JSON 字符串或
// 多次编码的 JSON 字符串）归一化为对象；无法归一化返回 nil。
func decodeStructuredValue(v any) map[string]any {
	for depth := 0; depth < 3; depth++ {
		switch x := v.(type) {
		case map[string]any:
			return x
		case json.RawMessage:
			if len(x) == 0 {
				return nil
			}
			var next any
			if err := json.Unmarshal(x, &next); err != nil {
				return nil
			}
			v = next
		case []byte:
			var next any
			if err := json.Unmarshal(x, &next); err != nil {
				return nil
			}
			v = next
		case string:
			s := strings.TrimSpace(x)
			if s == "" {
				return nil
			}
			var next any
			if err := json.Unmarshal([]byte(s), &next); err != nil {
				return nil
			}
			v = next
		default:
			return nil
		}
	}
	return nil
}

// normalizeToolResult 兜底解包：纯文本是 JSON 对象或带引号的二次编码 JSON 时
// 回填 Structured，供只读结构化字段的解析器使用。
func normalizeToolResult(res toolResult) toolResult {
	if len(res.Structured) == 0 {
		s := strings.TrimSpace(res.Text)
		if s != "" && (s[0] == '{' || s[0] == '"') {
			if m := decodeStructuredValue(s); m != nil {
				res.Structured = m
			}
		}
	}
	return res
}
