import { useEffect, useState, type ReactNode } from 'react'
import { Copy, Database, RefreshCw, RotateCcw, ShieldCheck, Trash2, Wrench } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Checkbox } from '@/framework/ui/checkbox'
import { Input } from '@/framework/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useKbList } from '@/pages/ragkb/api'
import {
  useBackup,
  useBackups,
  useClearCache,
  useCryptoStatus,
  useCryptoSelfTest,
  useMaintenanceStatus,
  useReindex,
  useReindexJob,
  useRestore,
  useStartReindexJob,
  type BackupResult,
  type CryptoCheck,
  type CryptoSelfTestResult,
  type MaintenanceBackup,
  type MaintenanceStatus,
  type ReindexResult,
  type RestoreResult,
} from './api'

const CLEAR_SCOPES = ['all', 'channel-token', 'selfheal']

function fmtSize(n: number): string {
  if (n >= 1048576) return (n / 1048576).toFixed(1) + ' MB'
  if (n >= 1024) return Math.round(n / 1024) + ' KB'
  return String(n) + ' B'
}

function Empty({ text }: { text: string }) {
  return <div className="py-6 text-center text-sm text-muted-foreground">{text}</div>
}

function InfoCell({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="rounded-lg border p-3">
      <div className="mb-1 text-xs font-medium text-muted-foreground">{label}</div>
      <div className="text-sm">{children}</div>
    </div>
  )
}

