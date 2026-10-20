package ragchannel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"nextrag--git/core/cache"
	"nextrag--git/core/database"
	"nextrag--git/core/response"
	"nextrag--git/core/secret"
	"nextrag--git/internal/raglock"
	"nextrag--git/internal/ragpipeline"
	"nextrag--git/pkg/idgen"
)

// appRef 是 biz_rag_app 的只读投影：把渠道绑定解析到问答应用的知识库与提示词。
// 直接用本地结构读取（只读、带 tenant 隔离）是为了不与并行开发中的 ragapp 模块产生编译耦合。
type appRef struct {
	database.TenantModel
	Name         string `gorm:"column:name"`
	KBIDs        string `gorm:"column:kb_ids"` // JSON 数组文本（字符串 ID）
	SystemPrompt string `gorm:"column:system_prompt"`
	Enabled      bool   `gorm:"column:enabled"`
}

// TableName 指定表名。
func (appRef) TableName() string { return "biz_rag_app" }

// Service 是 ragchannel 的业务层：渠道 / 绑定 / 消息流水，以及回调问答编排。
type Service struct {
	db    *gorm.DB
	cache cache.Cache
}

// NewService 创建服务。
func NewService(db *gorm.DB, c cache.Cache) *Service { return &Service{db: db, cache: c} }

func ids64(ids []idgen.ID) []int64 {
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return out
}

// callbackURL 是回调相对路径；前端用 window.location.origin 拼绝对地址。
func callbackURL(id idgen.ID, provider string) string {
	return "/api/v1/ragchannels/" + id.String() + "/callback/" + provider
}

func toView(m *Channel) View {
	return View{
		ID:             m.ID,
		Name:           m.Name,
		Provider:       m.Provider,
		AppID:          m.AppID,
		AgentID:        m.AgentID,
		Secret:         maskSecret(m.Secret),
		Token:          m.Token,
		AESKey:         m.AESKey,
		EncodingAESKey: m.EncodingAESKey,
		Enabled:        m.Enabled,
		Config:         rawJSONObject(m.Config),
		CallbackURL:    callbackURL(m.ID, m.Provider),
		CreatedAt:      m.CreatedAt,
		UpdatedAt:      m.UpdatedAt,
	}
}

func maskSecret(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return secretMask
}

// decryptSecret 解密渠道 secret；明文（无 enc:v1: 前缀）原样返回。
func decryptSecret(s string) (string, error) { return secret.Decrypt(s) }

func (s *Service) get(ctx context.Context, id idgen.ID) (*Channel, error) {
	var m Channel
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// List 分页列表，支持关键字与 provider 过滤。
func (s *Service) List(ctx context.Context, q ListQuery) ([]View, int64, error) {
	base := s.db.WithContext(ctx).Model(&Channel{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := likeArg(kw)
		base = base.Where("(name LIKE ? OR app_id LIKE ?)", like, like)
	}
	if p := strings.TrimSpace(q.Provider); p != "" {
		base = base.Where("provider = ?", p)
	}
	base = base.Session(&gorm.Session{})
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Channel
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]View, len(rows))
	for i := range rows {
		out[i] = toView(&rows[i])
	}
	return out, total, nil
}

// Get 返回渠道详情。
func (s *Service) Get(ctx context.Context, id idgen.ID) (*View, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toView(m)
	return &v, nil
}

// Save 新增（id=0）或修改；secret 为空或打码值时保持原值。
func (s *Service) Save(ctx context.Context, id idgen.ID, f Form) (*View, error) {
	var m Channel
	var cur *Channel
	if id != 0 {
		c, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		m, cur = *c, c
	}
	m.Name = strings.TrimSpace(f.Name)
	m.Provider = strings.TrimSpace(f.Provider)
	m.AppID = strings.TrimSpace(f.AppID)
	m.AgentID = strings.TrimSpace(f.AgentID)
	m.Token = strings.TrimSpace(f.Token)
	m.AESKey = strings.TrimSpace(f.AESKey)
	m.EncodingAESKey = strings.TrimSpace(f.EncodingAESKey)
	m.Config = configJSON(f.Config)
	if f.Enabled != nil {
		m.Enabled = *f.Enabled
	} else if id == 0 {
		m.Enabled = true
	}
	switch {
	case f.Secret == "" || f.Secret == secretMask:
		if cur != nil {
			m.Secret = cur.Secret
		}
	default:
		enc, err := secret.Encrypt(f.Secret)
		if err != nil {
			return nil, err
		}
		m.Secret = enc
	}
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := toView(&m)
	return &v, nil
}

