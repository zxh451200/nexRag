package ragllm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
)

// Tool 是一个 OpenAI 兼容的工具定义（请求体 tools 数组项）。
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction 描述一个 function 工具。
type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// NewTool 构造一个 function 类型工具；name 需符合 ^[a-zA-Z0-9_-]{1,64}$。
func NewTool(name, description string, parameters json.RawMessage) Tool {
	return Tool{Type: "function", Function: ToolFunction{Name: name, Description: description, Parameters: parameters}}
}

// ToolCallFunction 是一次工具调用的函数名与入参（JSON 字符串）。
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolCall 是模型返回的一次工具调用。
type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type,omitempty"`
	Function ToolCallFunction `json:"function"`
}

// ToolChatResult 是一次带工具对话的结果：最终文本 + 待执行的工具调用。
type ToolChatResult struct {
	Content   string
	ToolCalls []ToolCall
}

// ChatTools 非流式对话（带 tools），解析 choices[0].message 的 content 与 tool_calls。
// tools 为空时退化为普通对话（不发送 tools 字段）；不改变任何既有函数的行为。
func (c *Client) ChatTools(ctx context.Context, msgs []Message, tools []Tool, opts ChatOptions) (*ToolChatResult, error) {
	body := map[string]any{"model": c.cfg.Model, "messages": msgs, "stream": false}
	if len(tools) > 0 {
		body["tools"] = tools
		body["tool_choice"] = "auto"
	}
	if opts.MaxTokens > 0 {
		body["max_tokens"] = opts.MaxTokens
	}
	if opts.Temperature > 0 {
		body["temperature"] = opts.Temperature
	}
	resp, err := c.post(ctx, "/chat/completions", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, classify(ctx, err)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content   string     `json:"content"`
				ToolCalls []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return nil, fmt.Errorf("%w: malformed response", ErrUpstream)
	}
	msg := out.Choices[0].Message
	return &ToolChatResult{Content: msg.Content, ToolCalls: msg.ToolCalls}, nil
}
