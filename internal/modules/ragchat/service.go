package ragchat

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/internal/raghandoff"
	"nextrag--git/internal/ragllm"
	"nextrag--git/internal/ragmention"
	"nextrag--git/pkg/idgen"
)

const (
	// historyLimit 是多轮对话取该会话最近多少条消息作为上下文。
	historyLimit = 10
	// detailMsgLimit 是会话详情返回的最近消息条数。
	detailMsgLimit = 20
)

// Service 是 ragchat 的业务层：只经 gorm 参数化查询，租户隔离由 TenantModel 自动追加。
type Service struct {
	db       *gorm.DB
	notify   func(ctx context.Context, appID idgen.ID, question string) // 可选：转人工后尽力推送（由 Register 注入）
	mention  ragmention.Notifier                                        // 可选：备注 @ 提及投递到站内消息中心（由 Register 注入）
	reminder ragmention.Notifier                                        // 可选：SLA 超时提醒投递（由 Register 注入，复用消息中心）
}

// NewService 创建服务。
func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func badReq(msg string) error { return response.BadRequest("error.bad_request").WithMsg(msg) }

func ids64(ids []idgen.ID) []int64 {
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return out
}

// ---------- 会话 ----------

func toConversationView(m *Conversation) ConversationView {
	return ConversationView{
		ID: m.ID, Title: m.Title, KBIDs: decodeIDs(m.KBIDs), AppID: m.AppID, UserID: m.UserID,
		MessageCount: m.MessageCount, Status: m.Status, LastMessageAt: m.LastMessageAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// ListConversations 分页返回当前操作者的会话，最近活动的在前。
func (s *Service) ListConversations(ctx context.Context, userID idgen.ID, q ConversationQuery) ([]ConversationView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Conversation{}).Where("user_id = ?", int64(userID))
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("title LIKE ?", likeArg(kw))
	}
	base = base.Session(&gorm.Session{})
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Conversation
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]ConversationView, len(rows))
	for i := range rows {
		out[i] = toConversationView(&rows[i])
	}
	return out, total, nil
}

// CreateConversation 新建一个空会话。
func (s *Service) CreateConversation(ctx context.Context, userID idgen.ID, f ConversationForm) (*ConversationView, error) {
	m := Conversation{
		Title:  strings.TrimSpace(f.Title),
		KBIDs:  encodeIDs(f.KBIDs),
		UserID: userID,
		Status: StatusActive,
	}
	if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	v := toConversationView(&m)
	return &v, nil
}

