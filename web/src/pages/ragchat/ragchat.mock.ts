import { defineMock, genId, mockError, sleep } from '@/framework/request/mock'
import type {
  AnswerTrace,
  ChatMessage,
  Citation,
  Conversation,
  ConversationForm,
  PromptForm,
  PromptTemplate,
  Ticket,
  TicketNote,
  TicketUpdateForm,
} from './api'
import type { StreamEvent, StreamOptions } from './api'

const T = '2026-04-01T10:00:00.000Z'

let conversations: Conversation[] = [
  {
    id: '1880000000000000101',
    title: '报销流程如何申请？',
    kbIds: ['1880000000000000001'],
    appId: '0',
    userId: '1',
    messageCount: 2,
    status: 'active',
    lastMessageAt: T,
    createdAt: T,
    updatedAt: T,
  },
  {
    id: '1880000000000000102',
    title: '产品保修期是多久？',
    kbIds: ['1880000000000000001'],
    appId: '0',
    userId: '1',
    messageCount: 4,
    status: 'active',
    lastMessageAt: T,
    createdAt: T,
    updatedAt: T,
  },
]

const messages: Record<string, ChatMessage[]> = {
  '1880000000000000101': [
    {
      id: '1880000000000000201',
      conversationId: '1880000000000000101',
      role: 'user',
      content: '报销流程如何申请？',
      citations: [],
      tokens: 0,
      latencyMs: 0,
      feedback: '',
      feedbackComment: '',
      guardHit: '',
      createdAt: T,
    },
    {
      id: '1880000000000000202',
      conversationId: '1880000000000000101',
      role: 'assistant',
      content: '在「费用报销」中新建单据，填写费用类型与金额，上传发票后提交给直属主管审批即可。引用资料 [1]。',
      citations: [
        { documentId: '3001', chunkId: '4001', content: '员工报销指引：新建单据 -> 上传发票 -> 主管审批 -> 财务复核。', score: 0.86 },
      ],
      tokens: 48,
      latencyMs: 720,
      feedback: '',
      feedbackComment: '',
      guardHit: '',
      createdAt: T,
    },
  ],
  '1880000000000000102': [
    {
      id: '1880000000000000203',
      conversationId: '1880000000000000102',
      role: 'user',
      content: '产品保修期是多久？',
      citations: [],
      tokens: 0,
      latencyMs: 0,
      feedback: '',
      feedbackComment: '',
      guardHit: '',
      createdAt: T,
    },
    {
      id: '1880000000000000204',
      conversationId: '1880000000000000102',
      role: 'assistant',
      content: '标准保修期为自购买之日起 12 个月。',
      citations: [],
      tokens: 20,
      latencyMs: 500,
      feedback: 'up',
      feedbackComment: '',
      guardHit: '',
      createdAt: T,
    },
  ],
}

let prompts: PromptTemplate[] = [
  {
    id: '1880000000000000301',
    name: '默认客服',
    scene: 'chat',
    systemPrompt: '你是企业内部知识库助手，依据资料回答，无依据不编造，引用用 [n] 标注。',
    enabled: true,
    createdAt: T,
    updatedAt: T,
  },
  {
    id: '1880000000000000302',
    name: '简洁模式',
    scene: 'chat',
    systemPrompt: '用不超过三句话回答，先给结论。',
    enabled: false,
    createdAt: T,
    updatedAt: T,
  },
]

let tickets: Ticket[] = [
  {
    id: '1880000000000000401',
    conversationId: '1880000000000000102',
    question: '产品保修期是多久？需要寄回维修吗？',
    status: 'open',
    assigneeId: '0',
    channel: 'web',
    note: '客户希望人工确认维修地址',
    channelId: '0',
    externalUser: '',
    replyTarget: '',
    replyable: false,
    slaDueAt: '2026-04-01T11:00:00.000Z',
    slaStatus: 'pending',
    createdAt: T,
    updatedAt: T,
  },
]

const findConversation = (id: string) => conversations.find((c) => c.id === id) ?? mockError(404, 'Not found')
const findMessage = (id: string): ChatMessage | undefined =>
  Object.values(messages).flat().find((m) => m.id === id)
const findTicket = (id: string) => tickets.find((t) => t.id === id) ?? mockError(404, 'Not found')
const findPrompt = (id: string) => prompts.find((p) => p.id === id) ?? mockError(404, 'Not found')

