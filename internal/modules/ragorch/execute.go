package ragorch

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

const defaultNodeTimeout = 60 * time.Second

// 调度中的节点状态。
const (
	statePending = "pending"
	stateRunning = "running"
	stateDone    = "done"
	stateSkipped = "skipped"
	stateFailed  = "failed"
)

// ExecOptions 是执行参数。
type ExecOptions struct {
	NodeTimeout    time.Duration // 逐节点默认超时（默认 60s，节点 data.timeoutMs 可覆盖）
	Retries        int           // 逐节点默认重试次数（节点 data.retries 可覆盖）
	MaxConcurrency int           // 分支并发上限（默认 8）
}

// ExecDeps 是引擎依赖。
type ExecDeps struct {
	DB *gorm.DB
}

// NodeRunRecord 是单个节点的执行记录（引擎产出，供落库与展示）。
type NodeRunRecord struct {
	NodeID    string "json:\"nodeId\""
	NodeType  string "json:\"nodeType\""
	Status    string "json:\"status\""
	Input     string "json:\"input\""
	Output    string "json:\"output\""
	Error     string "json:\"error\""
	ElapsedMs int    "json:\"elapsedMs\""
}

// ExecResult 是一次执行的完整结果。
type ExecResult struct {
	Status    string
	Answer    string
	Nodes     []NodeRunRecord
	Error     string
	ElapsedMs int
}

// ExecuteGraph 执行一张 DAG：拓扑依赖 + 分支 goroutine 并发 + 变量池 + 逐节点 timeout/retry/onError。
// onError=fail（默认）遇错即取消整次运行（fail-fast）；onError=continue 记录失败后继续跑其它分支。
// 始终返回非 nil 的结果（失败也带每个节点的记录）。
func ExecuteGraph(ctx context.Context, deps ExecDeps, g *Graph, inputs map[string]any, system map[string]any, opts ExecOptions) *ExecResult {
	if opts.NodeTimeout <= 0 {
		opts.NodeTimeout = defaultNodeTimeout
	}
	if opts.MaxConcurrency <= 0 {
		opts.MaxConcurrency = 8
	}
	if inputs == nil {
		inputs = map[string]any{}
	}
	if system == nil {
		system = map[string]any{}
	}

	if errs := g.Validate(); len(errs) > 0 {
		return &ExecResult{Status: RunStatusFailed, Error: strings.Join(errs, "; "), Nodes: []NodeRunRecord{}}
	}

	e := &executor{
		deps: deps, graph: g, opts: opts,
		vars:     map[string]any{varInput: inputs, varSys: system, varQuestion: str(inputs["question"])},
		results:  map[string]*NodeRunRecord{},
		nodes:    map[string]*GraphNode{},
		outEdges: map[string][]GraphEdge{},
		inEdges:  map[string][]GraphEdge{},
		active:   map[string]bool{},
	}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		e.nodes[n.ID] = n
	}
	for _, ed := range g.Edges {
		e.outEdges[ed.Source] = append(e.outEdges[ed.Source], ed)
		e.inEdges[ed.Target] = append(e.inEdges[ed.Target], ed)
	}

	err := e.run(ctx)
	status := RunStatusSuccess
	if err != nil || e.hasFailure {
		status = RunStatusFailed
	}
	res := &ExecResult{Status: status, Answer: e.answer, Nodes: e.orderedResults()}
	if err != nil {
		res.Error = err.Error()
	}
	return res
}

// outcome 是一个节点执行完成后的回传。
type outcome struct {
	id     string
	output any
	err    error
	rec    NodeRunRecord
}

type executor struct {
	deps  ExecDeps
	graph *Graph
	opts  ExecOptions

	mu      sync.Mutex
	vars    map[string]any
	results map[string]*NodeRunRecord

	nodes    map[string]*GraphNode
	outEdges map[string][]GraphEdge
	inEdges  map[string][]GraphEdge
	active   map[string]bool

	answer     string
	hasFailure bool
}

