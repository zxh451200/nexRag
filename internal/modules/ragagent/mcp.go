package ragagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// ToolConfig 是 http / mcp 工具的配置（config 列的解析目标）；字段皆可选。
// transport 省略 / 非 stdio 时按 url 走 HTTP（向后兼容）；transport="stdio" 走子进程。
type ToolConfig struct {
	Transport string            `json:"transport"` // "stdio" 走子进程；其它按 url 判 http
	URL       string            `json:"url"`       // http transport 的目标地址
	Method    string            `json:"method"`    // http：请求方法
	Headers   map[string]string `json:"headers"`   // http：附加请求头（stdio 忽略）
	Body      string            `json:"body"`      // http：请求体
	Command   string            `json:"command"`   // stdio：可执行文件（如 npx / node）
	Args      []string          `json:"args"`      // stdio：命令行参数（直传，不拼接 shell）
	Env       map[string]string `json:"env"`       // stdio：追加 / 覆盖的环境变量
	Cwd       string            `json:"cwd"`       // stdio：子进程工作目录
	Tool      string            `json:"tool"`      // MCP：试运行要调用的工具名（空则只做 tools/list）
	Arguments json.RawMessage   `json:"arguments"` // MCP：tools/call 参数
}

func parseToolConfig(s string) ToolConfig {
	var c ToolConfig
	if strings.TrimSpace(s) != "" {
		_ = json.Unmarshal([]byte(s), &c)
	}
	c.Transport = strings.TrimSpace(c.Transport)
	c.URL = strings.TrimSpace(c.URL)
	c.Method = strings.ToUpper(strings.TrimSpace(c.Method))
	c.Command = strings.TrimSpace(c.Command)
	c.Cwd = strings.TrimSpace(c.Cwd)
	return c
}

// isStdio 判断配置是否走 stdio transport（仅显式 transport=stdio 时启用）。
func isStdio(cfg ToolConfig) bool {
	return strings.EqualFold(strings.TrimSpace(cfg.Transport), "stdio")
}

// ---- JSON-RPC 2.0 消息 ----

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id,omitempty"` // 通知不带 id（ID=0 时省略）
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

// ---- 帧读写（换行分隔的 JSON-RPC）----

// writeJSONLine 把 v 编码成单行 JSON（末尾追加换行）写入 w。
// 这是 stdio transport 的「帧写」原语，独立可测。
func writeJSONLine(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}

// readJSONLine 读取一行并去掉首尾空白；行尾没有换行但仍有内容时按最后一行返回。
// 这是 stdio transport 的「帧读」原语，独立可测。
func readJSONLine(r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadBytes('\n')
	if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
		return trimmed, nil
	}
	return nil, err
}

// ---- transport 抽象 ----

// mcpTransport 抽象 MCP 的传输层：一次请求/响应往返、发送通知、结束清理。
// 便于在单测里注入内存读写器（newStdioTransportFromRW）而无需真起进程。
type mcpTransport interface {
	roundTrip(ctx context.Context, req rpcRequest) (json.RawMessage, error)
	notify(ctx context.Context, method string, params any) error
	close() error
}

// ---- HTTP transport ----

type httpTransport struct {
	url     string
	headers map[string]string
	http    *http.Client
}

func newHTTPTransport(url string, headers map[string]string) *httpTransport {
	return &httpTransport{url: url, headers: headers, http: &http.Client{Timeout: 20 * time.Second}}
}

func (t *httpTransport) roundTrip(ctx context.Context, req rpcRequest) (json.RawMessage, error) {
	if t.url == "" {
		return nil, badReq("MCP 工具缺少 url")
	}
	body, _ := json.Marshal(req)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range t.headers {
		httpReq.Header.Set(k, v)
	}
	resp, err := t.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("mcp: HTTP %d: %s", resp.StatusCode, truncateStr(strings.TrimSpace(string(raw)), 300))
	}
	return decodeRPCPayload(string(raw))
}

