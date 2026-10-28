package ragchat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/auth"
	"nextrag--git/core/response"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragguard"
	"nextrag--git/internal/ragpipeline"
	"nextrag--git/internal/ragusage"
	"nextrag--git/pkg/idgen"
)

// streamPing 是 SSE 心跳间隔（防止代理断开空闲连接）。
const streamPing = 25 * time.Second

// Handler 是 HTTP 层，只做参数解析和响应。
type Handler struct{ svc *Service }

// NewHandler 创建 handler。
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func paramID(c *gin.Context) (idgen.ID, bool) {
	id, err := idgen.Parse(c.Param("id"))
	if err != nil || id == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return 0, false
	}
	return id, true
}

func respond(c *gin.Context, data any, err error) {
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}

// userIDOf 返回当前登录用户 ID；无凭据时返回 0。
func userIDOf(c *gin.Context) idgen.ID {
	if cl := auth.ClaimsFrom(c); cl != nil {
		return cl.UserID
	}
	return 0
}

// ---------- 会话 ----------

// ListConversations GET /ragchats/conversations
func (h *Handler) ListConversations(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := ConversationQuery{Keyword: strings.TrimSpace(c.Query("keyword")), Page: page, PageSize: size}
	list, total, err := h.svc.ListConversations(c.Request.Context(), userIDOf(c), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// CreateConversation POST /ragchats/conversations
func (h *Handler) CreateConversation(c *gin.Context) {
	var f ConversationForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.CreateConversation(c.Request.Context(), userIDOf(c), f)
	respond(c, v, err)
}

// GetConversation GET /ragchats/conversations/:id
func (h *Handler) GetConversation(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetConversation(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// DeleteConversation DELETE /ragchats/conversations/:id
func (h *Handler) DeleteConversation(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteConversation(c.Request.Context(), id))
	}
}

// Stream POST /ragchats/stream：SSE 流式问答。
func (h *Handler) Stream(c *gin.Context) {
	var req StreamRequest
	if !response.BindJSON(c, &req) {
		return
	}
	question := strings.TrimSpace(req.Question)
	if question == "" {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}

	ctx := c.Request.Context()
	// 长期记忆（默认关）：显式「记住…」指令先落库（best-effort），随后由召回注入 system 提示。
	h.svc.rememberFromChat(ctx, userIDOf(c), question)
	conv, err := h.svc.EnsureConversation(ctx, req.ConversationID, userIDOf(c), question, req.KBIDs)
	if err != nil {
		response.Fail(c, err)
		return
	}

	// kbIds 为空时用请求体里的。
	kbIDs := []idgen.ID{}
	if ids, ok := parseIDList(decodeIDs(conv.KBIDs)); ok {
		kbIDs = ids
	}
	if len(kbIDs) == 0 {
		if ids, ok := parseIDList(req.KBIDs); ok {
			kbIDs = ids
		}
	}

	history, err := h.svc.history(ctx, conv.ID, historyLimit)
	if err != nil {
		response.Fail(c, err)
		return
	}
	system := h.svc.resolveSystemPrompt(ctx, req.SystemPrompt)

	// 护栏：命中敏感词记入 guard_hit，交给模型的问题用脱敏文本。
	masked, matched := ragguard.Guard(question)
	guardHit := strings.Join(matched, ",")
	mem := h.svc.memoriesFor(ctx, userIDOf(c), masked)

	// 落库用不带取消的 context，保证客户端断开也能保存已产生的问答。
	pctx := context.WithoutCancel(ctx)
	if _, err := h.svc.appendMessage(pctx, conv.ID, RoleUser, question, "[]", guardHit, "", 0, 0, 0, ""); err != nil {
		response.Fail(c, err)
		return
	}

	w := c.Writer
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	w.Flush()

	// 响应可能由流水线 goroutine 与心跳 goroutine 同时写，用互斥锁串行化。
	var mu sync.Mutex
	send := func(event string, payload any) {
		b, err := json.Marshal(payload)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		w.Flush()
	}
	ping := func() {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprint(w, ": ping\n\n")
		w.Flush()
	}

	start := time.Now()
	type result struct {
		ans *ragpipeline.Answer
		err error
	}
	doneCh := make(chan result, 1)
	go func() {
		ans, err := ragpipeline.Stream(ctx, ragpipeline.Deps{DB: h.svc.db}, ragpipeline.Request{
			KBIDs: kbIDs, Question: masked, History: history, SystemPrompt: system, TopK: req.TopK, Memory: mem,
			GraphRAG: req.GraphRAG,
		}, func(text string) error {
			send("delta", gin.H{"text": text})
			return nil
		})
		doneCh <- result{ans, err}
	}()

	ticker := time.NewTicker(streamPing)
	defer ticker.Stop()

	var res result
loop:
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ping()
		case res = <-doneCh:
			break loop
		}
	}

	if res.err != nil {
		send("error", gin.H{"message": "answer failed"})
		return
	}
	ans := res.ans
	citJSON, _ := json.Marshal(ans.Citations)
	traceJSON := ""
	if ans.Trace != nil {
		if b, e := json.Marshal(ans.Trace); e == nil {
			traceJSON = string(b)
		}
	}
	msg, err := h.svc.appendMessage(pctx, conv.ID, RoleAssistant, ans.Content, string(citJSON), "", question, topCitationScore(ans.Citations), ragusage.Estimate(ans.Content), int(time.Since(start).Milliseconds()), traceJSON)
	if err != nil {
		send("citations", ans.Citations)
		send("error", gin.H{"message": "save failed"})
		return
	}
	model := ""
	if cfg, e := ragmodel.NewService(h.svc.db).LLMConfig(pctx); e == nil {
		model = cfg.Model
	}
	_ = ragusage.Record(pctx, h.svc.db, ragusage.Usage{
		Source:           "chat",
		Model:            model,
		PromptTokens:     int64(ragusage.Estimate(question)),
		CompletionTokens: int64(ragusage.Estimate(ans.Content)),
	})
	send("citations", ans.Citations)
	send("done", gin.H{"messageId": msg.ID.String(), "conversationId": conv.ID.String(), "mode": ans.Mode, "intent": ans.Intent, "confidence": ans.Confidence, "faithfulness": ans.Faithfulness, "rewritten": ans.Rewritten, "trace": ans.Trace})
}

