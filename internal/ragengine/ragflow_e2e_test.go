package ragengine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// 本文件是 RAGFlow 适配器的「mock 端到端集成测试」：在单个 httptest 假 RAGFlow 上，
// 用同一个 dataset id 依次走完整生命周期（建库 -> 上传解析 -> 查进度 -> 检索 -> 列分块 ->
// 启停/编辑分块 -> 删文档 -> 删库），并断言每一步打到 mock 的路径与关键请求字段。
// 目标：无 Docker 环境下也能对上游契约做黑盒联调（详见 internal/deploy/rag/README.md）。

// captured 是一次打到 mock 的请求快照，供断言路径与关键字段。
type captured struct {
	method string
	path   string
	query  url.Values
	auth   string
	body   []byte
	file   string // multipart 表单里的文件名（若有）
}

// fakeRAGFlow 是单进程假 RAGFlow：按 path 分派的迷你状态机，记录每次请求。
type fakeRAGFlow struct {
	mu      sync.Mutex
	records []captured

	datasetID string
	docID     string
	chunkID   string

	statusRun []string // 依次返回的 run 值，驱动 IngestStatus 状态机
	statusN   int
	failEnvOn bool // 置真时下一次调用返回 envelope error，用于覆盖 upstream 错误
}

func (f *fakeRAGFlow) note(c captured) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = append(f.records, c)
}

func (f *fakeRAGFlow) snapshot() []captured {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]captured, len(f.records))
	copy(out, f.records)
	return out
}

func (f *fakeRAGFlow) setFailEnv(on bool) {
	f.mu.Lock()
	f.failEnvOn = on
	f.mu.Unlock()
}

// find 返回首个匹配 method+path 的请求快照。
func (f *fakeRAGFlow) find(method, path string) (captured, bool) {
	for _, c := range f.snapshot() {
		if c.method == method && c.path == path {
			return c, true
		}
	}
	return captured{}, false
}

// findLast 返回最后一个匹配 method+path 的请求快照（同一路径可能被打多次）。
func (f *fakeRAGFlow) findLast(method, path string) captured {
	var last captured
	for _, c := range f.snapshot() {
		if c.method == method && c.path == path {
			last = c
		}
	}
	return last
}

func (f *fakeRAGFlow) count(method, path string) int {
	n := 0
	for _, c := range f.snapshot() {
		if c.method == method && c.path == path {
			n++
		}
	}
	return n
}

func readBody(r *http.Request) []byte {
	b, _ := io.ReadAll(r.Body)
	return b
}

// progressFor 把 run 值映射成进度，让 IngestStatus 的进度字段可断言。
func progressFor(run string) float64 {
	switch run {
	case "2":
		return 1
	case "1":
		return 0.4
	default:
		return 0
	}
}

func (f *fakeRAGFlow) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec := captured{method: r.Method, path: r.URL.Path, query: r.URL.Query(), auth: r.Header.Get("Authorization")}

	f.mu.Lock()
	fail := f.failEnvOn
	f.mu.Unlock()

	// 覆盖场景：上游返回 envelope error（code != 0）-> 适配器应包成 ErrUpstream。
	if fail {
		f.note(rec)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 102, "message": "engine boom"})
		return
	}

	base := "/api/v1"
	switch {
	case r.URL.Path == base+"/datasets":
		rec.body = readBody(r)
		f.note(rec)
		if r.Method == http.MethodDelete {
			writeEnv(w, true)
		} else {
			writeEnv(w, map[string]any{"id": f.datasetID})
		}

	case r.URL.Path == base+"/datasets/"+f.datasetID+"/documents":
		switch r.Method {
		case http.MethodPost: // 上传文档
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			file, header, err := r.FormFile("file")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_ = file.Close()
			rec.file = header.Filename
			f.note(rec)
			writeEnv(w, []map[string]any{{"id": f.docID}})
		case http.MethodGet: // 查解析进度
			f.note(rec)
			f.mu.Lock()
			run := "0"
			if f.statusN < len(f.statusRun) {
				run = f.statusRun[f.statusN]
			}
			f.statusN++
			f.mu.Unlock()
			writeEnv(w, map[string]any{"docs": []map[string]any{{
				"id": f.docID, "run": run, "progress": progressFor(run), "chunk_count": 2, "progress_msg": "ok",
			}}})
		case http.MethodDelete: // 删文档
			rec.body = readBody(r)
			f.note(rec)
			writeEnv(w, true)
		default:
			f.note(rec)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}

	case r.URL.Path == base+"/datasets/"+f.datasetID+"/chunks": // 触发解析
		rec.body = readBody(r)
		f.note(rec)
		writeEnv(w, true)

	case r.URL.Path == base+"/datasets/"+f.datasetID+"/documents/"+f.docID+"/chunks": // 列分块
		f.note(rec)
		writeEnv(w, map[string]any{"chunks": []map[string]any{
			{"id": f.chunkID, "content": "alpha", "available": true},
			{"id": "c2", "content": "beta", "available": false},
		}})

	case strings.HasPrefix(r.URL.Path, base+"/datasets/"+f.datasetID+"/documents/"+f.docID+"/chunks/"): // 改 / 启停分块
		rec.body = readBody(r)
		f.note(rec)
		writeEnv(w, true)

	case r.URL.Path == base+"/retrieval": // 检索
		rec.body = readBody(r)
		f.note(rec)
		writeEnv(w, map[string]any{"total": 1, "chunks": []map[string]any{
			{"id": f.chunkID, "content": "alpha", "document_id": f.docID, "similarity": 0.91},
		}})

	default:
		f.note(rec)
		http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
	}
}

func decodeBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("decode request body %q: %v", body, err)
	}
	return m
}

func assertBodyString(t *testing.T, body []byte, key, want string) {
	t.Helper()
	if got, _ := decodeBody(t, body)[key].(string); got != want {
		t.Errorf("request body[%q] = %q, want %q (raw=%s)", key, got, want, body)
	}
}

func assertBodyNumber(t *testing.T, body []byte, key string, want float64) {
	t.Helper()
	if got, _ := decodeBody(t, body)[key].(float64); got != want {
		t.Errorf("request body[%q] = %v, want %v (raw=%s)", key, got, want, body)
	}
}

func assertBodyBool(t *testing.T, body []byte, key string, want bool) {
	t.Helper()
	if got, _ := decodeBody(t, body)[key].(bool); got != want {
		t.Errorf("request body[%q] = %v, want %v (raw=%s)", key, got, want, body)
	}
}

// assertBodyHasString 断言 body[key] 是字符串数组且包含 want。
func assertBodyHasString(t *testing.T, body []byte, key, want string) {
	t.Helper()
	arr, _ := decodeBody(t, body)[key].([]any)
	for _, v := range arr {
		if s, _ := v.(string); s == want {
			return
		}
	}
	t.Errorf("request body[%q] = %v, want to contain %q (raw=%s)", key, arr, want, body)
}

