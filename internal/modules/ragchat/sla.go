package ragchat

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"nextrag--git/core/tenant"
	"nextrag--git/pkg/idgen"
)

// 首响 SLA：
//   - 截止时间在工单创建时算好（渠道可取渠道 config 的 slaMinutes，站内用全局默认）；
//   - 坐席首次回复写入 first_reply_at；首次关闭写入 closed_at；
//   - 扫描把「已超时且仍无首响」的工单催一次（sla_notified_at 保证每单只催一次）。
//
// 配置（环境变量，读时取值，改了不用重启代码路径）：
//   NEXRAG_TICKET_SLA_MINUTES   全局首响分钟数，默认 60；0 = 立即超时；负数 = 不设 SLA
//   NEXRAG_TICKET_SLA_TICK_SEC  后台扫描间隔（秒），默认 300；<=0 关闭定时扫描（手动扫描仍可用）

const (
	// slaScanLimit 单次扫描最多处理多少张超时工单（防一次刷爆收件箱）。
	slaScanLimit = 200
	// slaRecipientLimit 单张工单最多通知多少人。
	slaRecipientLimit = 50
)

// slaDefaultMinutes 读全局首响 SLA 分钟数：未设默认 60，负数表示关闭 SLA。
func slaDefaultMinutes() int {
	raw := strings.TrimSpace(os.Getenv("NEXRAG_TICKET_SLA_MINUTES"))
	if raw == "" {
		return 60
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 60
	}
	return n
}

// slaDueAt 由创建时刻 + 分钟数算出首次回复截止时间；负数表示这张单不设 SLA。
func slaDueAt(created time.Time, minutes int) *time.Time {
	if minutes < 0 {
		return nil
	}
	d := created.Add(time.Duration(minutes) * time.Minute)
	return &d
}

func slaTickInterval() time.Duration {
	raw := strings.TrimSpace(os.Getenv("NEXRAG_TICKET_SLA_TICK_SEC"))
	if raw == "" {
		return 5 * time.Minute
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}

// ScanSLA 扫一遍当前租户「已过首响截止且还没有坐席回复」的工单，给负责人（没有负责人就给
// 能看工单的人）发一条站内提醒。每张单只提醒一次（sla_notified_at）；发送失败不标记，下次重试。
func (s *Service) ScanSLA(ctx context.Context) (scanned int, notified int, err error) {
	now := time.Now().UTC()
	var rows []Ticket
	if err := s.db.WithContext(ctx).
		Where("status IN ? AND first_reply_at IS NULL AND sla_due_at IS NOT NULL AND sla_due_at <= ? AND sla_notified_at IS NULL",
			[]string{TicketOpen, TicketProcessing}, now).
		Order("id ASC").Limit(slaScanLimit).Find(&rows).Error; err != nil {
		return 0, 0, err
	}
	for i := range rows {
		t := &rows[i]
		to, rerr := s.slaRecipients(ctx, t.AssigneeID)
		if rerr != nil {
			return scanned, notified, rerr
		}
		scanned++
		if len(to) == 0 || s.reminder == nil {
			continue
		}
		title := "工单超时未响应"
		content := fmt.Sprintf("工单「%s」已超过首响 SLA（应于 %s 前首次回复），当前状态：%s。",
			clipRunes(strings.TrimSpace(t.Question), 60), t.SlaDueAt.Local().Format("2006-01-02 15:04"), t.Status)
		if err := s.reminder(ctx, to, title, content, "/ragchat"); err != nil {
			continue // 发不出去就不标记，下一轮再试
		}
		if err := s.db.WithContext(ctx).Model(&Ticket{}).Where("id = ?", int64(t.ID)).Update("sla_notified_at", now).Error; err != nil {
			return scanned, notified, err
		}
		notified++
	}
	return scanned, notified, nil
}

// slaRecipients 决定一张超时工单提醒谁：有负责人就提醒负责人；没有就提醒「能看工单的人」——
// 即持有 ragchat:list 权限角色的在岗用户，外加超管兜底（超管可能没有显式角色行）。
func (s *Service) slaRecipients(ctx context.Context, assignee idgen.ID) ([]idgen.ID, error) {
	if assignee != 0 {
		return []idgen.ID{assignee}, nil
	}
	tid, ok := tenant.From(ctx)
	if !ok {
		return nil, nil
	}
	var rows []struct {
		ID int64 `gorm:"column:id"`
	}
	err := s.db.WithContext(ctx).Raw(
		"SELECT DISTINCT u.id FROM sys_user u"+
			" WHERE u.tenant_id = ? AND u.deleted_at IS NULL AND u.status = '1' AND ("+
			"   u.is_super = 1 OR EXISTS ("+
			"     SELECT 1 FROM sys_user_role ur"+
			"     JOIN sys_role_menu rm ON rm.role_id = ur.role_id"+
			"     JOIN sys_menu m ON m.id = rm.menu_id"+
			"     WHERE ur.user_id = u.id AND m.perm = 'ragchat:list'))"+
			" ORDER BY u.id ASC LIMIT ?", int64(tid), slaRecipientLimit).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]idgen.ID, 0, len(rows))
	for _, r := range rows {
		if r.ID != 0 {
			out = append(out, idgen.ID(r.ID))
		}
	}
	return out, nil
}

// scanAllTenants 是后台扫描入口：先找出「有超时待催工单」的租户，再逐个租户在带租户的 ctx 里扫，
// 避免用跳过隔离的 ctx 一次性跨租户查工单。
func (s *Service) scanAllTenants(ctx context.Context) (int, int) {
	now := time.Now().UTC()
	var tids []int64
	if err := s.db.WithContext(tenant.Skip(ctx)).Model(&Ticket{}).
		Where("status IN ? AND first_reply_at IS NULL AND sla_due_at IS NOT NULL AND sla_due_at <= ? AND sla_notified_at IS NULL",
			[]string{TicketOpen, TicketProcessing}, now).
		Distinct().Pluck("tenant_id", &tids).Error; err != nil {
		return 0, 0
	}
	scanned, notified := 0, 0
	for _, tid := range tids {
		ctx2 := tenant.With(context.Background(), idgen.ID(tid))
		sc, n, err := s.ScanSLA(ctx2)
		if err != nil {
			continue
		}
		scanned += sc
		notified += n
	}
	return scanned, notified
}

var slaTickerOnce sync.Once

func startSLATicker(db *gorm.DB, log *zap.Logger, onClose func(func())) {
	if db == nil {
		return
	}
	interval := slaTickInterval()
	if interval <= 0 {
		return
	}
	if log == nil {
		log = zap.NewNop()
	}
	slaTickerOnce.Do(func() {
		stop := make(chan struct{})
		if onClose != nil {
			onClose(func() { close(stop) })
		}
		go func() {
			t := time.NewTicker(interval)
			defer t.Stop()
			svc := NewService(db)
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					if sc, n := svc.scanAllTenants(context.Background()); n > 0 {
						log.Info("ragchat: sla scan notified", zap.Int("scanned", sc), zap.Int("notified", n))
					}
				}
			}
		}()
		log.Info("ragchat: sla ticker started", zap.Duration("interval", interval))
	})
}
