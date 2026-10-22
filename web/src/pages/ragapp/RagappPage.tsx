import { useEffect, useState } from 'react'
import { Copy, ExternalLink, Pencil, Plus, Send, Sparkles, Trash2 } from 'lucide-react'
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/framework/ui/tabs'
import {
  useAbTestList,
  useComplianceList,
  useCreatePublish,
  useDeleteAbTest,
  useDeleteCompliance,
  useDeletePublish,
  useDeleteRagapps,
  usePublishList,
  useRagappList,
  type AbTest,
  type Compliance,
  type Publish,
  type Ragapp,
  type RagappQuery,
} from './api'
import { RagappFormDialog } from './RagappFormDialog'
import { RagappComplianceDialog } from './RagappComplianceDialog'
import { RagappAbTestDialog } from './RagappAbTestDialog'
import { TemplateWizard } from './TemplateWizard'

type TabKey = 'apps' | 'publish' | 'compliance' | 'ab-tests'

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast.success('copied')
  } catch {
    toast.error(text)
  }
}

export default function RagappPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState<TabKey>('apps')
  const [publishAppId, setPublishAppId] = useState('')

  const openPublish = (id: string) => {
    setPublishAppId(id)
    setTab('publish')
  }

  return (
    <PageContainer>
      <PageHeader title={t('ragapp.menu')} description={t('ragapp.description')} />
      <Tabs value={tab} onValueChange={(v) => setTab(v as TabKey)}>
        <TabsList>
          <TabsTrigger value="apps">{t('ragapp.tabs.apps')}</TabsTrigger>
          <TabsTrigger value="publish">{t('ragapp.tabs.publish')}</TabsTrigger>
          <TabsTrigger value="compliance">{t('ragapp.tabs.compliance')}</TabsTrigger>
          <TabsTrigger value="ab-tests">{t('ragapp.tabs.abTests')}</TabsTrigger>
        </TabsList>
        <TabsContent value="apps" className="flex flex-col gap-4">
          <AppsTab onPublish={openPublish} />
        </TabsContent>
        <TabsContent value="publish" className="flex flex-col gap-4">
          <PublishTab appId={publishAppId} onAppChange={setPublishAppId} />
        </TabsContent>
        <TabsContent value="compliance" className="flex flex-col gap-4">
          <ComplianceTab />
        </TabsContent>
        <TabsContent value="ab-tests" className="flex flex-col gap-4">
          <AbTestTab />
        </TabsContent>
      </Tabs>
    </PageContainer>
  )
}

function modeBadge(mode: string) {
  return <Badge variant="secondary">{mode}</Badge>
}

function AppsTab({ onPublish }: { onPublish: (id: string) => void }) {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<RagappQuery>({})
  const [filters, setFilters] = useState<RagappQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useRagappList({ ...filters, page, pageSize })
  const remove = useDeleteRagapps()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Ragapp | null>(null)
  const [wizardOpen, setWizardOpen] = useState(false)

  const openForm = (row: Ragapp | null) => {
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

  const columns: Column<Ragapp>[] = [
    { key: 'name', title: t('ragapp.field.name'), mobile: 'title' },
    { key: 'mode', title: t('ragapp.field.mode'), width: 120, mobile: 'sub', render: (r) => modeBadge(t('ragapp.mode.' + r.mode, { defaultValue: r.mode })) },
    { key: 'kbCount', title: t('ragapp.field.kbCount'), width: 100, mobile: 'normal', render: (r) => r.kbIds.length },
    { key: 'topk', title: t('ragapp.field.topk'), width: 80, mobile: 'normal' },
    {
      key: 'enabled',
      title: t('ragapp.field.enabled'),
      width: 100,
      render: (r) => <Badge variant={r.enabled ? 'success' : 'outline'}>{r.enabled ? t('ragapp.status.on') : t('ragapp.status.off')}</Badge>,
    },
  ]

  return (
    <>
      <div className="flex flex-wrap justify-end gap-2">
        <Can perm="ragapp:edit">
          <Button variant="outline" onClick={() => setWizardOpen(true)}>
            <Sparkles aria-hidden="true" />
            {t('ragapp.template.action')}
          </Button>
        </Can>
        <Can perm="ragapp:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragapp.action.add')}
          </Button>
        </Can>
      </div>

      <TemplateWizard open={wizardOpen} onOpenChange={setWizardOpen} />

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
          placeholder={t('ragapp.searchPlaceholder')}
          aria-label={t('common.keyword')}
        />
        <Select
          value={(draft.mode as string) || 'all'}
          onValueChange={(v) => setDraft((d) => ({ ...d, mode: v === 'all' ? undefined : v }))}
        >
          <SelectTrigger className="md:w-40">
            <SelectValue placeholder={t('ragapp.field.mode')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t('ragapp.mode.all')}</SelectItem>
            <SelectItem value="simple">{t('ragapp.mode.simple')}</SelectItem>
            <SelectItem value="workflow">{t('ragapp.mode.workflow')}</SelectItem>
          </SelectContent>
        </Select>
      </FilterBar>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragapp-list"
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
          <Can perm="ragapp:delete">
            <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
              <Trash2 aria-hidden="true" />
              {t('common.delete')}
            </Button>
          </Can>
        )}
        emptyText={t('ragapp.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragapp:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragapp.action.publish')} onClick={() => onPublish(r.id)}>
                <Send aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragapp:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragapp:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <RagappFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}

