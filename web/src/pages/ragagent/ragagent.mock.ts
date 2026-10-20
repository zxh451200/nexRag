import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { Agent, AgentForm, AgentRunResult, Tool, ToolForm, ToolMarketItem, ToolTestResult } from './api'

const T = '2025-03-01T10:00:00.000Z'

let tools: Tool[] = [
  { id: '1890000000000000001', name: '天气服务', type: 'http', description: '查询城市天气', config: { url: 'https://api.example.com/weather', method: 'GET' }, enabled: true, createdAt: T, updatedAt: T },
  { id: '1890000000000000002', name: '文件 MCP', type: 'mcp', description: '本地文件 MCP 服务', config: { url: 'http://localhost:8081/mcp' }, enabled: true, createdAt: T, updatedAt: T },
]

let agents: Agent[] = [
  { id: '1891000000000000001', name: '客服助手', description: '基于知识库的客服 Agent', kind: 'chat', model: 'gpt-4o-mini', kbIds: [], systemPrompt: '你是客服助手', tools: ['1890000000000000001'], enabled: true, createdAt: T, updatedAt: T },
  { id: '1891000000000000002', name: '文件工具型', description: '文件操作 Agent', kind: 'tool', model: '', kbIds: [], systemPrompt: '', tools: ['1890000000000000002'], enabled: false, createdAt: T, updatedAt: T },
]

