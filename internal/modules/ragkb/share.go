package ragkb

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/pkg/idgen"
)

// 共享权限（本期仅只读，permission 走白名单校验，空值默认 read）。
const PermissionRead = "read"

var sharePermissionSet = map[string]struct{}{PermissionRead: {}}

// KBShare 对应表 biz_rag_kb_share：知识库跨租户共享。
// tenant_id（内嵌 TenantModel）记录「提供方租户」，即库的所属租户；target_tenant_id 是被授权的租户。
// 同一 (kb_id, target_tenant_id) 由唯一索引 uk_biz_rag_kb_share 保证唯一。
type KBShare struct {
	database.TenantModel
	KbID           idgen.ID `gorm:"column:kb_id"`
	TargetTenantID idgen.ID `gorm:"column:target_tenant_id"`
	Permission     string   `gorm:"column:permission"`
	Enabled        bool     `gorm:"column:enabled"`
	Remark         string   `gorm:"column:remark"`
}

// TableName 指定表名。
func (KBShare) TableName() string { return "biz_rag_kb_share" }

// ShareView 是共享记录接口返回的表示。
type ShareView struct {
	ID             idgen.ID  `json:"id"`
	KbID           idgen.ID  `json:"kbId"`
	TargetTenantID idgen.ID  `json:"targetTenantId"`
	Permission     string    `json:"permission"`
	Enabled        bool      `json:"enabled"`
	Remark         string    `json:"remark"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// SharedKBView 是「共享给我的库」的表示：只暴露库的基本信息与授予权限，不含引擎内部字段。
type SharedKBView struct {
	ID          idgen.ID `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	TenantID    idgen.ID `json:"tenantId"`
	Permission  string   `json:"permission"`
	ShareID     idgen.ID `json:"shareId"`
}

// ShareForm 是新增 / 更新共享的请求体。
type ShareForm struct {
	TargetTenantID idgen.ID `json:"targetTenantId" binding:"required"`
	Permission     string   `json:"permission"`
	Remark         string   `json:"remark" binding:"max=255"`
}

