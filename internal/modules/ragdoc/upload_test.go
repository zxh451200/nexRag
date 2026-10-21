package ragdoc

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"

	"nextrag--git/core/tenant"
	"nextrag--git/internal/ragstore"
	"nextrag--git/pkg/idgen"
)

func newUploadSvc(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(gormmysql.New(gormmysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(db)
	svc.store = nil
	svc.prefix = ""
	svc.uploads = newUploadStore(t.TempDir())
	return svc, mock
}

func newLocalObjectStore(t *testing.T) ragstore.Store {
	t.Helper()
	st, err := ragstore.New(ragstore.Config{Kind: "local", LocalDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func newUploadRouter(h *Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	e.POST("/ragdocs/upload-init", h.UploadInit)
	e.PATCH("/ragdocs/upload/:uploadId", h.UploadPatch)
	e.HEAD("/ragdocs/upload/:uploadId", h.UploadHead)
	e.DELETE("/ragdocs/upload/:uploadId", h.UploadDelete)
	e.GET("/ragdocs/:id/download", h.Download)
	e.GET("/ragdocs/:id/blob", h.Blob)
	return e
}

// expectKBPresent 让知识库存在（engine_dataset_id 为空 -> Save 不走引擎分支）。
func expectKBPresent(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT .* FROM `biz_rag_kb`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "engine_dataset_id"}).AddRow(int64(1), ""))
}

func expectKBNotFound(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT .* FROM `biz_rag_kb`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "engine_dataset_id"}))
}

func documentRow(id int64, storageKey string) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "storage_key"}).AddRow(id, storageKey)
}

func doReq(t *testing.T, e *gin.Engine, method, path string, body []byte, headers map[string]string, ctx context.Context) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *bytes.Reader
	if body == nil {
		rdr = bytes.NewReader(nil)
	} else {
		rdr = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	if ctx != nil {
		req = req.WithContext(ctx)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	return w
}

func doJSON(t *testing.T, e *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doReq(t, e, method, path, []byte(body), map[string]string{"Content-Type": "application/json"}, nil)
}

func doPatch(t *testing.T, e *gin.Engine, path string, body []byte, offset string, ctx context.Context) *httptest.ResponseRecorder {
	t.Helper()
	h := map[string]string{"Content-Type": "application/octet-stream"}
	if offset != "" {
		h["Upload-Offset"] = offset
	}
	return doReq(t, e, http.MethodPatch, path, body, h, ctx)
}

func decodeData(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	var env struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析响应失败: %v (%s)", err, w.Body.String())
	}
	if env.Code != 0 {
		t.Fatalf("code = %d, message = %s", env.Code, env.Message)
	}
	if err := json.Unmarshal(env.Data, v); err != nil {
		t.Fatalf("解析 data 失败: %v (%s)", err, env.Data)
	}
}

// TestUploadInitBadRequest kbId 缺失 / 非法 -> 400（不查库）。
func TestUploadInitBadRequest(t *testing.T) {
	svc, _ := newUploadSvc(t)
	e := newUploadRouter(NewHandler(svc))
	for _, body := range []string{`{}`, `{"kbId":""}`, `{"kbId":"not-an-id"}`, `{"kbId":"abc"}`} {
		w := doJSON(t, e, http.MethodPost, "/ragdocs/upload-init", body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("body %s: code = %d, want 400", body, w.Code)
		}
	}
}

