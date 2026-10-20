import { useState } from 'react'
import { FlaskConical, Pencil, Plus, Trash2 } from 'lucide-react'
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
import { useDeleteModels, useModelList, useTestModel, type Model, type ModelQuery } from './api'
import { EmbeddingProfilesPanel } from './EmbeddingProfilesPanel'
import { RagmodelFormDialog } from './RagmodelFormDialog'

export default function RagmodelPage() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [tab, setTab] = useState('models')
  const [draft, setDraft] = useState<ModelQuery>({})
  const [filters, setFilters] = useState<ModelQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useModelList({ ...filters, page, pageSize })
  const remove = useDeleteModels()
  const test = useTestModel()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Model | null>(null)

  const openForm = (row: Model | null) => {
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

  const onTest = async (row: Model) => {
    try {
      const r = await test.mutateAsync(row.id)
      const msg = t(r.message, { defaultValue: r.message })
      const latency = r.latencyMs > 0 ? ` · ${r.latencyMs} ms` : ''
      if (r.ok) toast.success(`${msg}${latency}`)
      else toast.error(`${msg}${latency}`)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  const kindLabel = (k: string) => t(`ragmodel.kind.${k}`, { defaultValue: k || '-' })

  const columns: Column<Model>[] = [
    {
      key: 'kind',
      title: t('ragmodel.field.kind'),
      width: 130,
      mobile: 'sub',
      render: (r) => <Badge variant="secondary">{kindLabel(r.kind)}</Badge>,
    },
    { key: 'name', title: t('ragmodel.field.name'), mobile: 'title' },
    { key: 'provider', title: t('ragmodel.field.provider'), mobile: 'hidden' },
    { key: 'model', title: t('ragmodel.field.model'), mobile: 'hidden' },
    { key: 'baseUrl', title: t('ragmodel.field.baseUrl'), mobile: 'hidden' },
    {
      key: 'enabled',
      title: t('ragmodel.field.enabled'),
      width: 100,
      render: (r) => <Badge variant={r.enabled ? 'success' : 'outline'}>{r.enabled ? t('ragmodel.status.on') : t('ragmodel.status.off')}</Badge>,
    },
  ]

  return (
    <PageContainer>
      <PageHeader
        title={t('ragmodel.menu')}
        description={t('ragmodel.description')}
        actions={
          tab === 'models' ? (
            <Can perm="ragmodel:edit">
              <Button onClick={() => openForm(null)}>
                <Plus aria-hidden="true" />
                {t('ragmodel.action.add')}
              </Button>
            </Can>
          ) : undefined
        }
      />

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="models">{t('ragmodel.tabs.models')}</TabsTrigger>
          <TabsTrigger value="embedding">{t('ragmodel.tabs.embedding')}</TabsTrigger>
        </TabsList>

        <TabsContent value="models">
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
              placeholder={t('ragmodel.searchPlaceholder')}
              aria-label={t('common.keyword')}
            />
          </FilterBar>

          <DataTable
            columns={columns}
            data={data?.list ?? []}
            rowKey="id"
            loading={isLoading}
            columnSettingsKey="ragmodel-list"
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
              <Can perm="ragmodel:delete">
                <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
                  <Trash2 aria-hidden="true" />
                  {t('common.delete')}
                </Button>
              </Can>
            )}
            emptyText={t('ragmodel.empty')}
            rowActions={(r) => (
              <>
                <Can perm="ragmodel:list">
                  <Button variant="ghost" size="icon" aria-label={t('ragmodel.test.action')} onClick={() => onTest(r)} disabled={test.isPending}>
                    <FlaskConical aria-hidden="true" />
                  </Button>
                </Can>
                <Can perm="ragmodel:edit">
                  <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                    <Pencil aria-hidden="true" />
                  </Button>
                </Can>
                <Can perm="ragmodel:delete">
                  <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                    <Trash2 aria-hidden="true" />
                  </Button>
                </Can>
              </>
            )}
          />
        </TabsContent>

        <TabsContent value="embedding">
          <EmbeddingProfilesPanel />
        </TabsContent>
      </Tabs>

      <RagmodelFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </PageContainer>
  )
}