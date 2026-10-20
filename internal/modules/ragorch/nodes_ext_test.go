package ragorch

import (
	"context"
	"strings"
	"testing"
)

// TestValidateAcceptsExtendedNodes 覆盖扩展节点类型（assign/code/iteration/tool/subflow/document-extractor）被 Validate 接受。
func TestValidateAcceptsExtendedNodes(t *testing.T) {
	g := &Graph{
		Nodes: []GraphNode{
			{ID: "s", Type: NodeStart},
			{ID: "a", Type: NodeAssign},
			{ID: "c", Type: NodeCode},
			{ID: "it", Type: NodeIteration},
			{ID: "tl", Type: NodeTool},
			{ID: "sf", Type: NodeSubflow},
			{ID: "de", Type: NodeDocExtract},
			{ID: "e", Type: NodeEnd},
		},
		Edges: []GraphEdge{{ID: "1", Source: "s", Target: "e"}},
	}
	if errs := g.Validate(); len(errs) != 0 {
		t.Fatalf("Validate 应通过，得到: %v", errs)
	}
}

func TestHandleAssign(t *testing.T) {
	n := &GraphNode{ID: "a", Type: NodeAssign, Data: map[string]any{
		"assignments": []any{
			map[string]any{"key": "greeting", "value": "你好 {{question}}"},
			map[string]any{"key": "city", "value": "{{input.city}}"},
		},
	}}
	out, err := handleAssign(context.Background(), &executor{}, n, nil, map[string]any{
		varQuestion: "北京",
		varInput:    map[string]any{"city": "上海"},
	})
	if err != nil {
		t.Fatalf("handleAssign: %v", err)
	}
	m := out.(map[string]any)
	if m["greeting"] != "你好 北京" || m["city"] != "上海" {
		t.Fatalf("assign 结果错误: %#v", m)
	}
	if _, ok := m["output"]; !ok {
		t.Fatalf("assign 应带 output 字段")
	}
}

func TestHandleCode(t *testing.T) {
	n := &GraphNode{ID: "c", Type: NodeCode, Data: map[string]any{
		"code": "{{ upper .question }}-{{ len .question }}-{{ replace .input.tag \"x\" \"y\" }}",
	}}
	out, err := handleCode(context.Background(), &executor{}, n, nil, map[string]any{
		varQuestion: "abc",
		varInput:    map[string]any{"tag": "x1x"},
	})
	if err != nil {
		t.Fatalf("handleCode: %v", err)
	}
	got := out.(map[string]any)["text"]
	if got != "ABC-3-y1y" {
		t.Fatalf("code 结果 = %q, want ABC-3-y1y", got)
	}
}

func TestHandleIteration(t *testing.T) {
	n := &GraphNode{ID: "it", Type: NodeIteration, Data: map[string]any{
		"input":    "{{input.list}}",
		"template": "#{{index}}:{{item}}",
	}}
	out, err := handleIteration(context.Background(), &executor{}, n, nil, map[string]any{
		varInput: map[string]any{"list": []any{"甲", "乙", "丙"}},
	})
	if err != nil {
		t.Fatalf("handleIteration: %v", err)
	}
	m := out.(map[string]any)
	if m["count"] != 3 {
		t.Fatalf("count = %v, want 3", m["count"])
	}
	if m["text"] != "#0:甲\n#1:乙\n#2:丙" {
		t.Fatalf("iteration text = %q", m["text"])
	}
}

func TestHandleDocExtractHTML(t *testing.T) {
	n := &GraphNode{ID: "de", Type: NodeDocExtract, Data: map[string]any{
		"content": "<p>你好&nbsp;<b>世界</b></p>",
		"format":  "html",
	}}
	out, err := handleDocExtract(context.Background(), &executor{}, n, nil, map[string]any{})
	if err != nil {
		t.Fatalf("handleDocExtract: %v", err)
	}
	got := out.(map[string]any)["text"].(string)
	if !strings.Contains(got, "你好") || !strings.Contains(got, "世界") || strings.Contains(got, "<") {
		t.Fatalf("html 抽取结果 = %q", got)
	}
}

func TestExecuteGraphWithExtendedNodes(t *testing.T) {
	g := &Graph{
		Nodes: []GraphNode{
			{ID: "s", Type: NodeStart},
			{ID: "a", Type: NodeAssign, Data: map[string]any{
				"assignments": map[string]any{"who": "{{question}}"},
			}},
			{ID: "c", Type: NodeCode, Data: map[string]any{
				"code": "{{ upper .question }}",
			}},
			{ID: "it", Type: NodeIteration, Data: map[string]any{
				"input":    "{{input.list}}",
				"template": "{{item}}",
			}},
			{ID: "de", Type: NodeDocExtract, Data: map[string]any{
				"content": "<i>文档正文</i>",
				"format":  "html",
			}},
			{ID: "ans", Type: NodeEnd, Data: map[string]any{
				"output": "Q={{question}} CODE={{c.output}} ITEMS={{it.count}} DOC={{de.output}} ASSIGN={{a.who}}",
			}},
		},
		Edges: []GraphEdge{
			{ID: "1", Source: "s", Target: "a"},
			{ID: "2", Source: "a", Target: "c"},
			{ID: "3", Source: "c", Target: "it"},
			{ID: "4", Source: "it", Target: "de"},
			{ID: "5", Source: "de", Target: "ans"},
		},
	}
	res := ExecuteGraph(context.Background(), ExecDeps{}, g, map[string]any{
		"question": "hello",
		"list":     []any{"x", "y"},
	}, nil, ExecOptions{})
	if res.Status != RunStatusSuccess {
		t.Fatalf("执行失败: %s", res.Error)
	}
	want := "Q=hello CODE=HELLO ITEMS=2 DOC=文档正文 ASSIGN=hello"
	if res.Answer != want {
		t.Fatalf("answer = %q, want %q", res.Answer, want)
	}
}
