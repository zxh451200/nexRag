package ragagent

import (
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// Handler 是 HTTP 层。
type Handler struct{ svc *Service }

// NewHandler 创建 Handler。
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

func query(c *gin.Context) ListQuery {
	page, size := response.ParsePage(c)
	return ListQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Type:     strings.TrimSpace(c.Query("type")),
		Enabled:  strings.TrimSpace(c.Query("enabled")),
		Page:     page,
		PageSize: size,
	}
}

// ListAgents GET /ragagents
func (h *Handler) ListAgents(c *gin.Context) {
	q := query(c)
	list, total, err := h.svc.ListAgents(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// GetAgent GET /ragagents/:id
func (h *Handler) GetAgent(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetAgent(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// CreateAgent POST /ragagents
func (h *Handler) CreateAgent(c *gin.Context) { h.saveAgent(c, 0) }

// UpdateAgent PUT /ragagents/:id
func (h *Handler) UpdateAgent(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.saveAgent(c, id)
	}
}

func (h *Handler) saveAgent(c *gin.Context, id idgen.ID) {
	var f AgentForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveAgent(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteAgent DELETE /ragagents/:id
func (h *Handler) DeleteAgent(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteAgents(c.Request.Context(), []idgen.ID{id}))
	}
}

// DeleteAgentsBatch DELETE /ragagents?ids=1,2
func (h *Handler) DeleteAgentsBatch(c *gin.Context) {
	ids := parseIDs(strings.Split(c.Query("ids"), ","))
	if len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteAgents(c.Request.Context(), ids))
}

// RunAgent POST /ragagents/:id/run
func (h *Handler) RunAgent(c *gin.Context) {
	if id, ok := paramID(c); ok {
		var in RunInput
		if c.Request != nil && c.Request.ContentLength > 0 {
			_ = c.ShouldBindJSON(&in)
		}
		v, err := h.svc.RunAgent(c.Request.Context(), id, strings.TrimSpace(in.Input))
		respond(c, v, err)
	}
}

// ListTools GET /ragagents/tools
func (h *Handler) ListTools(c *gin.Context) {
	q := query(c)
	list, total, err := h.svc.ListTools(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// GetTool GET /ragagents/tools/:id
func (h *Handler) GetTool(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetTool(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// CreateTool POST /ragagents/tools
func (h *Handler) CreateTool(c *gin.Context) { h.saveTool(c, 0) }

// UpdateTool PUT /ragagents/tools/:id
func (h *Handler) UpdateTool(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.saveTool(c, id)
	}
}

func (h *Handler) saveTool(c *gin.Context, id idgen.ID) {
	var f ToolForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveTool(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteTool DELETE /ragagents/tools/:id
func (h *Handler) DeleteTool(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteTools(c.Request.Context(), []idgen.ID{id}))
	}
}

// TestTool POST /ragagents/tools/:id/test
func (h *Handler) TestTool(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.TestTool(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// ListToolMarket GET /ragagents/tool-market
func (h *Handler) ListToolMarket(c *gin.Context) {
	v, err := h.svc.ListToolMarket(c.Request.Context())
	respond(c, v, err)
}

// InstallToolMarket POST /ragagents/tool-market/:key/install
func (h *Handler) InstallToolMarket(c *gin.Context) {
	v, err := h.svc.InstallToolMarket(c.Request.Context(), strings.TrimSpace(c.Param("key")))
	respond(c, v, err)
}
