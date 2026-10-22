package ragdoc

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// testOCRMarker 是假 OCR 上游返回的固定标记（contract-ocr.ps1 对同一形态做端到端断言）。
const testOCRMarker = "OCR: 识别到图片文本 42"

// TestIngestPayloadImageUsesOCR 断言：图片 contentType -> 走 OCR -> 送引擎的内容来自 OCR 文本。
func TestIngestPayloadImageUsesOCR(t *testing.T) {
	svc, mock := newUploadSvc(t)
	var sawArray, sawDataURL bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		if strings.Contains(body, `"type":"image_url"`) {
			sawArray = true
		}
		if strings.Contains(body, "data:image/png;base64,") {
			sawDataURL = true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": testOCRMarker}}},
		})
	}))
	defer srv.Close()

	// kind=ocr 记录指向假 OCR 上游（apiKey 为空，跳过解密）。
	mock.ExpectQuery("SELECT .* FROM `biz_rag_model`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "tenant_id", "kind", "name", "provider", "base_url", "model", "api_key", "dimension", "enabled", "is_default"}).
			AddRow(int64(9), int64(1), "ocr", "OCR", "openai", srv.URL, "mock-ocr", "", 0, true, true))

	img := make([]byte, 42)
	payload, payloadType, note := svc.ingestPayload(context.Background(), "image/png", "scan.png", img)
	if note != "" {
		t.Fatalf("note = %q, want empty", note)
	}
	if string(payload) != testOCRMarker {
		t.Fatalf("payload = %q, want OCR text", payload)
	}
	if payloadType != "text/plain" {
		t.Fatalf("payloadType = %q, want text/plain", payloadType)
	}
	if !sawArray || !sawDataURL {
		t.Fatalf("OCR 上游未收到多模态数组请求: array=%v dataURL=%v", sawArray, sawDataURL)
	}
}

// TestIngestPayloadImageNoProviderFallsBack 断言：image/png 但既无 ocr 也无 llm 记录时，
// 不硬失败，回退原始字节并记录原因（保留既有行为）。
func TestIngestPayloadImageNoProviderFallsBack(t *testing.T) {
	svc, mock := newUploadSvc(t)
	mock.ExpectQuery("SELECT .* FROM `biz_rag_model`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT .* FROM `biz_rag_model`").WillReturnRows(sqlmock.NewRows([]string{"id"}))

	img := []byte("raw-image-bytes")
	payload, payloadType, note := svc.ingestPayload(context.Background(), "image/png", "scan.png", img)
	if string(payload) != string(img) {
		t.Fatalf("payload 应回退原始字节, got %q", payload)
	}
	if payloadType != "image/png" {
		t.Fatalf("payloadType = %q, want image/png", payloadType)
	}
	if note == "" {
		t.Fatal("应记录回退原因（note 为空）")
	}
}

// TestIngestPayloadNonImageSkipsOCR 断言：非图片文档不触发 OCR，原样送引擎。
func TestIngestPayloadNonImageSkipsOCR(t *testing.T) {
	svc, _ := newUploadSvc(t)
	data := []byte("plain text")
	payload, payloadType, note := svc.ingestPayload(context.Background(), "text/plain", "a.txt", data)
	if string(payload) != string(data) || payloadType != "text/plain" || note != "" {
		t.Fatalf("非图片不应走 OCR: %q %q %q", payload, payloadType, note)
	}
}
