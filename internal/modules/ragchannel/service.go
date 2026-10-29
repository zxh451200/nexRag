package ragchannel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"nextrag--git/core/cache"
	"nextrag--git/core/database"
	"nextrag--git/core/response"
	"nextrag--git/internal/ragcrypto"
	"nextrag--git/internal/raghandoff"
	"nextrag--git/internal/raglock"
	"nextrag--git/internal/ragpipeline"
	"nextrag--git/internal/ragstore"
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
	// store 是对象存储（渠道媒体落盘）；NEXRAG_OBJSTORE_KIND=off 时为 nil，此时只记媒体元数据。
	store ragstore.Store
}

// NewService 创建服务。
func NewService(db *gorm.DB, c cache.Cache) *Service {
	store, _ := ragstore.New(ragstore.FromEnv())
	return &Service{db: db, cache: c, store: store}
}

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
func decryptSecret(s string) (string, error) { return ragcrypto.Decrypt(s) }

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
		enc, err := ragcrypto.Encrypt(f.Secret)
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

// Delete 删除渠道及其下游数据：绑定、外部用户、消息流水。
// 流水必须一起删：否则渠道没了，进出站记录成了永远查不到、也无人清理的孤儿行。
func (s *Service) Delete(ctx context.Context, ids []idgen.ID) error {
	if len(ids) == 0 {
		return nil
	}
	db := s.db.WithContext(ctx)
	if err := db.Transaction(func(tx *gorm.DB) error {
		for _, m := range []any{&Binding{}, &User{}, &Message{}} {
			if err := tx.Where("channel_id IN ?", ids64(ids)).Delete(m).Error; err != nil {
				return err
			}
		}
		return tx.Where("id IN ?", ids64(ids)).Delete(&Channel{}).Error
	}); err != nil {
		return err
	}
	// 媒体对象按 channel/<id>/ 前缀存：渠道删了对象也要删，否则对象存储里留一堆没人认领的图片。
	if s.store != nil {
		for _, id := range ids {
			prefix := fmt.Sprintf("channel/%d/", int64(id))
			objs, err := s.store.List(ctx, prefix)
			if err != nil {
				continue
			}
			for _, o := range objs {
				_ = s.store.Delete(ctx, o.Key)
			}
		}
	}
	return nil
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
			Content: m.Content, MsgID: m.MsgID, Status: m.Status, Reply: m.Reply, Error: m.Error,
			MediaKind: m.MediaKind, MediaName: m.MediaName, MediaKey: m.MediaKey, MediaSize: m.MediaSize,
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

// answer 处理一条入站消息：去重 → 记录（含媒体落盘） → 纯媒体先回执 → 转人工判定 → 检索问答 → 记录出站。
// 幂等：同一 msgId 在 10 分钟窗口内只处理一次（raglock）。
func (s *Service) answer(ctx context.Context, ch *Channel, m inboundMessage) (string, string) {
	replyTo := strings.TrimSpace(m.ReplyTo)
	if replyTo == "" {
		replyTo = m.ExternalUser
	}
	if m.MsgID != "" {
		if _, ok, err := raglock.Acquire(ctx, s.cache, "ragch:msg:"+m.MsgID, 10*time.Minute); err == nil && !ok {
			return "", StatusSkipped
		}
	}
	kind, mediaName, mediaKey, mediaSize := s.storeInboundMedia(ctx, ch, m)
	in := &Message{
		ChannelID: ch.ID, ExternalUserID: m.ExternalUser, Direction: DirectionIn,
		Content: m.Content, MsgID: m.MsgID, Status: StatusReceived,
		MediaKind: kind, MediaName: mediaName, MediaKey: mediaKey, MediaSize: mediaSize,
	}
	_ = s.db.WithContext(ctx).Create(in).Error
	s.touchChannelUser(ctx, ch.ID, m.ExternalUser)

	// 只收到媒体、没有文字/说明：回一句「收到了」，不拿空问题去跑检索。
	if strings.TrimSpace(m.Content) == "" && kind != "" {
		ack := mediaAck(kind)
		_ = s.db.WithContext(ctx).Model(in).Update("status", StatusReplied).Error
		s.saveOut(ctx, ch, replyTo, ack, m.MsgID, StatusReplied, "")
		return ack, StatusReplied
	}

	if ack, ok := s.tryHandoff(ctx, ch, m.ExternalUser, replyTo, m.Content, m.MsgID); ok {
		_ = s.db.WithContext(ctx).Model(in).Update("status", StatusHandoff).Error
		s.saveOut(ctx, ch, replyTo, ack, m.MsgID, StatusReplied, "")
		return ack, StatusReplied
	}

	app, err := s.resolveApp(ctx, ch.ID)
	if err != nil || app == nil {
		_ = s.db.WithContext(ctx).Model(in).Update("status", StatusSkipped).Error
		return "", StatusSkipped
	}
	res, err := ragpipeline.Ask(ctx, ragpipeline.Deps{DB: s.db}, ragpipeline.Request{
		KBIDs:        app.KBIDs,
		Question:     m.Content,
		SystemPrompt: app.SystemPrompt,
	})
	if err != nil {
		_ = s.db.WithContext(ctx).Model(in).Update("status", StatusFailed).Error
		s.saveOut(ctx, ch, replyTo, "", m.MsgID, StatusFailed, err.Error())
		return "", StatusFailed
	}
	_ = s.db.WithContext(ctx).Model(in).Update("status", StatusReplied).Error
	s.saveOut(ctx, ch, replyTo, res.Content, m.MsgID, StatusReplied, "")
	return res.Content, StatusReplied
}

// 转人工默认词：刻意不用裸「人工」，否则「人工智能怎么用」这类提问会被误转。
var defaultHandoffKeywords = []string{"转人工", "人工客服", "找人工", "人工服务", "投诉"}

const defaultHandoffReply = "已为您转人工，坐席会在这个渠道回复，请稍候。"

// handoffKeywords 读渠道 config 里的自定义触发词（逗号/顿号/分号/空白分隔），未配置用默认词。
func handoffKeywords(cfg map[string]string) []string {
	raw := strings.TrimSpace(cfg["handoffKeywords"])
	if raw == "" {
		return defaultHandoffKeywords
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ',', '，', ';', '；', '、', ' ', '\t', '\n', '\r':
			return true
		}
		return false
	})
	if len(parts) == 0 {
		return defaultHandoffKeywords
	}
	return parts
}

