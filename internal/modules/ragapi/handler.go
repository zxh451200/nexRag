package ragapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/internal/modules/ragmodel"
	"nextrag--git/internal/ragllm"
	"nextrag--git/internal/ragpipeline"
	"nextrag--git/internal/ragusage"
	"nextrag--git/pkg/idgen"
)

// Handler 是 HTTP 层：控制面（需登录）+ 对外 OpenAI 兼容端点（d.Public，匿名，Bearer key 鉴权）。
type Handler struct{ svc *Service }

// NewHandler 创建 handler。
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func paramID(c *gin.Context) (idgen.ID, bool) {
	id, err := idgen.Parse(c.Param("id"))
	if err != nil || id == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return 0, false
	}
	return id, true
}

func respond(c *gin.Context, data any, err error) {
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}

func parseIDs(list []string) ([]idgen.ID, bool) {
	var ids []idgen.ID
	for _, s := range list {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		id, err := idgen.Parse(s)
		if err != nil {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

// --- API Key 管理 ---

// ListKeys GET /ragapis/keys
func (h *Handler) ListKeys(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := KeyQuery{Keyword: strings.TrimSpace(c.Query("keyword")), Page: page, PageSize: size}
	if v := strings.TrimSpace(c.Query("enabled")); v != "" {
		b := v == "true" || v == "1"
		q.Enabled = &b
	}
	list, total, err := h.svc.ListKeys(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// GetKey GET /ragapis/keys/:id
func (h *Handler) GetKey(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetKey(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// CreateKey POST /ragapis/keys：响应里返回一次明文 key。
func (h *Handler) CreateKey(c *gin.Context) {
	var f KeyForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.CreateKey(c.Request.Context(), f)
	respond(c, v, err)
}

// UpdateKey PUT /ragapis/keys/:id
func (h *Handler) UpdateKey(c *gin.Context) {
	if id, ok := paramID(c); !ok {
		return
	} else {
		var f KeyForm
		if !response.BindJSON(c, &f) {
			return
		}
		v, err := h.svc.UpdateKey(c.Request.Context(), id, f)
		respond(c, v, err)
	}
}

// DeleteKey DELETE /ragapis/keys/:id
func (h *Handler) DeleteKey(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteKey(c.Request.Context(), []idgen.ID{id}))
	}
}

// DeleteKeys DELETE /ragapis/keys?ids=1,2,3
func (h *Handler) DeleteKeys(c *gin.Context) {
	ids, ok := parseIDs(strings.Split(c.Query("ids"), ","))
	if !ok || len(ids) == 0 {
		response.Fail(c, response.BadRequest("error.bad_request"))
		return
	}
	respond(c, nil, h.svc.DeleteKey(c.Request.Context(), ids))
}

// Usage GET /ragapis/usage?start=&end=
func (h *Handler) Usage(c *gin.Context) {
	start := strings.TrimSpace(c.Query("start"))
	end := strings.TrimSpace(c.Query("end"))
	v, err := h.svc.Usage(c.Request.Context(), start, end)
	respond(c, v, err)
}

// --- 配额 ---

// ListQuotas GET /ragapis/quotas
func (h *Handler) ListQuotas(c *gin.Context) {
	page, size := response.ParsePage(c)
	q := QuotaQuery{Scope: strings.TrimSpace(c.Query("scope")), Keyword: strings.TrimSpace(c.Query("keyword")), Page: page, PageSize: size}
	list, total, err := h.svc.ListQuotas(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// GetQuota GET /ragapis/quotas/:id
func (h *Handler) GetQuota(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.GetQuota(c.Request.Context(), id)
		respond(c, v, err)
	}
}

// CreateQuota POST /ragapis/quotas
func (h *Handler) CreateQuota(c *gin.Context) { h.saveQuota(c, 0) }

// UpdateQuota PUT /ragapis/quotas/:id
func (h *Handler) UpdateQuota(c *gin.Context) {
	if id, ok := paramID(c); ok {
		h.saveQuota(c, id)
	}
}

func (h *Handler) saveQuota(c *gin.Context, id idgen.ID) {
	var f QuotaForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveQuota(c.Request.Context(), id, f)
	respond(c, v, err)
}

// DeleteQuota DELETE /ragapis/quotas/:id
func (h *Handler) DeleteQuota(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteQuota(c.Request.Context(), []idgen.ID{id}))
	}
}

// --- 对外 OpenAI 兼容端点（匿名）---

// authFail 把鉴权错误映射成 OpenAI 风格响应。
func (h *Handler) authFail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrKeyMissing), errors.Is(err, ErrKeyInvalid):
		openaiError(c, http.StatusUnauthorized, "invalid api key", "invalid_request_error", "invalid_api_key")
	case errors.Is(err, ErrKeyDisabled), errors.Is(err, ErrKeyExpired):
		openaiError(c, http.StatusForbidden, err.Error(), "permission_error", "key_forbidden")
	default:
		openaiError(c, http.StatusInternalServerError, "internal error", "api_error", "internal_error")
	}
}

// ChatCompletions POST /v1/chat/completions
func (h *Handler) ChatCompletions(c *gin.Context) {
	k, tctx, err := h.svc.Authenticate(c.Request.Context(), bearer(c))
	if err != nil {
		h.authFail(c, err)
		return
	}
	if !hasScope(k.Scopes, ScopeChat) {
		openaiError(c, http.StatusForbidden, "api key has no chat scope", "permission_error", "insufficient_scope")
		return
	}
	var body chatRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		openaiError(c, http.StatusBadRequest, "invalid request body", "invalid_request_error", "bad_request")
		return
	}
	if err := h.svc.checkQuota(tctx, k, body.User); err != nil {
		openaiError(c, http.StatusTooManyRequests, "daily quota exceeded", "rate_limit_error", "quota_exceeded")
		return
	}
	question, history, system := splitMessages(body.Messages)
	if question == "" {
		openaiError(c, http.StatusBadRequest, "no user message", "invalid_request_error", "bad_request")
		return
	}
	model := firstNonEmpty(body.Model, k.Model)
	req := ragpipeline.Request{KBIDs: parseKBIDs(k.KBIDs), Question: question, History: history, SystemPrompt: system}
	if body.Stream {
		h.chatStream(c, tctx, k, body.User, model, req)
		return
	}
	ans, err := ragpipeline.Ask(tctx, ragpipeline.Deps{DB: h.svc.db}, req)
	if err != nil {
		openaiError(c, http.StatusBadGateway, err.Error(), "api_error", "upstream_error")
		return
	}
	prompt, completion := ragusage.Estimate(question), ragusage.Estimate(ans.Content)
	h.svc.recordUsage(tctx, k, body.User, model, prompt, completion)
	c.JSON(http.StatusOK, gin.H{
		"id": chatID(), "object": "chat.completion", "created": time.Now().Unix(), "model": model,
		"choices": []gin.H{{
			"index":         0,
			"message":       gin.H{"role": "assistant", "content": ans.Content},
			"finish_reason": "stop",
		}},
		"usage": gin.H{"prompt_tokens": prompt, "completion_tokens": completion, "total_tokens": prompt + completion},
	})
}

