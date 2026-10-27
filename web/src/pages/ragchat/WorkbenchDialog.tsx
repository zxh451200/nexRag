import { useState } from 'react'
import { Send, UserCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Textarea } from '@/framework/ui/textarea'
import { useClaimTicket, useConversationDetail, useReplyTicket, type Ticket } from './api'

// WorkbenchDialog 人工坐席工作台：查看转人工会话的完整记录，并以坐席身份回复（回复即认领并推进状态）。
export function WorkbenchDialog({ ticket, open, onOpenChange }: { ticket: Ticket | null; open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState('')
  const convId = ticket?.conversationId ?? null
  const { data: detail, isLoading } = useConversationDetail(open ? convId : null)
  const reply = useReplyTicket(convId ?? undefined)
  const claim = useClaimTicket()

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

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={t('ragchat.workbench.title')} size="xl">
      <div className="flex flex-col gap-3">
        <div className="flex items-center justify-between gap-2">
          <div className="min-w-0">
            <div className="truncate text-sm font-medium">{ticket?.question || '-'}</div>
            <div className="text-xs text-muted-foreground">{t('ragchat.workbench.channel')}: {ticket?.channel || '-'}</div>
          </div>
          <Can perm="ragchat:edit">
            <Button variant="outline" size="sm" className="min-h-11 md:min-h-9" disabled={claim.isPending} onClick={() => void onClaim()}>
              <UserCheck aria-hidden="true" />
              {t('ragchat.workbench.claim')}
            </Button>
          </Can>
        </div>

        <div className="max-h-[45vh] space-y-2 overflow-y-auto rounded-lg border p-3">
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
    </ResponsiveDialog>
  )
}
