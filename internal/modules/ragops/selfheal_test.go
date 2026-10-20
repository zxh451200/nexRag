package ragops

import (
	"testing"
	"time"

	"nextrag--git/internal/ragengine"
)

func TestRetryDecision(t *testing.T) {
	cases := []struct {
		name        string
		status      string
		attempts    int
		maxAttempts int
		wantRetry   bool
		wantReason  string
	}{
		{"失败未达上限可重试", ragengine.StatusFailed, 0, 3, true, retryReasonFailed},
		{"失败第 2 次可重试", ragengine.StatusFailed, 2, 3, true, retryReasonFailed},
		{"失败达上限不再重试", ragengine.StatusFailed, 3, 3, false, retryReasonExhausted},
		{"失败超上限不再重试", ragengine.StatusFailed, 5, 3, false, retryReasonExhausted},
		{"卡住 running 可重试", ragengine.StatusRunning, 1, 3, true, retryReasonStuck},
		{"running 达上限不再重试", ragengine.StatusRunning, 3, 3, false, retryReasonExhausted},
		{"pending 可重试", ragengine.StatusPending, 0, 3, true, retryReasonStuck},
		{"done 不可重试", ragengine.StatusDone, 0, 3, false, retryReasonNotRetry},
		{"未知状态不可重试", "weird", 0, 3, false, retryReasonNotRetry},
		{"maxAttempts<=0 取默认上限", ragengine.StatusFailed, 2, 0, true, retryReasonFailed},
		{"maxAttempts<=0 默认上限生效", ragengine.StatusFailed, selfHealMaxAttempts, 0, false, retryReasonExhausted},
		{"负数 attempts 视为 0", ragengine.StatusFailed, -4, 3, true, retryReasonFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotRetry, gotReason := retryDecision(tc.status, tc.attempts, tc.maxAttempts)
			if gotRetry != tc.wantRetry || gotReason != tc.wantReason {
				t.Fatalf("retryDecision(%q,%d,%d) = (%v,%q), want (%v,%q)",
					tc.status, tc.attempts, tc.maxAttempts, gotRetry, gotReason, tc.wantRetry, tc.wantReason)
			}
		})
	}
}

func TestBackoff(t *testing.T) {
	base := 10 * time.Second
	cases := []struct {
		attempt int
		base    time.Duration
		want    time.Duration
	}{
		{0, base, 10 * time.Second},
		{-3, base, 10 * time.Second},
		{1, base, 20 * time.Second},
		{2, base, 40 * time.Second},
		{3, base, 80 * time.Second},
		{100, base, selfHealMaxBackoff},             // 封顶
		{3, selfHealMaxBackoff, selfHealMaxBackoff}, // base 已达上限
		{2, 0, 4 * selfHealBackoffBase},             // base<=0 取默认基数
		{20, time.Hour, selfHealMaxBackoff},         // 大幅增长仍封顶
	}
	for _, tc := range cases {
		if got := backoff(tc.attempt, tc.base); got != tc.want {
			t.Fatalf("backoff(%d,%v) = %v, want %v", tc.attempt, tc.base, got, tc.want)
		}
	}
	// 单调不减：attempt 增大，等待不应缩短。
	prev := time.Duration(0)
	for a := 0; a <= 20; a++ {
		d := backoff(a, time.Second)
		if d < prev {
			t.Fatalf("backoff not monotonic at attempt=%d: %v < %v", a, d, prev)
		}
		if d > selfHealMaxBackoff {
			t.Fatalf("backoff exceeded cap at attempt=%d: %v", a, d)
		}
		prev = d
	}
}

func TestIsStuck(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		updatedAt time.Time
		ttl       time.Duration
		want      bool
	}{
		{"超过阈值判卡住", now.Add(-20 * time.Minute), 15 * time.Minute, true},
		{"恰好等于阈值不算超（严格大于）", now.Add(-15 * time.Minute), 15 * time.Minute, false},
		{"阈值内不卡住", now.Add(-5 * time.Minute), 15 * time.Minute, false},
		{"零值时间戳不判卡住", time.Time{}, 15 * time.Minute, false},
		{"ttl<=0 用默认阈值", now.Add(-(selfHealStuckTTL + time.Minute)), 0, true},
		{"ttl<=0 默认阈值内不卡住", now.Add(-time.Minute), 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isStuck(tc.updatedAt, now, tc.ttl); got != tc.want {
				t.Fatalf("isStuck(updatedAt=%v, ttl=%v) = %v, want %v", tc.updatedAt, tc.ttl, got, tc.want)
			}
		})
	}
}

func TestSyncDue(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	interval := 6 * time.Hour
	old := now.Add(-8 * time.Hour)
	recent := now.Add(-1 * time.Hour)
	cases := []struct {
		name     string
		last     *time.Time
		interval time.Duration
		want     bool
	}{
		{"从未同步应同步", nil, interval, true},
		{"零值时间应同步", &time.Time{}, interval, true},
		{"超过间隔应同步", &old, interval, true},
		{"间隔内不同步", &recent, interval, false},
		{"interval<=0 用默认间隔", &recent, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := syncDue(tc.last, now, tc.interval); got != tc.want {
				t.Fatalf("syncDue(last=%v, interval=%v) = %v, want %v", tc.last, tc.interval, got, tc.want)
			}
		})
	}
}