func (h *Handler) chatStream(c *gin.Context, ctx context.Context, k *APIKey, userRef, model string, req ragpipeline.Request) {
	w := c.Writer
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	w.Flush()

	id, created := chatID(), time.Now().Unix()
	writeChunk := func(delta string, finish any) {
		b, _ := json.Marshal(gin.H{
			"id": id, "object": "chat.completion.chunk", "created": created, "model": model,
			"choices": []gin.H{{"index": 0, "delta": gin.H{"content": delta}, "finish_reason": finish}},
		})
		fmt.Fprintf(w, "data: %s\n\n", b)
		w.Flush()
	}
	ans, err := ragpipeline.Stream(ctx, ragpipeline.Deps{DB: h.svc.db}, req, func(d string) error {
		writeChunk(d, nil)
		return nil
	})
	if err != nil {
		eb, _ := json.Marshal(gin.H{"error": gin.H{"message": err.Error(), "type": "api_error", "code": "upstream_error"}})
		fmt.Fprintf(w, "data: %s\n\n", eb)
		fmt.Fprint(w, "data: [DONE]\n\n")
		w.Flush()
		return
	}
	writeChunk("", "stop")
	fmt.Fprint(w, "data: [DONE]\n\n")
	w.Flush()
	h.svc.recordUsage(ctx, k, userRef, model, ragusage.Estimate(req.Question), ragusage.Estimate(ans.Content))
}

