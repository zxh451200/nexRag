package ragops

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/internal/modules/ragapp"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragguard"
	"nextrag--git/internal/ragpipeline"
	"nextrag--git/internal/ragusage"
	"nextrag--git/pkg/excel"
	"nextrag--git/pkg/idgen"
)

// ---------------- 告警 ----------------

func toAlertRuleView(m *AlertRule) AlertRuleView {
	return AlertRuleView{ID: m.ID, Name: m.Name, Metric: m.Metric, Threshold: m.Threshold, Window: m.Window,
		Level: m.Level, Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func (f AlertRuleForm) apply(m *AlertRule) {
	m.Name = strings.TrimSpace(f.Name)
	m.Metric = strings.TrimSpace(f.Metric)
	m.Threshold = f.Threshold
	m.Window = strings.TrimSpace(f.Window)
	if m.Window == "" {
		m.Window = "1d"
	}
	m.Level = strings.TrimSpace(f.Level)
	if m.Level == "" {
		m.Level = "warning"
	}
	m.Enabled = f.Enabled
}

func toAlertEventView(m *AlertEvent) AlertEventView {
	return AlertEventView{ID: m.ID, RuleID: m.RuleID, Level: m.Level, Message: m.Message, Value: m.Value,
		Status: m.Status, TriggeredAt: m.TriggeredAt, CreatedAt: m.CreatedAt}
}

func (s *Service) getAlertRule(ctx context.Context, id idgen.ID) (*AlertRule, error) {
	var m AlertRule
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// ListAlertRules 分页列表。
func (s *Service) ListAlertRules(ctx context.Context, q ListQuery) ([]AlertRuleView, int64, error) {
	base := s.db.WithContext(ctx).Model(&AlertRule{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("name LIKE ?", likeArg(kw))
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []AlertRule
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]AlertRuleView, len(rows))
	for i := range rows {
		out[i] = toAlertRuleView(&rows[i])
	}
	return out, total, nil
}

// SaveAlertRule 新增（id=0）或修改。
func (s *Service) SaveAlertRule(ctx context.Context, id idgen.ID, f AlertRuleForm) (*AlertRuleView, error) {
	var m AlertRule
	if id != 0 {
		cur, err := s.getAlertRule(ctx, id)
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
	v := toAlertRuleView(&m)
	return &v, nil
}

// DeleteAlertRules 删除。
func (s *Service) DeleteAlertRules(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&AlertRule{}).Error
}

// ListAlertEvents 列出告警事件（可按 rule_id / status 过滤）。
func (s *Service) ListAlertEvents(ctx context.Context, q ListQuery) ([]AlertEventView, int64, error) {
	base := s.db.WithContext(ctx).Model(&AlertEvent{})
	if rid := parseIDs([]string{q.RuleID}); len(rid) > 0 {
		base = base.Where("rule_id = ?", int64(rid[0]))
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []AlertEvent
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]AlertEventView, len(rows))
	for i := range rows {
		out[i] = toAlertEventView(&rows[i])
	}
	return out, total, nil
}

// metricValue 计算某条规则的当前指标值（越大越"坏"）。
func (s *Service) metricValue(ctx context.Context, rule *AlertRule) (float64, string, error) {
	models := ragmodel.NewService(s.db)
	switch rule.Metric {
	case "engine_unavailable":
		if _, err := models.Engine(ctx); err != nil {
			return 1, "引擎不可用：" + err.Error(), nil
		}
		return 0, "引擎可用", nil
	case "model_unavailable":
		if _, err := models.LLMConfig(ctx); err != nil {
			return 1, "LLM 配置不可用：" + err.Error(), nil
		}
		return 0, "LLM 配置可用", nil
	case "ingest_fail_rate":
		return s.ingestFailRate(ctx)
	case "over_quota":
		rows, err := ragusage.QueryRange(ctx, s.db, dayBefore(windowDays(rule.Window)), today())
		if err != nil {
			return 0, "", err
		}
		sum := ragusage.SumRows(rows)
		return float64(sum.TotalTokens), fmt.Sprintf("窗口内 token 用量 %d", sum.TotalTokens), nil
	default:
		return 0, "", badReq("不支持的指标：" + rule.Metric)
	}
}

// ingestFailRate 从 ragdoc 表统计导入失败率；表不可用时返回 0（未联调）。
func (s *Service) ingestFailRate(ctx context.Context) (float64, string, error) {
	tid, _ := tenant.From(ctx)
	var row struct {
		Total  int64 `gorm:"column:total"`
		Failed int64 `gorm:"column:failed"`
	}
	err := s.db.WithContext(ctx).Table("ragdoc").
		Select("COUNT(*) AS total, COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END),0) AS failed").
		Where("tenant_id = ?", int64(tid)).Scan(&row).Error
	if err != nil {
		return 0, "ragdoc 表不可用（未联调）", nil
	}
	if row.Total == 0 {
		return 0, "ragdoc 无数据", nil
	}
	rate := float64(row.Failed) / float64(row.Total) * 100
	return rate, fmt.Sprintf("导入失败率 %.2f%%", rate), nil
}

// EvaluateAlert 评估单条规则；命中（value >= threshold）时写 alert_event。
func (s *Service) EvaluateAlert(ctx context.Context, id idgen.ID) (*EvaluateResult, error) {
	rule, err := s.getAlertRule(ctx, id)
	if err != nil {
		return nil, err
	}
	value, msg, err := s.metricValue(ctx, rule)
	if err != nil {
		return nil, err
	}
	res := &EvaluateResult{Metric: rule.Metric, Value: value, Message: msg}
	if !rule.Enabled {
		res.Message = msg + "（规则已停用，未判定）"
		return res, nil
	}
	if value >= rule.Threshold {
		res.Fired = true
		now := time.Now()
		ev := AlertEvent{RuleID: rule.ID, Level: rule.Level, Message: msg, Value: value, Status: EventOpen, TriggeredAt: &now}
		if err := s.db.WithContext(ctx).Create(&ev).Error; err != nil {
			return nil, err
		}
		v := toAlertEventView(&ev)
		res.Event = &v
	}
	return res, nil
}

// ---------------- 知识缺口 ----------------

func toGapView(m *GapAnalysis) GapView {
	return GapView{ID: m.ID, Day: m.Day, Question: m.Question, Hits: m.Hits, TopScore: m.TopScore,
		Cluster: m.Cluster, Status: m.Status, CreatedAt: m.CreatedAt}
}

// ListGaps 分页列出知识缺口（按命中次数升序，命中越少越"缺"）。
func (s *Service) ListGaps(ctx context.Context, q ListQuery) ([]GapView, int64, error) {
	base := s.db.WithContext(ctx).Model(&GapAnalysis{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("question LIKE ?", likeArg(kw))
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []GapAnalysis
	if err := base.Order("hits ASC, id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]GapView, len(rows))
	for i := range rows {
		out[i] = toGapView(&rows[i])
	}
	return out, total, nil
}

// CreateGap 手动登记一条知识缺口。
func (s *Service) CreateGap(ctx context.Context, f GapForm) (*GapView, error) {
	day := strings.TrimSpace(f.Day)
	if day == "" {
		day = today()
	}
	status := strings.TrimSpace(f.Status)
	if status == "" {
		status = GapOpen
	}
	m := GapAnalysis{Day: day, Question: strings.TrimSpace(f.Question), Hits: f.Hits, TopScore: f.TopScore,
		Cluster: strings.TrimSpace(f.Cluster), Status: status}
	if m.Cluster == "" {
		m.Cluster = clusterOf(m.Question)
	}
	if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	v := toGapView(&m)
	return &v, nil
}

// UpdateGapStatus 更新缺口状态（resolved 关闭 / ignored 忽略 / open 重新打开）。
func (s *Service) UpdateGapStatus(ctx context.Context, id idgen.ID, status string) (*GapView, error) {
	var m GapAnalysis
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	m.Status = status
	if err := s.db.WithContext(ctx).Save(&m).Error; err != nil {
		return nil, err
	}
	v := toGapView(&m)
	return &v, nil
}

// DeleteGaps 批量删除知识缺口。
func (s *Service) DeleteGaps(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&GapAnalysis{}).Error
}

// AnalyzeGaps 扫描低分 / 未命中（无引用）的助手回答，按天聚合生成缺口行；表不可用时给出提示。
func (s *Service) AnalyzeGaps(ctx context.Context) (*GapAnalyzeResult, error) {
	tid, _ := tenant.From(ctx)
	var rows []struct {
		Question string  `gorm:"column:question"`
		Hits     int64   `gorm:"column:hits"`
		TopScore float64 `gorm:"column:top_score"`
	}
	// biz_rag_message 无 score 列：答案行由 ragchat 写入 question 与 top_score（见迁移 026）。
	// 低分（<0.5）与未命中（top_score = 0，无引用）都算缺口；question 为空的行天然被排除。
	err := s.db.WithContext(ctx).Table("biz_rag_message").
		Select("question AS question, COUNT(*) AS hits, COALESCE(MAX(top_score),0) AS top_score").
		Where("tenant_id = ? AND question <> '' AND top_score < ?", int64(tid), 0.5).
		Group("question").Order("hits DESC").Limit(500).Scan(&rows).Error
	if err != nil {
		return &GapAnalyzeResult{Note: "biz_rag_message 不可用，未自动生成缺口（可手动登记）：" + err.Error()}, nil
	}
	db := s.db.WithContext(ctx)
	day := today()
	created := 0
	for _, r := range rows {
		q := strings.TrimSpace(r.Question)
		if q == "" {
			continue
		}
		var existing GapAnalysis
		if e := db.Where("day = ? AND question = ?", day, q).First(&existing).Error; e == nil {
			existing.Hits = int(r.Hits)
			existing.TopScore = r.TopScore
			if err := db.Save(&existing).Error; err != nil {
				return nil, err
			}
			continue
		}
		g := GapAnalysis{Day: day, Question: q, Hits: int(r.Hits), TopScore: r.TopScore, Cluster: clusterOf(q), Status: GapOpen}
		if err := db.Create(&g).Error; err != nil {
			return nil, err
		}
		created++
	}
	return &GapAnalyzeResult{Scanned: len(rows), Created: created}, nil
}

// ---------------- 批量问答 ----------------

func toBatchJobView(m *BatchJob) BatchJobView {
	return BatchJobView{ID: m.ID, Name: m.Name, KBIDs: parseIDs(decodeStrings(m.KBIDs)), AppID: m.AppID, Status: m.Status, Total: m.Total, Done: m.Done,
		ResultFile: m.ResultFile, Error: m.Error, StartedAt: m.StartedAt, FinishedAt: m.FinishedAt, CreatedAt: m.CreatedAt}
}

func toBatchItemView(m *BatchItem) BatchItemView {
	return BatchItemView{ID: m.ID, JobID: m.JobID, Question: m.Question, Answer: m.Answer,
		Citations: rawJSON(m.Citations, "[]"), Score: m.Score, Status: m.Status}
}

// CreateBatchJob 创建批量任务并把问题落成条目。
func (s *Service) CreateBatchJob(ctx context.Context, f BatchJobForm) (*BatchJobView, error) {
	qs := trimAll(f.Questions)
	if len(qs) == 0 && strings.TrimSpace(f.Content) != "" {
		imported, err := parseQuestionFile(f.FileName, f.Content, f.Sheet, f.Column)
		if err != nil {
			return nil, err
		}
		qs = imported
	}
	if len(qs) == 0 {
		return nil, badReq("问题列表不能为空（可填写，或用 fileName + content 导入 xlsx/csv）")
	}
	db := s.db.WithContext(ctx)
	job := BatchJob{Name: strings.TrimSpace(f.Name), KBIDs: encodeStrings(trimAll(f.KBIDs)), AppID: parseOneID(f.AppID), Status: JobPending, Total: len(qs)}
	if err := db.Create(&job).Error; err != nil {
		return nil, err
	}
	items := make([]BatchItem, 0, len(qs))
	for _, q := range qs {
		items = append(items, BatchItem{JobID: job.ID, Question: q, Citations: "[]", Status: JobPending})
	}
	if err := db.Create(&items).Error; err != nil {
		return nil, err
	}
	v := toBatchJobView(&job)
	return &v, nil
}

// ListBatchJobs 分页列表。
func (s *Service) ListBatchJobs(ctx context.Context, q ListQuery) ([]BatchJobView, int64, error) {
	base := s.db.WithContext(ctx).Model(&BatchJob{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("name LIKE ?", likeArg(kw))
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []BatchJob
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]BatchJobView, len(rows))
	for i := range rows {
		out[i] = toBatchJobView(&rows[i])
	}
	return out, total, nil
}

// GetBatchJob 返回任务详情与条目。
func (s *Service) GetBatchJob(ctx context.Context, id idgen.ID) (*BatchJobDetail, error) {
	var job BatchJob
	err := s.db.WithContext(ctx).First(&job, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	var items []BatchItem
	if err := s.db.WithContext(ctx).Where("job_id = ?", int64(id)).Order("id ASC").Limit(500).Find(&items).Error; err != nil {
		return nil, err
	}
	out := make([]BatchItemView, len(items))
	for i := range items {
		out[i] = toBatchItemView(&items[i])
	}
	return &BatchJobDetail{Job: toBatchJobView(&job), Items: out}, nil
}

// RunBatchJob 同步执行批量问答：逐条 ragpipeline.Ask，输出做 PII 脱敏后写 batch_item。
func (s *Service) RunBatchJob(ctx context.Context, id idgen.ID) (*BatchJobView, error) {
	var job BatchJob
	err := s.db.WithContext(ctx).First(&job, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	var items []BatchItem
	if err := s.db.WithContext(ctx).Where("job_id = ?", int64(id)).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	db := s.db.WithContext(ctx)
	now := time.Now()
	job.Status = JobRunning
	job.StartedAt = &now
	if err := db.Save(&job).Error; err != nil {
		return nil, err
	}
	dep := ragpipeline.Deps{DB: s.db}
	kbIDs := parseIDs(decodeStrings(job.KBIDs))
	byApp := job.AppID != 0
	var appSvc *ragapp.Service
	if byApp {
		appSvc = ragapp.NewService(s.db)
	}
	done := 0
	for i := range items {
		it := &items[i]
		var content string
		var cites []ragpipeline.Citation
		var aerr error
		if byApp {
			var ans *ragapp.AskResult
			if ans, aerr = appSvc.AskApp(ctx, job.AppID, it.Question); aerr == nil && ans != nil {
				content, cites = ans.Answer, ans.Citations
			}
		} else {
			var ans *ragpipeline.Answer
			if ans, aerr = ragpipeline.Ask(ctx, dep, ragpipeline.Request{KBIDs: kbIDs, Question: it.Question}); aerr == nil && ans != nil {
				content, cites = ans.Content, ans.Citations
			}
		}
		if aerr != nil {
			it.Status = JobFailed
			it.Answer = ""
			it.Citations = "[]"
			it.Score = 0
		} else {
			masked, _ := ragguard.MaskPII(content)
			it.Answer = masked
			it.Citations = string(mustJSON(cites))
			it.Score = topScore(cites)
			it.Status = JobSuccess
		}
		if err := db.Save(it).Error; err != nil {
			return nil, err
		}
		done++
	}
	fin := time.Now()
	job.Done = done
	job.Status = JobSuccess
	job.ResultFile = fmt.Sprintf("batch-%s.xlsx", id.String())
	job.FinishedAt = &fin
	if err := db.Save(&job).Error; err != nil {
		return nil, err
	}
	v := toBatchJobView(&job)
	return &v, nil
}

// ExportBatchJob 把任务条目导出成 xlsx（内存），返回字节与文件名。
func (s *Service) ExportBatchJob(ctx context.Context, id idgen.ID) ([]byte, string, error) {
	var job BatchJob
	err := s.db.WithContext(ctx).First(&job, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "", response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, "", err
	}
	var items []BatchItem
	if err := s.db.WithContext(ctx).Where("job_id = ?", int64(id)).Order("id ASC").Find(&items).Error; err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	x := excel.NewWriter(&buf)
	sh, err := x.NewSheet("批量问答", excel.SheetOptions{Header: []string{"问题", "回答", "引用", "得分", "状态"}})
	if err != nil {
		return nil, "", err
	}
	for i := range items {
		it := &items[i]
		if err := sh.WriteRow(it.Question, it.Answer, truncateStr(it.Citations, 2000), it.Score, it.Status); err != nil {
			return nil, "", err
		}
	}
	if err := x.Close(); err != nil {
		return nil, "", err
	}
	name := strings.TrimSpace(job.ResultFile)
	if name == "" {
		name = fmt.Sprintf("batch-%s.xlsx", id.String())
	}
	return buf.Bytes(), name, nil
}

// topScore 取引用里的最高分。
func topScore(cites []ragpipeline.Citation) float64 {
	var max float64
	for i := range cites {
		if cites[i].Score > max {
			max = cites[i].Score
		}
	}
	return max
}

// ---------------- 护栏 ----------------

func toGuardPolicyView(m *GuardPolicy) GuardPolicyView {
	return GuardPolicyView{ID: m.ID, Name: m.Name, SensitiveWords: m.SensitiveWords, MaskPII: m.MaskPII,
		Injection: m.Injection, Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func (f GuardPolicyForm) apply(m *GuardPolicy) {
	m.Name = strings.TrimSpace(f.Name)
	m.SensitiveWords = strings.TrimSpace(f.SensitiveWords)
	m.MaskPII = f.MaskPII
	m.Injection = f.Injection
	m.Enabled = f.Enabled
}

func (s *Service) getGuardPolicy(ctx context.Context, id idgen.ID) (*GuardPolicy, error) {
	var m GuardPolicy
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// ListGuardPolicies 分页列表。
func (s *Service) ListGuardPolicies(ctx context.Context, q ListQuery) ([]GuardPolicyView, int64, error) {
	base := s.db.WithContext(ctx).Model(&GuardPolicy{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("name LIKE ?", likeArg(kw))
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []GuardPolicy
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]GuardPolicyView, len(rows))
	for i := range rows {
		out[i] = toGuardPolicyView(&rows[i])
	}
	return out, total, nil
}

// SaveGuardPolicy 新增（id=0）或修改。
func (s *Service) SaveGuardPolicy(ctx context.Context, id idgen.ID, f GuardPolicyForm) (*GuardPolicyView, error) {
	var m GuardPolicy
	if id != 0 {
		cur, err := s.getGuardPolicy(ctx, id)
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
	v := toGuardPolicyView(&m)
	return &v, nil
}

// DeleteGuardPolicies 删除。
func (s *Service) DeleteGuardPolicies(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&GuardPolicy{}).Error
}

// GuardCheck 用某个护栏策略（缺省用内置默认）检测文本。
func (s *Service) GuardCheck(ctx context.Context, f GuardCheckForm) (*GuardCheckResult, error) {
	words := []string(nil)
	maskPII := true
	injection := true
	if pid := parseIDs([]string{f.PolicyID}); len(pid) > 0 {
		pol, err := s.getGuardPolicy(ctx, pid[0])
		if err != nil {
			return nil, err
		}
		words = splitWords(pol.SensitiveWords)
		maskPII = pol.MaskPII
		injection = pol.Injection
	}
	res := ragguard.New(words, maskPII).Check(f.Text)
	matched := res.Matched
	if matched == nil {
		matched = []string{}
	}
	out := &GuardCheckResult{Matched: matched, Injection: res.Injection, Masked: res.Masked, PIICount: res.PIICount}
	if !injection {
		out.Injection = false
	}
	out.Banned = len(out.Matched) > 0 || out.Injection
	return out, nil
}

// clusterOf 用问题前 4 个字符做粗聚类。
func clusterOf(q string) string {
	r := []rune(strings.TrimSpace(q))
	if len(r) > 4 {
		r = r[:4]
	}
	return string(r)
}

// ---------------- 批量问答：问题清单导入 ----------------

// 导入上限：单次最多 500 条问题，文件（解码后）最大 2MB。
const (
	maxImportQuestions = 500
	maxImportBytes     = 2 << 20
)

// parseQuestionFile 把上传的问题清单（xlsx / csv / txt，base64 文本）解析成问题列表。
// content 允许前端直接给 FileReader.readAsDataURL 的 data URL（自动去前缀）。
// sheet 仅对 xlsx 生效（工作表名或 1 起序号）；column 指定「问题列」（1 起列号或表头名）；
// 均缺省时：若首行是表头则按 question/问题 等识别列，否则取第一列。
func parseQuestionFile(fileName, content, sheet, column string) ([]string, error) {
	raw, err := decodeBase64(content)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, badReq("导入文件为空")
	}
	if len(raw) > maxImportBytes {
		return nil, badReq("导入文件过大（上限 2MB）")
	}
	name := strings.ToLower(strings.TrimSpace(fileName))
	var rows [][]string
	if strings.HasSuffix(name, ".xlsx") {
		opts := excel.ReadOptions{}
		if s := strings.TrimSpace(sheet); s != "" {
			if n, convErr := strconv.Atoi(s); convErr == nil {
				if n < 1 {
					return nil, badReq("工作表序号必须 >= 1")
				}
				opts.SheetIndex = n - 1
			} else {
				opts.Sheet = s
			}
		}
		rows, err = excel.ReadAll(bytes.NewReader(raw), int64(len(raw)), opts)
		if err != nil {
			return nil, badReq("xlsx 解析失败：" + err.Error())
		}
	} else {
		rows = textRows(string(raw))
	}
	colIdx, skipHeader, err := resolveQuestionColumn(rows, column)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for i, r := range rows {
		if skipHeader && i == 0 {
			continue
		}
		if colIdx >= len(r) {
			continue
		}
		if q := strings.TrimSpace(r[colIdx]); q != "" {
			out = append(out, q)
		}
	}
	if len(out) > maxImportQuestions {
		out = out[:maxImportQuestions]
	}
	if len(out) == 0 {
		return nil, badReq("未从文件中解析到问题（可指定 column 为列名或列号）")
	}
	return out, nil
}

// questionHeaderWords 是「问题列」的表头识别词（大小写不敏感）。
var questionHeaderWords = map[string]bool{
	"question": true, "questions": true, "问题": true, "问题清单": true, "提问": true, "q": true,
}

// resolveQuestionColumn 决定「问题」所在列：显式指定（1 起列号或表头名）优先；
// 否则首行若为表头则按识别词定位；再退回第一列。返回 (列下标 0 起, 首行是否为需跳过的表头)。
func resolveQuestionColumn(rows [][]string, column string) (int, bool, error) {
	if len(rows) == 0 {
		return 0, false, nil
	}
	if c := strings.TrimSpace(column); c != "" {
		if n, err := strconv.Atoi(c); err == nil {
			if n < 1 {
				return 0, false, badReq("问题列序号必须 >= 1")
			}
			return n - 1, false, nil
		}
		if idx := headerIndex(rows[0], c, nil); idx >= 0 {
			return idx, true, nil
		}
		return 0, false, badReq("未找到指定的问题列：" + c)
	}
	if idx := headerIndex(rows[0], "", questionHeaderWords); idx >= 0 {
		return idx, true, nil
	}
	return 0, false, nil
}

// headerIndex 在首行里找目标列：want 非空按字面（大小写不敏感）匹配；want 为空按 words 集合匹配。
func headerIndex(header []string, want string, words map[string]bool) int {
	for i, h := range header {
		k := strings.ToLower(strings.TrimSpace(h))
		if want != "" {
			if k == strings.ToLower(strings.TrimSpace(want)) {
				return i
			}
			continue
		}
		if words[k] {
			return i
		}
	}
	return -1
}

// decodeBase64 解码 base64 文本，容忍 data:...;base64, 前缀与换行。
func decodeBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "base64,"); i >= 0 {
		s = s[i+len("base64,"):]
	}
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, " ", "")
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, badReq("内容不是合法的 base64")
	}
	return b, nil
}

// textRows 把纯文本按行切开、再按逗号 / 制表符 / 分号分列（调用处只取第一列）。
func textRows(s string) [][]string {
	s = strings.TrimPrefix(s, "\ufeff") // 去 BOM
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([][]string, 0, len(lines))
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		out = append(out, strings.FieldsFunc(ln, func(r rune) bool {
			return r == ',' || r == '\t' || r == ';' || r == '\uFF0C'
		}))
	}
	return out
}
