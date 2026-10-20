package ragkb

import (
	"context"

	"gorm.io/gorm"

	"nextrag--git/core/auth"
	"nextrag--git/core/datascope"
)

// kbAcl 是知识库的可见性裁剪：limited=false 表示不裁剪。
// ids 为受限时可见的知识库 ID（空切片表示一个都看不到）。
type kbAcl struct {
	limited bool
	ids     []int64
}

// resolveKBAcl 计算当前操作者可见的知识库集合。
// 语义：库若没有任何成员记录，则对该租户内所有人可见（ACL 为“按库可选启用”）；
// 一旦某库配置了成员，则该库仅对「直接授权用户 / 授权角色 / 授权部门」可见。
// 超管、应用主体（PrincipalApp）、无登录上下文（定时任务 / 公开接口）一律不裁剪。
func (s *Service) resolveKBAcl(ctx context.Context) (kbAcl, error) {
	cl := auth.ClaimsFromContext(ctx)
	if cl == nil || cl.Super || cl.Principal == auth.PrincipalApp {
		return kbAcl{}, nil
	}
	db := s.db.WithContext(ctx)
	var total int64
	if err := db.Model(&Member{}).Count(&total).Error; err != nil {
		return kbAcl{}, err
	}
	if total == 0 {
		return kbAcl{}, nil
	}
	sc, err := datascope.FromClaims(ctx, s.db, cl)
	if err != nil {
		return kbAcl{}, err
	}
	if sc.All {
		return kbAcl{}, nil
	}

	q := db.Model(&Member{}).Where("(subject_type = ? AND subject_id = ?)", "user", int64(cl.UserID))
	var roleIDs []int64
	if err := db.Table("sys_user_role").Where("user_id = ?", int64(cl.UserID)).Pluck("role_id", &roleIDs).Error; err != nil {
		return kbAcl{}, err
	}
	if len(roleIDs) > 0 {
		q = q.Or("(subject_type = ? AND subject_id IN ?)", "role", roleIDs)
	}
	if len(sc.Depts) > 0 {
		q = q.Or("(subject_type = ? AND subject_id IN ?)", "dept", sc.Depts)
	}
	var ids []int64
	if err := q.Distinct().Pluck("kb_id", &ids).Error; err != nil {
		return kbAcl{}, err
	}
	if ids == nil {
		ids = []int64{}
	}
	return kbAcl{limited: true, ids: ids}, nil
}

// applyACL 把可见性条件叠加到查询上（受限时只放行可见库）。
func (s *Service) applyACL(ctx context.Context, q *gorm.DB) (*gorm.DB, error) {
	acl, err := s.resolveKBAcl(ctx)
	if err != nil {
		return nil, err
	}
	if acl.limited {
		q = q.Where("id IN ?", acl.ids)
	}
	return q, nil
}
