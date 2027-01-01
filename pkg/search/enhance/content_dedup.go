package enhance

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"websearch/pkg/search/core"
)

// 正文近重复判定：去掉 URL 后取字母/数字流，切成 8 字符重叠片段，
// 较短文本的片段至少 100 个且 80% 以上被另一篇覆盖时视为同一内容。
// 阈值来自 mixed-search 的实测校准：八成能识别转载/镜像，七成会误合并版本化文档。
const (
	contentShingleLen  = 8
	minContentShingles = 100
	// contentMinRunes 是可能产生 100 个去重片段的最短字母/数字长度；
	// 更短的正文在提取阶段直接跳过，不分配片段数组。
	contentMinRunes       = contentShingleLen + minContentShingles - 1
	contentContainmentNum = 4
	contentContainmentDen = 5
)

// ApplyContentDedup 按原顺序保留正文不近重复的结果，返回保留结果与被丢弃条数。
// 短文本（去 URL 后不足 minContentShingles 个片段）无法判断，始终保留。
func ApplyContentDedup(results []core.SearchResult) ([]core.SearchResult, int) {
	if len(results) <= 1 {
		return results, 0
	}
	var kept []core.SearchResult
	var fingerprints [][]uint64
	dropped := 0
	for i, r := range results {
		fp := contentShingles(r.Content)
		dup := false
		if len(fp) >= minContentShingles {
			for _, prev := range fingerprints {
				if shinglesContain(prev, fp) {
					dup = true
					break
				}
			}
		}
		if dup {
			// 延迟到首次命中重复时再复制结果切片；无重复时直接返回原切片。
			if kept == nil {
				kept = make([]core.SearchResult, 0, len(results)-1)
				kept = append(kept, results[:i]...)
			}
			dropped++
			continue
		}
		if kept != nil {
			kept = append(kept, r)
		}
		if len(fp) >= minContentShingles {
			if fingerprints == nil {
				fingerprints = make([][]uint64, 0, len(results)-1)
			}
			fingerprints = append(fingerprints, fp)
		}
	}
	if dropped == 0 {
		return results, 0
	}
	return kept, dropped
}

// contentShingles 返回正文去 URL、按字母数字小写后的 8 字符片段哈希（升序去重）。
func contentShingles(text string) []uint64 {
	if len(text) < contentMinRunes {
		return nil
	}
	runes := contentRunes(text)
	if len(runes) < contentMinRunes {
		return nil
	}
	out := make([]uint64, 0, len(runes)-contentShingleLen+1)
	for i := 0; i+contentShingleLen <= len(runes); i++ {
		out = append(out, hashRunes(runes[i:i+contentShingleLen]))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// contentRunes 提取小写字母/数字，跳过 http(s) URL，避免链接差异干扰比较。
// 直接按 UTF-8 字节扫描，ASCII 走快路径，避免整段转换与逐字符前缀切片分配。
func contentRunes(text string) []rune {
	out := make([]rune, 0, len(text))
	for i := 0; i < len(text); {
		if isURLStart(text, i) {
			j := i
			for j < len(text) {
				r, size := utf8.DecodeRuneInString(text[j:])
				if unicode.IsSpace(r) || strings.ContainsRune(")]>\"", r) {
					break
				}
				j += size
			}
			i = j
			continue
		}
		b := text[i]
		if b < utf8.RuneSelf {
			switch {
			case b >= 'a' && b <= 'z', b >= '0' && b <= '9':
				out = append(out, rune(b))
			case b >= 'A' && b <= 'Z':
				out = append(out, rune(b-'A'+'a'))
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, unicode.ToLower(r))
		}
		i += size
	}
	return out
}

func isURLStart(s string, i int) bool {
	if i >= len(s) || (s[i] != 'h' && s[i] != 'H') {
		return false
	}
	rest := s[i:]
	return (len(rest) >= 7 && strings.EqualFold(rest[:7], "http://")) ||
		(len(rest) >= 8 && strings.EqualFold(rest[:8], "https://"))
}

func hashRunes(rs []rune) uint64 {
	h := uint64(14695981039346656037)
	for _, r := range rs {
		h ^= uint64(r)
		h *= 1099511628211
	}
	return h
}

// shinglesContain 报告的较短集合片段是否至少有 80% 出现在较长集合中。
func shinglesContain(a, b []uint64) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(a) < minContentShingles {
		return false
	}
	required := len(a) * contentContainmentNum
	i, j, both := 0, 0, 0
	for i < len(a) && j < len(b) {
		// 即使剩余片段全部命中也不足 80% 时提前拒绝。
		if (both+len(a)-i)*contentContainmentDen < required {
			return false
		}
		switch {
		case a[i] == b[j]:
			both++
			i++
			j++
		case a[i] < b[j]:
			i++
		default:
			j++
		}
	}
	return both*contentContainmentDen >= required
}
