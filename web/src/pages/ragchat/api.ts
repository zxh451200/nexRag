import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, tokenStore, useMock } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'
import { mockStreamChat } from './ragchat.mock'

export interface Citation {
  documentId: string
  chunkId: string
  content: string
  score: number
}

export interface Conversation {
  id: string
  title: string
  kbIds: string[]
  appId: string
  userId: string
  messageCount: number
  status: string
  lastMessageAt: string | null
  createdAt: string
  updatedAt: string
}

export interface ConversationForm {
  title?: string
  kbIds?: string[]
}

export interface ChatMessage {
  id: string
  conversationId: string
  role: 'user' | 'assistant' | 'system' | 'agent'
  content: string
  citations: Citation[]
  tokens: number
  latencyMs: number
  feedback: string
  feedbackComment: string
  guardHit: string
  trace?: AnswerTrace | null
  createdAt: string
}

export interface TraceStage {
  name: string
  elapsedMs: number
  detail?: string
}

export interface RetrievalTrace {
  documentId: string
  chunkId: string
  score: number
  preview: string
}

export interface AnswerTrace {
  question: string
  intent?: string
  rewritten?: string
  queries?: string[]
  agentic?: boolean
  model?: string
  mode?: string
  confidence?: number
  faithfulness?: number
  totalMs: number
  stages: TraceStage[]
  retrieval?: RetrievalTrace[]
}

export interface ConversationDetail {
  conversation: Conversation
  messages: ChatMessage[]
}

export interface PromptTemplate {
  id: string
  name: string
  scene: string
  systemPrompt: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface PromptForm {
  name: string
  scene?: string
  systemPrompt?: string
  enabled?: boolean
}

export interface Ticket {
  id: string
  conversationId: string
  question: string
  status: string
  assigneeId: string
  channel: string
  note: string
  channelId: string
  externalUser: string
  replyTarget: string
  replyable: boolean
  /** 最近一次「回复回推渠道」的结果；站内工单没有这一项 */
  delivery?: { status: string; at: string; error?: string } | null
  /** 首响 SLA：截止时间、实际首响/关闭时间，以及 pending | overdue | met | breached（未设 SLA 时为空串） */
  slaDueAt?: string
  firstReplyAt?: string
  closedAt?: string
  slaStatus: string
  createdAt: string
  updatedAt: string
}

export interface TicketForm {
  question?: string
  note?: string
}

export interface TicketUpdateForm {
  status?: string
  assigneeId?: string
}

export interface KbOption {
  id: string
  name: string
}

const KEY = ['ragchat'] as const

// ---------- 会话 ----------

export function useConversationList(query: PageQuery) {
  return useQuery({
    queryKey: [...KEY, 'conversations', query],
    queryFn: () => api.get<Page<Conversation>>('/ragchats/conversations', query),
    placeholderData: keepPreviousData,
  })
}

export function useConversationDetail(id: string | null) {
  return useQuery({
    queryKey: [...KEY, 'detail', id],
    queryFn: () => api.get<ConversationDetail>(`/ragchats/conversations/${id}`),
    enabled: !!id,
  })
}

export function useCreateConversation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: ConversationForm) => api.post<Conversation>('/ragchats/conversations', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'conversations'] }),
  })
}

export function useDeleteConversation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragchats/conversations/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'conversations'] }),
  })
}

// ---------- 知识库选项 ----------

export function useKbOptions() {
  return useQuery({
    queryKey: [...KEY, 'kb-options'],
    queryFn: () => api.get<Page<KbOption>>('/ragkbs', { page: 1, pageSize: 100 }),
  })
}

// ---------- 反馈 / 工单 ----------

export function useMessageFeedback() {
  return useMutation({
    mutationFn: ({ id, rating, comment }: { id: string; rating: 'up' | 'down'; comment?: string }) =>
      api.post(`/ragchats/messages/${id}/feedback`, { rating, comment }),
  })
}

