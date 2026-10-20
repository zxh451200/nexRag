// Package ragvoice 提供可选的语音能力：ASR（语音转文字）与 TTS（文字转语音）服务配置，
// 通过 OpenAI 兼容的 /audio/transcriptions 与 /audio/speech 转发。api_key 加密存储、读取打码。
//
// 表：biz_rag_voice_profile。
package ragvoice

import (
	"nextrag--git/core/database"
)

// kind 取值。
const (
	KindASR = "asr" // 语音识别
	KindTTS = "tts" // 语音合成
)

// Profile 对应表 biz_rag_voice_profile：一条 ASR / TTS 服务配置。
type Profile struct {
	database.TenantModel
	Name      string `gorm:"column:name"`
	Kind      string `gorm:"column:kind"`     // asr|tts
	Provider  string `gorm:"column:provider"` // openai|qwen|...（展示用）
	BaseURL   string `gorm:"column:base_url"` // OpenAI 兼容地址
	Model     string `gorm:"column:model"`
	Voice     string `gorm:"column:voice"`   // 默认音色（TTS）
	APIKey    string `gorm:"column:api_key"` // 加密存储（enc:v1:）
	Enabled   bool   `gorm:"column:enabled"`
	IsDefault bool   `gorm:"column:is_default"`
}

// TableName 指定表名。
func (Profile) TableName() string { return "biz_rag_voice_profile" }
