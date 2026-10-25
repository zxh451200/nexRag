import { defineMock, genId, mockError } from '@/framework/request/mock'
import type {
  Annotation,
  AnnotationForm,
  MultiImageForm,
  QAPair,
  QAPairForm,
  Ragdoc,
  RagdocForm,
  RagdocTag,
  SyncSource,
  SyncSourceForm,
  TagForm,
  UploadInitRequest,
} from './api'

const T = '2025-03-01T10:00:00.000Z'
const FUTURE = '2027-01-01T00:00:00.000Z'

let items: Ragdoc[] = [
  { id: '1880000000000001001', kbId: '1880000000000000001', title: '员工手册 2025', filename: 'handbook.pdf', contentType: 'application/pdf', size: 240000, contentHash: 'abc', version: 1, engineDocId: 'doc-1', status: 'done', progress: 1, chunkCount: 42, enabled: true, lastError: '', hasText: true, textChars: 46, textSource: 'file', expireAt: FUTURE, createdAt: T, updatedAt: T },
  { id: '1880000000000001002', kbId: '1880000000000000001', title: '考勤制度', filename: 'attendance.docx', contentType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', size: 88000, contentHash: 'def', version: 1, engineDocId: 'doc-2', status: 'running', progress: 0.4, chunkCount: 0, enabled: true, lastError: '', hasText: false, textChars: 0, textSource: '', expireAt: null, createdAt: T, updatedAt: T },
]

const texts: Record<string, { text: string; source: string }> = {
  '1880000000000001001': {
    text: '员工手册 2025\n\n一、考勤：工作日 9:00-18:00。\n二、年假：入职满一年 5 天，逐年递增。\n三、报销：提交发票后 3 个工作日到账。',
    source: 'file',
  },
}

let tags: RagdocTag[] = [
  { id: '1880000000000009001', documentId: '1880000000000001001', tag: '手册', createdAt: T },
  { id: '1880000000000009002', documentId: '1880000000000001001', tag: '人事', createdAt: T },
]

let qaPairs: QAPair[] = [
  { id: '1880000000000002001', kbId: '1880000000000000001', question: '年假有多少天？', answer: '入职满一年 5 天，逐年递增。', sourceDocId: '1880000000000001001', enabled: true, createdAt: T, updatedAt: T },
  { id: '1880000000000002002', kbId: '1880000000000000001', question: '如何申请报销？', answer: '在系统提交报销单并附发票。', sourceDocId: '', enabled: false, createdAt: T, updatedAt: T },
]

let annotations: Annotation[] = [
  { id: '1880000000000003001', messageId: '1880000000000008001', question: '试用期多久？', answer: '三个月。', corrected: '试用期为 3 个月，特殊岗位 6 个月。', status: 'done', createdAt: T, updatedAt: T },
  { id: '1880000000000003002', messageId: '', question: '加班如何调休？', answer: '按 1:1 折算。', corrected: '', status: 'pending', createdAt: T, updatedAt: T },
]

let syncSources: SyncSource[] = [
  { id: '1880000000000004001', kbId: '1880000000000000001', kind: 'confluence', name: 'Confluence 空间 A', config: { baseUrl: 'https://wiki.example.com', apiToken: '********' }, enabled: true, status: 'idle', lastSyncAt: null, intervalSec: 86400, createdAt: T, updatedAt: T },
]

const find = (id: string) => items.find((x) => x.id === id) ?? mockError(404, 'Not found')
const findQaPair = (id: string) => qaPairs.find((x) => x.id === id) ?? mockError(404, 'Not found')
const findAnnotation = (id: string) => annotations.find((x) => x.id === id) ?? mockError(404, 'Not found')
const findSyncSource = (id: string) => syncSources.find((x) => x.id === id) ?? mockError(404, 'Not found')

// 分片上传会话（前端 mock 无请求/响应头，故用累计字节数模拟 offset）
interface MockUpload {
  kbId: string
  title: string
  filename: string
  contentType: string
  length: number
  offset: number
}
const uploads: Record<string, MockUpload> = {}
const findUpload = (id: string) => uploads[id] ?? mockError(404, 'Not found')
// autoTagsFor 是前端 mock 的启发式标签（与后端 autotag 行为类似，仅用于演示）。
function autoTagsFor(title: string): string[] {
  const t = title.toLowerCase()
  const out: string[] = []
  if (t.includes('手册') || t.includes('制度') || t.includes('规定')) out.push('制度')
  if (t.includes('考勤') || t.includes('请假') || t.includes('流程')) out.push('流程')
  if (t.includes('报销') || t.includes('发票') || t.includes('财务') || t.includes('预算')) out.push('财务')
  if (t.includes('合同') || t.includes('协议')) out.push('合同')
  for (const w of title.split(/[\s,，、。.:：;；\\]+/)) {
    if (w.length >= 2) out.push(w)
    if (out.length >= 5) break
  }
  return Array.from(new Set(out)).slice(0, 5)
}

function pageRows<T>(rows: T[], query: Record<string, any>) {
  const page = Number(query.page ?? 1)
  const pageSize = Number(query.pageSize ?? 10)
  return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
}

defineMock([
  // ---- 静态段优先于 /ragdocs/:id ----
  {
    method: 'GET',
    url: '/ragdocs/qa-pairs',
    handler: ({ query }) => {
      let rows = qaPairs.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.question.toLowerCase().includes(kw))
      const kbId = String(query.kbId ?? '')
      if (kbId) rows = rows.filter((x) => x.kbId === kbId)
      rows.sort((a, b) => b.id.localeCompare(a.id))
      return pageRows(rows, query)
    },
  },
  {
    method: 'GET',
    url: '/ragdocs/annotations',
    handler: ({ query }) => {
      let rows = annotations.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.question.toLowerCase().includes(kw))
      const status = String(query.status ?? '')
      if (status) rows = rows.filter((x) => x.status === status)
      rows.sort((a, b) => b.id.localeCompare(a.id))
      return pageRows(rows, query)
    },
  },
  {
    method: 'GET',
    url: '/ragdocs/sync-sources',
    handler: ({ query }) => {
      let rows = syncSources.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      const kbId = String(query.kbId ?? '')
      if (kbId) rows = rows.filter((x) => x.kbId === kbId)
      rows.sort((a, b) => b.id.localeCompare(a.id))
      return pageRows(rows, query)
    },
  },

  // ---- 文档 ----
  {
    method: 'GET',
    url: '/ragdocs',
    handler: ({ query }) => {
      let rows = items.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.title.toLowerCase().includes(kw))
      const kbId = String(query.kbId ?? '')
      if (kbId) rows = rows.filter((x) => x.kbId === kbId)
      const expired = String(query.expired ?? '')
      if (expired === 'true') rows = rows.filter((x) => !!x.expireAt && new Date(x.expireAt).getTime() < Date.now())
      if (expired === 'false') rows = rows.filter((x) => !x.expireAt || new Date(x.expireAt).getTime() >= Date.now())
      rows.sort((a, b) => b.id.localeCompare(a.id))
      return pageRows(rows, query)
    },
  },
  { method: 'GET', url: '/ragdocs/:id', handler: ({ params }) => find(params.id) },
  { method: 'GET', url: '/ragdocs/:id/chunks', handler: ({ params }) =>
      find(params.id).chunkCount
        ? Array.from({ length: Math.min(find(params.id).chunkCount, 5) }, (_, i) => ({ id: `c${i}`, content: `分块内容示例 ${i + 1}`, enabled: true, index: i }))
        : [],
  },
  {
    method: 'GET',
    url: '/ragdocs/:id/text',
    handler: ({ params }) => {
      find(params.id)
      const t = texts[params.id] ?? { text: '', source: '' }
      return { text: t.text, source: t.source, chars: t.text.length }
    },
  },
  {
    method: 'PUT',
    url: '/ragdocs/:id/text',
    handler: ({ params, body }) => {
      const cur = find(params.id)
      const f = body as { text?: string; reingest?: boolean }
      const text = f.text ?? ''
      texts[params.id] = { text, source: text.trim() ? 'manual' : '' }
      const next: Ragdoc = {
        ...cur,
        hasText: text.trim().length > 0,
        textChars: text.length,
        textSource: text.trim() ? 'manual' : '',
        status: f.reingest ? 'done' : cur.status,
        progress: f.reingest ? 1 : cur.progress,
        chunkCount: f.reingest ? Math.max(1, Math.ceil(text.length / 200)) : cur.chunkCount,
        updatedAt: new Date().toISOString(),
      }
      items = items.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'POST',
    url: '/ragdocs/multi-image',
    handler: ({ body }) => {
      const f = body as MultiImageForm
      const now = new Date().toISOString()
      const text = (f.images ?? []).map((img, i) => `[图片 ${i + 1}: ${img.filename}] 识别到的文字示例`).join('\n\n')
      const row: Ragdoc = {
        id: genId(), kbId: f.kbId, title: f.title, filename: 'multi-image.txt', contentType: 'text/plain',
        size: (f.images ?? []).reduce((n, img) => n + Math.floor((img.content?.length ?? 0) * 0.75), 0),
        contentHash: 'multi', version: 1, engineDocId: `doc-${Date.now()}`, status: 'done', progress: 1,
        chunkCount: Math.max(1, Math.ceil(text.length / 200)), enabled: true, lastError: '',
        hasText: true, textChars: text.length, textSource: 'ocr', expireAt: f.expireAt ?? null, createdAt: now, updatedAt: now,
      }
      items = [row, ...items]
      texts[row.id] = { text, source: 'ocr' }
      return row
    },
  },
  {
    method: 'POST',
    url: '/ragdocs',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as RagdocForm
      const row: Ragdoc = { id: genId(), kbId: f.kbId, title: f.title, filename: f.filename, contentType: f.contentType, size: Math.floor(f.content.length * 0.75), contentHash: 'new', version: 1, engineDocId: `doc-${Date.now()}`, status: 'running', progress: 0.1, chunkCount: 0, enabled: true, lastError: '', hasText: false, textChars: 0, textSource: '', expireAt: f.expireAt ?? null, createdAt: now, updatedAt: now }
      items = [...items, row]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragdocs/:id',
    handler: ({ params, body }) => {
      const cur = find(params.id)
      const next: Ragdoc = { ...cur, ...(body as RagdocForm), id: cur.id, updatedAt: new Date().toISOString() }
      items = items.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'POST',
    url: '/ragdocs/:id/refresh',
    handler: ({ params }) => {
      const cur = find(params.id)
      const next: Ragdoc = { ...cur, status: 'done', progress: 1, chunkCount: cur.chunkCount || 12, updatedAt: new Date().toISOString() }
      items = items.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragdocs/:id',
    handler: ({ params }) => {
      items = items.filter((x) => x.id !== params.id)
      return null
    },
  },
  {
    method: 'DELETE',
    url: '/ragdocs',
    handler: ({ query }) => {
      const ids = String(query.ids ?? '').split(',')
      items = items.filter((x) => !ids.includes(x.id))
      return null
    },
  },

  // ---- 自动标签 ----
  {
    method: 'POST',
    url: '/ragdocs/auto-tag',
    handler: ({ body }) => {
      const ids = (body as { ids?: string[] })?.ids ?? []
      const added: Record<string, string[]> = {}
      let total = 0
      for (const id of ids.slice(0, 50)) {
        const row = items.find((x) => x.id === id)
        if (!row) continue
        const existing = new Set(tags.filter((x) => x.documentId === id).map((x) => x.tag.toLowerCase()))
        const fresh = autoTagsFor(row.title).filter((t) => !existing.has(t.toLowerCase()))
        for (const t of fresh) tags = [...tags, { id: genId(), documentId: id, tag: t, createdAt: new Date().toISOString() }]
        added[id] = fresh
        total += fresh.length
      }
      return { total, added }
    },
  },
  {
    method: 'POST',
    url: '/ragdocs/:id/auto-tag',
    handler: ({ params }) => {
      const row = find(params.id)
      const existing = new Set(tags.filter((x) => x.documentId === row.id).map((x) => x.tag.toLowerCase()))
      const fresh = autoTagsFor(row.title).filter((t) => !existing.has(t.toLowerCase()))
      for (const t of fresh) tags = [...tags, { id: genId(), documentId: row.id, tag: t, createdAt: new Date().toISOString() }]
      return { added: fresh }
    },
  },
  // ---- 文档标签 ----
  { method: 'GET', url: '/ragdocs/:id/tags', handler: ({ params }) => tags.filter((x) => x.documentId === params.id) },
  {
    method: 'POST',
    url: '/ragdocs/:id/tags',
    handler: ({ params, body }) => {
      const tag = String((body as TagForm)?.tag ?? '').trim()
      if (!tag) mockError(400, 'tag is required')
      if (tags.some((x) => x.documentId === params.id && x.tag === tag)) mockError(400, 'tag already exists')
      const row: RagdocTag = { id: genId(), documentId: params.id, tag, createdAt: new Date().toISOString() }
      tags = [...tags, row]
      return row
    },
  },
  {
    method: 'DELETE',
    url: '/ragdocs/:id/tags',
    handler: ({ params, query }) => {
      const tag = String(query.tag ?? '')
      tags = tags.filter((x) => !(x.documentId === params.id && x.tag === tag))
      return null
    },
  },

  // ---- QA 对 ----
  {
    method: 'POST',
    url: '/ragdocs/qa-pairs',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as QAPairForm
      const row: QAPair = { id: genId(), kbId: f.kbId, question: f.question, answer: f.answer, sourceDocId: f.sourceDocId, enabled: f.enabled, createdAt: now, updatedAt: now }
      qaPairs = [row, ...qaPairs]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragdocs/qa-pairs/:id',
    handler: ({ params, body }) => {
      const cur = findQaPair(params.id)
      const next: QAPair = { ...cur, ...(body as QAPairForm), id: cur.id, updatedAt: new Date().toISOString() }
      qaPairs = qaPairs.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragdocs/qa-pairs/:id',
    handler: ({ params }) => {
      qaPairs = qaPairs.filter((x) => x.id !== params.id)
      return null
    },
  },

  // ---- 标注 ----
  {
    method: 'POST',
    url: '/ragdocs/annotations',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as AnnotationForm
      const row: Annotation = { id: genId(), messageId: f.messageId, question: f.question, answer: f.answer, corrected: f.corrected, status: f.status || 'pending', createdAt: now, updatedAt: now }
      annotations = [row, ...annotations]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragdocs/annotations/:id',
    handler: ({ params, body }) => {
      const cur = findAnnotation(params.id)
      const next: Annotation = { ...cur, ...(body as AnnotationForm), id: cur.id, updatedAt: new Date().toISOString() }
      annotations = annotations.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragdocs/annotations/:id',
    handler: ({ params }) => {
      annotations = annotations.filter((x) => x.id !== params.id)
      return null
    },
  },

  // ---- 数据源 ----
  {
    method: 'POST',
    url: '/ragdocs/sync-sources',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as SyncSourceForm
      const row: SyncSource = { id: genId(), kbId: f.kbId, kind: f.kind, name: f.name, config: f.config, enabled: f.enabled ?? true, status: 'idle', lastSyncAt: null, intervalSec: f.intervalSec ?? 86400, createdAt: now, updatedAt: now }
      syncSources = [row, ...syncSources]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragdocs/sync-sources/:id',
    handler: ({ params, body }) => {
      const cur = findSyncSource(params.id)
      const f = body as SyncSourceForm
      const next: SyncSource = { ...cur, ...f, id: cur.id, updatedAt: new Date().toISOString(), enabled: f.enabled ?? cur.enabled, intervalSec: f.intervalSec ?? cur.intervalSec }
      syncSources = syncSources.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragdocs/sync-sources/:id',
    handler: ({ params }) => {
      syncSources = syncSources.filter((x) => x.id !== params.id)
      return null
    },
  },
  {
    method: 'POST',
    url: '/ragdocs/sync-sources/:id/run',
    handler: ({ params }) => {
      const cur = findSyncSource(params.id)
      const next: SyncSource = { ...cur, status: 'idle', lastSyncAt: new Date().toISOString(), updatedAt: new Date().toISOString() }
      syncSources = syncSources.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },

  // ---- 大文件分片上传 ----
  {
    method: 'POST',
    url: '/ragdocs/upload-init',
    handler: ({ body }) => {
      const f = body as UploadInitRequest
      const uploadId = `up-${genId()}`
      uploads[uploadId] = { kbId: f.kbId, title: f.title, filename: f.filename, contentType: f.contentType, length: f.size, offset: 0 }
      return { uploadId, expiresIn: 3600 }
    },
  },
  {
    // PATCH/HEAD 不在 MockMethod 联合类型内，运行时按大写方法名匹配即可
    method: 'PATCH' as never,
    url: '/ragdocs/upload/:uploadId',
    handler: ({ params, body }) => {
      const up = findUpload(params.uploadId)
      const size = typeof (body as Blob | undefined)?.size === 'number' ? (body as Blob).size : 0
      up.offset = Math.min(up.length, up.offset + size)
      const done = up.offset >= up.length
      let documentId = ''
      if (done) {
        const now = new Date().toISOString()
        documentId = genId()
        const row: Ragdoc = { id: documentId, kbId: up.kbId, title: up.title || up.filename, filename: up.filename, contentType: up.contentType, size: up.length, contentHash: 'upload', version: 1, engineDocId: `doc-${documentId}`, status: 'running', progress: 0.1, chunkCount: 0, enabled: true, lastError: '', hasText: false, textChars: 0, textSource: '', expireAt: null, createdAt: now, updatedAt: now }
        items = [row, ...items]
        delete uploads[params.uploadId]
      }
      return { offset: up.offset, done, documentId }
    },
  },
  {
    method: 'HEAD' as never,
    url: '/ragdocs/upload/:uploadId',
    handler: ({ params }) => {
      const up = findUpload(params.uploadId)
      return { offset: up.offset, length: up.length }
    },
  },
  {
    method: 'DELETE',
    url: '/ragdocs/upload/:uploadId',
    handler: ({ params }) => {
      delete uploads[params.uploadId]
      return null
    },
  },

  // ---- 文档下载 ----
  {
    method: 'GET',
    url: '/ragdocs/:id/download',
    handler: ({ params }) => ({
      url: URL.createObjectURL(new Blob([`mock download: ${find(params.id).title}`], { type: 'text/plain' })),
      expiresIn: 300,
    }),
  },
])