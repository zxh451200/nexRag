// Package ragmodel 管理 RAG 的模型与引擎接入配置。
// 表 biz_rag_model 既存 LLM / embedding / rerank 等模型，也存 kind=engine 的引擎配置。
// API key 用 core/secret 加密存储，读取时打码返回。
package ragmodel

import (
	"nextrag--git/core/database"
)

// 模型种类。
const (
	KindLLM       = "llm"
	KindEmbedding = "embedding"
	KindRerank    = "rerank"
	KindASR       = "asr"
	KindTTS       = "tts"
	KindOCR       = "ocr"
	KindEngine    = "engine" // 引擎适配器配置（provider = ragflow / native）
)

// Model 对应表 biz_rag_model。
type Model struct {
	database.TenantModel
	Kind      string `gorm:"column:kind"`      // llm|embedding|rerank|asr|tts|ocr|engine
	Name      string `gorm:"column:name"`      // 展示名
	Provider  string `gorm:"column:provider"`  // openai|qwen|bge|ragflow|native|...
	BaseURL   string `gorm:"column:base_url"`  // OpenAI 兼容地址；engine 行为引擎地址
	Model     string `gorm:"column:model"`     // 模型标识（如 bge-m3）
	APIKey    string `gorm:"column:api_key"`   // 加密存储（enc:v1:）
	Dimension int    `gorm:"column:dimension"` // embedding 维度
	Enabled   bool   `gorm:"column:enabled"`
	IsDefault bool   `gorm:"column:is_default"`
}

// TableName 指定表名。
func (Model) TableName() string { return "biz_rag_model" }
