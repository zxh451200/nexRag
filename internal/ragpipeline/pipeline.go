// Package ragpipeline 是"检索增强问答"流水线：按知识库检索 -> 拼上下文 -> 流式生成，返回引用。
// ragchat（站内问答）、ragapi（OpenAI 兼容对外接口）、ragchannel（IM）、ragapp（嵌入）与
// ragops（评测 / 批量）共用本包，保证各条链路行为一致。
//
// 未接入大模型（或大模型调用失败）时自动降级为「依据知识库直接摘录」的抽取式回答，
// 因此没有外部模型也能开箱作答；完全没有检索到依据时明确拒答，不编造。
// 本包在检索前后加入不依赖大模型的「查询理解」与「答案质量」两道门：
// 查询理解（understand.go）做多轮改写、意图路由、子问题分解、HyDE 与关键词，据此发起多查询混合检索；
// 答案质量以「问题在 Top 分块的覆盖率」为置信度、以「答案句子被引用内容覆盖的比例」为忠实度，
// 置信度不足直接拒答（no_evidence）；忠实度不足则保留回答并在结尾追加可溯源警示（不撤回已输出内容）。
package ragpipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"nextrag--git/internal/modules/ragkb"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragdoclive"
	"nextrag--git/internal/ragengine"
	"nextrag--git/internal/raggraph"
	"nextrag--git/internal/ragllm"
	"nextrag--git/internal/ragmetrics"
	"nextrag--git/internal/ragtext"
	"nextrag--git/pkg/idgen"
)

// Deps 是问答流水线依赖。
type Deps struct {
	DB *gorm.DB
}

// Request 是一次问答请求。
type Request struct {
	KBIDs        []idgen.ID
	Question     string
	History      []ragllm.Message
	SystemPrompt string
	TopK         int
	Similarity   float64
	Rerank       bool
	// GraphRAG 透传到引擎的图谱增强检索（仅引擎支持且图可用时生效）。默认 false，行为与原先一致。
	GraphRAG bool
	// 以下为本轮新增的可选质量门阈值，<=0 时用默认值（见 defaultConfidenceFloor / defaultFaithfulnessFloor）。
	ConfidenceThreshold   float64
	FaithfulnessThreshold float64
	// Agentic 开启「迭代检索」：首轮置信度不足时，用 LLM 改写问句再检索一轮并融合（默认由 NEXRAG_AGENTIC_RETRIEVAL 决定）。
	Agentic bool
	// Memory 是调用方（如 ragchat 长期记忆）传入的用户背景，会拼进 system 提示；为空则行为与原先完全一致。
	Memory []string
}

// 回答模式：llm=大模型生成；extractive=未接模型 / 忠实度不足时依据库内容直接摘录；
// no_evidence=无依据或依据不足时拒答；smalltalk=闲聊问候（不检索，直接回应）。
const (
	ModeLLM        = "llm"
	ModeExtractive = "extractive"
	ModeNoEvidence = "no_evidence"
	ModeSmalltalk  = "smalltalk"
)

// 质量门默认阈值：置信度（问题在 Top 分块上的覆盖率）低于 threshold 判为「依据不足」拒答；
// 忠实度（答案句子被引用内容覆盖的比例）低于阈值时放弃 LLM 生成、降级为抽取式回答。
// 调用方可用 Request.ConfidenceThreshold / Request.FaithfulnessThreshold 覆盖（<=0 用默认值）。
const (
	defaultConfidenceFloor   = 0.15
	defaultFaithfulnessFloor = 0.2
)

// confidenceChunks 是计算置信度时纳入的 Top 分块数；defaultTopK 与引擎默认 TopK 保持一致。
const (
	confidenceChunks = 3
	defaultTopK      = 6
)

