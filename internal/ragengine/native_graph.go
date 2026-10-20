package ragengine

import (
	"encoding/binary"
	"hash/fnv"
	"sort"
	"strconv"
	"strings"
	"sync"

	"nextrag--git/internal/ragtext"
	"nextrag--git/pkg/idgen"
)

// 本文件实现 native 本地引擎的「图谱增强检索」（GraphRAG 的本地版）。
//
// 取舍（重要）：本机没有 Docker、没有外部模型，所以这里**不做 LLM 实体 / 关系抽取**，
// 而是用「同句词项共现」这一无模型启发式直接建图：
//   节点 = 词项（复用 ragtext 的中文二元组 / 英文词与停用词表），
//   边   = 同一句内共现，权重 = 共现次数（另记每个分块的词项集合以回填候选）。
// 它换来零依赖、可解释、可单测；代价是只捕捉词面共现，不理解同义 / 上下位等语义关系，也不做实体消歧——
// 需要真正的语义图谱时请切 NEXRAG_ENGINE=ragflow。
//
// 图谱是纯派生结构、不进数据库：不新增表 / 迁移，按 dataset 在进程内缓存
// （键含 dataset id 与内容哈希，内容变更即失效），与向量缓存的取舍一致（见 native_embed.go）。

// 图谱增强的可调上限：都刻意取小，保证「图谱补充候选」只补位、不喧宾夺主。
const (
	graphTermsPerSentence = 64   // 单句参与建图的词项上限（超长句封顶，避免 O(n^2) 爆炸）
	graphQueryTermLimit   = 32   // 查询侧词项上限
	graphExpandLimit      = 8    // 查询扩展纳入的图节点上限
	graphSeedLimit        = 3    // 参与「相关分块」计算的命中分块数
	graphRelatedLimit     = 6    // 相关分块补充候选上限
	graphBoostMax         = 0.25 // 图谱分对最终得分的最大贡献
	maxGraphCache         = 512  // 进程内图谱缓存条目上限，超限整体清空（简单有界）
)

// cooccurGraph 是启发式词项共现图（GraphRAG 的本地版本）。
type cooccurGraph struct {
	adj    map[string]map[string]float64 // 词项 -> 邻接词项 -> 共现次数
	freq   map[string]float64            // 词项出现次数（按句累计）
	chunks map[idgen.ID]*graphChunk      // 分块 -> 建图信息（用于回填候选 / 判断词项包含）
	order  []idgen.ID                    // 分块出现顺序（保证建图输出稳定）
}

// graphChunk 是图上的一个分块：去重词项集合 + 回填检索结果所需的元信息。
type graphChunk struct {
	terms   []string
	set     map[string]struct{}
	docID   idgen.ID
	content string
	index   int
}

// weightedTerm 是一个带权重的词项（查询扩展的结果元素）。
type weightedTerm struct {
	term   string
	weight float64
}

// relatedChunk 是一条图谱补充候选：分块 + 与命中分块的归一化相关度（0..1]。
type relatedChunk struct {
	c     candidate
	score float64
}

// buildCooccurGraph 纯函数：从分块构建词项共现图（无缓存，便于单测）。
// 逐句抽词项，句内两两记一次共现（对称、权重累加），并把分块词项集合记录下来。
func buildCooccurGraph(chunks []candidate) *cooccurGraph {
	g := &cooccurGraph{
		adj:    make(map[string]map[string]float64),
		freq:   make(map[string]float64),
		chunks: make(map[idgen.ID]*graphChunk, len(chunks)),
	}
	for _, c := range chunks {
		if c.chunkID == 0 {
			continue
		}
		sents := sentenceTerms(c.content)
		if len(sents) == 0 {
			continue
		}
		terms := make([]string, 0, 16)
		seen := make(map[string]struct{})
		for _, sent := range sents {
			for _, t := range sent {
				g.freq[t]++
			}
			for i := 0; i < len(sent); i++ {
				for j := i + 1; j < len(sent); j++ {
					addCooccur(g.adj, sent[i], sent[j])
				}
			}
			for _, t := range sent {
				if _, ok := seen[t]; !ok {
					seen[t] = struct{}{}
					terms = append(terms, t)
				}
			}
		}
		if len(terms) == 0 {
			continue
		}
		g.chunks[c.chunkID] = &graphChunk{terms: terms, set: seen, docID: c.docID, content: c.content, index: c.index}
		g.order = append(g.order, c.chunkID)
	}
	return g
}

