package ragllm

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// 多厂商原生适配：Anthropic Messages API 与 Google Gemini generateContent。
// 调用方仍用统一的 Chat / ChatStream / Embed，按 Config.Provider 分派；
// function-calling（tools.go）与 vision（vision.go）暂只支持 OpenAI 兼容。

const anthropicVersion = "2023-06-01"

// splitSystem 把 system 角色消息抽出来（Anthropic / Gemini 用顶层 system 字段）。
func splitSystem(msgs []Message) (string, []Message) {
	var sys []string
	var rest []Message
	for _, m := range msgs {
		if strings.EqualFold(m.Role, "system") {
			if s := strings.TrimSpace(m.Content); s != "" {
				sys = append(sys, s)
			}
			continue
		}
		rest = append(rest, m)
	}
	return strings.Join(sys, "\n\n"), rest
}

// ---------- 请求 URL / 头 ----------

// anthropicURL 兼容 base 已含 /v1 或未含两种写法。
func (c *Client) anthropicURL() string {
	base := strings.TrimRight(c.cfg.BaseURL, "/")
	if strings.HasSuffix(base, "/v1") {
		return base + "/messages"
	}
	return base + "/v1/messages"
}

func (c *Client) anthropicHeaders() map[string]string {
	h := map[string]string{"anthropic-version": anthropicVersion}
	if c.cfg.APIKey != "" {
		h["x-api-key"] = c.cfg.APIKey
	}
	return h
}

// geminiAPIBase 返回 …/v1beta（base 已含版本段则原样）。
func (c *Client) geminiAPIBase() string {
	base := strings.TrimRight(c.cfg.BaseURL, "/")
	low := strings.ToLower(base)
	if strings.HasSuffix(low, "/v1") || strings.HasSuffix(low, "/v1beta") || strings.Contains(low, "/v1beta/") || strings.Contains(low, "/v1/") {
		return base
	}
	return base + "/v1beta"
}

func (c *Client) geminiURL(op string, stream bool) string {
	url := c.geminiAPIBase() + "/models/" + c.cfg.Model + ":" + op
	if stream {
		url += "?alt=sse"
	}
	return url
}

func (c *Client) geminiHeaders() map[string]string {
	h := map[string]string{}
	if c.cfg.APIKey != "" {
		h["x-goog-api-key"] = c.cfg.APIKey
	}
	return h
}

// ---------- 角色映射 ----------

// anthropicMessages 映射角色并合并连续同角色消息（Anthropic 要求 user/assistant 交替、首条为 user）。
func anthropicMessages(msgs []Message) []map[string]any {
	var out []map[string]any
	var curRole string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, map[string]any{"role": curRole, "content": cur.String()})
			cur.Reset()
		}
	}
	for _, m := range msgs {
		role := "user"
		if r := strings.ToLower(m.Role); r == "assistant" || r == "model" {
			role = "assistant"
		}
		if cur.Len() > 0 && role != curRole {
			flush()
		}
		curRole = role
		if cur.Len() > 0 {
			cur.WriteByte('\n')
		}
		cur.WriteString(m.Content)
	}
	flush()
	return out
}

// geminiContents 映射角色（assistant/model -> model，其余 -> user）。
func geminiContents(msgs []Message) []map[string]any {
	out := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		role := "user"
		if r := strings.ToLower(m.Role); r == "assistant" || r == "model" {
			role = "model"
		}
		out = append(out, map[string]any{
			"role":  role,
			"parts": []map[string]any{{"text": m.Content}},
		})
	}
	return out
}

func geminiGenerationConfig(opts ChatOptions) map[string]any {
	cfg := map[string]any{}
	if opts.Temperature > 0 {
		cfg["temperature"] = opts.Temperature
	}
	if opts.MaxTokens > 0 {
		cfg["maxOutputTokens"] = opts.MaxTokens
	}
	return cfg
}

// ---------- SSE 读取 ----------

// streamSSE 逐条把 `data:` 负载交给 onEvent（跳过空行与 [DONE]）。
func streamSSE(resp *http.Response, onEvent func(payload string) error) error {
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		if err := onEvent(payload); err != nil {
			return err
		}
	}
	return sc.Err()
}

// ---------- Anthropic ----------

func (c *Client) anthropicChat(ctx context.Context, msgs []Message, opts ChatOptions) (string, error) {
	sys, rest := splitSystem(msgs)
	body := map[string]any{
		"model":      c.cfg.Model,
		"messages":   anthropicMessages(rest),
		"max_tokens": anthropicMaxTokens(opts.MaxTokens),
		"stream":     false,
	}
	if sys != "" {
		body["system"] = sys
	}
	if opts.Temperature > 0 {
		body["temperature"] = opts.Temperature
	}
	resp, err := c.send(ctx, http.MethodPost, c.anthropicURL(), c.anthropicHeaders(), body)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return "", classify(ctx, err)
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return "", errMalformed()
	}
	var sb strings.Builder
	for _, blk := range out.Content {
		if blk.Type == "text" {
			sb.WriteString(blk.Text)
		}
	}
	return sb.String(), nil
}

