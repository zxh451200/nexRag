package ragchat

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"nextrag--git/core"
	"nextrag--git/core/database"
	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/pkg/idgen"
)

// 会话 / 消息归档：把长期不活跃会话的消息搬进 biz_rag_message_archive 并打标记，支持按保留期硬删。
// 目的：控制 biz_rag_message 体积、满足留存与合规策略；归档不影响在线读写（列表 / 详情仍按 id 查询）。

const (
	// archiveDefaultLimit 是单次归档处理的会话数上限。
	archiveDefaultLimit = 200
	// archiveBatchSize 是归档写入的批量大小。
	archiveBatchSize = 200
)

// ArchiveStats 是一次归档执行的结果。
type ArchiveStats struct {
	Conversations int   "json:\"conversations\""
	Messages      int64 "json:\"messages\""
}

// ArchiveRunForm 是手动归档的请求体。
type ArchiveRunForm struct {
	BeforeDays int "json:\"beforeDays\""
	Limit      int "json:\"limit\""
}

// ArchivePurgeForm 是清理归档的请求体。
type ArchivePurgeForm struct {
	KeepDays int "json:\"keepDays\""
}

// ArchiveStatsView 是归档概览。
type ArchiveStatsView struct {
	ArchivedConversations int64 "json:\"archivedConversations\""
	ArchivedMessages      int64 "json:\"archivedMessages\""
	LiveMessages          int64 "json:\"liveMessages\""
}

// MessageArchive 对应表 biz_rag_message_archive：结构与 biz_rag_message 对齐，外加 archived_at。
type MessageArchive struct {
	database.TenantModel
	ConversationID  idgen.ID   "gorm:\"column:conversation_id\""
	Role            string     "gorm:\"column:role\""
	Content         string     "gorm:\"column:content\""
	Citations       string     "gorm:\"column:citations\""
	Tokens          int        "gorm:\"column:tokens\""
	LatencyMs       int        "gorm:\"column:latency_ms\""
	Feedback        string     "gorm:\"column:feedback\""
	FeedbackComment string     "gorm:\"column:feedback_comment\""
	GuardHit        string     "gorm:\"column:guard_hit\""
	ArchivedAt      *time.Time "gorm:\"column:archived_at\""
}

// TableName 指定表名。
func (MessageArchive) TableName() string { return "biz_rag_message_archive" }

// archiveCutoff 返回归档截止时间：now 往前 beforeDays 天（beforeDays <= 0 时原样返回 now）。
func archiveCutoff(beforeDays int, now time.Time) time.Time {
	if beforeDays <= 0 {
		return now
	}
	return now.AddDate(0, 0, -beforeDays)
}

// clampLimit 归一归档批量上限。
func clampLimit(limit int) int {
	if limit <= 0 {
		return archiveDefaultLimit
	}
	return limit
}

// ArchiveConversations 把 before 之前不再活跃、且尚未归档的会话消息搬进归档表，并给会话打归档标记。
// limit 为单次处理的会话数上限；返回处理的会话数与搬移的消息数。租户隔离由 TenantModel 自动追加。
func (s *Service) ArchiveConversations(ctx context.Context, before time.Time, limit int) (ArchiveStats, error) {
	var stats ArchiveStats
	var convs []Conversation
	if err := s.db.WithContext(ctx).
		Where("archived_at IS NULL").
		Where("last_message_at IS NOT NULL AND last_message_at < ?", before).
		Order("id ASC").Limit(clampLimit(limit)).Find(&convs).Error; err != nil {
		return stats, err
	}
	now := time.Now()
	for i := range convs {
		moved, err := s.archiveOne(ctx, convs[i].ID, now)
		if err != nil {
			return stats, err
		}
		stats.Conversations++
		stats.Messages += moved
	}
	return stats, nil
}

// archiveOne 归档单个会话：取全部消息 -> 写归档表 -> 删原消息 -> 标记会话归档时间。
func (s *Service) archiveOne(ctx context.Context, convID idgen.ID, now time.Time) (int64, error) {
	var msgs []Message
	if err := s.db.WithContext(ctx).Where("conversation_id = ?", int64(convID)).Find(&msgs).Error; err != nil {
		return 0, err
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(msgs) > 0 {
			rows := make([]MessageArchive, 0, len(msgs))
			for i := range msgs {
				m := &msgs[i]
				rows = append(rows, MessageArchive{
					ConversationID: m.ConversationID, Role: m.Role, Content: m.Content,
					Citations: m.Citations, Tokens: m.Tokens, LatencyMs: m.LatencyMs,
					Feedback: m.Feedback, FeedbackComment: m.FeedbackComment, GuardHit: m.GuardHit,
					ArchivedAt: &now,
				})
			}
			if err := tx.CreateInBatches(&rows, archiveBatchSize).Error; err != nil {
				return err
			}
			if err := tx.Where("conversation_id = ?", int64(convID)).Delete(&Message{}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&Conversation{}).Where("id = ?", int64(convID)).Update("archived_at", now).Error
	})
	if err != nil {
		return 0, err
	}
	return int64(len(msgs)), nil
}

// PurgeArchive 硬删 archived_at 早于 before 的归档消息，返回删除行数。
func (s *Service) PurgeArchive(ctx context.Context, before time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Where("archived_at IS NOT NULL AND archived_at < ?", before).Delete(&MessageArchive{})
	return res.RowsAffected, res.Error
}

