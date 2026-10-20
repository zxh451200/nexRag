package ragagent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"nextrag--git/internal/ragllm"
)

// TestRunToolLoopDispatchesAndFeedsBack 用假 OpenAI 兼容服务验证：
// 第一轮返回 tool_calls -> 循环派发并执行工具 -> 以 tool 角色回灌 -> 第二轮返回最终答案。
func TestRunToolLoopDispatchesAndFeedsBack(t *testing.T) {
	var chatRounds int32
	var toolHits int32

	mux := http.NewServeMux()
	mux.HandleFunc("/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		round := atomic.AddInt32(&chatRounds, 1)
		var body struct {
			Messages []ragllm.Message `json:"messages"`
			Tools    []ragllm.Tool    `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("round %d: 解析请求失败: %v", round, err)
		}
		if len(body.Tools) == 0 {
			t.Errorf("round %d: 未把工具定义传给模型", round)
		}
		if round == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{
					"content": "",
					"tool_calls": []map[string]any{{
						"id":   "call_1",
						"type": "function",
						"function": map[string]any{
							"name":      "weather",
							"arguments": `{"body":"{\"city\":\"北京\"}"}`,
						},
					}},
				}}},
			})
			return
		}
		foundTool := false
		for _, m := range body.Messages {
			if m.Role == "tool" && m.ToolCallID == "call_1" && strings.Contains(m.Content, "晴") {
				foundTool = true
			}
		}
		if !foundTool {
			t.Errorf("round %d: 缺少回灌的 tool 消息: %+v", round, body.Messages)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": "北京晴，25 度"}}},
		})
	})
	mux.HandleFunc("/tool", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&toolHits, 1)
		_, _ = w.Write([]byte(`{"weather":"晴","temp":25}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := ragllm.New(ragllm.Config{BaseURL: srv.URL, Model: "fake"})
	tools := []Tool{{
		Name:        "weather",
		Type:        ToolHTTP,
		Description: "查询城市天气",
		Config:      `{"url":"` + srv.URL + `/tool","method":"POST"}`,
		Enabled:     true,
	}}
	defs, bindings := buildToolDefs(tools)
	if len(defs) != 1 || defs[0].Function.Name != "weather" {
		t.Fatalf("工具定义错误: %+v", defs)
	}

	answer, calls, err := runToolLoop(
		context.Background(), client,
		[]ragllm.Message{{Role: "user", Content: "北京天气如何"}},
		defs, 5, newToolExecutor(bindings), ragllm.ChatOptions{},
	)
	if err != nil {
		t.Fatalf("runToolLoop 返回错误: %v", err)
	}
	if answer != "北京晴，25 度" {
		t.Fatalf("最终答案 = %q", answer)
	}
	if got := atomic.LoadInt32(&toolHits); got != 1 {
		t.Fatalf("工具应被调用一次，实际 %d", got)
	}
	if len(calls) != 1 || calls[0].Name != "weather" || !calls[0].OK {
		t.Fatalf("调用记录错误: %+v", calls)
	}
	if !strings.Contains(calls[0].Result, "晴") {
		t.Fatalf("结果摘要错误: %q", calls[0].Result)
	}
	if atomic.LoadInt32(&chatRounds) < 2 {
		t.Fatalf("至少应有两轮对话，实际 %d", chatRounds)
	}
}

// TestBuildToolDefsEnabledOnly 验证仅暴露启用工具，且函数名去重 / 合法化。
func TestBuildToolDefsEnabledOnly(t *testing.T) {
	tools := []Tool{
		{Name: "天气服务", Type: ToolHTTP, Enabled: true},
		{Name: "天气服务", Type: ToolHTTP, Enabled: true},
		{Name: "disabled", Type: ToolHTTP, Enabled: false},
	}
	defs, bindings := buildToolDefs(tools)
	if len(defs) != 2 || len(bindings) != 2 {
		t.Fatalf("只应暴露 2 个启用工具: %+v", defs)
	}
	for _, d := range defs {
		name := d.Function.Name
		if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != "" {
			t.Fatalf("非法函数名: %q", name)
		}
	}
	if defs[0].Function.Name == defs[1].Function.Name {
		t.Fatalf("函数名应去重: %q", defs[0].Function.Name)
	}
}
