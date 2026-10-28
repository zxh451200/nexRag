package ragchat

import (
	"encoding/json"
	"time"

	"nextrag--git/pkg/idgen"
)

// ConversationView 是会话的接口表示（ID 一律是字符串）。
type ConversationView struct {
	ID            idgen.ID   `json:"id"`
	Title         string     `json:"title"`
	KBIDs         []string   `json:"kbIds"`
	AppID         idgen.ID   `json:"appId"`
	UserID        idgen.ID   `json:"userId"`
	MessageCount  int        `json:"messageCount"`
	Status        string     `json:"status"`
	LastMessageAt *time.Time `json:"lastMessageAt"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

// ConversationForm 是新建会话的请求体。
type ConversationForm struct {
	Title string   `json:"title" binding:"max=255"`
	KBIDs []string `json:"kbIds"`
}

// ConversationQuery 是会话列表查询条件。
type ConversationQuery struct {
	Keyword  string
	Page     int
	PageSize int
}

// ConversationDetail 是会话详情：会话本身 + 最近若干条消息。
type ConversationDetail struct {
	Conversation ConversationView `json:"conversation"`
	Messages     []MessageView    `json:"messages"`
}

// MessageView 是消息的接口表示。
type MessageView struct {
	ID              idgen.ID        `json:"id"`
	ConversationID  idgen.ID        `json:"conversationId"`
	Role            string          `json:"role"`
	Content         string          `json:"content"`
	Citations       json.RawMessage `json:"citations"`
	Tokens          int             `json:"tokens"`
	LatencyMs       int             `json:"latencyMs"`
	Feedback        string          `json:"feedback"`
	FeedbackComment string          `json:"feedbackComment"`
	GuardHit        string          `json:"guardHit"`
	Trace           json.RawMessage `json:"trace,omitempty"`
	CreatedAt       time.Time       `json:"createdAt"`
}

// StreamRequest 是 SSE 问答（POST /ragchats/stream）的请求体。
type StreamRequest struct {
	ConversationID string   `json:"conversationId"`
	Question       string   `json:"question" binding:"required,max=4000"`
	KBIDs          []string `json:"kbIds"`
	TopK           int      `json:"topK" binding:"max=50"`
	SystemPrompt   string   `json:"systemPrompt"`
	// GraphRAG 开启图谱增强检索（native 引擎按实体 1-hop 扩展查询；外部引擎透传给引擎）。
	GraphRAG bool `json:"graphRag"`
}

// FeedbackForm 是消息反馈请求体；rating 取 up / down。
type FeedbackForm struct {
	Rating  string `json:"rating" binding:"required,oneof=up down"`
	Comment string `json:"comment" binding:"max=500"`
}

// TicketForm 是转人工请求体。
type TicketForm struct {
	Question string `json:"question" binding:"max=4000"`
	Note     string `json:"note" binding:"max=1000"`
}

// TicketUpdateForm 是工单更新请求体（改状态 / 指派）。
type TicketUpdateForm struct {
	Status     string `json:"status" binding:"omitempty,oneof=open processing closed"`
	AssigneeID string `json:"assigneeId"`
}

// TicketReplyForm 是坐席回复请求体。
type TicketReplyForm struct {
	Content string `json:"content" binding:"required,max=4000"`
}

// TicketNoteForm 是新增内部备注的请求体。
type TicketNoteForm struct {
	Content    string `json:"content" binding:"required,max=2000"`
	Visibility string `json:"visibility" binding:"omitempty,oneof=team private"`
}

// MentionCandidate 是 @ 补全的候选项：只回用户名与昵称，不带手机号/邮箱等资料。
type MentionCandidate struct {
	Username string `json:"username"`
	Nickname string `json:"nickname"`
}

// TicketNoteView 是内部备注的接口表示。
type TicketNoteView struct {
	ID         idgen.ID  `json:"id"`
	TicketID   idgen.ID  `json:"ticketId"`
	AuthorID   idgen.ID  `json:"authorId"`
	AuthorName string    `json:"authorName"`
	Content    string    `json:"content"`
	Visibility string    `json:"visibility"` // team | private
	Mentions   int       `json:"mentions"`   // 本次 @ 提及实际发出的站内通知条数
	CreatedAt  time.Time `json:"createdAt"`
}

// TicketDeliveryView 是工单最近一次「回复回推渠道」的结果。
// 只有渠道工单（channelId/replyTarget 有值）才有；failed 时 error 里是外发失败原因，可一键重发。
type TicketDeliveryView struct {
	Status string    `json:"status"`
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
}

// TicketView 是工单的接口表示。
type TicketView struct {
	ID             idgen.ID            `json:"id"`
	ConversationID idgen.ID            `json:"conversationId"`
	Question       string              `json:"question"`
	Status         string              `json:"status"`
	AssigneeID     idgen.ID            `json:"assigneeId"`
	Channel        string              `json:"channel"`
	Note           string              `json:"note"`
	ChannelID      idgen.ID            `json:"channelId"`
	ExternalUser   string              `json:"externalUser"`
	ReplyTarget    string              `json:"replyTarget"`
	Replyable      bool                `json:"replyable"` // 坐席回复能否原路发回渠道
	Delivery       *TicketDeliveryView `json:"delivery,omitempty"`
	SlaDueAt       *time.Time          `json:"slaDueAt,omitempty"`
	FirstReplyAt   *time.Time          `json:"firstReplyAt,omitempty"`
	ClosedAt       *time.Time          `json:"closedAt,omitempty"`
	// SlaStatus 取值 pending | met | breached | overdue；未设 SLA 时为空串
	SlaStatus string    `json:"slaStatus"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// TicketQuery 是工单列表查询条件。
type TicketQuery struct {
	Status   string
	Channel  string
	Keyword  string
	Page     int
	PageSize int
}

// PromptView 是提示词模板的接口表示。
type PromptView struct {
	ID           idgen.ID  `json:"id"`
	Name         string    `json:"name"`
	Scene        string    `json:"scene"`
	SystemPrompt string    `json:"systemPrompt"`
	Enabled      bool      `json:"enabled"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// PromptForm 是提示词模板的请求体。
type PromptForm struct {
	Name         string `json:"name" binding:"required,max=255"`
	Scene        string `json:"scene" binding:"max=64"`
	SystemPrompt string `json:"systemPrompt"`
	Enabled      bool   `json:"enabled"`
}
