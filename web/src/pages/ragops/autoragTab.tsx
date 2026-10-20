import { useState, type ReactNode } from 'react'
import { RefreshCw, Sparkles, Wand2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Switch } from '@/framework/ui/switch'
import { Textarea } from '@/framework/ui/textarea'
import {
  useGenerateAutoRagQuestions,
  useRunAutoRag,
  useRunSelfHeal,
  type AutoRagComboMetrics,
  type AutoRagQuestionsResult,
  type AutoRagReport,
  type SelfHealResult,
} from './api'

const splitIds = (s: string) => s.split(/[\s,，]+/).map((x) => x.trim()).filter(Boolean)
const splitNums = (s: string) => s.split(/[\s,，]+/).map((x) => Number(x.trim())).filter((n) => Number.isFinite(n))
const splitLines = (s: string) => s.split('\n').map((x) => x.trim()).filter(Boolean)
const pct = (v: number) => (v * 100).toFixed(0) + '%'

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="block space-y-1.5">
      <span className="text-sm font-medium">{label}</span>
      {children}
    </label>
  )
}

type MetricRow = AutoRagComboMetrics & { id: string }

// ---- 自动调参 ----
function AutoRagRunDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const run = useRunAutoRag()
  const [kbIds, setKbIds] = useState('')
  const [questions, setQuestions] = useState('')
  const [topKs, setTopKs] = useState('3,5,8')
  const [sims, setSims] = useState('0,0.2,0.4')
  const [withRerank, setWithRerank] = useState(true)
  const [maxCombos, setMaxCombos] = useState('12')
  const [report, setReport] = useState<AutoRagReport | null>(null)

  const ok = async () => {
    const ids = splitIds(kbIds)
    if (ids.length === 0) {
      toast.error(t('ragops.validation.kbRequired'))
      return
    }
    try {
      const res = await run.mutateAsync({
        kbIds: ids,
        questions: splitLines(questions),
        topKs: splitNums(topKs),
        similarities: splitNums(sims),
        rerankOptions: withRerank ? [false, true] : [false],
        maxCombos: Number(maxCombos) || undefined,
      })
      setReport(res)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const cols: Column<MetricRow>[] = [
    { key: 'topK', title: t('ragops.autorag.topK'), mobile: 'title' },
    { key: 'similarity', title: t('ragops.autorag.similarity'), mobile: 'sub', render: (r) => r.similarity.toFixed(2) },
    { key: 'rerank', title: t('ragops.autorag.rerank'), mobile: 'hidden', render: (r) => <Badge variant={r.rerank ? 'success' : 'secondary'}>{r.rerank ? t('common.yes') : t('common.no')}</Badge> },
    { key: 'hitRate', title: t('ragops.autorag.hitRate'), mobile: 'hidden', render: (r) => pct(r.hitRate) },
    { key: 'avgCitations', title: t('ragops.autorag.avgCitations'), mobile: 'hidden', render: (r) => r.avgCitations.toFixed(1) },
    { key: 'avgAnswerLen', title: t('ragops.autorag.avgAnswerLen'), mobile: 'hidden', render: (r) => r.avgAnswerLen.toFixed(0) },
    { key: 'avgLatencyMs', title: t('ragops.autorag.avgLatencyMs'), mobile: 'hidden', render: (r) => r.avgLatencyMs.toFixed(0) + 'ms' },
    { key: 'lowConfRate', title: t('ragops.autorag.lowConfRate'), mobile: 'hidden', render: (r) => pct(r.lowConfRate) },
    { key: 'score', title: t('ragops.autorag.score'), mobile: 'hidden', render: (r) => r.score.toFixed(3) },
  ]

  const rows: MetricRow[] = (report?.metrics ?? []).map((m) => ({ ...m, id: m.topK + '-' + m.similarity + '-' + m.rerank }))

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ragops.autorag.runTitle')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t('common.close')}</Button>
          <Button type="button" onClick={() => void ok()} disabled={run.isPending}>{t('ragops.autorag.run')}</Button>
        </>
      }
    >
      <div className="space-y-3">
        <Field label={t('ragops.field.kbIds')}><Input value={kbIds} onChange={(e) => setKbIds(e.target.value)} placeholder="1895...,1895..." /></Field>
        <Field label={t('ragops.autorag.topKs')}><Input value={topKs} onChange={(e) => setTopKs(e.target.value)} /></Field>
        <Field label={t('ragops.autorag.similarities')}><Input value={sims} onChange={(e) => setSims(e.target.value)} /></Field>
        <div className="flex items-center justify-between">
          <span className="text-sm font-medium">{t('ragops.autorag.rerankOptions')}</span>
          <Switch checked={withRerank} onCheckedChange={setWithRerank} />
        </div>
        <Field label={t('ragops.autorag.maxCombos')}><Input value={maxCombos} onChange={(e) => setMaxCombos(e.target.value)} /></Field>
        <Field label={t('ragops.autorag.questionsOptional')}><Textarea rows={3} value={questions} onChange={(e) => setQuestions(e.target.value)} placeholder={t('ragops.batch.questionsPlaceholder')} /></Field>

        {report ? (
          <div className="space-y-3 rounded-lg border p-3">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
              <Badge variant="outline">{t('ragops.autorag.recommend')}</Badge>
              <span>{'topK=' + report.recommend.topK}</span>
              <span>{'similarity=' + report.recommend.similarity.toFixed(2)}</span>
              <span>{'rerank=' + (report.recommend.rerank ? t('common.yes') : t('common.no'))}</span>
              <span>{t('ragops.autorag.score') + '=' + report.recommend.score.toFixed(3)}</span>
            </div>
            <p className="text-xs text-muted-foreground">{report.summary}</p>
            <DataTable columns={cols} data={rows} rowKey="id" pagination={false} emptyText={t('ragops.autorag.empty')} />
          </div>
        ) : null}
      </div>
    </ResponsiveDialog>
  )
}

