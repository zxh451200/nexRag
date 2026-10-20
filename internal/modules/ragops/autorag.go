package ragops

// AutoRAG：在无外部模型的前提下，自动遍历「topK × similarity × rerank」组合，
// 逐组合对（给定或自动生成的）问题进行 ragpipeline.Ask 评测，输出逐组合指标 + 推荐参数 + 说明报告。
// 同时支持从知识库分块里自动抽取代表性句子、套用问题模板生成候选测试题（可落成评测集，复用已有表）。

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"nextrag--git/internal/modules/ragdoc"
	"nextrag--git/internal/modules/ragkb"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragpipeline"
	"nextrag--git/internal/ragtext"
	"nextrag--git/pkg/idgen"
)

// AutoRAG 默认值与硬上限。
const (
	autoRagDefaultMaxCombos     = 12
	autoRagHardMaxCombos        = 24
	autoRagDefaultQuestionCount = 6
	autoRagMaxQuestions         = 20
	autoRagSentencePool         = 200
	autoRagChunkLimit           = 200
	autoRagMinSentenceRunes     = 8
	autoRagMaxSentenceRunes     = 240
	autoRagMinKeywordRunes      = 2
	autoRagMaxKeywordRunes      = 24
	autoRagMinTopK              = 1
	autoRagMaxTopK              = 50
)

// 打分权重：命中率为主，其余为归一化后的补充项（权重之和为 1）。
const (
	autoRagWeightHit   = 0.60
	autoRagWeightCite  = 0.15
	autoRagWeightLen   = 0.15
	autoRagWeightSpeed = 0.10
)

// 归一化参考尺度：达到该值即记满分（避免跨组合 min-max 归一化导致结果不可复现）。
const (
	autoRagCiteScale    = 5.0
	autoRagLenScale     = 400.0
	autoRagLatencyScale = 3000.0 // 毫秒
)

