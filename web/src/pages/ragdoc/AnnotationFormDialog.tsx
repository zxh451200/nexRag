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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { useSaveAnnotation, type Annotation, type AnnotationForm } from './api'

export interface AnnotationFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Annotation | null
}

interface FormValues {
  messageId: string
  question: string
  answer: string
  corrected: string
  status: string
}

const empty: FormValues = { messageId: '', question: '', answer: '', corrected: '', status: 'pending' }

function toValues(r: Annotation): FormValues {
  return { messageId: r.messageId, question: r.question, answer: r.answer, corrected: r.corrected, status: r.status }
}

export function AnnotationFormDialog({ open, onOpenChange, editing }: AnnotationFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveAnnotation()

  const schema = useMemo(
    () =>
      z.object({
        question: z.string().trim().min(1, t('ragdoc.validation.questionRequired')).max(1024),
      }),
    [t],
  )
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    const data: AnnotationForm = {
      messageId: v.messageId.trim(),
      question: v.question.trim(),
      answer: v.answer,
      corrected: v.corrected,
      status: v.status,
    }
    try {
      await save.mutateAsync({ id: editing?.id, data })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragdoc-annotation-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragdoc.annotation.action.edit') : t('ragdoc.annotation.action.add')}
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
              name="question"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.annotation.field.question')}</FormLabel>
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
                  <FormLabel>{t('ragdoc.annotation.field.answer')}</FormLabel>
                  <FormControl>
                    <Textarea rows={3} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="corrected"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.annotation.field.corrected')}</FormLabel>
                  <FormControl>
                    <Textarea rows={3} {...field} value={field.value as string} />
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
                  <FormLabel>{t('ragdoc.annotation.field.status')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value="pending">{t('ragdoc.annotationStatus.pending')}</SelectItem>
                      <SelectItem value="done">{t('ragdoc.annotationStatus.done')}</SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="messageId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.annotation.field.messageId')}</FormLabel>
                  <FormControl>
                    <Input placeholder="1880000000000008001" {...field} value={field.value as string} />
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