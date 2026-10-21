package ragapi

import (
	"context"
	"errors"
	"os"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragmetrics"
	"nextrag--git/internal/ragusage"
	"nextrag--git/pkg/idgen"
)

// 鉴权与配额的哨兵错误。
var (
	ErrKeyMissing    = errors.New("missing api key")
	ErrKeyInvalid    = errors.New("invalid api key")
	ErrKeyDisabled   = errors.New("api key disabled")
	ErrKeyExpired    = errors.New("api key expired")
	ErrQuotaExceeded = errors.New("daily quota exceeded")
)

// Service 是 ragapi 业务层：API Key / 配额管理、对外鉴权与用量记录。
type Service struct{ db *gorm.DB }

// NewService 创建服务。
func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func (s *Service) get(ctx context.Context, id idgen.ID) (*APIKey, error) {
	var m APIKey
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

func keyView(k *APIKey) KeyView {
	return KeyView{
		ID: k.ID, Name: k.Name, KeyPrefix: k.KeyPrefix, Scopes: k.Scopes, KBIDs: parseKBIDs(k.KBIDs),
		Model: k.Model, Enabled: k.Enabled, QuotaDaily: k.QuotaDaily, ExpireAt: k.ExpireAt,
		LastUsedAt: k.LastUsedAt, CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
}

// ListKeys 分页列表。
func (s *Service) ListKeys(ctx context.Context, q KeyQuery) ([]KeyView, int64, error) {
	base := s.db.WithContext(ctx).Model(&APIKey{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("(name LIKE ? OR key_prefix LIKE ?)", likeArg(kw), likeArg(kw))
	}
	if q.Enabled != nil {
		base = base.Where("enabled = ?", *q.Enabled)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []APIKey
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]KeyView, len(rows))
	for i := range rows {
		out[i] = keyView(&rows[i])
	}
	return out, total, nil
}

// GetKey 详情。
func (s *Service) GetKey(ctx context.Context, id idgen.ID) (*KeyView, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	v := keyView(m)
	return &v, nil
}

// CreateKey 生成明文 key（仅本次返回），库里只存 sha256 与前缀。
func (s *Service) CreateKey(ctx context.Context, f KeyForm) (*KeyCreated, error) {
	plain, err := newAPIKey()
	if err != nil {
		return nil, err
	}
	exp, err := parseTime(f.ExpireAt)
	if err != nil {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid expireAt")
	}
	m := APIKey{
		Name: strings.TrimSpace(f.Name), KeyPrefix: keyPrefixOf(plain), KeyHash: sha256hex(plain),
		Scopes: strings.TrimSpace(f.Scopes), KBIDs: kbIDsText(f.KBIDs), Model: strings.TrimSpace(f.Model),
		Enabled: f.Enabled, QuotaDaily: f.QuotaDaily, ExpireAt: exp,
	}
	if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	return &KeyCreated{KeyView: keyView(&m), Key: plain}, nil
}

// UpdateKey 修改元数据（不轮换 key）。
func (s *Service) UpdateKey(ctx context.Context, id idgen.ID, f KeyForm) (*KeyView, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	exp, err := parseTime(f.ExpireAt)
	if err != nil {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid expireAt")
	}
	m.Name = strings.TrimSpace(f.Name)
	m.Scopes = strings.TrimSpace(f.Scopes)
	m.KBIDs = kbIDsText(f.KBIDs)
	m.Model = strings.TrimSpace(f.Model)
	m.Enabled = f.Enabled
	m.QuotaDaily = f.QuotaDaily
	m.ExpireAt = exp
	if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
		return nil, err
	}
	v := keyView(m)
	return &v, nil
}

// RotateKey 轮换明文 key：重新生成明文与哈希（旧 key 立即失效，鉴权走 sha256 命中），
// 保留名称/作用域/配额/有效期等元数据；明文仅本次返回一次，与 CreateKey 响应形态一致。
func (s *Service) RotateKey(ctx context.Context, id idgen.ID) (*KeyCreated, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	plain, err := newAPIKey()
	if err != nil {
		return nil, err
	}
	m.KeyPrefix = keyPrefixOf(plain)
	m.KeyHash = sha256hex(plain)
	if err := s.db.WithContext(ctx).Save(m).Error; err != nil {
		return nil, err
	}
	return &KeyCreated{KeyView: keyView(m), Key: plain}, nil
}

// DeleteKey 删除。
func (s *Service) DeleteKey(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&APIKey{}).Error
}

