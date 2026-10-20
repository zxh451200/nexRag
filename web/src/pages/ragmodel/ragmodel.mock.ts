import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { EmbeddingProfile, EmbeddingProfileForm, Model, ModelForm } from './api'

const T = '2025-03-01T10:00:00.000Z'

let items: Model[] = [
  { id: '1880000000000002001', kind: 'engine', name: 'RAGFlow 引擎', provider: 'ragflow', baseUrl: 'http://127.0.0.1:9380', model: '', apiKey: '********', dimension: 0, enabled: true, isDefault: true, createdAt: T, updatedAt: T },
  { id: '1880000000000002002', kind: 'embedding', name: 'BGE-M3', provider: 'tei', baseUrl: 'http://127.0.0.1:8080', model: 'bge-m3', apiKey: '', dimension: 1024, enabled: true, isDefault: true, createdAt: T, updatedAt: T },
]

let profiles: EmbeddingProfile[] = [
  { id: '1880000000000003001', name: 'BGE-M3 (TEI)', provider: 'tei', model: 'bge-m3', dimension: 1024, baseUrl: 'http://127.0.0.1:8080/v1', apiKey: '********', enabled: true, createdAt: T, updatedAt: T },
]

const find = (id: string) => items.find((x) => x.id === id) ?? mockError(404, 'Not found')
const findProfile = (id: string) => profiles.find((x) => x.id === id) ?? mockError(404, 'Not found')

defineMock([
  // Embedding Profile 规则必须排在 /ragmodels/:id 之前（同 method、同段数，先匹配先命中）。
  { method: 'GET', url: '/ragmodels/embedding-profiles', handler: () => profiles.slice().sort((a, b) => b.id.localeCompare(a.id)) },
  { method: 'GET', url: '/ragmodels/embedding-profiles/:pid', handler: ({ params }) => findProfile(params.pid) },
  {
    method: 'POST',
    url: '/ragmodels/embedding-profiles',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as EmbeddingProfileForm
      const row: EmbeddingProfile = { ...f, apiKey: f.apiKey ? '********' : '', id: genId(), createdAt: now, updatedAt: now }
      profiles = [row, ...profiles]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragmodels/embedding-profiles/:pid',
    handler: ({ params, body }) => {
      const cur = findProfile(params.pid)
      const f = body as EmbeddingProfileForm
      const next: EmbeddingProfile = { ...cur, ...f, apiKey: f.apiKey ? '********' : cur.apiKey, id: cur.id, updatedAt: new Date().toISOString() }
      profiles = profiles.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragmodels/embedding-profiles/:pid',
    handler: ({ params }) => {
      profiles = profiles.filter((x) => x.id !== params.pid)
      return null
    },
  },
  {
    method: 'GET',
    url: '/ragmodels',
    handler: ({ query }) => {
      let rows = items.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      const kind = String(query.kind ?? '')
      if (kind) rows = rows.filter((x) => x.kind === kind)
      rows.sort((a, b) => b.id.localeCompare(a.id))
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
    },
  },
  {
    method: 'POST',
    url: '/ragmodels/:id/test',
    handler: ({ params }) => {
      const m = find(params.id)
      // mock 环境无上游：llm/embedding/rerank 模拟一次成功的最小请求，其余类型后端暂不支持。
      if (m.kind === 'llm' || m.kind === 'embedding' || m.kind === 'rerank') {
        if (!m.baseUrl || !m.model) return { ok: false, kind: m.kind, model: m.model, latencyMs: 0, message: 'ragmodel.test.configIncomplete' }
        return { ok: true, kind: m.kind, model: m.model, latencyMs: 42, message: 'ragmodel.test.success' }
      }
      return { ok: false, kind: m.kind, model: m.model, latencyMs: 0, message: 'ragmodel.test.unsupported' }
    },
  },
  { method: 'GET', url: '/ragmodels/:id', handler: ({ params }) => find(params.id) },
  {
    method: 'POST',
    url: '/ragmodels',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as ModelForm
      const row: Model = { ...f, apiKey: f.apiKey ? '********' : '', id: genId(), createdAt: now, updatedAt: now }
      items = [...items, row]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragmodels/:id',
    handler: ({ params, body }) => {
      const cur = find(params.id)
      const f = body as ModelForm
      const next: Model = { ...cur, ...f, apiKey: f.apiKey ? '********' : cur.apiKey, id: cur.id, updatedAt: new Date().toISOString() }
      items = items.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragmodels/:id',
    handler: ({ params }) => {
      items = items.filter((x) => x.id !== params.id)
      return null
    },
  },
  {
    method: 'DELETE',
    url: '/ragmodels',
    handler: ({ query }) => {
      const ids = String(query.ids ?? '').split(',')
      items = items.filter((x) => !ids.includes(x.id))
      return null
    },
  },
])