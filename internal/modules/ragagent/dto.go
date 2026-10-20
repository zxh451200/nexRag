package ragagent

import (
	"encoding/json"
	"time"

	"nextrag--git/pkg/idgen"
)

// AgentView 是 Agent 的接口表示。
type AgentView struct {
	ID           idgen.ID        `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Kind         string          `json:"kind"`
	Model        string          `json:"model"`
	KBIDs        json.RawMessage `json:"kbIds"`
	SystemPrompt string          `json:"systemPrompt"`
	Tools        json.RawMessage `json:"tools"`
	Enabled      bool            `json:"enabled"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}

// AgentForm 是 Agent 的新增 / 修改请求体。
type AgentForm struct {
	Name         string   `json:"name" binding:"required,max=255"`
	Description  string   `json:"description"`
	Kind         string   `json:"kind" binding:"omitempty,oneof=tool chat"`
	Model        string   `json:"model" binding:"max=255"`
	KBIDs        []string `json:"kbIds"`
	SystemPrompt string   `json:"systemPrompt"`
	Tools        []string `json:"tools"`
	Enabled      bool     `json:"enabled"`
}

// ToolView 是工具的接口表示。
type ToolView struct {
	ID          idgen.ID        `json:"id"`
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Description string          `json:"description"`
	Config      json.RawMessage `json:"config"`
	Enabled     bool            `json:"enabled"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

// ToolForm 是工具的新增 / 修改请求体。
type ToolForm struct {
	Name        string          `json:"name" binding:"required,max=255"`
	Type        string          `json:"type" binding:"required,oneof=http mcp"`
	Description string          `json:"description"`
	Config      json.RawMessage `json:"config"`
	Enabled     bool            `json:"enabled"`
}

// ToolMarketItem 是「工具市场」模板的接口表示（含当前租户是否已安装）。
type ToolMarketItem struct {
	Key         string          `json:"key"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Type        string          `json:"type"`
	Config      json.RawMessage `json:"config"`
	Category    string          `json:"category"`
	NeedAuth    bool            `json:"needAuth"`
	Installed   bool            `json:"installed"`
}

// ListQuery 是列表查询条件。
type ListQuery struct {
	Keyword  string
	Type     string
	Enabled  string
	Page     int
	PageSize int
}

// ToolTestResult 是工具试运行结果。
type ToolTestResult struct {
	OK      bool            `json:"ok"`
	Type    string          `json:"type"`
	Status  int             `json:"status,omitempty"`
	Summary string          `json:"summary,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   string          `json:"error,omitempty"`
}

// AgentRunStep 是一次工具调用步骤。
type AgentRunStep struct {
	ToolID idgen.ID        `json:"toolId"`
	Name   string          `json:"name"`
	Type   string          `json:"type"`
	OK     bool            `json:"ok"`
	Detail json.RawMessage `json:"detail,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// AgentRunResult 是 Agent 试运行结果。
type AgentRunResult struct {
	AgentID  idgen.ID       `json:"agentId"`
	Name     string         `json:"name"`
	Model    string         `json:"model"`
	Answer   string         `json:"answer"`
	Tools    []AgentCall    `json:"tools"`
	Degraded bool           `json:"degraded"`
	Steps    []AgentRunStep `json:"steps"`
	Note     string         `json:"note,omitempty"`
}

// AgentCall 记录一次实际执行的工具调用（名称 + 入参 + 结果摘要）。
type AgentCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	OK        bool   `json:"ok"`
	Result    string `json:"result"`
	Error     string `json:"error,omitempty"`
}

// RunInput 是 Agent 试运行的可选入参（缺省由服务端给出通用任务）。
type RunInput struct {
	Input string `json:"input"`
}
