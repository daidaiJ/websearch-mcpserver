package provider

import (
	"time"

	"resty.dev/v3"

	"websearch/pkg/antirobot"
)

// responseKeyError 用上游响应构造 KeyError：状态码映射失败类型，并携带
// Retry-After 提示供上层按类决定冷却时长。key 可为空（无 Key/匿名档调用），
// 分类语义与 Key 路径共用，由调用方按作用域处置。
func responseKeyError(key string, res *resty.Response, err error) *KeyError {
	return NewKeyError(keyErrorKindByStatus(res.StatusCode()), key, err).withRetryAfter(retryAfterFromResponse(res))
}

// responseKeyErrorKind 同 responseKeyError，失败类型由上游业务码判定。
func responseKeyErrorKind(kind KeyErrorKind, key string, res *resty.Response, err error) *KeyError {
	return NewKeyError(kind, key, err).withRetryAfter(retryAfterFromResponse(res))
}

// retryAfterFromResponse 读取上游响应头 Retry-After（缺失或不可解析返回 0）。
func retryAfterFromResponse(res *resty.Response) time.Duration {
	if res == nil || res.RawResponse == nil {
		return 0
	}
	return antirobot.ParseRetryAfter(res.Header().Get("Retry-After"))
}
