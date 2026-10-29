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
	"strconv"
	"strings"
	"sync"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:19090", "listen address")
	dim := flag.Int("dim", 64, "embedding dimension")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/embeddings", func(w http.ResponseWriter, r *http.Request) { handleEmbeddings(w, r, *dim) })
	mux.HandleFunc("/v1/rerank", handleRerank)
	mux.HandleFunc("/v1/chat/completions", handleChat)
	mux.HandleFunc("/v1/messages", handleAnthropic)
	mux.HandleFunc("/v1beta/", handleGemini)
	mux.HandleFunc("/api/chat.postMessage", handleSlackSend)
	mux.HandleFunc("/mock/lastsend", handleLastSend)
	mux.HandleFunc("/v1/audio/transcriptions", handleTranscriptions)
	mux.HandleFunc("/v1/audio/speech", handleSpeech)
	mux.HandleFunc("/mock/", handleSaaS)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	log.Printf("mockmodel listening on %s (dim=%d)", *addr, *dim)
	s3 := newS3State()
	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		// Telegram sendMessage 路径含 bot token（/bot<token>/sendMessage），ServeMux 不支持段内通配，直接按前缀路由。
		if strings.HasPrefix(p, "/bot") {
			// getFile 与 sendMessage 共用 /bot<token>/ 前缀：取文件时返回一个固定 file_path。
			if strings.HasSuffix(p, "/getFile") {
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": map[string]any{"file_path": "photos/mock.png"}})
				return
			}
			handleTelegramSend(w, r)
			return
		}
		// Telegram 文件下载（/file/bot<token>/<path>）与 Slack 文件直链（/files/*）都回同一张 1x1 PNG。
		if strings.HasPrefix(p, "/file/bot") || strings.HasPrefix(p, "/files/") {
			writeMockPNG(w, r)
			return
		}
		// 模型 / 渠道 API 前缀优先交给 mux，避免被 path-style 假 S3 当作桶名拦截（如 /v1beta/、/api/…）。
		if strings.HasPrefix(p, "/v1/") || strings.HasPrefix(p, "/v1beta/") || strings.HasPrefix(p, "/mock/") || strings.HasPrefix(p, "/api/") || p == "/health" {
			mux.ServeHTTP(w, r)
			return
		}
		if s3.handle(w, r) {
			return
		}
		mux.ServeHTTP(w, r)
	})
	if err := http.ListenAndServe(*addr, root); err != nil {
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
	// 多模态（content 为数组）时返回含可断言标记的 OCR 文本；字符串 content 的旧行为逐字不变。
	if n, ok := visionImageBytes(m["messages"]); ok {
		answer = "OCR: 识别到图片文本 " + strconv.Itoa(n)
	}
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

// visionImageBytes 扫描 messages[*].content：只要出现数组形式（多模态）就返回其 data URL 反推的图片字节数；
// content 为字符串的旧请求返回 ok=false，调用方沿用固定占位文案。
func visionImageBytes(messages any) (int, bool) {
	list, ok := messages.([]any)
	if !ok {
		return 0, false
	}
	for _, it := range list {
		msg, ok := it.(map[string]any)
		if !ok {
			continue
		}
		parts, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		for _, p := range parts {
			part, ok := p.(map[string]any)
			if !ok || part["type"] != "image_url" {
				continue
			}
			iu, ok := part["image_url"].(map[string]any)
			if !ok {
				continue
			}
			url, _ := iu["url"].(string)
			if n := dataURLBytes(url); n >= 0 {
				return n, true
			}
		}
	}
	return 0, false
}

// dataURLBytes 从 data:<mime>;base64,<b64> 反推原始字节数；非 data URL 返回 -1。
func dataURLBytes(url string) int {
	const marker = ";base64,"
	i := strings.Index(url, marker)
	if !strings.HasPrefix(url, "data:") || i < 0 {
		return -1
	}
	b64 := strings.TrimSpace(url[i+len(marker):])
	if b64 == "" {
		return -1
	}
	n := len(b64) / 4 * 3
	if strings.HasSuffix(b64, "==") {
		n -= 2
	} else if strings.HasSuffix(b64, "=") {
		n -= 1
	}
	if n < 0 {
		return -1
	}
	return n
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

// handleSaaS 是数据源同步（confluence / jira / gitlab / gdrive / notion / sharepoint / feishu / dingtalk / s3 / s3-sigv4）的假上游，
// 仅用于契约自证：让 contract-sync.ps1 能用真实 HTTP 跑通「拉取 -> 变更检测 -> 摄入知识库」。
// feishuReplyCapture 记录飞书「回复消息」接口最近一次收到的请求（供契约断言，见 contract-channel-api.ps1）。
// 飞书事件回调不能被动回复：后端在回调里异步调用 im/v1/messages/:message_id/reply 主动回。
type feishuReplyCapture struct {
	MessageID string `json:"messageId"`
	Content   string `json:"content"`
	Auth      string `json:"auth"`
	Count     int    `json:"count"`
}

var (
	feishuReplyMu   sync.Mutex
	feishuLastReply feishuReplyCapture
)

// 统一挂在 /mock/ 前缀下，各 kind 的 baseUrl 指向 http://<addr>/mock/<kind>。
func handleSaaS(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case strings.HasSuffix(p, "/rest/api/content"): // confluence
		writeJSON(w, http.StatusOK, map[string]any{
			"results": []any{
				map[string]any{"title": "mock-confluence-安装指南", "body": map[string]any{"storage": map[string]any{"value": "<p>第一步：安装</p>"}}},
				map[string]any{"title": "mock-confluence-升级指南", "body": map[string]any{"storage": map[string]any{"value": "<p>第二步：升级</p>"}}},
			},
			"_links": map[string]any{},
		})
	case strings.HasSuffix(p, "/rest/api/2/search"): // jira
		writeJSON(w, http.StatusOK, map[string]any{
			"total": 2,
			"issues": []any{
				map[string]any{"key": "MOCK-1", "fields": map[string]any{"summary": "mock-jira-登录失败", "description": "复现：输入错误密码"}},
				map[string]any{"key": "MOCK-2", "fields": map[string]any{"summary": "mock-jira-导出慢", "description": "10 万行耗时 30 秒"}},
			},
		})
	case strings.HasSuffix(p, "/repository/tree"): // gitlab
		writeJSON(w, http.StatusOK, []any{
			map[string]any{"type": "blob", "path": "docs/mock-gitlab-guide.md"},
			map[string]any{"type": "blob", "path": "main.go"},
		})
	case strings.Contains(p, "/repository/files/"): // gitlab raw
		_, _ = w.Write([]byte("# mock-gitlab 正文\n仓库文档内容"))
	case strings.HasSuffix(p, "/drive/v3/files"): // gdrive list
		writeJSON(w, http.StatusOK, map[string]any{"files": []any{
			map[string]any{"id": "f1", "name": "mock-gdrive-设计说明", "mimeType": "application/vnd.google-apps.document"},
		}})
	case strings.Contains(p, "/drive/v3/files/") && strings.HasSuffix(p, "/export"): // gdrive export
		_, _ = w.Write([]byte("mock-gdrive 导出正文"))
	case strings.HasSuffix(p, "/v1/search"): // notion search
		writeJSON(w, http.StatusOK, map[string]any{
			"has_more": false,
			"results": []any{map[string]any{
				"id":         "p1",
				"properties": map[string]any{"名称": map[string]any{"title": []any{map[string]any{"plain_text": "mock-notion-路线图"}}}},
			}},
		})
	case strings.Contains(p, "/v1/blocks/p1/children"): // notion blocks
		writeJSON(w, http.StatusOK, map[string]any{"results": []any{
			map[string]any{"type": "paragraph", "paragraph": map[string]any{"rich_text": []any{map[string]any{"plain_text": "mock-notion 第一段"}}}},
		}})
	case strings.HasSuffix(p, "/drive/root/children"): // sharepoint children
		writeJSON(w, http.StatusOK, map[string]any{"value": []any{
			map[string]any{"id": "i1", "name": "mock-sharepoint-readme.md", "file": map[string]any{"mimeType": "text/markdown"}},
		}})
	case strings.Contains(p, "/drive/items/") && strings.HasSuffix(p, "/content"): // sharepoint content
		_, _ = w.Write([]byte("mock-sharepoint 正文"))
	case strings.HasSuffix(p, "/auth/v3/tenant_access_token/internal"): // feishu token
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "tenant_access_token": "mock-tenant-token"})
	case strings.HasSuffix(p, "/raw_content"): // feishu 正文
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{"content": "mock-feishu 正文"}})
	case strings.Contains(p, "/docx/v1/documents/"): // feishu 元信息
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{"document": map[string]any{"title": "mock-feishu-入职指引"}}})
	case strings.Contains(p, "/im/v1/messages/") && strings.HasSuffix(p, "/reply"): // feishu 回复消息（事件回调主动回）
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var body struct {
			MsgType string `json:"msg_type"`
			Content string `json:"content"`
		}
		_ = json.Unmarshal(raw, &body)
		var c struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal([]byte(body.Content), &c)
		id := strings.TrimSuffix(p[strings.LastIndex(p, "/im/v1/messages/")+len("/im/v1/messages/"):], "/reply")
		feishuReplyMu.Lock()
		feishuLastReply = feishuReplyCapture{MessageID: id, Content: c.Text, Auth: r.Header.Get("Authorization"), Count: feishuLastReply.Count + 1}
		feishuReplyMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{"message_id": "om_reply_mock"}})
	case p == "/mock/feishu-last-reply": // 读取最近一次飞书回复请求（契约断言用）
		feishuReplyMu.Lock()
		snap := feishuLastReply
		feishuReplyMu.Unlock()
		writeJSON(w, http.StatusOK, snap)
	case strings.HasSuffix(p, "/mock/s3/list"): // s3 列对象
		_, _ = w.Write([]byte("<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>docs/mock-s3-handbook.md</Key><Size>12</Size></Contents></ListBucketResult>"))
	case strings.Contains(p, "/mock/s3/objects/"): // s3 取对象
		_, _ = w.Write([]byte("mock-s3 对象正文: " + strings.TrimPrefix(p, "/mock/s3/objects/")))
	case strings.HasSuffix(p, "/v1.0/oauth2/accessToken"): // dingtalk 取 token
		writeJSON(w, http.StatusOK, map[string]any{"accessToken": "ding-doc-token", "expireIn": 7200})
	case strings.Contains(p, "/v1.0/doc/workspaces/") && strings.HasSuffix(p, "/dentries"): // dingtalk 目录列举
		writeJSON(w, http.StatusOK, map[string]any{
			"dentries": []any{
				map[string]any{"dentryUuid": "d1", "name": "钉钉需求.md", "type": "file"},
				map[string]any{"dentryUuid": "d2", "name": "钉钉接口.txt", "type": "file"},
				map[string]any{"dentryUuid": "folder", "name": "目录", "type": "folder"},
			},
			"nextToken": "",
		})
	case strings.HasPrefix(p, "/mock/dingtalk/v1.0/doc/docs/"): // dingtalk 文档正文
		switch p[strings.LastIndex(p, "/")+1:] {
		case "d1":
			writeJSON(w, http.StatusOK, map[string]any{"content": "# 钉钉需求\n正文 A"})
		case "d2":
			writeJSON(w, http.StatusOK, map[string]any{"content": "钉钉接口 正文 B"})
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown dingtalk doc: " + p})
		}
	case p == "/mock/s3sig/bucket": // s3 SigV4 列表（必须带签名头，未签名 403）
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("unsigned"))
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte("<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>sig/a.md</Key><Size>10</Size></Contents><Contents><Key>sig/b.txt</Key><Size>10</Size></Contents><Contents><Key>dir/</Key><Size>0</Size></Contents></ListBucketResult>"))
	case strings.HasPrefix(p, "/mock/s3sig/bucket/"): // s3 SigV4 取对象（必须带签名头）
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("unsigned"))
			return
		}
		key := strings.TrimPrefix(p, "/mock/s3sig/bucket/")
		switch key {
		case "sig/a.md":
			_, _ = w.Write([]byte("签名对象 a.md"))
		case "sig/b.txt":
			_, _ = w.Write([]byte("签名对象 b.txt"))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("no such key"))
		}
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "mock path not found: " + p})
	}
}

