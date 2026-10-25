package ragdoc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/internal/ragcrypto"
	"nextrag--git/pkg/idgen"
)

// secretMask 与 ragmodel / 前端打码值一致。
const secretMask = "********"

// defaultSyncIntervalSeconds 是数据源缺省同步间隔（秒）。可用环境变量 NEXRAG_SELFHEAL_SYNC_INTERVAL_SEC 覆盖。
func defaultSyncIntervalSeconds() int {
	d, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("NEXRAG_SELFHEAL_SYNC_INTERVAL_SEC")))
	if d <= 0 {
		return 86400 // 一天
	}
	return d
}

// 数据源同步状态与标注状态取值。
const (
	syncStatusIdle    = "idle"
	syncStatusRunning = "running"
	syncStatusFailed  = "failed"

	annotationPending = "pending"
	annotationDone    = "done"
)

// syncKinds 允许的数据源类型。
var syncKinds = map[string]struct{}{
	"confluence": {}, "notion": {}, "sharepoint": {}, "feishu": {}, "dingtalk": {},
	"gdrive": {}, "s3": {}, "web": {}, "api": {}, "db": {}, "jira": {}, "gitlab": {},
}

// ---------- 文档标签 ----------

func toTagView(m *DocumentTag) TagView {
	return TagView{ID: m.ID, DocumentID: m.DocumentID, Tag: m.Tag, CreatedAt: m.CreatedAt}
}

// ListTags 返回某文档的全部标签。
func (s *Service) ListTags(ctx context.Context, docID idgen.ID) ([]TagView, error) {
	if _, err := s.get(ctx, docID); err != nil {
		return nil, err
	}
	var rows []DocumentTag
	if err := s.db.WithContext(ctx).Where("document_id = ?", int64(docID)).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]TagView, len(rows))
	for i := range rows {
		out[i] = toTagView(&rows[i])
	}
	return out, nil
}

// AddTag 给文档加标签（同一文档内标签唯一）。
func (s *Service) AddTag(ctx context.Context, docID idgen.ID, f TagForm) (*TagView, error) {
	if _, err := s.get(ctx, docID); err != nil {
		return nil, err
	}
	tag := strings.TrimSpace(f.Tag)
	if tag == "" {
		return nil, response.BadRequest("error.bad_request").WithMsg("tag is required")
	}
	var cnt int64
	if err := s.db.WithContext(ctx).Model(&DocumentTag{}).
		Where("document_id = ? AND tag = ?", int64(docID), tag).Count(&cnt).Error; err != nil {
		return nil, err
	}
	if cnt > 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("tag already exists")
	}
	m := DocumentTag{DocumentID: docID, Tag: tag}
	if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	v := toTagView(&m)
	return &v, nil
}

// DeleteTag 按标签值删除。
func (s *Service) DeleteTag(ctx context.Context, docID idgen.ID, tag string) error {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return response.BadRequest("error.bad_request").WithMsg("tag is required")
	}
	var m DocumentTag
	err := s.db.WithContext(ctx).Where("document_id = ? AND tag = ?", int64(docID), tag).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return response.NotFound("error.not_found")
	}
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Delete(&DocumentTag{}, "id = ?", int64(m.ID)).Error
}

// ---------- QA 对 ----------

