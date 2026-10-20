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
import { Textarea } from '@/framework/ui/textarea'
import { Switch } from '@/framework/ui/switch'
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { useSavePrompt, type PromptForm, type PromptTemplate } from './api'

export interface PromptDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: PromptTemplate | null
}

interface FormValues {
  name: string
  scene: string
  systemPrompt: string
  enabled: boolean
}

const empty: FormValues = { name: '', scene: 'chat', systemPrompt: '', enabled: true }

function toValues(r: PromptTemplate): FormValues {
  return { name: r.name, scene: r.scene, systemPrompt: r.systemPrompt, enabled: r.enabled }
}

export function PromptDialog({ open, onOpenChange, editing }: PromptDialogProps) {
  const { t } = useTranslation()
  const save = useSavePrompt()

  const schema = useMemo(
    () => z.object({ name: z.string().trim().min(1, t('ragchat.validation.nameRequired')).max(255) }),
    [t],
  )

  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    const data: PromptForm = {
      name: v.name.trim(),
      scene: v.scene.trim(),
      systemPrompt: v.systemPrompt,
      enabled: v.enabled,
    }
    try {
      await save.mutateAsync({ id: editing?.id, data })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragchat-prompt-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragchat.action.edit') : t('ragchat.action.add')}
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
                  <FormLabel>{t('ragchat.field.name')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="scene"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchat.field.scene')}</FormLabel>
                  <FormControl>
                    <Input placeholder="chat" {...field} value={field.value} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="systemPrompt"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchat.field.systemPrompt')}</FormLabel>
                  <FormControl>
                    <Textarea rows={5} {...field} value={field.value} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="enabled"
              render={({ field }) => (
                <FormItem className="flex flex-row items-center justify-between rounded-md border border-border p-3">
                  <FormLabel>{t('ragchat.field.enabled')}</FormLabel>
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