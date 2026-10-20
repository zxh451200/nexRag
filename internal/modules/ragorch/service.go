package ragorch

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// Service 是工作流业务层：只经 gorm 参数化查询，租户隔离由 TenantModel 自动追加。
type Service struct{ db *gorm.DB }

// NewService 创建服务。
func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func badReq(msg string) error { return response.BadRequest("error.bad_request").WithMsg(msg) }

func toView(m *Workflow) WorkflowView {
	return WorkflowView{
		ID: m.ID, Name: m.Name, Description: m.Description, Graph: graphJSON(m.Graph),
		Version: m.Version, Status: m.Status, Enabled: m.Enabled,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (s *Service) get(ctx context.Context, id idgen.ID) (*Workflow, error) {
	var m Workflow
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// List 分页列表，按 id 倒序（新的在前）。
func (s *Service) List(ctx context.Context, q ListQuery) ([]WorkflowView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Workflow{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("(name LIKE ? OR description LIKE ?)", likeArg(kw), likeArg(kw))
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	base = base.Session(&gorm.Session{})
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Workflow
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]WorkflowView, len(rows))
	for i := range rows {
		out[i] = toView(&rows[i])
	}
	return out, total, nil
}

// Get 返回详情。
func (s *Service) Get(ctx context.Context, id idgen.ID) (*WorkflowView, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toView(m)
	return &v, nil
}

// Save 新增（id=0）或修改；graph 为空时保持原图（仅改名 / 改状态）；每次带图保存 version 自增。
func (s *Service) Save(ctx context.Context, id idgen.ID, f WorkflowForm) (*WorkflowView, error) {
	isNew := id == 0
	var m Workflow
	if !isNew {
		cur, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		m = *cur
	}
	m.Name = strings.TrimSpace(f.Name)
	m.Description = strings.TrimSpace(f.Description)
	if st := strings.TrimSpace(f.Status); st != "" {
		m.Status = st
	}
	if m.Status == "" {
		m.Status = WorkflowStatusDraft
	}
	if f.Enabled != nil {
		m.Enabled = *f.Enabled
	} else if isNew {
		m.Enabled = true
	}

	if g := strings.TrimSpace(string(f.Graph)); g != "" && g != "null" {
		var parsed Graph
		if err := json.Unmarshal([]byte(g), &parsed); err != nil {
			return nil, badReq("graph JSON 解析失败: " + err.Error())
		}
		m.Graph = g
		if isNew {
			m.Version = 1
		} else {
			m.Version++
		}
	} else if isNew {
		m.Graph = "{\"nodes\":[],\"edges\":[]}"
		m.Version = 1
	}

	db := s.db.WithContext(ctx)
	if isNew {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := toView(&m)
	return &v, nil
}

// Delete 删除工作流（连同其运行记录，不存在的 ID 忽略）。
func (s *Service) Delete(ctx context.Context, ids []idgen.ID) error {
	if len(ids) == 0 {
		return nil
	}
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	db := s.db.WithContext(ctx)
	if err := db.Where("workflow_id IN ?", out).Delete(&WorkflowRun{}).Error; err != nil {
		return err
	}
	return db.Where("id IN ?", out).Delete(&Workflow{}).Error
}

// Validate 校验存下来的图，返回 {ok, errors[]}（图 JSON 本身非法时也作为一条错误）。
func (s *Service) Validate(ctx context.Context, id idgen.ID) (*ValidateResult, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	g, perr := parseGraph(m.Graph)
	if perr != nil {
		return &ValidateResult{OK: false, Errors: []string{perr.Error()}}, nil
	}
	errs := g.Validate()
	if errs == nil {
		errs = []string{}
	}
	return &ValidateResult{OK: len(errs) == 0, Errors: errs, NodeCount: len(g.Nodes), EdgeCount: len(g.Edges)}, nil
}

// Run 同步执行工作流：落一条 run 与每个节点的 node_run，返回 run 详情。
func (s *Service) Run(ctx context.Context, id idgen.ID, f RunForm) (*RunView, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !m.Enabled {
		return nil, badReq("工作流已停用，无法运行")
	}
	g, err := parseGraph(m.Graph)
	if err != nil {
		return nil, badReq(err.Error())
	}
	if errs := g.Validate(); len(errs) > 0 {
		return nil, badReq("图校验失败: " + strings.Join(errs, "; "))
	}

	inputs := f.Inputs
	if inputs == nil {
		inputs = map[string]any{}
	}
	system := map[string]any{
		"workflowId":   int64(m.ID),
		"workflowName": m.Name,
		"now":          time.Now().Format(time.RFC3339),
	}

	started := time.Now()
	run := &WorkflowRun{WorkflowID: m.ID, Status: RunStatusRunning, Inputs: jsonOf(inputs), StartedAt: &started}
	persistCtx := context.WithoutCancel(ctx)
	if err := s.db.WithContext(persistCtx).Create(run).Error; err != nil {
		return nil, err
	}

	res := ExecuteGraph(ctx, ExecDeps{DB: s.db}, g, inputs, system, ExecOptions{})

	finished := time.Now()
	run.Status = res.Status
	run.Outputs = jsonOf(map[string]any{"answer": res.Answer, "nodes": res.Nodes})
	run.Error = clip(res.Error, 1000)
	run.FinishedAt = &finished
	run.ElapsedMs = int(finished.Sub(started).Milliseconds())
	if err := s.db.WithContext(persistCtx).Save(run).Error; err != nil {
		return nil, err
	}

	nodes := s.saveNodeRuns(persistCtx, run.ID, res.Nodes)
	return toRunView(run, nodes), nil
}

// saveNodeRuns 落盘每个节点的执行明细；失败不影响主流程（无节点时返回空列表）。
func (s *Service) saveNodeRuns(ctx context.Context, runID idgen.ID, recs []NodeRunRecord) []WorkflowNodeRun {
	if len(recs) == 0 {
		return []WorkflowNodeRun{}
	}
	rows := make([]WorkflowNodeRun, 0, len(recs))
	for _, r := range recs {
		rows = append(rows, WorkflowNodeRun{
			RunID: runID, NodeID: r.NodeID, NodeType: r.NodeType, Status: r.Status,
			Input: r.Input, Output: r.Output, Error: clip(r.Error, 1000), ElapsedMs: r.ElapsedMs,
		})
	}
	if err := s.db.WithContext(ctx).Create(&rows).Error; err != nil {
		return rows
	}
	return rows
}

// Runs 返回某个工作流的运行历史（分页，最新在前）。
func (s *Service) Runs(ctx context.Context, workflowID idgen.ID, page, size int) ([]RunListView, int64, error) {
	base := s.db.WithContext(ctx).Model(&WorkflowRun{}).Where("workflow_id = ?", int64(workflowID))
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []WorkflowRun
	if err := base.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]RunListView, len(rows))
	for i := range rows {
		out[i] = RunListView{
			ID: rows[i].ID, WorkflowID: rows[i].WorkflowID, Status: rows[i].Status, Error: rows[i].Error,
			ElapsedMs: rows[i].ElapsedMs, StartedAt: rows[i].StartedAt, FinishedAt: rows[i].FinishedAt,
			CreatedAt: rows[i].CreatedAt,
		}
	}
	return out, total, nil
}

// RunDetail 返回一次运行的详情（含节点明细）。
func (s *Service) RunDetail(ctx context.Context, runID idgen.ID) (*RunView, error) {
	var run WorkflowRun
	err := s.db.WithContext(ctx).First(&run, "id = ?", int64(runID)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	var nodes []WorkflowNodeRun
	if err := s.db.WithContext(ctx).Where("run_id = ?", int64(runID)).Order("id ASC").Find(&nodes).Error; err != nil {
		return nil, err
	}
	return toRunView(&run, nodes), nil
}

func toRunView(run *WorkflowRun, nodes []WorkflowNodeRun) *RunView {
	out := &RunView{
		ID: run.ID, WorkflowID: run.WorkflowID, Status: run.Status,
		Inputs: jsonRawOrEmpty(run.Inputs), Outputs: jsonRawOrEmpty(run.Outputs),
		Error: run.Error, ElapsedMs: run.ElapsedMs,
		StartedAt: run.StartedAt, FinishedAt: run.FinishedAt, CreatedAt: run.CreatedAt,
		Nodes: make([]NodeRunView, 0, len(nodes)),
	}
	for i := range nodes {
		n := &nodes[i]
		out.Nodes = append(out.Nodes, NodeRunView{
			ID: n.ID, NodeID: n.NodeID, NodeType: n.NodeType, Status: n.Status,
			Input: jsonRawOrEmpty(n.Input), Output: jsonRawOrEmpty(n.Output),
			Error: n.Error, ElapsedMs: n.ElapsedMs,
		})
	}
	return out
}
