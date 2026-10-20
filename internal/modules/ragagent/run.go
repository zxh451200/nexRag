package ragagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"nextrag--git/internal/ragllm"
)

const (
	defaultMaxRounds = 5                // 工具调用循环默认最大轮次
	toolResultLimit  = 4000             // 单次工具结果截断长度（rune）
	toolCallTimeout  = 30 * time.Second // 单次工具调用超时
	maxFuncNameLen   = 64               // OpenAI function 名长度上限
)

// errMaxRounds 表示达到最大工具调用轮次仍未取得最终答案（非致命，调用方据此提示）。
var errMaxRounds = errors.New("ragagent: 达到最大工具调用轮次")

// chatClient 抽象「带工具的对话」能力，便于测试注入（*ragllm.Client 即实现）。
type chatClient interface {
	ChatTools(ctx context.Context, msgs []ragllm.Message, tools []ragllm.Tool, opts ragllm.ChatOptions) (*ragllm.ToolChatResult, error)
}

// toolExecutor 执行一次按函数名定位的工具调用，返回结果文本。
type toolExecutor func(ctx context.Context, name, arguments string) (string, error)

// maxToolRounds 读取可选的轮次上限配置（NEXRAG_RAGAGENT_MAX_ROUNDS），默认 5。
func maxToolRounds() int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("NEXRAG_RAGAGENT_MAX_ROUNDS"))); err == nil && n > 0 {
		return n
	}
	return defaultMaxRounds
}

// buildMessages 组装初始对话：可选 system + 用户输入（缺省为通用试运行任务）。
func buildMessages(a *Agent, input string) []ragllm.Message {
	msgs := make([]ragllm.Message, 0, 2)
	system := strings.TrimSpace(a.SystemPrompt)
	if system == "" {
		var b strings.Builder
		if name := strings.TrimSpace(a.Name); name != "" {
			b.WriteString("你是 ")
			b.WriteString(name)
			b.WriteString("。")
		}
		if d := strings.TrimSpace(a.Description); d != "" {
			b.WriteString(d)
		}
		system = strings.TrimSpace(b.String())
	}
	if system != "" {
		msgs = append(msgs, ragllm.Message{Role: "system", Content: system})
	}
	prompt := strings.TrimSpace(input)
	if prompt == "" {
		prompt = "请根据你的职责，选择合适的工具完成任务，并给出最终答复。"
	}
	msgs = append(msgs, ragllm.Message{Role: "user", Content: prompt})
	return msgs
}

