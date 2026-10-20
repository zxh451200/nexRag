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
import { useSaveKb, type Kb, type KbForm } from './api'

export interface KbFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Kb | null
}

interface FormValues {
  name: string
  description: string
  embeddingModel: string
  chunkMethod: string
  chunkTokenNum: string
  similarity: string
  vectorWeight: string
}

const empty: FormValues = {
  name: '',
  description: '',
  embeddingModel: '',
  chunkMethod: '',
  chunkTokenNum: '',
  similarity: '',
  vectorWeight: '',
}

function toValues(r: Kb): FormValues {
  return {
    name: r.name,
    description: r.description,
    embeddingModel: r.embeddingModel,
    chunkMethod: r.chunkMethod,
    chunkTokenNum: r.chunkTokenNum ? String(r.chunkTokenNum) : '',
    similarity: r.similarity ? String(r.similarity) : '',
    vectorWeight: r.vectorWeight ? String(r.vectorWeight) : '',
  }
}

function num(v: string): number {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function toBody(v: FormValues): KbForm {
  return {
    name: v.name.trim(),
    description: v.description,
    embeddingModel: v.embeddingModel.trim(),
    chunkMethod: v.chunkMethod.trim(),
    chunkTokenNum: num(v.chunkTokenNum),
    similarity: num(v.similarity),
    vectorWeight: num(v.vectorWeight),
  }
}

export function RagkbFormDialog({ open, onOpenChange, editing }: KbFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveKb()

  const schema = useMemo(
    () => z.object({ name: z.string().trim().min(1, t('ragkb.validation.nameRequired')).max(255) }),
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

  const formId = 'ragkb-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragkb.action.edit') : t('ragkb.action.add')}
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
                  <FormLabel>{t('ragkb.field.name')}</FormLabel>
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
                  <FormLabel>{t('ragkb.field.description')}</FormLabel>
                  <FormControl>
                    <Textarea rows={3} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="embeddingModel"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.embeddingModel')}</FormLabel>
                  <FormControl>
                    <Input placeholder="bge-m3" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="chunkMethod"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.chunkMethod')}</FormLabel>
                  <FormControl>
                    <Input placeholder="naive / qa / manual" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="chunkTokenNum"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.chunkTokenNum')}</FormLabel>
                  <FormControl>
                    <Input type="number" inputMode="numeric" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="similarity"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.similarity')}</FormLabel>
                  <FormControl>
                    <Input type="number" step="0.01" min={0} max={1} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="vectorWeight"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.vectorWeight')}</FormLabel>
                  <FormControl>
                    <Input type="number" step="0.01" min={0} max={1} {...field} value={field.value as string} />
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