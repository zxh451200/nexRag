import { useState } from 'react'
import { Check, Download, Pencil, Play, Plus, RotateCcw, Trash2, X, Zap } from 'lucide-react'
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
import { Textarea } from '@/framework/ui/textarea'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/framework/ui/tabs'
import {
  exportBatchJob,
  useAlertEvents,
  useAlertRules,
  useAnalyzeGaps,
  useBatchJobs,
  useDeleteAlertRule,
  useDeleteBatchJob,
  useDeleteEvalCase,
  useDeleteEvalSets,
  useDeleteGaps,
  useDeleteGuardPolicy,
  useDeletePushSubscription,
  useEvalCases,
  useEvalRuns,
  useEvalSets,
  useEvaluateAlert,
  useGaps,
  useGuardCheck,
  useGuardPolicies,
  usePushSubscriptions,
  useTestPushSubscription,
  useRunBatchJob,
  useRunEval,
  useUpdateGap,
  useUsage,
  type AlertEvent,
  type AlertRule,
  type BatchJob,
  type EvalCase,
  type EvalCaseResult,
  type EvalRun,
  type EvalSet,
  type Gap,
  type GuardCheckResult,
  type GuardPolicy,
  type OpsQuery,
  type PushSubscription,
} from './api'
import { AlertRuleDialog, BatchJobDialog, EvalCaseDialog, EvalSetDialog, GapDialog, GuardPolicyDialog, PushSubscriptionDialog } from './ragopsDialogs'
import AutoRagTab from './autoragTab'
import DemoTab from './demoTab'
import GraphTab from './graphTab'
import MaintenanceTab from './maintenanceTab'

function Empty({ text }: { text: string }) {
  return <div className="py-6 text-center text-sm text-muted-foreground">{text}</div>
}

