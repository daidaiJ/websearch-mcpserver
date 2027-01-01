package client

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"resty.dev/v3"
)

// TestDefaultClientTimeout 默认客户端应带 30s 超时。
func TestDefaultClientTimeout(t *testing.T) {
	if got := DefaultClient.Timeout(); got != DefaultTimeout {
		t.Errorf("expected DefaultClient timeout %v, got %v", DefaultTimeout, got)
	}
}

// TestTimeout_BlockingServer 阻塞不响应的上游应在注入的 timeout 内返回错误。
// 用不 Accept 的原始 listener 模拟黑洞上游：连接进入 backlog 后永不响应，
// 避免 httptest 的 Close 等待挂起的 handler（POST+body 超时后连接不会关闭）。
func TestTimeout_BlockingServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	c := New(200 * time.Millisecond)
	start := time.Now()
	_, err = c.R().Get("http://" + ln.Addr().String() + "/")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(strings.ToLower(err.Error()), "timeout") {
		t.Errorf("expected timeout error, got: %v", err)
	}
	if elapsed >= time.Second {
		t.Errorf("timeout 应 < 1s, got %v", elapsed)
	}
}

// TestNewDoesNotFollowRedirects 生产客户端不跟随 3xx，避免自定义鉴权头被带到别的域。
func TestNewDoesNotFollowRedirects(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	var originHits atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originHits.Add(1)
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer origin.Close()

	c := New(5 * time.Second)
	res, err := c.R().Get(origin.URL)
	if err != nil {
		t.Fatalf("redirect response should return without error: %v", err)
	}
	if res.StatusCode() != http.StatusFound {
		t.Fatalf("status = %d, want 302", res.StatusCode())
	}
	if originHits.Load() != 1 || targetHits.Load() != 0 {
		t.Fatalf("hits origin=%d target=%d, want 1/0", originHits.Load(), targetHits.Load())
	}
}

// TestNewResponseBodyLimit 超过 10 MB 的上游响应必须报错而不是读入内存。
func TestNewResponseBodyLimit(t *testing.T) {
	c := New(5 * time.Second)
	if got := c.ResponseBodyLimit(); got != maxUpstreamResponseBytes {
		t.Fatalf("ResponseBodyLimit = %d, want %d", got, maxUpstreamResponseBytes)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":"`)
		_, _ = io.Copy(w, io.LimitReader(zeroReader{}, maxUpstreamResponseBytes+1))
		_, _ = io.WriteString(w, `"}`)
	}))
	defer srv.Close()

	var out struct {
		Data string `json:"data"`
	}
	_, err := c.R().SetResult(&out).Get(srv.URL)
	if !errors.Is(err, resty.ErrReadExceedsThresholdLimit) {
		t.Fatalf("err = %v, want resty.ErrReadExceedsThresholdLimit", err)
	}
}

// zeroReader 无限产出字节而不分配内存。
type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}