export function useCreateTicket() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ conversationId, data }: { conversationId: string; data: TicketForm }) =>
      api.post<Ticket>(`/ragchats/conversations/${conversationId}/ticket`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'tickets'] }),
  })
}

export function useTickets(query: PageQuery) {
  return useQuery({
    queryKey: [...KEY, 'tickets', query],
    queryFn: () => api.get<Page<Ticket>>('/ragchats/tickets', query),
    placeholderData: keepPreviousData,
  })
}

export function useUpdateTicket() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id: string; data: TicketUpdateForm }) =>
      api.put<Ticket>(`/ragchats/tickets/${id}`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'tickets'] }),
  })
}

// useReplyTicket 坐席回复工单会话（后端会同时认领并推进状态）。
export function useReplyTicket(conversationId?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, content }: { id: string; content: string }) =>
      api.post<ChatMessage>(`/ragchats/tickets/${id}/reply`, { content }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: [...KEY, 'tickets'] })
      if (conversationId) qc.invalidateQueries({ queryKey: [...KEY, 'detail', conversationId] })
    },
  })
}

// useResendTicketReply 重发该工单最近一次失败的外发（渠道工单）。
export function useResendTicketReply() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<{ status: string; at: string; error?: string }>(`/ragchats/tickets/${id}/resend`),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'tickets'] }),
  })
}

// useClaimTicket 把工单认领给当前坐席。
export function useClaimTicket() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<Ticket>(`/ragchats/tickets/${id}/claim`, {}),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'tickets'] }),
  })
}

// ---------- 工单内部备注（坐席协作，终端用户不可见）----------

export interface TicketNote {
  id: string
  ticketId: string
  authorId: string
  authorName: string
  content: string
  /** team=团队可见（默认）；private=仅作者本人可见 */
  visibility: 'team' | 'private'
  mentions: number
  createdAt: string
}

export interface MentionCandidate {
  username: string
  nickname: string
}

export function useTicketNotes(ticketId: string | null) {
  return useQuery({
    queryKey: [...KEY, 'ticketNotes', ticketId],
    queryFn: () => api.get<TicketNote[]>(`/ragchats/tickets/${ticketId}/notes`),
    enabled: !!ticketId,
  })
}

export function useAddTicketNote(ticketId: string | null) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { content: string; visibility?: 'team' | 'private' }) =>
      api.post<TicketNote>(`/ragchats/tickets/${ticketId}/notes`, input),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'ticketNotes', ticketId] }),
  })
}

// useMentionCandidates 给备注输入框的 @ 补全：只在有 @ 前缀时才请求。
export function useMentionCandidates(query: string | null) {
  return useQuery({
    queryKey: [...KEY, 'mention-candidates', query],
    queryFn: () => api.get<MentionCandidate[]>('/ragchats/mention-candidates', { keyword: query ?? '', limit: 8 }),
    enabled: query !== null,
    staleTime: 30_000,
  })
}

