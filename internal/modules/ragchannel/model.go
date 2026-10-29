// Package ragchannel 实现 IM 渠道接入：渠道凭据、渠道→问答应用绑定、外部用户与消息流水，
// 以及企业微信 / 公众号 / 钉钉 / 飞书 / Telegram / Slack 的匿名回调（验签 + 检索问答 + 出站回复）。
//
// 表：biz_rag_channel / biz_rag_channel_binding / biz_rag_channel_user / biz_rag_channel_message。
// secret 用 core/secret 加密存储（enc:v1:），读取时打码。
package ragchannel

import (
	"nextrag--git/core/database"
	"nextrag--git/pkg/idgen"
)

// provider 取值。
const (
	ProviderWecom    = "wecom"     // 企业微信
	ProviderWechatMP = "wechat_mp" // 微信公众号
	ProviderDingtalk = "dingtalk"  // 钉钉
	ProviderFeishu   = "feishu"    // 飞书
	ProviderTelegram = "telegram"  // Telegram Bot
	ProviderSlack    = "slack"     // Slack（Events API + Web API）
)

// 消息方向。
const (
	DirectionIn  = "in"
	DirectionOut = "out"
)

// 消息状态。
const (
	StatusReceived = "received"
	StatusReplied  = "replied"
	StatusFailed   = "failed"
	StatusSkipped  = "skipped"
	// StatusHandoff 表示这条入站提问已转人工（不再自动答，等坐席回复回推）。
	StatusHandoff = "handoff"
)

// Channel 对应表 biz_rag_channel：一个 IM 渠道的凭据与扩展配置。
type Channel struct {
	database.TenantModel
	Name           string `gorm:"column:name"`
	Provider       string `gorm:"column:provider"`         // wecom|wechat_mp|dingtalk|feishu|telegram|slack
	AppID          string `gorm:"column:app_id"`           // 渠道侧应用标识（CorpID / AppID）
	AgentID        string `gorm:"column:agent_id"`         // 企微 AgentId 等
	Secret         string `gorm:"column:secret"`           // 加密存储（enc:v1:）
	Token          string `gorm:"column:token"`            // 回调签名 token
	AESKey         string `gorm:"column:aes_key"`          // 部分 provider 的加密密钥
	EncodingAESKey string `gorm:"column:encoding_aes_key"` // base64 43 位，AES-CBC 用
	Enabled        bool   `gorm:"column:enabled"`
	Config         string `gorm:"column:config"` // JSON 扩展配置
}

// TableName 指定表名。
func (Channel) TableName() string { return "biz_rag_channel" }

// Binding 对应表 biz_rag_channel_binding：渠道 → 问答应用（ragapp）的绑定。
type Binding struct {
	database.TenantModel
	ChannelID idgen.ID `gorm:"column:channel_id"`
	AppID     idgen.ID `gorm:"column:app_id"`
	Enabled   bool     `gorm:"column:enabled"`
}

// TableName 指定表名。
func (Binding) TableName() string { return "biz_rag_channel_binding" }

// User 对应表 biz_rag_channel_user：渠道外部用户与站内用户的绑定关系。
type User struct {
	database.TenantModel
	ChannelID      idgen.ID `gorm:"column:channel_id"`
	ExternalUserID string   `gorm:"column:external_user_id"`
	Nickname       string   `gorm:"column:nickname"`
	BoundUserID    idgen.ID `gorm:"column:bound_user_id"`
}

// TableName 指定表名。
func (User) TableName() string { return "biz_rag_channel_user" }

// Message 对应表 biz_rag_channel_message：进出站消息流水。
// Error 只在出站失败时有值，记下发不出去的原因（渠道停用、token 失效、上游报错等）。
type Message struct {
	database.TenantModel
	ChannelID      idgen.ID `gorm:"column:channel_id"`
	ExternalUserID string   `gorm:"column:external_user_id"`
	Direction      string   `gorm:"column:direction"` // in|out
	Content        string   `gorm:"column:content"`
	MsgID          string   `gorm:"column:msg_id"`
	Status         string   `gorm:"column:status"`
	Reply          string   `gorm:"column:reply"`
	Error          string   `gorm:"column:error"`
	// 媒体消息：kind=image|file|voice；name 是展示名；key 是对象存储键（未落盘为空）；size 字节数。
	MediaKind string `gorm:"column:media_kind"`
	MediaName string `gorm:"column:media_name"`
	MediaKey  string `gorm:"column:media_key"`
	MediaSize int64  `gorm:"column:media_size"`
}

// TableName 指定表名。
func (Message) TableName() string { return "biz_rag_channel_message" }
