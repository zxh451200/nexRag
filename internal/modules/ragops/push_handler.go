package ragops

import (
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// ---- 主动推送订阅 ----

func pushQuery(c *gin.Context) ListQuery {
	page, size := response.ParsePage(c)
	return ListQuery{Keyword: strings.TrimSpace(c.Query("keyword")), Page: page, PageSize: size}
}

// ListPushSubscriptions GET /ragops/push-subscriptions
func (h *Handler) ListPushSubscriptions(c *gin.Context) {
	q := pushQuery(c)
	list, total, err := h.svc.ListPushSubscriptions(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// CreatePushSubscription POST /ragops/push-subscriptions
func (h *Handler) CreatePushSubscription(c *gin.Context) { h.savePushSubscription(c, 0) }

// UpdatePushSubscription PUT /ragops/push-subscriptions/:id
func (h *Handler) UpdatePushSubscription(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.savePushSubscription(c, id)
	}
}

func (h *Handler) savePushSubscription(c *gin.Context, id idgen.ID) {
	var f PushSubscriptionForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SavePushSubscription(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeletePushSubscription DELETE /ragops/push-subscriptions/:id
func (h *Handler) DeletePushSubscription(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeletePushSubscriptions(c.Request.Context(), []idgen.ID{id}))
	}
}

// DeletePushSubscriptionsBatch DELETE /ragops/push-subscriptions?ids=1,2
func (h *Handler) DeletePushSubscriptionsBatch(c *gin.Context) {
	ids := parseIDs(strings.Split(c.Query("ids"), ","))
	if len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeletePushSubscriptions(c.Request.Context(), ids))
}

// TestPushSubscription POST /ragops/push-subscriptions/:id/test
func (h *Handler) TestPushSubscription(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.TestPushSubscription(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// DispatchPush POST /ragops/push/dispatch —— 手动触发某应用下匹配事件的订阅投递。
func (h *Handler) DispatchPush(c *gin.Context) {
	var f PushDispatchForm
	if !response.BindJSON(c, &f) {
		return
	}
	ev := strings.ToLower(strings.TrimSpace(f.Event))
	if !pushEvents[ev] {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	appID := idgen.ID(0)
	if s := strings.TrimSpace(f.AppID); s != "" {
		id, err := idgen.Parse(s)
		if err != nil {
			response.Fail(c, response.BadRequest("error.bad_request"))
			return
		}
		appID = id
	}
	res, err := h.svc.Dispatch(c.Request.Context(), appID, ev, strings.TrimSpace(f.Text))
	respond(c, res, err)
}
