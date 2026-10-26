package ragkb

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragdoclive"
	"nextrag--git/internal/ragengine"
	"nextrag--git/internal/raggraph"
	"nextrag--git/pkg/idgen"
)

// Service 是知识库业务层：DB 为主，引擎侧 dataset 同步为从。
type Service struct {
	db     *gorm.DB
	models *ragmodel.Service
}

// NewService 创建服务。
func NewService(db *gorm.DB) *Service { return &Service{db: db, models: ragmodel.NewService(db)} }

func toView(m *KB) View {
	return View{
		ID: m.ID, Name: m.Name, Description: m.Description, EngineDatasetID: m.EngineDatasetID,
		EmbeddingModel: m.EmbeddingModel, ChunkMethod: m.ChunkMethod, ChunkTokenNum: m.ChunkTokenNum,
		Similarity: m.Similarity, VectorWeight: m.VectorWeight, DocCount: m.DocCount,
		Status: m.Status, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (s *Service) get(ctx context.Context, id idgen.ID) (*KB, error) {
	var m KB
	q, aclErr := s.applyACL(ctx, s.db.WithContext(ctx))
	if aclErr != nil {
		return nil, aclErr
	}
	err := q.First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// List 分页列表。
func (s *Service) List(ctx context.Context, q ListQuery) ([]View, int64, error) {
	base, aclErr := s.applyACL(ctx, s.db.WithContext(ctx).Model(&KB{}))
	if aclErr != nil {
		return nil, 0, aclErr
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("(name LIKE ? OR description LIKE ?)", likeArg(kw), likeArg(kw))
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []KB
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]View, len(rows))
	for i := range rows {
		out[i] = toView(&rows[i])
	}
	return out, total, nil
}

// Get 返回详情。
func (s *Service) Get(ctx context.Context, id idgen.ID) (*View, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toView(m)
	return &v, nil
}

// Save 新增（id=0）或修改，并把变更同步到引擎。
func (s *Service) Save(ctx context.Context, id idgen.ID, f Form) (*View, error) {
	var m KB
	if id != 0 {
		cur, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		m = *cur
	}
	m.Name = strings.TrimSpace(f.Name)
	m.Description = f.Description
	m.EmbeddingModel = strings.TrimSpace(f.EmbeddingModel)
	m.ChunkMethod = strings.TrimSpace(f.ChunkMethod)
	m.ChunkTokenNum = f.ChunkTokenNum
	m.Similarity = f.Similarity
	m.VectorWeight = f.VectorWeight
	if m.Status == "" {
		m.Status = StatusPending
	}
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	if s.syncDataset(ctx, &m) {
		if err := db.Save(&m).Error; err != nil {
			return nil, err
		}
	}
	v := toView(&m)
	return &v, nil
}

// Sync 重试把知识库同步到引擎。
func (s *Service) Sync(ctx context.Context, id idgen.ID) (*View, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if s.syncDataset(ctx, m) {
		if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
			return nil, err
		}
	}
	v := toView(m)
	return &v, nil
}

// syncDataset 尝试在引擎侧建 / 更新 dataset；返回模型是否有变化。
func (s *Service) syncDataset(ctx context.Context, m *KB) bool {
	eng, err := s.models.Engine(ctx)
	if err != nil {
		if m.Status != StatusPending {
			m.Status = StatusPending
			return true
		}
		return false
	}
	dsID, err := eng.UpsertDataset(ctx, ragengine.Dataset{
		ID: m.EngineDatasetID, Name: m.Name, Description: m.Description,
		ChunkMethod: m.ChunkMethod, ChunkTokenNum: m.ChunkTokenNum,
		Similarity: m.Similarity, VectorWeight: m.VectorWeight, EmbeddingModel: m.EmbeddingModel,
	})
	if err != nil {
		m.Status = StatusError
		return true
	}
	changed := m.EngineDatasetID != dsID || m.Status != StatusReady
	m.EngineDatasetID = dsID
	m.Status = StatusReady
	return changed
}

// Retrieve 在指定知识库内做混合检索（供页面测试与后续问答复用）。
func (s *Service) Retrieve(ctx context.Context, id idgen.ID, f RetrieveForm) ([]RetrieveChunk, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.EngineDatasetID == "" {
		return nil, response.BadRequest("error.bad_request").WithMsg("knowledge base is not ready: no engine dataset")
	}
	eng, err := s.models.Engine(ctx)
	if err != nil {
		return nil, response.BadRequest("error.bad_request").WithMsg("engine is not configured")
	}
	res, err := eng.Retrieve(ctx, ragengine.RetrieveQuery{
		DatasetIDs: []string{m.EngineDatasetID},
		Question:   strings.TrimSpace(f.Question),
		TopK:       f.TopK,
		Similarity: m.Similarity,
	})
	if err != nil {
		return nil, err
	}
	// 过期文档不再命中（文档有效期 / 过期下架闭环）。
	if res.Chunks, err = ragdoclive.FilterChunks(ctx, s.db, res.Chunks); err != nil {
		return nil, err
	}
	out := make([]RetrieveChunk, 0, len(res.Chunks))
	for _, c := range res.Chunks {
		out = append(out, RetrieveChunk{ID: c.ID, DocumentID: c.DocumentID, Content: c.Content, Score: c.Score})
	}
	return out, nil
}

// Delete 删除知识库（并尽力删除引擎侧 dataset）。
func (s *Service) Delete(ctx context.Context, ids []idgen.ID) error {
	out := make([]int64, len(ids))
	acl, aclErr := s.resolveKBAcl(ctx)
	if aclErr != nil {
		return aclErr
	}
	visible := func(q *gorm.DB) *gorm.DB {
		if acl.limited {
			return q.Where("id IN ?", acl.ids)
		}
		return q
	}
	for i, v := range ids {
		out[i] = int64(v)
	}
	var rows []KB
	if err := visible(s.db.WithContext(ctx).Where("id IN ?", out)).Find(&rows).Error; err != nil {
		return err
	}
	if eng, err := s.models.Engine(ctx); err == nil {
		for i := range rows {
			if rows[i].EngineDatasetID != "" {
				_ = eng.DeleteDataset(ctx, rows[i].EngineDatasetID)
			}
		}
	}
	// 一并清掉知识库的图谱实体/关系，避免删除后留下孤立数据（外部引擎图谱由引擎侧清理）。
	kbIDs := make([]idgen.ID, len(rows))
	for i := range rows {
		kbIDs[i] = rows[i].ID
	}
	if err := raggraph.Purge(ctx, s.db, kbIDs); err != nil {
		return err
	}
	return visible(s.db.WithContext(ctx).Where("id IN ?", out)).Delete(&KB{}).Error
}

// EngineDatasetID 返回知识库的引擎 dataset id（供文档模块使用）。
func (s *Service) EngineDatasetID(ctx context.Context, id idgen.ID) (string, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return "", err
	}
	return m.EngineDatasetID, nil
}

