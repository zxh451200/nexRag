// templates.go —— 场景模板（「三步向导」第一步的可选项）：一键建库 + 建应用（可选发布）。
// 与 ragagent 的工具市场一致，是内置静态目录（复用 biz_rag_kb / biz_rag_app / biz_rag_app_publish，无新表）。
package ragapp

import (
	"context"
	"strings"

	"nextrag--git/core/response"
	"nextrag--git/internal/modules/ragkb"
	"nextrag--git/pkg/idgen"
)

// ScenarioTemplate 是一个预置场景模板：给出创建知识库 / 应用所需的默认参数。
type ScenarioTemplate struct {
	Key          string   `json:"key"`
	Name         string   `json:"name"`
	Category     string   `json:"category"`
	Description  string   `json:"description"`
	SuggestKB    string   `json:"suggestKb"`
	SuggestApp   string   `json:"suggestApp"`
	SystemPrompt string   `json:"systemPrompt"`
	TopK         int      `json:"topk"`
	Greeting     string   `json:"greeting"`
	Tags         []string `json:"tags"`
	Questions    []string `json:"questions"`
}

// scenarioTemplates 是内置场景模板目录（规划里的客服 / HR / IT 帮助台 / 合同 / 售后 / 培训）。
var scenarioTemplates = []ScenarioTemplate{
	{
		Key: "customer-service", Name: "智能客服", Category: "customer-service",
		Description: "面向外部客户的售前 / 售后答疑：回答强制附引用，知识库无依据时拒答并建议转人工。",
		SuggestKB:   "客服知识库", SuggestApp: "智能客服",
		SystemPrompt: "你是企业客服助手。只能依据检索到的知识库内容作答，并逐条给出引用；知识库没有依据时明确说明无法回答，并建议转人工。语气礼貌、简洁，不要编造。",
		TopK:         6, Greeting: "您好，我是智能客服，请描述您的问题。",
		Tags:      []string{"客服", "FAQ"},
		Questions: []string{"退换货政策是什么？", "如何查询订单状态？"},
	},
	{
		Key: "hr", Name: "HR 助手", Category: "hr",
		Description: "面向员工的制度 / 假期 / 薪酬政策问答，答案带出处，涉密问题提示走人工。",
		SuggestKB:   "人事制度知识库", SuggestApp: "HR 助手",
		SystemPrompt: "你是企业 HR 助手。依据人事制度知识库回答员工的制度类问题，并给出制度出处；涉及个人薪酬明细、纪律处分等敏感事项时，说明需联系 HR 人工处理，不臆测。",
		TopK:         5, Greeting: "您好，我是 HR 助手，可咨询制度、假期、流程等问题。",
		Tags:      []string{"HR", "制度"},
		Questions: []string{"年假有多少天？", "入职需要提交哪些材料？"},
	},
	{
		Key: "it-helpdesk", Name: "IT 帮助台", Category: "it",
		Description: "IT 自助排障：常见故障 / 账号 / VPN / 办公软件问题的自助解答与工单分流。",
		SuggestKB:   "IT 运维知识库", SuggestApp: "IT 帮助台",
		SystemPrompt: "你是企业 IT 帮助台助手。依据运维知识库给出排障步骤，按 1/2/3 列出，并注明适用场景；知识库没有对应条目时给出通用排查建议并提示创建工单。",
		TopK:         6, Greeting: "您好，我是 IT 帮助台，请描述遇到的故障。",
		Tags:      []string{"IT", "运维", "排障"},
		Questions: []string{"VPN 连不上怎么办？", "如何重置域账号密码？"},
	},
	{
		Key: "contract", Name: "合同助手", Category: "legal",
		Description: "合同 / 法务条款问答：条款定位与摘要，强调不构成法律意见。",
		SuggestKB:   "合同条款知识库", SuggestApp: "合同助手",
		SystemPrompt: "你是合同审阅辅助助手。依据合同条款知识库定位并摘要相关条款，注明条款编号与出处；不提供法律意见，重要决策请咨询法务。",
		TopK:         8, Greeting: "您好，我是合同助手，可查询合同条款与约定。",
		Tags:      []string{"合同", "法务"},
		Questions: []string{"违约责任如何约定？", "付款周期是多久？"},
	},
	{
		Key: "aftersales", Name: "售后支持", Category: "aftersales",
		Description: "产品售后：安装 / 保修 / 维修 / 备件问题解答，附引用并可转工单。",
		SuggestKB:   "售后知识库", SuggestApp: "售后支持",
		SystemPrompt: "你是产品售后助手。依据售后知识库回答安装、保修、维修与备件问题，附上出处；无法定位时询问机型 / 订单号并建议提交售后工单。",
		TopK:         6, Greeting: "您好，我是售后支持，请提供产品型号与问题。",
		Tags:      []string{"售后", "保修"},
		Questions: []string{"保修期是多久？", "如何申请上门维修？"},
	},
	{
		Key: "training", Name: "培训助理", Category: "training",
		Description: "内部培训：课程 / 认证 / 学习路径咨询，按角色给出学习建议并附出处。",
		SuggestKB:   "培训知识库", SuggestApp: "培训助理",
		SystemPrompt: "你是企业内部培训助理。依据培训知识库回答课程、认证与学习路径问题，按岗位 / 角色给出建议并注明出处；不清楚时引导联系培训管理员。",
		TopK:         5, Greeting: "您好，我是培训助理，可咨询课程与学习路径。",
		Tags:      []string{"培训", "学习"},
		Questions: []string{"新员工必修哪些课？", "有哪些认证可以考？"},
	},
}