// slaMinutesOf 读渠道 config 的 slaMinutes（首响 SLA 分钟，0=立即超时，负数=不设 SLA）。
// 未配置或不是整数时返回 nil，让 ragchat 用全局默认。
func slaMinutesOf(cfg map[string]string) *int {
	raw := strings.TrimSpace(cfg["slaMinutes"])
	if raw == "" {
		return nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return nil
	}
	return &n
}

// handoffMatched 报告提问里是否命中转人工触发词。
func handoffMatched(q string, cfg map[string]string) bool {
	for _, k := range handoffKeywords(cfg) {
		if k != "" && strings.Contains(q, k) {
			return true
		}
	}
	return false
}

// tryHandoff 判断这条提问是否要转人工：命中触发词就经接缝建一张工单，并返回给用户的安抚话术。
// 建单失败（工单不可用、库错误）时返回 false，让它回落到正常的自动回答，不把用户晾着。
func (s *Service) tryHandoff(ctx context.Context, ch *Channel, externalUser, replyTo, content, msgID string) (string, bool) {
	cfg := channelConfig(ch.Config)
	if strings.EqualFold(strings.TrimSpace(cfg["handoffEnabled"]), "false") || !raghandoff.TicketsAvailable() {
		return "", false
	}
	q := strings.TrimSpace(content)
	if q == "" || !handoffMatched(q, cfg) {
		return "", false
	}
	id, err := raghandoff.CreateTicket(ctx, raghandoff.TicketReq{
		ChannelID: ch.ID, Provider: ch.Provider, ExternalUser: externalUser,
		ReplyTarget: replyTo, Question: q, MsgID: msgID,
		SlaMinutes: slaMinutesOf(cfg),
	})
	if err != nil || id == "" {
		return "", false
	}
	ack := strings.TrimSpace(cfg["handoffReply"])
	if ack == "" {
		ack = defaultHandoffReply
	}
	return ack, true
}