// AdjustDocCount 调整知识库的文档计数（delta 可正可负，结果不为负）。
func (s *Service) AdjustDocCount(ctx context.Context, id idgen.ID, delta int) error {
	if delta == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Model(&KB{}).
		Where("id = ?", int64(id)).
		UpdateColumn("doc_count", gorm.Expr("CASE WHEN doc_count + ? < 0 THEN 0 ELSE doc_count + ? END", delta, delta)).Error
}

// EngineDatasetIDs 返回一批知识库的引擎 dataset id（跳过未就绪的），供问答流水线使用。
//
// 先按租户 scope + ACL 取「自有」知识库；对本次请求中未命中的 id，再尝试用
// biz_rag_kb_share 做跨租户共享补齐（仅当上下文能取到当前租户时才补齐，见 sharedDatasetIDs）。
func (s *Service) EngineDatasetIDs(ctx context.Context, ids []idgen.ID) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	req64 := make([]int64, len(ids))
	for i, v := range ids {
		req64[i] = int64(v)
	}
	var own []KB
	q, aclErr := s.applyACL(ctx, s.db.WithContext(ctx).Where("id IN ?", req64))
	if aclErr != nil {
		return nil, aclErr
	}
	if err := q.Find(&own).Error; err != nil {
		return nil, err
	}
	matched := make([]int64, 0, len(own))
	primary := make([]string, 0, len(own))
	for i := range own {
		matched = append(matched, int64(own[i].ID))
		if own[i].EngineDatasetID != "" {
			primary = append(primary, own[i].EngineDatasetID)
		}
	}
	extra, err := s.sharedDatasetIDs(ctx, unmatchedIDs(req64, matched))
	if err != nil {
		return nil, err
	}
	return mergeDatasetIDs(primary, extra), nil
}