// TestUploadInitKBNotFound kb 不存在 -> 404。
func TestUploadInitKBNotFound(t *testing.T) {
	svc, mock := newUploadSvc(t)
	expectKBNotFound(mock)
	e := newUploadRouter(NewHandler(svc))
	w := doJSON(t, e, http.MethodPost, "/ragdocs/upload-init", `{"kbId":"1","title":"t","size":3}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404 (%s)", w.Code, w.Body.String())
	}
}

// TestUploadOffsetFlow HEAD(200/404) / PATCH 缺偏移 400 / 偏移冲突 409。
func TestUploadOffsetFlow(t *testing.T) {
	svc, mock := newUploadSvc(t)
	e := newUploadRouter(NewHandler(svc))

	// 未知 uploadId -> HEAD 404
	if w := doReq(t, e, http.MethodHead, "/ragdocs/upload/aaaaaaaaaaaaaaaa", nil, nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("HEAD 未知 = %d, want 404", w.Code)
	}

	expectKBPresent(mock)
	w := doJSON(t, e, http.MethodPost, "/ragdocs/upload-init",
		`{"kbId":"1","title":"手册","filename":"a.txt","contentType":"text/plain","size":5}`)
	if w.Code != http.StatusOK {
		t.Fatalf("upload-init = %d (%s)", w.Code, w.Body.String())
	}
	var initRes struct {
		UploadID  string `json:"uploadId"`
		ExpiresIn int    `json:"expiresIn"`
	}
	decodeData(t, w, &initRes)
	if initRes.UploadID == "" || initRes.ExpiresIn != uploadExpiresIn {
		t.Fatalf("upload-init 结果 = %+v", initRes)
	}
	up := initRes.UploadID

	// HEAD 200 + 头
	h := doReq(t, e, http.MethodHead, "/ragdocs/upload/"+up, nil, nil, nil)
	if h.Code != http.StatusOK {
		t.Fatalf("HEAD = %d, want 200", h.Code)
	}
	if h.Header().Get("Upload-Offset") != "0" || h.Header().Get("Upload-Length") != "5" {
		t.Fatalf("HEAD 头 = offset %q len %q", h.Header().Get("Upload-Offset"), h.Header().Get("Upload-Length"))
	}

	// PATCH 缺 Upload-Offset -> 400
	if w := doPatch(t, e, "/ragdocs/upload/"+up, []byte("ab"), "", nil); w.Code != http.StatusBadRequest {
		t.Fatalf("PATCH 缺偏移 = %d, want 400", w.Code)
	}

	// PATCH 首片 offset 0 -> 200
	w = doPatch(t, e, "/ragdocs/upload/"+up, []byte("ab"), "0", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH 首片 = %d (%s)", w.Code, w.Body.String())
	}
	var p struct {
		Offset     int64  `json:"offset"`
		Done       bool   `json:"done"`
		DocumentID string `json:"documentId"`
	}
	decodeData(t, w, &p)
	if p.Offset != 2 || p.Done || p.DocumentID != "" {
		t.Fatalf("首片结果 = %+v", p)
	}

	// 偏移冲突（服务端已 2，客户端仍报 0）-> 409
	if w := doPatch(t, e, "/ragdocs/upload/"+up, []byte("cd"), "0", nil); w.Code != http.StatusConflict {
		t.Fatalf("PATCH 冲突 = %d, want 409", w.Code)
	}

	// DELETE 幂等 -> 200
	if w := doReq(t, e, http.MethodDelete, "/ragdocs/upload/"+up, nil, nil, nil); w.Code != http.StatusOK {
		t.Fatalf("DELETE = %d, want 200", w.Code)
	}
	if w := doReq(t, e, http.MethodDelete, "/ragdocs/upload/"+up, nil, nil, nil); w.Code != http.StatusOK {
		t.Fatalf("DELETE 再次 = %d, want 200（幂等）", w.Code)
	}
}

// TestUploadCompleteStoresBlobToObjectStore 末片写满 -> 走 Save -> local 对象存储落盘，返回 documentId。
func TestUploadCompleteStoresBlobToObjectStore(t *testing.T) {
	if err := idgen.Init(1); err != nil {
		t.Fatal(err)
	}
	svc, mock := newUploadSvc(t)
	svc.store = newLocalObjectStore(t)
	e := newUploadRouter(NewHandler(svc))

	expectKBPresent(mock) // InitUpload 校验 kb
	w := doJSON(t, e, http.MethodPost, "/ragdocs/upload-init",
		`{"kbId":"1","title":"手册","filename":"a.txt","contentType":"text/plain","size":5}`)
	if w.Code != http.StatusOK {
		t.Fatalf("upload-init = %d (%s)", w.Code, w.Body.String())
	}
	var initRes struct {
		UploadID string `json:"uploadId"`
	}
	decodeData(t, w, &initRes)

	data := []byte("hello")
	ctx := tenant.With(context.Background(), 1)
	// Save 内部：EngineDatasetID 查 kb -> INSERT 文档 -> UPDATE 文档。
	// AdjustDocCount / AutoTag 的错误被忽略，可不设期望。
	expectKBPresent(mock)
	mock.ExpectExec("INSERT INTO `biz_rag_document`").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE `biz_rag_document` SET").WillReturnResult(sqlmock.NewResult(0, 1))

	w = doPatch(t, e, "/ragdocs/upload/"+initRes.UploadID, data, "0", ctx)
	if w.Code != http.StatusOK {
		t.Fatalf("末片 = %d (%s)", w.Code, w.Body.String())
	}
	var res struct {
		Offset     int64  `json:"offset"`
		Done       bool   `json:"done"`
		DocumentID string `json:"documentId"`
	}
	decodeData(t, w, &res)
	if !res.Done || res.DocumentID == "" || res.Offset != int64(len(data)) {
		t.Fatalf("末片结果 = %+v", res)
	}

	docID, err := idgen.Parse(res.DocumentID)
	if err != nil {
		t.Fatalf("documentId 非法: %v", err)
	}
	got, err := svc.store.Get(ctx, svc.objectKey(docID))
	if err != nil {
		t.Fatalf("对象存储读取失败: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatalf("对象存储内容 = %q, want %q", got, data)
	}
}

// TestDownloadAndBlobLocalStore 本地对象存储：/blob 直出，/download 回退到 /blob，无对象 -> 404。
func TestDownloadAndBlobLocalStore(t *testing.T) {
	svc, mock := newUploadSvc(t)
	st := newLocalObjectStore(t)
	svc.store = st
	ctx := context.Background()
	blob := []byte("blob-bytes")
	if err := st.Put(ctx, "ragdoc/7/v1.bin", blob); err != nil {
		t.Fatal(err)
	}
	e := newUploadRouter(NewHandler(svc))

	// /blob 直出
	mock.ExpectQuery("SELECT .* FROM `biz_rag_document`").WillReturnRows(documentRow(7, "ragdoc/7/v1.bin"))
	w := doReq(t, e, http.MethodGet, "/ragdocs/7/blob", nil, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("/blob = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/octet-stream") {
		t.Errorf("/blob Content-Type = %q", ct)
	}
	if !bytes.Equal(w.Body.Bytes(), blob) {
		t.Errorf("/blob body = %q, want %q", w.Body.Bytes(), blob)
	}

	// /download 本地存储回退到 /blob
	mock.ExpectQuery("SELECT .* FROM `biz_rag_document`").WillReturnRows(documentRow(7, "ragdoc/7/v1.bin"))
	w = doReq(t, e, http.MethodGet, "/ragdocs/7/download", nil, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("/download = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var dl struct {
		URL       string `json:"url"`
		ExpiresIn int    `json:"expiresIn"`
	}
	decodeData(t, w, &dl)
	if dl.URL != "/api/v1/ragdocs/7/blob" || dl.ExpiresIn != downloadExpiresIn {
		t.Fatalf("/download 结果 = %+v", dl)
	}

	// 无 blob（storage_key 空）-> 404
	mock.ExpectQuery("SELECT .* FROM `biz_rag_document`").WillReturnRows(documentRow(8, ""))
	if w := doReq(t, e, http.MethodGet, "/ragdocs/8/download", nil, nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("无 blob /download = %d, want 404", w.Code)
	}
	mock.ExpectQuery("SELECT .* FROM `biz_rag_document`").WillReturnRows(documentRow(8, ""))
	if w := doReq(t, e, http.MethodGet, "/ragdocs/8/blob", nil, nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("无 blob /blob = %d, want 404", w.Code)
	}
}
