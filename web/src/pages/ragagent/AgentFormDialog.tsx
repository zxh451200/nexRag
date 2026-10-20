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
import { useSaveAgent, type Agent, type AgentForm, type AgentKind } from './api'

export interface AgentFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Agent | null
}

interface FormValues {
  name: string
  description: string
  kind: AgentKind
  model: string
  kbIds: string
  systemPrompt: string
  tools: string
  enabled: boolean
}

const empty: FormValues = {
  name: '',
  description: '',
  kind: 'chat',
  model: '',
  kbIds: '',
  systemPrompt: '',
  tools: '',
  enabled: true,
}

function toValues(r: Agent): FormValues {
  return {
    name: r.name,
    description: r.description,
    kind: r.kind,
    model: r.model,
    kbIds: r.kbIds.join(','),
    systemPrompt: r.systemPrompt,
    tools: r.tools.join(','),
    enabled: r.enabled,
  }
}

const splitIDs = (s: string) => s.split(',').map((x) => x.trim()).filter(Boolean)

function toBody(v: FormValues): AgentForm {
  return {
    name: v.name.trim(),
    description: v.description,
    kind: v.kind,
    model: v.model.trim(),
    kbIds: splitIDs(v.kbIds),
    systemPrompt: v.systemPrompt,
    tools: splitIDs(v.tools),
    enabled: v.enabled,
  }
}

export function AgentFormDialog({ open, onOpenChange, editing }: AgentFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveAgent()

  const schema = useMemo(
    () => z.object({ name: z.string().trim().min(1, t('ragagent.validation.nameRequired')).max(255) }),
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

  const formId = 'ragagent-agent-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragagent.agent.action.edit') : t('ragagent.agent.action.add')}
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
              name="kind"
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
                      <SelectItem value="chat">{t('ragagent.kind.chat')}</SelectItem>
                      <SelectItem value="tool">{t('ragagent.kind.tool')}</SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="model"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragagent.field.model')}</FormLabel>
                  <FormControl>
                    <Input placeholder="gpt-4o-mini" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="kbIds"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragagent.field.kbIds')}</FormLabel>
                  <FormControl>
                    <Input placeholder="1880000000000000001,1880000000000000002" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="tools"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragagent.field.tools')}</FormLabel>
                  <FormControl>
                    <Input placeholder="1890000000000000001" {...field} value={field.value as string} />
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
                  <FormLabel>{t('ragagent.field.systemPrompt')}</FormLabel>
                  <FormControl>
                    <Textarea rows={4} {...field} value={field.value as string} />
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