// Authenticate 用 Bearer 明文 key 鉴权：sha256 命中 biz_rag_api_key，校验启用 / 未过期，
// 返回 key 与切到其归属租户的 context（对外接口在 d.Public，无租户上下文）。
func (s *Service) Authenticate(ctx context.Context, bearer string) (*APIKey, context.Context, error) {
	bearer = strings.TrimSpace(bearer)
	if bearer == "" {
		return nil, ctx, ErrKeyMissing
	}
	var k APIKey
	err := s.db.WithContext(tenant.Skip(ctx)).Where("key_hash = ?", sha256hex(bearer)).First(&k).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		ragmetrics.AuthDenied()
		return nil, ctx, ErrKeyInvalid
	}
	if err != nil {
		return nil, ctx, err
	}
	if !k.Enabled {
		ragmetrics.AuthDenied()
		return nil, ctx, ErrKeyDisabled
	}
	if k.ExpireAt != nil && k.ExpireAt.Before(nowUTC()) {
		ragmetrics.AuthDenied()
		return nil, ctx, ErrKeyExpired
	}
	tctx := tenant.With(ctx, k.TenantID)
	return &k, tctx, nil
}

// denyQuota 集中记录「配额拒绝」埋点并返回哨兵错误（单点埋点，调用点保持简洁）。
func denyQuota() error {
	ragmetrics.QuotaRejected()
	return ErrQuotaExceeded
}

// checkQuota 校验每日上限：
//   - key.QuotaDaily：该 key 当日已用请求数（计数落在 key 行上，跨天自动重置）；
//   - biz_rag_quota：scope=key 用该 key 当日计数；scope=tenant 用租户当日用量汇总（biz_rag_usage_daily）；
//     scope=user 用该 user 当日计数（biz_rag_user_usage，userRef 取自请求体 user 字段）。
//
// 为什么 key / user 维度不读日表：biz_rag_usage_daily 只按「天 + 来源 + 模型」聚合、没有 key / user 维度，
// 拿租户汇总去卡单 key / 单 user 上限会让新建的 key / 新 user 被历史租户用量误伤——本函数修复的正是这一点。
func (s *Service) checkQuota(ctx context.Context, k *APIKey, userRef string) error {
	today := nowUTC().Format("2006-01-02")
	userRef = strings.TrimSpace(userRef)
	keyReq, keyTok := keyUsedToday(k, today)
	if k.QuotaDaily > 0 && keyReq >= int64(k.QuotaDaily) {
		return denyQuota()
	}
	var quotas []Quota
	if err := s.db.WithContext(ctx).Where("enabled = ?", true).Find(&quotas).Error; err != nil {
		return nil // 读配额失败时放行（fail-open）
	}
	if len(quotas) == 0 {
		return nil
	}
	keyRef, tenantRef := k.ID.String(), k.TenantID.String()
	var tenantSum ragusage.Sum
	tenantLoaded := false
	var userUsage UserUsage
	userLoaded := false
	for i := range quotas {
		q := quotas[i]
		var usedReq, usedTok int64
		switch q.Scope {
		case ScopeKey:
			if q.RefID != "" && q.RefID != keyRef {
				continue
			}
			usedReq, usedTok = keyReq, keyTok
		case ScopeTenant:
			if q.RefID != "" && q.RefID != tenantRef {
				continue
			}
			if !tenantLoaded {
				rows, err := ragusage.QueryRange(ctx, s.db, today, today)
				if err != nil {
					return nil // 读用量失败时放行（fail-open）
				}
				tenantSum = ragusage.SumRows(rows)
				tenantLoaded = true
			}
			usedReq, usedTok = tenantSum.Requests, tenantSum.TotalTokens
		case ScopeUser:
			// 请求未带 user（userRef 为空）视为不参与 user 维度；配额按 refId 锁定目标 user。
			if userRef == "" || (q.RefID != "" && q.RefID != userRef) {
				continue
			}
			if !userLoaded {
				// 用 Find（结构体目标）而非 First，避免"无当日计数"时打出 record not found 日志。
				var row UserUsage
				if err := s.db.WithContext(ctx).Where("day = ? AND user_ref = ?", today, userRef).Limit(1).Find(&row).Error; err != nil {
					return nil // 读用量失败时放行（fail-open）
				}
				userUsage, userLoaded = row, true
			}
			usedReq, usedTok = userUsage.Requests, userUsage.Tokens
		default:
			continue
		}
		if q.DailyRequests > 0 && usedReq >= q.DailyRequests {
			return denyQuota()
		}
		if q.DailyTokens > 0 && usedTok >= q.DailyTokens {
			return denyQuota()
		}
	}
	return nil
}

