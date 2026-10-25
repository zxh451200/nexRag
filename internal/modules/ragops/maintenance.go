package ragops

// 面板化运维：备份 / 恢复 / 重建索引 / 清缓存 / 运维状态。
//
// 边界与取舍（与实现一致，见交付文档）：
//   - 备份只导出「当前租户」且带 tenant_id 列的业务表；不带 tenant_id 的表（引擎侧 engine_* 三张）跳过，
//     在响应 skipped 里列出。表清单来自 migrations/business/mysql 里实际存在的 biz_rag_* 表。
//   - 备份优先落对象存储（key 前缀 maintenance/backup/）；对象存储未配置（kind=off）时降级为本地目录
//     （默认 data/backups，可用 NEXRAG_BACKUP_DIR 覆盖），与 ragstore 本地实现的目录约定一致。
//   - 对象存储的 Store 接口已支持 List（local 列目录；s3 走 ListObjectsV2，需 s3:ListBucket），
//     GET backups 在权限缺失时降级为空列表（接口不报错）。
//   - 重建索引：同步接口一次最多 20 篇；更大批量走异步任务接口（reindex-jobs，状态落缓存）。
//   - 备份落盘可加密：设 NEXRAG_BACKUP_ENCRYPT=1 用 ragcrypto.Encrypt 加密整份载荷（默认为
//     AES-256-GCM，NEXRAG_CRYPTO_ALGO=sm4 时为 SM4-GCM），文件名 <ts>.json.enc；恢复按内容自动判别
//     （以 { 开头视为明文 JSON，否则先解密），故明文/加密、AES/SM4 可混存并互相恢复。
//   - 清缓存只删「代码里真实存在的键」：渠道 access_token（nex:ragch:token:<provider>:<channelID>）
//     与自愈计数（nex:t<租户>:ragops:selfheal:attempt|alerted:<docId>）。core/cache 只有
//     Get/Set/Incr/Del/Exists/Close，没有前缀扫描，故按库内渠道 / 文档枚举出具体键再删。
//   - 重建索引「同步 + 限量」：同步接口一次最多 20 篇；更大批量请走异步任务（reindex-jobs）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"

	"nextrag--git/core/cache"
	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/internal/modules/ragdoc"
	"nextrag--git/internal/modules/ragkb"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragcrypto"
	"nextrag--git/internal/ragengine"
	"nextrag--git/internal/raglock"
	"nextrag--git/internal/ragstore"
	"nextrag--git/pkg/idgen"
)

const (
	maintenanceBackupPrefix     = "maintenance/backup/"
	maintenanceBackupVersion    = 1
	maintenanceMaxBackupList    = 50
	maintenanceStatusBackupMax  = 10
	maintenanceReindexMaxDocs   = 20
	maintenanceDefaultBackupDir = "data/backups"

	// 异步重建索引：单任务最多 500 篇，按 20 篇一批处理；状态落缓存 2 小时。
	maintenanceReindexJobMaxDocs = 500
	maintenanceReindexJobBatch   = 20
	maintenanceReindexJobTTL     = 2 * time.Hour
	maintenanceReindexJobTimeout = 30 * time.Minute

	maintenanceBackupSuffix    = ".json"
	maintenanceBackupEncSuffix = ".json.enc"
	envBackupEncrypt           = "NEXRAG_BACKUP_ENCRYPT"

	cacheScopeAll          = "all"
	cacheScopeChannelToken = "channel-token"
	cacheScopeSelfHeal     = "selfheal"
)

// backupCandidateTables 是备份候选表：来自 migrations/business/mysql 里实际存在的 biz_rag_* 表。
var backupCandidateTables = []string{
	"biz_rag_ab_test", "biz_rag_agent", "biz_rag_alert_event", "biz_rag_alert_rule",
	"biz_rag_annotation", "biz_rag_api_key", "biz_rag_app", "biz_rag_app_publish",
	"biz_rag_approval", "biz_rag_batch_item", "biz_rag_batch_job", "biz_rag_channel",
	"biz_rag_channel_binding", "biz_rag_channel_message", "biz_rag_channel_user",
	"biz_rag_compliance_profile", "biz_rag_conversation", "biz_rag_document",
	"biz_rag_document_tag", "biz_rag_embedding_profile", "biz_rag_engine_chunk",
	"biz_rag_engine_dataset", "biz_rag_engine_document", "biz_rag_eval_case",
	"biz_rag_eval_run", "biz_rag_eval_set", "biz_rag_gap_analysis", "biz_rag_guard_policy",
	"biz_rag_kb", "biz_rag_kb_member", "biz_rag_kb_share", "biz_rag_message",
	"biz_rag_message_archive", "biz_rag_model", "biz_rag_prompt_template",
	"biz_rag_push_subscription", "biz_rag_qa_pair", "biz_rag_quota", "biz_rag_sync_source",
	"biz_rag_ticket", "biz_rag_tool", "biz_rag_trigger", "biz_rag_trigger_log",
	"biz_rag_usage_daily", "biz_rag_user_usage", "biz_rag_voice_profile", "biz_rag_workflow",
	"biz_rag_workflow_node_run", "biz_rag_workflow_run", "biz_rag_workflow_version",
}

// statusCountTables 是运维状态里统计行数的业务表（不存在或非租户表的自动跳过）。
var statusCountTables = []string{
	"biz_rag_kb", "biz_rag_document", "biz_rag_chunk", "biz_rag_engine_chunk",
	"biz_rag_conversation", "biz_rag_message",
}

// ---- DTO ----

