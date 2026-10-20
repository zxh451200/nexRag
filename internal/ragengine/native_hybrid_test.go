package ragengine

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"nextrag--git/internal/ragllm"
	"nextrag--git/pkg/idgen"
)

// fakeEmbedder 是测试用的内存 embedding：按文本查表返回向量（未命中给零向量），可开关失败。
// 完全不依赖真实 DB 或外部模型。
type fakeEmbedder struct {
	dim        int
	fail       bool // 所有调用都失败
	failBatch  bool // 仅批量（len>1）调用失败
	chunkCalls int  // 批量调用收到的条目数（用于验证缓存命中）
	vecFor     map[string][]float32
}

func (f *fakeEmbedder) Embed(_ context.Context, inputs []string) ([][]float32, error) {
	if f.fail || (f.failBatch && len(inputs) > 1) {
		return nil, errors.New("embedding upstream down")
	}
	out := make([][]float32, len(inputs))
	for i, s := range inputs {
		if len(inputs) > 1 {
			f.chunkCalls++
		}
		if v, ok := f.vecFor[s]; ok {
			out[i] = v
			continue
		}
		out[i] = make([]float32, f.dim)
	}
	return out, nil
}

// ragllm.Client 必须满足 Embedder 接口（控制面用它做生产注入）。
var _ Embedder = (*ragllm.Client)(nil)

// resetVecCache 清空进程内向量缓存，保证用例之间互不影响。
func resetVecCache() { globalVecCache = &vecCache{data: make(map[string][]float32)} }

func TestCosine(t *testing.T) {
	if got := cosine(nil, []float32{1, 0}); got != 0 {
		t.Fatalf("nil -> %v", got)
	}
	if got := cosine([]float32{1, 0}, []float32{1, 0, 0}); got != 0 {
		t.Fatalf("dim mismatch -> %v", got)
	}
	if got := cosine([]float32{0, 0}, []float32{1, 1}); got != 0 {
		t.Fatalf("zero vector -> %v", got)
	}
	if got := cosine([]float32{1, 0}, []float32{1, 0}); math.Abs(got-1) > 1e-9 {
		t.Fatalf("identical -> %v", got)
	}
	if got := cosine([]float32{1, 0}, []float32{0, 1}); got != 0 {
		t.Fatalf("orthogonal -> %v", got)
	}
	if got := cosine([]float32{1, 0}, []float32{-1, 0}); got != 0 {
		t.Fatalf("opposite should clamp to 0, got %v", got)
	}
}

func TestVectorWeightAndFuse(t *testing.T) {
	if w := vectorWeightOf(candidate{}); w != defaultVectorWeight {
		t.Fatalf("default weight = %v, want %v", w, defaultVectorWeight)
	}
	if w := vectorWeightOf(candidate{vectorWeight: 0.2}); w != 0.2 {
		t.Fatalf("override weight = %v", w)
	}
	if w := vectorWeightOf(candidate{vectorWeight: 1.5}); w != 1 {
		t.Fatalf("clamp weight = %v", w)
	}
	if got := fuseScore(0, 1, 0.7); math.Abs(got-0.7) > 1e-9 {
		t.Fatalf("fuse key=0 vec=1 -> %v", got)
	}
	if got := fuseScore(1, 0, 0.7); math.Abs(got-0.3) > 1e-9 {
		t.Fatalf("fuse key=1 vec=0 -> %v", got)
	}
}