// ---- 纯函数：组合生成 / 打分 ----

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func sanitizeTopKs(in []int) []int {
	if len(in) == 0 {
		return []int{3, 5, 8}
	}
	out := make([]int, 0, len(in))
	seen := make(map[int]bool, len(in))
	for _, v := range in {
		if v < autoRagMinTopK {
			v = autoRagMinTopK
		}
		if v > autoRagMaxTopK {
			v = autoRagMaxTopK
		}
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	if len(out) == 0 {
		return []int{3, 5, 8}
	}
	return out
}

func sanitizeSimilarities(in []float64) []float64 {
	if len(in) == 0 {
		return []float64{0, 0.2, 0.4}
	}
	out := make([]float64, 0, len(in))
	seen := make(map[float64]bool, len(in))
	for _, v := range in {
		v = clamp01(v)
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	if len(out) == 0 {
		return []float64{0, 0.2, 0.4}
	}
	return out
}

func sanitizeBools(in []bool) []bool {
	if len(in) == 0 {
		return []bool{false, true}
	}
	out := make([]bool, 0, 2)
	seen := map[bool]bool{}
	for _, v := range in {
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// buildAutoRagCombos 生成组合空间（topK × similarity × rerank），去重并截断到 maxCombos。
// maxCombos<=0 用默认值，超过硬上限则被钳制到硬上限。顺序稳定：topK 外层、similarity 中层、rerank 内层。
func buildAutoRagCombos(topKs []int, sims []float64, reranks []bool, maxCombos int) []AutoRagCombo {
	if maxCombos <= 0 {
		maxCombos = autoRagDefaultMaxCombos
	}
	if maxCombos > autoRagHardMaxCombos {
		maxCombos = autoRagHardMaxCombos
	}
	ks := sanitizeTopKs(topKs)
	ss := sanitizeSimilarities(sims)
	rr := sanitizeBools(reranks)
	out := make([]AutoRagCombo, 0, len(ks)*len(ss)*len(rr))
	seen := map[string]bool{}
	for _, k := range ks {
		for _, s := range ss {
			for _, r := range rr {
				key := fmt.Sprintf("%d|%.4f|%t", k, s, r)
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, AutoRagCombo{TopK: k, Similarity: s, Rerank: r})
				if len(out) >= maxCombos {
					return out
				}
			}
		}
	}
	return out
}

// autoRagMetrics 是打分的输入指标（与 AutoRagComboMetrics 解耦，便于单测）。
type autoRagMetrics struct {
	HitRate      float64
	AvgCitations float64
	AvgAnswerLen float64
	AvgLatencyMs float64
	LowConfRate  float64
}

// scoreAutoRag 计算组合得分：命中率(主) + 归一化平均引用数 / 平均答案长度 / 平均耗时 的加权。
// 低置信/拒答占比只作为记录指标，不参与打分（命中率已隐含拒答惩罚）。
func scoreAutoRag(m autoRagMetrics) float64 {
	normCite := clamp01(m.AvgCitations / autoRagCiteScale)
	normLen := clamp01(m.AvgAnswerLen / autoRagLenScale)
	normSpeed := clamp01(1 - m.AvgLatencyMs/autoRagLatencyScale)
	return autoRagWeightHit*clamp01(m.HitRate) +
		autoRagWeightCite*normCite +
		autoRagWeightLen*normLen +
		autoRagWeightSpeed*normSpeed
}

// pickBestAutoRag 返回得分最高的组合下标；空切片返回 -1。
func pickBestAutoRag(metrics []AutoRagComboMetrics) int {
	best := -1
	for i := range metrics {
		if best == -1 || metrics[i].Score > metrics[best].Score {
			best = i
		}
	}
	return best
}

// ---- 纯函数：问题生成（抽句 → 关键词 → 模板） ----

// extractTestSentences 把分块内容切成句子，过滤过短/过长、按归一化去重，按出现顺序取前 max 句。
func extractTestSentences(chunks []string, max int) []string {
	if max <= 0 {
		max = autoRagSentencePool
	}
	out := make([]string, 0, max)
	seen := map[string]bool{}
	for _, c := range chunks {
		for _, s := range ragtext.Sentences(c) {
			s = strings.TrimSpace(s)
			n := len([]rune(s))
			if n < autoRagMinSentenceRunes || n > autoRagMaxSentenceRunes {
				continue
			}
			key := ragtext.Norm(s)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, s)
			if len(out) >= max {
				return out
			}
		}
	}
	return out
}

// autoRagSegSep 报告该字符是否作为短语分隔（标点 / 空白）。
func autoRagSegSep(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', ',', '.', ';', ':', '!', '?', '/', '\\', '|', '-', '_',
		'(', ')', '[', ']', '{', '}', '"', '\'',
		'，', '。', '、', '；', '：', '！', '？', '…', '—', '～',
		'（', '）', '【', '】', '《', '》', '“', '”', '‘', '’':
		return true
	}
	return false
}

// autoRagStopLead 是常见的前导虚词，用于裁掉短语开头无实义的字。
var autoRagStopLead = []string{
	"的", "了", "是", "在", "和", "与", "及", "或", "而", "也", "则", "其", "之", "并", "且",
	"为", "对", "于", "以", "把", "被", "等", "就", "还", "都", "又", "很", "更", "最",
	"我们", "你们", "他们", "本文", "本司", "该", "此", "它", "这", "那",
}

func trimAutoRagLead(s string) string {
	for {
		trimmed := false
		for _, w := range autoRagStopLead {
			if strings.HasPrefix(s, w) && len([]rune(s)) > len([]rune(w)) {
				s = strings.TrimPrefix(s, w)
				trimmed = true
			}
		}
		if !trimmed {
			return s
		}
	}
}

// sentenceKeywords 从一句话里抽取关键词（短语级）：按标点切成短语、裁前导虚词、按长度与位置排序去重。
// 返回结果都是原句的子串，按推荐度降序。
func sentenceKeywords(sentence string, topN int) []string {
	if topN <= 0 {
		topN = 1
	}
	segs := strings.FieldsFunc(sentence, autoRagSegSep)
	type cand struct {
		kw    string
		score float64
	}
	cands := make([]cand, 0, len(segs))
	seen := map[string]bool{}
	for i, raw := range segs {
		seg := trimAutoRagLead(strings.TrimSpace(raw))
		if seg == "" {
			continue
		}
		r := []rune(seg)
		if len(r) < autoRagMinKeywordRunes {
			continue
		}
		if len(r) > autoRagMaxKeywordRunes {
			seg = string(r[:autoRagMaxKeywordRunes])
		}
		key := ragtext.Norm(seg)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		// 越靠前、越长的短语越像主题词。
		score := float64(len([]rune(seg))) - float64(i)*0.01
		cands = append(cands, cand{kw: seg, score: score})
	}
	sort.SliceStable(cands, func(a, b int) bool { return cands[a].score > cands[b].score })
	out := make([]string, 0, topN)
	for _, c := range cands {
		out = append(out, c.kw)
		if len(out) >= topN {
			break
		}
	}
	return out
}

// questionFromKeyword 把关键词套进问题模板。
func questionFromKeyword(keyword string) string {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return ""
	}
	return "关于〈" + keyword + "〉，文档是怎么说的？"
}

