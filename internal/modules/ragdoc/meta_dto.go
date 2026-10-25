package ragdoc

import (
	"time"

	"nextrag--git/pkg/idgen"
)

// TagView 是标签接口返回的表示。
type TagView struct {
	ID         idgen.ID  `json:"id"`
	DocumentID idgen.ID  `json:"documentId"`
	Tag        string    `json:"tag"`
	CreatedAt  time.Time `json:"createdAt"`
}

// TagForm 是新增标签的请求体。
type TagForm struct {
	Tag string `json:"tag" binding:"required,max=64"`
}

// QAPairView 是问答对接口返回的表示。
type QAPairView struct {
	ID          idgen.ID  `json:"id"`
	KBID        idgen.ID  `json:"kbId"`
	Question    string    `json:"question"`
	Answer      string    `json:"answer"`
	SourceDocID idgen.ID  `json:"sourceDocId"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// QAPairForm 是新增 / 修改问答对的请求体。
type QAPairForm struct {
	KBID        string `json:"kbId" binding:"required"`
	Question    string `json:"question" binding:"required,max=1024"`
	Answer      string `json:"answer"`
	SourceDocID string `json:"sourceDocId"`
	Enabled     *bool  `json:"enabled"`
}

// QAPairListQuery 是问答对列表查询条件。
type QAPairListQuery struct {
	Keyword  string
	KBID     idgen.ID
	Page     int
	PageSize int
}

// AnnotationView 是标注接口返回的表示。
type AnnotationView struct {
	ID        idgen.ID  `json:"id"`
	MessageID idgen.ID  `json:"messageId"`
	Question  string    `json:"question"`
	Answer    string    `json:"answer"`
	Corrected string    `json:"corrected"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AnnotationForm 是新增 / 修改标注的请求体。
type AnnotationForm struct {
	MessageID string `json:"messageId"`
	Question  string `json:"question" binding:"required,max=1024"`
	Answer    string `json:"answer"`
	Corrected string `json:"corrected"`
	Status    string `json:"status"`
}

// AnnotationListQuery 是标注列表查询条件。
type AnnotationListQuery struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
}

// SyncSourceView 是数据源接口返回的表示；config 里的密钥一律打码。
type SyncSourceView struct {
	ID          idgen.ID          `json:"id"`
	KBID        idgen.ID          `json:"kbId"`
	Kind        string            `json:"kind"`
	Name        string            `json:"name"`
	Config      map[string]string `json:"config"`
	Enabled     bool              `json:"enabled"`
	Status      string            `json:"status"`
	LastSyncAt  *time.Time        `json:"lastSyncAt"`
	IntervalSec int               `json:"intervalSec"` // 同步间隔（秒）
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

// SyncRunView 是一次同步的执行结果：在数据源信息之上带上本次计数与告警，不破坏既有字段。
type SyncRunView struct {
	SyncSourceView
	Added    int      `json:"added"`              // 本次新增的文档数
	Updated  int      `json:"updated"`            // 本次更新（内容变更）的文档数
	Skipped  int      `json:"skipped"`            // 本次内容未变更而跳过的条数
	Total    int      `json:"total"`              // 本次拉取到的条目总数
	Error    string   `json:"error,omitempty"`    // 失败时的错误说明
	Warnings []string `json:"warnings,omitempty"` // 单个条目失败 / 跳过的说明
}

// SyncSourceForm 是新增 / 修改数据源的请求体；config 键值写入时按密文存储。
type SyncSourceForm struct {
	KBID        string            `json:"kbId" binding:"required"`
	Kind        string            `json:"kind" binding:"required,max=32"`
	Name        string            `json:"name" binding:"required,max=128"`
	Config      map[string]string `json:"config"`
	Enabled     *bool             `json:"enabled"`
	IntervalSec *int              `json:"intervalSec"` // 同步间隔（秒），缺省走环境变量 NEXRAG_SELFHEAL_SYNC_INTERVAL_SEC
}

// SyncSourceListQuery 是数据源列表查询条件。
type SyncSourceListQuery struct {
	Keyword  string
	KBID     idgen.ID
	Page     int
	PageSize int
}

// AutoTagView 是单文档自动打标签的结果。
type AutoTagView struct {
	Added []string `json:"added"`
}

// AutoTagBatchForm 是批量自动打标签的请求体（一次最多 50 个文档）。
type AutoTagBatchForm struct {
	IDs []string `json:"ids" binding:"required,min=1,max=50"`
}

// AutoTagBatchView 是批量自动打标签的结果：total 是新增标签总数，added 是每个文档新增的标签（按文档 ID 归类）。
type AutoTagBatchView struct {
	Total int                 `json:"total"`
	Added map[string][]string `json:"added"`
}
