package ragorch

import "testing"

func TestCitationsFromNodes(t *testing.T) {
	recs := []NodeRunRecord{
		{NodeID: "s", NodeType: NodeStart, Output: `{"question":"hi"}`},
		{NodeID: "r1", NodeType: NodeRetrieval, Output: `{"chunks":[{"chunkId":"c1","documentId":"d1","content":"jia","score":0.9},{"chunkId":"c2","documentId":"d2","content":"yi","score":0.5}],"text":"[1] jia\n[2] yi\n"}`},
		{NodeID: "r2", NodeType: NodeRetrieval, Output: `{"chunks":[{"chunkId":"c1","documentId":"d1","content":"jia","score":0.8}]}`},
		{NodeID: "a", NodeType: NodeAnswer, Output: `{"answer":"jia"}`},
	}
	got := citationsFromNodes(recs)
	if len(got) != 2 {
		t.Fatalf("want 2 citations, got %d: %+v", len(got), got)
	}
	if got[0].ChunkID != "c1" || got[0].DocumentID != "d1" || got[0].Content != "jia" || got[0].Score != 0.9 {
		t.Fatalf("unexpected first citation: %+v", got[0])
	}
	if got[1].ChunkID != "c2" {
		t.Fatalf("unexpected second citation: %+v", got[1])
	}
}

func TestCitationsFromNodesEmpty(t *testing.T) {
	if got := citationsFromNodes(nil); got == nil || len(got) != 0 {
		t.Fatalf("want non-nil empty slice, got %#v", got)
	}
}
