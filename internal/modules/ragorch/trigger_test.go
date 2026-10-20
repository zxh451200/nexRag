package ragorch

import (
	"testing"
	"time"
)

func TestSecretEqual(t *testing.T) {
	if !secretEqual("abc", "abc") {
		t.Fatal("equal secrets should match")
	}
	if secretEqual("abc", "abd") {
		t.Fatal("different secrets must not match")
	}
	if secretEqual("", "") {
		t.Fatal("empty must not match")
	}
	if secretEqual("abc", "") {
		t.Fatal("empty side must not match")
	}
}

func TestScheduleDue(t *testing.T) {
	interval := time.Minute
	now := time.Now()
	if !scheduleDue(nil, interval, now) {
		t.Fatal("never-fired should be due")
	}
	last := now.Add(-30 * time.Second)
	if scheduleDue(&last, interval, now) {
		t.Fatal("within interval should not be due")
	}
	last = now.Add(-2 * time.Minute)
	if !scheduleDue(&last, interval, now) {
		t.Fatal("past interval should be due")
	}
	if scheduleDue(&last, 0, now) {
		t.Fatal("zero interval is never due")
	}
}

func TestTriggerRunQuestion(t *testing.T) {
	tr := &Trigger{Name: "nightly", Question: "汇总昨天的工单"}
	if got := triggerRunQuestion(tr, "  "); got != "汇总昨天的工单" {
		t.Fatalf("got %q", got)
	}
	if got := triggerRunQuestion(tr, "覆盖问题"); got != "覆盖问题" {
		t.Fatalf("got %q", got)
	}
	tr.Question = ""
	if got := triggerRunQuestion(tr, ""); got != "nightly" {
		t.Fatalf("got %q", got)
	}
}

func TestTriggerCronInterval(t *testing.T) {
	if got := triggerCronInterval("*/5 * * * *"); got != 5*time.Minute {
		t.Fatalf("got %v", got)
	}
	if got := triggerCronInterval("0 0 * * *"); got != 0 {
		t.Fatalf("unsupported cron should be 0, got %v", got)
	}
	if got := triggerCronInterval("bad"); got != 0 {
		t.Fatalf("got %v", got)
	}
}
