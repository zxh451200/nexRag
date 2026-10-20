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
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useRagappList, useSaveAbTest, type AbTest, type AbTestForm } from './api'

export interface RagappAbTestDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: AbTest | null
}

interface FormValues {
  name: string
  appId: string
  variantA: string
  variantB: string
  metric: string
  status: string
  result: string
}

const empty: FormValues = { name: '', appId: '', variantA: '', variantB: '', metric: '', status: 'draft', result: '' }

function toValues(r: AbTest): FormValues {
  return { name: r.name, appId: r.appId, variantA: r.variantA, variantB: r.variantB, metric: r.metric, status: r.status || 'draft', result: r.result }
}

export function RagappAbTestDialog({ open, onOpenChange, editing }: RagappAbTestDialogProps) {
  const { t } = useTranslation()
  const save = useSaveAbTest()
  const { data: appData } = useRagappList({ page: 1, pageSize: 100 })
  const apps = appData?.list ?? []
  const schema = useMemo(
    () => z.object({ name: z.string().trim().min(1, t('ragapp.validation.nameRequired')).max(255) }),
    [t],
  )
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    const data: AbTestForm = { name: v.name.trim(), appId: v.appId, variantA: v.variantA, variantB: v.variantB, metric: v.metric.trim(), status: v.status, result: v.result }
    try {
      await save.mutateAsync({ id: editing?.id, data })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragapp-ab-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragapp.ab.edit') : t('ragapp.ab.add')}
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
                  <FormLabel>{t('ragapp.ab.name')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="appId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.ab.appId')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue placeholder={t('ragapp.publish.pickApp')} />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {apps.map((a) => (
                        <SelectItem key={a.id} value={a.id}>
                          {a.name}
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
              name="variantA"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.ab.variantA')}</FormLabel>
                  <FormControl>
                    <Textarea rows={2} placeholder='{"systemPrompt":"..."}' {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="variantB"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.ab.variantB')}</FormLabel>
                  <FormControl>
                    <Textarea rows={2} placeholder='{"systemPrompt":"..."}' {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="metric"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.ab.metric')}</FormLabel>
                  <FormControl>
                    <Input placeholder="ctr / csat" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="status"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.ab.status')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value="draft">{t('ragapp.abStatus.draft')}</SelectItem>
                      <SelectItem value="running">{t('ragapp.abStatus.running')}</SelectItem>
                      <SelectItem value="done">{t('ragapp.abStatus.done')}</SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="result"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.ab.result')}</FormLabel>
                  <FormControl>
                    <Textarea rows={2} placeholder='{"a":0.1,"b":0.2}' {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </FormGrid>
        </FormLayout>
      </Form>
    </ResponsiveDialog>
  )
}
