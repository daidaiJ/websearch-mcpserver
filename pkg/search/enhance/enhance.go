package enhance

import (
	"math"
	"sort"
	"websearch/pkg/search/core"

	"websearch/pkg/antirobot"
	"websearch/pkg/config"
	"websearch/pkg/log"
)

// ──────────────────────────────────────────────────────────────────────────────
// Wigolo 本地评分增强流水线：RRF 融合 + 局部信号 + 多层 Boost + 阀值过滤。
// 参考 docs/native-engine-optimization.md。整个流水线为纯启发式，不依赖任何 AI 模型。
//
// 评分公式：
//   final = rrf × dq × (0.5 + 0.5×la) × rare
//   final = final + consensus_boost + authority_boost
//   final = final × recency_factor        (仅时间敏感查询)
//   保留条件: final >= threshold（Top-1 / 每引擎保底）
// ──────────────────────────────────────────────────────────────────────────────

const rrfK = 60.0 // RRF 融合常数

// Options 评分流水线的可回放参数。默认值由 DefaultOptions 给出，与现有行为
// 等价；benchmark 与历史回放通过覆盖字段来测量单个参数的影响。零值 Options
// 是一组显式实验条件（无 Boost、无词汇对齐），不是默认配置。
type Options struct {
	RRFK               float64 // RRF 常数，<=0 时回落到 60
	LexicalWeight      float64 // 词汇对齐权重 [0,1]；0 = 关闭，默认 0.5
	ConsensusScale     float64 // 多引擎共识加分倍率，0 = 关闭，默认 1
	AuthorityScale     float64 // 权威性加分倍率，0 = 关闭，默认 1
	PrimarySourceBoost bool    // 数据/统计意图下的官方一手源加分，默认 true
	RecencyScale       float64 // 新鲜度乘数强度：0 = 关闭，1 = 当前行为
	DomainQualityScale float64 // 域名品质因子的指数：0 = 关闭，1 = 当前行为
	RareTermsScale     float64 // 稀有词因子的指数：0 = 关闭，1 = 当前行为
	Threshold          float64 // final score 阈值，<=0 时由 ApplyScoreFloor 取 0.05
	MaxSize            int     // 截断条数，0 = 不限
	ContentDedup       bool    // 正文近重复过滤（默认开启，由 DefaultOptions 设置）
	MMR                config.MMRConfig
}

// DefaultOptions 返回当前生产默认值，供 benchmark 以“只改一个字段”的方式扫参。
func DefaultOptions() Options {
	return Options{
		RRFK:               rrfK,
		LexicalWeight:      0.5,
		ConsensusScale:     1,
		AuthorityScale:     1,
		PrimarySourceBoost: true,
		RecencyScale:       1,
		DomainQualityScale: 1,
		RareTermsScale:     1,
		ContentDedup:       true,
	}
}

