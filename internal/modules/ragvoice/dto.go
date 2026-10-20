package ragvoice

import (
	"time"

	"nextrag--git/pkg/idgen"
)

// apiKeyMask 与前端打码值一致。
const apiKeyMask = "********"

// View 是语音服务配置的表示。
type View struct {
	ID        idgen.ID  `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Provider  string    `json:"provider"`
	BaseURL   string    `json:"baseUrl"`
	Model     string    `json:"model"`
	Voice     string    `json:"voice"`
	APIKey    string    `json:"apiKey"` // 打码
	Enabled   bool      `json:"enabled"`
	IsDefault bool      `json:"isDefault"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Form 是新增 / 修改的请求体。
type Form struct {
	Name      string `json:"name" binding:"required,max=255"`
	Kind      string `json:"kind" binding:"required,oneof=asr tts"`
	Provider  string `json:"provider" binding:"max=32"`
	BaseURL   string `json:"baseUrl" binding:"max=255"`
	Model     string `json:"model" binding:"max=128"`
	Voice     string `json:"voice" binding:"max=64"`
	APIKey    string `json:"apiKey"`
	Enabled   *bool  `json:"enabled"`
	IsDefault *bool  `json:"isDefault"`
}

// ListQuery 是列表查询条件。
type ListQuery struct {
	Keyword  string
	Kind     string
	Page     int
	PageSize int
}

// TranscribeResult 是转写结果。
type TranscribeResult struct {
	Text string `json:"text"`
}

// SpeechForm 是合成请求体。
type SpeechForm struct {
	Text  string `json:"text" binding:"required,max=5000"`
	Voice string `json:"voice" binding:"max=64"`
}
