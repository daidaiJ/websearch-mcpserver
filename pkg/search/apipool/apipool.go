package apipool

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync/atomic"
	"time"

	"websearch/pkg/errcode"
	"websearch/pkg/i18n"
	"websearch/pkg/log"
	"websearch/pkg/search/core"
	"websearch/pkg/search/provider"
	"websearch/pkg/telemetry"
)

// searchWithContext 对实现 core.ContextSearcher 的引擎走 ctx 入口，其余保持旧接口。
func searchWithContext(ctx context.Context, engine core.SearchInf, query string) ([]core.SearchResult, error) {
	if cs, ok := engine.(core.ContextSearcher); ok {
		return cs.SearchRawContext(ctx, query)
	}
	return engine.SearchRaw(query)
}

// ApipoolProvider 单个供应商：搜索引擎 + 对应的 KeyPool（免费引擎 pool 为 nil）。
// name 为供应商配置名（baidu/tavily/exa/anysearch/doubao），weighted 策略权重匹配用；
// 为空时回退 engine.Name()。
type ApipoolProvider struct {
	name              string
	engine            core.SearchInf
	pool              *provider.KeyPool
	anonymousCooldown bool // 无 Key 时按出口 IP 计额的 API 供应商：pool==nil 启用 provider 级冷却
}

// NewApipoolProvider 创建 apipool 供应商条目（供编排层工厂组装）。
func NewApipoolProvider(name string, engine core.SearchInf, pool *provider.KeyPool) ApipoolProvider {
	return ApipoolProvider{name: name, engine: engine, pool: pool}
}

// WithAnonymousCooldown 标记无 Key 时按出口 IP 计额的供应商（AnySearch 匿名档、
// Firecrawl 零 Key、You.com 免费档、Keenable 公开档）：pool == nil 时在 apipool
// 层记录 provider 级冷却（与 Key 池冷却分开），429 优先消费 Retry-After。
// 本地引擎与 mcphub 自带冷却，不启用该标记，避免重复冷却。
func (p ApipoolProvider) WithAnonymousCooldown() ApipoolProvider {
	p.anonymousCooldown = true
	return p
}

// Name 返回供应商配置名；未显式命名时回退引擎名。
func (p ApipoolProvider) Name() string {
	if p.name != "" {
		return p.name
	}
	return p.engine.Name()
}

// ApipoolSearchImpl API Key 池轮转搜索引擎。
//
// 支持三种策略：
//   - round-robin（默认）：跨请求轮转起始供应商，同一次请求内先用完当前供应商所有可用 SK 再 fallback
//   - priority：始终从第一个供应商开始，用完所有 SK → 下一个供应商 → web 兜底
//   - weighted：按权重加权随机选择起始供应商（权重按可用 SK 数累加），失败切换链路相同
//
// 三种策略都支持同供应商内 SK 重试：key 失败按 KeyErrorKind 分类处置（B3），
// auth/rate_limit 类冷却该 key 后尝试同 pool 下一个可用 key；transport/content
// 类与 key 无关，直接级联下一个供应商。
type ApipoolSearchImpl struct {
	providers    []ApipoolProvider
	states       []*providerCooldown // 与 providers 对齐的匿名档 provider 级冷却（仅 pool==nil 且标记启用时使用）
	strategy     string              // "round-robin" / "priority" / "weighted"
	idx          atomic.Uint64       // round-robin 轮转游标
	maxSize      int                 // 全局最大结果数，0 = 不限
	weights      map[string]int      // weighted 策略：供应商名 → 单 Key 权重
	rateLimitTTL time.Duration       // rate_limit 类短冷却时长；0 = provider.KeyRateLimitCooldown（测试注入更短值）
}

// providerCooldown 无 Key（匿名档）供应商的 provider 级冷却状态，与 KeyPool 分开。
type providerCooldown struct {
	until atomic.Int64 // UnixNano；0 = 未冷却
}

func (s *providerCooldown) cooled(now time.Time) bool {
	return s != nil && s.until.Load() > now.UnixNano()
}

func (s *providerCooldown) remaining(now time.Time) time.Duration {
	if s == nil {
		return 0
	}
	return time.Duration(s.until.Load() - now.UnixNano())
}

