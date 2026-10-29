package ragchannel

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// Handler 是 HTTP 层，只做参数解析和响应（回调方法见 callback.go）。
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

func paramBindingID(c *gin.Context) (idgen.ID, bool) {
	id, err := idgen.Parse(c.Param("bindingId"))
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

// List GET /ragchannels
func (h *Handler) List(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := ListQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Provider: strings.TrimSpace(c.Query("provider")),
		Page:     page,
		PageSize: size,
	}
	list, total, err := h.svc.List(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// Get GET /ragchannels/:id
func (h *Handler) Get(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.Get(c.Request.Context(), id)
		respond(c, v, err)
	}
}

func (h *Handler) save(c *gin.Context, id idgen.ID) {
	var f Form
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.Save(c.Request.Context(), id, f)
	respond(c, v, err)
}

// Create POST /ragchannels
func (h *Handler) Create(c *gin.Context) { h.save(c, 0) }

// Update PUT /ragchannels/:id
func (h *Handler) Update(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.save(c, id)
	}
}

// Delete DELETE /ragchannels/:id
func (h *Handler) Delete(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.Delete(c.Request.Context(), []idgen.ID{id}))
	}
}

func parseIDs(list []string) ([]idgen.ID, bool) {
	var ids []idgen.ID
	for _, s := range list {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		id, err := idgen.Parse(s)
		if err != nil {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

// DeleteBatch DELETE /ragchannels?ids=1,2,3
func (h *Handler) DeleteBatch(c *gin.Context) {
	ids, ok := parseIDs(strings.Split(c.Query("ids"), ","))
	if !ok || len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.Delete(c.Request.Context(), ids))
}

// ListBindings GET /ragchannels/:id/bindings
func (h *Handler) ListBindings(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	list, err := h.svc.ListBindings(c.Request.Context(), id)
	respond(c, list, err)
}

// CreateBinding POST /ragchannels/:id/bindings
func (h *Handler) CreateBinding(c *gin.Context) { h.saveBinding(c, 0) }

// UpdateBinding PUT /ragchannels/:id/bindings/:bindingId
func (h *Handler) UpdateBinding(c *gin.Context) {
	if id, ok := paramBindingID(c); ok {
		h.saveBinding(c, id)
	}
}

func (h *Handler) saveBinding(c *gin.Context, bindingID idgen.ID) {
	channelID, ok := paramID(c)
	if !ok {
		return
	}
	var f BindingForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveBinding(c.Request.Context(), channelID, bindingID, f)
	respond(c, v, err)
}

// DeleteBinding DELETE /ragchannels/:id/bindings/:bindingId
func (h *Handler) DeleteBinding(c *gin.Context) {
	channelID, ok := paramID(c)
	if !ok {
		return
	}
	bindingID, ok := paramBindingID(c)
	if !ok {
		return
	}
	respond(c, nil, h.svc.DeleteBinding(c.Request.Context(), channelID, bindingID))
}

// MessageMedia GET /ragchannels/:id/messages/:messageId/media —— 下载某条入站媒体的原始字节。
// 媒体字节存在对象存储里（渠道记录按租户加载），未落盘的历史消息返回 404 并说明原因。
func (h *Handler) MessageMedia(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	mid, err := idgen.Parse(c.Param("messageId"))
	if err != nil || mid == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	ch, err := h.svc.get(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	data, name, contentType, err := h.svc.MediaBytes(c.Request.Context(), ch, mid)
	if err != nil {
		response.Fail(c, response.NotFound("error.not_found").WithMsg(err.Error()))
		return
	}
	c.Header("Content-Disposition", "attachment; filename=\""+name+"\"")
	c.Data(http.StatusOK, contentType, data)
}

// ListMessages GET /ragchannels/:id/messages
func (h *Handler) ListMessages(c *gin.Context) {
	page, size := response.ParsePage(c)
	var channelID idgen.ID
	if id, ok := paramID(c); ok {
		channelID = id
	}
	q := MessageQuery{
		ChannelID: channelID,
		Direction: strings.TrimSpace(c.Query("direction")),
		Page:      page,
		PageSize:  size,
	}
	list, total, err := h.svc.ListMessages(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// Send POST /ragchannels/:id/send —— 主动把文本发给渠道外部用户（需渠道已配置 appId / secret）。
func (h *Handler) Send(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f SendForm
	if !response.BindJSON(c, &f) {
		return
	}
	ch, err := h.svc.get(c.Request.Context(), id)
	if err != nil {
		respond(c, nil, err)
		return
	}
	to, text := strings.TrimSpace(f.To), strings.TrimSpace(f.Text)
	sendErr := h.svc.SendOutbound(c.Request.Context(), ch, to, text)
	status, reason := StatusReplied, ""
	if sendErr != nil {
		status, reason = StatusFailed, sendErr.Error()
	}
	h.svc.saveOut(c.Request.Context(), ch, to, text, "", status, reason)
	if sendErr != nil {
		respond(c, nil, response.BadRequest("error.bad_request").WithMsg(sendErr.Error()))
		return
	}
	respond(c, gin.H{"sent": true}, nil)
}

func paramUserID(c *gin.Context) (idgen.ID, bool) {
	id, err := idgen.Parse(c.Param("userId"))
	if err != nil || id == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return 0, false
	}
	return id, true
}

// ListUsers GET /ragchannels/:id/users
func (h *Handler) ListUsers(c *gin.Context) {
	channelID, ok := paramID(c)
	if !ok {
		return
	}
	page, size := response.ParsePage(c)
	q := UserQuery{
		ChannelID: channelID,
		Keyword:   strings.TrimSpace(c.Query("keyword")),
		Page:      page,
		PageSize:  size,
	}
	list, total, err := h.svc.ListUsers(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// GetUser GET /ragchannels/:id/users/:userId
func (h *Handler) GetUser(c *gin.Context) {
	channelID, ok := paramID(c)
	if !ok {
		return
	}
	userID, ok := paramUserID(c)
	if !ok {
		return
	}
	v, err := h.svc.GetUser(c.Request.Context(), channelID, userID)
	respond(c, v, err)
}

// UpdateUser PUT /ragchannels/:id/users/:userId —— 维护绑定（站内用户 / 昵称）。
func (h *Handler) UpdateUser(c *gin.Context) {
	channelID, ok := paramID(c)
	if !ok {
		return
	}
	userID, ok := paramUserID(c)
	if !ok {
		return
	}
	var f UserForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveUser(c.Request.Context(), channelID, userID, f)
	respond(c, v, err)
}

// DeleteUser DELETE /ragchannels/:id/users/:userId
func (h *Handler) DeleteUser(c *gin.Context) {
	channelID, ok := paramID(c)
	if !ok {
		return
	}
	userID, ok := paramUserID(c)
	if !ok {
		return
	}
	respond(c, nil, h.svc.DeleteUser(c.Request.Context(), channelID, userID))
}

// DeleteUsers DELETE /ragchannels/:id/users?ids=1,2,3
func (h *Handler) DeleteUsers(c *gin.Context) {
	channelID, ok := paramID(c)
	if !ok {
		return
	}
	ids, ok := parseIDs(strings.Split(c.Query("ids"), ","))
	if !ok || len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteUsers(c.Request.Context(), channelID, ids))
}