// ---------- 评测 ----------
function CasesDialog({ setId, open, onOpenChange }: { setId: string; open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const { data, isLoading } = useEvalCases(open ? setId : null)
  const remove = useDeleteEvalCase()
  const [caseOpen, setCaseOpen] = useState(false)
  const [editing, setEditing] = useState<EvalCase | null>(null)

  const onDelete = async (c: EvalCase) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync({ setId, id: c.id })
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={t('ragops.eval.casesTitle')}>
      <div className="space-y-3">
        <Can perm="ragops:edit">
          <Button size="sm" onClick={() => { setEditing(null); setCaseOpen(true) }}>
            <Plus aria-hidden="true" />
            {t('ragops.eval.caseAdd')}
          </Button>
        </Can>
        {isLoading ? <Empty text={t('common.loading')} /> : (data?.list?.length ?? 0) === 0 ? <Empty text={t('ragops.eval.emptyCases')} /> : (
          <ul className="space-y-2">
            {data!.list.map((c) => (
              <li key={c.id} className="flex items-start justify-between gap-2 rounded-lg border p-3">
                <div className="min-w-0">
                  <div className="truncate text-sm font-medium">{c.question}</div>
                  <div className="truncate text-xs text-muted-foreground">{c.expected || '-'}</div>
                </div>
                <div className="flex shrink-0 gap-1">
                  <Can perm="ragops:edit">
                    <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => { setEditing(c); setCaseOpen(true) }}>
                      <Pencil aria-hidden="true" />
                    </Button>
                  </Can>
                  <Can perm="ragops:delete">
                    <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(c)}>
                      <Trash2 aria-hidden="true" />
                    </Button>
                  </Can>
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>
      <EvalCaseDialog open={caseOpen} onOpenChange={setCaseOpen} setId={setId} editing={editing} />
    </ResponsiveDialog>
  )
}

function EvalTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<OpsQuery>({})
  const [filters, setFilters] = useState<OpsQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useEvalSets({ ...filters, page, pageSize })
  const remove = useDeleteEvalSets()
  const run = useRunEval()
  const runs = useEvalRuns({ page: 1, pageSize: 10 })
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<EvalSet | null>(null)
  const [casesFor, setCasesFor] = useState('')
  const [detailFor, setDetailFor] = useState<EvalRun | null>(null)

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
      const r = await run.mutateAsync(id)
      toast.success(t('ragops.eval.runDone', { score: r.score.toFixed(2), passed: r.passed, total: r.total }))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const setCols: Column<EvalSet>[] = [
    { key: 'name', title: t('ragops.field.name'), mobile: 'title' },
    { key: 'description', title: t('ragops.field.description'), mobile: 'sub' },
    { key: 'caseCount', title: t('ragops.field.caseCount'), mobile: 'hidden' },
  ]
  const runCols: Column<EvalRun>[] = [
    { key: 'setId', title: t('ragops.eval.setName'), mobile: 'title' },
    { key: 'status', title: t('ragops.field.status'), mobile: 'sub', render: (r) => <Badge variant={r.status === 'success' ? 'success' : r.status === 'failed' ? 'destructive' : 'secondary'}>{r.status}</Badge> },
    { key: 'score', title: t('ragops.eval.score'), render: (r) => <span className="tabular-nums">{r.score.toFixed(2)}</span> },
    { key: 'passed', title: t('ragops.eval.passed'), render: (r) => <span className="tabular-nums">{r.passed}/{r.total}</span> },
    { key: 'faithfulness', title: t('ragops.eval.faithfulness'), mobile: 'hidden', render: (r) => <span className="tabular-nums">{(r.avgFaithfulness ?? 0).toFixed(2)}</span> },
    { key: 'contextRecall', title: t('ragops.eval.contextRecall'), mobile: 'hidden', render: (r) => <span className="tabular-nums">{(r.avgContextRecall ?? 0).toFixed(2)}</span> },
    { key: 'contextPrecision', title: t('ragops.eval.contextPrecision'), mobile: 'hidden', render: (r) => <span className="tabular-nums">{(r.avgContextPrecision ?? 0).toFixed(2)}</span> },
    { key: 'answerRelevancy', title: t('ragops.eval.answerRelevancy'), mobile: 'hidden', render: (r) => <span className="tabular-nums">{(r.avgAnswerRelevancy ?? 0).toFixed(2)}</span> },
  ]

  return (
    <div className="space-y-6">
      <div className="flex justify-end">
        <Can perm="ragops:edit">
          <Button onClick={() => { setEditing(null); setFormOpen(true) }}>
            <Plus aria-hidden="true" />
            {t('ragops.eval.setAdd')}
          </Button>
        </Can>
      </div>
      <FilterBar onSearch={() => { setFilters(draft); setPage(1); setSelected([]) }} onReset={() => { setDraft({}); setFilters({}); setPage(1); setSelected([]) }}>
        <Input className="md:w-56" value={draft.keyword ?? ''} onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))} placeholder={t('ragops.searchPlaceholder')} aria-label={t('common.keyword')} />
      </FilterBar>
      <DataTable
        columns={setCols}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragops-eval-sets"
        pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
        selection={{ selected, onChange: setSelected }}
        batchActions={(ids) => (
          <Can perm="ragops:delete">
            <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
              <Trash2 aria-hidden="true" />
              {t('common.delete')}
            </Button>
          </Can>
        )}
        emptyText={t('ragops.eval.emptySets')}
        rowActions={(r) => (
          <>
            <Button variant="ghost" size="sm" onClick={() => setCasesFor(r.id)}>
              {t('ragops.eval.manageCases')}
            </Button>
            <Can perm="ragops:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragops.eval.run')} onClick={() => onRun(r.id)}>
                <Play aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => { setEditing(r); setFormOpen(true) }}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragops:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <div>
        <div className="mb-2 text-sm font-medium">{t('ragops.eval.runsTitle')}</div>
        <DataTable columns={runCols} data={runs.data?.list ?? []} rowKey="id" loading={runs.isLoading} pagination={false} emptyText={t('ragops.eval.emptyRuns')} rowActions={(r) => (<Button variant="ghost" size="sm" onClick={() => setDetailFor(r)}>{t('ragops.eval.detail')}</Button>)} />
      </div>

      <EvalSetDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
      <CasesDialog setId={casesFor} open={!!casesFor} onOpenChange={(o) => { if (!o) setCasesFor('') }} />
      <EvalRunDetailDialog run={detailFor} onOpenChange={(o) => { if (!o) setDetailFor(null) }} />
    </div>
  )
}

