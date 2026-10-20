import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { GraphEdge, GraphNode, NodeRun, RunDetail, RunListItem, Trigger, TriggerForm, TriggerLog, ValidateResult, Workflow, WorkflowForm, WorkflowGraph, WorkflowVersion, WorkflowVersionDetail } from './api'

const T = '2025-03-01T10:00:00.000Z'

const demoGraph: WorkflowGraph = {
  nodes: [
    { id: 'start_1', type: 'start', data: {}, position: { x: 40, y: 200 } },
    { id: 'retrieval_1', type: 'knowledge-retrieval', data: { query: '{{question}}', kbIds: [], topK: 5, similarity: 0 }, position: { x: 260, y: 200 } },
    { id: 'llm_1', type: 'llm', data: { prompt: '根据资料回答问题：{{question}}\n资料：{{retrieval_1.text}}', model: '', temperature: 0 }, position: { x: 480, y: 200 } },
    { id: 'condition_1', type: 'condition', data: { left: '{{llm_1.text}}', op: 'contains', right: '' }, position: { x: 700, y: 200 } },
    { id: 'answer_1', type: 'answer', data: { template: '{{llm_1.text}}' }, position: { x: 920, y: 120 } },
    { id: 'end_1', type: 'end', data: { output: '未找到相关依据。' }, position: { x: 920, y: 280 } },
  ],
  edges: [
    { id: 'e1', source: 'start_1', target: 'retrieval_1' },
    { id: 'e2', source: 'retrieval_1', target: 'llm_1' },
    { id: 'e3', source: 'llm_1', target: 'condition_1' },
    { id: 'e4', source: 'condition_1', target: 'answer_1', sourceHandle: 'true' },
    { id: 'e5', source: 'condition_1', target: 'end_1', sourceHandle: 'false' },
  ],
}

let items: Workflow[] = [
  {
    id: '1880000000000000001',
    name: '知识库问答编排',
    description: '检索 -> 生成 -> 条件分支 -> 回答',
    graph: demoGraph,
    version: 3,
    status: 'published',
    enabled: true,
    createdAt: T,
    updatedAt: T,
  },
]

const runs: RunDetail[] = []

let versions: WorkflowVersionDetail[] = [
  { id: '1880000000000004001', workflowId: '1880000000000000001', version: 3, note: '初始发布', status: 'published', graph: demoGraph, createdAt: T, updatedAt: T },
]

const stripGraph = (v: WorkflowVersionDetail): WorkflowVersion => ({
  id: v.id,
  workflowId: v.workflowId,
  version: v.version,
  note: v.note,
  status: v.status,
  createdAt: v.createdAt,
  updatedAt: v.updatedAt,
})

const nextVersion = (workflowId: string) =>
  versions.filter((v) => v.workflowId === workflowId).reduce((m, v) => Math.max(m, v.version), 0) + 1

const find = (id: string) => items.find((x) => x.id === id) ?? mockError(404, 'Not found')
const emptyGraph = (): WorkflowGraph => ({ nodes: [], edges: [] })
const str = (v: unknown) => (v == null ? '' : String(v))
const arr = (v: unknown): string[] => (Array.isArray(v) ? v.map((x) => String(x)) : str(v) ? str(v).split(',') : [])

function validateGraph(g: unknown): ValidateResult {
  const graph = (g ?? emptyGraph()) as WorkflowGraph
  const nodes = Array.isArray(graph.nodes) ? graph.nodes : []
  const edges = Array.isArray(graph.edges) ? graph.edges : []
  const errors: string[] = []
  if (nodes.length === 0) errors.push('图没有任何节点')
  const ids = new Set(nodes.map((n) => n && n.id))
  if (!nodes.some((n) => n && n.type === 'start')) errors.push('缺少 start 节点')
  if (!nodes.some((n) => n && n.type === 'end')) errors.push('缺少 end 节点')
  edges.forEach((e) => {
    if (!ids.has(e && e.source)) errors.push('边的 source 不存在: ' + str(e && e.source))
    if (!ids.has(e && e.target)) errors.push('边的 target 不存在: ' + str(e && e.target))
  })
  return { ok: errors.length === 0, errors, nodeCount: nodes.length, edgeCount: edges.length }
}

