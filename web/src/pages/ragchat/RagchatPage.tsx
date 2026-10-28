import { useEffect, useRef, useState } from 'react'
import { Activity, ChevronDown, ChevronRight, Headset, Pencil, Plus, Send, Square, ThumbsDown, ThumbsUp, Trash2, UserCog } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { PageContainer, PageHeader } from '@/framework/components/PageHeader'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { Skeleton } from '@/framework/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/framework/ui/tabs'
import { Textarea } from '@/framework/ui/textarea'
import { useIsMobile } from '@/framework/hooks/use-mobile'
import { cn } from '@/lib/utils'
import {
  streamChat,
  useConversationDetail,
  useConversationList,
  useCreateConversation,
  useCreateTicket,
  useDeleteConversation,
  useDeletePrompt,
  useKbOptions,
  useMessageFeedback,
  usePrompts,
  useTickets,
  useUpdateTicket,
  type Citation,
  type AnswerTrace,
  type PromptTemplate,
  type Ticket,
} from './api'
import { PromptDialog } from './PromptDialog'
import { TraceDialog } from './TraceDialog'
import ArchiveTab from './archiveTab'
import { WorkbenchDialog } from './WorkbenchDialog'
import Markdown from './Markdown'

type TabKey = 'chat' | 'prompts' | 'tickets' | 'archive'

// 工单可按来源筛选：web 是站内会话转人工，其余与 ragchannel 的 provider 取值一致。
const TICKET_CHANNELS = ['web', 'wecom', 'wechat_mp', 'dingtalk', 'feishu', 'telegram', 'slack']

const TICKET_STATUS = ['open', 'processing', 'closed'] as const

interface Pending {
  question: string
  answer: string
  citations: Citation[]
}

interface DisplayRow {
  key: string
  role: string
  content: string
  citations: Citation[]
  messageId: string | null
  feedback: string
  guardHit: string
  trace?: AnswerTrace | null
  streaming?: boolean
}

/** 引用折叠展示。 */
function Citations({ items, label }: { items: Citation[]; label: string }) {
  const [open, setOpen] = useState(false)
  if (items.length === 0) return null
  return (
    <div className="mt-2">
      <button
        type="button"
        className="inline-flex min-h-6 items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
        onClick={() => setOpen((v) => !v)}
      >
        {open ? <ChevronDown className="size-3.5" aria-hidden="true" /> : <ChevronRight className="size-3.5" aria-hidden="true" />}
        {label} ({items.length})
      </button>
      {open ? (
        <ol className="mt-2 flex flex-col gap-1.5">
          {items.map((c, i) => (
            <li key={c.chunkId || String(i)} className="rounded-md border border-border bg-background/70 p-2 text-xs text-muted-foreground">
              <span className="me-1 font-medium text-foreground">[{i + 1}]</span>
              {c.content}
            </li>
          ))}
        </ol>
      ) : null}
    </div>
  )
}