// TestRankChunksHybridFusionAndDegrade 覆盖：融合排序正确、无向量时降级为纯关键词、权重覆盖生效。
func TestRankChunksHybridFusionAndDegrade(t *testing.T) {
	question := "如何重置管理员密码"
	cands := []candidate{
		{chunkID: 1, docID: 100, content: "如何重置管理员密码：进入系统设置后点击重置。", index: 0},
		{chunkID: 2, docID: 101, content: "账号口令忘记时的找回办法说明。", index: 1},
	}
	// 关键词上第 1 条整句命中（约 1.0），第 2 条为 0；向量上第 2 条与问题完全一致。
	qvec := []float32{1, 0}
	vecs := map[idgen.ID][]float32{
		1: {0.2, 0.98}, // 余弦约 0.2
		2: {1, 0},      // 余弦 1
	}
	// 默认权重 0.7：第 2 条 0.7*1 = 0.70 > 第 1 条 0.7*0.2 + 0.3*1 = 0.44 -> 向量把第 2 条顶到第一。
	hybrid := rankChunksHybrid(question, 10, 0, cands, qvec, vecs)
	if len(hybrid.Chunks) != 2 || hybrid.Chunks[0].ID != "2" {
		t.Fatalf("hybrid ranking = %+v", hybrid.Chunks)
	}
	// 无向量（未配 embedding / 调用失败）-> 退化为纯关键词，关键词为 0 的第 2 条被淘汰。
	fallback := rankChunksHybrid(question, 10, 0, cands, nil, nil)
	if len(fallback.Chunks) != 1 || fallback.Chunks[0].ID != "1" {
		t.Fatalf("keyword fallback = %+v", fallback.Chunks)
	}
	// Dataset.VectorWeight 覆盖：把第 1 条向量权重降到 0.1 -> 关键词主导 -> 第 1 条重回第一。
	overriddenCands := []candidate{cands[0], cands[1]}
	overriddenCands[0].vectorWeight = 0.1
	overridden := rankChunksHybrid(question, 10, 0, overriddenCands, qvec, vecs)
	if len(overridden.Chunks) != 2 || overridden.Chunks[0].ID != "1" {
		t.Fatalf("weight override ranking = %+v", overridden.Chunks)
	}
}

// TestRankChunksHybridMatchesKeywordWhenNoVectors 确认降级口径与纯关键词完全一致。
func TestRankChunksHybridMatchesKeywordWhenNoVectors(t *testing.T) {
	question := "如何重置管理员密码"
	cands := []candidate{
		{chunkID: 1, docID: 100, content: "如何重置管理员密码：进入系统设置后点击重置。", index: 0},
		{chunkID: 3, docID: 100, content: "管理员密码忘记时可以通过邮箱找回。", index: 2},
		{chunkID: 2, docID: 101, content: "本节介绍数据库备份与恢复流程。", index: 1},
	}
	got := rankChunksHybrid(question, 10, 0, cands, nil, nil)
	want := rankChunks(question, 10, 0, cands)
	if got.Total != want.Total || len(got.Chunks) != len(want.Chunks) {
		t.Fatalf("hybrid fallback %+v != keyword %+v", got, want)
	}
	for i := range want.Chunks {
		if got.Chunks[i].ID != want.Chunks[i].ID || got.Chunks[i].Score != want.Chunks[i].Score {
			t.Fatalf("chunk %d differs: %+v vs %+v", i, got.Chunks[i], want.Chunks[i])
		}
	}
}

// TestRankChunksHybridKeywordHit 覆盖纯关键词命中路径。
func TestRankChunksHybridKeywordHit(t *testing.T) {
	cands := []candidate{
		{chunkID: 1, docID: 1, content: "如何重置管理员密码：进入系统设置。", index: 0},
		{chunkID: 2, docID: 2, content: "与问题完全无关的一段话。", index: 1},
	}
	res := rankChunksHybrid("如何重置管理员密码", 5, 0, cands, nil, nil)
	if len(res.Chunks) != 1 || res.Chunks[0].ID != "1" || res.Chunks[0].Score < 0.9 {
		t.Fatalf("keyword hit = %+v", res.Chunks)
	}
}

