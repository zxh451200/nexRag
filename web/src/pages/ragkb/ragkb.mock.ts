import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { Approval, ApprovalForm, Kb, KbForm, KbShare, Member, MemberForm, ShareForm, SharedKb } from './api'

const T = '2025-03-01T10:00:00.000Z'
const DEMO_USER = '1880000000000000009'

let items: Kb[] = [
  { id: '1880000000000000001', name: '员工手册库', description: 'HR 制度与员工手册', engineDatasetId: 'ds-1', embeddingModel: 'bge-m3', chunkMethod: 'naive', chunkTokenNum: 512, similarity: 0.2, vectorWeight: 0.3, docCount: 12, status: 'ready', createdAt: T, updatedAt: T },
  { id: '1880000000000000002', name: '产品知识库', description: '产品文档与 FAQ', engineDatasetId: '', embeddingModel: 'bge-m3', chunkMethod: 'qa', chunkTokenNum: 256, similarity: 0.2, vectorWeight: 0.3, docCount: 0, status: 'pending', createdAt: T, updatedAt: T },
]

const KB1 = items[0].id

let members: Member[] = [
  { id: '1880000000000000101', kbId: KB1, subjectType: 'user', subjectId: DEMO_USER, role: 'owner', createdAt: T, updatedAt: T },
  { id: '1880000000000000102', kbId: KB1, subjectType: 'role', subjectId: '1880000000000000201', role: 'editor', createdAt: T, updatedAt: T },
]

let approvals: Approval[] = [
  { id: '1880000000000000301', kbId: KB1, docId: '1880000000000000401', action: 'publish', status: 'pending', applicantId: DEMO_USER, approverId: '', reason: '新版本发布', note: '', decidedAt: null, createdAt: T, updatedAt: T },
  { id: '1880000000000000302', kbId: KB1, docId: '0', action: 'offline', status: 'approved', applicantId: DEMO_USER, approverId: '1880000000000000008', reason: '内容过期下线', note: '', decidedAt: T, createdAt: T, updatedAt: T },
]

let shares: KbShare[] = [
  { id: '1880000000000000501', kbId: KB1, targetTenantId: '2', permission: 'read', enabled: true, remark: 'cross-tenant read-only demo', createdAt: T, updatedAt: T },
]

const received: SharedKb[] = [
  { id: '1880000000000000901', name: 'Partner product KB', description: 'read-only KB shared by another tenant', tenantId: '2', permission: 'read', shareId: '1880000000000000501' },
]

const find = (id: string) => items.find((x) => x.id === id) ?? mockError(404, 'Not found')

