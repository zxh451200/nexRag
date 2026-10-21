package ragmodel

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/core/response"
	"nextrag--git/internal/ragcrypto"
	logmod "nextrag--git/modules/log"
	"nextrag--git/pkg/idgen"
)

// EmbeddingProfile 对应表 biz_rag_embedding_profile：独立的 embedding 接入配置。
// api_key 用 core/secret 加密存储，读取时打码返回。
type EmbeddingProfile struct {
	database.TenantModel
	Name      string `gorm:"column:name"`      // 展示名
	Provider  string `gorm:"column:provider"`  // openai|qwen|bge|tei|...
	Model     string `gorm:"column:model"`     // 模型标识（如 bge-m3）
	Dimension int    `gorm:"column:dimension"` // 向量维度
	BaseURL   string `gorm:"column:base_url"`  // OpenAI 兼容地址
	APIKey    string `gorm:"column:api_key"`   // 加密存储（enc:v1:）
	Enabled   bool   `gorm:"column:enabled"`
}

// TableName 指定表名。
func (EmbeddingProfile) TableName() string { return "biz_rag_embedding_profile" }

// ProfileView 是接口返回的表示（ID 是字符串；API key 打码）。
type ProfileView struct {
	ID        idgen.ID  `json:"id"`
	Name      string    `json:"name"`
	Provider  string    `json:"provider"`
	Model     string    `json:"model"`
	Dimension int       `json:"dimension"`
	BaseURL   string    `json:"baseUrl"`
	APIKey    string    `json:"apiKey"` // 已设置时返回 ********，否则空
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ProfileForm 是新增 / 修改的请求体。apiKey 为空或等于打码值时表示保持不变。
type ProfileForm struct {
	Name      string `json:"name" binding:"required,max=128"`
	Provider  string `json:"provider" binding:"max=32"`
	Model     string `json:"model" binding:"max=128"`
	Dimension int    `json:"dimension"`
	BaseURL   string `json:"baseUrl" binding:"max=255"`
	APIKey    string `json:"apiKey" binding:"max=2000"`
	Enabled   bool   `json:"enabled"`
}

func profileView(m *EmbeddingProfile) ProfileView {
	key := ""
	if strings.TrimSpace(m.APIKey) != "" {
		key = secretMask
	}
	return ProfileView{
		ID: m.ID, Name: m.Name, Provider: m.Provider, Model: m.Model, Dimension: m.Dimension,
		BaseURL: m.BaseURL, APIKey: key, Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (s *Service) getProfile(ctx context.Context, id idgen.ID) (*EmbeddingProfile, error) {
	var m EmbeddingProfile
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// enabledProfile 取一条启用的 embedding profile；没有则返回 nil, nil。
func (s *Service) enabledProfile(ctx context.Context) (*EmbeddingProfile, error) {
	var m EmbeddingProfile
	err := s.db.WithContext(ctx).Where("enabled = ?", true).Order("id DESC").First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ListProfiles 返回全部 embedding profile（新的在前）。
func (s *Service) ListProfiles(ctx context.Context) ([]ProfileView, error) {
	var rows []EmbeddingProfile
	if err := s.db.WithContext(ctx).Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ProfileView, len(rows))
	for i := range rows {
		out[i] = profileView(&rows[i])
	}
	return out, nil
}

// GetProfile 返回详情。
func (s *Service) GetProfile(ctx context.Context, id idgen.ID) (*ProfileView, error) {
	m, err := s.getProfile(ctx, id)
	if err != nil {
		return nil, err
	}
	v := profileView(m)
	return &v, nil
}

// SaveProfile 新增（id=0）或修改；apiKey 为空或打码值时保持原值。
func (s *Service) SaveProfile(ctx context.Context, id idgen.ID, f ProfileForm) (*ProfileView, error) {
	var m EmbeddingProfile
	var cur *EmbeddingProfile
	if id != 0 {
		c, err := s.getProfile(ctx, id)
		if err != nil {
			return nil, err
		}
		m, cur = *c, c
	}
	m.Name = strings.TrimSpace(f.Name)
	m.Provider = strings.TrimSpace(f.Provider)
	m.Model = strings.TrimSpace(f.Model)
	m.Dimension = f.Dimension
	m.BaseURL = strings.TrimSpace(f.BaseURL)
	m.Enabled = f.Enabled
	switch {
	case f.APIKey == "" || f.APIKey == secretMask:
		if cur != nil {
			m.APIKey = cur.APIKey
		}
	default:
		enc, err := ragcrypto.Encrypt(f.APIKey)
		if err != nil {
			return nil, err
		}
		m.APIKey = enc
	}
	db := s.db.WithContext(ctx)
	if id == 0 {
		if err := db.Create(&m).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&m).Error; err != nil {
		return nil, err
	}
	v := profileView(&m)
	return &v, nil
}

// DeleteProfiles 删除若干个 profile。
func (s *Service) DeleteProfiles(ctx context.Context, ids []idgen.ID) error {
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return s.db.WithContext(ctx).Where("id IN ?", out).Delete(&EmbeddingProfile{}).Error
}

func paramProfileID(c *gin.Context) (idgen.ID, bool) {
	id, err := idgen.Parse(c.Param("pid"))
	if err != nil || id == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return 0, false
	}
	return id, true
}

// audit 请求时再取 log.Default()（业务模块的 init 早于内置模块，Register 时缓存会拿到 nil）。
func audit(typ string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc := logmod.Default(); svc != nil {
			svc.Middleware("ragmodel", typ)(c)
			return
		}
		c.Next()
	}
}

// ProfileList GET /ragmodels/embedding-profiles
func (h *Handler) ProfileList(c *gin.Context) {
	list, err := h.svc.ListProfiles(c.Request.Context())
	respond(c, list, err)
}

// ProfileGet GET /ragmodels/embedding-profiles/:pid
func (h *Handler) ProfileGet(c *gin.Context) {
	if id, ok := paramProfileID(c); ok {
		v, err := h.svc.GetProfile(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// ProfileCreate POST /ragmodels/embedding-profiles
func (h *Handler) ProfileCreate(c *gin.Context) {
	var f ProfileForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveProfile(c.Request.Context(), 0, f)
	respond(c, v, err)
}

// ProfileUpdate PUT /ragmodels/embedding-profiles/:pid
func (h *Handler) ProfileUpdate(c *gin.Context) {
	id, ok := paramProfileID(c)
	if !ok {
		return
	}
	var f ProfileForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveProfile(c.Request.Context(), id, f)
	respond(c, v, err)
}

// ProfileDelete DELETE /ragmodels/embedding-profiles/:pid
func (h *Handler) ProfileDelete(c *gin.Context) {
	if id, ok := paramProfileID(c); ok {
		respond(c, nil, h.svc.DeleteProfiles(c.Request.Context(), []idgen.ID{id}))
	}
}