func (s *Service) getConversation(ctx context.Context, id idgen.ID) (*Conversation, error) {
	var m Conversation
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// GetConversation 返回会话详情与最近若干条消息（时间正序）。
func (s *Service) GetConversation(ctx context.Context, id idgen.ID) (*ConversationDetail, error) {
	m, err := s.getConversation(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.recentMessages(ctx, id, detailMsgLimit)
	if err != nil {
		return nil, err
	}
	msgs := make([]MessageView, len(rows))
	for i := range rows {
		msgs[i] = toMessageView(&rows[i])
	}
	return &ConversationDetail{Conversation: toConversationView(m), Messages: msgs}, nil
}

// DeleteConversation 删除会话及其消息。
func (s *Service) DeleteConversation(ctx context.Context, id idgen.ID) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("conversation_id = ?", int64(id)).Delete(&Message{}).Error; err != nil {
			return err
		}
		// 工单与工单的内部备注随会话一起清掉：否则删掉会话后备注成了无人可见的孤儿行。
		var ticketIDs []int64
		if err := tx.Model(&Ticket{}).Where("conversation_id = ?", int64(id)).Pluck("id", &ticketIDs).Error; err != nil {
			return err
		}
		if len(ticketIDs) > 0 {
			if err := tx.Where("ticket_id IN ?", ticketIDs).Delete(&TicketNote{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("conversation_id = ?", int64(id)).Delete(&Ticket{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", int64(id)).Delete(&Conversation{}).Error
	})
}

// EnsureConversation 按需返回会话：ID 命中则复用，否则（含不存在）自动建一个新会话。
func (s *Service) EnsureConversation(ctx context.Context, rawID string, userID idgen.ID, question string, kbIDs []string) (*Conversation, error) {
	if raw := strings.TrimSpace(rawID); raw != "" {
		if id, err := idgen.Parse(raw); err == nil && id != 0 {
			var m Conversation
			err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
			if err == nil {
				return &m, nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, err
			}
		}
	}
	title := clipRunes(strings.TrimSpace(question), 40)
	if title == "" {
		title = "New chat"
	}
	m := Conversation{Title: title, KBIDs: encodeIDs(kbIDs), UserID: userID, Status: StatusActive}
	if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

// ---------- 消息 ----------

func toMessageView(m *Message) MessageView {
	return MessageView{
		ID: m.ID, ConversationID: m.ConversationID, Role: m.Role, Content: m.Content,
		Citations: rawJSON(m.Citations), Tokens: m.Tokens, LatencyMs: m.LatencyMs,
		Feedback: m.Feedback, FeedbackComment: m.FeedbackComment, GuardHit: m.GuardHit,
		Trace: rawJSON(m.Trace), CreatedAt: m.CreatedAt,
	}
}

// recentMessages 取会话最近 limit 条消息，反转为时间正序。
func (s *Service) recentMessages(ctx context.Context, conversationID idgen.ID, limit int) ([]Message, error) {
	var rows []Message
	if err := s.db.WithContext(ctx).Where("conversation_id = ?", int64(conversationID)).
		Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, nil
}

// history 取会话最近 limit 条消息转成多轮上下文（时间正序）。
func (s *Service) history(ctx context.Context, conversationID idgen.ID, limit int) ([]ragllm.Message, error) {
	rows, err := s.recentMessages(ctx, conversationID, limit)
	if err != nil {
		return nil, err
	}
	msgs := make([]ragllm.Message, 0, len(rows))
	for i := range rows {
		role := rows[i].Role
		if role != RoleUser && role != RoleAssistant {
			continue
		}
		msgs = append(msgs, ragllm.Message{Role: role, Content: rows[i].Content})
	}
	return msgs, nil
}

// appendMessage 写一条消息，并同步会话的 message_count / last_message_at。question / topScore 仅助手回答有意义（供 ragops 知识缺口分析）。
func (s *Service) appendMessage(ctx context.Context, convID idgen.ID, role, content, citations, guardHit, question string, topScore float64, tokens, latency int, trace string) (*Message, error) {
	m := Message{ConversationID: convID, Role: role, Content: content, Citations: citations, GuardHit: guardHit, Question: question, TopScore: topScore, Tokens: tokens, LatencyMs: latency, Trace: trace}
	now := time.Now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&m).Error; err != nil {
			return err
		}
		return tx.Model(&Conversation{}).Where("id = ?", int64(convID)).
			Updates(map[string]any{
				"message_count":   gorm.Expr("message_count + 1"),
				"last_message_at": now,
				"updated_at":      now,
			}).Error
	})
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// SaveFeedback 更新某条消息的赞 / 踩。
func (s *Service) SaveFeedback(ctx context.Context, msgID idgen.ID, f FeedbackForm) error {
	res := s.db.WithContext(ctx).Model(&Message{}).Where("id = ?", int64(msgID)).UpdateColumns(map[string]any{"feedback": f.Rating, "feedback_comment": f.Comment})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return response.NotFound("error.not_found")
	}
	return nil
}

// ---------- 工单 ----------

func toTicketView(m *Ticket) TicketView {
	return TicketView{
		ID: m.ID, ConversationID: m.ConversationID, Question: m.Question, Status: m.Status,
		AssigneeID: m.AssigneeID, Channel: m.Channel, Note: m.Note,
		ChannelID: m.ChannelID, ExternalUser: m.ExternalUser, ReplyTarget: m.ReplyTarget,
		Replyable: m.ChannelID != 0 && strings.TrimSpace(m.ReplyTarget) != "",
		SlaDueAt:  m.SlaDueAt, FirstReplyAt: m.FirstReplyAt, ClosedAt: m.ClosedAt,
		SlaStatus: slaStatusOf(m, time.Now().UTC()),
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// slaStatusOf 由「截止时间 + 首响时间 + 当前时间」推出 SLA 状态：
// pending（未超时未响应）/ overdue（已超时未响应）/ met（及时响应）/ breached（超时后才响应）。
func slaStatusOf(m *Ticket, now time.Time) string {
	if m.SlaDueAt == nil {
		return ""
	}
	if m.FirstReplyAt != nil {
		if m.FirstReplyAt.After(*m.SlaDueAt) {
			return "breached"
		}
		return "met"
	}
	if now.After(*m.SlaDueAt) {
		return "overdue"
	}
	return "pending"
}

// CreateChannelTicket 把外部渠道里的一条提问转成工单（由 ragchannel 通过 raghandoff 接缝调用）。
// 顺带建一个会话并写入用户原文，坐席工作台打开就能看到上下文；回复仍走 ReplyTicket 同一条路径。
func (s *Service) CreateChannelTicket(ctx context.Context, req raghandoff.TicketReq) (string, error) {
	q := strings.TrimSpace(req.Question)
	if q == "" {
		return "", badReq("empty question")
	}
	target := strings.TrimSpace(req.ReplyTarget)
	if target == "" {
		target = strings.TrimSpace(req.ExternalUser)
	}
	channel := strings.TrimSpace(req.Provider)
	if channel == "" {
		channel = "web"
	}
	conv := Conversation{Title: clipRunes(q, 40), KBIDs: "[]", Status: StatusActive}
	if err := s.db.WithContext(ctx).Create(&conv).Error; err != nil {
		return "", err
	}
	if _, err := s.appendMessage(ctx, conv.ID, RoleUser, q, "[]", "", q, 0, 0, 0, ""); err != nil {
		return "", err
	}
	minutes := slaDefaultMinutes()
	if req.SlaMinutes != nil {
		minutes = *req.SlaMinutes
	}
	t := Ticket{
		ConversationID: conv.ID, Question: clipRunes(q, 500), Status: TicketOpen,
		Channel: channel, ChannelID: req.ChannelID,
		ExternalUser: clipRunes(strings.TrimSpace(req.ExternalUser), 128),
		ReplyTarget:  clipRunes(target, 128),
		SlaDueAt:     slaDueAt(time.Now().UTC(), minutes),
	}
	if err := s.db.WithContext(ctx).Create(&t).Error; err != nil {
		return "", err
	}
	return t.ID.String(), nil
}

// CreateTicket 为会话创建一个转人工工单。
func (s *Service) CreateTicket(ctx context.Context, convID idgen.ID, f TicketForm) (*TicketView, error) {
	conv, err := s.getConversation(ctx, convID)
	if err != nil {
		return nil, err
	}
	q := strings.TrimSpace(f.Question)
	if q == "" {
		q = conv.Title
	}
	t := Ticket{ConversationID: convID, Question: q, Status: TicketOpen, Channel: "web", Note: strings.TrimSpace(f.Note)}
	t.SlaDueAt = slaDueAt(time.Now().UTC(), slaDefaultMinutes())
	if err := s.db.WithContext(ctx).Create(&t).Error; err != nil {
		return nil, err
	}
	if s.notify != nil {
		s.notify(ctx, conv.AppID, q)
	}
	v := toTicketView(&t)
	return &v, nil
}

// ListTickets 分页返回工单，新的在前。
func (s *Service) ListTickets(ctx context.Context, q TicketQuery) ([]TicketView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Ticket{})
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	if ch := strings.TrimSpace(q.Channel); ch != "" {
		base = base.Where("channel = ?", ch)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("question LIKE ?", likeArg(kw))
	}
	base = base.Session(&gorm.Session{})
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Ticket
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]TicketView, len(rows))
	for i := range rows {
		out[i] = toTicketView(&rows[i])
	}
	s.attachDeliveries(ctx, out)
	return out, total, nil
}

// attachDeliveries 给可回推的工单补上「最近一次外发结果」。
// 一次批量查询（按渠道+目标取最近一条），不在每行里单独打库。
func (s *Service) attachDeliveries(ctx context.Context, views []TicketView) {
	keys := make([]raghandoff.DeliveryKey, 0, len(views))
	for _, v := range views {
		if v.Replyable {
			keys = append(keys, raghandoff.DeliveryKey{ChannelID: v.ChannelID, To: v.ReplyTarget})
		}
	}
	if len(keys) == 0 {
		return
	}
	got := raghandoff.Deliveries(ctx, keys)
	for i := range views {
		if !views[i].Replyable {
			continue
		}
		d, ok := got[raghandoff.DeliveryKey{ChannelID: views[i].ChannelID, To: views[i].ReplyTarget}]
		if !ok {
			continue
		}
		views[i].Delivery = &TicketDeliveryView{Status: d.Status, At: d.At, Error: d.Error}
	}
}

// ResendTicketReply 重发该工单最近一次失败的外发（只对渠道工单有效）。
func (s *Service) ResendTicketReply(ctx context.Context, id idgen.ID) (*TicketDeliveryView, error) {
	var t Ticket
	if err := s.db.WithContext(ctx).First(&t, "id = ?", int64(id)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, response.NotFound("error.not_found")
		}
		return nil, err
	}
	v := toTicketView(&t)
	if !v.Replyable {
		return nil, badReq("ticket has no channel reply target")
	}
	d, err := raghandoff.ResendDelivery(ctx, raghandoff.DeliveryKey{ChannelID: t.ChannelID, To: t.ReplyTarget})
	if err != nil {
		return nil, err
	}
	return &TicketDeliveryView{Status: d.Status, At: d.At, Error: d.Error}, nil
}

