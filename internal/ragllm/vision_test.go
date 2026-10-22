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
	"time"
)

// TestChatVisionSendsArrayContent 断言请求体是数组形式 content，含 data:<mime>;base64,，且能解出回答。
func TestChatVisionSendsArrayContent(t *testing.T) {
	var got struct {
		Stream   bool `json:"stream"`
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			} `json:"content"`
		} `json:"messages"`
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "Bearer k" {
			t.Errorf("authorization = %q", auth)
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Errorf("request body not JSON: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": "OCR 文本"}}},
		})
	})
	c := newClient(t, mux)
	answer, err := c.ChatVision(context.Background(), "识别图片", [][]byte{[]byte("fake-png-bytes")}, "image/png", ChatOptions{})
	if err != nil || answer != "OCR 文本" {
		t.Fatalf("ChatVision = %q, %v", answer, err)
	}
	if got.Stream {
		t.Errorf("stream = true, want false")
	}
	if len(got.Messages) != 1 || got.Messages[0].Role != "user" || len(got.Messages[0].Content) != 2 {
		t.Fatalf("messages = %+v", got.Messages)
	}
	parts := got.Messages[0].Content
	if parts[0].Type != "text" || parts[0].Text != "识别图片" {
		t.Errorf("text part = %+v", parts[0])
	}
	if parts[1].Type != "image_url" {
		t.Errorf("image part type = %q", parts[1].Type)
	}
	if !strings.HasPrefix(parts[1].ImageURL.URL, "data:image/png;base64,") {
		t.Errorf("image url = %q", parts[1].ImageURL.URL)
	}
}

func TestChatVisionUpstreamError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/chat/completions", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	c := newClient(t, mux)
	if _, err := c.ChatVision(context.Background(), "p", [][]byte{[]byte("x")}, "image/png", ChatOptions{}); !errors.Is(err, ErrUpstream) {
		t.Fatalf("err = %v, want ErrUpstream", err)
	}
}

func TestChatVisionMalformed(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/chat/completions", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("not json")) })
	c := newClient(t, mux)
	if _, err := c.ChatVision(context.Background(), "p", [][]byte{[]byte("x")}, "image/png", ChatOptions{}); !errors.Is(err, ErrUpstream) {
		t.Fatalf("err = %v, want ErrUpstream", err)
	}
}

func TestChatVisionTimeout(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{"content": "late"}}}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := New(Config{BaseURL: srv.URL, APIKey: "k", Model: "m", Timeout: 50 * time.Millisecond})
	if _, err := c.ChatVision(context.Background(), "p", [][]byte{[]byte("x")}, "image/png", ChatOptions{}); !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
}

func TestChatVisionNoImages(t *testing.T) {
	c := New(Config{BaseURL: "http://127.0.0.1:1", Model: "m"})
	if _, err := c.ChatVision(context.Background(), "p", nil, "image/png", ChatOptions{}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("err = %v, want ErrBadInput", err)
	}
}
