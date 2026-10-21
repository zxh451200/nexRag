package ragapp

import (
	"testing"

	"nextrag--git/internal/modules/ragorch"
	"nextrag--git/pkg/idgen"
)

func TestStreamPieces(t *testing.T) {
	if got := streamPieces(""); got != nil {
		t.Fatalf("want nil for empty, got %#v", got)
	}
	got := streamPieces("abcdefghij")
	if len(got) != 1 || got[0] != "abcdefghij" {
		t.Fatalf("unexpected: %#v", got)
	}
}

// TestResolveMode 固化「简易视图 / 升级为工作流」的路径判定不变量：
// 只有 workflow 模式且绑定非 0 工作流才走 DAG，其余（含未绑定）一律回退简易检索问答。
func TestResolveMode(t *testing.T) {
	if got := resolveMode(ModeSimple, idgen.ID(123)); got != ModeSimple {
		t.Fatalf("simple 模式不应走工作流: %q", got)
	}
	if got := resolveMode(ModeSimple, 0); got != ModeSimple {
		t.Fatalf("simple/0: %q", got)
	}
	if got := resolveMode("", idgen.ID(123)); got != ModeSimple {
		t.Fatalf("空模式应回退 simple: %q", got)
	}
	if got := resolveMode(ModeWorkflow, 0); got != ModeSimple {
		t.Fatalf("workflow 未绑定工作流应回退 simple: %q", got)
	}
	if got := resolveMode(ModeWorkflow, idgen.ID(9)); got != ModeWorkflow {
		t.Fatalf("workflow 已绑定应走 DAG: %q", got)
	}
}

func TestConvertCitations(t *testing.T) {
	in := []ragorch.Citation{{DocumentID: "d", ChunkID: "c", Content: "x", Score: 1.5}}
	out := convertCitations(in)
	if len(out) != 1 || out[0].ChunkID != "c" || out[0].Score != 1.5 {
		t.Fatalf("unexpected: %#v", out)
	}
	if got := convertCitations(nil); got == nil || len(got) != 0 {
		t.Fatalf("want non-nil empty, got %#v", got)
	}
}
