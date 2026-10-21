package ragapp

import (
	"nextrag--git/internal/modules/ragorch"
	"nextrag--git/internal/ragpipeline"
	"nextrag--git/pkg/idgen"
)

// streamPieceRunes 是工作流模式下模拟流式输出的分片大小（与 ragpipeline 保持同一口径）。
const streamPieceRunes = 24

// streamPieces 把整段文本按固定字符数切分，用于把工作流答案回放给 SSE 回调。
func streamPieces(text string) []string {
	r := []rune(text)
	if len(r) == 0 {
		return nil
	}
	out := make([]string, 0, len(r)/streamPieceRunes+1)
	for i := 0; i < len(r); i += streamPieceRunes {
		end := i + streamPieceRunes
		if end > len(r) {
			end = len(r)
		}
		out = append(out, string(r[i:end]))
	}
	return out
}

// resolveMode 决定应用的问答路径：`workflow` 模式**且已绑定非 0 工作流**时才走 ragorch DAG，
// 其余情况（含 workflow 模式但未绑定工作流）统一回退简易检索问答（ragpipeline）。
// 「升级为工作流后行为不变」即指：两条路径共用同一套检索、引用与无依据拒答不变量，回退时口径一致。
func resolveMode(appMode string, workflowID idgen.ID) string {
	if appMode == ModeWorkflow && workflowID != 0 {
		return ModeWorkflow
	}
	return ModeSimple
}

// convertCitations 把工作流检索出的引用转成问答流水线的引用结构。
func convertCitations(in []ragorch.Citation) []ragpipeline.Citation {
	out := make([]ragpipeline.Citation, 0, len(in))
	for _, c := range in {
		out = append(out, ragpipeline.Citation{
			DocumentID: c.DocumentID, ChunkID: c.ChunkID, Content: c.Content, Score: c.Score,
		})
	}
	return out
}
