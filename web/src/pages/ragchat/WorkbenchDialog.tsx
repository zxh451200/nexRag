import { useEffect, useState } from 'react'
import { RotateCcw, Send, StickyNote, Trash2, UserCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Textarea } from '@/framework/ui/textarea'
import {
  useAddTicketNote,
  useClaimTicket,
  useConversationDetail,
  useDeleteTicketNote,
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
      const res = await addNote.mutateAsync(noteDraft.trim())
      setNoteDraft('')
      toast.success(res && res.mentions > 0 ? t('ragchat.workbench.noteAddedMentions', { n: res.mentions }) : t('ragchat.workbench.noteAdded'))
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
                value={noteDraft}
                onChange={(e) => setNoteDraft(e.target.value)}
                placeholder={t('ragchat.workbench.notePlaceholder')}
                rows={2}
                aria-label={t('ragchat.workbench.noteAdd')}
              />
              <div className="flex justify-end">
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
