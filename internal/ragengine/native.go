// Package ragengine 的原生（native）实现：纯 DB 本地引擎，不依赖任何外部服务（无需 Docker / 向量库）。
// 它把 dataset / document / chunk 存进本库（biz_rag_engine_*，迁移 019），
// 上传时切块、检索时按字符二元组覆盖度打分，让「上传 -> 解析分块 -> 检索问答」零依赖开箱可用。
// 生产如需向量 / 混合检索、GraphRAG、多模态，设 NEXRAG_ENGINE=ragflow 或实现本接口的其它引擎即可切换。
package ragengine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/pkg/idgen"
)

// Native 是本地引擎。存储表是「引擎侧基础设施表」：主键为全局唯一雪花 ID，按 dataset_id 隔离，
// 不带 tenant_id（租户边界由控制面 biz_rag_kb 保证），因此定时任务 / 公开接口等无租户上下文的链路也能安全读写；
// 故三个模型嵌入 database.PlatformModel 而非 TenantModel（有意为之，见交付说明 §11）。
type Native struct {
	cfg Config
	db  *gorm.DB
}

// NewNative 创建本地引擎。db 经 Config.DB 注入（由 ragmodel.Service.ResolveConfig 提供）；无 db 时所有方法返回 ErrDisabled。
func NewNative(cfg Config) *Native { return &Native{cfg: cfg.Normalize(), db: cfg.DB} }

// Name 返回引擎名。
func (n *Native) Name() string { return "native" }

// Capabilities 返回本地引擎支持的能力。
func (n *Native) Capabilities(context.Context) Capabilities {
	// HybridSearch 如实反映：只有注入了可用 embedding 客户端时才声称支持「向量 + 关键词」混合检索。
	// GraphRAG 如实反映开关：默认关闭为 false；开启后由启发式词项共现图提供图谱增强（无图时检索自动回退，不影响结果）。
	// Multimodal 如实反映：native 已支持「表格」结构化抽取（见 native_extract.go）；
	// 图片 OCR / 图表理解需外部视觉模型，本轮未做。
	return Capabilities{HybridSearch: n.cfg.Embedder != nil, Rerank: true, GraphRAG: n.cfg.GraphRAG, ChunkEdit: true, Multimodal: true}
}

func (n *Native) ready() error {
	if n.db == nil {
		return ErrDisabled
	}
	return nil
}

// dbErr 归一化 DB 错误：未命中 -> ErrNotFound，其余包成 ErrUpstream。
func dbErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return fmt.Errorf("%w: %v", ErrUpstream, err)
}

// engineDataset 对应表 biz_rag_engine_dataset。
type engineDataset struct {
	database.PlatformModel
	Name           string  `gorm:"column:name"`
	Description    string  `gorm:"column:description"`
	ChunkMethod    string  `gorm:"column:chunk_method"`
	ChunkTokenNum  int     `gorm:"column:chunk_token_num"`
	Similarity     float64 `gorm:"column:similarity"`
	VectorWeight   float64 `gorm:"column:vector_weight"`
	EmbeddingModel string  `gorm:"column:embedding_model"`
}

func (engineDataset) TableName() string { return "biz_rag_engine_dataset" }

// engineDocument 对应表 biz_rag_engine_document。
type engineDocument struct {
	database.PlatformModel
	DatasetID   int64   `gorm:"column:dataset_id"`
	BizDocID    string  `gorm:"column:biz_doc_id"`
	Name        string  `gorm:"column:name"`
	Filename    string  `gorm:"column:filename"`
	ContentType string  `gorm:"column:content_type"`
	Status      string  `gorm:"column:status"`
	Progress    float64 `gorm:"column:progress"`
	ChunkCount  int     `gorm:"column:chunk_count"`
	LastError   string  `gorm:"column:last_error"`
}

func (engineDocument) TableName() string { return "biz_rag_engine_document" }

// engineChunk 对应表 biz_rag_engine_chunk。
type engineChunk struct {
	database.PlatformModel
	DatasetID  int64  `gorm:"column:dataset_id"`
	DocumentID int64  `gorm:"column:document_id"`
	Index      int    `gorm:"column:idx"`
	Content    string `gorm:"column:content"`
	Enabled    bool   `gorm:"column:enabled"`
}

func (engineChunk) TableName() string { return "biz_rag_engine_chunk" }

