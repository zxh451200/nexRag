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
import { useSaveVoice, type VoiceProfile, type VoiceForm, type VoiceKind } from './api'

export interface RagvoiceFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: VoiceProfile | null
}

interface FormValues {
  name: string
  kind: VoiceKind
  provider: string
  baseUrl: string
  model: string
  voice: string
  apiKey: string
  enabled: boolean
  isDefault: boolean
}

const empty: FormValues = { name: '', kind: 'asr', provider: 'openai', baseUrl: '', model: '', voice: '', apiKey: '', enabled: true, isDefault: false }

function toValues(r: VoiceProfile): FormValues {
  return { name: r.name, kind: r.kind, provider: r.provider, baseUrl: r.baseUrl, model: r.model, voice: r.voice, apiKey: r.apiKey, enabled: r.enabled, isDefault: r.isDefault }
}

function toBody(v: FormValues): VoiceForm {
  return { name: v.name.trim(), kind: v.kind, provider: v.provider.trim(), baseUrl: v.baseUrl.trim(), model: v.model.trim(), voice: v.voice.trim(), apiKey: v.apiKey, enabled: v.enabled, isDefault: v.isDefault }
}

export function RagvoiceFormDialog({ open, onOpenChange, editing }: RagvoiceFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveVoice()
  const schema = useMemo(() => z.object({ name: z.string().trim().min(1, t('ragvoice.validation.nameRequired')).max(255) }), [t])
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

  const formId = 'ragvoice-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragvoice.action.edit') : t('ragvoice.action.add')}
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
              <FormItem><FormLabel>{t('ragvoice.field.name')}</FormLabel><FormControl><Input {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="kind" render={({ field }) => (
              <FormItem><FormLabel>{t('ragvoice.field.kind')}</FormLabel>
                <Select value={field.value} onValueChange={field.onChange}>
                  <FormControl><SelectTrigger><SelectValue /></SelectTrigger></FormControl>
                  <SelectContent>
                    <SelectItem value="asr">{t('ragvoice.kind.asr')}</SelectItem>
                    <SelectItem value="tts">{t('ragvoice.kind.tts')}</SelectItem>
                  </SelectContent>
                </Select><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="provider" render={({ field }) => (
              <FormItem><FormLabel>{t('ragvoice.field.provider')}</FormLabel><FormControl><Input placeholder="openai" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="baseUrl" render={({ field }) => (
              <FormItem><FormLabel>{t('ragvoice.field.baseUrl')}</FormLabel><FormControl><Input placeholder="http://localhost:9000/v1" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="model" render={({ field }) => (
              <FormItem><FormLabel>{t('ragvoice.field.model')}</FormLabel><FormControl><Input placeholder="faster-whisper" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="voice" render={({ field }) => (
              <FormItem><FormLabel>{t('ragvoice.field.voice')}</FormLabel><FormControl><Input placeholder="中文女" {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="apiKey" render={({ field }) => (
              <FormItem><FormLabel>{t('ragvoice.field.apiKey')}</FormLabel><FormControl><Input placeholder="sk-..." {...field} value={field.value as string} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name="enabled" render={({ field }) => (
              <FormItem className="flex flex-row items-center justify-between rounded-lg border p-3"><FormLabel>{t('ragvoice.field.enabled')}</FormLabel><FormControl><Switch checked={field.value} onCheckedChange={field.onChange} /></FormControl></FormItem>
            )} />
            <FormField control={form.control} name="isDefault" render={({ field }) => (
              <FormItem className="flex flex-row items-center justify-between rounded-lg border p-3"><FormLabel>{t('ragvoice.field.isDefault')}</FormLabel><FormControl><Switch checked={field.value} onCheckedChange={field.onChange} /></FormControl></FormItem>
            )} />
          </FormGrid>
        </FormLayout>
      </Form>
    </ResponsiveDialog>
  )
}