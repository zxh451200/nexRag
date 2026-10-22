package ragorch

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/core/event"
	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/pkg/idgen"
)

// 工作流触发器：定时（intervalSec 或极简 cron）、Webhook（带密钥）、框架事件三种方式自动执行工作流。
// 定时触发用数据库原子更新抢占，保证跨实例同一窗口只触发一次；事件订阅复用 core/event。

// 触发器类型。
const (
	TriggerSchedule = "schedule"
	TriggerWebhook  = "webhook"
	TriggerEvent    = "event"
)

// Trigger 对应表 biz_rag_trigger：一条工作流触发器。
type Trigger struct {
	database.TenantModel
	Name        string     "gorm:\"column:name\""
	Kind        string     "gorm:\"column:kind\""
	Cron        string     "gorm:\"column:cron\""
	IntervalSec int        "gorm:\"column:interval_sec\""
	Event       string     "gorm:\"column:event\""
	Target      idgen.ID   "gorm:\"column:target\""
	Question    string     "gorm:\"column:question\""
	Secret      string     "gorm:\"column:secret\""
	Enabled     bool       "gorm:\"column:enabled\""
	LastFiredAt *time.Time "gorm:\"column:last_fired_at\""
	NextFireAt  *time.Time "gorm:\"column:next_fire_at\""
}

// TableName 指定表名。
func (Trigger) TableName() string { return "biz_rag_trigger" }

// TriggerLog 对应表 biz_rag_trigger_log：一次触发记录。
type TriggerLog struct {
	database.TenantModel
	TriggerID idgen.ID   "gorm:\"column:trigger_id\""
	Kind      string     "gorm:\"column:kind\""
	Source    string     "gorm:\"column:source\""
	Status    string     "gorm:\"column:status\""
	Message   string     "gorm:\"column:message\""
	FiredAt   *time.Time "gorm:\"column:fired_at\""
}

// TableName 指定表名。
func (TriggerLog) TableName() string { return "biz_rag_trigger_log" }

// TriggerView 是触发器的接口表示（不回传明文密钥，只回是否已设置）。
type TriggerView struct {
	ID          idgen.ID   "json:\"id\""
	Name        string     "json:\"name\""
	Kind        string     "json:\"kind\""
	Cron        string     "json:\"cron\""
	IntervalSec int        "json:\"intervalSec\""
	Event       string     "json:\"event\""
	Target      idgen.ID   "json:\"target\""
	Question    string     "json:\"question\""
	HasSecret   bool       "json:\"hasSecret\""
	Enabled     bool       "json:\"enabled\""
	LastFiredAt *time.Time "json:\"lastFiredAt\""
	NextFireAt  *time.Time "json:\"nextFireAt\""
	CreatedAt   time.Time  "json:\"createdAt\""
	UpdatedAt   time.Time  "json:\"updatedAt\""
}

// TriggerForm 是新增 / 修改触发器的请求体。
type TriggerForm struct {
	Name        string "json:\"name\" binding:\"required,max=255\""
	Kind        string "json:\"kind\" binding:\"required,oneof=schedule webhook event\""
	Cron        string "json:\"cron\" binding:\"max=64\""
	IntervalSec int    "json:\"intervalSec\""
	Event       string "json:\"event\" binding:\"max=64\""
	Target      string "json:\"target\""
	Question    string "json:\"question\" binding:\"max=4000\""
	Secret      string "json:\"secret\" binding:\"max=128\""
	Enabled     *bool  "json:\"enabled\""
}

// TriggerFireForm 是手动触发 / Webhook 入参。
type TriggerFireForm struct {
	Question string "json:\"question\" binding:\"max=4000\""
}

// TriggerLogView 是触发记录的接口表示。
type TriggerLogView struct {
	ID        idgen.ID   "json:\"id\""
	TriggerID idgen.ID   "json:\"triggerId\""
	Kind      string     "json:\"kind\""
	Source    string     "json:\"source\""
	Status    string     "json:\"status\""
	Message   string     "json:\"message\""
	FiredAt   *time.Time "json:\"firedAt\""
	CreatedAt time.Time  "json:\"createdAt\""
}

// TriggerQuery 是触发器列表查询条件。
type TriggerQuery struct {
	Keyword  string
	Kind     string
	Page     int
	PageSize int
}

// ---- 视图转换 / CRUD ----