func toQAPairView(m *QAPair) QAPairView {
	return QAPairView{
		ID: m.ID, KBID: m.KBID, Question: m.Question, Answer: m.Answer,
		SourceDocID: m.SourceDocID, Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// ListQAPairs 分页列表。
func (s *Service) ListQAPairs(ctx context.Context, q QAPairListQuery) ([]QAPairView, int64, error) {
	base := s.db.WithContext(ctx).Model(&QAPair{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("question LIKE ?", likeArg(kw))
	}
	if q.KBID != 0 {
		base = base.Where("kb_id = ?", int64(q.KBID))
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []QAPair
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]QAPairView, len(rows))
	for i := range rows {
		out[i] = toQAPairView(&rows[i])
	}
	return out, total, nil
}

func (s *Service) getQAPair(ctx context.Context, id idgen.ID) (*QAPair, error) {
	var m QAPair
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// SaveQAPair 新增（id=0）或修改问答对。
func (s *Service) SaveQAPair(ctx context.Context, id idgen.ID, f QAPairForm) (*QAPairView, error) {
	kbID, err := idgen.Parse(strings.TrimSpace(f.KBID))
	if err != nil || kbID == 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid kbId")
	}
	question := strings.TrimSpace(f.Question)
	if question == "" {
		return nil, response.BadRequest("error.bad_request").WithMsg("question is required")
	}
	var sourceDocID idgen.ID
	if v := strings.TrimSpace(f.SourceDocID); v != "" {
		p, perr := idgen.Parse(v)
		if perr != nil {
			return nil, response.BadRequest("error.bad_request").WithMsg("invalid sourceDocId")
		}
		sourceDocID = p
	}
	enabled := true
	if f.Enabled != nil {
		enabled = *f.Enabled
	}
	if id == 0 {
		m := QAPair{KBID: kbID, Question: question, Answer: f.Answer, SourceDocID: sourceDocID, Enabled: enabled}
		if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
			return nil, err
		}
		v := toQAPairView(&m)
		return &v, nil
	}
	m, err := s.getQAPair(ctx, id)
	if err != nil {
		return nil, err
	}
	m.KBID, m.Question, m.Answer, m.SourceDocID, m.Enabled = kbID, question, f.Answer, sourceDocID, enabled
	if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
		return nil, err
	}
	v := toQAPairView(m)
	return &v, nil
}

// DeleteQAPairs 批量删除。
func (s *Service) DeleteQAPairs(ctx context.Context, ids []idgen.ID) error {
	if len(ids) == 0 {
		return nil
	}
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return s.db.WithContext(ctx).Where("id IN ?", out).Delete(&QAPair{}).Error
}

// ---------- 标注 ----------

func toAnnotationView(m *Annotation) AnnotationView {
	return AnnotationView{
		ID: m.ID, MessageID: m.MessageID, Question: m.Question, Answer: m.Answer,
		Corrected: m.Corrected, Status: m.Status, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// ListAnnotations 分页列表。
func (s *Service) ListAnnotations(ctx context.Context, q AnnotationListQuery) ([]AnnotationView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Annotation{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("question LIKE ?", likeArg(kw))
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Annotation
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]AnnotationView, len(rows))
	for i := range rows {
		out[i] = toAnnotationView(&rows[i])
	}
	return out, total, nil
}

func (s *Service) getAnnotation(ctx context.Context, id idgen.ID) (*Annotation, error) {
	var m Annotation
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// SaveAnnotation 新增（id=0）或修改标注。
func (s *Service) SaveAnnotation(ctx context.Context, id idgen.ID, f AnnotationForm) (*AnnotationView, error) {
	question := strings.TrimSpace(f.Question)
	if question == "" {
		return nil, response.BadRequest("error.bad_request").WithMsg("question is required")
	}
	status := strings.TrimSpace(f.Status)
	if status == "" {
		status = annotationPending
	}
	if status != annotationPending && status != annotationDone {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid status")
	}
	var messageID idgen.ID
	if v := strings.TrimSpace(f.MessageID); v != "" {
		p, perr := idgen.Parse(v)
		if perr != nil {
			return nil, response.BadRequest("error.bad_request").WithMsg("invalid messageId")
		}
		messageID = p
	}
	if id == 0 {
		m := Annotation{MessageID: messageID, Question: question, Answer: f.Answer, Corrected: f.Corrected, Status: status}
		if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
			return nil, err
		}
		v := toAnnotationView(&m)
		return &v, nil
	}
	m, err := s.getAnnotation(ctx, id)
	if err != nil {
		return nil, err
	}
	m.MessageID, m.Question, m.Answer, m.Corrected, m.Status = messageID, question, f.Answer, f.Corrected, status
	if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
		return nil, err
	}
	v := toAnnotationView(m)
	return &v, nil
}

