package ragpipeline

import (
	"sort"
	"strconv"
	"strings"

	"nextrag--git/internal/ragtext"
)

// noEvidenceText 是检索不到任何依据时的拒答文案（不编造）。
const noEvidenceText = "未在知识库中找到与该问题相关的依据，无法作答。建议换一种说法，或确认知识库已上传相关文档且文档解析完成。"

// 摘录限制：最多句数 / 总字符数；以及模拟流式的分片大小。
const (
	excerptMaxSentences = 4
	excerptMaxRunes     = 600
	streamPieceRunes    = 24
)

// extractiveText 生成「未接入大模型」时的抽取式回答：依据库内容直接摘录要点，并给出接入模型的提示。
func extractiveText(question string, citations []Citation) string {
	var b strings.Builder
	b.WriteString("【未接入大模型】以下为依据知识库内容直接摘录的要点（非生成式回答）：")
	if body := excerpt(question, citations, excerptMaxSentences, excerptMaxRunes); body != "" {
		b.WriteString("\n")
		b.WriteString(body)
	} else {
		b.WriteString("\n- （知识库中没有可直接摘录的句子）")
	}
	b.WriteString("\n\n提示：在「RAG 模型」里配置一个 OpenAI 兼容的对话模型（kind=llm）后，即可得到通顺的生成式回答。")
	return b.String()
}

// excerptCand 是一条候选摘录句。
type excerptCand struct {
	ref   int // 对应 citations 的第几条（1 起）
	text  string
	score float64
}

// excerpt 在检索到的分块里按「问题覆盖度」挑最相关的句子，最多 maxSentences 句 / maxRunes 字符。
// 若没有任何句子与问题有重合，退化为分块里最长的一句（至少给出一条依据）。
func excerpt(question string, citations []Citation, maxSentences, maxRunes int) string {
	if maxSentences <= 0 {
		maxSentences = excerptMaxSentences
	}
	if maxRunes <= 0 {
		maxRunes = excerptMaxRunes
	}
	cands := make([]excerptCand, 0, len(citations)*4)
	for i, c := range citations {
		for _, s := range ragtext.Sentences(c.Content) {
			if len([]rune(s)) < 2 {
				continue
			}
			cands = append(cands, excerptCand{ref: i + 1, text: s, score: ragtext.Coverage(question, s)})
		}
	}
	sort.SliceStable(cands, func(a, b int) bool {
		if cands[a].score != cands[b].score {
			return cands[a].score > cands[b].score
		}
		return len([]rune(cands[a].text)) > len([]rune(cands[b].text))
	})

	var b strings.Builder
	seen := make(map[string]bool, len(cands))
	used, usedRunes := 0, 0
	for _, cd := range cands {
		if used >= maxSentences {
			break
		}
		// 已收录到相关句后，遇到完全不相关的句子就停，避免堆无关内容。
		if cd.score <= 0 && used > 0 {
			break
		}
		key := ragtext.Norm(cd.text)
		if key == "" || seen[key] {
			continue
		}
		line := "- [" + strconv.Itoa(cd.ref) + "] " + cd.text
		lineRunes := len([]rune(line)) + 1
		if used > 0 && usedRunes+lineRunes > maxRunes {
			break
		}
		seen[key] = true
		b.WriteString(line)
		b.WriteString("\n")
		used++
		usedRunes += lineRunes
	}
	return strings.TrimRight(b.String(), "\n")
}

// splitForStream 把文本按固定字符数切片，用于模拟流式回调。
func splitForStream(text string) []string {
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
