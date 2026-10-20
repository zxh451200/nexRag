// Package ragtext 是 RAG 各层共用的轻量文本工具：句子切分、字符二元组、相关度打分。
// 不依赖引擎与框架，让 native 本地引擎与检索问答流水线共用同一套口径（避免两份实现漂移）。
package ragtext

import "strings"

// phraseFloor 是整句命中时的相关度保底分。
const phraseFloor = 0.9

// Norm 归一化：小写、去掉所有空白，便于整句匹配与二元组比较。
func Norm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }

// Bigrams 返回文本的去重字符二元组集合。
func Bigrams(s string) map[string]struct{} {
	r := []rune(Norm(s))
	set := make(map[string]struct{}, len(r))
	for i := 0; i+1 < len(r); i++ {
		set[string(r[i:i+2])] = struct{}{}
	}
	return set
}

// Coverage 返回「query 的二元组被 text 覆盖的比例」（0..1）；query 不足 2 字时退化为是否包含。
func Coverage(query, text string) float64 {
	q := Bigrams(query)
	if len(q) == 0 {
		nq, nt := Norm(query), Norm(text)
		if nq == "" {
			return 0
		}
		if strings.Contains(nt, nq) {
			return 1
		}
		return 0
	}
	t := Bigrams(text)
	hit := 0
	for g := range q {
		if _, ok := t[g]; ok {
			hit++
		}
	}
	return float64(hit) / float64(len(q))
}

// ContainsPhrase 报告 text 是否原样包含 query（均归一化后比较）。
func ContainsPhrase(query, text string) bool {
	nq := Norm(query)
	return nq != "" && strings.Contains(Norm(text), nq)
}

// Relevance 是检索与摘录统一使用的相关度：二元组覆盖度，整句命中时保底 0.9。
func Relevance(query, text string) float64 {
	score := Coverage(query, text)
	if score < phraseFloor && ContainsPhrase(query, text) {
		score = phraseFloor
	}
	return score
}

// Sentences 按句末标点 / 换行切句（保留切点），丢弃纯空白片段。
func Sentences(s string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if t := strings.TrimSpace(b.String()); t != "" {
			out = append(out, t)
		}
		b.Reset()
	}
	for _, r := range s {
		b.WriteRune(r)
		if IsSentenceEnd(r) {
			flush()
		}
	}
	flush()
	return out
}

// IsSentenceEnd 报告该字符是否为句末标点。
func IsSentenceEnd(r rune) bool {
	switch r {
	case '.', '!', '?', ';', '\n', '。', '！', '？', '；', '…':
		return true
	}
	return false
}