func toShareView(m *KBShare) ShareView {
	return ShareView{
		ID: m.ID, KbID: m.KbID, TargetTenantID: m.TargetTenantID,
		Permission: m.Permission, Enabled: m.Enabled, Remark: m.Remark,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// normalizePermission 归一化共享权限：空值默认 read，白名单外的取值拒绝（本期仅 read）。
func normalizePermission(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return PermissionRead, nil
	}
	if _, ok := sharePermissionSet[p]; !ok {
		return "", response.BadRequest("error.bad_request").WithMsg("invalid share permission")
	}
	return p, nil
}

// validateShareTarget 校验共享目标租户：必须非 0，且不能是提供方自身。
func validateShareTarget(ownerTenant, targetTenant idgen.ID) error {
	if targetTenant == 0 {
		return response.BadRequest("error.bad_request").WithMsg("targetTenantId is required")
	}
	if targetTenant == ownerTenant {
		return response.BadRequest("error.bad_request").WithMsg("cannot share a knowledge base to its own tenant")
	}
	return nil
}

// ownerKB 取库并要求当前租户就是库的所属租户（跨租户不可操作共享）。
// s.get 已带租户 scope 与 ACL 裁剪，这里再显式校验 tenant_id 相等，双保险。
func (s *Service) ownerKB(ctx context.Context, kbID idgen.ID) (*KB, error) {
	cur, ok := tenant.From(ctx)
	if !ok {
		return nil, response.Forbidden("error.forbidden")
	}
	m, err := s.get(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if m.TenantID != cur {
		return nil, response.Forbidden("error.forbidden")
	}
	return m, nil
}

// ListShares 列出知识库的共享记录（仅提供方租户可见，租户 scope 自动过滤）。
func (s *Service) ListShares(ctx context.Context, kbID idgen.ID) ([]ShareView, error) {
	if _, err := s.ownerKB(ctx, kbID); err != nil {
		return nil, err
	}
	var rows []KBShare
	if err := s.db.WithContext(ctx).Where("kb_id = ?", int64(kbID)).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ShareView, len(rows))
	for i := range rows {
		out[i] = toShareView(&rows[i])
	}
	return out, nil
}

// UpsertShare 新增或更新共享：同一 (kb_id, target_tenant_id) 幂等，重复共享只更新 permission/enabled/remark。
func (s *Service) UpsertShare(ctx context.Context, kbID idgen.ID, f ShareForm) (*ShareView, error) {
	kb, err := s.ownerKB(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if err := validateShareTarget(kb.TenantID, f.TargetTenantID); err != nil {
		return nil, err
	}
	perm, err := normalizePermission(f.Permission)
	if err != nil {
		return nil, err
	}
	remark := strings.TrimSpace(f.Remark)
	db := s.db.WithContext(ctx)
	var m KBShare
	err = db.Where("kb_id = ? AND target_tenant_id = ?", int64(kbID), int64(f.TargetTenantID)).First(&m).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		m = KBShare{KbID: kbID, TargetTenantID: f.TargetTenantID, Permission: perm, Enabled: true, Remark: remark}
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		updates := map[string]any{"permission": perm, "enabled": true, "remark": remark}
		if err := db.Model(&m).Updates(updates).Error; err != nil {
			return nil, err
		}
		m.Permission, m.Enabled, m.Remark = perm, true, remark
	}
	v := toShareView(&m)
	return &v, nil
}

// RevokeShare 撤销共享：删除该条记录（物理删除，租户 scope 保证只能删本租户提供的共享）。
func (s *Service) RevokeShare(ctx context.Context, kbID, shareID idgen.ID) error {
	if _, err := s.ownerKB(ctx, kbID); err != nil {
		return err
	}
	res := s.db.WithContext(ctx).Where("id = ? AND kb_id = ?", int64(shareID), int64(kbID)).Delete(&KBShare{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return response.NotFound("error.not_found")
	}
	return nil
}

// ListSharedToMe 列出共享给当前租户的知识库：跨租户只读（tenant.Skip），不应用本租户 ACL。
func (s *Service) ListSharedToMe(ctx context.Context) ([]SharedKBView, error) {
	cur, ok := tenant.From(ctx)
	if !ok {
		return nil, response.Forbidden("error.forbidden")
	}
	skip := tenant.Skip(ctx)
	var shares []KBShare
	if err := s.db.WithContext(skip).
		Where("target_tenant_id = ? AND enabled = ?", int64(cur), true).
		Order("id ASC").Find(&shares).Error; err != nil {
		return nil, err
	}
	if len(shares) == 0 {
		return []SharedKBView{}, nil
	}
	permByKB := make(map[int64]string, len(shares))
	shareByKB := make(map[int64]idgen.ID, len(shares))
	kbIDs := make([]int64, 0, len(shares))
	for i := range shares {
		kid := int64(shares[i].KbID)
		if _, ok := permByKB[kid]; ok {
			continue
		}
		permByKB[kid] = shares[i].Permission
		shareByKB[kid] = shares[i].ID
		kbIDs = append(kbIDs, kid)
	}
	var kbs []KB
	if err := s.db.WithContext(skip).Where("id IN ?", kbIDs).Order("id DESC").Find(&kbs).Error; err != nil {
		return nil, err
	}
	out := make([]SharedKBView, 0, len(kbs))
	for i := range kbs {
		kid := int64(kbs[i].ID)
		out = append(out, SharedKBView{
			ID: kbs[i].ID, Name: kbs[i].Name, Description: kbs[i].Description,
			TenantID: kbs[i].TenantID, Permission: permByKB[kid], ShareID: shareByKB[kid],
		})
	}
	return out, nil
}

// sharedDatasetIDs 用跨租户只读补齐未命中请求 id 的 dataset：
// 仅当上下文能取到当前租户时才生效（无登录上下文不补齐，避免越权）。
func (s *Service) sharedDatasetIDs(ctx context.Context, missing []int64) ([]string, error) {
	if len(missing) == 0 {
		return nil, nil
	}
	cur, ok := tenant.From(ctx)
	if !ok {
		return nil, nil
	}
	skip := tenant.Skip(ctx)
	var shares []KBShare
	if err := s.db.WithContext(skip).
		Where("target_tenant_id = ? AND enabled = ? AND kb_id IN ?", int64(cur), true, missing).
		Find(&shares).Error; err != nil {
		return nil, err
	}
	if len(shares) == 0 {
		return nil, nil
	}
	kbIDs := make([]int64, 0, len(shares))
	for i := range shares {
		kbIDs = append(kbIDs, int64(shares[i].KbID))
	}
	var rows []KB
	if err := s.db.WithContext(skip).Where("id IN ?", kbIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for i := range rows {
		if rows[i].EngineDatasetID != "" {
			out = append(out, rows[i].EngineDatasetID)
		}
	}
	return out, nil
}

// unmatchedIDs 返回 requested 中未出现在 matched 里的 id（保序、去重、跳过 0）。
func unmatchedIDs(requested, matched []int64) []int64 {
	if len(requested) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(matched))
	for _, v := range matched {
		seen[v] = struct{}{}
	}
	out := make([]int64, 0, len(requested))
	emitted := make(map[int64]struct{}, len(requested))
	for _, v := range requested {
		if v == 0 {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		if _, ok := emitted[v]; ok {
			continue
		}
		emitted[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// mergeDatasetIDs 合并自有与共享的 dataset id：保序、去重、跳过空串。
func mergeDatasetIDs(primary, extra []string) []string {
	if len(primary) == 0 && len(extra) == 0 {
		return nil
	}
	out := make([]string, 0, len(primary)+len(extra))
	seen := make(map[string]struct{}, len(primary)+len(extra))
	for _, group := range [][]string{primary, extra} {
		for _, v := range group {
			if v == "" {
				continue
			}
			if _, ok := seen[v]; ok {
				continue
			}
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	return out
}

// ListShares GET /ragkbs/:id/shares
func (h *Handler) ListShares(c *gin.Context) {
	kbID, ok := paramID(c)
	if !ok {
		return
	}
	list, err := h.svc.ListShares(c.Request.Context(), kbID)
	respond(c, list, err)
}

// CreateShare POST /ragkbs/:id/shares
func (h *Handler) CreateShare(c *gin.Context) {
	kbID, ok := paramID(c)
	if !ok {
		return
	}
	var f ShareForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.UpsertShare(c.Request.Context(), kbID, f)
	respond(c, v, err)
}

// DeleteShare DELETE /ragkbs/:id/shares/:shareId
func (h *Handler) DeleteShare(c *gin.Context) {
	kbID, ok := paramID(c)
	if !ok {
		return
	}
	shareID, ok := paramNamed(c, "shareId")
	if !ok {
		return
	}
	respond(c, nil, h.svc.RevokeShare(c.Request.Context(), kbID, shareID))
}

// ListSharedToMe GET /ragkbs/shared
func (h *Handler) ListSharedToMe(c *gin.Context) {
	list, err := h.svc.ListSharedToMe(c.Request.Context())
	respond(c, list, err)
}
