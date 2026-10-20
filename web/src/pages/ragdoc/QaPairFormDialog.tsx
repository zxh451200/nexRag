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
import { useKbList } from '@/pages/ragkb/api'
import { useSaveQAPair, type QAPair, type QAPairForm } from './api'

export interface QaPairFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: QAPair | null
}

interface FormValues {
  kbId: string
  question: string
  answer: string
  sourceDocId: string
  enabled: boolean
}

const empty: FormValues = { kbId: '', question: '', answer: '', sourceDocId: '', enabled: true }

function toValues(r: QAPair): FormValues {
  return { kbId: r.kbId, question: r.question, answer: r.answer, sourceDocId: r.sourceDocId, enabled: r.enabled }
}

export function QaPairFormDialog({ open, onOpenChange, editing }: QaPairFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveQAPair()
  const { data: kbData } = useKbList({ page: 1, pageSize: 200 })

  const schema = useMemo(
    () =>
      z.object({
        kbId: z.string().min(1, t('ragdoc.validation.kbRequired')),
        question: z.string().trim().min(1, t('ragdoc.validation.questionRequired')).max(1024),
      }),
    [t],
  )
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    const data: QAPairForm = {
      kbId: v.kbId,
      question: v.question.trim(),
      answer: v.answer,
      sourceDocId: v.sourceDocId.trim(),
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

  const formId = 'ragdoc-qa-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragdoc.qa.action.edit') : t('ragdoc.qa.action.add')}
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
              name="kbId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.field.kbId')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue placeholder={t('ragdoc.field.kbIdPlaceholder')} />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {(kbData?.list ?? []).map((kb) => (
                        <SelectItem key={kb.id} value={kb.id}>
                          {kb.name}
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
              name="question"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.qa.field.question')}</FormLabel>
                  <FormControl>
                    <Textarea rows={2} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="answer"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.qa.field.answer')}</FormLabel>
                  <FormControl>
                    <Textarea rows={4} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="sourceDocId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.qa.field.sourceDocId')}</FormLabel>
                  <FormControl>
                    <Input placeholder="1880000000000001001" {...field} value={field.value as string} />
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
                  <FormLabel>{t('ragdoc.field.enabled')}</FormLabel>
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