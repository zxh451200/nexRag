package ragorch

import (
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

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

// List GET /ragorches/workflows
func (h *Handler) List(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := ListQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Status:   strings.TrimSpace(c.Query("status")),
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

// Get GET /ragorches/workflows/:id
func (h *Handler) Get(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.Get(c.Request.Context(), id)
		respond(c, v, err)
	}
}

func (h *Handler) save(c *gin.Context, id idgen.ID) {
	var f WorkflowForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.Save(c.Request.Context(), id, f)
	respond(c, v, err)
}

// Create POST /ragorches/workflows
func (h *Handler) Create(c *gin.Context) { h.save(c, 0) }

// Update PUT /ragorches/workflows/:id
func (h *Handler) Update(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.save(c, id)
	}
}

// Validate POST /ragorches/workflows/:id/validate
func (h *Handler) Validate(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.Validate(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// Run POST /ragorches/workflows/:id/run
func (h *Handler) Run(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f RunForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.Run(c.Request.Context(), id, f)
	respond(c, v, err)
}

// Runs GET /ragorches/workflows/:id/runs
func (h *Handler) Runs(c *gin.Context) {
	if id, ok := paramID(c); ok {
		page, size := response.ParsePage(c)
		list, total, err := h.svc.Runs(c.Request.Context(), id, page, size)
		if err != nil {
			response.Fail(c, err)
			return
		}
		response.Page(c, list, total, page, size)
	}
}

// RunDetail GET /ragorches/runs/:id
func (h *Handler) RunDetail(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.RunDetail(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// Delete DELETE /ragorches/workflows/:id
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

// DeleteBatch DELETE /ragorches/workflows?ids=1,2,3
func (h *Handler) DeleteBatch(c *gin.Context) {
	ids, ok := parseIDs(strings.Split(c.Query("ids"), ","))
	if !ok || len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.Delete(c.Request.Context(), ids))
}
