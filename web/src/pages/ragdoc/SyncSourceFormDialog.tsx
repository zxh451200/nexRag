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
import { useSaveSyncSource, type SyncSource, type SyncSourceForm, type SyncSourceKind } from './api'

export const SYNC_KINDS: SyncSourceKind[] = [
  'confluence',
  'notion',
  'sharepoint',
  'feishu',
  'dingtalk',
  'gdrive',
  's3',
  'web',
  'db',
  'jira',
  'gitlab',
]

/** 后端 fetchSyncItems 尚未实现拉取的 kind：目前为空（sync_fetch.go 已覆盖全部 kind）；留成列表是为了以后新增 kind 时前端先提示，而不是让人配了却永远同步不了。 */
export const SYNC_UNSUPPORTED_KINDS: SyncSourceKind[] = []

export interface SyncSourceFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: SyncSource | null
}

interface FormValues {
  kbId: string
  kind: SyncSourceKind
  name: string
  config: string
  enabled: boolean
  intervalSec?: number
}

const empty: FormValues = { kbId: '', kind: 'confluence', name: '', config: '{}', enabled: true }

function toValues(r: SyncSource): FormValues {
  return { kbId: r.kbId, kind: r.kind, name: r.name, config: JSON.stringify(r.config ?? {}, null, 2), enabled: r.enabled, intervalSec: r.intervalSec }
}

export function SyncSourceFormDialog({ open, onOpenChange, editing }: SyncSourceFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveSyncSource()
  const { data: kbData } = useKbList({ page: 1, pageSize: 200 })

  const schema = useMemo(
    () =>
      z.object({
        kbId: z.string().min(1, t('ragdoc.validation.kbRequired')),
        name: z.string().trim().min(1, t('ragdoc.validation.nameRequired')).max(128),
      }),
    [t],
  )
  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) form.reset(editing ? toValues(editing) : empty)
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    let config: Record<string, string>
    try {
      const parsed: unknown = JSON.parse(v.config || '{}')
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error('bad')
      config = {}
      for (const [k, val] of Object.entries(parsed as Record<string, unknown>)) {
        config[k] = String(val ?? '')
      }
    } catch {
      toast.error(t('ragdoc.validation.configInvalid'))
      return
    }
    const data: SyncSourceForm = { kbId: v.kbId, kind: v.kind, name: v.name.trim(), config, enabled: v.enabled, intervalSec: v.intervalSec }
    try {
      await save.mutateAsync({ id: editing?.id, data })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragdoc-sync-source-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragdoc.syncSource.action.edit') : t('ragdoc.syncSource.action.add')}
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
              name="kind"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.syncSource.field.kind')}</FormLabel>
                  <Select value={field.value} onValueChange={(v) => field.onChange(v as SyncSourceKind)}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {SYNC_KINDS.map((k) => (
                        <SelectItem key={k} value={k}>
                          {t(`ragdoc.syncKind.${k}`, { defaultValue: k })}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {SYNC_UNSUPPORTED_KINDS.includes(field.value) ? (
                    <p className="text-xs text-destructive">{t('ragdoc.syncSource.field.unsupportedHint')}</p>
                  ) : null}
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="name"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.syncSource.field.name')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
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
                  <FormLabel>{t('ragdoc.syncSource.field.config')}</FormLabel>
                  <FormControl>
                    <Textarea rows={6} spellCheck={false} className="font-mono text-xs" {...field} value={field.value as string} />
                  </FormControl>
                  <p className="text-xs text-muted-foreground">{t('ragdoc.syncSource.field.configHint')}</p>
                  {form.watch('kind') === 'db' ? (
                    <p className="rounded-md border bg-muted/40 p-2 text-xs text-muted-foreground">{t('ragdoc.syncSource.field.dbHint')}</p>
                  ) : null}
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
            <FormField
              control={form.control}
              name="intervalSec"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.syncSource.field.intervalSec') || '同步间隔 (秒)'}</FormLabel>
                  <FormControl>
                    <Input type="number" min={60} step={60} {...field} value={field.value ?? ''} />
                  </FormControl>
                  <p className="text-xs text-muted-foreground">{t('ragdoc.syncSource.field.intervalSecHint') || '默认 86400（一天），不填使用全局配置 NEXRAG_SELFHEAL_SYNC_INTERVAL_SEC'}</p>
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