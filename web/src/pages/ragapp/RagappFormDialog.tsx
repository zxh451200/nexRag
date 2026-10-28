import { useEffect, useMemo } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { FormGrid, FormLayout } from '@/framework/components/FormLayout'
import { Button } from '@/framework/ui/button'
import { Checkbox } from '@/framework/ui/checkbox'
import { Input } from '@/framework/ui/input'
import { Switch } from '@/framework/ui/switch'
import { Textarea } from '@/framework/ui/textarea'
import { Form, FormControl, FormDescription, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useKbList } from '@/pages/ragkb/api'
import { useSaveRagapp, type Ragapp, type RagappForm } from './api'

export interface RagappFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Ragapp | null
}

interface FormValues {
  name: string
  description: string
  mode: string
  kbIds: string[]
  systemPrompt: string
  model: string
  topk: string
  greeting: string
  brandColor: string
  brandLogoUrl: string
  hideBranding: boolean
  enabled: boolean
}

const empty: FormValues = {
  name: '',
  description: '',
  mode: 'simple',
  kbIds: [],
  systemPrompt: '',
  model: '',
  topk: '5',
  greeting: '',
  brandColor: '',
  brandLogoUrl: '',
  hideBranding: false,
  enabled: true,
}

function toValues(r: Ragapp): FormValues {
  return {
    name: r.name,
    description: r.description,
    mode: r.mode || 'simple',
    kbIds: r.kbIds ?? [],
    systemPrompt: r.systemPrompt,
    model: r.model,
    topk: r.topk ? String(r.topk) : '',
    greeting: r.greeting,
    brandColor: r.brandColor ?? '',
    brandLogoUrl: r.brandLogoUrl ?? '',
    hideBranding: !!r.hideBranding,
    enabled: r.enabled,
  }
}

function toBody(v: FormValues): RagappForm {
  const n = Number(v.topk)
  return {
    name: v.name.trim(),
    description: v.description,
    mode: v.mode,
    kbIds: v.kbIds,
    systemPrompt: v.systemPrompt,
    model: v.model.trim(),
    topk: Number.isFinite(n) ? n : 0,
    workflowId: '0',
    greeting: v.greeting,
    brandColor: v.brandColor.trim(),
    brandLogoUrl: v.brandLogoUrl.trim(),
    hideBranding: v.hideBranding,
    enabled: v.enabled,
  }
}

export function RagappFormDialog({ open, onOpenChange, editing }: RagappFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveRagapp()
  const { data: kbData } = useKbList({ page: 1, pageSize: 200 })
  const kbs = kbData?.list ?? []

  const schema = useMemo(
    () => z.object({ name: z.string().trim().min(1, t('ragapp.validation.nameRequired')).max(255) }),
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

  const formId = 'ragapp-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragapp.action.edit') : t('ragapp.action.add')}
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
                  <FormLabel>{t('ragapp.field.name')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="description"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.description')}</FormLabel>
                  <FormControl>
                    <Textarea rows={2} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="mode"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.mode')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value="simple">{t('ragapp.mode.simple')}</SelectItem>
                      <SelectItem value="workflow">{t('ragapp.mode.workflow')}</SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Controller
              control={form.control}
              name="kbIds"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.kbIds')}</FormLabel>
                  <div className="max-h-48 space-y-2 overflow-y-auto rounded-md border p-3">
                    {kbs.length === 0 ? (
                      <p className="text-sm text-muted-foreground">{t('ragapp.field.kbEmpty')}</p>
                    ) : (
                      kbs.map((kb) => {
                        const list = (field.value as string[]) ?? []
                        const checked = list.includes(kb.id)
                        return (
                          <label key={kb.id} className="flex min-h-11 items-center gap-3 text-sm">
                            <Checkbox
                              checked={checked}
                              onCheckedChange={(v) => {
                                field.onChange(v ? [...list, kb.id] : list.filter((x) => x !== kb.id))
                              }}
                            />
                            <span>{kb.name}</span>
                          </label>
                        )
                      })
                    )}
                  </div>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="systemPrompt"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.systemPrompt')}</FormLabel>
                  <FormControl>
                    <Textarea rows={3} placeholder={t('ragapp.field.systemPromptHint')} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="greeting"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.greeting')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="brandColor"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.brandColor')}</FormLabel>
                  <FormControl>
                    <Input type="text" placeholder="#2563eb" {...field} value={field.value as string} />
                  </FormControl>
                  <FormDescription>{t('ragapp.field.brandColorHint')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="brandLogoUrl"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.brandLogoUrl')}</FormLabel>
                  <FormControl>
                    <Input type="text" placeholder="https://…/logo.png" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Controller
              control={form.control}
              name="hideBranding"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.hideBranding')}</FormLabel>
                  <FormControl>
                    <Switch checked={field.value} onCheckedChange={field.onChange} />
                  </FormControl>
                  <FormDescription>{t('ragapp.field.hideBrandingHint')}</FormDescription>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="model"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.model')}</FormLabel>
                  <FormControl>
                    <Input placeholder="bge-m3 / qwen-plus" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="topk"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.field.topk')}</FormLabel>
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
                  <FormLabel>{t('ragapp.field.enabled')}</FormLabel>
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
