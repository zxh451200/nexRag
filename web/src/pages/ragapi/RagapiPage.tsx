import { useState } from 'react'
import { Copy, KeyRound, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react'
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
import { ApikeyFormDialog } from './ApikeyFormDialog'
import { QuotaFormDialog } from './QuotaFormDialog'
import { useDeleteKeys, useDeleteQuota, useKeyList, useQuotaList, useRotateKey, useUsage, type ApiKeyRow, type KeyQuery, type Quota, type QuotaQuery } from './api'

function KeysTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<KeyQuery>({})
  const [filters, setFilters] = useState<KeyQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useKeyList({ ...filters, page, pageSize })
  const remove = useDeleteKeys()
  const rotate = useRotateKey()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<ApiKeyRow | null>(null)
  const [createdKey, setCreatedKey] = useState('')

  const openForm = (row: ApiKeyRow | null) => {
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

  const onRotate = async (row: ApiKeyRow) => {
    if (!(await confirm({ destructive: true, description: t('ragapi.key.rotateConfirm') }))) return
    try {
      const res = await rotate.mutateAsync(row.id)
      toast.success(t('common.operateSuccess'))
      if (res.key) setCreatedKey(res.key)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const copy = async (v: string) => {
    try {
      await navigator.clipboard.writeText(v)
      toast.success(t('ragapi.copied'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<ApiKeyRow>[] = [
    { key: 'name', title: t('ragapi.field.name'), mobile: 'title' },
    { key: 'keyPrefix', title: t('ragapi.field.keyPrefix'), mobile: 'sub', render: (r) => <span className="font-mono text-xs">{r.keyPrefix}…</span> },
    { key: 'scopes', title: t('ragapi.field.scopes'), mobile: 'hidden' },
    { key: 'quotaDaily', title: t('ragapi.field.quotaDaily'), mobile: 'hidden' },
    { key: 'enabled', title: t('ragapi.field.enabled'), render: (r) => <Badge variant={r.enabled ? 'success' : 'secondary'}>{r.enabled ? t('common.enabled') : t('common.disabled')}</Badge> },
  ]

  return (
    <>
      <div className="flex justify-end">
        <Can perm="ragapi:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragapi.key.action.add')}
          </Button>
        </Can>
      </div>

      <FilterBar
        onSearch={() => { setFilters(draft); setPage(1); setSelected([]) }}
        onReset={() => { setDraft({}); setFilters({}); setPage(1); setSelected([]) }}
      >
        <Input className="md:w-56" value={draft.keyword ?? ''} onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))} placeholder={t('ragapi.searchPlaceholder')} aria-label={t('common.keyword')} />
      </FilterBar>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragapi-keys"
        pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
        selection={{ selected, onChange: setSelected }}
        batchActions={(ids) => (
          <Can perm="ragapi:delete">
            <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
              <Trash2 aria-hidden="true" />
              {t('common.delete')}
            </Button>
          </Can>
        )}
        emptyText={t('ragapi.emptyKeys')}
        rowActions={(r) => (
          <>
            <Can perm="ragapi:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragapi:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragapi.key.action.rotate')} onClick={() => onRotate(r)}>
                <RefreshCw aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragapi:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <ApikeyFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} onCreated={setCreatedKey} />

      <ResponsiveDialog open={!!createdKey} onOpenChange={(o) => { if (!o) setCreatedKey('') }} title={t('ragapi.key.createdTitle')}>
        <div className="space-y-3">
          <p className="text-sm text-muted-foreground">{t('ragapi.key.createdHint')}</p>
          <div className="flex items-center gap-2">
            <code className="flex-1 break-all rounded-md bg-muted p-3 text-xs">{createdKey}</code>
            <Button variant="outline" size="icon" aria-label={t('ragapi.copy')} onClick={() => copy(createdKey)}>
              <Copy aria-hidden="true" />
            </Button>
          </div>
        </div>
      </ResponsiveDialog>
    </>
  )
}

function QuotasTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<QuotaQuery>({})
  const [filters, setFilters] = useState<QuotaQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useQuotaList({ ...filters, page, pageSize })
  const remove = useDeleteQuota()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Quota | null>(null)

  const openForm = (row: Quota | null) => {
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

  const columns: Column<Quota>[] = [
    { key: 'scope', title: t('ragapi.field.scope'), mobile: 'title', render: (r) => <Badge variant="outline">{t(`ragapi.scope.${r.scope}`, { defaultValue: r.scope })}</Badge> },
    { key: 'refId', title: t('ragapi.field.refId'), mobile: 'sub', render: (r) => <span className="text-muted-foreground">{r.refId || '-'}</span> },
    { key: 'dailyTokens', title: t('ragapi.field.dailyTokens'), mobile: 'hidden' },
    { key: 'dailyRequests', title: t('ragapi.field.dailyRequests'), mobile: 'hidden' },
    { key: 'enabled', title: t('ragapi.field.enabled'), render: (r) => <Badge variant={r.enabled ? 'success' : 'secondary'}>{r.enabled ? t('common.enabled') : t('common.disabled')}</Badge> },
  ]

  return (
    <>
      <div className="flex justify-end">
        <Can perm="ragapi:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragapi.quota.action.add')}
          </Button>
        </Can>
      </div>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragapi-quotas"
        pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
        emptyText={t('ragapi.emptyQuotas')}
        rowActions={(r) => (
          <>
            <Can perm="ragapi:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragapi:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <QuotaFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}

function UsageTab() {
  const { t } = useTranslation()
  const today = new Date().toISOString().slice(0, 10)
  const [start, setStart] = useState('')
  const [end, setEnd] = useState(today)
  const { data, isLoading } = useUsage({ start: start || undefined, end: end || undefined })

  const cards = [
    { label: t('ragapi.usage.requests'), value: data?.sum.requests ?? 0 },
    { label: t('ragapi.usage.promptTokens'), value: data?.sum.promptTokens ?? 0 },
    { label: t('ragapi.usage.completionTokens'), value: data?.sum.completionTokens ?? 0 },
    { label: t('ragapi.usage.totalTokens'), value: data?.sum.totalTokens ?? 0 },
  ]

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <Input type="date" className="w-40" value={start} onChange={(e) => setStart(e.target.value)} aria-label={t('ragapi.usage.start')} />
        <span className="text-muted-foreground">-</span>
        <Input type="date" className="w-40" value={end} onChange={(e) => setEnd(e.target.value)} aria-label={t('ragapi.usage.end')} />
      </div>

      <div className="grid gap-3 sm:grid-cols-2 md:grid-cols-4">
        {cards.map((c) => (
          <div key={c.label} className="rounded-lg border p-4">
            <div className="text-xs text-muted-foreground">{c.label}</div>
            <div className="mt-1 text-2xl font-semibold tabular-nums">{c.value.toLocaleString()}</div>
          </div>
        ))}
      </div>

      <DataTable
        columns={[
          { key: 'day', title: t('ragapi.usage.day'), mobile: 'title' },
          { key: 'source', title: t('ragapi.usage.source'), mobile: 'sub' },
          { key: 'model', title: t('ragapi.usage.model'), mobile: 'hidden' },
          { key: 'requests', title: t('ragapi.usage.requests'), mobile: 'hidden' },
          { key: 'totalTokens', title: t('ragapi.usage.totalTokens'), mobile: 'hidden' },
        ]}
        data={data?.rows ?? []}
        rowKey={(r) => `${r.day}-${r.source}-${r.model}`}
        loading={isLoading}
        pagination={false}
        emptyText={t('ragapi.emptyUsage')}
      />
    </div>
  )
}

function DocsTab() {
  const { t } = useTranslation()
  const base = `${window.location.origin}/api/v1/v1`
  const samples = [
    { title: 'POST /v1/chat/completions', body: `curl ${base}/chat/completions -H "Authorization: Bearer sk-xxx" -H "Content-Type: application/json" -d '{"model":"gpt-4o-mini","messages":[{"role":"user","content":"你好"}],"stream":true}'` },
    { title: 'POST /v1/embeddings', body: `curl ${base}/embeddings -H "Authorization: Bearer sk-xxx" -H "Content-Type: application/json" -d '{"model":"bge-m3","input":"你好"}'` },
    { title: 'POST /v1/rerank', body: `curl ${base}/rerank -H "Authorization: Bearer sk-xxx" -H "Content-Type: application/json" -d '{"model":"bge-reranker-v2-m3","query":"你好","documents":["..."]}'` },
  ]
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">{t('ragapi.docsHint')}</p>
      {samples.map((s) => (
        <div key={s.title} className="space-y-2 rounded-lg border p-4">
          <div className="font-medium">{s.title}</div>
          <pre className="overflow-auto rounded-md bg-muted p-3 text-xs">{s.body}</pre>
        </div>
      ))}
    </div>
  )
}

export default function RagapiPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState('keys')

  return (
    <PageContainer>
      <PageHeader
        title={t('ragapi.menu')}
        description={t('ragapi.description')}
        actions={<KeyRound aria-hidden="true" className="hidden size-5 text-muted-foreground md:block" />}
      />

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="keys">{t('ragapi.tabs.keys')}</TabsTrigger>
          <TabsTrigger value="quotas">{t('ragapi.tabs.quotas')}</TabsTrigger>
          <TabsTrigger value="usage">{t('ragapi.tabs.usage')}</TabsTrigger>
          <TabsTrigger value="docs">{t('ragapi.tabs.docs')}</TabsTrigger>
        </TabsList>
        <TabsContent value="keys">
          <KeysTab />
        </TabsContent>
        <TabsContent value="quotas">
          <QuotasTab />
        </TabsContent>
        <TabsContent value="usage">
          <UsageTab />
        </TabsContent>
        <TabsContent value="docs">
          <DocsTab />
        </TabsContent>
      </Tabs>
    </PageContainer>
  )
}