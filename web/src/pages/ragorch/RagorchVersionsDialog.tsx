import { useEffect, useState } from 'react'
import { GitBranch, Rocket, Save } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Label } from '@/framework/ui/label'
import { Skeleton } from '@/framework/ui/skeleton'
import {
  useCreateVersion,
  usePublishVersion,
  useVersionDetail,
  useWorkflowVersions,
  type WorkflowGraph,
  type WorkflowVersion,
} from './api'

const statusVariant: Record<string, 'success' | 'warning' | 'secondary'> = {
  published: 'success',
  draft: 'warning',
}

export interface RagorchVersionsDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workflowId: string
  /** 把某版本的图载入画布 */
  onLoadGraph: (graph: WorkflowGraph) => void
  /** 保存当前画布为新版本前先落盘 */
  onBeforeCreate?: () => Promise<void>
}

/** 工作流版本管理：保存当前为新版本、发布某版本（发布会把该版本图写回工作流）。 */
export function RagorchVersionsDialog({ open, onOpenChange, workflowId, onLoadGraph, onBeforeCreate }: RagorchVersionsDialogProps) {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const { data, isLoading } = useWorkflowVersions(open ? workflowId : undefined)
  const create = useCreateVersion(workflowId)
  const publish = usePublishVersion(workflowId)
  const [note, setNote] = useState('')
  const [loadId, setLoadId] = useState<string | undefined>(undefined)
  const detail = useVersionDetail(workflowId, loadId)

  useEffect(() => {
    if (!detail.data) return
    onLoadGraph(detail.data.graph)
    setLoadId(undefined)
    onOpenChange(false)
    toast.success(t('ragorch.version.loaded'))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [detail.data])

  const onSaveVersion = async () => {
    try {
      if (onBeforeCreate) await onBeforeCreate()
      const v = await create.mutateAsync(note.trim())
      setNote('')
      toast.success(t('ragorch.version.saveOk', { version: v.version }))
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  const onPublish = async (row: WorkflowVersion) => {
    if (!(await confirm({ destructive: true, description: t('ragorch.version.publishConfirm') }))) return
    try {
      await publish.mutateAsync(row.id)
      toast.success(t('ragorch.version.publishOk'))
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ragorch.version.title')}
      size="lg"
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.close')}
          </Button>
          <Can perm="ragorch:edit">
            <Button type="button" onClick={onSaveVersion} disabled={create.isPending}>
              <Save aria-hidden="true" />
              {t('ragorch.version.save')}
            </Button>
          </Can>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-col gap-1">
          <Label className="text-xs text-muted-foreground">{t('ragorch.version.note')}</Label>
          <Input
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder={t('ragorch.version.notePlaceholder')}
            maxLength={512}
          />
        </div>

        {isLoading ? <Skeleton className="h-24 w-full" /> : null}
        {data && data.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('ragorch.version.empty')}</p>
        ) : null}

        <div className="flex flex-col gap-2">
          {(data ?? []).map((v) => (
            <div key={v.id} className="flex flex-wrap items-center gap-2 rounded-md border border-border px-3 py-2">
              <Badge variant="outline">
                {t('ragorch.version.number')} v{v.version}
              </Badge>
              <Badge variant={statusVariant[v.status] ?? 'secondary'}>
                {t('ragorch.status.' + v.status, { defaultValue: v.status })}
              </Badge>
              <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">{v.note || '-'}</span>
              <span className="text-xs text-muted-foreground">{v.createdAt}</span>
              <Can perm="ragorch:edit">
                <Button variant="outline" size="sm" onClick={() => setLoadId(v.id)} disabled={detail.isFetching}>
                  <GitBranch aria-hidden="true" />
                  {t('ragorch.version.load')}
                </Button>
                {v.status !== 'published' ? (
                  <Button variant="outline" size="sm" onClick={() => onPublish(v)} disabled={publish.isPending}>
                    <Rocket aria-hidden="true" />
                    {t('ragorch.version.publish')}
                  </Button>
                ) : null}
              </Can>
            </div>
          ))}
        </div>
      </div>
    </ResponsiveDialog>
  )
}