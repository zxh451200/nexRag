package ragmodel

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/internal/ragcrypto"
	"nextrag--git/internal/ragengine"
	"nextrag--git/internal/ragllm"
	"nextrag--git/pkg/idgen"
)

// secretMask 与前端打码值一致。
const secretMask = "********"

// Service 是 ragmodel 的业务层。
type Service struct{ db *gorm.DB }

// NewService 创建服务。
func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func toView(m *Model) View {
	key := ""
	if strings.TrimSpace(m.APIKey) != "" {
		key = secretMask
	}
	return View{
		ID: m.ID, Kind: m.Kind, Name: m.Name, Provider: m.Provider, BaseURL: m.BaseURL,
		Model: m.Model, APIKey: key, Dimension: m.Dimension, Enabled: m.Enabled,
		IsDefault: m.IsDefault, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (s *Service) get(ctx context.Context, id idgen.ID) (*Model, error) {
	var m Model
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// List 分页列表。
func (s *Service) List(ctx context.Context, q ListQuery) ([]View, int64, error) {
	base := s.db.WithContext(ctx).Model(&Model{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		base = base.Where("(name LIKE ? OR model LIKE ?)", like, like)
	}
	if k := strings.TrimSpace(q.Kind); k != "" {
		base = base.Where("kind = ?", k)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Model
	if err := base.Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]View, len(rows))
	for i := range rows {
		out[i] = toView(&rows[i])
	}
	return out, total, nil
}

// Get 返回详情。
func (s *Service) Get(ctx context.Context, id idgen.ID) (*View, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toView(m)
	return &v, nil
}

// Save 新增（id=0）或修改；apiKey 为空或打码值时保持原值。
func (s *Service) Save(ctx context.Context, id idgen.ID, f Form) (*View, error) {
	var m Model
	var cur *Model
	if id != 0 {
		c, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		m, cur = *c, c
	}
	m.Kind = strings.TrimSpace(f.Kind)
	m.Name = strings.TrimSpace(f.Name)
	m.Provider = strings.TrimSpace(f.Provider)
	m.BaseURL = strings.TrimSpace(f.BaseURL)
	m.Model = strings.TrimSpace(f.Model)
	m.Dimension = f.Dimension
	m.Enabled = f.Enabled
	m.IsDefault = f.IsDefault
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
	v := toView(&m)
	return &v, nil
}

// Delete 删除。
func (s *Service) Delete(ctx context.Context, ids []idgen.ID) error {
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return s.db.WithContext(ctx).Where("id IN ?", out).Delete(&Model{}).Error
}

// ResolveConfig 解析引擎配置：NEXRAG_* 环境变量为底，DB 中启用的 engine 行可覆盖。
func (s *Service) ResolveConfig(ctx context.Context) ragengine.Config {
	cfg := ragengine.FromEnv()
	cfg.DB = s.db
	var m Model
	if err := s.db.WithContext(ctx).
		Where("kind = ? AND enabled = ?", KindEngine, true).
		Order("is_default DESC, id DESC").First(&m).Error; err == nil {
		if m.Provider != "" {
			cfg.Kind = m.Provider
		}
		if m.BaseURL != "" {
			cfg.BaseURL = m.BaseURL
		}
		if key, derr := ragcrypto.Decrypt(m.APIKey); derr == nil && key != "" {
			cfg.APIKey = key
		}
	}
	cfg = cfg.Normalize()
	// native 本地引擎：可选用启用的 embedding 配置做「向量 + 关键词」混合检索。
	// 未配置 embedding 时 Embedder 为 nil，检索自动降级为纯关键词（无外部模型也能跑），不报错。
	if cfg.Kind == "native" {
		if ecfg, eerr := s.EmbeddingConfig(ctx); eerr == nil {
			cfg.Embedder = ragllm.New(ecfg)
			cfg.EmbeddingModel = ecfg.Model
		}
	}
	return cfg
}

// Engine 按当前配置创建引擎适配器；未配置时返回 ragengine.ErrDisabled。
func (s *Service) Engine(ctx context.Context) (ragengine.Engine, error) {
	return ragengine.New(s.ResolveConfig(ctx))
}

// resolve 取某类里默认启用的模型配置；没有则返回 nil, nil。
func (s *Service) resolve(ctx context.Context, kind string) (*Model, error) {
	var m Model
	err := s.db.WithContext(ctx).Where("kind = ? AND enabled = ?", kind, true).
		Order("is_default DESC, id DESC").First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Service) modelConfig(ctx context.Context, kind string) (ragllm.Config, error) {
	m, err := s.resolve(ctx, kind)
	if err != nil {
		return ragllm.Config{}, err
	}
	if m == nil {
		return ragllm.Config{}, ragllm.ErrDisabled
	}
	key, _ := ragcrypto.Decrypt(m.APIKey)
	cfg := ragllm.Config{BaseURL: m.BaseURL, APIKey: key, Model: m.Model, Provider: m.Provider}.Normalize()
	if !cfg.Enabled() {
		return ragllm.Config{}, ragllm.ErrDisabled
	}
	return cfg, nil
}

// LLMConfig 返回默认启用的 LLM 配置。
func (s *Service) LLMConfig(ctx context.Context) (ragllm.Config, error) {
	return s.modelConfig(ctx, KindLLM)
}

// EmbeddingConfig 返回 embedding 配置：优先取启用的 Embedding Profile，否则回落到 kind=embedding 的模型配置。
func (s *Service) EmbeddingConfig(ctx context.Context) (ragllm.Config, error) {
	p, err := s.enabledProfile(ctx)
	if err != nil {
		return ragllm.Config{}, err
	}
	if p != nil {
		key, _ := ragcrypto.Decrypt(p.APIKey)
		cfg := ragllm.Config{BaseURL: p.BaseURL, APIKey: key, Model: p.Model, Provider: p.Provider}.Normalize()
		if cfg.Enabled() {
			return cfg, nil
		}
	}
	return s.modelConfig(ctx, KindEmbedding)
}

// RerankConfig 返回默认启用的 rerank 配置。
func (s *Service) RerankConfig(ctx context.Context) (ragllm.Config, error) {
	return s.modelConfig(ctx, KindRerank)
}