func toTriggerView(m *Trigger) TriggerView {
	return TriggerView{
		ID: m.ID, Name: m.Name, Kind: m.Kind, Cron: m.Cron, IntervalSec: m.IntervalSec,
		Event: m.Event, Target: m.Target, Question: m.Question, HasSecret: m.Secret != "",
		Enabled: m.Enabled, LastFiredAt: m.LastFiredAt, NextFireAt: m.NextFireAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func toTriggerLogView(m *TriggerLog) TriggerLogView {
	return TriggerLogView{
		ID: m.ID, TriggerID: m.TriggerID, Kind: m.Kind, Source: m.Source,
		Status: m.Status, Message: m.Message, FiredAt: m.FiredAt, CreatedAt: m.CreatedAt,
	}
}

func (s *Service) getTrigger(ctx context.Context, id idgen.ID) (*Trigger, error) {
	var m Trigger
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// ListTriggers 分页列出触发器，新的在前。
func (s *Service) ListTriggers(ctx context.Context, q TriggerQuery) ([]TriggerView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Trigger{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("name LIKE ?", likeArg(kw))
	}
	if k := strings.TrimSpace(q.Kind); k != "" {
		base = base.Where("kind = ?", k)
	}
	base = base.Session(&gorm.Session{})
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Trigger
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]TriggerView, len(rows))
	for i := range rows {
		out[i] = toTriggerView(&rows[i])
	}
	return out, total, nil
}

func (f TriggerForm) apply(m *Trigger) error {
	m.Name = strings.TrimSpace(f.Name)
	m.Kind = strings.TrimSpace(f.Kind)
	m.Cron = strings.TrimSpace(f.Cron)
	m.IntervalSec = f.IntervalSec
	m.Event = strings.TrimSpace(f.Event)
	m.Question = f.Question
	if raw := strings.TrimSpace(f.Target); raw != "" {
		id, err := idgen.Parse(raw)
		if err != nil || id == 0 {
			return badReq("invalid target")
		}
		m.Target = id
	}
	if v := strings.TrimSpace(f.Secret); v != "" {
		m.Secret = v
	}
	if f.Enabled != nil {
		m.Enabled = *f.Enabled
	}
	return nil
}

func validateTrigger(m *Trigger) error {
	if m.Target == 0 {
		return badReq("target workflow is required")
	}
	switch m.Kind {
	case TriggerSchedule:
		if m.IntervalSec <= 0 && strings.TrimSpace(m.Cron) == "" {
			return badReq("schedule trigger needs intervalSec or cron")
		}
		if c := strings.TrimSpace(m.Cron); c != "" && !cronValid(c) {
			return badReq("invalid cron expression: " + c)
		}
	case TriggerWebhook:
		// 密钥在创建时自动生成，无需额外校验。
	case TriggerEvent:
		if strings.TrimSpace(m.Event) == "" {
			return badReq("event trigger needs event")
		}
		if !event.Known(m.Event) {
			return badReq("unknown event: " + m.Event)
		}
	default:
		return badReq("unknown trigger kind: " + m.Kind)
	}
	return nil
}

// SaveTrigger 新增（id=0）或修改触发器。
func (s *Service) SaveTrigger(ctx context.Context, id idgen.ID, f TriggerForm) (*TriggerView, error) {
	var m Trigger
	if id != 0 {
		cur, err := s.getTrigger(ctx, id)
		if err != nil {
			return nil, err
		}
		m = *cur
	}
	if err := f.apply(&m); err != nil {
		return nil, err
	}
	if err := validateTrigger(&m); err != nil {
		return nil, err
	}
	if m.Kind == TriggerWebhook && strings.TrimSpace(m.Secret) == "" {
		m.Secret = newTriggerSecret()
	}
	if m.Kind == TriggerSchedule {
		m.NextFireAt = nil
		if c := strings.TrimSpace(m.Cron); c != "" {
			if n, ok := cronNext(time.Now(), c); ok {
				m.NextFireAt = &n
			}
		}
	}
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := toTriggerView(&m)
	return &v, nil
}

// DeleteTrigger 删除触发器及其触发记录。
func (s *Service) DeleteTrigger(ctx context.Context, id idgen.ID) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("trigger_id = ?", int64(id)).Delete(&TriggerLog{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", int64(id)).Delete(&Trigger{}).Error
	})
}

