package ragusage

import "testing"

func TestEstimate(t *testing.T) {
	if Estimate("") != 0 {
		t.Fatalf("空文本应为 0")
	}
	if Estimate("   ") != 0 {
		t.Fatalf("纯空白应为 0")
	}
	// 4 个字符 -> (4+1)/2 = 2
	if got := Estimate("abcd"); got != 2 {
		t.Fatalf("Estimate(abcd)=%d，期望 2", got)
	}
	// 5 个字符 -> 3
	if got := Estimate("abcde"); got != 3 {
		t.Fatalf("Estimate(abcde)=%d，期望 3", got)
	}
	// 中文字符按 rune 计数
	if got := Estimate("你好世界"); got != 2 {
		t.Fatalf("Estimate(你好世界)=%d，期望 2", got)
	}
}

func TestSumRows(t *testing.T) {
	var empty []Daily
	if s := SumRows(empty); s.Requests != 0 || s.TotalTokens != 0 {
		t.Fatalf("空集合应汇总为 0")
	}
	rows := []Daily{
		{Requests: 2, PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30},
		{Requests: 3, PromptTokens: 5, CompletionTokens: 1, TotalTokens: 6},
	}
	s := SumRows(rows)
	if s.Requests != 5 || s.PromptTokens != 15 || s.CompletionTokens != 21 || s.TotalTokens != 36 {
		t.Fatalf("汇总不符: %+v", s)
	}
}