defineMock([
  // ---- cross-tenant sharing (static /ragkbs/shared must precede /ragkbs/:id) ----
  {
    method: 'GET',
    url: '/ragkbs/shared',
    handler: () => received,
  },
  {
    method: 'GET',
    url: '/ragkbs/:id/shares',
    handler: ({ params }) => shares.filter((x) => x.kbId === params.id),
  },
  {
    method: 'POST',
    url: '/ragkbs/:id/shares',
    handler: ({ params, body }) => {
      if (!find(params.id)) mockError(404, 'Not found')
      const f = body as ShareForm
      const now = new Date().toISOString()
      const exists = shares.find((x) => x.kbId === params.id && x.targetTenantId === f.targetTenantId)
      if (exists) {
        const next: KbShare = { ...exists, permission: f.permission || 'read', enabled: true, remark: f.remark ?? '', updatedAt: now }
        shares = shares.map((x) => (x.id === exists.id ? next : x))
        return next
      }
      const row: KbShare = {
        id: genId(),
        kbId: params.id,
        targetTenantId: f.targetTenantId,
        permission: f.permission || 'read',
        enabled: true,
        remark: f.remark ?? '',
        createdAt: now,
        updatedAt: now,
      }
      shares = [...shares, row]
      return row
    },
  },
  {
    method: 'DELETE',
    url: '/ragkbs/:id/shares/:shareId',
    handler: ({ params }) => {
      shares = shares.filter((x) => !(x.id === params.shareId && x.kbId === params.id))
      return null
    },
  },

  {
    method: 'GET',
    url: '/ragkbs',
    handler: ({ query }) => {
      let rows = items.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      rows.sort((a, b) => b.id.localeCompare(a.id))
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
    },
  },

  // ---- 审批流（静态段必须排在 /ragkbs/:id 之前，否则会被参数路由吃掉）----
  {
    method: 'GET',
    url: '/ragkbs/approvals',
    handler: ({ query }) => {
      let rows = approvals.slice()
      const status = String(query.status ?? '').trim()
      if (status) rows = rows.filter((x) => x.status === status)
      rows.sort((a, b) => b.id.localeCompare(a.id))
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
    },
  },
  {
    method: 'POST',
    url: '/ragkbs/approvals',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as ApprovalForm
      void find(f.kbId)
      const row: Approval = {
        id: genId(),
        kbId: f.kbId,
        docId: f.docId || '0',
        action: f.action,
        status: 'pending',
        applicantId: DEMO_USER,
        approverId: '',
        reason: f.reason ?? '',
        note: '',
        decidedAt: null,
        createdAt: now,
        updatedAt: now,
      }
      approvals = [row, ...approvals]
      return row
    },
  },
  {
    method: 'POST',
    url: '/ragkbs/approvals/:id/approve',
    handler: ({ params }) => {
      const cur = approvals.find((x) => x.id === params.id) ?? mockError(404, 'Not found')
      if (cur.status !== 'pending') mockError(400, 'approval already decided')
      const now = new Date().toISOString()
      const next: Approval = { ...cur, status: 'approved', approverId: DEMO_USER, decidedAt: now, updatedAt: now }
      approvals = approvals.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'POST',
    url: '/ragkbs/approvals/:id/reject',
    handler: ({ params, body }) => {
      const cur = approvals.find((x) => x.id === params.id) ?? mockError(404, 'Not found')
      if (cur.status !== 'pending') mockError(400, 'approval already decided')
      const now = new Date().toISOString()
      const next: Approval = { ...cur, status: 'rejected', approverId: DEMO_USER, note: String((body as { note?: string })?.note ?? ''), decidedAt: now, updatedAt: now }
      approvals = approvals.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },

  // ---- 成员 / ACL ----
  {
    method: 'GET',
    url: '/ragkbs/:id/members',
    handler: ({ params }) => members.filter((x) => x.kbId === params.id),
  },
  {
    method: 'POST',
    url: '/ragkbs/:id/members',
    handler: ({ params, body }) => {
      if (!find(params.id)) mockError(404, 'Not found')
      const f = body as MemberForm
      const exists = members.some((x) => x.kbId === params.id && x.subjectType === f.subjectType && x.subjectId === f.subjectId)
      if (exists) mockError(400, 'member already exists')
      const now = new Date().toISOString()
      const row: Member = { id: genId(), kbId: params.id, subjectType: f.subjectType, subjectId: f.subjectId, role: f.role, createdAt: now, updatedAt: now }
      members = [...members, row]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragkbs/:id/members/:memberId',
    handler: ({ params, body }) => {
      const cur = members.find((x) => x.id === params.memberId && x.kbId === params.id) ?? mockError(404, 'Not found')
      const next: Member = { ...cur, role: String((body as { role?: string })?.role ?? cur.role), updatedAt: new Date().toISOString() }
      members = members.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragkbs/:id/members/:memberId',
    handler: ({ params }) => {
      members = members.filter((x) => !(x.id === params.memberId && x.kbId === params.id))
      return null
    },
  },

  // ---- 知识库 ----
  { method: 'GET', url: '/ragkbs/:id', handler: ({ params }) => find(params.id) },
  {
    method: 'POST',
    url: '/ragkbs',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as KbForm
      const row: Kb = { ...f, id: genId(), engineDatasetId: '', docCount: 0, status: 'pending', createdAt: now, updatedAt: now }
      items = [...items, row]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragkbs/:id',
    handler: ({ params, body }) => {
      const cur = find(params.id)
      const next: Kb = { ...cur, ...(body as KbForm), id: cur.id, updatedAt: new Date().toISOString() }
      items = items.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'POST',
    url: '/ragkbs/:id/sync',
    handler: ({ params }) => {
      const cur = find(params.id)
      const next: Kb = { ...cur, status: 'ready', engineDatasetId: cur.engineDatasetId || `ds-${cur.id.slice(-4)}`, updatedAt: new Date().toISOString() }
      items = items.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragkbs/:id',
    handler: ({ params }) => {
      items = items.filter((x) => x.id !== params.id)
      return null
    },
  },
  {
    method: 'DELETE',
    url: '/ragkbs',
    handler: ({ query }) => {
      const ids = String(query.ids ?? '').split(',')
      items = items.filter((x) => !ids.includes(x.id))
      return null
    },
  },
])