// 与后端 internal/modules/ragagent/market.go 的内置模板保持一致（mock 用）。
const marketTemplates: Omit<ToolMarketItem, 'installed'>[] = [
  { key: 'http-get', name: 'HTTP GET 请求', description: '向指定地址发起 GET 请求并返回 JSON 结果，适合读取类接口。', type: 'http', category: 'http', needAuth: true, config: { url: 'https://example.internal/api/items', method: 'GET', headers: { Accept: 'application/json' } } },
  { key: 'http-post', name: 'HTTP POST 请求（JSON）', description: '向指定地址提交 JSON 请求体，适合创建 / 查询类接口。', type: 'http', category: 'http', needAuth: true, config: { url: 'https://example.internal/api/items', method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"param": "value"}' } },
  { key: 'web-fetch', name: '网页内容抓取', description: '抓取指定网页正文内容，用于资料整理与摘要。', type: 'http', category: 'crawler', needAuth: false, config: { url: 'https://example.internal/fetch', method: 'GET', headers: { Accept: 'text/html' } } },
  { key: 'enterprise-search', name: '企业搜索', description: '在企业搜索服务中检索文档、邮件与工单（占位模板，需替换为真实地址）。', type: 'http', category: 'search', needAuth: true, config: { url: 'https://example.internal/search', method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"query": "", "topK": 5}' } },
  { key: 'internal-api', name: '内部 API 调用', description: '调用内部业务系统的通用 API，鉴权头按需替换。', type: 'http', category: 'internal', needAuth: true, config: { url: 'https://example.internal/api/v1/invoke', method: 'POST', headers: { Authorization: 'Bearer <token>', 'Content-Type': 'application/json' }, body: '{}' } },
  { key: 'mcp-client', name: 'MCP 通用客户端', description: '连接 MCP 服务并列出其可用工具（tools/list）。', type: 'mcp', category: 'mcp', needAuth: true, config: { url: 'https://example.internal/mcp', headers: { Authorization: 'Bearer <token>' } } },
  { key: 'mcp-call', name: 'MCP 工具调用', description: '调用 MCP 服务上的指定工具（tools/call），参数按工具签名调整。', type: 'mcp', category: 'mcp', needAuth: true, config: { url: 'https://example.internal/mcp', headers: { Authorization: 'Bearer <token>' }, tool: 'example_tool', arguments: { param: 'value' } } },
  { key: 'kb-search', name: '知识检索', description: '在知识库中检索相关片段，用于 RAG 召回。', type: 'http', category: 'knowledge', needAuth: true, config: { url: 'https://example.internal/kb/search', method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"query": "", "kbId": ""}' } },
  { key: 'todo-create', name: '待办创建', description: '在办公协同系统中创建待办事项并指派给指定负责人。', type: 'http', category: 'office', needAuth: true, config: { url: 'https://example.internal/todo/create', method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"title": "", "assignee": ""}' } },
  { key: 'webhook-notify', name: 'Webhook 通知', description: '向指定 Webhook 推送文本通知，适合群机器人 / 告警通道。', type: 'http', category: 'notify', needAuth: false, config: { url: 'https://example.internal/webhook/notify', method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"text": ""}' } },
]

const findAgent = (id: string) => agents.find((x) => x.id === id) ?? mockError(404, 'Not found')
const findTool = (id: string) => tools.find((x) => x.id === id) ?? mockError(404, 'Not found')

const page = <X,>(rows: X[], query: Record<string, any>) => {
  const p = Number(query.page ?? 1)
  const size = Number(query.pageSize ?? 10)
  return { list: rows.slice((p - 1) * size, p * size), total: rows.length, page: p, pageSize: size }
}

// 固定路径必须先于 /:id 注册
defineMock([
  {
    method: 'GET',
    url: '/ragagents/tools',
    handler: ({ query }) => {
      let rows = tools.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      rows.sort((a, b) => b.id.localeCompare(a.id))
      return page(rows, query)
    },
  },
  { method: 'GET', url: '/ragagents/tools/:id', handler: ({ params }) => findTool(params.id) },
  {
    method: 'POST',
    url: '/ragagents/tools',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as ToolForm
      const row: Tool = { ...f, id: genId(), createdAt: now, updatedAt: now }
      tools = [row, ...tools]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragagents/tools/:id',
    handler: ({ params, body }) => {
      const cur = findTool(params.id)
      const next: Tool = { ...cur, ...(body as ToolForm), id: cur.id, updatedAt: new Date().toISOString() }
      tools = tools.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragagents/tools/:id',
    handler: ({ params }) => {
      tools = tools.filter((x) => x.id !== params.id)
      return null
    },
  },
  {
    method: 'POST',
    url: '/ragagents/tools/:id/test',
    handler: ({ params }): ToolTestResult => {
      const t = findTool(params.id)
      if (t.type === 'mcp') {
        return { ok: true, type: 'mcp', result: { tools: [{ name: 'read_file', description: '读取文件' }, { name: 'list_dir', description: '列目录' }] } }
      }
      return { ok: true, type: 'http', status: 200, summary: '{"temperature": 26, "city": "上海"}' }
    },
  },
  {
    method: 'GET',
    url: '/ragagents/tool-market',
    handler: (): ToolMarketItem[] =>
      marketTemplates.map((m) => ({ ...m, installed: tools.some((x) => x.name === m.name && x.type === m.type) })),
  },
  {
    method: 'POST',
    url: '/ragagents/tool-market/:key/install',
    handler: ({ params }): Tool => {
      const tpl = marketTemplates.find((m) => m.key === params.key) ?? mockError(400, '未知的工具模板')
      const now = new Date().toISOString()
      const cur = tools.find((x) => x.name === tpl.name && x.type === tpl.type)
      if (cur) {
        const next: Tool = { ...cur, description: tpl.description, config: tpl.config, enabled: true, updatedAt: now }
        tools = tools.map((x) => (x.id === cur.id ? next : x))
        return next
      }
      const row: Tool = { id: genId(), name: tpl.name, type: tpl.type, description: tpl.description, config: tpl.config, enabled: true, createdAt: now, updatedAt: now }
      tools = [row, ...tools]
      return row
    },
  },
  {
    method: 'GET',
    url: '/ragagents',
    handler: ({ query }) => {
      let rows = agents.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      rows.sort((a, b) => b.id.localeCompare(a.id))
      return page(rows, query)
    },
  },
  {
    method: 'POST',
    url: '/ragagents',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as AgentForm
      const row: Agent = { ...f, id: genId(), createdAt: now, updatedAt: now }
      agents = [row, ...agents]
      return row
    },
  },
  { method: 'GET', url: '/ragagents/:id', handler: ({ params }) => findAgent(params.id) },
  {
    method: 'PUT',
    url: '/ragagents/:id',
    handler: ({ params, body }) => {
      const cur = findAgent(params.id)
      const next: Agent = { ...cur, ...(body as AgentForm), id: cur.id, updatedAt: new Date().toISOString() }
      agents = agents.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragagents/:id',
    handler: ({ params }) => {
      agents = agents.filter((x) => x.id !== params.id)
      return null
    },
  },
  {
    method: 'DELETE',
    url: '/ragagents',
    handler: ({ query }) => {
      const ids = String(query.ids ?? '').split(',')
      agents = agents.filter((x) => !ids.includes(x.id))
      return null
    },
  },
  {
    method: 'POST',
    url: '/ragagents/:id/run',
    handler: ({ params }): AgentRunResult => {
      const a = findAgent(params.id)
      const calls = a.tools.map((tid) => {
        const t = tools.find((x) => x.id === tid)
        return { name: t?.name ?? tid, arguments: '{}', ok: true, result: 'mock 工具结果' }
      })
      const steps = a.tools.map((tid) => {
        const t = tools.find((x) => x.id === tid)
        return { toolId: tid, name: t?.name ?? tid, type: t?.type ?? 'http', ok: true, detail: { note: 'mock 调用结果' } }
      })
      return {
        agentId: a.id,
        name: a.name,
        model: a.model || 'mock-llm',
        answer: '（mock）已完成工具调用并给出最终答案。',
        tools: calls,
        degraded: false,
        steps,
        note: 'mock：模拟 LLM 工具调用循环。',
      }
    },
  },
])