// Delete 删除渠道及其绑定。
func (s *Service) Delete(ctx context.Context, ids []idgen.ID) error {
	if len(ids) == 0 {
		return nil
	}
	db := s.db.WithContext(ctx)
	if err := db.Where("channel_id IN ?", ids64(ids)).Delete(&Binding{}).Error; err != nil {
		return err
	}
	return db.Where("id IN ?", ids64(ids)).Delete(&Channel{}).Error
}

// ---- 绑定 ----

// ListBindings 列出某渠道的绑定，附应用名称。
func (s *Service) ListBindings(ctx context.Context, channelID idgen.ID) ([]BindingView, error) {
	var rows []Binding
	if err := s.db.WithContext(ctx).Where("channel_id = ?", int64(channelID)).Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	nameCache := map[idgen.ID]string{}
	out := make([]BindingView, len(rows))
	for i := range rows {
		out[i] = s.bindingView(ctx, &rows[i], nameCache)
	}
	return out, nil
}

func (s *Service) bindingView(ctx context.Context, b *Binding, nameCache map[idgen.ID]string) BindingView {
	name, ok := nameCache[b.AppID]
	if !ok {
		name = s.appName(ctx, b.AppID)
		nameCache[b.AppID] = name
	}
	return BindingView{
		ID: b.ID, ChannelID: b.ChannelID, AppID: b.AppID, AppName: name,
		Enabled: b.Enabled, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
	}
}

// SaveBinding 新增（bindingID=0）或修改某渠道的绑定。
func (s *Service) SaveBinding(ctx context.Context, channelID, bindingID idgen.ID, f BindingForm) (*BindingView, error) {
	if _, err := s.get(ctx, channelID); err != nil {
		return nil, err
	}
	appID, err := idgen.Parse(strings.TrimSpace(f.AppID))
	if err != nil || appID == 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid appId")
	}
	if s.appName(ctx, appID) == "" {
		return nil, response.BadRequest("error.bad_request").WithMsg("app not found")
	}
	var m Binding
	if bindingID != 0 {
		var cur Binding
		e := s.db.WithContext(ctx).First(&cur, "id = ? AND channel_id = ?", int64(bindingID), int64(channelID)).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, response.NotFound("error.not_found")
		}
		if e != nil {
			return nil, e
		}
		m = cur
	} else {
		m.ChannelID = channelID
		m.Enabled = true
	}
	m.AppID = appID
	if f.Enabled != nil {
		m.Enabled = *f.Enabled
	}
	db := s.db.WithContext(ctx)
	if bindingID == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := s.bindingView(ctx, &m, map[idgen.ID]string{})
	return &v, nil
}

// DeleteBinding 删除某渠道下的一条绑定。
func (s *Service) DeleteBinding(ctx context.Context, channelID, bindingID idgen.ID) error {
	res := s.db.WithContext(ctx).Where("id = ? AND channel_id = ?", int64(bindingID), int64(channelID)).Delete(&Binding{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return response.NotFound("error.not_found")
	}
	return nil
}

// appName 取应用名称（不存在返回空串）。
func (s *Service) appName(ctx context.Context, appID idgen.ID) string {
	if appID == 0 {
		return ""
	}
	var ref appRef
	if err := s.db.WithContext(ctx).Select("id", "name").First(&ref, "id = ?", int64(appID)).Error; err != nil {
		return ""
	}
	return ref.Name
}

// ---- 消息流水 ----

// ListMessages 分页查询消息流水；channelID 为 0 时查全部。
func (s *Service) ListMessages(ctx context.Context, q MessageQuery) ([]MessageView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Message{})
	if q.ChannelID != 0 {
		base = base.Where("channel_id = ?", int64(q.ChannelID))
	}
	if d := strings.TrimSpace(q.Direction); d != "" {
		base = base.Where("direction = ?", d)
	}
	base = base.Session(&gorm.Session{})
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Message
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]MessageView, len(rows))
	for i := range rows {
		m := rows[i]
		out[i] = MessageView{
			ID: m.ID, ChannelID: m.ChannelID, ExternalUserID: m.ExternalUserID, Direction: m.Direction,
			Content: m.Content, MsgID: m.MsgID, Status: m.Status, Reply: m.Reply,
			CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
		}
	}
	return out, total, nil
}

