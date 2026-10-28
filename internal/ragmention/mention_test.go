package ragmention

import (
	"context"
	"strings"
	"testing"

	"nextrag--git/pkg/idgen"
)

func eq(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestTokens(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"plain", "@alice 看一下这单", []string{"alice"}},
		{"cjk", "请 @张三 和 @李四 复核", []string{"张三", "李四"}},
		{"dedupe-keep-order", "@b @a @b", []string{"b", "a"}},
		{"email-not-mention", "联系 me@example.com 谢谢", nil},
		{"punctuation-stops", "@alice, @bob。", []string{"alice", "bob"}},
		{"trailing-dots-trimmed", "@alice.", []string{"alice"}},
		{"double-at", "@ 和 @@x", []string{"x"}},
		{"mixed-name-chars", "@zhang.san-2 处理", []string{"zhang.san-2"}},
		{"no-at", "没有提及", nil},
	}
	for _, c := range cases {
		if got := Tokens(c.text); !eq(got, c.want) {
			t.Errorf("%s: Tokens(%q) = %v, want %v", c.name, c.text, got, c.want)
		}
	}
}

func TestTokensCaps(t *testing.T) {
	var b strings.Builder
	for i := 0; i < MaxMentions+10; i++ {
		b.WriteString("@user")
		b.WriteRune(rune('a' + i%26))
		b.WriteString(" ")
	}
	if got := Tokens(b.String()); len(got) > MaxMentions {
		t.Fatalf("mentions = %d, want <= %d", len(got), MaxMentions)
	}
}

func TestClipRunes(t *testing.T) {
	if got := ClipRunes("中文测试内容", 3); got != "中文测" {
		t.Fatalf("ClipRunes = %q", got)
	}
	if got := ClipRunes("短", 100); got != "短" {
		t.Fatalf("ClipRunes short-circuit = %q", got)
	}
	if got := len([]rune(ClipRunes(strings.Repeat("啊", MaxContentRunes+50), MaxContentRunes))); got != MaxContentRunes {
		t.Fatalf("clipped len = %d, want %d", got, MaxContentRunes)
	}
}

// Notify 在没有注入发信器 / 文本里没有提及时都不应触达数据库。
func TestNotifyNoSender(t *testing.T) {
	if got := Notify(context.Background(), nil, nil, idgen.ID(1), "admin", "@bob hi", "t", "/x"); got != 0 {
		t.Fatalf("Notify without sender = %d, want 0", got)
	}
	called := 0
	send := func(ctx context.Context, to []idgen.ID, title, content, link string) error {
		called++
		return nil
	}
	if got := Notify(context.Background(), nil, send, idgen.ID(1), "admin", "没有提及", "t", "/x"); got != 0 || called != 0 {
		t.Fatalf("Notify with no mention = %d/%d, want 0/0", got, called)
	}
}