// UpdateTicket 更新工单状态 / 指派人。
func (s *Service) UpdateTicket(ctx context.Context, id idgen.ID, f TicketUpdateForm) (*TicketView, error) {
	var t Ticket
	if err := s.db.WithContext(ctx).First(&t, "id = ?", int64(id)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, response.NotFound("error.not_found")
		}
		return nil, err
	}
	wasStatus := t.Status
	if st := strings.TrimSpace(f.Status); st != "" {
		t.Status = st
	}
	if a := strings.TrimSpace(f.AssigneeID); a != "" {
		aid, err := idgen.Parse(a)
		if err != nil {
			return nil, badReq("invalid assigneeId")
		}
		t.AssigneeID = aid
	}
	if st := strings.TrimSpace(f.Status); st == TicketClosed && wasStatus != TicketClosed && t.ClosedAt == nil {
		now := time.Now().UTC()
		t.ClosedAt = &now
	}
	if err := s.db.WithContext(ctx).Save(&t).Error; err != nil {
		return nil, err
	}
	// 首次关闭 && 工单来自可回推的渠道：把结束语发回渠道（是否真发由渠道配置决定）。
	// best-effort：外发失败不影响关闭本身。
	if st := strings.TrimSpace(f.Status); st == TicketClosed && wasStatus != TicketClosed && toTicketView(&t).Replyable {
		_ = raghandoff.CloseTicket(ctx, t.ChannelID, t.ReplyTarget)
	}
	v := toTicketView(&t)
	return &v, nil
}

