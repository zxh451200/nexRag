package ragengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// RAGFlow 是 RAGFlow 引擎的 HTTP 适配器（OpenAI 之外的 RAGFlow 原生 REST，base = <url>/api/v1）。
type RAGFlow struct {
	base   string
	key    string
	client *http.Client
}

// maxEngineBody 是引擎响应体上限，防止被撑爆内存。
const maxEngineBody = 8 << 20

// NewRAGFlow 创建 RAGFlow 适配器。
func NewRAGFlow(cfg Config) *RAGFlow {
	cfg = cfg.Normalize()
	return &RAGFlow{
		base: cfg.BaseURL + "/api/v1",
		key:  cfg.APIKey,
		client: &http.Client{
			Timeout: cfg.Timeout,
			// 不跟随重定向：避免把带 Key 的请求转发到别处。
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Name 返回引擎名。
func (r *RAGFlow) Name() string { return "ragflow" }

// Capabilities 返回 RAGFlow 支持的能力。
func (r *RAGFlow) Capabilities(context.Context) Capabilities {
	return Capabilities{HybridSearch: true, Rerank: true, GraphRAG: true, ChunkEdit: true, NL2SQL: true, Multimodal: true}
}

// envelope 是 RAGFlow 统一响应体：code=0 成功，data 为业务数据。
type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (r *RAGFlow) newRequest(ctx context.Context, method, path string, query url.Values, body io.Reader) (*http.Request, error) {
	u := r.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, fmt.Errorf("%w: bad request", ErrBadInput)
	}
	req.Header.Set("Accept", "application/json")
	if r.key != "" {
		req.Header.Set("Authorization", "Bearer "+r.key)
	}
	return req, nil
}

// decode 读取响应并按统一信封解包；返回 data 原始 JSON。
func (r *RAGFlow) decode(ctx context.Context, req *http.Request) (json.RawMessage, error) {
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, classify(ctx, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxEngineBody))
	if err != nil {
		return nil, classify(ctx, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%w: status %d", ErrUpstream, resp.StatusCode)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("%w: malformed response", ErrUpstream)
	}
	if env.Code != 0 {
		return nil, fmt.Errorf("%w: code %d", ErrUpstream, env.Code)
	}
	return env.Data, nil
}

// callJSON 发一个 JSON 请求（body 为 nil 时不带请求体）。
func (r *RAGFlow) callJSON(ctx context.Context, method, path string, query url.Values, body any) (json.RawMessage, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("%w: encode", ErrBadInput)
		}
		reader = bytes.NewReader(b)
	}
	req, err := r.newRequest(ctx, method, path, query, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return r.decode(ctx, req)
}

func classify(ctx context.Context, err error) error {
	var ne net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return ErrTimeout
	}
	return fmt.Errorf("%w: transport", ErrUpstream)
}

// UpsertDataset 新建（ds.ID 为空）或更新知识库，返回引擎侧 dataset id。
func (r *RAGFlow) UpsertDataset(ctx context.Context, ds Dataset) (string, error) {
	if strings.TrimSpace(ds.Name) == "" {
		return "", ErrBadInput
	}
	body := map[string]any{"name": ds.Name}
	if ds.Description != "" {
		body["description"] = ds.Description
	}
	if ds.ChunkMethod != "" {
		body["chunk_method"] = ds.ChunkMethod
	}
	if ds.EmbeddingModel != "" {
		body["embedding_model"] = ds.EmbeddingModel
	}
	if ds.ChunkTokenNum > 0 {
		body["parser_config"] = map[string]any{"chunk_token_num": ds.ChunkTokenNum}
	}
	if ds.ID == "" {
		data, err := r.callJSON(ctx, http.MethodPost, "/datasets", nil, body)
		if err != nil {
			return "", err
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(data, &out); err != nil || out.ID == "" {
			return "", fmt.Errorf("%w: dataset id missing", ErrUpstream)
		}
		return out.ID, nil
	}
	if _, err := r.callJSON(ctx, http.MethodPut, "/datasets/"+ds.ID, nil, body); err != nil {
		return "", err
	}
	return ds.ID, nil
}

// DeleteDataset 删除知识库。
func (r *RAGFlow) DeleteDataset(ctx context.Context, datasetID string) error {
	if datasetID == "" {
		return ErrBadInput
	}
	_, err := r.callJSON(ctx, http.MethodDelete, "/datasets", nil, map[string]any{"ids": []string{datasetID}})
	return err
}

// Ingest 上传文档并触发解析。
func (r *RAGFlow) Ingest(ctx context.Context, req IngestRequest) (IngestResult, error) {
	if req.DatasetID == "" || len(req.Data) == 0 {
		return IngestResult{}, ErrBadInput
	}
	filename := firstNonEmpty(req.Filename, req.Name, "document.txt")
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return IngestResult{}, fmt.Errorf("%w: multipart", ErrBadInput)
	}
	if _, err := fw.Write(req.Data); err != nil {
		return IngestResult{}, fmt.Errorf("%w: multipart", ErrBadInput)
	}
	if err := mw.Close(); err != nil {
		return IngestResult{}, fmt.Errorf("%w: multipart", ErrBadInput)
	}
	httpReq, err := r.newRequest(ctx, http.MethodPost, "/datasets/"+req.DatasetID+"/documents", nil, &buf)
	if err != nil {
		return IngestResult{}, err
	}
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	data, err := r.decode(ctx, httpReq)
	if err != nil {
		return IngestResult{}, err
	}
	var docs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &docs); err != nil || len(docs) == 0 || docs[0].ID == "" {
		return IngestResult{}, fmt.Errorf("%w: document id missing", ErrUpstream)
	}
	docID := docs[0].ID
	if _, err := r.callJSON(ctx, http.MethodPost, "/datasets/"+req.DatasetID+"/chunks", nil,
		map[string]any{"document_ids": []string{docID}}); err != nil {
		return IngestResult{}, err
	}
	return IngestResult{EngineDocID: docID, Status: StatusRunning}, nil
}