// UpsertDataset 新建（ds.ID 为空）或更新 dataset，返回引擎侧 dataset id。
func (n *Native) UpsertDataset(ctx context.Context, ds Dataset) (string, error) {
	if err := n.ready(); err != nil {
		return "", err
	}
	name := strings.TrimSpace(ds.Name)
	if name == "" {
		return "", ErrBadInput
	}
	db := n.db.WithContext(ctx)
	if ds.ID != "" {
		if id, perr := idgen.Parse(ds.ID); perr == nil && id != 0 {
			var cur engineDataset
			ferr := db.First(&cur, "id = ?", int64(id)).Error
			switch {
			case ferr == nil:
				updates := map[string]any{
					"name": name, "description": ds.Description, "chunk_method": ds.ChunkMethod,
					"chunk_token_num": ds.ChunkTokenNum, "similarity": ds.Similarity,
					"vector_weight": ds.VectorWeight, "embedding_model": ds.EmbeddingModel,
				}
				if uerr := db.Model(&engineDataset{}).Where("id = ?", int64(id)).Updates(updates).Error; uerr != nil {
					return "", dbErr(uerr)
				}
				return id.String(), nil
			case errors.Is(ferr, gorm.ErrRecordNotFound):
				row := n.datasetRow(ds, name)
				row.ID = id
				if cerr := db.Create(&row).Error; cerr != nil {
					return "", dbErr(cerr)
				}
				return id.String(), nil
			default:
				return "", dbErr(ferr)
			}
		}
	}
	row := n.datasetRow(ds, name)
	if err := db.Create(&row).Error; err != nil {
		return "", dbErr(err)
	}
	return row.ID.String(), nil
}

func (n *Native) datasetRow(ds Dataset, name string) engineDataset {
	return engineDataset{
		Name: name, Description: ds.Description, ChunkMethod: ds.ChunkMethod,
		ChunkTokenNum: ds.ChunkTokenNum, Similarity: ds.Similarity,
		VectorWeight: ds.VectorWeight, EmbeddingModel: ds.EmbeddingModel,
	}
}

// DeleteDataset 删除 dataset 及其全部文档与分块。
func (n *Native) DeleteDataset(ctx context.Context, datasetID string) error {
	if err := n.ready(); err != nil {
		return err
	}
	id, err := idgen.Parse(datasetID)
	if err != nil || id == 0 {
		return ErrBadInput
	}
	return n.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if derr := tx.Where("dataset_id = ?", int64(id)).Delete(&engineChunk{}).Error; derr != nil {
			return dbErr(derr)
		}
		if derr := tx.Where("dataset_id = ?", int64(id)).Delete(&engineDocument{}).Error; derr != nil {
			return dbErr(derr)
		}
		return dbErr(tx.Where("id = ?", int64(id)).Delete(&engineDataset{}).Error)
	})
}

// Ingest 把文档切块入库（本地解析是同步的，落库即完成）。
func (n *Native) Ingest(ctx context.Context, req IngestRequest) (IngestResult, error) {
	if err := n.ready(); err != nil {
		return IngestResult{}, err
	}
	dsID, perr := idgen.Parse(req.DatasetID)
	if perr != nil || dsID == 0 || len(req.Data) == 0 {
		return IngestResult{}, ErrBadInput
	}
	db := n.db.WithContext(ctx)
	var ds engineDataset
	if err := db.First(&ds, "id = ?", int64(dsID)).Error; err != nil {
		return IngestResult{}, dbErr(err)
	}
	parts := splitText(toText(req.Data), ds.ChunkTokenNum)
	// 表格抽取（HTML / Markdown 管道表 / CSV-TSV）：仅在解析出表格时追加，无表格时行为与以前完全一致。
	tables := extractTables(req.Filename, req.ContentType, sourceText(req.Data))
	chunkCount := len(parts) + len(tables)
	status := StatusDone
	msg := ""
	if chunkCount == 0 {
		status = StatusFailed
		msg = "no extractable text"
	}
	docID, gerr := idgen.Next()
	if gerr != nil {
		return IngestResult{}, dbErr(gerr)
	}
	doc := engineDocument{
		DatasetID: int64(dsID), BizDocID: strings.TrimSpace(req.DocID), Name: req.Name,
		Filename: req.Filename, ContentType: req.ContentType,
		Status: status, Progress: 1, ChunkCount: chunkCount, LastError: msg,
	}
	doc.ID = docID
	err := db.Transaction(func(tx *gorm.DB) error {
		if cerr := tx.Create(&doc).Error; cerr != nil {
			return dbErr(cerr)
		}
		if chunkCount == 0 {
			return nil
		}
		rows := make([]engineChunk, 0, chunkCount)
		for i, p := range parts {
			cid, cerr := idgen.Next()
			if cerr != nil {
				return dbErr(cerr)
			}
			rows = append(rows, engineChunk{
				PlatformModel: database.PlatformModel{ID: cid},
				DatasetID:     int64(dsID), DocumentID: int64(docID), Index: i, Content: p, Enabled: true,
			})
		}
		// 表格块：每个 TableBlock 追加为 1 个分块，序号紧接常规分块之后。
		// native 的块结构（engineChunk）没有 metadata 字段，故在 content 前加约定前缀 [表格] 标记来源。
		for j, tb := range tables {
			cid, cerr := idgen.Next()
			if cerr != nil {
				return dbErr(cerr)
			}
			rows = append(rows, engineChunk{
				PlatformModel: database.PlatformModel{ID: cid},
				DatasetID:     int64(dsID), DocumentID: int64(docID), Index: len(parts) + j,
				Content: tableChunkPrefix + tb.Text, Enabled: true,
			})
		}
		return dbErr(tx.Create(&rows).Error)
	})
	if err != nil {
		return IngestResult{}, err
	}
	return IngestResult{EngineDocID: docID.String(), Status: status}, nil
}

