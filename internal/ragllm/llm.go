// Package ragllm 是 OpenAI 兼容的模型调用封装：对话（含 SSE 流式）、向量、重排。
// 控制面通过它统一接入 vLLM / TEI / One-API 等 OpenAI 兼容服务，便于替换供应商。
package ragllm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// 分类错误。
var (
	ErrDisabled    = errors.New("ragllm: disabled")
	ErrBadInput    = errors.New("ragllm: bad input")
	ErrUpstream    = errors.New("ragllm: upstream error")
	ErrTimeout     = errors.New("ragllm: upstream timeout")
	ErrUnsupported = errors.New("ragllm: provider not supported for this operation")
)

const (
	defaultTimeout = 60 * time.Second
	maxBody        = 8 << 20
)

// Config 是一个模型接入配置。
type Config struct {
	BaseURL  string
	APIKey   string
	Model    string
	Provider string
	Timeout  time.Duration
}

// Normalize 补齐默认值。
func (c Config) Normalize() Config {
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.APIKey = strings.TrimSpace(c.APIKey)
	c.Model = strings.TrimSpace(c.Model)
	c.Provider = strings.TrimSpace(c.Provider)
	if c.Timeout <= 0 {
		c.Timeout = defaultTimeout
	}
	return c
}

// Enabled 报告配置是否可用于调用。
func (c Config) Enabled() bool { return c.BaseURL != "" && c.Model != "" }

// Message 是一条对话消息。
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// 以下字段用于 function-calling：普通对话为空，序列化时省略（对既有行为无影响）。
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ChatOptions 是对话参数。
type ChatOptions struct {
	Temperature float64
	MaxTokens   int
}

// RerankHit 是一条重排结果（Index 指向输入 docs 的下标）。
type RerankHit struct {
	Index int     `json:"index"`
	Score float64 `json:"score"`
}

// Client 是 OpenAI 兼容客户端。
type Client struct {
	cfg  Config
	http *http.Client
}

// New 创建客户端。
func New(cfg Config) *Client {
	cfg = cfg.Normalize()
	return &Client{cfg: cfg, http: &http.Client{
		Timeout:       cfg.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Config 返回客户端配置。
func (c *Client) Config() Config { return c.cfg }

// provider 返回归一化（小写）的供应商标识；空 = openai 兼容。
func (c *Client) provider() string { return strings.ToLower(strings.TrimSpace(c.cfg.Provider)) }

// send 是底层请求：自定义 URL / 头 / 体，做统一的状态码与错误分类。
func (c *Client) send(ctx context.Context, method, url string, headers map[string]string, body any) (*http.Response, error) {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("%w: encode", ErrBadInput)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return nil, fmt.Errorf("%w: bad request", ErrBadInput)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, classify(ctx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%w: status %d", ErrUpstream, resp.StatusCode)
	}
	return resp, nil
}

func (c *Client) post(ctx context.Context, path string, body any) (*http.Response, error) {
	headers := map[string]string{}
	if c.cfg.APIKey != "" {
		headers["Authorization"] = "Bearer " + c.cfg.APIKey
	}
	return c.send(ctx, http.MethodPost, c.cfg.BaseURL+path, headers, body)
}

func classify(ctx context.Context, err error) error {
	var ne net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return ErrTimeout
	}
	return fmt.Errorf("%w: transport", ErrUpstream)
}

// Chat 非流式对话，返回完整回答。
func (c *Client) Chat(ctx context.Context, msgs []Message, opts ChatOptions) (string, error) {
	switch c.provider() {
	case "anthropic":
		return c.anthropicChat(ctx, msgs, opts)
	case "gemini":
		return c.geminiChat(ctx, msgs, opts)
	}
	body := map[string]any{"model": c.cfg.Model, "messages": msgs, "stream": false}
	if opts.MaxTokens > 0 {
		body["max_tokens"] = opts.MaxTokens
	}
	if opts.Temperature > 0 {
		body["temperature"] = opts.Temperature
	}
	resp, err := c.post(ctx, "/chat/completions", body)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return "", classify(ctx, err)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("%w: malformed response", ErrUpstream)
	}
	return out.Choices[0].Message.Content, nil
}

// ChatStream 流式对话，逐段回调 onDelta（增量文本）；返回完整回答。
func (c *Client) ChatStream(ctx context.Context, msgs []Message, opts ChatOptions, onDelta func(string) error) (string, error) {
	switch c.provider() {
	case "anthropic":
		return c.anthropicChatStream(ctx, msgs, opts, onDelta)
	case "gemini":
		return c.geminiChatStream(ctx, msgs, opts, onDelta)
	}
	body := map[string]any{"model": c.cfg.Model, "messages": msgs, "stream": true}
	if opts.MaxTokens > 0 {
		body["max_tokens"] = opts.MaxTokens
	}
	if opts.Temperature > 0 {
		body["temperature"] = opts.Temperature
	}
	resp, err := c.post(ctx, "/chat/completions", body)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var sb strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(payload), &chunk) != nil || len(chunk.Choices) == 0 {
			continue
		}
		d := chunk.Choices[0].Delta.Content
		if d == "" {
			continue
		}
		sb.WriteString(d)
		if onDelta != nil {
			if err := onDelta(d); err != nil {
				return sb.String(), err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return sb.String(), classify(ctx, err)
	}
	return sb.String(), nil
}

// Embed 返回输入文本的向量（OpenAI /embeddings 兼容）。
func (c *Client) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	if len(inputs) == 0 {
		return nil, ErrBadInput
	}
	switch c.provider() {
	case "anthropic":
		return nil, ErrUnsupported
	case "gemini":
		return c.geminiEmbed(ctx, inputs)
	}
	body := map[string]any{"model": c.cfg.Model, "input": inputs}
	resp, err := c.post(ctx, "/embeddings", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, classify(ctx, err)
	}
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return nil, fmt.Errorf("%w: malformed response", ErrUpstream)
	}
	vecs := make([][]float32, len(out.Data))
	for _, d := range out.Data {
		if d.Index >= 0 && d.Index < len(vecs) {
			vecs[d.Index] = d.Embedding
		}
	}
	return vecs, nil
}

// Rerank 语义重排（Jina / Cohere 兼容 /rerank）。
func (c *Client) Rerank(ctx context.Context, query string, docs []string, topN int) ([]RerankHit, error) {
	if strings.TrimSpace(query) == "" || len(docs) == 0 {
		return nil, ErrBadInput
	}
	switch c.provider() {
	case "anthropic", "gemini":
		return nil, ErrUnsupported
	}
	body := map[string]any{"model": c.cfg.Model, "query": query, "documents": docs}
	if topN > 0 {
		body["top_n"] = topN
	}
	resp, err := c.post(ctx, "/rerank", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, classify(ctx, err)
	}
	var out struct {
		Results []struct {
			Index          int     `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
			Score          float64 `json:"score"`
		} `json:"results"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return nil, fmt.Errorf("%w: malformed response", ErrUpstream)
	}
	hits := make([]RerankHit, 0, len(out.Results))
	for _, r := range out.Results {
		score := r.RelevanceScore
		if score == 0 {
			score = r.Score
		}
		hits = append(hits, RerankHit{Index: r.Index, Score: score})
	}
	return hits, nil
}
