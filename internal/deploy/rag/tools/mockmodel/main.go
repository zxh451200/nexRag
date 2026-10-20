// Command mockmodel 是一个极简的 OpenAI 兼容模型服务，仅用于本机联调 / 契约自证：
// 无需外部大模型即可让 nexRag 的 embedding / rerank / chat 链路真实跑通（发起真实 HTTP）。
// 纯标准库实现，不属于运行时组件；正式环境请接真实模型（BGE-M3 / bge-reranker / vLLM 等）。
//
// 用法：
//
//	go run ./internal/deploy/rag/tools/mockmodel -addr 127.0.0.1:19090 -dim 64
//
// 再在后台「RAG 模型」新增 kind=embedding / kind=rerank 记录，baseUrl 指向 http://127.0.0.1:19090/v1。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"math"
	"net/http"
	"sort"
	"strings"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:19090", "listen address")
	dim := flag.Int("dim", 64, "embedding dimension")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/embeddings", func(w http.ResponseWriter, r *http.Request) { handleEmbeddings(w, r, *dim) })
	mux.HandleFunc("/v1/rerank", handleRerank)
	mux.HandleFunc("/v1/chat/completions", handleChat)
	mux.HandleFunc("/v1/audio/transcriptions", handleTranscriptions)
	mux.HandleFunc("/v1/audio/speech", handleSpeech)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	log.Printf("mockmodel listening on %s (dim=%d)", *addr, *dim)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatal(err)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]any{"message": msg, "type": "invalid_request_error"}})
}

func decodeMap(r *http.Request) (map[string]any, bool) {
	var m map[string]any
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		return nil, false
	}
	return m, true
}

func inputsOf(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, it := range t {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func modelOf(m map[string]any, def string) string {
	if s, ok := m["model"].(string); ok && strings.TrimSpace(s) != "" {
		return s
	}
	return def
}

func estimateTokens(s string) int {
	n := len([]rune(s))
	if n <= 0 {
		return 1
	}
	return (n + 3) / 4
}

// vector 由字符串确定性生成单位向量（同文本同向量），用于让 cosine 相似度有意义。
func vector(s string, dim int) []float32 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	state := h.Sum64()
	if state == 0 {
		state = 0x9e3779b97f4a7c15
	}
	out := make([]float32, dim)
	var norm float64
	for i := 0; i < dim; i++ {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		v := float64(int64(state)%20001)/10000.0 - 1.0
		out[i] = float32(v)
		norm += v * v
	}
	if norm > 0 {
		n := math.Sqrt(norm)
		for i := range out {
			out[i] = float32(float64(out[i]) / n)
		}
	}
	return out
}

func cosine(a, b []float32) float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	var s float64
	for i := 0; i < n; i++ {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func handleEmbeddings(w http.ResponseWriter, r *http.Request, dim int) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	m, ok := decodeMap(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	inputs := inputsOf(m["input"])
	if len(inputs) == 0 {
		writeErr(w, http.StatusBadRequest, "input is required")
		return
	}
	data := make([]any, 0, len(inputs))
	total := 0
	for i, s := range inputs {
		data = append(data, map[string]any{"object": "embedding", "index": i, "embedding": vector(s, dim)})
		total += estimateTokens(s)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list", "data": data, "model": modelOf(m, "mock-embed"),
		"usage": map[string]any{"prompt_tokens": total, "total_tokens": total},
	})
}

func handleRerank(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	m, ok := decodeMap(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	query, _ := m["query"].(string)
	docs := inputsOf(m["documents"])
	if strings.TrimSpace(query) == "" || len(docs) == 0 {
		writeErr(w, http.StatusBadRequest, "query and documents are required")
		return
	}
	qv := vector(query, 64)
	type hit struct {
		index int
		score float64
	}
	hits := make([]hit, 0, len(docs))
	for i, d := range docs {
		hits = append(hits, hit{i, cosine(qv, vector(d, 64))})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if topN, ok := m["top_n"].(float64); ok && int(topN) > 0 && int(topN) < len(hits) {
		hits = hits[:int(topN)]
	}
	results := make([]any, 0, len(hits))
	for _, h := range hits {
		results = append(results, map[string]any{"index": h.index, "relevance_score": h.score})
	}
	writeJSON(w, http.StatusOK, map[string]any{"model": modelOf(m, "mock-rerank"), "results": results})
}

func handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	m, ok := decodeMap(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	model := modelOf(m, "mock-chat")
	answer := "mock 回答：我是本地联调用的占位模型，已收到你的消息。"
	stream, _ := m["stream"].(bool)
	if !stream {
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "chatcmpl-mock", "object": "chat.completion", "created": 0, "model": model,
			"choices": []any{map[string]any{
				"index": 0, "message": map[string]any{"role": "assistant", "content": answer}, "finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 8, "completion_tokens": 8, "total_tokens": 16},
		})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	chunk, _ := json.Marshal(map[string]any{
		"id": "chatcmpl-mock", "object": "chat.completion.chunk", "model": model,
		"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": answer}, "finish_reason": nil}},
	})
	fmt.Fprintf(w, "data: %s\n\n", chunk)
	if fl != nil {
		fl.Flush()
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	if fl != nil {
		fl.Flush()
	}
}

// handleTranscriptions 模拟 OpenAI /audio/transcriptions：接收 multipart file，返回 {"text": ...}。
func handleTranscriptions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "missing multipart field 'file'")
		return
	}
	defer file.Close()
	n, _ := io.Copy(io.Discard, file)
	if n == 0 {
		writeErr(w, http.StatusBadRequest, "empty audio file")
		return
	}
	name := "audio"
	if hdr != nil && strings.TrimSpace(hdr.Filename) != "" {
		name = hdr.Filename
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": "mock 转写：" + name})
}

// handleSpeech 模拟 OpenAI /audio/speech：接收 JSON {input,...}，返回 audio/mpeg 字节。
func handleSpeech(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	m, ok := decodeMap(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	text, _ := m["input"].(string)
	if strings.TrimSpace(text) == "" {
		writeErr(w, http.StatusBadRequest, "input is required")
		return
	}
	// 真实 TTS 由外部服务提供；这里返回一段最小的伪 mp3 字节，供链路自证。
	payload := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00mock-tts:"), []byte(text)...)
	w.Header().Set("Content-Type", "audio/mpeg")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}