// notify 对 HTTP transport 是空操作：保持既有的「无状态 POST」行为。
func (t *httpTransport) notify(context.Context, string, any) error { return nil }

func (t *httpTransport) close() error { return nil }

// decodeRPCPayload 解析 JSON-RPC 响应负载，兼容 SSE（取最后一行 data:）。
func decodeRPCPayload(payload string) (json.RawMessage, error) {
	payload = strings.TrimSpace(payload)
	if strings.HasPrefix(payload, "event:") || strings.HasPrefix(payload, "data:") {
		for _, line := range strings.Split(payload, "\n") {
			if line = strings.TrimSpace(line); strings.HasPrefix(line, "data:") {
				payload = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			}
		}
	}
	var out rpcResponse
	if err := json.Unmarshal([]byte(payload), &out); err != nil {
		return nil, fmt.Errorf("mcp: 解析响应失败: %w", err)
	}
	if out.Error != nil {
		return nil, fmt.Errorf("mcp: %d %s", out.Error.Code, out.Error.Message)
	}
	return out.Result, nil
}

// ---- stdio transport ----

var errMCPClosed = errors.New("mcp stdio: 连接已关闭")

// stdioTransport 通过子进程的 stdin/stdout 进行「换行分隔的 JSON-RPC 2.0」通信。
//
// 安全说明：stdio transport 会在本机启动一个进程，属于「管理员配置」能力——
// 仅受信任的管理员可配置 command/args/env/cwd。命令与参数一律用 exec.Command
// 直传给子进程，绝不拼接 shell，避免命令注入。
type stdioTransport struct {
	cmd    *exec.Cmd // 注入 reader/writer 的测试场景下为 nil
	stdin  io.WriteCloser
	stdout *bufio.Reader
	mu     sync.Mutex
	closed bool
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// newStdioTransportFromRW 用给定读写器构造 transport（单测注入用，不启动任何进程）。
func newStdioTransportFromRW(r io.Reader, w io.Writer) *stdioTransport {
	// 尊重调用方传入的 io.WriteCloser（如 io.PipeWriter），否则包一层空 Close。
	stdin := io.WriteCloser(nopWriteCloser{w})
	if wc, ok := w.(io.WriteCloser); ok {
		stdin = wc
	}
	return &stdioTransport{stdin: stdin, stdout: bufio.NewReader(r)}
}

// newStdioTransportFromCmd 启动 cmd 子进程并接管其 stdin/stdout。
func newStdioTransportFromCmd(cmd *exec.Cmd) (*stdioTransport, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}
	return &stdioTransport{cmd: cmd, stdin: stdin, stdout: bufio.NewReader(stdout)}, nil
}

func (t *stdioTransport) roundTrip(ctx context.Context, req rpcRequest) (json.RawMessage, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, errMCPClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := writeJSONLine(t.stdin, req); err != nil {
		return nil, fmt.Errorf("mcp stdio: 写入请求失败: %w", err)
	}
	for {
		line, err := t.readLine(ctx)
		if err != nil {
			return nil, err
		}
		var out rpcResponse
		if json.Unmarshal(line, &out) != nil {
			continue // 非 JSON（如日志行）：跳过
		}
		if out.ID != req.ID {
			continue // 通知或其它请求的响应：跳过
		}
		if out.Error != nil {
			return nil, fmt.Errorf("mcp: %d %s", out.Error.Code, out.Error.Message)
		}
		return out.Result, nil
	}
}

// notify 发送一条通知（无 id、无响应）。
func (t *stdioTransport) notify(ctx context.Context, method string, params any) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return errMCPClosed
	}
	// rpcRequest.ID 为 0 时因 omitempty 被省略，即规范的「通知」。
	return writeJSONLine(t.stdin, rpcRequest{JSONRPC: "2.0", Method: method, Params: params})
}

// readLine 读一行，并在 ctx 结束时提前返回，避免阻塞读把调用方卡死。
func (t *stdioTransport) readLine(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		line []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := readJSONLine(t.stdout)
		ch <- result{line, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.line, r.err
	}
}