// Agentic 迭代检索参数（默认关：NEXRAG_AGENTIC_RETRIEVAL=1 或 Request.Agentic 开启）。
const (
	agenticMaxRounds      = 2   // 首轮之外最多再检索 2 轮
	agenticSatisfiedFloor = 0.5 // 首轮置信度 ≥ 该值即认为足够，不再迭代
	agenticMaxQueries     = 2   // 每轮最多改写出的查询条数
	agenticSnippetRunes   = 400 // 反馈给 LLM 的每个片段最长字符数
)

// graphMaxQueries 是 GraphRAG 1-hop 邻居扩展最多追加的检索查询数。
const graphMaxQueries = 3

// envDefaults 读取全局检索开关（只读一次）：NEXRAG_GRAPHRAG / NEXRAG_AGENTIC_RETRIEVAL。
var (
	envDefaultsOnce sync.Once
	envGraphRAGOn   bool
	envAgenticOn    bool
)

func envDefaults() (bool, bool) {
	envDefaultsOnce.Do(func() {
		envGraphRAGOn = envTrue(os.Getenv("NEXRAG_GRAPHRAG"))
		envAgenticOn = envTrue(os.Getenv("NEXRAG_AGENTIC_RETRIEVAL"))
	})
	return envGraphRAGOn, envAgenticOn
}

func envTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// applyEnvDefaults 把全局开关应用到未显式指定的请求（显式传入的 true 保持不变）。
func applyEnvDefaults(graphRAG, agentic bool) (bool, bool) {
	g, a := envDefaults()
	if !graphRAG {
		graphRAG = g
	}
	if !agentic {
		agentic = a
	}
	return graphRAG, agentic
}

// smalltalkText 是闲聊（问候 / 感谢 / 告别）的一律回应：不做检索。
const smalltalkText = "你好！我是企业知识库助手，请直接把要查询的业务问题告诉我，我会基于知识库内容作答。"

// lowFaithfulnessNote 是 LLM 回答忠实度不足（疑似编造）时追加的可溯源警示。
const lowFaithfulnessNote = "⚠ 提示：以上回答与知识库依据的吻合度较低，可能包含未经资料证实的内容，请以原文为准。"

// unsupportedText 是明显非知识类请求（写代码 / 翻译 / 创作等）的拒答文案。
const unsupportedText = "这个问题不属于知识库问答范围（例如写代码、翻译、创作等），我无法基于知识库作答。请提出与已上传文档相关的业务问题。"

// Citation 是一条引用。
type Citation struct {
	DocumentID string  `json:"documentId"`
	ChunkID    string  `json:"chunkId"`
	Content    string  `json:"content"`
	Score      float64 `json:"score"`
}

// Answer 是一次问答结果。
type Answer struct {
	Content   string     `json:"content"`
	Citations []Citation `json:"citations"`
	Mode      string     `json:"mode"` // llm | extractive | no_evidence | smalltalk

	// 以下为查询理解 / 答案质量的附加信息（本轮新增，均为可选）。
	Confidence   float64 `json:"confidence,omitempty"`   // 问题关键词在 Top 分块上的覆盖率 0-1
	Faithfulness float64 `json:"faithfulness,omitempty"` // 答案句子被引用内容覆盖的比例 0-1（仅 LLM 生成时非零）
	Intent       string  `json:"intent,omitempty"`       // knowledge | smalltalk | unsupported
	Rewritten    string  `json:"rewritten,omitempty"`    // 多轮改写后的检索问句

	// Trace 是回答级链路（查询理解 / 检索命中 / 生成阶段 / 耗时），用于排障与可观测。
	Trace *AnswerTrace `json:"trace,omitempty"`
}

// TraceStage 是链路中的一个阶段耗时。
type TraceStage struct {
	Name      string `json:"name"`
	ElapsedMs int64  `json:"elapsedMs"`
	Detail    string `json:"detail,omitempty"`
}

// RetrievalTrace 是一次检索命中的可观测信息（内容只保留预览，避免泄漏全文）。
type RetrievalTrace struct {
	DocumentID string  `json:"documentId"`
	ChunkID    string  `json:"chunkId"`
	Score      float64 `json:"score"`
	Preview    string  `json:"preview"`
}