// run 是调度主循环：判定跳过 -> 启动就绪节点 -> 收集完成 -> 触发后继。
func (e *executor) run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	states := make(map[string]string, len(e.nodes))
	for id := range e.nodes {
		states[id] = statePending
	}
	total := len(e.nodes)
	settled := 0
	var failedErr error

	done := make(chan outcome, total)
	var wg sync.WaitGroup
	sem := make(chan struct{}, e.opts.MaxConcurrency)

	for settled < total {
		if failedErr != nil || runCtx.Err() != nil {
			break
		}
		progress := false

		// 1) 入边都已结算但没有一条被激活 -> 跳过该节点（未走到的分支）。
		for id, st := range states {
			if st != statePending {
				continue
			}
			ins := e.inEdges[id]
			if len(ins) == 0 {
				continue
			}
			if e.depsSettled(states, ins) && !e.anyActive(ins) {
				states[id] = stateSkipped
				e.storeResult(NodeRunRecord{NodeID: id, NodeType: e.nodes[id].Type, Status: NodeRunSkipped})
				settled++
				progress = true
			}
		}

		// 2) 启动就绪节点：无入边，或依赖全部结算且有激活入边。
		for id, st := range states {
			if st != statePending {
				continue
			}
			ins := e.inEdges[id]
			if len(ins) == 0 || (e.depsSettled(states, ins) && e.anyActive(ins)) {
				states[id] = stateRunning
				n := e.nodes[id]
				incoming := e.incomingOutputs(id)
				wg.Add(1)
				go func(n *GraphNode, incoming []any) {
					defer wg.Done()
					select {
					case sem <- struct{}{}:
					case <-runCtx.Done():
						done <- outcome{id: n.ID, err: runCtx.Err(),
							rec: NodeRunRecord{NodeID: n.ID, NodeType: n.Type, Status: NodeRunFailed, Error: runCtx.Err().Error()}}
						return
					}
					defer func() { <-sem }()
					e.execNode(runCtx, n, incoming, done)
				}(n, incoming)
				progress = true
			}
		}

		// 3) 本轮若什么都没启动，阻塞等一个完成；否则把已完成的先收干。
		if !progress {
			settled++
			if err := e.applyOutcome(states, <-done); err != nil {
				failedErr = err
				cancel()
			}
			continue
		}
	drain:
		for {
			select {
			case out := <-done:
				settled++
				if err := e.applyOutcome(states, out); err != nil && failedErr == nil {
					failedErr = err
					cancel()
				}
			default:
				break drain
			}
		}
	}

	// 取消后等待所有已启动的 goroutine 退出（它们都尊重 ctx），再收干缓冲，避免泄漏。
	cancel()
	wg.Wait()
drain2:
	for {
		select {
		case out := <-done:
			_ = e.applyOutcome(states, out)
		default:
			break drain2
		}
	}
	for id, st := range states {
		if st != statePending && st != stateRunning {
			continue
		}
		if _, ok := e.results[id]; !ok {
			e.storeResult(NodeRunRecord{NodeID: id, NodeType: e.nodes[id].Type, Status: NodeRunSkipped})
		}
	}
	return failedErr
}

// execNode 执行单个节点：逐节点超时 + 重试 + 记录 input/output/error/elapsed。
func (e *executor) execNode(ctx context.Context, n *GraphNode, incoming []any, done chan<- outcome) {
	start := time.Now()
	timeout := e.opts.NodeTimeout
	if v := asInt(n.Data["timeoutMs"]); v > 0 {
		timeout = time.Duration(v) * time.Millisecond
	}
	retries := e.opts.Retries
	if _, ok := n.Data["retries"]; ok {
		retries = asInt(n.Data["retries"])
	}

	handler := e.handlerFor(n.Type)
	inJSON := jsonOf(n.Data)

	var lastErr error
	var output any
	for attempt := 0; attempt <= retries; attempt++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		output, lastErr = handler(attemptCtx, e, n, incoming, e.snapshotVars())
		cancel()
		if lastErr == nil {
			break
		}
	}

	rec := NodeRunRecord{NodeID: n.ID, NodeType: n.Type, Input: inJSON, ElapsedMs: int(time.Since(start).Milliseconds())}
	if lastErr != nil {
		done <- outcome{id: n.ID, err: lastErr, rec: rec}
		return
	}
	rec.Output = jsonOf(output)
	done <- outcome{id: n.ID, output: output, rec: rec}
}

