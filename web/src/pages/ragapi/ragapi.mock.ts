import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { ApiKeyCreated, ApiKeyForm, ApiKeyRow, Quota, QuotaForm } from './api'

const T = '2025-03-01T10:00:00.000Z'

let keys: ApiKeyRow[] = [
  { id: '1893000000000000001', name: '客服机器人', keyPrefix: 'sk-ab12cd', scopes: 'chat', kbIds: [], model: '', enabled: true, quotaDaily: 10000, expireAt: null, lastUsedAt: null, createdAt: T, updatedAt: T },
  { id: '1893000000000000002', name: '全量接口', keyPrefix: 'sk-ef34gh', scopes: 'chat,embeddings,rerank', kbIds: [], model: '', enabled: false, quotaDaily: 0, expireAt: null, lastUsedAt: null, createdAt: T, updatedAt: T },
]

let quotas: Quota[] = [
  { id: '1894000000000000001', scope: 'tenant', refId: '', dailyTokens: 1000000, dailyRequests: 10000, enabled: true, createdAt: T, updatedAt: T },
]

const findKey = (id: string) => keys.find((x) => x.id === id) ?? mockError(404, 'Not found')
const findQuota = (id: string) => quotas.find((x) => x.id === id) ?? mockError(404, 'Not found')
const page = <X,>(rows: X[], query: Record<string, any>) => {
  const p = Number(query.page ?? 1)
  const size = Number(query.pageSize ?? 10)
  return { list: rows.slice((p - 1) * size, p * size), total: rows.length, page: p, pageSize: size }
}

defineMock([
  { method: 'GET', url: '/ragapis/usage', handler: () => ({
    rows: [
      { day: new Date().toISOString().slice(0, 10), source: 'chat', model: 'bge-m3', requests: 42, promptTokens: 1200, completionTokens: 3400, totalTokens: 4600 },
      { day: new Date().toISOString().slice(0, 10), source: 'api', model: 'gpt-4o-mini', requests: 15, promptTokens: 800, completionTokens: 2100, totalTokens: 2900 },
    ],
    sum: { requests: 57, promptTokens: 2000, completionTokens: 5500, totalTokens: 7500 },
  }) },
  {
    method: 'GET',
    url: '/ragapis/keys',
    handler: ({ query }) => {
      let rows = keys.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      rows.sort((a, b) => b.id.localeCompare(a.id))
      return page(rows, query)
    },
  },
  { method: 'GET', url: '/ragapis/keys/:id', handler: ({ params }) => findKey(params.id) },
  {
    method: 'POST',
    url: '/ragapis/keys',
    handler: ({ body }): ApiKeyCreated => {
      const now = new Date().toISOString()
      const f = body as ApiKeyForm
      const row: ApiKeyRow = { ...f, id: genId(), keyPrefix: 'sk-' + Math.random().toString(36).slice(2, 8), lastUsedAt: null, createdAt: now, updatedAt: now }
      keys = [row, ...keys]
      return { ...row, key: 'sk-' + Math.random().toString(36).slice(2) + Math.random().toString(36).slice(2) }
    },
  },
  {
    method: 'PUT',
    url: '/ragapis/keys/:id',
    handler: ({ params, body }): ApiKeyCreated => {
      const cur = findKey(params.id)
      const next: ApiKeyRow = { ...cur, ...(body as ApiKeyForm), id: cur.id, keyPrefix: cur.keyPrefix, updatedAt: new Date().toISOString() }
      keys = keys.map((x) => (x.id === cur.id ? next : x))
      return { ...next, key: '' }
    },
  },
  { method: 'DELETE', url: '/ragapis/keys/:id', handler: ({ params }) => { keys = keys.filter((x) => x.id !== params.id); return null } },
  { method: 'DELETE', url: '/ragapis/keys', handler: ({ query }) => { const ids = String(query.ids ?? '').split(','); keys = keys.filter((x) => !ids.includes(x.id)); return null } },

  {
    method: 'GET',
    url: '/ragapis/quotas',
    handler: ({ query }) => {
      let rows = quotas.slice()
      if (query.scope) rows = rows.filter((x) => x.scope === query.scope)
      rows.sort((a, b) => b.id.localeCompare(a.id))
      return page(rows, query)
    },
  },
  { method: 'GET', url: '/ragapis/quotas/:id', handler: ({ params }) => findQuota(params.id) },
  {
    method: 'POST',
    url: '/ragapis/quotas',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const row: Quota = { ...(body as QuotaForm), id: genId(), createdAt: now, updatedAt: now }
      quotas = [row, ...quotas]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragapis/quotas/:id',
    handler: ({ params, body }) => {
      const cur = findQuota(params.id)
      const next: Quota = { ...cur, ...(body as QuotaForm), id: cur.id, updatedAt: new Date().toISOString() }
      quotas = quotas.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  { method: 'DELETE', url: '/ragapis/quotas/:id', handler: ({ params }) => { quotas = quotas.filter((x) => x.id !== params.id); return null } },
])