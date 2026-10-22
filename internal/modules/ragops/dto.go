package ragops

import (
	"encoding/json"
	"time"

	"nextrag--git/internal/ragusage"
	"nextrag--git/pkg/idgen"
)

// ---- 评测 ----

// EvalSetView 是评测集的接口表示。
type EvalSetView struct {
	ID          idgen.ID  `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CaseCount   int64     `json:"caseCount"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// EvalSetForm 是评测集的新增 / 修改请求体。
type EvalSetForm struct {
	Name        string `json:"name" binding:"required,max=255"`
	Description string `json:"description"`
}

// EvalCaseView 是用例的接口表示。
type EvalCaseView struct {
	ID        idgen.ID        `json:"id"`
	SetID     idgen.ID        `json:"setId"`
	Question  string          `json:"question"`
	Expected  string          `json:"expected"`
	KBIDs     json.RawMessage `json:"kbIds"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// EvalCaseForm 是用例的新增 / 修改请求体。
type EvalCaseForm struct {
	Question string   `json:"question" binding:"required,max=2000"`
	Expected string   `json:"expected"`
	KBIDs    []string `json:"kbIds"`
}

// EvalRunView 是评测运行的接口表示。
type EvalRunView struct {
	ID                  idgen.ID        `json:"id"`
	SetID               idgen.ID        `json:"setId"`
	Status              string          `json:"status"`
	Score               float64         `json:"score"`
	Total               int             `json:"total"`
	Passed              int             `json:"passed"`
	AvgFaithfulness     float64         `json:"avgFaithfulness"`
	AvgContextRecall    float64         `json:"avgContextRecall"`
	AvgContextPrecision float64         `json:"avgContextPrecision"`
	AvgAnswerRelevancy  float64         `json:"avgAnswerRelevancy"`
	Detail              json.RawMessage `json:"detail"`
	StartedAt           *time.Time      `json:"startedAt"`
	FinishedAt          *time.Time      `json:"finishedAt"`
	CreatedAt           time.Time       `json:"createdAt"`
}

// ---- 用量 ----

// UsageResult 是用量查询结果。
type UsageResult struct {
	Rows    []ragusage.Daily `json:"rows"`
	Summary ragusage.Sum     `json:"summary"`
}

// ---- 告警 ----

// AlertRuleView 是告警规则的接口表示。
type AlertRuleView struct {
	ID        idgen.ID  `json:"id"`
	Name      string    `json:"name"`
	Metric    string    `json:"metric"`
	Threshold float64   `json:"threshold"`
	Window    string    `json:"window"`
	Level     string    `json:"level"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AlertRuleForm 是告警规则的新增 / 修改请求体。
type AlertRuleForm struct {
	Name      string  `json:"name" binding:"required,max=255"`
	Metric    string  `json:"metric" binding:"required,max=64"`
	Threshold float64 `json:"threshold"`
	Window    string  `json:"window" binding:"max=16"`
	Level     string  `json:"level" binding:"max=16"`
	Enabled   bool    `json:"enabled"`
}

// AlertEventView 是告警事件的接口表示。
type AlertEventView struct {
	ID          idgen.ID   `json:"id"`
	RuleID      idgen.ID   `json:"ruleId"`
	Level       string     `json:"level"`
	Message     string     `json:"message"`
	Value       float64    `json:"value"`
	Status      string     `json:"status"`
	TriggeredAt *time.Time `json:"triggeredAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// EvaluateResult 是一次告警评估的结果。
type EvaluateResult struct {
	Fired   bool            `json:"fired"`
	Metric  string          `json:"metric"`
	Value   float64         `json:"value"`
	Message string          `json:"message"`
	Event   *AlertEventView `json:"event,omitempty"`
}

// ---- 知识缺口 ----

// GapView 是知识缺口的接口表示。
type GapView struct {
	ID        idgen.ID  `json:"id"`
	Day       string    `json:"day"`
	Question  string    `json:"question"`
	Hits      int       `json:"hits"`
	TopScore  float64   `json:"topScore"`
	Cluster   string    `json:"cluster"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

// GapForm 是手动登记缺口的请求体。
type GapForm struct {
	Day      string  `json:"day"`
	Question string  `json:"question" binding:"required,max=2000"`
	Hits     int     `json:"hits"`
	TopScore float64 `json:"topScore"`
	Cluster  string  `json:"cluster" binding:"max=64"`
	Status   string  `json:"status"`
}

// GapStatusForm 是更新缺口状态的请求体（open / resolved / ignored）。
type GapStatusForm struct {
	Status string `json:"status" binding:"required,oneof=open resolved ignored"`
}

// GapAnalyzeResult 是缺口分析结果。
type GapAnalyzeResult struct {
	Scanned int    `json:"scanned"`
	Created int    `json:"created"`
	Note    string `json:"note,omitempty"`
}

// ---- 批量问答 ----

// BatchJobView 是批量任务的接口表示。
type BatchJobView struct {
	ID         idgen.ID   `json:"id"`
	Name       string     `json:"name"`
	KBIDs      []idgen.ID `json:"kbIds"`
	AppID      idgen.ID   `json:"appId"`
	Status     string     `json:"status"`
	Total      int        `json:"total"`
	Done       int        `json:"done"`
	ResultFile string     `json:"resultFile"`
	Error      string     `json:"error"`
	StartedAt  *time.Time `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

// BatchJobForm 是创建批量任务的请求体。
type BatchJobForm struct {
	Name      string   `json:"name" binding:"required,max=255"`
	Questions []string `json:"questions"` // 可直接给问题，或用 fileName + content 导入
	KBIDs     []string `json:"kbIds"`
	AppID     string   `json:"appId"`
	FileName  string   `json:"fileName"`
	Content   string   `json:"content"`                 // base64（允许 data URL 前缀）：xlsx / csv / txt
	Sheet     string   `json:"sheet" binding:"max=64"`  // xlsx：工作表名或 1 起序号
	Column    string   `json:"column" binding:"max=64"` // 问题列：1 起列号或表头名
}

// BatchItemView 是批量条目的接口表示。
type BatchItemView struct {
	ID        idgen.ID        `json:"id"`
	JobID     idgen.ID        `json:"jobId"`
	Question  string          `json:"question"`
	Answer    string          `json:"answer"`
	Citations json.RawMessage `json:"citations"`
	Score     float64         `json:"score"`
	Status    string          `json:"status"`
}

// BatchJobDetail 是批量任务详情（含条目）。
type BatchJobDetail struct {
	Job   BatchJobView    `json:"job"`
	Items []BatchItemView `json:"items"`
}

// ---- 护栏 ----

// GuardPolicyView 是护栏策略的接口表示。
type GuardPolicyView struct {
	ID             idgen.ID  `json:"id"`
	Name           string    `json:"name"`
	SensitiveWords string    `json:"sensitiveWords"`
	MaskPII        bool      `json:"maskPii"`
	Injection      bool      `json:"injection"`
	Enabled        bool      `json:"enabled"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// GuardPolicyForm 是护栏策略的新增 / 修改请求体。
type GuardPolicyForm struct {
	Name           string `json:"name" binding:"required,max=255"`
	SensitiveWords string `json:"sensitiveWords"`
	MaskPII        bool   `json:"maskPii"`
	Injection      bool   `json:"injection"`
	Enabled        bool   `json:"enabled"`
}

// GuardCheckForm 是护栏检测请求体。
type GuardCheckForm struct {
	Text     string `json:"text" binding:"required,max=10000"`
	PolicyID string `json:"policyId"`
}

// GuardCheckResult 是护栏检测结果。
type GuardCheckResult struct {
	Matched   []string `json:"matched"`
	Injection bool     `json:"injection"`
	Masked    string   `json:"masked"`
	PIICount  int      `json:"piiCount"`
	Banned    bool     `json:"banned"`
}

// ---- AutoRAG ----

// AutoRagCombo 是一个参数组合。
type AutoRagCombo struct {
	TopK       int     `json:"topK"`
	Similarity float64 `json:"similarity"`
	Rerank     bool    `json:"rerank"`
}

// AutoRagRunForm 是 AutoRAG 调参请求体。
type AutoRagRunForm struct {
	KBIDs         []string  `json:"kbIds" binding:"required,min=1"`
	Questions     []string  `json:"questions"`
	TopKs         []int     `json:"topKs"`
	Similarities  []float64 `json:"similarities"`
	RerankOptions []bool    `json:"rerankOptions"`
	MaxCombos     int       `json:"maxCombos"`
}

// AutoRagComboMetrics 是单个参数组合的评测指标。
type AutoRagComboMetrics struct {
	TopK         int     `json:"topK"`
	Similarity   float64 `json:"similarity"`
	Rerank       bool    `json:"rerank"`
	Questions    int     `json:"questions"`
	HitRate      float64 `json:"hitRate"`
	AvgCitations float64 `json:"avgCitations"`
	AvgAnswerLen float64 `json:"avgAnswerLen"`
	AvgLatencyMs float64 `json:"avgLatencyMs"`
	LowConfRate  float64 `json:"lowConfRate"`
	Score        float64 `json:"score"`
}

// AutoRagRecommendation 是推荐参数。
type AutoRagRecommendation struct {
	TopK       int     `json:"topK"`
	Similarity float64 `json:"similarity"`
	Rerank     bool    `json:"rerank"`
	Score      float64 `json:"score"`
}

// AutoRagReport 是 AutoRAG 运行结果。
type AutoRagReport struct {
	KBIDs         []string              `json:"kbIds"`
	Questions     int                   `json:"questions"`
	AutoQuestions bool                  `json:"autoQuestions"`
	Combos        int                   `json:"combos"`
	Metrics       []AutoRagComboMetrics `json:"metrics"`
	Recommend     AutoRagRecommendation `json:"recommend"`
	Summary       string                `json:"summary"`
}

// AutoRagQuestionsForm 是自动生成测试题请求体。
type AutoRagQuestionsForm struct {
	KBIDs        []string `json:"kbIds" binding:"required,min=1"`
	Count        int      `json:"count"`
	PersistAsSet bool     `json:"persistAsSet"`
	SetName      string   `json:"setName" binding:"max=255"`
}

// AutoRagQuestion 是一条生成的候选测试题。
type AutoRagQuestion struct {
	Question string `json:"question"`
	Keyword  string `json:"keyword"`
	Sentence string `json:"sentence"`
}

// AutoRagQuestionsResult 是自动生成测试题的结果。
type AutoRagQuestionsResult struct {
	Questions []AutoRagQuestion `json:"questions"`
	Total     int               `json:"total"`
	SetID     idgen.ID          `json:"setId,omitempty"`
	SetName   string            `json:"setName,omitempty"`
	Note      string            `json:"note,omitempty"`
}

// ListQuery 是通用列表查询条件。
type ListQuery struct {
	Keyword  string
	SetID    string
	RuleID   string
	Status   string
	Page     int
	PageSize int
}