function simulateRun(workflow: Workflow, inputs: Record<string, unknown>): RunDetail {
  const question = str(inputs && inputs.question)
  const nodes: NodeRun[] = (workflow.graph && workflow.graph.nodes ? workflow.graph.nodes : []).map((n) => {
    const d = n.data || {}
    let output: unknown = {}
    switch (n.type) {
      case 'start':
        output = { output: inputs, question }
        break
      case 'knowledge-retrieval':
        output = { output: '[mock] 检索到 2 条资料', text: '[1] 资料一\n[2] 资料二', chunks: [{ content: '资料一', score: 0.9 }, { content: '资料二', score: 0.8 }] }
        break
      case 'rerank':
        output = { output: '[mock] 重排完成', text: '资料一', hits: [{ index: 0, score: 0.95 }] }
        break
      case 'llm':
        output = { output: '[mock] 关于「' + (question || '你的问题') + '」的回答', text: '[mock] 关于「' + (question || '你的问题') + '」的回答' }
        break
      case 'question-classifier':
        output = { class: arr(d.classes)[0] || 'default', output: arr(d.classes)[0] || 'default' }
        break
      case 'condition':
        output = { result: true, output: true }
        break
      case 'template':
        output = { text: str(d.template), output: str(d.template) }
        break
      case 'http-request':
        output = { status: 200, body: { mock: true }, output: { mock: true } }
        break
      case 'variable-aggregator':
        output = { output: {} }
        break
      case 'assign':
        output = { output: d.assignments || {}, who: str(((d.assignments || {}) as Record<string, unknown>).who) }
        break
      case 'code':
        output = { text: '[mock] 脚本结果', result: '[mock] 脚本结果', output: '[mock] 脚本结果' }
        break
      case 'iteration':
        output = { items: [], count: 0, text: '[mock] 迭代结果', output: '[mock] 迭代结果' }
        break
      case 'tool':
        output = { result: '[mock] 工具返回', text: '[mock] 工具返回', output: '[mock] 工具返回' }
        break
      case 'subflow':
        output = { answer: '[mock] 子流程答案', text: '[mock] 子流程答案', output: '[mock] 子流程答案' }
        break
      case 'document-extractor':
        output = { text: '[mock] 文档正文', length: 6, output: '[mock] 文档正文' }
        break
      case 'answer':
      case 'end':
        output = { answer: '[mock] 最终答案', text: '[mock] 最终答案', output: '[mock] 最终答案' }
        break
      default:
        output = { output: '' }
    }
    return { id: genId(), nodeId: n.id, nodeType: n.type, status: 'success', input: d, output, error: '', elapsedMs: 12 }
  })
  const answerNode = nodes.find((x) => x.nodeType === 'answer') || nodes.find((x) => x.nodeType === 'end')
  const out = (answerNode && answerNode.output) as Record<string, unknown> | undefined
  const answer = out ? str(out.answer) : ''
  const now = new Date().toISOString()
  return {
    id: genId(),
    workflowId: workflow.id,
    status: 'success',
    inputs: inputs,
    outputs: { answer, nodes },
    error: '',
    elapsedMs: 12 * nodes.length,
    startedAt: now,
    finishedAt: now,
    createdAt: now,
    nodes,
  }
}

