package ragapp

import (
	"nextrag--git/internal/modules/ragorch"
	"nextrag--git/internal/ragpipeline"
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
