package ragorch

import (
	"encoding/json"
	"time"

	"nextrag--git/pkg/idgen"
)

// WorkflowView 是接口返回的工作流表示。
type WorkflowView struct {
	ID          idgen.ID        "json:\"id\""
	Name        string          "json:\"name\""
	Description string          "json:\"description\""
	Graph       json.RawMessage "json:\"graph\""
	Version     int             "json:\"version\""
	Status      string          "json:\"status\""
	Enabled     bool            "json:\"enabled\""
	CreatedAt   time.Time       "json:\"createdAt\""
	UpdatedAt   time.Time       "json:\"updatedAt\""
}

// WorkflowForm 是新增 / 修改工作流的请求体；graph 为空时保持原值（仅改名等）。
type WorkflowForm struct {
	Name        string          "json:\"name\" binding:\"required,max=255\""
	Description string          "json:\"description\" binding:\"max=2000\""
	Graph       json.RawMessage "json:\"graph\""
	Status      string          "json:\"status\" binding:\"max=16\""
	Enabled     *bool           "json:\"enabled\""
}

// ListQuery 是列表查询条件。
type ListQuery struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
}

// ValidateResult 是图校验结果。
type ValidateResult struct {
	OK        bool     "json:\"ok\""
	Errors    []string "json:\"errors\""
	NodeCount int      "json:\"nodeCount\""
	EdgeCount int      "json:\"edgeCount\""
}

// RunForm 是一次执行请求。
type RunForm struct {
	Inputs map[string]any "json:\"inputs\""
}

// NodeRunView 是单节点执行明细的返回表示。
type NodeRunView struct {
	ID        idgen.ID        "json:\"id\""
	NodeID    string          "json:\"nodeId\""
	NodeType  string          "json:\"nodeType\""
	Status    string          "json:\"status\""
	Input     json.RawMessage "json:\"input\""
	Output    json.RawMessage "json:\"output\""
	Error     string          "json:\"error\""
	ElapsedMs int             "json:\"elapsedMs\""
}

// RunView 是一次执行的返回表示（含节点明细）。
type RunView struct {
	ID         idgen.ID        "json:\"id\""
	WorkflowID idgen.ID        "json:\"workflowId\""
	Status     string          "json:\"status\""
	Inputs     json.RawMessage "json:\"inputs\""
	Outputs    json.RawMessage "json:\"outputs\""
	Error      string          "json:\"error\""
	ElapsedMs  int             "json:\"elapsedMs\""
	StartedAt  *time.Time      "json:\"startedAt\""
	FinishedAt *time.Time      "json:\"finishedAt\""
	CreatedAt  time.Time       "json:\"createdAt\""
	Nodes      []NodeRunView   "json:\"nodes\""
}

// RunListView 是运行历史条目的返回表示。
type RunListView struct {
	ID         idgen.ID   "json:\"id\""
	WorkflowID idgen.ID   "json:\"workflowId\""
	Status     string     "json:\"status\""
	Error      string     "json:\"error\""
	ElapsedMs  int        "json:\"elapsedMs\""
	StartedAt  *time.Time "json:\"startedAt\""
	FinishedAt *time.Time "json:\"finishedAt\""
	CreatedAt  time.Time  "json:\"createdAt\""
}
