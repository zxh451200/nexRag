import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { AbTest, AbTestForm, Compliance, ComplianceForm, Publish, Ragapp, RagappForm } from './api'

const T = '2025-03-01T10:00:00.000Z'

let apps: Ragapp[] = [
  {
    id: '1880000000000000001',
    name: '企业知识助手',
    description: '面向内部员工的知识库问答',
    mode: 'simple',
    kbIds: [],
    systemPrompt: '',
    model: '',
    topk: 5,
    workflowId: '0',
    greeting: '您好，请问有什么可以帮您？',
    enabled: true,
    createdAt: T,
    updatedAt: T,
  },
  {
    id: '1880000000000000002',
    name: '售后机器人',
    description: '工作流编排（预留）',
    mode: 'workflow',
    kbIds: [],
    systemPrompt: '',
    model: '',
    topk: 5,
    workflowId: '0',
    greeting: '您好',
    enabled: false,
    createdAt: T,
    updatedAt: T,
  },
]

let publishes: Publish[] = []

let compliance: Compliance[] = [
  {
    id: '1880000000000000101',
    name: '默认标识',
    aiLabelEnabled: true,
    labelText: '本回答由 AI 生成，仅供参考',
    watermark: false,
    enabled: true,
    createdAt: T,
    updatedAt: T,
  },
]

let abTests: AbTest[] = [
  {
    id: '1880000000000000201',
    name: '提示词 A/B',
    appId: '1880000000000000001',
    variantA: '{"systemPrompt":"简洁"}',
    variantB: '{"systemPrompt":"详细"}',
    metric: 'ctr',
    status: 'draft',
    result: '',
    createdAt: T,
    updatedAt: T,
  },
]

function issueToken(): string {
  let s = ''
  for (let i = 0; i < 32; i += 1) s += Math.floor(Math.random() * 16).toString(16)
  return s
}

function toPublish(appId: string, channel: string, expireAt: string | null, id: string): Publish {
  const token = issueToken()
  const origin = window.location.origin
  const url = `${origin}/api/v1/ragapps/public/${token}`
  return {
    id,
    appId,
    token,
    channel,
    enabled: true,
    expireAt,
    visitCount: 0,
    url,
    askUrl: `${url}/ask`,
    iframe: `<iframe src="${url}" style="width:100%;height:640px;border:0"></iframe>`,
    script: `<script src="${origin}/api/v1/ragapps/public/widget.js?token=${token}" async></script>`,
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
  }
}

const findApp = (id: string) => apps.find((x) => x.id === id) ?? mockError(404, 'Not found')
const pageOf = <T,>(rows: T[], page: number, pageSize: number) => ({
  list: rows.slice((page - 1) * pageSize, page * pageSize),
  total: rows.length,
  page,
  pageSize,
})