defineMock([
  {
    method: 'GET',
    url: '/ragorches/workflows',
    handler: ({ query }) => {
      let rows = items.slice()
      const kw = str(query.keyword).trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      if (query.status) rows = rows.filter((x) => x.status === query.status)
      rows.sort((a, b) => b.id.localeCompare(a.id))
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
    },
  },
  {
    method: 'POST',
    url: '/ragorches/workflows',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as WorkflowForm
      const row: Workflow = {
        id: genId(),
        name: f.name,
        description: f.description ?? '',
        graph: f.graph ?? emptyGraph(),
        version: 1,
        status: f.status ?? 'draft',
        enabled: f.enabled ?? true,
        createdAt: now,
        updatedAt: now,
      }
      items = [...items, row]
      return row
    },
  },
  { method: 'GET', url: '/ragorches/workflows/:id', handler: ({ params }) => find(params.id) },
  {
    method: 'PUT',
    url: '/ragorches/workflows/:id',
    handler: ({ params, body }) => {
      const cur = find(params.id)
      const f = body as WorkflowForm
      const next: Workflow = {
        ...cur,
        name: f.name ?? cur.name,
        description: f.description ?? cur.description,
        status: f.status ?? cur.status,
        enabled: f.enabled ?? cur.enabled,
        graph: f.graph ?? cur.graph,
        version: f.graph ? cur.version + 1 : cur.version,
        updatedAt: new Date().toISOString(),
      }
      items = items.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'POST',
    url: '/ragorches/workflows/:id/validate',
    handler: ({ params }) => validateGraph(find(params.id).graph),
  },
  {
    method: 'POST',
    url: '/ragorches/workflows/:id/run',
    handler: ({ params, body }) => {
      const wf = find(params.id)
      const inputs = ((body as { inputs?: Record<string, unknown> })?.inputs ?? {}) as Record<string, unknown>
      const run = simulateRun(wf, inputs)
      runs.unshift(run)
      return run
    },
  },
  {
    method: 'GET',
    url: '/ragorches/workflows/:id/runs',
    handler: ({ params, query }) => {
      const rows = runs.filter((r) => r.workflowId === params.id)
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      const list: RunListItem[] = rows.map((r) => ({
        id: r.id, workflowId: r.workflowId, status: r.status, error: r.error, elapsedMs: r.elapsedMs,
        startedAt: r.startedAt, finishedAt: r.finishedAt, createdAt: r.createdAt,
      }))
      return { list: list.slice((page - 1) * pageSize, page * pageSize), total: list.length, page, pageSize }
    },
  },
  { method: 'GET', url: '/ragorches/runs/:id', handler: ({ params }) => runs.find((r) => r.id === params.id) ?? mockError(404, 'Not found') },
  {
    method: 'DELETE',
    url: '/ragorches/workflows/:id',
    handler: ({ params }) => {
      items = items.filter((x) => x.id !== params.id)
      return null
    },
  },
  {
    method: 'GET',
    url: '/ragorches/workflows/:id/versions',
    handler: ({ params }) =>
      versions
        .filter((v) => v.workflowId === params.id)
        .slice()
        .sort((a, b) => b.version - a.version)
        .map(stripGraph),
  },
  {
    method: 'POST',
    url: '/ragorches/workflows/:id/versions',
    handler: ({ params, body }) => {
      const wf = find(params.id)
      const now = new Date().toISOString()
      const row: WorkflowVersionDetail = {
        id: genId(),
        workflowId: wf.id,
        version: nextVersion(wf.id),
        note: str((body as { note?: string })?.note),
        status: 'draft',
        graph: wf.graph,
        createdAt: now,
        updatedAt: now,
      }
      versions = [row, ...versions]
      return stripGraph(row)
    },
  },
  {
    method: 'GET',
    url: '/ragorches/workflows/:id/versions/:vid',
    handler: ({ params }) =>
      versions.find((v) => v.id === params.vid && v.workflowId === params.id) ?? mockError(404, 'Not found'),
  },
  {
    method: 'POST',
    url: '/ragorches/workflows/:id/versions/:vid/publish',
    handler: ({ params }) => {
      const ver = versions.find((v) => v.id === params.vid && v.workflowId === params.id) ?? mockError(404, 'Not found')
      const wf = find(params.id)
      const now = new Date().toISOString()
      items = items.map((x) => (x.id === wf.id ? { ...x, graph: ver.graph, status: 'published', updatedAt: now } : x))
      versions = versions.map((v) => (v.workflowId === wf.id ? { ...v, status: v.id === ver.id ? 'published' : 'draft', updatedAt: now } : v))
      return ver
    },
  },
  {
    method: 'DELETE',
    url: '/ragorches/workflows',
    handler: ({ query }) => {
      const ids = str(query.ids).split(',')
      items = items.filter((x) => !ids.includes(x.id))
      return null
    },
  },
])
// ---------- 触发器 mock ----------

