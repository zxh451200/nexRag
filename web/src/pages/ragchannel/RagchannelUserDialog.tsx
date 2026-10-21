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
import { Form, FormControl, FormDescription, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { useSaveChannelUser, type ChannelUser, type ChannelUserForm } from './api'

export interface RagchannelUserDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  channelId: string
  editing?: ChannelUser | null
}

interface FormValues {
  externalUserId: string
  nickname: string
  boundUserId: string
}

const empty: FormValues = { externalUserId: '', nickname: '', boundUserId: '' }

export function RagchannelUserDialog({ open, onOpenChange, channelId, editing }: RagchannelUserDialogProps) {
  const { t } = useTranslation()
  const save = useSaveChannelUser(channelId)

  const schema = useMemo(
    () =>
      z.object({
        nickname: z.string().trim().max(128, t('ragchannel.validation.nicknameMax')),
        boundUserId: z
          .string()
          .trim()
          .refine((v) => v === '' || /^\d+$/.test(v), t('ragchannel.validation.boundUserIdInvalid')),
      }),
    [t],
  )
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) {
      form.reset(
        editing
          ? { externalUserId: editing.externalUserId, nickname: editing.nickname, boundUserId: editing.boundUserId }
          : empty,
      )
    }
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    if (!editing) return
    const body: ChannelUserForm = { nickname: v.nickname.trim(), boundUserId: v.boundUserId.trim() }
    try {
      await save.mutateAsync({ id: editing.id, data: body })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragchannel-user-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ragchannel.users.edit')}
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
              name="externalUserId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.users.externalUser')}</FormLabel>
                  <FormControl>
                    <Input value={field.value as string} disabled readOnly />
                  </FormControl>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="nickname"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.users.nickname')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="boundUserId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.field.boundUser')}</FormLabel>
                  <FormControl>
                    <Input inputMode="numeric" {...field} value={field.value as string} />
                  </FormControl>
                  <FormDescription>{t('ragchannel.users.boundUserHint')}</FormDescription>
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