// ArchiveStats 返回归档概览（已归档会话数 / 已归档消息数 / 在线消息数）。
func (s *Service) ArchiveStats(ctx context.Context) (*ArchiveStatsView, error) {
	var v ArchiveStatsView
	if err := s.db.WithContext(ctx).Model(&Conversation{}).Where("archived_at IS NOT NULL").Count(&v.ArchivedConversations).Error; err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Model(&MessageArchive{}).Count(&v.ArchivedMessages).Error; err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Model(&Message{}).Count(&v.LiveMessages).Error; err != nil {
		return nil, err
	}
	return &v, nil
}

// ---- 手动触发的 HTTP handler ----

// ArchiveStats GET /ragchats/archive/stats
func (h *Handler) ArchiveStats(c *gin.Context) {
	v, err := h.svc.ArchiveStats(c.Request.Context())
	respond(c, v, err)
}

// RunArchive POST /ragchats/archive/run
func (h *Handler) RunArchive(c *gin.Context) {
	var f ArchiveRunForm
	if !response.BindJSON(c, &f) {
		return
	}
	before := archiveCutoff(f.BeforeDays, time.Now())
	st, err := h.svc.ArchiveConversations(c.Request.Context(), before, f.Limit)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, st)
}

// PurgeArchive POST /ragchats/archive/purge
func (h *Handler) PurgeArchive(c *gin.Context) {
	var f ArchivePurgeForm
	if !response.BindJSON(c, &f) {
		return
	}
	before := archiveCutoff(f.KeepDays, time.Now())
	n, err := h.svc.PurgeArchive(c.Request.Context(), before)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, map[string]any{"purged": n})
}

// registerArchiveRoutes 注册归档路由（写操作走审计）。
func registerArchiveRoutes(r *gin.RouterGroup, h *Handler) {
	r.GET("/ragchats/archive/stats", core.Perm("ragchat:list"), h.ArchiveStats)
	r.POST("/ragchats/archive/run", core.Perm("ragchat:edit"), audit("ragchat", "archive"), h.RunArchive)
	r.POST("/ragchats/archive/purge", core.Perm("ragchat:delete"), audit("ragchat", "purge"), h.PurgeArchive)
}

// ---- 定时归档 ----

// archiveConfig 是定时归档配置（来自 NEXRAG_ARCHIVE_* 环境变量）。
type archiveConfig struct {
	interval   time.Duration
	beforeDays int
	keepDays   int
	limit      int
}

func archiveConfigFromEnv() archiveConfig {
	return archiveConfig{
		interval:   secondsFromEnvChat("NEXRAG_ARCHIVE_INTERVAL_SEC"),
		beforeDays: intFromEnvChat("NEXRAG_ARCHIVE_BEFORE_DAYS", 90),
		keepDays:   intFromEnvChat("NEXRAG_ARCHIVE_KEEP_DAYS", 365),
		limit:      intFromEnvChat("NEXRAG_ARCHIVE_LIMIT", archiveDefaultLimit),
	}
}

func intFromEnvChat(key string, def int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

func secondsFromEnvChat(key string) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}

var archiveTickerOnce sync.Once

// startArchiveTicker 仅在 NEXRAG_ARCHIVE_INTERVAL_SEC > 0 时启动后台归档循环（Register 可能多次调用）。
func startArchiveTicker(db *gorm.DB, log *zap.Logger, onClose func(func())) {
	if db == nil {
		return
	}
	cfg := archiveConfigFromEnv()
	if cfg.interval <= 0 {
		return
	}
	if log == nil {
		log = zap.NewNop()
	}
	archiveTickerOnce.Do(func() {
		stop := make(chan struct{})
		if onClose != nil {
			onClose(func() { close(stop) })
		}
		go archiveLoop(db, log, cfg, stop)
		log.Info("ragchat: archive ticker started", zap.Duration("interval", cfg.interval))
	})
}

func archiveLoop(db *gorm.DB, log *zap.Logger, cfg archiveConfig, stop <-chan struct{}) {
	t := time.NewTicker(cfg.interval)
	defer t.Stop()
	svc := NewService(db)
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			archiveAllTenants(svc, log, cfg)
		}
	}
}

// archiveAllTenants 逐租户归档并清理过期归档（后台无租户上下文，先枚举再逐个带租户执行）。
func archiveAllTenants(svc *Service, log *zap.Logger, cfg archiveConfig) {
	ctx := context.Background()
	tids, err := archiveTenantIDs(ctx, svc.db)
	if err != nil {
		log.Warn("ragchat: archive list tenants failed", zap.Error(err))
		return
	}
	before := archiveCutoff(cfg.beforeDays, time.Now())
	purgeBefore := archiveCutoff(cfg.keepDays, time.Now())
	for _, tid := range tids {
		tctx := tenant.With(ctx, tid)
		st, err := svc.ArchiveConversations(tctx, before, cfg.limit)
		if err != nil {
			log.Warn("ragchat: archive failed", zap.String("tenant", tid.String()), zap.Error(err))
			continue
		}
		purged, _ := svc.PurgeArchive(tctx, purgeBefore)
		if st.Conversations > 0 || purged > 0 {
			log.Info("ragchat: archive done", zap.String("tenant", tid.String()),
				zap.Int("conversations", st.Conversations), zap.Int64("messages", st.Messages), zap.Int64("purged", purged))
		}
	}
}

// archiveTenantIDs 枚举有会话的租户（跨租户只读，用 tenant.Skip 绕过隔离）。
func archiveTenantIDs(ctx context.Context, db *gorm.DB) ([]idgen.ID, error) {
	var tids []int64
	if err := db.WithContext(tenant.Skip(ctx)).Model(&Conversation{}).Distinct().Pluck("tenant_id", &tids).Error; err != nil {
		return nil, err
	}
	out := make([]idgen.ID, 0, len(tids))
	for _, v := range tids {
		if v != 0 {
			out = append(out, idgen.ID(v))
		}
	}
	return out, nil
}
