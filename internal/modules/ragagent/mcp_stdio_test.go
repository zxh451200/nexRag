package ragagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// capturedCall 记录 scripted server 收到的一次请求。
type capturedCall struct {
	Method string
	ID     int
	Params json.RawMessage
}

// scriptedHarness 用内存管道驱动 mcpClient，后台 goroutine 按需应答脚本化请求。
// 全程不启动任何外部进程。
type scriptedHarness struct {
	client *mcpClient
	mu     sync.Mutex
	calls  []capturedCall
	stop   func()
}

// snapshot 返回已记录请求的副本。
func (h *scriptedHarness) snapshot() []capturedCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]capturedCall, len(h.calls))
	copy(out, h.calls)
	return out
}

// newScriptedHarness 构造注入内存管道的 mcpClient；handle 针对每个「带 id 的请求」写回应答，
// 通知（无 id）只记录不应答。
func newScriptedHarness(t *testing.T, handle func(c capturedCall, w io.Writer)) *scriptedHarness {
	t.Helper()
	toServerR, toServerW := io.Pipe() // client 写 -> server 读
	toClientR, toClientW := io.Pipe() // server 写 -> client 读

	h := &scriptedHarness{}
	h.client = &mcpClient{transport: newStdioTransportFromRW(toClientR, toServerW)}

	done := make(chan struct{})
	go func() {
		defer close(done)
		br := bufio.NewReader(toServerR)
		for {
			line, err := br.ReadBytes('\n')
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) == 0 {
				if err != nil {
					return
				}
				continue
			}
			var req struct {
				ID     int             `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(trimmed, &req) != nil || req.Method == "" {
				continue
			}
			c := capturedCall{Method: req.Method, ID: req.ID, Params: req.Params}
			h.mu.Lock()
			h.calls = append(h.calls, c)
			h.mu.Unlock()
			if req.ID == 0 {
				continue // 通知：无响应
			}
			handle(c, toClientW)
		}
	}()

	h.stop = func() {
		_ = toServerW.Close()
		_ = toClientW.Close()
		_ = toClientR.Close()
		_ = toServerR.Close()
		<-done
	}
	return h
}

// writeResult 向 w 写一条成功响应。
func writeResult(w io.Writer, id int, result string) {
	_ = writeJSONLine(w, rpcResponse{JSONRPC: "2.0", ID: id, Result: json.RawMessage(result)})
}

// writeCallError 向 w 写一条错误响应。
func writeCallError(w io.Writer, id, code int, msg string) {
	_ = writeJSONLine(w, rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg}})
}

// writeNotification 向 w 写一条通知（无 id）。
func writeNotification(w io.Writer, method string, params any) {
	_ = writeJSONLine(w, map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// TestStdioHandshakeAndToolCall 验证握手顺序、请求 id 单调递增、tools/list 解析、tools/call 参数与结果。
func TestStdioHandshakeAndToolCall(t *testing.T) {
	h := newScriptedHarness(t, func(c capturedCall, w io.Writer) {
		switch c.Method {
		case "initialize":
			writeResult(w, c.ID, `{"protocolVersion":"2024-11-05","capabilities":{"tools":{}}}`)
		case "tools/list":
			writeResult(w, c.ID, `{"tools":[{"name":"echo","description":"回显"}]}`)
		case "tools/call":
			writeResult(w, c.ID, `{"content":[{"type":"text","text":"hi 北京"}]}`)
		default:
			writeCallError(w, c.ID, -32601, "method not found")
		}
	})
	defer h.stop()

	ctx := context.Background()
	if _, err := h.client.initialize(ctx); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	listRes, err := h.client.listTools(ctx)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(listRes, &list); err != nil {
		t.Fatalf("解析 tools/list: %v", err)
	}
	if len(list.Tools) != 1 || list.Tools[0].Name != "echo" {
		t.Fatalf("tools/list 解析错误: %s", listRes)
	}
	callRes, err := h.client.callTool(ctx, "echo", json.RawMessage(`{"q":"北京"}`))
	if err != nil {
		t.Fatalf("tools/call: %v", err)
	}
	if !strings.Contains(string(callRes), "hi 北京") {
		t.Fatalf("tools/call 结果错误: %s", callRes)
	}

	calls := h.snapshot()
	wantMethods := []string{"initialize", "notifications/initialized", "tools/list", "tools/call"}
	if len(calls) != len(wantMethods) {
		t.Fatalf("请求条数 = %d, 期望 %d: %+v", len(calls), len(wantMethods), calls)
	}
	for i, m := range wantMethods {
		if calls[i].Method != m {
			t.Fatalf("请求[%d].Method = %q, 期望 %q", i, calls[i].Method, m)
		}
	}
	// 请求 id 单调递增（1,2,3）；通知无 id（0）。
	if calls[0].ID != 1 || calls[1].ID != 0 || calls[2].ID != 2 || calls[3].ID != 3 {
		t.Fatalf("请求 id 非单调递增 / 通知带 id: %+v", calls)
	}
	var initParams struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
	}
	if err := json.Unmarshal(calls[0].Params, &initParams); err != nil {
		t.Fatalf("解析 initialize 参数: %v", err)
	}
	if initParams.ProtocolVersion != "2024-11-05" || initParams.ClientInfo.Name == "" {
		t.Fatalf("initialize 参数错误: %s", calls[0].Params)
	}
	var callParams struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(calls[3].Params, &callParams); err != nil {
		t.Fatalf("解析 tools/call 参数: %v", err)
	}
	if callParams.Name != "echo" || !strings.Contains(string(callParams.Arguments), "北京") {
		t.Fatalf("tools/call 参数错误: %s", calls[3].Params)
	}
}

// TestStdioSkipsForeignFrames 验证读取时跳过通知与 id 不匹配的响应。
func TestStdioSkipsForeignFrames(t *testing.T) {
	h := newScriptedHarness(t, func(c capturedCall, w io.Writer) {
		writeNotification(w, "notifications/progress", map[string]any{"progress": 1})
		writeResult(w, c.ID+100, `{"tools":[{"name":"wrong"}]}`)
		writeResult(w, c.ID, `{"tools":[{"name":"only"}]}`)
	})
	defer h.stop()

	res, err := h.client.listTools(context.Background())
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	if !strings.Contains(string(res), "only") || strings.Contains(string(res), "wrong") {
		t.Fatalf("未正确跳过杂散帧: %s", res)
	}
}

// TestStdioErrorResponse 验证 JSON-RPC 错误响应转成 Go error。
func TestStdioErrorResponse(t *testing.T) {
	h := newScriptedHarness(t, func(c capturedCall, w io.Writer) {
		writeCallError(w, c.ID, -32602, "invalid params")
	})
	defer h.stop()

	res, err := h.client.callTool(context.Background(), "bad", json.RawMessage(`{}`))
	if err == nil {
		t.Fatalf("应返回错误，实际 res=%s", res)
	}
	if !strings.Contains(err.Error(), "-32602") || !strings.Contains(err.Error(), "invalid params") {
		t.Fatalf("错误信息未含 code/message: %v", err)
	}
}

// TestStdioEOF reader 立即 EOF 时应返回 EOF 错误。
func TestStdioEOF(t *testing.T) {
	c := &mcpClient{transport: newStdioTransportFromRW(strings.NewReader(""), io.Discard)}
	defer func() { _ = c.close() }()

	_, err := c.listTools(context.Background())
	if !errors.Is(err, io.EOF) {
		t.Fatalf("应返回 EOF，实际 %v", err)
	}
}

// TestStdioTimeout 读取阻塞时 ctx 超时应及时返回 DeadlineExceeded。
func TestStdioTimeout(t *testing.T) {
	pr, pw := io.Pipe()
	c := &mcpClient{transport: newStdioTransportFromRW(pr, io.Discard)}
	defer func() {
		_ = pw.Close()
		_ = pr.Close()
		_ = c.close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.listTools(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("应返回 DeadlineExceeded，实际 %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("超时未及时返回: %v", elapsed)
	}
}

// TestParseToolConfigStdio 验证 stdio 配置解析与 transport 判定（缺省仍按 url 判 http）。
func TestParseToolConfigStdio(t *testing.T) {
	cfg := parseToolConfig(`{"transport":"stdio","command":"npx","args":["-y","@modelcontextprotocol/server-filesystem"],"env":{"API_KEY":"x"},"cwd":"/tmp","tool":"read_file","arguments":{"path":"a.txt"}}`)
	if !isStdio(cfg) {
		t.Fatal("应识别为 stdio transport")
	}
	if cfg.Command != "npx" || len(cfg.Args) != 2 || cfg.Args[1] != "@modelcontextprotocol/server-filesystem" {
		t.Fatalf("command/args 解析错误: %+v", cfg)
	}
	if cfg.Env["API_KEY"] != "x" || cfg.Cwd != "/tmp" || cfg.Tool != "read_file" {
		t.Fatalf("env/cwd/tool 解析错误: %+v", cfg)
	}
	if string(cfg.Arguments) != `{"path":"a.txt"}` {
		t.Fatalf("arguments 解析错误: %s", cfg.Arguments)
	}
	// 缺省 transport 仍按 url 判 http（向后兼容）。
	if isStdio(parseToolConfig(`{"url":"https://example.internal/mcp"}`)) {
		t.Fatal("缺省配置不应判为 stdio")
	}
	if isStdio(parseToolConfig(``)) {
		t.Fatal("空配置不应判为 stdio")
	}
	if _, err := stdioCommand(ToolConfig{Transport: "stdio"}); err == nil {
		t.Fatal("缺少 command 应报错")
	}
}

// TestJSONLineFrames 验证帧读写原语：单行 JSON + 换行，读取时去空白。
func TestJSONLineFrames(t *testing.T) {
	var buf bytes.Buffer
	if err := writeJSONLine(&buf, map[string]any{"a": 1}); err != nil {
		t.Fatalf("writeJSONLine: %v", err)
	}
	if got := buf.String(); got != "{\"a\":1}\n" {
		t.Fatalf("帧写结果 = %q", got)
	}
	br := bufio.NewReader(strings.NewReader("{\"x\":true}\n  {\"y\":false}  \n"))
	l1, err := readJSONLine(br)
	if err != nil || string(l1) != `{"x":true}` {
		t.Fatalf("帧读[1] = %q, err=%v", l1, err)
	}
	l2, err := readJSONLine(br)
	if err != nil || string(l2) != `{"y":false}` {
		t.Fatalf("帧读[2] = %q, err=%v", l2, err)
	}
}
