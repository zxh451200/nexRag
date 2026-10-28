import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { AbTest, AbTestForm, Compliance, ComplianceForm, Publish, Ragapp, RagappForm, ScenarioTemplate, TemplateApplyResult } from './api'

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
    brandColor: '#2563eb',
    brandLogoUrl: '',
    hideBranding: false,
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
    brandColor: '',
    brandLogoUrl: '',
    hideBranding: false,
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

const templates: ScenarioTemplate[] = [
  { key: 'customer-service', name: '智能客服', category: 'customer-service', description: '面向外部客户的售前/售后答疑，回答附引用并可转人工', suggestKb: '客服知识库', suggestApp: '智能客服', systemPrompt: '你是企业客服助手。只能依据检索到的知识库内容作答，并逐条给出引用。', topk: 6, greeting: '您好，我是智能客服，请描述您的问题。', tags: ['客服', 'FAQ'], questions: ['退换货政策是什么？'] },
  { key: 'hr', name: 'HR 助手', category: 'hr', description: '面向员工的制度/假期/薪酬政策问答', suggestKb: '人事制度知识库', suggestApp: 'HR 助手', systemPrompt: '你是企业 HR 助手。依据人事制度知识库回答并给出出处。', topk: 5, greeting: '您好，我是 HR 助手。', tags: ['HR', '制度'], questions: ['年假有多少天？'] },
  { key: 'it-helpdesk', name: 'IT 帮助台', category: 'it', description: 'IT 自助排障：故障/账号/VPN/办公软件问题', suggestKb: 'IT 运维知识库', suggestApp: 'IT 帮助台', systemPrompt: '你是企业 IT 帮助台助手。依据运维知识库给出排障步骤。', topk: 6, greeting: '您好，我是 IT 帮助台。', tags: ['IT', '运维'], questions: ['VPN 连不上怎么办？'] },
  { key: 'contract', name: '合同助手', category: 'legal', description: '合同/法务条款问答，条款定位与摘要', suggestKb: '合同条款知识库', suggestApp: '合同助手', systemPrompt: '你是合同审阅辅助助手。依据合同条款知识库定位并摘要相关条款。', topk: 8, greeting: '您好，我是合同助手。', tags: ['合同', '法务'], questions: ['违约责任如何约定？'] },
  { key: 'aftersales', name: '售后支持', category: 'aftersales', description: '产品售后：安装/保修/维修/备件问题解答', suggestKb: '售后知识库', suggestApp: '售后支持', systemPrompt: '你是产品售后助手。依据售后知识库回答并附上出处。', topk: 6, greeting: '您好，我是售后支持。', tags: ['售后', '保修'], questions: ['保修期是多久？'] },
  { key: 'training', name: '培训助理', category: 'training', description: '内部培训：课程/认证/学习路径咨询', suggestKb: '培训知识库', suggestApp: '培训助理', systemPrompt: '你是企业内部培训助理。依据培训知识库回答并注明出处。', topk: 5, greeting: '您好，我是培训助理。', tags: ['培训', '学习'], questions: ['新员工必修哪些课？'] },
];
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

  // --- 场景模板（固定路径先于 /:id）---
  {
    method: 'GET',
    url: '/ragapps/templates',
    handler: () => templates,
  },
  {
    method: 'POST',
    url: '/ragapps/templates/:key/apply',
    handler: ({ params, body }) => {
      const tpl = templates.find((x) => x.key === params.key) ?? mockError(400, 'unknown template')
      const b = (body ?? {}) as { kbId?: string; kbName?: string; appName?: string; publish?: boolean }
      const now = new Date().toISOString()
      const kbId = b.kbId || genId()
      const row: Ragapp = {
        id: genId(),
        name: b.appName || tpl.suggestApp,
        description: tpl.description,
        mode: 'simple',
        kbIds: [kbId],
        systemPrompt: tpl.systemPrompt,
        model: '',
        topk: tpl.topk,
        workflowId: '0',
        greeting: tpl.greeting,
        brandColor: '',
        brandLogoUrl: '',
        hideBranding: false,
        enabled: true,
        createdAt: now,
        updatedAt: now,
      }
      apps = [row, ...apps]
      const out: TemplateApplyResult = { appId: row.id, kbId, appName: row.name, kbName: b.kbName || tpl.suggestKb, app: row }
      if (b.publish) {
        const pub = toPublish(row.id, 'web', null, genId())
        publishes = [pub, ...publishes]
        out.publish = pub
      }
      return out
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