// findTemplate 按 key 查模板。
func findTemplate(key string) (ScenarioTemplate, bool) {
	k := strings.TrimSpace(key)
	for _, tpl := range scenarioTemplates {
		if tpl.Key == k {
			return tpl, true
		}
	}
	return ScenarioTemplate{}, false
}

// ListTemplates 返回全部场景模板（供「三步向导」选择）。
func (s *Service) ListTemplates() []ScenarioTemplate { return scenarioTemplates }

// ApplyTemplate 按模板落地：建库（或复用已有库）→ 建应用（可选发布）。
// 复用 ragkb / ragapp 既有逻辑，不新增表；返回落地的 app / kb（及可选 publish）。
func (s *Service) ApplyTemplate(ctx context.Context, key string, f TemplateApplyForm, base string) (*TemplateApplyView, error) {
	tpl, ok := findTemplate(key)
	if !ok {
		return nil, response.BadRequest("error.bad_request")
	}
	kbSvc := ragkb.NewService(s.db)
	var kbID idgen.ID
	var kbName string
	createdKB := false
	if f.KbID != 0 {
		v, err := kbSvc.Get(ctx, f.KbID)
		if err != nil {
			return nil, err
		}
		kbID, kbName = v.ID, v.Name
	} else {
		name := strings.TrimSpace(f.KbName)
		if name == "" {
			name = tpl.SuggestKB
		}
		v, err := kbSvc.Save(ctx, 0, ragkb.Form{
			Name:         name,
			Description:  tpl.Name + "：由场景模板创建",
			Similarity:   0.2,
			VectorWeight: 0.7,
		})
		if err != nil {
			return nil, err
		}
		kbID, kbName, createdKB = v.ID, v.Name, true
	}
	appName := strings.TrimSpace(f.AppName)
	if appName == "" {
		appName = tpl.SuggestApp
	}
	appView, err := s.Save(ctx, 0, Form{
		Name:         appName,
		Description:  tpl.Description,
		Mode:         ModeSimple,
		KBIDs:        []idgen.ID{kbID},
		SystemPrompt: tpl.SystemPrompt,
		TopK:         tpl.TopK,
		Greeting:     tpl.Greeting,
		Enabled:      true,
	})
	if err != nil {
		// 补偿：建应用失败时删掉本次新建的库，避免留下空库（复用已有库时不动）。
		if createdKB {
			_ = kbSvc.Delete(ctx, []idgen.ID{kbID})
		}
		return nil, err
	}
	out := &TemplateApplyView{AppID: appView.ID, KbID: kbID, AppName: appView.Name, KbName: kbName, App: appView}
	if f.Publish {
		pv, err := s.Publish(ctx, appView.ID, ChannelWeb, nil, base)
		if err != nil {
			// 补偿：发布失败时回滚本次新建的应用与知识库（复用库不动）。
			_ = s.Delete(ctx, []idgen.ID{appView.ID})
			if createdKB {
				_ = kbSvc.Delete(ctx, []idgen.ID{kbID})
			}
			return nil, err
		}
		out.Publish = pv
	}
	return out, nil
}