// sentenceTerms 把分块内容切成句子并逐句抽词项；无句末标点时退化为整块。
func sentenceTerms(content string) [][]string {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}
	sents := ragtext.Sentences(content)
	if len(sents) == 0 {
		sents = []string{content}
	}
	out := make([][]string, 0, len(sents))
	for _, s := range sents {
		if ts := ragtext.Terms(s, graphTermsPerSentence); len(ts) > 0 {
			out = append(out, ts)
		}
	}
	return out
}

// addCooccur 记一次 a、b 共现：对称累加，自环忽略。
func addCooccur(adj map[string]map[string]float64, a, b string) {
	if a == b {
		return
	}
	if adj[a] == nil {
		adj[a] = make(map[string]float64)
	}
	if adj[b] == nil {
		adj[b] = make(map[string]float64)
	}
	adj[a][b]++
	adj[b][a]++
}

// empty 报告图是否可用于增强（无分块 / 无词项边即视为不可用）。
func (g *cooccurGraph) empty() bool {
	return g == nil || len(g.chunks) == 0 || len(g.adj) == 0
}

// termWeight 是词项的「枢纽程度」：它在图上的总共现权重（无邻接则为 0）。
func (g *cooccurGraph) termWeight(term string) float64 {
	var w float64
	for _, v := range g.adj[term] {
		w += v
	}
	return w
}

// expandTerms 是查询扩展的核心：对每个图节点累计它与查询词项的共现权重，
// 取权重最高、且不在原查询词项内的节点，至多 limit 个（权重降序、同权重按词项字典序，保证确定性）。
func expandTerms(g *cooccurGraph, terms []string, limit int) []weightedTerm {
	if g == nil || limit <= 0 || len(terms) == 0 {
		return nil
	}
	qset := make(map[string]struct{}, len(terms))
	for _, t := range terms {
		qset[t] = struct{}{}
	}
	score := make(map[string]float64)
	for _, t := range terms {
		for nb, w := range g.adj[t] {
			if _, ok := qset[nb]; ok {
				continue
			}
			score[nb] += w
		}
	}
	if len(score) == 0 {
		return nil
	}
	var maxScore float64
	for _, w := range score {
		if w > maxScore {
			maxScore = w
		}
	}
	out := make([]weightedTerm, 0, len(score))
	for t, w := range score {
		out = append(out, weightedTerm{term: t, weight: w / maxScore})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].weight != out[j].weight {
			return out[i].weight > out[j].weight
		}
		return out[i].term < out[j].term
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// expandQueryTerms 只返回查询扩展的词项（去重、限量）。
func expandQueryTerms(g *cooccurGraph, terms []string, limit int) []string {
	ws := expandTerms(g, terms, limit)
	if len(ws) == 0 {
		return nil
	}
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		out = append(out, w.term)
	}
	return out
}

// queryExpansionWeights 返回查询扩展词项及归一化权重（0..1]，供分块加成计算使用。
func queryExpansionWeights(g *cooccurGraph, terms []string, limit int) map[string]float64 {
	ws := expandTerms(g, terms, limit)
	if len(ws) == 0 {
		return nil
	}
	out := make(map[string]float64, len(ws))
	for _, w := range ws {
		out[w.term] = w.weight
	}
	return out
}

// expansionBoost 是分块因命中「查询扩展词项」而获得的图谱加成（0..graphBoostMax）。
func (g *cooccurGraph) expansionBoost(chunkID idgen.ID, expanded map[string]float64) float64 {
	if len(expanded) == 0 {
		return 0
	}
	gc := g.chunks[chunkID]
	if gc == nil {
		return 0
	}
	var sum float64
	for _, t := range gc.terms {
		if w, ok := expanded[t]; ok {
			sum += w
		}
	}
	if sum <= 0 {
		return 0
	}
	if sum > 1 {
		sum = 1
	}
	return graphBoostMax * sum
}

