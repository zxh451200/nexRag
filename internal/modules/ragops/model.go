// Package ragops 是 RAG 运维模块：评测 / 用量 / 告警 / 知识缺口 / 批量问答 / 护栏。
// 表 biz_rag_eval_* / biz_rag_alert_* / biz_rag_batch_* / biz_rag_gap_analysis / biz_rag_guard_policy。
package ragops

import (
	"time"

	"nextrag--git/core/database"
	"nextrag--git/pkg/idgen"
)

// 评测运行状态。
const (
	RunPending = "pending"
	RunRunning = "running"
	RunSuccess = "success"
	RunFailed  = "failed"
)

// 批量任务 / 条目状态。
const (
	JobPending = "pending"
	JobRunning = "running"
	JobSuccess = "success"
	JobFailed  = "failed"
)

// 告警事件状态。
const (
	EventOpen  = "open"
	EventAcked = "acked"
)

// 知识缺口状态。
const (
	GapOpen     = "open"
	GapIgnored  = "ignored"
	GapResolved = "resolved"
)

// EvalSet 对应表 biz_rag_eval_set。
type EvalSet struct {
	database.TenantModel
	Name        string `gorm:"column:name"`
	Description string `gorm:"column:description"`
}

// TableName 指定表名。
func (EvalSet) TableName() string { return "biz_rag_eval_set" }

// EvalCase 对应表 biz_rag_eval_case。
type EvalCase struct {
	database.TenantModel
	SetID    idgen.ID `gorm:"column:set_id"`
	Question string   `gorm:"column:question"`
	Expected string   `gorm:"column:expected"`
	KBIDs    string   `gorm:"column:kb_ids"`
}

// TableName 指定表名。
func (EvalCase) TableName() string { return "biz_rag_eval_case" }

// EvalRun 对应表 biz_rag_eval_run。
type EvalRun struct {
	database.TenantModel
	SetID               idgen.ID   `gorm:"column:set_id"`
	Status              string     `gorm:"column:status"`
	Score               float64    `gorm:"column:score"`
	Total               int        `gorm:"column:total"`
	Passed              int        `gorm:"column:passed"`
	AvgFaithfulness     float64    `gorm:"column:avg_faithfulness"`
	AvgContextRecall    float64    `gorm:"column:avg_context_recall"`
	AvgContextPrecision float64    `gorm:"column:avg_context_precision"`
	AvgAnswerRelevancy  float64    `gorm:"column:avg_answer_relevancy"`
	Detail              string     `gorm:"column:detail"`
	StartedAt           *time.Time `gorm:"column:started_at"`
	FinishedAt          *time.Time `gorm:"column:finished_at"`
}

// TableName 指定表名。
func (EvalRun) TableName() string { return "biz_rag_eval_run" }

// AlertRule 对应表 biz_rag_alert_rule。
type AlertRule struct {
	database.TenantModel
	Name      string  `gorm:"column:name"`
	Metric    string  `gorm:"column:metric"`
	Threshold float64 `gorm:"column:threshold"`
	Window    string  `gorm:"column:window"`
	Level     string  `gorm:"column:level"`
	Enabled   bool    `gorm:"column:enabled"`
}

// TableName 指定表名。
func (AlertRule) TableName() string { return "biz_rag_alert_rule" }

// AlertEvent 对应表 biz_rag_alert_event。
type AlertEvent struct {
	database.TenantModel
	RuleID      idgen.ID   `gorm:"column:rule_id"`
	Level       string     `gorm:"column:level"`
	Message     string     `gorm:"column:message"`
	Value       float64    `gorm:"column:value"`
	Status      string     `gorm:"column:status"`
	TriggeredAt *time.Time `gorm:"column:triggered_at"`
}

// TableName 指定表名。
func (AlertEvent) TableName() string { return "biz_rag_alert_event" }

// BatchJob 对应表 biz_rag_batch_job。
type BatchJob struct {
	database.TenantModel
	Name       string     `gorm:"column:name"`
	KBIDs      string     `gorm:"column:kb_ids"`
	AppID      idgen.ID   `gorm:"column:app_id"`
	Status     string     `gorm:"column:status"`
	Total      int        `gorm:"column:total"`
	Done       int        `gorm:"column:done"`
	ResultFile string     `gorm:"column:result_file"`
	Error      string     `gorm:"column:error"`
	StartedAt  *time.Time `gorm:"column:started_at"`
	FinishedAt *time.Time `gorm:"column:finished_at"`
}

// TableName 指定表名。
func (BatchJob) TableName() string { return "biz_rag_batch_job" }

// BatchItem 对应表 biz_rag_batch_item。
type BatchItem struct {
	database.TenantModel
	JobID     idgen.ID `gorm:"column:job_id"`
	Question  string   `gorm:"column:question"`
	Answer    string   `gorm:"column:answer"`
	Citations string   `gorm:"column:citations"`
	Score     float64  `gorm:"column:score"`
	Status    string   `gorm:"column:status"`
}

// TableName 指定表名。
func (BatchItem) TableName() string { return "biz_rag_batch_item" }

// GapAnalysis 对应表 biz_rag_gap_analysis。
type GapAnalysis struct {
	database.TenantModel
	Day      string  `gorm:"column:day"`
	Question string  `gorm:"column:question"`
	Hits     int     `gorm:"column:hits"`
	TopScore float64 `gorm:"column:top_score"`
	Cluster  string  `gorm:"column:cluster"`
	Status   string  `gorm:"column:status"`
}

// TableName 指定表名。
func (GapAnalysis) TableName() string { return "biz_rag_gap_analysis" }

// GuardPolicy 对应表 biz_rag_guard_policy。
type GuardPolicy struct {
	database.TenantModel
	Name           string `gorm:"column:name"`
	SensitiveWords string `gorm:"column:sensitive_words"`
	MaskPII        bool   `gorm:"column:mask_pii"`
	Injection      bool   `gorm:"column:injection"`
	Enabled        bool   `gorm:"column:enabled"`
}

// TableName 指定表名。
func (GuardPolicy) TableName() string { return "biz_rag_guard_policy" }
