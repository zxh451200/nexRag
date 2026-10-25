package ragops

// 摄取自愈 / 失败重试：扫描失败或卡住的文档做一次「刷新 / 续跑」，扫描到期未同步的数据源重跑一次，
// 连续失败达上限的落一条告警事件。整轮用 raglock 做跨实例幂等，可选由定时器驱动。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"nextrag--git/core"
	"nextrag--git/core/cache"
	"nextrag--git/core/tenant"
	"nextrag--git/internal/modules/ragdoc"
	"nextrag--git/internal/ragengine"
	"nextrag--git/internal/raglock"
	"nextrag--git/pkg/idgen"
)

// 自愈参数（常量，不改表、不加迁移）。
const (
	selfHealLockKey     = "ragops:selfheal" // 跨实例互斥 key
	selfHealLockTTL     = 5 * time.Minute   // 单轮最长持有时间
	selfHealMaxAttempts = 3                 // 单文档最大重试次数（连续失败上限）
	selfHealBackoffBase = 30 * time.Second  // 退避基数
	selfHealMaxBackoff  = 30 * time.Minute  // 退避上限
	selfHealStuckTTL    = 15 * time.Minute  // running 超过该时长未更新视为「卡住」
	selfHealAttemptTTL  = 24 * time.Hour    // 重试计数在缓存中的存活时间
	selfHealAlertTTL    = 6 * time.Hour     // 同一文档的告警去重窗口
	selfHealScanLimit   = 200               // 单轮最多处理的文档数
	selfHealAlertLevel  = "error"           // 自愈告警级别

	// selfHealDefaultSyncInterval 是数据源「距上次同步超过该间隔就再同步」的默认间隔。
	// 说明：biz_rag_sync_source 新增 interval_sec 列后可每源配置；仍保留此默认值供回退。
	selfHealDefaultSyncInterval = 24 * time.Hour

	// syncSourceStatusRunning 与 ragdoc 内部 sync 状态取值一致（小写 "running"）。
	syncSourceStatusRunning = "running"
)

// DefaultSyncInterval 暴露默认同步间隔，供其他模块读取。
func DefaultSyncInterval() time.Duration { return selfHealDefaultSyncInterval }

// 重试决策原因。
const (
	retryReasonFailed    = "failed"          // 失败文档，可重试
	retryReasonStuck     = "stuck"           // 卡住文档，可重试
	retryReasonExhausted = "retry_exhausted" // 连续失败达上限
	retryReasonNotRetry  = "not_retryable"   // 状态不可重试
)

// SelfHealResult 是一次自愈的统计结果。拿不到跨实例锁时 Skipped=true，其余字段为零。
type SelfHealResult struct {
	Skipped        bool `json:"skipped"`
	ScannedDocs    int  `json:"scannedDocs"`
	RetriedDocs    int  `json:"retriedDocs"`
	RetrySucceeded int  `json:"retrySucceeded"`
	RetryFailed    int  `json:"retryFailed"`
	SyncTriggered  int  `json:"syncTriggered"`
	AlertsRaised   int  `json:"alertsRaised"`
}

// ---- 纯函数（可单测，不依赖 DB / 外部模型）----

// retryDecision 判定处于 status、已重试 attempts 次的文档是否应重试，并给出原因。
// attempts < 0 视为 0；maxAttempts <= 0 取默认上限。只有 failed / running / pending 允许重试。
func retryDecision(status string, attempts int, maxAttempts int) (bool, string) {
	if maxAttempts <= 0 {
		maxAttempts = selfHealMaxAttempts
	}
	if attempts < 0 {
		attempts = 0
	}
	switch status {
	case ragengine.StatusFailed:
		if attempts >= maxAttempts {
			return false, retryReasonExhausted
		}
		return true, retryReasonFailed
	case ragengine.StatusRunning:
		if attempts >= maxAttempts {
			return false, retryReasonExhausted
		}
		return true, retryReasonStuck
	case ragengine.StatusPending:
		if attempts >= maxAttempts {
			return false, retryReasonExhausted
		}
		return true, retryReasonStuck
	default:
		return false, retryReasonNotRetry
	}
}

