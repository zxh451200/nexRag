package ragapp

import (
	"time"

	"nextrag--git/internal/ragpipeline"
	"nextrag--git/pkg/idgen"
)

// View 是应用接口返回的表示。
type View struct {
	ID           idgen.ID   `json:"id"`
	Name         string     `json:"name"`
	Description  string     `json:"description"`
	Mode         string     `json:"mode"`
	KBIDs        []idgen.ID `json:"kbIds"`
	SystemPrompt string     `json:"systemPrompt"`
	Model        string     `json:"model"`
	TopK         int        `json:"topk"`
	WorkflowID   idgen.ID   `json:"workflowId"`
	Greeting     string     `json:"greeting"`
	BrandColor   string     `json:"brandColor"`
	BrandLogoURL string     `json:"brandLogoUrl"`
	HideBranding bool       `json:"hideBranding"`
	Enabled      bool       `json:"enabled"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// Form 是应用新增 / 修改的请求体。
type Form struct {
	Name         string     `json:"name" binding:"required,max=255"`
	Description  string     `json:"description"`
	Mode         string     `json:"mode" binding:"omitempty,oneof=simple workflow"`
	KBIDs        []idgen.ID `json:"kbIds"`
	SystemPrompt string     `json:"systemPrompt"`
	Model        string     `json:"model" binding:"max=255"`
	TopK         int        `json:"topk" binding:"gte=0,lte=50"`
	WorkflowID   idgen.ID   `json:"workflowId"`
	Greeting     string     `json:"greeting"`
	BrandColor   string     `json:"brandColor" binding:"max=16"`
	BrandLogoURL string     `json:"brandLogoUrl" binding:"max=512"`
	HideBranding bool       `json:"hideBranding"`
	Enabled      bool       `json:"enabled"`
}

// ListQuery 是应用列表查询条件。
type ListQuery struct {
	Keyword  string
	Mode     string
	Enabled  *bool
	Page     int
	PageSize int
}

// PublishForm 是生成发布的请求体。
type PublishForm struct {
	Channel  string  `json:"channel" binding:"omitempty,oneof=web iframe api"`
	ExpireAt *string `json:"expireAt"`
}

// PublishView 是发布记录的表示，附分享链接与嵌入代码。
type PublishView struct {
	ID         idgen.ID   `json:"id"`
	AppID      idgen.ID   `json:"appId"`
	Token      string     `json:"token"`
	Channel    string     `json:"channel"`
	Enabled    bool       `json:"enabled"`
	ExpireAt   *time.Time `json:"expireAt"`
	VisitCount int        `json:"visitCount"`
	URL        string     `json:"url"`
	AskURL     string     `json:"askUrl"`
	IFrame     string     `json:"iframe"`
	Script     string     `json:"script"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

// ComplianceView 是合规档案的表示。
type ComplianceView struct {
	ID             idgen.ID  `json:"id"`
	Name           string    `json:"name"`
	AILabelEnabled bool      `json:"aiLabelEnabled"`
	LabelText      string    `json:"labelText"`
	Watermark      bool      `json:"watermark"`
	Enabled        bool      `json:"enabled"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// ComplianceForm 是合规档案新增 / 修改的请求体。
type ComplianceForm struct {
	Name           string `json:"name" binding:"required,max=255"`
	AILabelEnabled bool   `json:"aiLabelEnabled"`
	LabelText      string `json:"labelText" binding:"max=255"`
	Watermark      bool   `json:"watermark"`
	Enabled        bool   `json:"enabled"`
}

// ComplianceQuery 是合规档案列表查询条件。
type ComplianceQuery struct {
	Keyword  string
	Enabled  *bool
	Page     int
	PageSize int
}

// ABTestView 是灰度实验的表示。
type ABTestView struct {
	ID        idgen.ID  `json:"id"`
	Name      string    `json:"name"`
	AppID     idgen.ID  `json:"appId"`
	VariantA  string    `json:"variantA"`
	VariantB  string    `json:"variantB"`
	Metric    string    `json:"metric"`
	Status    string    `json:"status"`
	Result    string    `json:"result"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ABTestForm 是灰度实验新增 / 修改的请求体。
type ABTestForm struct {
	Name     string   `json:"name" binding:"required,max=255"`
	AppID    idgen.ID `json:"appId"`
	VariantA string   `json:"variantA"`
	VariantB string   `json:"variantB"`
	Metric   string   `json:"metric" binding:"max=64"`
	Status   string   `json:"status" binding:"omitempty,oneof=draft running done"`
	Result   string   `json:"result"`
}

// ABTestQuery 是灰度实验列表查询条件。
type ABTestQuery struct {
	Keyword  string
	Status   string
	AppID    idgen.ID
	Page     int
	PageSize int
}

// AskForm 是公开问答请求体。
type AskForm struct {
	Question string `json:"question" binding:"required,max=2000"`
}

// AskResult 是公开问答响应体。
type AskResult struct {
	Answer    string                 `json:"answer"`
	Citations []ragpipeline.Citation `json:"citations"`
	AILabel   string                 `json:"aiLabel"`
	Mode      string                 `json:"mode"`
	Variant   string                 `json:"variant,omitempty"`
}

// TemplateApplyForm 是「按场景模板创建」的请求体：kbId 非 0 时复用该知识库，否则按 kbName（或模板默认名）建库。
type TemplateApplyForm struct {
	KbID    idgen.ID `json:"kbId"`
	KbName  string   `json:"kbName" binding:"omitempty,max=255"`
	AppName string   `json:"appName" binding:"omitempty,max=255"`
	Publish bool     `json:"publish"`
}

// TemplateApplyView 是「按场景模板创建」的结果：落地的应用 / 知识库（可选发布记录）。
type TemplateApplyView struct {
	AppID   idgen.ID     `json:"appId"`
	KbID    idgen.ID     `json:"kbId"`
	AppName string       `json:"appName"`
	KbName  string       `json:"kbName"`
	App     *View        `json:"app"`
	Publish *PublishView `json:"publish,omitempty"`
}
