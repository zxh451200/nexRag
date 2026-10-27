package nexrag

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newFakeServer 模拟 OpenAI 兼容对外端点（与 mockmodel 行为一致的最小实现）。
func newFakeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"message":"invalid api key","code":"invalid_api_key"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"object":"list","data":[{"id":"mock-chat","object":"model"}]}`)
	})
	mux.HandleFunc("/api/v1/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Stream   bool      `json:"stream"`
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Messages) == 0 {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"no user message"}}`)
			return
		}
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"保修\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"三年\"}}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"保修期为三年。"}}],"usage":{"total_tokens":9}}`)
	})
	mux.HandleFunc("/api/v1/v1/embeddings", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2,0.3]}],"model":"mock-embed"}`)
	})
	mux.HandleFunc("/api/v1/v1/rerank", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.2}],"model":"mock-rerank"}`)
	})
	return httptest.NewServer(mux)
}

func TestGoSDKAllEndpoints(t *testing.T) {
	srv := newFakeServer(t)
	defer srv.Close()
	c := New(srv.URL+"/api/v1", "test-key")
	ctx := context.Background()

	models, err := c.Models(ctx)
	if err != nil || !strings.Contains(string(models), "mock-chat") {
		t.Fatalf("Models: err=%v body=%s", err, models)
	}

	resp, err := c.Chat(ctx, ChatRequest{Messages: []Message{{Role: "user", Content: "保修期多久？"}}})
	if err != nil || len(resp.Choices) == 0 || resp.Choices[0].Message.Content == "" {
		t.Fatalf("Chat: err=%v resp=%+v", err, resp)
	}

	var got strings.Builder
	full, err := c.ChatStream(ctx, ChatRequest{Messages: []Message{{Role: "user", Content: "保修期多久？"}}}, func(d string) error {
		got.WriteString(d)
		return nil
	})
	if err != nil || full != "保修三年" || got.String() != "保修三年" {
		t.Fatalf("ChatStream: err=%v full=%q cb=%q", err, full, got.String())
	}

	emb, err := c.Embeddings(ctx, []string{"hello"}, "mock-embed")
	if err != nil || len(emb.Data) == 0 || len(emb.Data[0].Embedding) != 3 {
		t.Fatalf("Embeddings: err=%v emb=%+v", err, emb)
	}

	rr, err := c.Rerank(ctx, "报销", []string{"报销流程", "年假制度"}, "mock-rerank", 0)
	if err != nil || len(rr.Results) != 2 || rr.Results[0].Index != 1 {
		t.Fatalf("Rerank: err=%v rr=%+v", err, rr)
	}

	answer, err := c.Ask(ctx, "保修期多久？", nil)
	if err != nil || answer == "" {
		t.Fatalf("Ask: err=%v answer=%q", err, answer)
	}
}

func TestGoSDKErrorMapping(t *testing.T) {
	srv := newFakeServer(t)
	defer srv.Close()
	c := New(srv.URL+"/api/v1", "wrong-key")
	_, err := c.Models(context.Background())
	var e *Error
	if err == nil {
		t.Fatalf("expected error for bad key")
	}
	if !asError(err, &e) || e.Status != 401 || e.Code != "invalid_api_key" {
		t.Fatalf("unexpected error: %#v", err)
	}
}

// asError 避免引入 errors 依赖的样板：直接类型断言。
func asError(err error, target **Error) bool {
	if e, ok := err.(*Error); ok {
		*target = e
		return true
	}
	return false
}
