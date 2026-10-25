package ragdoc

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/internal/modules/ragkb"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragcrypto"
	"nextrag--git/internal/ragengine"
	"nextrag--git/internal/ragmetrics"
	"nextrag--git/internal/ragstore"
	"nextrag--git/pkg/idgen"
)

// Service 是文档业务层。
type Service struct {
	db      *gorm.DB
	kbs     *ragkb.Service
	models  *ragmodel.Service
	store   ragstore.Store // 对象存储；Kind=off 时为 nil（降级为不落盘）
	prefix  string         // 对象键前缀（来自 NEXRAG_OBJSTORE_PREFIX）
	uploads *uploadStore   // 分片上传临时目录
}

// NewService 创建服务。对象存储按环境变量配置；未启用时 store 为 nil。
func NewService(db *gorm.DB) *Service {
	cfg := ragstore.FromEnv()
	store, _ := ragstore.New(cfg)
	return &Service{
		db:      db,
		kbs:     ragkb.NewService(db),
		models:  ragmodel.NewService(db),
		store:   store,
		prefix:  cfg.Prefix,
		uploads: newUploadStore(defaultUploadDir),
	}
}

// documentMetaColumns 是列表 / 详情使用的列集合：刻意不含 content_text（正文可能 1 MiB），
// 避免列表把正文全量读进内存；正文只在 /ragdocs/:id/text 按需读取。
const documentMetaColumns = "id, tenant_id, kb_id, title, filename, content_type, size, content_hash, version, engine_doc_id, storage_key, status, progress, chunk_count, enabled, last_error, text_chars, text_source, expire_at, created_at, updated_at"

