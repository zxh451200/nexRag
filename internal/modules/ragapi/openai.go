package ragapi

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/internal/ragllm"
)

// OpenAI 兼容端点：完整前缀 /api/v1/v1（模块路由挂在 /api/v1 下的 /v1）。

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model         string         `json:"model"`
	Messages      []chatMessage  `json:"messages"`
	Stream        bool           `json:"stream"`
	User          string         `json:"user"`
	StreamOptions *streamOptions `json:"stream_options"`
	// GraphRAG 是非标准扩展字段：开启图谱增强检索（与站内问答同一套流水线）。
	GraphRAG bool `json:"graph_rag"`
}

// streamOptions 对应 OpenAI 的 stream_options；当前仅支持 include_usage。
type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type embeddingRequest struct {
	Model string          `json:"model"`
	Input json.RawMessage `json:"input"` // 字符串或字符串数组
	User  string          `json:"user"`
}

type rerankRequest struct {
	Model     string   `json:"model"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
	TopN      int      `json:"top_n"`
	User      string   `json:"user"`
}

// openaiErrorBody 构造 OpenAI 风格错误体：{"error":{"message","type","param","code"}}。
// 对外 /v1/* 的所有出错路径统一用它，保证错误结构与 OpenAI 对齐。
func openaiErrorBody(typ, code, message string) gin.H {
	return gin.H{"error": gin.H{"message": message, "type": typ, "param": nil, "code": code}}
}

// openaiError 以 OpenAI 风格返回错误，并设置对应 HTTP 状态码。
func openaiError(c *gin.Context, status int, typ, code, message string) {
	c.JSON(status, openaiErrorBody(typ, code, message))
}

// bearer 取 Authorization: Bearer <key> 里的明文 key。
func bearer(c *gin.Context) string {
	h := c.GetHeader("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	return ""
}

// splitMessages 拆出当前问题（最后一条 user）、历史消息与系统提示（多条 system 合并）。
func splitMessages(msgs []chatMessage) (string, []ragllm.Message, string) {
	lastUser := -1
	for i, m := range msgs {
		if strings.EqualFold(strings.TrimSpace(m.Role), "user") && strings.TrimSpace(m.Content) != "" {
			lastUser = i
		}
	}
	var question string
	var sys []string
	history := make([]ragllm.Message, 0, len(msgs))
	for i, m := range msgs {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role == "system" {
			sys = append(sys, m.Content)
			continue
		}
		if i == lastUser {
			question = m.Content
			continue
		}
		history = append(history, ragllm.Message{Role: role, Content: m.Content})
	}
	return strings.TrimSpace(question), history, strings.Join(sys, "\n")
}

// parseEmbeddingInput 解析 input：字符串或字符串数组。
func parseEmbeddingInput(raw json.RawMessage) ([]string, error) {
	v := bytes.TrimSpace(raw)
	if len(v) == 0 || string(v) == "null" {
		return nil, ErrKeyMissing // 占位错误，调用方按 400 处理
	}
	if v[0] == '"' {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return nil, err
		}
		return []string{s}, nil
	}
	var arr []string
	if err := json.Unmarshal(v, &arr); err != nil {
		return nil, err
	}
	return arr, nil
}

// chatID 生成 OpenAI 风格的 completion id。
func chatID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "chatcmpl-000000000000000000000000"
	}
	return "chatcmpl-" + hex.EncodeToString(b)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
