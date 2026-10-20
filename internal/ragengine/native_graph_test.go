package ragengine

import (
	"context"
	"testing"
)

// 本文件的单测全部只构造内存分块，不依赖真实 DB / 外部模型。

func buildTestGraph(chunks []candidate) *cooccurGraph { return buildCooccurGraph(chunks) }

// containsChunkID 报告相关分块列表里是否含某分块 id。
func containsChunkID(list []relatedChunk, id int64) bool {
	for _, r := range list {
		if int64(r.c.chunkID) == id {
			return true
		}
	}
	return false
}

// sameChunks 按顺序比较两次检索结果的分块 id 与分数。
func sameChunks(a, b RetrieveResult) bool {
	if len(a.Chunks) != len(b.Chunks) || a.Total != b.Total {
		return false
	}
	for i := range a.Chunks {
		if a.Chunks[i].ID != b.Chunks[i].ID || a.Chunks[i].Score != b.Chunks[i].Score {
			return false
		}
	}
	return true
}

// TestBuildCooccurGraph 覆盖图构建：句内共现权重、对称性、词项频率、分块词项集合与空输入。
func TestBuildCooccurGraph(t *testing.T) {
	chunks := []candidate{
		{chunkID: 1, docID: 10, content: "苹果手机。苹果电脑。", index: 0},
		{chunkID: 2, docID: 11, content: "苹果手机电池。", index: 1},
	}
	g := buildTestGraph(chunks)
	if g.empty() {
		t.Fatal("graph should not be empty")
	}
	// 共现权重：苹果-手机 在「苹果手机」句里出现两次（两个分块各一次）
	if got := g.adj["苹果"]["手机"]; got != 2 {
		t.Fatalf("苹果-手机 weight = %v, want 2", got)
	}
	if got := g.adj["手机"]["苹果"]; got != 2 {
		t.Fatalf("edge should be symmetric, got %v", got)
	}
	if got := g.adj["苹果"]["电脑"]; got != 1 {
		t.Fatalf("苹果-电脑 weight = %v, want 1", got)
	}
	// 词项频率：苹果 出现在 3 个句子
	if got := g.freq["苹果"]; got != 3 {
		t.Fatalf("苹果 freq = %v, want 3", got)
	}
	c1 := g.chunks[1]
	if c1 == nil {
		t.Fatal("chunk 1 missing from graph")
	}
	if _, ok := c1.set["苹果"]; !ok {
		t.Fatalf("chunk1 terms = %v", c1.terms)
	}
	if _, ok := c1.set["电脑"]; !ok {
		t.Fatalf("chunk1 should contain 电脑, terms = %v", c1.terms)
	}
	if _, ok := c1.set["电池"]; ok {
		t.Fatalf("chunk1 should not contain 电池, terms = %v", c1.terms)
	}
	if c1.docID != 10 || c1.content != "苹果手机。苹果电脑。" || c1.index != 0 {
		t.Fatalf("chunk meta not recorded: %+v", c1)
	}
	// 空输入 / 纯空白内容 -> 空图
	if !buildTestGraph(nil).empty() {
		t.Fatal("nil chunks should give empty graph")
	}
	if !buildTestGraph([]candidate{{chunkID: 5, content: "   "}}).empty() {
		t.Fatal("blank content should give empty graph")
	}
}

// TestExpandQueryTerms 覆盖查询扩展：与查询词项的共现加权、去重、限量、排除原查询词。
func TestExpandQueryTerms(t *testing.T) {
	g := buildTestGraph([]candidate{
		{chunkID: 1, docID: 10, content: "苹果手机。苹果电脑。"},
		{chunkID: 2, docID: 11, content: "苹果手机电池。"},
	})
	if got := expandQueryTerms(nil, []string{"苹果"}, 4); got != nil {
		t.Fatalf("nil graph -> %v", got)
	}
	if got := expandQueryTerms(g, nil, 4); got != nil {
		t.Fatalf("no terms -> %v", got)
	}
	if got := expandQueryTerms(g, []string{"苹果"}, 0); got != nil {
		t.Fatalf("limit 0 -> %v", got)
	}
	got := expandQueryTerms(g, []string{"苹果"}, 8)
	seen := make(map[string]bool, len(got))
	for _, term := range got {
		if term == "苹果" {
			t.Fatalf("expansion must exclude query term: %v", got)
		}
		if seen[term] {
			t.Fatalf("duplicate term %q in %v", term, got)
		}
		seen[term] = true
	}
	if !seen["手机"] || !seen["果手"] {
		t.Fatalf("expected strongest neighbours 手机/果手 in %v", got)
	}
	// 限量
	if n := len(expandQueryTerms(g, []string{"苹果"}, 3)); n != 3 {
		t.Fatalf("limit 3 -> %d", n)
	}
	// 加权：共现最强的邻居归一化到 1，次强的为一半
	w := queryExpansionWeights(g, []string{"苹果"}, 8)
	if w["手机"] != 1 || w["果手"] != 1 {
		t.Fatalf("weights = %v", w)
	}
	if w["电池"] != 0.5 {
		t.Fatalf("电池 weight = %v, want 0.5", w["电池"])
	}
	// 查询词项去重：重复入参不改变结果
	if a, b := expandQueryTerms(g, []string{"苹果", "苹果"}, 8), expandQueryTerms(g, []string{"苹果"}, 8); len(a) != len(b) {
		t.Fatalf("duplicate query terms changed result: %v vs %v", a, b)
	}
}

