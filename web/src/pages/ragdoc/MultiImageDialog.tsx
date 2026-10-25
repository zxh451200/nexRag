import { useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Trash2, Upload } from 'lucide-react'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useKbList } from '@/pages/ragkb/api'
import { useCreateMultiImage, type MultiImageItem } from './api'

const MAX_IMAGES = 10

interface PickedImage extends MultiImageItem {
  preview: string
}

function readAsBase64(file: File): Promise<PickedImage> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(reader.error ?? new Error('read failed'))
    reader.onload = () => {
      const raw = String(reader.result ?? '')
      const idx = raw.indexOf(',')
      if (idx < 0) {
        reject(new Error('invalid data url'))
        return
      }
      resolve({
        filename: file.name,
        contentType: file.type || 'image/png',
        content: raw.slice(idx + 1),
        preview: raw,
      })
    }
    reader.readAsDataURL(file)
  })
}

export function MultiImageDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated?: () => void
}) {
  const { t } = useTranslation()
  const kbs = useKbList({ page: 1, pageSize: 200 })
  const create = useCreateMultiImage()
  const inputRef = useRef<HTMLInputElement>(null)
  const [kbId, setKbId] = useState('')
  const [title, setTitle] = useState('')
  const [images, setImages] = useState<PickedImage[]>([])

  const canSubmit = useMemo(
    () => !!kbId && title.trim().length > 0 && images.length > 0 && images.length <= MAX_IMAGES,
    [kbId, title, images.length],
  )

  const reset = () => {
    setKbId('')
    setTitle('')
    setImages([])
    if (inputRef.current) inputRef.current.value = ''
  }

  const onPick = async (files: FileList | null) => {
    if (!files || files.length === 0) return
    const room = MAX_IMAGES - images.length
    if (room <= 0) {
      toast.error(t('ragdoc.multiImage.tooMany', { count: MAX_IMAGES }))
      return
    }
    const picked: PickedImage[] = []
    for (const file of Array.from(files).slice(0, room)) {
      if (!file.type.startsWith('image/')) {
        toast.error(t('ragdoc.multiImage.imageOnly', { name: file.name }))
        continue
      }
      try {
        picked.push(await readAsBase64(file))
      } catch {
        toast.error(t('ragdoc.multiImage.readFailed', { name: file.name }))
      }
    }
    if (picked.length > 0) setImages((cur) => [...cur, ...picked])
    if (inputRef.current) inputRef.current.value = ''
  }

  const onSubmit = async () => {
    if (!canSubmit) {
      toast.error(t('ragdoc.multiImage.needImages'))
      return
    }
    try {
      await create.mutateAsync({
        kbId,
        title: title.trim(),
        images: images.map(({ filename, contentType, content }) => ({ filename, contentType, content })),
      })
      toast.success(t('ragdoc.multiImage.created'))
      onCreated?.()
      reset()
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={(o) => {
        if (!o) reset()
        onOpenChange(o)
      }}
      size="lg"
      title={t('ragdoc.multiImage.title')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button type="button" onClick={() => void onSubmit()} disabled={create.isPending || !canSubmit}>
            {t('common.create')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('ragdoc.multiImage.hint', { max: MAX_IMAGES })}</p>
        <label className="block space-y-1.5">
          <span className="text-sm font-medium">{t('ragdoc.field.kbId')}</span>
          <Select value={kbId} onValueChange={setKbId}>
            <SelectTrigger>
              <SelectValue placeholder={t('ragdoc.field.kbIdPlaceholder')} />
            </SelectTrigger>
            <SelectContent>
              {(kbs.data?.list ?? []).map((kb) => (
                <SelectItem key={kb.id} value={kb.id}>
                  {kb.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </label>
        <label className="block space-y-1.5">
          <span className="text-sm font-medium">{t('ragdoc.multiImage.titleLabel')}</span>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={t('ragdoc.multiImage.titlePlaceholder')} />
        </label>
        <div className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-sm font-medium">{t('ragdoc.multiImage.pick')}</span>
            <span className="text-xs text-muted-foreground tabular-nums">
              {t('ragdoc.multiImage.picked', { count: images.length })}
            </span>
          </div>
          <input
            ref={inputRef}
            type="file"
            accept="image/*"
            multiple
            className="hidden"
            onChange={(e) => void onPick(e.target.files)}
          />
          <Button type="button" variant="outline" className="min-h-11 w-full md:w-auto" onClick={() => inputRef.current?.click()}>
            <Upload aria-hidden="true" />
            {t('ragdoc.multiImage.pick')}
          </Button>
          {images.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('ragdoc.multiImage.empty')}</p>
          ) : (
            <ul className="grid grid-cols-2 gap-2 sm:grid-cols-3">
              {images.map((img, i) => (
                <li key={img.filename + i} className="relative overflow-hidden rounded-lg border">
                  <img src={img.preview} alt={img.filename} className="h-28 w-full object-cover" />
                  <div className="truncate px-2 py-1 text-xs" title={img.filename}>
                    {img.filename}
                  </div>
                  <Button
                    type="button"
                    variant="destructive"
                    size="icon"
                    className="absolute end-1 top-1 h-8 w-8"
                    aria-label={t('ragdoc.multiImage.remove')}
                    onClick={() => setImages((cur) => cur.filter((_, idx) => idx !== i))}
                  >
                    <Trash2 aria-hidden="true" />
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </ResponsiveDialog>
  )
}