// graphRelatedChunks 从图中找出与种子（命中）分块共享「高权重词项」的其它分块。
// 相关度 = Σ（候选与种子共享词项的权重），词项权重 = 该词项在种子分块中的覆盖数 × 该词项在图上的总共现权重（枢纽程度）；
// 因此既共享更多、又越是枢纽词项的候选排得越前。返回按相关度降序、至多 limit 条，去重且不含种子自身；
// score 是相对最高相关度归一化到 (0..1] 的结果。
func graphRelatedChunks(g *cooccurGraph, seeds []candidate, limit int) []relatedChunk {
	if g == nil || limit <= 0 || len(seeds) == 0 {
		return nil
	}
	seedSet := make(map[idgen.ID]struct{}, len(seeds))
	seedTermCount := make(map[string]float64)
	for _, s := range seeds {
		seedSet[s.chunkID] = struct{}{}
		gc := g.chunks[s.chunkID]
		if gc == nil {
			continue
		}
		for _, t := range gc.terms {
			seedTermCount[t]++
		}
	}
	if len(seedTermCount) == 0 {
		return nil
	}
	type scoredChunk struct {
		c candidate
		w float64
	}
	var list []scoredChunk
	var maxW float64
	for _, id := range g.order {
		if _, ok := seedSet[id]; ok {
			continue
		}
		gc := g.chunks[id]
		if gc == nil {
			continue
		}
		var w float64
		for _, t := range gc.terms {
			if n, ok := seedTermCount[t]; ok {
				w += n * g.termWeight(t)
			}
		}
		if w <= 0 {
			continue
		}
		if w > maxW {
			maxW = w
		}
		list = append(list, scoredChunk{
			c: candidate{chunkID: id, docID: gc.docID, content: gc.content, index: gc.index},
			w: w,
		})
	}
	if len(list) == 0 {
		return nil
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].w != list[j].w {
			return list[i].w > list[j].w
		}
		return list[i].c.chunkID < list[j].c.chunkID
	})
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]relatedChunk, 0, len(list))
	for _, it := range list {
		out = append(out, relatedChunk{c: it.c, score: it.w / maxW})
	}
	return out
}

// rankChunksGraph 在图谱增强开启且图可用时，于常规（关键词 + 可选向量）分之上叠加图谱分：
//  1. 查询扩展：命中「图上与查询词项高相关」词项的分块获得加成；
//  2. 相关分块：与高命中分块共享枢纽词项的其它分块作为补充候选纳入排序（限量）。
//
// 图谱分封顶 graphBoostMax，并以 base + boost*(1-base) 融合——它只会「补位」不会「压过」强命中；
// 图不可用（nil / 空图）时与 rankChunksHybrid 完全等价，因此默认关闭图谱时检索结果不变。
func rankChunksGraph(question string, topK int, similarity float64, cands []candidate, qvec []float32, vecs map[idgen.ID][]float32, g *cooccurGraph) RetrieveResult {
	if g.empty() {
		return rankChunksHybrid(question, topK, similarity, cands, qvec, vecs)
	}
	if topK <= 0 {
		topK = 6
	}
	expanded := queryExpansionWeights(g, ragtext.Terms(question, graphQueryTermLimit), graphExpandLimit)

	type scored struct {
		c candidate
		s float64
	}
	list := make([]scored, 0, len(cands))
	for _, c := range cands {
		base := keywordVectorScore(question, c, qvec, vecs)
		boost := g.expansionBoost(c.chunkID, expanded)
		if base <= 0 && boost <= 0 {
			continue
		}
		s := base + boost*(1-base)
		if s <= 0 {
			continue
		}
		if similarity > 0 && s < similarity {
			continue
		}
		list = append(list, scored{c: c, s: s})
	}

	// 相关分块：取当前最高分的若干命中分块作种子，召回与它们共享枢纽词项的其它分块。
	if len(list) > 0 {
		seedSorted := make([]scored, len(list))
		copy(seedSorted, list)
		sort.SliceStable(seedSorted, func(i, j int) bool {
			if seedSorted[i].s != seedSorted[j].s {
				return seedSorted[i].s > seedSorted[j].s
			}
			return seedSorted[i].c.chunkID < seedSorted[j].c.chunkID
		})
		n := graphSeedLimit
		if n > len(seedSorted) {
			n = len(seedSorted)
		}
		seeds := make([]candidate, 0, n)
		for i := 0; i < n; i++ {
			seeds = append(seeds, seedSorted[i].c)
		}
		byID := make(map[idgen.ID]candidate, len(cands))
		for _, c := range cands {
			byID[c.chunkID] = c
		}
		seen := make(map[idgen.ID]bool, len(list))
		for _, it := range list {
			seen[it.c.chunkID] = true
		}
		for _, r := range graphRelatedChunks(g, seeds, graphRelatedLimit) {
			if seen[r.c.chunkID] {
				continue // 已在常规命中里，图谱加成已由查询扩展体现
			}
			orig, ok := byID[r.c.chunkID]
			if !ok {
				continue
			}
			base := keywordVectorScore(question, orig, qvec, vecs)
			boost := graphBoostMax * r.score
			s := base + boost*(1-base)
			if similarity > 0 && s < similarity {
				continue
			}
			seen[r.c.chunkID] = true
			list = append(list, scored{c: orig, s: s})
		}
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

// graphCache 是进程内共现图缓存。
//
// 为什么缓存而非落库：迁移「只增不改」且本轮不新增表；图是纯派生的启发式结构，按 dataset 在进程内缓存即可。
// 键含 dataset id 与内容哈希，内容一变（增删改分块）即缓存失效并重建。
type graphCache struct {
	mu   sync.Mutex
	data map[string]*cooccurGraph
}

var globalGraphCache = &graphCache{data: make(map[string]*cooccurGraph)}

// graphCacheKey 生成缓存键：dataset id + 分块内容哈希（分块 id + 内容，按传入顺序累积）+ 分块数。
func graphCacheKey(datasetID int64, chunks []candidate) string {
	h := fnv.New64a()
	var buf [8]byte
	for _, c := range chunks {
		binary.LittleEndian.PutUint64(buf[:], uint64(c.chunkID))
		_, _ = h.Write(buf[:])
		_, _ = h.Write([]byte(c.content))
		_, _ = h.Write([]byte{0})
	}
	return strconv.FormatInt(datasetID, 10) + "|" + strconv.FormatUint(h.Sum64(), 16) + "|" + strconv.Itoa(len(chunks))
}

func (c *graphCache) get(key string) (*cooccurGraph, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	g, ok := c.data[key]
	return g, ok
}

func (c *graphCache) put(key string, g *cooccurGraph) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.data) >= maxGraphCache {
		c.data = make(map[string]*cooccurGraph)
	}
	c.data[key] = g
}

