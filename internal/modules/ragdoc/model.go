// Package ragdoc 管理知识库文档：上传 -> 送引擎解析 -> 追踪解析进度。
// 表 biz_rag_document。内容以 base64 传入（也支持对象存储 + 分片上传）。
package ragdoc

import (
	"time"

	"nextrag--git/core/database"
	"nextrag--git/pkg/idgen"
)

// Document 对应表 biz_rag_document。
type Document struct {
	database.TenantModel
	KBID        idgen.ID   `gorm:"column:kb_id"`
	Title       string     `gorm:"column:title"`
	Filename    string     `gorm:"column:filename"`
	ContentType string     `gorm:"column:content_type"`
	Size        int64      `gorm:"column:size"`
	ContentHash string     `gorm:"column:content_hash"`
	Version     int        `gorm:"column:version"`
	EngineDocID string     `gorm:"column:engine_doc_id"`
	StorageKey  string     `gorm:"column:storage_key"`
	Status      string     `gorm:"column:status"`
	Progress    float64    `gorm:"column:progress"`
	ChunkCount  int        `gorm:"column:chunk_count"`
	Enabled     bool       `gorm:"column:enabled"`
	LastError   string     `gorm:"column:last_error"`
	ContentText string     `gorm:"column:content_text"` // 抽取 / OCR / 人工校对后的正文（可为空）
	TextChars   int        `gorm:"column:text_chars"`   // 正文字符数（列表展示，不加载正文）
	TextSource  string     `gorm:"column:text_source"`  // file | ocr | manual | ""
	ExpireAt    *time.Time `gorm:"column:expire_at"`
}

// TableName 指定表名。
func (Document) TableName() string { return "biz_rag_document" }
