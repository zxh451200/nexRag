package ragengine

import (
	"math"
	"sort"
	"strings"

	"nextrag--git/internal/ragtext"
	"nextrag--git/pkg/idgen"
)

// defaultChunkTokenNum 是未指定分块大小时的目标 token 数（约 300，参考主流 RAG 默认）。
const defaultChunkTokenNum = 300

// minChunkRunes 是单个分块的字符下限，避免 tokenNum 太小时切得过碎。
const minChunkRunes = 64

// candidate 是一条检索候选（分块 + 所属引擎文档）。docID 即引擎文档 id，返回给控制面作为 document_id。
type candidate struct {
	chunkID idgen.ID
	docID   idgen.ID
	content string
	index   int
	// datasetID 是该分块所属引擎 dataset；vectorWeight 是 dataset 上配置的向量权重覆盖（<=0 用默认）。
	datasetID    int64
	vectorWeight float64
}

// toText 把原始文件字节尽力转成可检索文本：文本类按 UTF-8 读取；
// 二进制（PDF / 扫描件等）只保留可打印字符作为兜底，不做版面解析 / OCR（生产请切 ragflow）。
func toText(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(data))
	for _, r := range strings.ToValidUTF8(string(data), " ") {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteRune(' ')
		case r < 0x20:
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// splitText 按目标 token 数把文本切成若干分块（中文按 2 字 1 token 粗估）。
func splitText(text string, tokenNum int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if tokenNum <= 0 {
		tokenNum = defaultChunkTokenNum
	}
	limit := tokenNum * 2
	if limit < minChunkRunes {
		limit = minChunkRunes
	}
	var out []string
	cur := make([]rune, 0, limit)
	flush := func() {
		if len(cur) == 0 {
			return
		}
		if s := strings.TrimSpace(string(cur)); s != "" {
			out = append(out, s)
		}
		cur = cur[:0]
	}
	for _, seg := range ragtext.Sentences(text) {
		r := []rune(seg)
		if len(r) == 0 {
			continue
		}
		if len(r) > limit {
			flush()
			for i := 0; i < len(r); i += limit {
				end := i + limit
				if end > len(r) {
					end = len(r)
				}
				if s := strings.TrimSpace(string(r[i:end])); s != "" {
					out = append(out, s)
				}
			}
			continue
		}
		if len(cur)+len(r) > limit {
			flush()
		}
		cur = append(cur, r...)
	}
	flush()
	return out
}

// scoreText 计算分块对问题的匹配分（0..1）；口径见 ragtext.Relevance。
func scoreText(question, content string) float64 { return ragtext.Relevance(question, content) }

// rankChunks 对候选打分、按阈值过滤、降序取 TopK（Total 是截断前的命中数）。
func rankChunks(question string, topK int, similarity float64, cands []candidate) RetrieveResult {
	if topK <= 0 {
		topK = 6
	}
	type scored struct {
		c candidate
		s float64
	}
	list := make([]scored, 0, len(cands))
	for _, c := range cands {
		s := scoreText(question, c.content)
		if s <= 0 {
			continue
		}
		if similarity > 0 && s < similarity {
			continue
		}
		list = append(list, scored{c: c, s: s})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].s != list[j].s {
			return list[i].s > list[j].s
		}
		return list[i].c.chunkID < list[j].c.chunkID
	})
	total := len(list)
	if len(list) > topK {
		list = list[:topK]
	}
	res := RetrieveResult{Total: total, Chunks: make([]Chunk, 0, len(list))}
	for _, it := range list {
		res.Chunks = append(res.Chunks, Chunk{
			ID: it.c.chunkID.String(), DocumentID: it.c.docID.String(),
			Content: it.c.content, Enabled: true, Score: it.s, Index: it.c.index,
		})
	}
	return res
}

// defaultVectorWeight 是「向量 + 关键词」混合检索的默认向量权重（其余为关键词权重）。
const defaultVectorWeight = 0.7

// vectorWeightOf 解析候选的向量权重：dataset 上 vector_weight>0 时以它为准（截到 0..1），否则用默认值。
func vectorWeightOf(c candidate) float64 {
	w := c.vectorWeight
	if w <= 0 {
		return defaultVectorWeight
	}
	if w > 1 {
		return 1
	}
	return w
}

// fuseScore 按向量权重线性融合关键词分与向量分：w*向量 + (1-w)*关键词。
func fuseScore(keyword, vector, vectorWeight float64) float64 {
	return vectorWeight*vector + (1-vectorWeight)*keyword
}

// cosine 计算余弦相似度并截到 0..1（负相关归零）；维度不一致 / 零向量返回 0。
func cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	s := dot / (math.Sqrt(na) * math.Sqrt(nb))
	if s < 0 {
		return 0
	}
	if s > 1 {
		return 1
	}
	return s
}

// rankChunksHybrid 是混合检索排序：向量可用时按「向量分 + 关键词分」加权融合打分再排序。
// query 向量或候选向量缺失（未配 embedding / 调用失败）时退化为 rankChunks 的纯关键词口径，
// 因此无外部模型也能正常检索；阈值 similarity 作用在融合后的最终得分上。
func rankChunksHybrid(question string, topK int, similarity float64, cands []candidate, qvec []float32, vecs map[idgen.ID][]float32) RetrieveResult {
	if len(qvec) == 0 || len(vecs) == 0 {
		return rankChunks(question, topK, similarity, cands)
	}
	if topK <= 0 {
		topK = 6
	}
	type scored struct {
		c candidate
		s float64
	}
	list := make([]scored, 0, len(cands))
	for _, c := range cands {
		s := keywordVectorScore(question, c, qvec, vecs)
		if s <= 0 {
			continue
		}
		if similarity > 0 && s < similarity {
			continue
		}
		list = append(list, scored{c: c, s: s})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].s != list[j].s {
			return list[i].s > list[j].s
		}
		return list[i].c.chunkID < list[j].c.chunkID
	})
	total := len(list)
	if len(list) > topK {
		list = list[:topK]
	}
	res := RetrieveResult{Total: total, Chunks: make([]Chunk, 0, len(list))}
	for _, it := range list {
		res.Chunks = append(res.Chunks, Chunk{
			ID: it.c.chunkID.String(), DocumentID: it.c.docID.String(),
			Content: it.c.content, Enabled: true, Score: it.s, Index: it.c.index,
		})
	}
	return res
}

// keywordVectorScore 计算候选的常规检索分：可用向量时按 dataset 权重融合「向量 + 关键词」，否则退化为纯关键词。
// rankChunksHybrid 与图谱增强排序（native_graph.go）共用这一口径，避免两处打分漂移。
func keywordVectorScore(question string, c candidate, qvec []float32, vecs map[idgen.ID][]float32) float64 {
	keyword := scoreText(question, c.content)
	if len(qvec) == 0 || len(vecs) == 0 {
		return keyword
	}
	vector := 0.0
	if v, ok := vecs[c.chunkID]; ok {
		vector = cosine(qvec, v)
	}
	return fuseScore(keyword, vector, vectorWeightOf(c))
}