// backoff 计算第 attempt 次重试前的等待时长：base * 2^attempt，封顶 selfHealMaxBackoff。
// attempt <= 0 返回 base；base <= 0 取 selfHealBackoffBase。循环累乘以避免移位溢出。
func backoff(attempt int, base time.Duration) time.Duration {
	if base <= 0 {
		base = selfHealBackoffBase
	}
	if attempt <= 0 {
		return base
	}
	d := base
	for i := 0; i < attempt; i++ {
		if d >= selfHealMaxBackoff {
			return selfHealMaxBackoff
		}
		d *= 2
	}
	if d <= 0 || d > selfHealMaxBackoff {
		return selfHealMaxBackoff
	}
	return d
}

// isStuck 报告一个 running 文档是否「卡住」：updatedAt 距今超过 ttl。
// 时间戳为零值（信息缺失）时不判为卡住；ttl <= 0 取默认 selfHealStuckTTL。
func isStuck(updatedAt time.Time, now time.Time, ttl time.Duration) bool {
	if ttl <= 0 {
		ttl = selfHealStuckTTL
	}
	if updatedAt.IsZero() {
		return false
	}
	return now.Sub(updatedAt) > ttl
}

// syncDue 报告数据源是否到期该同步：从未同步或距上次同步 >= interval。interval <= 0 取默认值。
func syncDue(last *time.Time, now time.Time, interval time.Duration) bool {
	if interval <= 0 {
		interval = selfHealDefaultSyncInterval
	}
	if last == nil || last.IsZero() {
		return true
	}
	return now.Sub(*last) >= interval
}

// ---- 自愈主流程 ----

// SelfHeal 执行一轮摄取自愈。整轮用 raglock 包住，拿不到锁返回 {Skipped:true}。
// 全程在 ctx 携带的租户内运作；后台定时触发时由 selfHealAllTenants 按租户逐个调用。
func (s *Service) SelfHeal(ctx context.Context) (*SelfHealResult, error) {
	release, ok, err := raglock.Acquire(ctx, s.cache, selfHealLockKey, selfHealLockTTL)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &SelfHealResult{Skipped: true}, nil
	}
	defer release()

	now := time.Now()
	res := &SelfHealResult{}
	s.healDocuments(ctx, now, res)
	s.healSyncSources(ctx, now, res)
	return res, nil
}

// healDocuments 扫描失败 / 卡住的文档，按 retryDecision 决定是否重试；单个失败不影响其它。
func (s *Service) healDocuments(ctx context.Context, now time.Time, res *SelfHealResult) {
	var docs []ragdoc.Document
	err := s.db.WithContext(ctx).Model(&ragdoc.Document{}).
		Where("status IN ?", []string{ragengine.StatusFailed, ragengine.StatusRunning}).
		Order("updated_at ASC").Limit(selfHealScanLimit).Find(&docs).Error
	if err != nil {
		s.logger().Warn("ragops: self-heal scan documents failed", zap.Error(err))
		return
	}
	docsSvc := ragdoc.NewService(s.db)
	for i := range docs {
		d := &docs[i]
		if d.Status == ragengine.StatusRunning && !isStuck(d.UpdatedAt, now, selfHealStuckTTL) {
			continue // running 未超时：可能仍在正常解析，不打扰
		}
		res.ScannedDocs++
		attempts := s.readAttempts(ctx, d.ID)
		retry, reason := retryDecision(d.Status, attempts, selfHealMaxAttempts)
		if !retry {
			if reason == retryReasonExhausted {
				raised, aerr := s.raiseRetryAlert(ctx, d, attempts)
				if aerr != nil {
					s.logger().Warn("ragops: self-heal raise alert failed", zap.String("doc", d.ID.String()), zap.Error(aerr))
				} else if raised {
					res.AlertsRaised++
				}
			}
			continue
		}
		// 退避窗口内不重试：距上次状态变更不足 backoff(attempts)，留到下一轮。
		if !d.UpdatedAt.IsZero() && now.Sub(d.UpdatedAt) < backoff(attempts, selfHealBackoffBase) {
			continue
		}
		res.RetriedDocs++
		s.bumpAttempts(ctx, d.ID)
		if rerr := s.retryDocument(ctx, docsSvc, d); rerr != nil {
			res.RetryFailed++
			s.logger().Warn("ragops: self-heal retry document failed", zap.String("doc", d.ID.String()), zap.Error(rerr))
			continue
		}
		res.RetrySucceeded++
		s.clearAttempts(ctx, d.ID)
	}
}

