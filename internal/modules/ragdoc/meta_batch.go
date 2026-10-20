package ragdoc

import (
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// 集合级批量删除：一次请求删多个，避免前端逐条 DELETE。

func idsFromQuery(c *gin.Context) ([]idgen.ID, bool) {
	ids, ok := parseIDs(strings.Split(c.Query("ids"), ","))
	if !ok || len(ids) == 0 {
		return nil, false
	}
	return ids, true
}

// DeleteQAPairsBatch DELETE /ragdocs/qa-pairs?ids=1,2
func (h *Handler) DeleteQAPairsBatch(c *gin.Context) {
	ids, ok := idsFromQuery(c)
	if !ok {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteQAPairs(c.Request.Context(), ids))
}

// DeleteAnnotationsBatch DELETE /ragdocs/annotations?ids=1,2
func (h *Handler) DeleteAnnotationsBatch(c *gin.Context) {
	ids, ok := idsFromQuery(c)
	if !ok {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteAnnotations(c.Request.Context(), ids))
}

// DeleteSyncSourcesBatch DELETE /ragdocs/sync-sources?ids=1,2
func (h *Handler) DeleteSyncSourcesBatch(c *gin.Context) {
	ids, ok := idsFromQuery(c)
	if !ok {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteSyncSources(c.Request.Context(), ids))
}
