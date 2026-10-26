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

// RotateKey POST /ragapis/keys/:id/rotate：轮换明文 key（旧 key 立即失效），响应里返回一次新明文。
func (h *Handler) RotateKey(c *gin.Context) {
	if id, ok := paramID(c); ok {
		v, err := h.svc.RotateKey(c.Request.Context(), id)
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
		openaiError(c, http.StatusUnauthorized, "authentication_error", "invalid_api_key", "invalid api key")
	case errors.Is(err, ErrKeyDisabled):
		openaiError(c, http.StatusUnauthorized, "authentication_error", "invalid_api_key", "api key disabled")
	case errors.Is(err, ErrKeyExpired):
		openaiError(c, http.StatusUnauthorized, "authentication_error", "invalid_api_key", "api key expired")
	default:
		openaiError(c, http.StatusInternalServerError, "server_error", "internal_error", "internal error")
	}
}

// Models GET /v1/models（匿名，Bearer key 鉴权）：按 OpenAI 语义列出可用模型。
func (h *Handler) Models(c *gin.Context) {
	if _, tctx, err := h.svc.Authenticate(c.Request.Context(), bearer(c)); err != nil {
		h.authFail(c, err)
		return
	} else {
		c.JSON(http.StatusOK, gin.H{"object": "list", "data": h.svc.Models(tctx)})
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
		openaiError(c, http.StatusForbidden, "authentication_error", "insufficient_scope", "api key has no chat scope")
		return
	}
	var body chatRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		openaiError(c, http.StatusBadRequest, "invalid_request_error", "bad_request", "invalid request body")
		return
	}
	if err := h.svc.checkQuota(tctx, k, body.User); err != nil {
		openaiError(c, http.StatusTooManyRequests, "rate_limit_error", "quota_exceeded", "daily quota exceeded")
		return
	}
	question, history, system := splitMessages(body.Messages)
	if question == "" {
		openaiError(c, http.StatusBadRequest, "invalid_request_error", "bad_request", "no user message")
		return
	}
	model := firstNonEmpty(body.Model, k.Model)
	if body.Model != "" && !h.svc.ModelKnown(tctx, body.Model) {
		openaiError(c, http.StatusNotFound, "invalid_request_error", "model_not_found", "unknown model: "+body.Model)
		return
	}
	req := ragpipeline.Request{KBIDs: parseKBIDs(k.KBIDs), Question: question, History: history, SystemPrompt: system, GraphRAG: body.GraphRAG}
	if body.Stream {
		h.chatStream(c, tctx, k, body.User, model, req, body.StreamOptions != nil && body.StreamOptions.IncludeUsage)
		return
	}
	ans, err := ragpipeline.Ask(tctx, ragpipeline.Deps{DB: h.svc.db}, req)
	if err != nil {
		openaiError(c, http.StatusInternalServerError, "server_error", "upstream_error", err.Error())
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

func (h *Handler) chatStream(c *gin.Context, ctx context.Context, k *APIKey, userRef, model string, req ragpipeline.Request, includeUsage bool) {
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
		eb, _ := json.Marshal(openaiErrorBody("server_error", "upstream_error", err.Error()))
		fmt.Fprintf(w, "data: %s\n\n", eb)
		fmt.Fprint(w, "data: [DONE]\n\n")
		w.Flush()
		return
	}
	writeChunk("", "stop")
	prompt, completion := ragusage.Estimate(req.Question), ragusage.Estimate(ans.Content)
	if includeUsage {
		// OpenAI stream_options.include_usage：在 [DONE] 之前补一个 choices 为空、带 usage 的 chunk。
		b, _ := json.Marshal(gin.H{
			"id": id, "object": "chat.completion.chunk", "created": created, "model": model,
			"choices": []gin.H{},
			"usage":   gin.H{"prompt_tokens": prompt, "completion_tokens": completion, "total_tokens": prompt + completion},
		})
		fmt.Fprintf(w, "data: %s\n\n", b)
		w.Flush()
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	w.Flush()
	h.svc.recordUsage(ctx, k, userRef, model, prompt, completion)
}

// Embeddings POST /v1/embeddings
func (h *Handler) Embeddings(c *gin.Context) {
	k, tctx, err := h.svc.Authenticate(c.Request.Context(), bearer(c))
	if err != nil {
		h.authFail(c, err)
		return
	}
	if !hasScope(k.Scopes, ScopeEmbeddings) {
		openaiError(c, http.StatusForbidden, "authentication_error", "insufficient_scope", "api key has no embeddings scope")
		return
	}
	var body embeddingRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		openaiError(c, http.StatusBadRequest, "invalid_request_error", "bad_request", "invalid request body")
		return
	}
	if err := h.svc.checkQuota(tctx, k, body.User); err != nil {
		openaiError(c, http.StatusTooManyRequests, "rate_limit_error", "quota_exceeded", "daily quota exceeded")
		return
	}
	inputs, err := parseEmbeddingInput(body.Input)
	if err != nil || len(inputs) == 0 {
		openaiError(c, http.StatusBadRequest, "invalid_request_error", "bad_request", "input is required")
		return
	}
	cfg, err := ragmodel.NewService(h.svc.db).EmbeddingConfig(tctx)
	if err != nil {
		openaiError(c, http.StatusNotFound, "invalid_request_error", "model_not_found", "embedding model not configured")
		return
	}
	vecs, err := ragllm.New(cfg).Embed(tctx, inputs)
	if err != nil {
		openaiError(c, http.StatusInternalServerError, "server_error", "upstream_error", err.Error())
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
		openaiError(c, http.StatusForbidden, "authentication_error", "insufficient_scope", "api key has no rerank scope")
		return
	}
	var body rerankRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		openaiError(c, http.StatusBadRequest, "invalid_request_error", "bad_request", "invalid request body")
		return
	}
	if err := h.svc.checkQuota(tctx, k, body.User); err != nil {
		openaiError(c, http.StatusTooManyRequests, "rate_limit_error", "quota_exceeded", "daily quota exceeded")
		return
	}
	if strings.TrimSpace(body.Query) == "" || len(body.Documents) == 0 {
		openaiError(c, http.StatusBadRequest, "invalid_request_error", "bad_request", "query and documents are required")
		return
	}
	cfg, err := ragmodel.NewService(h.svc.db).RerankConfig(tctx)
	if err != nil {
		openaiError(c, http.StatusNotFound, "invalid_request_error", "model_not_found", "rerank model not configured")
		return
	}
	hits, err := ragllm.New(cfg).Rerank(tctx, body.Query, body.Documents, body.TopN)
	if err != nil {
		openaiError(c, http.StatusInternalServerError, "server_error", "upstream_error", err.Error())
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