// retryDocument 通过 ragdoc 的刷新路径重试一个文档：重新向引擎拉取解析状态。
// 文档没有 EngineDocID（未进引擎）时无法重试；内容字节未持久化，故不能从库内再摄入（见缺口说明）。
func (s *Service) retryDocument(ctx context.Context, docsSvc *ragdoc.Service, d *ragdoc.Document) error {
	if strings.TrimSpace(d.EngineDocID) == "" {
		return errors.New("document has no engine id; cannot re-ingest (content not stored)")
	}
	v, err := docsSvc.Refresh(ctx, d.ID)
	if err != nil {
		return err
	}
	if v != nil && v.Status == ragengine.StatusFailed {
		return errors.New("document still failed after refresh")
	}
	return nil
}

// healSyncSources 扫描启用的数据源，到期未同步的重跑一次 RunSyncSource；单个失败不影响其它。
func (s *Service) healSyncSources(ctx context.Context, now time.Time, res *SelfHealResult) {
	var srcs []ragdoc.SyncSource
	if err := s.db.WithContext(ctx).Where("enabled = ?", true).Order("id ASC").Find(&srcs).Error; err != nil {
		s.logger().Warn("ragops: self-heal list sync sources failed", zap.Error(err))
		return
	}
	if len(srcs) == 0 {
		return
	}
	interval := selfHealSyncInterval()
	docsSvc := ragdoc.NewService(s.db)
	for i := range srcs {
		src := &srcs[i]
		if src.Status == syncSourceStatusRunning {
			continue // 正在同步，跳过
		}
		// 优先用每源的 intervalSec（秒），缺省走环境变量默认值
		syncInterval := time.Duration(src.IntervalSec) * time.Second
		if syncInterval <= 0 {
			syncInterval = interval
		}
		if !syncDue(src.LastSyncAt, now, syncInterval) {
			continue
		}
		if _, err := docsSvc.RunSyncSource(ctx, src.ID); err != nil {
			s.logger().Warn("ragops: self-heal sync source failed", zap.String("source", src.ID.String()), zap.Error(err))
			continue
		}
		res.SyncTriggered++
	}
}

// raiseRetryAlert 为连续失败达上限的文档写一条告警事件（复用现有 biz_rag_alert_event 表）。
// 同一文档在 selfHealAlertTTL 窗口内只告警一次，避免每轮重复刷屏。返回是否真的新写了一条。
func (s *Service) raiseRetryAlert(ctx context.Context, d *ragdoc.Document, attempts int) (bool, error) {
	if s.cache != nil {
		if seen, _ := s.cache.Exists(ctx, s.alertKey(ctx, d.ID)); seen {
			return false, nil
		}
	}
	name := strings.TrimSpace(d.Title)
	if name == "" {
		name = d.ID.String()
	}
	now := time.Now()
	ev := AlertEvent{
		Level:       selfHealAlertLevel,
		Message:     truncateStr(fmt.Sprintf("文档「%s」连续 %d 次自动重试仍未恢复（状态 %s），请人工介入", name, attempts, d.Status), 300),
		Value:       float64(attempts),
		Status:      EventOpen,
		TriggeredAt: &now,
	}
	if err := s.db.WithContext(ctx).Create(&ev).Error; err != nil {
		return false, err
	}
	if s.cache != nil {
		_ = s.cache.Set(ctx, s.alertKey(ctx, d.ID), "1", selfHealAlertTTL)
	}
	return true, nil
}

// ---- 重试计数（放缓存，避免新增表 / 列）----

func (s *Service) attemptKey(ctx context.Context, id idgen.ID) string {
	return cache.Key(ctx, "ragops", "selfheal", "attempt", id.String())
}

func (s *Service) alertKey(ctx context.Context, id idgen.ID) string {
	return cache.Key(ctx, "ragops", "selfheal", "alerted", id.String())
}

