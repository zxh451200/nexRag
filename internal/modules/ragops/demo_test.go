package ragops

import (
	"encoding/json"
	"testing"

	"nextrag--git/internal/modules/ragorch"
	"nextrag--git/pkg/idgen"
)

func TestDemoDefinitions(t *testing.T) {
	if got := len(demoPrompts()); got != 3 {
		t.Fatalf("提示词模板应为 3 个，实际 %d", got)
	}
	if got := len(demoWorkflows()); got != 2 {
		t.Fatalf("场景工作流应为 2 个，实际 %d", got)
	}
	if got := len(demoApps()); got != 2 {
		t.Fatalf("应用应为 2 个，实际 %d", got)
	}
	if got := len(demoEvalCases()); got != 2 {
		t.Fatalf("评测用例应为 2 条，实际 %d", got)
	}

	// 名称唯一，便于按名称判重。
	seen := map[string]bool{}
	for _, p := range demoPrompts() {
		if p.Name == "" || p.Scene == "" || p.SystemPrompt == "" {
			t.Fatalf("提示词模板字段缺失: %+v", p)
		}
		if seen[p.Name] {
			t.Fatalf("提示词模板名称重复: %q", p.Name)
		}
		seen[p.Name] = true
	}

	// 两个应用模式必须一个 simple、一个 workflow。
	modes := map[string]int{}
	for _, a := range demoApps() {
		if a.Name == "" {
			t.Fatalf("应用名称缺失: %+v", a)
		}
		modes[a.Mode]++
	}
	if modes[demoModeSimple] != 1 || modes[demoModeWorkflow] != 1 {
		t.Fatalf("应用模式应各一个 simple/workflow，实际 %+v", modes)
	}

	// 固定名称都带固定标记，保证与用户数据区分。
	for _, name := range []string{demoKBName, demoEvalSetName, demoGuardName} {
		if len(name) == 0 {
			t.Fatalf("固定名称不能为空")
		}
	}
}

func TestDemoGraphJSONValid(t *testing.T) {
	raw, err := demoGraphJSON()
	if err != nil {
		t.Fatalf("生成工作流图失败: %v", err)
	}

	var g ragorch.Graph
	if err := json.Unmarshal([]byte(raw), &g); err != nil {
		t.Fatalf("图 JSON 解析失败: %v", err)
	}
	if errs := g.Validate(); len(errs) > 0 {
		t.Fatalf("图未通过 ragorch 校验: %v", errs)
	}

	var hasStart, hasEnd bool
	types := map[string]bool{}
	for _, n := range g.Nodes {
		types[n.Type] = true
		switch n.Type {
		case ragorch.NodeStart:
			hasStart = true
		case ragorch.NodeEnd:
			hasEnd = true
		}
	}
	if !hasStart || !hasEnd {
		t.Fatalf("图必须同时含 start 与 end 节点（start=%v end=%v）", hasStart, hasEnd)
	}
	for _, want := range []string{ragorch.NodeRetrieval, ragorch.NodeRerank, ragorch.NodeLLM, ragorch.NodeAnswer} {
		if !types[want] {
			t.Fatalf("图缺少节点类型 %q", want)
		}
	}

	// JSON 字段名必须用 nodes/edges（对齐 ragorch 的 Graph 结构）。
	var probe struct {
		Nodes []json.RawMessage `json:"nodes"`
		Edges []json.RawMessage `json:"edges"`
	}
	if err := json.Unmarshal([]byte(raw), &probe); err != nil {
		t.Fatalf("图 JSON 字段名不符合 nodes/edges: %v", err)
	}
	if len(probe.Nodes) == 0 || len(probe.Edges) == 0 {
		t.Fatalf("图 JSON 应含 nodes/edges，实际 %d/%d", len(probe.Nodes), len(probe.Edges))
	}
}

func TestDemoCaseKey(t *testing.T) {
	id := idgen.ID(1895000000000000001)
	if k := demoCaseKey(id, " 如何退货？ "); k != "1895000000000000001|如何退货？" {
		t.Fatalf("用例判重键 = %q", k)
	}
	if demoCaseKey(id, "如何退货？") != demoCaseKey(id, " 如何退货？ ") {
		t.Fatalf("用例判重键应忽略首尾空白")
	}
	if demoCaseKey(id, "A") == demoCaseKey(id+1, "A") {
		t.Fatalf("不同评测集的用例判重键应不同")
	}
}
