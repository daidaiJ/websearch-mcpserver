package provider

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"websearch/pkg/errcode"
	"websearch/pkg/i18n"
	"websearch/pkg/log"
)

const keyInvalidTTL = KeyAuthCooldown // Key 鉴权失效后冷却时间

// KeyAuthCooldown 鉴权失败类冷却时长；同时用于 Key 池与无 Key 的 server/供应商冷却。
const KeyAuthCooldown = 30 * time.Minute

// keyState 单个 key 的状态。
type keyState struct {
	invalidUntil time.Time // 失效截止时间，零值表示有效
}

// KeyPool 线程安全的 API Key 轮询池，支持失效标记与自动恢复。
type KeyPool struct {
	keys        []string
	states      []keyState
	idx         atomic.Uint64
	mu          sync.Mutex // 保护 states
	searchQuota *searchQuota
}

// NewKeyPool 创建 KeyPool，keys 必须非空。
// 同一池内重复 Key 自动去重（trim 后比对，保留首次出现顺序），
// 避免用户配置了相同的 Key 被当成多个可用 Key 轮询。
func NewKeyPool(keys []string) (*KeyPool, error) {
	filtered := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	dup := 0
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, ok := seen[k]; ok {
			dup++
			continue
		}
		seen[k] = struct{}{}
		filtered = append(filtered, k)
	}
	if len(filtered) == 0 {
		return nil, errors.New(i18n.T("provider.keypool.no_valid_key"))
	}
	if dup > 0 {
		log.InfoT("log.search.provider.keypool_detected_duplicate_keys_deduplicated_remaining", "dup", dup, "len", len(filtered))
	}
	return &KeyPool{
		keys:   filtered,
		states: make([]keyState, len(filtered)),
	}, nil
}

// Next 返回下一个可用 key（round-robin，跳过失效 key）。
// 所有 key 均冷却中时返回 ""（B8：不下发已知失效的 key，由调用方回退/报错）。
func (p *KeyPool) Next() string {
	key, _ := p.NextUsable()
	return key
}

// NextUsable 语义同 Next，另返回是否取到 key。
// 命中已过期的冷却 key 时顺手清零失效时间（惰性恢复，无定时器）。
func (p *KeyPool) NextUsable() (string, bool) {
	n := uint64(len(p.keys))
	now := time.Now()

	p.mu.Lock()
	defer p.mu.Unlock()

	for i := uint64(0); i < n; i++ {
		idx := (p.idx.Add(1) - 1) % n
		if p.states[idx].invalidUntil.IsZero() || now.After(p.states[idx].invalidUntil) {
			p.states[idx].invalidUntil = time.Time{}
			return p.keys[idx], true
		}
	}
	return "", false
}

// MarkInvalid 标记指定 key 失效 30 分钟。
func (p *KeyPool) MarkInvalid(key string) {
	p.MarkInvalidFor(key, keyInvalidTTL)
}

// KeyRateLimitCooldown KeyErrorRateLimit 类失败的短冷却时长。
// 导出供 apipool 查表使用，避免跨包硬编码。
const KeyRateLimitCooldown = 5 * time.Minute

// KeyQuotaCooldown 配额耗尽类失败的冷却时长。配额通常按日/月恢复，
// 用短冷却会让已耗尽的 key 很快被再次打上游。
const KeyQuotaCooldown = 30 * time.Minute

// KeyRateLimitMaxCooldown 上游 Retry-After 提示参与限流冷却时的封顶时长
// （防异常大值把 Key/供应商锁死）。
const KeyRateLimitMaxCooldown = 10 * time.Minute

// RetryAfterCooldown 把上游 Retry-After 提示转换为限流冷却时长：
// 未给出（<=0）回落 fallback；给出时钳制到 [1s, 10m]。
func RetryAfterCooldown(retryAfter, fallback time.Duration) time.Duration {
	if retryAfter <= 0 {
		return fallback
	}
	if retryAfter < time.Second {
		retryAfter = time.Second
	}
	if retryAfter > KeyRateLimitMaxCooldown {
		retryAfter = KeyRateLimitMaxCooldown
	}
	return retryAfter
}

// EarliestRecovery 返回池内最早恢复可用的剩余等待时长；存在可用 Key
// 或池为空时返回 0。
func (p *KeyPool) EarliestRecovery() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	var earliest time.Time
	for _, s := range p.states {
		if s.invalidUntil.IsZero() || !now.Before(s.invalidUntil) {
			return 0
		}
		if earliest.IsZero() || s.invalidUntil.Before(earliest) {
			earliest = s.invalidUntil
		}
	}
	if earliest.IsZero() {
		return 0
	}
	return time.Until(earliest)
}

// NoKeyError 返回带最早恢复提示的 ErrNoAvailableKey 包装错误；
// 池内无可用 Key 时用于诊断区分「Key 冷却」与「server 冷却」。
func (p *KeyPool) NoKeyError(name string) error {
	if p == nil {
		return NoKeyError(name)
	}
	return NoKeyErrorUntil(name, p.EarliestRecovery())
}

// MarkInvalidFor 标记指定 key 失效 ttl 时长（rate_limit 类短冷却用）。
// ttl <= 0 视为立即恢复（清零失效时间）。ttl > 0 时取
// max(已有截止, now+ttl)，避免并发 429 的短冷却覆盖尚未到期的鉴权冷却（B6 同类）。
func (p *KeyPool) MarkInvalidFor(key string, ttl time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, k := range p.keys {
		if k == key {
			if ttl <= 0 {
				p.states[i].invalidUntil = time.Time{}
			} else {
				until := time.Now().Add(ttl)
				if p.states[i].invalidUntil.After(until) {
					until = p.states[i].invalidUntil
				}
				p.states[i].invalidUntil = until
			}
			return
		}
	}
}

