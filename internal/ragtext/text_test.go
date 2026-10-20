package ragtext

import "testing"

func TestCoverageAndRelevance(t *testing.T) {
	if Coverage("", "任意") != 0 {
		t.Fatal("empty query should be 0")
	}
	if Coverage("管理员密码", "与问题完全无关") != 0 {
		t.Fatal("unrelated should be 0")
	}
	full := Relevance("如何重置管理员密码", "如何重置管理员密码：进入系统设置即可。")
	partial := Relevance("如何重置管理员密码", "管理员密码忘记时可以找回。")
	if full <= partial {
		t.Fatalf("full(%v) should beat partial(%v)", full, partial)
	}
	if full < 0.9 {
		t.Fatalf("exact phrase floor: %v", full)
	}
	if got := Coverage("重置密码的步骤", "如何重置管理员密码：进入设置。"); got <= 0 || got >= 1 {
		t.Fatalf("partial coverage = %v, want 0<v<1", got)
	}
	// 单字 query 退化：包含即 1。
	if Coverage("密", "管理员密码") != 1 {
		t.Fatal("single-rune query should degrade to contains")
	}
}

func TestSentences(t *testing.T) {
	got := Sentences("第一句。第二句！\n第三句")
	want := []string{"第一句。", "第二句！", "第三句"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d]=%q want %q", i, got[i], want[i])
		}
	}
	if n := len(Sentences("   \n  ")); n != 0 {
		t.Fatalf("blank -> %d", n)
	}
}