// AnswerTrace 是一次回答的完整链路。
type AnswerTrace struct {
	Question     string           `json:"question"`
	Intent       string           `json:"intent,omitempty"`
	Rewritten    string           `json:"rewritten,omitempty"`
	Queries      []string         `json:"queries,omitempty"`
	GraphQueries []string         `json:"graphQueries,omitempty"`
	Agentic      bool             `json:"agentic,omitempty"`
	Model        string           `json:"model,omitempty"`
	Mode         string           `json:"mode,omitempty"`
	Confidence   float64          `json:"confidence,omitempty"`
	Faithfulness float64          `json:"faithfulness,omitempty"`
	TotalMs      int64            `json:"totalMs"`
	Stages       []TraceStage     `json:"stages"`
	Retrieval    []RetrievalTrace `json:"retrieval,omitempty"`
}

func tracePreview(s string, limit int) string {
	s = strings.TrimSpace(s)
	if limit <= 0 || len([]rune(s)) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}

// DefaultSystem 是默认系统提示：强制基于资料、无依据不编造、引用用 [n] 标注。
const DefaultSystem = "你是企业知识库助手。严格依据提供的资料回答问题；资料中没有的内容不要编造，说明未找到相关依据。引用资料时用 [序号] 标注。"

// Stream 执行检索增强问答：逐段回调 onDelta（增量文本），返回完整回答与引用。
//
// 流程：查询理解（Understand）-> 意图路由（smalltalk 直接回应、unsupported 拒答、knowledge 继续）
// -> 多查询混合检索（SearchQueries 逐条 Retrieve，按分块去重、按最高分融合）->
// 置信度门槛（覆盖率过低判为「依据不足」拒答）-> LLM 生成 -> 忠实度门槛
// （答案被引用覆盖不足则降级为抽取式回答）。
func Stream(ctx context.Context, d Deps, req Request, onDelta func(string) error) (ans *Answer, err error) {
	question := strings.TrimSpace(req.Question)
	if question == "" {
		return nil, ragllm.ErrBadInput
	}
	traceStart := time.Now()
	tr := &AnswerTrace{Question: question}
	defer func() {
		if ans == nil {
			return
		}
		tr.Mode, tr.Intent, tr.Rewritten = ans.Mode, ans.Intent, ans.Rewritten
		tr.Confidence, tr.Faithfulness = ans.Confidence, ans.Faithfulness
		tr.TotalMs = time.Since(traceStart).Milliseconds()
		tr.Retrieval = make([]RetrievalTrace, 0, len(ans.Citations))
		for _, c := range ans.Citations {
			tr.Retrieval = append(tr.Retrieval, RetrievalTrace{
				DocumentID: c.DocumentID, ChunkID: c.ChunkID, Score: c.Score, Preview: tracePreview(c.Content, 200),
			})
		}
		ans.Trace = tr
	}()

	req.GraphRAG, req.Agentic = applyEnvDefaults(req.GraphRAG, req.Agentic)
	if len(req.Memory) > 0 {
		req.SystemPrompt = withMemory(req.SystemPrompt, req.Memory)
	}
	u := Understand(question, req.History)
	tr.Intent, tr.Rewritten, tr.Queries = u.Intent, u.Rewritten, u.SearchQueries()
	tr.Stages = append(tr.Stages, TraceStage{Name: "understand", ElapsedMs: time.Since(traceStart).Milliseconds(), Detail: "intent=" + u.Intent})
	switch u.Intent {
	case IntentSmalltalk:
		// 闲聊（问候 / 感谢 / 告别）不检索，直接给一句友好提示。
		a, err := emit(smalltalkText, ModeSmalltalk, []Citation{}, onDelta)
		return finalize(a, u, 0), err
	case IntentUnsupported:
		// 明显非知识类（写代码 / 翻译等）：既不是知识问答也不当闲聊，按拒答处理。
		a, err := emit(unsupportedText, ModeNoEvidence, []Citation{}, onDelta)
		return finalize(a, u, 0), err
	}

	models := ragmodel.NewService(d.DB)
	datasets, err := ragkb.NewService(d.DB).EngineDatasetIDs(ctx, req.KBIDs)
	if err != nil {
		return nil, err
	}

	// GraphRAG（native）：用问题命中的实体做 1-hop 邻居扩展，把邻居实体名追加为额外检索查询。
	// 图未建 / 未命中实体时返回空，不影响原有检索；外部引擎的图谱在引擎内部生效（见 Request.GraphRAG 透传）。
	var graphQueries []string
	if req.GraphRAG {
		graphStart := time.Now()
		graphQueries = raggraph.ExpandQueries(ctx, d.DB, req.KBIDs, u.Rewritten, graphMaxQueries)
		graphQueries = dedupeQueries(graphQueries, append(u.SearchQueries(), u.Rewritten))
		tr.GraphQueries = graphQueries
		tr.Stages = append(tr.Stages, TraceStage{
			Name: "graph", ElapsedMs: time.Since(graphStart).Milliseconds(),
			Detail: fmt.Sprintf("neighbors=%d", len(graphQueries)),
		})
	}

	citations := make([]Citation, 0, 8)
	if len(datasets) > 0 {
		eng, eerr := models.Engine(ctx)
		if eerr != nil && !errors.Is(eerr, ragengine.ErrDisabled) {
			return nil, eerr
		}
		if eng != nil {
			retrieveStart := time.Now()
			citations, err = retrieveFused(ctx, d.DB, eng, datasets, u, req, graphQueries)
			if err != nil {
				return nil, err
			}
			tr.Stages = append(tr.Stages, TraceStage{
				Name: "retrieve", ElapsedMs: time.Since(retrieveStart).Milliseconds(),
				Detail: fmt.Sprintf("datasets=%d chunks=%d", len(datasets), len(citations)),
			})
			// Agentic 迭代检索：首轮置信度不足时用 LLM 改写问句再检索、融合（无 LLM 时自动跳过）。
			if req.Agentic {
				if cfg, cerr := models.LLMConfig(ctx); cerr == nil && cfg.Enabled() {
					agenticStart := time.Now()
					citations = agenticAugment(ctx, d.DB, eng, datasets, u.Rewritten, citations, req, ragllm.New(cfg))
					tr.Agentic = true
					tr.Stages = append(tr.Stages, TraceStage{
						Name: "agentic", ElapsedMs: time.Since(agenticStart).Milliseconds(),
						Detail: fmt.Sprintf("chunks=%d", len(citations)),
					})
				}
			}
		}
	}

	// 置信度 = 问题在 Top 分块上的覆盖率；无任何依据或覆盖率过低都按「依据不足」拒答（不编造）。
	confidence := Confidence(u.Rewritten, citations)
	if len(citations) == 0 || confidence < threshold(req.ConfidenceThreshold, defaultConfidenceFloor) {
		tr.Stages = append(tr.Stages, TraceStage{
			Name: "no_evidence", Detail: fmt.Sprintf("chunks=%d confidence=%.3f", len(citations), confidence),
		})
		a, err := emit(noEvidenceText, ModeNoEvidence, citations, onDelta)
		return finalize(a, u, confidence), err
	}

	if cfg, cerr := models.LLMConfig(ctx); cerr == nil {
		tr.Model = cfg.Model
		genStart := time.Now()
		// 实时流式生成（保留首字延迟优势），生成后再做忠实度校验：
		// 忠实度不足时不撤回已输出内容，改为在结尾追加可溯源警示（仍标注为 LLM 回答）。
		var draft strings.Builder
		text, lerr := ragllm.New(cfg).ChatStream(ctx,
			buildMessages(req.SystemPrompt, req.History, u.Rewritten, citations), ragllm.ChatOptions{},
			func(delta string) error {
				draft.WriteString(delta)
				if onDelta != nil {
					return onDelta(delta)
				}
				return nil
			})
		if lerr == nil {
			if text == "" {
				text = draft.String()
			}
			faith := Faithfulness(text, citations)
			a := &Answer{Content: text, Citations: citations, Mode: ModeLLM, Faithfulness: faith}
			if faith < threshold(req.FaithfulnessThreshold, defaultFaithfulnessFloor) {
				a.Content = text + "\n\n" + lowFaithfulnessNote
				if onDelta != nil {
					_ = onDelta("\n\n" + lowFaithfulnessNote)
				}
			}
			tr.Stages = append(tr.Stages, TraceStage{
				Name: "generate", ElapsedMs: time.Since(genStart).Milliseconds(),
				Detail: fmt.Sprintf("model=%s mode=llm chars=%d", cfg.Model, len([]rune(a.Content))),
			})
			return finalize(a, u, confidence), nil
		}
		// 已经实时输出了一部分：不再兜底（避免重复输出），如实返回已产出内容与错误。
		if draft.Len() > 0 {
			tr.Stages = append(tr.Stages, TraceStage{
				Name: "generate_partial", ElapsedMs: time.Since(genStart).Milliseconds(), Detail: lerr.Error(),
			})
			return finalize(&Answer{Content: draft.String(), Citations: citations, Mode: ModeLLM}, u, confidence), lerr
		}
		// 客户端取消 / 超时：如实返回错误，不做兜底。
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, lerr
		}
		// 其它失败（上游不可用 / 未配置，且尚未输出）：降级为抽取式回答，不把错误抛给调用方。
		tr.Stages = append(tr.Stages, TraceStage{
			Name: "generate_failed", ElapsedMs: time.Since(genStart).Milliseconds(), Detail: lerr.Error(),
		})
	}
	tr.Stages = append(tr.Stages, TraceStage{Name: "extractive", Detail: fmt.Sprintf("citations=%d", len(citations))})
	a, err := emit(extractiveText(u.Rewritten, citations), ModeExtractive, citations, onDelta)
	return finalize(a, u, confidence), err
}

