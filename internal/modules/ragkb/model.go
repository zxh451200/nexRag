// Package ragkb 管理知识库：每个知识库在引擎侧对应一个 dataset。
// 表 biz_rag_kb；新建/修改时同步到引擎并记录 engine_dataset_id。
package ragkb

import (
	"nextrag--git/core/database"
)

// 知识库状态。
const (
	StatusPending = "pending" // 已建库，尚未在引擎侧就绪（引擎未配置或调用失败）
	StatusReady   = "ready"   // 引擎侧 dataset 已就绪
	StatusError   = "error"   // 引擎调用失败，可在页面重试同步
)

// KB 对应表 biz_rag_kb。
type KB struct {
	database.TenantModel
	Name            string  `gorm:"column:name"`
	Description     string  `gorm:"column:description"`
	EngineDatasetID string  `gorm:"column:engine_dataset_id"`
	EmbeddingModel  string  `gorm:"column:embedding_model"`
	ChunkMethod     string  `gorm:"column:chunk_method"`
	ChunkTokenNum   int     `gorm:"column:chunk_token_num"`
	Similarity      float64 `gorm:"column:similarity"`
	VectorWeight    float64 `gorm:"column:vector_weight"`
	DocCount        int     `gorm:"column:doc_count"`
	Status          string  `gorm:"column:status"`
}

// TableName 指定表名。
func (KB) TableName() string { return "biz_rag_kb" }