// DispatchReply 把坐席的回复发回来源渠道（ragchat 经 raghandoff 接缝调用），并记一条出站流水。
// 渠道按当前租户加载：跨租户或已删除的渠道 id 取不到，绝不会发到别家的会话；停用渠道直接拒发。
func (s *Service) DispatchReply(ctx context.Context, channelID idgen.ID, to, text string) error {
	ch, err := s.get(ctx, channelID)
	if err != nil {
		return err
	}
	if !ch.Enabled {
		s.saveOut(ctx, ch, to, text, "", StatusFailed, "渠道已停用")
		return errors.New("渠道已停用")
	}
	if err := s.SendOutbound(ctx, ch, to, text); err != nil {
		s.saveOut(ctx, ch, to, text, "", StatusFailed, err.Error())
		return err
	}
	s.saveOut(ctx, ch, to, text, "", StatusReplied, "")
	return nil
}

func (s *Service) saveOut(ctx context.Context, ch *Channel, externalUser, answer, msgID, status, errMsg string) {
	out := &Message{
		ChannelID: ch.ID, ExternalUserID: externalUser, Direction: DirectionOut,
		Content: answer, MsgID: msgID, Status: status, Reply: answer,
		Error: clipRunes(errMsg, 255),
	}
	_ = s.db.WithContext(ctx).Create(out).Error
}

// clipRunes 按字符截断，避免多字节字符被截半、也避免撑爆列宽。
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// NotifyTicketClosed 工单关闭时把结束语发回来源渠道。结束语取自渠道 config 的 closeReply，
// 没配就什么都不做——默认不替坐席说话；渠道停用或没有回推目标时同样静默跳过。
func (s *Service) NotifyTicketClosed(ctx context.Context, channelID idgen.ID, to string) error {
	to = strings.TrimSpace(to)
	if to == "" {
		return nil
	}
	ch, err := s.get(ctx, channelID)
	if err != nil {
		return err
	}
	text := strings.TrimSpace(channelConfig(ch.Config)["closeReply"])
	if text == "" || !ch.Enabled {
		return nil
	}
	if err := s.SendOutbound(ctx, ch, to, text); err != nil {
		s.saveOut(ctx, ch, to, text, "", StatusFailed, err.Error())
		return err
	}
	s.saveOut(ctx, ch, to, text, "", StatusReplied, "")
	return nil
}