// Embeddings POST /v1/embeddings
func (h *Handler) Embeddings(c *gin.Context) {
	k, tctx, err := h.svc.Authenticate(c.Request.Context(), bearer(c))
	if err != nil {
		h.authFail(c, err)
		return
	}
	if !hasScope(k.Scopes, ScopeEmbeddings) {
		openaiError(c, http.StatusForbidden, "api key has no embeddings scope", "permission_error", "insufficient_scope")
		return
	}
	var body embeddingRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		openaiError(c, http.StatusBadRequest, "invalid request body", "invalid_request_error", "bad_request")
		return
	}
	if err := h.svc.checkQuota(tctx, k, body.User); err != nil {
		openaiError(c, http.StatusTooManyRequests, "daily quota exceeded", "rate_limit_error", "quota_exceeded")
		return
	}
	inputs, err := parseEmbeddingInput(body.Input)
	if err != nil || len(inputs) == 0 {
		openaiError(c, http.StatusBadRequest, "input is required", "invalid_request_error", "bad_request")
		return
	}
	cfg, err := ragmodel.NewService(h.svc.db).EmbeddingConfig(tctx)
	if err != nil {
		openaiError(c, http.StatusServiceUnavailable, "embedding model not configured", "api_error", "model_not_configured")
		return
	}
	vecs, err := ragllm.New(cfg).Embed(tctx, inputs)
	if err != nil {
		openaiError(c, http.StatusBadGateway, err.Error(), "api_error", "upstream_error")
		return
	}
	data := make([]gin.H, len(vecs))
	for i := range vecs {
		data[i] = gin.H{"object": "embedding", "index": i, "embedding": vecs[i]}
	}
	tokens := 0
	for _, s := range inputs {
		tokens += ragusage.Estimate(s)
	}
	model := firstNonEmpty(body.Model, cfg.Model)
	h.svc.recordUsage(tctx, k, body.User, model, tokens, 0)
	c.JSON(http.StatusOK, gin.H{
		"object": "list", "data": data, "model": model,
		"usage": gin.H{"prompt_tokens": tokens, "total_tokens": tokens},
	})
}

// Rerank POST /v1/rerank
func (h *Handler) Rerank(c *gin.Context) {
	k, tctx, err := h.svc.Authenticate(c.Request.Context(), bearer(c))
	if err != nil {
		h.authFail(c, err)
		return
	}
	if !hasScope(k.Scopes, ScopeRerank) {
		openaiError(c, http.StatusForbidden, "api key has no rerank scope", "permission_error", "insufficient_scope")
		return
	}
	var body rerankRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		openaiError(c, http.StatusBadRequest, "invalid request body", "invalid_request_error", "bad_request")
		return
	}
	if err := h.svc.checkQuota(tctx, k, body.User); err != nil {
		openaiError(c, http.StatusTooManyRequests, "daily quota exceeded", "rate_limit_error", "quota_exceeded")
		return
	}
	if strings.TrimSpace(body.Query) == "" || len(body.Documents) == 0 {
		openaiError(c, http.StatusBadRequest, "query and documents are required", "invalid_request_error", "bad_request")
		return
	}
	cfg, err := ragmodel.NewService(h.svc.db).RerankConfig(tctx)
	if err != nil {
		openaiError(c, http.StatusServiceUnavailable, "rerank model not configured", "api_error", "model_not_configured")
		return
	}
	hits, err := ragllm.New(cfg).Rerank(tctx, body.Query, body.Documents, body.TopN)
	if err != nil {
		openaiError(c, http.StatusBadGateway, err.Error(), "api_error", "upstream_error")
		return
	}
	results := make([]gin.H, len(hits))
	for i := range hits {
		results[i] = gin.H{"index": hits[i].Index, "relevance_score": hits[i].Score}
	}
	model := firstNonEmpty(body.Model, cfg.Model)
	h.svc.recordUsage(tctx, k, body.User, model, ragusage.Estimate(body.Query), 0)
	c.JSON(http.StatusOK, gin.H{"model": model, "results": results})
}
