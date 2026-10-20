package ragops

import (
	"fmt"
	"strings"
	"testing"
)

// ---- 组合生成 ----

func TestBuildAutoRagCombosDefaultsAndCap(t *testing.T) {
	// 默认组合空间 3(topK) × 3(similarity) × 2(rerank) = 18，默认 maxCombos=12 截断。
	def := buildAutoRagCombos(nil, nil, nil, 0)
	if len(def) != autoRagDefaultMaxCombos {
		t.Fatalf("default combos = %d, want %d", len(def), autoRagDefaultMaxCombos)
	}
	// maxCombos 超过硬上限时钳制到硬上限：默认空间只有 18 个，故为 18。
	capped := buildAutoRagCombos(nil, nil, nil, 1000)
	if len(capped) != 18 {
		t.Fatalf("capped combos = %d, want 18", len(capped))
	}
	// 组合内不能有重复。
	seen := map[string]bool{}
	for _, c := range capped {
		k := fmt.Sprintf("%d|%.4f|%t", c.TopK, c.Similarity, c.Rerank)
		if seen[k] {
			t.Fatalf("duplicate combo %s", k)
		}
		seen[k] = true
	}
}

func TestBuildAutoRagCombosCustomAndDedup(t *testing.T) {
	got := buildAutoRagCombos([]int{3, 3, 5}, []float64{0, 0.2, 0.2}, []bool{true}, 10)
	// 去重后 topK={3,5} × sim={0,0.2} × rerank={true} = 4。
	if len(got) != 4 {
		t.Fatalf("combos = %d, want 4 (%+v)", len(got), got)
	}
	if got[0].TopK != 3 || got[0].Similarity != 0 || !got[0].Rerank {
		t.Fatalf("first combo unexpected: %+v", got[0])
	}
	// 截断：maxCombos=1 只返回 1 个。
	if one := buildAutoRagCombos(nil, nil, nil, 1); len(one) != 1 {
		t.Fatalf("maxCombos=1 combos = %d, want 1", len(one))
	}
}

func TestSanitizeCombosClampAndHardCap(t *testing.T) {
	// topK 负数被抬到下限，similarity 被夹到 [0,1]。
	ks := sanitizeTopKs([]int{-5, 0, 3})
	if ks[0] != autoRagMinTopK {
		t.Fatalf("topK clamp = %v, want first %d", ks, autoRagMinTopK)
	}
	ss := sanitizeSimilarities([]float64{-1, 2})
	if ss[0] != 0 || ss[1] != 1 {
		t.Fatalf("similarity clamp = %v, want [0 1]", ss)
	}
	// 组合空间大于硬上限时必须被截断到硬上限。
	big := buildAutoRagCombos([]int{1, 2, 3, 4, 5}, []float64{0, 0.1, 0.2, 0.3, 0.4}, []bool{false, true}, 1000)
	if len(big) != autoRagHardMaxCombos {
		t.Fatalf("combos = %d, want hard cap %d", len(big), autoRagHardMaxCombos)
	}
}

// ---- 打分 / 择优 ----

func TestScoreAutoRagAndPickBest(t *testing.T) {
	strong := AutoRagComboMetrics{HitRate: 1, AvgCitations: 3, AvgAnswerLen: 300, AvgLatencyMs: 200}
	weak := AutoRagComboMetrics{HitRate: 0.5, AvgCitations: 3, AvgAnswerLen: 300, AvgLatencyMs: 200}
	slowNoCite := AutoRagComboMetrics{HitRate: 1, AvgCitations: 0, AvgAnswerLen: 300, AvgLatencyMs: 5000}

	strong.Score = scoreAutoRag(autoRagMetrics{HitRate: strong.HitRate, AvgCitations: strong.AvgCitations, AvgAnswerLen: strong.AvgAnswerLen, AvgLatencyMs: strong.AvgLatencyMs})
	weak.Score = scoreAutoRag(autoRagMetrics{HitRate: weak.HitRate, AvgCitations: weak.AvgCitations, AvgAnswerLen: weak.AvgAnswerLen, AvgLatencyMs: weak.AvgLatencyMs})
	slowNoCite.Score = scoreAutoRag(autoRagMetrics{HitRate: slowNoCite.HitRate, AvgCitations: slowNoCite.AvgCitations, AvgAnswerLen: slowNoCite.AvgAnswerLen, AvgLatencyMs: slowNoCite.AvgLatencyMs})

	if !(strong.Score > slowNoCite.Score && slowNoCite.Score > weak.Score) {
		t.Fatalf("score ordering wrong: strong=%.4f slow=%.4f weak=%.4f", strong.Score, slowNoCite.Score, weak.Score)
	}
	metrics := []AutoRagComboMetrics{weak, strong, slowNoCite}
	if best := pickBestAutoRag(metrics); best != 1 {
		t.Fatalf("pickBest = %d, want 1", best)
	}
	if pickBestAutoRag(nil) != -1 {
		t.Fatalf("pickBest(nil) should be -1")
	}

	// 命中率为主：命中率提升应显著提升得分。
	lowHit := scoreAutoRag(autoRagMetrics{HitRate: 0.2})
	highHit := scoreAutoRag(autoRagMetrics{HitRate: 0.9})
	if highHit <= lowHit {
		t.Fatalf("hit rate should dominate: high=%.4f low=%.4f", highHit, lowHit)
	}
	// 低置信占比只记录、不影响得分。
	a := scoreAutoRag(autoRagMetrics{HitRate: 1, AvgCitations: 2, AvgAnswerLen: 200, AvgLatencyMs: 500, LowConfRate: 0})
	b := scoreAutoRag(autoRagMetrics{HitRate: 1, AvgCitations: 2, AvgAnswerLen: 200, AvgLatencyMs: 500, LowConfRate: 0.8})
	if a != b {
		t.Fatalf("lowConfRate must not affect score: a=%.6f b=%.6f", a, b)
	}
}

