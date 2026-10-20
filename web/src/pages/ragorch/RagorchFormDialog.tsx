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
import { Textarea } from '@/framework/ui/textarea'
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { useSaveWorkflow, type Workflow, type WorkflowForm } from './api'

export interface RagorchFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Workflow | null
  onCreate?: (id: string) => void
}

interface FormValues {
  name: string
  description: string
  enabled: boolean
}

const empty: FormValues = { name: '', description: '', enabled: true }

function toValues(w: Workflow): FormValues {
  return { name: w.name, description: w.description ?? '', enabled: w.enabled }
}

/** 工作流元信息表单（名称 / 描述 / 启用）。图由画布编辑器单独保存。 */
export function RagorchFormDialog({ open, onOpenChange, editing, onCreate }: RagorchFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveWorkflow()

  const schema = useMemo(
    () => z.object({
      name: z.string().trim().max(255).min(1, t('ragorch.validation.nameRequired')),
      description: z.string().max(2000),
      enabled: z.boolean(),
    }),
    [t],
  )

  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    const body: WorkflowForm = { name: v.name.trim(), description: v.description, enabled: v.enabled }
    try {
      const saved = await save.mutateAsync({ id: editing?.id, data: body })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
      if (!editing && onCreate && saved) onCreate(saved.id)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragorch-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragorch.action.edit') : t('ragorch.action.add')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button type="submit" form={formId} disabled={save.isPending}>{t('common.save')}</Button>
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
                  <FormLabel>{t('ragorch.field.name')}</FormLabel>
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
                  <FormLabel>{t('ragorch.field.description')}</FormLabel>
                  <FormControl>
                    <Textarea {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="enabled"
              render={({ field }) => (
                <FormItem className="flex flex-row items-center justify-between gap-2">
                  <FormLabel>{t('ragorch.field.enabled')}</FormLabel>
                  <FormControl>
                    <Switch checked={field.value as boolean} onCheckedChange={field.onChange} />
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