let ticketNotes: TicketNote[] = []

function push(conversationId: string, msg: ChatMessage) {
  messages[conversationId] = [...(messages[conversationId] ?? []), msg]
}

/** 供 mock 流式回答把消息写入内存 store（页面在 done 后会重新拉取详情）。 */
export function appendMockMessage(conversationId: string, msg: ChatMessage) {
  push(conversationId, msg)
}

defineMock([
  {
    method: 'GET',
    url: '/ragchats/conversations',
    handler: ({ query }) => {
      let rows = conversations.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((c) => c.title.toLowerCase().includes(kw))
      rows.sort((a, b) => b.id.localeCompare(a.id))
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
    },
  },
  {
    method: 'POST',
    url: '/ragchats/conversations',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as ConversationForm
      const row: Conversation = {
        id: genId(),
        title: f.title?.trim() || '新会话',
        kbIds: f.kbIds ?? [],
        appId: '0',
        userId: '1',
        messageCount: 0,
        status: 'active',
        lastMessageAt: null,
        createdAt: now,
        updatedAt: now,
      }
      conversations = [row, ...conversations]
      messages[row.id] = []
      return row
    },
  },
  {
    method: 'GET',
    url: '/ragchats/conversations/:id',
    handler: ({ params }) => {
      const conv = findConversation(params.id)
      return { conversation: conv, messages: messages[conv.id] ?? [] }
    },
  },
  {
    method: 'DELETE',
    url: '/ragchats/conversations/:id',
    handler: ({ params }) => {
      conversations = conversations.filter((c) => c.id !== params.id)
      delete messages[params.id]
      return null
    },
  },
  { method: 'GET', url: '/ragchats/prompts', handler: () => prompts },
  {
    method: 'POST',
    url: '/ragchats/prompts',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as PromptForm
      const row: PromptTemplate = {
        id: genId(),
        name: f.name,
        scene: f.scene ?? '',
        systemPrompt: f.systemPrompt ?? '',
        enabled: f.enabled ?? true,
        createdAt: now,
        updatedAt: now,
      }
      prompts = [row, ...prompts]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragchats/prompts/:id',
    handler: ({ params, body }) => {
      const cur = findPrompt(params.id)
      const f = body as PromptForm
      const next: PromptTemplate = {
        ...cur,
        name: f.name ?? cur.name,
        scene: f.scene ?? cur.scene,
        systemPrompt: f.systemPrompt ?? cur.systemPrompt,
        enabled: f.enabled ?? cur.enabled,
        updatedAt: new Date().toISOString(),
      }
      prompts = prompts.map((p) => (p.id === cur.id ? next : p))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragchats/prompts/:id',
    handler: ({ params }) => {
      prompts = prompts.filter((p) => p.id !== params.id)
      return null
    },
  },
  {
    method: 'POST',
    url: '/ragchats/messages/:id/feedback',
    handler: ({ params, body }) => {
      const msg = findMessage(params.id)
      if (!msg) return mockError(404, 'Not found')
      msg.feedback = String((body as { rating?: string }).rating ?? '')
      return null
    },
  },
  {
    method: 'POST',
    url: '/ragchats/conversations/:id/ticket',
    handler: ({ params, body }) => {
      const conv = findConversation(params.id)
      const now = new Date().toISOString()
      const f = body as { question?: string; note?: string }
      const row: Ticket = {
        id: genId(),
        conversationId: conv.id,
        question: f.question?.trim() || conv.title,
        status: 'open',
        assigneeId: '0',
        channel: 'web',
        note: f.note ?? '',
        channelId: '0',
        externalUser: '',
        replyTarget: '',
        replyable: false,
        slaDueAt: new Date(Date.now() + 60 * 60 * 1000).toISOString(),
        slaStatus: 'pending',
        createdAt: now,
        updatedAt: now,
      }
      tickets = [row, ...tickets]
      return row
    },
  },
  {
    method: 'GET',
    url: '/ragchats/tickets',
    handler: ({ query }) => {
      let rows = tickets.slice()
      const st = String(query.status ?? '').trim()
      if (st) rows = rows.filter((t) => t.status === st)
      const ch = String(query.channel ?? '').trim()
      if (ch) rows = rows.filter((t) => t.channel === ch)
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((t) => t.question.toLowerCase().includes(kw))
      rows.sort((a, b) => b.id.localeCompare(a.id))
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
    },
  },
  {
    method: 'PUT',
    url: '/ragchats/tickets/:id',
    handler: ({ params, body }) => {
      const cur = findTicket(params.id)
      const f = body as TicketUpdateForm
      const next: Ticket = {
        ...cur,
        status: f.status ?? cur.status,
        assigneeId: f.assigneeId ?? cur.assigneeId,
        updatedAt: new Date().toISOString(),
      }
      tickets = tickets.map((t) => (t.id === cur.id ? next : t))
      return next
    },
  },
  {
    method: 'POST',
    url: '/ragchats/tickets/:id/reply',
    handler: ({ params, body }) => {
      const cur = findTicket(params.id)
      const content = String((body as { content?: string })?.content ?? '').trim()
      if (!content) return mockError(400, 'empty reply')
      const now = new Date().toISOString()
      tickets = tickets.map((t) => (t.id === cur.id ? { ...t, status: t.status === 'open' ? 'processing' : t.status, assigneeId: t.assigneeId || '1890000000000000001', updatedAt: now } : t))
      return { id: genId(), conversationId: cur.conversationId, role: 'agent', content, citations: [], tokens: content.length, latencyMs: 0, feedback: '', feedbackComment: '', guardHit: '', createdAt: now }
    },
  },
  {
    method: 'POST',
    url: '/ragchats/tickets/:id/resend',
    handler: ({ params }) => {
      const cur = findTicket(params.id)
      if (!cur.replyable) return mockError(400, 'ticket has no channel reply target')
      const at = new Date().toISOString()
      const next: Ticket = { ...cur, delivery: { status: 'replied', at }, updatedAt: at }
      tickets = tickets.map((t) => (t.id === cur.id ? next : t))
      return next.delivery
    },
  },
  {
    method: 'POST',
    url: '/ragchats/tickets/:id/claim',
    handler: ({ params }) => {
      const cur = findTicket(params.id)
      const now = new Date().toISOString()
      const next: Ticket = { ...cur, status: cur.status === 'open' ? 'processing' : cur.status, assigneeId: '1890000000000000001', updatedAt: now }
      tickets = tickets.map((t) => (t.id === cur.id ? next : t))
      return next
    },
  },
  {
    method: 'GET',
    url: '/ragchats/mention-candidates',
    handler: ({ query }) => {
      const raw = String(query.keyword ?? '').trim()
      const kw = raw.toLowerCase()
      const people = [
        { username: 'admin', nickname: '管理员' },
        { username: 'agent.li', nickname: '李四' },
        { username: 'agent.wang', nickname: '王五' },
      ]
      return people
        .filter((p) => p.username !== 'admin')
        .filter((p) => !kw || p.username.toLowerCase().includes(kw) || p.nickname.includes(raw))
        .slice(0, Number(query.limit ?? 8) || 8)
    },
  },
  {
    method: 'GET',
    url: '/ragchats/tickets/:id/notes',
    handler: ({ params }) => ticketNotes.filter((n) => n.ticketId === params.id),
  },
  {
    method: 'POST',
    url: '/ragchats/tickets/:id/notes',
    handler: ({ params, body }) => {
      findTicket(params.id)
      const f = body as { content?: string; visibility?: string }
      const content = String(f?.content ?? '').trim()
      if (!content) return mockError(400, 'empty note')
      const visibility = f?.visibility === 'private' ? 'private' : 'team'
      const row: TicketNote = {
        id: genId(), ticketId: params.id, authorId: '1890000000000000001', authorName: 'admin',
        content, visibility,
        // 私密备注不发 @ 通知，和真后端一致
        mentions: visibility === 'private' ? 0 : (content.match(/@[0-9A-Za-z_\u4e00-\u9fa5.+-]+/g) ?? []).length,
        createdAt: new Date().toISOString(),
      }
      ticketNotes = [...ticketNotes, row]
      return row
    },
  },
  {
    method: 'DELETE',
    url: '/ragchats/tickets/:id/notes/:noteId',
    handler: ({ params }) => {
      ticketNotes = ticketNotes.filter((n) => n.id !== params.noteId)
      return null
    },
  },
])