// MaintenanceStatus 是运维状态概览。
type MaintenanceStatus struct {
	ObjectStore ObjStoreStatus  `json:"objectStore"`
	Cache       CacheStatus     `json:"cache"`
	Migration   MigrationStatus `json:"migration"`
	Tables      []TableCount    `json:"tables"`
	Backups     []BackupInfo    `json:"backups"`
}

// ObjStoreStatus 是对象存储状态。
type ObjStoreStatus struct {
	Kind     string `json:"kind"`
	Enabled  bool   `json:"enabled"`
	Writable bool   `json:"writable"`
	LocalDir string `json:"localDir,omitempty"`
	Bucket   string `json:"bucket,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
}

// CacheStatus 是缓存状态（驱动名来自对 *core.Deps.Cache 实现的反射；拿不到报 unknown）。
type CacheStatus struct {
	Driver string `json:"driver"`
}

// MigrationStatus 是业务迁移状态。
type MigrationStatus struct {
	Total      int    `json:"total"`
	MaxNo      int    `json:"maxNo"`
	MaxVersion string `json:"maxVersion"`
}

// TableCount 是一张业务表的行数。
type TableCount struct {
	Table string `json:"table"`
	Count int64  `json:"count"`
}

// BackupInfo 是一条备份。
type BackupInfo struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modifiedAt"`
}

// BackupList 是备份列表。
type BackupList struct {
	Items []BackupInfo `json:"items"`
	Total int          `json:"total"`
}

// CacheClearForm 是清缓存请求体。
type CacheClearForm struct {
	Scope string `json:"scope"`
}

// CacheClearResult 是清缓存结果（Cleared 为实际存在的键数）。
type CacheClearResult struct {
	Scope   string   `json:"scope"`
	Cleared int      `json:"cleared"`
	Keys    []string `json:"keys"`
}

// ReindexForm 是重建索引请求体。
type ReindexForm struct {
	KBID        string   `json:"kbId"`
	DocumentIDs []string `json:"documentIds"`
}

// ReindexItem 是单篇文档的重建结果。
type ReindexItem struct {
	DocumentID string `json:"documentId"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
}

// ReindexResult 是重建索引结果。
type ReindexResult struct {
	Total   int           `json:"total"`
	OK      int           `json:"ok"`
	Failed  int           `json:"failed"`
	Skipped int           `json:"skipped"`
	Items   []ReindexItem `json:"items"`
}

// ReindexJobView 是异步重建索引任务的状态（轮询接口返回）。
type ReindexJobView struct {
	ID         string `json:"id"`
	KBID       string `json:"kbId"`
	Status     string `json:"status"` // running | done | failed
	Total      int    `json:"total"`
	Done       int    `json:"done"`
	OK         int    `json:"ok"`
	Failed     int    `json:"failed"`
	Skipped    int    `json:"skipped"`
	Current    string `json:"current,omitempty"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt,omitempty"`
}

// reindexJobMemory 是 cache 未注入时的兜底存储（单实例 / 测试场景）。
var reindexJobMemory sync.Map

// BackupResult 是备份结果。
type BackupResult struct {
	Key       string         `json:"key"`
	Size      int64          `json:"size"`
	Tables    map[string]int `json:"tables"`
	Skipped   []string       `json:"skipped"`
	CreatedAt string         `json:"createdAt"`
	Encrypted bool           `json:"encrypted"`
}

// RestoreForm 是恢复请求体（dryRun 缺省为 true）。
type RestoreForm struct {
	Key     string   `json:"key"`
	DryRun  *bool    `json:"dryRun"`
	Tables  []string `json:"tables"`
	Confirm bool     `json:"confirm"`
}

// RestoreResult 是恢复结果。
type RestoreResult struct {
	DryRun        bool           `json:"dryRun"`
	Key           string         `json:"key"`
	Tables        map[string]int `json:"tables"`
	UnknownTables []string       `json:"unknownTables"`
	MissingTables []string       `json:"missingTables"`
	Restored      int            `json:"restored,omitempty"`
}

type backupDoc struct {
	Version   int                         `json:"version"`
	CreatedAt string                      `json:"createdAt"`
	TenantID  string                      `json:"tenantId"`
	Tables    map[string][]map[string]any `json:"tables"`
}

// ---- Handler ----

// MaintenanceStatus GET /ragops/maintenance/status
func (h *Handler) MaintenanceStatus(c *gin.Context) {
	v, err := h.svc.MaintenanceStatus(c.Request.Context())
	respond(c, v, err)
}

// MaintenanceBackups GET /ragops/maintenance/backups
func (h *Handler) MaintenanceBackups(c *gin.Context) {
	v, err := h.svc.ListBackups(c.Request.Context())
	respond(c, v, err)
}

// MaintenanceCacheClear POST /ragops/maintenance/cache/clear
func (h *Handler) MaintenanceCacheClear(c *gin.Context) {
	var f CacheClearForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.ClearCache(c.Request.Context(), f.Scope)
	respond(c, v, err)
}

// MaintenanceReindex POST /ragops/maintenance/reindex
func (h *Handler) MaintenanceReindex(c *gin.Context) {
	var f ReindexForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.Reindex(c.Request.Context(), f)
	respond(c, v, err)
}

// MaintenanceReindexStart POST /ragops/maintenance/reindex-jobs（异步，大批量）
func (h *Handler) MaintenanceReindexStart(c *gin.Context) {
	var f ReindexForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.StartReindexJob(c.Request.Context(), f)
	respond(c, v, err)
}

