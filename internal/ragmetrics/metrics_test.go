package ragmetrics

import (
	"strings"
	"testing"

	"nextrag--git/core/metrics"
)

// TestCollectorExposedThroughFrameworkRender 证明采集器确实挂到了框架导出器：
// 直接调框架的 metrics.Render()（就是 /metrics 的主体）应包含 rag_* 指标族。
func TestCollectorExposedThroughFrameworkRender(t *testing.T) {
	Reset()
	Ingest(true)
	Ingest(true)
	Ingest(false)
	Retrieve()
	Chat(false, 3)
	Chat(true, 0)
	AuthDenied()
	QuotaRejected()
	out := string(metrics.Render())
	for _, want := range []string{
		"# TYPE rag_ingest_total counter",
		"rag_ingest_total{result=\"ok\"} 2",
		"rag_ingest_total{result=\"failed\"} 1",
		"rag_retrieve_total 1",
		"rag_chat_total 2",
		"rag_chat_refused_total 1",
		"rag_citations_returned_total 3",
		"rag_auth_denied_total 1",
		"rag_quota_rejected_total 1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("render 缺少 %q (out=%s)", want, out)
		}
	}
}

func TestSnapshotAndReset(t *testing.T) {
	Reset()
	Ingest(false)
	Retrieve()
	Chat(true, 2)
	s := Take()
	if s.IngestFailed != 1 || s.Retrieve != 1 || s.Chat != 1 || s.ChatRefused != 1 || s.Citations != 2 {
		t.Fatalf("snapshot 不符: %+v", s)
	}
	Reset()
	if got := Take(); got != (Snapshot{}) {
		t.Fatalf("reset 后应全 0: %+v", got)
	}
}
