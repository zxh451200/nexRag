package ragdoc

import (
	"time"

	"nextrag--git/pkg/idgen"
)

// View 是接口返回的表示。
type View struct {
	ID          idgen.ID   `json:"id"`
	KBID        idgen.ID   `json:"kbId"`
	Title       string     `json:"title"`
	Filename    string     `json:"filename"`
	ContentType string     `json:"contentType"`
	Size        int64      `json:"size"`
	ContentHash string     `json:"contentHash"`
	Version     int        `json:"version"`
	EngineDocID string     `json:"engineDocId"`
	StorageKey  string     `json:"storageKey"`
	Status      string     `json:"status"`
	Progress    float64    `json:"progress"`
	ChunkCount  int        `json:"chunkCount"`
	Enabled     bool       `json:"enabled"`
	LastError   string     `json:"lastError"`
	HasText     bool       `json:"hasText"`
	TextChars   int        `json:"textChars"`
	TextSource  string     `json:"textSource"`
	ExpireAt    *time.Time `json:"expireAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// Form 是新增 / 修改的请求体；新增时 content 为 base64 文件字节。
type Form struct {
	KBID        string  `json:"kbId" binding:"required"`
	Title       string  `json:"title" binding:"required,max=500"`
	Filename    string  `json:"filename" binding:"max=500"`
	ContentType string  `json:"contentType" binding:"max=150"`
	Content     string  `json:"content"` // base64；新增必填
	ExpireAt    *string `json:"expireAt"`
}

// ListQuery 是列表查询条件。
type ListQuery struct {
	Keyword  string
	KBID     idgen.ID
	Status   string
	Expired  *bool
	Page     int
	PageSize int
}

// ChunkView 是一条分块（供分块可视化编辑）。
type ChunkView struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Enabled bool   `json:"enabled"`
	Index   int    `json:"index"`
}

// TextView 是文档正文（原文抽取 / OCR / 人工校对）。
type TextView struct {
	Text   string `json:"text"`
	Source string `json:"source"`
	Chars  int    `json:"chars"`
}

// SaveTextForm 是保存正文（可选重新入库）的请求体。
type SaveTextForm struct {
	Text     string `json:"text"`
	Reingest bool   `json:"reingest"`
}

// MultiImageItem 是多图文档中的一张图片（base64）。
type MultiImageItem struct {
	Filename    string `json:"filename" binding:"max=500"`
	ContentType string `json:"contentType" binding:"max=150"`
	Content     string `json:"content" binding:"required"`
}

// MultiImageForm 是多图合成文档的请求体：逐张 OCR 后合并为一份文本文档。
type MultiImageForm struct {
	KBID     string           `json:"kbId" binding:"required"`
	Title    string           `json:"title" binding:"required,max=500"`
	Images   []MultiImageItem `json:"images" binding:"required,min=1,max=10"`
	ExpireAt *string          `json:"expireAt"`
}