// IngestStatus 查询文档解析进度。
func (r *RAGFlow) IngestStatus(ctx context.Context, datasetID, engineDocID string) (IngestStatus, error) {
	if datasetID == "" || engineDocID == "" {
		return IngestStatus{}, ErrBadInput
	}
	q := url.Values{"id": []string{engineDocID}, "page": []string{"1"}, "page_size": []string{"1"}}
	data, err := r.callJSON(ctx, http.MethodGet, "/datasets/"+datasetID+"/documents", q, nil)
	if err != nil {
		return IngestStatus{}, err
	}
	var page struct {
		Docs []struct {
			ID         string  `json:"id"`
			Run        string  `json:"run"`
			Progress   float64 `json:"progress"`
			ChunkCount int     `json:"chunk_count"`
			Message    string  `json:"progress_msg"`
		} `json:"docs"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return IngestStatus{}, fmt.Errorf("%w: malformed response", ErrUpstream)
	}
	if len(page.Docs) == 0 {
		return IngestStatus{}, ErrNotFound
	}
	d := page.Docs[0]
	st := IngestStatus{EngineDocID: d.ID, Progress: d.Progress, Message: d.Message, ChunkCount: d.ChunkCount}
	switch d.Run {
	case "2":
		st.Status = StatusDone
	case "3":
		st.Status = StatusFailed
		st.Error = d.Message
	case "1":
		st.Status = StatusRunning
	default:
		st.Status = StatusPending
	}
	return st, nil
}

// Retrieve 混合检索（含重排）；AllowDocIDs 非空时下推为文档过滤。
func (r *RAGFlow) Retrieve(ctx context.Context, q RetrieveQuery) (RetrieveResult, error) {
	if len(q.DatasetIDs) == 0 || strings.TrimSpace(q.Question) == "" {
		return RetrieveResult{}, ErrBadInput
	}
	topk := q.TopK
	if topk <= 0 {
		topk = 6
	}
	body := map[string]any{
		"question":    q.Question,
		"dataset_ids": q.DatasetIDs,
		"top_k":       topk,
	}
	if q.Similarity > 0 {
		body["similarity_threshold"] = q.Similarity
	}
	if len(q.AllowDocIDs) > 0 {
		body["document_ids"] = q.AllowDocIDs
	}
	if len(q.Meta) > 0 {
		body["metadata_condition"] = q.Meta
	}
	data, err := r.callJSON(ctx, http.MethodPost, "/retrieval", nil, body)
	if err != nil {
		return RetrieveResult{}, err
	}
	var out struct {
		Total  int `json:"total"`
		Chunks []struct {
			ID         string  `json:"id"`
			Content    string  `json:"content"`
			DocumentID string  `json:"document_id"`
			Similarity float64 `json:"similarity"`
		} `json:"chunks"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return RetrieveResult{}, fmt.Errorf("%w: malformed response", ErrUpstream)
	}
	res := RetrieveResult{Total: out.Total}
	for i, c := range out.Chunks {
		res.Chunks = append(res.Chunks, Chunk{
			ID: c.ID, DocumentID: c.DocumentID, Content: c.Content, Enabled: true, Score: c.Similarity, Index: i,
		})
	}
	return res, nil
}

// DeleteDocument 删除引擎侧文档。
func (r *RAGFlow) DeleteDocument(ctx context.Context, datasetID, engineDocID string) error {
	if datasetID == "" || engineDocID == "" {
		return ErrBadInput
	}
	_, err := r.callJSON(ctx, http.MethodDelete, "/datasets/"+datasetID+"/documents", nil,
		map[string]any{"ids": []string{engineDocID}})
	return err
}

// ListChunks 列出某文档的分块。
func (r *RAGFlow) ListChunks(ctx context.Context, datasetID, engineDocID string) ([]Chunk, error) {
	if datasetID == "" || engineDocID == "" {
		return nil, ErrBadInput
	}
	data, err := r.callJSON(ctx, http.MethodGet, "/datasets/"+datasetID+"/documents/"+engineDocID+"/chunks", nil, nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Chunks []struct {
			ID        string `json:"id"`
			Content   string `json:"content"`
			Available bool   `json:"available"`
		} `json:"chunks"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%w: malformed response", ErrUpstream)
	}
	res := make([]Chunk, 0, len(out.Chunks))
	for i, c := range out.Chunks {
		res = append(res, Chunk{ID: c.ID, DocumentID: engineDocID, Content: c.Content, Enabled: c.Available, Index: i})
	}
	return res, nil
}

// UpdateChunk 修改分块内容。
func (r *RAGFlow) UpdateChunk(ctx context.Context, datasetID, engineDocID, chunkID, content string) error {
	if datasetID == "" || engineDocID == "" || chunkID == "" {
		return ErrBadInput
	}
	_, err := r.callJSON(ctx, http.MethodPut,
		"/datasets/"+datasetID+"/documents/"+engineDocID+"/chunks/"+chunkID, nil,
		map[string]any{"content": content})
	return err
}

// SetChunkEnabled 启用 / 停用分块。
func (r *RAGFlow) SetChunkEnabled(ctx context.Context, datasetID, engineDocID, chunkID string, enabled bool) error {
	if datasetID == "" || engineDocID == "" || chunkID == "" {
		return ErrBadInput
	}
	_, err := r.callJSON(ctx, http.MethodPut,
		"/datasets/"+datasetID+"/documents/"+engineDocID+"/chunks/"+chunkID, nil,
		map[string]any{"available": enabled})
	return err
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
