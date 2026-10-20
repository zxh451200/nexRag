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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { useSaveTool, type Tool, type ToolForm, type ToolType } from './api'

export interface ToolFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Tool | null
}

interface FormValues {
  name: string
  type: ToolType
  description: string
  config: string
  enabled: boolean
}

const empty: FormValues = { name: '', type: 'http', description: '', config: '{\n  "url": "",\n  "method": "GET"\n}', enabled: true }

function toValues(r: Tool): FormValues {
  return { name: r.name, type: r.type, description: r.description, config: JSON.stringify(r.config ?? {}, null, 2), enabled: r.enabled }
}

export function ToolFormDialog({ open, onOpenChange, editing }: ToolFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveTool()

  const schema = useMemo(
    () =>
      z.object({
        name: z.string().trim().min(1, t('ragagent.validation.nameRequired')).max(255),
        config: z.string().refine(
          (s) => {
            try {
              JSON.parse(s || '{}')
              return true
            } catch {
              return false
            }
          },
          t('ragagent.validation.configJson'),
        ),
      }),
    [t],
  )
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    try {
      const data: ToolForm = {
        name: v.name.trim(),
        type: v.type,
        description: v.description,
        config: JSON.parse(v.config || '{}') as Record<string, unknown>,
        enabled: v.enabled,
      }
      await save.mutateAsync({ id: editing?.id, data })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragagent-tool-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragagent.tool.action.edit') : t('ragagent.tool.action.add')}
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
                  <FormLabel>{t('ragagent.field.name')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="type"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragagent.field.kind')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value="http">{t('ragagent.toolType.http')}</SelectItem>
                      <SelectItem value="mcp">{t('ragagent.toolType.mcp')}</SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="description"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragagent.field.description')}</FormLabel>
                  <FormControl>
                    <Textarea rows={2} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="config"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragagent.field.config')}</FormLabel>
                  <FormControl>
                    <Textarea rows={6} className="font-mono text-xs" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="enabled"
              render={({ field }) => (
                <FormItem className="flex flex-row items-center justify-between rounded-lg border p-3">
                  <FormLabel>{t('ragagent.field.enabled')}</FormLabel>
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