// DeliveryStatuses 批量返回这些外部会话「最近一次出站」的结果，供工单列表/工作台显示送达状态。
// 一次查询取回涉及的渠道出站流水（倒序），按 (渠道, 目标) 取第一条即可；未命中的键不会出现在结果里。
func (s *Service) DeliveryStatuses(ctx context.Context, keys []raghandoff.DeliveryKey) (map[raghandoff.DeliveryKey]raghandoff.Delivery, error) {
	out := make(map[raghandoff.DeliveryKey]raghandoff.Delivery, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	want := make(map[raghandoff.DeliveryKey]bool, len(keys))
	chanIDs := make([]int64, 0, len(keys))
	seenCh := map[int64]bool{}
	targets := make([]string, 0, len(keys))
	seenTo := map[string]bool{}
	for _, k := range keys {
		to := strings.TrimSpace(k.To)
		if k.ChannelID == 0 || to == "" {
			continue
		}
		key := raghandoff.DeliveryKey{ChannelID: k.ChannelID, To: to}
		if want[key] {
			continue
		}
		want[key] = true
		if !seenCh[int64(k.ChannelID)] {
			seenCh[int64(k.ChannelID)] = true
			chanIDs = append(chanIDs, int64(k.ChannelID))
		}
		if !seenTo[to] {
			seenTo[to] = true
			targets = append(targets, to)
		}
	}
	if len(chanIDs) == 0 {
		return out, nil
	}
	var rows []Message
	if err := s.db.WithContext(ctx).
		Where("channel_id IN ? AND direction = ? AND external_user_id IN ?", chanIDs, DirectionOut, targets).
		Order("id DESC").Limit(deliveryScanLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		key := raghandoff.DeliveryKey{ChannelID: rows[i].ChannelID, To: rows[i].ExternalUserID}
		if !want[key] {
			continue
		}
		if _, ok := out[key]; ok {
			continue // 只要最近一条
		}
		out[key] = raghandoff.Delivery{Status: rows[i].Status, At: rows[i].CreatedAt, Text: rows[i].Content, Error: rows[i].Error}
	}
	return out, nil
}

// deliveryScanLimit 是批量查送达状态时最多扫多少条出站流水（按 id 倒序，只需要每个会话的第一条）。
const deliveryScanLimit = 500

// ResendDelivery 重发该会话最近一次失败的外发（内容原样再发一次），返回新的送达状态。
// 「重发没成功」不算接口失败：返回 failed 快照 + 原因，由界面展示；只有「没有可重发的失败」才是错误。
func (s *Service) ResendDelivery(ctx context.Context, key raghandoff.DeliveryKey) (raghandoff.Delivery, error) {
	to := strings.TrimSpace(key.To)
	if key.ChannelID == 0 || to == "" {
		return raghandoff.Delivery{}, response.BadRequest("error.bad_request").WithMsg("工单没有可回推的渠道目标")
	}
	ch, err := s.get(ctx, key.ChannelID)
	if err != nil {
		return raghandoff.Delivery{}, err
	}
	var last Message
	err = s.db.WithContext(ctx).
		Where("channel_id = ? AND external_user_id = ? AND direction = ?", int64(ch.ID), to, DirectionOut).
		Order("id DESC").First(&last).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return raghandoff.Delivery{}, response.NotFound("error.not_found")
	}
	if err != nil {
		return raghandoff.Delivery{}, err
	}
	if last.Status != StatusFailed {
		return raghandoff.Delivery{}, response.BadRequest("error.bad_request").WithMsg("最近一次外发不是失败状态，无需重发")
	}
	text := strings.TrimSpace(last.Content)
	now := time.Now().UTC()
	if strings.TrimSpace(text) == "" {
		return raghandoff.Delivery{}, response.BadRequest("error.bad_request").WithMsg("失败记录没有可重发的内容")
	}
	if err := s.SendOutbound(ctx, ch, to, text); err != nil {
		s.saveOut(ctx, ch, to, text, "", StatusFailed, err.Error())
		return raghandoff.Delivery{Status: StatusFailed, At: now, Text: text, Error: err.Error()}, nil
	}
	s.saveOut(ctx, ch, to, text, "", StatusReplied, "")
	return raghandoff.Delivery{Status: StatusReplied, At: now, Text: text}, nil
}

// ---- 渠道外部用户（biz_rag_channel_user）----

func userView(u *User) UserView {
	return UserView{
		ID:             u.ID,
		ChannelID:      u.ChannelID,
		ExternalUserID: u.ExternalUserID,
		Nickname:       u.Nickname,
		BoundUserID:    u.BoundUserID,
		CreatedAt:      u.CreatedAt,
		UpdatedAt:      u.UpdatedAt,
	}
}