func TestRAGFlowLifecycleE2E(t *testing.T) {
	fake := &fakeRAGFlow{datasetID: "ds-1", docID: "doc-1", chunkID: "c1", statusRun: []string{"1", "2"}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	eng := NewRAGFlow(Config{BaseURL: srv.URL, APIKey: "k"})
	ctx := context.Background()

	const dsID, docID, chunkID = "ds-1", "doc-1", "c1"
	base := "/api/v1"

	// 0. 能力自报（供控制面按需启用功能）。
	if caps := eng.Capabilities(ctx); !caps.HybridSearch || !caps.ChunkEdit {
		t.Fatalf("Capabilities = %+v", caps)
	}

	// 1. 建库（UpsertDataset 新建，断言名称 / 分块方式 / 鉴权头）。
	gotID, err := eng.UpsertDataset(ctx, Dataset{Name: "kb-e2e", Description: "e2e", ChunkMethod: "naive", ChunkTokenNum: 256})
	if err != nil || gotID != dsID {
		t.Fatalf("UpsertDataset = %q, %v", gotID, err)
	}
	create, ok := fake.find(http.MethodPost, base+"/datasets")
	if !ok {
		t.Fatal("mock 未收到 POST /datasets")
	}
	assertBodyString(t, create.body, "name", "kb-e2e")
	assertBodyString(t, create.body, "chunk_method", "naive")
	if create.auth != "Bearer k" {
		t.Errorf("Authorization = %q, want %q", create.auth, "Bearer k")
	}

	// 2. 上传文档 + 触发解析（Ingest）：断言 multipart 文件名与解析触发的 document_ids。
	res, err := eng.Ingest(ctx, IngestRequest{
		DatasetID: dsID, DocID: "biz-1", Name: "guide.txt", Filename: "guide.txt",
		ContentType: "text/plain", Data: []byte("hello ragflow"),
	})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if res.EngineDocID != docID || res.Status != StatusRunning {
		t.Fatalf("Ingest = %+v, want docID=%s status=%s", res, docID, StatusRunning)
	}
	upload, ok := fake.find(http.MethodPost, base+"/datasets/"+dsID+"/documents")
	if !ok || upload.file != "guide.txt" {
		t.Fatalf("mock 未收到带 guide.txt 的 multipart 上传：%+v", upload)
	}
	parse := fake.findLast(http.MethodPost, base+"/datasets/"+dsID+"/chunks")
	assertBodyHasString(t, parse.body, "document_ids", docID)

	// 3. 查解析进度：run 状态机 running -> done，并断言轮询参数。
	st1, err := eng.IngestStatus(ctx, dsID, docID)
	if err != nil {
		t.Fatalf("IngestStatus#1: %v", err)
	}
	if st1.Status != StatusRunning || st1.ChunkCount != 2 {
		t.Fatalf("IngestStatus#1 = %+v", st1)
	}
	st2, err := eng.IngestStatus(ctx, dsID, docID)
	if err != nil {
		t.Fatalf("IngestStatus#2: %v", err)
	}
	if st2.Status != StatusDone || st2.Progress != 1 {
		t.Fatalf("IngestStatus#2 = %+v", st2)
	}
	if n := fake.count(http.MethodGet, base+"/datasets/"+dsID+"/documents"); n != 2 {
		t.Errorf("状态轮询次数 = %d, want 2", n)
	}
	stRec, _ := fake.find(http.MethodGet, base+"/datasets/"+dsID+"/documents")
	if stRec.query.Get("id") != docID || stRec.query.Get("page_size") != "1" {
		t.Errorf("进度查询参数 = %v", stRec.query)
	}

	// 4. 检索：断言 document_ids / metadata 过滤与 question / top_k / 阈值都下推到了请求体。
	rr, err := eng.Retrieve(ctx, RetrieveQuery{
		DatasetIDs: []string{dsID}, Question: "什么是 RAG?", TopK: 3, Similarity: 0.2,
		AllowDocIDs: []string{docID}, Meta: map[string]string{"dept": "eng"},
	})
	if err != nil {
		t.Fatalf("Retrieve: %v", err)
	}
	if len(rr.Chunks) != 1 || rr.Chunks[0].Content != "alpha" || rr.Chunks[0].Score != 0.91 {
		t.Fatalf("Retrieve = %+v", rr)
	}
	ret, _ := fake.find(http.MethodPost, base+"/retrieval")
	assertBodyString(t, ret.body, "question", "什么是 RAG?")
	assertBodyNumber(t, ret.body, "top_k", 3)
	assertBodyNumber(t, ret.body, "similarity_threshold", 0.2)
	assertBodyHasString(t, ret.body, "document_ids", docID)
	assertBodyHasString(t, ret.body, "dataset_ids", dsID)
	if md, _ := decodeBody(t, ret.body)["metadata_condition"].(map[string]any); md["dept"] != "eng" {
		t.Errorf("metadata_condition = %v, want dept=eng", decodeBody(t, ret.body)["metadata_condition"])
	}

	// 5. 列分块：available 映射到 Enabled。
	chunks, err := eng.ListChunks(ctx, dsID, docID)
	if err != nil {
		t.Fatalf("ListChunks: %v", err)
	}
	if len(chunks) != 2 || chunks[0].ID != chunkID || !chunks[0].Enabled || chunks[1].Enabled {
		t.Fatalf("ListChunks = %+v", chunks)
	}
	if _, ok := fake.find(http.MethodGet, base+"/datasets/"+dsID+"/documents/"+docID+"/chunks"); !ok {
		t.Error("mock 未收到 GET .../chunks")
	}

	// 6. 启停 / 编辑分块。
	if err := eng.SetChunkEnabled(ctx, dsID, docID, chunkID, false); err != nil {
		t.Fatalf("SetChunkEnabled(false): %v", err)
	}
	disable := fake.findLast(http.MethodPut, base+"/datasets/"+dsID+"/documents/"+docID+"/chunks/"+chunkID)
	assertBodyBool(t, disable.body, "available", false)
	if err := eng.UpdateChunk(ctx, dsID, docID, chunkID, "alpha v2"); err != nil {
		t.Fatalf("UpdateChunk: %v", err)
	}
	update := fake.findLast(http.MethodPut, base+"/datasets/"+dsID+"/documents/"+docID+"/chunks/"+chunkID)
	assertBodyString(t, update.body, "content", "alpha v2")

	// 7. envelope error -> ErrUpstream（同一 server 上加注负例）。
	fake.setFailEnv(true)
	if _, err := eng.IngestStatus(ctx, dsID, docID); !errors.Is(err, ErrUpstream) {
		t.Fatalf("envelope error => %v, want ErrUpstream", err)
	}
	fake.setFailEnv(false)

	// 8. 删文档。
	if err := eng.DeleteDocument(ctx, dsID, docID); err != nil {
		t.Fatalf("DeleteDocument: %v", err)
	}
	delDoc, _ := fake.find(http.MethodDelete, base+"/datasets/"+dsID+"/documents")
	assertBodyHasString(t, delDoc.body, "ids", docID)

	// 9. 删库。
	if err := eng.DeleteDataset(ctx, dsID); err != nil {
		t.Fatalf("DeleteDataset: %v", err)
	}
	delDs, _ := fake.find(http.MethodDelete, base+"/datasets")
	assertBodyHasString(t, delDs.body, "ids", dsID)

	// 汇总：确认生命周期每一步都打到 mock（且都在同一个 dataset id 上）。
	wantCalls := []struct{ method, path string }{
		{http.MethodPost, base + "/datasets"},
		{http.MethodPost, base + "/datasets/" + dsID + "/documents"},
		{http.MethodPost, base + "/datasets/" + dsID + "/chunks"},
		{http.MethodGet, base + "/datasets/" + dsID + "/documents"},
		{http.MethodPost, base + "/retrieval"},
		{http.MethodGet, base + "/datasets/" + dsID + "/documents/" + docID + "/chunks"},
		{http.MethodPut, base + "/datasets/" + dsID + "/documents/" + docID + "/chunks/" + chunkID},
		{http.MethodDelete, base + "/datasets/" + dsID + "/documents"},
		{http.MethodDelete, base + "/datasets"},
	}
	for _, c := range wantCalls {
		if fake.count(c.method, c.path) == 0 {
			t.Errorf("生命周期缺少调用：%s %s", c.method, c.path)
		}
	}
}