// Len 返回池中 key 总数。
func (p *KeyPool) Len() int { return len(p.keys) }

// Available 返回当前有效 key 数量。
func (p *KeyPool) Available() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	count := 0
	for _, s := range p.states {
		if s.invalidUntil.IsZero() || now.After(s.invalidUntil) {
			count++
		}
	}
	return count
}

// KeyErrorKind 区分 key 失效原因，决定 apipool 的冷却与重试策略（B3）。
// KeyError 同时表达「key 坏了」与「这次调用失败了」两种语义，必须由 Kind 显式分类。
type KeyErrorKind string

const (
	// KeyErrorAuth 鉴权失败（401/403/invalid api key 等）→ 该 key 确实不可用，冷却 30 分钟。
	KeyErrorAuth KeyErrorKind = "auth"
	// KeyErrorRateLimit 限流 / 短时配额（429 等）→ 该 key 只需短冷却（5 分钟）。
	KeyErrorRateLimit KeyErrorKind = "rate_limit"
	// KeyErrorQuota 配额耗尽（402 等）→ 该 key 冷却 30 分钟，避免持续打已耗尽额度的 key。
	KeyErrorQuota KeyErrorKind = "quota"
	// KeyErrorTransport 传输层失败（超时 / DNS / 连接重置 / 5xx）→ 与 key 无关，不冷却。
	KeyErrorTransport KeyErrorKind = "transport"
	// KeyErrorContent 业务性失败（空结果 / 上游业务报错）→ 与 key 无关，不冷却。
	KeyErrorContent KeyErrorKind = "content"
)

// KeyError 携带请求失败时实际使用的 API Key 与失效原因分类，供 apipool 按类查表处置。
// 注意：Error() 不输出 Key 本身，避免 API Key 泄漏到日志。
type KeyError struct {
	Key        string
	Kind       KeyErrorKind // 零值 "" 按 transport 处理（保守：不冷却任何 key）
	Err        error
	RetryAfter time.Duration // 上游 Retry-After 提示（限流类冷却用；0 = 未给出）
}

// withRetryAfter 附加响应头 Retry-After 提示，返回自身便于链式构造。
func (e *KeyError) withRetryAfter(d time.Duration) *KeyError {
	if e != nil && d > 0 {
		e.RetryAfter = d
	}
	return e
}

// NewKeyError 构造带分类的 KeyError。kind 为零值时强制写成 transport，
// 与 KeyError.Kind 字段注释及 apipool 查表的保守口径一致。
func NewKeyError(kind KeyErrorKind, key string, err error) *KeyError {
	if kind == "" {
		kind = KeyErrorTransport
	}
	return &KeyError{Key: key, Kind: kind, Err: err}
}

// KeyErrorKindForStatus 返回 HTTP 状态码对应的失败分类，供 mcphub 等
// 需要按 server/Key 分层冷却的调用方与 Key 路径共用同一张表。
func KeyErrorKindForStatus(status int) KeyErrorKind {
	return keyErrorKindByStatus(status)
}

// keyErrorKindByStatus 把 HTTP 状态码映射为 KeyErrorKind：
// 401/403 鉴权失败 → auth；402/432/433 配额耗尽 → quota；429 限流 → rate_limit；
// 5xx → transport；其余 → content。
func keyErrorKindByStatus(status int) KeyErrorKind {
	switch {
	case status == 401 || status == 403:
		return KeyErrorAuth
	case status == 402 || status == 432 || status == 433:
		return KeyErrorQuota
	case status == 429:
		return KeyErrorRateLimit
	case status >= 500:
		return KeyErrorTransport
	default:
		return KeyErrorContent
	}
}

func (e *KeyError) Error() string {
	if e.Err == nil {
		return "key error"
	}
	return e.Err.Error()
}

func (e *KeyError) Unwrap() error { return e.Err }

// ErrorCode exposes the stable failure code for diagnostics and telemetry.
// The provider-level Kind is more specific than an HTTP status, so map from it.
func (e *KeyError) ErrorCode() errcode.Code {
	switch e.Kind {
	case KeyErrorAuth:
		return errcode.AccessDenied
	case KeyErrorRateLimit, KeyErrorQuota:
		return errcode.RateLimit
	case KeyErrorContent:
		return errcode.Unknown
	default:
		return errcode.Network
	}
}

// ErrNoAvailableKey 池内无可用 key 的稳定哨兵（errors.Is 判定），自身文本不做本地化。
var ErrNoAvailableKey = errors.New("provider: no available key")

// NoKeyError 返回包裹 ErrNoAvailableKey 的本地化错误，供各 provider 在
// NextUsable 取不到 key 时统一返回，避免携带空 key 打上游。
func NoKeyError(name string) error {
	return fmt.Errorf("%s: %w", i18n.T("provider.keypool.no_available_key", "Name", name), ErrNoAvailableKey)
}

// NoKeyErrorUntil 同 NoKeyError，附带最早恢复剩余等待（秒），供诊断区分
// 「Key 冷却」与「server 冷却」并给出恢复时间。
func NoKeyErrorUntil(name string, wait time.Duration) error {
	if wait <= 0 {
		return NoKeyError(name)
	}
	secs := int64(wait.Round(time.Second) / time.Second)
	if secs <= 0 {
		secs = 1
	}
	return fmt.Errorf("%s: %w", i18n.T("provider.keypool.no_available_key_until", "Name", name, "Seconds", secs), ErrNoAvailableKey)
}
