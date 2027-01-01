package provider

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newAnysearchTestServer 启动 mock AnySearch API，返回引擎实例与请求记录通道。
func newAnysearchTestServer(t *testing.T, status int, body string) (*AnysearchSearchImpl, chan anysearchSearchReq) {
	t.Helper()
	reqCh := make(chan anysearchSearchReq, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req anysearchSearchReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		reqCh <- req
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	pool, _ := NewKeyPool([]string{"sk-test-1"})
	engine := NewAnysearchSearch(pool, 10, nil)
	engine.endpoint = srv.URL
	return engine, reqCh
}

const anysearchOKResp = `{"code":0,"message":"success","request_id":"rid-1","data":{"results":[` +
	`{"title":"Go 1.26 Release Notes","url":" https://go.dev/doc/go1.26 ","snippet":"short","content":"full content"},` +
	`{"title":"Blog post","url":"https://blog.example.com/post","snippet":"","content":"snippet fallback content"}` +
	`],"metadata":{"total_results":2,"search_time_ms":20}}}`

func TestAnysearch_SearchRaw_HappyPath(t *testing.T) {
	engine, reqCh := newAnysearchTestServer(t, http.StatusOK, anysearchOKResp)

	results, err := engine.SearchRaw("golang release")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}

	// 请求体与认证头
	req := <-reqCh
	if req.Query != "golang release" {
		t.Errorf("expected query 'golang release', got %q", req.Query)
	}
	if req.MaxResults != 10 {
		t.Errorf("expected max_results 10, got %d", req.MaxResults)
	}

	// 结果映射：URL trim、content 回落 snippet
	if results[0].Url != "https://go.dev/doc/go1.26" {
		t.Errorf("expected trimmed url, got %q", results[0].Url)
	}
	if results[0].Content != "full content" {
		t.Errorf("expected full content, got %q", results[0].Content)
	}
	if results[1].Content != "snippet fallback content" {
		t.Errorf("expected snippet fallback, got %q", results[1].Content)
	}
	for _, r := range results {
		if r.Engine != "anysearch" {
			t.Errorf("expected engine 'anysearch', got %s", r.Engine)
		}
	}
}

func TestAnysearch_SearchRaw_AuthHeader(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(anysearchOKResp))
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	pool, _ := NewKeyPool([]string{"sk-test-1"})
	engine := NewAnysearchSearch(pool, 10, nil)
	engine.endpoint = srv.URL
	if _, err := engine.SearchRaw("q"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotAuth != "Bearer sk-test-1" {
		t.Errorf("expected 'Bearer sk-test-1', got %q", gotAuth)
	}
}

// TestAnysearch_Keyless_NoAuthHeader 零 Key 匿名档：keys 为 nil 时省略 Authorization
// 头（上游以"无鉴权头"选择匿名 IP 限流档），结果正常解析。
func TestAnysearch_Keyless_NoAuthHeader(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(anysearchOKResp))
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	engine := NewAnysearchSearch(nil, 10, nil)
	engine.endpoint = srv.URL
	results, err := engine.SearchRaw("golang release")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotAuth != "" {
		t.Errorf("匿名档不应携带 Authorization 头, got %q", gotAuth)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
}

// TestAnysearch_Keyless_StatusErrorClassified 匿名档失败以空 Key 的 KeyError 携带
// 失败分类（无 Key 可归责，由 apipool 按 provider 级冷却处置），错误消息保留状态码。
func TestAnysearch_Keyless_StatusErrorClassified(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":-1,"message":"rate limited"}`))
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	engine := NewAnysearchSearch(nil, 10, nil)
	engine.endpoint = srv.URL
	_, err := engine.SearchRaw("q")
	if err == nil {
		t.Fatal("expected error")
	}
	var ke *KeyError
	if !errors.As(err, &ke) {
		t.Fatalf("匿名档状态失败应携带分类 KeyError: %v", err)
	}
	if ke.Key != "" || ke.Kind != KeyErrorRateLimit {
		t.Fatalf("匿名档应按空 Key + rate_limit 归类, got key=%q kind=%s", ke.Key, ke.Kind)
	}
	if !strings.Contains(err.Error(), "429") {
		t.Fatalf("错误消息应带状态码供归类: %v", err)
	}
}