// MaintenanceReindexJob GET /ragops/maintenance/reindex-jobs/:id
func (h *Handler) MaintenanceReindexJob(c *gin.Context) {
	v, err := h.svc.ReindexJobStatus(c.Request.Context(), c.Param("id"))
	respond(c, v, err)
}

// MaintenanceBackup POST /ragops/maintenance/backup
func (h *Handler) MaintenanceBackup(c *gin.Context) {
	v, err := h.svc.Backup(c.Request.Context())
	respond(c, v, err)
}

// MaintenanceRestore POST /ragops/maintenance/restore
func (h *Handler) MaintenanceRestore(c *gin.Context) {
	var f RestoreForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.Restore(c.Request.Context(), f)
	respond(c, v, err)
}

// ---- Service：状态 ----

// MaintenanceStatus 返回只读概览：对象存储 / 缓存 / 迁移 / 业务表行数 / 最近备份。
func (s *Service) MaintenanceStatus(ctx context.Context) (*MaintenanceStatus, error) {
	st, cfg := maintStore()
	kind := normObjKind(cfg.Kind)
	obj := ObjStoreStatus{Kind: kind, Enabled: st != nil}
	if kind == "local" {
		obj.LocalDir = cfg.LocalDir
	}
	if kind == "s3" {
		obj.Bucket = cfg.Bucket
		obj.Endpoint = cfg.Endpoint
	}
	if st != nil {
		pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		probeKey := maintenanceBackupPrefix + ".probe"
		if perr := st.Put(pctx, probeKey, []byte("probe")); perr == nil {
			obj.Writable = true
			_ = st.Delete(pctx, probeKey)
		}
	}
	mig, err := s.migrationStatus(ctx)
	if err != nil {
		return nil, err
	}
	tables, err := s.statusTableCounts(ctx)
	if err != nil {
		return nil, err
	}
	backups, _ := s.listBackups(ctx)
	if len(backups) > maintenanceStatusBackupMax {
		backups = backups[:maintenanceStatusBackupMax]
	}
	return &MaintenanceStatus{
		ObjectStore: obj,
		Cache:       CacheStatus{Driver: cacheKind(s.cache)},
		Migration:   mig,
		Tables:      tables,
		Backups:     backups,
	}, nil
}

func (s *Service) migrationStatus(ctx context.Context) (MigrationStatus, error) {
	type vrow struct {
		Version string `gorm:"column:version"`
	}
	var rows []vrow
	if err := s.db.WithContext(ctx).Raw("SELECT version FROM sys_migration WHERE scope = ?", "business").Scan(&rows).Error; err != nil {
		return MigrationStatus{}, err
	}
	out := MigrationStatus{Total: len(rows)}
	for _, r := range rows {
		if n := leadingInt(r.Version); n > out.MaxNo {
			out.MaxNo = n
			out.MaxVersion = r.Version
		}
	}
	return out, nil
}

func (s *Service) statusTableCounts(ctx context.Context) ([]TableCount, error) {
	tid, _ := tenant.From(ctx)
	out := make([]TableCount, 0, len(statusCountTables))
	for _, t := range statusCountTables {
		ok, err := s.tableHasTenant(ctx, t)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		var n int64
		if err := s.db.WithContext(ctx).Raw("SELECT COUNT(*) FROM "+t+" WHERE tenant_id = ?", int64(tid)).Scan(&n).Error; err != nil {
			return nil, err
		}
		out = append(out, TableCount{Table: t, Count: n})
	}
	return out, nil
}

func (s *Service) tableHasTenant(ctx context.Context, table string) (bool, error) {
	var n int64
	q := "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = 'tenant_id'"
	if err := s.db.WithContext(ctx).Raw(q, table).Scan(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Service) tableExists(ctx context.Context, table string) (bool, error) {
	var n int64
	q := "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?"
	if err := s.db.WithContext(ctx).Raw(q, table).Scan(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// tenantTables 单次查询 information_schema，返回候选表里带 tenant_id 的（included）与不带 / 不存在的（skipped）。
func (s *Service) tenantTables(ctx context.Context) (included, skipped []string, err error) {
	type trow struct {
		TableName string `gorm:"column:table_name"`
	}
	var rows []trow
	q := "SELECT DISTINCT table_name AS table_name FROM information_schema.columns WHERE table_schema = DATABASE() AND column_name = 'tenant_id' AND table_name LIKE 'biz_rag_%'"
	if err := s.db.WithContext(ctx).Raw(q).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	has := make(map[string]bool, len(rows))
	for _, r := range rows {
		has[r.TableName] = true
	}
	included = []string{}
	skipped = []string{}
	for _, t := range backupCandidateTables {
		if has[t] {
			included = append(included, t)
		} else {
			skipped = append(skipped, t)
		}
	}
	return included, skipped, nil
}

// ---- Service：缓存 ----

// ClearCache 按 scope 删除代码里真实存在的缓存键：all / channel-token / selfheal。
func (s *Service) ClearCache(ctx context.Context, scope string) (*CacheClearResult, error) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = cacheScopeAll
	}
	switch scope {
	case cacheScopeAll, cacheScopeChannelToken, cacheScopeSelfHeal:
	default:
		return nil, badReq("unknown cache scope (want all|channel-token|selfheal)")
	}
	keys := []string{}
	if scope == cacheScopeAll || scope == cacheScopeChannelToken {
		ck, err := s.channelTokenKeys(ctx)
		if err != nil {
			return nil, err
		}
		keys = append(keys, ck...)
	}
	if scope == cacheScopeAll || scope == cacheScopeSelfHeal {
		sk, err := s.selfHealKeys(ctx)
		if err != nil {
			return nil, err
		}
		keys = append(keys, sk...)
	}
	keys = dedupeStrings(keys)
	res := &CacheClearResult{Scope: scope, Keys: keys}
	if s.cache == nil || len(keys) == 0 {
		return res, nil
	}
	for _, k := range keys {
		if ok, _ := s.cache.Exists(ctx, k); ok {
			res.Cleared++
		}
	}
	if err := s.cache.Del(ctx, keys...); err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Service) channelTokenKeys(ctx context.Context) ([]string, error) {
	tid, _ := tenant.From(ctx)
	type chrow struct {
		ID       int64  `gorm:"column:id"`
		Provider string `gorm:"column:provider"`
	}
	var rows []chrow
	if err := s.db.WithContext(ctx).Raw("SELECT id, provider FROM biz_rag_channel WHERE tenant_id = ?", int64(tid)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if strings.TrimSpace(r.Provider) == "" {
			continue
		}
		out = append(out, cache.GlobalKey("ragch", "token", r.Provider, idgen.ID(r.ID).String()))
	}
	return out, nil
}

func (s *Service) selfHealKeys(ctx context.Context) ([]string, error) {
	tid, _ := tenant.From(ctx)
	type drow struct {
		ID int64 `gorm:"column:id"`
	}
	var rows []drow
	if err := s.db.WithContext(ctx).Raw("SELECT id FROM biz_rag_document WHERE tenant_id = ?", int64(tid)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows)*2)
	for _, r := range rows {
		did := idgen.ID(r.ID)
		out = append(out, cache.Key(ctx, "ragops", "selfheal", "attempt", did.String()))
		out = append(out, cache.Key(ctx, "ragops", "selfheal", "alerted", did.String()))
	}
	return out, nil
}

