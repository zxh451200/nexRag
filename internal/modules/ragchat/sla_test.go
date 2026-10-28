package ragchat

import (
	"testing"
	"time"
)

func TestSlaDueAt(t *testing.T) {
	base := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	if got := slaDueAt(base, -1); got != nil {
		t.Fatalf("负数分钟应不设 SLA, got %v", *got)
	}
	if got := slaDueAt(base, 0); got == nil || !got.Equal(base) {
		t.Fatalf("0 分钟应立即到期, got %v", got)
	}
	got := slaDueAt(base, 60)
	if got == nil || !got.Equal(base.Add(time.Hour)) {
		t.Fatalf("60 分钟应加一小时, got %v", got)
	}
}

func TestSlaStatusOf(t *testing.T) {
	due := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	before := due.Add(-time.Minute)
	after := due.Add(time.Minute)
	cases := []struct {
		name string
		tk   Ticket
		now  time.Time
		want string
	}{
		{"none", Ticket{}, after, ""},
		{"pending", Ticket{SlaDueAt: &due}, before, "pending"},
		{"overdue", Ticket{SlaDueAt: &due}, after, "overdue"},
		{"met", Ticket{SlaDueAt: &due, FirstReplyAt: &before}, after, "met"},
		{"breached", Ticket{SlaDueAt: &due, FirstReplyAt: &after}, after, "breached"},
		// 卡在截止时刻上不算超时（用 After，而不是 >=）
		{"exactly-on-due", Ticket{SlaDueAt: &due}, due, "pending"},
	}
	for _, c := range cases {
		if got := slaStatusOf(&c.tk, c.now); got != c.want {
			t.Errorf("%s: slaStatusOf = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSlaDefaultMinutesFromEnv(t *testing.T) {
	t.Setenv("NEXRAG_TICKET_SLA_MINUTES", "")
	if got := slaDefaultMinutes(); got != 60 {
		t.Fatalf("默认应为 60, got %d", got)
	}
	t.Setenv("NEXRAG_TICKET_SLA_MINUTES", "15")
	if got := slaDefaultMinutes(); got != 15 {
		t.Fatalf("显式配置应为 15, got %d", got)
	}
	t.Setenv("NEXRAG_TICKET_SLA_MINUTES", "-1")
	if got := slaDefaultMinutes(); got != -1 {
		t.Fatalf("负数应原样返回（表示关闭）, got %d", got)
	}
	t.Setenv("NEXRAG_TICKET_SLA_MINUTES", "abc")
	if got := slaDefaultMinutes(); got != 60 {
		t.Fatalf("非法值应回落 60, got %d", got)
	}
}

func TestSlaTickIntervalFromEnv(t *testing.T) {
	t.Setenv("NEXRAG_TICKET_SLA_TICK_SEC", "")
	if got := slaTickInterval(); got != 5*time.Minute {
		t.Fatalf("默认应为 5 分钟, got %v", got)
	}
	t.Setenv("NEXRAG_TICKET_SLA_TICK_SEC", "0")
	if got := slaTickInterval(); got != 0 {
		t.Fatalf("0 应关闭定时扫描, got %v", got)
	}
	t.Setenv("NEXRAG_TICKET_SLA_TICK_SEC", "30")
	if got := slaTickInterval(); got != 30*time.Second {
		t.Fatalf("应为 30 秒, got %v", got)
	}
}