// Ask 是非流式版本。
func Ask(ctx context.Context, d Deps, req Request) (*Answer, error) {
	return Stream(ctx, d, req, nil)
}

// withMemory 把长期记忆追加到 system 提示末尾（独立小节，明确「仅供参考、不要复述无关内容」，
// 避免把记忆误当资料引用）。不改变 system 为空时的行为：为空则直接返回记忆小节。
func withMemory(system string, memory []string) string {
	lines := make([]string, 0, len(memory))
	for _, m := range memory {
		if m = strings.TrimSpace(m); m != "" {
			lines = append(lines, "- "+m)
		}
	}
	if len(lines) == 0 {
		return system
	}
	block := "已知用户背景（长期记忆，仅供理解问题、不要直接复述或当作资料引用）：" + "\n" + strings.Join(lines, "\n")
	if s := strings.TrimSpace(system); s != "" {
		return s + "\n\n" + block
	}
	return block
}

// buildMessages 拼装 OpenAI 兼容消息：system + 历史 + 「资料 + 问题」。
func buildMessages(systemPrompt string, history []ragllm.Message, question string, citations []Citation) []ragllm.Message {
	system := strings.TrimSpace(systemPrompt)
	if system == "" {
		system = DefaultSystem
	}
	var ctxBuilder strings.Builder
	for i, c := range citations {
		fmt.Fprintf(&ctxBuilder, "[%d] %s\n", i+1, c.Content)
	}
	msgs := make([]ragllm.Message, 0, len(history)+2)
	msgs = append(msgs, ragllm.Message{Role: "system", Content: system})
	msgs = append(msgs, history...)
	user := question
	if ctxBuilder.Len() > 0 {
		user = "资料:\n" + ctxBuilder.String() + "\n\n问题: " + question
	}
	msgs = append(msgs, ragllm.Message{Role: "user", Content: user})
	return msgs
}

