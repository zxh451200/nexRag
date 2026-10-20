package ragvoice

import (
	"io"
	"net/http"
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

// List GET /ragvoices/profiles
func (h *Handler) List(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := ListQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Kind:     strings.TrimSpace(c.Query("kind")),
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

// Get GET /ragvoices/profiles/:id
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

// Create POST /ragvoices/profiles
func (h *Handler) Create(c *gin.Context) { h.save(c, 0) }

// Update PUT /ragvoices/profiles/:id
func (h *Handler) Update(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.save(c, id)
	}
}

// Delete DELETE /ragvoices/profiles/:id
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

// DeleteBatch DELETE /ragvoices/profiles?ids=1,2,3
func (h *Handler) DeleteBatch(c *gin.Context) {
	ids, ok := parseIDs(strings.Split(c.Query("ids"), ","))
	if !ok || len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.Delete(c.Request.Context(), ids))
}

// Transcribe POST /ragvoices/transcribe（multipart：file）
func (h *Handler) Transcribe(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, response.BadRequest("error.bad_request").WithMsg("missing multipart field 'file'"))
		return
	}
	f, err := file.Open()
	if err != nil {
		response.Fail(c, response.BadRequest("error.bad_request").WithMsg("cannot open uploaded file"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAudioBytes+1))
	if err != nil || len(data) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request").WithMsg("empty audio file"))
		return
	}
	res, err := h.svc.Transcribe(c.Request.Context(), file.Filename, file.Header.Get("Content-Type"), data)
	respond(c, res, err)
}

// Speech POST /ragvoices/speech（JSON {text, voice?}）→ audio/mpeg
func (h *Handler) Speech(c *gin.Context) {
	var f SpeechForm
	if !response.BindJSON(c, &f) {
		return
	}
	audio, err := h.svc.Speech(c.Request.Context(), f.Text, f.Voice)
	if err != nil {
		response.Fail(c, err)
		return
	}
	c.Data(http.StatusOK, "audio/mpeg", audio)
}
