package ragorch

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"nextrag--git/core"
	"nextrag--git/core/middleware"
	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// registerTriggerRoutes 注册触发器路由：管理接口在受保护组 r，Webhook 入站注册到 d.Public（匿名，需密钥）。
func registerTriggerRoutes(r *gin.RouterGroup, d *core.Deps, h *Handler) {
	r.GET("/ragorches/triggers", core.Perm("ragorch:list"), h.ListTriggers)
	r.POST("/ragorches/triggers", core.Perm("ragorch:edit"), audit("create"), h.CreateTrigger)
	r.PUT("/ragorches/triggers/:id", core.Perm("ragorch:edit"), audit("update"), h.UpdateTrigger)
	r.DELETE("/ragorches/triggers/:id", core.Perm("ragorch:delete"), audit("delete"), h.DeleteTrigger)
	r.POST("/ragorches/triggers/:id/fire", core.Perm("ragorch:edit"), audit("run"), h.FireTrigger)
	r.GET("/ragorches/triggers/:id/logs", core.Perm("ragorch:list"), h.ListTriggerLogs)
	d.Public.POST("/ragorches/triggers/:id/hook",
		middleware.RateLimit(d.Cache, d.Log, "ragorch_hook", middleware.ByIP(), 120, time.Minute), h.TriggerHook)
}

// ListTriggers GET /ragorches/triggers
func (h *Handler) ListTriggers(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := TriggerQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Kind:     strings.TrimSpace(c.Query("kind")),
		Page:     page,
		PageSize: size,
	}
	list, total, err := h.svc.ListTriggers(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// CreateTrigger POST /ragorches/triggers
func (h *Handler) CreateTrigger(c *gin.Context) { h.saveTrigger(c, 0) }

// UpdateTrigger PUT /ragorches/triggers/:id
func (h *Handler) UpdateTrigger(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.saveTrigger(c, id)
	}
}

func (h *Handler) saveTrigger(c *gin.Context, id idgen.ID) {
	var f TriggerForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveTrigger(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteTrigger DELETE /ragorches/triggers/:id
func (h *Handler) DeleteTrigger(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteTrigger(c.Request.Context(), id))
	}
}

// FireTrigger POST /ragorches/triggers/:id/fire
func (h *Handler) FireTrigger(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f TriggerFireForm
	_ = c.ShouldBindJSON(&f)
	v, err := h.svc.FireTrigger(c.Request.Context(), id, f.Question)
	respond(c, v, err)
}

// ListTriggerLogs GET /ragorches/triggers/:id/logs
func (h *Handler) ListTriggerLogs(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	page, size := response.ParsePage(c)
	list, total, err := h.svc.ListTriggerLogs(c.Request.Context(), id, page, size)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// TriggerHook POST /ragorches/triggers/:id/hook（匿名，需密钥）
func (h *Handler) TriggerHook(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	secret := strings.TrimSpace(c.GetHeader("X-Rag-Trigger-Secret"))
	if secret == "" {
		secret = strings.TrimSpace(c.Query("secret"))
	}
	var f TriggerFireForm
	_ = c.ShouldBindJSON(&f)
	v, err := h.svc.TriggerHook(c.Request.Context(), id, secret, f.Question)
	respond(c, v, err)
}
