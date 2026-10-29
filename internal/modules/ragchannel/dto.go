package ragchannel

import (
	"encoding/json"
	"time"

	"nextrag--git/pkg/idgen"
)

// secretMask 与前端打码值一致；提交时不改动则保持原密文。
const secretMask = "********"

// View 是渠道接口返回的表示（ID 一律是字符串）。
type View struct {
	ID             idgen.ID        `json:"id"`
	Name           string          `json:"name"`
	Provider       string          `json:"provider"`
	AppID          string          `json:"appId"`
	AgentID        string          `json:"agentId"`
	Secret         string          `json:"secret"` // 打码
	Token          string          `json:"token"`
	AESKey         string          `json:"aesKey"`
	EncodingAESKey string          `json:"encodingAesKey"`
	Enabled        bool            `json:"enabled"`
	Config         json.RawMessage `json:"config"`
	CallbackURL    string          `json:"callbackUrl"` // 相对路径，前端拼 origin
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
}

// Form 是渠道新增 / 修改的请求体。
type Form struct {
	Name           string          `json:"name" binding:"required,max=255"`
	Provider       string          `json:"provider" binding:"required,oneof=wecom wechat_mp dingtalk feishu telegram slack"`
	AppID          string          `json:"appId" binding:"max=128"`
	AgentID        string          `json:"agentId" binding:"max=128"`
	Secret         string          `json:"secret"`
	Token          string          `json:"token" binding:"max=128"`
	AESKey         string          `json:"aesKey"`
	EncodingAESKey string          `json:"encodingAesKey" binding:"max=128"`
	Enabled        *bool           `json:"enabled"`
	Config         json.RawMessage `json:"config"`
}

// ListQuery 是列表查询条件。
type ListQuery struct {
	Keyword  string
	Provider string
	Page     int
	PageSize int
}

// BindingView 是渠道绑定的表示。
type BindingView struct {
	ID        idgen.ID  `json:"id"`
	ChannelID idgen.ID  `json:"channelId"`
	AppID     idgen.ID  `json:"appId"`
	AppName   string    `json:"appName"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// BindingForm 是渠道绑定的请求体。
type BindingForm struct {
	AppID   string `json:"appId" binding:"required"`
	Enabled *bool  `json:"enabled"`
}

// MessageView 是消息流水的表示。
type MessageView struct {
	ID             idgen.ID  `json:"id"`
	ChannelID      idgen.ID  `json:"channelId"`
	ExternalUserID string    `json:"externalUserId"`
	Direction      string    `json:"direction"`
	Content        string    `json:"content"`
	MsgID          string    `json:"msgId"`
	Status         string    `json:"status"`
	Reply          string    `json:"reply"`
	Error          string    `json:"error"`
	MediaKind      string    `json:"mediaKind"`
	MediaName      string    `json:"mediaName"`
	MediaKey       string    `json:"mediaKey"`
	MediaSize      int64     `json:"mediaSize"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// MessageQuery 是消息流水查询条件。
type MessageQuery struct {
	ChannelID idgen.ID
	Direction string
	Page      int
	PageSize  int
}

// SendForm 是主动出站消息的请求体。
type SendForm struct {
	To   string `json:"to" binding:"required,max=128"`
	Text string `json:"text" binding:"required,max=4000"`
}

// UserView 是渠道外部用户（biz_rag_channel_user）的表示（ID 一律字符串）。
type UserView struct {
	ID             idgen.ID  `json:"id"`
	ChannelID      idgen.ID  `json:"channelId"`
	ExternalUserID string    `json:"externalUserId"`
	Nickname       string    `json:"nickname"`
	BoundUserID    idgen.ID  `json:"boundUserId"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// UserForm 是外部用户维护（绑定）的请求体：PUT 语义，全量替换这两个可维护字段。
type UserForm struct {
	BoundUserID string `json:"boundUserId"`
	Nickname    string `json:"nickname" binding:"max=128"`
}

// UserQuery 是渠道外部用户列表查询条件。
type UserQuery struct {
	ChannelID idgen.ID
	Keyword   string
	Page      int
	PageSize  int
}