defineMock([
  // --- 合规档案（固定路径先于 /:id）---
  {
    method: 'GET',
    url: '/ragapps/compliance',
    handler: ({ query }) => {
      let rows = compliance.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      return pageOf(rows, Number(query.page ?? 1), Number(query.pageSize ?? 10))
    },
  },
  {
    method: 'POST',
    url: '/ragapps/compliance',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const row: Compliance = { ...(body as ComplianceForm), id: genId(), createdAt: now, updatedAt: now }
      compliance = [row, ...compliance]
      return row
    },
  },
  { method: 'GET', url: '/ragapps/compliance/:id', handler: ({ params }) => compliance.find((x) => x.id === params.id) ?? mockError(404, 'Not found') },
  {
    method: 'PUT',
    url: '/ragapps/compliance/:id',
    handler: ({ params, body }) => {
      const idx = compliance.findIndex((x) => x.id === params.id)
      if (idx < 0) mockError(404, 'Not found')
      compliance[idx] = { ...compliance[idx], ...(body as ComplianceForm), id: params.id, updatedAt: new Date().toISOString() }
      return compliance[idx]
    },
  },
  {
    method: 'DELETE',
    url: '/ragapps/compliance/:id',
    handler: ({ params }) => {
      compliance = compliance.filter((x) => x.id !== params.id)
      return null
    },
  },

  // --- 灰度实验 ---
  {
    method: 'GET',
    url: '/ragapps/ab-tests',
    handler: ({ query }) => {
      let rows = abTests.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      const st = String(query.status ?? '')
      if (st) rows = rows.filter((x) => x.status === st)
      return pageOf(rows, Number(query.page ?? 1), Number(query.pageSize ?? 10))
    },
  },
  {
    method: 'POST',
    url: '/ragapps/ab-tests',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const row: AbTest = { ...(body as AbTestForm), id: genId(), createdAt: now, updatedAt: now }
      abTests = [row, ...abTests]
      return row
    },
  },
  { method: 'GET', url: '/ragapps/ab-tests/:id', handler: ({ params }) => abTests.find((x) => x.id === params.id) ?? mockError(404, 'Not found') },
  {
    method: 'PUT',
    url: '/ragapps/ab-tests/:id',
    handler: ({ params, body }) => {
      const idx = abTests.findIndex((x) => x.id === params.id)
      if (idx < 0) mockError(404, 'Not found')
      abTests[idx] = { ...abTests[idx], ...(body as AbTestForm), id: params.id, updatedAt: new Date().toISOString() }
      return abTests[idx]
    },
  },
  {
    method: 'DELETE',
    url: '/ragapps/ab-tests/:id',
    handler: ({ params }) => {
      abTests = abTests.filter((x) => x.id !== params.id)
      return null
    },
  },

  // --- 发布 ---
  {
    method: 'POST',
    url: '/ragapps/:id/publish',
    handler: ({ params, body }) => {
      findApp(params.id)
      const b = (body ?? {}) as { channel?: string; expireAt?: string | null }
      const row = toPublish(params.id, b.channel || 'web', b.expireAt ?? null, genId())
      publishes = [row, ...publishes]
      return row
    },
  },
  {
    method: 'GET',
    url: '/ragapps/:id/publishes',
    handler: ({ params }) => {
      findApp(params.id)
      return publishes.filter((x) => x.appId === params.id)
    },
  },
  {
    method: 'DELETE',
    url: '/ragapps/publishes/:id',
    handler: ({ params }) => {
      publishes = publishes.filter((x) => x.id !== params.id)
      return null
    },
  },

  // --- 应用 ---
  {
    method: 'GET',
    url: '/ragapps',
    handler: ({ query }) => {
      let rows = apps.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw) || x.description.toLowerCase().includes(kw))
      const mode = String(query.mode ?? '')
      if (mode) rows = rows.filter((x) => x.mode === mode)
      rows.sort((a, b) => b.id.localeCompare(a.id))
      return pageOf(rows, Number(query.page ?? 1), Number(query.pageSize ?? 10))
    },
  },
  {
    method: 'POST',
    url: '/ragapps',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const row: Ragapp = { ...(body as RagappForm), id: genId(), createdAt: now, updatedAt: now }
      apps = [row, ...apps]
      return row
    },
  },
  {
    method: 'DELETE',
    url: '/ragapps',
    handler: ({ query }) => {
      const ids = String(query.ids ?? '').split(',').filter(Boolean)
      apps = apps.filter((x) => !ids.includes(x.id))
      publishes = publishes.filter((x) => !ids.includes(x.appId))
      return null
    },
  },
  { method: 'GET', url: '/ragapps/:id', handler: ({ params }) => findApp(params.id) },
  {
    method: 'PUT',
    url: '/ragapps/:id',
    handler: ({ params, body }) => {
      const cur = findApp(params.id)
      const next: Ragapp = { ...cur, ...(body as RagappForm), id: cur.id, updatedAt: new Date().toISOString() }
      apps = apps.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragapps/:id',
    handler: ({ params }) => {
      apps = apps.filter((x) => x.id !== params.id)
      publishes = publishes.filter((x) => x.appId !== params.id)
      return null
    },
  },
])
