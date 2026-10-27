package ragllm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newProviderClient(t *testing.T, mux *http.ServeMux, provider string) *Client {
	t.Helper()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return New(Config{BaseURL: srv.URL, APIKey: "secret", Model: "m", Provider: provider})
}

func TestAnthropicChat(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "secret" || r.Header.Get("anthropic-version") != anthropicVersion {
			t.Errorf("headers: key=%q ver=%q", r.Header.Get("x-api-key"), r.Header.Get("anthropic-version"))
		}
		if r.Header.Get("Authorization") != "" {
			t.Errorf("anthropic should not send Authorization bearer")
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			System   string `json:"system"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			MaxTokens int  `json:"max_tokens"`
			Stream    bool `json:"stream"`
		}
		_ = json.Unmarshal(body, &req)
		if req.System == "" || req.MaxTokens != 1024 {
			t.Errorf("system=%q max_tokens=%d", req.System, req.MaxTokens)
		}
		// 连续同角色应被合并，首条为 user
		if len(req.Messages) == 0 || req.Messages[0].Role != "user" {
			t.Errorf("messages=%+v", req.Messages)
		}
		for i := 1; i < len(req.Messages); i++ {
			if req.Messages[i].Role == req.Messages[i-1].Role {
				t.Errorf("roles not alternating: %+v", req.Messages)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]any{{"type": "text", "text": "你好"}, {"type": "text", "text": "世界"}},
		})
	})
	c := newProviderClient(t, mux, "anthropic")
	got, err := c.Chat(context.Background(), []Message{
		{Role: "system", Content: "你是助手"},
		{Role: "user", Content: "hi"},
		{Role: "user", Content: "再问一次"},
		{Role: "assistant", Content: "hello"},
		{Role: "user", Content: "谢谢"},
	}, ChatOptions{})
	if err != nil || got != "你好世界" {
		t.Fatalf("Chat=%q err=%v", got, err)
	}
}

func TestAnthropicChatStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\"}\n\n")
		for _, p := range []string{"He", "llo", " 世界"} {
			b, _ := json.Marshal(map[string]any{"type": "content_block_delta", "delta": map[string]any{"type": "text_delta", "text": p}})
			io.WriteString(w, "data: "+string(b)+"\n\n")
			f.Flush()
		}
		io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n")
	})
	c := newProviderClient(t, mux, "anthropic")
	var cb strings.Builder
	full, err := c.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, func(d string) error {
		cb.WriteString(d)
		return nil
	})
	if err != nil || full != "Hello 世界" || cb.String() != full {
		t.Fatalf("stream=%q cb=%q err=%v", full, cb.String(), err)
	}
}

func TestGeminiChat(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1beta/models/m:generateContent", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "secret" {
			t.Errorf("key=%q", r.Header.Get("x-goog-api-key"))
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			SystemInstruction struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"systemInstruction"`
			Contents []struct {
				Role  string `json:"role"`
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"contents"`
		}
		_ = json.Unmarshal(body, &req)
		if len(req.SystemInstruction.Parts) == 0 || req.SystemInstruction.Parts[0].Text == "" {
			t.Errorf("systemInstruction missing: %+v", req.SystemInstruction)
		}
		if len(req.Contents) == 0 || req.Contents[0].Role != "user" {
			t.Errorf("contents=%+v", req.Contents)
		}
		// assistant 应映射为 model
		for _, ct := range req.Contents {
			if ct.Role == "assistant" {
				t.Errorf("assistant should map to model")
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{"content": map[string]any{"parts": []map[string]any{{"text": "gemini 回答"}}}}},
		})
	})
	c := newProviderClient(t, mux, "gemini")
	got, err := c.Chat(context.Background(), []Message{
		{Role: "system", Content: "规则"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
		{Role: "user", Content: "again"},
	}, ChatOptions{})
	if err != nil || got != "gemini 回答" {
		t.Fatalf("Chat=%q err=%v", got, err)
	}
}

func TestGeminiChatStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1beta/models/m:streamGenerateContent", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "alt=sse") {
			t.Errorf("missing alt=sse: %q", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, p := range []string{"部分", "A", "B"} {
			b, _ := json.Marshal(map[string]any{"candidates": []map[string]any{{"content": map[string]any{"parts": []map[string]any{{"text": p}}}}}})
			io.WriteString(w, "data: "+string(b)+"\n\n")
		}
	})
	c := newProviderClient(t, mux, "gemini")
	full, err := c.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, nil)
	if err != nil || full != "部分AB" {
		t.Fatalf("stream=%q err=%v", full, err)
	}
}

func TestGeminiEmbed(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1beta/models/m:batchEmbedContents", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Requests []struct {
				Model   string `json:"model"`
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"requests"`
		}
		_ = json.Unmarshal(body, &req)
		if len(req.Requests) != 2 || req.Requests[0].Model != "models/m" {
			t.Errorf("requests=%+v", req.Requests)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"embeddings": []map[string]any{{"values": []float32{1, 2}}, {"values": []float32{3, 4}}},
		})
	})
	c := newProviderClient(t, mux, "gemini")
	vecs, err := c.Embed(context.Background(), []string{"a", "b"})
	if err != nil || len(vecs) != 2 || vecs[1][1] != 4 {
		t.Fatalf("Embed=%+v err=%v", vecs, err)
	}
}

func TestVendorUnsupported(t *testing.T) {
	anth := newProviderClient(t, http.NewServeMux(), "anthropic")
	if _, err := anth.Embed(context.Background(), []string{"x"}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("anthropic Embed should be unsupported, got %v", err)
	}
	if _, err := anth.Rerank(context.Background(), "q", []string{"d"}, 0); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("anthropic Rerank should be unsupported, got %v", err)
	}
	gm := newProviderClient(t, http.NewServeMux(), "gemini")
	if _, err := gm.Rerank(context.Background(), "q", []string{"d"}, 0); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("gemini Rerank should be unsupported, got %v", err)
	}
}

func TestVendorBaseURLVariants(t *testing.T) {
	a := New(Config{BaseURL: "https://api.anthropic.com/v1/", Provider: "anthropic"})
	if got := a.anthropicURL(); got != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("anthropicURL=%q", got)
	}
	a2 := New(Config{BaseURL: "https://api.anthropic.com", Provider: "anthropic"})
	if got := a2.anthropicURL(); got != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("anthropicURL=%q", got)
	}
	g := New(Config{BaseURL: "https://generativelanguage.googleapis.com/v1beta", Model: "m", Provider: "gemini"})
	if got := g.geminiURL("generateContent", false); got != "https://generativelanguage.googleapis.com/v1beta/models/m:generateContent" {
		t.Fatalf("geminiURL=%q", got)
	}
	g2 := New(Config{BaseURL: "https://generativelanguage.googleapis.com", Model: "m", Provider: "gemini"})
	if got := g2.geminiURL("generateContent", true); got != "https://generativelanguage.googleapis.com/v1beta/models/m:generateContent?alt=sse" {
		t.Fatalf("geminiURL=%q", got)
	}
}
