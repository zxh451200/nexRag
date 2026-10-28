package ragops

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// 推送渠道。
const (
	PushChannelWebhook = "webhook"
	PushChannelIM      = "im"
	PushChannelEmail   = "email"
	PushChannelSMS     = "sms"
)

// 推送事件。
const (
	PushEventAnswer  = "answer"  // 有新回答
	PushEventHandoff = "handoff" // 转人工
	PushEventDigest  = "digest"  // 运营日报
)

var pushChannels = map[string]bool{
	PushChannelWebhook: true, PushChannelIM: true, PushChannelEmail: true, PushChannelSMS: true,
}

var pushEvents = map[string]bool{
	PushEventAnswer: true, PushEventHandoff: true, PushEventDigest: true,
}

// PushSubscription 对应表 biz_rag_push_subscription：主动推送订阅（按应用 + 渠道 + 事件）。
type PushSubscription struct {
	database.TenantModel
	AppID   idgen.ID `gorm:"column:app_id"`
	Channel string   `gorm:"column:channel"`
	Name    string   `gorm:"column:name"`
	Target  string   `gorm:"column:target"`
	Event   string   `gorm:"column:event"`
	Secret  string   `gorm:"column:secret"`
	Enabled bool     `gorm:"column:enabled"`
}

// TableName 指定表名。
func (PushSubscription) TableName() string { return "biz_rag_push_subscription" }

// PushSubscriptionView 是推送订阅的接口表示。
type PushSubscriptionView struct {
	ID         idgen.ID  `json:"id"`
	AppID      idgen.ID  `json:"appId"`
	Channel    string    `json:"channel"`
	Name       string    `json:"name"`
	Target     string    `json:"target"`
	Event      string    `json:"event"`
	HasSecret  bool      `json:"hasSecret"`
	SecretMask string    `json:"secretMask"`
	Enabled    bool      `json:"enabled"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// PushSubscriptionForm 是推送订阅的新增 / 修改请求体。
type PushSubscriptionForm struct {
	AppID   string `json:"appId"`
	Channel string `json:"channel" binding:"required,max=32"`
	Name    string `json:"name" binding:"required,max=128"`
	Target  string `json:"target" binding:"required,max=512"`
	Event   string `json:"event" binding:"max=32"`
	Secret  string `json:"secret" binding:"max=128"`
	Enabled bool   `json:"enabled"`
}

// PushDispatchForm 是主动推送事件的请求体（手动触发某应用下订阅的投递）。
type PushDispatchForm struct {
	AppID string `json:"appId"`
	Event string `json:"event" binding:"required,max=32"`
	Text  string `json:"text" binding:"required,max=2000"`
}

// PushTestResult 是一次通道投递的结果。
type PushTestResult struct {
	Channel   string `json:"channel"`
	Delivered bool   `json:"delivered"`
	Status    int    `json:"status,omitempty"`
	Note      string `json:"note"`
}

func toPushView(m *PushSubscription) PushSubscriptionView {
	mask := ""
	if strings.TrimSpace(m.Secret) != "" {
		mask = "********"
	}
	return PushSubscriptionView{
		ID: m.ID, AppID: m.AppID, Channel: m.Channel, Name: m.Name,
		Target: m.Target, Event: m.Event, HasSecret: mask != "", SecretMask: mask, Enabled: m.Enabled,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (f PushSubscriptionForm) apply(m *PushSubscription) error {
	ch := strings.ToLower(strings.TrimSpace(f.Channel))
	if !pushChannels[ch] {
		return badReq("不支持的推送渠道")
	}
	ev := strings.ToLower(strings.TrimSpace(f.Event))
	if ev == "" {
		ev = PushEventAnswer
	}
	if !pushEvents[ev] {
		return badReq("不支持的推送事件")
	}
	appID := idgen.ID(0)
	if s := strings.TrimSpace(f.AppID); s != "" {
		id, err := idgen.Parse(s)
		if err != nil {
			return badReq("appId 非法")
		}
		appID = id
	}
	if strings.TrimSpace(f.Target) == "" {
		return badReq("推送目标不能为空")
	}
	m.AppID = appID
	m.Channel = ch
	m.Name = strings.TrimSpace(f.Name)
	m.Target = strings.TrimSpace(f.Target)
	m.Event = ev
	// 空或掩码值表示不改动既有密钥（编辑时不回显明文）。
	if s := strings.TrimSpace(f.Secret); s != "" && s != "********" {
		m.Secret = s
	}
	m.Enabled = f.Enabled
	return nil
}

func (s *Service) getPushSubscription(ctx context.Context, id idgen.ID) (*PushSubscription, error) {
	var m PushSubscription
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// ListPushSubscriptions 分页列表。
func (s *Service) ListPushSubscriptions(ctx context.Context, q ListQuery) ([]PushSubscriptionView, int64, error) {
	base := s.db.WithContext(ctx).Model(&PushSubscription{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("(name LIKE ? OR target LIKE ?)", likeArg(kw), likeArg(kw))
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []PushSubscription
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]PushSubscriptionView, len(rows))
	for i := range rows {
		out[i] = toPushView(&rows[i])
	}
	return out, total, nil
}

// SavePushSubscription 新增（id=0）或修改。
func (s *Service) SavePushSubscription(ctx context.Context, id idgen.ID, f PushSubscriptionForm) (*PushSubscriptionView, error) {
	var m PushSubscription
	if id != 0 {
		cur, err := s.getPushSubscription(ctx, id)
		if err != nil {
			return nil, err
		}
		m = *cur
	}
	if err := f.apply(&m); err != nil {
		return nil, err
	}
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := toPushView(&m)
	return &v, nil
}

// DeletePushSubscriptions 删除。
func (s *Service) DeletePushSubscriptions(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&PushSubscription{}).Error
}

// TestPushSubscription 测试通道投递：四种渠道都由 deliverPush 真实投递；凭据缺失时优雅降级为「未配置」提示。
func (s *Service) TestPushSubscription(ctx context.Context, id idgen.ID) (*PushTestResult, error) {
	m, err := s.getPushSubscription(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.deliverPush(ctx, m, "nexRag 推送通道测试："+m.Name), nil
}