// ListTriggerLogs 列出某触发器的触发记录，新的在前。
func (s *Service) ListTriggerLogs(ctx context.Context, triggerID idgen.ID, page, size int) ([]TriggerLogView, int64, error) {
	base := s.db.WithContext(ctx).Model(&TriggerLog{}).Where("trigger_id = ?", int64(triggerID))
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []TriggerLog
	if err := base.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]TriggerLogView, len(rows))
	for i := range rows {
		out[i] = toTriggerLogView(&rows[i])
	}
	return out, total, nil
}

// ---- 触发执行 ----

// FireTrigger 手动触发一次工作流。
func (s *Service) FireTrigger(ctx context.Context, id idgen.ID, override string) (*TriggerLogView, error) {
	t, err := s.getTrigger(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.fire(ctx, t, "manual", override)
}

// TriggerHook 处理外部 Webhook 触发：校验密钥后以该触发器所属租户执行一次工作流。
func (s *Service) TriggerHook(ctx context.Context, id idgen.ID, secret, override string) (*TriggerLogView, error) {
	var t Trigger
	err := s.db.WithContext(tenant.Skip(ctx)).First(&t, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	if t.Kind != TriggerWebhook {
		return nil, badReq("trigger is not a webhook")
	}
	if !t.Enabled {
		return nil, badReq("trigger is disabled")
	}
	if !secretEqual(t.Secret, secret) {
		return nil, response.Unauthorized("error.unauthorized")
	}
	return s.fire(ctx, &t, "webhook", override)
}

// fire 执行一次触发：跑目标工作流、写触发记录、刷新 last_fired_at。
func (s *Service) fire(ctx context.Context, t *Trigger, source, override string) (*TriggerLogView, error) {
	tctx := tenant.With(ctx, t.TenantID)
	now := time.Now()
	status, msg := RunStatusSuccess, ""
	if ans, err := s.RunOnce(tctx, t.Target, triggerRunQuestion(t, override)); err != nil {
		status, msg = RunStatusFailed, clip(err.Error(), 1000)
	} else if ans != nil {
		msg = clip(ans.Answer, 1000)
	}
	lg := TriggerLog{TriggerID: t.ID, Kind: t.Kind, Source: source, Status: status, Message: msg, FiredAt: &now}
	if err := s.db.WithContext(tctx).Create(&lg).Error; err != nil {
		return nil, err
	}
	_ = s.db.WithContext(tctx).Model(&Trigger{}).Where("id = ?", int64(t.ID)).Update("last_fired_at", now).Error
	v := toTriggerLogView(&lg)
	return &v, nil
}

// ---- 纯逻辑（便于单测）----

// secretEqual 常数时间比较密钥；任一侧为空视为不匹配。
func secretEqual(want, got string) bool {
	want, got = strings.TrimSpace(want), strings.TrimSpace(got)
	if want == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// scheduleDue 判断距上次触发是否已过一个周期。
func scheduleDue(last *time.Time, interval time.Duration, now time.Time) bool {
	if interval <= 0 {
		return false
	}
	if last == nil {
		return true
	}
	return now.Sub(*last) >= interval
}

// triggerRunQuestion 计算本次执行的问题：override 优先，其次触发器配置，最后用名称兜底。
func triggerRunQuestion(t *Trigger, override string) string {
	if q := strings.TrimSpace(override); q != "" {
		return q
	}
	if q := strings.TrimSpace(t.Question); q != "" {
		return q
	}
	return t.Name
}

// triggerCronInterval 支持极简 cron：仅 "*/N * * * *"（每 N 分钟）；其余返回 0（不支持，交由 intervalSec）。
func triggerCronInterval(cron string) time.Duration {
	f := strings.Fields(strings.TrimSpace(cron))
	if len(f) != 5 || !strings.HasPrefix(f[0], "*/") {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimLeft(f[0], "*/"))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * time.Minute
}

func newTriggerSecret() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// ---- 引擎：事件订阅 + 定时轮询 ----

type triggerEngine struct {
	db  *gorm.DB
	log *zap.Logger
	svc *Service
}

var (
	triggerSubscribeOnce sync.Once
	triggerTickerOnce    sync.Once
)

// startTriggerEngine 启动触发器引擎：事件订阅（常开）+ 定时轮询（NEXRAG_TRIGGER_INTERVAL_SEC > 0 时）。
func startTriggerEngine(db *gorm.DB, log *zap.Logger, onClose func(func())) {
	if db == nil {
		return
	}
	if log == nil {
		log = zap.NewNop()
	}
	e := &triggerEngine{db: db, log: log, svc: NewService(db)}
	triggerSubscribeOnce.Do(func() {
		event.Subscribe(event.SubscriberFunc(e.onEvent))
		log.Info("ragorch: trigger event subscriber registered")
	})
	interval := secondsFromEnvOrch("NEXRAG_TRIGGER_INTERVAL_SEC")
	if interval <= 0 {
		return
	}
	triggerTickerOnce.Do(func() {
		stop := make(chan struct{})
		if onClose != nil {
			onClose(func() { close(stop) })
		}
		go e.scheduleLoop(interval, stop)
		log.Info("ragorch: trigger schedule ticker started", zap.Duration("interval", interval))
	})
}

// onEvent 处理框架事件：触发该租户下匹配此事件名的启用触发器。
func (e *triggerEngine) onEvent(ev event.Event) {
	if ev.TenantID == 0 {
		return
	}
	ctx := tenant.With(context.Background(), ev.TenantID)
	var list []Trigger
	if err := e.db.WithContext(ctx).Where("kind = ? AND enabled = ? AND event = ?", TriggerEvent, true, ev.Name).Find(&list).Error; err != nil {
		e.log.Warn("ragorch: trigger event lookup failed", zap.String("event", ev.Name), zap.Error(err))
		return
	}
	for i := range list {
		if _, err := e.svc.fire(ctx, &list[i], "event", ""); err != nil {
			e.log.Warn("ragorch: trigger event fire failed", zap.String("event", ev.Name), zap.Error(err))
		}
	}
}

func (e *triggerEngine) scheduleLoop(interval time.Duration, stop <-chan struct{}) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			e.tick()
		}
	}
}

