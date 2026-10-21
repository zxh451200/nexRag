import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Progress } from '@/framework/ui/progress'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useKbList } from '@/pages/ragkb/api'
import { UPLOAD_CHUNK_SIZE, uploadCancel, uploadChunk, uploadInit, uploadStatus, type UploadInitRequest } from './api'

export interface UploadDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** 文档入库成功后的回调（用于刷新列表） */
  onUploaded?: () => void
}

type Phase = 'idle' | 'uploading' | 'error' | 'done'

const btnClass = 'min-h-11 md:min-h-9'

/** 大文件分片上传：按 1 MiB 顺序 PATCH，显示进度，支持取消与断点续传 */
export function UploadDialog({ open, onOpenChange, onUploaded }: UploadDialogProps) {
  const { t } = useTranslation()
  const { data: kbData } = useKbList({ page: 1, pageSize: 200 })
  const [kbId, setKbId] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [title, setTitle] = useState('')
  const [phase, setPhase] = useState<Phase>('idle')
  const [offset, setOffset] = useState(0)
  const [message, setMessage] = useState('')
  const uploadIdRef = useRef<string | null>(null)
  const abortRef = useRef<AbortController | null>(null)

  const total = file ? Math.max(1, Math.ceil(file.size / UPLOAD_CHUNK_SIZE)) : 0
  const doneChunks = file ? Math.min(total, Math.ceil(offset / UPLOAD_CHUNK_SIZE)) : 0
  const percent = file && file.size > 0 ? Math.min(100, Math.floor((offset / file.size) * 100)) : 0

  useEffect(() => {
    if (open) return
    abortRef.current?.abort()
    abortRef.current = null
    uploadIdRef.current = null
    setKbId('')
    setFile(null)
    setTitle('')
    setPhase('idle')
    setOffset(0)
    setMessage('')
  }, [open])

  useEffect(() => () => abortRef.current?.abort(), [])

  const run = async (resume: boolean) => {
    if (!file || !kbId || abortRef.current) return
    const controller = new AbortController()
    abortRef.current = controller
    setPhase('uploading')
    setMessage('')
    try {
      let id = uploadIdRef.current
      let cursor = 0
      if (!id) {
        const body: UploadInitRequest = {
          kbId,
          title: title.trim() || file.name,
          filename: file.name,
          contentType: file.type || 'application/octet-stream',
          size: file.size,
          expireAt: null,
        }
        const init = await uploadInit(body)
        id = init.uploadId
        uploadIdRef.current = id
      } else if (resume) {
        cursor = (await uploadStatus(id, controller.signal)).offset
      }
      setOffset(cursor)

      while (cursor < file.size) {
        const chunk = file.slice(cursor, Math.min(cursor + UPLOAD_CHUNK_SIZE, file.size))
        const res = await uploadChunk(id, cursor, chunk, controller.signal)
        cursor = res.offset > cursor ? res.offset : cursor + chunk.size
        setOffset(cursor)
        if (res.done) break
      }

      uploadIdRef.current = null
      abortRef.current = null
      setPhase('done')
      onUploaded?.()
      toast.success(t('ragdoc.upload.success'))
    } catch (e) {
      abortRef.current = null
      if (controller.signal.aborted) {
        setPhase('idle')
        return
      }
      setPhase('error')
      setMessage(e instanceof Error ? e.message : t('ragdoc.upload.failed'))
    }
  }

  const onCancelUpload = async () => {
    const id = uploadIdRef.current
    abortRef.current?.abort()
    abortRef.current = null
    uploadIdRef.current = null
    setPhase('idle')
    setOffset(0)
    setMessage('')
    if (id) {
      try {
        await uploadCancel(id)
      } catch {
        // 清理失败不影响本地状态
      }
    }
  }

  const footer =
    phase === 'uploading' ? (
      <Button type="button" variant="outline" className={btnClass} onClick={() => void onCancelUpload()}>
        {t('ragdoc.upload.cancel')}
      </Button>
    ) : phase === 'done' ? (
      <Button type="button" className={btnClass} onClick={() => onOpenChange(false)}>
        {t('common.close')}
      </Button>
    ) : phase === 'error' ? (
      <>
        <Button type="button" variant="outline" className={btnClass} onClick={() => onOpenChange(false)}>
          {t('common.cancel')}
        </Button>
        <Button type="button" className={btnClass} onClick={() => void run(!!uploadIdRef.current)}>
          {uploadIdRef.current ? t('ragdoc.upload.resume') : t('ragdoc.upload.retry')}
        </Button>
      </>
    ) : (
      <>
        <Button type="button" variant="outline" className={btnClass} onClick={() => onOpenChange(false)}>
          {t('common.cancel')}
        </Button>
        <Button type="button" className={btnClass} disabled={!file || !kbId} onClick={() => void run(false)}>
          {t('ragdoc.upload.start')}
        </Button>
      </>
    )

  const uploading = phase === 'uploading'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ragdoc.upload.title')}
      description={t('ragdoc.upload.description')}
      footer={footer}
    >
      <div className="flex flex-col gap-4">
        <div className="space-y-1.5">
          <label className="text-sm font-medium" htmlFor="ragdoc-upload-kb">
            {t('ragdoc.field.kbId')}
          </label>
          <Select value={kbId} onValueChange={setKbId} disabled={uploading}>
            <SelectTrigger id="ragdoc-upload-kb" className={btnClass}>
              <SelectValue placeholder={t('ragdoc.field.kbIdPlaceholder')} />
            </SelectTrigger>
            <SelectContent>
              {(kbData?.list ?? []).map((kb) => (
                <SelectItem key={kb.id} value={kb.id}>
                  {kb.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="space-y-1.5">
          <label className="text-sm font-medium" htmlFor="ragdoc-upload-file">
            {t('ragdoc.field.file')}
          </label>
          <input
            id="ragdoc-upload-file"
            type="file"
            disabled={uploading}
            className="block min-h-11 w-full text-sm text-muted-foreground file:me-3 file:min-h-11 file:rounded-md file:border file:border-input file:bg-background file:px-3 file:py-2 file:text-sm md:file:min-h-9"
            onChange={(e) => {
              const f = e.target.files?.[0] ?? null
              setFile(f)
              setOffset(0)
              setMessage('')
              setPhase('idle')
              uploadIdRef.current = null
              if (f) setTitle(f.name)
            }}
          />
          <p className="text-xs text-muted-foreground">
            {file ? t('ragdoc.upload.fileSelected', { name: file.name }) : t('ragdoc.field.fileHint')}
          </p>
        </div>

        <div className="space-y-1.5">
          <label className="text-sm font-medium" htmlFor="ragdoc-upload-title">
            {t('ragdoc.field.title')}
          </label>
          <Input
            id="ragdoc-upload-title"
            className={btnClass}
            value={title}
            disabled={uploading}
            placeholder={t('ragdoc.upload.titlePlaceholder')}
            onChange={(e) => setTitle(e.target.value)}
          />
        </div>

        {phase !== 'idle' ? (
          <div className="space-y-2">
            <Progress value={percent} />
            <div className="flex flex-wrap items-center justify-between gap-1 text-xs text-muted-foreground">
              <span>{t('ragdoc.upload.progress', { percent })}</span>
              <span>{t('ragdoc.upload.chunks', { done: doneChunks, total })}</span>
            </div>
          </div>
        ) : null}

        {phase === 'error' ? <p className="text-sm text-destructive">{message}</p> : null}
        {phase === 'done' ? <p className="text-sm text-primary">{t('ragdoc.upload.done')}</p> : null}
      </div>
    </ResponsiveDialog>
  )
}