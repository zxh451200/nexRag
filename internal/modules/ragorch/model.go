// Package ragorch 实现通用编排 DAG 工作流引擎：工作流定义、画布图 JSON、同步执行与运行明细。
// 模型嵌入 TenantModel（多租户 + 雪花 ID）；业务表使用 biz_ 前缀。
package ragorch

import (
	"time"

	"nextrag--git/core/database"
	"nextrag--git/pkg/idgen"
)

// 工作流状态。
const (
	WorkflowStatusDraft     = "draft"     // 草稿
	WorkflowStatusPublished = "published" // 已发布
)

// 运行状态。
const (
	RunStatusPending = "pending"
	RunStatusRunning = "running"
	RunStatusSuccess = "success"
	RunStatusFailed  = "failed"
)

// 节点运行状态。
const (
	NodeRunSuccess = "success"
	NodeRunFailed  = "failed"
	NodeRunSkipped = "skipped"
)

// Workflow 对应表 biz_rag_workflow：一条 DAG 工作流定义。
type Workflow struct {
	database.TenantModel
	Name        string "gorm:\"column:name\""
	Description string "gorm:\"column:description\""
	Graph       string "gorm:\"column:graph\"" // {nodes:[],edges:[]} 的 JSON 文本
	Version     int    "gorm:\"column:version\""
	Status      string "gorm:\"column:status\"" // draft | published
	Enabled     bool   "gorm:\"column:enabled\""
}

// TableName 指定表名。
func (Workflow) TableName() string { return "biz_rag_workflow" }

// WorkflowRun 对应表 biz_rag_workflow_run：一次执行记录。
type WorkflowRun struct {
	database.TenantModel
	WorkflowID idgen.ID   "gorm:\"column:workflow_id;index\""
	Status     string     "gorm:\"column:status\"" // pending | running | success | failed
	Inputs     string     "gorm:\"column:inputs\"" // JSON
	Outputs    string     "gorm:\"column:outputs\""
	Error      string     "gorm:\"column:error\""
	StartedAt  *time.Time "gorm:\"column:started_at\""
	FinishedAt *time.Time "gorm:\"column:finished_at\""
	ElapsedMs  int        "gorm:\"column:elapsed_ms\""
}

// TableName 指定表名。
func (WorkflowRun) TableName() string { return "biz_rag_workflow_run" }

// WorkflowNodeRun 对应表 biz_rag_workflow_node_run：单个节点的执行明细。
type WorkflowNodeRun struct {
	database.TenantModel
	RunID     idgen.ID "gorm:\"column:run_id;index\""
	NodeID    string   "gorm:\"column:node_id\""
	NodeType  string   "gorm:\"column:node_type\""
	Status    string   "gorm:\"column:status\""
	Input     string   "gorm:\"column:input\""
	Output    string   "gorm:\"column:output\""
	Error     string   "gorm:\"column:error\""
	ElapsedMs int      "gorm:\"column:elapsed_ms\""
}

// TableName 指定表名。
func (WorkflowNodeRun) TableName() string { return "biz_rag_workflow_node_run" }