// coolFor 标记冷却 d；与已有截止取更晚者，避免短冷却覆盖长冷却。
func (s *providerCooldown) coolFor(d time.Duration) {
	if s == nil || d <= 0 {
		return
	}
	until := time.Now().Add(d).UnixNano()
	for {
		cur := s.until.Load()
		if cur >= until || s.until.CompareAndSwap(cur, until) {
			return
		}
	}
}

func (s *providerCooldown) clear() {
	if s != nil {
		s.until.Store(0)
	}
}

// NewApipoolSearch 创建 ApipoolSearchImpl，providers 顺序即为优先级顺序。
func NewApipoolSearch(strategy string, providers ...ApipoolProvider) *ApipoolSearchImpl {
	switch strategy {
	case "priority", "weighted":
	default:
		strategy = "round-robin"
	}
	states := make([]*providerCooldown, len(providers))
	for i := range states {
		states[i] = &providerCooldown{}
	}
	return &ApipoolSearchImpl{providers: providers, states: states, strategy: strategy}
}

// SetWeights 设置 weighted 策略的供应商权重（供应商名 → 单 Key 权重）。
// 供应商有效权重 = 配置权重 × 当前可用 SK 数（免费引擎无 pool，固定为 1）。
func (a *ApipoolSearchImpl) SetWeights(w map[string]int) {
	a.weights = w
}

// rateLimitCooldown 返回 rate_limit 类短冷却时长；0 值回退包级默认（供测试注入）。
func (a *ApipoolSearchImpl) rateLimitCooldown() time.Duration {
	if a.rateLimitTTL > 0 {
		return a.rateLimitTTL
	}
	return provider.KeyRateLimitCooldown
}

// SetMaxSize 设置全局最大结果数。
func (a *ApipoolSearchImpl) SetMaxSize(n int) {
	a.maxSize = n
}

func (a *ApipoolSearchImpl) Name() string { return "apipool" }

// ProviderNames returns the configured provider order (tests and startup logs).
func (a *ApipoolSearchImpl) ProviderNames() []string {
	out := make([]string, 0, len(a.providers))
	for _, p := range a.providers {
		name := p.name
		if name == "" {
			name = p.engine.Name()
		}
		out = append(out, name)
	}
	return out
}

func (a *ApipoolSearchImpl) Search(query string) (string, error) {
	results, err := a.SearchRaw(query)
	if err != nil {
		return "", err
	}
	return a.MergeContent(query, results)
}

func (a *ApipoolSearchImpl) SearchRawWithTimeRange(query string, lookbackDays int) ([]core.SearchResult, error) {
	return a.SearchRawWithTimeRangeContext(context.Background(), query, lookbackDays)
}

// SearchRawContext 实现 core.ContextSearcher：ctx 贯穿供应商轮转与同 pool SK 重试，
// 请求取消后不再切换下一个供应商。
func (a *ApipoolSearchImpl) SearchRawContext(ctx context.Context, query string) ([]core.SearchResult, error) {
	return a.searchRaw(ctx, query, -1)
}

// SearchRawWithTimeRangeContext 实现 core.ContextTimeRanger。
func (a *ApipoolSearchImpl) SearchRawWithTimeRangeContext(ctx context.Context, query string, lookbackDays int) ([]core.SearchResult, error) {
	return a.searchRaw(ctx, query, lookbackDays)
}

// lookbackDays = -1 is internal-only: preserve the provider's SearchRaw defaults.
func (a *ApipoolSearchImpl) searchRaw(ctx context.Context, query string, lookbackDays int) ([]core.SearchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	n := len(a.providers)
	if n == 0 {
		return nil, errors.New(i18n.T("search.apipool.no_providers"))
	}

	start := a.pickStartIndex()

	var lastErr error
	for i := 0; i < n; i++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("search.apipool.request_canceled"), err)
		}
		idx := (start + i) % n
		p := a.providers[idx]
		st := a.state(idx)
		now := time.Now()
		if p.pool == nil && p.anonymousCooldown && st.cooled(now) {
			until := now.Add(st.remaining(now)).Format("15:04:05")
			lastErr = errors.New(i18n.T("search.apipool.provider_cooling", "Name", p.Name(), "Until", until))
			continue
		}
		results, err := a.callProviderWithRetry(ctx, p, query, lookbackDays)
		if err == nil {
			if p.pool == nil && p.anonymousCooldown {
				st.clear()
			}
			return results, nil
		}
		if p.pool == nil && p.anonymousCooldown {
			if d := keylessProviderCooldown(err, a.rateLimitCooldown()); d > 0 {
				st.coolFor(d)
			}
		}
		log.InfoT("log.search.apipool.apipool_all_sks_of_unavailable_switching", "name", p.engine.Name(), "err", err)
		lastErr = err
	}
	return nil, fmt.Errorf("%s: %w", i18n.T("search.apipool.all_providers_failed"), lastErr)
}

