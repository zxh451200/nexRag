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
import { useSaveCompliance, type Compliance, type ComplianceForm } from './api'

export interface RagappComplianceDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Compliance | null
}

interface FormValues {
  name: string
  aiLabelEnabled: boolean
  labelText: string
  watermark: boolean
  enabled: boolean
}

const empty: FormValues = { name: '', aiLabelEnabled: true, labelText: '', watermark: false, enabled: true }

function toValues(r: Compliance): FormValues {
  return { name: r.name, aiLabelEnabled: r.aiLabelEnabled, labelText: r.labelText, watermark: r.watermark, enabled: r.enabled }
}

export function RagappComplianceDialog({ open, onOpenChange, editing }: RagappComplianceDialogProps) {
  const { t } = useTranslation()
  const save = useSaveCompliance()
  const schema = useMemo(
    () => z.object({ name: z.string().trim().min(1, t('ragapp.validation.nameRequired')).max(255) }),
    [t],
  )
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    const data: ComplianceForm = { name: v.name.trim(), aiLabelEnabled: v.aiLabelEnabled, labelText: v.labelText.trim(), watermark: v.watermark, enabled: v.enabled }
    try {
      await save.mutateAsync({ id: editing?.id, data })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragapp-compliance-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragapp.compliance.edit') : t('ragapp.compliance.add')}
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
                  <FormLabel>{t('ragapp.compliance.name')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="labelText"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.compliance.labelText')}</FormLabel>
                  <FormControl>
                    <Input placeholder={t('ragapp.compliance.labelPlaceholder')} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Controller
              control={form.control}
              name="aiLabelEnabled"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.compliance.aiLabel')}</FormLabel>
                  <FormControl>
                    <Switch checked={field.value} onCheckedChange={field.onChange} />
                  </FormControl>
                </FormItem>
              )}
            />
            <Controller
              control={form.control}
              name="watermark"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragapp.compliance.watermark')}</FormLabel>
                  <FormControl>
                    <Switch checked={field.value} onCheckedChange={field.onChange} />
                  </FormControl>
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