// ---- Service：重建索引 ----

// Reindex 对 KB 范围内文档重建索引（删引擎侧文档 -> 用对象存储里的原始字节重新摄取）。同步 + 限量。
func (s *Service) Reindex(ctx context.Context, f ReindexForm) (*ReindexResult, error) {
	kbID, err := idgen.Parse(strings.TrimSpace(f.KBID))
	if err != nil || kbID == 0 {
		return nil, badReq("invalid kbId")
	}
	tid, _ := tenant.From(ctx)
	var kb struct {
		ID int64 `gorm:"column:id"`
	}
	if err := s.db.WithContext(ctx).Raw("SELECT id FROM biz_rag_kb WHERE id = ? AND tenant_id = ?", int64(kbID), int64(tid)).Scan(&kb).Error; err != nil {
		return nil, err
	}
	if kb.ID == 0 {
		return nil, response.NotFound("error.not_found")
	}
	if len(f.DocumentIDs) > maintenanceReindexMaxDocs {
		return nil, badReq(fmt.Sprintf("too many documentIds (%d > %d); narrow the selection", len(f.DocumentIDs), maintenanceReindexMaxDocs))
	}
	q := "SELECT * FROM biz_rag_document WHERE tenant_id = ? AND kb_id = ?"
	args := []any{int64(tid), int64(kbID)}
	if len(f.DocumentIDs) > 0 {
		ids := parseIDs(f.DocumentIDs)
		if len(ids) == 0 {
			return nil, badReq("invalid documentIds")
		}
		q += " AND id IN ?"
		args = append(args, ids64(ids))
	}
	var docs []ragdoc.Document
	if err := s.db.WithContext(ctx).Raw(q, args...).Scan(&docs).Error; err != nil {
		return nil, err
	}
	if len(docs) > maintenanceReindexMaxDocs {
		return nil, badReq(fmt.Sprintf("too many documents (%d > %d); narrow with documentIds or split into batches", len(docs), maintenanceReindexMaxDocs))
	}
	st, _ := maintStore()
	kbSvc := ragkb.NewService(s.db)
	modelSvc := ragmodel.NewService(s.db)
	res := &ReindexResult{Total: len(docs), Items: make([]ReindexItem, 0, len(docs))}
	for i := range docs {
		d := &docs[i]
		status, msg := s.reindexOne(ctx, d, st, kbSvc, modelSvc)
		switch status {
		case "ok":
			res.OK++
		case "skipped":
			res.Skipped++
		default:
			res.Failed++
		}
		res.Items = append(res.Items, ReindexItem{DocumentID: d.ID.String(), Status: status, Error: msg})
	}
	return res, nil
}

// StartReindexJob 启动异步重建索引任务（大批量 >20 篇），立即返回任务状态，后台按批处理。
// 同一知识库同一时间只允许一个任务（缓存锁）；任务状态落缓存 2 小时（cache 未注入时用进程内兜底）。
func (s *Service) StartReindexJob(ctx context.Context, f ReindexForm) (*ReindexJobView, error) {
	kbID, err := idgen.Parse(strings.TrimSpace(f.KBID))
	if err != nil || kbID == 0 {
		return nil, badReq("invalid kbId")
	}
	tid, ok := tenant.From(ctx)
	if !ok {
		return nil, badReq("no tenant in context")
	}
	var kb struct {
		ID int64 `gorm:"column:id"`
	}
	if err := s.db.WithContext(ctx).Raw("SELECT id FROM biz_rag_kb WHERE id = ? AND tenant_id = ?", int64(kbID), int64(tid)).Scan(&kb).Error; err != nil {
		return nil, err
	}
	if kb.ID == 0 {
		return nil, response.NotFound("error.not_found")
	}
	ids, err := s.reindexDocIDs(ctx, tid, kbID, f.DocumentIDs, maintenanceReindexJobMaxDocs)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, badReq("no documents to reindex")
	}
	lockKey := s.jobLockKey(ctx, kbID)
	release, acquired, lerr := raglock.Acquire(ctx, s.cache, lockKey, maintenanceReindexJobTTL)
	if lerr != nil {
		return nil, lerr
	}
	if !acquired {
		return nil, response.Conflict("error.bad_request").WithMsg("a reindex job is already running for this knowledge base")
	}
	jobID, jerr := idgen.Next()
	if jerr != nil {
		release()
		return nil, jerr
	}
	job := &ReindexJobView{
		ID: jobID.String(), KBID: kbID.String(), Status: "running",
		Total: len(ids), StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := s.putReindexJob(ctx, job); err != nil {
		release()
		return nil, err
	}
	jobCtx := tenant.With(context.WithoutCancel(ctx), tid)
	go s.runReindexJob(jobCtx, job.ID, ids, release)
	return job, nil
}

