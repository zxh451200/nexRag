package ragorch

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// 节点类型常量。
const (
	NodeStart      = "start"
	NodeEnd        = "end"
	NodeLLM        = "llm"
	NodeRetrieval  = "knowledge-retrieval"
	NodeRerank     = "rerank"
	NodeClassifier = "question-classifier"
	NodeCondition  = "condition"
	NodeTemplate   = "template"
	NodeHTTP       = "http-request"
	NodeAggregator = "variable-aggregator"
	NodeAnswer     = "answer"
	NodeAssign     = "assign"
	NodeCode       = "code"
	NodeIteration  = "iteration"
	NodeTool       = "tool"
	NodeSubflow    = "subflow"
	NodeDocExtract = "document-extractor"
)

// nodeTypes 是所有受支持的节点类型。
var nodeTypes = map[string]bool{
	NodeStart: true, NodeEnd: true, NodeLLM: true, NodeRetrieval: true, NodeRerank: true,
	NodeClassifier: true, NodeCondition: true, NodeTemplate: true, NodeHTTP: true,
	NodeAggregator: true, NodeAnswer: true,
	NodeAssign: true, NodeCode: true, NodeIteration: true, NodeTool: true, NodeSubflow: true, NodeDocExtract: true,
}

// 变量池里的固定键。
const (
	varQuestion = "question" // 运行入参 question 的快捷引用 {{question}}
	varInput    = "input"    // 运行入参整体 {{input.xxx}}
	varSys      = "sys"      // 系统变量 {{sys.workflowId}} / {{sys.workflowName}} / {{sys.now}}
)

// 变量引用语法（写在节点 data 的模板字符串里，渲染时用简单字符串替换）：
//
//	{{question}}        运行入参里的 question（等价 RunForm.inputs["question"]）
//	{{input.xxx}}       运行入参里的其它字段
//	{{nodeId.output}}   某个节点的输出（节点输出对象里的 output 字段）
//	{{nodeId.text}}     某个节点输出的其它字段（如 llm 的 text、retrieval 的 chunks）
//	{{sys.workflowId}}  系统变量（workflowId / workflowName / now）
//
// 点分路径逐层取值；取不到时替换为空串；非字符串值取 JSON 文本。
// 节点输出统一是对象，且都带一个 output 字段，因此 {{nodeId.output}} 始终可用。

// Graph 是一张 DAG 工作流的定义，也是画布保存的 graph JSON 结构。
type Graph struct {
	Nodes []GraphNode "json:\"nodes\""
	Edges []GraphEdge "json:\"edges\""
}

// GraphNode 是一个节点；Data 是各类型节点的配置，Position 是画布坐标（执行时忽略）。
type GraphNode struct {
	ID       string          "json:\"id\""
	Type     string          "json:\"type\""
	Data     map[string]any  "json:\"data\""
	Position json.RawMessage "json:\"position,omitempty\""
}

// GraphEdge 是一条有向边；SourceHandle 用于分支（condition 的 true/false、classifier 的类别名）。
type GraphEdge struct {
	ID           string "json:\"id\""
	Source       string "json:\"source\""
	Target       string "json:\"target\""
	SourceHandle string "json:\"sourceHandle,omitempty\""
}

// parseGraph 解析 graph JSON 文本；空串视为空图。数字用 json.Number，避免精度丢失。
func parseGraph(text string) (*Graph, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return &Graph{}, nil
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var g Graph
	if err := dec.Decode(&g); err != nil {
		return nil, fmt.Errorf("graph JSON 解析失败: %w", err)
	}
	return &g, nil
}

// Validate 校验图：节点 id 唯一、edge 两端存在、必须有 start/end、无环；返回全部错误（空 = 通过）。
func (g *Graph) Validate() []string {
	if g == nil || len(g.Nodes) == 0 {
		return []string{"图没有任何节点"}
	}
	var errs []string
	ids := map[string]bool{}
	starts, ends := 0, 0
	for i, n := range g.Nodes {
		if strings.TrimSpace(n.ID) == "" {
			errs = append(errs, fmt.Sprintf("第 %d 个节点缺少 id", i+1))
			continue
		}
		if ids[n.ID] {
			errs = append(errs, "节点 id 重复: "+n.ID)
		}
		ids[n.ID] = true
		if !nodeTypes[n.Type] {
			errs = append(errs, fmt.Sprintf("节点 %s 的类型不支持: %s", n.ID, n.Type))
		}
		switch n.Type {
		case NodeStart:
			starts++
		case NodeEnd:
			ends++
		}
	}
	if starts == 0 {
		errs = append(errs, "缺少 start 节点")
	}
	if ends == 0 {
		errs = append(errs, "缺少 end 节点")
	}
	for i, ed := range g.Edges {
		if !ids[ed.Source] {
			errs = append(errs, fmt.Sprintf("第 %d 条边的 source 不存在: %s", i+1, ed.Source))
		}
		if !ids[ed.Target] {
			errs = append(errs, fmt.Sprintf("第 %d 条边的 target 不存在: %s", i+1, ed.Target))
		}
		if ed.Source != "" && ed.Source == ed.Target {
			errs = append(errs, fmt.Sprintf("第 %d 条边不能自环: %s", i+1, ed.Source))
		}
	}
	if len(errs) == 0 {
		if _, err := g.topo(); err != nil {
			errs = append(errs, err.Error())
		}
	}
	return errs
}

