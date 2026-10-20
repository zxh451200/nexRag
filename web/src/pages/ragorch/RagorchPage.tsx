import { useState } from 'react'
import { Pencil, Plus, Trash2, Workflow as WorkflowIcon, Zap } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { FilterBar } from '@/framework/components/FilterBar'
import { PageContainer, PageHeader } from '@/framework/components/PageHeader'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { useDeleteWorkflows, useWorkflowList, type Workflow, type WorkflowQuery } from './api'
import RagorchEditor from './RagorchEditor'
import { RagorchFormDialog } from './RagorchFormDialog'
import { TriggersDialog } from './TriggersDialog'

const statusVariant: Record<string, 'success' | 'warning' | 'secondary'> = {
  published: 'success',
  draft: 'warning',
}

export default function RagorchPage() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<WorkflowQuery>({})
  const [filters, setFilters] = useState<WorkflowQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Workflow | null>(null)
  const [editorId, setEditorId] = useState<string | null>(null)
  const [triggersOpen, setTriggersOpen] = useState(false)

  const { data, isLoading } = useWorkflowList({ ...filters, page, pageSize })
  const remove = useDeleteWorkflows()

  const openForm = (row: Workflow | null) => {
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

  if (editorId) {
    return <RagorchEditor id={editorId} onBack={() => setEditorId(null)} />
  }

  const statusLabel = (s: string) => t('ragorch.status.' + s, { defaultValue: s || '-' })

  const columns: Column<Workflow>[] = [
    { key: 'name', title: t('ragorch.field.name'), mobile: 'title' },
    {
      key: 'status',
      title: t('ragorch.field.status'),
      mobile: 'sub',
      render: (r) => <Badge variant={statusVariant[r.status] ?? 'secondary'}>{statusLabel(r.status)}</Badge>,
    },
    {
      key: 'enabled',
      title: t('ragorch.field.enabled'),
      width: 90,
      render: (r) => (
        <Badge variant={r.enabled ? 'success' : 'secondary'}>
          {r.enabled ? t('common.enable') : t('common.disable')}
        </Badge>
      ),
    },
    { key: 'version', title: t('ragorch.field.version'), width: 80, mobile: 'hidden' },
    { key: 'description', title: t('ragorch.field.description'), mobile: 'hidden' },
  ]

  return (
    <PageContainer>
      <PageHeader
        title={t('ragorch.menu')}
        description={t('ragorch.description')}
        actions={
          <>
            <Can perm="ragorch:edit">
              <Button onClick={() => openForm(null)}>
                <Plus aria-hidden="true" />
                {t('ragorch.action.add')}
              </Button>
            </Can>
            <Button variant="outline" onClick={() => setTriggersOpen(true)}>
              <Zap aria-hidden="true" />
              {t('ragorch.trigger.open')}
            </Button>
          </>
        }
      />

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
          placeholder={t('ragorch.searchPlaceholder')}
          aria-label={t('common.keyword')}
        />
      </FilterBar>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragorch-list"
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
          <Can perm="ragorch:delete">
            <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
              <Trash2 aria-hidden="true" />
              {t('common.delete')}
            </Button>
          </Can>
        )}
        emptyText={t('ragorch.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragorch:edit">
              <Button variant="outline" size="sm" onClick={() => setEditorId(r.id)}>
                <WorkflowIcon aria-hidden="true" />
                {t('ragorch.action.openEditor')}
              </Button>
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragorch:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <RagorchFormDialog
        open={formOpen}
        onOpenChange={setFormOpen}
        editing={editing}
        onCreate={(id) => setEditorId(id)}
      />
      <TriggersDialog open={triggersOpen} onOpenChange={setTriggersOpen} />
    </PageContainer>
  )
}
