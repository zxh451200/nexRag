package ragapp

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// Handler 是 HTTP 层：管理接口（需登录）+ 公开页 / 挂件 / 公开问答（匿名）。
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

// baseURL 返回站点根地址（协议 + 主机），用于拼公开页 / 嵌入代码的绝对链接。
func baseURL(c *gin.Context) string {
	scheme := "http"
	if p := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); p != "" {
		scheme = p
	} else if c.Request.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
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

// --- 应用 ---

// List GET /ragapps
func (h *Handler) List(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := ListQuery{Keyword: strings.TrimSpace(c.Query("keyword")), Mode: strings.TrimSpace(c.Query("mode")), Page: page, PageSize: size}
	if v := strings.TrimSpace(c.Query("enabled")); v != "" {
		b := v == "true" || v == "1"
		q.Enabled = &b
	}
	list, total, err := h.svc.List(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// Get GET /ragapps/:id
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

// Create POST /ragapps
func (h *Handler) Create(c *gin.Context) { h.save(c, 0) }

// Update PUT /ragapps/:id
func (h *Handler) Update(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.save(c, id)
	}
}

// Delete DELETE /ragapps/:id
func (h *Handler) Delete(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.Delete(c.Request.Context(), []idgen.ID{id}))
	}
}

// DeleteBatch DELETE /ragapps?ids=1,2,3
func (h *Handler) DeleteBatch(c *gin.Context) {
	ids, ok := parseIDs(strings.Split(c.Query("ids"), ","))
	if !ok || len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.Delete(c.Request.Context(), ids))
}

// --- 发布 ---

// Publish POST /ragapps/:id/publish（body 可空）
func (h *Handler) Publish(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f PublishForm
	if c.Request.ContentLength > 0 {
		if !response.BindJSON(c, &f) {
			return
		}
	}
	v, err := h.svc.Publish(c.Request.Context(), id, f.Channel, f.ExpireAt, baseURL(c))
	respond(c, v, err)
}

// ListPublishes GET /ragapps/:id/publishes
func (h *Handler) ListPublishes(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.ListPublishes(c.Request.Context(), id, baseURL(c))
		respond(c, v, err)
	}
}

// Unpublish DELETE /ragapps/publishes/:id
func (h *Handler) Unpublish(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.Unpublish(c.Request.Context(), id))
	}
}

// --- 合规档案 ---

// ListCompliance GET /ragapps/compliance
func (h *Handler) ListCompliance(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := ComplianceQuery{Keyword: strings.TrimSpace(c.Query("keyword")), Page: page, PageSize: size}
	if v := strings.TrimSpace(c.Query("enabled")); v != "" {
		b := v == "true" || v == "1"
		q.Enabled = &b
	}
	list, total, err := h.svc.ListCompliance(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// GetCompliance GET /ragapps/compliance/:id
func (h *Handler) GetCompliance(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetCompliance(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// CreateCompliance POST /ragapps/compliance
func (h *Handler) CreateCompliance(c *gin.Context) { h.saveCompliance(c, 0) }

// UpdateCompliance PUT /ragapps/compliance/:id
func (h *Handler) UpdateCompliance(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.saveCompliance(c, id)
	}
}

func (h *Handler) saveCompliance(c *gin.Context, id idgen.ID) {
	var f ComplianceForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveCompliance(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteCompliance DELETE /ragapps/compliance/:id
func (h *Handler) DeleteCompliance(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteCompliance(c.Request.Context(), []idgen.ID{id}))
	}
}

// --- 灰度实验 ---

// ListABTests GET /ragapps/ab-tests
func (h *Handler) ListABTests(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := ABTestQuery{Keyword: strings.TrimSpace(c.Query("keyword")), Status: strings.TrimSpace(c.Query("status")), Page: page, PageSize: size}
	if v := strings.TrimSpace(c.Query("appId")); v != "" {
		if id, err := idgen.Parse(v); err == nil {
			q.AppID = id
		}
	}
	list, total, err := h.svc.ListABTests(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// GetABTest GET /ragapps/ab-tests/:id
func (h *Handler) GetABTest(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetABTest(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// CreateABTest POST /ragapps/ab-tests
func (h *Handler) CreateABTest(c *gin.Context) { h.saveABTest(c, 0) }

// UpdateABTest PUT /ragapps/ab-tests/:id
func (h *Handler) UpdateABTest(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.saveABTest(c, id)
	}
}

func (h *Handler) saveABTest(c *gin.Context, id idgen.ID) {
	var f ABTestForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveABTest(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteABTest DELETE /ragapps/ab-tests/:id
func (h *Handler) DeleteABTest(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteABTest(c.Request.Context(), []idgen.ID{id}))
	}
}

// --- 公开接口（匿名）---

// PublicPage GET /ragapps/public/:token：校验 token 后返回自包含原生 HTML 对话页。
func (h *Handler) PublicPage(c *gin.Context) {
	tctx, app, pub, err := h.svc.ResolvePublic(c.Request.Context(), c.Param("token"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	h.svc.IncrementVisit(tctx, pub.ID)
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(publicHTML(app)))
}

// WidgetJS GET /ragapps/public/widget.js：返回可嵌入任意站点的挂件脚本。
func (h *Handler) WidgetJS(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=300")
	c.Data(http.StatusOK, "application/javascript; charset=utf-8", []byte(widgetJS()))
}

// PublicAsk POST /ragapps/public/:token/ask：默认 JSON，?stream=1 走 SSE。
func (h *Handler) PublicAsk(c *gin.Context) {
	token := c.Param("token")
	var f AskForm
	if !response.BindJSON(c, &f) {
		return
	}
	if c.Query("stream") == "1" {
		h.askStream(c, token, f.Question)
		return
	}
	res, err := h.svc.AskPublic(c.Request.Context(), token, f.Question)
	respond(c, res, err)
}

func (h *Handler) askStream(c *gin.Context, token, question string) {
	// 先校验 token：非法时用标准 JSON 回应，避免 SSE 头之后才发现。
	if _, _, _, err := h.svc.ResolvePublic(c.Request.Context(), token); err != nil {
		response.Fail(c, err)
		return
	}
	w := c.Writer
	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
	hdr.Set("Cache-Control", "no-cache")
	hdr.Set("Connection", "keep-alive")
	hdr.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	w.Flush()

	write := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = w.Write([]byte("data: "))
		_, _ = w.Write(b)
		_, _ = w.Write([]byte("\n\n"))
		w.Flush()
	}
	res, err := h.svc.AskPublicStream(c.Request.Context(), token, question, func(delta string) error {
		write(gin.H{"delta": delta})
		return nil
	})
	if err != nil {
		write(gin.H{"error": err.Error()})
		return
	}
	write(gin.H{"done": true, "answer": res.Answer, "citations": res.Citations, "aiLabel": res.AILabel, "mode": res.Mode, "variant": res.Variant})
}

// --- 场景模板（三步向导）---

// ListTemplates GET /ragapps/templates
func (h *Handler) ListTemplates(c *gin.Context) {
	response.OK(c, h.svc.ListTemplates())
}

// ApplyTemplate POST /ragapps/templates/:key/apply（body 可空：{kbId?, kbName?, appName?, publish?}）
func (h *Handler) ApplyTemplate(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	var f TemplateApplyForm
	if c.Request.ContentLength > 0 {
		if !response.BindJSON(c, &f) {
			return
		}
	}
	v, err := h.svc.ApplyTemplate(c.Request.Context(), key, f, baseURL(c))
	respond(c, v, err)
}