// handleAnthropic 模拟 Anthropic Messages API（POST /v1/messages），支持非流式与 SSE 流式。
// 用 x-api-key 鉴权（与 OpenAI 的 Authorization 不同），以便真实验证供应商适配器的请求/响应映射。
func handleAnthropic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if r.Header.Get("x-api-key") == "" || r.Header.Get("anthropic-version") == "" {
		writeErr(w, http.StatusUnauthorized, "missing x-api-key / anthropic-version")
		return
	}
	m, ok := decodeMap(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	answer := "anthropic-mock：已收到（Messages API）。"
	stream, _ := m["stream"].(bool)
	if !stream {
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "msg_mock", "type": "message", "role": "assistant",
			"content": []any{map[string]any{"type": "text", "text": answer}},
			"usage":   map[string]any{"input_tokens": 8, "output_tokens": 8},
		})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	b, _ := json.Marshal(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": answer}})
	fmt.Fprintf(w, "event: content_block_delta\ndata: %s\n\n", b)
	if fl != nil {
		fl.Flush()
	}
	fmt.Fprint(w, "data: {\"type\":\"message_stop\"}\n\n")
	if fl != nil {
		fl.Flush()
	}
}

// handleGemini 模拟 Google Gemini generateContent / streamGenerateContent / batchEmbedContents。
// 用 x-goog-api-key 鉴权。
func handleGemini(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if r.Header.Get("x-goog-api-key") == "" {
		writeErr(w, http.StatusUnauthorized, "missing x-goog-api-key")
		return
	}
	if strings.Contains(r.URL.Path, ":batchEmbedContents") {
		handleGeminiEmbed(w, r)
		return
	}
	_, _ = decodeMap(r) // 校验体可解析
	answer := "gemini-mock：已收到（generateContent）。"
	if !strings.Contains(r.URL.Path, ":streamGenerateContent") {
		writeJSON(w, http.StatusOK, geminiTextResp(answer))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	b, _ := json.Marshal(geminiTextResp(answer))
	fmt.Fprintf(w, "data: %s\n\n", b)
	if fl != nil {
		fl.Flush()
	}
}

func geminiTextResp(text string) map[string]any {
	return map[string]any{
		"candidates": []any{map[string]any{
			"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": text}}},
		}},
	}
}

