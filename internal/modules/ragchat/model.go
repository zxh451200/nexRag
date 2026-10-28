// Package ragchat 实现站内智能问答：会话 / 消息 / 提示词模板 / 转人工工单。
// 问答生成复用 internal/ragpipeline，用量记入 internal/ragusage。业务表使用 biz_rag_ 前缀，
// 模型嵌入 TenantModel（多租户 + 雪花 ID）。
package ragchat

import (
	"time"

	"nextrag--git/core/database"
	"nextrag--git/pkg/idgen"
)

// 会话状态。
const (
	StatusActive = "active"
	StatusClosed = "closed"
)

// 消息角色。
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleSystem    = "system"
	// RoleAgent 是人工坐席在工作台里对会话的人类回复（与 AI 的 assistant 区分）。
	RoleAgent = "agent"
)

// 消息反馈。
const (
	FeedbackUp   = "up"
	FeedbackDown = "down"
)

// 工单状态。
const (
	TicketOpen       = "open"
	TicketProcessing = "processing"
	TicketClosed     = "closed"
)

// 内部备注可见性。
const (
	NoteVisibilityTeam    = "team"    // 有 ragchat:list 的坐席都能看到（默认）
	NoteVisibilityPrivate = "private" // 仅作者本人可见
)

// Conversation 对应表 biz_rag_conversation：一次会话（问答线程）。
type Conversation struct {
	database.TenantModel
	Title         string     `gorm:"column:title"`
	KBIDs         string     `gorm:"column:kb_ids"` // JSON 数组文本
	AppID         idgen.ID   `gorm:"column:app_id"`
	UserID        idgen.ID   `gorm:"column:user_id"`
	MessageCount  int        `gorm:"column:message_count"`
	Status        string     `gorm:"column:status"`
	LastMessageAt *time.Time `gorm:"column:last_message_at"`
}

func (Conversation) TableName() string { return "biz_rag_conversation" }

// Message 对应表 biz_rag_message：会话中的一条消息。
type Message struct {
	database.TenantModel
	ConversationID  idgen.ID `gorm:"column:conversation_id"`
	Role            string   `gorm:"column:role"`
	Content         string   `gorm:"column:content"`
	Citations       string   `gorm:"column:citations"` // JSON 数组文本
	Tokens          int      `gorm:"column:tokens"`
	LatencyMs       int      `gorm:"column:latency_ms"`
	Question        string   `gorm:"column:question"`  // 该回答对应的用户问题（供 ragops 知识缺口分析）
	TopScore        float64  `gorm:"column:top_score"` // 该回答的最高检索分（0 = 无引用 / 未命中）
	Feedback        string   `gorm:"column:feedback"`
	FeedbackComment string   `gorm:"column:feedback_comment"`
	GuardHit        string   `gorm:"column:guard_hit"`
	Trace           string   `gorm:"column:trace"` // 回答级链路 JSON（查询理解/检索/生成阶段）
}

func (Message) TableName() string { return "biz_rag_message" }

// PromptTemplate 对应表 biz_rag_prompt_template：可复用的系统提示词模板。
type PromptTemplate struct {
	database.TenantModel
	Name         string `gorm:"column:name"`
	Scene        string `gorm:"column:scene"`
	SystemPrompt string `gorm:"column:system_prompt"`
	Enabled      bool   `gorm:"column:enabled"`
}

func (PromptTemplate) TableName() string { return "biz_rag_prompt_template" }

// Ticket 对应表 biz_rag_ticket：转人工工单。
// Channel 是来源标识：站内会话为 "web"，外部渠道为该渠道的 provider。
// ChannelID / ExternalUser / ReplyTarget 只有渠道转人工时才有值，坐席回复据此回推到原渠道。
type Ticket struct {
	database.TenantModel
	ConversationID idgen.ID `gorm:"column:conversation_id"`
	Question       string   `gorm:"column:question"`
	Status         string   `gorm:"column:status"`
	AssigneeID     idgen.ID `gorm:"column:assignee_id"`
	Channel        string   `gorm:"column:channel"`
	Note           string   `gorm:"column:note"`
	ChannelID      idgen.ID `gorm:"column:channel_id"`
	ExternalUser   string   `gorm:"column:external_user"`
	ReplyTarget    string   `gorm:"column:reply_target"`
	// 首响 SLA：截止时间在创建工单时算好；first_reply_at 由坐席首次回复写入；
	// sla_notified_at 保证同一张单只催一次（定时扫描 + 手动扫描共用）。
	SlaDueAt      *time.Time `gorm:"column:sla_due_at"`
	FirstReplyAt  *time.Time `gorm:"column:first_reply_at"`
	ClosedAt      *time.Time `gorm:"column:closed_at"`
	SlaNotifiedAt *time.Time `gorm:"column:sla_notified_at"`
}

func (Ticket) TableName() string { return "biz_rag_ticket" }

// TicketNote 对应表 biz_rag_ticket_note：工单的内部备注 / 坐席协作评论。
// 独立于会话消息（biz_rag_message），终端用户在会话里看不到，只有后台坐席可见。
type TicketNote struct {
	database.TenantModel
	TicketID   idgen.ID `gorm:"column:ticket_id"`
	AuthorID   idgen.ID `gorm:"column:author_id"`
	AuthorName string   `gorm:"column:author_name"`
	Content    string   `gorm:"column:content"`
	// Visibility 是备注可见性：team（默认，有 ragchat:list 的坐席都能看）| private（仅作者本人）。
	Visibility string `gorm:"column:visibility"`
}

func (TicketNote) TableName() string { return "biz_rag_ticket_note" }
