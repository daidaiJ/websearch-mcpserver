package enhance

import (
	"fmt"
	"strings"
	"testing"

	"websearch/pkg/search/core"
)

// variedText 生成足够长且 8-gram 去重后仍有上百个独立片段的测试正文。
func variedText(seed int, words int) string {
	var b strings.Builder
	for i := 0; i < words; i++ {
		fmt.Fprintf(&b, "w%02d item%03d alpha%02d ", seed%97, i%1000, (i*7+seed)%100)
	}
	return b.String()
}

func benchmarkDedupResults(n, words, dupEvery int) []core.SearchResult {
	results := make([]core.SearchResult, n)
	for i := range results {
		seed := i
		if dupEvery > 0 && i > 0 && i%dupEvery == 0 {
			seed = i - 1
		}
		results[i] = core.SearchResult{
			Title:   fmt.Sprintf("r%d", i),
			Url:     fmt.Sprintf("https://e%d.example/p", i),
			Content: variedText(seed, words),
		}
	}
	return results
}

// 典型摘要长度（约 300 片段）：20 条结果，每 6 条一条近重复。
func BenchmarkApplyContentDedupTypical(b *testing.B) {
	results := benchmarkDedupResults(20, 20, 6)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = ApplyContentDedup(results)
	}
}

// 长正文压力（约 4000 片段）：50 条结果，每 10 条一条近重复。
func BenchmarkApplyContentDedupLargeBody(b *testing.B) {
	results := benchmarkDedupResults(50, 250, 10)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = ApplyContentDedup(results)
	}
}

// 短摘要（低于 100 片段阈值）：应快速跳过，不进入片段哈希。
func BenchmarkApplyContentDedupShortSnippets(b *testing.B) {
	results := benchmarkDedupResults(50, 4, 0)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = ApplyContentDedup(results)
	}
}

func TestApplyContentDedupDropsNearDuplicates(t *testing.T) {
	base := variedText(1, 80)
	dup := base + " 转载补充 " + variedText(2, 3)
	distinct := variedText(3, 80)
	results := []core.SearchResult{
		{Title: "original", Url: "https://a.example/1", Content: base},
		{Title: "mirror", Url: "https://b.example/2", Content: dup},
		{Title: "other", Url: "https://c.example/3", Content: distinct},
	}
	kept, dropped := ApplyContentDedup(results)
	if dropped != 1 {
		t.Fatalf("dropped = %d, want 1", dropped)
	}
	if len(kept) != 2 || kept[0].Url != "https://a.example/1" || kept[1].Url != "https://c.example/3" {
		t.Fatalf("kept = %+v", kept)
	}
}

func TestApplyContentDedupExemptsShortText(t *testing.T) {
	short := "golang release notes 2026"
	results := []core.SearchResult{
		{Title: "a", Url: "https://a.example", Content: short},
		{Title: "b", Url: "https://b.example", Content: short},
	}
	kept, dropped := ApplyContentDedup(results)
	if dropped != 0 || len(kept) != 2 {
		t.Fatalf("short identical text must be kept: kept=%d dropped=%d", len(kept), dropped)
	}
}

func TestApplyContentDedupHandlesCJKText(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 300; i++ {
		b.WriteRune(rune(0x4E00 + (i*37+11)%2000))
	}
	base := b.String()
	results := []core.SearchResult{
		{Title: "原文", Url: "https://a.example/1", Content: base + " https://source.example/1"},
		{Title: "转载", Url: "https://b.example/2", Content: base + "补充"},
	}
	kept, dropped := ApplyContentDedup(results)
	if dropped != 1 || len(kept) != 1 || kept[0].Url != "https://a.example/1" {
		t.Fatalf("CJK near-duplicate should be dropped: kept=%d dropped=%d", len(kept), dropped)
	}
}

func TestApplyContentDedupIgnoresURLsInsideContent(t *testing.T) {
	body := variedText(5, 80)
	results := []core.SearchResult{
		{Title: "a", Url: "https://a.example", Content: body + " https://source.example/path?x=1"},
		{Title: "b", Url: "https://b.example", Content: body + " https://mirror.example/other?y=2"},
	}
	_, dropped := ApplyContentDedup(results)
	if dropped != 1 {
		t.Fatalf("differing embedded URLs should not prevent dedup, dropped=%d", dropped)
	}
}

func TestApplyContentDedupKeepsPartiallyOverlappingContent(t *testing.T) {
	prefix := variedText(7, 60)
	baseBody := prefix + variedText(8, 100)
	variantBody := prefix + variedText(9, 100)
	results := []core.SearchResult{
		{Title: "a", Url: "https://a.example", Content: baseBody},
		{Title: "b", Url: "https://b.example", Content: variantBody},
	}
	_, dropped := ApplyContentDedup(results)
	if dropped != 0 {
		t.Fatalf("content below 80%% containment must be kept, dropped=%d", dropped)
	}
}

func TestEnhanceResultsContentDedupOption(t *testing.T) {
	base := variedText(11, 80)
	buckets := []core.ScoreBucket{
		{Name: "a", Weight: 1, Results: []core.SearchResult{
			{Title: "original", Url: "https://a.example/1", Content: base},
			{Title: "mirror", Url: "https://b.example/2", Content: base + " extra"},
		}},
		{Name: "b", Weight: 1, Results: []core.SearchResult{
			{Title: "unique", Url: "https://c.example/3", Content: variedText(12, 80)},
		}},
	}

	opts := DefaultOptions()
	opts.Threshold = 0.001
	enabled, dropped := EnhanceResultsWithOptionsStats("test query", buckets, opts)
	if len(enabled) != 2 || dropped != 1 {
		t.Fatalf("default options should dedup content duplicates, got %d results (dropped=%d)", len(enabled), dropped)
	}
	opts.ContentDedup = false
	disabled, dropped := EnhanceResultsWithOptionsStats("test query", buckets, opts)
	if len(disabled) != 3 || dropped != 0 {
		t.Fatalf("ContentDedup=false should keep all 3 results, got %d (dropped=%d)", len(disabled), dropped)
	}
}
