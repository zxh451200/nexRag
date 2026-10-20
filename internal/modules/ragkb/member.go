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
	"nextrag--git/pkg/idgen"
)

// 成员主体类型（subject_type 白名单）。
const (
	SubjectUser = "user"
	SubjectRole = "role"
	SubjectDept = "dept"
)

// 成员角色（role 白名单）。
const (
	MemberOwner  = "owner"
	MemberEditor = "editor"
	MemberViewer = "viewer"
)

var subjectTypeSet = map[string]struct{}{SubjectUser: {}, SubjectRole: {}, SubjectDept: {}}
var memberRoleSet = map[string]struct{}{MemberOwner: {}, MemberEditor: {}, MemberViewer: {}}

// Member 对应表 biz_rag_kb_member：知识库成员 / ACL（主体可为用户、角色或部门）。
type Member struct {
	database.TenantModel
	KbID        idgen.ID `gorm:"column:kb_id"`
	SubjectType string   `gorm:"column:subject_type"`
	SubjectID   idgen.ID `gorm:"column:subject_id"`
	Role        string   `gorm:"column:role"`
}

// TableName 指定表名。
func (Member) TableName() string { return "biz_rag_kb_member" }

// MemberView 是成员接口返回的表示。
type MemberView struct {
	ID          idgen.ID  `json:"id"`
	KbID        idgen.ID  `json:"kbId"`
	SubjectType string    `json:"subjectType"`
	SubjectID   idgen.ID  `json:"subjectId"`
	Role        string    `json:"role"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// MemberForm 是新增成员的请求体。
type MemberForm struct {
	SubjectType string   `json:"subjectType"`
	SubjectID   idgen.ID `json:"subjectId"`
	Role        string   `json:"role"`
}

// MemberRoleForm 是修改成员角色的请求体。
type MemberRoleForm struct {
	Role string `json:"role"`
}

func toMemberView(m *Member) MemberView {
	return MemberView{
		ID: m.ID, KbID: m.KbID, SubjectType: m.SubjectType, SubjectID: m.SubjectID,
		Role: m.Role, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// paramNamed 读取并解析名为 name 的路径参数（非 0 雪花 ID）。
func paramNamed(c *gin.Context, name string) (idgen.ID, bool) {
	id, err := idgen.Parse(c.Param(name))
	if err != nil || id == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return 0, false
	}
	return id, true
}

// ListMembers 返回知识库的成员列表。
func (s *Service) ListMembers(ctx context.Context, kbID idgen.ID) ([]MemberView, error) {
	if _, err := s.get(ctx, kbID); err != nil {
		return nil, err
	}
	var rows []Member
	if err := s.db.WithContext(ctx).Where("kb_id = ?", int64(kbID)).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]MemberView, len(rows))
	for i := range rows {
		out[i] = toMemberView(&rows[i])
	}
	return out, nil
}

// AddMember 新增成员（同一知识库下 subject_type + subject_id 唯一）。
func (s *Service) AddMember(ctx context.Context, kbID idgen.ID, f MemberForm) (*MemberView, error) {
	if _, err := s.get(ctx, kbID); err != nil {
		return nil, err
	}
	st, role := strings.TrimSpace(f.SubjectType), strings.TrimSpace(f.Role)
	if _, ok := subjectTypeSet[st]; !ok {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid subject type")
	}
	if _, ok := memberRoleSet[role]; !ok {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid member role")
	}
	if f.SubjectID == 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("subject id is required")
	}
	db := s.db.WithContext(ctx)
	var count int64
	if err := db.Model(&Member{}).
		Where("kb_id = ? AND subject_type = ? AND subject_id = ?", int64(kbID), st, int64(f.SubjectID)).
		Count(&count).Error; err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("member already exists")
	}
	m := Member{KbID: kbID, SubjectType: st, SubjectID: f.SubjectID, Role: role}
	if err := db.Create(&m).Error; err != nil {
		return nil, err
	}
	v := toMemberView(&m)
	return &v, nil
}

// UpdateMember 修改成员角色。
func (s *Service) UpdateMember(ctx context.Context, kbID, memberID idgen.ID, f MemberRoleForm) (*MemberView, error) {
	if _, err := s.get(ctx, kbID); err != nil {
		return nil, err
	}
	role := strings.TrimSpace(f.Role)
	if _, ok := memberRoleSet[role]; !ok {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid member role")
	}
	db := s.db.WithContext(ctx)
	var m Member
	err := db.First(&m, "id = ? AND kb_id = ?", int64(memberID), int64(kbID)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	if err := db.Model(&m).Update("role", role).Error; err != nil {
		return nil, err
	}
	m.Role = role
	v := toMemberView(&m)
	return &v, nil
}

// DeleteMember 删除成员。
func (s *Service) DeleteMember(ctx context.Context, kbID, memberID idgen.ID) error {
	if _, err := s.get(ctx, kbID); err != nil {
		return err
	}
	res := s.db.WithContext(ctx).Where("id = ? AND kb_id = ?", int64(memberID), int64(kbID)).Delete(&Member{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return response.NotFound("error.not_found")
	}
	return nil
}

// ListMembers GET /ragkbs/:id/members
func (h *Handler) ListMembers(c *gin.Context) {
	kbID, ok := paramID(c)
	if !ok {
		return
	}
	list, err := h.svc.ListMembers(c.Request.Context(), kbID)
	respond(c, list, err)
}

// AddMember POST /ragkbs/:id/members
func (h *Handler) AddMember(c *gin.Context) {
	kbID, ok := paramID(c)
	if !ok {
		return
	}
	var f MemberForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.AddMember(c.Request.Context(), kbID, f)
	respond(c, v, err)
}

// UpdateMember PUT /ragkbs/:id/members/:memberId
func (h *Handler) UpdateMember(c *gin.Context) {
	kbID, ok := paramID(c)
	if !ok {
		return
	}
	memberID, ok := paramNamed(c, "memberId")
	if !ok {
		return
	}
	var f MemberRoleForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.UpdateMember(c.Request.Context(), kbID, memberID, f)
	respond(c, v, err)
}

// DeleteMember DELETE /ragkbs/:id/members/:memberId
func (h *Handler) DeleteMember(c *gin.Context) {
	kbID, ok := paramID(c)
	if !ok {
		return
	}
	memberID, ok := paramNamed(c, "memberId")
	if !ok {
		return
	}
	respond(c, nil, h.svc.DeleteMember(c.Request.Context(), kbID, memberID))
}
