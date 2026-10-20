package ragagent

import (
	"bytes"
	"encoding/json"
	"strings"
)

// 工具模板分类（category），前端按 key 本地化展示。
const (
	MarketCategoryHTTP      = "http"
	MarketCategoryCrawler   = "crawler"
	MarketCategorySearch    = "search"
	MarketCategoryInternal  = "internal"
	MarketCategoryMCP       = "mcp"
	MarketCategoryKnowledge = "knowledge"
	MarketCategoryOffice    = "office"
	MarketCategoryNotify    = "notify"
)

// ToolTemplate 是「工具市场」的内置模板（纯数据，不含租户信息）。
// Config 与 ToolConfig 约定一致（url/method/headers/body/tool/arguments）；
// URL 一律用占位地址（example.internal），安装仅写库，绝不真实外呼。
type ToolTemplate struct {
	Key         string         `json:"key"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Type        string         `json:"type"`
	Config      map[string]any `json:"config"`
	Category    string         `json:"category"`
	NeedAuth    bool           `json:"needAuth"`
}

// builtinToolTemplates 是内置模板清单：key 与 Name 均唯一（由 TestToolTemplatesKeysUnique 保证）。
var builtinToolTemplates = []ToolTemplate{
	{
		Key: "http-get", Name: "HTTP GET 请求", Type: ToolHTTP,
		Description: "向指定地址发起 GET 请求并返回 JSON 结果，适合读取类接口。",
		Category:    MarketCategoryHTTP, NeedAuth: true,
		Config: map[string]any{
			"url":     "https://example.internal/api/items",
			"method":  "GET",
			"headers": map[string]any{"Accept": "application/json"},
		},
	},
	{
		Key: "http-post", Name: "HTTP POST 请求（JSON）", Type: ToolHTTP,
		Description: "向指定地址提交 JSON 请求体，适合创建 / 查询类接口。",
		Category:    MarketCategoryHTTP, NeedAuth: true,
		Config: map[string]any{
			"url":     "https://example.internal/api/items",
			"method":  "POST",
			"headers": map[string]any{"Content-Type": "application/json"},
			"body":    `{"param": "value"}`,
		},
	},
	{
		Key: "web-fetch", Name: "网页内容抓取", Type: ToolHTTP,
		Description: "抓取指定网页正文内容，用于资料整理与摘要。",
		Category:    MarketCategoryCrawler, NeedAuth: false,
		Config: map[string]any{
			"url":     "https://example.internal/fetch",
			"method":  "GET",
			"headers": map[string]any{"Accept": "text/html"},
		},
	},
	{
		Key: "enterprise-search", Name: "企业搜索", Type: ToolHTTP,
		Description: "在企业搜索服务中检索文档、邮件与工单（占位模板，需替换为真实地址）。",
		Category:    MarketCategorySearch, NeedAuth: true,
		Config: map[string]any{
			"url":     "https://example.internal/search",
			"method":  "POST",
			"headers": map[string]any{"Content-Type": "application/json"},
			"body":    `{"query": "", "topK": 5}`,
		},
	},
	{
		Key: "internal-api", Name: "内部 API 调用", Type: ToolHTTP,
		Description: "调用内部业务系统的通用 API，鉴权头按需替换。",
		Category:    MarketCategoryInternal, NeedAuth: true,
		Config: map[string]any{
			"url":     "https://example.internal/api/v1/invoke",
			"method":  "POST",
			"headers": map[string]any{"Authorization": "Bearer <token>", "Content-Type": "application/json"},
			"body":    `{}`,
		},
	},
	{
		Key: "mcp-client", Name: "MCP 通用客户端", Type: ToolMCP,
		Description: "连接 MCP 服务并列出其可用工具（tools/list）。",
		Category:    MarketCategoryMCP, NeedAuth: true,
		Config: map[string]any{
			"url":     "https://example.internal/mcp",
			"headers": map[string]any{"Authorization": "Bearer <token>"},
		},
	},
	{
		Key: "mcp-call", Name: "MCP 工具调用", Type: ToolMCP,
		Description: "调用 MCP 服务上的指定工具（tools/call），参数按工具签名调整。",
		Category:    MarketCategoryMCP, NeedAuth: true,
		Config: map[string]any{
			"url":       "https://example.internal/mcp",
			"headers":   map[string]any{"Authorization": "Bearer <token>"},
			"tool":      "example_tool",
			"arguments": map[string]any{"param": "value"},
		},
	},
	{
		Key: "kb-search", Name: "知识检索", Type: ToolHTTP,
		Description: "在知识库中检索相关片段，用于 RAG 召回。",
		Category:    MarketCategoryKnowledge, NeedAuth: true,
		Config: map[string]any{
			"url":     "https://example.internal/kb/search",
			"method":  "POST",
			"headers": map[string]any{"Content-Type": "application/json"},
			"body":    `{"query": "", "kbId": ""}`,
		},
	},
	{
		Key: "todo-create", Name: "待办创建", Type: ToolHTTP,
		Description: "在办公协同系统中创建待办事项并指派给指定负责人。",
		Category:    MarketCategoryOffice, NeedAuth: true,
		Config: map[string]any{
			"url":     "https://example.internal/todo/create",
			"method":  "POST",
			"headers": map[string]any{"Content-Type": "application/json"},
			"body":    `{"title": "", "assignee": ""}`,
		},
	},
	{
		Key: "webhook-notify", Name: "Webhook 通知", Type: ToolHTTP,
		Description: "向指定 Webhook 推送文本通知，适合群机器人 / 告警通道。",
		Category:    MarketCategoryNotify, NeedAuth: false,
		Config: map[string]any{
			"url":     "https://example.internal/webhook/notify",
			"method":  "POST",
			"headers": map[string]any{"Content-Type": "application/json"},
			"body":    `{"text": ""}`,
		},
	},
}

// toolTemplates 返回内置模板清单的副本，避免调用方改动全局数据。
func toolTemplates() []ToolTemplate {
	out := make([]ToolTemplate, len(builtinToolTemplates))
	copy(out, builtinToolTemplates)
	return out
}

// findToolTemplate 按 key 查找模板；第二个返回值为是否找到。
func findToolTemplate(key string) (ToolTemplate, bool) {
	k := strings.TrimSpace(key)
	for _, t := range builtinToolTemplates {
		if t.Key == k {
			return t, true
		}
	}
	return ToolTemplate{}, false
}

// resolveToolTemplate 按 key 取模板；未知 key 返回 400 业务错误。
func resolveToolTemplate(key string) (ToolTemplate, error) {
	t, ok := findToolTemplate(key)
	if !ok {
		return ToolTemplate{}, badReq("未知的工具模板：" + strings.TrimSpace(key))
	}
	return t, nil
}

// templateConfigJSON 把模板配置序列化成写库用的 JSON 文本（不转义 HTML）；无配置时返回 "{}"。
func templateConfigJSON(t ToolTemplate) string {
	if len(t.Config) == 0 {
		return "{}"
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(t.Config); err != nil {
		return "{}"
	}
	return strings.TrimSpace(buf.String())
}

// buildToolFromTemplate 由模板构造目标 Tool（纯函数，不落库）：
// existing 为 nil 时新建；否则在既有记录上刷新名称 / 类型 / 描述 / 配置并保持启用，从而幂等安装。
func buildToolFromTemplate(t ToolTemplate, existing *Tool) Tool {
	if existing != nil {
		m := *existing
		m.Name = t.Name
		m.Type = t.Type
		m.Description = t.Description
		m.Config = templateConfigJSON(t)
		m.Enabled = true
		return m
	}
	return Tool{
		Name:        t.Name,
		Type:        t.Type,
		Description: t.Description,
		Config:      templateConfigJSON(t),
		Enabled:     true,
	}
}

// toToolMarketItem 把模板转成接口表示（含是否已安装）。
func toToolMarketItem(t ToolTemplate, installed bool) ToolMarketItem {
	return ToolMarketItem{
		Key:         t.Key,
		Name:        t.Name,
		Description: t.Description,
		Type:        t.Type,
		Config:      json.RawMessage(templateConfigJSON(t)),
		Category:    t.Category,
		NeedAuth:    t.NeedAuth,
		Installed:   installed,
	}
}