// ReindexJobStatus 读取异步任务状态（租户隔离由 cache.Key 的租户前缀保证）。
// 进程重启/崩溃会让任务停在 running；超过任务超时时间后按失败回收并释放知识库锁。
func (s *Service) ReindexJobStatus(ctx context.Context, id string) (*ReindexJobView, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, badReq("invalid job id")
	}
	job, err := s.getReindexJob(ctx, id)
	if err != nil {
		return nil, err
	}
	if job.Status == "running" {
		if started, perr := time.Parse(time.RFC3339, job.StartedAt); perr == nil && time.Since(started) > maintenanceReindexJobTimeout {
			job.Status = "failed"
			job.Error = "job interrupted or timed out"
			job.FinishedAt = time.Now().UTC().Format(time.RFC3339)
			_ = s.putReindexJob(ctx, job)
			if s.cache != nil {
				if kbID, kerr := idgen.Parse(job.KBID); kerr == nil && kbID != 0 {
					_ = s.cache.Del(ctx, s.jobLockKey(ctx, kbID))
				}
			}
		}
	}
	return job, nil
}

func (s *Service) jobLockKey(ctx context.Context, kbID idgen.ID) string {
	return cache.Key(ctx, "ragops", "reindex-job", "lock", kbID.String())
}

// reindexDocIDs 收集任务范围内的文档 ID（最多 limit 篇；超出直接拒绝并提示缩窄范围）。
func (s *Service) reindexDocIDs(ctx context.Context, tid idgen.ID, kbID idgen.ID, docIDs []string, limit int) ([]int64, error) {
	q := "SELECT id FROM biz_rag_document WHERE tenant_id = ? AND kb_id = ?"
	args := []any{int64(tid), int64(kbID)}
	if len(docIDs) > 0 {
		ids := parseIDs(docIDs)
		if len(ids) == 0 {
			return nil, badReq("invalid documentIds")
		}
		q += " AND id IN ?"
		args = append(args, ids64(ids))
	}
	q += " ORDER BY id ASC LIMIT ?"
	args = append(args, limit+1)
	var rows []struct {
		ID int64 `gorm:"column:id"`
	}
	if err := s.db.WithContext(ctx).Raw(q, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) > limit {
		return nil, badReq(fmt.Sprintf("too many documents (> %d); narrow the selection", limit))
	}
	out := make([]int64, len(rows))
	for i := range rows {
		out[i] = rows[i].ID
	}
	return out, nil
}

func (s *Service) runReindexJob(ctx context.Context, jobID string, ids []int64, release func()) {
	defer release()
	job, err := s.getReindexJob(ctx, jobID)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, maintenanceReindexJobTimeout)
	defer cancel()
	tid, _ := tenant.From(ctx)
	st, _ := maintStore()
	kbSvc := ragkb.NewService(s.db)
	modelSvc := ragmodel.NewService(s.db)
	for start := 0; start < len(ids); start += maintenanceReindexJobBatch {
		end := start + maintenanceReindexJobBatch
		if end > len(ids) {
			end = len(ids)
		}
		batch := ids[start:end]
		var docs []ragdoc.Document
		if err := s.db.WithContext(ctx).Where("tenant_id = ? AND id IN ?", int64(tid), batch).Find(&docs).Error; err != nil {
			job.Status = "failed"
			job.Error = "load documents: " + err.Error()
			job.FinishedAt = time.Now().UTC().Format(time.RFC3339)
			_ = s.putReindexJob(ctx, job)
			return
		}
		// 文档在列出后被删除：按跳过计数，保证 Done 能收敛到 Total。
		if missing := len(batch) - len(docs); missing > 0 {
			job.Done += missing
			job.Skipped += missing
		}
		for i := range docs {
			status, msg := s.reindexOne(ctx, &docs[i], st, kbSvc, modelSvc)
			switch status {
			case "ok":
				job.OK++
			case "skipped":
				job.Skipped++
			default:
				job.Failed++
				if job.Error == "" {
					job.Error = msg
				}
			}
			job.Done++
			job.Current = docs[i].ID.String()
			_ = s.putReindexJob(ctx, job)
		}
	}
	job.Status = "done"
	job.Current = ""
	job.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	_ = s.putReindexJob(ctx, job)
}

func (s *Service) jobKey(ctx context.Context, id string) string {
	return cache.Key(ctx, "ragops", "reindex-job", "state", id)
}

func (s *Service) putReindexJob(ctx context.Context, job *ReindexJobView) error {
	raw, err := json.Marshal(job)
	if err != nil {
		return err
	}
	if s.cache == nil {
		reindexJobMemory.Store(job.ID, string(raw))
		return nil
	}
	return s.cache.Set(ctx, s.jobKey(ctx, job.ID), string(raw), maintenanceReindexJobTTL)
}

