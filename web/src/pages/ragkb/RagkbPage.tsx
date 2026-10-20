import { useState } from 'react'
import { Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/framework/ui/tabs'
import { useDeleteKbs, useKbList, useSyncKb, type Kb, type KbQuery } from './api'
import { RagkbApprovalTab } from './RagkbApprovalTab'
import { RagkbFormDialog } from './RagkbFormDialog'
import { RagkbMemberTab } from './RagkbMemberTab'
import { RagkbShareTab } from './RagkbShareTab'

const statusVariant: Record<string, 'default' | 'secondary' | 'destructive' | 'success' | 'warning' | 'outline'> = {
  ready: 'success',
  pending: 'warning',
  error: 'destructive',
}

function KbTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<KbQuery>({})
  const [filters, setFilters] = useState<KbQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useKbList({ ...filters, page, pageSize })
  const remove = useDeleteKbs()
  const sync = useSyncKb()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Kb | null>(null)

  const openForm = (row: Kb | null) => {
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

  const onSync = async (id: string) => {
    try {
      const kb = await sync.mutateAsync(id)
      if (kb.status === 'ready') toast.success(t('ragkb.action.syncSuccess'))
      else toast.error(t('ragkb.action.syncFailed'))
    } catch {
      toast.error(t('ragkb.action.syncFailed'))
    }
  }

  const statusLabel = (s: string) => t(`ragkb.status.${s}`, { defaultValue: s || '-' })

  const columns: Column<Kb>[] = [
    { key: 'name', title: t('ragkb.field.name'), mobile: 'title' },
    {
      key: 'status',
      title: t('ragkb.field.status'),
      mobile: 'sub',
      render: (r) => <Badge variant={statusVariant[r.status] ?? 'outline'}>{statusLabel(r.status)}</Badge>,
    },
    { key: 'docCount', title: t('ragkb.field.docCount'), width: 100 },
    { key: 'chunkMethod', title: t('ragkb.field.chunkMethod'), mobile: 'hidden' },
    {
      key: 'engineDatasetId',
      title: t('ragkb.field.engineDatasetId'),
      mobile: 'hidden',
      render: (r) => <span className="text-muted-foreground">{r.engineDatasetId || '-'}</span>,
    },
  ]

  return (
    <>
      <div className="mb-3 flex justify-end">
        <Can perm="ragkb:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragkb.action.add')}
          </Button>
        </Can>
      </div>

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
          placeholder={t('ragkb.searchPlaceholder')}
          aria-label={t('common.keyword')}
        />
      </FilterBar>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragkb-list"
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
          <Can perm="ragkb:delete">
            <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
              <Trash2 aria-hidden="true" />
              {t('common.delete')}
            </Button>
          </Can>
        )}
        emptyText={t('ragkb.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragkb:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragkb.action.sync')} onClick={() => onSync(r.id)}>
                <RefreshCw aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragkb:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <RagkbFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}

export default function RagkbPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState('kb')

  return (
    <PageContainer>
      <PageHeader title={t('ragkb.menu')} description={t('ragkb.description')} />

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="kb">{t('ragkb.tabs.kb')}</TabsTrigger>
          <TabsTrigger value="members">{t('ragkb.tabs.members')}</TabsTrigger>
          <TabsTrigger value="approvals">{t('ragkb.tabs.approvals')}</TabsTrigger>
          <TabsTrigger value="shares">{t('ragkb.tabs.shares')}</TabsTrigger>
        </TabsList>
        <TabsContent value="kb">
          <KbTab />
        </TabsContent>
        <TabsContent value="members">
          <RagkbMemberTab />
        </TabsContent>
        <TabsContent value="approvals">
          <RagkbApprovalTab />
        </TabsContent>
        <TabsContent value="shares">
          <RagkbShareTab />
        </TabsContent>
      </Tabs>
    </PageContainer>
  )
}
