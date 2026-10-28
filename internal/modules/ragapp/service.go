package ragapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/internal/modules/ragorch"
	"nextrag--git/internal/ragpipeline"
	"nextrag--git/pkg/idgen"
)

// Service 是应用业务层：应用 / 发布 / 合规 / 灰度 CRUD + 公开问答。
type Service struct{ db *gorm.DB }

// NewService 创建服务。
func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func (s *Service) get(ctx context.Context, id idgen.ID) (*App, error) {
	var m App
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

func toView(m *App) View {
	return View{
		ID: m.ID, Name: m.Name, Description: m.Description, Mode: m.Mode, KBIDs: parseKBIDs(m.KBIDs),
		SystemPrompt: m.SystemPrompt, Model: m.Model, TopK: m.TopK, WorkflowID: m.WorkflowID,
		Greeting: m.Greeting, BrandColor: m.BrandColor, BrandLogoURL: m.BrandLogoURL, HideBranding: m.HideBranding,
		Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// List 应用分页列表。
func (s *Service) List(ctx context.Context, q ListQuery) ([]View, int64, error) {
	base := s.db.WithContext(ctx).Model(&App{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("(name LIKE ? OR description LIKE ?)", likeArg(kw), likeArg(kw))
	}
	if m := strings.TrimSpace(q.Mode); m != "" {
		base = base.Where("mode = ?", m)
	}
	if q.Enabled != nil {
		base = base.Where("enabled = ?", *q.Enabled)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []App
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]View, len(rows))
	for i := range rows {
		out[i] = toView(&rows[i])
	}
	return out, total, nil
}

// Get 应用详情。
func (s *Service) Get(ctx context.Context, id idgen.ID) (*View, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toView(m)
	return &v, nil
}

// Save 新增（id=0）或修改应用。
func (s *Service) Save(ctx context.Context, id idgen.ID, f Form) (*View, error) {
	var m App
	if id != 0 {
		cur, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		m = *cur
	}
	m.Name = strings.TrimSpace(f.Name)
	m.Description = f.Description
	m.Mode = strings.TrimSpace(f.Mode)
	if m.Mode == "" {
		m.Mode = ModeSimple
	}
	m.KBIDs = kbIDsText(f.KBIDs)
	m.SystemPrompt = f.SystemPrompt
	m.Model = strings.TrimSpace(f.Model)
	m.TopK = f.TopK
	m.WorkflowID = f.WorkflowID
	m.Greeting = f.Greeting
	m.BrandColor = normalizeBrandColor(f.BrandColor)
	m.BrandLogoURL = strings.TrimSpace(f.BrandLogoURL)
	m.HideBranding = f.HideBranding
	m.Enabled = f.Enabled
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := toView(&m)
	return &v, nil
}

// Delete 删除应用（连同其发布记录）。
func (s *Service) Delete(ctx context.Context, ids []idgen.ID) error {
	out := ids64(ids)
	db := s.db.WithContext(ctx)
	if err := db.Where("app_id IN ?", out).Delete(&Publish{}).Error; err != nil {
		return err
	}
	return db.Where("id IN ?", out).Delete(&App{}).Error
}

// --- 发布 ---

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func publishView(p *Publish, base string) PublishView {
	root := strings.TrimRight(base, "/")
	page := root + "/api/v1/ragapps/public/" + p.Token
	iframe := "<iframe src=\"" + page + "\" style=\"width:100%;height:640px;border:0\"></iframe>"
	script := "<script src=\"" + root + "/api/v1/ragapps/public/widget.js?token=" + p.Token + "\" async></script>"
	return PublishView{
		ID: p.ID, AppID: p.AppID, Token: p.Token, Channel: p.Channel, Enabled: p.Enabled,
		ExpireAt: p.ExpireAt, VisitCount: p.VisitCount,
		URL: page, AskURL: page + "/ask", IFrame: iframe, Script: script,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// Publish 为应用生成一条发布记录。
func (s *Service) Publish(ctx context.Context, appID idgen.ID, channel string, expireAt *string, base string) (*PublishView, error) {
	if _, err := s.get(ctx, appID); err != nil {
		return nil, err
	}
	channel = strings.TrimSpace(channel)
	if channel == "" {
		channel = ChannelWeb
	}
	exp, err := parseTime(expireAt)
	if err != nil {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid expireAt")
	}
	db := s.db.WithContext(ctx)
	for i := 0; i < 3; i++ {
		tok, err := newToken()
		if err != nil {
			return nil, err
		}
		p := Publish{AppID: appID, Token: tok, Channel: channel, Enabled: true, ExpireAt: exp}
		if err := db.Create(&p).Error; err == nil {
			v := publishView(&p, base)
			return &v, nil
		}
	}
	return nil, response.Internal()
}

// Unpublish 删除一条发布记录（发布记录 id 全局唯一，限定当前租户）。
func (s *Service) Unpublish(ctx context.Context, pubID idgen.ID) error {
	res := s.db.WithContext(ctx).Where("id = ?", int64(pubID)).Delete(&Publish{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return response.NotFound("error.not_found")
	}
	return nil
}

// ListPublishes 列出应用的发布记录。
func (s *Service) ListPublishes(ctx context.Context, appID idgen.ID, base string) ([]PublishView, error) {
	if _, err := s.get(ctx, appID); err != nil {
		return nil, err
	}
	var rows []Publish
	if err := s.db.WithContext(ctx).Where("app_id = ?", int64(appID)).Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]PublishView, len(rows))
	for i := range rows {
		out[i] = publishView(&rows[i], base)
	}
	return out, nil
}

// IncrementVisit 累加发布页访问次数（尽力而为，不阻断渲染）。
func (s *Service) IncrementVisit(ctx context.Context, pubID idgen.ID) {
	_ = s.db.WithContext(ctx).Model(&Publish{}).Where("id = ?", int64(pubID)).
		UpdateColumn("visit_count", gorm.Expr("visit_count + 1")).Error
}

// --- 统一合规档案 CRUD ---

func (s *Service) getCompliance(ctx context.Context, id idgen.ID) (*ComplianceProfile, error) {
	var m ComplianceProfile
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

func complianceView(m *ComplianceProfile) ComplianceView {
	return ComplianceView{ID: m.ID, Name: m.Name, AILabelEnabled: m.AILabelEnabled, LabelText: m.LabelText,
		Watermark: m.Watermark, Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// ListCompliance 合规档案分页列表。
func (s *Service) ListCompliance(ctx context.Context, q ComplianceQuery) ([]ComplianceView, int64, error) {
	base := s.db.WithContext(ctx).Model(&ComplianceProfile{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("name LIKE ?", likeArg(kw))
	}
	if q.Enabled != nil {
		base = base.Where("enabled = ?", *q.Enabled)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ComplianceProfile
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]ComplianceView, len(rows))
	for i := range rows {
		out[i] = complianceView(&rows[i])
	}
	return out, total, nil
}

// GetCompliance 合规档案详情。
func (s *Service) GetCompliance(ctx context.Context, id idgen.ID) (*ComplianceView, error) {
	m, err := s.getCompliance(ctx, id)
	if err != nil {
		return nil, err
	}
	v := complianceView(m)
	return &v, nil
}

// SaveCompliance 新增 / 修改合规档案。
func (s *Service) SaveCompliance(ctx context.Context, id idgen.ID, f ComplianceForm) (*ComplianceView, error) {
	var m ComplianceProfile
	if id != 0 {
		cur, err := s.getCompliance(ctx, id)
		if err != nil {
			return nil, err
		}
		m = *cur
	}
	m.Name = strings.TrimSpace(f.Name)
	m.AILabelEnabled = f.AILabelEnabled
	m.LabelText = strings.TrimSpace(f.LabelText)
	m.Watermark = f.Watermark
	m.Enabled = f.Enabled
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := complianceView(&m)
	return &v, nil
}

// DeleteCompliance 删除合规档案。
func (s *Service) DeleteCompliance(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&ComplianceProfile{}).Error
}

// defaultLabel 返回公开回答要追加的 AI 生成内容标识：启用且开启标识的档案优先，否则内置文案。
func (s *Service) defaultLabel(ctx context.Context) string {
	var m ComplianceProfile
	err := s.db.WithContext(ctx).Where("enabled = ?", true).Order("id ASC").First(&m).Error
	if err != nil {
		return DefaultAILabel
	}
	if !m.AILabelEnabled {
		return ""
	}
	if strings.TrimSpace(m.LabelText) == "" {
		return DefaultAILabel
	}
	return strings.TrimSpace(m.LabelText)
}

// --- 灰度实验 CRUD ---

func (s *Service) getABTest(ctx context.Context, id idgen.ID) (*ABTest, error) {
	var m ABTest
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

func abTestView(m *ABTest) ABTestView {
	return ABTestView{ID: m.ID, Name: m.Name, AppID: m.AppID, VariantA: m.VariantA, VariantB: m.VariantB,
		Metric: m.Metric, Status: m.Status, Result: m.Result, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// ListABTests 灰度实验分页列表。
func (s *Service) ListABTests(ctx context.Context, q ABTestQuery) ([]ABTestView, int64, error) {
	base := s.db.WithContext(ctx).Model(&ABTest{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("name LIKE ?", likeArg(kw))
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	if q.AppID != 0 {
		base = base.Where("app_id = ?", int64(q.AppID))
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ABTest
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]ABTestView, len(rows))
	for i := range rows {
		out[i] = abTestView(&rows[i])
	}
	return out, total, nil
}

// GetABTest 灰度实验详情。
func (s *Service) GetABTest(ctx context.Context, id idgen.ID) (*ABTestView, error) {
	m, err := s.getABTest(ctx, id)
	if err != nil {
		return nil, err
	}
	v := abTestView(m)
	return &v, nil
}

// SaveABTest 新增 / 修改灰度实验。
func (s *Service) SaveABTest(ctx context.Context, id idgen.ID, f ABTestForm) (*ABTestView, error) {
	var m ABTest
	if id != 0 {
		cur, err := s.getABTest(ctx, id)
		if err != nil {
			return nil, err
		}
		m = *cur
	}
	m.Name = strings.TrimSpace(f.Name)
	m.AppID = f.AppID
	m.VariantA = jsonTextOrEmpty(f.VariantA)
	m.VariantB = jsonTextOrEmpty(f.VariantB)
	m.Metric = strings.TrimSpace(f.Metric)
	m.Status = strings.TrimSpace(f.Status)
	if m.Status == "" {
		m.Status = ABStatusDraft
	}
	m.Result = jsonTextOrEmpty(f.Result)
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := abTestView(&m)
	return &v, nil
}

// DeleteABTest 删除灰度实验。
func (s *Service) DeleteABTest(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&ABTest{}).Error
}

// --- 公开访问 ---

// resolvePublish 按 token 查发布记录：token 是对外凭据，需跳过租户隔离，再校验启用与过期。
func (s *Service) resolvePublish(ctx context.Context, token string) (*Publish, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, response.NotFound("error.not_found")
	}
	var p Publish
	err := s.db.WithContext(tenant.Skip(ctx)).Where("token = ? AND enabled = ?", token, true).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	if p.ExpireAt != nil && p.ExpireAt.Before(nowUTC()) {
		return nil, response.Forbidden("error.forbidden").WithMsg("publish token expired")
	}
	return &p, nil
}

// ResolvePublic 校验 token 并返回（切到归属租户的）应用；应用停用时拒绝。
func (s *Service) ResolvePublic(ctx context.Context, token string) (context.Context, *App, *Publish, error) {
	p, err := s.resolvePublish(ctx, token)
	if err != nil {
		return ctx, nil, nil, err
	}
	tctx := tenant.With(ctx, p.TenantID)
	app, err := s.get(tctx, p.AppID)
	if err != nil {
		return tctx, nil, p, err
	}
	if !app.Enabled {
		return tctx, nil, p, response.Forbidden("error.forbidden").WithMsg("app disabled")
	}
	return tctx, app, p, nil
}

// AskPublic 公开问答（非流式）。
func (s *Service) AskPublic(ctx context.Context, token, question string) (*AskResult, error) {
	return s.askPublic(ctx, token, question, nil)
}

// AskApp 按应用配置同步回答（供批量任务 / 内部调用复用）：workflow 模式且已绑定工作流时走 ragorch DAG，
// 否则走统一检索问答（ragpipeline）；口径与公开问答一致（同样的引用与无依据拒答），但不做灰度分流，保证结果可复现。
func (s *Service) AskApp(ctx context.Context, appID idgen.ID, question string) (*AskResult, error) {
	app, err := s.get(ctx, appID)
	if err != nil {
		return nil, err
	}
	if resolveMode(app.Mode, app.WorkflowID) == ModeWorkflow {
		if res, werr := ragorch.NewService(s.db).RunOnce(ctx, app.WorkflowID, question); werr == nil && strings.TrimSpace(res.Answer) != "" {
			label := s.defaultLabel(ctx)
			content := res.Answer
			if label != "" {
				content = content + "\n\n" + label
			}
			return &AskResult{Answer: content, Citations: convertCitations(res.Citations), AILabel: label, Mode: ModeWorkflow}, nil
		}
	}
	req := ragpipeline.Request{
		KBIDs:        parseKBIDs(app.KBIDs),
		Question:     strings.TrimSpace(question),
		SystemPrompt: app.SystemPrompt,
		TopK:         app.TopK,
	}
	ans, err := ragpipeline.Ask(ctx, ragpipeline.Deps{DB: s.db}, req)
	if err != nil {
		return nil, response.New(http.StatusBadGateway, "ragapp.error.ask_failed").Wrap(err)
	}
	label := s.defaultLabel(ctx)
	content := ans.Content
	if label != "" {
		content = content + "\n\n" + label
	}
	return &AskResult{Answer: content, Citations: ans.Citations, AILabel: label, Mode: ans.Mode}, nil
}

// AskPublicStream 公开问答（流式）：逐段回调 onDelta，最终仍返回带标识的完整结果。
func (s *Service) AskPublicStream(ctx context.Context, token, question string, onDelta func(string) error) (*AskResult, error) {
	return s.askPublic(ctx, token, question, onDelta)
}

func (s *Service) askPublic(ctx context.Context, token, question string, onDelta func(string) error) (*AskResult, error) {
	tctx, app, _, err := s.ResolvePublic(ctx, token)
	if err != nil {
		return nil, err
	}
	// 灰度：应用有「运行中」的 A/B 实验时选一个变体，覆盖默认参数（提示词 / topk / 图版本）。
	ab := s.chooseVariant(tctx, app.ID)
	systemPrompt, topk, wfID := abApply(ab.Config, app.SystemPrompt, app.TopK, app.WorkflowID)

	if resolveMode(app.Mode, wfID) == ModeWorkflow {
		if res, werr := ragorch.NewService(s.db).RunOnce(tctx, wfID, question); werr == nil && strings.TrimSpace(res.Answer) != "" {
			label := s.defaultLabel(tctx)
			content := res.Answer
			if label != "" {
				content = content + "\n\n" + label
			}
			if onDelta != nil {
				for _, piece := range streamPieces(res.Answer) {
					if err := onDelta(piece); err != nil {
						break
					}
				}
			}
			s.recordAB(tctx, ab.TestID, ab.Variant, len([]rune(res.Answer)), len(res.Citations), false)
			return &AskResult{Answer: content, Citations: convertCitations(res.Citations), AILabel: label, Mode: ModeWorkflow, Variant: ab.Variant}, nil
		}
		// 工作流未配置 / 执行失败 / 未产出答案：降级到统一的 ragpipeline 兜底，保证对外可用。
	}
	req := ragpipeline.Request{
		KBIDs:        parseKBIDs(app.KBIDs),
		Question:     strings.TrimSpace(question),
		SystemPrompt: systemPrompt,
		TopK:         topk,
	}
	var ans *ragpipeline.Answer
	if onDelta != nil {
		ans, err = ragpipeline.Stream(tctx, ragpipeline.Deps{DB: s.db}, req, onDelta)
	} else {
		ans, err = ragpipeline.Ask(tctx, ragpipeline.Deps{DB: s.db}, req)
	}
	if err != nil {
		return nil, response.New(http.StatusBadGateway, "ragapp.error.ask_failed").Wrap(err)
	}
	label := s.defaultLabel(tctx)
	content := ans.Content
	if label != "" {
		content = content + "\n\n" + label
	}
	refused := ans.Mode == ragpipeline.ModeNoEvidence
	s.recordAB(tctx, ab.TestID, ab.Variant, len([]rune(ans.Content)), len(ans.Citations), refused)
	return &AskResult{Answer: content, Citations: ans.Citations, AILabel: label, Mode: ans.Mode, Variant: ab.Variant}, nil
}

// brandColorRe 只接受 #rgb / #rrggbb 十六进制色值，避免把任意字符串注入到 CSS。
var brandColorRe = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// normalizeBrandColor 规整品牌色：非法或缺失返回空串（前端用默认色）。
func normalizeBrandColor(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "#") {
		s = "#" + s
	}
	if brandColorRe.MatchString(s) {
		return strings.ToLower(s)
	}
	return ""
}