// ---- 问题生成：关键词 → 模板 ----

func TestSentenceKeywordsAndTemplate(t *testing.T) {
	sentence := "公司成立于2005年，主要生产汽车零部件。"
	kws := sentenceKeywords(sentence, 4)
	if len(kws) == 0 {
		t.Fatalf("no keywords from %q", sentence)
	}
	for _, k := range kws {
		if !strings.Contains(sentence, k) {
			t.Fatalf("keyword %q is not a substring of the sentence", k)
		}
	}
	if kws[0] != "公司成立于2005年" {
		t.Fatalf("top keyword = %q, want 公司成立于2005年", kws[0])
	}

	if got := questionFromKeyword("汽车零部件"); got != "关于〈汽车零部件〉，文档是怎么说的？" {
		t.Fatalf("questionFromKeyword = %q", got)
	}
	if questionFromKeyword("   ") != "" {
		t.Fatalf("empty keyword should yield empty question")
	}

	// 前导虚词应被裁掉。
	leadKws := sentenceKeywords("我们的产品包括汽车和摩托车。", 2)
	if len(leadKws) == 0 {
		t.Fatalf("no keywords from lead-stopword sentence")
	}
	if strings.HasPrefix(leadKws[0], "我们") || strings.HasPrefix(leadKws[0], "的") {
		t.Fatalf("leading stopwords not trimmed: %q", leadKws[0])
	}
}

func TestBuildQuestionsFromSentences(t *testing.T) {
	sentences := []string{
		"公司成立于2005年，主营汽车零部件。",
		"公司成立于2005年，主营汽车零部件。", // 与上句同关键词，应去重
		"质量控制体系通过了ISO认证。",
	}
	qs := buildQuestionsFromSentences(sentences, 10)
	if len(qs) != 2 {
		t.Fatalf("questions = %d, want 2 (%+v)", len(qs), qs)
	}
	for _, q := range qs {
		if !strings.HasPrefix(q.Question, "关于〈") || !strings.HasSuffix(q.Question, "〉，文档是怎么说的？") {
			t.Fatalf("question not from template: %q", q.Question)
		}
		if q.Keyword == "" || !strings.Contains(q.Sentence, q.Keyword) {
			t.Fatalf("question keyword/sentence mismatch: %+v", q)
		}
	}
	// count 截断。
	if one := buildQuestionsFromSentences(sentences, 1); len(one) != 1 {
		t.Fatalf("count=1 questions = %d, want 1", len(one))
	}
}

// ---- 抽句 ----

func TestExtractTestSentences(t *testing.T) {
	long := strings.Repeat("字", 300) + "。"
	chunks := []string{
		"短。",
		"这是一句足够长的中文测试句子用于抽取。",
		"这是一句足够长的中文测试句子用于抽取。", // 重复
		long,
		"另一句也足够长的中文内容用来测试过滤与去重。",
	}
	got := extractTestSentences(chunks, 20)
	if len(got) != 2 {
		t.Fatalf("sentences = %d, want 2 (%+v)", len(got), got)
	}
	if got[0] != "这是一句足够长的中文测试句子用于抽取。" {
		t.Fatalf("first sentence = %q", got[0])
	}
	if max := extractTestSentences(chunks, 1); len(max) != 1 {
		t.Fatalf("max=1 sentences = %d, want 1", len(max))
	}
	if empty := extractTestSentences(nil, 10); len(empty) != 0 {
		t.Fatalf("nil chunks should yield 0 sentences, got %d", len(empty))
	}
}
