// Package ragagent 是 Agent 与工具（含 MCP）模块：配置 HTTP / MCP 工具、编排 Agent 试运行。
// 表 biz_rag_agent / biz_rag_tool。
package ragagent

import "nextrag--git/core/database"

// Agent 类型（kind）。
const (
	KindTool = "tool" // 工具型：以调用工具为主
	KindChat = "chat" // 对话型：可接 LLM（当前仅存配置）
)

// 工具类型（type）。
const (
	ToolHTTP = "http"
	ToolMCP  = "mcp"
)

// Agent 对应表 biz_rag_agent。
type Agent struct {
	database.TenantModel
	Name         string `gorm:"column:name"`
	Description  string `gorm:"column:description"`
	Kind         string `gorm:"column:kind"`
	Model        string `gorm:"column:model"`
	KBIDs        string `gorm:"column:kb_ids"`
	SystemPrompt string `gorm:"column:system_prompt"`
	Tools        string `gorm:"column:tools"`
	Enabled      bool   `gorm:"column:enabled"`
}

// TableName 指定表名。
func (Agent) TableName() string { return "biz_rag_agent" }

// Tool 对应表 biz_rag_tool。
type Tool struct {
	database.TenantModel
	Name        string `gorm:"column:name"`
	Type        string `gorm:"column:type"`
	Description string `gorm:"column:description"`
	Config      string `gorm:"column:config"`
	Enabled     bool   `gorm:"column:enabled"`
}

// TableName 指定表名。
func (Tool) TableName() string { return "biz_rag_tool" }