// DeleteAnnotations 批量删除。
func (s *Service) DeleteAnnotations(ctx context.Context, ids []idgen.ID) error {
	if len(ids) == 0 {
		return nil
	}
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return s.db.WithContext(ctx).Where("id IN ?", out).Delete(&Annotation{}).Error
}

// ---------- 数据源 ----------

// decodeConfig 把库里的 JSON 文本解析成键值对（原始存储值，可能带密文前缀）。
func decodeConfig(raw string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		out = map[string]string{}
	}
	return out
}

// maskConfig 把非空值打码，空值保持不变。
func maskConfig(raw map[string]string) map[string]string {
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		if strings.TrimSpace(v) != "" {
			out[k] = secretMask
		} else {
			out[k] = ""
		}
	}
	return out
}

func toSyncSourceView(m *SyncSource) SyncSourceView {
	return SyncSourceView{
		ID: m.ID, KBID: m.KBID, Kind: m.Kind, Name: m.Name,
		Config: maskConfig(decodeConfig(m.Config)), Enabled: m.Enabled, Status: m.Status,
		LastSyncAt: m.LastSyncAt, IntervalSec: m.IntervalSec, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// ListSyncSources 分页列表。
func (s *Service) ListSyncSources(ctx context.Context, q SyncSourceListQuery) ([]SyncSourceView, int64, error) {
	base := s.db.WithContext(ctx).Model(&SyncSource{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("name LIKE ?", likeArg(kw))
	}
	if q.KBID != 0 {
		base = base.Where("kb_id = ?", int64(q.KBID))
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []SyncSource
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]SyncSourceView, len(rows))
	for i := range rows {
		out[i] = toSyncSourceView(&rows[i])
	}
	return out, total, nil
}

func (s *Service) getSyncSource(ctx context.Context, id idgen.ID) (*SyncSource, error) {
	var m SyncSource
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// SaveSyncSource 新增（id=0）或修改数据源；config 的非空值用 core/secret 加密后存储。
func (s *Service) SaveSyncSource(ctx context.Context, id idgen.ID, f SyncSourceForm) (*SyncSourceView, error) {
	kbID, err := idgen.Parse(strings.TrimSpace(f.KBID))
	if err != nil || kbID == 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid kbId")
	}
	kind := strings.TrimSpace(f.Kind)
	if _, ok := syncKinds[kind]; !ok {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid kind")
	}
	name := strings.TrimSpace(f.Name)
	if name == "" {
		return nil, response.BadRequest("error.bad_request").WithMsg("name is required")
	}

	existing := map[string]string{}
	var cur *SyncSource
	if id != 0 {
		if cur, err = s.getSyncSource(ctx, id); err != nil {
			return nil, err
		}
		existing = decodeConfig(cur.Config)
	}
	merged := map[string]string{}
	for k, v := range f.Config {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		switch {
		case v == secretMask:
			merged[k] = existing[k]
		case strings.TrimSpace(v) == "":
			merged[k] = ""
		default:
			enc, eerr := ragcrypto.Encrypt(v)
			if eerr != nil {
				return nil, eerr
			}
			merged[k] = enc
		}
	}
	raw, _ := json.Marshal(merged)

	if id == 0 {
		enabled := true
		if f.Enabled != nil {
			enabled = *f.Enabled
		}
		intervalSec := defaultSyncIntervalSeconds()
		if f.IntervalSec != nil && *f.IntervalSec > 0 {
			intervalSec = *f.IntervalSec
		}
		m := SyncSource{KBID: kbID, Kind: kind, Name: name, Config: string(raw), Enabled: enabled, Status: syncStatusIdle, IntervalSec: intervalSec}
		if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
			return nil, err
		}
		v := toSyncSourceView(&m)
		return &v, nil
	}
	cur.KBID, cur.Kind, cur.Name, cur.Config = kbID, kind, name, string(raw)
	if f.Enabled != nil {
		cur.Enabled = *f.Enabled
	}
	if f.IntervalSec != nil && *f.IntervalSec > 0 {
		cur.IntervalSec = *f.IntervalSec
	}
	if err := s.db.WithContext(ctx).Save(cur).Error; err != nil {
		return nil, err
	}
	v := toSyncSourceView(cur)
	return &v, nil
}

// DeleteSyncSources 批量删除。
func (s *Service) DeleteSyncSources(ctx context.Context, ids []idgen.ID) error {
	if len(ids) == 0 {
		return nil
	}
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return s.db.WithContext(ctx).Where("id IN ?", out).Delete(&SyncSource{}).Error
}

// toSyncRunView 以数据源视图为基础构造同步结果。
func toSyncRunView(m *SyncSource) SyncRunView {
	return SyncRunView{SyncSourceView: toSyncSourceView(m)}
}

// RunSyncSource 触发一次真实同步：置 running -> 拉取 -> 变更检测 -> 摄入知识库 -> 置 idle 并记录 last_sync_at。
// 失败时置 failed 并把错误返回给调用方；单个 URL / 条目失败只记告警、不影响其它条目（尽力而为）。
func (s *Service) RunSyncSource(ctx context.Context, id idgen.ID) (*SyncRunView, error) {
	m, err := s.getSyncSource(ctx, id)
	if err != nil {
		return nil, err
	}
	m.Status = syncStatusRunning
	if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
		return nil, err
	}

	cfg, cerr := decodeSyncConfig(m.Config)
	if cerr != nil {
		return nil, s.failSync(ctx, m, "解析 config 失败: "+cerr.Error())
	}
	items, warns, ferr := fetchSyncItems(ctx, m.Kind, cfg, s.db)
	if ferr != nil {
		return nil, s.failSync(ctx, m, ferr.Error())
	}
	if len(items) == 0 && len(warns) > 0 {
		return nil, s.failSync(ctx, m, "未取到任何内容："+strings.Join(warns, "; "))
	}

	changes, next := diffSyncItems(items, parseHashMap(m.LastHash))
	var added, updated, skipped int
	for _, ch := range changes {
		if !ch.Changed {
			skipped++
			continue
		}
		title := clipName(ch.Item.Name)
		existing, derr := s.docIDsByTitle(ctx, m.KBID, title)
		if derr != nil {
			warns = append(warns, title+": "+derr.Error())
			continue
		}
		isUpdate := len(existing) > 0
		if isUpdate {
			if derr := s.Delete(ctx, existing); derr != nil {
				warns = append(warns, title+": "+derr.Error())
				continue
			}
		}
		// Save 落库后会顺带做启发式自动标签（AutoTag，幂等、失败忽略），同步路径因此自动打标签。
		if _, serr := s.Save(ctx, 0, Form{
			KBID:        m.KBID.String(),
			Title:       title,
			Filename:    title,
			ContentType: syncContentType,
			Content:     base64.StdEncoding.EncodeToString([]byte(ch.Item.Content)),
		}); serr != nil {
			warns = append(warns, title+": "+serr.Error())
			continue
		}
		if isUpdate {
			updated++
		} else {
			added++
		}
	}

	m.LastHash = marshalHashMap(next)
	m.LastCount = len(items)
	now := time.Now()
	m.LastSyncAt = &now
	m.Status = syncStatusIdle
	if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
		return nil, err
	}
	v := toSyncRunView(m)
	v.Added, v.Updated, v.Skipped, v.Total, v.Warnings = added, updated, skipped, len(items), warns
	return &v, nil
}

// failSync 记录失败状态与时间，并把错误返回给调用方（不 panic）。
func (s *Service) failSync(ctx context.Context, m *SyncSource, msg string) error {
	now := time.Now()
	m.LastSyncAt = &now
	m.Status = syncStatusFailed
	if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
		return err
	}
	return response.BadRequest("error.bad_request").WithMsg(msg)
}

// docIDsByTitle 查同知识库内标题相同的文档 ID：用于把「变更」实现为覆盖更新（删旧建新）。
func (s *Service) docIDsByTitle(ctx context.Context, kbID idgen.ID, title string) ([]idgen.ID, error) {
	var rows []Document
	if err := s.db.WithContext(ctx).Select("id").
		Where("kb_id = ? AND title = ?", int64(kbID), title).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]idgen.ID, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out, nil
}