// tick 扫描到期定时触发器：用数据库原子更新抢占，保证跨实例同一窗口只触发一次。
func (e *triggerEngine) tick() {
	ctx := context.Background()
	skip := tenant.Skip(ctx)
	var list []Trigger
	if err := e.db.WithContext(skip).Where("kind = ? AND enabled = ?", TriggerSchedule, true).Find(&list).Error; err != nil {
		e.log.Warn("ragorch: trigger schedule scan failed", zap.Error(err))
		return
	}
	now := time.Now()
	for i := range list {
		t := &list[i]
		interval := time.Duration(t.IntervalSec) * time.Second
		if interval <= 0 {
			interval = triggerCronInterval(t.Cron)
		}
		if interval <= 0 {
			e.tickCron(ctx, skip, t, now)
			continue
		}
		if !scheduleDue(t.LastFiredAt, interval, now) {
			continue
		}
		res := e.db.WithContext(skip).Model(&Trigger{}).
			Where("id = ? AND enabled = ?", int64(t.ID), true).
			Where("last_fired_at IS NULL OR last_fired_at < ?", now.Add(-interval)).
			Update("last_fired_at", now)
		if res.Error != nil || res.RowsAffected == 0 {
			continue
		}
		if _, err := e.svc.fire(ctx, t, "schedule", ""); err != nil {
			e.log.Warn("ragorch: trigger schedule fire failed", zap.String("trigger", t.ID.String()), zap.Error(err))
		}
	}
}

// tickCron 处理「通用 cron 表达式」的定时触发器：以 next_fire_at 为绝对到点，数据库原子更新抢占（跨实例一次）。
func (e *triggerEngine) tickCron(ctx context.Context, skip context.Context, t *Trigger, now time.Time) {
	if t.NextFireAt != nil && t.NextFireAt.After(now) {
		return
	}
	nf, ok := cronNext(now, t.Cron)
	if !ok {
		return
	}
	res := e.db.WithContext(skip).Model(&Trigger{}).
		Where("id = ? AND enabled = ?", int64(t.ID), true).
		Where("next_fire_at IS NULL OR next_fire_at <= ?", now).
		Updates(map[string]any{"last_fired_at": now, "next_fire_at": nf})
	if res.Error != nil || res.RowsAffected == 0 {
		return
	}
	if _, err := e.svc.fire(ctx, t, "schedule", ""); err != nil {
		e.log.Warn("ragorch: trigger schedule cron fire failed", zap.String("trigger", t.ID.String()), zap.Error(err))
	}
}

func secondsFromEnvOrch(key string) time.Duration {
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
