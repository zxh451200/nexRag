import { useEffect, useMemo } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { FormGrid, FormGridFull, FormLayout } from '@/framework/components/FormLayout'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Switch } from '@/framework/ui/switch'
import { Textarea } from '@/framework/ui/textarea'
import { Form, FormControl, FormDescription, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useSaveChannel, type Channel, type ChannelForm, type ChannelProvider } from './api'

export interface RagchannelFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Channel | null
}

const PROVIDERS: ChannelProvider[] = ['wecom', 'wechat_mp', 'dingtalk', 'feishu', 'telegram', 'slack']

interface FormValues {
  name: string
  provider: ChannelProvider
  appId: string
  agentId: string
  secret: string
  token: string
  aesKey: string
  encodingAesKey: string
  enabled: boolean
  config: string
}

const empty: FormValues = {
  name: '',
  provider: 'wecom',
  appId: '',
  agentId: '',
  secret: '',
  token: '',
  aesKey: '',
  encodingAesKey: '',
  enabled: true,
  config: '{}',
}

function toValues(m: Channel): FormValues {
  return {
    name: m.name,
    provider: (m.provider as ChannelProvider) || 'wecom',
    appId: m.appId,
    agentId: m.agentId,
    secret: m.secret,
    token: m.token,
    aesKey: m.aesKey,
    encodingAesKey: m.encodingAesKey,
    enabled: m.enabled,
    config: JSON.stringify(m.config ?? {}, null, 2),
  }
}

export function RagchannelFormDialog({ open, onOpenChange, editing }: RagchannelFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveChannel()

  const schema = useMemo(
    () => z.object({ name: z.string().trim().min(1, t('ragchannel.validation.nameRequired')).max(255) }),
    [t],
  )
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    let config: Record<string, unknown> = {}
    const raw = v.config.trim()
    if (raw) {
      try {
        const parsed = JSON.parse(raw)
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) config = parsed as Record<string, unknown>
        else throw new Error('not an object')
      } catch {
        toast.error(t('ragchannel.validation.configInvalid'))
        return
      }
    }
    const body: ChannelForm = {
      name: v.name.trim(),
      provider: v.provider,
      appId: v.appId.trim(),
      agentId: v.agentId.trim(),
      secret: v.secret,
      token: v.token.trim(),
      aesKey: v.aesKey.trim(),
      encodingAesKey: v.encodingAesKey.trim(),
      enabled: v.enabled,
      config,
    }
    try {
      await save.mutateAsync({ id: editing?.id, data: body })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragchannel-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragchannel.action.edit') : t('ragchannel.action.add')}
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
                  <FormLabel>{t('ragchannel.field.name')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="provider"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.field.provider')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {PROVIDERS.map((p) => (
                        <SelectItem key={p} value={p}>
                          {t(`ragchannel.provider.${p}`)}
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
              name="appId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.field.appId')}</FormLabel>
                  <FormControl>
                    <Input placeholder="CorpID / AppID" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="agentId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.field.agentId')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="secret"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.field.secret')}</FormLabel>
                  <FormControl>
                    <Input type="password" autoComplete="off" placeholder="********" {...field} value={field.value as string} />
                  </FormControl>
                  <FormDescription>{t('ragchannel.hint.secret')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="token"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.field.token')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="encodingAesKey"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.field.encodingAesKey')}</FormLabel>
                  <FormControl>
                    <Input placeholder="43 位 base64" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="aesKey"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragchannel.field.aesKey')}</FormLabel>
                  <FormControl>
                    <Input placeholder={t('ragchannel.hint.aesKey')} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormGridFull>
              <FormField
                control={form.control}
                name="config"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('ragchannel.field.config')}</FormLabel>
                    <FormControl>
                      <Textarea className="min-h-24 font-mono text-xs" {...field} value={field.value as string} />
                    </FormControl>
                    <FormDescription>{t('ragchannel.hint.config')}</FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </FormGridFull>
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