// ReplyTicket 由人工坐席向工单所属会话追加一条人类回复（role=agent），
// 并把工单推进到 processing（原为 open 时）；assigneeID>0 时同时认领给该坐席。
func (s *Service) ReplyTicket(ctx context.Context, id idgen.ID, content string, assigneeID idgen.ID) (*MessageView, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, badReq("empty reply")
	}
	var t Ticket
	if err := s.db.WithContext(ctx).First(&t, "id = ?", int64(id)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, response.NotFound("error.not_found")
		}
		return nil, err
	}
	if t.ConversationID == 0 {
		return nil, badReq("ticket has no conversation")
	}
	msg, err := s.appendMessage(ctx, t.ConversationID, RoleAgent, content, "[]", "", "", 0, 0, 0, "")
	if err != nil {
		return nil, err
	}
	if assigneeID != 0 {
		t.AssigneeID = assigneeID
	}
	if t.FirstReplyAt == nil {
		now := time.Now().UTC()
		t.FirstReplyAt = &now
	}
	if t.Status == TicketOpen {
		t.Status = TicketProcessing
	}
	if err := s.db.WithContext(ctx).Save(&t).Error; err != nil {
		return nil, err
	}
	// 渠道转人工来的工单：把回复原路发回渠道，让终端用户在他提问的地方收到答复。
	// best-effort：外部网络失败只影响这条外发（ragchannel 会记一条 failed 流水），不让坐席的回复失败。
	if v := toTicketView(&t); v.Replyable {
		_ = raghandoff.Send(ctx, t.ChannelID, t.ReplyTarget, content)
	}
	v := toMessageView(msg)
	return &v, nil
}

