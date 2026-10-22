package ragops

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"nextrag--git/core/cache"
	"nextrag--git/core/response"
	"nextrag--git/internal/ragpipeline"
	"nextrag--git/internal/ragusage"
	"nextrag--git/pkg/idgen"
	"nextrag--git/pkg/sms"
)

// Service 是 ragops 的业务层：租户隔离由 TenantModel 自动追加。
type Service struct {
	db      *gorm.DB
	cache   cache.Cache  // 由 Register 从 *core.Deps 注入；nil 时自愈降级为单实例
	log     *zap.Logger  // 由 Register 从 *core.Deps 注入；nil 时用 zap.NewNop
	smsProv sms.Provider // 由 Register 注入的短信通道；nil = 未配置（推送降级为「未配置」提示）
}

// NewService 创建服务。
func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func badReq(msg string) error { return response.BadRequest("error.bad_request").WithMsg(msg) }

type countRow struct {
	SetID int64 `gorm:"column:set_id"`
	C     int64 `gorm:"column:c"`
}

// ---- 评测集 ----

func toEvalSetView(m *EvalSet, count int64) EvalSetView {
	return EvalSetView{ID: m.ID, Name: m.Name, Description: m.Description, CaseCount: count, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func (f EvalSetForm) apply(m *EvalSet) {
	m.Name = strings.TrimSpace(f.Name)
	m.Description = strings.TrimSpace(f.Description)
}

func (s *Service) getEvalSet(ctx context.Context, id idgen.ID) (*EvalSet, error) {
	var m EvalSet
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// ListEvalSets 分页列表（含用例数）。
func (s *Service) ListEvalSets(ctx context.Context, q ListQuery) ([]EvalSetView, int64, error) {
	base := s.db.WithContext(ctx).Model(&EvalSet{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := likeArg(kw)
		base = base.Where("(name LIKE ? OR description LIKE ?)", like, like)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []EvalSet
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	counts := map[int64]int64{}
	if len(rows) > 0 {
		ids := make([]int64, len(rows))
		for i := range rows {
			ids[i] = int64(rows[i].ID)
		}
		var cs []countRow
		if err := s.db.WithContext(ctx).Model(&EvalCase{}).Select("set_id AS set_id, COUNT(*) AS c").
			Where("set_id IN ?", ids).Group("set_id").Scan(&cs).Error; err != nil {
			return nil, 0, err
		}
		for _, c := range cs {
			counts[c.SetID] = c.C
		}
	}
	out := make([]EvalSetView, len(rows))
	for i := range rows {
		out[i] = toEvalSetView(&rows[i], counts[int64(rows[i].ID)])
	}
	return out, total, nil
}

// GetEvalSet 返回详情（含用例数）。
func (s *Service) GetEvalSet(ctx context.Context, id idgen.ID) (*EvalSetView, error) {
	m, err := s.getEvalSet(ctx, id)
	if err != nil {
		return nil, err
	}
	var c int64
	if err := s.db.WithContext(ctx).Model(&EvalCase{}).Where("set_id = ?", int64(id)).Count(&c).Error; err != nil {
		return nil, err
	}
	v := toEvalSetView(m, c)
	return &v, nil
}

// SaveEvalSet 新增（id=0）或修改。
func (s *Service) SaveEvalSet(ctx context.Context, id idgen.ID, f EvalSetForm) (*EvalSetView, error) {
	var m EvalSet
	if id != 0 {
		cur, err := s.getEvalSet(ctx, id)
		if err != nil {
			return nil, err
		}
		m = *cur
	}
	f.apply(&m)
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := toEvalSetView(&m, 0)
	return &v, nil
}

// DeleteEvalSet 删除评测集及其用例与运行记录。
func (s *Service) DeleteEvalSet(ctx context.Context, ids []idgen.ID) error {
	raw := ids64(ids)
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("set_id IN ?", raw).Delete(&EvalCase{}).Error; err != nil {
			return err
		}
		if err := tx.Where("set_id IN ?", raw).Delete(&EvalRun{}).Error; err != nil {
			return err
		}
		return tx.Where("id IN ?", raw).Delete(&EvalSet{}).Error
	})
}

// ---- 用例 ----

func toCaseView(m *EvalCase) EvalCaseView {
	return EvalCaseView{ID: m.ID, SetID: m.SetID, Question: m.Question, Expected: m.Expected, KBIDs: rawJSON(m.KBIDs, "[]"), CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func (f EvalCaseForm) apply(m *EvalCase) {
	m.Question = strings.TrimSpace(f.Question)
	m.Expected = strings.TrimSpace(f.Expected)
	m.KBIDs = encodeStrings(trimAll(f.KBIDs))
}

func (s *Service) getCase(ctx context.Context, id idgen.ID) (*EvalCase, error) {
	var m EvalCase
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// ListCases 列出某评测集的用例。
func (s *Service) ListCases(ctx context.Context, setId idgen.ID, q ListQuery) ([]EvalCaseView, int64, error) {
	base := s.db.WithContext(ctx).Model(&EvalCase{}).Where("set_id = ?", int64(setId))
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := likeArg(kw)
		base = base.Where("(question LIKE ? OR expected LIKE ?)", like, like)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []EvalCase
	if err := base.Order("id ASC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]EvalCaseView, len(rows))
	for i := range rows {
		out[i] = toCaseView(&rows[i])
	}
	return out, total, nil
}

// SaveCase 新增（id=0）或修改某评测集下的用例。
func (s *Service) SaveCase(ctx context.Context, setId, id idgen.ID, f EvalCaseForm) (*EvalCaseView, error) {
	var m EvalCase
	if id != 0 {
		cur, err := s.getCase(ctx, id)
		if err != nil {
			return nil, err
		}
		if cur.SetID != setId {
			return nil, badReq("用例不属于该评测集")
		}
		m = *cur
	} else {
		m.SetID = setId
	}
	f.apply(&m)
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := toCaseView(&m)
	return &v, nil
}

// DeleteCase 删除某评测集下的用例。
func (s *Service) DeleteCase(ctx context.Context, setId, id idgen.ID) error {
	return s.db.WithContext(ctx).Where("id = ? AND set_id = ?", int64(id), int64(setId)).Delete(&EvalCase{}).Error
}

// ---- 运行评测 ----

type caseResult struct {
	CaseID     string  `json:"caseId"`
	Question   string  `json:"question"`
	Expected   string  `json:"expected"`
	Answer     string  `json:"answer"`
	Passed     bool    `json:"passed"`
	Similarity float64 `json:"similarity"`
	Citations  int     `json:"citations"`
	// 以下为 RAGAS 风格离线质量指标（0..1，越大越好，详见 evalmetrics.go）。
	Faithfulness     float64 `json:"faithfulness"`
	ContextRecall    float64 `json:"contextRecall"`
	ContextPrecision float64 `json:"contextPrecision"`
	AnswerRelevancy  float64 `json:"answerRelevancy"`
	Error            string  `json:"error,omitempty"`
}

func toEvalRunView(m *EvalRun) EvalRunView {
	return EvalRunView{ID: m.ID, SetID: m.SetID, Status: m.Status, Score: m.Score, Total: m.Total, Passed: m.Passed,
		AvgFaithfulness: m.AvgFaithfulness, AvgContextRecall: m.AvgContextRecall,
		AvgContextPrecision: m.AvgContextPrecision, AvgAnswerRelevancy: m.AvgAnswerRelevancy,
		Detail: rawJSON(m.Detail, "[]"), StartedAt: m.StartedAt, FinishedAt: m.FinishedAt, CreatedAt: m.CreatedAt}
}

// RunEval 对评测集的每个用例调用 ragpipeline.Ask，与 expected 做包含 / 相似度打分，落 eval_run。
// score 为通过率百分比（0..100）。用例数较多时同步执行会较慢，属于已知取舍。
func (s *Service) RunEval(ctx context.Context, setId idgen.ID) (*EvalRunView, error) {
	if _, err := s.getEvalSet(ctx, setId); err != nil {
		return nil, err
	}
	var cases []EvalCase
	if err := s.db.WithContext(ctx).Where("set_id = ?", int64(setId)).Order("id ASC").Find(&cases).Error; err != nil {
		return nil, err
	}
	db := s.db.WithContext(ctx)
	now := time.Now()
	run := EvalRun{SetID: setId, Status: RunRunning, Total: len(cases), StartedAt: &now}
	if err := db.Create(&run).Error; err != nil {
		return nil, err
	}

	dep := ragpipeline.Deps{DB: s.db}
	results := make([]caseResult, 0, len(cases))
	passed := 0
	answered := 0
	var sumFaith, sumRecall, sumPrec, sumRel float64
	for i := range cases {
		cs := &cases[i]
		cr := caseResult{CaseID: cs.ID.String(), Question: cs.Question, Expected: cs.Expected}
		ans, aerr := ragpipeline.Ask(ctx, dep, ragpipeline.Request{KBIDs: parseIDs(decodeStrings(cs.KBIDs)), Question: cs.Question})
		if aerr != nil {
			cr.Error = aerr.Error()
		} else if ans != nil {
			cr.Answer = ans.Content
			cr.Citations = len(ans.Citations)
			cr.Similarity = similarity(ans.Content, cs.Expected)
			ctxs := citationTexts(ans.Citations)
			anchor := evalAnchor(cs.Expected, cs.Question)
			cr.Faithfulness = answerFaithfulness(ans)
			cr.ContextRecall = contextRecall(anchor, ctxs)
			cr.ContextPrecision = contextPrecision(anchor, ctxs)
			cr.AnswerRelevancy = answerRelevancy(cs.Question, ans.Content)
			answered++
			sumFaith += cr.Faithfulness
			sumRecall += cr.ContextRecall
			sumPrec += cr.ContextPrecision
			sumRel += cr.AnswerRelevancy
			if strings.TrimSpace(cs.Expected) == "" {
				cr.Passed = strings.TrimSpace(ans.Content) != ""
			} else {
				cr.Passed = strings.Contains(ans.Content, cs.Expected) || cr.Similarity >= 0.5
			}
		}
		if cr.Passed {
			passed++
		}
		results = append(results, cr)
	}

	score := 0.0
	if len(cases) > 0 {
		score = float64(passed) / float64(len(cases)) * 100
	}
	avgFaith, avgRecall, avgPrec, avgRel := 0.0, 0.0, 0.0, 0.0
	if answered > 0 {
		cnt := float64(answered)
		avgFaith, avgRecall, avgPrec, avgRel = sumFaith/cnt, sumRecall/cnt, sumPrec/cnt, sumRel/cnt
	}
	fin := time.Now()
	run.Status = RunSuccess
	run.Passed = passed
	run.Score = score
	run.AvgFaithfulness = avgFaith
	run.AvgContextRecall = avgRecall
	run.AvgContextPrecision = avgPrec
	run.AvgAnswerRelevancy = avgRel
	run.Detail = string(mustJSON(results))
	run.FinishedAt = &fin
	if err := db.Save(&run).Error; err != nil {
		return nil, err
	}
	v := toEvalRunView(&run)
	return &v, nil
}

// ListEvalRuns 列出评测运行记录（可按 set_id 过滤）。
func (s *Service) ListEvalRuns(ctx context.Context, q ListQuery) ([]EvalRunView, int64, error) {
	base := s.db.WithContext(ctx).Model(&EvalRun{})
	if sid := parseIDs([]string{q.SetID}); len(sid) > 0 {
		base = base.Where("set_id = ?", int64(sid[0]))
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []EvalRun
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]EvalRunView, len(rows))
	for i := range rows {
		out[i] = toEvalRunView(&rows[i])
	}
	return out, total, nil
}

// GetEvalRun 返回运行详情。
func (s *Service) GetEvalRun(ctx context.Context, id idgen.ID) (*EvalRunView, error) {
	var m EvalRun
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	v := toEvalRunView(&m)
	return &v, nil
}

// ---- 用量 ----

// Usage 按天查询用量（start / end 为 YYYY-MM-DD，闭区间）。
func (s *Service) Usage(ctx context.Context, start, end string) (*UsageResult, error) {
	rows, err := ragusage.QueryRange(ctx, s.db, start, end)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []ragusage.Daily{}
	}
	return &UsageResult{Rows: rows, Summary: ragusage.SumRows(rows)}, nil
}