// IngestStatus 返回文档在引擎侧的处理状态。
func (n *Native) IngestStatus(ctx context.Context, datasetID, engineDocID string) (IngestStatus, error) {
	if err := n.ready(); err != nil {
		return IngestStatus{}, err
	}
	dsID, e1 := idgen.Parse(datasetID)
	docID, e2 := idgen.Parse(engineDocID)
	if e1 != nil || e2 != nil || dsID == 0 || docID == 0 {
		return IngestStatus{}, ErrBadInput
	}
	var doc engineDocument
	if err := n.db.WithContext(ctx).First(&doc, "id = ? AND dataset_id = ?", int64(docID), int64(dsID)).Error; err != nil {
		return IngestStatus{}, dbErr(err)
	}
	return IngestStatus{
		EngineDocID: engineDocID, Status: doc.Status, Progress: doc.Progress,
		ChunkCount: doc.ChunkCount, Error: doc.LastError,
	}, nil
}

// Retrieve 在指定 dataset 内检索：取启用分块 -> 打分 -> 阈值过滤 -> TopK。
func (n *Native) Retrieve(ctx context.Context, q RetrieveQuery) (RetrieveResult, error) {
	if err := n.ready(); err != nil {
		return RetrieveResult{}, err
	}
	question := strings.TrimSpace(q.Question)
	if len(q.DatasetIDs) == 0 || question == "" {
		return RetrieveResult{}, ErrBadInput
	}
	dsIDs := make([]int64, 0, len(q.DatasetIDs))
	for _, s := range q.DatasetIDs {
		if id, err := idgen.Parse(s); err == nil && id != 0 {
			dsIDs = append(dsIDs, int64(id))
		}
	}
	if len(dsIDs) == 0 {
		return RetrieveResult{}, ErrBadInput
	}
	query := n.db.WithContext(ctx).Table("biz_rag_engine_chunk AS c").
		Select("c.id AS id, c.document_id AS document_id, c.dataset_id AS dataset_id, c.content AS content, c.idx AS idx").
		Joins("JOIN biz_rag_engine_document AS d ON d.id = c.document_id").
		Where("c.dataset_id IN ? AND c.enabled = ? AND d.status = ?", dsIDs, true, StatusDone)
	if len(q.AllowDocIDs) > 0 {
		allow := make([]int64, 0, len(q.AllowDocIDs))
		for _, s := range q.AllowDocIDs {
			if id, err := idgen.Parse(s); err == nil && id != 0 {
				allow = append(allow, int64(id))
			}
		}
		if len(allow) == 0 {
			return RetrieveResult{Chunks: []Chunk{}}, nil
		}
		query = query.Where("c.document_id IN ?", allow)
	}
	var rows []struct {
		ID         int64  `gorm:"column:id"`
		DocumentID int64  `gorm:"column:document_id"`
		DatasetID  int64  `gorm:"column:dataset_id"`
		Content    string `gorm:"column:content"`
		Index      int    `gorm:"column:idx"`
	}
	if err := query.Order("c.idx ASC").Scan(&rows).Error; err != nil {
		return RetrieveResult{}, dbErr(err)
	}
	weights := n.datasetVectorWeights(ctx, dsIDs)
	cands := make([]candidate, 0, len(rows))
	for _, r := range rows {
		cands = append(cands, candidate{
			chunkID: idgen.ID(r.ID), docID: idgen.ID(r.DocumentID), content: r.Content,
			index: r.Index, datasetID: r.DatasetID, vectorWeight: weights[r.DatasetID],
		})
	}
	// 配置了 embedding 时算 query 与分块向量，按「向量 + 关键词」融合排序；
	// 未配置 / 调用失败时 embedForRetrieve 返回 nil，rankChunksHybrid 自动退化为纯关键词。
	qvec, vecs := n.embedForRetrieve(ctx, question, cands)
	// 图谱增强：开关打开且查询显式请求时，用启发式词项共现图叠加加权扩展与相关分块；
	// 图不可用（nil / 空图）时 rankChunksGraph 内部回退为 rankChunksHybrid，默认关闭则完全走原路径。
	if q.GraphRAG && n.cfg.GraphRAG {
		return rankChunksGraph(question, q.TopK, q.Similarity, cands, qvec, vecs, cachedGraph(cands)), nil
	}
	return rankChunksHybrid(question, q.TopK, q.Similarity, cands, qvec, vecs), nil
}