// ClaimTicket 把工单认领给当前坐席并置为 processing（幂等）。
func (s *Service) ClaimTicket(ctx context.Context, id, assigneeID idgen.ID) (*TicketView, error) {
	var t Ticket
	if err := s.db.WithContext(ctx).First(&t, "id = ?", int64(id)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, response.NotFound("error.not_found")
		}
		return nil, err
	}
	t.AssigneeID = assigneeID
	if t.Status == TicketOpen {
		t.Status = TicketProcessing
	}
	if err := s.db.WithContext(ctx).Save(&t).Error; err != nil {
		return nil, err
	}
	v := toTicketView(&t)
	return &v, nil
}

// ---------- 工单内部备注 / 坐席协作 ----------

func toTicketNoteView(m *TicketNote) TicketNoteView {
	return TicketNoteView{
		ID: m.ID, TicketID: m.TicketID, AuthorID: m.AuthorID, AuthorName: m.AuthorName,
		Content: m.Content, Visibility: noteVisibility(m.Visibility), CreatedAt: m.CreatedAt,
	}
}

// noteVisibility 归一化备注可见性：历史行（空串）按 team 处理，非法值也按 team。
func noteVisibility(v string) string {
	if strings.EqualFold(strings.TrimSpace(v), NoteVisibilityPrivate) {
		return NoteVisibilityPrivate
	}
	return NoteVisibilityTeam
}

// AddTicketNote 给工单加一条内部备注（终端用户不可见）。
// visibility=private 的备注只有作者本人能读；私密备注不触发 @ 提及通知（对方根本看不到内容）。
func (s *Service) AddTicketNote(ctx context.Context, ticketID, authorID idgen.ID, authorName, content, visibility string) (*TicketNoteView, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, badReq("empty note")
	}
	vis := noteVisibility(visibility)
	var t Ticket
	if err := s.db.WithContext(ctx).First(&t, "id = ?", int64(ticketID)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, response.NotFound("error.not_found")
		}
		return nil, err
	}
	n := TicketNote{TicketID: ticketID, AuthorID: authorID, AuthorName: strings.TrimSpace(authorName), Content: content, Visibility: vis}
	if err := s.db.WithContext(ctx).Create(&n).Error; err != nil {
		return nil, err
	}
	v := toTicketNoteView(&n)
	if vis == NoteVisibilityTeam {
		// 备注里的 @ 提及进框架站内消息中心（顶栏铃铛 / 消息页 / SSE 都是现成的）；
		// 尽力而为，失败只表现为 mentions=0，不影响备注本身。
		v.Mentions = ragmention.Notify(ctx, s.db, s.mention, authorID, authorName, content, clipRunes(t.Question, 200), "/ragchat")
	}
	return &v, nil
}

