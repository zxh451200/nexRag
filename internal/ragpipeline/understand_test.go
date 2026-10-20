package ragpipeline

import (
	"context"
	"errors"
	"strings"
	"testing"

	"nextrag--git/internal/ragllm"
)

func TestUnderstandIntent(t *testing.T) {
	cases := []struct{ q, want string }{
		{"你好", IntentSmalltalk},
		{"您好！", IntentSmalltalk},
		{"谢谢", IntentSmalltalk},
		{"再见", IntentSmalltalk},
		{"嗯嗯", IntentSmalltalk},
		{"你好，请问如何重置管理员密码", IntentKnowledge}, // 含问候词但太长 -> 知识问答
		{"如何重置管理员密码", IntentKnowledge},
		{"数据库备份流程是什么", IntentKnowledge},
		{"帮我写代码", IntentUnsupported},
		{"翻译一下这段文字", IntentUnsupported},
		{"请翻译这篇文章", IntentUnsupported},
		{"写一首诗", IntentUnsupported},
	}
	for _, tc := range cases {
		if got := Understand(tc.q, nil).Intent; got != tc.want {
			t.Errorf("Understand(%q).Intent = %q, want %q", tc.q, got, tc.want)
		}
	}
}

func TestUnderstandRewrite(t *testing.T) {
	hist := []ragllm.Message{
		{Role: "user", Content: "如何重置管理员密码"},
		{Role: "assistant", Content: "进入系统设置即可重置。"},
	}
	u := Understand("它需要多久生效", hist)
	if u.Intent != IntentKnowledge {
		t.Fatalf("intent = %q", u.Intent)
	}
	if !strings.Contains(u.Rewritten, "重置管理员密码") || !strings.Contains(u.Rewritten, "它需要多久生效") {
		t.Fatalf("rewritten = %q, want previous topic merged in", u.Rewritten)
	}
	// 无指代：等于原问句。
	if got := Understand("数据库备份流程", hist).Rewritten; got != "数据库备份流程" {
		t.Fatalf("no-pronoun rewritten = %q", got)
	}
	// 有指代但无历史：等于原问句。
	if got := Understand("它是什么意思", nil).Rewritten; got != "它是什么意思" {
		t.Fatalf("no-history rewritten = %q", got)
	}
}

func TestUnderstandSubQueries(t *testing.T) {
	u := Understand("如何重置密码并且如何备份数据库？", nil)
	if len(u.SubQueries) != 2 {
		t.Fatalf("subQueries = %v, want 2", u.SubQueries)
	}
	if got := Understand("如何重置密码", nil).SubQueries; len(got) != 0 {
		t.Fatalf("single question should have no subqueries, got %v", got)
	}
	if got := Understand("第一步做什么？第二步做什么？", nil).SubQueries; len(got) != 2 {
		t.Fatalf("multi-? subQueries = %v, want 2", got)
	}
}

func TestUnderstandingSearchQueries(t *testing.T) {
	u := Understanding{
		Rewritten:  "重置管理员密码",
		HyDE:       "重置 密码 管理员",
		SubQueries: []string{"重置管理员密码", "备份数据", "恢复数据"},
	}
	got := u.SearchQueries()
	if len(got) != 3 {
		t.Fatalf("SearchQueries = %v, want 3 items", got)
	}
	if got[0] != "重置管理员密码" || got[1] != "重置 密码 管理员" {
		t.Fatalf("SearchQueries order = %v", got)
	}
	seen := map[string]bool{}
	for _, q := range got {
		k := matchKey(q)
		if seen[k] {
			t.Fatalf("duplicate query %q in %v", q, got)
		}
		seen[k] = true
	}
	// 上限：多于 3 条时只取前 3 条。
	cap3 := Understanding{Rewritten: "甲", HyDE: "乙", SubQueries: []string{"丙", "丁", "戊"}}
	if n := len(cap3.SearchQueries()); n != 3 {
		t.Fatalf("SearchQueries cap = %d, want 3", n)
	}
	// 空理解：无查询。
	if n := len(Understanding{}.SearchQueries()); n != 0 {
		t.Fatalf("empty understanding -> %d queries", n)
	}
}

func TestUnderstandKeywordsAndHyDE(t *testing.T) {
	u := Understand("如何重置管理员密码", nil)
	if len(u.Keywords) == 0 {
		t.Fatal("keywords should not be empty")
	}
	for _, k := range u.Keywords {
		if k == "如何" {
			t.Fatalf("stop word 如何 should be dropped: %v", u.Keywords)
		}
	}
	if u.HyDE == "" || !strings.Contains(u.HyDE, "重置") {
		t.Fatalf("hyde = %q", u.HyDE)
	}
}

func TestConfidence(t *testing.T) {
	cites := []Citation{{ChunkID: "c1", Content: "如何重置管理员密码：进入系统设置，点击重置密码即可。"}}
	if got := Confidence("如何重置管理员密码", cites); got < 0.5 {
		t.Fatalf("confidence = %v, want >= 0.5", got)
	}
	if got := Confidence("完全无关的话题", cites); got != 0 {
		t.Fatalf("unrelated confidence = %v, want 0", got)
	}
	if got := Confidence("重置密码", nil); got != 0 {
		t.Fatalf("nil citations confidence = %v, want 0", got)
	}
	if got := Confidence("", cites); got != 0 {
		t.Fatalf("empty question confidence = %v, want 0", got)
	}
}

func TestFaithfulness(t *testing.T) {
	cites := []Citation{{ChunkID: "c1", Content: "重置管理员密码需要进入系统设置完成操作。"}}
	if got := Faithfulness("重置管理员密码需要进入系统设置。", cites); got < 0.5 {
		t.Fatalf("faithful answer = %v, want >= 0.5", got)
	}
	if got := Faithfulness("今天股市大涨，建议买入科技股。", cites); got > 0.2 {
		t.Fatalf("unfaithful answer = %v, want <= 0.2", got)
	}
	if got := Faithfulness("", cites); got != 0 {
		t.Fatalf("empty answer faithfulness = %v, want 0", got)
	}
	if got := Faithfulness("有内容", nil); got != 0 {
		t.Fatalf("no citations faithfulness = %v, want 0", got)
	}
}

func TestStreamIntentShortcuts(t *testing.T) {
	var got []string
	ans, err := Stream(context.Background(), Deps{}, Request{Question: "你好"}, func(s string) error {
		got = append(got, s)
		return nil
	})
	if err != nil {
		t.Fatalf("smalltalk stream err = %v", err)
	}
	if ans.Mode != ModeSmalltalk || ans.Intent != IntentSmalltalk {
		t.Fatalf("smalltalk answer = %+v", ans)
	}
	if len(ans.Citations) != 0 {
		t.Fatalf("smalltalk should not retrieve, got %d citations", len(ans.Citations))
	}
	if strings.Join(got, "") != ans.Content {
		t.Fatalf("streamed %q != content %q", strings.Join(got, ""), ans.Content)
	}

	a2, err := Ask(context.Background(), Deps{}, Request{Question: "帮我写代码"})
	if err != nil {
		t.Fatalf("unsupported ask err = %v", err)
	}
	if a2.Mode != ModeNoEvidence || a2.Intent != IntentUnsupported {
		t.Fatalf("unsupported answer = %+v", a2)
	}

	if _, err := Ask(context.Background(), Deps{}, Request{Question: "   "}); !errors.Is(err, ragllm.ErrBadInput) {
		t.Fatalf("empty question err = %v, want ErrBadInput", err)
	}
}