func (s *Service) getReindexJob(ctx context.Context, id string) (*ReindexJobView, error) {
	var raw string
	if s.cache == nil {
		v, ok := reindexJobMemory.Load(id)
		if !ok {
			return nil, response.NotFound("error.not_found")
		}
		raw = v.(string)
	} else {
		v, err := s.cache.Get(ctx, s.jobKey(ctx, id))
		if errors.Is(err, cache.ErrNotFound) {
			return nil, response.NotFound("error.not_found")
		}
		if err != nil {
			return nil, err
		}
		raw = v
	}
	var job ReindexJobView
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		return nil, err
	}
	return &job, nil
}

func (s *Service) reindexOne(ctx context.Context, d *ragdoc.Document, st ragstore.Store, kbSvc *ragkb.Service, modelSvc *ragmodel.Service) (string, string) {
	// 优先用留存正文（文本类 / OCR / 人工校对）：这样即使对象存储关闭或原始 blob 不在，
	// 也能真正重建索引；二进制文档（PDF/Word）仍回退原始 blob。
	payload := []byte(nil)
	payloadType := d.ContentType
	if strings.TrimSpace(d.ContentText) != "" {
		payload = []byte(d.ContentText)
		payloadType = "text/plain"
	} else {
		key := strings.TrimSpace(d.StorageKey)
		if key == "" {
			return "skipped", "content not persisted (object store off); cannot re-ingest"
		}
		if st == nil {
			return "skipped", "object store unavailable"
		}
		data, err := st.Get(ctx, key)
		if err != nil {
			return "failed", "read blob: " + err.Error()
		}
		payload = data
	}
	datasetID, err := kbSvc.EngineDatasetID(ctx, d.KBID)
	if err != nil {
		return "failed", err.Error()
	}
	if strings.TrimSpace(datasetID) == "" {
		return "failed", "knowledge base has no engine dataset"
	}
	eng, err := modelSvc.Engine(ctx)
	if err != nil {
		return "failed", "engine unavailable: " + err.Error()
	}
	if strings.TrimSpace(d.EngineDocID) != "" {
		_ = eng.DeleteDocument(ctx, datasetID, d.EngineDocID)
	}
	res, err := eng.Ingest(ctx, ragengine.IngestRequest{
		DatasetID: datasetID, DocID: d.ID.String(), Name: d.Title,
		Filename: d.Filename, ContentType: payloadType, Data: payload,
	})
	if err != nil {
		d.Status = ragengine.StatusFailed
		d.LastError = err.Error()
		_ = s.db.WithContext(ctx).Save(d).Error
		return "failed", err.Error()
	}
	d.EngineDocID = res.EngineDocID
	d.Status = res.Status
	if stt, serr := eng.IngestStatus(ctx, datasetID, res.EngineDocID); serr == nil {
		d.Status = stt.Status
		d.Progress = stt.Progress
		d.ChunkCount = stt.ChunkCount
		if stt.Error != "" {
			d.LastError = stt.Error
		} else if stt.Status != ragengine.StatusFailed {
			d.LastError = ""
		}
	}
	if err := s.db.WithContext(ctx).Save(d).Error; err != nil {
		return "failed", err.Error()
	}
	return "ok", ""
}

// ---- Service：备份 ----

// Backup 导出当前租户业务数据为 JSON，落对象存储（或本地目录），返回 key / size / 每表行数。
func (s *Service) Backup(ctx context.Context) (*BackupResult, error) {
	tid, ok := tenant.From(ctx)
	if !ok {
		return nil, badReq("no tenant in context")
	}
	included, skipped, err := s.tenantTables(ctx)
	if err != nil {
		return nil, err
	}
	tables := make(map[string][]map[string]any, len(included))
	counts := make(map[string]int, len(included))
	for _, t := range included {
		rows, derr := s.dumpTable(ctx, t, tid)
		if derr != nil {
			return nil, derr
		}
		tables[t] = rows
		counts[t] = len(rows)
	}
	createdAt := time.Now().UTC()
	doc := backupDoc{
		Version:   maintenanceBackupVersion,
		CreatedAt: createdAt.Format(time.RFC3339),
		TenantID:  tid.String(),
		Tables:    tables,
	}
	data, merr := json.Marshal(doc)
	if merr != nil {
		return nil, merr
	}
	stamp := createdAt.Format("20060102150405")
	name := stamp + maintenanceBackupSuffix
	payload := data
	encrypted := backupEncryptEnabled()
	if encrypted {
		enc, eerr := ragcrypto.Encrypt(string(data))
		if eerr != nil {
			return nil, eerr
		}
		name = stamp + maintenanceBackupEncSuffix
		payload = []byte(enc)
	}
	key := maintenanceBackupPrefix + name
	st, _ := maintStore()
	if st != nil {
		if perr := st.Put(ctx, key, payload); perr != nil {
			return nil, perr
		}
	} else {
		if werr := writeLocalBackup(backupDir(), name, payload); werr != nil {
			return nil, werr
		}
		key = name
	}
	return &BackupResult{Key: key, Size: int64(len(payload)), Tables: counts, Skipped: skipped, CreatedAt: doc.CreatedAt, Encrypted: encrypted}, nil
}