function StatusCard({ data, loading, onRefresh }: { data?: MaintenanceStatus; loading: boolean; onRefresh: () => void }) {
  const { t } = useTranslation()
  if (loading) return <Empty text={t('common.loading')} />
  if (!data) return <Empty text={t('ragops.maintenance.noData')} />
  const os = data.objectStore
  const tables = data.tables ?? []
  const backups = data.backups ?? []
  const location = os?.localDir || os?.bucket || os?.endpoint || ''
  return (
    <div className="rounded-lg border p-4">
      <div className="mb-3 flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{t('ragops.maintenance.statusTitle')}</h3>
        <Button variant="ghost" size="sm" onClick={onRefresh}>
          <RefreshCw aria-hidden="true" />
          {t('common.refresh')}
        </Button>
      </div>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <InfoCell label={t('ragops.maintenance.objStore')}>
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant="outline">{os?.kind || '-'}</Badge>
            <Badge variant={os?.enabled ? 'success' : 'secondary'}>
              {os?.enabled ? t('common.yes') : t('common.no')}
            </Badge>
            {os?.enabled ? (
              <Badge variant={os?.writable ? 'success' : 'secondary'}>
                {os?.writable ? t('ragops.maintenance.writable') : t('ragops.maintenance.readonly')}
              </Badge>
            ) : null}
          </div>
          {location ? <div className="mt-1 break-all text-xs text-muted-foreground">{location}</div> : null}
        </InfoCell>
        <InfoCell label={t('ragops.maintenance.cache')}>
          <Badge variant="outline">{data.cache?.driver || '-'}</Badge>
        </InfoCell>
        <InfoCell label={t('ragops.maintenance.migrations')}>
          <div className="tabular-nums">{String(data.migration?.maxNo ?? 0) + ' / ' + String(data.migration?.total ?? 0)}</div>
          {data.migration?.maxVersion ? <div className="mt-0.5 break-all text-xs text-muted-foreground">{data.migration.maxVersion}</div> : null}
        </InfoCell>
      </div>
      <div className="mt-4">
        <div className="mb-1.5 text-xs font-medium text-muted-foreground">{t('ragops.maintenance.tableRows')}</div>
        {tables.length === 0 ? <span className="text-sm text-muted-foreground">{t('ragops.maintenance.noData')}</span> : (
          <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
            {tables.map((tc) => (
              <span key={tc.table} className="tabular-nums">{tc.table + ': ' + String(tc.count)}</span>
            ))}
          </div>
        )}
      </div>
      <div className="mt-4">
        <div className="mb-1.5 text-xs font-medium text-muted-foreground">{t('ragops.maintenance.recentBackups')}</div>
        {backups.length === 0 ? <span className="text-sm text-muted-foreground">{t('ragops.maintenance.noBackups')}</span> : (
          <ul className="space-y-1 text-sm">
            {backups.slice(0, 5).map((b) => (
              <li key={b.key} className="flex items-center justify-between gap-2">
                <span className="truncate">{b.name || b.key}</span>
                <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{fmtSize(b.size)}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}

function ClearCacheDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const clear = useClearCache()
  const [scope, setScope] = useState('all')

  useEffect(() => {
    if (open) setScope('all')
  }, [open])

  const ok = async () => {
    try {
      const res = await clear.mutateAsync(scope)
      toast.success(t('ragops.maintenance.clearDone', { count: res.cleared }))
      onOpenChange(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={t('ragops.maintenance.clearTitle')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button type="button" onClick={() => void ok()} disabled={clear.isPending}>{t('common.confirm')}</Button>
        </>
      }>
      <div className="space-y-3">
        <p className="text-sm text-muted-foreground">{t('ragops.maintenance.clearHint')}</p>
        <label className="block space-y-1.5">
          <span className="text-sm font-medium">{t('ragops.maintenance.scopeLabel')}</span>
          <Select value={scope} onValueChange={setScope}>
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent>
              {CLEAR_SCOPES.map((s) => (
                <SelectItem key={s} value={s}>{t('ragops.maintenance.scope.' + s)}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        </label>
      </div>
    </ResponsiveDialog>
  )
}

function ReindexDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const reindex = useReindex()
  const startJob = useStartReindexJob()
  const kbs = useKbList({ page: 1, pageSize: 200 })
  const [kbId, setKbId] = useState('')
  const [docIds, setDocIds] = useState('')
  const [result, setResult] = useState<ReindexResult | null>(null)
  const [asyncRun, setAsyncRun] = useState(true)
  const [jobId, setJobId] = useState<string | null>(null)
  const job = useReindexJob(jobId)

  useEffect(() => {
    if (open) {
      setDocIds('')
      setResult(null)
      setAsyncRun(true)
      setJobId(null)
      setKbId(kbs.data?.list?.[0]?.id ?? '')
    }
  }, [open, kbs.data])

  const jobData = job.data
  useEffect(() => {
    if (!jobData) return
    if (jobData.status === 'done') toast.success(t('ragops.maintenance.jobDone', { ok: jobData.ok, failed: jobData.failed, skipped: jobData.skipped }))
    if (jobData.status === 'failed') toast.error(jobData.error || t('ragops.maintenance.jobFailed'))
  }, [jobData, t])

  const ok = async () => {
    if (!kbId) {
      toast.error(t('ragops.maintenance.reindexRequired'))
      return
    }
    if (!(await confirm({ description: t('ragops.maintenance.reindexConfirm') }))) return
    const ids = docIds.split(',').map((x) => x.trim()).filter(Boolean)
    const payload = ids.length > 0 ? { kbId, documentIds: ids } : { kbId }
    try {
      if (asyncRun) {
        const started = await startJob.mutateAsync(payload)
        setJobId(started.id)
        setResult(null)
        toast.success(t('ragops.maintenance.jobStarted'))
        return
      }
      const res = await reindex.mutateAsync(payload)
      setResult(res)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const failItems = (result?.items ?? []).filter((x) => x.status !== 'ok')
  const jobPct = jobData && jobData.total > 0 ? Math.min(100, Math.round((jobData.done / jobData.total) * 100)) : 0

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={t('ragops.maintenance.reindexTitle')} size="lg"
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t('common.close')}</Button>
          <Button type="button" onClick={() => void ok()} disabled={reindex.isPending || startJob.isPending}>{t('ragops.maintenance.reindex')}</Button>
        </>
      }>
      <div className="space-y-3">
        <label className="block space-y-1.5">
          <span className="text-sm font-medium">{t('ragops.maintenance.kb')}</span>
          <Select value={kbId} onValueChange={setKbId}>
            <SelectTrigger><SelectValue placeholder={t('common.pleaseSelect')} /></SelectTrigger>
            <SelectContent>
              {(kbs.data?.list ?? []).map((k) => (
                <SelectItem key={k.id} value={k.id}>{k.name}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        </label>
        <label className="block space-y-1.5">
          <span className="text-sm font-medium">{t('ragops.maintenance.docIds')}</span>
          <Input value={docIds} onChange={(e) => setDocIds(e.target.value)} placeholder="1895...,1895..." />
        </label>
        <p className="text-xs text-muted-foreground">{t('ragops.maintenance.docIdsHint')}</p>
        <label className="flex items-start gap-2 rounded-lg border p-3">
          <Checkbox checked={asyncRun} onCheckedChange={(v) => setAsyncRun(v === true)} aria-label={t('ragops.maintenance.async')} />
          <span className="space-y-1">
            <span className="block text-sm font-medium">{t('ragops.maintenance.async')}</span>
            <span className="block text-xs text-muted-foreground">{t('ragops.maintenance.asyncHint')}</span>
          </span>
        </label>
        {jobData ? (
          <div className="space-y-2 rounded-lg border p-3">
            <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
              <span className="font-medium">{t('ragops.maintenance.jobTitle')}</span>
              <span className="tabular-nums text-muted-foreground">
                {jobData.done} / {jobData.total} ({jobPct}%)
              </span>
            </div>
            <div className="h-2 w-full overflow-hidden rounded-full bg-muted" role="progressbar" aria-valuemin={0} aria-valuemax={jobData.total} aria-valuenow={jobData.done}>
              <div className="h-full bg-primary transition-all" style={{ width: jobPct + '%' }} />
            </div>
            <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
              <span>{t('ragops.maintenance.ok') + ': ' + jobData.ok}</span>
              <span>{t('ragops.maintenance.failed') + ': ' + jobData.failed}</span>
              <span>{t('ragops.maintenance.skipped') + ': ' + jobData.skipped}</span>
              <span>{t('ragops.maintenance.jobStatus') + ': ' + jobData.status}</span>
            </div>
            {jobData.error ? <div className="break-all text-xs text-destructive">{jobData.error}</div> : null}
          </div>
        ) : null}
        {result ? (
          <div className="space-y-2 rounded-lg border p-3">
            <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
              <span>{t('ragops.maintenance.total') + ': ' + String(result.total)}</span>
              <span>{t('ragops.maintenance.ok') + ': ' + String(result.ok)}</span>
              <span>{t('ragops.maintenance.failed') + ': ' + String(result.failed)}</span>
              <span>{t('ragops.maintenance.skipped') + ': ' + String(result.skipped)}</span>
            </div>
            {failItems.length > 0 ? (
              <ul className="space-y-1 text-xs text-muted-foreground">
                {failItems.map((it) => (
                  <li key={it.documentId}>{it.documentId + ' - ' + (it.error || it.status)}</li>
                ))}
              </ul>
            ) : null}
          </div>
        ) : null}
      </div>
    </ResponsiveDialog>
  )
}

function RestoreDialog({ backup, open, onOpenChange }: { backup: MaintenanceBackup | null; open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const restore = useRestore()
  const [confirmed, setConfirmed] = useState(false)
  const [preview, setPreview] = useState<RestoreResult | null>(null)
  const [selected, setSelected] = useState<string[]>([])

  useEffect(() => {
    if (open) {
      setConfirmed(false)
      setPreview(null)
      setSelected([])
    }
  }, [open])

  const key = backup?.key ?? ''
  const tableNames = Object.entries(preview?.tables ?? {})
  const allSelected = tableNames.length > 0 && selected.length === tableNames.length
  const toggleTable = (name: string) => setSelected((cur) => (cur.includes(name) ? cur.filter((x) => x !== name) : [...cur, name]))
  const toggleAllTables = () => setSelected(allSelected ? [] : tableNames.map(([n]) => n))

  const preflight = async () => {
    try {
      const res = await restore.mutateAsync({ key, dryRun: true, confirm: false })
      setPreview(res)
      setSelected(Object.keys(res.tables ?? {}))
      toast.success(t('ragops.maintenance.preflightDone'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const doRestore = async () => {
    try {
      const res = await restore.mutateAsync({ key, dryRun: false, confirm: true, tables: allSelected ? undefined : selected })
      setPreview(res)
      toast.success(t('ragops.maintenance.restoreDone'))
      onOpenChange(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const previewTables = Object.entries(preview?.tables ?? {})

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={t('ragops.maintenance.restoreTitle')} size="lg"
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button type="button" variant="outline" onClick={() => void preflight()} disabled={restore.isPending}>{t('ragops.maintenance.preflight')}</Button>
          <Button type="button" variant="destructive" onClick={() => void doRestore()} disabled={restore.isPending || !confirmed || (preview !== null && tableNames.length > 0 && selected.length === 0)}>{t('ragops.maintenance.restore')}</Button>
        </>
      }>
      <div className="space-y-3">
        <p className="text-sm text-muted-foreground">{t('ragops.maintenance.restoreHint')}</p>
        <div className="rounded-lg border p-3 text-sm">
          <div className="text-xs text-muted-foreground">{t('ragops.maintenance.backupKey')}</div>
          <div className="break-all">{backup?.name || key || '-'}</div>
        </div>
        {preview ? (
          <div className="space-y-2 rounded-lg border p-3">
            <div className="text-xs font-medium text-muted-foreground">{t('ragops.maintenance.preflightResult')}</div>
            {previewTables.length === 0 ? <span className="text-sm text-muted-foreground">{t('ragops.maintenance.noData')}</span> : (
              <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
                {previewTables.map(([name, rows]) => (
                  <span key={name} className="tabular-nums">{name + ': ' + String(rows)}</span>
                ))}
              </div>
            )}
            {typeof preview.restored === 'number' ? (
              <div className="text-xs text-muted-foreground">{t('ragops.maintenance.restored') + ': ' + String(preview.restored)}</div>
            ) : null}
            {(preview.unknownTables?.length ?? 0) > 0 ? (
              <div className="text-xs text-muted-foreground">{t('ragops.maintenance.unknownTables') + ': ' + preview.unknownTables.join(', ')}</div>
            ) : null}
            {(preview.missingTables?.length ?? 0) > 0 ? (
              <div className="text-xs text-muted-foreground">{t('ragops.maintenance.missingTables') + ': ' + preview.missingTables.join(', ')}</div>
            ) : null}
          </div>
        ) : null}
        {preview && tableNames.length > 0 ? (
          <div className="space-y-2 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-medium text-muted-foreground">{t('ragops.maintenance.selectTables')}</span>
              <Button type="button" size="sm" variant="ghost" onClick={toggleAllTables}>
                {allSelected ? t('ragops.maintenance.clearAll') : t('ragops.maintenance.selectAll')}
              </Button>
            </div>
            <div className="grid grid-cols-1 gap-1 sm:grid-cols-2">
              {tableNames.map(([name, rows]) => (
                <label key={name} className="flex items-center gap-2 text-sm">
                  <Checkbox checked={selected.includes(name)} onCheckedChange={() => toggleTable(name)} aria-label={name} />
                  <span className="tabular-nums">{name + ': ' + String(rows)}</span>
                </label>
              ))}
            </div>
          </div>
        ) : null}
        <label className="flex items-center gap-2">
          <Checkbox checked={confirmed} onCheckedChange={(v) => setConfirmed(v === true)} aria-label={t('ragops.maintenance.confirmRestore')} />
          <span className="text-sm">{t('ragops.maintenance.confirmRestore')}</span>
        </label>
      </div>
    </ResponsiveDialog>
  )
}

function CryptoCheckRow({ label, check, extra }: { label: string; check: CryptoCheck; extra?: string }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border p-2 text-sm">
      <span className="font-medium">{label}</span>
      <span className="flex items-center gap-2">
        {extra ? <span className="truncate text-xs text-muted-foreground">{extra}</span> : null}
        <Badge variant={check.ok ? 'success' : 'destructive'}>{check.ok ? t('ragops.crypto.pass') : t('ragops.crypto.fail')}</Badge>
      </span>
    </div>
  )
}

function CryptoCard() {
  const { t } = useTranslation()
  const status = useCryptoStatus()
  const selftest = useCryptoSelfTest()
  const [result, setResult] = useState<CryptoSelfTestResult | null>(null)

  const run = async () => {
    try {
      const res = await selftest.mutateAsync()
      setResult(res)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const copyPublicKey = async () => {
    const text = status.data?.sm2PublicKey ?? ''
    if (!text) return
    try {
      await navigator.clipboard.writeText(text)
      toast.success(t('ragops.crypto.copied'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const s = status.data
  const pub = s?.sm2PublicKey ?? ''

  return (
    <div className="rounded-lg border p-4">
      <div className="mb-3 flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{t('ragops.crypto.title')}</h3>
        <Can perm="ragops:edit">
          <Button size="sm" variant="outline" onClick={() => void run()} disabled={selftest.isPending}>
            <ShieldCheck aria-hidden="true" />
            {t('ragops.crypto.selftest')}
          </Button>
        </Can>
      </div>
      {status.isLoading ? <Empty text={t('common.loading')} /> : !s ? <Empty text={t('ragops.maintenance.noData')} /> : (
        <div className="space-y-3">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <InfoCell label={t('ragops.crypto.cipher')}>
              <Badge variant="outline">{s.cipherLabel || s.cipher || '-'}</Badge>
            </InfoCell>
            <InfoCell label={t('ragops.crypto.digest')}>
              <Badge variant="outline">{s.digestLabel || s.digest || '-'}</Badge>
            </InfoCell>
            <InfoCell label={t('ragops.crypto.keySource')}>
              <Badge variant="outline">{s.keySource || '-'}</Badge>
            </InfoCell>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant={s.guomi ? 'success' : 'outline'}>
              {s.guomi ? t('ragops.crypto.guomiOn') : t('ragops.crypto.guomiOff')}
            </Badge>
            <Badge variant={s.sm2Available ? 'success' : 'secondary'}>
              {t('ragops.crypto.sm2') + ': ' + (s.sm2Available ? t('common.yes') : t('common.no'))}
            </Badge>
            {s.sm2Available && !s.sm2PrivateKeySet ? (
              <Badge variant="outline">{t('ragops.crypto.sm2NoPrivate')}</Badge>
            ) : null}
          </div>
          {pub ? (
            <div className="rounded-lg border p-3">
              <div className="mb-1 flex items-center justify-between gap-2">
                <span className="text-xs font-medium text-muted-foreground">{t('ragops.crypto.sm2PublicKey')}</span>
                <Button type="button" size="sm" variant="ghost" onClick={() => void copyPublicKey()}>
                  <Copy aria-hidden="true" />
                  {t('ragops.crypto.copy')}
                </Button>
              </div>
              <div className="break-all text-xs text-muted-foreground">{pub.length > 96 ? pub.slice(0, 96) + '...' : pub}</div>
            </div>
          ) : null}
        </div>
      )}
      {result ? (
        <div className="mt-3 space-y-2">
          <div className="flex items-center gap-2 text-sm font-medium">
            <span>{t('ragops.crypto.allOk')}</span>
            <Badge variant={result.allOk ? 'success' : 'destructive'}>{result.allOk ? t('ragops.crypto.pass') : t('ragops.crypto.fail')}</Badge>
          </div>
          <CryptoCheckRow label={t('ragops.crypto.sm3')} check={result.sm3} extra={result.sm3.digestHex} />
          <CryptoCheckRow label={t('ragops.crypto.sm4')} check={result.sm4} extra={result.sm4.roundTrip ? t('ragops.crypto.roundTripOk') : undefined} />
          <CryptoCheckRow label={t('ragops.crypto.sm2')} check={result.sm2} extra={result.sm2.verified ? t('ragops.crypto.verified') : undefined} />
        </div>
      ) : null}
    </div>
  )
}

export default function MaintenanceTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const status = useMaintenanceStatus()
  const backups = useBackups()
  const backup = useBackup()
  const [clearOpen, setClearOpen] = useState(false)
  const [reindexOpen, setReindexOpen] = useState(false)
  const [restoreOpen, setRestoreOpen] = useState(false)
  const [restoreTarget, setRestoreTarget] = useState<MaintenanceBackup | null>(null)
  const [lastBackup, setLastBackup] = useState<BackupResult | null>(null)

  const onBackup = async () => {
    if (!(await confirm({ description: t('ragops.maintenance.backupConfirm') }))) return
    try {
      const res = await backup.mutateAsync()
      setLastBackup(res)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<MaintenanceBackup>[] = [
    { key: 'name', title: t('ragops.maintenance.backupName'), mobile: 'title', render: (r) => r.name || r.key },
    { key: 'size', title: t('ragops.maintenance.size'), mobile: 'sub', render: (r) => fmtSize(r.size) },
    { key: 'modifiedAt', title: t('ragops.maintenance.modifiedAt'), mobile: 'hidden', width: 180 },
  ]

  const lastTables = Object.entries(lastBackup?.tables ?? {})

  return (
    <div className="space-y-6">
      <StatusCard data={status.data} loading={status.isLoading} onRefresh={() => void status.refetch()} />
      <CryptoCard />

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="rounded-lg border p-4">
          <h3 className="text-sm font-semibold">{t('ragops.maintenance.clearTitle')}</h3>
          <p className="mt-1 text-sm text-muted-foreground">{t('ragops.maintenance.clearHint')}</p>
          <Can perm="ragops:edit">
            <Button className="mt-3 w-full sm:w-auto" variant="outline" onClick={() => setClearOpen(true)}>
              <Trash2 aria-hidden="true" />
              {t('ragops.maintenance.clear')}
            </Button>
          </Can>
        </div>
        <div className="rounded-lg border p-4">
          <h3 className="text-sm font-semibold">{t('ragops.maintenance.reindexTitle')}</h3>
          <p className="mt-1 text-sm text-muted-foreground">{t('ragops.maintenance.reindexHint')}</p>
          <Can perm="ragops:edit">
            <Button className="mt-3 w-full sm:w-auto" variant="outline" onClick={() => setReindexOpen(true)}>
              <Wrench aria-hidden="true" />
              {t('ragops.maintenance.reindex')}
            </Button>
          </Can>
        </div>
      </div>

      <div className="rounded-lg border p-4">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold">{t('ragops.maintenance.backupTitle')}</h3>
          <Can perm="ragops:edit">
            <Button size="sm" onClick={() => void onBackup()} disabled={backup.isPending}>
              <Database aria-hidden="true" />
              {t('ragops.maintenance.backupNow')}
            </Button>
          </Can>
        </div>
        <p className="mb-3 text-xs text-muted-foreground">
          {t('ragops.maintenance.s3ListNote') || '对象存储（S3）不支持列举操作，备份数量可能不完整'}
        </p>
        {lastBackup ? (
          <div className="mb-3 rounded-lg border p-3 text-sm">
            <div className="text-xs text-muted-foreground">{t('ragops.maintenance.backupKey')}</div>
            <div className="break-all">{lastBackup.key}</div>
            <div className="mt-1 text-xs text-muted-foreground">{fmtSize(lastBackup.size)}</div>
            {lastTables.length > 0 ? (
              <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
                {lastTables.map(([name, rows]) => (
                  <span key={name} className="tabular-nums">{name + ': ' + String(rows)}</span>
                ))}
              </div>
            ) : null}
            {(lastBackup.skipped?.length ?? 0) > 0 ? (
              <div className="mt-1 break-all text-xs text-muted-foreground">{t('ragops.maintenance.skipped') + ': ' + lastBackup.skipped.join(', ')}</div>
            ) : null}
          </div>
        ) : null}
        <DataTable
          columns={columns}
          data={backups.data ?? []}
          rowKey="key"
          loading={backups.isLoading}
          emptyText={t('ragops.maintenance.noBackups')}
          rowActions={(r) => (
            <Can perm="ragops:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragops.maintenance.restore')} onClick={() => { setRestoreTarget(r); setRestoreOpen(true) }}>
                <RotateCcw aria-hidden="true" />
              </Button>
            </Can>
          )}
        />
      </div>

      <ClearCacheDialog open={clearOpen} onOpenChange={setClearOpen} />
      <ReindexDialog open={reindexOpen} onOpenChange={setReindexOpen} />
      <RestoreDialog backup={restoreTarget} open={restoreOpen} onOpenChange={setRestoreOpen} />
    </div>
  )
}
