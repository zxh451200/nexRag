package ragpipeline

import (
	"errors"
	"strings"
	"testing"
)

func TestExcerpt(t *testing.T) {
	cites := []Citation{
		{ChunkID: "c1", Content: "如何重置管理员密码：进入系统设置，点击重置密码即可。本节介绍其它内容。"},
		{ChunkID: "c2", Content: "数据库备份流程：先停止写入，再执行备份脚本。"},
	}
	got := excerpt("如何重置管理员密码", cites, 4, 600)
	if !strings.Contains(got, "如何重置管理员密码") {
		t.Fatalf("excerpt should pick the relevant sentence, got: %q", got)
	}
	if !strings.Contains(got, "[1]") {
		t.Fatalf("excerpt should carry citation refs, got: %q", got)
	}
	// 无关问题：应退化为「最长句」而不是空。
	if s := excerpt("完全无关的外星飞船", cites, 4, 600); s == "" {
		t.Fatal("no-overlap excerpt should still fall back to a sentence")
	}
	if s := excerpt("问题", nil, 4, 600); s != "" {
		t.Fatalf("no citations -> empty, got %q", s)
	}
	// 句数上限
	if n := strings.Count(excerpt("重置密码 备份", cites, 1, 600), "- ["); n != 1 {
		t.Fatalf("maxSentences=1 should yield 1 line, got %d", n)
	}
	// 长度上限：很小的 maxRunes 也只收一条，不会超。
	if s := excerpt("重置密码", cites, 4, 5); strings.Count(s, "- [") > 1 {
		t.Fatalf("maxRunes should cap output, got %q", s)
	}
}

func TestExtractiveText(t *testing.T) {
	cites := []Citation{{ChunkID: "c1", Content: "如何重置管理员密码：进入系统设置。"}}
	text := extractiveText("如何重置管理员密码", cites)
	if !strings.Contains(text, "未接入大模型") || !strings.Contains(text, "如何重置管理员密码") {
		t.Fatalf("extractive text = %q", text)
	}
	if !strings.Contains(noEvidenceText, "未在知识库中找到") {
		t.Fatalf("noEvidenceText = %q", noEvidenceText)
	}
}

func TestEmitStreamsThenReturns(t *testing.T) {
	var got []string
	ans, err := emit("你好，世界。", ModeNoEvidence, nil, func(s string) error {
		got = append(got, s)
		return nil
	})
	if err != nil {
		t.Fatalf("emit err = %v", err)
	}
	if strings.Join(got, "") != ans.Content || ans.Content != "你好，世界。" {
		t.Fatalf("streamed %q vs content %q", strings.Join(got, ""), ans.Content)
	}
	if ans.Mode != ModeNoEvidence {
		t.Fatalf("mode = %q", ans.Mode)
	}
	// onDelta 报错时如实返回，并带上已生成的完整内容。
	boom := errors.New("boom")
	a2, err2 := emit("abc", ModeLLM, nil, func(string) error { return boom })
	if !errors.Is(err2, boom) || a2.Content != "abc" {
		t.Fatalf("emit error path: %v / %+v", err2, a2)
	}
}

func TestSplitForStream(t *testing.T) {
	parts := splitForStream(strings.Repeat("字", 50))
	if len(parts) != 3 {
		t.Fatalf("50 runes / 24 -> %d parts", len(parts))
	}
	if joined := strings.Join(parts, ""); joined != strings.Repeat("字", 50) {
		t.Fatal("split should preserve text")
	}
	if len(splitForStream("")) != 0 {
		t.Fatal("empty -> no parts")
	}
}
