package ragorch

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"
	"text/template"
	"time"

	"nextrag--git/internal/modules/ragagent"
	"nextrag--git/internal/modules/ragdoc"
	"nextrag--git/pkg/idgen"
)

// 本文件实现扩展节点类型：assign / code / iteration / tool / subflow / document-extractor。
// 设计取舍：code 节点用受限模板脚本（标准库 text/template + 内置函数，无任何 I/O，天然沙箱），
// 而不是引入 goja——因为 goja 最新版会强制升级框架锁定的依赖（go 1.26 / golang.org/x/text 等），
// 违反「不改框架已有依赖版本」的硬约束（详见交付文档偏差说明）。

// handleAssign 写入命名变量：data.assignments 支持 [{key,value}] 或 {key:value}，值按变量池渲染。
// 结果统一放在本节点输出下，下游用 {{本节点id.key}} 引用。
func handleAssign(_ context.Context, _ *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	out := map[string]any{}
	switch a := n.Data["assignments"].(type) {
	case []any:
		for _, it := range a {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			key := strings.TrimSpace(str(m["key"]))
			if key == "" {
				continue
			}
			out[key] = renderTemplate(str(m["value"]), vars)
		}
	case map[string]any:
		for k, v := range a {
			if k = strings.TrimSpace(k); k != "" {
				out[k] = renderTemplate(str(v), vars)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("assign: 未配置 assignments")
	}
	out["output"] = copyMap(out)
	return out, nil
}

// codeFuncs 是 code 节点模板脚本可用的内置函数（纯函数，无副作用）。
func codeFuncs() template.FuncMap {
	return template.FuncMap{
		"upper":     strings.ToUpper,
		"lower":     strings.ToLower,
		"trim":      strings.TrimSpace,
		"contains":  strings.Contains,
		"hasPrefix": strings.HasPrefix,
		"hasSuffix": strings.HasSuffix,
		"replace":   func(s, old, nw string) string { return strings.ReplaceAll(s, old, nw) },
		"len":       func(v any) int { return len([]rune(str(v))) },
		"split":     func(s, sep string) []string { return strings.Split(s, sep) },
		"join":      func(sep string, xs []string) string { return strings.Join(xs, sep) },
		"substr": func(s string, start, count int) string {
			r := []rune(s)
			if start < 0 {
				start = 0
			}
			if start > len(r) {
				start = len(r)
			}
			end := start + count
			if count < 0 || end > len(r) {
				end = len(r)
			}
			return string(r[start:end])
		},
		"add": func(a, b float64) float64 { return a + b },
		"sub": func(a, b float64) float64 { return a - b },
		"mul": func(a, b float64) float64 { return a * b },
		"div": func(a, b float64) float64 {
			if b == 0 {
				return 0
			}
			return a / b
		},
		"json": func(v any) string { b, _ := json.Marshal(v); return string(b) },
		"default": func(def, v any) any {
			if str(v) != "" {
				return v
			}
			return def
		},
	}
}

// codeEnv 是 code 节点的脚本环境：question（快捷）、input（运行入参对象）、vars（整个变量池）。
func codeEnv(vars map[string]any) map[string]any {
	in, _ := vars[varInput].(map[string]any)
	if in == nil {
		in = map[string]any{}
	}
	return map[string]any{"question": str(vars[varQuestion]), "input": in, "vars": vars}
}

// handleCode 执行受限模板脚本：字段 code/script，环境 question/input/vars + 内置函数。
func handleCode(_ context.Context, _ *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	script := strings.TrimSpace(str(n.Data["code"]))
	if script == "" {
		script = strings.TrimSpace(str(n.Data["script"]))
	}
	if script == "" {
		return nil, fmt.Errorf("code: 未配置 code")
	}
	tpl, err := template.New("code").Option("missingkey=zero").Funcs(codeFuncs()).Parse(script)
	if err != nil {
		return nil, fmt.Errorf("code: 脚本解析失败: %w", err)
	}
	var sb strings.Builder
	if err := tpl.Execute(&sb, codeEnv(vars)); err != nil {
		return nil, fmt.Errorf("code: 脚本执行失败: %w", err)
	}
	text := strings.TrimSpace(sb.String())
	return map[string]any{"text": text, "result": text, "output": text}, nil
}

// iterationItems 解析待迭代元素：数组直接使用；否则渲染模板后按 JSON 数组 / 换行 / 逗号切分。
func iterationItems(data map[string]any, vars map[string]any) []any {
	if arr, ok := data["input"].([]any); ok {
		return arr
	}
	if arr, ok := data["items"].([]any); ok {
		return arr
	}
	tpl := str(data["input"])
	if strings.TrimSpace(tpl) == "" {
		tpl = str(data["items"])
	}
	rendered := strings.TrimSpace(renderTemplate(tpl, vars))
	if rendered == "" {
		return nil
	}
	var arr []any
	if json.Unmarshal([]byte(rendered), &arr) == nil {
		return arr
	}
	var out []any
	for _, s := range strings.FieldsFunc(rendered, func(r rune) bool { return r == '\n' || r == ',' }) {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// handleIteration 遍历数组：每个元素用 template 渲染（可用 {{item}}/{{index}}），
// 或配置 workflowId 时对每个元素执行一次子流程。输出 items[] 与合并文本。
func handleIteration(ctx context.Context, e *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	items := iterationItems(n.Data, vars)
	wfID := strings.TrimSpace(str(n.Data["workflowId"]))
	tpl := dataTemplate(n.Data, "template", "output")
	if wfID == "" && strings.TrimSpace(tpl) == "" {
		tpl = "{{item}}"
	}
	out := make([]any, 0, len(items))
	var sb strings.Builder
	for i, it := range items {
		scope := copyMap(vars)
		scope["item"] = it
		scope["index"] = i
		var text string
		if wfID != "" {
			inputs := map[string]any{"item": it, "index": i}
			if m, ok := n.Data["inputs"].(map[string]any); ok {
				for k, v := range m {
					inputs[k] = renderTemplate(str(v), scope)
				}
			}
			ans, err := runSubflow(ctx, e, wfID, inputs)
			if err != nil {
				return nil, err
			}
			text = ans
		} else {
			text = renderTemplate(tpl, scope)
		}
		out = append(out, map[string]any{"index": i, "item": it, "text": text})
		sb.WriteString(text)
		sb.WriteString("\n")
	}
	text := strings.TrimRight(sb.String(), "\n")
	return map[string]any{"items": out, "count": len(out), "text": text, "output": text}, nil
}

// handleTool 调用一个已注册工具（HTTP 或 MCP）：字段 toolId、arguments(模板) 或 args(对象)。
func handleTool(ctx context.Context, e *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	idText := strings.TrimSpace(str(n.Data["toolId"]))
	if idText == "" {
		return nil, fmt.Errorf("tool: 未配置 toolId")
	}
	argsText := ""
	if a, ok := n.Data["args"].(map[string]any); ok && len(a) > 0 {
		m := map[string]any{}
		for k, v := range a {
			m[k] = renderTemplate(str(v), vars)
		}
		if b, err := json.Marshal(m); err == nil {
			argsText = string(b)
		}
	} else {
		argsText = strings.TrimSpace(renderTemplate(str(n.Data["arguments"]), vars))
	}
	res, err := ragagent.NewService(e.deps.DB).CallTool(ctx, idText, argsText)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res, "text": res, "output": res}, nil
}

// subflowDepthKey 记录子流程递归层级，避免自引用导致无限递归。
type subflowDepthKey struct{}

const maxSubflowDepth = 5

func subflowDepth(ctx context.Context) int {
	if v, ok := ctx.Value(subflowDepthKey{}).(int); ok {
		return v
	}
	return 0
}

// runSubflow 加载指定工作流并作为子流程执行，返回其最终答案。
func runSubflow(ctx context.Context, e *executor, idText string, inputs map[string]any) (string, error) {
	id, err := idgen.Parse(idText)
	if err != nil || id == 0 {
		return "", fmt.Errorf("subflow: workflowId 非法: %s", idText)
	}
	depth := subflowDepth(ctx)
	if depth >= maxSubflowDepth {
		return "", fmt.Errorf("subflow: 递归层级超过 %d", maxSubflowDepth)
	}
	var wf Workflow
	if err := e.deps.DB.WithContext(ctx).First(&wf, "id = ?", int64(id)).Error; err != nil {
		return "", fmt.Errorf("subflow: 工作流不存在或不可见: %w", err)
	}
	g, err := parseGraph(wf.Graph)
	if err != nil {
		return "", err
	}
	sys := map[string]any{"workflowId": id.String(), "workflowName": wf.Name, "now": time.Now().Format(time.RFC3339)}
	sctx := context.WithValue(ctx, subflowDepthKey{}, depth+1)
	res := ExecuteGraph(sctx, e.deps, g, inputs, sys, ExecOptions{})
	if res.Status != RunStatusSuccess {
		return "", fmt.Errorf("subflow: 子流程执行失败: %s", res.Error)
	}
	return res.Answer, nil
}

// handleSubflow 运行另一个工作流作为子流程：字段 workflowId、inputs(对象，值按变量池渲染)。
func handleSubflow(ctx context.Context, e *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	wfID := strings.TrimSpace(str(n.Data["workflowId"]))
	if wfID == "" {
		return nil, fmt.Errorf("subflow: 未配置 workflowId")
	}
	inputs := map[string]any{}
	if m, ok := n.Data["inputs"].(map[string]any); ok {
		for k, v := range m {
			inputs[k] = renderTemplate(str(v), vars)
		}
	}
	if _, ok := inputs["question"]; !ok {
		if q := renderTemplate(str(n.Data["question"]), vars); strings.TrimSpace(q) != "" {
			inputs["question"] = q
		} else if q := str(vars[varQuestion]); strings.TrimSpace(q) != "" {
			inputs["question"] = q
		}
	}
	ans, err := runSubflow(ctx, e, wfID, inputs)
	if err != nil {
		return nil, err
	}
	return map[string]any{"answer": ans, "text": ans, "output": ans}, nil
}

// htmlTagRe 用于 document-extractor 的 html 去标签。
var htmlTagRe = regexp.MustCompile("<[^>]*>")

func stripHTML(s string) string {
	return strings.TrimSpace(html.UnescapeString(htmlTagRe.ReplaceAllString(s, " ")))
}

// handleDocExtract 抽取文本：字段 content/input/text（内联内容，format=html 时去标签），
// 或 documentId（取该文档的分块文本）。
func handleDocExtract(ctx context.Context, e *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	content := renderTemplate(dataTemplate(n.Data, "content", "input", "text"), vars)
	if strings.TrimSpace(content) == "" {
		if docID := strings.TrimSpace(renderTemplate(str(n.Data["documentId"]), vars)); docID != "" {
			text, err := extractDocText(ctx, e, docID)
			if err != nil {
				return nil, err
			}
			content = text
		}
	}
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("document-extractor: 需要 content 或 documentId")
	}
	if strings.EqualFold(strings.TrimSpace(str(n.Data["format"])), "html") {
		content = stripHTML(content)
	}
	content = strings.TrimSpace(content)
	return map[string]any{"text": content, "length": len([]rune(content)), "output": content}, nil
}

// extractDocText 取一个文档的已解析分块文本（经 ragdoc 服务，按租户/库权限校验）。
func extractDocText(ctx context.Context, e *executor, docID string) (string, error) {
	id, err := idgen.Parse(docID)
	if err != nil || id == 0 {
		return "", fmt.Errorf("document-extractor: documentId 非法: %s", docID)
	}
	chunks, err := ragdoc.NewService(e.deps.DB).ListChunks(ctx, id)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, c := range chunks {
		sb.WriteString(c.Content)
		sb.WriteString("\n")
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}
