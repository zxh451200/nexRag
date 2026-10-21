package ragengine

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestConfigDefaultKindIsNative(t *testing.T) {
	if k := (Config{}).Normalize().Kind; k != "native" {
		t.Fatalf("default kind = %q, want native", k)
	}
	eng, err := New(Config{})
	if err != nil {
		t.Fatalf("New(Config{}) err = %v", err)
	}
	if eng.Name() != "native" {
		t.Fatalf("engine name = %q, want native", eng.Name())
	}
	if !(Config{}).Enabled() {
		t.Fatal("native config should be enabled")
	}
}

func TestNativeCapabilities(t *testing.T) {
	n := NewNative(Config{})
	if n.Name() != "native" {
		t.Fatalf("name = %q", n.Name())
	}
	// 未注入 embedding：HybridSearch 必须如实为 false（检索会降级为纯关键词）。
	plain := n.Capabilities(context.Background())
	if plain.HybridSearch || !plain.Rerank || !plain.ChunkEdit || !plain.Multimodal {
		t.Fatalf("plain caps = %+v", plain)
	}
	// 注入可用 embedding 后 HybridSearch 才为 true；Multimodal（表格抽取）已支持，始终为 true。
	withEmb := NewNative(Config{Embedder: &fakeEmbedder{dim: 4}}).Capabilities(context.Background())
	if !withEmb.HybridSearch || !withEmb.Rerank || !withEmb.ChunkEdit || !withEmb.Multimodal {
		t.Fatalf("embedding caps = %+v", withEmb)
	}
}

func TestNativeDisabledWithoutDB(t *testing.T) {
	n := NewNative(Config{})
	ctx := context.Background()
	if _, err := n.UpsertDataset(ctx, Dataset{Name: "x"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("UpsertDataset err = %v", err)
	}
	if err := n.DeleteDataset(ctx, "1"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("DeleteDataset err = %v", err)
	}
	if _, err := n.Ingest(ctx, IngestRequest{DatasetID: "1", Data: []byte("hi")}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("Ingest err = %v", err)
	}
	if _, err := n.Retrieve(ctx, RetrieveQuery{DatasetIDs: []string{"1"}, Question: "q"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("Retrieve err = %v", err)
	}
	if _, err := n.ListChunks(ctx, "1", "2"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("ListChunks err = %v", err)
	}
}

func TestToText(t *testing.T) {
	if got := toText(nil); got != "" {
		t.Fatalf("nil -> %q", got)
	}
	got := toText([]byte("hello\x00world\n\n 再次\t测试 "))
	if want := "hello world 再次 测试"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSplitText(t *testing.T) {
	if got := splitText("   \n  ", 100); len(got) != 0 {
		t.Fatalf("blank -> %v", got)
	}
	// 短句会被打包进同一块（未超过 limit）。
	if parts := splitText("第一句。第二句！第三句？", 100); len(parts) != 1 {
		t.Fatalf("short sentences should pack into one chunk, got %v", parts)
	}
	// 每句都超过 limit 时按句边界切分，且不丢内容。
	longSent := strings.Repeat("甲", 150) + "。"
	if segs := splitText(strings.Repeat(longSent, 3), 100); len(segs) != 3 {
		t.Fatalf("long sentences -> %v", segs)
	}
	// tokenNum=100 -> limit=200 runes，450 字应切成 3 块（200/200/50）。
	long := splitText(strings.Repeat("字", 450), 100)
	if len(long) != 3 {
		t.Fatalf("long -> %d parts", len(long))
	}
	for _, p := range long {
		if n := len([]rune(p)); n > 200 {
			t.Fatalf("part too long: %d", n)
		}
	}
	// tokenNum 极小 -> limit 取下限 64。
	hard := splitText(strings.Repeat("测", 500), 1)
	if len(hard) != 8 {
		t.Fatalf("hard split -> %d parts", len(hard))
	}
	// 无句末标点的整段也应被切分而不是丢弃。
	if len(splitText(strings.Repeat("a", 1000), 10)) == 0 {
		t.Fatal("no parts for unpunctuated text")
	}
}

func TestScoreText(t *testing.T) {
	if scoreText("", "任意内容") != 0 {
		t.Fatal("empty question should score 0")
	}
	if scoreText("管理员密码", "与问题完全无关的一段话") != 0 {
		t.Fatal("unrelated should score 0")
	}
	full := scoreText("如何重置管理员密码", "如何重置管理员密码：进入系统设置即可。")
	partial := scoreText("如何重置管理员密码", "管理员密码忘记时可以找回。")
	if full <= partial {
		t.Fatalf("full(%v) should beat partial(%v)", full, partial)
	}
	if full < 0.9 {
		t.Fatalf("exact phrase should get >= 0.9, got %v", full)
	}
}

func TestRankChunks(t *testing.T) {
	question := "如何重置管理员密码"
	cands := []candidate{
		{chunkID: 1, docID: 100, content: "如何重置管理员密码：进入系统设置后点击重置。", index: 0},
		{chunkID: 2, docID: 101, content: "本节介绍数据库备份与恢复流程。", index: 1},
		{chunkID: 3, docID: 100, content: "管理员密码忘记时可以通过邮箱找回。", index: 2},
	}

	res := rankChunks(question, 10, 0, cands)
	if res.Total != 2 || len(res.Chunks) != 2 {
		t.Fatalf("total=%d chunks=%d", res.Total, len(res.Chunks))
	}
	if res.Chunks[0].ID != "1" || res.Chunks[0].DocumentID != "100" {
		t.Fatalf("top hit = %+v", res.Chunks[0])
	}
	if !res.Chunks[0].Enabled {
		t.Fatal("hits should be enabled")
	}

	// TopK 截断：Total 仍是截断前的命中数。
	top1 := rankChunks(question, 1, 0, cands)
	if top1.Total != 2 || len(top1.Chunks) != 1 {
		t.Fatalf("topk total=%d chunks=%d", top1.Total, len(top1.Chunks))
	}

	// 阈值过滤：只留整句命中（0.9）那条。
	strict := rankChunks(question, 10, 0.9, cands)
	if len(strict.Chunks) != 1 || strict.Chunks[0].ID != "1" {
		t.Fatalf("strict -> %+v", strict.Chunks)
	}

	// 无候选 / 全不相关 -> 空结果。
	if r := rankChunks(question, 5, 0, nil); len(r.Chunks) != 0 || r.Total != 0 {
		t.Fatalf("empty -> %+v", r)
	}
	if r := rankChunks(question, 5, 0, []candidate{{chunkID: 9, docID: 9, content: "与问题完全无关的一段话"}}); len(r.Chunks) != 0 {
		t.Fatalf("irrelevant -> %+v", r.Chunks)
	}
}
