package ragkb

import (
	"time"

	"nextrag--git/pkg/idgen"
)

// View 是接口返回的表示。
type View struct {
	ID              idgen.ID  `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	EngineDatasetID string    `json:"engineDatasetId"`
	EmbeddingModel  string    `json:"embeddingModel"`
	ChunkMethod     string    `json:"chunkMethod"`
	ChunkTokenNum   int       `json:"chunkTokenNum"`
	Similarity      float64   `json:"similarity"`
	VectorWeight    float64   `json:"vectorWeight"`
	DocCount        int       `json:"docCount"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// Form 是新增 / 修改的请求体。
type Form struct {
	Name           string  `json:"name" binding:"required,max=255"`
	Description    string  `json:"description"`
	EmbeddingModel string  `json:"embeddingModel" binding:"max=255"`
	ChunkMethod    string  `json:"chunkMethod" binding:"max=64"`
	ChunkTokenNum  int     `json:"chunkTokenNum"`
	Similarity     float64 `json:"similarity"`
	VectorWeight   float64 `json:"vectorWeight"`
}

// ListQuery 是列表查询条件。
type ListQuery struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
}

// RetrieveForm 是检索测试请求。
type RetrieveForm struct {
	Question string `json:"question" binding:"required,max=2000"`
	TopK     int    `json:"topK"`
}

// RetrieveChunk 是一条命中分块。
type RetrieveChunk struct {
	ID         string  `json:"id"`
	DocumentID string  `json:"documentId"`
	Content    string  `json:"content"`
	Score      float64 `json:"score"`
}
