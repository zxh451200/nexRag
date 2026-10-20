// Package ragengine 是 RAG 引擎适配层：把「知识库 / 文档 / 检索」抽象成统一接口，
// 由具体引擎（默认 ragflow，预留 native）实现。控制面只依赖本包接口，
// 便于在不改业务代码的前提下替换引擎。所有引擎侧 ID 都是字符串。
package ragengine

import (
	"context"
	"errors"
)

// 分类错误：调用方只看到这些，上游响应体与细节不外泄。
var (
	ErrDisabled       = errors.New("ragengine: disabled")
	ErrBadInput       = errors.New("ragengine: bad input")
	ErrNotFound       = errors.New("ragengine: not found")
	ErrUpstream       = errors.New("ragengine: upstream error")
	ErrTimeout        = errors.New("ragengine: upstream timeout")
	ErrNotImplemented = errors.New("ragengine: not implemented")
)

// Capabilities 描述引擎支持的能力，供控制面按需启用 / 隐藏功能。
type Capabilities struct {
	HybridSearch bool // 关键词 + 向量混合检索
	Rerank       bool // 语义重排
	GraphRAG     bool // 知识图谱增强
	ChunkEdit    bool // 分块可视化编辑
	NL2SQL       bool // 结构化问答
	Multimodal   bool // 图片 / 表格理解
}

// Dataset 是一个知识库在引擎中的落地形态。
type Dataset struct {
	ID             string // 引擎侧 dataset id（新建时为空）
	Name           string
	Description    string
	ChunkMethod    string  // 分块方式（naive / qa / manual / paper / book ...），空则引擎默认
	ChunkTokenNum  int     // 分块大小（token 数），0 表示引擎默认
	Similarity     float64 // 相似度阈值（0-1），0 表示默认
	VectorWeight   float64 // 向量权重（0-1），0 表示默认
	EmbeddingModel string  // 引擎侧 embedding 模型标识
}

// IngestRequest 是把一份文档送入引擎的请求。
type IngestRequest struct {
	DatasetID   string
	DocID       string // 业务侧稳定 ID（雪花字符串），写入命名为便于映射
	Name        string
	Filename    string
	ContentType string
	Data        []byte            // 原始文件字节
	Meta        map[string]string // 附加元数据（供检索过滤）
}

// IngestResult 是入队结果。
type IngestResult struct {
	EngineDocID string
	Status      string
}

// 文档在引擎侧的处理状态。
const (
	StatusPending = "pending"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
)

// IngestStatus 是文档解析进度。
type IngestStatus struct {
	EngineDocID string
	Status      string
	Progress    float64 // 0-1
	Message     string
	ChunkCount  int
	Error       string
}

// RetrieveQuery 是一次检索请求。
type RetrieveQuery struct {
	DatasetIDs []string
	Question   string
	TopK       int
	Similarity float64
	Rerank     bool
	// GraphRAG 请求图谱增强检索（仅当引擎开启图谱、且图可用时生效）。默认 false，与既有调用保持兼容。
	GraphRAG bool
	// AllowDocIDs 非空时只在这些引擎文档内检索：控制面按数据范围 / ACL 算好后下推，检索期强制过滤。
	AllowDocIDs []string
	Meta        map[string]string
}

// Chunk 是一个检索命中 / 分块。
type Chunk struct {
	ID         string
	DocumentID string
	Content    string
	Enabled    bool
	Score      float64
	Index      int
}

// RetrieveResult 是检索结果。
type RetrieveResult struct {
	Chunks []Chunk
	Total  int
}

// Engine 是 RAG 引擎适配接口。
type Engine interface {
	Name() string
	Capabilities(ctx context.Context) Capabilities
	UpsertDataset(ctx context.Context, ds Dataset) (string, error)
	DeleteDataset(ctx context.Context, datasetID string) error
	Ingest(ctx context.Context, req IngestRequest) (IngestResult, error)
	IngestStatus(ctx context.Context, datasetID, engineDocID string) (IngestStatus, error)
	Retrieve(ctx context.Context, q RetrieveQuery) (RetrieveResult, error)
	DeleteDocument(ctx context.Context, datasetID, engineDocID string) error
	ListChunks(ctx context.Context, datasetID, engineDocID string) ([]Chunk, error)
	UpdateChunk(ctx context.Context, datasetID, engineDocID, chunkID, content string) error
	SetChunkEnabled(ctx context.Context, datasetID, engineDocID, chunkID string, enabled bool) error
}