// buildQuestionsFromSentences 把代表性句子转成候选测试题：抽关键词 → 套模板 → 按问题去重 → 取前 count 条。
func buildQuestionsFromSentences(sentences []string, count int) []AutoRagQuestion {
	if count <= 0 {
		count = autoRagDefaultQuestionCount
	}
	out := make([]AutoRagQuestion, 0, count)
	seen := map[string]bool{}
	for _, s := range sentences {
		kws := sentenceKeywords(s, 1)
		if len(kws) == 0 {
			continue
		}
		q := questionFromKeyword(kws[0])
		key := ragtext.Norm(q)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, AutoRagQuestion{Question: q, Keyword: kws[0], Sentence: s})
		if len(out) >= count {
			break
		}
	}
	return out
}

// ---- 服务层 ----

// collectKBChunks 读取一批知识库的分块内容（走引擎 ListChunks，默认 native 引擎无需外部依赖）。
// 第二个返回值是给用户的说明（出错或为空时非空）。
func (s *Service) collectKBChunks(ctx context.Context, kbIDs []idgen.ID) ([]string, string) {
	if len(kbIDs) == 0 {
		return nil, "未提供知识库"
	}
	eng, eerr := ragmodel.NewService(s.db).Engine(ctx)
	if eerr != nil {
		return nil, "引擎不可用，无法读取分块：" + eerr.Error()
	}
	if eng == nil {
		return nil, "引擎未配置，无法读取分块"
	}
	kbSvc := ragkb.NewService(s.db)
	docSvc := ragdoc.NewService(s.db)
	out := make([]string, 0, 64)
	for _, kb := range kbIDs {
		dsID, derr := kbSvc.EngineDatasetID(ctx, kb)
		if derr != nil || dsID == "" {
			continue
		}
		docs, _, lerr := docSvc.List(ctx, ragdoc.ListQuery{KBID: kb, Page: 1, PageSize: 200})
		if lerr != nil {
			continue
		}
		for _, d := range docs {
			if strings.TrimSpace(d.EngineDocID) == "" {
				continue
			}
			chunks, cerr := eng.ListChunks(ctx, dsID, d.EngineDocID)
			if cerr != nil {
				continue
			}
			for _, c := range chunks {
				if !c.Enabled {
					continue
				}
				if content := strings.TrimSpace(c.Content); content != "" {
					out = append(out, content)
					if len(out) >= autoRagChunkLimit {
						return out, ""
					}
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, "未从知识库读取到分块（文档可能尚未解析完成）"
	}
	return out, ""
}

// RunAutoRag 遍历组合空间逐条 Ask，返回逐组合明细 + 推荐参数 + 说明报告。不落库。
func (s *Service) RunAutoRag(ctx context.Context, f AutoRagRunForm) (*AutoRagReport, error) {
	kbIDs := parseIDs(f.KBIDs)
	if len(kbIDs) == 0 {
		return nil, badReq("kbIds 不能为空")
	}
	combos := buildAutoRagCombos(f.TopKs, f.Similarities, f.RerankOptions, f.MaxCombos)
	if len(combos) == 0 {
		return nil, badReq("组合空间为空")
	}

	questions := trimAll(f.Questions)
	autoGen := false
	note := ""
	if len(questions) == 0 {
		chunks, cnote := s.collectKBChunks(ctx, kbIDs)
		note = cnote
		if len(chunks) == 0 {
			return nil, badReq("没有可用问题，且无法从知识库自动生成问题：" + fallbackNote(note))
		}
		gens := buildQuestionsFromSentences(extractTestSentences(chunks, autoRagSentencePool), autoRagDefaultQuestionCount)
		for _, g := range gens {
			questions = append(questions, g.Question)
		}
		if len(questions) == 0 {
			return nil, badReq("无法从知识库自动生成问题")
		}
		autoGen = true
	}

	dep := ragpipeline.Deps{DB: s.db}
	metrics := make([]AutoRagComboMetrics, 0, len(combos))
	for _, cb := range combos {
		metrics = append(metrics, s.runAutoRagCombo(ctx, dep, cb, kbIDs, questions))
	}
	best := pickBestAutoRag(metrics)
	report := &AutoRagReport{
		KBIDs:         trimAll(f.KBIDs),
		Questions:     len(questions),
		AutoQuestions: autoGen,
		Combos:        len(combos),
		Metrics:       metrics,
	}
	if best >= 0 {
		m := metrics[best]
		report.Recommend = AutoRagRecommendation{TopK: m.TopK, Similarity: m.Similarity, Rerank: m.Rerank, Score: m.Score}
	}
	report.Summary = autoRagSummary(report, note)
	return report, nil
}

// runAutoRagCombo 对单个参数组合逐条 Ask 并汇总指标。
func (s *Service) runAutoRagCombo(ctx context.Context, dep ragpipeline.Deps, cb AutoRagCombo, kbIDs []idgen.ID, questions []string) AutoRagComboMetrics {
	total := len(questions)
	hits, citeSum, lenSum, lowConf := 0, 0, 0, 0
	var latSum time.Duration
	for _, q := range questions {
		start := time.Now()
		ans, err := ragpipeline.Ask(ctx, dep, ragpipeline.Request{
			KBIDs: kbIDs, Question: q, TopK: cb.TopK, Similarity: cb.Similarity, Rerank: cb.Rerank,
		})
		latSum += time.Since(start)
		if err != nil || ans == nil {
			lowConf++
			continue
		}
		if len(ans.Citations) > 0 {
			hits++
		}
		citeSum += len(ans.Citations)
		lenSum += len([]rune(ans.Content))
		if ans.Mode == ragpipeline.ModeNoEvidence || strings.TrimSpace(ans.Content) == "" {
			lowConf++
		}
	}
	m := AutoRagComboMetrics{TopK: cb.TopK, Similarity: cb.Similarity, Rerank: cb.Rerank, Questions: total}
	if total > 0 {
		m.HitRate = float64(hits) / float64(total)
		m.AvgCitations = float64(citeSum) / float64(total)
		m.AvgAnswerLen = float64(lenSum) / float64(total)
		m.AvgLatencyMs = float64(latSum.Microseconds()) / 1000.0 / float64(total)
		m.LowConfRate = float64(lowConf) / float64(total)
	}
	m.Score = scoreAutoRag(autoRagMetrics{
		HitRate: m.HitRate, AvgCitations: m.AvgCitations, AvgAnswerLen: m.AvgAnswerLen,
		AvgLatencyMs: m.AvgLatencyMs, LowConfRate: m.LowConfRate,
	})
	return m
}

// GenerateAutoRagQuestions 从知识库分块抽取句子 → 生成候选测试题；persistAsSet=true 时落成评测集（复用已有表）。
func (s *Service) GenerateAutoRagQuestions(ctx context.Context, f AutoRagQuestionsForm) (*AutoRagQuestionsResult, error) {
	kbIDs := parseIDs(f.KBIDs)
	if len(kbIDs) == 0 {
		return nil, badReq("kbIds 不能为空")
	}
	count := f.Count
	if count <= 0 {
		count = autoRagDefaultQuestionCount
	}
	if count > autoRagMaxQuestions {
		count = autoRagMaxQuestions
	}

	chunks, note := s.collectKBChunks(ctx, kbIDs)
	sentences := extractTestSentences(chunks, autoRagSentencePool)
	questions := buildQuestionsFromSentences(sentences, count)
	res := &AutoRagQuestionsResult{Questions: questions, Total: len(questions), Note: note}
	if len(questions) == 0 {
		res.Note = fallbackNote(note)
		return res, nil
	}

	if f.PersistAsSet {
		name := strings.TrimSpace(f.SetName)
		if name == "" {
			name = "AutoRAG 自动测试题 " + time.Now().Format("2006-01-02 15:04")
		}
		set, err := s.SaveEvalSet(ctx, 0, EvalSetForm{Name: name, Description: "由 AutoRAG 从知识库分块自动生成"})
		if err != nil {
			return nil, err
		}
		caseKBIDs := trimAll(f.KBIDs)
		for _, q := range questions {
			if _, err := s.SaveCase(ctx, set.ID, 0, EvalCaseForm{Question: q.Question, KBIDs: caseKBIDs}); err != nil {
				return nil, err
			}
		}
		res.SetID = set.ID
		res.SetName = set.Name
	}
	return res, nil
}

func fallbackNote(note string) string {
	if strings.TrimSpace(note) == "" {
		return "未从知识库读取到可用分块（文档可能尚未解析完成）"
	}
	return note
}

// autoRagSummary 生成人类可读的说明报告。
func autoRagSummary(rep *AutoRagReport, note string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "共评测 %d 个参数组合、%d 条问题。打分口径：命中率(权重%.2f) + 归一化平均引用数(%.2f) + 归一化平均答案长度(%.2f) + 归一化平均耗时(%.2f)。",
		rep.Combos, rep.Questions, autoRagWeightHit, autoRagWeightCite, autoRagWeightLen, autoRagWeightSpeed)
	rec := rep.Recommend
	fmt.Fprintf(&b, "推荐参数：topK=%d，similarity=%.2f，rerank=%t，综合得分 %.3f。", rec.TopK, rec.Similarity, rec.Rerank, rec.Score)
	if rep.AutoQuestions {
		b.WriteString("问题为自动生成。")
	}
	if strings.TrimSpace(note) != "" {
		b.WriteString("说明：" + note + "。")
	}
	return b.String()
}