func toView(m *Document) View {
	return View{
		ID: m.ID, KBID: m.KBID, Title: m.Title, Filename: m.Filename, ContentType: m.ContentType,
		Size: m.Size, ContentHash: m.ContentHash, Version: m.Version, EngineDocID: m.EngineDocID, StorageKey: m.StorageKey,
		Status: m.Status, Progress: m.Progress, ChunkCount: m.ChunkCount, Enabled: m.Enabled,
		LastError: m.LastError, HasText: m.TextChars > 0 || strings.TrimSpace(m.TextSource) != "",
		TextChars: m.TextChars, TextSource: m.TextSource, ExpireAt: m.ExpireAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (s *Service) get(ctx context.Context, id idgen.ID) (*Document, error) {
	var m Document
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// getMeta 读取不含正文的元数据（列表 / 详情用）。
func (s *Service) getMeta(ctx context.Context, id idgen.ID) (*Document, error) {
	var m Document
	err := s.db.WithContext(ctx).Select(documentMetaColumns).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// List 分页列表。
func (s *Service) List(ctx context.Context, q ListQuery) ([]View, int64, error) {
	base := s.db.WithContext(ctx).Model(&Document{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("(title LIKE ? OR filename LIKE ?)", likeArg(kw), likeArg(kw))
	}
	if q.KBID != 0 {
		base = base.Where("kb_id = ?", int64(q.KBID))
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	if q.Expired != nil {
		now := time.Now()
		if *q.Expired {
			base = base.Where("expire_at IS NOT NULL AND expire_at < ?", now)
		} else {
			base = base.Where("(expire_at IS NULL OR expire_at >= ?)", now)
		}
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Document
	if err := base.Select(documentMetaColumns).Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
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
	m, err := s.getMeta(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toView(m)
	return &v, nil
}

// Save 新增（id=0，含上传送引擎）或修改标题。
func (s *Service) Save(ctx context.Context, id idgen.ID, f Form) (*View, error) {
	kbID, err := idgen.Parse(strings.TrimSpace(f.KBID))
	if err != nil || kbID == 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid kbId")
	}
	expireAt, perr := parseTime(f.ExpireAt)
	if perr != nil {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid expireAt")
	}
	if id != 0 {
		m, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		m.Title = strings.TrimSpace(f.Title)
		m.ExpireAt = expireAt
		if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
			return nil, err
		}
		v := toView(m)
		return &v, nil
	}

	datasetID, err := s.kbs.EngineDatasetID(ctx, kbID)
	if err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(f.Content))
	if err != nil || len(data) == 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("content must be base64 and non-empty")
	}
	m := Document{
		KBID:        kbID,
		Title:       strings.TrimSpace(f.Title),
		Filename:    strings.TrimSpace(f.Filename),
		ContentType: strings.TrimSpace(f.ContentType),
		Size:        int64(len(data)),
		ContentHash: ragcrypto.DigestHex(data),
		Version:     1,
		Enabled:     true,
		Status:      ragengine.StatusPending,
		ExpireAt:    expireAt,
	}
	if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	// 对象存储可用时把原始字节落盘（key = prefix + ragdoc/<docID>/v1.bin）；
	// 对象存储不可用时降级为不落盘（StorageKey 保持空），不阻断建档。
	m.StorageKey = s.putBlob(ctx, m.ID, data)

	// 正文留存与引擎是否就绪无关：文本类先抽取、图片先 OCR（失败则留空），
	// 这样即使知识库尚未建好 / 引擎未配置，也能在「正文 / OCR 校对」里看到并修订。
	plan := s.planIngest(ctx, m.ContentType, m.Filename, data)
	m.ContentText = plan.text
	m.TextChars = utf8.RuneCountInString(plan.text)
	m.TextSource = plan.textSource

	switch {
	case datasetID == "":
		m.Status = ragengine.StatusPending
		m.LastError = "knowledge base is not ready: no engine dataset"
	default:
		eng, eerr := s.models.Engine(ctx)
		if eerr != nil {
			m.Status = ragengine.StatusPending
			m.LastError = "engine is not configured"
			break
		}
		if plan.note != "" {
			// 图片文档但 OCR 不可用/失败：保留既有行为（送原始字节），仅记录原因，不阻断建档。
			m.LastError = plan.note
		}
		res, ierr := eng.Ingest(ctx, ragengine.IngestRequest{
			DatasetID: datasetID, DocID: m.ID.String(), Name: m.Title,
			Filename: m.Filename, ContentType: plan.payloadType, Data: plan.payload,
		})
		ragmetrics.Ingest(ierr == nil)
		if ierr != nil {
			m.Status = ragengine.StatusFailed
			m.LastError = ierr.Error()
		} else {
			m.EngineDocID = res.EngineDocID
			m.Status = res.Status
			// 引擎返回后立刻回填进度 / 分块数：native 是同步完成，ragflow 也可能是 done，避免列表里显示 0。
			if st, serr := eng.IngestStatus(ctx, datasetID, res.EngineDocID); serr == nil {
				m.Status = st.Status
				m.Progress = st.Progress
				m.ChunkCount = st.ChunkCount
				if st.Error != "" {
					m.LastError = st.Error
				}
			}
		}
	}
	if err := s.db.WithContext(ctx).Save(&m).Error; err != nil {
		return nil, err
	}
	_ = s.kbs.AdjustDocCount(ctx, kbID, 1)
	// 自动标签：启发式、幂等；失败（如引擎未就绪）只忽略，绝不影响文档创建。
	// RunSyncSource 也经由 Save 写入文档，因此同步路径同样自动打标签。
	_, _ = s.AutoTag(ctx, m.ID)
	v := toView(&m)
	return &v, nil
}

// Refresh 从引擎拉取解析进度并更新本地状态。
func (s *Service) Refresh(ctx context.Context, id idgen.ID) (*View, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.EngineDocID == "" {
		return nil, response.BadRequest("error.bad_request").WithMsg("document is not in engine")
	}
	datasetID, err := s.kbs.EngineDatasetID(ctx, m.KBID)
	if err != nil {
		return nil, err
	}
	eng, err := s.models.Engine(ctx)
	if err != nil {
		return nil, response.BadRequest("error.bad_request").WithMsg("engine is not configured")
	}
	st, err := eng.IngestStatus(ctx, datasetID, m.EngineDocID)
	if err != nil {
		if errors.Is(err, ragengine.ErrNotFound) {
			m.Status = ragengine.StatusFailed
			m.LastError = "document not found in engine"
			_ = s.db.WithContext(ctx).Save(m).Error
			v := toView(m)
			return &v, nil
		}
		return nil, err
	}
	m.Status = st.Status
	m.Progress = st.Progress
	m.ChunkCount = st.ChunkCount
	if st.Error != "" {
		m.LastError = st.Error
	} else if st.Status != ragengine.StatusFailed {
		m.LastError = ""
	}
	if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
		return nil, err
	}
	v := toView(m)
	return &v, nil
}

// SaveMultiImage 把多张图片逐张 OCR 后合并成一份文本文档（多图文档，M7 多模态）。
// 任一图片 OCR 失败不影响其它图片；全部失败时返回 400（无法产出可检索文本）。
func (s *Service) SaveMultiImage(ctx context.Context, f MultiImageForm) (*View, error) {
	kbID, err := idgen.Parse(strings.TrimSpace(f.KBID))
	if err != nil || kbID == 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid kbId")
	}
	expireAt, perr := parseTime(f.ExpireAt)
	if perr != nil {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid expireAt")
	}
	if len(f.Images) == 0 || len(f.Images) > 10 {
		return nil, response.BadRequest("error.bad_request").WithMsg("images must contain 1..10 items")
	}
	var parts []string
	var lastErr error
	originals := make([]originalImage, 0, len(f.Images))
	for _, img := range f.Images {
		data, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(img.Content))
		if derr != nil || len(data) == 0 {
			return nil, response.BadRequest("error.bad_request").WithMsg("image content must be base64 and non-empty")
		}
		if !isImageDoc(img.Filename, img.ContentType) {
			return nil, response.BadRequest("error.bad_request").WithMsg("only image files are supported")
		}
		originals = append(originals, originalImage{filename: img.Filename, data: data})
		text, oerr := s.ocrText(ctx, imageMime(img.Filename, img.ContentType), data)
		if oerr != nil {
			lastErr = oerr
			continue
		}
		if strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	merged := truncateUTF8(strings.Join(parts, "\n\n"), maxStoredTextBytes)
	if strings.TrimSpace(merged) == "" {
		msg := "OCR produced no text; check the OCR model"
		if lastErr != nil {
			msg = "OCR failed: " + lastErr.Error()
		}
		return nil, response.BadRequest("error.bad_request").WithMsg(msg)
	}
	// 原始图片打包成 zip，随后落对象存储（与单文件文档同一套 /download 回源）。
	zipBytes, zerr := zipImages(originals)
	if zerr != nil {
		return nil, zerr
	}
	m := Document{
		KBID:        kbID,
		Title:       strings.TrimSpace(f.Title),
		Filename:    "multi-image.zip",
		ContentType: "application/zip",
		Size:        int64(len(zipBytes)),
		ContentHash: ragcrypto.DigestHex(zipBytes),
		Version:     1,
		Enabled:     true,
		Status:      ragengine.StatusPending,
		ContentText: merged,
		TextChars:   utf8.RuneCountInString(merged),
		TextSource:  "ocr",
		ExpireAt:    expireAt,
	}
	if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	m.StorageKey = s.putBlob(ctx, m.ID, zipBytes)
	if err := s.reingestText(ctx, &m, merged); err != nil {
		return nil, err
	}
	_ = s.kbs.AdjustDocCount(ctx, kbID, 1)
	_, _ = s.AutoTag(ctx, m.ID)
	return s.Get(ctx, m.ID)
}

// originalImage 是多图文档里的一张原始图片（用于打包 zip）。
type originalImage struct {
	filename string
	data     []byte
}

// zipImages 把多图文档的原始图片打包（文件名加序号前缀并去掉路径，防 zip-slip）。
func zipImages(images []originalImage) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, img := range images {
		name := path.Base(strings.ReplaceAll(strings.TrimSpace(img.filename), "\\", "/"))
		if name == "" || name == "." || name == ".." {
			name = fmt.Sprintf("image-%d", i+1)
		}
		w, err := zw.Create(fmt.Sprintf("%02d-%s", i+1, name))
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(img.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GetText 返回文档正文（OCR / 原文 / 人工校对）。
func (s *Service) GetText(ctx context.Context, id idgen.ID) (*TextView, error) {
	var m Document
	err := s.db.WithContext(ctx).Select("id, content_text, text_chars, text_source").First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	return &TextView{Text: m.ContentText, Source: m.TextSource, Chars: m.TextChars}, nil
}

// SaveText 保存人工校对后的正文；reingest=true 时用该文本重新入库（替换旧引擎文档）。
func (s *Service) SaveText(ctx context.Context, id idgen.ID, text string, reingest bool) (*View, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	text = truncateUTF8(text, maxStoredTextBytes)
	if reingest && strings.TrimSpace(text) == "" {
		return nil, response.BadRequest("error.bad_request").WithMsg("text is empty")
	}
	source := "manual"
	if strings.TrimSpace(text) == "" {
		source = ""
	}
	updates := map[string]any{
		"content_text": text,
		"text_chars":   utf8.RuneCountInString(text),
		"text_source":  source,
	}
	if err := s.db.WithContext(ctx).Model(&Document{}).Where("id = ?", int64(id)).Updates(updates).Error; err != nil {
		return nil, err
	}
	m.ContentText, m.TextChars, m.TextSource = text, utf8.RuneCountInString(text), source
	if reingest {
		if rerr := s.reingestText(ctx, m, text); rerr != nil {
			return nil, rerr
		}
	}
	return s.Get(ctx, id)
}

// reingestText 用留存正文替换引擎侧文档（删除旧文档后按 text/plain 重新摄入）。
// 引擎不可用时与 Save 口径一致：落到 pending + last_error，不阻断正文保存。
func (s *Service) reingestText(ctx context.Context, m *Document, text string) error {
	datasetID, err := s.kbs.EngineDatasetID(ctx, m.KBID)
	if err != nil {
		return err
	}
	if datasetID == "" {
		m.Status = ragengine.StatusPending
		m.LastError = "knowledge base is not ready: no engine dataset"
		return s.db.WithContext(ctx).Save(m).Error
	}
	eng, err := s.models.Engine(ctx)
	if err != nil {
		m.Status = ragengine.StatusPending
		m.LastError = "engine is not configured"
		return s.db.WithContext(ctx).Save(m).Error
	}
	if strings.TrimSpace(m.EngineDocID) != "" {
		_ = eng.DeleteDocument(ctx, datasetID, m.EngineDocID)
	}
	res, ierr := eng.Ingest(ctx, ragengine.IngestRequest{
		DatasetID: datasetID, DocID: m.ID.String(), Name: m.Title,
		Filename: m.Filename, ContentType: "text/plain", Data: []byte(text),
	})
	ragmetrics.Ingest(ierr == nil)
	if ierr != nil {
		m.Status = ragengine.StatusFailed
		m.LastError = ierr.Error()
		return s.db.WithContext(ctx).Save(m).Error
	}
	m.EngineDocID = res.EngineDocID
	m.Status = res.Status
	m.Progress, m.ChunkCount = 0, 0
	if st, serr := eng.IngestStatus(ctx, datasetID, res.EngineDocID); serr == nil {
		m.Status = st.Status
		m.Progress = st.Progress
		m.ChunkCount = st.ChunkCount
		if st.Error != "" {
			m.LastError = st.Error
		} else if st.Status != ragengine.StatusFailed {
			m.LastError = ""
		}
	}
	return s.db.WithContext(ctx).Save(m).Error
}

// ListChunks 列出文档分块。
func (s *Service) ListChunks(ctx context.Context, id idgen.ID) ([]ChunkView, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.EngineDocID == "" {
		return []ChunkView{}, nil
	}
	datasetID, err := s.kbs.EngineDatasetID(ctx, m.KBID)
	if err != nil {
		return nil, err
	}
	eng, err := s.models.Engine(ctx)
	if err != nil {
		return nil, response.BadRequest("error.bad_request").WithMsg("engine is not configured")
	}
	chunks, err := eng.ListChunks(ctx, datasetID, m.EngineDocID)
	if err != nil {
		return nil, err
	}
	out := make([]ChunkView, 0, len(chunks))
	for _, c := range chunks {
		out = append(out, ChunkView{ID: c.ID, Content: c.Content, Enabled: c.Enabled, Index: c.Index})
	}
	return out, nil
}

// Delete 删除文档（并尽力删除引擎侧文档）。
func (s *Service) Delete(ctx context.Context, ids []idgen.ID) error {
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	var rows []Document
	if err := s.db.WithContext(ctx).Where("id IN ?", out).Find(&rows).Error; err != nil {
		return err
	}
	if eng, err := s.models.Engine(ctx); err == nil {
		for i := range rows {
			if rows[i].EngineDocID == "" {
				continue
			}
			if datasetID, derr := s.kbs.EngineDatasetID(ctx, rows[i].KBID); derr == nil && datasetID != "" {
				_ = eng.DeleteDocument(ctx, datasetID, rows[i].EngineDocID)
			}
		}
	}
	// 数据删除贯通：删除文档时同步清掉对象存储里的原始 blob（best-effort，失败不阻断删除）。
	if s.store != nil {
		for i := range rows {
			if key := strings.TrimSpace(rows[i].StorageKey); key != "" {
				_ = s.store.Delete(ctx, key)
			}
		}
	}
	counts := map[idgen.ID]int{}
	for i := range rows {
		counts[rows[i].KBID]++
	}
	if err := s.db.WithContext(ctx).Where("id IN ?", out).Delete(&Document{}).Error; err != nil {
		return err
	}
	for kbID, n := range counts {
		_ = s.kbs.AdjustDocCount(ctx, kbID, -n)
	}
	return nil
}