// applyOutcome 在调度主 goroutine 里更新状态（唯一的写者，避免数据竞争）。
func (e *executor) applyOutcome(states map[string]string, out outcome) error {
	n := e.nodes[out.id]
	rec := out.rec
	if rec.NodeID == "" {
		rec.NodeID = out.id
	}
	if rec.NodeType == "" {
		rec.NodeType = n.Type
	}
	if out.err != nil {
		rec.Status = NodeRunFailed
		rec.Error = out.err.Error()
		e.storeResult(rec)
		states[out.id] = stateFailed
		e.hasFailure = true
		if e.onErrorContinue(n) {
			e.activateOut(n, nil) // 让后继分支继续（该节点输出为空）
			return nil
		}
		return out.err
	}
	rec.Status = NodeRunSuccess
	e.storeResult(rec)
	e.mu.Lock()
	e.vars[out.id] = out.output
	e.mu.Unlock()
	states[out.id] = stateDone
	e.activateOut(n, out.output)
	if n.Type == NodeAnswer || n.Type == NodeEnd {
		if m, ok := out.output.(map[string]any); ok {
			if s, ok := m["answer"].(string); ok {
				e.answer = s
			}
		}
	}
	return nil
}

// activateOut 按节点类型激活出边：condition/classifier 走分支，其它节点全部激活。
func (e *executor) activateOut(n *GraphNode, output any) {
	outs := e.outEdges[n.ID]
	if len(outs) == 0 {
		return
	}
	switch n.Type {
	case NodeCondition:
		result := condResult(output)
		for _, ed := range outs {
			handle := ed.SourceHandle
			if handle == "" {
				handle = "true"
			}
			if (handle == "true" && result) || (handle == "false" && !result) {
				e.active[ed.ID] = true
			}
		}
	case NodeClassifier:
		class := classifierResult(output)
		matched := false
		for _, ed := range outs {
			if ed.SourceHandle != "" && ed.SourceHandle == class {
				e.active[ed.ID] = true
				matched = true
			}
		}
		if !matched {
			for _, ed := range outs {
				e.active[ed.ID] = true
			}
		}
	default:
		for _, ed := range outs {
			e.active[ed.ID] = true
		}
	}
}

func (e *executor) onErrorContinue(n *GraphNode) bool {
	return strings.EqualFold(strings.TrimSpace(str(n.Data["onError"])), "continue")
}

func (e *executor) depsSettled(states map[string]string, ins []GraphEdge) bool {
	for _, ed := range ins {
		switch states[ed.Source] {
		case stateDone, stateSkipped, stateFailed:
		default:
			return false
		}
	}
	return true
}

func (e *executor) anyActive(ins []GraphEdge) bool {
	for _, ed := range ins {
		if e.active[ed.ID] {
			return true
		}
	}
	return false
}

// incomingOutputs 取所有入边源节点已产出的输出（供 aggregator/end 参考）。
func (e *executor) incomingOutputs(id string) []any {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []any
	for _, ed := range e.inEdges[id] {
		if v, ok := e.vars[ed.Source]; ok {
			out = append(out, v)
		}
	}
	return out
}

func (e *executor) snapshotVars() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]any, len(e.vars))
	for k, v := range e.vars {
		out[k] = v
	}
	return out
}

func (e *executor) storeResult(rec NodeRunRecord) {
	e.mu.Lock()
	e.results[rec.NodeID] = &rec
	e.mu.Unlock()
}

// orderedResults 按图里的节点顺序返回结果。
func (e *executor) orderedResults() []NodeRunRecord {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]NodeRunRecord, 0, len(e.graph.Nodes))
	for i := range e.graph.Nodes {
		if r, ok := e.results[e.graph.Nodes[i].ID]; ok {
			out = append(out, *r)
		}
	}
	return out
}

// handlerFor 返回节点类型的处理器；未知类型返回报错的处理器（正常已被 Validate 拦截）。
func (e *executor) handlerFor(t string) nodeHandler {
	if h, ok := nodeHandlers[t]; ok {
		return h
	}
	return func(_ context.Context, _ *executor, _ *GraphNode, _ []any, _ map[string]any) (any, error) {
		return nil, fmt.Errorf("不支持的节点类型: %s", t)
	}
}