func handleGeminiEmbed(w http.ResponseWriter, r *http.Request) {
	m, ok := decodeMap(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	reqs, _ := m["requests"].([]any)
	embs := make([]any, 0, len(reqs))
	for range reqs {
		embs = append(embs, map[string]any{"values": []float32{0.1, 0.2, 0.3}})
	}
	writeJSON(w, http.StatusOK, map[string]any{"embeddings": embs})
}

// lastSend 记录最近一次 telegram/slack 出站请求，供契约断言「出站确实打到了上游」。
var lastSend struct {
	mu   sync.Mutex
	path string
	body map[string]any
	auth string
}

func recordSend(path, auth string, body map[string]any) {
	lastSend.mu.Lock()
	lastSend.path, lastSend.auth, lastSend.body = path, auth, body
	lastSend.mu.Unlock()
}

// handleTelegramSend 模拟 Telegram sendMessage：POST /bot<token>/sendMessage。
func handleTelegramSend(w http.ResponseWriter, r *http.Request) {
	m, _ := decodeMap(r)
	recordSend(r.URL.Path, "", m)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": map[string]any{"message_id": 1}})
}

// mockPNG 是 1x1 透明 PNG，用于验证渠道媒体下载链路（不关心图像内容，只验证字节与类型）。
var mockPNG = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

// writeMockPNG 回一张固定 PNG，供 Telegram getFile 之后下游下载、Slack url_private 下载使用。
func writeMockPNG(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(mockPNG)))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(mockPNG)
}

// handleSlackSend 模拟 Slack chat.postMessage：Authorization: Bearer xoxb-*。
func handleSlackSend(w http.ResponseWriter, r *http.Request) {
	m, _ := decodeMap(r)
	recordSend(r.URL.Path, r.Header.Get("Authorization"), m)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "channel": "C_MOCK", "ts": "0"})
}

// handleLastSend 返回最近一次出站记录。
func handleLastSend(w http.ResponseWriter, r *http.Request) {
	lastSend.mu.Lock()
	defer lastSend.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"path": lastSend.path, "auth": lastSend.auth, "body": lastSend.body})
}