/** mock 模式下的流式回答模拟：不经过网络，逐段回调 onEvent。 */
export async function mockStreamChat(
  conversationId: string | null,
  question: string,
  onEvent: (e: StreamEvent) => void,
  options: StreamOptions = {},
): Promise<void> {
  await sleep(200)
  let conv = conversationId ? conversations.find((c) => c.id === conversationId) : undefined
  if (!conv) {
    const now = new Date().toISOString()
    conv = {
      id: genId(),
      title: question.slice(0, 40) || '新会话',
      kbIds: options.kbIds ?? [],
      appId: '0',
      userId: '1',
      messageCount: 0,
      status: 'active',
      lastMessageAt: null,
      createdAt: now,
      updatedAt: now,
    }
    conversations = [conv, ...conversations]
    messages[conv.id] = []
  }
  const cid = conv.id
  const now = new Date().toISOString()
  push(cid, {
    id: genId(),
    conversationId: cid,
    role: 'user',
    content: question,
    citations: [],
    tokens: 0,
    latencyMs: 0,
    feedback: '',
    feedbackComment: '',
    guardHit: '',
    createdAt: now,
  })

  const answer = `关于「${question}」：根据知识库中的资料，这里是一段示例回答，用于在没有后端时演示流式输出、引用展示与反馈交互。`
  const citations: Citation[] = [
    { documentId: '3001', chunkId: '4001', content: '示例引用片段：知识库文档中的相关段落内容……', score: 0.82 },
  ]
  const chunks = answer.match(/[\s\S]{1,4}/g) ?? []
  for (const piece of chunks) {
    await sleep(20)
    onEvent({ type: 'delta', text: piece })
  }
  onEvent({ type: 'citations', citations })

  const assistantId = genId()
  const trace: AnswerTrace = {
    question,
    intent: 'knowledge',
    rewritten: question,
    queries: [question],
    mode: 'llm',
    model: 'mock-chat',
    confidence: 0.82,
    totalMs: 600,
    stages: [
      { name: 'understand', elapsedMs: 5, detail: 'intent=knowledge' },
      { name: 'retrieve', elapsedMs: 120, detail: 'datasets=1 chunks=1' },
      { name: 'generate', elapsedMs: 475, detail: 'model=mock-chat chars=64' },
    ],
    retrieval: citations.map((c) => ({ documentId: c.documentId, chunkId: c.chunkId, score: c.score, preview: c.content.slice(0, 200) })),
  }
  push(cid, {
    id: assistantId,
    conversationId: cid,
    role: 'assistant',
    content: answer,
    citations,
    tokens: 42,
    latencyMs: 600,
    feedback: '',
    feedbackComment: '',
    guardHit: '',
    trace,
    createdAt: new Date().toISOString(),
  })
  conv.messageCount += 2
  conv.lastMessageAt = new Date().toISOString()
  onEvent({ type: 'done', messageId: assistantId, conversationId: cid, trace })
}
// ---------- 归档 mock ----------