// topo 返回拓扑排序（Kahn 算法）；存在环时报错。
func (g *Graph) topo() ([]string, error) {
	indeg := map[string]int{}
	for _, n := range g.Nodes {
		indeg[n.ID] = 0
	}
	adj := map[string][]string{}
	for _, ed := range g.Edges {
		if _, ok := indeg[ed.Source]; !ok {
			continue
		}
		if _, ok := indeg[ed.Target]; !ok {
			continue
		}
		adj[ed.Source] = append(adj[ed.Source], ed.Target)
		indeg[ed.Target]++
	}
	queue := make([]string, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if indeg[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}
	order := make([]string, 0, len(g.Nodes))
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		for _, t := range adj[id] {
			indeg[t]--
			if indeg[t] == 0 {
				queue = append(queue, t)
			}
		}
	}
	if len(order) != len(g.Nodes) {
		return nil, fmt.Errorf("图存在环，无法执行")
	}
	return order, nil
}

// renderTemplate 把模板里的 {{ref}} 用变量池渲染（简单字符串替换）。
func renderTemplate(tpl string, vars map[string]any) string {
	if tpl == "" {
		return ""
	}
	var b strings.Builder
	i := 0
	for i < len(tpl) {
		start := strings.Index(tpl[i:], "{{")
		if start < 0 {
			b.WriteString(tpl[i:])
			break
		}
		start += i
		end := strings.Index(tpl[start:], "}}")
		if end < 0 {
			b.WriteString(tpl[i:])
			break
		}
		end += start
		b.WriteString(tpl[i:start])
		b.WriteString(stringify(resolveRef(strings.TrimSpace(tpl[start+2:end]), vars)))
		i = end + 2
	}
	return b.String()
}

// resolveRef 按点分路径在变量池里取值；取不到返回 nil。
func resolveRef(path string, vars map[string]any) any {
	if path == "" || vars == nil {
		return nil
	}
	parts := strings.Split(path, ".")
	cur, ok := vars[parts[0]]
	if !ok {
		return nil
	}
	for _, p := range parts[1:] {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = m[p]
		if !ok {
			return nil
		}
	}
	return cur
}

// stringify 把值渲染成字符串：字符串原样，基本类型直转，其它 JSON 序列化。
func stringify(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case json.Number:
		return t.String()
	default:
		if b, err := json.Marshal(t); err == nil {
			return string(b)
		}
		return fmt.Sprint(t)
	}
}

// str 把任意值转成字符串（读节点 data 里的标量用）。
func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case bool:
		return strconv.FormatBool(t)
	default:
		return stringify(t)
	}
}

func asInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return int(i)
		}
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return i
		}
	}
	return 0
}

func asFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case json.Number:
		if f, err := t.Float64(); err == nil {
			return f
		}
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
			return f
		}
	}
	return 0
}

func asBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		return s == "true" || s == "1" || s == "yes"
	case float64:
		return t != 0
	case int:
		return t != 0
	case json.Number:
		return t.String() != "0"
	}
	return false
}

// strList 把 []any / []string / 逗号分隔字符串规整成去空的 []string。
func strList(v any) []string {
	var out []string
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			if s := strings.TrimSpace(str(x)); s != "" {
				out = append(out, s)
			}
		}
	case []string:
		for _, x := range t {
			if s := strings.TrimSpace(x); s != "" {
				out = append(out, s)
			}
		}
	case string:
		for _, x := range strings.Split(t, ",") {
			if s := strings.TrimSpace(x); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// dataTemplate 取节点 data 里第一个非空的模板字段（用于兼容多种字段名）。
func dataTemplate(data map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := strings.TrimSpace(str(data[k])); s != "" {
			return str(data[k])
		}
	}
	return ""
}

// splitLines 按行切分并去掉空行。
func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// copyMap 浅拷贝 map。
func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// parseNum 尝试把字符串解析成数字。
func parseNum(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// valueEqual 比较两个字符串：都能解析成数字时按数值，否则按去空白字符串。
func valueEqual(a, b string) bool {
	if af, ok := parseNum(a); ok {
		if bf, ok2 := parseNum(b); ok2 {
			return af == bf
		}
	}
	return strings.TrimSpace(a) == strings.TrimSpace(b)
}

// condResult 读 condition 节点输出里的 result 布尔值。
func condResult(output any) bool {
	m, ok := output.(map[string]any)
	if !ok {
		return false
	}
	return asBool(m["result"])
}

// classifierResult 读 question-classifier 节点输出里的类别名。
func classifierResult(output any) string {
	m, ok := output.(map[string]any)
	if !ok {
		return ""
	}
	return str(m["class"])
}