export default function RagchatPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const isMobile = useIsMobile()
  const confirm = useConfirm()

  const [tab, setTab] = useState<TabKey>('chat')
  const [activeId, setActiveId] = useState<string | null>(null)
  const [kbIds, setKbIds] = useState<string[]>([])
  const [promptId, setPromptId] = useState<string>('')
  const [input, setInput] = useState('')
  const [pending, setPending] = useState<Pending | null>(null)
  const [streaming, setStreaming] = useState(false)
  const [historyOpen, setHistoryOpen] = useState(false)
  const [handoffOpen, setHandoffOpen] = useState(false)
  const [handoffNote, setHandoffNote] = useState('')
  const [promptDialogOpen, setPromptDialogOpen] = useState(false)
  const [editingPrompt, setEditingPrompt] = useState<PromptTemplate | null>(null)
  const [traceFor, setTraceFor] = useState<AnswerTrace | null>(null)
  const [ticketPage, setTicketPage] = useState(1)
  const [ticketChannel, setTicketChannel] = useState('')
  const [workbench, setWorkbench] = useState<Ticket | null>(null)
  const abortRef = useRef<AbortController | null>(null)
  const scrollRef = useRef<HTMLDivElement | null>(null)
  const syncedConv = useRef<string | null>(null)

  const { data: convData, isLoading: convLoading } = useConversationList({ page: 1, pageSize: 50 })
  const { data: detail, isLoading: detailLoading } = useConversationDetail(activeId)
  const { data: kbData } = useKbOptions()
  const { data: prompts } = usePrompts()
  const { data: ticketData, isLoading: ticketLoading } = useTickets({ page: ticketPage, pageSize: 10, ...(ticketChannel ? { channel: ticketChannel } : {}) })
  const createConv = useCreateConversation()
  const removeConv = useDeleteConversation()
  const feedback = useMessageFeedback()
  const createTicket = useCreateTicket()
  const updateTicket = useUpdateTicket()
  const removePrompt = useDeletePrompt()

  const conversations = convData?.list ?? []
  const kbs = kbData?.list ?? []
  const activePrompt = (prompts ?? []).find((p) => p.id === promptId)

  // 切换会话时用会话的知识库初始化选择（每次进入只同步一次）。
  useEffect(() => {
    if (!activeId || !detail) return
    if (syncedConv.current === activeId) return
    syncedConv.current = activeId
    setKbIds(detail.conversation.kbIds)
  }, [activeId, detail])

  // 有新内容时滚到底部。
  useEffect(() => {
    const el = scrollRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [detail, pending])

  const rows: DisplayRow[] = [
    ...(detail?.messages ?? []).map((m) => ({
      key: m.id,
      role: m.role,
      content: m.content,
      citations: m.citations,
      messageId: m.id,
      feedback: m.feedback,
      guardHit: m.guardHit,
      trace: m.trace ?? null,
    })),
    ...(pending
      ? [
          { key: 'pending-user', role: 'user', content: pending.question, citations: [], messageId: null, feedback: '', guardHit: '', trace: null },
          {
            key: 'pending-assistant',
            role: 'assistant',
            content: pending.answer,
            citations: pending.citations,
            messageId: null,
            feedback: '',
            guardHit: '',
            trace: null,
            streaming: true,
          },
        ]
      : []),
  ]

  const lastUserQuestion = [...rows].reverse().find((r) => r.role === 'user')?.content ?? ''

  const finish = async (conversationId: string) => {
    setActiveId(conversationId)
    await qc.invalidateQueries({ queryKey: ['ragchat', 'conversations'] })
    await qc.invalidateQueries({ queryKey: ['ragchat', 'detail', conversationId] })
    setPending(null)
  }

  const send = async () => {
    const question = input.trim()
    if (!question || streaming) return
    if (kbIds.length === 0) {
      toast.error(t('ragchat.kbRequired'))
      return
    }
    setInput('')
    setPending({ question, answer: '', citations: [] })
    setStreaming(true)
    const ctrl = new AbortController()
    abortRef.current = ctrl
    try {
      await streamChat(
        activeId,
        question,
        (e) => {
          if (e.type === 'delta') setPending((p) => (p ? { ...p, answer: p.answer + e.text } : p))
          else if (e.type === 'citations') setPending((p) => (p ? { ...p, citations: e.citations } : p))
          else if (e.type === 'error') toast.error(e.message)
          else if (e.type === 'done') void finish(e.conversationId)
        },
        { kbIds, systemPrompt: activePrompt?.systemPrompt, signal: ctrl.signal },
      )
    } catch {
      if (!ctrl.signal.aborted) toast.error(t('common.operateFailed'))
    } finally {
      setStreaming(false)
      abortRef.current = null
    }
  }

  const stop = () => {
    abortRef.current?.abort()
    setStreaming(false)
  }

  const rate = (messageId: string, rating: 'up' | 'down') => {
    feedback.mutate(
      { id: messageId, rating },
      { onSuccess: () => qc.invalidateQueries({ queryKey: ['ragchat', 'detail', activeId] }) },
    )
  }

  const newConversation = async () => {
    try {
      const conv = await createConv.mutateAsync({ title: t('ragchat.newChat'), kbIds })
      syncedConv.current = conv.id
      setActiveId(conv.id)
      setPending(null)
      setInput('')
      setHistoryOpen(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const deleteConversation = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t('ragchat.deleteConfirm') }))) return
    try {
      await removeConv.mutateAsync(id)
      if (activeId === id) {
        setActiveId(null)
        setPending(null)
        syncedConv.current = null
      }
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const submitHandoff = async () => {
    if (!activeId) return
    try {
      await createTicket.mutateAsync({ conversationId: activeId, data: { question: lastUserQuestion, note: handoffNote } })
      toast.success(t('ragchat.handoffDone'))
      setHandoffOpen(false)
      setHandoffNote('')
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const deletePrompt = async (row: PromptTemplate) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await removePrompt.mutateAsync(row.id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const conversationList = (
    <div className="flex flex-col gap-1">
      {convLoading ? <Skeleton className="h-10 w-full" /> : null}
      {conversations.map((c) => (
        <div key={c.id} className={cn('flex items-center gap-1 rounded-md px-1', activeId === c.id && 'bg-accent')}>
          <button
            type="button"
            className="flex min-h-11 flex-1 flex-col items-start justify-center gap-0.5 px-1 text-start"
            onClick={() => {
              setActiveId(c.id)
              setPending(null)
              setHistoryOpen(false)
            }}
          >
            <span className="line-clamp-1 text-sm text-foreground">{c.title || t('ragchat.newChat')}</span>
            <span className="text-xs text-muted-foreground">
              {t('ragchat.field.messageCount')}: {c.messageCount}
            </span>
          </button>
          <Can perm="ragchat:delete">
            <Button variant="ghost" size="icon" aria-label={t('common.delete')} onClick={() => void deleteConversation(c.id)}>
              <Trash2 aria-hidden="true" />
            </Button>
          </Can>
        </div>
      ))}
      {!convLoading && conversations.length === 0 ? (
        <p className="p-2 text-xs text-muted-foreground">{t('ragchat.empty')}</p>
      ) : null}
    </div>
  )

  const tickets = ticketData?.list ?? []
  // 首响 SLA 徽标：pending 显示剩余分钟；overdue 红；met 绿；breached 黄（响应了但超时）。
  const slaCell = (r: Ticket) => {
    switch (r.slaStatus) {
      case 'overdue':
        return <Badge variant="destructive">{t('ragchat.sla.overdue')}</Badge>
      case 'breached':
        return <Badge variant="warning">{t('ragchat.sla.breached')}</Badge>
      case 'met':
        return <Badge variant="success">{t('ragchat.sla.met')}</Badge>
      case 'pending': {
        const mins = r.slaDueAt ? Math.max(0, Math.round((new Date(r.slaDueAt).getTime() - Date.now()) / 60000)) : 0
        return <Badge variant="outline">{t('ragchat.sla.pending', { n: mins })}</Badge>
      }
      default:
        return <span className="text-muted-foreground">—</span>
    }
  }

  const ticketColumns: Column<Ticket>[] = [
    { key: 'question', title: t('ragchat.field.question'), mobile: 'title', render: (r) => <span className="line-clamp-2">{r.question}</span> },
    { key: 'channel', title: t('ragchat.field.channel'), mobile: 'sub' },
    { key: 'sla', title: t('ragchat.field.sla'), mobile: 'sub', render: slaCell },
    {
      key: 'status',
      title: t('ragchat.field.status'),
      render: (r) => (
        <Can perm="ragchat:edit" fallback={<Badge variant="secondary">{t(`ragchat.ticket.${r.status}`)}</Badge>}>
          <Select value={r.status} onValueChange={(v) => updateTicket.mutate({ id: r.id, data: { status: v } })}>
            <SelectTrigger className="h-9 w-32">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {TICKET_STATUS.map((s) => (
                <SelectItem key={s} value={s}>
                  {t(`ragchat.ticket.${s}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Can>
      ),
    },
    { key: 'assigneeId', title: t('ragchat.field.assigneeId'), mobile: 'hidden' },
    { key: 'createdAt', title: t('ragchat.field.createdAt'), mobile: 'hidden', render: (r) => new Date(r.createdAt).toLocaleString() },
  ]

  const promptColumns: Column<PromptTemplate>[] = [
    { key: 'name', title: t('ragchat.field.name'), mobile: 'title' },
    { key: 'scene', title: t('ragchat.field.scene'), mobile: 'sub' },
    {
      key: 'enabled',
      title: t('ragchat.field.enabled'),
      render: (r) => <Badge variant={r.enabled ? 'default' : 'secondary'}>{r.enabled ? t('ragchat.field.enabled') : '-'}</Badge>,
    },
    {
      key: 'systemPrompt',
      title: t('ragchat.field.systemPrompt'),
      mobile: 'hidden',
      render: (r) => <span className="line-clamp-2 text-muted-foreground">{r.systemPrompt}</span>,
    },
  ]

  return (
    <PageContainer>
      <PageHeader
        title={t('ragchat.menu')}
        description={t('ragchat.description')}
        actions={
          <>
            {isMobile ? (
              <Button variant="outline" onClick={() => setHistoryOpen(true)}>
                {t('ragchat.history')}
              </Button>
            ) : null}
            <Can perm="ragchat:edit">
              <Button onClick={() => void newConversation()} disabled={createConv.isPending}>
                <Plus aria-hidden="true" />
                {t('ragchat.newChat')}
              </Button>
            </Can>
          </>
        }
      />

      <Tabs value={tab} onValueChange={(v) => setTab(v as TabKey)}>
        <TabsList>
          <TabsTrigger value="chat">{t('ragchat.tabs.chat')}</TabsTrigger>
          <TabsTrigger value="prompts">{t('ragchat.tabs.prompts')}</TabsTrigger>
          <TabsTrigger value="tickets">{t('ragchat.tabs.tickets')}</TabsTrigger>
          <TabsTrigger value="archive">{t('ragchat.tabs.archive')}</TabsTrigger>
        </TabsList>

        <TabsContent value="chat" className="flex min-h-[60vh] flex-col gap-3 md:flex-row">
          {!isMobile ? (
            <aside className="w-64 shrink-0 rounded-lg border border-border bg-card p-2">{conversationList}</aside>
          ) : null}

          <section className="flex min-h-[60vh] flex-1 flex-col rounded-lg border border-border bg-card">
            <div className="flex flex-col gap-2 border-b border-border p-3">
              <div className="flex flex-wrap gap-1.5">
                {kbs.length === 0 ? (
                  <span className="text-xs text-muted-foreground">{t('ragchat.empty')}</span>
                ) : (
                  kbs.map((kb) => {
                    const on = kbIds.includes(kb.id)
                    return (
                      <Button
                        key={kb.id}
                        type="button"
                        size="sm"
                        variant={on ? 'default' : 'outline'}
                        className="min-h-11 md:min-h-8"
                        onClick={() => setKbIds((s) => (on ? s.filter((x) => x !== kb.id) : [...s, kb.id]))}
                      >
                        {kb.name}
                      </Button>
                    )
                  })
                )}
              </div>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Select value={promptId || 'none'} onValueChange={(v) => setPromptId(v === 'none' ? '' : v)}>
                  <SelectTrigger className="w-48">
                    <SelectValue placeholder={t('ragchat.promptTemplate')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="none">{t('ragchat.defaultPrompt')}</SelectItem>
                    {(prompts ?? [])
                      .filter((p) => p.enabled)
                      .map((p) => (
                        <SelectItem key={p.id} value={p.id}>
                          {p.name}
                        </SelectItem>
                      ))}
                  </SelectContent>
                </Select>
                <Can perm="ragchat:edit">
                  <Button variant="outline" disabled={!activeId} onClick={() => setHandoffOpen(true)}>
                    <UserCog aria-hidden="true" />
                    {t('ragchat.handoff')}
                  </Button>
                </Can>
              </div>
            </div>

            <div ref={scrollRef} className="min-h-0 flex-1 space-y-3 overflow-y-auto p-3">
              {detailLoading && !pending ? <Skeleton className="h-24 w-full" /> : null}
              {!detailLoading && rows.length === 0 ? (
                <div className="flex h-full items-center justify-center p-6 text-sm text-muted-foreground">
                  {t('ragchat.noConversation')}
                </div>
              ) : null}
              {rows.map((row) => (
                <div key={row.key} className={cn('flex', row.role === 'user' ? 'justify-end' : 'justify-start')}>
                  <div
                    className={cn(
                      'max-w-[85%] rounded-lg px-3 py-2 text-sm',
                      row.role === 'user' ? 'bg-primary text-primary-foreground' : 'bg-muted text-foreground',
                    )}
                  >
                    {row.content ? (
                      row.role === 'assistant' ? (
                        <Markdown content={row.content} />
                      ) : (
                        <p className="break-words whitespace-pre-wrap">{row.content}</p>
                      )
                    ) : row.streaming ? (
                      <span className="inline-block animate-pulse">…</span>
                    ) : null}
                    {row.guardHit ? (
                      <Badge variant="destructive" className="mt-1">
                        {t('ragchat.guardHit')}: {row.guardHit}
                      </Badge>
                    ) : null}
                    {row.role === 'assistant' ? <Citations items={row.citations} label={t('ragchat.citations')} /> : null}
                    {row.role === 'assistant' && row.messageId ? (
                      <div className="mt-2 flex items-center gap-1">
                        <Button
                          variant="ghost"
                          size="icon"
                          className={cn('h-7 w-7', row.feedback === 'up' && 'text-primary')}
                          aria-label={t('ragchat.feedbackUp')}
                          onClick={() => rate(row.messageId as string, 'up')}
                        >
                          <ThumbsUp aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          className={cn('h-7 w-7', row.feedback === 'down' && 'text-destructive')}
                          aria-label={t('ragchat.feedbackDown')}
                          onClick={() => rate(row.messageId as string, 'down')}
                        >
                          <ThumbsDown aria-hidden="true" />
                        </Button>
                        {row.trace ? (
                          <Button
                            variant="ghost"
                            size="icon"
                            className="h-7 w-7"
                            aria-label={t('ragchat.trace.open')}
                            onClick={() => setTraceFor(row.trace ?? null)}
                          >
                            <Activity aria-hidden="true" />
                          </Button>
                        ) : null}
                      </div>
                    ) : null}
                  </div>
                </div>
              ))}
            </div>

            <div className="border-t border-border p-3">
              <div className="flex items-end gap-2">
                <Textarea
                  value={input}
                  onChange={(e) => setInput(e.target.value)}
                  rows={2}
                  placeholder={t('ragchat.inputPlaceholder')}
                  className="min-h-11 flex-1 resize-none"
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey && !isMobile) {
                      e.preventDefault()
                      void send()
                    }
                  }}
                />
                {streaming ? (
                  <Button variant="outline" className="h-11 shrink-0" onClick={stop}>
                    <Square aria-hidden="true" />
                    {t('ragchat.stop')}
                  </Button>
                ) : (
                  <Can perm="ragchat:edit">
                    <Button className="h-11 shrink-0" disabled={!input.trim()} onClick={() => void send()}>
                      <Send aria-hidden="true" />
                      {t('ragchat.send')}
                    </Button>
                  </Can>
                )}
              </div>
            </div>
          </section>
        </TabsContent>

        <TabsContent value="prompts" className="flex flex-col gap-3">
          <Can perm="ragchat:edit">
            <div className="flex justify-end">
              <Button
                onClick={() => {
                  setEditingPrompt(null)
                  setPromptDialogOpen(true)
                }}
              >
                <Plus aria-hidden="true" />
                {t('ragchat.action.add')}
              </Button>
            </div>
          </Can>
          <DataTable
            columns={promptColumns}
            data={prompts ?? []}
            rowKey="id"
            emptyText={t('ragchat.empty')}
            rowActions={(row) => (
              <>
                <Can perm="ragchat:edit">
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={t('common.edit')}
                    onClick={() => {
                      setEditingPrompt(row)
                      setPromptDialogOpen(true)
                    }}
                  >
                    <Pencil aria-hidden="true" />
                  </Button>
                </Can>
                <Can perm="ragchat:delete">
                  <Button
                    variant="ghost"
                    size="icon"
                    className="text-destructive"
                    aria-label={t('common.delete')}
                    onClick={() => void deletePrompt(row)}
                  >
                    <Trash2 aria-hidden="true" />
                  </Button>
                </Can>
              </>
            )}
          />
        </TabsContent>

        <TabsContent value="tickets" className="flex flex-col gap-3">
          <div className="flex flex-row items-center gap-2">
            <Select value={ticketChannel || 'all'} onValueChange={(v) => { setTicketChannel(v === 'all' ? '' : v); setTicketPage(1) }}>
              <SelectTrigger className="w-full md:w-52" aria-label={t('ragchat.field.channel')}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{t('ragchat.ticketChannel.all')}</SelectItem>
                {TICKET_CHANNELS.map((c) => (
                  <SelectItem key={c} value={c}>{t(`ragchat.ticketChannel.${c}`)}</SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <DataTable
            columns={ticketColumns}
            data={tickets}
            rowKey="id"
            loading={ticketLoading}
            emptyText={t('ragchat.empty')}
            rowActions={(row) => (
              <Can perm="ragchat:edit">
                <Button variant="ghost" size="sm" onClick={() => setWorkbench(row)}>
                  <Headset aria-hidden="true" />
                  {t('ragchat.workbench.open')}
                </Button>
              </Can>
            )}
            pagination={{
              page: ticketPage,
              pageSize: 10,
              total: ticketData?.total ?? 0,
              onChange: (p) => setTicketPage(p),
            }}
          />
          <WorkbenchDialog ticket={workbench ? (tickets.find((x) => x.id === workbench.id) ?? workbench) : null} open={!!workbench} onOpenChange={(o) => { if (!o) setWorkbench(null) }} />
        </TabsContent>

        <TabsContent value="archive">
          <ArchiveTab />
        </TabsContent>
      </Tabs>

      <ResponsiveDialog
        open={historyOpen}
        onOpenChange={setHistoryOpen}
        title={t('ragchat.history')}
        footer={
          <Button type="button" variant="outline" onClick={() => setHistoryOpen(false)}>
            {t('common.cancel')}
          </Button>
        }
      >
        {conversationList}
      </ResponsiveDialog>

      <ResponsiveDialog
        open={handoffOpen}
        onOpenChange={setHandoffOpen}
        title={t('ragchat.handoffTitle')}
        footer={
          <>
            <Button type="button" variant="outline" onClick={() => setHandoffOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button type="button" disabled={createTicket.isPending} onClick={() => void submitHandoff()}>
              {t('common.save')}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-2">
          <p className="text-sm text-muted-foreground">{lastUserQuestion}</p>
          <Textarea
            rows={4}
            value={handoffNote}
            onChange={(e) => setHandoffNote(e.target.value)}
            placeholder={t('ragchat.handoffNote')}
          />
        </div>
      </ResponsiveDialog>

      <TraceDialog trace={traceFor} open={!!traceFor} onOpenChange={(o) => (!o ? setTraceFor(null) : undefined)} />

      <PromptDialog open={promptDialogOpen} onOpenChange={setPromptDialogOpen} editing={editingPrompt} />
    </PageContainer>
  )
}