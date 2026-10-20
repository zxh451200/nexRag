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
import { Form, FormControl, FormDescription, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { useSaveBinding, type ChannelBinding, type ChannelBindingForm } from './api'

export interface RagchannelBindingDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  channelId: string
  editing?: ChannelBinding | null
}

interface FormValues {
  appId: string
  enabled: boolean
}

const empty: FormValues = { appId: '', enabled: true }

export function RagchannelBindingDialog({ open, onOpenChange, channelId, editing }: RagchannelBindingDialogProps) {
  const { t } = useTranslation()
  const save = useSaveBinding(channelId)

  const schema = useMemo(
    () => z.object({ appId: z.string().trim().min(1, t('ragchannel.validation.appIdRequired')) }),
    [t],
  )
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? { appId: editing.appId, enabled: editing.enabled } : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    const body: ChannelBindingForm = { appId: v.appId.trim(), enabled: v.enabled }
    try {
      await save.mutateAsync({ id: editing?.id, data: body })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragchannel-binding-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragchannel.binding.edit') : t('ragchannel.binding.add')}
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
              name="appId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.binding.appId')}</FormLabel>
                  <FormControl>
                    <Input placeholder={t('ragchannel.binding.appIdPlaceholder')} {...field} value={field.value as string} />
                  </FormControl>
                  <FormDescription>{t('ragchannel.binding.appIdHint')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Controller
              control={form.control}
              name="enabled"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.field.enabled')}</FormLabel>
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