// toolParameters 是工具的通用入参 schema（宽松：允许任意附加字段）。
func toolParameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"body":{"type":"string","description":"工具入参或请求体（JSON 字符串）"}},"additionalProperties":true}`)
}

// buildToolDefs 把绑定的工具转成 OpenAI tools 定义，并返回函数名 -> 工具的反查表。
// 只暴露启用中的工具；函数名按 name 生成（非法字符替换、去重、限长），描述优先取 description。
func buildToolDefs(tools []Tool) ([]ragllm.Tool, map[string]*Tool) {
	defs := make([]ragllm.Tool, 0, len(tools))
	bindings := make(map[string]*Tool, len(tools))
	for i := range tools {
		t := &tools[i]
		if !t.Enabled {
			continue
		}
		name := uniqueFuncName(t.Name, bindings)
		desc := strings.TrimSpace(t.Description)
		if desc == "" {
			desc = t.Name
		}
		defs = append(defs, ragllm.NewTool(name, desc, toolParameters()))
		bindings[name] = t
	}
	return defs, bindings
}

// uniqueFuncName 生成不与已用名冲突的函数名。
func uniqueFuncName(raw string, used map[string]*Tool) string {
	base := sanitizeFuncName(raw)
	if base == "" {
		base = "tool"
	}
	name := base
	for i := 2; ; i++ {
		if _, ok := used[name]; !ok {
			return name
		}
		name = fmt.Sprintf("%s_%d", base, i)
	}
}

// sanitizeFuncName 把任意名称规整为合法的 OpenAI function 名。
func sanitizeFuncName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if len(out) > maxFuncNameLen {
		out = out[:maxFuncNameLen]
	}
	return out
}

// runToolLoop 执行「工具调用」循环：多轮对话直到模型给出最终答案或达到 maxRounds。
// 每轮把模型返回的 tool_calls 交给 exec 执行，并把结果以 tool 角色回灌。
func runToolLoop(ctx context.Context, client chatClient, msgs []ragllm.Message, tools []ragllm.Tool, maxRounds int, exec toolExecutor, opts ragllm.ChatOptions) (string, []AgentCall, error) {
	if maxRounds <= 0 {
		maxRounds = defaultMaxRounds
	}
	calls := make([]AgentCall, 0, 1)
	for round := 0; round < maxRounds; round++ {
		res, err := client.ChatTools(ctx, msgs, tools, opts)
		if err != nil {
			return "", calls, err
		}
		if len(res.ToolCalls) == 0 {
			return strings.TrimSpace(res.Content), calls, nil
		}
		msgs = append(msgs, ragllm.Message{Role: "assistant", Content: res.Content, ToolCalls: res.ToolCalls})
		for _, tc := range res.ToolCalls {
			call := AgentCall{Name: tc.Function.Name, Arguments: tc.Function.Arguments}
			result, execErr := exec(ctx, tc.Function.Name, tc.Function.Arguments)
			if execErr != nil {
				call.Error = execErr.Error()
				result = "工具执行失败: " + execErr.Error()
			} else {
				call.OK = true
			}
			call.Result = truncateStr(result, toolResultLimit)
			calls = append(calls, call)
			msgs = append(msgs, ragllm.Message{Role: "tool", ToolCallID: tc.ID, Content: call.Result})
		}
	}
	// 达到最大轮次：追加一轮不带工具的调用以逼出最终答复。
	finalMsgs := append(msgs, ragllm.Message{Role: "user", Content: "请基于以上工具结果直接给出最终答复，不要再调用工具。"})
	final, err := client.ChatTools(ctx, finalMsgs, nil, opts)
	if err != nil {
		return "", calls, errMaxRounds
	}
	return strings.TrimSpace(final.Content), calls, errMaxRounds
}

// newToolExecutor 生成工具执行器：按函数名反查绑定的工具，带逐次超时与失败兜底。
func newToolExecutor(bindings map[string]*Tool) toolExecutor {
	return func(ctx context.Context, name, arguments string) (string, error) {
		t, ok := bindings[name]
		if !ok {
			return "", fmt.Errorf("未知工具: %s", name)
		}
		cctx, cancel := context.WithTimeout(ctx, toolCallTimeout)
		defer cancel()
		return executeToolCall(cctx, t, arguments)
	}
}

// executeToolCall 执行单个工具的调用（复用现有 http / mcp 实现），结果已截断。
func executeToolCall(ctx context.Context, t *Tool, arguments string) (string, error) {
	if t == nil {
		return "", errors.New("工具不存在")
	}
	if !t.Enabled {
		return "", fmt.Errorf("工具已停用: %s", t.Name)
	}
	cfg := parseToolConfig(t.Config)
	switch t.Type {
	case ToolMCP:
		if cfg.Tool == "" {
			return "", errors.New("MCP 工具未配置 tool 名称（config.tool）")
		}
		c, err := newMCPClientForConfig(cfg)
		if err != nil {
			return "", err
		}
		defer func() { _ = c.close() }()
		if _, err := c.initialize(ctx); err != nil {
			return "", err
		}
		res, err := c.callTool(ctx, cfg.Tool, mergeToolArgs(arguments, cfg.Arguments))
		if err != nil {
			return "", err
		}
		return truncateStr(strings.TrimSpace(string(res)), toolResultLimit), nil
	case ToolHTTP:
		if body := httpBodyFromArgs(arguments); body != "" {
			cfg.Body = body
		}
		status, summary, err := doHTTP(ctx, cfg)
		if err != nil {
			return "", err
		}
		out := truncateStr(string(mustJSON(map[string]any{"status": status, "body": summary})), toolResultLimit)
		if status >= 400 {
			return out, fmt.Errorf("HTTP 状态 %d", status)
		}
		return out, nil
	default:
		return "", fmt.Errorf("未知工具类型: %s", t.Type)
	}
}

// mergeToolArgs 合并模型入参：优先取 arguments / body 字段，否则整体作为入参；空则回退配置默认值。
func mergeToolArgs(arguments string, fallback json.RawMessage) json.RawMessage {
	trimmed := strings.TrimSpace(arguments)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return fallback
	}
	var m map[string]any
	if json.Unmarshal([]byte(trimmed), &m) == nil {
		for _, key := range []string{"arguments", "body"} {
			v, ok := m[key]
			if !ok {
				continue
			}
			if s, ok := v.(string); ok {
				s = strings.TrimSpace(s)
				if json.Valid([]byte(s)) {
					return json.RawMessage(s)
				}
				if b, err := json.Marshal(s); err == nil {
					return b
				}
			}
			if b, err := json.Marshal(v); err == nil {
				return b
			}
		}
	}
	return json.RawMessage(trimmed)
}

// httpBodyFromArgs 从模型入参里取 HTTP 请求体：body 字段优先，否则整体对象；空则返回空串。
func httpBodyFromArgs(arguments string) string {
	trimmed := strings.TrimSpace(arguments)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return ""
	}
	var m map[string]any
	if json.Unmarshal([]byte(trimmed), &m) != nil {
		return trimmed
	}
	if s, ok := m["body"].(string); ok {
		return s
	}
	if len(m) == 0 {
		return ""
	}
	if b, err := json.Marshal(m); err == nil {
		return string(b)
	}
	return ""
}