// ---- 回调问答编排 ----

// appConfig 是解析后的应用问答配置。
type appConfig struct {
	KBIDs        []idgen.ID
	SystemPrompt string
}

// resolveApp 取渠道启用绑定对应的问答应用配置；没有则返回 nil, nil。
func (s *Service) resolveApp(ctx context.Context, channelID idgen.ID) (*appConfig, error) {
	var b Binding
	err := s.db.WithContext(ctx).Where("channel_id = ? AND enabled = ?", int64(channelID), true).
		Order("id DESC").First(&b).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ref appRef
	if err := s.db.WithContext(ctx).First(&ref, "id = ?", int64(b.AppID)).Error; err != nil {
		return nil, nil
	}
	return &appConfig{KBIDs: parseIDList(ref.KBIDs), SystemPrompt: ref.SystemPrompt}, nil
}

// parseIDList 解析 JSON 数组文本里的字符串 ID（忽略非法项）。
func parseIDList(s string) []idgen.ID {
	var raw []string
	if json.Unmarshal([]byte(strings.TrimSpace(s)), &raw) != nil {
		return nil
	}
	out := make([]idgen.ID, 0, len(raw))
	for _, v := range raw {
		if id, err := idgen.Parse(strings.TrimSpace(v)); err == nil && id != 0 {
			out = append(out, id)
		}
	}
	return out
}

// answer 处理一条入站消息：去重 → 记录 → 检索问答 → 记录出站；返回回复文本与状态。
// 幂等：同一 msgId 在 10 分钟窗口内只处理一次（raglock）。
func (s *Service) answer(ctx context.Context, ch *Channel, externalUser, content, msgID, raw string) (string, string) {
	if msgID != "" {
		if _, ok, err := raglock.Acquire(ctx, s.cache, "ragch:msg:"+msgID, 10*time.Minute); err == nil && !ok {
			return "", StatusSkipped
		}
	}
	in := &Message{
		ChannelID: ch.ID, ExternalUserID: externalUser, Direction: DirectionIn,
		Content: content, MsgID: msgID, Status: StatusReceived,
	}
	_ = s.db.WithContext(ctx).Create(in).Error

	app, err := s.resolveApp(ctx, ch.ID)
	if err != nil || app == nil {
		_ = s.db.WithContext(ctx).Model(in).Update("status", StatusSkipped).Error
		return "", StatusSkipped
	}
	res, err := ragpipeline.Ask(ctx, ragpipeline.Deps{DB: s.db}, ragpipeline.Request{
		KBIDs:        app.KBIDs,
		Question:     content,
		SystemPrompt: app.SystemPrompt,
	})
	if err != nil {
		_ = s.db.WithContext(ctx).Model(in).Update("status", StatusFailed).Error
		s.saveOut(ctx, ch, externalUser, "", msgID, StatusFailed)
		return "", StatusFailed
	}
	_ = s.db.WithContext(ctx).Model(in).Update("status", StatusReplied).Error
	s.saveOut(ctx, ch, externalUser, res.Content, msgID, StatusReplied)
	return res.Content, StatusReplied
}

func (s *Service) saveOut(ctx context.Context, ch *Channel, externalUser, answer, msgID, status string) {
	out := &Message{
		ChannelID: ch.ID, ExternalUserID: externalUser, Direction: DirectionOut,
		Content: answer, MsgID: msgID, Status: status, Reply: answer,
	}
	_ = s.db.WithContext(ctx).Create(out).Error
}
