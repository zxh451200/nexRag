import { useEffect, useMemo } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { FormGrid, FormLayout } from '@/framework/components/FormLayout'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Switch } from '@/framework/ui/switch'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { useSaveQuota, type Quota, type QuotaForm } from './api'

export interface QuotaFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Quota | null
}

interface FormValues {
  scope: string
  refId: string
  dailyTokens: string
  dailyRequests: string
  enabled: boolean
}

const empty: FormValues = { scope: 'tenant', refId: '', dailyTokens: '0', dailyRequests: '0', enabled: true }
const num = (s: string) => {
  const n = Number(s)
  return Number.isFinite(n) ? Math.trunc(n) : 0
}

function toValues(r: Quota): FormValues {
  return { scope: r.scope, refId: r.refId, dailyTokens: String(r.dailyTokens || 0), dailyRequests: String(r.dailyRequests || 0), enabled: r.enabled }
}

function toBody(v: FormValues): QuotaForm {
  return { scope: v.scope, refId: v.refId.trim(), dailyTokens: num(v.dailyTokens), dailyRequests: num(v.dailyRequests), enabled: v.enabled }
}

export function QuotaFormDialog({ open, onOpenChange, editing }: QuotaFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveQuota()
  const schema = useMemo(() => z.object({ scope: z.string().min(1) }), [])
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    try {
      await save.mutateAsync({ id: editing?.id, data: toBody(v) })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragapi-quota-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragapi.quota.action.edit') : t('ragapi.quota.action.add')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form={formId} disabled={save.isPending}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      <Form {...form}>
        <FormLayout id={formId} onSubmit={onSubmit} showRequiredHint>
          <FormGrid cols={1}>
            <FormField control={form.control} name="scope" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.scope')}</FormLabel>
                <Select value={field.value} onValueChange={field.onChange}>
                  <FormControl><SelectTrigger><SelectValue /></SelectTrigger></FormControl>
                  <SelectContent>
                    <SelectItem value="key">{t('ragapi.scope.key')}</SelectItem>
                    <SelectItem value="user">{t('ragapi.scope.user')}</SelectItem>
                    <SelectItem value="tenant">{t('ragapi.scope.tenant')}</SelectItem>
                  </SelectContent>
                </Select><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="refId" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.refId')}</FormLabel><FormControl><Input placeholder="key id / user id（tenant 留空）" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="dailyTokens" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.dailyTokens')}</FormLabel><FormControl><Input inputMode="numeric" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="dailyRequests" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.dailyRequests')}</FormLabel><FormControl><Input inputMode="numeric" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="enabled" render={({ field }) => (
              <FormItem className="flex flex-row items-center justify-between rounded-lg border p-3"><FormLabel>{t('ragapi.field.enabled')}</FormLabel><FormControl><Switch checked={field.value} onCheckedChange={field.onChange} /></FormControl></FormItem>
            )} />
          </FormGrid>
        </FormLayout>
      </Form>
    </ResponsiveDialog>
  )
}