package ragapp

import (
	"testing"

	"nextrag--git/pkg/idgen"
)

func TestParseVariant(t *testing.T) {
	if parseVariant("") != nil {
		t.Fatal("empty should be nil")
	}
	if parseVariant("not json") != nil {
		t.Fatal("invalid should be nil")
	}
	m := parseVariant(`{"systemPrompt":"x","topk":7}`)
	if m == nil || m["systemPrompt"] != "x" {
		t.Fatalf("unexpected: %#v", m)
	}
}

func TestABApply(t *testing.T) {
	sp, tk, wf := abApply(nil, "base", 5, 0)
	if sp != "base" || tk != 5 || wf != 0 {
		t.Fatalf("nil cfg should keep defaults, got %q %d %d", sp, tk, wf)
	}
	id := idgen.ID(12345)
	sp, tk, wf = abApply(
		map[string]any{"systemPrompt": "variant", "topk": float64(9), "workflowId": id.String()},
		"base", 5, 0,
	)
	if sp != "variant" || tk != 9 || wf != id {
		t.Fatalf("variant not applied, got %q %d %d", sp, tk, wf)
	}
	// 非法 workflowId 不应覆盖
	_, _, wf = abApply(map[string]any{"workflowId": "not-an-id"}, "base", 5, id)
	if wf != id {
		t.Fatalf("invalid workflowId should not override, got %d", wf)
	}
}

func TestNumOf(t *testing.T) {
	cases := []struct {
		in   any
		want int
		ok   bool
	}{
		{float64(3), 3, true},
		{int(4), 4, true},
		{"5", 5, true},
		{"x", 0, false},
		{nil, 0, false},
	}
	for _, c := range cases {
		got, ok := numOf(c.in)
		if got != c.want || ok != c.ok {
			t.Fatalf("numOf(%#v) = %d,%v want %d,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}