// TestAnysearch_Keyless_RateLimit 匿名档本端保守钳制：连续请求第二次应被限流拒绝，
// 不发起网络请求。
func TestAnysearch_Keyless_RateLimit(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(anysearchOKResp))
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	engine := NewAnysearchSearch(nil, 10, nil)
	engine.endpoint = srv.URL
	if _, err := engine.SearchRaw("first"); err != nil {
		t.Fatalf("first request should pass: %v", err)
	}
	_, err := engine.SearchRaw("second")
	if err == nil {
		t.Fatal("second immediate request should be rate limited")
	}
	if !strings.Contains(err.Error(), "限流") {
		t.Fatalf("限流错误应可归类 rate_limit: %v", err)
	}
	if requests != 1 {
		t.Fatalf("限流请求不应发起网络调用, requests=%d", requests)
	}
}

// TestAnysearch_SearchRaw_StatusError_KeyError 401/403 等状态码错误应返回 KeyError（精确冷却该 Key）。
func TestAnysearch_SearchRaw_StatusError_KeyError(t *testing.T) {
	engine, _ := newAnysearchTestServer(t, http.StatusUnauthorized, `{"code":-1,"message":"invalid key"}`)

	_, err := engine.SearchRaw("q")
	var ke *KeyError
	if !errors.As(err, &ke) {
		t.Fatalf("expected KeyError, got %v", err)
	}
	if ke.Key != "sk-test-1" {
		t.Errorf("expected cooled key sk-test-1, got %s", ke.Key)
	}
}

// TestAnysearch_SearchRaw_CodeNotZero envelope code=-1 应返回 KeyError，且不转发
// 上游 message（可能含凭据），只保留 code/request_id。
func TestAnysearch_SearchRaw_CodeNotZero(t *testing.T) {
	engine, _ := newAnysearchTestServer(t, http.StatusOK, `{"code":-1,"message":"api_key=as_sk_secret_value","request_id":"rid-2"}`)

	_, err := engine.SearchRaw("q")
	var ke *KeyError
	if !errors.As(err, &ke) {
		t.Fatalf("expected KeyError, got %v", err)
	}
	if strings.Contains(err.Error(), "as_sk_secret_value") || strings.Contains(err.Error(), "api_key") {
		t.Fatalf("error leaked upstream message: %v", err)
	}
	if !strings.Contains(err.Error(), "rid-2") {
		t.Fatalf("error should retain request_id: %v", err)
	}
}

// TestAnysearch_SearchRaw_QuotaExhausted_KeyError 402 配额耗尽应冷却该 key，
// 且错误不包含上游 body 中可能出现的凭据。
func TestAnysearch_SearchRaw_QuotaExhausted_KeyError(t *testing.T) {
	engine, _ := newAnysearchTestServer(t, http.StatusPaymentRequired,
		`{"code":-1,"message":"quota exhausted","data":{"api_key":"as_sk_secret_value"}}`)

	_, err := engine.SearchRaw("q")
	var ke *KeyError
	if !errors.As(err, &ke) {
		t.Fatalf("expected KeyError, got %v", err)
	}
	if ke.Kind != KeyErrorQuota || ke.Key != "sk-test-1" {
		t.Fatalf("expected quota error for sk-test-1, got kind=%s key=%s", ke.Kind, ke.Key)
	}
	if strings.Contains(err.Error(), "as_sk_secret_value") {
		t.Fatalf("error leaked upstream credential: %v", err)
	}
}