// Normalize 把越界值收回到可用范围；零值是合法实验条件，不做默认值替换。
func (o Options) Normalize() Options {
	if o.RRFK <= 0 {
		o.RRFK = rrfK
	}
	o.LexicalWeight = clamp01(o.LexicalWeight)
	o.ConsensusScale = max0(o.ConsensusScale)
	o.AuthorityScale = max0(o.AuthorityScale)
	o.RecencyScale = max0(o.RecencyScale)
	o.DomainQualityScale = max0(o.DomainQualityScale)
	o.RareTermsScale = max0(o.RareTermsScale)
	return o
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func max0(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}

// RRFScore 对单个 URL 在各引擎中的排名做 Reciprocal Rank Fusion。
// ranks: engine -> rank（0 基）；K <= 0 时取默认 60。
func RRFScore(ranks map[string]int, K float64) float64 {
	if K <= 0 {
		K = rrfK
	}
	var score float64
	for _, rank := range ranks {
		score += 1.0 / (K + float64(rank))
	}
	return score
}

// engineFamilyMap 引擎家族映射：同一上游的引擎归同一 family，共识计票按 family
// 去重，避免"百度网页引擎 + 百度千帆 API"命中同一 URL 时双计共识。映射表留扩展位，
// 新增多引擎同上游场景时在此登记。
var engineFamilyMap = map[string]string{
	"baidu_api": "baidu", // 千帆 web_search 端点
	"baidu_ai":  "baidu", // 千帆 AI Search 端点
	"baidu_web": "baidu", // apipool 包装的百度网页引擎
}

// EngineFamily 返回引擎所属家族：有映射的归并到同一上游名，其余引擎名为自身 family。
func EngineFamily(name string) string {
	if f, ok := engineFamilyMap[name]; ok {
		return f
	}
	return name
}

// ConsensusBoost 多引擎共识加分（加性）。numEngines 应传入去重后的 family 数
// （见 EngineFamily），而非原始引擎数。
func ConsensusBoost(numEngines int) float64 {
	switch {
	case numEngines <= 1:
		return 0
	case numEngines == 2:
		return 0.05
	case numEngines == 3:
		return 0.10
	default:
		return 0.12
	}
}

// normalizeURLKey 归一化 URL 作为跨引擎去重键，统一委托 core.NormalizeURL
// （scheme/host 小写、去 fragment、剥离 utm_* 与点击/分享追踪白名单、保留 ref、
// 查询参数排序、非根路径去尾斜杠）。旧实现只忽略 scheme/www/尾斜杠但保留
// 原始查询串（不剥追踪参数、不排序），与 hybrid 的单引擎去重键是两套语义，
// 现与 hybrid 一致。空 URL 返回空。
func normalizeURLKey(raw string) string {
	return core.NormalizeURL(raw)
}

// resultKeys 学术结果去重键组：DOI 与 URL 各生成一个键，任一键命中即视为同文。
// 仅按 DOI 单键会漏掉"一方有 DOI 一方只有相同 URL"的合并，故用双键交集匹配。
// 两键均为空时返回空（调用方应跳过该结果）。
func resultKeys(r core.SearchResult) []string {
	keys := make([]string, 0, 2)
	if doi := antirobot.NormalizeDOI(r.DOI); doi != "" {
		keys = append(keys, "doi:"+doi)
	}
	if k := normalizeURLKey(r.Url); k != "" {
		keys = append(keys, "url:"+k)
	}
	return keys
}

// urlAgg 单个去重 URL 的聚合信息。
type urlAgg struct {
	res         core.SearchResult
	rrf         float64
	engines     map[string]struct{}
	engineOrder []string
	families    map[string]struct{} // 去重后的引擎 family（同上游引擎不双计共识）
}

// EnhanceResults 对多引擎按引擎排序的结果桶执行完整评分流水线，
// 返回统一评分、去重、过滤、排序、截断后的结果（不启用 MMR 重排）。
func EnhanceResults(query string, buckets []core.ScoreBucket, threshold float64, maxSize int) []core.SearchResult {
	return EnhanceResultsMMR(query, buckets, threshold, maxSize, config.MMRConfig{})
}

// EnhanceResultsMMR 在 EnhanceResults 基础上支持 MMR 多样性重排：
// 评分排序 → ApplyScoreFloor 阀值过滤 → MMR 重排 → maxSize 截断。
// mmr.Enabled 为 false 时行为与 EnhanceResults 完全一致。
func EnhanceResultsMMR(query string, buckets []core.ScoreBucket, threshold float64, maxSize int, mmr config.MMRConfig) []core.SearchResult {
	opts := DefaultOptions()
	opts.Threshold = threshold
	opts.MaxSize = maxSize
	opts.MMR = mmr
	return EnhanceResultsWithOptions(query, buckets, opts)
}

// EnhanceResultsWithOptions 是参数化入口：benchmark 与历史回放通过 Options
// 覆盖 RRF 常数、Boost 强度、阈值与 MMR，生产路径仍走 EnhanceResultsMMR。
func EnhanceResultsWithOptions(query string, buckets []core.ScoreBucket, opts Options) []core.SearchResult {
	results, _ := EnhanceResultsWithOptionsStats(query, buckets, opts)
	return results
}

// EnhanceResultsWithOptionsStats 同 EnhanceResultsWithOptions，另返回正文近重复
// 过滤丢弃条数，供编排层把 content_dedup 与其它过滤分开计数。
func EnhanceResultsWithOptionsStats(query string, buckets []core.ScoreBucket, opts Options) ([]core.SearchResult, int) {
	opts = opts.Normalize()
	hasError := HasErrorToken(query)
	temporal := HasTemporalIntent(query)

	order := make([]string, 0)
	m := make(map[string]*urlAgg)

	for _, b := range buckets {
		w := b.Weight
		if w <= 0 {
			w = 1.0
		}
		for rank, r := range b.Results {
			key := normalizeURLKey(r.Url)
			if key == "" {
				continue
			}
			a, ok := m[key]
			if !ok {
				a = &urlAgg{res: r, engines: make(map[string]struct{}), families: make(map[string]struct{})}
				m[key] = a
				order = append(order, key)
			} else {
				// 合并元数据：保留更完整的内容/标题/日期
				if len(r.Content) > len(a.res.Content) {
					a.res.Content = r.Content
				}
				if a.res.Title == "" && r.Title != "" {
					a.res.Title = r.Title
				}
				core.PreferDate(&a.res, r)
			}
			// RRF: 排名 0 基，与 spec 及 RRFScore 一致（顶部结果得 1/K）
			a.rrf += w * (1.0 / (opts.RRFK + float64(rank)))
			if _, dup := a.engines[b.Name]; !dup {
				a.engines[b.Name] = struct{}{}
				a.engineOrder = append(a.engineOrder, b.Name)
				a.families[EngineFamily(b.Name)] = struct{}{}
			}
		}
	}

	scored := make([]core.SearchResult, 0, len(order))
	for _, key := range order {
		a := m[key]
		la := LexicalAlignment(query, a.res.Title, a.res.Content)
		dq := math.Pow(DomainQuality(a.res.Url, query, hasError), opts.DomainQualityScale)
		rareRaw := RareTermsFactor(query, a.res.Title, a.res.Content)
		rare := math.Pow(rareRaw, opts.RareTermsScale)

		lexical := (1 - opts.LexicalWeight) + opts.LexicalWeight*la
		score := a.rrf * dq * lexical * rare
		score += ConsensusBoost(len(a.families)) * opts.ConsensusScale
		score += AuthorityBoostWithPrimarySources(query, a.res.Url, rareRaw, opts.PrimarySourceBoost) * opts.AuthorityScale
		recency := RecencyFactor(temporal, a.res.PublishDate)
		score *= 1 + opts.RecencyScale*(recency-1)

		a.res.Score = score
		a.res.Engines = a.engineOrder
		scored = append(scored, a.res)
	}

	// 按最终分降序（稳定排序保证同分顺序确定）
	sort.SliceStable(scored, func(i, j int) bool {
		return scored[i].Score > scored[j].Score
	})

	before := len(scored)
	scored = ApplyScoreFloor(scored, opts.Threshold)

	// 正文近重复过滤：重复正文不再占用返回名额（阀值过滤之后、MMR 之前）
	contentDupDropped := 0
	if opts.ContentDedup {
		scored, contentDupDropped = ApplyContentDedup(scored)
	}

	// MMR 多样性重排（阀值过滤之后、maxSize 截断之前）
	if opts.MMR.Enabled {
		scored = ApplyMMR(scored, opts.MMR.Lambda, mmrTargetN(opts.MMR, opts.MaxSize, len(scored)))
	}

	if opts.MaxSize > 0 && len(scored) > opts.MaxSize {
		scored = scored[:opts.MaxSize]
	}

	log.InfoT("log.search.enhance.wigolo_score_enhancement_intent_error_temporal", "classifyIntent", classifyIntent(query), "hasError", hasError, "temporal", temporal, "enabled", opts.MMR.Enabled, "before", before, "len", len(scored), "len2", len(scored))
	return scored, contentDupDropped
}

// mmrTargetN 计算 MMR 的目标条数（纯函数，便于直接断言）：
//   - target_count > 0：以显式配置为上限，与输入条数取小；
//   - target_count 缺省（0）且 maxSize > 0：跟随 maxSize——MMR 贪心选择具有
//     前缀性（选前 k 项与对全量选择后的前 k 项相同），超出 maxSize 的尾部终将
//     被截断丢弃，对全量做二次方重排是纯浪费；
//   - maxSize <= 0（全局不限）：对全量重排，不额外截断。
func mmrTargetN(mmr config.MMRConfig, maxSize, total int) int {
	targetN := mmr.TargetCount
	if targetN <= 0 {
		targetN = maxSize
	}
	if targetN <= 0 || targetN > total {
		targetN = total
	}
	return targetN
}

// ApplyScoreFloor 相关性阀值过滤，裁剪低质量上下文：
//   - score < threshold 的结果被丢弃（真正的低质量裁剪）
//   - Top-1 永不过滤（保证至少有一条最相关结果）
//   - 至少返回 2 条（若原结果 >= 2），避免过度裁剪导致上下文过空
//
// 输入需已按 score 降序排序。
func ApplyScoreFloor(results []core.SearchResult, threshold float64) []core.SearchResult {
	if threshold <= 0 {
		threshold = 0.05
	}
	if len(results) == 0 {
		return results
	}

	kept := make([]core.SearchResult, 0, len(results))
	for i, r := range results {
		if i == 0 { // Top-1 永不过滤
			kept = append(kept, r)
			continue
		}
		if r.Score >= threshold {
			kept = append(kept, r)
		}
	}

	// 仅剩 Top-1 时补第二条，保证最少 2 条结果
	if len(kept) < 2 && len(results) >= 2 {
		kept = append(kept, results[1])
	}
	return kept
}
