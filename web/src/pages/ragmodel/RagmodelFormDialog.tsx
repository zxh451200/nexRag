import { useEffect, useMemo } from 'react'
import { Controller, useForm } from 'react-hook-form'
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useSaveModel, type Model, type ModelForm } from './api'

export interface RagmodelFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Model | null
}

const KINDS = ['llm', 'embedding', 'rerank', 'asr', 'tts', 'ocr', 'engine'] as const

interface FormValues {
  kind: string
  name: string
  provider: string
  baseUrl: string
  model: string
  apiKey: string
  dimension: string
  enabled: boolean
  isDefault: boolean
}

const empty: FormValues = {
  kind: 'llm',
  name: '',
  provider: '',
  baseUrl: '',
  model: '',
  apiKey: '',
  dimension: '',
  enabled: true,
  isDefault: false,
}

function toValues(m: Model): FormValues {
  return {
    kind: m.kind || 'llm',
    name: m.name,
    provider: m.provider,
    baseUrl: m.baseUrl,
    model: m.model,
    apiKey: m.apiKey,
    dimension: m.dimension ? String(m.dimension) : '',
    enabled: m.enabled,
    isDefault: m.isDefault,
  }
}

function toBody(v: FormValues): ModelForm {
  const n = Number(v.dimension)
  return {
    kind: v.kind,
    name: v.name.trim(),
    provider: v.provider.trim(),
    baseUrl: v.baseUrl.trim(),
    model: v.model.trim(),
    apiKey: v.apiKey,
    dimension: Number.isFinite(n) ? n : 0,
    enabled: v.enabled,
    isDefault: v.isDefault,
  }
}

export function RagmodelFormDialog({ open, onOpenChange, editing }: RagmodelFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveModel()

  const schema = useMemo(() => z.object({ name: z.string().trim().min(1, t('ragmodel.validation.nameRequired')).max(255) }), [t])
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

  const formId = 'ragmodel-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragmodel.action.edit') : t('ragmodel.action.add')}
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
            <FormField
              control={form.control}
              name="kind"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.kind')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {KINDS.map((k) => (
                        <SelectItem key={k} value={k}>
                          {t(`ragmodel.kind.${k}`)}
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
              name="name"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.name')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="provider"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.provider')}</FormLabel>
                  <FormControl>
                    <Input placeholder="openai / qwen / bge / ragflow / native" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="baseUrl"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.baseUrl')}</FormLabel>
                  <FormControl>
                    <Input placeholder="http://127.0.0.1:8000/v1" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="model"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.model')}</FormLabel>
                  <FormControl>
                    <Input placeholder="bge-m3 / qwen-plus" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="apiKey"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.apiKey')}</FormLabel>
                  <FormControl>
                    <Input type="password" autoComplete="off" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="dimension"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.dimension')}</FormLabel>
                  <FormControl>
                    <Input type="number" inputMode="numeric" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Controller
              control={form.control}
              name="enabled"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.enabled')}</FormLabel>
                  <FormControl>
                    <Switch checked={field.value} onCheckedChange={field.onChange} />
                  </FormControl>
                </FormItem>
              )}
            />
            <Controller
              control={form.control}
              name="isDefault"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.isDefault')}</FormLabel>
                  <FormControl>
                    <Switch checked={field.value} onCheckedChange={field.onChange} />
                  </FormControl>
                </FormItem>
              )}
            />
          </FormGrid>
        </FormLayout>
      </Form>
    </ResponsiveDialog>
  )
}