// emit 用 text / mode / citations 组装回答后回调 onDelta（emitAnswer 的便捷形式）。
func emit(text, mode string, citations []Citation, onDelta func(string) error) (*Answer, error) {
	return emitAnswer(&Answer{Content: text, Citations: citations, Mode: mode}, onDelta)
}

// emitAnswer 把已构造回答的文本分段回调 onDelta，模拟流式输出；onDelta 报错时如实返回，
// 并带上已生成的完整内容。它用于「抽取式 / 拒答 / 闲聊」等非 LLM 生成结果的流式回放。
func emitAnswer(a *Answer, onDelta func(string) error) (*Answer, error) {
	if a == nil {
		return nil, nil
	}
	if onDelta != nil && a.Content != "" {
		for _, piece := range splitForStream(a.Content) {
			if err := onDelta(piece); err != nil {
				return a, err
			}
		}
	}
	return a, nil
}

// retrieveFused 对 SearchQueries() 逐条检索，按分块 id 去重、保留最高分，再按分数降序融合。
// 这是「关键词 + 向量混合检索」在控制面侧的多查询融合（引擎内部融合见 ragengine）；
// extra 是 GraphRAG 邻居查询等附加查询，与基础查询一起参与融合；
// 单查询时行为与原先的单次检索一致，结果数量上限仍为 TopK。
func retrieveFused(ctx context.Context, db *gorm.DB, eng ragengine.Engine, datasets []string, u Understanding, req Request, extra []string) ([]Citation, error) {
	queries := u.SearchQueries()
	if len(queries) == 0 {
		queries = []string{u.Rewritten}
	}
	if len(extra) > 0 {
		queries = append(append([]string{}, queries...), extra...)
	}
	return retrieveQueries(ctx, db, eng, datasets, queries, req)
}

