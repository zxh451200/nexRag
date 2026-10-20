package ragchat

import (
	"testing"
	"time"
)

func TestArchiveCutoff(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	got := archiveCutoff(30, now)
	want := time.Date(2025, 12, 11, 12, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("archiveCutoff mismatch: got %v want %v", got, want)
	}
}

func TestArchiveCutoffNonPositiveKeepsNow(t *testing.T) {
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if got := archiveCutoff(0, now); !got.Equal(now) {
		t.Fatalf("archiveCutoff(0) = %v, want now", got)
	}
	if got := archiveCutoff(-3, now); !got.Equal(now) {
		t.Fatalf("archiveCutoff(-3) = %v, want now", got)
	}
}

func TestClampLimit(t *testing.T) {
	if got := clampLimit(0); got != archiveDefaultLimit {
		t.Fatalf("clampLimit(0) = %d", got)
	}
	if got := clampLimit(-5); got != archiveDefaultLimit {
		t.Fatalf("clampLimit(-5) = %d", got)
	}
	if got := clampLimit(10); got != 10 {
		t.Fatalf("clampLimit(10) = %d", got)
	}
}

func TestIntFromEnvChat(t *testing.T) {
	t.Setenv("NEXRAG_TEST_INT_CHAT", "42")
	if got := intFromEnvChat("NEXRAG_TEST_INT_CHAT", 7); got != 42 {
		t.Fatalf("got %d", got)
	}
	t.Setenv("NEXRAG_TEST_INT_CHAT", "bad")
	if got := intFromEnvChat("NEXRAG_TEST_INT_CHAT", 7); got != 7 {
		t.Fatalf("bad value should fall back, got %d", got)
	}
}

func TestSecondsFromEnvChat(t *testing.T) {
	t.Setenv("NEXRAG_TEST_SEC_CHAT", "30")
	if got := secondsFromEnvChat("NEXRAG_TEST_SEC_CHAT"); got != 30*time.Second {
		t.Fatalf("got %v", got)
	}
	t.Setenv("NEXRAG_TEST_SEC_CHAT", "-1")
	if got := secondsFromEnvChat("NEXRAG_TEST_SEC_CHAT"); got != 0 {
		t.Fatalf("negative should be 0, got %v", got)
	}
}