// close 结束会话：关闭 stdin，并对子进程 Kill + Wait 回收，避免僵尸进程。
func (t *stdioTransport) close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	t.closed = true
	if t.stdin != nil {
		_ = t.stdin.Close()
	}
	if t.cmd != nil && t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
		_ = t.cmd.Wait()
	}
	return nil
}

// ---- MCP 客户端（在 transport 之上做握手与调用）----

// mcpClient 是极简 MCP 客户端：initialize -> notifications/initialized -> tools/list / tools/call。
// 请求 id 单调递增。transport 可为 HTTP 或 stdio。
type mcpClient struct {
	transport mcpTransport
	nextID    int
}

// newMCPClientForConfig 按 ToolConfig 选择 transport 构造客户端：
//   - transport=stdio：启动子进程（本机进程，属管理员配置能力）；
//   - 其它（含缺省）：按 url 走 HTTP，保持向后兼容。
//
// 使用完必须调用 close()，否则 stdio 子进程不会结束。
func newMCPClientForConfig(cfg ToolConfig) (*mcpClient, error) {
	if isStdio(cfg) {
		cmd, err := stdioCommand(cfg)
		if err != nil {
			return nil, err
		}
		tr, err := newStdioTransportFromCmd(cmd)
		if err != nil {
			return nil, err
		}
		return &mcpClient{transport: tr}, nil
	}
	return &mcpClient{transport: newHTTPTransport(cfg.URL, cfg.Headers)}, nil
}

// stdioCommand 由配置构造子进程命令：参数直传，不做 shell 拼接。
func stdioCommand(cfg ToolConfig) (*exec.Cmd, error) {
	command := strings.TrimSpace(cfg.Command)
	if command == "" {
		return nil, badReq("MCP stdio 工具缺少 command")
	}
	cmd := exec.Command(command, cfg.Args...)
	if cfg.Cwd != "" {
		cmd.Dir = cfg.Cwd
	}
	if len(cfg.Env) > 0 {
		env := os.Environ()
		for k, v := range cfg.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	return cmd, nil
}

func (c *mcpClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.nextID++
	return c.transport.roundTrip(ctx, rpcRequest{JSONRPC: "2.0", ID: c.nextID, Method: method, Params: params})
}

func (c *mcpClient) initialize(ctx context.Context) (json.RawMessage, error) {
	res, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "nexrag-ragagent", "version": "1.0.0"},
	})
	if err != nil {
		return nil, err
	}
	// 按 MCP 规范，initialize 成功后必须发送 notifications/initialized 通知。
	if err := c.transport.notify(ctx, "notifications/initialized", nil); err != nil {
		return nil, err
	}
	return res, nil
}

func (c *mcpClient) listTools(ctx context.Context) (json.RawMessage, error) {
	return c.call(ctx, "tools/list", map[string]any{})
}

func (c *mcpClient) callTool(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	var a any
	if len(args) > 0 {
		_ = json.Unmarshal(args, &a)
	}
	return c.call(ctx, "tools/call", map[string]any{"name": name, "arguments": a})
}

// close 释放 transport（stdio 会结束子进程）。
func (c *mcpClient) close() error {
	if c == nil || c.transport == nil {
		return nil
	}
	return c.transport.close()
}

// runMCPDirect 在一个 MCP 会话内执行降级动作：配置了 tool 则 tools/call（用配置参数），
// 否则 tools/list；无论成功失败都关闭会话，避免 stdio 子进程残留。
func runMCPDirect(ctx context.Context, cfg ToolConfig) (json.RawMessage, error) {
	c, err := newMCPClientForConfig(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.close() }()
	if _, err := c.initialize(ctx); err != nil {
		return nil, err
	}
	if cfg.Tool != "" {
		return c.callTool(ctx, cfg.Tool, cfg.Arguments)
	}
	return c.listTools(ctx)
}