func (s *Service) readAttempts(ctx context.Context, id idgen.ID) int {
	if s.cache == nil {
		return 0
	}
	raw, err := s.cache.Get(ctx, s.attemptKey(ctx, id))
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (s *Service) bumpAttempts(ctx context.Context, id idgen.ID) {
	if s.cache == nil {
		return
	}
	if c, ok := s.cache.(cache.Counter); ok {
		_, _, _ = c.Incr(ctx, s.attemptKey(ctx, id), selfHealAttemptTTL)
	}
}

func (s *Service) clearAttempts(ctx context.Context, id idgen.ID) {
	if s.cache == nil {
		return
	}
	_ = s.cache.Del(ctx, s.attemptKey(ctx, id))
}

func (s *Service) logger() *zap.Logger {
	if s.log != nil {
		return s.log
	}
	return zap.NewNop()
}

// ---- 定时触发（可选，默认关）----

// selfHealTickerOnce 保证同一进程只启动一个自愈循环（Register 可能被多次调用）。
var selfHealTickerOnce sync.Once

// startSelfHealTicker 仅在环境变量 NEXRAG_SELFHEAL_INTERVAL_SEC > 0 时启动后台自愈循环，否则不启动。
// 停止通过 d.OnClose 登记，随进程优雅退出。
func (s *Service) startSelfHealTicker(d *core.Deps) {
	interval := selfHealTickerInterval()
	if interval <= 0 {
		return
	}
	selfHealTickerOnce.Do(func() {
		stop := make(chan struct{})
		if d.OnClose != nil {
			d.OnClose(func() { close(stop) })
		}
		go s.selfHealLoop(stop, interval)
		s.logger().Info("ragops: self-heal ticker started", zap.Duration("interval", interval))
	})
}

func (s *Service) selfHealLoop(stop <-chan struct{}, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.selfHealAllTenants()
		}
	}
}

// selfHealAllTenants 逐租户跑一轮自愈（后台触发无租户上下文，故先枚举再逐个带租户执行）。
func (s *Service) selfHealAllTenants() {
	ctx := context.Background()
	tids, err := s.selfHealTenantIDs(ctx)
	if err != nil {
		s.logger().Warn("ragops: self-heal list tenants failed", zap.Error(err))
		return
	}
	for _, tid := range tids {
		res, err := s.SelfHeal(tenant.With(ctx, tid))
		if err != nil {
			s.logger().Warn("ragops: self-heal failed", zap.String("tenant", tid.String()), zap.Error(err))
			continue
		}
		if res == nil || res.Skipped {
			continue
		}
		s.logger().Info("ragops: self-heal done", zap.String("tenant", tid.String()),
			zap.Int("retried", res.RetriedDocs), zap.Int("succeeded", res.RetrySucceeded),
			zap.Int("failed", res.RetryFailed), zap.Int("synced", res.SyncTriggered), zap.Int("alerts", res.AlertsRaised))
	}
}

// selfHealTenantIDs 枚举有文档或数据源的租户（跨租户只读，用 tenant.Skip）。
func (s *Service) selfHealTenantIDs(ctx context.Context) ([]idgen.ID, error) {
	skip := tenant.Skip(ctx)
	var docTids, srcTids []int64
	if err := s.db.WithContext(skip).Model(&ragdoc.Document{}).Distinct().Pluck("tenant_id", &docTids).Error; err != nil {
		return nil, err
	}
	if err := s.db.WithContext(skip).Model(&ragdoc.SyncSource{}).Distinct().Pluck("tenant_id", &srcTids).Error; err != nil {
		return nil, err
	}
	seen := map[int64]struct{}{}
	out := make([]idgen.ID, 0, len(docTids)+len(srcTids))
	for _, list := range [][]int64{docTids, srcTids} {
		for _, v := range list {
			if v == 0 {
				continue
			}
			if _, ok := seen[v]; ok {
				continue
			}
			seen[v] = struct{}{}
			out = append(out, idgen.ID(v))
		}
	}
	return out, nil
}

// selfHealTickerInterval 读 NEXRAG_SELFHEAL_INTERVAL_SEC（秒）。未设置 / 非法 / <=0 返回 0（不启动）。
func selfHealTickerInterval() time.Duration { return secondsFromEnv("NEXRAG_SELFHEAL_INTERVAL_SEC") }

// selfHealSyncInterval 读 NEXRAG_SELFHEAL_SYNC_INTERVAL_SEC（秒），缺省用 selfHealDefaultSyncInterval。
func selfHealSyncInterval() time.Duration {
	if d := secondsFromEnv("NEXRAG_SELFHEAL_SYNC_INTERVAL_SEC"); d > 0 {
		return d
	}
	return selfHealDefaultSyncInterval
}

func secondsFromEnv(key string) time.Duration {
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
