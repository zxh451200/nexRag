package ragkb

import (
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// Handler 是 HTTP 层。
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

// List GET /ragkbs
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

// Get GET /ragkbs/:id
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

// Create POST /ragkbs
func (h *Handler) Create(c *gin.Context) { h.save(c, 0) }

// Update PUT /ragkbs/:id
func (h *Handler) Update(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.save(c, id)
	}
}

// Sync POST /ragkbs/:id/sync
func (h *Handler) Sync(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.Sync(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// Retrieve POST /ragkbs/:id/retrieve
func (h *Handler) Retrieve(c *gin.Context) {
	if id, ok := paramID(c); !ok {
		return
	} else {
		var f RetrieveForm
		if !response.BindJSON(c, &f) {
			return
		}
		chunks, err := h.svc.Retrieve(c.Request.Context(), id, f)
		respond(c, chunks, err)
	}
}

// Delete DELETE /ragkbs/:id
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

// DeleteBatch DELETE /ragkbs?ids=1,2,3
func (h *Handler) DeleteBatch(c *gin.Context) {
	ids, ok := parseIDs(strings.Split(c.Query("ids"), ","))
	if !ok || len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.Delete(c.Request.Context(), ids))
}
