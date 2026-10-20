package ragdoc

import (
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// queryID 解析查询参数里的雪花 ID；空或非法返回 0。
func queryID(c *gin.Context, key string) idgen.ID {
	v := strings.TrimSpace(c.Query(key))
	if v == "" {
		return 0
	}
	id, err := idgen.Parse(v)
	if err != nil {
		return 0
	}
	return id
}

// ---------- 文档标签 ----------

// ListTags GET /ragdocs/:id/tags
func (h *Handler) ListTags(c *gin.Context) {
	if id, ok := paramID(c); ok {
		tags, err := h.svc.ListTags(c.Request.Context(), id)
		respond(c, tags, err)
	}
}

// AddTag POST /ragdocs/:id/tags
func (h *Handler) AddTag(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f TagForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.AddTag(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteTag DELETE /ragdocs/:id/tags?tag=
func (h *Handler) DeleteTag(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	respond(c, nil, h.svc.DeleteTag(c.Request.Context(), id, c.Query("tag")))
}

// ---------- QA 对 ----------

// ListQAPairs GET /ragdocs/qa-pairs
func (h *Handler) ListQAPairs(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := QAPairListQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		KBID:     queryID(c, "kbId"),
		Page:     page,
		PageSize: size,
	}
	list, total, err := h.svc.ListQAPairs(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// CreateQAPair POST /ragdocs/qa-pairs
func (h *Handler) CreateQAPair(c *gin.Context) {
	var f QAPairForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveQAPair(c.Request.Context(), 0, f)
	respond(c, v, err)
}

// UpdateQAPair PUT /ragdocs/qa-pairs/:id
func (h *Handler) UpdateQAPair(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f QAPairForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveQAPair(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteQAPair DELETE /ragdocs/qa-pairs/:id
func (h *Handler) DeleteQAPair(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteQAPairs(c.Request.Context(), []idgen.ID{id}))
	}
}

// ---------- 标注 ----------

// ListAnnotations GET /ragdocs/annotations
func (h *Handler) ListAnnotations(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := AnnotationListQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Status:   strings.TrimSpace(c.Query("status")),
		Page:     page,
		PageSize: size,
	}
	list, total, err := h.svc.ListAnnotations(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// CreateAnnotation POST /ragdocs/annotations
func (h *Handler) CreateAnnotation(c *gin.Context) {
	var f AnnotationForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveAnnotation(c.Request.Context(), 0, f)
	respond(c, v, err)
}

// UpdateAnnotation PUT /ragdocs/annotations/:id
func (h *Handler) UpdateAnnotation(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f AnnotationForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveAnnotation(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteAnnotation DELETE /ragdocs/annotations/:id
func (h *Handler) DeleteAnnotation(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteAnnotations(c.Request.Context(), []idgen.ID{id}))
	}
}

// ---------- 数据源 ----------

// ListSyncSources GET /ragdocs/sync-sources
func (h *Handler) ListSyncSources(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := SyncSourceListQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		KBID:     queryID(c, "kbId"),
		Page:     page,
		PageSize: size,
	}
	list, total, err := h.svc.ListSyncSources(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// CreateSyncSource POST /ragdocs/sync-sources
func (h *Handler) CreateSyncSource(c *gin.Context) {
	var f SyncSourceForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveSyncSource(c.Request.Context(), 0, f)
	respond(c, v, err)
}

// UpdateSyncSource PUT /ragdocs/sync-sources/:id
func (h *Handler) UpdateSyncSource(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f SyncSourceForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveSyncSource(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteSyncSource DELETE /ragdocs/sync-sources/:id
func (h *Handler) DeleteSyncSource(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteSyncSources(c.Request.Context(), []idgen.ID{id}))
	}
}

// RunSyncSource POST /ragdocs/sync-sources/:id/run
func (h *Handler) RunSyncSource(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.RunSyncSource(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// ---------- 自动标签 ----------

// AutoTag POST /ragdocs/:id/auto-tag：对单个文档做启发式自动打标签，返回本次新增的标签。
func (h *Handler) AutoTag(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	added, err := h.svc.AutoTag(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	if added == nil {
		added = []string{}
	}
	response.OK(c, AutoTagView{Added: added})
}

// AutoTagBatch POST /ragdocs/auto-tag：批量自动打标签（{ids:[...]}，上限 50）。
// 单个文档失败只跳过、不影响其它文档。
func (h *Handler) AutoTagBatch(c *gin.Context) {
	var f AutoTagBatchForm
	if !response.BindJSON(c, &f) {
		return
	}
	ids, ok := parseIDs(f.IDs)
	if !ok {
		response.Fail(c, response.BadRequest("error.bad_request").WithMsg("invalid ids"))
		return
	}
	ids = batchIDs(ids, autoTagBatchMax)
	if len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request").WithMsg("ids is required"))
		return
	}
	result := make(map[string][]string, len(ids))
	total := 0
	for _, id := range ids {
		added, err := h.svc.AutoTag(c.Request.Context(), id)
		if err != nil {
			continue
		}
		if added == nil {
			added = []string{}
		}
		result[id.String()] = added
		total += len(added)
	}
	response.OK(c, AutoTagBatchView{Total: total, Added: result})
}
