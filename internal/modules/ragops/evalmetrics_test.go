package ragops

import (
	"testing"

	"nextrag--git/internal/ragpipeline"
)

func TestEvalAnchor(t *testing.T) {
	cases := []struct{ expected, question, want string }{
		{"重置密码", "怎么重置", "重置密码"},
		{"  ", "怎么重置", "怎么重置"},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := evalAnchor(c.expected, c.question); got != c.want {
			t.Fatalf("evalAnchor(%q,%q)=%q want %q", c.expected, c.question, got, c.want)
		}
	}
}

func TestAnswerRelevancy(t *testing.T) {
	rel := answerRelevancy("如何重置管理员密码", "请进入系统设置重置管理员密码")
	if rel < 0.5 {
		t.Fatalf("relevant answer relevancy=%v want >= 0.5", rel)
	}
	off := answerRelevancy("如何重置管理员密码", "今天天气很好，适合出行")
	if off > 0.2 {
		t.Fatalf("off-topic answer relevancy=%v want <= 0.2", off)
	}
	if got := answerRelevancy("", "任意"); got != 0 {
		t.Fatalf("empty question relevancy=%v want 0", got)
	}
}

func TestContextRecall(t *testing.T) {
	ctxs := []string{"系统设置里可以重置管理员密码。", "无关内容"}
	if got := contextRecall("重置管理员密码", ctxs); got < 0.9 {
		t.Fatalf("recall=%v want >= 0.9", got)
	}
	if got := contextRecall("重置管理员密码", nil); got != 0 {
		t.Fatalf("no contexts recall=%v want 0", got)
	}
	if got := contextRecall("", ctxs); got != 0 {
		t.Fatalf("empty anchor recall=%v want 0", got)
	}
}

func TestContextPrecision(t *testing.T) {
	ctxs := []string{"系统设置里可以重置管理员密码。", "今天天气很好，适合出行"}
	if got := contextPrecision("重置管理员密码", ctxs); got < 0.4 || got > 0.6 {
		t.Fatalf("precision=%v want ~0.5", got)
	}
	if got := contextPrecision("重置管理员密码", nil); got != 0 {
		t.Fatalf("no contexts precision=%v want 0", got)
	}
}

func TestAnswerFaithfulnessAndCitationTexts(t *testing.T) {
	if got := answerFaithfulness(nil); got != 0 {
		t.Fatalf("nil answer faithfulness=%v want 0", got)
	}
	if got := answerFaithfulness(&ragpipeline.Answer{Faithfulness: 1.5}); got != 1 {
		t.Fatalf("clamped faithfulness=%v want 1", got)
	}
	cites := []ragpipeline.Citation{{Content: "有内容"}, {Content: "  "}, {Content: "另一段"}}
	ctxs := citationTexts(cites)
	if len(ctxs) != 2 {
		t.Fatalf("citationTexts len=%d want 2 (skip blank)", len(ctxs))
	}
}
