package ragorch

import (
	"context"
	"encoding/json"
	"testing"
)

func TestParseGraphEmptyAndInvalid(t *testing.T) {
	g, err := parseGraph("   ")
	if err != nil {
		t.Fatalf("空串应当解析成空图，却报错: %v", err)
	}
	if len(g.Nodes) != 0 || len(g.Edges) != 0 {
		t.Fatalf("空图应当没有节点和边")
	}
	if errs := g.Validate(); len(errs) == 0 {
		t.Fatalf("空图校验应当失败")
	}
	if _, err := parseGraph("{not json}"); err == nil {
		t.Fatalf("非法 JSON 应当解析报错")
	}
}

func TestGraphValidate(t *testing.T) {
	cases := []struct {
		name  string
		graph string
		want  string
	}{
		{
			name:  "缺少 end",
			graph: `{"nodes":[{"id":"s","type":"start"}],"edges":[]}`,
			want:  "缺少 end 节点",
		},
		{
			name:  "节点 id 重复",
			graph: `{"nodes":[{"id":"s","type":"start"},{"id":"s","type":"end"}],"edges":[]}`,
			want:  "节点 id 重复",
		},
		{
			name:  "不支持的节点类型",
			graph: `{"nodes":[{"id":"s","type":"start"},{"id":"x","type":"unknown"},{"id":"e","type":"end"}],"edges":[]}`,
			want:  "类型不支持",
		},
		{
			name:  "自环",
			graph: `{"nodes":[{"id":"s","type":"start"},{"id":"e","type":"end"}],"edges":[{"id":"a","source":"s","target":"s"}]}`,
			want:  "不能自环",
		},
		{
			name:  "游离边",
			graph: `{"nodes":[{"id":"s","type":"start"},{"id":"e","type":"end"}],"edges":[{"id":"a","source":"s","target":"ghost"}]}`,
			want:  "target 不存在",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, err := parseGraph(tc.graph)
			if err != nil {
				t.Fatalf("解析失败: %v", err)
			}
			errs := g.Validate()
			if len(errs) == 0 {
				t.Fatalf("期望校验失败")
			}
			joined := ""
			for _, e := range errs {
				joined += e + ";"
			}
			if !contains(joined, tc.want) {
				t.Fatalf("期望错误含 %q，实际: %s", tc.want, joined)
			}
		})
	}
}

func TestGraphTopoDetectsCycle(t *testing.T) {
	g, err := parseGraph(`{"nodes":[{"id":"s","type":"start"},{"id":"a","type":"template"},{"id":"b","type":"template"},{"id":"e","type":"end"}],"edges":[{"id":"1","source":"s","target":"a"},{"id":"2","source":"a","target":"b"},{"id":"3","source":"b","target":"a"},{"id":"4","source":"b","target":"e"}]}`)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if _, err := g.topo(); err == nil {
		t.Fatalf("应当检出环")
	}
	errs := g.Validate()
	if len(errs) == 0 || !contains(join(errs), "环") {
		t.Fatalf("Validate 应当报环，实际: %v", errs)
	}
}

func TestRenderTemplateAndResolveRef(t *testing.T) {
	vars := map[string]any{
		"question": "世界",
		"input":    map[string]any{"name": "小明", "n": json.Number("7")},
		"tpl1":     map[string]any{"text": "内层"},
	}
	if got := renderTemplate("你好 {{question}}，{{input.name}} #{{input.n}}", vars); got != "你好 世界，小明 #7" {
		t.Fatalf("模板渲染不符: %q", got)
	}
	if got := renderTemplate("{{tpl1.text}}!", vars); got != "内层!" {
		t.Fatalf("嵌套引用不符: %q", got)
	}
	if got := renderTemplate("无引用", vars); got != "无引用" {
		t.Fatalf("无引用应原样返回: %q", got)
	}
	if got := renderTemplate("{{missing}}|", vars); got != "|" {
		t.Fatalf("缺失引用应渲染为空: %q", got)
	}
	if resolveRef("input.name", vars) != "小明" {
		t.Fatalf("resolveRef 嵌套取值失败")
	}
	if resolveRef("input.absent", vars) != nil {
		t.Fatalf("缺失路径应返回 nil")
	}
	if stringify(nil) != "" || stringify(json.Number("3")) != "3" || stringify(true) != "true" {
		t.Fatalf("stringify 基础类型转换不符")
	}
}

func TestConditionAndHelpers(t *testing.T) {
	if !valueEqual(" 3 ", "3") {
		t.Fatalf("数值等价比较应相等")
	}
	if valueEqual("abc", "ABD") {
		t.Fatalf("不同字符串不应相等")
	}
	ok, err := compareValues("10", "gt", "9")
	if err != nil || !ok {
		t.Fatalf("数值比较 gt 不符: %v %v", ok, err)
	}
	if ok, _ := compareValues("hello world", "contains", "world"); !ok {
		t.Fatalf("contains 判断失败")
	}
	if _, err := compareValues("a", "bogus", "b"); err == nil {
		t.Fatalf("未知运算符应当报错")
	}
	if !condResult(map[string]any{"result": true}) || condResult(map[string]any{"result": false}) {
		t.Fatalf("condResult 解析失败")
	}
	if classifierResult(map[string]any{"class": "退款"}) != "退款" {
		t.Fatalf("classifierResult 解析失败")
	}
	if len(splitLines(" a \n\n b \n")) != 2 {
		t.Fatalf("splitLines 去空行失败")
	}
}