// dedupeQueries 去掉与已有关键词重复的附加查询（按归一化文本比较），保持原顺序。
func dedupeQueries(extra, existing []string) []string {
	if len(extra) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(existing))
	for _, q := range existing {
		if k := strings.ToLower(strings.TrimSpace(q)); k != "" {
			seen[k] = true
		}
	}
	out := make([]string, 0, len(extra))
	for _, q := range extra {
		k := strings.ToLower(strings.TrimSpace(q))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, q)
	}
	return out
}

// retrieveQueries 对 queries 逐条检索，按分块 id 去重、保留最高分，按分数降序融合，
// 再剔除过期文档、截断到 TopK。供首轮融合检索与 Agentic 迭代检索复用。
func retrieveQueries(ctx context.Context, db *gorm.DB, eng ragengine.Engine, datasets, queries []string, req Request) ([]Citation, error) {
	ragmetrics.Retrieve()
	topK := req.TopK
	if topK <= 0 {
		topK = defaultTopK
	}
	merged := make(map[string]Citation, topK*len(queries))
	order := make([]string, 0, topK*len(queries))
	for _, q := range queries {
		if strings.TrimSpace(q) == "" {
			continue
		}
		res, err := eng.Retrieve(ctx, ragengine.RetrieveQuery{
			DatasetIDs: datasets, Question: q, TopK: req.TopK, Similarity: req.Similarity, Rerank: req.Rerank, GraphRAG: req.GraphRAG,
		})
		if err != nil {
			return nil, err
		}
		for _, c := range res.Chunks {
			if c.ID == "" {
				continue
			}
			if cur, ok := merged[c.ID]; ok {
				if c.Score > cur.Score {
					cur.Score = c.Score
					merged[c.ID] = cur
				}
				continue
			}
			merged[c.ID] = Citation{DocumentID: c.DocumentID, ChunkID: c.ID, Content: c.Content, Score: c.Score}
			order = append(order, c.ID)
		}
	}
	out := make([]Citation, 0, len(order))
	for _, id := range order {
		out = append(out, merged[id])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].ChunkID < out[j].ChunkID
	})
	// 过期文档不再参与问答（文档有效期 / 过期下架闭环）。
	if len(out) > 0 {
		ids := make([]string, 0, len(out))
		for _, c := range out {
			ids = append(ids, c.DocumentID)
		}
		expired, xerr := ragdoclive.ExpiredEngineDocIDs(ctx, db, ids)
		if xerr != nil {
			return nil, xerr
		}
		if len(expired) > 0 {
			kept := make([]Citation, 0, len(out))
			for _, c := range out {
				if _, bad := expired[c.DocumentID]; bad {
					continue
				}
				kept = append(kept, c)
			}
			out = kept
		}
	}
	if len(out) > topK {
		out = out[:topK]
	}
	return out, nil
}

