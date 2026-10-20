// Package ragapi 提供 OpenAI 兼容的对外 API（/api/v1/v1/...）与控制面的 API Key / 配额管理。
// 表 biz_rag_api_key、biz_rag_quota、biz_rag_user_usage；用量走 internal/ragusage 的 biz_rag_usage_daily。
package ragapi

import (
	"time"

	"nextrag--git/core/database"
)

// 配额维度。
const (
	ScopeKey    = "key"
	ScopeUser   = "user"
	ScopeTenant = "tenant"
)

// 作用域（逗号分隔）。
const (
	ScopeChat       = "chat"
	ScopeEmbeddings = "embeddings"
	ScopeRerank     = "rerank"
)

// APIKey 对应表 biz_rag_api_key：只存 sha256(key)，明文仅在创建时返回一次。
type APIKey struct {
	database.TenantModel
	Name         string     `gorm:"column:name"`
	KeyPrefix    string     `gorm:"column:key_prefix"`
	KeyHash      string     `gorm:"column:key_hash"`
	Scopes       string     `gorm:"column:scopes"`
	KBIDs        string     `gorm:"column:kb_ids"`
	Model        string     `gorm:"column:model"`
	Enabled      bool       `gorm:"column:enabled"`
	QuotaDaily   int        `gorm:"column:quota_daily"`
	UsedDay      string     `gorm:"column:used_day"`
	UsedRequests int64      `gorm:"column:used_requests"`
	UsedTokens   int64      `gorm:"column:used_tokens"`
	ExpireAt     *time.Time `gorm:"column:expire_at"`
	LastUsedAt   *time.Time `gorm:"column:last_used_at"`
}

// TableName 指定表名。
func (APIKey) TableName() string { return "biz_rag_api_key" }

// Quota 对应表 biz_rag_quota：按维度设置的每日上限（0 = 不限）。
type Quota struct {
	database.TenantModel
	Scope         string `gorm:"column:scope"`
	RefID         string `gorm:"column:ref_id"`
	DailyTokens   int64  `gorm:"column:daily_tokens"`
	DailyRequests int64  `gorm:"column:daily_requests"`
	Enabled       bool   `gorm:"column:enabled"`
}

// TableName 指定表名。
func (Quota) TableName() string { return "biz_rag_quota" }

// UserUsage 对应表 biz_rag_user_usage。
type UserUsage struct {
	database.TenantModel
	Day      string `gorm:"column:day"`
	UserRef  string `gorm:"column:user_ref"`
	Requests int64  `gorm:"column:requests"`
	Tokens   int64  `gorm:"column:tokens"`
}

// TableName 指定表名。
func (UserUsage) TableName() string { return "biz_rag_user_usage" }
