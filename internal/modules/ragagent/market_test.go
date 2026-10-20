package ragagent

import (
	"encoding/json"
	"errors"
	"testing"

	"nextrag--git/core/response"
)

// TestToolTemplatesKeysUnique 校验模板 key 与名称唯一、数量达标（安装按名称匹配，重名会互相覆盖）。
func TestToolTemplatesKeysUnique(t *testing.T) {
	keys := map[string]bool{}
	names := map[string]bool{}
	for _, tmpl := range toolTemplates() {
		if tmpl.Key == "" {
			t.Fatalf("模板 key 不能为空: %+v", tmpl)
		}
		if keys[tmpl.Key] {
			t.Fatalf("模板 key 重复: %q", tmpl.Key)
		}
		keys[tmpl.Key] = true
		if tmpl.Name == "" {
			t.Fatalf("模板名称不能为空: %q", tmpl.Key)
		}
		if names[tmpl.Name] {
			t.Fatalf("模板名称重复: %q", tmpl.Name)
		}
		names[tmpl.Name] = true
	}
	if len(keys) < 8 {
		t.Fatalf("内置模板至少 8 个，实际 %d", len(keys))
	}
}

// TestToolTemplatesConfigConformsToToolConfig 校验模板类型合法、config 是合法 JSON 且键落在 ToolConfig 约定内。
func TestToolTemplatesConfigConformsToToolConfig(t *testing.T) {
	allowed := map[string]bool{"url": true, "method": true, "headers": true, "body": true, "tool": true, "arguments": true}
	for _, tmpl := range toolTemplates() {
		if tmpl.Type != ToolHTTP && tmpl.Type != ToolMCP {
			t.Fatalf("模板 %q 类型非法: %q", tmpl.Key, tmpl.Type)
		}
		raw := templateConfigJSON(tmpl)
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatalf("模板 %q 的 config 不是合法 JSON: %v", tmpl.Key, err)
		}
		for k := range m {
			if !allowed[k] {
				t.Fatalf("模板 %q 的 config 含未知键 %q", tmpl.Key, k)
			}
		}
		// 直接复用既有解析函数，确认能被 ToolConfig 正常解析。
		if cfg := parseToolConfig(raw); cfg.URL == "" {
			t.Fatalf("模板 %q 的 config 缺少 url", tmpl.Key)
		}
	}
}

// TestResolveToolTemplate 已知 key 正常返回；未知 key 返回 400 业务错误。
func TestResolveToolTemplate(t *testing.T) {
	tmpl, err := resolveToolTemplate("http-get")
	if err != nil || tmpl.Key != "http-get" {
		t.Fatalf("已知 key 解析失败: %v %+v", err, tmpl)
	}

	_, err = resolveToolTemplate("no-such-template")
	if err == nil {
		t.Fatal("未知 key 应当报错")
	}
	var be *response.Error
	if !errors.As(err, &be) || be.Status != 400 {
		t.Fatalf("未知 key 应返回 400，实际 %v", err)
	}
}

// TestBuildToolFromTemplateIdempotent 纯函数层面验证按 key 生成的 Tool 幂等：
// 新建与「已存在再安装」得到的名称 / 类型 / 配置一致；重复安装不产生差异，且保留主键。
func TestBuildToolFromTemplateIdempotent(t *testing.T) {
	tmpl, ok := findToolTemplate("mcp-client")
	if !ok {
		t.Fatal("找不到模板 mcp-client")
	}
	want := templateConfigJSON(tmpl)

	fresh := buildToolFromTemplate(tmpl, nil)
	if fresh.Name != tmpl.Name || fresh.Type != tmpl.Type || fresh.Config != want {
		t.Fatalf("新建 Tool 字段不符合模板: %+v", fresh)
	}
	if !fresh.Enabled {
		t.Fatal("安装后的工具应默认启用")
	}

	existing := &Tool{Name: tmpl.Name, Type: tmpl.Type, Description: "旧描述", Config: "{}", Enabled: false}
	existing.ID = 123
	again := buildToolFromTemplate(tmpl, existing)
	if again.ID != 123 {
		t.Fatalf("幂等更新应保留主键，实际 %d", again.ID)
	}
	if again.Description != tmpl.Description || again.Config != want || !again.Enabled {
		t.Fatalf("幂等更新应刷新描述 / 配置并启用: %+v", again)
	}
	if again.CreatedAt != existing.CreatedAt {
		t.Fatal("幂等更新不应改动创建时间")
	}

	third := buildToolFromTemplate(tmpl, &again)
	if third.ID != again.ID || third.Config != again.Config || third.Name != again.Name || third.Type != again.Type {
		t.Fatalf("重复安装产生了差异: %+v", third)
	}
}
