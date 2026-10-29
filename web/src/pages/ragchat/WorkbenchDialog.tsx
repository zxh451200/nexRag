import { useEffect, useRef, useState } from 'react'
import { RotateCcw, Send, StickyNote, Trash2, UserCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { Textarea } from '@/framework/ui/textarea'
import {
  useAddTicketNote,
  useClaimTicket,
  useConversationDetail,
  useDeleteTicketNote,
  useMentionCandidates,
  useReplyTicket,
  useResendTicketReply,
  useTicketNotes,
  type Ticket,
} from './api'

// WorkbenchDialog 人工坐席工作台：查看转人工会话记录、以坐席身份回复（回复即认领并推进状态），
// 以及仅坐席可见的内部备注 / 协作评论（终端用户在会话里看不到）。
export function WorkbenchDialog({ ticket, open, onOpenChange }: { ticket: Ticket | null; open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState('')
  const [noteDraft, setNoteDraft] = useState('')
  const [noteVisibility, setNoteVisibility] = useState<'team' | 'private'>('team')
  const [mention, setMention] = useState<{ start: number; query: string } | null>(null)
  const [mentionIndex, setMentionIndex] = useState(0)
  const noteRef = useRef<HTMLTextAreaElement | null>(null)
  const { data: candidates } = useMentionCandidates(mention ? mention.query : null)
  const convId = ticket?.conversationId ?? null
  const ticketId = ticket?.id ?? null
  const { data: detail, isLoading } = useConversationDetail(open ? convId : null)
  const { data: notes, isLoading: notesLoading } = useTicketNotes(open ? ticketId : null)
  const reply = useReplyTicket(convId ?? undefined)
  const claim = useClaimTicket()
  const addNote = useAddTicketNote(ticketId)
  const delNote = useDeleteTicketNote(ticketId)
  const resend = useResendTicketReply()
  // 列表刷新后父组件会把最新工单传进来（含 delivery）；重发成功后这里也立刻更新，不必等整页刷新。
  const [delivery, setDelivery] = useState<Ticket['delivery']>(null)
  useEffect(() => { setDelivery(ticket?.delivery ?? null) }, [ticket])

  const onResend = async () => {
    if (!ticket) return
    try {
      const d = await resend.mutateAsync(ticket.id)
      setDelivery(d)
      if (d.status === 'failed') toast.error(t('ragchat.workbench.resendFailed'))
      else toast.success(t('ragchat.workbench.resendOk'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const messages = detail?.messages ?? []
  const roleLabel = (role: string) =>
    role === 'user' ? t('ragchat.workbench.roleUser')
      : role === 'agent' ? t('ragchat.workbench.roleAgent')
        : role === 'system' ? t('ragchat.workbench.roleSystem')
          : t('ragchat.workbench.roleAssistant')

  // 备注输入里的 @ 补全：只看光标前最后一段「@xxx」，选中候选项就替换掉这段。
  const onNoteChange = (e: React.ChangeEvent<HTMLTextAreaElement>) => {
    const v = e.target.value
    setNoteDraft(v)
    const caret = e.target.selectionStart ?? v.length
    const m = /@([\p{L}\p{N}_.-]*)$/u.exec(v.slice(0, caret))
    setMention(m ? { start: caret - m[0].length, query: m[1] } : null)
    setMentionIndex(0)
  }

  const insertMention = (username: string) => {
    if (!mention) return
    const caret = mention.start + 1 + mention.query.length
    const next = noteDraft.slice(0, mention.start) + '@' + username + ' ' + noteDraft.slice(caret)
    setNoteDraft(next)
    setMention(null)
    requestAnimationFrame(() => {
      const ta = noteRef.current
      if (ta) {
        ta.focus()
        const pos = mention.start + username.length + 2
        ta.setSelectionRange(pos, pos)
      }
    })
  }

  // 候选列表的键盘操作：↑/↓ 选，Enter 插入，Esc 收起（鼠标点击仍可用）。
  const onNoteKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    const items = candidates ?? []
    if (!mention || items.length === 0) return
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setMentionIndex((i) => (i + 1) % items.length)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setMentionIndex((i) => (i - 1 + items.length) % items.length)
    } else if (e.key === 'Enter') {
      e.preventDefault()
      insertMention(items[Math.min(mentionIndex, items.length - 1)].username)
    } else if (e.key === 'Escape') {
      setMention(null)
    }
  }

  const onSend = async () => {
    if (!ticket || !draft.trim()) return
    try {
      await reply.mutateAsync({ id: ticket.id, content: draft.trim() })
      setDraft('')
      toast.success(t('ragchat.workbench.replySent'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onClaim = async () => {
    if (!ticket) return
    try {
      await claim.mutateAsync(ticket.id)
      toast.success(t('ragchat.workbench.claimed'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onAddNote = async () => {
    if (!ticket || !noteDraft.trim()) return
    try {
      const res = await addNote.mutateAsync({ content: noteDraft.trim(), visibility: noteVisibility })
      setNoteDraft('')
      toast.success(res && res.mentions > 0 ? t('ragchat.workbench.noteAddedMentions', { n: res.mentions }) : t('ragchat.workbench.noteAdded'))
      setNoteVisibility('team')
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onDeleteNote = async (noteId: string) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await delNote.mutateAsync(noteId)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={t('ragchat.workbench.title')} size="xl">
      <div className="flex flex-col gap-4">
        <div className="flex items-center justify-between gap-2">
          <div className="min-w-0">
            <div className="truncate text-sm font-medium">{ticket?.question || '-'}</div>
            <div className="text-xs text-muted-foreground">{t('ragchat.workbench.channel')}: {ticket?.channel || '-'}</div>
            {ticket?.replyable ? (
              <div className="text-xs text-muted-foreground">{t('ragchat.workbench.replyBack', { target: ticket.replyTarget })}</div>
            ) : null}
            {ticket?.slaStatus ? (
              <div className="mt-1 text-xs text-muted-foreground">
                {ticket.slaStatus === 'pending'
                  ? t('ragchat.workbench.slaPending', { at: ticket.slaDueAt ? new Date(ticket.slaDueAt).toLocaleString() : '-' })
                  : t(`ragchat.workbench.sla.${ticket.slaStatus}`, { defaultValue: ticket.slaStatus })}
              </div>
            ) : null}
            {delivery ? (
              <div className={delivery.status === 'failed' ? 'mt-1 flex flex-row flex-wrap items-center gap-2 text-xs text-destructive' : 'mt-1 text-xs text-muted-foreground'}>
                <span>
                  {delivery.status === 'failed'
                    ? t('ragchat.workbench.deliveryFailed', { error: delivery.error || '-' })
                    : t('ragchat.workbench.deliveryReplied', { at: new Date(delivery.at).toLocaleString() })}
                </span>
                {delivery.status === 'failed' ? (
                  <Can perm="ragchat:edit">
                    <Button variant="outline" size="sm" className="min-h-9" disabled={resend.isPending} onClick={() => void onResend()}>
                      <RotateCcw aria-hidden="true" />
                      {t('ragchat.workbench.resend')}
                    </Button>
                  </Can>
                ) : null}
              </div>
            ) : null}
          </div>
          <Can perm="ragchat:edit">
            <Button variant="outline" size="sm" className="min-h-11 md:min-h-9" disabled={claim.isPending} onClick={() => void onClaim()}>
              <UserCheck aria-hidden="true" />
              {t('ragchat.workbench.claim')}
            </Button>
          </Can>
        </div>

        <div className="space-y-2">
          <h4 className="text-sm font-semibold">{t('ragchat.workbench.transcript')}</h4>
          <div className="max-h-[35vh] space-y-2 overflow-y-auto rounded-lg border p-3">
            {isLoading ? (
              <div className="py-6 text-center text-sm text-muted-foreground">{t('common.loading')}</div>
            ) : messages.length === 0 ? (
              <div className="py-6 text-center text-sm text-muted-foreground">{t('ragchat.workbench.empty')}</div>
            ) : (
              messages.map((m) => (
                <div key={m.id} className="flex flex-col gap-1">
                  <div className="flex items-center gap-2">
                    <Badge variant={m.role === 'agent' ? 'default' : m.role === 'user' ? 'secondary' : 'outline'} className="text-xs">
                      {roleLabel(m.role)}
                    </Badge>
                    <span className="text-xs text-muted-foreground">{new Date(m.createdAt).toLocaleString()}</span>
                  </div>
                  <div className="whitespace-pre-wrap break-words text-sm">{m.content}</div>
                </div>
              ))
            )}
          </div>
          <Can perm="ragchat:edit">
            <div className="space-y-2">
              <Textarea
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                placeholder={t('ragchat.workbench.replyPlaceholder')}
                rows={3}
                aria-label={t('ragchat.workbench.reply')}
              />
              <div className="flex justify-end">
                <Button className="min-h-11 md:min-h-9" disabled={!draft.trim() || reply.isPending} onClick={() => void onSend()}>
                  <Send aria-hidden="true" />
                  {reply.isPending ? t('common.loading') : t('ragchat.workbench.send')}
                </Button>
              </div>
            </div>
          </Can>
        </div>

        <div className="space-y-2 border-t pt-3">
          <h4 className="flex items-center gap-1.5 text-sm font-semibold">
            <StickyNote aria-hidden="true" className="size-4" />
            {t('ragchat.workbench.notes')}
          </h4>
          <p className="text-xs text-muted-foreground">{t('ragchat.workbench.notesHint')}</p>
          <div className="max-h-[30vh] space-y-2 overflow-y-auto rounded-lg border p-3">
            {notesLoading ? (
              <div className="py-6 text-center text-sm text-muted-foreground">{t('common.loading')}</div>
            ) : (notes?.length ?? 0) === 0 ? (
              <div className="py-6 text-center text-sm text-muted-foreground">{t('ragchat.workbench.notesEmpty')}</div>
            ) : (
              (notes ?? []).map((n) => (
                <div key={n.id} className="flex items-start justify-between gap-2 rounded-md bg-muted/40 p-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="truncate text-xs font-medium">{n.authorName || t('ragchat.workbench.noteAuthor')}</span>
                      <span className="text-xs text-muted-foreground">{new Date(n.createdAt).toLocaleString()}</span>
                      {n.visibility === 'private' ? <Badge variant="secondary">{t('ragchat.workbench.notePrivate')}</Badge> : null}
                    </div>
                    <div className="whitespace-pre-wrap break-words text-sm">{n.content}</div>
                  </div>
                  <Can perm="ragchat:edit">
                    <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => void onDeleteNote(n.id)}>
                      <Trash2 aria-hidden="true" />
                    </Button>
                  </Can>
                </div>
              ))
            )}
          </div>
          <Can perm="ragchat:edit">
            <div className="space-y-2">
              <Textarea
                ref={noteRef}
                value={noteDraft}
                onChange={onNoteChange}
                onKeyDown={onNoteKeyDown}
                placeholder={t('ragchat.workbench.notePlaceholder')}
                rows={2}
                aria-label={t('ragchat.workbench.noteAdd')}
              />
              {mention && (candidates?.length ?? 0) > 0 ? (
                <ul role="listbox" aria-label={t('ragchat.workbench.mentionPick')} className="max-h-44 overflow-y-auto rounded-md border bg-popover">
                  {(candidates ?? []).map((c) => (
                    <li key={c.username}>
                      <button
                        type="button"
                        className={(candidates ?? []).indexOf(c) === mentionIndex ? 'flex min-h-11 w-full items-center justify-between gap-2 bg-muted px-3 text-start text-sm' : 'flex min-h-11 w-full items-center justify-between gap-2 px-3 text-start text-sm hover:bg-muted'}
                        onMouseEnter={() => setMentionIndex((candidates ?? []).indexOf(c))}
                        onClick={() => insertMention(c.username)}
                      >
                        <span className="truncate">{c.nickname || c.username}</span>
                        <span className="num shrink-0 text-xs text-muted-foreground">@{c.username}</span>
                      </button>
                    </li>
                  ))}
                </ul>
              ) : null}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Select value={noteVisibility} onValueChange={(v) => setNoteVisibility(v === 'private' ? 'private' : 'team')}>
                  <SelectTrigger className="w-full md:w-40" aria-label={t('ragchat.workbench.noteVisibility')}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="team">{t('ragchat.workbench.noteTeam')}</SelectItem>
                    <SelectItem value="private">{t('ragchat.workbench.notePrivate')}</SelectItem>
                  </SelectContent>
                </Select>
                <Button variant="outline" className="min-h-11 md:min-h-9" disabled={!noteDraft.trim() || addNote.isPending} onClick={() => void onAddNote()}>
                  <StickyNote aria-hidden="true" />
                  {addNote.isPending ? t('common.loading') : t('ragchat.workbench.noteAdd')}
                </Button>
              </div>
            </div>
          </Can>
        </div>
      </div>
    </ResponsiveDialog>
  )
}
