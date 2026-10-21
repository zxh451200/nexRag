package ragvoice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"nextrag--git/core/response"
	"nextrag--git/internal/ragcrypto"
	"nextrag--git/pkg/idgen"
)

const maxAudioBytes = 25 << 20 // 上传音频上限 25MB

// Service 是 ragvoice 的业务层。
type Service struct {
	db  *gorm.DB
	cli *http.Client
}

// NewService 创建服务。
func NewService(db *gorm.DB) *Service {
	return &Service{db: db, cli: &http.Client{Timeout: 60 * time.Second}}
}

func toView(m *Profile) View {
	key := ""
	if strings.TrimSpace(m.APIKey) != "" {
		key = apiKeyMask
	}
	return View{
		ID: m.ID, Name: m.Name, Kind: m.Kind, Provider: m.Provider, BaseURL: m.BaseURL,
		Model: m.Model, Voice: m.Voice, APIKey: key, Enabled: m.Enabled, IsDefault: m.IsDefault,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (s *Service) get(ctx context.Context, id idgen.ID) (*Profile, error) {
	var m Profile
	err := s.db.WithContext(ctx).First(&m, "id = ?", int64(id)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.NotFound("error.not_found")
	}
	return &m, err
}

// List 分页列表，支持关键字与 kind 过滤。
func (s *Service) List(ctx context.Context, q ListQuery) ([]View, int64, error) {
	base := s.db.WithContext(ctx).Model(&Profile{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := likeArg(kw)
		base = base.Where("(name LIKE ? OR model LIKE ? OR provider LIKE ?)", like, like, like)
	}
	if k := strings.TrimSpace(q.Kind); k != "" {
		base = base.Where("kind = ?", k)
	}
	base = base.Session(&gorm.Session{})
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Profile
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

// Save 新增（id=0）或修改；apiKey 为空或打码值时保持原值；isDefault 为真时把同类其它置 0。
func (s *Service) Save(ctx context.Context, id idgen.ID, f Form) (*View, error) {
	var m Profile
	var cur *Profile
	if id != 0 {
		c, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		m, cur = *c, c
	}
	m.Name = strings.TrimSpace(f.Name)
	m.Kind = strings.TrimSpace(f.Kind)
	m.Provider = strings.TrimSpace(f.Provider)
	m.BaseURL = strings.TrimSpace(f.BaseURL)
	m.Model = strings.TrimSpace(f.Model)
	m.Voice = strings.TrimSpace(f.Voice)
	if f.Enabled != nil {
		m.Enabled = *f.Enabled
	} else if id == 0 {
		m.Enabled = true
	}
	if f.IsDefault != nil {
		m.IsDefault = *f.IsDefault
	}
	switch {
	case f.APIKey == "" || f.APIKey == apiKeyMask:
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
	if m.IsDefault {
		if err := db.Model(&Profile{}).Where("kind = ? AND id <> ?", m.Kind, int64(m.ID)).
			Update("is_default", false).Error; err != nil {
			return nil, err
		}
	}
	v := toView(&m)
	return &v, nil
}

// Delete 删除。
func (s *Service) Delete(ctx context.Context, ids []idgen.ID) error {
	if len(ids) == 0 {
		return nil
	}
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return s.db.WithContext(ctx).Where("id IN ?", out).Delete(&Profile{}).Error
}

// resolve 取某类默认启用的语音配置；未配置返回明确错误。
func (s *Service) resolve(ctx context.Context, kind string) (*Profile, error) {
	var m Profile
	err := s.db.WithContext(ctx).Where("kind = ? AND enabled = ?", kind, true).
		Order("is_default DESC, id DESC").First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.Unavailable("ragvoice.error.notConfigured").WithMsg("no enabled " + kind + " voice profile")
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(m.BaseURL) == "" || strings.TrimSpace(m.Model) == "" {
		return nil, response.Unavailable("ragvoice.error.notConfigured").WithMsg(kind + " voice profile missing baseUrl/model")
	}
	return &m, nil
}

func (s *Service) apiKey(m *Profile) string {
	if k, err := ragcrypto.Decrypt(m.APIKey); err == nil {
		return k
	}
	return ""
}

// Transcribe 用默认 ASR 配置把音频转成文字（转发 /audio/transcriptions）。
func (s *Service) Transcribe(ctx context.Context, filename, contentType string, data []byte) (*TranscribeResult, error) {
	if len(data) == 0 {
		return nil, response.BadRequest("error.bad_request").WithMsg("empty audio file")
	}
	if len(data) > maxAudioBytes {
		return nil, response.BadRequest("error.bad_request").WithMsg("audio file too large")
	}
	m, err := s.resolve(ctx, KindASR)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("model", m.Model); err != nil {
		return nil, err
	}
	if ct := strings.TrimSpace(contentType); ct != "" {
		// 部分服务端需要方言/格式提示，透传原始 content-type 到 file part。
	}
	part, err := w.CreateFormFile("file", orDefault(filename, "audio"))
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(m.BaseURL, "/audio/transcriptions"), &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if key := s.apiKey(m); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := s.cli.Do(req)
	if err != nil {
		return nil, response.Unavailable("ragvoice.error.upstream").WithMsg(err.Error())
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, response.Unavailable("ragvoice.error.upstream").
			WithMsg(fmt.Sprintf("upstream status %d: %s", resp.StatusCode, strings.TrimSpace(string(body))))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, response.Unavailable("ragvoice.error.upstream").WithMsg("malformed upstream response")
	}
	return &TranscribeResult{Text: out.Text}, nil
}

// Speech 用默认 TTS 配置把文本合成音频（转发 /audio/speech），返回音频字节。
func (s *Service) Speech(ctx context.Context, text, voice string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, response.BadRequest("error.bad_request").WithMsg("empty text")
	}
	m, err := s.resolve(ctx, KindTTS)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(voice) == "" {
		voice = m.Voice
	}
	payload := map[string]any{"model": m.Model, "input": text, "response_format": "mp3"}
	if strings.TrimSpace(voice) != "" {
		payload["voice"] = voice
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(m.BaseURL, "/audio/speech"), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := s.apiKey(m); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := s.cli.Do(req)
	if err != nil {
		return nil, response.Unavailable("ragvoice.error.upstream").WithMsg(err.Error())
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, response.Unavailable("ragvoice.error.upstream").
			WithMsg(fmt.Sprintf("upstream status %d: %s", resp.StatusCode, strings.TrimSpace(string(body))))
	}
	return body, nil
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
