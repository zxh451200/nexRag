// Package nexrag 是 nexRag 官方 Go SDK：零第三方依赖（仅标准库），
// 对接 OpenAI 兼容的对外接口（/v1/models、/v1/chat/completions、/v1/embeddings、/v1/rerank）。
//
//	client := nexrag.New("http://127.0.0.1:18080/api/v1", "nr-xxxx")
//	answer, _ := client.Ask(ctx, "年假有多少天？", nil)
//
// 作为独立模块发布；接入自己项目时复制本包，或在 go.mod 里用 replace 指向本地路径。
package nexrag

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Error 是接口返回的错误（HTTP 非 2xx，或上游 OpenAI 风格 error 体）。
type Error struct {
	Status  int
	Code    string
	Type    string
	Message string
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("nexrag: HTTP %d", e.Status)
}

// Client 是 SDK 客户端。
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// New 创建客户端；baseURL 形如 http://host:18080/api/v1（末尾斜杠可选）。
func New(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: 120 * time.Second},
	}
}

// Message 是一条对话消息。
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest 是 /v1/chat/completions 请求体（Stream 由 ChatStream 内部置真）。
type ChatRequest struct {
	Messages    []Message `json:"messages"`
	Model       string    `json:"model,omitempty"`
	Temperature *float64  `json:"temperature,omitempty"`
	MaxTokens   *int      `json:"max_tokens,omitempty"`
	User        string    `json:"user,omitempty"`
	GraphRAG    bool      `json:"graph_rag,omitempty"`
	Stream      bool      `json:"stream,omitempty"`
}

// Choice 是响应中的一个候选。
type Choice struct {
	Index        int     `json:"index"`
	Message      Message `json:"message"`
	Delta        Message `json:"delta"`
	FinishReason string  `json:"finish_reason"`
}

// Usage 是 token 统计。
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ChatResponse 是非流式响应。
type ChatResponse struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   *Usage   `json:"usage,omitempty"`
}

// EmbeddingItem 是一条向量。
type EmbeddingItem struct {
	Object    string    `json:"object"`
	Index     int       `json:"index"`
	Embedding []float64 `json:"embedding"`
}

// EmbeddingsResponse 是 /v1/embeddings 响应。
type EmbeddingsResponse struct {
	Object string          `json:"object"`
	Data   []EmbeddingItem `json:"data"`
	Model  string          `json:"model"`
	Usage  *Usage          `json:"usage,omitempty"`
}

// RerankResult 是一条重排结果。
type RerankResult struct {
	Index          int     `json:"index"`
	RelevanceScore float64 `json:"relevance_score"`
}

// RerankResponse 是 /v1/rerank 响应。
type RerankResponse struct {
	Results []RerankResult `json:"results"`
	Model   string         `json:"model"`
}

// Models 返回可用模型清单（GET /v1/models）。
func (c *Client) Models(ctx context.Context) (json.RawMessage, error) {
	return c.doRaw(ctx, http.MethodGet, "/v1/models", nil)
}

// Chat 非流式问答（POST /v1/chat/completions）。
func (c *Client) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	req.Stream = false
	body, err := c.doRaw(ctx, http.MethodPost, "/v1/chat/completions", req)
	if err != nil {
		return nil, err
	}
	var out ChatResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ChatStream 流式问答：每产出一段增量文本回调 onDelta；返回已生成的完整文本。
func (c *Client) ChatStream(ctx context.Context, req ChatRequest, onDelta func(string) error) (string, error) {
	req.Stream = true
	payload, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	c.decorate(httpReq)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.client().Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", errorFromResponse(resp)
	}
	var full strings.Builder
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var data strings.Builder
	flush := func() error {
		line := strings.TrimSpace(data.String())
		data.Reset()
		if line == "" || line == "[DONE]" {
			return nil
		}
		var chunk ChatResponse
		if json.Unmarshal([]byte(line), &chunk) != nil {
			return nil
		}
		if len(chunk.Choices) == 0 {
			return nil
		}
		delta := chunk.Choices[0].Delta.Content
		if delta == "" {
			return nil
		}
		full.WriteString(delta)
		if onDelta != nil {
			return onDelta(delta)
		}
		return nil
	}
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		switch {
		case line == "":
			if err := flush(); err != nil {
				return full.String(), err
			}
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte(' ')
			}
			data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if data.Len() > 0 {
		if err := flush(); err != nil {
			return full.String(), err
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		return full.String(), err
	}
	return full.String(), nil
}

// Embeddings 计算文本向量（POST /v1/embeddings）。
func (c *Client) Embeddings(ctx context.Context, input any, model string) (*EmbeddingsResponse, error) {
	req := map[string]any{"input": input}
	if model != "" {
		req["model"] = model
	}
	body, err := c.doRaw(ctx, http.MethodPost, "/v1/embeddings", req)
	if err != nil {
		return nil, err
	}
	var out EmbeddingsResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Rerank 重排候选文档（POST /v1/rerank）。
func (c *Client) Rerank(ctx context.Context, query string, documents []string, model string, topN int) (*RerankResponse, error) {
	req := map[string]any{"query": query, "documents": documents}
	if model != "" {
		req["model"] = model
	}
	if topN > 0 {
		req["top_n"] = topN
	}
	body, err := c.doRaw(ctx, http.MethodPost, "/v1/rerank", req)
	if err != nil {
		return nil, err
	}
	var out RerankResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Ask 便捷方法：非流式问答并直接返回文本；opts 可为 nil。
func (c *Client) Ask(ctx context.Context, question string, opts *ChatRequest) (string, error) {
	req := ChatRequest{}
	if opts != nil {
		req = *opts
	}
	msgs := make([]Message, 0, len(req.Messages)+1)
	msgs = append(msgs, req.Messages...)
	msgs = append(msgs, Message{Role: "user", Content: question})
	req.Messages = msgs
	resp, err := c.Chat(ctx, req)
	if err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", nil
	}
	return resp.Choices[0].Message.Content, nil
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) decorate(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
}

func (c *Client) doRaw(ctx context.Context, method, path string, body any) ([]byte, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return nil, err
	}
	c.decorate(req)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseError(resp.StatusCode, data)
	}
	return data, nil
}

func errorFromResponse(resp *http.Response) error {
	data, _ := io.ReadAll(resp.Body)
	return parseError(resp.StatusCode, data)
}

func parseError(status int, data []byte) error {
	e := &Error{Status: status}
	var wrapper struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &wrapper) == nil && wrapper.Error.Message != "" {
		e.Message = wrapper.Error.Message
		e.Type = wrapper.Error.Type
		e.Code = wrapper.Error.Code
		return e
	}
	e.Message = strings.TrimSpace(string(data))
	return e
}
