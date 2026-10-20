package ragorch

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/core/response"
	"nextrag--git/pkg/idgen"
)

// WorkflowVersion 对应表 biz_rag_workflow_version：工作流图的一个历史版本快照。
type WorkflowVersion struct {
	database.TenantModel
	WorkflowID idgen.ID `gorm:"column:workflow_id;index"`
	Version    int      `gorm:"column:version"`
	Graph      string   `gorm:"column:graph"` // {nodes:[],edges:[]} 的 JSON 文本
	Note       string   `gorm:"column:note"`
	Status     string   `gorm:"column:status"` // draft | published
}

// TableName 指定表名。
func (WorkflowVersion) TableName() string { return "biz_rag_workflow_version" }

// VersionView 是版本条目的返回表示（不含 graph）。
type VersionView struct {
	ID         idgen.ID  `json:"id"`
	WorkflowID idgen.ID  `json:"workflowId"`
	Version    int       `json:"version"`
	Note       string    `json:"note"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// VersionDetailView 是版本详情的返回表示（含 graph）。
type VersionDetailView struct {
	VersionView
	Graph json.RawMessage `json:"graph"`
}

// VersionForm 是保存新版本的请求体。
type VersionForm struct {
	Note string `json:"note" binding:"max=512"`
}

func toVersionView(m *WorkflowVersion) VersionView {
	return VersionView{
		ID: m.ID, WorkflowID: m.WorkflowID, Version: m.Version, Note: m.Note,
		Status: m.Status, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func toVersionDetail(m *WorkflowVersion) VersionDetailView {
	return VersionDetailView{VersionView: toVersionView(m), Graph: graphJSON(m.Graph)}
}

func (s *Service) getVersion(ctx context.Context, workflowID, versionID idgen.ID) (*WorkflowVersion, error) {
	var m WorkflowVersion
	err := s.db.WithContext(ctx).Where("id = ? AND workflow_id = ?", int64(versionID), int64(workflowID)).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// ListVersions 返回某个工作流的版本（按 version 倒序）。
func (s *Service) ListVersions(ctx context.Context, workflowID idgen.ID) ([]VersionView, error) {
	if _, err := s.get(ctx, workflowID); err != nil {
		return nil, err
	}
	var rows []WorkflowVersion
	if err := s.db.WithContext(ctx).Where("workflow_id = ?", int64(workflowID)).Order("version DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]VersionView, len(rows))
	for i := range rows {
		out[i] = toVersionView(&rows[i])
	}
	return out, nil
}

// CreateVersion 把当前工作流的 graph 存为一个新版本，version = 现有最大值+1，status=draft。
func (s *Service) CreateVersion(ctx context.Context, workflowID idgen.ID, f VersionForm) (*VersionView, error) {
	w, err := s.get(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	var maxV int
	if err := s.db.WithContext(ctx).Model(&WorkflowVersion{}).
		Where("workflow_id = ?", int64(workflowID)).Select("COALESCE(MAX(version), 0)").Scan(&maxV).Error; err != nil {
		return nil, err
	}
	m := &WorkflowVersion{
		WorkflowID: workflowID, Version: maxV + 1, Graph: w.Graph,
		Note: strings.TrimSpace(f.Note), Status: WorkflowStatusDraft,
	}
	if err := s.db.WithContext(ctx).Create(m).Error; err != nil {
		return nil, err
	}
	v := toVersionView(m)
	return &v, nil
}

// GetVersion 返回版本详情（含 graph）。
func (s *Service) GetVersion(ctx context.Context, workflowID, versionID idgen.ID) (*VersionDetailView, error) {
	m, err := s.getVersion(ctx, workflowID, versionID)
	if err != nil {
		return nil, err
	}
	v := toVersionDetail(m)
	return &v, nil
}

// PublishVersion 把该版本 graph 写回工作流，并把该版本置 published、同工作流其它版本置回 draft。
func (s *Service) PublishVersion(ctx context.Context, workflowID, versionID idgen.ID) (*VersionDetailView, error) {
	m, err := s.getVersion(ctx, workflowID, versionID)
	if err != nil {
		return nil, err
	}
	w, err := s.get(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		w.Graph = m.Graph
		w.Status = WorkflowStatusPublished
		if err := tx.Save(w).Error; err != nil {
			return err
		}
		if err := tx.Model(&WorkflowVersion{}).Where("workflow_id = ?", int64(workflowID)).
			Update("status", WorkflowStatusDraft).Error; err != nil {
			return err
		}
		m.Status = WorkflowStatusPublished
		return tx.Save(m).Error
	})
	if err != nil {
		return nil, err
	}
	v := toVersionDetail(m)
	return &v, nil
}

func paramVersionID(c *gin.Context) (idgen.ID, bool) {
	id, err := idgen.Parse(c.Param("vid"))
	if err != nil || id == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return 0, false
	}
	return id, true
}

// ListVersions GET /ragorches/workflows/:id/versions
func (h *Handler) ListVersions(c *gin.Context) {
	if id, ok := paramID(c); ok {
		list, err := h.svc.ListVersions(c.Request.Context(), id)
		respond(c, list, err)
	}
}

// CreateVersion POST /ragorches/workflows/:id/versions
func (h *Handler) CreateVersion(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	var f VersionForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.CreateVersion(c.Request.Context(), id, f)
	respond(c, v, err)
}

// GetVersion GET /ragorches/workflows/:id/versions/:vid
func (h *Handler) GetVersion(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	vid, ok := paramVersionID(c)
	if !ok {
		return
	}
	v, err := h.svc.GetVersion(c.Request.Context(), id, vid)
	respond(c, v, err)
}

// PublishVersion POST /ragorches/workflows/:id/versions/:vid/publish
func (h *Handler) PublishVersion(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	vid, ok := paramVersionID(c)
	if !ok {
		return
	}
	v, err := h.svc.PublishVersion(c.Request.Context(), id, vid)
	respond(c, v, err)
}
