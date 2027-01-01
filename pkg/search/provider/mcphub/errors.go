package mcphub

import (
	"context"
	"errors"
	"strings"
	"time"

	"websearch/pkg/search/provider"
)

// callFailure 是带结构化上下文的 MCP 调用失败：HTTP 状态、Retry-After 与失败分类。
// hub 据此按 server/能力与 Key 分层决定冷却时长，不再只靠错误文本猜测。
type callFailure struct {
	Kind       provider.KeyErrorKind
	Status     int
	RetryAfter time.Duration
	Err        error
}

func (e *callFailure) Error() string {
	if e.Err == nil {
		return "mcphub: call failed"
	}
	return e.Err.Error()
}

func (e *callFailure) Unwrap() error { return e.Err }

func newCallFailure(kind provider.KeyErrorKind, status int, retryAfter time.Duration, err error) *callFailure {
	if kind == "" {
		kind = provider.KeyErrorContent
	}
	return &callFailure{Kind: kind, Status: status, RetryAfter: retryAfter, Err: err}
}

// classifyCallError 返回统一失败分类与 Retry-After 提示：优先 typed callFailure，
// 旧路径（fake/自定义上游）回落到文本匹配 helpers。
func classifyCallError(err error) (provider.KeyErrorKind, time.Duration) {
	if err == nil {
		return provider.KeyErrorContent, 0
	}
	var cf *callFailure
	if errors.As(err, &cf) {
		kind := cf.Kind
		if kind == "" {
			kind = provider.KeyErrorTransport
		}
		return kind, cf.RetryAfter
	}
	return classifyErrorText(err), 0
}

// classifyErrorText 兼容未携带 typed failure 的错误（自定义上游/旧调用方）。
func classifyErrorText(err error) provider.KeyErrorKind {
	if err == nil || errors.Is(err, context.Canceled) {
		return provider.KeyErrorContent
	}
	switch {
	case isAuthError(err):
		return provider.KeyErrorAuth
	case isQuotaError(err):
		return provider.KeyErrorQuota
	case isRateLimitError(err):
		return provider.KeyErrorRateLimit
	case errors.Is(err, ErrEmptyResults) || shouldCooldown(err):
		return provider.KeyErrorTransport
	default:
		return provider.KeyErrorContent
	}
}

func isRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{"429", "too many requests", "rate limit", "rate-limit", "ratelimit"} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func statusFailureKind(status int) provider.KeyErrorKind {
	if status >= 200 && status < 300 {
		return provider.KeyErrorContent
	}
	return provider.KeyErrorKindForStatus(status)
}