const archiveState = {
  archivedConversations: 12,
  archivedMessages: 480,
  liveMessages: 1520,
}

defineMock([
  {
    method: 'GET',
    url: '/ragchats/archive/stats',
    handler: () => ({ ...archiveState }),
  },
  {
    method: 'POST',
    url: '/ragchats/archive/run',
    handler: ({ body }) => {
      const beforeDays = Number((body as { beforeDays?: number })?.beforeDays ?? 90)
      const limit = Number((body as { limit?: number })?.limit ?? 200)
      const conversations = Math.min(limit, Math.max(0, Math.round(limit / 10) + (beforeDays > 0 ? 3 : 0)))
      const messages = conversations * 4
      archiveState.archivedConversations += conversations
      archiveState.archivedMessages += messages
      archiveState.liveMessages = Math.max(0, archiveState.liveMessages - messages)
      return { conversations, messages }
    },
  },
  {
    method: 'POST',
    url: '/ragchats/archive/purge',
    handler: ({ body }) => {
      const keepDays = Number((body as { keepDays?: number })?.keepDays ?? 365)
      const purged = keepDays <= 0 ? archiveState.archivedMessages : Math.round(archiveState.archivedMessages * 0.1)
      archiveState.archivedMessages = Math.max(0, archiveState.archivedMessages - purged)
      return { purged }
    },
  },
])
