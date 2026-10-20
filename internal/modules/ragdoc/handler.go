package ragdoc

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

// List GET /ragdocs
func (h *Handler) List(c *gin.Context) {
	page, size := response.ParsePage(c)
	var kbID idgen.ID
	if v := strings.TrimSpace(c.Query("kbId")); v != "" {
		if id, err := idgen.Parse(v); err == nil {
			kbID = id
		}
	}
	q := ListQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		KBID:     kbID,
		Status:   strings.TrimSpace(c.Query("status")),
		Page:     page,
		PageSize: size,
	}
	switch strings.ToLower(strings.TrimSpace(c.Query("expired"))) {
	case "true":
		expired := true
		q.Expired = &expired
	case "false":
		fresh := false
		q.Expired = &fresh
	}
	list, total, err := h.svc.List(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// Get GET /ragdocs/:id
func (h *Handler) Get(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.Get(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// Create POST /ragdocs
func (h *Handler) Create(c *gin.Context) {
	var f Form
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.Save(c.Request.Context(), 0, f)
	respond(c, v, err)
}

// Update PUT /ragdocs/:id
func (h *Handler) Update(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f Form
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.Save(c.Request.Context(), id, f)
	respond(c, v, err)
}

// Refresh POST /ragdocs/:id/refresh
func (h *Handler) Refresh(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.Refresh(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// Chunks GET /ragdocs/:id/chunks
func (h *Handler) Chunks(c *gin.Context) {
	if id, ok := paramID(c); ok {
		chunks, err := h.svc.ListChunks(c.Request.Context(), id)
		respond(c, chunks, err)
	}
}

// Delete DELETE /ragdocs/:id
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

// DeleteBatch DELETE /ragdocs?ids=1,2,3
func (h *Handler) DeleteBatch(c *gin.Context) {
	ids, ok := parseIDs(strings.Split(c.Query("ids"), ","))
	if !ok || len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.Delete(c.Request.Context(), ids))
}
