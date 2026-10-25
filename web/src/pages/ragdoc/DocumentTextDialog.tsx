import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Checkbox } from '@/framework/ui/checkbox'
import { Skeleton } from '@/framework/ui/skeleton'
import { Textarea } from '@/framework/ui/textarea'
import { useRagdocText, useSaveRagdocText, type Ragdoc } from './api'

const SOURCE_VARIANT: Record<string, 'default' | 'secondary' | 'outline'> = {
  ocr: 'default',
  file: 'secondary',
  manual: 'outline',
}

export function DocumentTextDialog({
  doc,
  open,
  onOpenChange,
}: {
  doc: Ragdoc | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const query = useRagdocText(doc?.id ?? '', open && !!doc)
  const save = useSaveRagdocText()
  const [text, setText] = useState('')
  const [reingest, setReingest] = useState(true)

  useEffect(() => {
    if (!open) return
    setText(query.data?.text ?? '')
    setReingest(true)
  }, [open, query.data])

  const source = query.data?.source ?? ''
  const sourceLabel = source ? t(`ragdoc.text.source.${source}`, { defaultValue: source }) : t('ragdoc.text.source.none')
  const isImage = (doc?.contentType ?? '').startsWith('image/')

  const onSubmit = async () => {
    if (!doc) return
    try {
      await save.mutateAsync({ id: doc.id, text, reingest })
      toast.success(t('ragdoc.text.saved'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('ragdoc.text.title')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button type="button" onClick={() => void onSubmit()} disabled={save.isPending}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="truncate text-sm font-medium">{doc?.title || '-'}</span>
          <Badge variant={SOURCE_VARIANT[source] ?? 'outline'}>{sourceLabel}</Badge>
          <span className="text-xs text-muted-foreground tabular-nums">
            {t('ragdoc.text.chars', { count: text.length })}
          </span>
        </div>
        <p className="text-xs text-muted-foreground">{t('ragdoc.text.hint')}</p>
        {query.isLoading ? (
          <Skeleton className="h-48 w-full" />
        ) : (
          <Textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            rows={14}
            spellCheck={false}
            className="min-h-[40vh] font-mono text-xs"
            placeholder={isImage ? t('ragdoc.text.ocrEmpty') : t('ragdoc.text.placeholder')}
          />
        )}
        <label className="flex items-start gap-2 rounded-lg border p-3">
          <Checkbox checked={reingest} onCheckedChange={(v) => setReingest(v === true)} aria-label={t('ragdoc.text.reingest')} />
          <span className="space-y-1">
            <span className="block text-sm font-medium">{t('ragdoc.text.reingest')}</span>
            <span className="block text-xs text-muted-foreground">{t('ragdoc.text.reingestHint')}</span>
          </span>
        </label>
      </div>
    </ResponsiveDialog>
  )
}
