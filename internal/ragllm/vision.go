package ragllm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// ChatVision 是一次多模态（vision）非流式对话：把 prompt 文本与一张或多张图片一起发给
// OpenAI 兼容的 /chat/completions，messages[0].content 使用数组形式：
//
//	[{"type":"text","text":prompt},{"type":"image_url","image_url":{"url":"data:<mime>;base64,<b64>"}}]
//
// stream 恒为 false，返回 choices[0].message.content。用于图片文档 OCR：把图片字节喂给
// vision 模型取回识别文本。错误分类沿用 Chat：ErrBadInput / ErrUpstream / ErrTimeout。
func (c *Client) ChatVision(ctx context.Context, prompt string, images [][]byte, mime string, opts ChatOptions) (string, error) {
	if len(images) == 0 {
		return "", fmt.Errorf("%w: no images", ErrBadInput)
	}
	mime = strings.TrimSpace(mime)
	if mime == "" {
		mime = "image/png"
	}
	content := make([]map[string]any, 0, len(images)+1)
	content = append(content, map[string]any{"type": "text", "text": prompt})
	for _, img := range images {
		if len(img) == 0 {
			return "", fmt.Errorf("%w: empty image", ErrBadInput)
		}
		content = append(content, map[string]any{
			"type": "image_url",
			"image_url": map[string]any{
				"url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(img),
			},
		})
	}
	body := map[string]any{
		"model":    c.cfg.Model,
		"messages": []map[string]any{{"role": "user", "content": content}},
		"stream":   false,
	}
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