export function useDeleteTicketNote(ticketId: string | null) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (noteId: string) => api.del(`/ragchats/tickets/${ticketId}/notes/${noteId}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'ticketNotes', ticketId] }),
  })
}

// ---------- 提示词模板 ----------

export function usePrompts() {
  return useQuery({
    queryKey: [...KEY, 'prompts'],
    queryFn: () => api.get<PromptTemplate[]>('/ragchats/prompts'),
  })
}

export function useSavePrompt() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: PromptForm }) =>
      id ? api.put<PromptTemplate>(`/ragchats/prompts/${id}`, data) : api.post<PromptTemplate>('/ragchats/prompts', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'prompts'] }),
  })
}

export function useDeletePrompt() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragchats/prompts/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'prompts'] }),
  })
}

// ---------- SSE 流式问答 ----------

export type StreamEvent =
  | { type: 'delta'; text: string }
  | { type: 'citations'; citations: Citation[] }
  | { type: 'done'; messageId: string; conversationId: string; trace?: AnswerTrace | null }
  | { type: 'error'; message: string }

export interface StreamOptions {
  kbIds?: string[]
  topK?: number
  systemPrompt?: string
  signal?: AbortSignal
}

/** 解析一个 SSE 事件块，纯注释块（心跳）返回 null。 */
function parseBlock(block: string): { event: string; data: string } | null {
  let event = 'message'
  const data: string[] = []
  for (const line of block.split('\n')) {
    if (line.startsWith(':')) continue
    if (line.startsWith('event:')) event = line.slice(6).trim()
    else if (line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''))
  }
  return data.length > 0 ? { event, data: data.join('\n') } : null
}

/**
 * POST /ragchats/stream 的 SSE 读取：EventSource 不能带 Authorization 头，所以用 fetch + ReadableStream。
 * onEvent 依次收到 delta / citations / done（或 error）。
 */
export async function streamChat(
  conversationId: string | null,
  question: string,
  onEvent: (e: StreamEvent) => void,
  options: StreamOptions = {},
): Promise<void> {
  if (useMock) {
    return mockStreamChat(conversationId, question, onEvent, options)
  }

  const base = import.meta.env.VITE_API_BASE || '/api/v1'
  const headers: Record<string, string> = { 'Content-Type': 'application/json', Accept: 'text/event-stream' }
  const token = tokenStore.access
  if (token) headers.Authorization = `Bearer ${token}`
  const lang = localStorage.getItem('nex-lang')
  if (lang) headers['Accept-Language'] = lang

  const res = await fetch(`${base}/ragchats/stream`, {
    method: 'POST',
    headers,
    body: JSON.stringify({
      conversationId: conversationId ?? undefined,
      question,
      kbIds: options.kbIds ?? [],
      topK: options.topK,
      systemPrompt: options.systemPrompt,
    }),
    signal: options.signal,
  })
  if (!res.ok || !res.body) {
    onEvent({ type: 'error', message: `stream ${res.status}` })
    return
  }

  const reader = res.body.getReader()
  const decoder = new TextDecoder()
  let buf = ''
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    buf += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n')
    let idx: number
    while ((idx = buf.indexOf('\n\n')) >= 0) {
      const parsed = parseBlock(buf.slice(0, idx))
      buf = buf.slice(idx + 2)
      if (!parsed) continue
      if (parsed.event === 'delta') onEvent({ type: 'delta', text: (JSON.parse(parsed.data) as { text: string }).text })
      else if (parsed.event === 'citations') onEvent({ type: 'citations', citations: JSON.parse(parsed.data) as Citation[] })
      else if (parsed.event === 'done') onEvent({ type: 'done', ...(JSON.parse(parsed.data) as { messageId: string; conversationId: string }) })
      else if (parsed.event === 'error') onEvent({ type: 'error', message: (JSON.parse(parsed.data) as { message: string }).message })
    }
  }
}
// ---------- 会话归档 ----------

export interface ArchiveStats {
  archivedConversations: number
  archivedMessages: number
  liveMessages: number
}

export interface ArchiveRunForm {
  beforeDays: number
  limit?: number
}

export interface ArchiveRunResult {
  conversations: number
  messages: number
}

export interface ArchivePurgeForm {
  keepDays: number
}

export interface ArchivePurgeResult {
  purged: number
}

export function useArchiveStats() {
  return useQuery({
    queryKey: [...KEY, 'archive-stats'],
    queryFn: () => api.get<ArchiveStats>('/ragchats/archive/stats'),
  })
}

export function useRunArchive() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: ArchiveRunForm) => api.post<ArchiveRunResult>('/ragchats/archive/run', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'archive-stats'] }),
  })
}

export function usePurgeArchive() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: ArchivePurgeForm) => api.post<ArchivePurgeResult>('/ragchats/archive/purge', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'archive-stats'] }),
  })
}