func TestExecuteGraphLinear(t *testing.T) {
	g := &Graph{
		Nodes: []GraphNode{
			{ID: "s", Type: NodeStart},
			{ID: "tpl", Type: NodeTemplate, Data: map[string]any{"template": "你好 {{question}}/{{input.name}}"}},
			{ID: "ans", Type: NodeAnswer, Data: map[string]any{"answer": "{{tpl.text}}!"}},
			{ID: "e", Type: NodeEnd, Data: map[string]any{"output": "{{ans.answer}}"}},
		},
		Edges: []GraphEdge{
			{ID: "1", Source: "s", Target: "tpl"},
			{ID: "2", Source: "tpl", Target: "ans"},
			{ID: "3", Source: "ans", Target: "e"},
		},
	}
	res := ExecuteGraph(context.Background(), ExecDeps{}, g,
		map[string]any{"question": "Q", "name": "N"}, nil, ExecOptions{})
	if res.Status != RunStatusSuccess {
		t.Fatalf("期望成功，实际 %s err=%s", res.Status, res.Error)
	}
	if res.Answer != "你好 Q/N!" {
		t.Fatalf("最终答案不符: %q", res.Answer)
	}
	if len(res.Nodes) != 4 {
		t.Fatalf("节点记录应为 4，实际 %d", len(res.Nodes))
	}
	for _, n := range res.Nodes {
		if n.Status != NodeRunSuccess {
			t.Fatalf("节点 %s 状态应为 success，实际 %s", n.NodeID, n.Status)
		}
	}
}

func TestExecuteGraphBranch(t *testing.T) {
	build := func() *Graph {
		return &Graph{
			Nodes: []GraphNode{
				{ID: "s", Type: NodeStart},
				{ID: "cond", Type: NodeCondition, Data: map[string]any{"left": "{{question}}", "op": "contains", "right": "hello"}},
				{ID: "yes", Type: NodeAnswer, Data: map[string]any{"answer": "TRUE {{question}}"}},
				{ID: "no", Type: NodeAnswer, Data: map[string]any{"answer": "FALSE"}},
				{ID: "e", Type: NodeEnd, Data: map[string]any{"output": "{{yes.answer}}{{no.answer}}"}},
			},
			Edges: []GraphEdge{
				{ID: "1", Source: "s", Target: "cond"},
				{ID: "2", Source: "cond", Target: "yes", SourceHandle: "true"},
				{ID: "3", Source: "cond", Target: "no", SourceHandle: "false"},
				{ID: "4", Source: "yes", Target: "e"},
				{ID: "5", Source: "no", Target: "e"},
			},
		}
	}
	statusOf := func(res *ExecResult, id string) string {
		for _, n := range res.Nodes {
			if n.NodeID == id {
				return n.Status
			}
		}
		return "missing"
	}

	hit := ExecuteGraph(context.Background(), ExecDeps{}, build(),
		map[string]any{"question": "hello world"}, nil, ExecOptions{})
	if hit.Status != RunStatusSuccess {
		t.Fatalf("命中分支期望成功，实际 %s err=%s", hit.Status, hit.Error)
	}
	if statusOf(hit, "yes") != NodeRunSuccess || statusOf(hit, "no") != NodeRunSkipped {
		t.Fatalf("true 分支状态不符: yes=%s no=%s", statusOf(hit, "yes"), statusOf(hit, "no"))
	}
	if hit.Answer != "TRUE hello world" {
		t.Fatalf("命中分支答案不符: %q", hit.Answer)
	}

	miss := ExecuteGraph(context.Background(), ExecDeps{}, build(),
		map[string]any{"question": "bye"}, nil, ExecOptions{})
	if statusOf(miss, "no") != NodeRunSuccess || statusOf(miss, "yes") != NodeRunSkipped {
		t.Fatalf("false 分支状态不符: yes=%s no=%s", statusOf(miss, "yes"), statusOf(miss, "no"))
	}
	if miss.Answer != "FALSE" {
		t.Fatalf("未命中分支答案不符: %q", miss.Answer)
	}
}

func TestExecuteGraphInvalidRejected(t *testing.T) {
	g, err := parseGraph(`{"nodes":[{"id":"s","type":"start"}],"edges":[]}`)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	res := ExecuteGraph(context.Background(), ExecDeps{}, g, nil, nil, ExecOptions{})
	if res.Status != RunStatusFailed || res.Error == "" {
		t.Fatalf("非法图应当直接失败，实际 %s %q", res.Status, res.Error)
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func join(errs []string) string {
	out := ""
	for _, e := range errs {
		out += e + ";"
	}
	return out
}
