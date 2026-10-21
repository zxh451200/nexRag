package ragpipeline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"nextrag--git/internal/ragengine"
	"nextrag--git/internal/ragllm"
)

func TestParseRefinedQueries(t *testing.T) {
	raw := "1. 管理员密码重置流程\n- 重置密码 步骤\n2) 管理员密码重置流程\n有效查询\n\n单\n原问题"
	got := parseRefinedQueries(raw, "原问题")
	want := []string{"管理员密码重置流程", "重置密码 步骤"}
	if len(got) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got=%v want=%v", got, want)
		}
	}
	if out := parseRefinedQueries("原问题\n新查询", "原问题"); len(out) != 1 || out[0] != "新查询" {
		t.Fatalf("原问句应被剔除: %v", out)
	}
	if out := parseRefinedQueries("", "q"); len(out) != 0 {
		t.Fatalf("空输入应无查询: %v", out)
	}
}

func TestMergeCitationLists(t *testing.T) {
	a := []Citation{{ChunkID: "c1", Score: 0.2}, {ChunkID: "c2", Score: 0.9}}
	b := []Citation{{ChunkID: "c1", Score: 0.7}, {ChunkID: "c3", Score: 0.5}}
	got := mergeCitationLists(a, b, 10)
	if len(got) != 3 {
		t.Fatalf("len=%d want 3 (%v)", len(got), got)
	}
	if got[0].ChunkID != "c2" || got[1].ChunkID != "c1" || got[2].ChunkID != "c3" {
		t.Fatalf("排序/去重错误: %v", got)
	}
	if got[1].Score != 0.7 {
		t.Fatalf("同 id 应保留最高分: %v", got[1])
	}
	if cut := mergeCitationLists(a, b, 2); len(cut) != 2 {
		t.Fatalf("topK 截断失败: %v", cut)
	}
}

// fakeEngine 是检索用假引擎：Retrieve 恒定返回预设分块，其余方法空实现。
type fakeEngine struct {
	chunks []ragengine.Chunk
	calls  int32
}

func (f *fakeEngine) Name() string { return "fake" }

func (f *fakeEngine) Capabilities(context.Context) ragengine.Capabilities {
	return ragengine.Capabilities{}
}

func (f *fakeEngine) UpsertDataset(context.Context, ragengine.Dataset) (string, error) {
	return "", nil
}

func (f *fakeEngine) DeleteDataset(context.Context, string) error { return nil }

func (f *fakeEngine) Ingest(context.Context, ragengine.IngestRequest) (ragengine.IngestResult, error) {
	return ragengine.IngestResult{}, nil
}

func (f *fakeEngine) IngestStatus(context.Context, string, string) (ragengine.IngestStatus, error) {
	return ragengine.IngestStatus{}, nil
}

func (f *fakeEngine) Retrieve(ctx context.Context, q ragengine.RetrieveQuery) (ragengine.RetrieveResult, error) {
	atomic.AddInt32(&f.calls, 1)
	return ragengine.RetrieveResult{Chunks: f.chunks, Total: len(f.chunks)}, nil
}

func (f *fakeEngine) DeleteDocument(context.Context, string, string) error { return nil }

func (f *fakeEngine) ListChunks(context.Context, string, string) ([]ragengine.Chunk, error) {
	return nil, nil
}

func (f *fakeEngine) UpdateChunk(context.Context, string, string, string, string) error { return nil }

func (f *fakeEngine) SetChunkEnabled(context.Context, string, string, string, bool) error { return nil }

func llmStub(t *testing.T, reply string, status int, calls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(calls, 1)
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": reply}}},
		})
	}))
}

func TestAgenticAugmentRefinesWhenWeak(t *testing.T) {
	var llmCalls int32
	srv := llmStub(t, "重置管理员密码", http.StatusOK, &llmCalls)
	defer srv.Close()
	eng := &fakeEngine{chunks: []ragengine.Chunk{{ID: "y1", DocumentID: "d1", Content: "管理员可通过系统设置重置管理员密码。", Score: 0.9}}}
	client := ragllm.New(ragllm.Config{BaseURL: srv.URL, Model: "m"})

	question := "如何重置管理员密码"
	weak := []Citation{{ChunkID: "x1", DocumentID: "d0", Content: "天气预报", Score: 0.1}}
	got := agenticAugment(context.Background(), nil, eng, []string{"ds"}, question, weak, Request{TopK: 6}, client)
	if len(got) != 2 {
		t.Fatalf("应融合出新证据: %v", got)
	}
	if got[0].ChunkID != "y1" {
		t.Fatalf("新证据应排在最前: %v", got)
	}
	if llmCalls != 1 {
		t.Fatalf("LLM 应调用 1 次，实际 %d", llmCalls)
	}
	if eng.calls < 1 {
		t.Fatal("应发起二次检索")
	}
}

func TestAgenticAugmentSkipsWhenConfident(t *testing.T) {
	var llmCalls int32
	srv := llmStub(t, "x", http.StatusOK, &llmCalls)
	defer srv.Close()
	client := ragllm.New(ragllm.Config{BaseURL: srv.URL, Model: "m"})
	question := "如何重置管理员密码"
	strong := []Citation{{ChunkID: "s1", Content: question + "：进入系统设置。", Score: 0.9}}
	got := agenticAugment(context.Background(), nil, &fakeEngine{}, []string{"ds"}, question, strong, Request{TopK: 6}, client)
	if len(got) != 1 || got[0].ChunkID != "s1" {
		t.Fatalf("置信度已足，不应改动: %v", got)
	}
	if llmCalls != 0 {
		t.Fatalf("置信度达标不应调用 LLM，实际 %d", llmCalls)
	}
}

func TestAgenticAugmentGracefulOnLLMError(t *testing.T) {
	var llmCalls int32
	srv := llmStub(t, "", http.StatusInternalServerError, &llmCalls)
	defer srv.Close()
	client := ragllm.New(ragllm.Config{BaseURL: srv.URL, Model: "m"})
	weak := []Citation{{ChunkID: "x1", Content: "无关内容", Score: 0.1}}
	got := agenticAugment(context.Background(), nil, &fakeEngine{}, []string{"ds"}, "问题", weak, Request{TopK: 6}, client)
	if len(got) != 1 || got[0].ChunkID != "x1" {
		t.Fatalf("LLM 失败应保留原引用: %v", got)
	}
}

func TestAgenticAugmentNilClient(t *testing.T) {
	weak := []Citation{{ChunkID: "x1", Content: "无关", Score: 0.1}}
	got := agenticAugment(context.Background(), nil, &fakeEngine{}, []string{"ds"}, "问题", weak, Request{TopK: 6}, nil)
	if len(got) != 1 || got[0].ChunkID != "x1" {
		t.Fatalf("nil client 应原样返回: %v", got)
	}
}

func TestApplyEnvDefaultsKeepsExplicit(t *testing.T) {
	g, a := applyEnvDefaults(true, true)
	if !g || !a {
		t.Fatalf("显式 true 应保留: g=%v a=%v", g, a)
	}
}
