import { useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Check, Plus, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { FormGrid, FormLayout } from '@/framework/components/FormLayout'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { Input } from '@/framework/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { Textarea } from '@/framework/ui/textarea'
import { useApprovalList, useDecideApproval, useKbList, useSubmitApproval, type Approval, type ApprovalForm } from './api'

const STATUSES = ['', 'pending', 'approved', 'rejected'] as const
const ACTIONS = ['publish', 'offline', 'delete'] as const

const statusVariant: Record<string, 'default' | 'secondary' | 'destructive' | 'success' | 'warning' | 'outline'> = {
  pending: 'warning',
  approved: 'success',
  rejected: 'destructive',
}

interface SubmitValues {
  kbId: string
  docId: string
  action: string
  reason: string
}

const emptySubmit: SubmitValues = { kbId: '', docId: '', action: 'publish', reason: '' }

function SubmitDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { t } = useTranslation()
  const submit = useSubmitApproval()
  const { data: kbData } = useKbList({ page: 1, pageSize: 200 })

  const schema = useMemo(
    () =>
      z.object({
        kbId: z.string().min(1, t('ragkb.validation.kbRequired')),
        action: z.string().min(1, t('ragkb.validation.actionRequired')),
      }),
    [t],
  )

  const form = useForm<SubmitValues>({ resolver: zodResolver(schema) as never, defaultValues: emptySubmit })

  useEffect(() => {
    if (open) form.reset(emptySubmit)
  }, [open, form])

  const onSubmit = form.handleSubmit(async (v) => {
    try {
      const data: ApprovalForm = { kbId: v.kbId, docId: v.docId.trim(), action: v.action, reason: v.reason.trim() }
      await submit.mutateAsync(data)
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragkb-approval-submit-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ragkb.approval.submit')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form={formId} disabled={submit.isPending}>
            {t('common.submit')}
          </Button>
        </>
      }
    >
      <Form {...form}>
        <FormLayout id={formId} onSubmit={onSubmit} showRequiredHint>
          <FormGrid cols={1}>
            <FormField
              control={form.control}
              name="kbId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.kb')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue placeholder={t('ragkb.member.selectKb')} />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {(kbData?.list ?? []).map((kb) => (
                        <SelectItem key={kb.id} value={kb.id}>
                          {kb.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="docId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.docId')}</FormLabel>
                  <FormControl>
                    <Input inputMode="numeric" placeholder={t('ragkb.approval.docIdHint')} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="action"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.action')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {ACTIONS.map((a) => (
                        <SelectItem key={a} value={a}>
                          {t(`ragkb.approval.action.${a}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="reason"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.reason')}</FormLabel>
                  <FormControl>
                    <Textarea rows={3} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </FormGrid>
        </FormLayout>
      </Form>
    </ResponsiveDialog>
  )
}

function RejectDialog({
  open,
  onOpenChange,
  target,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  target: Approval | null
}) {
  const { t } = useTranslation()
  const decide = useDecideApproval()
  const schema = useMemo(() => z.object({ note: z.string().trim().min(1, t('ragkb.validation.noteRequired')) }), [t])
  const form = useForm<{ note: string }>({ resolver: zodResolver(schema) as never, defaultValues: { note: '' } })

  useEffect(() => {
    if (open) form.reset({ note: '' })
  }, [open, form])

  const onSubmit = form.handleSubmit(async (v) => {
    if (!target) return
    try {
      await decide.mutateAsync({ id: target.id, approve: false, note: v.note.trim() })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragkb-approval-reject-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ragkb.approval.reject')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form={formId} variant="destructive" disabled={decide.isPending}>
            {t('ragkb.approval.reject')}
          </Button>
        </>
      }
    >
      <Form {...form}>
        <FormLayout id={formId} onSubmit={onSubmit} showRequiredHint>
          <FormField
            control={form.control}
            name="note"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('ragkb.field.note')}</FormLabel>
                <FormControl>
                  <Textarea rows={3} {...field} value={field.value as string} />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
        </FormLayout>
      </Form>
    </ResponsiveDialog>
  )
}

export function RagkbApprovalTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [status, setStatus] = useState('')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useApprovalList({ status, page, pageSize })
  const decide = useDecideApproval()
  const [submitOpen, setSubmitOpen] = useState(false)
  const [rejectOpen, setRejectOpen] = useState(false)
  const [rejecting, setRejecting] = useState<Approval | null>(null)

  const onApprove = async (row: Approval) => {
    if (!(await confirm({ description: t('ragkb.approval.approveConfirm') }))) return
    try {
      await decide.mutateAsync({ id: row.id, approve: true })
      toast.success(t('common.operateSuccess'))
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  const openReject = (row: Approval) => {
    setRejecting(row)
    setRejectOpen(true)
  }

  const statusLabel = (s: string) => t(`ragkb.approval.status.${s}`, { defaultValue: s })
  const actionLabel = (a: string) => t(`ragkb.approval.action.${a}`, { defaultValue: a })

  const columns: Column<Approval>[] = [
    { key: 'action', title: t('ragkb.field.action'), mobile: 'title', render: (r) => actionLabel(r.action) },
    {
      key: 'status',
      title: t('ragkb.field.status'),
      mobile: 'sub',
      render: (r) => <Badge variant={statusVariant[r.status] ?? 'outline'}>{statusLabel(r.status)}</Badge>,
    },
    { key: 'reason', title: t('ragkb.field.reason'), mobile: 'hidden', render: (r) => <span className="line-clamp-1">{r.reason || '-'}</span> },
    { key: 'docId', title: t('ragkb.field.docId'), mobile: 'hidden' },
    { key: 'createdAt', title: t('ragkb.field.createdAt'), mobile: 'hidden' },
  ]

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-end gap-3">
        <div className="w-full md:w-56">
          <Select
            value={status}
            onValueChange={(v) => {
              setStatus(v)
              setPage(1)
            }}
          >
            <SelectTrigger aria-label={t('ragkb.field.status')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {STATUSES.map((s) => (
                <SelectItem key={s || 'all'} value={s}>
                  {s ? statusLabel(s) : t('ragkb.approval.all')}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <Can perm="ragkb:edit">
          <Button onClick={() => setSubmitOpen(true)}>
            <Plus aria-hidden="true" />
            {t('ragkb.approval.submit')}
          </Button>
        </Can>
      </div>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragkb-approvals"
        pagination={{
          page,
          pageSize,
          total: data?.total ?? 0,
          onChange: (p, s) => {
            setPage(p)
            setPageSize(s)
          },
        }}
        emptyText={t('ragkb.approval.empty')}
        rowActions={(r) =>
          r.status === 'pending' ? (
            <Can perm="ragkb:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragkb.approval.approve')} onClick={() => onApprove(r)}>
                <Check aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('ragkb.approval.reject')} onClick={() => openReject(r)}>
                <X aria-hidden="true" />
              </Button>
            </Can>
          ) : (
            <span className="text-muted-foreground">-</span>
          )
        }
      />

      <SubmitDialog open={submitOpen} onOpenChange={setSubmitOpen} />
      <RejectDialog open={rejectOpen} onOpenChange={setRejectOpen} target={rejecting} />
    </div>
  )
}