// ListTicketNotes 返回 viewer 能看到的工单内部备注（时间正序）：
// 团队备注所有人可见，私密备注只有作者自己可见。
func (s *Service) ListTicketNotes(ctx context.Context, ticketID, viewerID idgen.ID) ([]TicketNoteView, error) {
	var rows []TicketNote
	if err := s.db.WithContext(ctx).
		Where("ticket_id = ? AND (visibility <> ? OR author_id = ?)", int64(ticketID), NoteVisibilityPrivate, int64(viewerID)).
		Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]TicketNoteView, len(rows))
	for i := range rows {
		out[i] = toTicketNoteView(&rows[i])
	}
	return out, nil
}

// DeleteTicketNote 删除一条内部备注：只有作者能删（别人的备注按「不存在」处理，不暴露存在性）。
func (s *Service) DeleteTicketNote(ctx context.Context, id, actorID idgen.ID) error {
	res := s.db.WithContext(ctx).Where("id = ? AND author_id = ?", int64(id), int64(actorID)).Delete(&TicketNote{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return response.NotFound("error.not_found")
	}
	return nil
}

// MentionCandidates 给 @ 补全用：按用户名或昵称模糊匹配当前租户的在岗用户，排除发起人自己。
// 只返回用户名与昵称，不带手机号/邮箱等资料；上限 20。
func (s *Service) MentionCandidates(ctx context.Context, keyword string, self idgen.ID, limit int) ([]MentionCandidate, error) {
	tid, ok := tenant.From(ctx)
	if !ok {
		return []MentionCandidate{}, nil
	}
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	sql := "SELECT username, nickname FROM sys_user" +
		" WHERE tenant_id = ? AND deleted_at IS NULL AND status = '1' AND id <> ?"
	args := []any{int64(tid), int64(self)}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := likeArg(kw)
		sql += " AND (username LIKE ? OR nickname LIKE ?)"
		args = append(args, like, like)
	}
	sql += " ORDER BY username ASC LIMIT ?"
	args = append(args, limit)
	var rows []MentionCandidate
	if err := s.db.WithContext(ctx).Raw(sql, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func toPromptView(m *PromptTemplate) PromptView {
	return PromptView{
		ID: m.ID, Name: m.Name, Scene: m.Scene, SystemPrompt: m.SystemPrompt,
		Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// ListPrompts 返回全部提示词模板，新的在前。
func (s *Service) ListPrompts(ctx context.Context) ([]PromptView, error) {
	var rows []PromptTemplate
	if err := s.db.WithContext(ctx).Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]PromptView, len(rows))
	for i := range rows {
		out[i] = toPromptView(&rows[i])
	}
	return out, nil
}

// SavePrompt 新增（id=0）或修改提示词模板。
func (s *Service) SavePrompt(ctx context.Context, id idgen.ID, f PromptForm) (*PromptView, error) {
	var m PromptTemplate
	if id != 0 {
		if err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, response.NotFound("error.not_found")
			}
			return nil, err
		}
	}
	m.Name = strings.TrimSpace(f.Name)
	m.Scene = strings.TrimSpace(f.Scene)
	m.SystemPrompt = f.SystemPrompt
	m.Enabled = f.Enabled
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := toPromptView(&m)
	return &v, nil
}

// DeletePrompts 按 ID 删除提示词模板（不存在的 ID 忽略）。
func (s *Service) DeletePrompts(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&PromptTemplate{}).Error
}

// resolveSystemPrompt 解析本次问答的系统提示：请求内联优先，否则取一个启用的模板，再没有则返回空串（由流水线用内置默认）。
func (s *Service) resolveSystemPrompt(ctx context.Context, inline string) string {
	if v := strings.TrimSpace(inline); v != "" {
		return v
	}
	var m PromptTemplate
	if err := s.db.WithContext(ctx).Where("enabled = ?", true).Order("id ASC").First(&m).Error; err != nil {
		return ""
	}
	return m.SystemPrompt
}
