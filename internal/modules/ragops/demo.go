package ragops

// 演示 / 样板数据（幂等种子）：
// 一键为新装平台准备一套「零调参即可演示」的纯配置数据——空知识库、提示词模板、
// 场景工作流（含版本快照）、简易 / 工作流应用、护栏策略、评测集与用例。
// 只写 biz_rag_* 既有表：不调用引擎、不摄取分块；全部按「固定名称」判重，重复调用不产生重复数据。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/internal/modules/ragkb"
	"nextrag--git/internal/modules/ragorch"
	"nextrag--git/pkg/idgen"
)

// demoMark 是写入各表可读文本列的固定标记：既是「样板」标识，也便于人工识别与清理。
const demoMark = "[nexrag-demo]"

// 固定名称：判重键的一部分（表内同名即视为已种下，直接跳过）。
const (
	demoKBName      = "演示知识库"
	demoEvalSetName = "演示评测集"
	demoGuardName   = "演示护栏策略"
)

// 应用模式（对齐 ragapp，避免与本模块产生编译耦合）。
const (
	demoModeSimple   = "simple"
	demoModeWorkflow = "workflow"
)

// ---- 本地最小投影：字段与 migrations/business 的列一一对应（跨模块写表，避免编译耦合） ----

// demoPromptTemplate 对应表 biz_rag_prompt_template。
type demoPromptTemplate struct {
	database.TenantModel
	Name         string `gorm:"column:name"`
	Scene        string `gorm:"column:scene"`
	SystemPrompt string `gorm:"column:system_prompt"`
	Enabled      bool   `gorm:"column:enabled"`
}

// TableName 指定表名。
func (demoPromptTemplate) TableName() string { return "biz_rag_prompt_template" }

// demoApp 对应表 biz_rag_app。
type demoApp struct {
	database.TenantModel
	Name         string   `gorm:"column:name"`
	Description  string   `gorm:"column:description"`
	Mode         string   `gorm:"column:mode"`
	KBIDs        string   `gorm:"column:kb_ids"`
	SystemPrompt string   `gorm:"column:system_prompt"`
	Model        string   `gorm:"column:model"`
	TopK         int      `gorm:"column:topk"`
	WorkflowID   idgen.ID `gorm:"column:workflow_id"`
	Greeting     string   `gorm:"column:greeting"`
	Enabled      bool     `gorm:"column:enabled"`
}

// TableName 指定表名。
func (demoApp) TableName() string { return "biz_rag_app" }

// ---- 结果统计 ----

// DemoSeedStat 是某一类样板数据的创建 / 跳过计数。
type DemoSeedStat struct {
	KB        int `json:"kb"`
	Prompts   int `json:"prompts"`
	Workflows int `json:"workflows"`
	Apps      int `json:"apps"`
	Guards    int `json:"guards"`
	EvalSets  int `json:"evalSets"`
	EvalCases int `json:"evalCases"`
}

// DemoSeedResult 是一次演示数据种子的结果统计。
type DemoSeedResult struct {
	Created DemoSeedStat `json:"created"`
	Skipped DemoSeedStat `json:"skipped"`
}

// ---- 纯函数：样板定义（可单测） ----

type demoPromptDef struct {
	Name         string
	Scene        string
	SystemPrompt string
}

// demoPrompts 是 3 个开箱即用的场景提示词模板（客服 / HR / IT 帮助台）。
func demoPrompts() []demoPromptDef {
	return []demoPromptDef{
		{
			Name:         "演示·客服",
			Scene:        "customer-service",
			SystemPrompt: "你是品牌在线客服助手。回答要礼貌、简洁，优先依据检索到的知识库内容作答；没有依据时如实说明，并建议转人工。",
		},
		{
			Name:         "演示·HR",
			Scene:        "hr",
			SystemPrompt: "你是公司人力资源助手。依据知识库回答考勤、假期、报销、入职等问题；涉及个人隐私或法律争议时，提示咨询 HR 专员。",
		},
		{
			Name:         "演示·IT 帮助台",
			Scene:        "it-helpdesk",
			SystemPrompt: "你是 IT 帮助台助手。依据知识库回答账号、网络、办公软件等问题，尽量给出分步骤操作指引；无法解决时提示提交工单。",
		},
	}
}