func (s *Service) dumpTable(ctx context.Context, table string, tid idgen.ID) ([]map[string]any, error) {
	rows, err := s.db.WithContext(ctx).Raw("SELECT * FROM "+table+" WHERE tenant_id = ?", int64(tid)).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			m[c] = normalizeSQLValue(vals[i])
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func normalizeSQLValue(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case []byte:
		return string(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	default:
		return v
	}
}

// ---- Service：备份列表 ----

// ListBackups 返回备份列表（最多 50 条）。
func (s *Service) ListBackups(ctx context.Context) (*BackupList, error) {
	items, err := s.listBackups(ctx)
	if err != nil {
		return nil, err
	}
	return &BackupList{Items: items, Total: len(items)}, nil
}

// listBackups 返回备份列表；s3 走 ListObjectsV2（需要桶的 s3:ListBucket 权限），
// 列举失败时降级为空列表而不是报错（与既有运维面板「接口不报错」口径一致）。
func (s *Service) listBackups(ctx context.Context) ([]BackupInfo, error) {
	_, cfg := maintStore()
	var out []BackupInfo
	var err error
	switch normObjKind(cfg.Kind) {
	case "local":
		out, err = listLocalBackups(filepath.Join(cfg.LocalDir, "maintenance", "backup"), maintenanceBackupPrefix)
	case "s3":
		out = []BackupInfo{}
		if st, _ := maintStore(); st != nil {
			if objs, lerr := st.List(ctx, maintenanceBackupPrefix); lerr == nil {
				for _, o := range objs {
					name := strings.TrimPrefix(o.Key, maintenanceBackupPrefix)
					if name == "" || strings.Contains(name, "/") || !isBackupName(name) {
						continue
					}
					out = append(out, BackupInfo{
						Key:        o.Key,
						Name:       name,
						Size:       o.Size,
						ModifiedAt: o.ModifiedAt.UTC().Format(time.RFC3339),
					})
				}
			}
		}
	default:
		out, err = listLocalBackups(backupDir(), "")
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModifiedAt > out[j].ModifiedAt })
	if len(out) > maintenanceMaxBackupList {
		out = out[:maintenanceMaxBackupList]
	}
	if out == nil {
		out = []BackupInfo{}
	}
	return out, nil
}

func listLocalBackups(dir, keyPrefix string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupInfo{}, nil
		}
		return nil, err
	}
	out := []BackupInfo{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !isBackupName(name) {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		out = append(out, BackupInfo{
			Key:        keyPrefix + name,
			Name:       name,
			Size:       info.Size(),
			ModifiedAt: info.ModTime().UTC().Format(time.RFC3339),
		})
	}
	return out, nil
}

// ---- Service：恢复 ----

// Restore 从备份恢复：默认 dryRun（只读回校验）；dryRun=false 需 confirm=true 才执行 upsert。
func (s *Service) Restore(ctx context.Context, f RestoreForm) (*RestoreResult, error) {
	key := strings.TrimSpace(f.Key)
	if key == "" || !validBackupKey(key) {
		return nil, badReq("invalid backup key")
	}
	dry := f.DryRun == nil || *f.DryRun
	if !dry && !f.Confirm {
		return nil, badReq("confirm=true is required when dryRun=false")
	}
	data, err := s.readBackup(ctx, key)
	if err != nil {
		if errors.Is(err, ragstore.ErrNotFound) {
			return nil, response.NotFound("error.not_found")
		}
		return nil, err
	}
	data, derr := decodeBackupPayload(data)
	if derr != nil {
		return nil, badReq("invalid backup payload (decrypt failed)")
	}
	var doc backupDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, badReq("invalid backup payload")
	}
	tid, _ := tenant.From(ctx)
	want := map[string]bool{}
	for _, t := range f.Tables {
		if t = strings.TrimSpace(t); t != "" {
			want[t] = true
		}
	}
	counts := map[string]int{}
	unknown := []string{}
	missing := []string{}
	doTables := []string{}
	for _, t := range sortedTableKeys(doc.Tables) {
		if len(want) > 0 && !want[t] {
			continue
		}
		if !isBackupCandidate(t) {
			unknown = append(unknown, t)
			continue
		}
		exist, eerr := s.tableExists(ctx, t)
		if eerr != nil {
			return nil, eerr
		}
		if !exist {
			missing = append(missing, t)
			continue
		}
		counts[t] = len(doc.Tables[t])
		doTables = append(doTables, t)
	}
	for t := range want {
		if _, ok := doc.Tables[t]; !ok {
			unknown = append(unknown, t)
		}
	}
	res := &RestoreResult{
		DryRun:        dry,
		Key:           key,
		Tables:        counts,
		UnknownTables: dedupeStrings(unknown),
		MissingTables: dedupeStrings(missing),
	}
	if dry {
		return res, nil
	}
	upserted := map[string]int{}
	total := 0
	for _, t := range doTables {
		n, uerr := s.restoreTable(ctx, t, tid, doc.Tables[t])
		if uerr != nil {
			return nil, uerr
		}
		upserted[t] = n
		total += n
	}
	res.Tables = upserted
	res.Restored = total
	return res, nil
}

func (s *Service) restoreTable(ctx context.Context, table string, tid idgen.ID, rows []map[string]any) (int, error) {
	cols, err := s.tableColumnTypes(ctx, table)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, row := range rows {
		insert := make(map[string]any, len(row)+1)
		for k, v := range row {
			dt, ok := cols[k]
			if !ok {
				continue // 备份里出现库里没有的列：跳过（结构可能已演进）
			}
			insert[k] = coerceValue(dt, v)
		}
		insert["tenant_id"] = int64(tid) // 强制改成当前租户，防跨租户注入
		upd := make([]string, 0, len(insert))
		for k := range insert {
			if k == "id" || k == "tenant_id" {
				continue
			}
			upd = append(upd, k)
		}
		sort.Strings(upd)
		if err := s.db.WithContext(ctx).Table(table).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns(upd),
		}).Create(insert).Error; err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Service) tableColumnTypes(ctx context.Context, table string) (map[string]string, error) {
	type crow struct {
		Name string `gorm:"column:column_name"`
		Type string `gorm:"column:data_type"`
	}
	var rows []crow
	q := "SELECT column_name AS column_name, data_type AS data_type FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ?"
	if err := s.db.WithContext(ctx).Raw(q, table).Scan(&rows).Error; err != nil {
		return nil, err
	}
	m := make(map[string]string, len(rows))
	for _, r := range rows {
		m[r.Name] = r.Type
	}
	return m, nil
}

