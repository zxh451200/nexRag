package ragops

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/internal/modules/ragkb"
	"nextrag--git/internal/raggraph"
	"nextrag--git/pkg/idgen"
)

// GraphBuildForm 是建图请求体。
type GraphBuildForm struct {
	KBID string `json:"kbId" binding:"required"`
}

// GraphBuildView 是建图结果。
type GraphBuildView struct {
	KBID      string `json:"kbId"`
	Chunks    int    `json:"chunks"`
	Entities  int    `json:"entities"`
	Relations int    `json:"relations"`
	// Note 非空表示未在控制面建图（如知识库使用外部引擎，图谱由引擎侧管理）。
	Note string `json:"note,omitempty"`
}

// GraphEntityView 是图谱实体。
type GraphEntityView struct {
	ID       string `json:"id"`
	KBID     string `json:"kbId"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Mentions int    `json:"mentions"`
}

// GraphRelationView 是图谱关系。
type GraphRelationView struct {
	ID       string `json:"id"`
	KBID     string `json:"kbId"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	Relation string `json:"relation"`
	Weight   int    `json:"weight"`
}

// GraphStatsView 是图规模。
type GraphStatsView struct {
	KBID      string `json:"kbId"`
	Entities  int64  `json:"entities"`
	Relations int64  `json:"relations"`
}

const graphExternalNote = "该知识库由外部引擎（如 RAGFlow）解析，图谱在引擎侧管理，控制面不重复建图。"

// graphKBID 解析并校验 kbId（同时走知识库 ACL / 租户过滤）。
func (h *Handler) graphKBID(c *gin.Context) (idgen.ID, string, bool) {
	id, err := idgen.Parse(strings.TrimSpace(c.Query("kbId")))
	if err != nil || id == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return 0, "", false
	}
	ds, err := ragkb.NewService(h.svc.db).EngineDatasetID(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return 0, "", false
	}
	return id, ds, true
}

// GraphBuild POST /ragops/graph/build
func (h *Handler) GraphBuild(c *gin.Context) {
	var f GraphBuildForm
	if err := c.ShouldBindJSON(&f); err != nil {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	kbID, err := idgen.Parse(strings.TrimSpace(f.KBID))
	if err != nil || kbID == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	ds, err := ragkb.NewService(h.svc.db).EngineDatasetID(c.Request.Context(), kbID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	res, err := raggraph.BuildKB(c.Request.Context(), h.svc.db, kbID, ds)
	if errors.Is(err, raggraph.ErrNotNative) {
		response.OK(c, GraphBuildView{KBID: f.KBID, Note: graphExternalNote})
		return
	}
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, GraphBuildView{KBID: f.KBID, Chunks: res.Chunks, Entities: res.Entities, Relations: res.Relations})
}

// GraphStats GET /ragops/graph/stats?kbId=
func (h *Handler) GraphStats(c *gin.Context) {
	kbID, _, ok := h.graphKBID(c)
	if !ok {
		return
	}
	st, err := raggraph.GetStats(c.Request.Context(), h.svc.db, kbID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, GraphStatsView{KBID: kbID.String(), Entities: st.Entities, Relations: st.Relations})
}

// GraphEntities GET /ragops/graph/entities?kbId=&keyword=&page=&pageSize=
func (h *Handler) GraphEntities(c *gin.Context) {
	kbID, _, ok := h.graphKBID(c)
	if !ok {
		return
	}
	page, size := response.ParsePage(c)
	rows, total, err := raggraph.ListEntities(c.Request.Context(), h.svc.db, raggraph.EntityQuery{
		KBID: kbID, Keyword: strings.TrimSpace(c.Query("keyword")), Page: page, PageSize: size,
	})
	if err != nil {
		response.Fail(c, err)
		return
	}
	out := make([]GraphEntityView, len(rows))
	for i := range rows {
		out[i] = GraphEntityView{
			ID: rows[i].ID.String(), KBID: rows[i].KBID.String(), Name: rows[i].Name,
			Type: rows[i].Type, Mentions: rows[i].Mentions,
		}
	}
	response.Page(c, out, total, page, size)
}

// GraphRelations GET /ragops/graph/relations?kbId=&page=&pageSize=
func (h *Handler) GraphRelations(c *gin.Context) {
	kbID, _, ok := h.graphKBID(c)
	if !ok {
		return
	}
	page, size := response.ParsePage(c)
	rows, total, err := raggraph.ListRelations(c.Request.Context(), h.svc.db, raggraph.RelationQuery{
		KBID: kbID, Page: page, PageSize: size,
	})
	if err != nil {
		response.Fail(c, err)
		return
	}
	out := make([]GraphRelationView, len(rows))
	for i := range rows {
		out[i] = GraphRelationView{
			ID: rows[i].ID.String(), KBID: rows[i].KBID.String(), Source: rows[i].SourceName,
			Target: rows[i].TargetName, Relation: rows[i].Relation, Weight: rows[i].Weight,
		}
	}
	response.Page(c, out, total, page, size)
}