// ---- 自动生成测试题 ----
function AutoRagQuestionsDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const gen = useGenerateAutoRagQuestions()
  const [kbIds, setKbIds] = useState('')
  const [count, setCount] = useState('6')
  const [persist, setPersist] = useState(false)
  const [setName, setSetName] = useState('')
  const [res, setRes] = useState<AutoRagQuestionsResult | null>(null)

  const ok = async () => {
    const ids = splitIds(kbIds)
    if (ids.length === 0) {
      toast.error(t('ragops.validation.kbRequired'))
      return
    }
    try {
      const out = await gen.mutateAsync({ kbIds: ids, count: Number(count) || undefined, persistAsSet: persist, setName: setName.trim() || undefined })
      setRes(out)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ragops.autorag.generateTitle')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t('common.close')}</Button>
          <Button type="button" onClick={() => void ok()} disabled={gen.isPending}>{t('ragops.autorag.generate')}</Button>
        </>
      }
    >
      <div className="space-y-3">
        <Field label={t('ragops.field.kbIds')}><Input value={kbIds} onChange={(e) => setKbIds(e.target.value)} placeholder="1895...,1895..." /></Field>
        <Field label={t('ragops.autorag.count')}><Input value={count} onChange={(e) => setCount(e.target.value)} /></Field>
        <div className="flex items-center justify-between">
          <span className="text-sm font-medium">{t('ragops.autorag.persistAsSet')}</span>
          <Switch checked={persist} onCheckedChange={setPersist} />
        </div>
        {persist ? (
          <Field label={t('ragops.field.name')}><Input value={setName} onChange={(e) => setSetName(e.target.value)} /></Field>
        ) : null}

        {res ? (
          <div className="space-y-2 rounded-lg border p-3">
            {res.note ? <p className="text-xs text-muted-foreground">{res.note}</p> : null}
            {res.setId ? <p className="text-xs text-muted-foreground">{t('ragops.autorag.persisted') + ': ' + (res.setName || res.setId)}</p> : null}
            {(res.questions?.length ?? 0) === 0 ? <div className="py-4 text-center text-sm text-muted-foreground">{t('ragops.autorag.empty')}</div> : (
              <ul className="space-y-2">
                {res.questions.map((q, i) => (
                  <li key={i + '-' + q.question} className="rounded-md border p-2">
                    <div className="text-sm">{q.question}</div>
                    <div className="mt-1 truncate text-xs text-muted-foreground">{q.sentence}</div>
                  </li>
                ))}
              </ul>
            )}
          </div>
        ) : null}
      </div>
    </ResponsiveDialog>
  )
}

export default function AutoRagTab() {
  const { t } = useTranslation()
  const [runOpen, setRunOpen] = useState(false)
  const [genOpen, setGenOpen] = useState(false)
  const heal = useRunSelfHeal()
  const [healRes, setHealRes] = useState<SelfHealResult | null>(null)

  const onSelfHeal = async () => {
    try {
      const res = await heal.mutateAsync()
      setHealRes(res)
      toast.success(res.skipped ? t('ragops.selfheal.skipped') : t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <div className="space-y-6">
      <p className="text-sm text-muted-foreground">{t('ragops.autorag.description')}</p>
      <div className="flex flex-wrap gap-2">
        <Button onClick={() => setRunOpen(true)}>
          <Sparkles aria-hidden="true" />
          {t('ragops.autorag.runTitle')}
        </Button>
        <Button variant="outline" onClick={() => setGenOpen(true)}>
          <Wand2 aria-hidden="true" />
          {t('ragops.autorag.generateTitle')}
        </Button>
        <Can perm="ragops:edit">
          <Button variant="outline" onClick={() => void onSelfHeal()} disabled={heal.isPending}>
            <RefreshCw aria-hidden="true" />
            {t('ragops.selfheal.run')}
          </Button>
        </Can>
      </div>
      {healRes && !healRes.skipped ? (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border p-3 text-sm text-muted-foreground">
          <span>{t('ragops.selfheal.scanned') + ': ' + healRes.scannedDocs}</span>
          <span>{t('ragops.selfheal.retried') + ': ' + healRes.retriedDocs}</span>
          <span>{t('ragops.selfheal.succeeded') + ': ' + healRes.retrySucceeded}</span>
          <span>{t('ragops.selfheal.failed') + ': ' + healRes.retryFailed}</span>
          <span>{t('ragops.selfheal.synced') + ': ' + healRes.syncTriggered}</span>
          <span>{t('ragops.selfheal.alerts') + ': ' + healRes.alertsRaised}</span>
        </div>
      ) : null}
      <AutoRagRunDialog open={runOpen} onOpenChange={setRunOpen} />
      <AutoRagQuestionsDialog open={genOpen} onOpenChange={setGenOpen} />
    </div>
  )
}