// TestAnysearch_Keyless_QuotaExhausted 匿名档 402 返回可操作的本地化提示，
// 以空 Key 的 quota 分类供 provider 级长冷却，也不透传 body。
func TestAnysearch_Keyless_QuotaExhausted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"code":-1,"message":"quota exhausted","data":{"api_key":"as_sk_secret_value"}}`))
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	engine := NewAnysearchSearch(nil, 10, nil)
	engine.endpoint = srv.URL
	_, err := engine.SearchRaw("q")
	if err == nil {
		t.Fatal("expected quota error")
	}
	var ke *KeyError
	if !errors.As(err, &ke) || ke.Kind != KeyErrorQuota || ke.Key != "" {
		t.Fatalf("匿名档 402 应按空 Key + quota 归类, got %v", err)
	}
	if !strings.Contains(err.Error(), "402") {
		t.Fatalf("error should mention HTTP 402: %v", err)
	}
	if strings.Contains(err.Error(), "as_sk_secret_value") {
		t.Fatalf("error leaked upstream credential: %v", err)
	}
}

// TestAnysearch_SearchRaw_EmptyResults 非空 key 但空结果属于业务空，不应冷却 Key。
func TestAnysearch_SearchRaw_EmptyResults(t *testing.T) {
	engine, _ := newAnysearchTestServer(t, http.StatusOK, `{"code":0,"message":"success","data":{"results":[]}}`)

	_, err := engine.SearchRaw("q")
	if err == nil {
		t.Fatal("expected error for empty results")
	}
	var ke *KeyError
	if errors.As(err, &ke) {
		t.Errorf("empty results should not be a KeyError, got %v", err)
	}
}

// TestAnysearch_BlacklistLocal API 不支持 exclude_domains，黑名单在本地过滤。
func TestAnysearch_BlacklistLocal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"results":[` +
			`{"title":"blocked site","url":"https://baijiahao.baidu.com/s?id=1","content":"c"},` +
			`{"title":"blocked subdomain","url":"https://news.csdn.net/a","content":"c"},` +
			`{"title":"good","url":"https://go.dev/doc","content":"c"}]}}`))
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	pool, _ := NewKeyPool([]string{"sk-test-1"})
	engine := NewAnysearchSearch(pool, 10, []string{"baijiahao.baidu.com", "csdn.net"})
	engine.endpoint = srv.URL

	results, err := engine.SearchRaw("q")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 1 || results[0].Url != "https://go.dev/doc" {
		t.Errorf("expected only go.dev result after blacklist filtering, got %v", results)
	}
}

// TestAnysearch_NumResultsDefault numResults <= 0 时构造函数内默认 10。
func TestAnysearch_NumResultsDefault(t *testing.T) {
	pool, _ := NewKeyPool([]string{"sk-test-1"})
	if e := NewAnysearchSearch(pool, 0, nil); e.numResults != 10 {
		t.Errorf("expected default numResults 10, got %d", e.numResults)
	}
	if e := NewAnysearchSearch(pool, -5, nil); e.numResults != 10 {
		t.Errorf("expected default numResults 10 for negative input, got %d", e.numResults)
	}
}

func TestAnysearch_Name(t *testing.T) {
	engine, _ := newAnysearchTestServer(t, http.StatusOK, anysearchOKResp)
	if engine.Name() != "anysearch" {
		t.Errorf("expected anysearch, got %s", engine.Name())
	}
}

// ── 集成测试（从 config.test.yaml 加载 API Key） ──

func TestAnysearchSearchImpl_SearchRaw_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过集成测试: -short 模式")
	}
	apiKey := loadAnysearchAPIKey(t)

	anysearch := NewAnysearchSearch(newTestKeyPool(t, apiKey), 10, []string{"csdn.net"})
	results, err := anysearch.SearchRaw("Go programming language")
	if err != nil {
		t.Fatalf("SearchRaw failed: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected non-empty results")
	}
	for i, r := range results {
		t.Logf("[%d] %s - %s", i+1, r.Title, r.Url)
		if r.Title == "" {
			t.Error("result title should not be empty")
		}
		if r.Url == "" {
			t.Error("result url should not be empty")
		}
		if r.Engine != "anysearch" {
			t.Errorf("expected engine 'anysearch', got %s", r.Engine)
		}
	}
}

// ── isBlockedHost ─────────────────────────────────────────────────────────

