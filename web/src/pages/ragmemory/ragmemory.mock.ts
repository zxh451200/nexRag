import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { MemoryForm, MemoryRow } from './api'

const T = '2025-03-01T10:00:00.000Z'

let rows: MemoryRow[] = [
  { id: '1895000000000000001', userRef: '1', content: '我叫张三，负责采购', tags: '身份', source: 'chat', hitCount: 3, expireAt: null, createdAt: T, updatedAt: T },
  { id: '1895000000000000002', userRef: '1', content: '报销单每月 25 号前提交', tags: '流程', source: 'manual', hitCount: 0, expireAt: null, createdAt: T, updatedAt: T },
]

const page = <X,>(list: X[], query: Record<string, any>) => {
  const p = Number(query.page ?? 1)
  const size = Number(query.pageSize ?? 10)
  return { list: list.slice((p - 1) * size, p * size), total: list.length, page: p, pageSize: size }
}

defineMock([
  {
    method: 'GET',
    url: '/ragchats/memories',
    handler: ({ query }) => {
      let list = rows.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      const ref = String(query.userRef ?? '').trim()
      if (kw) list = list.filter((x) => x.content.toLowerCase().includes(kw))
      if (ref) list = list.filter((x) => x.userRef === ref)
      list.sort((a, b) => b.id.localeCompare(a.id))
      return page(list, query)
    },
  },
  {
    method: 'POST',
    url: '/ragchats/memories',
    handler: ({ body }) => {
      const f = body as MemoryForm
      if (!f?.content?.trim()) mockError(400, 'content is required')
      const row: MemoryRow = { id: genId(), userRef: f.userRef?.trim() || '1', content: f.content.trim(), tags: f.tags?.trim() ?? '', source: 'manual', hitCount: 0, expireAt: null, createdAt: T, updatedAt: T }
      rows = [row, ...rows]
      return row
    },
  },
  {
    method: 'DELETE',
    url: '/ragchats/memories/:id',
    handler: ({ params }) => {
      rows = rows.filter((x) => x.id !== params.id)
      return { ok: true }
    },
  },
])
