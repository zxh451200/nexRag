package ragapp

import (
	"testing"

	"nextrag--git/internal/modules/ragorch"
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