// state 返回第 idx 个供应商的匿名档冷却状态；直接构造的 ApipoolSearchImpl
// 未初始化 states 时按无状态处理。
func (a *ApipoolSearchImpl) state(idx int) *providerCooldown {
	if idx >= 0 && idx < len(a.states) {
		return a.states[idx]
	}
	return nil
}

// keylessProviderCooldown 计算无 Key 供应商的 provider 级冷却时长：
// auth/quota 复用 Key 层同款默认 TTL，rate_limit 优先 Retry-After 并钳制；
// transport/content 不冷却（交由级联）。未包装 KeyError 的路径回落到统一失败分类。
func keylessProviderCooldown(err error, rateLimitDefault time.Duration) time.Duration {
	if err == nil || errors.Is(err, context.Canceled) {
		return 0
	}
	var ke *provider.KeyError
	if errors.As(err, &ke) {
		switch ke.Kind {
		case provider.KeyErrorAuth:
			return provider.KeyAuthCooldown
		case provider.KeyErrorQuota:
			return provider.KeyQuotaCooldown
		case provider.KeyErrorRateLimit:
			return provider.RetryAfterCooldown(ke.RetryAfter, rateLimitDefault)
		default:
			return 0
		}
	}
	if core.ClassifyFailure(err) == core.FailureRateLimit {
		return rateLimitDefault
	}
	return 0
}

// pickStartIndex 确定起始供应商索引。
func (a *ApipoolSearchImpl) pickStartIndex() int {
	n := len(a.providers)
	if a.strategy == "priority" {
		return 0
	}
	if a.strategy == "weighted" {
		if start, ok := a.pickWeighted(); ok {
			return start
		}
		// 所有供应商有效权重均为 0 时退化为 round-robin
	}
	return int(a.idx.Add(1)-1) % n
}

// pickWeighted 加权随机选择起始供应商（权重比例分配，无状态，突发请求天然分散）。
// 供应商有效权重 = 配置权重 × 当前可用 SK 数；pool 为 nil 的免费引擎固定为 1，
// 保持"百度网页搜索兜底"的定位。返回 false 表示全部权重为 0。
func (a *ApipoolSearchImpl) pickWeighted() (int, bool) {
	weights := make([]int, len(a.providers))
	total := 0
	for i, p := range a.providers {
		weights[i] = a.effectiveWeight(p)
		total += weights[i]
	}
	if total <= 0 {
		return 0, false
	}
	r := rand.IntN(total)
	for i, w := range weights {
		if r < w {
			return i, true
		}
		r -= w
	}
	return 0, false
}

// effectiveWeight 计算供应商有效权重（配置权重 × 可用 SK 数）。
// 权重表未收录的供应商按 1 计；显式配置 0（或负数）表示不参与加权起始选择。
func (a *ApipoolSearchImpl) effectiveWeight(p ApipoolProvider) int {
	if p.pool == nil {
		return 1
	}
	w := 1
	if a.weights != nil {
		name := p.name
		if name == "" {
			name = p.engine.Name()
		}
		if v, ok := a.weights[name]; ok {
			if v > 0 {
				w = v
			} else {
				w = 0
			}
		}
	}
	return w * p.pool.Available()
}

func (a *ApipoolSearchImpl) SearchRaw(query string) ([]core.SearchResult, error) {
	return a.searchRaw(context.Background(), query, -1)
}

