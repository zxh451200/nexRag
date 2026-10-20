import { useState } from 'react'
import { Check, Download, Pencil, Play, Plus, Trash2, Wrench } from 'lucide-react'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/framework/ui/tabs'
import {
  useAgentList,
  useDeleteAgents,
  useDeleteTools,
  useInstallToolMarket,
  useRunAgent,
  useTestTool,
  useToolMarket,
  useToolList,
  type Agent,
  type AgentQuery,
  type AgentRunResult,
  type Tool,
  type ToolMarketItem,
  type ToolQuery,
  type ToolTestResult,
} from './api'
import { AgentFormDialog } from './AgentFormDialog'
import { ToolFormDialog } from './ToolFormDialog'

function JsonBlock({ data }: { data: unknown }) {
  return (
    <pre className="max-h-72 overflow-auto rounded-lg bg-muted p-3 text-xs leading-relaxed">
      {typeof data === 'string' ? data : JSON.stringify(data, null, 2)}
    </pre>
  )
}

function AgentsTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<AgentQuery>({})
  const [filters, setFilters] = useState<AgentQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useAgentList({ ...filters, page, pageSize })
  const remove = useDeleteAgents()
  const run = useRunAgent()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Agent | null>(null)
  const [runResult, setRunResult] = useState<AgentRunResult | null>(null)
  const [runOpen, setRunOpen] = useState(false)

  const openForm = (row: Agent | null) => {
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

  const onRun = async (row: Agent) => {
    try {
      const res = await run.mutateAsync(row.id)
      setRunResult(res)
      setRunOpen(true)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<Agent>[] = [
    { key: 'name', title: t('ragagent.agent.field.name'), mobile: 'title' },
    {
      key: 'kind',
      title: t('ragagent.agent.field.kind'),
      mobile: 'sub',
      render: (r) => <Badge variant="outline">{t(`ragagent.kind.${r.kind}`, { defaultValue: r.kind })}</Badge>,
    },
    { key: 'model', title: t('ragagent.agent.field.model'), mobile: 'hidden' },
    {
      key: 'enabled',
      title: t('ragagent.agent.field.enabled'),
      render: (r) => (
        <Badge variant={r.enabled ? 'success' : 'secondary'}>
          {r.enabled ? t('common.enabled') : t('common.disabled')}
        </Badge>
      ),
    },
  ]

  return (
    <>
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
          placeholder={t('ragagent.agent.searchPlaceholder')}
          aria-label={t('common.keyword')}
        />
      </FilterBar>

      <div className="mt-3">
        <DataTable
          columns={columns}
          data={data?.list ?? []}
          rowKey="id"
          loading={isLoading}
          columnSettingsKey="ragagent-agents"
          pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
          selection={{ selected, onChange: setSelected }}
          batchActions={(ids) => (
            <Can perm="ragagent:delete">
              <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
                <Trash2 aria-hidden="true" />
                {t('common.delete')}
              </Button>
            </Can>
          )}
          emptyText={t('ragagent.agent.empty')}
          rowActions={(r) => (
            <>
              <Can perm="ragagent:edit">
                <Button variant="ghost" size="icon" aria-label={t('ragagent.agent.action.run')} onClick={() => onRun(r)}>
                  <Play aria-hidden="true" />
                </Button>
                <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                  <Pencil aria-hidden="true" />
                </Button>
              </Can>
              <Can perm="ragagent:delete">
                <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                  <Trash2 aria-hidden="true" />
                </Button>
              </Can>
            </>
          )}
        />
      </div>

      <AgentFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />

      <ResponsiveDialog open={runOpen} onOpenChange={setRunOpen} title={t('ragagent.agent.runTitle')}>
        {runResult ? (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant={runResult.degraded ? 'destructive' : 'success'}>
                {runResult.degraded ? t('ragagent.agent.degraded') : t('ragagent.agent.llmUsed')}
              </Badge>
              {runResult.model ? <span className="text-xs text-muted-foreground">{runResult.model}</span> : null}
            </div>
            {runResult.note ? <p className="text-xs text-muted-foreground">{runResult.note}</p> : null}
            {runResult.answer ? (
              <div className="space-y-1">
                <p className="text-sm font-medium">{t('ragagent.agent.answer')}</p>
                <JsonBlock data={runResult.answer} />
              </div>
            ) : null}
            {runResult.tools.length ? (
              <div className="space-y-1">
                <p className="text-sm font-medium">{t('ragagent.agent.calls')}</p>
                <JsonBlock data={runResult.tools} />
              </div>
            ) : null}
            <div className="space-y-1">
              <p className="text-sm font-medium">{t('ragagent.agent.steps')}</p>
              <JsonBlock data={runResult.steps} />
            </div>
          </div>
        ) : null}
      </ResponsiveDialog>
    </>
  )
}

function ToolsTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<ToolQuery>({})
  const [filters, setFilters] = useState<ToolQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useToolList({ ...filters, page, pageSize })
  const remove = useDeleteTools()
  const test = useTestTool()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Tool | null>(null)
  const [testResult, setTestResult] = useState<ToolTestResult | null>(null)
  const [testOpen, setTestOpen] = useState(false)

  const openForm = (row: Tool | null) => {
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

  const onTest = async (row: Tool) => {
    try {
      const res = await test.mutateAsync(row.id)
      setTestResult(res)
      setTestOpen(true)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<Tool>[] = [
    { key: 'name', title: t('ragagent.tool.field.name'), mobile: 'title' },
    {
      key: 'type',
      title: t('ragagent.tool.field.type'),
      mobile: 'sub',
      render: (r) => <Badge variant="outline">{t(`ragagent.toolType.${r.type}`, { defaultValue: r.type })}</Badge>,
    },
    { key: 'description', title: t('ragagent.tool.field.description'), mobile: 'hidden' },
    {
      key: 'enabled',
      title: t('ragagent.tool.field.enabled'),
      render: (r) => (
        <Badge variant={r.enabled ? 'success' : 'secondary'}>
          {r.enabled ? t('common.enabled') : t('common.disabled')}
        </Badge>
      ),
    },
  ]

  return (
    <>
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
          placeholder={t('ragagent.tool.searchPlaceholder')}
          aria-label={t('common.keyword')}
        />
      </FilterBar>

      <div className="mt-3">
        <DataTable
          columns={columns}
          data={data?.list ?? []}
          rowKey="id"
          loading={isLoading}
          columnSettingsKey="ragagent-tools"
          pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
          emptyText={t('ragagent.tool.empty')}
          rowActions={(r) => (
            <>
              <Can perm="ragagent:edit">
                <Button variant="ghost" size="icon" aria-label={t('ragagent.tool.action.test')} onClick={() => onTest(r)}>
                  <Wrench aria-hidden="true" />
                </Button>
                <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                  <Pencil aria-hidden="true" />
                </Button>
              </Can>
              <Can perm="ragagent:delete">
                <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                  <Trash2 aria-hidden="true" />
                </Button>
              </Can>
            </>
          )}
        />
      </div>

      <ToolFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />

      <ResponsiveDialog open={testOpen} onOpenChange={setTestOpen} title={t('ragagent.tool.testTitle')}>
        {testResult ? (
          <div className="space-y-3">
            <div className="flex items-center gap-2">
              <Badge variant={testResult.ok ? 'success' : 'destructive'}>{testResult.ok ? 'OK' : 'FAIL'}</Badge>
              {testResult.status ? <span className="text-xs text-muted-foreground">HTTP {testResult.status}</span> : null}
            </div>
            {testResult.error ? <p className="text-sm text-destructive">{testResult.error}</p> : null}
            {testResult.summary ? <JsonBlock data={testResult.summary} /> : null}
            {testResult.result ? <JsonBlock data={testResult.result} /> : null}
          </div>
        ) : null}
      </ResponsiveDialog>
    </>
  )
}

function MarketTab() {
  const { t } = useTranslation()
  const { data, isLoading } = useToolMarket()
  const install = useInstallToolMarket()

  const onInstall = async (row: ToolMarketItem) => {
    try {
      await install.mutateAsync(row.key)
      toast.success(t('ragagent.market.installSuccess'))
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  const columns: Column<ToolMarketItem>[] = [
    { key: 'name', title: t('ragagent.market.field.name'), mobile: 'title' },
    {
      key: 'category',
      title: t('ragagent.market.field.category'),
      mobile: 'sub',
      render: (r) => (
        <Badge variant="outline">{t(`ragagent.market.category.${r.category}`, { defaultValue: r.category })}</Badge>
      ),
    },
    {
      key: 'type',
      title: t('ragagent.market.field.type'),
      render: (r) => <Badge variant="outline">{t(`ragagent.toolType.${r.type}`, { defaultValue: r.type })}</Badge>,
    },
    { key: 'description', title: t('ragagent.market.field.description'), mobile: 'hidden' },
    {
      key: 'needAuth',
      title: t('ragagent.market.field.auth'),
      render: (r) =>
        r.needAuth ? (
          <Badge variant="warning">{t('ragagent.market.needAuth')}</Badge>
        ) : (
          <span className="text-muted-foreground">—</span>
        ),
    },
    {
      key: 'installed',
      title: t('ragagent.market.field.status'),
      render: (r) => (
        <Badge variant={r.installed ? 'success' : 'secondary'}>
          {r.installed ? t('ragagent.market.installed') : t('ragagent.market.notInstalled')}
        </Badge>
      ),
    },
  ]

  return (
    <>
      <p className="mb-3 text-sm text-muted-foreground">{t('ragagent.market.hint')}</p>
      <DataTable
        columns={columns}
        data={data ?? []}
        rowKey="key"
        loading={isLoading}
        columnSettingsKey="ragagent-tool-market"
        emptyText={t('ragagent.market.empty')}
        rowActions={(r) => (
          <Can perm="ragagent:edit">
            <Button
              variant="ghost"
              size="icon"
              aria-label={t('ragagent.market.action.install')}
              disabled={install.isPending}
              onClick={() => onInstall(r)}
            >
              {r.installed ? <Check aria-hidden="true" /> : <Download aria-hidden="true" />}
            </Button>
          </Can>
        )}
      />
    </>
  )
}

export default function RagagentPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState('agents')

  return (
    <PageContainer>
      <PageHeader title={t('ragagent.menu')} description={t('ragagent.description')} />

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="agents">{t('ragagent.tabs.agents')}</TabsTrigger>
          <TabsTrigger value="tools">{t('ragagent.tabs.tools')}</TabsTrigger>
          <TabsTrigger value="market">{t('ragagent.tabs.market')}</TabsTrigger>
        </TabsList>

        <TabsContent value="agents">
          <AgentsTab />
        </TabsContent>
        <TabsContent value="tools">
          <ToolsTab />
        </TabsContent>
        <TabsContent value="market">
          <MarketTab />
        </TabsContent>
      </Tabs>
    </PageContainer>
  )
}