type demoWorkflowDef struct {
	Name        string
	Description string
}

// demoWorkflows 是 2 个场景工作流（客服问答 / HR 问答），共用同一张最小合法图。
func demoWorkflows() []demoWorkflowDef {
	return []demoWorkflowDef{
		{Name: "演示工作流·客服问答", Description: "最小可用编排：start → 知识检索 → 重排 → 大模型 → 回答 → end。"},
		{Name: "演示工作流·HR 问答", Description: "最小可用编排示例（HR 场景），图结构与客服问答一致。"},
	}
}

type demoAppDef struct {
	Name         string
	Description  string
	Mode         string
	SystemPrompt string
	Greeting     string
}

// demoApps 是 2 个演示应用：一个简易问答、一个关联工作流。
func demoApps() []demoAppDef {
	return []demoAppDef{
		{
			Name:         "演示应用·简易",
			Description:  "简易问答应用：直接选择知识库即可对话。",
			Mode:         demoModeSimple,
			SystemPrompt: "你是知识库问答助手，请只依据检索到的资料回答。",
			Greeting:     "你好，我是演示问答助手，请问有什么可以帮你？",
		},
		{
			Name:        "演示应用·工作流",
			Description: "工作流应用：走编排好的最小工作流。",
			Mode:        demoModeWorkflow,
			Greeting:    "你好，我是演示工作流助手。",
		},
	}
}

type demoCaseDef struct {
	Question string
	Expected string
}

// demoEvalCases 是评测集里的 2 条示例用例。
func demoEvalCases() []demoCaseDef {
	return []demoCaseDef{
		{Question: "如何退货？", Expected: "在订单页提交退货申请，7 天内无理由退货。"},
		{Question: "发票怎么开？", Expected: "在订单详情页点击“申请开票”，填写抬头后电子发票会发送到邮箱。"},
	}
}

// demoGraphJSON 生成工作流图 JSON：start → knowledge-retrieval → rerank → llm → answer → end 的最小合法图。
// 直接构造 ragorch.Graph 并调用其 Validate，保证字段名与校验规则完全对齐。
func demoGraphJSON() (string, error) {
	g := ragorch.Graph{
		Nodes: []ragorch.GraphNode{
			{ID: "start", Type: ragorch.NodeStart, Data: map[string]any{}},
			{ID: "retrieval", Type: ragorch.NodeRetrieval, Data: map[string]any{"query": "{{question}}", "topK": 5}},
			{ID: "rerank", Type: ragorch.NodeRerank, Data: map[string]any{}},
			{ID: "llm", Type: ragorch.NodeLLM, Data: map[string]any{"prompt": "{{question}}", "system": "你是知识库问答助手。", "temperature": 0.2}},
			{ID: "answer", Type: ragorch.NodeAnswer, Data: map[string]any{"answer": "{{llm.text}}"}},
			{ID: "end", Type: ragorch.NodeEnd, Data: map[string]any{}},
		},
		Edges: []ragorch.GraphEdge{
			{ID: "e1", Source: "start", Target: "retrieval"},
			{ID: "e2", Source: "retrieval", Target: "rerank"},
			{ID: "e3", Source: "rerank", Target: "llm"},
			{ID: "e4", Source: "llm", Target: "answer"},
			{ID: "e5", Source: "answer", Target: "end"},
		},
	}
	if errs := g.Validate(); len(errs) > 0 {
		return "", fmt.Errorf("演示工作流图非法: %s", strings.Join(errs, "; "))
	}
	b, err := json.Marshal(g)
	if err != nil {
		return "", fmt.Errorf("序列化演示工作流图失败: %w", err)
	}
	return string(b), nil
}

// demoCaseKey 是用例的判重键：同一评测集内问题相同即视为同一条。
func demoCaseKey(setID idgen.ID, question string) string {
	return setID.String() + "|" + strings.TrimSpace(question)
}

// ---- 服务层 ----

