package ragorch

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"nextrag--git/pkg/idgen"
)

// Citation 是工作流检索节点命中的引用（供上层「工作流即应用」链路展示来源）。
type Citation struct {
	DocumentID string  `json:"documentId"`
	ChunkID    string  `json:"chunkId"`
	Content    string  `json:"content"`
	Score      float64 `json:"score"`
}

// WorkflowAnswer 是以「问题」为入参执行一次工作流后的结果。
type WorkflowAnswer struct {
	Answer    string     `json:"answer"`
	Citations []Citation `json:"citations"`
	Status    string     `json:"status"`
	ElapsedMs int        `json:"elapsedMs"`
}

// RunOnce 以问题为入参执行一次工作流并返回答案与引用；不落运行历史（供 ragapp 编排链路复用）。
// 工作流不存在 / 图非法 / 校验失败时返回错误，由调用方决定是否降级到通用流水线。
func (s *Service) RunOnce(ctx context.Context, id idgen.ID, question string) (*WorkflowAnswer, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	g, err := parseGraph(m.Graph)
	if err != nil {
		return nil, badReq(err.Error())
	}
	if errs := g.Validate(); len(errs) > 0 {
		return nil, badReq("图校验失败: " + strings.Join(errs, "; "))
	}
	inputs := map[string]any{"question": strings.TrimSpace(question)}
	system := map[string]any{
		"workflowId":   int64(m.ID),
		"workflowName": m.Name,
		"now":          time.Now().Format(time.RFC3339),
	}
	started := time.Now()
	res := ExecuteGraph(ctx, ExecDeps{DB: s.db}, g, inputs, system, ExecOptions{})
	elapsed := int(time.Since(started).Milliseconds())
	return &WorkflowAnswer{
		Answer:    res.Answer,
		Citations: citationsFromNodes(res.Nodes),
		Status:    res.Status,
		ElapsedMs: elapsed,
	}, nil
}

// citationsFromNodes 从 knowledge-retrieval 节点输出里提取引用（按 chunkId 去重，保持出现顺序）。
func citationsFromNodes(recs []NodeRunRecord) []Citation {
	out := []Citation{}
	seen := map[string]bool{}
	for _, r := range recs {
		if r.NodeType != NodeRetrieval || strings.TrimSpace(r.Output) == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(r.Output), &m) != nil {
			continue
		}
		chunks, _ := m["chunks"].([]any)
		for _, c := range chunks {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			content := str(cm["content"])
			chunkID := str(cm["chunkId"])
			if content == "" || (chunkID != "" && seen[chunkID]) {
				continue
			}
			if chunkID != "" {
				seen[chunkID] = true
			}
			out = append(out, Citation{
				DocumentID: str(cm["documentId"]),
				ChunkID:    chunkID,
				Content:    content,
				Score:      asFloat(cm["score"]),
			})
		}
	}
	return out
}
