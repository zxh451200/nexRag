import { useState } from 'react'
import { AlignLeft, Download, FileText, Images, Pencil, Play, Plus, RefreshCw, Sparkles, Trash2, Upload } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { FilterBar } from '@/framework/components/FilterBar'
import { PageContainer, PageHeader } from '@/framework/components/PageHeader'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { Skeleton } from '@/framework/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/framework/ui/tabs'
import {
  useAddRagdocTag,
  useAutoTagRagdoc,
  useAutoTagRagdocs,
  useAnnotationList,
  useDeleteAnnotations,
  useDeleteQAPairs,
  useDeleteRagdocs,
  useDeleteSyncSources,
  useDownloadRagdoc,
  useQAPairList,
  useRagdocChunks,
  useRagdocList,
  useRagdocTags,
  useRefreshRagdoc,
  useRemoveRagdocTag,
  useRunSyncSource,
  useSyncSourceList,
  type Annotation,
  type AnnotationQuery,
  type QAPair,
  type QAPairQuery,
  type Ragdoc,
  type RagdocQuery,
  type SyncSource,
  type SyncSourceQuery,
} from './api'
import { RagdocFormDialog } from './RagdocFormDialog'
import { QaPairFormDialog } from './QaPairFormDialog'
import { AnnotationFormDialog } from './AnnotationFormDialog'
import { SyncSourceFormDialog } from './SyncSourceFormDialog'
import { UploadDialog } from './UploadDialog'
import { DocumentTextDialog } from './DocumentTextDialog'
import { MultiImageDialog } from './MultiImageDialog'

const statusVariant: Record<string, 'default' | 'secondary' | 'destructive' | 'success' | 'warning' | 'outline'> = {
  done: 'success',
  running: 'warning',
  pending: 'secondary',
  failed: 'destructive',
}