// mergeCitationLists 融合两组引用：按 ChunkID 去重保留最高分，按分数降序（同分按 ID 升序），截断到 topK。
func mergeCitationLists(a, b []Citation, topK int) []Citation {
	if topK <= 0 {
		topK = defaultTopK
	}
	merged := make(map[string]Citation, len(a)+len(b))
	order := make([]string, 0, len(a)+len(b))
	add := func(c Citation) {
		if c.ChunkID == "" {
			return
		}
		if cur, ok := merged[c.ChunkID]; ok {
			if c.Score > cur.Score {
				cur.Score = c.Score
				merged[c.ChunkID] = cur
			}
			return
		}
		merged[c.ChunkID] = c
		order = append(order, c.ChunkID)
	}
	for _, c := range a {
		add(c)
	}
	for _, c := range b {
		add(c)
	}
	out := make([]Citation, 0, len(order))
	for _, id := range order {
		out = append(out, merged[id])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].ChunkID < out[j].ChunkID
	})
	if len(out) > topK {
		out = out[:topK]
	}
	return out
}

// agenticAugment 是「Agentic 迭代检索」：首轮置信度不足时，用 LLM 把问题改写成更贴库的检索问句，
// 再检索一轮并融合结果、复算置信度，最多 agenticMaxRounds 轮；达标或没有新增证据即停止。
// LLM 不可用 / 改写失败 / 检索失败都如实保留既有引用（不抛错、不劣化）。
func agenticAugment(ctx context.Context, db *gorm.DB, eng ragengine.Engine, datasets []string, question string, cites []Citation, req Request, client *ragllm.Client) []Citation {
	if client == nil {
		return cites
	}
	topK := req.TopK
	if topK <= 0 {
		topK = defaultTopK
	}
	best := Confidence(question, cites)
	for round := 0; round < agenticMaxRounds && best < agenticSatisfiedFloor; round++ {
		queries, qerr := agenticRefineQueries(ctx, client, question, cites)
		if qerr != nil || len(queries) == 0 {
			return cites
		}
		extra, xerr := retrieveQueries(ctx, db, eng, datasets, queries, req)
		if xerr != nil {
			return cites
		}
		next := mergeCitationLists(cites, extra, topK)
		if len(next) <= len(cites) {
			if c := Confidence(question, next); c <= best {
				return cites // 无新增证据 / 置信度未改善：停止迭代
			}
		}
		cites = next
		best = Confidence(question, cites)
	}
	return cites
}