// keyUsedToday 返回 key 当日已用（请求数、token 数）；used_day 不是当天即视为 0（跨天自动重置）。
func keyUsedToday(k *APIKey, today string) (requests, tokens int64) {
	if k == nil || k.UsedDay != today {
		return 0, 0
	}
	return k.UsedRequests, k.UsedTokens
}

// recordUsage 记录一次对外调用：① 写租户级日表（天 + 来源 + 模型聚合）；
// ② 在 key 行上累加「当日」请求数 / token 数（跨天从 1 起算），供 checkQuota 做单 key 限流；
// ③ userRef 非空时在 biz_rag_user_usage 上按「天 + user_ref」累加，供 checkQuota 做 scope=user 限流。
func (s *Service) recordUsage(ctx context.Context, k *APIKey, userRef, model string, prompt, completion int) {
	_ = ragusage.Record(ctx, s.db, ragusage.Usage{
		Source: "api", Model: model, PromptTokens: int64(prompt), CompletionTokens: int64(completion),
	})
	day := nowUTC().Format("2006-01-02")
	total := int64(prompt + completion)
	if total < 0 {
		total = 0
	}
	s.recordUserUsage(ctx, userRef, day, total)
	if k == nil || k.ID == 0 {
		return
	}
	// used_requests / used_tokens 必须排在 used_day 之前：MySQL 的 UPDATE 从左到右求值，
	// 这样两列 CASE 读到的都是「更新前的 used_day」；PostgreSQL 一律用旧值，同样正确。
	const upd = "UPDATE biz_rag_api_key SET " +
		"used_requests = CASE WHEN used_day = ? THEN used_requests + 1 ELSE 1 END, " +
		"used_tokens = CASE WHEN used_day = ? THEN used_tokens + ? ELSE ? END, " +
		"used_day = ?, last_used_at = ? WHERE id = ?"
	_ = s.db.WithContext(ctx).Exec(upd, day, day, total, total, day, nowUTC(), int64(k.ID)).Error
}

// recordUserUsage 按 (tenant_id, day, user_ref) upsert 累加某 user 的当日请求 / token 数；
// userRef 为空（请求未带 user）时不记录。OnConflict 口径与 internal/ragusage.Record 一致。
func (s *Service) recordUserUsage(ctx context.Context, userRef, day string, tokens int64) {
	userRef = strings.TrimSpace(userRef)
	if userRef == "" {
		return
	}
	row := UserUsage{Day: day, UserRef: userRef, Requests: 1, Tokens: tokens}
	_ = s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "day"}, {Name: "user_ref"}},
		DoUpdates: clause.Assignments(map[string]any{
			"requests":   gorm.Expr("requests + ?", 1),
			"tokens":     gorm.Expr("tokens + ?", tokens),
			"updated_at": nowUTC(),
		}),
	}).Create(&row).Error
}

// Usage 返回 [start, end] 区间用量明细与汇总（按天字符串比较）。
func (s *Service) Usage(ctx context.Context, start, end string) (*UsageResponse, error) {
	rows, err := ragusage.QueryRange(ctx, s.db, start, end)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []ragusage.Daily{}
	}
	return &UsageResponse{Rows: rows, Sum: ragusage.SumRows(rows)}, nil
}

// --- 配额 CRUD ---

