package ragapi

import (
	"time"

	"nextrag--git/internal/ragusage"
	"nextrag--git/pkg/idgen"
)

// KeyView 是 API Key 的表示（永不返回明文，只给前缀）。
type KeyView struct {
	ID         idgen.ID   `json:"id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"keyPrefix"`
	Scopes     string     `json:"scopes"`
	KBIDs      []idgen.ID `json:"kbIds"`
	Model      string     `json:"model"`
	Enabled    bool       `json:"enabled"`
	QuotaDaily int        `json:"quotaDaily"`
	ExpireAt   *time.Time `json:"expireAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

// KeyForm 是 API Key 新增 / 修改的请求体。
type KeyForm struct {
	Name       string     `json:"name" binding:"required,max=255"`
	Scopes     string     `json:"scopes" binding:"max=64"`
	KBIDs      []idgen.ID `json:"kbIds"`
	Model      string     `json:"model" binding:"max=255"`
	Enabled    bool       `json:"enabled"`
	QuotaDaily int        `json:"quotaDaily" binding:"gte=0"`
	ExpireAt   *string    `json:"expireAt"`
}

// KeyCreated 是创建响应：附一次性的明文 key。
type KeyCreated struct {
	KeyView
	Key string `json:"key"`
}

// KeyQuery 是 API Key 列表查询条件。
type KeyQuery struct {
	Keyword  string
	Enabled  *bool
	Page     int
	PageSize int
}

// QuotaView 是配额的表示。
type QuotaView struct {
	ID            idgen.ID  `json:"id"`
	Scope         string    `json:"scope"`
	RefID         string    `json:"refId"`
	DailyTokens   int64     `json:"dailyTokens"`
	DailyRequests int64     `json:"dailyRequests"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// QuotaForm 是配额新增 / 修改的请求体。
type QuotaForm struct {
	Scope         string `json:"scope" binding:"required,oneof=key user tenant"`
	RefID         string `json:"refId" binding:"max=64"`
	DailyTokens   int64  `json:"dailyTokens" binding:"gte=0"`
	DailyRequests int64  `json:"dailyRequests" binding:"gte=0"`
	Enabled       bool   `json:"enabled"`
}

// QuotaQuery 是配额列表查询条件。
type QuotaQuery struct {
	Scope    string
	Keyword  string
	Page     int
	PageSize int
}

// UsageResponse 是用量看板数据：明细行 + 汇总。
type UsageResponse struct {
	Rows []ragusage.Daily `json:"rows"`
	Sum  ragusage.Sum     `json:"sum"`
}

// ModelItem 是对外 GET /v1/models 返回的单条模型（OpenAI 语义）。
type ModelItem struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}
