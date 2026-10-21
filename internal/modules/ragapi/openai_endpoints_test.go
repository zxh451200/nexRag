package ragapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 对外 OpenAI 兼容端点的契约测试：用 sqlmock 造 DB，不连真库。

const testAPIKey = "sk-nexrag-test-key"

// newAPITestSvc 造一个不连真库的 Service。
func newAPITestSvc(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(gormmysql.New(gormmysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return NewService(db), mock
}

func newOpenAIRouter(h *Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	e.GET("/v1/models", h.Models)
	e.POST("/v1/chat/completions", h.ChatCompletions)
	e.POST("/v1/embeddings", h.Embeddings)
	e.POST("/v1/rerank", h.Rerank)
	return e
}

func doAPI(t *testing.T, e *gin.Engine, method, path, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	return w
}

// expectAuthOK 让 sha256(testAPIKey) 命中一条启用的 API Key。
func expectAuthOK(mock sqlmock.Sqlmock, scopes string, quotaDaily int, usedDay string, usedReq int64) {
	rows := sqlmock.NewRows([]string{"id", "tenant_id", "key_hash", "scopes", "model", "enabled", "quota_daily", "used_day", "used_requests", "used_tokens"}).
		AddRow(int64(7), int64(1), sha256hex(testAPIKey), scopes, "", true, quotaDaily, usedDay, usedReq, int64(0))
	mock.ExpectQuery("SELECT .* FROM `biz_rag_api_key`").WillReturnRows(rows)
}

// expectAuthMiss 让鉴权查询匹配不到任何 key。
func expectAuthMiss(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT .* FROM `biz_rag_api_key`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
}

// apiErrorEnvelope 是 OpenAI 错误体。
type apiErrorEnvelope struct {
	Error struct {
		Message string          `json:"message"`
		Type    string          `json:"type"`
		Param   json.RawMessage `json:"param"`
		Code    json.RawMessage `json:"code"`
	} `json:"error"`
}

// decodeAPIError 校验响应是 OpenAI 错误体（含 message/type/param/code），返回解析结果。
func decodeAPIError(t *testing.T, w *httptest.ResponseRecorder) apiErrorEnvelope {
	t.Helper()
	var env apiErrorEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("响应不是 JSON: %v (%s)", err, w.Body.String())
	}
	if env.Error.Message == "" {
		t.Fatalf("error.message 为空: %s", w.Body.String())
	}
	if env.Error.Type == "" {
		t.Fatalf("error.type 为空: %s", w.Body.String())
	}
	if env.Error.Param == nil {
		t.Fatalf("error.param 缺失（应为 null）: %s", w.Body.String())
	}
	if env.Error.Code == nil {
		t.Fatalf("error.code 缺失: %s", w.Body.String())
	}
	return env
}

// sseUsage 是流式 usage chunk 的 usage。
type sseUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// sseEvent 是一条 SSE data 事件（[DONE] 只标记 Done）。
type sseEvent struct {
	Done    bool
	Choices []json.RawMessage
	Usage   *sseUsage
}

func parseSSE(t *testing.T, body string) []sseEvent {
	t.Helper()
	var evs []sseEvent
	for _, block := range strings.Split(body, "\n\n") {
		block = strings.TrimSpace(block)
		if !strings.HasPrefix(block, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(block, "data:"))
		if payload == "[DONE]" {
			evs = append(evs, sseEvent{Done: true})
			continue
		}
		var raw struct {
			Choices []json.RawMessage `json:"choices"`
			Usage   *sseUsage         `json:"usage"`
		}
		if err := json.Unmarshal([]byte(payload), &raw); err != nil {
			t.Fatalf("SSE 片段不是 JSON: %v (%s)", err, payload)
		}
		evs = append(evs, sseEvent{Choices: raw.Choices, Usage: raw.Usage})
	}
	return evs
}

// TestModelsNoKeyUnauthorized 无 key -> 401，且是 OpenAI 错误体。
func TestModelsNoKeyUnauthorized(t *testing.T) {
	svc, _ := newAPITestSvc(t)
	e := newOpenAIRouter(NewHandler(svc))
	w := doAPI(t, e, http.MethodGet, "/v1/models", "", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d, want 401 (%s)", w.Code, w.Body.String())
	}
	env := decodeAPIError(t, w)
	if env.Error.Type != "authentication_error" {
		t.Fatalf("error.type = %q, want authentication_error", env.Error.Type)
	}
}

// TestModelsWithKey 带合法 key -> 200，data 非空且每条含 id/object/created/owned_by。
// 这里 DB 未配置任何模型，走兜底清单，验证「永远至少 1 条」。
func TestModelsWithKey(t *testing.T) {
	svc, mock := newAPITestSvc(t)
	e := newOpenAIRouter(NewHandler(svc))
	expectAuthOK(mock, "", 0, "", 0)
	mock.ExpectQuery("SELECT .* FROM `biz_rag_model`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	w := doAPI(t, e, http.MethodGet, "/v1/models", testAPIKey, "")
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var res struct {
		Object string `json:"object"`
		Data   []struct {
			ID      string `json:"id"`
			Object  string `json:"object"`
			Created int64  `json:"created"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("解析响应失败: %v (%s)", err, w.Body.String())
	}
	if res.Object != "list" {
		t.Fatalf("object = %q, want list", res.Object)
	}
	if len(res.Data) == 0 {
		t.Fatalf("data 为空，兜底至少应返回 1 条")
	}
	for _, m := range res.Data {
		if m.ID == "" || m.Object != "model" || m.Created <= 0 || m.OwnedBy != "nexrag" {
			t.Fatalf("模型字段不完整: %+v", m)
		}
	}
}

// TestModelsIncludesConfigured 有配置时以 biz_rag_model 的 Model 字段作为模型名。
func TestModelsIncludesConfigured(t *testing.T) {
	svc, mock := newAPITestSvc(t)
	e := newOpenAIRouter(NewHandler(svc))
	expectAuthOK(mock, "", 0, "", 0)
	rows := sqlmock.NewRows([]string{"id", "tenant_id", "kind", "name", "model", "enabled", "created_at"}).
		AddRow(int64(11), int64(1), "embedding", "Embed", "my-embed", true, time.Now().UTC())
	mock.ExpectQuery("SELECT .* FROM `biz_rag_model`").WillReturnRows(rows)
	w := doAPI(t, e, http.MethodGet, "/v1/models", testAPIKey, "")
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var res struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("解析响应失败: %v (%s)", err, w.Body.String())
	}
	found := false
	for _, m := range res.Data {
		if m.ID == "my-embed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("未包含已配置模型 my-embed: %s", w.Body.String())
	}
}

// TestChatStreamIncludeUsage 流式 + include_usage=true：[DONE] 之前有且仅有一个 choices 为空且带 usage 的 chunk。
func TestChatStreamIncludeUsage(t *testing.T) {
	svc, mock := newAPITestSvc(t)
	e := newOpenAIRouter(NewHandler(svc))
	expectAuthOK(mock, "", 0, "", 0)
	mock.ExpectQuery("SELECT .* FROM `biz_rag_quota`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	body := `{"messages":[{"role":"user","content":"你好"}],"stream":true,"stream_options":{"include_usage":true}}`
	w := doAPI(t, e, http.MethodPost, "/v1/chat/completions", testAPIKey, body)
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	evs := parseSSE(t, w.Body.String())
	doneIdx, usageIdx, usageCount := -1, -1, 0
	var usage *sseUsage
	for i, ev := range evs {
		if ev.Done {
			doneIdx = i
			continue
		}
		if ev.Usage != nil && len(ev.Choices) == 0 {
			usageCount++
			usageIdx = i
			usage = ev.Usage
		}
	}
	if doneIdx < 0 {
		t.Fatalf("缺少 data: [DONE]（%s）", w.Body.String())
	}
	if usageCount != 1 {
		t.Fatalf("choices 为空且带 usage 的 chunk 数 = %d, want 1（%s）", usageCount, w.Body.String())
	}
	if usageIdx >= doneIdx {
		t.Fatalf("usage chunk 必须出现在 [DONE] 之前（usage#%d done#%d）", usageIdx, doneIdx)
	}
	if usage.TotalTokens != usage.PromptTokens+usage.CompletionTokens || usage.TotalTokens <= 0 {
		t.Fatalf("usage 计数不合法: %+v", *usage)
	}
}

// TestChatStreamNoUsageChunk include_usage 缺省 / false 时都不得出现 usage chunk（保持既有契约）。
func TestChatStreamNoUsageChunk(t *testing.T) {
	cases := []struct {
		name  string
		extra string
	}{
		{"no stream_options", ""},
		{"include_usage false", `,"stream_options":{"include_usage":false}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, mock := newAPITestSvc(t)
			e := newOpenAIRouter(NewHandler(svc))
			expectAuthOK(mock, "", 0, "", 0)
			mock.ExpectQuery("SELECT .* FROM `biz_rag_quota`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			body := `{"messages":[{"role":"user","content":"你好"}],"stream":true` + tc.extra + `}`
			w := doAPI(t, e, http.MethodPost, "/v1/chat/completions", testAPIKey, body)
			if w.Code != http.StatusOK {
				t.Fatalf("code = %d, want 200 (%s)", w.Code, w.Body.String())
			}
			for _, ev := range parseSSE(t, w.Body.String()) {
				if ev.Usage != nil {
					t.Fatalf("不应出现 usage chunk（%s）", w.Body.String())
				}
			}
		})
	}
}

// TestChatInvalidKeyUnauthorized 无效 key -> 401 authentication_error。
func TestChatInvalidKeyUnauthorized(t *testing.T) {
	svc, mock := newAPITestSvc(t)
	e := newOpenAIRouter(NewHandler(svc))
	expectAuthMiss(mock)
	w := doAPI(t, e, http.MethodPost, "/v1/chat/completions", "sk-bad", `{"messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d, want 401 (%s)", w.Code, w.Body.String())
	}
	if got := decodeAPIError(t, w).Error.Type; got != "authentication_error" {
		t.Fatalf("error.type = %q, want authentication_error", got)
	}
}

// TestChatQuotaExceededErrorBody 超配额 -> 429 rate_limit_error。
func TestChatQuotaExceededErrorBody(t *testing.T) {
	svc, mock := newAPITestSvc(t)
	e := newOpenAIRouter(NewHandler(svc))
	today := nowUTC().Format("2006-01-02")
	// quotaDaily=1 且当天已用 1 次 -> checkQuota 直接判超限（不再查 biz_rag_quota）。
	expectAuthOK(mock, "", 1, today, 1)
	w := doAPI(t, e, http.MethodPost, "/v1/chat/completions", testAPIKey, `{"messages":[{"role":"user","content":"你好"}]}`)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("code = %d, want 429 (%s)", w.Code, w.Body.String())
	}
	env := decodeAPIError(t, w)
	if env.Error.Type != "rate_limit_error" {
		t.Fatalf("error.type = %q, want rate_limit_error", env.Error.Type)
	}
	if string(env.Error.Code) != `"quota_exceeded"` {
		t.Fatalf("error.code = %s, want \"quota_exceeded\"", env.Error.Code)
	}
}

// TestChatUnknownModelNotFound 显式指定未在本租户模型清单里的模型名 -> 404 model_not_found（OpenAI 语义）。
// 清单为空（biz_rag_model 无 enabled 行）时只剩兜底默认名，故 "ghost-llm" 一定不在清单内。
func TestChatUnknownModelNotFound(t *testing.T) {
	svc, mock := newAPITestSvc(t)
	e := newOpenAIRouter(NewHandler(svc))
	expectAuthOK(mock, "", 0, "", 0)
	mock.ExpectQuery("SELECT .* FROM `biz_rag_quota`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT .* FROM `biz_rag_model`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "tenant_id", "kind", "name", "model", "enabled", "created_at"}))
	w := doAPI(t, e, http.MethodPost, "/v1/chat/completions", testAPIKey,
		`{"model":"ghost-llm","messages":[{"role":"user","content":"你好"}]}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404 (%s)", w.Code, w.Body.String())
	}
	env := decodeAPIError(t, w)
	if env.Error.Type != "invalid_request_error" || string(env.Error.Code) != `"model_not_found"` {
		t.Fatalf("error = %s, want invalid_request_error/model_not_found", w.Body.String())
	}
}

// TestChatEmptyModelStillOK 缺省 / 空模型名不做存在性校验（回落 Key / 默认模型），仍走正常问答路径。
func TestChatEmptyModelStillOK(t *testing.T) {
	svc, mock := newAPITestSvc(t)
	e := newOpenAIRouter(NewHandler(svc))
	expectAuthOK(mock, "", 0, "", 0)
	mock.ExpectQuery("SELECT .* FROM `biz_rag_quota`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	w := doAPI(t, e, http.MethodPost, "/v1/chat/completions", testAPIKey, `{"messages":[{"role":"user","content":"你好"}]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (%s)", w.Code, w.Body.String())
	}
}