// TestGraphRelatedChunks 覆盖相关分块召回：共享枢纽词项、去重、排除种子自身、限量与空输入。
func TestGraphRelatedChunks(t *testing.T) {
	g := buildTestGraph([]candidate{
		{chunkID: 1, docID: 10, content: "苹果手机。", index: 0},
		{chunkID: 2, docID: 10, content: "手机电池。", index: 1},
		{chunkID: 3, docID: 11, content: "完全无关的一段文字。", index: 2},
		{chunkID: 4, docID: 12, content: "苹果电脑。", index: 3},
	})
	seeds := []candidate{{chunkID: 1}}
	rel := graphRelatedChunks(g, seeds, 5)
	if len(rel) != 2 {
		t.Fatalf("related = %+v, want chunks 2 and 4", rel)
	}
	// 权重相同 -> 按分块 id 升序
	if rel[0].c.chunkID != 2 || rel[1].c.chunkID != 4 {
		t.Fatalf("order = %d,%d want 2,4", rel[0].c.chunkID, rel[1].c.chunkID)
	}
	for _, r := range rel {
		if r.score <= 0 || r.score > 1 {
			t.Fatalf("score out of (0,1]: %v", r.score)
		}
	}
	// 回填分块元信息
	if rel[0].c.docID != 10 || rel[0].c.content != "手机电池。" {
		t.Fatalf("candidate fields not backfilled: %+v", rel[0].c)
	}
	// 限量
	if l := graphRelatedChunks(g, seeds, 1); len(l) != 1 || l[0].c.chunkID != 2 {
		t.Fatalf("limit 1 -> %+v", l)
	}
	// 种子自身被排除
	multi := graphRelatedChunks(g, []candidate{{chunkID: 1}, {chunkID: 4}}, 5)
	if containsChunkID(multi, 1) || containsChunkID(multi, 4) {
		t.Fatalf("seeds must be excluded: %+v", multi)
	}
	if len(multi) != 1 || multi[0].c.chunkID != 2 {
		t.Fatalf("multi-seed related = %+v, want chunk 2", multi)
	}
	// 空输入
	if got := graphRelatedChunks(g, seeds, 0); got != nil {
		t.Fatalf("limit 0 -> %v", got)
	}
	if got := graphRelatedChunks(g, nil, 5); got != nil {
		t.Fatalf("no seeds -> %v", got)
	}
	if got := graphRelatedChunks(nil, seeds, 5); got != nil {
		t.Fatalf("nil graph -> %v", got)
	}
}

// TestRankChunksGraphNoGraphMatchesBase 覆盖「无图 / 空图 / 无扩展时不改变原有排序」。
func TestRankChunksGraphNoGraphMatchesBase(t *testing.T) {
	cands := []candidate{
		{chunkID: 1, docID: 10, content: "如何重置管理员密码：进入系统设置后点击重置。", index: 0},
		{chunkID: 2, docID: 11, content: "本节介绍数据库备份与恢复流程。", index: 1},
		{chunkID: 3, docID: 10, content: "管理员密码忘记时可以通过邮箱找回。", index: 2},
	}
	question := "如何重置管理员密码"
	base := rankChunksHybrid(question, 10, 0, cands, nil, nil)
	if len(base.Chunks) == 0 {
		t.Fatal("base should have hits to compare against")
	}
	if got := rankChunksGraph(question, 10, 0, cands, nil, nil, nil); !sameChunks(base, got) {
		t.Fatalf("nil graph should match base:\nbase=%+v\ngot =%+v", base.Chunks, got.Chunks)
	}
	emptyGraph := buildTestGraph([]candidate{{chunkID: 9, content: "   "}})
	if got := rankChunksGraph(question, 10, 0, cands, nil, nil, emptyGraph); !sameChunks(base, got) {
		t.Fatalf("empty graph should match base:\nbase=%+v\ngot =%+v", base.Chunks, got.Chunks)
	}
	// 查询与图无任何共现 -> 无扩展、无种子，排序不变（此处无命中，均为空）
	g := buildTestGraph(cands)
	unrelated := "量子纠缠的数学推导"
	b2 := rankChunksHybrid(unrelated, 10, 0, cands, nil, nil)
	if got := rankChunksGraph(unrelated, 10, 0, cands, nil, nil, g); !sameChunks(b2, got) {
		t.Fatalf("no-expansion case should match base:\nbase=%+v\ngot =%+v", b2.Chunks, got.Chunks)
	}
	// 空候选
	if got := rankChunksGraph(question, 10, 0, nil, nil, nil, nil); len(got.Chunks) != 0 {
		t.Fatalf("empty cands -> %+v", got.Chunks)
	}
}