function MetricBox({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg border p-3">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className="mt-1 text-lg font-semibold tabular-nums">{value}</div>
    </div>
  )
}

function EvalRunDetailDialog({ run, onOpenChange }: { run: EvalRun | null; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const cases: EvalCaseResult[] = run && Array.isArray(run.detail) ? run.detail : []
  const cols: Column<EvalCaseResult>[] = [
    { key: 'question', title: t('ragops.field.question'), mobile: 'title' },
    { key: 'result', title: t('ragops.eval.result'), mobile: 'sub', render: (r) => (<Badge variant={r.passed ? 'success' : 'secondary'}>{r.passed ? t('ragops.eval.pass') : t('ragops.eval.fail')}</Badge>) },
    { key: 'answer', title: t('ragops.eval.answer'), mobile: 'hidden', render: (r) => (<span className="line-clamp-3 break-all text-xs">{r.answer || r.error || '-'}</span>) },
    { key: 'similarity', title: t('ragops.eval.similarity'), mobile: 'hidden', render: (r) => (<span className="tabular-nums">{(r.similarity ?? 0).toFixed(2)}</span>) },
    { key: 'faithfulness', title: t('ragops.eval.faithfulness'), mobile: 'hidden', render: (r) => (<span className="tabular-nums">{(r.faithfulness ?? 0).toFixed(2)}</span>) },
    { key: 'contextRecall', title: t('ragops.eval.contextRecall'), mobile: 'hidden', render: (r) => (<span className="tabular-nums">{(r.contextRecall ?? 0).toFixed(2)}</span>) },
  ]
  return (
    <ResponsiveDialog open={!!run} onOpenChange={onOpenChange} title={t('ragops.eval.detailTitle')}>
      {run ? (
        <div className="space-y-4">
          <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
            <MetricBox label={t('ragops.eval.score')} value={run.score.toFixed(2)} />
            <MetricBox label={t('ragops.eval.passed')} value={run.passed + '/' + run.total} />
            <MetricBox label={t('ragops.eval.faithfulness')} value={(run.avgFaithfulness ?? 0).toFixed(2)} />
            <MetricBox label={t('ragops.eval.contextPrecision')} value={(run.avgContextPrecision ?? 0).toFixed(2)} />
          </div>
          <DataTable columns={cols} data={cases} rowKey="caseId" pagination={false} emptyText={t('ragops.eval.emptyRuns')} />
        </div>
      ) : null}
    </ResponsiveDialog>
  )
}

// ---------- 用量 ----------
function UsageTab() {
  const { t } = useTranslation()
  const today = new Date().toISOString().slice(0, 10)
  const [start, setStart] = useState('')
  const [end, setEnd] = useState(today)
  const { data, isLoading } = useUsage({ start: start || undefined, end: end || undefined })
  const cards = [
    { label: t('ragops.usage.requests'), value: data?.summary.requests ?? 0 },
    { label: t('ragops.usage.promptTokens'), value: data?.summary.promptTokens ?? 0 },
    { label: t('ragops.usage.completionTokens'), value: data?.summary.completionTokens ?? 0 },
    { label: t('ragops.usage.totalTokens'), value: data?.summary.totalTokens ?? 0 },
  ]
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <Input type="date" className="w-40" value={start} onChange={(e) => setStart(e.target.value)} aria-label={t('ragops.usage.start')} />
        <span className="text-muted-foreground">-</span>
        <Input type="date" className="w-40" value={end} onChange={(e) => setEnd(e.target.value)} aria-label={t('ragops.usage.end')} />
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
          { key: 'day', title: t('ragops.usage.day'), mobile: 'title' },
          { key: 'source', title: t('ragops.usage.source'), mobile: 'sub' },
          { key: 'model', title: t('ragops.usage.model'), mobile: 'hidden' },
          { key: 'requests', title: t('ragops.usage.requests'), mobile: 'hidden' },
          { key: 'totalTokens', title: t('ragops.usage.totalTokens'), mobile: 'hidden' },
        ]}
        data={data?.rows ?? []}
        rowKey={(r) => `${r.day}-${r.source}-${r.model}`}
        loading={isLoading}
        pagination={false}
        emptyText={t('ragops.emptyUsage')}
      />
    </div>
  )
}

