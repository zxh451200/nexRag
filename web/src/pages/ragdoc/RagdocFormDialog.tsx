import { useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { FormGrid, FormLayout } from '@/framework/components/FormLayout'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useKbList } from '@/pages/ragkb/api'
import { useSaveRagdoc, type Ragdoc, type RagdocForm } from './api'

export interface RagdocFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  editing?: Ragdoc | null
}

interface FormValues {
  kbId: string
  title: string
  expireAt: string
}

const empty: FormValues = { kbId: '', title: '', expireAt: '' }

function toLocalInput(iso: string | null): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function readBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const s = String(reader.result ?? '')
      const i = s.indexOf(',')
      resolve(i >= 0 ? s.slice(i + 1) : '')
    }
    reader.onerror = () => reject(reader.error)
    reader.readAsDataURL(file)
  })
}

export function RagdocFormDialog({ open, onOpenChange, editing }: RagdocFormDialogProps) {
  const { t } = useTranslation()
  const save = useSaveRagdoc()
  const { data: kbData } = useKbList({ page: 1, pageSize: 200 })
  const [file, setFile] = useState<File | null>(null)

  const schema = useMemo(
    () =>
      z.object({
        kbId: z.string().min(1, t('ragdoc.validation.kbRequired')),
        title: z.string().trim().min(1, t('ragdoc.validation.titleRequired')).max(500),
      }),
    [t],
  )

  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) {
      setFile(null)
      form.reset(editing ? { kbId: editing.kbId, title: editing.title, expireAt: toLocalInput(editing.expireAt) } : empty)
    }
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    try {
      if (editing) {
        await save.mutateAsync({ id: editing.id, data: { kbId: v.kbId, title: v.title.trim(), filename: '', contentType: '', content: '', expireAt: v.expireAt } })
      } else {
        if (!file) {
          toast.error(t('ragdoc.validation.fileRequired'))
          return
        }
        const content = await readBase64(file)
        const data: RagdocForm = {
          kbId: v.kbId,
          title: v.title.trim() || file.name,
          filename: file.name,
          contentType: file.type || 'application/octet-stream',
          content,
          expireAt: v.expireAt,
        }
        await save.mutateAsync({ data })
      }
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragdoc-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragdoc.action.edit') : t('ragdoc.action.add')}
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
                  <Select value={field.value} onValueChange={field.onChange} disabled={!!editing}>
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
              name="title"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.field.title')}</FormLabel>
                  <FormControl>
                    <Input {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="expireAt"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragdoc.field.expireAt')}</FormLabel>
                  <FormControl>
                    <Input type="datetime-local" {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            {!editing && (              <div className="space-y-1.5">
                <label className="text-sm font-medium">{t('ragdoc.field.file')}</label>
                <input
                  type="file"
                  className="block w-full text-sm text-muted-foreground file:me-3 file:rounded-md file:border file:border-input file:bg-background file:px-3 file:py-2 file:text-sm"
                  onChange={(e) => setFile(e.target.files?.[0] ?? null)}
                />
                <p className="text-xs text-muted-foreground">{t('ragdoc.field.fileHint')}</p>
              </div>
            )}
          </FormGrid>
        </FormLayout>
      </Form>
    </ResponsiveDialog>
  )
}
