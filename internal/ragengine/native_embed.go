package ragengine

import (
	"context"
	"hash/fnv"
	"strconv"
	"sync"

	"nextrag--git/pkg/idgen"
)

// Embedder 是可选的文本向量化客户端（OpenAI 兼容 /embeddings）。
// 由控制面经 ragengine.Config.Embedder 注入，ragllm.Client 已满足该接口。
// 未注入或调用失败时，native 引擎一律降级为纯关键词检索，绝不向调用方抛错。
type Embedder interface {
	Embed(ctx context.Context, inputs []string) ([][]float32, error)
}

// maxVecCache 是进程内向量缓存的上限条目数，超限后整体清空（简单有界，避免无界增长）。
const maxVecCache = 8192

// vecCache 是进程内 embedding 缓存。
//
// 为什么不落库：表 biz_rag_engine_chunk 没有向量列，而迁移「只增不改 / 不改表结构」——
// 加列要新迁移且会动表结构，超出本次最小改动约束。因此向量不持久化，改为在引擎进程内按
// 「模型 + 内容哈希」缓存，命中即复用；未命中则在检索期实时计算。无 embedding 配置时该缓存不被使用。
type vecCache struct {
	mu   sync.Mutex
	data map[string][]float32
}

var globalVecCache = &vecCache{data: make(map[string][]float32)}

// vecKey 生成缓存键：模型标识 + 内容哈希 + 内容长度（降低碰撞概率）。
func vecKey(model, content string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(content))
	return model + "|" + strconv.FormatUint(h.Sum64(), 16) + "|" + strconv.Itoa(len(content))
}

func (c *vecCache) get(key string) ([]float32, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.data[key]
	return v, ok
}

func (c *vecCache) put(key string, v []float32) {
	if len(v) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.data) >= maxVecCache {
		c.data = make(map[string][]float32)
	}
	c.data[key] = v
}

// embedForRetrieve 用注入的 Embedder 计算 query 向量与各候选分块向量，供混合检索融合打分。
// 未配置 embedding 或任一环节失败（含超时）都返回 (nil, nil)，由调用方降级为纯关键词，绝不抛错。
func (n *Native) embedForRetrieve(ctx context.Context, question string, cands []candidate) ([]float32, map[idgen.ID][]float32) {
	if n.cfg.Embedder == nil {
		return nil, nil
	}
	qvecs, err := n.cfg.Embedder.Embed(ctx, []string{question})
	if err != nil || len(qvecs) == 0 || len(qvecs[0]) == 0 {
		return nil, nil
	}
	qvec := qvecs[0]

	model := n.cfg.EmbeddingModel
	vecs := make(map[idgen.ID][]float32, len(cands))
	miss := make([]candidate, 0, len(cands))
	for _, c := range cands {
		if v, ok := globalVecCache.get(vecKey(model, c.content)); ok && len(v) == len(qvec) {
			vecs[c.chunkID] = v
			continue
		}
		miss = append(miss, c)
	}
	if len(miss) > 0 {
		inputs := make([]string, len(miss))
		for i, c := range miss {
			inputs[i] = c.content
		}
		cvs, cerr := n.cfg.Embedder.Embed(ctx, inputs)
		if cerr != nil || len(cvs) != len(miss) {
			return nil, nil // 批量向量失败 -> 整体纯关键词降级
		}
		for i, c := range miss {
			if len(cvs[i]) == 0 || len(cvs[i]) != len(qvec) {
				continue
			}
			vecs[c.chunkID] = cvs[i]
			globalVecCache.put(vecKey(model, c.content), cvs[i])
		}
	}
	if len(vecs) == 0 {
		return nil, nil
	}
	return qvec, vecs
}