func (s *Service) getQuota(ctx context.Context, id idgen.ID) (*Quota, error) {
	var m Quota
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

func quotaView(m *Quota) QuotaView {
	return QuotaView{ID: m.ID, Scope: m.Scope, RefID: m.RefID, DailyTokens: m.DailyTokens,
		DailyRequests: m.DailyRequests, Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// ListQuotas 配额分页列表。
func (s *Service) ListQuotas(ctx context.Context, q QuotaQuery) ([]QuotaView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Quota{})
	if sc := strings.TrimSpace(q.Scope); sc != "" {
		base = base.Where("scope = ?", sc)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("ref_id LIKE ?", likeArg(kw))
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Quota
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]QuotaView, len(rows))
	for i := range rows {
		out[i] = quotaView(&rows[i])
	}
	return out, total, nil
}

// GetQuota 详情。
func (s *Service) GetQuota(ctx context.Context, id idgen.ID) (*QuotaView, error) {
	m, err := s.getQuota(ctx, id)
	if err != nil {
		return nil, err
	}
	v := quotaView(m)
	return &v, nil
}

// SaveQuota 新增 / 修改配额。
func (s *Service) SaveQuota(ctx context.Context, id idgen.ID, f QuotaForm) (*QuotaView, error) {
	var m Quota
	if id != 0 {
		cur, err := s.getQuota(ctx, id)
		if err != nil {
			return nil, err
		}
		m = *cur
	}
	m.Scope = strings.TrimSpace(f.Scope)
	m.RefID = strings.TrimSpace(f.RefID)
	m.DailyTokens = f.DailyTokens
	m.DailyRequests = f.DailyRequests
	m.Enabled = f.Enabled
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := quotaView(&m)
	return &v, nil
}

// DeleteQuota 删除配额。
func (s *Service) DeleteQuota(ctx context.Context, ids []idgen.ID) error {
	return s.db.WithContext(ctx).Where("id IN ?", ids64(ids)).Delete(&Quota{}).Error
}

// --- 对外模型列表 ---

// Models 返回对外可用的模型清单（OpenAI GET /v1/models 语义）。
// 数据来源：biz_rag_model 中 enabled=true 且 kind ∈ {llm,embedding,rerank} 的记录，
// 取 Model 字段（如 bge-m3）作为模型名，为空时回落 Name 字段。
// 一个都没配时回落到内置默认清单（见 defaultModelIDs），保证永远至少返回 1 条、不返回 500。
func (s *Service) Models(ctx context.Context) []ModelItem {
	seen := make(map[string]struct{})
	out := make([]ModelItem, 0, 4)
	now := nowUTC().Unix()
	kinds := []string{ragmodel.KindLLM, ragmodel.KindEmbedding, ragmodel.KindRerank}
	var rows []ragmodel.Model
	if err := s.db.WithContext(ctx).
		Where("enabled = ? AND kind IN ?", true, kinds).
		Order("kind ASC, id ASC").Find(&rows).Error; err == nil {
		for i := range rows {
			id := firstNonEmpty(rows[i].Model, rows[i].Name)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			created := rows[i].CreatedAt.Unix()
			if created <= 0 {
				created = now
			}
			out = append(out, ModelItem{ID: id, Object: "model", Created: created, OwnedBy: "nexrag"})
		}
	}
	if len(out) == 0 {
		for _, id := range defaultModelIDs() {
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, ModelItem{ID: id, Object: "model", Created: now, OwnedBy: "nexrag"})
		}
	}
	return out
}

// ModelPassthroughEnv 置为真值时关闭对外 /v1/chat/completions 的模型名存在性校验（把任意名字透传给上游网关）。
const ModelPassthroughEnv = "NEXRAG_RAGAPI_MODEL_PASSTHROUGH"

// ModelKnown 判断对外请求里显式指定的模型名是否属于本租户「可见模型清单」（与 GET /v1/models 同源判定）。
// 空名视为已知（回落到 Key / 默认模型）；NEXRAG_RAGAPI_MODEL_PASSTHROUGH=true 时一律放行。
func (s *Service) ModelKnown(ctx context.Context, model string) bool {
	m := strings.TrimSpace(model)
	if m == "" || envTrue(ModelPassthroughEnv) {
		return true
	}
	for _, it := range s.Models(ctx) {
		if it.ID == m {
			return true
		}
	}
	return false
}

// envTrue 解析「真值」环境变量（1/true/yes/on，大小写不敏感）。
func envTrue(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// defaultModelIDs 是未配置任何模型时的兜底清单：优先取 NEXRAG_* 环境变量里的模型名，
// 否则用与 config/config.yaml `rag:` 段预留值一致的默认名；至少返回 1 条。
func defaultModelIDs() []string {
	out := make([]string, 0, 5)
	for _, k := range []string{"NEXRAG_LLM_MODEL", "NEXRAG_EMBEDDING_MODEL", "NEXRAG_RERANK_MODEL"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			out = append(out, v)
		}
	}
	return append(out, "bge-m3", "bge-reranker-v2-m3")
}