func TestAnysearch_IsBlockedHost(t *testing.T) {
	blocked := []string{"baijiahao.baidu.com", "csdn.net", ""}
	tests := []struct {
		rawURL string
		want   bool
	}{
		{"https://baijiahao.baidu.com/s?id=1", true},     // 精确
		{"https://news.csdn.net/a", true},                // 子域后缀
		{"https://BLOG.CSDN.NET/a", true},                // host 大小写不敏感
		{"https://go.dev/doc", false},                    // 未命中
		{"https://evil.com/??u=https://csdn.net", false}, // 仅出现在 query 中，host 未命中
		{"https://csdn.net.evil.com/a", false},           // 后缀相似但非子域
		{"", false},                                      // 空URL
	}
	for _, tt := range tests {
		if got := isBlockedHost(tt.rawURL, blocked); got != tt.want {
			t.Errorf("isBlockedHost(%q) = %v, want %v", tt.rawURL, got, tt.want)
		}
	}
	// 空/nil 黑名单不过滤
	if isBlockedHost("https://csdn.net", nil) || isBlockedHost("https://csdn.net", []string{}) {
		t.Error("empty blacklist should not block")
	}
}

func TestAnysearch_SearchRaw_PublishedAtAndOptions(t *testing.T) {
	reqCh := make(chan anysearchSearchReq, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req anysearchSearchReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		reqCh <- req
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"request_id":"rid","data":{"results":[{"title":" Dated ","url":"https://example.com/a","content":" body ","published_at":" 2026-12-16 "}]}}`))
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	engine := NewAnysearchSearchWithOptions(nil, 50, nil, AnysearchOptions{Zone: " CN ", Language: " zh "})
	engine.endpoint = srv.URL
	results, err := engine.SearchRaw("q")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	req := <-reqCh
	if req.Zone != "cn" || req.Language != "zh" {
		t.Errorf("expected normalized zone/language, got %q/%q", req.Zone, req.Language)
	}
	if req.MaxResults != 10 {
		t.Errorf("expected max_results clamped to 10, got %d", req.MaxResults)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	r := results[0]
	if r.Title != "Dated" || r.Content != "body" {
		t.Errorf("expected trimmed fields, got %+v", r)
	}
	if r.PublishDate != "2026-12-16" || r.DateSource != "structured" {
		t.Errorf("expected structured publish date, got %+v", r)
	}
}

func TestAnysearch_SearchRaw_ErrorCodeRetained(t *testing.T) {
	engine, _ := newAnysearchTestServer(t, http.StatusOK, `{"code":-1,"message":"secret","error_code":"daily_free_quota_exhausted","request_id":"rid-ec"}`)
	_, err := engine.SearchRaw("q")
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "daily_free_quota_exhausted") || !strings.Contains(msg, "rid-ec") {
		t.Fatalf("error should keep error_code and request_id: %v", err)
	}
	if strings.Contains(msg, "secret") {
		t.Fatalf("error leaked upstream message: %v", err)
	}
}

func newAnysearchExtractServer(t *testing.T, status int, body string) (*httptest.Server, chan anysearchExtractReq, chan string) {
	t.Helper()
	reqCh := make(chan anysearchExtractReq, 4)
	authCh := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/extract" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		authCh <- r.Header.Get("Authorization")
		var req anysearchExtractReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		reqCh <- req
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	return srv, reqCh, authCh
}

func TestAnysearch_Fetch_HappyPath(t *testing.T) {
	srv, reqCh, authCh := newAnysearchExtractServer(t, http.StatusOK, `{"code":0,"request_id":"rid","data":{"url":"https://example.com/","title":"Example","content":"正文内容很长"}}`)
	pool, _ := NewKeyPool([]string{"sk-extract"})
	engine := NewAnysearchSearch(pool, 0, nil)
	engine.extractEndpoint = srv.URL + "/v1/extract"
	text, err := engine.Fetch(t.Context(), "https://example.com/", 4)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := <-reqCh; got.URL != "https://example.com/" {
		t.Errorf("expected target url, got %q", got.URL)
	}
	if got := <-authCh; got != "Bearer sk-extract" {
		t.Errorf("expected bearer auth, got %q", got)
	}
	if text != "# Example\n\n正文内容" {
		t.Errorf("expected title prefix and rune truncation, got %q", text)
	}
}

func TestAnysearch_Fetch_AnonymousAndErrors(t *testing.T) {
	srv, reqCh, authCh := newAnysearchExtractServer(t, http.StatusOK, `{"code":0,"data":{"title":"T","content":"body"}}`)
	engine := NewAnysearchSearch(nil, 0, nil)
	engine.extractEndpoint = srv.URL + "/v1/extract"
	text, err := engine.Fetch(t.Context(), "https://example.com/", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := <-authCh; got != "" {
		t.Errorf("anonymous tier must not send Authorization, got %q", got)
	}
	if text != "# T\n\nbody" {
		t.Errorf("unexpected text %q", text)
	}
	<-reqCh

	quotaSrv, _, _ := newAnysearchExtractServer(t, http.StatusPaymentRequired, `{"code":-1,"message":"quota","data":{"api_key":"secret"}}`)
	pool, _ := NewKeyPool([]string{"sk-quota"})
	keyed := NewAnysearchSearch(pool, 0, nil)
	keyed.extractEndpoint = quotaSrv.URL + "/v1/extract"
	_, err = keyed.Fetch(t.Context(), "https://example.com/", 0)
	var ke *KeyError
	if !errors.As(err, &ke) || ke.Kind != KeyErrorQuota {
		t.Fatalf("expected quota KeyError, got %v", err)
	}

	anon := NewAnysearchSearch(nil, 0, nil)
	anon.extractEndpoint = quotaSrv.URL + "/v1/extract"
	_, err = anon.Fetch(t.Context(), "https://example.com/", 0)
	if err == nil || !strings.Contains(err.Error(), "402") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("expected sanitized anonymous 402 error, got %v", err)
	}
}

func TestAnysearch_Fetch_EnvelopeErrorAndEmptyBody(t *testing.T) {
	srv, _, _ := newAnysearchExtractServer(t, http.StatusOK, `{"code":-1,"message":"secret","error_code":"extract_failed","request_id":"rid-x"}`)
	pool, _ := NewKeyPool([]string{"sk-1"})
	engine := NewAnysearchSearch(pool, 0, nil)
	engine.extractEndpoint = srv.URL + "/v1/extract"
	_, err := engine.Fetch(t.Context(), "https://example.com/", 0)
	var ke *KeyError
	if !errors.As(err, &ke) || ke.Kind != KeyErrorContent {
		t.Fatalf("expected content KeyError, got %v", err)
	}
	if !strings.Contains(err.Error(), "extract_failed") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("expected sanitized error_code, got %v", err)
	}

	emptySrv, _, _ := newAnysearchExtractServer(t, http.StatusOK, `{"code":0,"data":{"content":"  "}}`)
	engine = NewAnysearchSearch(nil, 0, nil)
	engine.extractEndpoint = emptySrv.URL + "/v1/extract"
	if _, err := engine.Fetch(t.Context(), "https://example.com/", 0); err == nil || !strings.Contains(err.Error(), "空正文") {
		t.Fatalf("expected empty body error, got %v", err)
	}
}

func TestAnysearch_HTTPStatusRetainsErrorCode(t *testing.T) {
	srv, _, _ := newAnysearchExtractServer(t, http.StatusUnprocessableEntity, `{"code":-1,"message":"secret","error_code":"extract_failed","request_id":"rid-422"}`)
	pool, _ := NewKeyPool([]string{"sk-1"})
	engine := NewAnysearchSearch(pool, 0, nil)
	engine.extractEndpoint = srv.URL + "/v1/extract"
	_, err := engine.Fetch(t.Context(), "https://example.com/", 0)
	var ke *KeyError
	if !errors.As(err, &ke) || ke.Kind != KeyErrorContent {
		t.Fatalf("expected content KeyError, got %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "422") || !strings.Contains(msg, "extract_failed") || !strings.Contains(msg, "rid-422") {
		t.Fatalf("expected status/error_code/request_id in error: %v", err)
	}
	if strings.Contains(msg, "secret") {
		t.Fatalf("error leaked upstream message: %v", err)
	}
}
