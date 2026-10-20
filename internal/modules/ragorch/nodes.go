package ragorch

import (
	"context"
	"fmt"
	"strings"

	"nextrag--git/internal/modules/ragkb"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragdoclive"
	"nextrag--git/internal/ragengine"
	"nextrag--git/internal/ragllm"
	"nextrag--git/pkg/idgen"
)

// nodeHandler 是单个节点类型的执行函数：返回的任意值会写入变量池（约定返回对象且带 output 字段）。
type nodeHandler func(ctx context.Context, e *executor, n *GraphNode, incoming []any, vars map[string]any) (any, error)

// nodeHandlers 是节点类型到处理器的注册表。
var nodeHandlers map[string]nodeHandler

// init 在包级变量初始化完成后再建表：执行图经 runSubflow→ExecuteGraph→handlerFor 回到本表，
// 若写成包级 var 初值会触发初始化环。init 里的赋值不受此约束。
func init() {
	nodeHandlers = map[string]nodeHandler{
		NodeStart:      handleStart,
		NodeEnd:        handleEnd,
		NodeLLM:        handleLLM,
		NodeRetrieval:  handleRetrieval,
		NodeRerank:     handleRerank,
		NodeClassifier: handleClassifier,
		NodeCondition:  handleCondition,
		NodeTemplate:   handleTemplate,
		NodeAggregator: handleAggregator,
		NodeAnswer:     handleAnswer,
		NodeHTTP:       handleHTTP,
		NodeAssign:     handleAssign,
		NodeCode:       handleCode,
		NodeIteration:  handleIteration,
		NodeTool:       handleTool,
		NodeSubflow:    handleSubflow,
		NodeDocExtract: handleDocExtract,
	}
}

// handleStart 把运行入参作为输出（同时带 output 字段，便于 {{startId.output}}）。
func handleStart(_ context.Context, _ *executor, _ *GraphNode, _ []any, vars map[string]any) (any, error) {
	base, _ := vars[varInput].(map[string]any)
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	out["output"] = base
	return out, nil
}

// handleEnd 产生最终答案并结束（模板字段 output/template，默认取 {{question}}）。
func handleEnd(_ context.Context, _ *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	text := renderTemplate(dataTemplate(n.Data, "output", "template"), vars)
	if strings.TrimSpace(text) == "" {
		text = renderTemplate("{{question}}", vars)
	}
	return map[string]any{"answer": text, "text": text, "output": text}, nil
}

// handleAnswer 产生最终答案（模板字段 answer/template/output）。
func handleAnswer(_ context.Context, _ *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	text := renderTemplate(dataTemplate(n.Data, "answer", "template", "output"), vars)
	if strings.TrimSpace(text) == "" {
		text = renderTemplate("{{question}}", vars)
	}
	return map[string]any{"answer": text, "text": text, "output": text}, nil
}

// handleTemplate 用变量池渲染模板字符串。
func handleTemplate(_ context.Context, _ *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	text := renderTemplate(str(n.Data["template"]), vars)
	return map[string]any{"text": text, "output": text}, nil
}

// handleLLM 调用默认 LLM：字段 prompt/system/model/temperature/maxTokens。
func handleLLM(ctx context.Context, e *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	prompt := renderTemplate(dataTemplate(n.Data, "prompt", "template", "input"), vars)
	if strings.TrimSpace(prompt) == "" {
		prompt = renderTemplate("{{question}}", vars)
	}
	system := renderTemplate(dataTemplate(n.Data, "system"), vars)

	cfg, err := ragmodel.NewService(e.deps.DB).LLMConfig(ctx)
	if err != nil {
		return nil, err
	}
	if model := strings.TrimSpace(str(n.Data["model"])); model != "" {
		cfg.Model = model
	}
	cfg = cfg.Normalize()

	msgs := make([]ragllm.Message, 0, 2)
	if strings.TrimSpace(system) != "" {
		msgs = append(msgs, ragllm.Message{Role: "system", Content: system})
	}
	msgs = append(msgs, ragllm.Message{Role: "user", Content: prompt})

	opts := ragllm.ChatOptions{Temperature: asFloat(n.Data["temperature"]), MaxTokens: asInt(n.Data["maxTokens"])}
	text, err := ragllm.New(cfg).Chat(ctx, msgs, opts)
	if err != nil {
		return nil, err
	}
	return map[string]any{"text": text, "output": text}, nil
}

