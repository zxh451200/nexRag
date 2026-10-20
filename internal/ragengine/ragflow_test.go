package ragengine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func writeEnv(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": data})
}

func newTestEngine(t *testing.T, mux *http.ServeMux) *RAGFlow {
	t.Helper()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return NewRAGFlow(Config{BaseURL: srv.URL, APIKey: "k"})
}

func TestUpsertDatasetCreates(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/datasets", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer k" {
			t.Errorf("authorization = %q", got)
		}
		writeEnv(w, map[string]any{"id": "ds-1"})
	})
	eng := newTestEngine(t, mux)
	id, err := eng.UpsertDataset(context.Background(), Dataset{Name: "kb"})
	if err != nil || id != "ds-1" {
		t.Fatalf("UpsertDataset = %q, %v", id, err)
	}
}

func TestUpsertDatasetRejectsEmptyName(t *testing.T) {
	eng := NewRAGFlow(Config{BaseURL: "http://127.0.0.1:1"})
	if _, err := eng.UpsertDataset(context.Background(), Dataset{}); err == nil {
		t.Fatal("expected bad input error")
	}
}

func TestIngestUploadsAndParses(t *testing.T) {
	parsed := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/datasets/ds-1/documents", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		if _, _, err := r.FormFile("file"); err != nil {
			t.Errorf("form file: %v", err)
		}
		writeEnv(w, []map[string]any{{"id": "doc-1"}})
	})
	mux.HandleFunc("/api/v1/datasets/ds-1/chunks", func(w http.ResponseWriter, r *http.Request) {
		parsed = true
		writeEnv(w, true)
	})
	eng := newTestEngine(t, mux)
	res, err := eng.Ingest(context.Background(), IngestRequest{DatasetID: "ds-1", Name: "a.txt", Data: []byte("hi")})
	if err != nil || res.EngineDocID != "doc-1" {
		t.Fatalf("Ingest = %+v, %v", res, err)
	}
	if !parsed {
		t.Fatal("expected parse trigger")
	}
}

func TestIngestStatusMapsRun(t *testing.T) {
	cases := map[string]string{"0": StatusPending, "1": StatusRunning, "2": StatusDone, "3": StatusFailed}
	for run, want := range cases {
		run, want := run, want
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v1/datasets/ds-1/documents", func(w http.ResponseWriter, r *http.Request) {
			writeEnv(w, map[string]any{"docs": []map[string]any{{"id": "doc-1", "run": run, "progress": 0.5, "chunk_count": 2}}})
		})
		eng := newTestEngine(t, mux)
		st, err := eng.IngestStatus(context.Background(), "ds-1", "doc-1")
		if err != nil {
			t.Fatalf("IngestStatus(run=%s): %v", run, err)
		}
		if st.Status != want {
			t.Errorf("run %s => %s, want %s", run, st.Status, want)
		}
	}
}

func TestRetrievePushesDocFilter(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/retrieval", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if _, ok := body["document_ids"]; !ok {
			t.Errorf("expected document_ids filter, body=%s", raw)
		}
		writeEnv(w, map[string]any{"total": 1, "chunks": []map[string]any{
			{"id": "c1", "content": "hello", "document_id": "doc-1", "similarity": 0.9},
		}})
	})
	eng := newTestEngine(t, mux)
	res, err := eng.Retrieve(context.Background(), RetrieveQuery{
		DatasetIDs: []string{"ds-1"}, Question: "q", AllowDocIDs: []string{"doc-1"},
	})
	if err != nil || len(res.Chunks) != 1 || res.Chunks[0].Content != "hello" {
		t.Fatalf("Retrieve = %+v, %v", res, err)
	}
}

func TestEnvelopeErrorIsUpstream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/datasets", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 102, "message": "bad"})
	})
	eng := newTestEngine(t, mux)
	if _, err := eng.UpsertDataset(context.Background(), Dataset{Name: "kb"}); err == nil {
		t.Fatal("expected upstream error")
	}
}

func TestNewDisabled(t *testing.T) {
	if _, err := New(Config{Kind: "none"}); err != ErrDisabled {
		t.Fatalf("Kind=none => %v", err)
	}
	if _, err := New(Config{Kind: "ragflow"}); err != ErrDisabled {
		t.Fatalf("ragflow without base url => %v", err)
	}
	eng, err := New(Config{Kind: "ragflow", BaseURL: "http://x"})
	if err != nil || eng.Name() != "ragflow" {
		t.Fatalf("New(ragflow) = %v, %v", eng, err)
	}
	if !strings.Contains(eng.Name(), "rag") {
		t.Fatal("unreachable")
	}
}