// TestEmbedForRetrieveCachesChunkVectors 覆盖检索期实时算向量 + 进程内缓存命中。
func TestEmbedForRetrieveCachesChunkVectors(t *testing.T) {
	resetVecCache()
	f := &fakeEmbedder{dim: 2, vecFor: map[string][]float32{
		"q": {1, 0}, "c1": {0, 1}, "c2": {1, 0},
	}}
	n := NewNative(Config{Embedder: f, EmbeddingModel: "bge-test"})
	cands := []candidate{{chunkID: 1, content: "c1"}, {chunkID: 2, content: "c2"}}
	q, vs := n.embedForRetrieve(context.Background(), "q", cands)
	if len(q) != 2 || len(vs) != 2 {
		t.Fatalf("q=%v vs=%v", q, vs)
	}
	if cosine(q, vs[1]) != 0 || cosine(q, vs[2]) != 1 {
		t.Fatalf("chunk vectors wrong: %v %v", vs[1], vs[2])
	}
	before := f.chunkCalls
	_, vs2 := n.embedForRetrieve(context.Background(), "q", cands)
	if len(vs2) != 2 || f.chunkCalls != before {
		t.Fatalf("second call should hit cache: len=%d calls %d -> %d", len(vs2), before, f.chunkCalls)
	}
}

// TestEmbedForRetrieveDegradesWithoutError 覆盖：未配置 / 调用失败时一律返回 nil（降级为纯关键词），绝不抛错。
func TestEmbedForRetrieveDegradesWithoutError(t *testing.T) {
	ctx := context.Background()
	cands := []candidate{{chunkID: 1, content: "c1"}, {chunkID: 2, content: "c2"}}
	// 未注入 embedding。
	if q, vs := NewNative(Config{}).embedForRetrieve(ctx, "q", cands); q != nil || vs != nil {
		t.Fatalf("nil embedder should degrade: q=%v vs=%v", q, vs)
	}
	// 全部调用失败。
	resetVecCache()
	failed := NewNative(Config{Embedder: &fakeEmbedder{dim: 2, fail: true}, EmbeddingModel: "m"})
	if q, vs := failed.embedForRetrieve(ctx, "q", cands); q != nil || vs != nil {
		t.Fatalf("failed embedder should degrade: q=%v vs=%v", q, vs)
	}
	// query 成功但批量分块调用失败。
	resetVecCache()
	f := &fakeEmbedder{dim: 2, failBatch: true, vecFor: map[string][]float32{"q": {1, 0}}}
	n := NewNative(Config{Embedder: f, EmbeddingModel: "m"})
	if q, vs := n.embedForRetrieve(ctx, "q", cands); q != nil || vs != nil {
		t.Fatalf("batch failure should degrade: q=%v vs=%v", q, vs)
	}
}

// TestEmbedForRetrieveViaHTTPEmbeddingService 用 httptest 假 /embeddings 服务验证与真实 OpenAI 兼容客户端的对接。
func TestEmbedForRetrieveViaHTTPEmbeddingService(t *testing.T) {
	resetVecCache()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		type item struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		out := struct {
			Data []item `json:"data"`
		}{}
		for i, s := range body.Input {
			v := []float32{1, 0}
			if s == "second" {
				v = []float32{0, 1}
			}
			out.Data = append(out.Data, item{Index: i, Embedding: v})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	client := ragllm.New(ragllm.Config{BaseURL: srv.URL, Model: "fake", APIKey: "k"})
	n := NewNative(Config{Embedder: client, EmbeddingModel: "fake"})
	cands := []candidate{{chunkID: 1, content: "first"}, {chunkID: 2, content: "second"}}
	q, vs := n.embedForRetrieve(context.Background(), "first", cands)
	if len(q) != 2 || q[0] != 1 {
		t.Fatalf("query vector = %v", q)
	}
	if len(vs) != 2 {
		t.Fatalf("chunk vectors = %v", vs)
	}
	if cosine(q, vs[1]) < 0.99 || cosine(q, vs[2]) > 0.01 {
		t.Fatalf("unexpected chunk similarities: %v %v", vs[1], vs[2])
	}
}