// callProviderWithRetry 调用单个供应商，按失败分类处置 key 并重试（B3 查表）：
//   - KeyErrorAuth        → 冷却该 key 30 分钟，同 pool 换下一个 key 重试；
//   - KeyErrorRateLimit   → 短冷却该 key（keyRateLimitCooldown），同 pool 换下一个 key 重试；
//   - KeyErrorQuota       → 冷却该 key 30 分钟（配额按日/月恢复），同 pool 换下一个 key 重试；
//   - KeyErrorTransport / KeyErrorContent / 非 KeyError → 与 key 无关，不冷却也不换 key，
//     直接返回错误让 apipool 级联到下一个供应商；
//   - 池内无可用 key（NextUsable 取不到）→ 引擎返回 ErrNoAvailableKey 包装错误，
//     不再下发已知失效的 key（B8），这里同样不冷却直接级联。
//
// 请求 ctx 取消后立即停止重试。
func (a *ApipoolSearchImpl) callProviderWithRetry(ctx context.Context, p ApipoolProvider, query string, lookbackDays int) ([]core.SearchResult, error) {
	// 免费引擎无 pool，只调一次
	if p.pool == nil {
		return a.callSingle(ctx, p, query, lookbackDays)
	}

	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("search.apipool.request_canceled"), err)
		}
		results, err := a.callSingle(ctx, p, query, lookbackDays)
		if err == nil {
			return results, nil
		}
		var ke *provider.KeyError
		if !errors.As(err, &ke) {
			// 非 key 错误（内容为空等）：与 key 无关，不冷却，级联下一供应商
			return nil, err
		}
		switch ke.Kind {
		case provider.KeyErrorAuth:
			p.pool.MarkInvalidFor(ke.Key, provider.KeyAuthCooldown)
		case provider.KeyErrorRateLimit:
			p.pool.MarkInvalidFor(ke.Key, provider.RetryAfterCooldown(ke.RetryAfter, a.rateLimitCooldown()))
		case provider.KeyErrorQuota:
			p.pool.MarkInvalidFor(ke.Key, provider.KeyQuotaCooldown)
		default:
			// transport / content / 未分类：与 key 无关，不冷却任何 key，不换 key
			return nil, err
		}
		if p.pool.Available() == 0 {
			until := time.Now().Add(p.pool.EarliestRecovery()).Format("15:04:05")
			return nil, fmt.Errorf("%s: %w", i18n.T("search.apipool.all_keys_failed", "Name", p.engine.Name(), "Until", until), err)
		}
		log.InfoT("log.search.apipool.apipool_current_sk_failed_trying_the", "name", p.engine.Name())
	}
}

// callSingle 调用一次搜索引擎（优先走引擎的 ctx 入口）。
func (a *ApipoolSearchImpl) callSingle(ctx context.Context, p ApipoolProvider, query string, lookbackDays int) ([]core.SearchResult, error) {
	started := time.Now()
	var results []core.SearchResult
	var err error
	if lookbackDays >= 0 {
		if tr, ok := p.engine.(core.ContextTimeRanger); ok {
			results, err = tr.SearchRawWithTimeRangeContext(ctx, query, lookbackDays)
		} else if tr, ok := p.engine.(core.SearchTimeRanger); ok {
			results, err = tr.SearchRawWithTimeRange(query, lookbackDays)
		} else {
			results, err = searchWithContext(ctx, p.engine, query)
		}
	} else {
		results, err = searchWithContext(ctx, p.engine, query)
	}
	name := p.name
	if name == "" {
		name = p.engine.Name()
	}
	if errcode.CodeOf(err) != errcode.QuotaSkip {
		telemetry.RecordEventContext(ctx, telemetry.Event{Kind: "provider", Provider: name, Query: query, Success: err == nil, Duration: time.Since(started), ResultCount: len(results), Error: err})
	}
	if err != nil {
		return nil, err
	}
	if a.maxSize > 0 && len(results) > a.maxSize {
		results = results[:a.maxSize]
	}
	return results, nil
}

func (a *ApipoolSearchImpl) MergeContent(query string, results []core.SearchResult) (string, error) {
	if len(results) == 0 {
		return "", errors.New(i18n.T("provider.merge.no_results"))
	}
	var buf strings.Builder
	buf.Grow(1024 * len(results))
	buf.WriteString(core.MDSearchHeader(query, len(results)))
	for i, val := range results {
		if core.ShowMetaEnabled() {
			buf.WriteString(core.FormatMDScore(i+1, val.Title, val.Url, val.Engine, core.FormatScore(val.Score), core.FormatDateSource(val.PublishDate, val.DateSource), val.Content))
		} else {
			buf.WriteString(core.FormatMD(i+1, val.Title, val.Url, val.Content))
		}
	}
	return buf.String(), nil
}