func (c *Client) anthropicChatStream(ctx context.Context, msgs []Message, opts ChatOptions, onDelta func(string) error) (string, error) {
	sys, rest := splitSystem(msgs)
	body := map[string]any{
		"model":      c.cfg.Model,
		"messages":   anthropicMessages(rest),
		"max_tokens": anthropicMaxTokens(opts.MaxTokens),
		"stream":     true,
	}
	if sys != "" {
		body["system"] = sys
	}
	if opts.Temperature > 0 {
		body["temperature"] = opts.Temperature
	}
	resp, err := c.send(ctx, http.MethodPost, c.anthropicURL(), c.anthropicHeaders(), body)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var sb strings.Builder
	serr := streamSSE(resp, func(payload string) error {
		var chunk struct {
			Type  string `json:"type"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
		}
		if json.Unmarshal([]byte(payload), &chunk) != nil {
			return nil
		}
		if chunk.Type != "content_block_delta" || chunk.Delta.Type != "text_delta" || chunk.Delta.Text == "" {
			return nil
		}
		sb.WriteString(chunk.Delta.Text)
		if onDelta != nil {
			return onDelta(chunk.Delta.Text)
		}
		return nil
	})
	if serr != nil {
		return sb.String(), classify(ctx, serr)
	}
	return sb.String(), nil
}

func anthropicMaxTokens(v int) int {
	if v > 0 {
		return v
	}
	return 1024 // Anthropic 必填 max_tokens
}

// ---------- Gemini ----------

func (c *Client) geminiChat(ctx context.Context, msgs []Message, opts ChatOptions) (string, error) {
	sys, rest := splitSystem(msgs)
	body := map[string]any{"contents": geminiContents(rest)}
	if sys != "" {
		body["systemInstruction"] = map[string]any{"role": "system", "parts": []map[string]any{{"text": sys}}}
	}
	if gc := geminiGenerationConfig(opts); len(gc) > 0 {
		body["generationConfig"] = gc
	}
	resp, err := c.send(ctx, http.MethodPost, c.geminiURL("generateContent", false), c.geminiHeaders(), body)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return "", classify(ctx, err)
	}
	var out geminiResponse
	if json.Unmarshal(raw, &out) != nil {
		return "", errMalformed()
	}
	return out.text(), nil
}

func (c *Client) geminiChatStream(ctx context.Context, msgs []Message, opts ChatOptions, onDelta func(string) error) (string, error) {
	sys, rest := splitSystem(msgs)
	body := map[string]any{"contents": geminiContents(rest)}
	if sys != "" {
		body["systemInstruction"] = map[string]any{"role": "system", "parts": []map[string]any{{"text": sys}}}
	}
	if gc := geminiGenerationConfig(opts); len(gc) > 0 {
		body["generationConfig"] = gc
	}
	resp, err := c.send(ctx, http.MethodPost, c.geminiURL("streamGenerateContent", true), c.geminiHeaders(), body)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var sb strings.Builder
	serr := streamSSE(resp, func(payload string) error {
		var chunk geminiResponse
		if json.Unmarshal([]byte(payload), &chunk) != nil {
			return nil
		}
		d := chunk.text()
		if d == "" {
			return nil
		}
		sb.WriteString(d)
		if onDelta != nil {
			return onDelta(d)
		}
		return nil
	})
	if serr != nil {
		return sb.String(), classify(ctx, serr)
	}
	return sb.String(), nil
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

func (g geminiResponse) text() string {
	var sb strings.Builder
	for _, cand := range g.Candidates {
		for _, p := range cand.Content.Parts {
			sb.WriteString(p.Text)
		}
	}
	return sb.String()
}

func (c *Client) geminiEmbed(ctx context.Context, inputs []string) ([][]float32, error) {
	reqs := make([]map[string]any, 0, len(inputs))
	for _, in := range inputs {
		reqs = append(reqs, map[string]any{
			"model":   "models/" + c.cfg.Model,
			"content": map[string]any{"parts": []map[string]any{{"text": in}}},
		})
	}
	body := map[string]any{"requests": reqs}
	url := c.geminiAPIBase() + "/models/" + c.cfg.Model + ":batchEmbedContents"
	resp, err := c.send(ctx, http.MethodPost, url, c.geminiHeaders(), body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, classify(ctx, err)
	}
	var out struct {
		Embeddings []struct {
			Values []float32 `json:"values"`
		} `json:"embeddings"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return nil, errMalformed()
	}
	vecs := make([][]float32, len(out.Embeddings))
	for i, e := range out.Embeddings {
		vecs[i] = e.Values
	}
	return vecs, nil
}

func errMalformed() error { return fmt.Errorf("%w: malformed response", ErrUpstream) }