// cachedGraph 按 dataset 分组建图并合并：每个 dataset 单独缓存（键含 dataset id 与内容哈希），
// 命中即复用；任一 dataset 内容变化只重建该 dataset。返回合并图，供多知识库联合检索使用。
func cachedGraph(cands []candidate) *cooccurGraph {
	if len(cands) == 0 {
		return nil
	}
	grouped := make(map[int64][]candidate)
	order := make([]int64, 0, 4)
	for _, c := range cands {
		if _, ok := grouped[c.datasetID]; !ok {
			order = append(order, c.datasetID)
		}
		grouped[c.datasetID] = append(grouped[c.datasetID], c)
	}
	parts := make([]*cooccurGraph, 0, len(order))
	for _, ds := range order {
		part := grouped[ds]
		key := graphCacheKey(ds, part)
		if g, ok := globalGraphCache.get(key); ok {
			parts = append(parts, g)
			continue
		}
		g := buildCooccurGraph(part)
		globalGraphCache.put(key, g)
		parts = append(parts, g)
	}
	return mergeGraphs(parts)
}

// mergeGraphs 合并多个 dataset 的图（词项 / 边权重相加，分块合并）。单图时原样返回。
func mergeGraphs(parts []*cooccurGraph) *cooccurGraph {
	if len(parts) == 0 {
		return nil
	}
	if len(parts) == 1 {
		return parts[0]
	}
	out := &cooccurGraph{
		adj:    make(map[string]map[string]float64),
		freq:   make(map[string]float64),
		chunks: make(map[idgen.ID]*graphChunk),
	}
	for _, g := range parts {
		if g == nil {
			continue
		}
		for t, nbs := range g.adj {
			dst := out.adj[t]
			if dst == nil {
				dst = make(map[string]float64)
				out.adj[t] = dst
			}
			for nb, w := range nbs {
				dst[nb] += w
			}
		}
		for t, f := range g.freq {
			out.freq[t] += f
		}
		for _, id := range g.order {
			if _, ok := out.chunks[id]; ok {
				continue
			}
			out.chunks[id] = g.chunks[id]
			out.order = append(out.order, id)
		}
	}
	return out
}
