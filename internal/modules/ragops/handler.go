package ragops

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

func paramCaseID(c *gin.Context) (idgen.ID, bool) {
	id, err := idgen.Parse(c.Param("caseId"))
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
		SetID:    strings.TrimSpace(c.Query("setId")),
		RuleID:   strings.TrimSpace(c.Query("ruleId")),
		Status:   strings.TrimSpace(c.Query("status")),
		Page:     page,
		PageSize: size,
	}
}

// ---- 评测集 ----

// ListEvalSets GET /ragops/eval-sets
func (h *Handler) ListEvalSets(c *gin.Context) {
	q := query(c)
	list, total, err := h.svc.ListEvalSets(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// GetEvalSet GET /ragops/eval-sets/:id
func (h *Handler) GetEvalSet(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetEvalSet(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// CreateEvalSet POST /ragops/eval-sets
func (h *Handler) CreateEvalSet(c *gin.Context) { h.saveEvalSet(c, 0) }

// UpdateEvalSet PUT /ragops/eval-sets/:id
func (h *Handler) UpdateEvalSet(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.saveEvalSet(c, id)
	}
}

func (h *Handler) saveEvalSet(c *gin.Context, id idgen.ID) {
	var f EvalSetForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveEvalSet(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteEvalSet DELETE /ragops/eval-sets/:id
func (h *Handler) DeleteEvalSet(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteEvalSet(c.Request.Context(), []idgen.ID{id}))
	}
}

// DeleteEvalSetsBatch DELETE /ragops/eval-sets?ids=1,2
func (h *Handler) DeleteEvalSetsBatch(c *gin.Context) {
	ids := parseIDs(strings.Split(c.Query("ids"), ","))
	if len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteEvalSet(c.Request.Context(), ids))
}

// ---- 用例 ----

// ListCases GET /ragops/eval-sets/:id/cases
func (h *Handler) ListCases(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	q := query(c)
	list, total, err := h.svc.ListCases(c.Request.Context(), id, q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// CreateCase POST /ragops/eval-sets/:id/cases
func (h *Handler) CreateCase(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	h.saveCase(c, id, 0)
}

// UpdateCase PUT /ragops/eval-sets/:id/cases/:caseId
func (h *Handler) UpdateCase(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	cid, ok := paramCaseID(c)
	if !ok {
		return
	}
	h.saveCase(c, id, cid)
}

func (h *Handler) saveCase(c *gin.Context, setId, caseId idgen.ID) {
	var f EvalCaseForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveCase(c.Request.Context(), setId, caseId, f)
	respond(c, v, err)
}

// DeleteCase DELETE /ragops/eval-sets/:id/cases/:caseId
func (h *Handler) DeleteCase(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	cid, ok := paramCaseID(c)
	if !ok {
		return
	}
	respond(c, nil, h.svc.DeleteCase(c.Request.Context(), id, cid))
}

// ---- 运行评测 ----

// RunEval POST /ragops/eval-sets/:id/run
func (h *Handler) RunEval(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.RunEval(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// ListEvalRuns GET /ragops/eval-runs
func (h *Handler) ListEvalRuns(c *gin.Context) {
	q := query(c)
	list, total, err := h.svc.ListEvalRuns(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// GetEvalRun GET /ragops/eval-runs/:id
func (h *Handler) GetEvalRun(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetEvalRun(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// ---- 用量 ----

// Usage GET /ragops/usage?start=&end=
func (h *Handler) Usage(c *gin.Context) {
	start := strings.TrimSpace(c.Query("start"))
	end := strings.TrimSpace(c.Query("end"))
	if start == "" {
		start = dayBefore(30)
	}
	if end == "" {
		end = today()
	}
	v, err := h.svc.Usage(c.Request.Context(), start, end)
	respond(c, v, err)
}

// ---- 告警 ----

// ListAlertRules GET /ragops/alert-rules
func (h *Handler) ListAlertRules(c *gin.Context) {
	q := query(c)
	list, total, err := h.svc.ListAlertRules(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// CreateAlertRule POST /ragops/alert-rules
func (h *Handler) CreateAlertRule(c *gin.Context) { h.saveAlertRule(c, 0) }

// UpdateAlertRule PUT /ragops/alert-rules/:id
func (h *Handler) UpdateAlertRule(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.saveAlertRule(c, id)
	}
}

func (h *Handler) saveAlertRule(c *gin.Context, id idgen.ID) {
	var f AlertRuleForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveAlertRule(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteAlertRule DELETE /ragops/alert-rules/:id
func (h *Handler) DeleteAlertRule(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteAlertRules(c.Request.Context(), []idgen.ID{id}))
	}
}

// DeleteAlertRulesBatch DELETE /ragops/alert-rules?ids=1,2
func (h *Handler) DeleteAlertRulesBatch(c *gin.Context) {
	ids := parseIDs(strings.Split(c.Query("ids"), ","))
	if len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteAlertRules(c.Request.Context(), ids))
}

// ListAlertEvents GET /ragops/alert-events
func (h *Handler) ListAlertEvents(c *gin.Context) {
	q := query(c)
	list, total, err := h.svc.ListAlertEvents(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// EvaluateAlert POST /ragops/alert-rules/:id/evaluate
func (h *Handler) EvaluateAlert(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.EvaluateAlert(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// ---- 知识缺口 ----

// ListGaps GET /ragops/gaps
func (h *Handler) ListGaps(c *gin.Context) {
	q := query(c)
	list, total, err := h.svc.ListGaps(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// CreateGap POST /ragops/gaps
func (h *Handler) CreateGap(c *gin.Context) {
	var f GapForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.CreateGap(c.Request.Context(), f)
	respond(c, v, err)
}

// AnalyzeGaps POST /ragops/gaps/analyze
func (h *Handler) AnalyzeGaps(c *gin.Context) {
	v, err := h.svc.AnalyzeGaps(c.Request.Context())
	respond(c, v, err)
}

// UpdateGap PUT /ragops/gaps/:id
func (h *Handler) UpdateGap(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f GapStatusForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.UpdateGapStatus(c.Request.Context(), id, f.Status)
	respond(c, v, err)
}

// DeleteGapsBatch DELETE /ragops/gaps?ids=1,2
func (h *Handler) DeleteGapsBatch(c *gin.Context) {
	ids := parseIDs(strings.Split(c.Query("ids"), ","))
	if len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteGaps(c.Request.Context(), ids))
}

// ---- 批量问答 ----

// ListBatchJobs GET /ragops/batch-jobs
func (h *Handler) ListBatchJobs(c *gin.Context) {
	q := query(c)
	list, total, err := h.svc.ListBatchJobs(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// CreateBatchJob POST /ragops/batch-jobs
func (h *Handler) CreateBatchJob(c *gin.Context) {
	var f BatchJobForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.CreateBatchJob(c.Request.Context(), f)
	respond(c, v, err)
}

// GetBatchJob GET /ragops/batch-jobs/:id
func (h *Handler) GetBatchJob(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetBatchJob(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// DeleteBatchJob DELETE /ragops/batch-jobs/:id
func (h *Handler) DeleteBatchJob(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteBatchJob(c.Request.Context(), id))
	}
}

// RunBatchJob POST /ragops/batch-jobs/:id/run
func (h *Handler) RunBatchJob(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.RunBatchJob(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// ExportBatchJob GET /ragops/batch-jobs/:id/export
func (h *Handler) ExportBatchJob(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	data, name, err := h.svc.ExportBatchJob(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	c.Header("Content-Disposition", "attachment; filename=\""+name+"\"")
	c.Data(200, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}

// ---- 护栏 ----

// ListGuardPolicies GET /ragops/guard-policies
func (h *Handler) ListGuardPolicies(c *gin.Context) {
	q := query(c)
	list, total, err := h.svc.ListGuardPolicies(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, q.Page, q.PageSize)
}

// CreateGuardPolicy POST /ragops/guard-policies
func (h *Handler) CreateGuardPolicy(c *gin.Context) { h.saveGuardPolicy(c, 0) }

// UpdateGuardPolicy PUT /ragops/guard-policies/:id
func (h *Handler) UpdateGuardPolicy(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.saveGuardPolicy(c, id)
	}
}

func (h *Handler) saveGuardPolicy(c *gin.Context, id idgen.ID) {
	var f GuardPolicyForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveGuardPolicy(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteGuardPolicy DELETE /ragops/guard-policies/:id
func (h *Handler) DeleteGuardPolicy(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteGuardPolicies(c.Request.Context(), []idgen.ID{id}))
	}
}

// DeleteGuardPoliciesBatch DELETE /ragops/guard-policies?ids=1,2
func (h *Handler) DeleteGuardPoliciesBatch(c *gin.Context) {
	ids := parseIDs(strings.Split(c.Query("ids"), ","))
	if len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteGuardPolicies(c.Request.Context(), ids))
}

// GuardCheck POST /ragops/guard/check
func (h *Handler) GuardCheck(c *gin.Context) {
	var f GuardCheckForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.GuardCheck(c.Request.Context(), f)
	respond(c, v, err)
}

// ---- AutoRAG ----

// RunAutoRag POST /ragops/autorag/run
func (h *Handler) RunAutoRag(c *gin.Context) {
	var f AutoRagRunForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.RunAutoRag(c.Request.Context(), f)
	respond(c, v, err)
}

// GenerateAutoRagQuestions POST /ragops/autorag/questions
func (h *Handler) GenerateAutoRagQuestions(c *gin.Context) {
	var f AutoRagQuestionsForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.GenerateAutoRagQuestions(c.Request.Context(), f)
	respond(c, v, err)
}

// RunSelfHeal POST /ragops/self-heal/run：手动触发一轮摄取自愈，返回统计。
func (h *Handler) RunSelfHeal(c *gin.Context) {
	v, err := h.svc.SelfHeal(c.Request.Context())
	respond(c, v, err)
}