// handleRetrieval 在指定知识库内检索：字段 kbIds/query/topK/similarity/rerank。
func handleRetrieval(ctx context.Context, e *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	query := renderTemplate(dataTemplate(n.Data, "query", "input"), vars)
	if strings.TrimSpace(query) == "" {
		query = renderTemplate("{{question}}", vars)
	}
	kbIDs := parseKBIDs(n.Data["kbIds"])
	if len(kbIDs) == 0 {
		return nil, fmt.Errorf("knowledge-retrieval: 未配置 kbIds")
	}
	topK := asInt(n.Data["topK"])
	if topK <= 0 {
		topK = 5
	}

	eng, err := ragmodel.NewService(e.deps.DB).Engine(ctx)
	if err != nil {
		return nil, err
	}
	datasets, err := ragkb.NewService(e.deps.DB).EngineDatasetIDs(ctx, kbIDs)
	if err != nil {
		return nil, err
	}
	if len(datasets) == 0 {
		return map[string]any{"text": "", "chunks": []any{}, "output": ""}, nil
	}
	res, err := eng.Retrieve(ctx, ragengine.RetrieveQuery{
		DatasetIDs: datasets, Question: query, TopK: topK,
		Similarity: asFloat(n.Data["similarity"]), Rerank: asBool(n.Data["rerank"]),
	})
	if err != nil {
		return nil, err
	}
	// 过期文档不再命中（文档有效期 / 过期下架闭环）。
	if res.Chunks, err = ragdoclive.FilterChunks(ctx, e.deps.DB, res.Chunks); err != nil {
		return nil, err
	}
	chunks := make([]any, 0, len(res.Chunks))
	var sb strings.Builder
	for i, c := range res.Chunks {
		chunks = append(chunks, map[string]any{
			"chunkId": c.ID, "documentId": c.DocumentID, "content": c.Content, "score": c.Score,
		})
		fmt.Fprintf(&sb, "[%d] %s\n", i+1, c.Content)
	}
	text := sb.String()
	return map[string]any{"text": text, "chunks": chunks, "output": text}, nil
}

// handleRerank 语义重排：字段 query/source(上游节点 id)/topN。命中内容按分数重排。
func handleRerank(ctx context.Context, e *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	query := renderTemplate(dataTemplate(n.Data, "query", "input"), vars)
	if strings.TrimSpace(query) == "" {
		query = renderTemplate("{{question}}", vars)
	}
	docs := rerankDocs(n.Data, vars)
	if len(docs) == 0 {
		return nil, fmt.Errorf("rerank: 没有可重排的文档（请配置 source 节点或 documents）")
	}
	topN := asInt(n.Data["topN"])
	if topN <= 0 || topN > len(docs) {
		topN = len(docs)
	}
	cfg, err := ragmodel.NewService(e.deps.DB).RerankConfig(ctx)
	if err != nil {
		return nil, err
	}
	hits, err := ragllm.New(cfg).Rerank(ctx, query, docs, topN)
	if err != nil {
		return nil, err
	}
	ordered := make([]any, 0, len(hits))
	var sb strings.Builder
	for _, h := range hits {
		if h.Index < 0 || h.Index >= len(docs) {
			continue
		}
		ordered = append(ordered, map[string]any{"index": h.Index, "score": h.Score, "content": docs[h.Index]})
		sb.WriteString(docs[h.Index])
		sb.WriteString("\n")
	}
	text := sb.String()
	return map[string]any{"text": text, "hits": ordered, "output": text}, nil
}

// handleClassifier 用 LLM 从给定类别里挑一个：字段 input/classes。
func handleClassifier(ctx context.Context, e *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	classes := strList(n.Data["classes"])
	if len(classes) == 0 {
		return nil, fmt.Errorf("question-classifier: 未配置 classes")
	}
	input := renderTemplate(dataTemplate(n.Data, "input", "query"), vars)
	if strings.TrimSpace(input) == "" {
		input = renderTemplate("{{question}}", vars)
	}

	cfg, err := ragmodel.NewService(e.deps.DB).LLMConfig(ctx)
	if err != nil {
		return nil, err
	}
	if model := strings.TrimSpace(str(n.Data["model"])); model != "" {
		cfg.Model = model
	}
	cfg = cfg.Normalize()

	system := "你是文本分类器。只能输出一个类别名，不要任何解释或标点。"
	user := "可选类别：" + strings.Join(classes, "、") + "\n内容：" + input + "\n类别："
	text, err := ragllm.New(cfg).Chat(ctx, []ragllm.Message{
		{Role: "system", Content: system}, {Role: "user", Content: user},
	}, ragllm.ChatOptions{})
	if err != nil {
		return nil, err
	}
	class := matchClass(text, classes)
	return map[string]any{"class": class, "text": class, "raw": text, "output": class}, nil
}

