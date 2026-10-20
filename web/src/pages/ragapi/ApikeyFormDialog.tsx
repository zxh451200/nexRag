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
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { useSaveKey, type ApiKeyForm, type ApiKeyRow } from './api'

export interface ApikeyFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: ApiKeyRow | null
  onCreated?: (key: string) => void
}

interface FormValues {
  name: string
  scopes: string
  kbIds: string
  model: string
  quotaDaily: string
  expireAt: string
  enabled: boolean
}

const empty: FormValues = { name: '', scopes: 'chat', kbIds: '', model: '', quotaDaily: '0', expireAt: '', enabled: true }

function toValues(r: ApiKeyRow): FormValues {
  return {
    name: r.name,
    scopes: r.scopes,
    kbIds: r.kbIds.join(','),
    model: r.model,
    quotaDaily: String(r.quotaDaily || 0),
    expireAt: r.expireAt ? r.expireAt.slice(0, 10) : '',
    enabled: r.enabled,
  }
}

const splitIDs = (s: string) => s.split(',').map((x) => x.trim()).filter(Boolean)
const num = (s: string) => {
  const n = Number(s)
  return Number.isFinite(n) ? n : 0
}

function toBody(v: FormValues): ApiKeyForm {
  return {
    name: v.name.trim(),
    scopes: v.scopes.trim(),
    kbIds: splitIDs(v.kbIds),
    model: v.model.trim(),
    quotaDaily: num(v.quotaDaily),
    expireAt: v.expireAt.trim() ? v.expireAt.trim() : null,
    enabled: v.enabled,
  }
}

export function ApikeyFormDialog({ open, onOpenChange, editing, onCreated }: ApikeyFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveKey()
  const schema = useMemo(() => z.object({ name: z.string().trim().min(1, t('ragapi.validation.nameRequired')).max(255) }), [t])
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    try {
      const res = await save.mutateAsync({ id: editing?.id, data: toBody(v) })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
      if (!editing && res.key) onCreated?.(res.key)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragapi-key-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragapi.key.action.edit') : t('ragapi.key.action.add')}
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
            <FormField control={form.control} name="name" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.name')}</FormLabel><FormControl><Input {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="scopes" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.scopes')}</FormLabel><FormControl><Input placeholder="chat,embeddings,rerank" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="kbIds" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.kbIds')}</FormLabel><FormControl><Input placeholder="1880000000000000001" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="model" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.model')}</FormLabel><FormControl><Input placeholder="gpt-4o-mini" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="quotaDaily" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.quotaDaily')}</FormLabel><FormControl><Input inputMode="numeric" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="expireAt" render={({ field }) => (
              <FormItem><FormLabel>{t('ragapi.field.expireAt')}</FormLabel><FormControl><Input type="date" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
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