// agenticRefineQueries 让 LLM 依据问题与已检片段产出最多 agenticMaxQueries 条改写检索查询。
func agenticRefineQueries(ctx context.Context, client *ragllm.Client, question string, cites []Citation) ([]string, error) {
	var b strings.Builder
	b.WriteString("用户问题：" + question + "\n\n")
	if len(cites) > 0 {
		b.WriteString("已检索到的片段（可能不充分，仅供你判断还缺什么）：\n")
		for i, c := range cites {
			if i >= 3 {
				break
			}
			b.WriteString("- " + clipRunes(strings.TrimSpace(c.Content), agenticSnippetRunes) + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("请把上面的用户问题改写成最多 2 条更适合在企业知识库中做语义检索的中文查询，逐行输出查询本体，不要序号、不要解释、不要引号。若信息已足够，输出空行。")
	out, err := client.Chat(ctx, []ragllm.Message{
		{Role: "system", Content: "你是检索查询改写助手，只输出检索查询。"},
		{Role: "user", Content: b.String()},
	}, ragllm.ChatOptions{MaxTokens: 128})
	if err != nil {
		return nil, err
	}
	return parseRefinedQueries(out, question), nil
}

// parseRefinedQueries 解析 LLM 改写的查询：逐行清洗（去序号 / 引号 / 空白）、去重、剔除与原问句相同者、最多 2 条。
func parseRefinedQueries(raw, question string) []string {
	seen := map[string]bool{strings.TrimSpace(question): true}
	out := make([]string, 0, agenticMaxQueries)
	for _, line := range strings.Split(raw, "\n") {
		q := strings.TrimSpace(line)
		q = strings.TrimLeft(q, "-*0123456789.、)）]】 ")
		q = strings.Trim(q, "\"'“”‘’ 　")
		q = strings.TrimSpace(q)
		if len([]rune(q)) < 2 || seen[q] {
			continue
		}
		seen[q] = true
		out = append(out, q)
		if len(out) >= agenticMaxQueries {
			break
		}
	}
	return out
}

// clipRunes 截断到最多 n 个字符（rune）。
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// Confidence 估算回答置信度：问题（改写后问句）在 Top 分块上的字符二元组覆盖率（0..1）。
// 覆盖率越低说明检索到的依据与问题越不相关，低于阈值即判为「依据不足」。
func Confidence(question string, citations []Citation) float64 {
	question = strings.TrimSpace(question)
	if question == "" || len(citations) == 0 {
		return 0
	}
	n := confidenceChunks
	if len(citations) < n {
		n = len(citations)
	}
	var b strings.Builder
	for i := 0; i < n; i++ {
		if c := strings.TrimSpace(citations[i].Content); c != "" {
			b.WriteString(c)
			b.WriteByte('\n')
		}
	}
	if b.Len() == 0 {
		return 0
	}
	return clamp01(ragtext.Coverage(question, b.String()))
}

// Faithfulness 估算答案忠实度：逐句计算「答案句子被检索引用内容覆盖的比例」，再按句子长度加权平均（0..1）。
// 引用为空或答案为空时为 0；低于阈值即判为疑似编造。
func Faithfulness(answer string, citations []Citation) float64 {
	sents := ragtext.Sentences(answer)
	if len(sents) == 0 {
		return 0
	}
	var refs strings.Builder
	for _, c := range citations {
		if s := strings.TrimSpace(c.Content); s != "" {
			refs.WriteString(s)
			refs.WriteByte('\n')
		}
	}
	if refs.Len() == 0 {
		return 0
	}
	refText := refs.String()
	var weighted, total float64
	for _, s := range sents {
		w := float64(len([]rune(s)))
		if w == 0 {
			continue
		}
		total += w
		weighted += w * ragtext.Coverage(s, refText)
	}
	if total == 0 {
		return 0
	}
	return clamp01(weighted / total)
}

// finalize 写入查询理解与置信度等附加信息（不改动 Content / Citations / Mode）。
func finalize(a *Answer, u Understanding, confidence float64) *Answer {
	if a == nil {
		return nil
	}
	a.Intent = u.Intent
	a.Rewritten = u.Rewritten
	a.Confidence = clamp01(confidence)
	ragmetrics.Chat(a.Mode == ModeNoEvidence, len(a.Citations))
	return a
}

func clamp01(v float64) float64 {
	switch {
	case v < 0:
		return 0
	case v > 1:
		return 1
	default:
		return v
	}
}

// threshold 在 v<=0 时返回默认阈值。
func threshold(v, def float64) float64 {
	if v > 0 {
		return v
	}
	return def
}