function humanSize(n: number): string {
  if (!n) return '-'
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

function formatTime(s: string | null): string {
  if (!s) return '-'
  const d = new Date(s)
  return Number.isNaN(d.getTime()) ? '-' : d.toLocaleString()
}

function isExpired(r: Ragdoc): boolean {
  return !!r.expireAt && new Date(r.expireAt).getTime() < Date.now()
}

function DocumentsTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<{ keyword?: string; expired?: string }>({ expired: 'all' })
  const [filters, setFilters] = useState<{ keyword?: string; expired?: string }>({ expired: 'all' })
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const query: RagdocQuery = {
    keyword: filters.keyword,
    expired: filters.expired === 'all' ? undefined : filters.expired,
    page,
    pageSize,
  }
  const { data, isLoading, refetch } = useRagdocList(query)
  const remove = useDeleteRagdocs()
  const download = useDownloadRagdoc()
  const refresh = useRefreshRagdoc()
  const autoTag = useAutoTagRagdoc()
  const autoTagBatch = useAutoTagRagdocs()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Ragdoc | null>(null)
  const [chunksFor, setChunksFor] = useState<Ragdoc | null>(null)
  const chunks = useRagdocChunks(chunksFor?.id ?? '', !!chunksFor)
  const [textFor, setTextFor] = useState<Ragdoc | null>(null)
  const [multiOpen, setMultiOpen] = useState(false)
  const [uploadOpen, setUploadOpen] = useState(false)

  const openForm = (row: Ragdoc | null) => {
    setEditing(row)
    setFormOpen(true)
  }

  const onDelete = async (ids: string[]) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(ids)
      setSelected((s) => s.filter((x) => !ids.includes(x)))
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onRefresh = async (id: string) => {
    try {
      await refresh.mutateAsync(id)
      toast.success(t('ragdoc.action.refreshSuccess'))
    } catch {
      toast.error(t('ragdoc.action.refreshFailed'))
    }
  }

  const onDownload = async (id: string) => {
    try {
      const res = await download.mutateAsync(id)
      if (res?.url) window.open(res.url, '_blank', 'noopener,noreferrer')
    } catch {
      toast.error(t('ragdoc.action.downloadFailed'))
    }
  }

  const onAutoTag = async (id: string) => {
    try {
      const res = await autoTag.mutateAsync(id)
      const tags = res?.added ?? []
      if (tags.length === 0) {
        toast.success(t('ragdoc.action.autoTagNone'))
      } else {
        toast.success(t('ragdoc.action.autoTagSuccess', { num: tags.length, tags: tags.join(', ') }))
      }
    } catch {
      toast.error(t('ragdoc.action.autoTagFailed'))
    }
  }

  const onAutoTagBatch = async (ids: string[]) => {
    try {
      const res = await autoTagBatch.mutateAsync(ids)
      toast.success(t('ragdoc.action.autoTagBatchSuccess', { num: res?.total ?? 0, docs: ids.length }))
    } catch {
      toast.error(t('ragdoc.action.autoTagFailed'))
    }
  }

  const statusLabel = (s: string) => t(`ragdoc.status.${s}`, { defaultValue: s || '-' })

  const columns: Column<Ragdoc>[] = [
    { key: 'title', title: t('ragdoc.field.title'), mobile: 'title' },
    {
      key: 'status',
      title: t('ragdoc.field.status'),
      mobile: 'sub',
      render: (r) => (
        <Badge variant={statusVariant[r.status] ?? 'outline'}>
          {statusLabel(r.status)}
          {r.status === 'running' ? ` ${Math.round(r.progress * 100)}%` : ''}
        </Badge>
      ),
    },
    { key: 'chunkCount', title: t('ragdoc.field.chunkCount'), width: 110 },
    { key: 'size', title: t('ragdoc.field.size'), width: 110, render: (r) => humanSize(r.size) },
    {
      key: 'expireAt',
      title: t('ragdoc.field.expireAt'),
      width: 200,
      render: (r) => (
        <span className={isExpired(r) ? 'text-destructive' : undefined}>{r.expireAt ? formatTime(r.expireAt) : t('ragdoc.expire.none')}</span>
      ),
    },
    {
      key: 'expired',
      title: t('ragdoc.field.expired'),
      width: 110,
      render: (r) => (
        <Badge variant={isExpired(r) ? 'destructive' : 'success'}>
          {isExpired(r) ? t('ragdoc.expire.expired') : t('ragdoc.expire.fresh')}
        </Badge>
      ),
    },
    { key: 'filename', title: t('ragdoc.field.filename'), mobile: 'hidden' },
  ]

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <FilterBar
          onSearch={() => {
            setFilters(draft)
            setPage(1)
            setSelected([])
          }}
          onReset={() => {
            setDraft({ expired: 'all' })
            setFilters({ expired: 'all' })
            setPage(1)
            setSelected([])
          }}
        >
          <Input
            className="md:w-56"
            value={draft.keyword ?? ''}
            onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))}
            placeholder={t('ragdoc.searchPlaceholder')}
            aria-label={t('common.keyword')}
          />
          <Select value={draft.expired ?? 'all'} onValueChange={(v) => setDraft((d) => ({ ...d, expired: v }))}>
            <SelectTrigger className="md:w-40" aria-label={t('ragdoc.field.expireAt')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('ragdoc.expire.all')}</SelectItem>
              <SelectItem value="false">{t('ragdoc.expire.fresh')}</SelectItem>
              <SelectItem value="true">{t('ragdoc.expire.expired')}</SelectItem>
            </SelectContent>
          </Select>
        </FilterBar>
        <div className="flex flex-wrap items-center gap-2">
          <Can perm="ragdoc:edit">
            <Button variant="outline" className="min-h-11 md:min-h-9" onClick={() => setMultiOpen(true)}>
              <Images aria-hidden="true" />
              {t('ragdoc.multiImage.action')}
            </Button>
          </Can>
          <Can perm="ragdoc:edit">
            <Button variant="outline" className="min-h-11 md:min-h-9" onClick={() => setUploadOpen(true)}>
              <Upload aria-hidden="true" />
              {t('ragdoc.upload.action')}
            </Button>
          </Can>
          <Can perm="ragdoc:edit">
            <Button onClick={() => openForm(null)}>
              <Plus aria-hidden="true" />
              {t('ragdoc.action.add')}
            </Button>
          </Can>
        </div>
      </div>

      <div className="mt-3">
        <DataTable
          columns={columns}
          data={data?.list ?? []}
          rowKey="id"
          loading={isLoading}
          columnSettingsKey="ragdoc-list"
          pagination={{
            page,
            pageSize,
            total: data?.total ?? 0,
            onChange: (p, s) => {
              setPage(p)
              setPageSize(s)
            },
          }}
          selection={{ selected, onChange: setSelected }}
          batchActions={(ids) => (
            <>
              <Can perm="ragdoc:edit">
                <Button variant="outline" size="sm" onClick={() => onAutoTagBatch(ids)}>
                  <Sparkles aria-hidden="true" />
                  {t('ragdoc.action.autoTag')}
                </Button>
              </Can>
              <Can perm="ragdoc:delete">
                <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
                  <Trash2 aria-hidden="true" />
                  {t('common.delete')}
                </Button>
              </Can>
            </>
          )}
          emptyText={t('ragdoc.empty')}
          rowActions={(r) => (
            <>
              <Button variant="ghost" size="icon" aria-label={t('ragdoc.action.chunks')} onClick={() => setChunksFor(r)}>
                <FileText aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon" aria-label={t('ragdoc.action.text')} onClick={() => setTextFor(r)}>
                <AlignLeft aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon" aria-label={t('ragdoc.action.download')} onClick={() => onDownload(r.id)}>
                <Download aria-hidden="true" />
              </Button>
              <Can perm="ragdoc:edit">
                <Button variant="ghost" size="icon" aria-label={t('ragdoc.action.refresh')} onClick={() => onRefresh(r.id)}>
                  <RefreshCw aria-hidden="true" />
                </Button>
                <Button variant="ghost" size="icon" aria-label={t('ragdoc.action.autoTag')} onClick={() => onAutoTag(r.id)}>
                  <Sparkles aria-hidden="true" />
                </Button>
                <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                  <Pencil aria-hidden="true" />
                </Button>
              </Can>
              <Can perm="ragdoc:delete">
                <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                  <Trash2 aria-hidden="true" />
                </Button>
              </Can>
            </>
          )}
        />
      </div>

      <RagdocFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />

      <UploadDialog open={uploadOpen} onOpenChange={setUploadOpen} onUploaded={() => void refetch()} />

      <DocumentTextDialog doc={textFor} open={!!textFor} onOpenChange={(o) => (!o ? setTextFor(null) : undefined)} />

      <MultiImageDialog open={multiOpen} onOpenChange={setMultiOpen} onCreated={() => void refetch()} />

      <ResponsiveDialog open={!!chunksFor} onOpenChange={(o) => (!o ? setChunksFor(null) : undefined)} title={t('ragdoc.chunks.title')}>
        {chunks.isLoading ? (
          <div className="space-y-2 py-2">
            <Skeleton className="h-16 w-full" />
            <Skeleton className="h-16 w-full" />
          </div>
        ) : (
          <div className="max-h-[60vh] space-y-3 overflow-auto">
            {(chunks.data ?? []).length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('ragdoc.chunks.empty')}</p>
            ) : (
              (chunks.data ?? []).map((c) => (
                <div key={c.id || c.index} className="rounded-md border p-3 text-sm">
                  <div className="mb-1 text-xs text-muted-foreground">#{c.index + 1}</div>
                  <p className="whitespace-pre-wrap">{c.content}</p>
                </div>
              ))
            )}
          </div>
        )}
      </ResponsiveDialog>
    </>
  )
}