// datasetVectorWeights 读取一批 dataset 的向量权重（vector_weight 列），用于覆盖默认融合权重；
// 读失败返回空 map（调用方按默认权重处理），不影响检索主流程。
func (n *Native) datasetVectorWeights(ctx context.Context, dsIDs []int64) map[int64]float64 {
	var rows []struct {
		ID           int64   `gorm:"column:id"`
		VectorWeight float64 `gorm:"column:vector_weight"`
	}
	if err := n.db.WithContext(ctx).Table("biz_rag_engine_dataset").
		Select("id, vector_weight").Where("id IN ?", dsIDs).Scan(&rows).Error; err != nil {
		return nil
	}
	out := make(map[int64]float64, len(rows))
	for _, r := range rows {
		out[r.ID] = r.VectorWeight
	}
	return out
}

// DeleteDocument 删除引擎侧文档及其分块。
func (n *Native) DeleteDocument(ctx context.Context, datasetID, engineDocID string) error {
	if err := n.ready(); err != nil {
		return err
	}
	dsID, e1 := idgen.Parse(datasetID)
	docID, e2 := idgen.Parse(engineDocID)
	if e1 != nil || e2 != nil || dsID == 0 || docID == 0 {
		return ErrBadInput
	}
	return n.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if derr := tx.Where("dataset_id = ? AND document_id = ?", int64(dsID), int64(docID)).Delete(&engineChunk{}).Error; derr != nil {
			return dbErr(derr)
		}
		return dbErr(tx.Where("id = ? AND dataset_id = ?", int64(docID), int64(dsID)).Delete(&engineDocument{}).Error)
	})
}

// ListChunks 列出文档的分块（按序号）。
func (n *Native) ListChunks(ctx context.Context, datasetID, engineDocID string) ([]Chunk, error) {
	if err := n.ready(); err != nil {
		return nil, err
	}
	dsID, e1 := idgen.Parse(datasetID)
	docID, e2 := idgen.Parse(engineDocID)
	if e1 != nil || e2 != nil || dsID == 0 || docID == 0 {
		return nil, ErrBadInput
	}
	var rows []engineChunk
	err := n.db.WithContext(ctx).
		Where("dataset_id = ? AND document_id = ?", int64(dsID), int64(docID)).
		Order("idx ASC").Find(&rows).Error
	if err != nil {
		return nil, dbErr(err)
	}
	out := make([]Chunk, 0, len(rows))
	for _, r := range rows {
		out = append(out, Chunk{ID: r.ID.String(), DocumentID: engineDocID, Content: r.Content, Enabled: r.Enabled, Index: r.Index})
	}
	return out, nil
}

// UpdateChunk 修改分块内容。
func (n *Native) UpdateChunk(ctx context.Context, datasetID, engineDocID, chunkID, content string) error {
	if err := n.ready(); err != nil {
		return err
	}
	dsID, e1 := idgen.Parse(datasetID)
	docID, e2 := idgen.Parse(engineDocID)
	cid, e3 := idgen.Parse(chunkID)
	if e1 != nil || e2 != nil || e3 != nil || dsID == 0 || docID == 0 || cid == 0 {
		return ErrBadInput
	}
	res := n.db.WithContext(ctx).Model(&engineChunk{}).
		Where("id = ? AND dataset_id = ? AND document_id = ?", int64(cid), int64(dsID), int64(docID)).
		Updates(map[string]any{"content": content})
	if res.Error != nil {
		return dbErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// SetChunkEnabled 启用 / 停用分块。
func (n *Native) SetChunkEnabled(ctx context.Context, datasetID, engineDocID, chunkID string, enabled bool) error {
	if err := n.ready(); err != nil {
		return err
	}
	dsID, e1 := idgen.Parse(datasetID)
	docID, e2 := idgen.Parse(engineDocID)
	cid, e3 := idgen.Parse(chunkID)
	if e1 != nil || e2 != nil || e3 != nil || dsID == 0 || docID == 0 || cid == 0 {
		return ErrBadInput
	}
	res := n.db.WithContext(ctx).Model(&engineChunk{}).
		Where("id = ? AND dataset_id = ? AND document_id = ?", int64(cid), int64(dsID), int64(docID)).
		Updates(map[string]any{"enabled": enabled})
	if res.Error != nil {
		return dbErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