func (s *Service) readBackup(ctx context.Context, key string) ([]byte, error) {
	st, _ := maintStore()
	if st != nil && strings.HasPrefix(key, maintenanceBackupPrefix) {
		return st.Get(ctx, key)
	}
	b, err := os.ReadFile(filepath.Join(backupDir(), key))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ragstore.ErrNotFound
		}
		return nil, err
	}
	return b, nil
}

// ---- 纯函数 / 工具 ----

// validBackupKey 校验备份 key：拒绝空、绝对路径、反斜杠与 ".."；只允许 maintenance/backup/<名>.json 或裸 <名>.json。
func validBackupKey(key string) bool {
	k := strings.TrimSpace(key)
	if k == "" || strings.Contains(k, "..") || strings.Contains(k, "\\") || strings.HasPrefix(k, "/") {
		return false
	}
	if strings.HasPrefix(k, maintenanceBackupPrefix) {
		name := strings.TrimPrefix(k, maintenanceBackupPrefix)
		return name != "" && !strings.Contains(name, "/") && isBackupName(name)
	}
	return !strings.Contains(k, "/") && isBackupName(k)
}

// isBackupName 报告文件名是否是一个备份（明文 .json 或加密 .json.enc）。
func isBackupName(name string) bool {
	return strings.HasSuffix(name, maintenanceBackupSuffix) || strings.HasSuffix(name, maintenanceBackupEncSuffix)
}

func isBackupCandidate(t string) bool {
	for _, c := range backupCandidateTables {
		if c == t {
			return true
		}
	}
	return false
}

func sortedTableKeys(m map[string][]map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func maintStore() (ragstore.Store, ragstore.Config) {
	cfg := ragstore.FromEnv()
	st, _ := ragstore.New(cfg)
	return st, cfg
}

// backupEncryptEnabled 报告备份落盘是否加密（NEXRAG_BACKUP_ENCRYPT 为真值）。
func backupEncryptEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(envBackupEncrypt))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// decodeBackupPayload 兼容明文 JSON 与加密载荷：以 { 开头视为明文；否则用 ragcrypto 解密，
// 且解密结果必须仍是 JSON（否则视为非法载荷）——ragcrypto.Decrypt 对非密文会按明文直通，
// 故这里多一道「结果必须是 JSON」的校验，避免把任意字节当成备份。
func decodeBackupPayload(payload []byte) ([]byte, error) {
	trimmed := strings.TrimSpace(string(payload))
	if strings.HasPrefix(trimmed, "{") {
		return payload, nil
	}
	plain, err := ragcrypto.Decrypt(trimmed)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.TrimSpace(plain), "{") {
		return nil, errors.New("backup payload is neither JSON nor decryptable ciphertext")
	}
	return []byte(plain), nil
}

func normObjKind(k string) string {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "", "off":
		return "off"
	case "local":
		return "local"
	case "s3":
		return "s3"
	default:
		return strings.ToLower(strings.TrimSpace(k))
	}
}

// cacheKind 从 cache.Cache 实现的名字推断驱动：mem / redis；拿不到报 unknown。
// core/metrics 会用 meteredCache 包一层（内嵌 cache.Cache），故沿内嵌接口逐层解包。
func cacheKind(c cache.Cache) (kind string) {
	if c == nil {
		return "unknown"
	}
	defer func() { recover() }() // 反射解包异常一律降级为 unknown，绝不让 status 500
	v := reflect.ValueOf(c)
	for i := 0; i < 4; i++ {
		if !v.IsValid() {
			break
		}
		if n := v.Type().String(); strings.Contains(n, "redis") {
			return "redis"
		} else if strings.Contains(n, "memory") {
			return "mem"
		}
		if v.Kind() == reflect.Ptr {
			if v.IsNil() {
				break
			}
			v = v.Elem()
			continue
		}
		if v.Kind() != reflect.Struct {
			break
		}
		var next reflect.Value
		found := false
		for j := 0; j < v.NumField(); j++ {
			f := v.Field(j)
			if f.Kind() == reflect.Interface && !f.IsNil() {
				next = f.Elem()
				found = true
				break
			}
		}
		if !found || !next.IsValid() {
			break
		}
		v = next
	}
	return "unknown"
}

func backupDir() string {
	if d := strings.TrimSpace(os.Getenv("NEXRAG_BACKUP_DIR")); d != "" {
		return d
	}
	return maintenanceDefaultBackupDir
}

func writeLocalBackup(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), data, 0o644)
}

func leadingInt(s string) int {
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func coerceValue(dataType string, v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	switch strings.ToLower(dataType) {
	case "datetime", "timestamp", "date":
		if t, err := parseAnyTime(s); err == nil {
			return t
		}
	}
	return v
}

func parseAnyTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("empty time")
	}
	layouts := []string{
		time.RFC3339Nano, time.RFC3339,
		"2006-01-02 15:04:05.999999", "2006-01-02 15:04:05", "2006-01-02",
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unparseable time %q", s)
}