// handleCondition 按变量比较：字段 left/op(eq|neq|gt|lt|contains)/right。
func handleCondition(_ context.Context, _ *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	left := renderTemplate(str(n.Data["left"]), vars)
	op := strings.ToLower(strings.TrimSpace(str(n.Data["op"])))
	if op == "" {
		op = "eq"
	}
	right := renderTemplate(str(n.Data["right"]), vars)
	ok, err := compareValues(left, op, right)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": ok, "output": ok}, nil
}

// handleAggregator 汇总上游输出：字段 fields[{key,value}] 时按模板取值，否则合并上游对象。
func handleAggregator(_ context.Context, _ *executor, n *GraphNode, incoming []any, vars map[string]any) (any, error) {
	if fields, ok := n.Data["fields"].([]any); ok && len(fields) > 0 {
		out := map[string]any{}
		for _, f := range fields {
			m, ok := f.(map[string]any)
			if !ok {
				continue
			}
			key := strings.TrimSpace(str(m["key"]))
			if key == "" {
				continue
			}
			out[key] = renderTemplate(str(m["value"]), vars)
		}
		out["output"] = copyMap(out)
		return out, nil
	}
	merged := map[string]any{}
	for _, v := range incoming {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		for k, val := range m {
			merged[k] = val
		}
	}
	out := copyMap(merged)
	out["output"] = merged
	return out, nil
}

// compareValues 比较两个字符串：eq/neq 数值优先再按字符串；gt/gte/lt/lte 数值优先；contains 子串。
func compareValues(left, op, right string) (bool, error) {
	switch op {
	case "eq":
		return valueEqual(left, right), nil
	case "neq":
		return !valueEqual(left, right), nil
	case "contains":
		return strings.Contains(left, right), nil
	case "notcontains":
		return !strings.Contains(left, right), nil
	case "gt", "gte", "lt", "lte":
		lf, lok := parseNum(left)
		rf, rok := parseNum(right)
		if lok && rok {
			switch op {
			case "gt":
				return lf > rf, nil
			case "gte":
				return lf >= rf, nil
			case "lt":
				return lf < rf, nil
			case "lte":
				return lf <= rf, nil
			}
		}
		switch op {
		case "gt":
			return left > right, nil
		case "gte":
			return left >= right, nil
		case "lt":
			return left < right, nil
		case "lte":
			return left <= right, nil
		}
	}
	return false, fmt.Errorf("condition: 不支持的运算符 %q", op)
}

// rerankDocs 收集待重排文档：source 指向上游节点取其 chunks/text，否则用 documents（数组或模板）。
func rerankDocs(data map[string]any, vars map[string]any) []string {
	if src := strings.TrimSpace(str(data["source"])); src != "" {
		if m, ok := vars[src].(map[string]any); ok {
			if chunks, ok := m["chunks"].([]any); ok {
				var out []string
				for _, c := range chunks {
					if cm, ok := c.(map[string]any); ok {
						if s := str(cm["content"]); s != "" {
							out = append(out, s)
						}
					} else if s := str(c); s != "" {
						out = append(out, s)
					}
				}
				if len(out) > 0 {
					return out
				}
			}
			if s := str(m["text"]); s != "" {
				return splitLines(s)
			}
		}
	}
	switch data["documents"].(type) {
	case []any, []string:
		return strList(data["documents"])
	}
	if s := renderTemplate(str(data["documents"]), vars); strings.TrimSpace(s) != "" {
		return splitLines(s)
	}
	return nil
}

// matchClass 把 LLM 输出匹配到候选类别（精确 -> 包含），匹配不到时返回去空的一行原文。
func matchClass(text string, classes []string) string {
	t := strings.TrimSpace(text)
	for _, c := range classes {
		if strings.EqualFold(t, c) {
			return c
		}
	}
	for _, c := range classes {
		if c != "" && strings.Contains(strings.ToLower(t), strings.ToLower(c)) {
			return c
		}
	}
	if lines := splitLines(t); len(lines) > 0 {
		return lines[0]
	}
	return t
}

// parseKBIDs 把 kbIds（数组或逗号分隔）解析成雪花 ID 列表，跳过非法项。
func parseKBIDs(v any) []idgen.ID {
	var out []idgen.ID
	for _, s := range strList(v) {
		if id, err := idgen.Parse(s); err == nil && id != 0 {
			out = append(out, id)
		}
	}
	return out
}
