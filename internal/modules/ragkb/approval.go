package ragkb

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core/auth"
	"nextrag--git/core/database"
	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// 审批动作（action 白名单）。
const (
	ActionPublish = "publish"
	ActionOffline = "offline"
	ActionDelete  = "delete"
)

// 审批状态（status 白名单；与知识库状态常量区分，加 Approval 前缀）。
const (
	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalRejected = "rejected"
)

var approvalActionSet = map[string]struct{}{ActionPublish: {}, ActionOffline: {}, ActionDelete: {}}
var approvalStatusSet = map[string]struct{}{ApprovalPending: {}, ApprovalApproved: {}, ApprovalRejected: {}}

// Approval 对应表 biz_rag_approval：知识库 / 文档的发布、下线、删除审批。
type Approval struct {
	database.TenantModel
	KbID        idgen.ID   `gorm:"column:kb_id"`
	DocID       idgen.ID   `gorm:"column:doc_id"`
	Action      string     `gorm:"column:action"`
	Status      string     `gorm:"column:status"`
	ApplicantID idgen.ID   `gorm:"column:applicant_id"`
	ApproverID  idgen.ID   `gorm:"column:approver_id"`
	Reason      string     `gorm:"column:reason"`
	Note        string     `gorm:"column:note"`
	DecidedAt   *time.Time `gorm:"column:decided_at"`
}

// TableName 指定表名。
func (Approval) TableName() string { return "biz_rag_approval" }

// ApprovalView 是审批接口返回的表示。
type ApprovalView struct {
	ID          idgen.ID   `json:"id"`
	KbID        idgen.ID   `json:"kbId"`
	DocID       idgen.ID   `json:"docId"`
	Action      string     `json:"action"`
	Status      string     `json:"status"`
	ApplicantID idgen.ID   `json:"applicantId"`
	ApproverID  idgen.ID   `json:"approverId"`
	Reason      string     `json:"reason"`
	Note        string     `json:"note"`
	DecidedAt   *time.Time `json:"decidedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// ApprovalForm 是提交审批的请求体。
type ApprovalForm struct {
	KbID   idgen.ID `json:"kbId"`
	DocID  idgen.ID `json:"docId"`
	Action string   `json:"action"`
	Reason string   `json:"reason"`
}

// ApprovalRejectForm 是驳回审批的请求体。
type ApprovalRejectForm struct {
	Note string `json:"note"`
}

// ApprovalListQuery 是审批列表查询条件。
type ApprovalListQuery struct {
	Status   string
	Page     int
	PageSize int
}

func toApprovalView(m *Approval) ApprovalView {
	return ApprovalView{
		ID: m.ID, KbID: m.KbID, DocID: m.DocID, Action: m.Action, Status: m.Status,
		ApplicantID: m.ApplicantID, ApproverID: m.ApproverID, Reason: m.Reason, Note: m.Note,
		DecidedAt: m.DecidedAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// currentUserID 取当前登录用户 ID（未登录返回 403）。
func currentUserID(c *gin.Context) (idgen.ID, bool) {
	cl := auth.ClaimsFrom(c)
	if cl == nil || cl.UserID == 0 {
		response.Fail(c, response.Forbidden("error.forbidden"))
		return 0, false
	}
	return cl.UserID, true
}

// ListApprovals 分页列表，可按 status 过滤。
func (s *Service) ListApprovals(ctx context.Context, q ApprovalListQuery) ([]ApprovalView, int64, error) {
	base := s.db.WithContext(ctx).Model(&Approval{})
	if st := strings.TrimSpace(q.Status); st != "" {
		base = base.Where("status = ?", st)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Approval
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]ApprovalView, len(rows))
	for i := range rows {
		out[i] = toApprovalView(&rows[i])
	}
	return out, total, nil
}

// SubmitApproval 提交审批：状态置 pending，记录申请人与动作。
func (s *Service) SubmitApproval(ctx context.Context, applicantID idgen.ID, f ApprovalForm) (*ApprovalView, error) {
	action := strings.TrimSpace(f.Action)
	if _, ok := approvalActionSet[action]; !ok {
		return nil, response.BadRequest("error.bad_request").WithMsg("invalid action")
	}
	if f.KbID == 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("kbId is required")
	}
	if _, err := s.get(ctx, f.KbID); err != nil {
		return nil, err
	}
	m := Approval{
		KbID: f.KbID, DocID: f.DocID, Action: action, Status: ApprovalPending,
		ApplicantID: applicantID, Reason: strings.TrimSpace(f.Reason),
	}
	if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	v := toApprovalView(&m)
	return &v, nil
}

// decide 是审批决策的公共实现：只允许从 pending 迁移，已决策的不可再次决策。
func (s *Service) decide(ctx context.Context, id idgen.ID, approve bool, note string, approverID idgen.ID) (*ApprovalView, error) {
	db := s.db.WithContext(ctx)
	var m Approval
	err := db.First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	if err != nil {
		return nil, err
	}
	if m.Status != ApprovalPending {
		return nil, response.BadRequest("error.bad_request").WithMsg("approval already decided")
	}
	now := time.Now()
	updates := map[string]any{"approver_id": int64(approverID), "decided_at": now}
	if approve {
		updates["status"] = ApprovalApproved
	} else {
		updates["status"] = ApprovalRejected
		updates["note"] = strings.TrimSpace(note)
	}
	if err := db.Model(&m).Updates(updates).Error; err != nil {
		return nil, err
	}
	m.Status = updates["status"].(string)
	m.ApproverID = approverID
	m.DecidedAt = &now
	if !approve {
		m.Note = updates["note"].(string)
	}
	v := toApprovalView(&m)
	return &v, nil
}

// ApproveApproval 通过审批：置 approved，记录 approver_id 与 decided_at。
func (s *Service) ApproveApproval(ctx context.Context, id, approverID idgen.ID) (*ApprovalView, error) {
	return s.decide(ctx, id, true, "", approverID)
}

// RejectApproval 驳回审批：置 rejected，记录 note（同时记录 approver_id 与 decided_at）。
func (s *Service) RejectApproval(ctx context.Context, id idgen.ID, f ApprovalRejectForm, approverID idgen.ID) (*ApprovalView, error) {
	return s.decide(ctx, id, false, f.Note, approverID)
}

// ListApprovals GET /ragkbs/approvals
func (h *Handler) ListApprovals(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := ApprovalListQuery{
		Status:   strings.TrimSpace(c.Query("status")),
		Page:     page,
		PageSize: size,
	}
	list, total, err := h.svc.ListApprovals(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// SubmitApproval POST /ragkbs/approvals
func (h *Handler) SubmitApproval(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	var f ApprovalForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SubmitApproval(c.Request.Context(), uid, f)
	respond(c, v, err)
}

// ApproveApproval POST /ragkbs/approvals/:id/approve
func (h *Handler) ApproveApproval(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	id, ok := paramID(c)
	if !ok {
		return
	}
	v, err := h.svc.ApproveApproval(c.Request.Context(), id, uid)
	respond(c, v, err)
}

// RejectApproval POST /ragkbs/approvals/:id/reject
func (h *Handler) RejectApproval(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f ApprovalRejectForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.RejectApproval(c.Request.Context(), id, f, uid)
	respond(c, v, err)
}