// Feedback POST /ragchats/messages/:id/feedback
func (h *Handler) Feedback(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f FeedbackForm
	if !response.BindJSON(c, &f) {
		return
	}
	respond(c, nil, h.svc.SaveFeedback(c.Request.Context(), id, f))
}

// ---------- 工单 ----------

// CreateTicket POST /ragchats/conversations/:id/ticket
func (h *Handler) CreateTicket(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f TicketForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.CreateTicket(c.Request.Context(), id, f)
	respond(c, v, err)
}

// ListTickets GET /ragchats/tickets
func (h *Handler) ListTickets(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := TicketQuery{Status: strings.TrimSpace(c.Query("status")), Channel: strings.TrimSpace(c.Query("channel")), Keyword: strings.TrimSpace(c.Query("keyword")), Page: page, PageSize: size}
	list, total, err := h.svc.ListTickets(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// UpdateTicket PUT /ragchats/tickets/:id
func (h *Handler) UpdateTicket(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f TicketUpdateForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.UpdateTicket(c.Request.Context(), id, f)
	respond(c, v, err)
}

// ReplyTicket POST /ragchats/tickets/:id/reply —— 人工坐席回复会话（同时认领给自己并推进到 processing）。
func (h *Handler) ReplyTicket(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f TicketReplyForm
	if !response.BindJSON(c, &f) {
		return
	}
	var uid idgen.ID
	if cl := auth.ClaimsFrom(c); cl != nil {
		uid = cl.UserID
	}
	v, err := h.svc.ReplyTicket(c.Request.Context(), id, f.Content, uid)
	respond(c, v, err)
}

// ClaimTicket POST /ragchats/tickets/:id/claim —— 把工单认领给当前坐席。
func (h *Handler) ClaimTicket(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	cl := auth.ClaimsFrom(c)
	if cl == nil || cl.UserID == 0 {
		response.Fail(c, response.Unauthorized("error.unauthorized"))
		return
	}
	v, err := h.svc.ClaimTicket(c.Request.Context(), id, cl.UserID)
	respond(c, v, err)
}

// ListTicketNotes GET /ragchats/tickets/:id/notes —— 工单内部备注列表（私密备注只返回自己的）。
func (h *Handler) ListTicketNotes(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var uid idgen.ID
	if cl := auth.ClaimsFrom(c); cl != nil {
		uid = cl.UserID
	}
	list, err := h.svc.ListTicketNotes(c.Request.Context(), id, uid)
	respond(c, list, err)
}

// MentionCandidates GET /ragchats/mention-candidates?keyword=&limit= —— @ 补全候选（只回用户名/昵称）。
func (h *Handler) MentionCandidates(c *gin.Context) {
	var uid idgen.ID
	if cl := auth.ClaimsFrom(c); cl != nil {
		uid = cl.UserID
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(c.Query("limit")))
	list, err := h.svc.MentionCandidates(c.Request.Context(), c.Query("keyword"), uid, limit)
	respond(c, list, err)
}

// AddTicketNote POST /ragchats/tickets/:id/notes —— 新增一条内部备注（作者取当前坐席）。
func (h *Handler) AddTicketNote(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f TicketNoteForm
	if !response.BindJSON(c, &f) {
		return
	}
	var uid idgen.ID
	var uname string
	if cl := auth.ClaimsFrom(c); cl != nil {
		uid, uname = cl.UserID, cl.Username
	}
	v, err := h.svc.AddTicketNote(c.Request.Context(), id, uid, uname, f.Content, f.Visibility)
	respond(c, v, err)
}

// ScanSLA POST /ragchats/sla/scan —— 立即扫一遍本租户的超时未响应工单并催办（定时扫描之外的运维入口）。
func (h *Handler) ScanSLA(c *gin.Context) {
	scanned, notified, err := h.svc.ScanSLA(c.Request.Context())
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"scanned": scanned, "notified": notified})
}