// getUser 取某渠道下的外部用户：渠道不存在、或用户不属于该渠道一律 404，避免跨渠道越权。
func (s *Service) getUser(ctx context.Context, channelID, userID idgen.ID) (*User, error) {
	if _, err := s.get(ctx, channelID); err != nil {
		return nil, err
	}
	var u User
	err := s.db.WithContext(ctx).First(&u, "id = ? AND channel_id = ?", int64(userID), int64(channelID)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &u, err
}

// ListUsers 分页列出某渠道的外部用户，支持按 external_user_id / nickname 模糊匹配。
func (s *Service) ListUsers(ctx context.Context, q UserQuery) ([]UserView, int64, error) {
	if _, err := s.get(ctx, q.ChannelID); err != nil {
		return nil, 0, err
	}
	base := s.db.WithContext(ctx).Model(&User{}).Where("channel_id = ?", int64(q.ChannelID))
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := likeArg(kw)
		base = base.Where("(external_user_id LIKE ? OR nickname LIKE ?)", like, like)
	}
	base = base.Session(&gorm.Session{})
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []User
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]UserView, len(rows))
	for i := range rows {
		out[i] = userView(&rows[i])
	}
	return out, total, nil
}

// GetUser 返回某渠道下外部用户详情。
func (s *Service) GetUser(ctx context.Context, channelID, userID idgen.ID) (*UserView, error) {
	u, err := s.getUser(ctx, channelID, userID)
	if err != nil {
		return nil, err
	}
	v := userView(u)
	return &v, nil
}

// SaveUser 维护外部用户绑定：可改绑定的站内用户 bound_user_id 与昵称 nickname。
// boundUserId 为空表示解绑（写 0）；提供了但非法（非十进制）→ 400。
func (s *Service) SaveUser(ctx context.Context, channelID, userID idgen.ID, f UserForm) (*UserView, error) {
	var bound idgen.ID
	if raw := strings.TrimSpace(f.BoundUserID); raw != "" {
		id, err := idgen.Parse(raw)
		if err != nil {
			return nil, response.BadRequest("error.bad_request").WithMsg("invalid boundUserId")
		}
		bound = id
	}
	u, err := s.getUser(ctx, channelID, userID)
	if err != nil {
		return nil, err
	}
	u.Nickname = strings.TrimSpace(f.Nickname)
	u.BoundUserID = bound
	if err := s.db.WithContext(ctx).Save(u).Error; err != nil {
		return nil, err
	}
	v := userView(u)
	return &v, nil
}

// DeleteUser 解绑某渠道下的一条外部用户；不存在或不属于该渠道 → 404。
func (s *Service) DeleteUser(ctx context.Context, channelID, userID idgen.ID) error {
	if _, err := s.getUser(ctx, channelID, userID); err != nil {
		return err
	}
	return s.db.WithContext(ctx).
		Where("id = ? AND channel_id = ?", int64(userID), int64(channelID)).Delete(&User{}).Error
}

// DeleteUsers 批量解绑某渠道下的外部用户；渠道不存在 → 404。
func (s *Service) DeleteUsers(ctx context.Context, channelID idgen.ID, ids []idgen.ID) error {
	if _, err := s.get(ctx, channelID); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).
		Where("channel_id = ? AND id IN ?", int64(channelID), ids64(ids)).Delete(&User{}).Error
}

// touchChannelUser 记录/刷新「渠道外部用户」（biz_rag_channel_user）最近一次出现：
// 入站回调 upsert 后，管理面 GET /ragchannels/:id/users 才看得到真实用户。best-effort，失败不影响问答。
// 迁移 029 起 (tenant_id, channel_id, external_user_id) 是唯一索引，故这里用 upsert：
// 并发同一外部用户也只会有一行（此前是「先查后建」，并发可能短暂重复）。
func (s *Service) touchChannelUser(ctx context.Context, channelID idgen.ID, externalUser string) {
	ext := strings.TrimSpace(externalUser)
	if ext == "" || channelID == 0 {
		return
	}
	u := User{ChannelID: channelID, ExternalUserID: ext}
	u.UpdatedAt = time.Now()
	_ = s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "channel_id"}, {Name: "external_user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"updated_at"}),
	}).Create(&u).Error
}
