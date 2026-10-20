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
import { useSaveEmbeddingProfile, type EmbeddingProfile, type EmbeddingProfileForm } from './api'

export interface EmbeddingProfileFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: EmbeddingProfile | null
}

interface FormValues {
  name: string
  provider: string
  model: string
  dimension: string
  baseUrl: string
  apiKey: string
  enabled: boolean
}

const empty: FormValues = {
  name: '',
  provider: '',
  model: '',
  dimension: '',
  baseUrl: '',
  apiKey: '',
  enabled: true,
}

function toValues(p: EmbeddingProfile): FormValues {
  return {
    name: p.name,
    provider: p.provider,
    model: p.model,
    dimension: p.dimension ? String(p.dimension) : '',
    baseUrl: p.baseUrl,
    apiKey: '', // 留空表示不修改
    enabled: p.enabled,
  }
}

function toBody(v: FormValues): EmbeddingProfileForm {
  const n = Number(v.dimension)
  return {
    name: v.name.trim(),
    provider: v.provider.trim(),
    model: v.model.trim(),
    dimension: Number.isFinite(n) ? n : 0,
    baseUrl: v.baseUrl.trim(),
    apiKey: v.apiKey,
    enabled: v.enabled,
  }
}

export function EmbeddingProfileFormDialog({ open, onOpenChange, editing }: EmbeddingProfileFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveEmbeddingProfile()

  const schema = useMemo(
    () => z.object({ name: z.string().trim().min(1, t('ragmodel.validation.nameRequired')).max(128) }),
    [t],
  )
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

  const formId = 'ragmodel-profile-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragmodel.profile.edit') : t('ragmodel.profile.add')}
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
                    <Input placeholder="openai / qwen / bge / tei" {...field} value={field.value as string} />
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
                    <Input placeholder="bge-m3" {...field} value={field.value as string} />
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
                    <Input placeholder="http://127.0.0.1:8080/v1" {...field} value={field.value as string} />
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
            <FormField
              control={form.control}
              name="apiKey"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragmodel.field.apiKey')}</FormLabel>
                  <FormControl>
                    <Input
                      type="password"
                      autoComplete="off"
                      placeholder={editing ? t('ragmodel.profile.apiKeyKeep') : ''}
                      {...field}
                      value={field.value as string}
                    />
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
          </FormGrid>
        </FormLayout>
      </Form>
    </ResponsiveDialog>
  )
}