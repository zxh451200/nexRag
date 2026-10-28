// Package ragapp 管理 AI 应用：知识库问答应用（简易/工作流）、发布与嵌入、
// 合规标识（AI 生成内容标识）与灰度实验。
// 表 biz_rag_app、biz_rag_app_publish、biz_rag_compliance_profile、biz_rag_ab_test。
package ragapp

import (
	"time"

	"nextrag--git/core/database"
	"nextrag--git/pkg/idgen"
)

// 应用模式。
const (
	ModeSimple   = "simple"   // 简易视图：直接选知识库问答（走 ragpipeline）
	ModeWorkflow = "workflow" // 工作流编排：workflow_id 关联 ragorch DAG（已实现，见 ragapp service）
)

// 发布渠道。
const (
	ChannelWeb    = "web"    // 站外网页
	ChannelIFrame = "iframe" // iframe 嵌入
	ChannelAPI    = "api"    // 对外接口
)

// 灰度实验状态。
const (
	ABStatusDraft   = "draft"
	ABStatusRunning = "running"
	ABStatusDone    = "done"
)

// DefaultAILabel 是没有合规档案时使用的内置 AI 生成内容标识。
const DefaultAILabel = "本回答由 AI 生成，仅供参考"

// App 对应表 biz_rag_app。
type App struct {
	database.TenantModel
	Name         string   `gorm:"column:name"`
	Description  string   `gorm:"column:description"`
	Mode         string   `gorm:"column:mode"`
	KBIDs        string   `gorm:"column:kb_ids"` // JSON 数组文本
	SystemPrompt string   `gorm:"column:system_prompt"`
	Model        string   `gorm:"column:model"`
	TopK         int      `gorm:"column:topk"`
	WorkflowID   idgen.ID `gorm:"column:workflow_id"`
	Greeting     string   `gorm:"column:greeting"`
	BrandColor   string   `gorm:"column:brand_color"`
	BrandLogoURL string   `gorm:"column:brand_logo_url"`
	HideBranding bool     `gorm:"column:hide_branding"`
	Enabled      bool     `gorm:"column:enabled"`
}

// TableName 指定表名。
func (App) TableName() string { return "biz_rag_app" }

// Publish 对应表 biz_rag_app_publish：应用的一条对外发布（token 全局唯一）。
type Publish struct {
	database.TenantModel
	AppID      idgen.ID   `gorm:"column:app_id"`
	Token      string     `gorm:"column:token"`
	Channel    string     `gorm:"column:channel"`
	Enabled    bool       `gorm:"column:enabled"`
	ExpireAt   *time.Time `gorm:"column:expire_at"`
	VisitCount int        `gorm:"column:visit_count"`
}

// TableName 指定表名。
func (Publish) TableName() string { return "biz_rag_app_publish" }

// ComplianceProfile 对应表 biz_rag_compliance_profile：AI 生成内容标识配置。
type ComplianceProfile struct {
	database.TenantModel
	Name           string `gorm:"column:name"`
	AILabelEnabled bool   `gorm:"column:ai_label_enabled"`
	LabelText      string `gorm:"column:label_text"`
	Watermark      bool   `gorm:"column:watermark"`
	Enabled        bool   `gorm:"column:enabled"`
}

// TableName 指定表名。
func (ComplianceProfile) TableName() string { return "biz_rag_compliance_profile" }

// ABTest 对应表 biz_rag_ab_test：应用维度的灰度实验（变体 JSON 配置 + 结果）。
type ABTest struct {
	database.TenantModel
	Name     string   `gorm:"column:name"`
	AppID    idgen.ID `gorm:"column:app_id"`
	VariantA string   `gorm:"column:variant_a"` // JSON
	VariantB string   `gorm:"column:variant_b"` // JSON
	Metric   string   `gorm:"column:metric"`
	Status   string   `gorm:"column:status"`
	Result   string   `gorm:"column:result"` // JSON
}

// TableName 指定表名。
func (ABTest) TableName() string { return "biz_rag_ab_test" }