function TagsTab() {
  const { t } = useTranslation()
  const { data: docData } = useRagdocList({ page: 1, pageSize: 200 })
  const [docId, setDocId] = useState('')
  const { data: tagData, isLoading } = useRagdocTags(docId, !!docId)
  const add = useAddRagdocTag()
  const remove = useRemoveRagdocTag()
  const [tagInput, setTagInput] = useState('')
  const docs = docData?.list ?? []
  const tags = tagData ?? []

  const onAdd = async () => {
    const tag = tagInput.trim()
    if (!tag || !docId) return
    try {
      await add.mutateAsync({ id: docId, data: { tag } })
      setTagInput('')
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onRemove = async (tag: string) => {
    try {
      await remove.mutateAsync({ id: docId, tag })
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <>
      <div className="flex flex-wrap items-end gap-3">
        <div className="space-y-1.5">
          <label className="text-sm font-medium">{t('ragdoc.tag.document')}</label>
          <Select value={docId} onValueChange={setDocId}>
            <SelectTrigger className="md:w-72">
              <SelectValue placeholder={t('ragdoc.tag.documentPlaceholder')} />
            </SelectTrigger>
            <SelectContent>
              {docs.map((d) => (
                <SelectItem key={d.id} value={d.id}>
                  {d.title}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <Can perm="ragdoc:edit">
          <div className="flex items-end gap-2">
            <Input
              className="md:w-56"
              value={tagInput}
              onChange={(e) => setTagInput(e.target.value)}
              placeholder={t('ragdoc.tag.addPlaceholder')}
              disabled={!docId}
              aria-label={t('ragdoc.tag.tag')}
            />
            <Button onClick={onAdd} disabled={!docId || !tagInput.trim() || add.isPending}>
              <Plus aria-hidden="true" />
              {t('ragdoc.tag.add')}
            </Button>
          </div>
        </Can>
      </div>

      <div className="mt-4">
        {!docId ? (
          <p className="text-sm text-muted-foreground">{t('ragdoc.tag.selectHint')}</p>
        ) : isLoading ? (
          <Skeleton className="h-16 w-full" />
        ) : tags.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('ragdoc.tag.empty')}</p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {tags.map((tg) => (
              <Badge key={tg.id} variant="secondary" className="gap-1 pe-1">
                <span className="px-1">{tg.tag}</span>
                <Can perm="ragdoc:edit">
                  <button
                    type="button"
                    aria-label={t('common.delete')}
                    className="rounded p-0.5 hover:text-destructive"
                    onClick={() => onRemove(tg.tag)}
                  >
                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                  </button>
                </Can>
              </Badge>
            ))}
          </div>
        )}
      </div>
    </>
  )
}

function QaPairsTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<QAPairQuery>({})
  const [filters, setFilters] = useState<QAPairQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useQAPairList({ ...filters, page, pageSize })
  const remove = useDeleteQAPairs()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<QAPair | null>(null)

  const openForm = (row: QAPair | null) => {
    setEditing(row)
    setFormOpen(true)
  }

  const onDelete = async (ids: string[]) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(ids)
      setSelected((s) => s.filter((x) => !ids.includes(x)))
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<QAPair>[] = [
    { key: 'question', title: t('ragdoc.qa.field.question'), mobile: 'title' },
    {
      key: 'enabled',
      title: t('ragdoc.field.enabled'),
      mobile: 'sub',
      render: (r) => (
        <Badge variant={r.enabled ? 'success' : 'secondary'}>{r.enabled ? t('common.enabled') : t('common.disabled')}</Badge>
      ),
    },
    { key: 'answer', title: t('ragdoc.qa.field.answer') },
    { key: 'sourceDocId', title: t('ragdoc.qa.field.sourceDocId'), mobile: 'hidden' },
  ]

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <FilterBar
          onSearch={() => {
            setFilters(draft)
            setPage(1)
            setSelected([])
          }}
          onReset={() => {
            setDraft({})
            setFilters({})
            setPage(1)
            setSelected([])
          }}
        >
          <Input
            className="md:w-56"
            value={draft.keyword ?? ''}
            onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))}
            placeholder={t('ragdoc.qa.searchPlaceholder')}
            aria-label={t('common.keyword')}
          />
        </FilterBar>
        <Can perm="ragdoc:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragdoc.qa.action.add')}
          </Button>
        </Can>
      </div>

      <div className="mt-3">
        <DataTable
          columns={columns}
          data={data?.list ?? []}
          rowKey="id"
          loading={isLoading}
          columnSettingsKey="ragdoc-qa-pairs"
          pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
          selection={{ selected, onChange: setSelected }}
          batchActions={(ids) => (
            <Can perm="ragdoc:delete">
              <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
                <Trash2 aria-hidden="true" />
                {t('common.delete')}
              </Button>
            </Can>
          )}
          emptyText={t('ragdoc.qa.empty')}
          rowActions={(r) => (
            <>
              <Can perm="ragdoc:edit">
                <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                  <Pencil aria-hidden="true" />
                </Button>
              </Can>
              <Can perm="ragdoc:delete">
                <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                  <Trash2 aria-hidden="true" />
                </Button>
              </Can>
            </>
          )}
        />
      </div>

      <QaPairFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}

function AnnotationsTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<{ keyword?: string; status?: string }>({ status: 'all' })
  const [filters, setFilters] = useState<{ keyword?: string; status?: string }>({ status: 'all' })
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const query: AnnotationQuery = {
    keyword: filters.keyword,
    status: filters.status === 'all' ? undefined : filters.status,
    page,
    pageSize,
  }
  const { data, isLoading } = useAnnotationList(query)
  const remove = useDeleteAnnotations()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Annotation | null>(null)

  const openForm = (row: Annotation | null) => {
    setEditing(row)
    setFormOpen(true)
  }

  const onDelete = async (ids: string[]) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(ids)
      setSelected((s) => s.filter((x) => !ids.includes(x)))
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<Annotation>[] = [
    { key: 'question', title: t('ragdoc.annotation.field.question'), mobile: 'title' },
    {
      key: 'status',
      title: t('ragdoc.annotation.field.status'),
      mobile: 'sub',
      render: (r) => (
        <Badge variant={r.status === 'done' ? 'success' : 'secondary'}>
          {t(`ragdoc.annotationStatus.${r.status}`, { defaultValue: r.status })}
        </Badge>
      ),
    },
    { key: 'answer', title: t('ragdoc.annotation.field.answer') },
    { key: 'corrected', title: t('ragdoc.annotation.field.corrected') },
  ]

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <FilterBar
          onSearch={() => {
            setFilters(draft)
            setPage(1)
            setSelected([])
          }}
          onReset={() => {
            setDraft({ status: 'all' })
            setFilters({ status: 'all' })
            setPage(1)
            setSelected([])
          }}
        >
          <Input
            className="md:w-56"
            value={draft.keyword ?? ''}
            onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))}
            placeholder={t('ragdoc.annotation.searchPlaceholder')}
            aria-label={t('common.keyword')}
          />
          <Select value={draft.status ?? 'all'} onValueChange={(v) => setDraft((d) => ({ ...d, status: v }))}>
            <SelectTrigger className="md:w-40" aria-label={t('ragdoc.annotation.field.status')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('ragdoc.annotationStatus.all')}</SelectItem>
              <SelectItem value="pending">{t('ragdoc.annotationStatus.pending')}</SelectItem>
              <SelectItem value="done">{t('ragdoc.annotationStatus.done')}</SelectItem>
            </SelectContent>
          </Select>
        </FilterBar>
        <Can perm="ragdoc:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragdoc.annotation.action.add')}
          </Button>
        </Can>
      </div>

      <div className="mt-3">
        <DataTable
          columns={columns}
          data={data?.list ?? []}
          rowKey="id"
          loading={isLoading}
          columnSettingsKey="ragdoc-annotations"
          pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
          selection={{ selected, onChange: setSelected }}
          batchActions={(ids) => (
            <Can perm="ragdoc:delete">
              <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
                <Trash2 aria-hidden="true" />
                {t('common.delete')}
              </Button>
            </Can>
          )}
          emptyText={t('ragdoc.annotation.empty')}
          rowActions={(r) => (
            <>
              <Can perm="ragdoc:edit">
                <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                  <Pencil aria-hidden="true" />
                </Button>
              </Can>
              <Can perm="ragdoc:delete">
                <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                  <Trash2 aria-hidden="true" />
                </Button>
              </Can>
            </>
          )}
        />
      </div>

      <AnnotationFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}

function SyncSourcesTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<SyncSourceQuery>({})
  const [filters, setFilters] = useState<SyncSourceQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useSyncSourceList({ ...filters, page, pageSize })
  const remove = useDeleteSyncSources()
  const run = useRunSyncSource()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<SyncSource | null>(null)

  const openForm = (row: SyncSource | null) => {
    setEditing(row)
    setFormOpen(true)
  }

  const onDelete = async (ids: string[]) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(ids)
      setSelected((s) => s.filter((x) => !ids.includes(x)))
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onRun = async (id: string) => {
    try {
      await run.mutateAsync(id)
      toast.success(t('ragdoc.syncSource.action.runSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<SyncSource>[] = [
    { key: 'name', title: t('ragdoc.syncSource.field.name'), mobile: 'title' },
    {
      key: 'kind',
      title: t('ragdoc.syncSource.field.kind'),
      mobile: 'sub',
      render: (r) => <Badge variant="outline">{t(`ragdoc.syncKind.${r.kind}`, { defaultValue: r.kind })}</Badge>,
    },
    {
      key: 'status',
      title: t('ragdoc.field.status'),
      render: (r) => (
        <Badge variant={r.status === 'error' ? 'destructive' : r.status === 'running' ? 'warning' : 'secondary'}>
          {t(`ragdoc.syncSource.status.${r.status}`, { defaultValue: r.status })}
        </Badge>
      ),
    },
    {
      key: 'enabled',
      title: t('ragdoc.field.enabled'),
      render: (r) => (
        <Badge variant={r.enabled ? 'success' : 'secondary'}>{r.enabled ? t('common.enabled') : t('common.disabled')}</Badge>
      ),
    },
    { key: 'lastSyncAt', title: t('ragdoc.syncSource.field.lastSyncAt'), mobile: 'hidden', render: (r) => formatTime(r.lastSyncAt) },
  ]

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <FilterBar
          onSearch={() => {
            setFilters(draft)
            setPage(1)
            setSelected([])
          }}
          onReset={() => {
            setDraft({})
            setFilters({})
            setPage(1)
            setSelected([])
          }}
        >
          <Input
            className="md:w-56"
            value={draft.keyword ?? ''}
            onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))}
            placeholder={t('ragdoc.syncSource.searchPlaceholder')}
            aria-label={t('common.keyword')}
          />
        </FilterBar>
        <Can perm="ragdoc:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragdoc.syncSource.action.add')}
          </Button>
        </Can>
      </div>

      <div className="mt-3">
        <DataTable
          columns={columns}
          data={data?.list ?? []}
          rowKey="id"
          loading={isLoading}
          columnSettingsKey="ragdoc-sync-sources"
          pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
          selection={{ selected, onChange: setSelected }}
          batchActions={(ids) => (
            <Can perm="ragdoc:delete">
              <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
                <Trash2 aria-hidden="true" />
                {t('common.delete')}
              </Button>
            </Can>
          )}
          emptyText={t('ragdoc.syncSource.empty')}
          rowActions={(r) => (
            <>
              <Can perm="ragdoc:edit">
                <Button variant="ghost" size="icon" aria-label={t('ragdoc.syncSource.action.run')} onClick={() => onRun(r.id)}>
                  <Play aria-hidden="true" />
                </Button>
                <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                  <Pencil aria-hidden="true" />
                </Button>
              </Can>
              <Can perm="ragdoc:delete">
                <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                  <Trash2 aria-hidden="true" />
                </Button>
              </Can>
            </>
          )}
        />
      </div>

      <SyncSourceFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}

export default function RagdocPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState('documents')

  return (
    <PageContainer>
      <PageHeader title={t('ragdoc.menu')} description={t('ragdoc.description')} />

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="documents">{t('ragdoc.tabs.documents')}</TabsTrigger>
          <TabsTrigger value="tags">{t('ragdoc.tabs.tags')}</TabsTrigger>
          <TabsTrigger value="qa">{t('ragdoc.tabs.qa')}</TabsTrigger>
          <TabsTrigger value="annotations">{t('ragdoc.tabs.annotations')}</TabsTrigger>
          <TabsTrigger value="sources">{t('ragdoc.tabs.sources')}</TabsTrigger>
        </TabsList>

        <TabsContent value="documents">
          <DocumentsTab />
        </TabsContent>
        <TabsContent value="tags">
          <TagsTab />
        </TabsContent>
        <TabsContent value="qa">
          <QaPairsTab />
        </TabsContent>
        <TabsContent value="annotations">
          <AnnotationsTab />
        </TabsContent>
        <TabsContent value="sources">
          <SyncSourcesTab />
        </TabsContent>
      </Tabs>
    </PageContainer>
  )
}
