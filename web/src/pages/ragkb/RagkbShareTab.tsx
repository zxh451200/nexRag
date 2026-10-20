import { useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Plus, Trash2 } from 'lucide-react'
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
import { useKbList, useRevokeShare, useShareList, useSharedKbList, useUpsertShare, type KbShare, type ShareForm, type SharedKb } from './api'

const PERMISSIONS = ['read'] as const

interface FormValues {
  targetTenantId: string
  permission: string
  remark: string
}

const empty: FormValues = { targetTenantId: '', permission: 'read', remark: '' }

function ShareDialog({
  open,
  onOpenChange,
  kbId,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  kbId: string
}) {
  const { t } = useTranslation()
  const upsert = useUpsertShare(kbId)

  const schema = useMemo(
    () =>
      z.object({
        targetTenantId: z.string().trim().min(1, t('ragkb.validation.targetTenantIdRequired')),
        permission: z.string().min(1, t('ragkb.validation.roleRequired')),
        remark: z.string().max(255).optional(),
      }),
    [t],
  )

  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(empty)
  }, [open, form])

  const onSubmit = form.handleSubmit(async (v) => {
    try {
      const data: ShareForm = {
        targetTenantId: v.targetTenantId.trim(),
        permission: v.permission,
        remark: v.remark.trim(),
      }
      await upsert.mutateAsync(data)
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragkb-share-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ragkb.share.add')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form={formId} disabled={upsert.isPending}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      <Form {...form}>
        <FormLayout id={formId} onSubmit={onSubmit} showRequiredHint>
          <FormGrid cols={1}>
            <FormField
              control={form.control}
              name="targetTenantId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.share.targetTenantId')}</FormLabel>
                  <FormControl>
                    <Input inputMode="numeric" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="permission"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.share.permission')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {PERMISSIONS.map((p) => (
                        <SelectItem key={p} value={p}>
                          {t(`ragkb.share.permissionValue.${p}`)}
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
              name="remark"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.share.remark')}</FormLabel>
                  <FormControl>
                    <Input {...field} />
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

export function RagkbShareTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [kbId, setKbId] = useState('')
  const { data: kbData } = useKbList({ page: 1, pageSize: 200 })
  const { data: shares, isLoading } = useShareList(kbId || null)
  const { data: received, isLoading: receivedLoading } = useSharedKbList()
  const revoke = useRevokeShare(kbId)
  const [dialogOpen, setDialogOpen] = useState(false)

  const onRevoke = async (s: KbShare) => {
    if (!(await confirm({ destructive: true, description: t('ragkb.share.revokeConfirm') }))) return
    try {
      await revoke.mutateAsync(s.id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const permissionLabel = (p: string) => t(`ragkb.share.permissionValue.${p}`, { defaultValue: p })

  const columns: Column<KbShare>[] = [
    { key: 'targetTenantId', title: t('ragkb.share.targetTenantId'), mobile: 'title' },
    {
      key: 'permission',
      title: t('ragkb.share.permission'),
      render: (r) => <Badge variant="secondary">{permissionLabel(r.permission)}</Badge>,
    },
    {
      key: 'enabled',
      title: t('ragkb.share.enabled'),
      render: (r) => (
        <Badge variant={r.enabled ? 'success' : 'outline'}>
          {r.enabled ? t('ragkb.share.enabledYes') : t('ragkb.share.enabledNo')}
        </Badge>
      ),
    },
    { key: 'remark', title: t('ragkb.share.remark'), mobile: 'hidden' },
  ]

  const receivedColumns: Column<SharedKb>[] = [
    { key: 'name', title: t('ragkb.field.name'), mobile: 'title' },
    { key: 'description', title: t('ragkb.field.description'), mobile: 'sub' },
    { key: 'tenantId', title: t('ragkb.share.ownerTenant') },
    {
      key: 'permission',
      title: t('ragkb.share.permission'),
      render: (r) => <Badge variant="secondary">{permissionLabel(r.permission)}</Badge>,
    },
  ]

  return (
    <div className="space-y-6">
      <div className="space-y-3">
        <div className="flex flex-wrap items-end gap-3">
          <div className="w-full md:w-72">
            <Select value={kbId} onValueChange={setKbId}>
              <SelectTrigger aria-label={t('ragkb.share.selectKb')}>
                <SelectValue placeholder={t('ragkb.share.selectKb')} />
              </SelectTrigger>
              <SelectContent>
                {(kbData?.list ?? []).map((kb) => (
                  <SelectItem key={kb.id} value={kb.id}>
                    {kb.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <Can perm="ragkb:edit">
            <Button disabled={!kbId} onClick={() => setDialogOpen(true)}>
              <Plus aria-hidden="true" />
              {t('ragkb.share.add')}
            </Button>
          </Can>
        </div>

        {kbId ? (
          <DataTable
            columns={columns}
            data={shares ?? []}
            rowKey="id"
            loading={isLoading}
            pagination={false}
            emptyText={t('ragkb.share.empty')}
            rowActions={(r) => (
              <Can perm="ragkb:edit">
                <Button
                  variant="ghost"
                  size="icon"
                  className="text-destructive"
                  aria-label={t('ragkb.share.revoke')}
                  onClick={() => onRevoke(r)}
                >
                  <Trash2 aria-hidden="true" />
                </Button>
              </Can>
            )}
          />
        ) : (
          <div className="py-6 text-center text-sm text-muted-foreground">{t('ragkb.share.selectKbHint')}</div>
        )}
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium text-foreground">{t('ragkb.share.received')}</h3>
        <DataTable
          columns={receivedColumns}
          data={received ?? []}
          rowKey="id"
          loading={receivedLoading}
          pagination={false}
          emptyText={t('ragkb.share.receivedEmpty')}
        />
      </div>

      <ShareDialog open={dialogOpen} onOpenChange={setDialogOpen} kbId={kbId} />
    </div>
  )
}
