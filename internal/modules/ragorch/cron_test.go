package ragorch

import (
	"testing"
	"time"
)

func TestCronValid(t *testing.T) {
	valid := []string{"*/5 * * * *", "0 0 * * *", "0 9-18 * * 1-5", "30 2 1,15 * *", "0 0 29 2 *", "*/15 0 * * *", "0 0 * * 7", "5/15 * * * *"}
	for _, e := range valid {
		if !cronValid(e) {
			t.Fatalf("cronValid(%q) = false, want true", e)
		}
	}
	invalid := []string{"", "* * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "*/0 * * * *", "a b c d e", "* * * * * *"}
	for _, e := range invalid {
		if cronValid(e) {
			t.Fatalf("cronValid(%q) = true, want false", e)
		}
	}
}

func at(yr int, mo time.Month, dy, hh, mm int) time.Time {
	return time.Date(yr, mo, dy, hh, mm, 0, 0, time.UTC)
}

func TestCronNext(t *testing.T) {
	cases := []struct {
		expr string
		from time.Time
		want time.Time
	}{
		{"*/15 * * * *", at(2026, 1, 1, 10, 7), at(2026, 1, 1, 10, 15)},
		{"0 0 * * *", at(2026, 1, 1, 10, 7), at(2026, 1, 2, 0, 0)},
		{"0 9 * * 1", at(2026, 1, 1, 10, 0), at(2026, 1, 5, 9, 0)},
		{"30 2 29 2 *", at(2026, 3, 1, 0, 0), at(2028, 2, 29, 2, 30)},
		{"0 0 1 * 1", at(2026, 1, 2, 0, 0), at(2026, 1, 5, 0, 0)},
		{"0 9-18 * * 1-5", at(2026, 1, 3, 19, 0), at(2026, 1, 5, 9, 0)},
	}
	for _, c := range cases {
		got, ok := cronNext(c.from, c.expr)
		if !ok || !got.Equal(c.want) {
			t.Fatalf("cronNext(%v, %q) = %v/%v, want %v", c.from, c.expr, got, ok, c.want)
		}
	}
	if _, ok := cronNext(at(2026, 1, 1, 0, 0), "0 0 30 2 *"); ok {
		t.Fatal("cronNext Feb 30 should have no solution")
	}
	if got, ok := cronNext(at(2026, 1, 1, 10, 15), "*/15 * * * *"); !ok || !got.Equal(at(2026, 1, 1, 10, 30)) {
		t.Fatalf("cronNext must be strictly after from, got %v/%v", got, ok)
	}
}