// ---------- 告警 ----------
function AlertTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const rules = useAlertRules({ page: 1, pageSize: 100 })
  const events = useAlertEvents({ page: 1, pageSize: 20 })
  const remove = useDeleteAlertRule()
  const evaluate = useEvaluateAlert()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<AlertRule | null>(null)

  const onDelete = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onEvaluate = async (id: string) => {
    try {
      const res = await evaluate.mutateAsync(id)
      if (res.fired) toast.warning(res.message || t('ragops.alert.ok'))
      else toast.success(res.message || t('ragops.alert.ok'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const ruleCols: Column<AlertRule>[] = [
    { key: 'name', title: t('ragops.field.name'), mobile: 'title' },
    { key: 'metric', title: t('ragops.field.metric'), mobile: 'sub' },
    { key: 'threshold', title: t('ragops.field.threshold'), mobile: 'hidden' },
    { key: 'level', title: t('ragops.field.level'), render: (r) => <Badge variant={r.level === 'critical' ? 'destructive' : r.level === 'warning' ? 'warning' : 'secondary'}>{r.level}</Badge> },
    { key: 'enabled', title: t('ragops.field.enabled'), mobile: 'hidden', render: (r) => <Badge variant={r.enabled ? 'success' : 'secondary'}>{r.enabled ? t('common.enabled') : t('common.disabled')}</Badge> },
  ]
  const eventCols: Column<AlertEvent>[] = [
    { key: 'message', title: t('ragops.alert.message'), mobile: 'title' },
    { key: 'level', title: t('ragops.field.level'), mobile: 'sub' },
    { key: 'value', title: t('ragops.alert.value'), mobile: 'hidden' },
    { key: 'status', title: t('ragops.field.status'), mobile: 'hidden' },
  ]

  return (
    <div className="space-y-6">
      <div className="flex justify-end">
        <Can perm="ragops:edit">
          <Button onClick={() => { setEditing(null); setFormOpen(true) }}>
            <Plus aria-hidden="true" />
            {t('ragops.alert.add')}
          </Button>
        </Can>
      </div>
      <DataTable
        columns={ruleCols}
        data={rules.data?.list ?? []}
        rowKey="id"
        loading={rules.isLoading}
        pagination={false}
        emptyText={t('ragops.alert.emptyRules')}
        rowActions={(r) => (
          <>
            <Can perm="ragops:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragops.alert.evaluate')} onClick={() => onEvaluate(r.id)}>
                <Zap aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => { setEditing(r); setFormOpen(true) }}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragops:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />
      <div>
        <div className="mb-2 text-sm font-medium">{t('ragops.alert.eventsTitle')}</div>
        <DataTable columns={eventCols} data={events.data?.list ?? []} rowKey="id" loading={events.isLoading} pagination={false} emptyText={t('ragops.alert.emptyEvents')} />
      </div>
      <AlertRuleDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </div>
  )
}

// ---------- 知识缺口 ----------
function GapTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useGaps({ page, pageSize })
  const analyze = useAnalyzeGaps()
  const update = useUpdateGap()
  const remove = useDeleteGaps()
  const [formOpen, setFormOpen] = useState(false)

  const onAnalyze = async () => {
    try {
      const res = await analyze.mutateAsync()
      toast.success(t('ragops.gap.analyzeDone', { scanned: res.scanned, created: res.created }))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onStatus = async (id: string, status: string) => {
    try {
      await update.mutateAsync({ id, status })
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onDelete = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync([id])
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onClean = async () => {
    const ids = (data?.list ?? []).filter((g) => g.status !== 'open').map((g) => g.id)
    if (ids.length === 0) {
      toast.error(t('ragops.gap.cleanNone'))
      return
    }
    if (!(await confirm({ destructive: true, description: t('ragops.gap.cleanConfirm', { n: ids.length }) }))) return
    try {
      await remove.mutateAsync(ids)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const statusText = (s: string) =>
    s === 'open' ? t('ragops.gap.open') : s === 'resolved' ? t('ragops.gap.resolved') : s === 'ignored' ? t('ragops.gap.ignored') : s

  const cols: Column<Gap>[] = [
    { key: 'question', title: t('ragops.field.question'), mobile: 'title' },
    { key: 'cluster', title: t('ragops.field.cluster'), mobile: 'sub' },
    { key: 'hits', title: t('ragops.gap.hits'), mobile: 'hidden' },
    { key: 'topScore', title: t('ragops.gap.topScore'), mobile: 'hidden', render: (r) => <span className="tabular-nums">{r.topScore.toFixed(3)}</span> },
    {
      key: 'status',
      title: t('ragops.field.status'),
      mobile: 'hidden',
      render: (r) => (
        <Badge variant={r.status === 'open' ? 'secondary' : r.status === 'resolved' ? 'success' : 'outline'}>{statusText(r.status)}</Badge>
      ),
    },
  ]

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap justify-end gap-2">
        <Can perm="ragops:edit">
          <Button variant="outline" onClick={onAnalyze} disabled={analyze.isPending}>
            {t('ragops.gap.analyze')}
          </Button>
          <Button onClick={() => setFormOpen(true)}>
            <Plus aria-hidden="true" />
            {t('ragops.gap.add')}
          </Button>
        </Can>
        <Can perm="ragops:delete">
          <Button variant="outline" onClick={onClean} disabled={remove.isPending}>
            {t('ragops.gap.clean')}
          </Button>
        </Can>
      </div>
      <DataTable
        columns={cols}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
        emptyText={t('ragops.gap.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragops:edit">
              <Button variant="ghost" size="icon" disabled={r.status !== 'open'} aria-label={t('ragops.gap.resolve')} onClick={() => onStatus(r.id, 'resolved')}>
                <Check aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon" disabled={r.status !== 'open'} aria-label={t('ragops.gap.ignore')} onClick={() => onStatus(r.id, 'ignored')}>
                <X aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon" disabled={r.status === 'open'} aria-label={t('ragops.gap.reopen')} onClick={() => onStatus(r.id, 'open')}>
                <RotateCcw aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragops:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />
      <GapDialog open={formOpen} onOpenChange={setFormOpen} />
    </div>
  )
}
// ---------- 批量问答 ----------
function BatchTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useBatchJobs({ page, pageSize })
  const run = useRunBatchJob()
  const remove = useDeleteBatchJob()
  const [formOpen, setFormOpen] = useState(false)

  const onRun = async (id: string) => {
    try {
      await run.mutateAsync(id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onExport = async (id: string) => {
    try {
      const blob = await exportBatchJob(id)
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `batch-${id}.xlsx`
      a.click()
      URL.revokeObjectURL(url)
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

  const cols: Column<BatchJob>[] = [
    { key: 'name', title: t('ragops.field.name'), mobile: 'title' },
    { key: 'status', title: t('ragops.field.status'), mobile: 'sub', render: (r) => <Badge variant={r.status === 'success' ? 'success' : r.status === 'failed' ? 'destructive' : 'secondary'}>{r.status}</Badge> },
    { key: 'total', title: t('ragops.batch.total'), mobile: 'hidden' },
    { key: 'done', title: t('ragops.batch.done'), mobile: 'hidden' },
    { key: 'appId', title: t('ragops.batch.appCol'), mobile: 'hidden', render: (r) => <span className="font-mono text-xs">{r.appId || '-'}</span> },
  ]

  return (
    <div className="space-y-4">
      <div className="flex justify-end">
        <Can perm="ragops:edit">
          <Button onClick={() => setFormOpen(true)}>
            <Plus aria-hidden="true" />
            {t('ragops.batch.add')}
          </Button>
        </Can>
      </div>
      <DataTable
        columns={cols}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
        emptyText={t('ragops.batch.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragops:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragops.batch.run')} onClick={() => onRun(r.id)}>
                <Play aria-hidden="true" />
              </Button>
            </Can>
            <Button variant="ghost" size="icon" aria-label={t('ragops.batch.export')} onClick={() => onExport(r.id)}>
              <Download aria-hidden="true" />
            </Button>
            <Can perm="ragops:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />
      <BatchJobDialog open={formOpen} onOpenChange={setFormOpen} />
    </div>
  )
}

// ---------- 护栏 ----------
function GuardTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const policies = useGuardPolicies({ page: 1, pageSize: 100 })
  const remove = useDeleteGuardPolicy()
  const check = useGuardCheck()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<GuardPolicy | null>(null)
  const [text, setText] = useState('')
  const [result, setResult] = useState<GuardCheckResult | null>(null)

  const onDelete = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onCheck = async () => {
    if (!text.trim()) return
    try {
      const res = await check.mutateAsync({ text })
      setResult(res)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const cols: Column<GuardPolicy>[] = [
    { key: 'name', title: t('ragops.field.name'), mobile: 'title' },
    { key: 'sensitiveWords', title: t('ragops.field.sensitiveWords'), mobile: 'sub', render: (r) => <span className="line-clamp-1">{r.sensitiveWords || '-'}</span> },
    { key: 'maskPii', title: t('ragops.field.maskPii'), mobile: 'hidden', render: (r) => <Badge variant={r.maskPii ? 'success' : 'secondary'}>{r.maskPii ? t('common.yes') : t('common.no')}</Badge> },
    { key: 'enabled', title: t('ragops.field.enabled'), mobile: 'hidden', render: (r) => <Badge variant={r.enabled ? 'success' : 'secondary'}>{r.enabled ? t('common.enabled') : t('common.disabled')}</Badge> },
  ]

  return (
    <div className="space-y-6">
      <div className="flex justify-end">
        <Can perm="ragops:edit">
          <Button onClick={() => { setEditing(null); setFormOpen(true) }}>
            <Plus aria-hidden="true" />
            {t('ragops.guard.add')}
          </Button>
        </Can>
      </div>
      <DataTable
        columns={cols}
        data={policies.data?.list ?? []}
        rowKey="id"
        loading={policies.isLoading}
        pagination={false}
        emptyText={t('ragops.guard.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragops:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => { setEditing(r); setFormOpen(true) }}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragops:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <div className="space-y-3 rounded-lg border p-4">
        <div className="text-sm font-medium">{t('ragops.guard.checkTitle')}</div>
        <Textarea rows={3} value={text} onChange={(e) => setText(e.target.value)} placeholder={t('ragops.guard.checkPlaceholder')} />
        <Button onClick={onCheck} disabled={check.isPending}>
          {t('ragops.guard.check')}
        </Button>
        {result ? (
          <div className="space-y-2 rounded-md bg-muted p-3 text-sm">
            <div>
              {t('ragops.guard.banned')}: <Badge variant={result.banned ? 'destructive' : 'success'}>{result.banned ? t('common.yes') : t('common.no')}</Badge>
            </div>
            <div>{t('ragops.guard.matched')}: {result.matched.length ? result.matched.join('、') : '-'}</div>
            <div>{t('ragops.guard.injection')}: {result.injection ? t('common.yes') : t('common.no')}</div>
            <div>
              {t('ragops.guard.masked')}:
              <pre className="mt-1 whitespace-pre-wrap break-all">{result.masked}</pre>
            </div>
          </div>
        ) : null}
      </div>

      <GuardPolicyDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </div>
  )
}

function PushTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const subs = usePushSubscriptions({ page: 1, pageSize: 100 })
  const remove = useDeletePushSubscription()
  const test = useTestPushSubscription()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<PushSubscription | null>(null)

  const onDelete = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onTest = async (id: string) => {
    try {
      const res = await test.mutateAsync(id)
      if (res.delivered) toast.success(t('ragops.push.testSuccess'))
      else toast.info(res.note || t('ragops.push.testFailed'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const cols: Column<PushSubscription>[] = [
    { key: 'name', title: t('ragops.field.name'), mobile: 'title' },
    { key: 'channel', title: t('ragops.field.channel'), mobile: 'sub', render: (r) => <Badge variant="outline">{t(`ragops.push.channel.${r.channel}`, { defaultValue: r.channel })}</Badge> },
    { key: 'target', title: t('ragops.field.target'), mobile: 'hidden', render: (r) => <span className="line-clamp-1 break-all">{r.target}</span> },
    { key: 'event', title: t('ragops.field.event'), mobile: 'hidden', render: (r) => t(`ragops.push.event.${r.event}`, { defaultValue: r.event }) },
    { key: 'enabled', title: t('ragops.field.enabled'), mobile: 'hidden', render: (r) => <Badge variant={r.enabled ? 'success' : 'secondary'}>{r.enabled ? t('common.enabled') : t('common.disabled')}</Badge> },
  ]

  return (
    <div className="space-y-6">
      <div className="flex justify-end">
        <Can perm="ragops:edit">
          <Button onClick={() => { setEditing(null); setFormOpen(true) }}>
            <Plus aria-hidden="true" />
            {t('ragops.push.add')}
          </Button>
        </Can>
      </div>
      <DataTable
        columns={cols}
        data={subs.data?.list ?? []}
        rowKey="id"
        loading={subs.isLoading}
        pagination={false}
        emptyText={t('ragops.push.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragops:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragops.push.test')} disabled={test.isPending} onClick={() => void onTest(r.id)}>
                <Play aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragops:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => { setEditing(r); setFormOpen(true) }}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragops:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => void onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />
      <PushSubscriptionDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </div>
  )
}
export default function RagopsPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState('eval')

  return (
    <PageContainer>
      <PageHeader title={t('ragops.menu')} description={t('ragops.description')} />

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="eval">{t('ragops.tabs.eval')}</TabsTrigger>
          <TabsTrigger value="usage">{t('ragops.tabs.usage')}</TabsTrigger>
          <TabsTrigger value="alert">{t('ragops.tabs.alert')}</TabsTrigger>
          <TabsTrigger value="gap">{t('ragops.tabs.gap')}</TabsTrigger>
          <TabsTrigger value="batch">{t('ragops.tabs.batch')}</TabsTrigger>
          <TabsTrigger value="guard">{t('ragops.tabs.guard')}</TabsTrigger>
          <TabsTrigger value="autorag">{t('ragops.tabs.autorag')}</TabsTrigger>
          <TabsTrigger value="graph">{t('ragops.tabs.graph')}</TabsTrigger>
          <TabsTrigger value="demo">{t('ragops.demo.title')}</TabsTrigger>
          <TabsTrigger value="maintenance">{t('ragops.tabs.maintenance')}</TabsTrigger>
        </TabsList>
        <TabsContent value="eval"><EvalTab /></TabsContent>
        <TabsContent value="usage"><UsageTab /></TabsContent>
        <TabsContent value="alert"><AlertTab /></TabsContent>
        <TabsContent value="gap"><GapTab /></TabsContent>
        <TabsContent value="batch"><BatchTab /></TabsContent>
        <TabsContent value="guard"><GuardTab /></TabsContent>
        <TabsContent value="autorag"><AutoRagTab /></TabsContent>
        <TabsContent value="graph"><GraphTab /></TabsContent>
        <TabsContent value="demo"><DemoTab /></TabsContent>
        <TabsContent value="maintenance"><MaintenanceTab /></TabsContent>
              <TabsContent value="push"><PushTab /></TabsContent>
      </Tabs>
    </PageContainer>
  )
}