// SeedDemo 一键种入演示 / 样板数据，幂等（重复调用只统计跳过，不重复插入）。
// 整个过程在一个事务里完成，任一环节出错即整体回滚并返回清晰错误；各表都带 tenant_id，
// 由上下文里的租户自动带上。
func (s *Service) SeedDemo(ctx context.Context) (*DemoSeedResult, error) {
	if s.db == nil {
		return nil, errors.New("数据库未初始化，无法种入演示数据")
	}
	res := &DemoSeedResult{}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		kbID, err := seedDemoKB(tx, res)
		if err != nil {
			return err
		}
		if err := seedDemoPrompts(tx, res); err != nil {
			return err
		}
		wfID, err := seedDemoWorkflows(tx, res)
		if err != nil {
			return err
		}
		if err := seedDemoApps(tx, res, kbID, wfID); err != nil {
			return err
		}
		if err := seedDemoGuard(tx, res); err != nil {
			return err
		}
		return seedDemoEval(tx, res, kbID)
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// demoNameExists 判断表内是否已有同名样板行（同名即视为已存在，幂等跳过）。
func demoNameExists(tx *gorm.DB, model any, name string) (bool, error) {
	var n int64
	if err := tx.Model(model).Where("name = ?", name).Count(&n).Error; err != nil {
		return false, fmt.Errorf("判重失败（name=%q）: %w", name, err)
	}
	return n > 0, nil
}

// idStringList 把单个 ID 转成字符串切片（0 返回 nil）。
func idStringList(id idgen.ID) []string {
	if id == 0 {
		return nil
	}
	return []string{id.String()}
}

func seedDemoKB(tx *gorm.DB, res *DemoSeedResult) (idgen.ID, error) {
	exists, err := demoNameExists(tx, &ragkb.KB{}, demoKBName)
	if err != nil {
		return 0, err
	}
	if exists {
		var kb ragkb.KB
		if err := tx.Where("name = ?", demoKBName).First(&kb).Error; err != nil {
			return 0, err
		}
		res.Skipped.KB++
		return kb.ID, nil
	}
	kb := &ragkb.KB{
		Name:        demoKBName,
		Description: "新装平台的演示用空知识库（未接引擎、未摄取文档）。 " + demoMark,
		Status:      ragkb.StatusPending,
	}
	if err := tx.Create(kb).Error; err != nil {
		return 0, fmt.Errorf("创建演示知识库失败: %w", err)
	}
	res.Created.KB++
	return kb.ID, nil
}

func seedDemoPrompts(tx *gorm.DB, res *DemoSeedResult) error {
	for _, p := range demoPrompts() {
		exists, err := demoNameExists(tx, &demoPromptTemplate{}, p.Name)
		if err != nil {
			return err
		}
		if exists {
			res.Skipped.Prompts++
			continue
		}
		m := &demoPromptTemplate{
			Name:         p.Name,
			Scene:        p.Scene,
			SystemPrompt: p.SystemPrompt + "\n\n(" + demoMark + ")",
			Enabled:      true,
		}
		if err := tx.Create(m).Error; err != nil {
			return fmt.Errorf("创建演示提示词模板 %q 失败: %w", p.Name, err)
		}
		res.Created.Prompts++
	}
	return nil
}

func seedDemoWorkflows(tx *gorm.DB, res *DemoSeedResult) (idgen.ID, error) {
	graph, err := demoGraphJSON()
	if err != nil {
		return 0, err
	}
	var firstID idgen.ID
	for i, w := range demoWorkflows() {
		exists, err := demoNameExists(tx, &ragorch.Workflow{}, w.Name)
		if err != nil {
			return 0, err
		}
		if exists {
			var cur ragorch.Workflow
			if err := tx.Where("name = ?", w.Name).First(&cur).Error; err != nil {
				return 0, err
			}
			if i == 0 {
				firstID = cur.ID
			}
			res.Skipped.Workflows++
			continue
		}
		wf := &ragorch.Workflow{
			Name:        w.Name,
			Description: w.Description + " " + demoMark,
			Graph:       graph,
			Version:     1,
			Status:      ragorch.WorkflowStatusPublished,
			Enabled:     true,
		}
		if err := tx.Create(wf).Error; err != nil {
			return 0, fmt.Errorf("创建演示工作流 %q 失败: %w", w.Name, err)
		}
		ver := &ragorch.WorkflowVersion{
			WorkflowID: wf.ID,
			Version:    1,
			Graph:      graph,
			Note:       "演示初始版本 " + demoMark,
			Status:     ragorch.WorkflowStatusPublished,
		}
		if err := tx.Create(ver).Error; err != nil {
			return 0, fmt.Errorf("创建演示工作流 %q 的版本快照失败: %w", w.Name, err)
		}
		if i == 0 {
			firstID = wf.ID
		}
		res.Created.Workflows++
	}
	return firstID, nil
}

func seedDemoApps(tx *gorm.DB, res *DemoSeedResult, kbID, wfID idgen.ID) error {
	kbIDs := encodeStrings(idStringList(kbID))
	for _, a := range demoApps() {
		exists, err := demoNameExists(tx, &demoApp{}, a.Name)
		if err != nil {
			return err
		}
		if exists {
			res.Skipped.Apps++
			continue
		}
		m := &demoApp{
			Name:         a.Name,
			Description:  a.Description + " " + demoMark,
			Mode:         a.Mode,
			SystemPrompt: a.SystemPrompt,
			Greeting:     a.Greeting,
			Enabled:      true,
		}
		if a.Mode == demoModeWorkflow {
			m.WorkflowID = wfID
		} else {
			m.KBIDs = kbIDs
			m.TopK = 5
		}
		if err := tx.Create(m).Error; err != nil {
			return fmt.Errorf("创建演示应用 %q 失败: %w", a.Name, err)
		}
		res.Created.Apps++
	}
	return nil
}

// seedDemoGuard 种入一个示例护栏策略。护栏表（biz_rag_guard_policy）没有可放标记的自由文本列，
// 因此仅按固定名称判重。
func seedDemoGuard(tx *gorm.DB, res *DemoSeedResult) error {
	exists, err := demoNameExists(tx, &GuardPolicy{}, demoGuardName)
	if err != nil {
		return err
	}
	if exists {
		res.Skipped.Guards++
		return nil
	}
	m := &GuardPolicy{
		Name:           demoGuardName,
		SensitiveWords: "违禁词\n内幕消息\n赌博\n暴力",
		MaskPII:        true,
		Injection:      true,
		Enabled:        true,
	}
	if err := tx.Create(m).Error; err != nil {
		return fmt.Errorf("创建演示护栏策略失败: %w", err)
	}
	res.Created.Guards++
	return nil
}

func seedDemoEval(tx *gorm.DB, res *DemoSeedResult, kbID idgen.ID) error {
	var set EvalSet
	err := tx.Where("name = ?", demoEvalSetName).First(&set).Error
	var setID idgen.ID
	switch {
	case err == nil:
		setID = set.ID
		res.Skipped.EvalSets++
	case errors.Is(err, gorm.ErrRecordNotFound):
		m := &EvalSet{Name: demoEvalSetName, Description: "演示用回归评测集（含 2 条示例用例）。 " + demoMark}
		if err := tx.Create(m).Error; err != nil {
			return fmt.Errorf("创建演示评测集失败: %w", err)
		}
		setID = m.ID
		res.Created.EvalSets++
	default:
		return err
	}

	kbIDs := encodeStrings(idStringList(kbID))
	for _, c := range demoEvalCases() {
		var n int64
		if err := tx.Model(&EvalCase{}).Where("set_id = ? AND question = ?", int64(setID), strings.TrimSpace(c.Question)).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			res.Skipped.EvalCases++
			continue
		}
		m := &EvalCase{SetID: setID, Question: strings.TrimSpace(c.Question), Expected: c.Expected, KBIDs: kbIDs}
		if err := tx.Create(m).Error; err != nil {
			return fmt.Errorf("创建演示用例 %q 失败: %w", c.Question, err)
		}
		res.Created.EvalCases++
	}
	return nil
}

// SeedDemo POST /ragops/demo/seed —— 幂等种入演示 / 样板数据，返回创建 / 跳过统计。
func (h *Handler) SeedDemo(c *gin.Context) {
	v, err := h.svc.SeedDemo(c.Request.Context())
	respond(c, v, err)
}
