package ragmodel

import (
	"time"

	"nextrag--git/pkg/idgen"
)

// View 是接口返回的表示（ID 一律是字符串；API key 打码）。
type View struct {
	ID        idgen.ID  `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Provider  string    `json:"provider"`
	BaseURL   string    `json:"baseUrl"`
	Model     string    `json:"model"`
	APIKey    string    `json:"apiKey"` // 已设置时返回 ********，否则空
	Dimension int       `json:"dimension"`
	Enabled   bool      `json:"enabled"`
	IsDefault bool      `json:"isDefault"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Form 是新增 / 修改的请求体。apiKey 为空或等于打码值时表示保持不变。
type Form struct {
	Kind      string `json:"kind" binding:"required,max=32"`
	Name      string `json:"name" binding:"required,max=255"`
	Provider  string `json:"provider" binding:"max=64"`
	BaseURL   string `json:"baseUrl" binding:"max=500"`
	Model     string `json:"model" binding:"max=255"`
	APIKey    string `json:"apiKey" binding:"max=2000"`
	Dimension int    `json:"dimension"`
	Enabled   bool   `json:"enabled"`
	IsDefault bool   `json:"isDefault"`
}

// ListQuery 是列表查询条件；Filters 的键是固定的列名（来自生成代码，不来自请求）。
type ListQuery struct {
	Keyword  string
	Kind     string
	Page     int
	PageSize int
}