let triggers: Trigger[] = [
  {
    id: '1880000000000005001',
    name: '每日知识巡检',
    kind: 'schedule',
    cron: '',
    intervalSec: 86400,
    event: '',
    target: '1880000000000000001',
    question: '梳理今日新增问题',
    hasSecret: false,
    enabled: true,
    lastFiredAt: null,
    createdAt: T,
    updatedAt: T,
  },
  {
    id: '1880000000000005002',
    name: '新员工入职问答',
    kind: 'event',
    cron: '',
    intervalSec: 0,
    event: 'user.created',
    target: '1880000000000000001',
    question: '给新员工生成入职指引',
    hasSecret: false,
    enabled: true,
    lastFiredAt: null,
    createdAt: T,
    updatedAt: T,
  },
]

const triggerLogs: TriggerLog[] = []

const findTrigger = (id: string) => triggers.find((x) => x.id === id) ?? mockError(404, 'Not found')

defineMock([
  {
    method: 'GET',
    url: '/ragorches/triggers',
    handler: () => ({ list: triggers.slice(), total: triggers.length, page: 1, pageSize: 100 }),
  },
  {
    method: 'POST',
    url: '/ragorches/triggers',
    handler: ({ body }) => {
      const f = body as TriggerForm
      const now = new Date().toISOString()
      const row: Trigger = {
        id: genId(),
        name: f.name,
        kind: f.kind,
        cron: str(f.cron),
        intervalSec: Number(f.intervalSec ?? 0),
        event: str(f.event),
        target: f.target,
        question: str(f.question),
        hasSecret: f.kind === 'webhook' ? true : str(f.secret).length > 0,
        enabled: f.enabled ?? true,
        lastFiredAt: null,
        createdAt: now,
        updatedAt: now,
      }
      triggers = [...triggers, row]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragorches/triggers/:id',
    handler: ({ params, body }) => {
      const cur = findTrigger(params.id)
      const f = body as TriggerForm
      const next: Trigger = {
        ...cur,
        name: f.name ?? cur.name,
        kind: f.kind ?? cur.kind,
        cron: f.cron === undefined ? cur.cron : str(f.cron),
        intervalSec: f.intervalSec === undefined ? cur.intervalSec : Number(f.intervalSec),
        event: f.event === undefined ? cur.event : str(f.event),
        target: f.target ?? cur.target,
        question: f.question === undefined ? cur.question : str(f.question),
        hasSecret: str(f.secret).length > 0 ? true : cur.hasSecret,
        enabled: f.enabled ?? cur.enabled,
        updatedAt: new Date().toISOString(),
      }
      triggers = triggers.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragorches/triggers/:id',
    handler: ({ params }) => {
      triggers = triggers.filter((x) => x.id !== params.id)
      return null
    },
  },
  {
    method: 'POST',
    url: '/ragorches/triggers/:id/fire',
    handler: ({ params, body }) => {
      const tg = findTrigger(params.id)
      const q = str((body as { question?: string })?.question) || tg.question || '手动触发'
      const now = new Date().toISOString()
      const log: TriggerLog = {
        id: genId(),
        triggerId: tg.id,
        kind: tg.kind,
        source: 'manual',
        status: 'success',
        message: '触发:' + q,
        firedAt: now,
        createdAt: now,
      }
      triggerLogs.unshift(log)
      tg.lastFiredAt = now
      return log
    },
  },
  {
    method: 'GET',
    url: '/ragorches/triggers/:id/logs',
    handler: ({ params }) => {
      const rows = triggerLogs.filter((l) => l.triggerId === params.id)
      return { list: rows, total: rows.length, page: 1, pageSize: 50 }
    },
  },
])
