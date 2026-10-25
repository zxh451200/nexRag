package ragdoc

import (
	"time"

	"nextrag--git/core/database"
	"nextrag--git/pkg/idgen"
)

// DocumentTag 对应表 biz_rag_document_tag：文档标签。
type DocumentTag struct {
	database.TenantModel
	DocumentID idgen.ID `gorm:"column:document_id"`
	Tag        string   `gorm:"column:tag"`
}

// TableName 指定表名。
func (DocumentTag) TableName() string { return "biz_rag_document_tag" }

// QAPair 对应表 biz_rag_qa_pair：知识库问答对。
type QAPair struct {
	database.TenantModel
	KBID        idgen.ID `gorm:"column:kb_id"`
	Question    string   `gorm:"column:question"`
	Answer      string   `gorm:"column:answer"`
	SourceDocID idgen.ID `gorm:"column:source_doc_id"`
	Enabled     bool     `gorm:"column:enabled"`
}

// TableName 指定表名。
func (QAPair) TableName() string { return "biz_rag_qa_pair" }

// Annotation 对应表 biz_rag_annotation：回答标注 / 纠错。
type Annotation struct {
	database.TenantModel
	MessageID idgen.ID `gorm:"column:message_id"`
	Question  string   `gorm:"column:question"`
	Answer    string   `gorm:"column:answer"`
	Corrected string   `gorm:"column:corrected"`
	Status    string   `gorm:"column:status"`
}

// TableName 指定表名。
func (Annotation) TableName() string { return "biz_rag_annotation" }

// SyncSource 对应表 biz_rag_sync_source：外部数据源接入配置。
type SyncSource struct {
	database.TenantModel
	KBID        idgen.ID   `gorm:"column:kb_id"`
	Kind        string     `gorm:"column:kind"`
	Name        string     `gorm:"column:name"`
	Config      string     `gorm:"column:config"`
	Enabled     bool       `gorm:"column:enabled"`
	Status      string     `gorm:"column:status"`
	LastSyncAt  *time.Time `gorm:"column:last_sync_at"`
	IntervalSec int        `gorm:"column:interval_sec"` // 同步间隔（秒），默认 86400；缺省走环境变量 NEXRAG_SELFHEAL_SYNC_INTERVAL_SEC
	// LastHash 存上次同步各条目的 {名称：sha256} JSON 映射，用于变更检测（可空）。
	LastHash string `gorm:"column:last_hash"`
	// LastCount 存上次同步抓到的条目总数。
	LastCount int `gorm:"column:last_count"`
}

// TableName 指定表名。
func (SyncSource) TableName() string { return "biz_rag_sync_source" }