function PublishTab({ appId, onAppChange }: { appId: string; onAppChange: (id: string) => void }) {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const { data: appData } = useRagappList({ page: 1, pageSize: 100 })
  const apps = appData?.list ?? []
  const { data: publishes, isLoading } = usePublishList(appId || undefined)
  const create = useCreatePublish(appId || undefined)
  const remove = useDeletePublish(appId || undefined)
  const [channel, setChannel] = useState('web')

  useEffect(() => {
    if (!appId && apps.length) onAppChange(apps[0].id)
  }, [appId, apps, onAppChange])

  const generate = async () => {
    if (!appId) return
    try {
      await create.mutateAsync({ channel })
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onDelete = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<Publish>[] = [
    {
      key: 'token',
      title: t('ragapp.publish.token'),
      mobile: 'title',
      render: (r) => <code className="text-xs">{r.token.slice(0, 12) + '…'}</code>,
    },
    { key: 'channel', title: t('ragapp.publish.channel'), width: 110, mobile: 'sub', render: (r) => <Badge variant="secondary">{r.channel}</Badge> },
    { key: 'visitCount', title: t('ragapp.publish.visits'), width: 90, mobile: 'normal' },
    {
      key: 'expireAt',
      title: t('ragapp.publish.expireAt'),
      width: 160,
      mobile: 'normal',
      render: (r) => (r.expireAt ? new Date(r.expireAt).toLocaleString() : t('ragapp.publish.neverExpire')),
    },
    {
      key: 'link',
      title: t('ragapp.publish.link'),
      mobile: 'hidden',
      render: (r) => (
        <div className="flex items-center gap-1">
          <code className="max-w-[22rem] truncate text-xs text-muted-foreground">{r.url}</code>
          <Button variant="ghost" size="icon" aria-label={t('common.copy')} onClick={() => copyText(r.url)}>
            <Copy aria-hidden="true" />
          </Button>
          <Button variant="ghost" size="icon" aria-label={t('ragapp.publish.open')} onClick={() => window.open(r.url, '_blank')}>
            <ExternalLink aria-hidden="true" />
          </Button>
        </div>
      ),
    },
  ]

  return (
    <>
      <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
        <div className="flex flex-col gap-3 md:flex-row md:items-center">
          <Select value={appId} onValueChange={onAppChange}>
            <SelectTrigger className="md:w-64">
              <SelectValue placeholder={t('ragapp.publish.pickApp')} />
            </SelectTrigger>
            <SelectContent>
              {apps.map((a) => (
                <SelectItem key={a.id} value={a.id}>
                  {a.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={channel} onValueChange={setChannel}>
            <SelectTrigger className="md:w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="web">{t('ragapp.channel.web')}</SelectItem>
              <SelectItem value="iframe">{t('ragapp.channel.iframe')}</SelectItem>
              <SelectItem value="api">{t('ragapp.channel.api')}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <Can perm="ragapp:edit">
          <Button disabled={!appId || create.isPending} onClick={generate}>
            <Plus aria-hidden="true" />
            {t('ragapp.publish.generate')}
          </Button>
        </Can>
      </div>

      <DataTable
        columns={columns}
        data={publishes ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragapp-publish-list"
        emptyText={t('ragapp.publish.empty')}
        rowActions={(r) => (
          <>
            <Button variant="ghost" size="sm" onClick={() => copyText(r.iframe)}>
              {t('ragapp.publish.copyIframe')}
            </Button>
            <Button variant="ghost" size="sm" onClick={() => copyText(r.script)}>
              {t('ragapp.publish.copyScript')}
            </Button>
            <Can perm="ragapp:edit">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />
    </>
  )
}

function ComplianceTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<RagappQuery>({})
  const [filters, setFilters] = useState<RagappQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useComplianceList({ ...filters, page, pageSize })
  const remove = useDeleteCompliance()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Compliance | null>(null)

  const openForm = (row: Compliance | null) => {
    setEditing(row)
    setFormOpen(true)
  }

  const onDelete = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<Compliance>[] = [
    { key: 'name', title: t('ragapp.compliance.name'), mobile: 'title' },
    { key: 'labelText', title: t('ragapp.compliance.labelText'), mobile: 'sub' },
    {
      key: 'aiLabelEnabled',
      title: t('ragapp.compliance.aiLabel'),
      width: 110,
      render: (r) => <Badge variant={r.aiLabelEnabled ? 'success' : 'outline'}>{r.aiLabelEnabled ? t('ragapp.status.on') : t('ragapp.status.off')}</Badge>,
    },
    {
      key: 'watermark',
      title: t('ragapp.compliance.watermark'),
      width: 100,
      render: (r) => <Badge variant={r.watermark ? 'success' : 'outline'}>{r.watermark ? t('ragapp.status.on') : t('ragapp.status.off')}</Badge>,
    },
    {
      key: 'enabled',
      title: t('ragapp.field.enabled'),
      width: 100,
      render: (r) => <Badge variant={r.enabled ? 'success' : 'outline'}>{r.enabled ? t('ragapp.status.on') : t('ragapp.status.off')}</Badge>,
    },
  ]

  return (
    <>
      <div className="flex justify-end">
        <Can perm="ragapp:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragapp.compliance.add')}
          </Button>
        </Can>
      </div>

      <FilterBar
        onSearch={() => {
          setFilters(draft)
          setPage(1)
        }}
        onReset={() => {
          setDraft({})
          setFilters({})
          setPage(1)
        }}
      >
        <Input
          className="md:w-56"
          value={draft.keyword ?? ''}
          onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))}
          placeholder={t('ragapp.searchPlaceholder')}
          aria-label={t('common.keyword')}
        />
      </FilterBar>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragapp-compliance-list"
        pagination={{
          page,
          pageSize,
          total: data?.total ?? 0,
          onChange: (p, s) => {
            setPage(p)
            setPageSize(s)
          },
        }}
        emptyText={t('ragapp.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragapp:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragapp:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <RagappComplianceDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}

function AbTestTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<RagappQuery>({})
  const [filters, setFilters] = useState<RagappQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useAbTestList({ ...filters, page, pageSize })
  const remove = useDeleteAbTest()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<AbTest | null>(null)

  const openForm = (row: AbTest | null) => {
    setEditing(row)
    setFormOpen(true)
  }

  const onDelete = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<AbTest>[] = [
    { key: 'name', title: t('ragapp.ab.name'), mobile: 'title' },
    { key: 'appId', title: t('ragapp.ab.appId'), mobile: 'sub' },
    { key: 'metric', title: t('ragapp.ab.metric'), width: 120, mobile: 'normal' },
    {
      key: 'status',
      title: t('ragapp.ab.status'),
      width: 110,
      render: (r) => <Badge variant="secondary">{t('ragapp.abStatus.' + r.status, { defaultValue: r.status })}</Badge>,
    },
  ]

  return (
    <>
      <div className="flex justify-end">
        <Can perm="ragapp:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragapp.ab.add')}
          </Button>
        </Can>
      </div>

      <FilterBar
        onSearch={() => {
          setFilters(draft)
          setPage(1)
        }}
        onReset={() => {
          setDraft({})
          setFilters({})
          setPage(1)
        }}
      >
        <Input
          className="md:w-56"
          value={draft.keyword ?? ''}
          onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))}
          placeholder={t('ragapp.searchPlaceholder')}
          aria-label={t('common.keyword')}
        />
      </FilterBar>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragapp-ab-list"
        pagination={{
          page,
          pageSize,
          total: data?.total ?? 0,
          onChange: (p, s) => {
            setPage(p)
            setPageSize(s)
          },
        }}
        emptyText={t('ragapp.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragapp:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragapp:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <RagappAbTestDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}
