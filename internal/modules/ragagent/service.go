package ragagent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragllm"
	"nextrag--git/pkg/idgen"
)

// Service 是 ragagent 的业务层：租户隔离由 TenantModel 自动追加。
type Service struct {
	db        *gorm.DB
	newLLM    func(ragllm.Config) chatClient
	maxRounds int
}

// NewService 创建服务。
func NewService(db *gorm.DB) *Service {
	return &Service{
		db:        db,
		newLLM:    func(cfg ragllm.Config) chatClient { return ragllm.New(cfg) },
		maxRounds: maxToolRounds(),
	}
}

// rounds 返回工具调用循环的最大轮次（可注入覆盖）。
func (s *Service) rounds() int {
	if s.maxRounds > 0 {
		return s.maxRounds
	}
	return maxToolRounds()
}

func badReq(msg string) error { return response.BadRequest("error.bad_request").WithMsg(msg) }

func toAgentView(m *Agent) AgentView {
	return AgentView{
		ID: m.ID, Name: m.Name, Description: m.Description, Kind: m.Kind, Model: m.Model,
		KBIDs: rawJSON(m.KBIDs, "[]"), SystemPrompt: m.SystemPrompt, Tools: rawJSON(m.Tools, "[]"),
		Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (f AgentForm) apply(m *Agent) {
	m.Name = strings.TrimSpace(f.Name)
	m.Description = strings.TrimSpace(f.Description)
	m.Kind = strings.TrimSpace(f.Kind)
	if m.Kind == "" {
		m.Kind = KindTool
	}
	m.Model = strings.TrimSpace(f.Model)
	m.KBIDs = encodeStrings(trimAll(f.KBIDs))
	m.SystemPrompt = strings.TrimSpace(f.SystemPrompt)
	m.Tools = encodeStrings(trimAll(f.Tools))
	m.Enabled = f.Enabled
}

func toToolView(m *Tool) ToolView {
	return ToolView{
		ID: m.ID, Name: m.Name, Type: m.Type, Description: m.Description,
		Config: rawJSON(m.Config, "{}"), Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (f ToolForm) apply(m *Tool) {
	m.Name = strings.TrimSpace(f.Name)
	m.Type = strings.TrimSpace(f.Type)
	m.Description = strings.TrimSpace(f.Description)
	m.Config = normJSON(f.Config, "{}")
	m.Enabled = f.Enabled
}

func (s *Service) getAgent(ctx context.Context, id idgen.ID) (*Agent, error) {
	var m Agent
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

func (s *Service) getTool(ctx context.Context, id idgen.ID) (*Tool, error) {
	var m Tool
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// ListAgents 分页列表。
func (s *Service) ListAgents(ctx context.Context, q ListQuery) ([]AgentView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Agent{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := likeArg(kw)
		base = base.Where("(name LIKE ? OR description LIKE ?)", like, like)
	}
	if k := strings.TrimSpace(q.Type); k != "" {
		base = base.Where("kind = ?", k)
	}
	if e := strings.TrimSpace(q.Enabled); e != "" {
		base = base.Where("enabled = ?", e == "true" || e == "1")
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Agent
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]AgentView, len(rows))
	for i := range rows {
		out[i] = toAgentView(&rows[i])
	}
	return out, total, nil
}

// GetAgent 返回详情。
func (s *Service) GetAgent(ctx context.Context, id idgen.ID) (*AgentView, error) {
	m, err := s.getAgent(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toAgentView(m)
	return &v, nil
}

// SaveAgent 新增（id=0）或修改。
func (s *Service) SaveAgent(ctx context.Context, id idgen.ID, f AgentForm) (*AgentView, error) {
	var m Agent
	if id != 0 {
		cur, err := s.getAgent(ctx, id)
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
	v := toAgentView(&m)
	return &v, nil
}

// DeleteAgents 删除。
func (s *Service) DeleteAgents(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&Agent{}).Error
}

// ListTools 分页列表。
func (s *Service) ListTools(ctx context.Context, q ListQuery) ([]ToolView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Tool{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := likeArg(kw)
		base = base.Where("(name LIKE ? OR description LIKE ?)", like, like)
	}
	if k := strings.TrimSpace(q.Type); k != "" {
		base = base.Where("type = ?", k)
	}
	if e := strings.TrimSpace(q.Enabled); e != "" {
		base = base.Where("enabled = ?", e == "true" || e == "1")
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Tool
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]ToolView, len(rows))
	for i := range rows {
		out[i] = toToolView(&rows[i])
	}
	return out, total, nil
}

// GetTool 返回详情。
func (s *Service) GetTool(ctx context.Context, id idgen.ID) (*ToolView, error) {
	m, err := s.getTool(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toToolView(m)
	return &v, nil
}

// SaveTool 新增（id=0）或修改。
func (s *Service) SaveTool(ctx context.Context, id idgen.ID, f ToolForm) (*ToolView, error) {
	var m Tool
	if id != 0 {
		cur, err := s.getTool(ctx, id)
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
	v := toToolView(&m)
	return &v, nil
}

// DeleteTools 删除。
func (s *Service) DeleteTools(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&Tool{}).Error
}

// ListToolMarket 返回内置模板清单，并按名称标记当前租户是否已安装（biz_rag_tool）。
func (s *Service) ListToolMarket(ctx context.Context) ([]ToolMarketItem, error) {
	var names []string
	if err := s.db.WithContext(ctx).Model(&Tool{}).Pluck("name", &names).Error; err != nil {
		return nil, err
	}
	installed := make(map[string]bool, len(names))
	for _, n := range names {
		installed[n] = true
	}
	out := make([]ToolMarketItem, 0, len(builtinToolTemplates))
	for _, t := range toolTemplates() {
		out = append(out, toToolMarketItem(t, installed[t.Name]))
	}
	return out, nil
}

// InstallToolMarket 按模板 key 安装到 biz_rag_tool：同名同 type 已存在则更新描述 / 配置，不重复插入；未知 key 返回 400。
func (s *Service) InstallToolMarket(ctx context.Context, key string) (*ToolView, error) {
	t, err := resolveToolTemplate(key)
	if err != nil {
		return nil, err
	}
	db := s.db.WithContext(ctx)
	var existing Tool
	err = db.Where("name = ? AND type = ?", t.Name, t.Type).First(&existing).Error
	switch {
	case err == nil:
		m := buildToolFromTemplate(t, &existing)
		if err := db.Save(&m).Error; err != nil {
			return nil, err
		}
		v := toToolView(&m)
		return &v, nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		m := buildToolFromTemplate(t, nil)
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
		v := toToolView(&m)
		return &v, nil
	default:
		return nil, err
	}
}

// TestTool 试运行工具：http 发请求返回状态 + 响应摘要；mcp 做 initialize + tools/list。
func (s *Service) TestTool(ctx context.Context, id idgen.ID) (*ToolTestResult, error) {
	t, err := s.getTool(ctx, id)
	if err != nil {
		return nil, err
	}
	cfg := parseToolConfig(t.Config)
	switch t.Type {
	case ToolMCP:
		c, cerr := newMCPClientForConfig(cfg)
		if cerr != nil {
			return &ToolTestResult{OK: false, Type: t.Type, Error: cerr.Error()}, nil
		}
		defer func() { _ = c.close() }()
		if _, err := c.initialize(ctx); err != nil {
			return &ToolTestResult{OK: false, Type: t.Type, Error: err.Error()}, nil
		}
		res, err := c.listTools(ctx)
		if err != nil {
			return &ToolTestResult{OK: false, Type: t.Type, Error: err.Error()}, nil
		}
		return &ToolTestResult{OK: true, Type: t.Type, Result: res}, nil
	case ToolHTTP:
		status, summary, err := doHTTP(ctx, cfg)
		if err != nil {
			return &ToolTestResult{OK: false, Type: t.Type, Error: err.Error()}, nil
		}
		return &ToolTestResult{OK: true, Type: t.Type, Status: status, Summary: summary}, nil
	default:
		return nil, badReq("未知的工具类型")
	}
}

// RunAgent 试运行 Agent：能解析到可用 LLM 配置时走「工具调用」循环（function-calling），
// 否则降级为逐个真实执行所挂工具（既有行为），并在结果里明确标注降级。
func (s *Service) RunAgent(ctx context.Context, id idgen.ID, input string) (*AgentRunResult, error) {
	a, err := s.getAgent(ctx, id)
	if err != nil {
		return nil, err
	}
	tools, err := s.loadTools(ctx, parseIDs(decodeStrings(a.Tools)))
	if err != nil {
		return nil, err
	}
	out := &AgentRunResult{AgentID: a.ID, Name: a.Name, Model: a.Model, Steps: []AgentRunStep{}, Tools: []AgentCall{}}

	cfg, cfgErr := ragmodel.NewService(s.db).LLMConfig(ctx)
	if model := strings.TrimSpace(a.Model); model != "" {
		cfg.Model = model
	}
	cfg = cfg.Normalize()
	if cfgErr != nil || !cfg.Enabled() {
		s.runToolsDirect(ctx, out, tools)
		out.Degraded = true
		out.Note = degradeReason(cfgErr)
		return out, nil
	}
	out.Model = cfg.Model

	defs, bindings := buildToolDefs(tools)
	rounds := s.rounds()
	answer, calls, loopErr := runToolLoop(ctx, s.newLLM(cfg), buildMessages(a, input), defs, rounds, newToolExecutor(bindings), ragllm.ChatOptions{})
	out.Answer, out.Tools = answer, calls
	switch {
	case loopErr == nil && len(calls) == 0 && len(defs) == 0:
		out.Note = "该 Agent 未挂载可用工具，已直接由模型作答。"
	case loopErr == nil && len(calls) == 0:
		out.Note = "模型未调用任何工具，已直接作答。"
	case loopErr == nil:
		out.Note = fmt.Sprintf("模型完成 %d 次工具调用。", len(calls))
	case errors.Is(loopErr, errMaxRounds):
		out.Note = fmt.Sprintf("达到最大工具调用轮次（%d），已返回截至目前的答复。", rounds)
	default:
		out.Degraded = true
		if len(calls) == 0 {
			s.runToolsDirect(ctx, out, tools)
			out.Note = "LLM 工具调用失败（" + loopErr.Error() + "），已降级为仅执行工具调用。"
		} else {
			out.Note = "LLM 工具调用中断：" + loopErr.Error()
		}
	}
	return out, nil
}

// degradeReason 生成降级说明。
func degradeReason(cfgErr error) string {
	if cfgErr != nil && !errors.Is(cfgErr, ragllm.ErrDisabled) {
		return "解析 LLM 配置失败（" + cfgErr.Error() + "），已降级为仅执行工具调用。"
	}
	return "未配置可用的 LLM，已降级为仅执行工具调用。"
}

// loadTools 按 ID 载入工具（租户隔离由 TenantModel 自动追加）。
func (s *Service) loadTools(ctx context.Context, ids []idgen.ID) ([]Tool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var tools []Tool
	if err := s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Find(&tools).Error; err != nil {
		return nil, err
	}
	return tools, nil
}

// runToolsDirect 是既有降级行为：逐个真实执行所挂工具，结果写入 out.Steps。
func (s *Service) runToolsDirect(ctx context.Context, out *AgentRunResult, tools []Tool) {
	for i := range tools {
		t := &tools[i]
		step := AgentRunStep{ToolID: t.ID, Name: t.Name, Type: t.Type}
		if !t.Enabled {
			step.Error = "工具已停用"
			out.Steps = append(out.Steps, step)
			continue
		}
		cfg := parseToolConfig(t.Config)
		switch t.Type {
		case ToolMCP:
			res, err := runMCPDirect(ctx, cfg)
			if err != nil {
				step.Error = err.Error()
				break
			}
			step.OK, step.Detail = true, res
		case ToolHTTP:
			status, summary, err := doHTTP(ctx, cfg)
			if err != nil {
				step.Error = err.Error()
				break
			}
			step.OK = status < 400
			step.Detail = mustJSON(map[string]any{"status": status, "body": summary})
			if !step.OK {
				step.Error = "HTTP 状态 " + strconv.Itoa(status)
			}
		default:
			step.Error = "未知工具类型"
		}
		out.Steps = append(out.Steps, step)
	}
}

// doHTTP 执行一次 HTTP 工具调用，返回状态码与响应摘要（截断）。
func doHTTP(ctx context.Context, cfg ToolConfig) (int, string, error) {
	if cfg.URL == "" {
		return 0, "", badReq("HTTP 工具缺少 url")
	}
	u, err := url.Parse(cfg.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return 0, "", badReq("仅支持 http/https 地址")
	}
	method := cfg.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if strings.TrimSpace(cfg.Body) != "" && method != http.MethodGet {
		body = strings.NewReader(cfg.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, cfg.URL, body)
	if err != nil {
		return 0, "", err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	return resp.StatusCode, truncateStr(strings.TrimSpace(string(raw)), 2000), nil
}

// CallTool 按工具 ID 执行一次工具调用，返回结果文本（供工作流 tool 节点复用）。
func (s *Service) CallTool(ctx context.Context, idText string, arguments string) (string, error) {
	id, err := idgen.Parse(idText)
	if err != nil || id == 0 {
		return "", fmt.Errorf("无效的工具 ID: %s", idText)
	}
	t, err := s.getTool(ctx, id)
	if err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, toolCallTimeout)
	defer cancel()
	return executeToolCall(cctx, t, arguments)
}
