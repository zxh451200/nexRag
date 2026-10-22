package ragops

// 本文件 = 离线评测指标增强（RAGAS 风格，自包含：不依赖外部服务 / 大模型 / 新增依赖）。
//
// 规划「观测：Prometheus + RAGAS + Langfuse(可选)」中，评测此前只用「期望串包含 / 全局相似度」
// 的通过率覆盖；本文件补上 4 条检索与生成质量指标，与在线拒答同口径（ragpipeline.Faithfulness /
// Confidence），便于离线回归与 AutoRAG 参数对比：
//
//   - faithfulness     答案忠实度：答案句子被检索引用内容覆盖的比例（复用 ragpipeline.Faithfulness）。
//   - contextRecall    上下文召回：期望答案要点在「检索到的上下文合集」中的覆盖率（召回是否全）。
//   - contextPrecision 上下文精度：被判定为「相关（覆盖期望要点达阈值）」的上下文占比（召回是否准）。
//   - answerRelevancy  答案相关性：问题要点在答案中的覆盖率（答非所问检测）。
//
// 取值一律 0..1（越大越好）；文本口径统一走 ragtext（与检索 / 重排同一套分词与覆盖算法）。

import (
	"strings"

	"nextrag--git/internal/ragpipeline"
	"nextrag--git/internal/ragtext"
)

// contextRelevantFloor 是判定「某段上下文与期望相关」的覆盖阈值（0..1）。
const contextRelevantFloor = 0.3

// evalAnchor 取「相关性锚点」：优先期望答案，缺失时退回问题（用于上下文精度 / 召回）。
func evalAnchor(expected, question string) string {
	if s := strings.TrimSpace(expected); s != "" {
		return s
	}
	return strings.TrimSpace(question)
}

// answerFaithfulness 取在线口径的忠实度（抽取式答案为 0）。
func answerFaithfulness(ans *ragpipeline.Answer) float64 {
	if ans == nil {
		return 0
	}
	return clamp01(ans.Faithfulness)
}

// answerRelevancy 度量答案对问题的覆盖（问题要点出现在答案中的比例）。
func answerRelevancy(question, answer string) float64 {
	return clamp01(ragtext.Coverage(question, answer))
}

// contextRecall 度量「期望要点」在检索到的上下文合集里的覆盖比例。
func contextRecall(anchor string, contexts []string) float64 {
	if strings.TrimSpace(anchor) == "" || len(contexts) == 0 {
		return 0
	}
	return clamp01(ragtext.Coverage(anchor, strings.Join(contexts, "\n")))
}

// contextPrecision 度量检索上下文里「相关上下文」的占比。
func contextPrecision(anchor string, contexts []string) float64 {
	if strings.TrimSpace(anchor) == "" || len(contexts) == 0 {
		return 0
	}
	hit := 0
	for _, c := range contexts {
		if ragtext.Coverage(anchor, c) >= contextRelevantFloor {
			hit++
		}
	}
	return clamp01(float64(hit) / float64(len(contexts)))
}

// citationTexts 抽取检索结果的正文，供上下文级指标使用（忽略空正文）。
func citationTexts(cites []ragpipeline.Citation) []string {
	if len(cites) == 0 {
		return nil
	}
	out := make([]string, 0, len(cites))
	for _, c := range cites {
		if s := strings.TrimSpace(c.Content); s != "" {
			out = append(out, s)
		}
	}
	return out
}