// ResendTicket POST /ragchats/tickets/:id/resend —— 重发该工单最近一次失败的外发（渠道工单）。
func (h *Handler) ResendTicket(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	v, err := h.svc.ResendTicketReply(c.Request.Context(), id)
	respond(c, v, err)
}

// DeleteTicketNote DELETE /ragchats/tickets/:id/notes/:noteId —— 删除一条内部备注。
func (h *Handler) DeleteTicketNote(c *gin.Context) {
	nid, err := idgen.Parse(c.Param("noteId"))
	if err != nil || nid == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	var uid idgen.ID
	if cl := auth.ClaimsFrom(c); cl != nil {
		uid = cl.UserID
	}
	respond(c, nil, h.svc.DeleteTicketNote(c.Request.Context(), nid, uid))
}

// ---------- 提示词模板 ----------

// ListPrompts GET /ragchats/prompts
func (h *Handler) ListPrompts(c *gin.Context) {
	list, err := h.svc.ListPrompts(c.Request.Context())
	respond(c, list, err)
}

func (h *Handler) savePrompt(c *gin.Context, id idgen.ID) {
	var f PromptForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SavePrompt(c.Request.Context(), id, f)
	respond(c, v, err)
}

// CreatePrompt POST /ragchats/prompts
func (h *Handler) CreatePrompt(c *gin.Context) { h.savePrompt(c, 0) }

// UpdatePrompt PUT /ragchats/prompts/:id
func (h *Handler) UpdatePrompt(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.savePrompt(c, id)
	}
}

// DeletePrompt DELETE /ragchats/prompts/:id
func (h *Handler) DeletePrompt(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeletePrompts(c.Request.Context(), []idgen.ID{id}))
	}
}

// topCitationScore 返回回答引用的最高检索分（无引用时为 0），供知识缺口分析判断「低分 / 未命中」。
func topCitationScore(citations []ragpipeline.Citation) float64 {
	var top float64
	for _, c := range citations {
		if c.Score > top {
			top = c.Score
		}
	}
	return top
}