// TestRankChunksGraphRecallsRelatedCandidate 覆盖图谱增强能召回常规打分漏掉的「相关分块」，
// 且图谱分封顶、不压过强命中；阈值 similarity 仍作用于图谱候选。
func TestRankChunksGraphRecallsRelatedCandidate(t *testing.T) {
	cands := []candidate{
		{chunkID: 1, docID: 10, content: "苹果手机。", index: 0},
		{chunkID: 2, docID: 10, content: "手机电池。", index: 1},
	}
	question := "苹果"
	base := rankChunksHybrid(question, 6, 0, cands, nil, nil)
	if len(base.Chunks) != 1 || base.Chunks[0].ID != "1" {
		t.Fatalf("base should hit only chunk 1: %+v", base.Chunks)
	}
	g := buildTestGraph(cands)
	got := rankChunksGraph(question, 6, 0, cands, nil, nil, g)
	if len(got.Chunks) != 2 {
		t.Fatalf("graph should recall chunk 2: %+v", got.Chunks)
	}
	if got.Chunks[0].ID != "1" {
		t.Fatalf("strong hit must stay first: %+v", got.Chunks)
	}
	var related *Chunk
	for i := range got.Chunks {
		if got.Chunks[i].ID == "2" {
			related = &got.Chunks[i]
		}
	}
	if related == nil {
		t.Fatalf("chunk 2 not recalled: %+v", got.Chunks)
	}
	if related.Score <= 0 || related.Score > graphBoostMax+1e-9 {
		t.Fatalf("related score %v out of (0, %v]", related.Score, graphBoostMax)
	}
	if !related.Enabled {
		t.Fatal("recalled chunk should be enabled")
	}
	// 阈值会把弱图谱候选挡掉，只剩强命中
	if strict := rankChunksGraph(question, 6, 0.9, cands, nil, nil, g); len(strict.Chunks) != 1 || strict.Chunks[0].ID != "1" {
		t.Fatalf("similarity threshold should drop weak graph candidate: %+v", strict.Chunks)
	}
}

// TestGraphCacheInvalidation 覆盖进程内图谱缓存：同内容命中、内容变化 / 换 dataset 失效、多 dataset 合并。
func TestGraphCacheInvalidation(t *testing.T) {
	resetGraphCache()
	cands := []candidate{{chunkID: 1, datasetID: 5, content: "苹果手机。"}}
	g1 := cachedGraph(cands)
	if g1 == nil || g1.empty() {
		t.Fatal("graph should be built")
	}
	if g2 := cachedGraph(cands); g2 != g1 {
		t.Fatal("same content should hit cache")
	}
	changed := []candidate{{chunkID: 1, datasetID: 5, content: "苹果电脑。"}}
	if g3 := cachedGraph(changed); g3 == g1 {
		t.Fatal("content change should invalidate cache")
	}
	otherDS := []candidate{{chunkID: 1, datasetID: 6, content: "苹果手机。"}}
	if g4 := cachedGraph(otherDS); g4 == g1 {
		t.Fatal("dataset id must be part of cache key")
	}
	merged := cachedGraph([]candidate{
		{chunkID: 1, datasetID: 5, content: "苹果手机。"},
		{chunkID: 2, datasetID: 6, content: "栗子电脑。"},
	})
	if len(merged.chunks) != 2 {
		t.Fatalf("merged graph chunks = %d, want 2", len(merged.chunks))
	}
}

// TestNativeGraphCapability 覆盖能力自报：默认关闭为 false，开启为 true。
func TestNativeGraphCapability(t *testing.T) {
	ctx := context.Background()
	if NewNative(Config{}).Capabilities(ctx).GraphRAG {
		t.Fatal("GraphRAG should be off by default")
	}
	if !NewNative(Config{GraphRAG: true}).Capabilities(ctx).GraphRAG {
		t.Fatal("GraphRAG should be on when enabled")
	}
}

// TestParseBoolEnv 覆盖开关环境变量解析。
func TestParseBoolEnv(t *testing.T) {
	for _, s := range []string{"1", "true", "TRUE", "yes", " on "} {
		if !parseBoolEnv(s) {
			t.Fatalf("%q should be true", s)
		}
	}
	for _, s := range []string{"", "0", "false", "no", "off", "2"} {
		if parseBoolEnv(s) {
			t.Fatalf("%q should be false", s)
		}
	}
}

// resetGraphCache 清空进程内图谱缓存，保证用例之间互不影响。
func resetGraphCache() { globalGraphCache = &graphCache{data: make(map[string]*cooccurGraph)} }
