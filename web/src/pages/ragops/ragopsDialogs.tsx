import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Textarea } from '@/framework/ui/textarea'
import { Switch } from '@/framework/ui/switch'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useRagappList } from '@/pages/ragapp/api'
import {
  useCreateBatchJob,
  useCreateGap,
  useSaveAlertRule,
  useSaveEvalCase,
  useSaveEvalSet,
  useSaveGuardPolicy,
  useSavePushSubscription,
  type AlertRule,
  type EvalCase,
  type EvalSet,
  type GuardPolicy,
  type PushSubscription,
} from './api'

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="block space-y-1.5">
      <span className="text-sm font-medium">{label}</span>
      {children}
    </label>
  )
}

const splitIds = (s: string) => s.split(/[\s,，]+/).map((x) => x.trim()).filter(Boolean)

interface BaseDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

function DialogFooter({ onCancel, onOk, pending, okText, cancelText, disabled }: { onCancel: () => void; onOk: () => void; pending: boolean; okText: string; cancelText: string; disabled?: boolean }) {
  return (
    <>
      <Button type="button" variant="outline" onClick={onCancel}>
        {cancelText}
      </Button>
      <Button type="button" onClick={onOk} disabled={pending || disabled}>
        {okText}
      </Button>
    </>
  )
}

// ---- 评测集 ----
export function EvalSetDialog({ open, onOpenChange, editing }: BaseDialogProps & { editing?: EvalSet | null }) {
  const { t } = useTranslation()
  const save = useSaveEvalSet()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')

  useEffect(() => {
    if (open) {
      setName(editing?.name ?? '')
      setDescription(editing?.description ?? '')
    }
  }, [open, editing])

  const ok = async () => {
    if (!name.trim()) {
      toast.error(t('ragops.validation.nameRequired'))
      return
    }
    try {
      await save.mutateAsync({ id: editing?.id, data: { name: name.trim(), description } })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={editing ? t('ragops.eval.setEdit') : t('ragops.eval.setAdd')}
      footer={<DialogFooter onCancel={() => onOpenChange(false)} onOk={ok} pending={save.isPending} okText={t('common.save')} cancelText={t('common.cancel')} />}>
      <div className="space-y-3">
        <Field label={t('ragops.field.name')}><Input value={name} onChange={(e) => setName(e.target.value)} /></Field>
        <Field label={t('ragops.field.description')}><Textarea rows={3} value={description} onChange={(e) => setDescription(e.target.value)} /></Field>
      </div>
    </ResponsiveDialog>
  )
}

// ---- 用例 ----
export function EvalCaseDialog({ open, onOpenChange, setId, editing }: BaseDialogProps & { setId: string; editing?: EvalCase | null }) {
  const { t } = useTranslation()
  const save = useSaveEvalCase()
  const [question, setQuestion] = useState('')
  const [expected, setExpected] = useState('')
  const [kbIds, setKbIds] = useState('')

  useEffect(() => {
    if (open) {
      setQuestion(editing?.question ?? '')
      setExpected(editing?.expected ?? '')
      setKbIds((editing?.kbIds ?? []).join(','))
    }
  }, [open, editing])

  const ok = async () => {
    if (!question.trim()) {
      toast.error(t('ragops.validation.questionRequired'))
      return
    }
    try {
      await save.mutateAsync({ setId, id: editing?.id, data: { question: question.trim(), expected, kbIds: kbIds.split(',').map((s) => s.trim()).filter(Boolean) } })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={editing ? t('ragops.eval.caseEdit') : t('ragops.eval.caseAdd')}
      footer={<DialogFooter onCancel={() => onOpenChange(false)} onOk={ok} pending={save.isPending} okText={t('common.save')} cancelText={t('common.cancel')} />}>
      <div className="space-y-3">
        <Field label={t('ragops.field.question')}><Input value={question} onChange={(e) => setQuestion(e.target.value)} /></Field>
        <Field label={t('ragops.field.expected')}><Textarea rows={3} value={expected} onChange={(e) => setExpected(e.target.value)} /></Field>
        <Field label={t('ragops.field.kbIds')}><Input value={kbIds} onChange={(e) => setKbIds(e.target.value)} placeholder="1880000000000000001" /></Field>
      </div>
    </ResponsiveDialog>
  )
}

// ---- 告警规则 ----
export function AlertRuleDialog({ open, onOpenChange, editing }: BaseDialogProps & { editing?: AlertRule | null }) {
  const { t } = useTranslation()
  const save = useSaveAlertRule()
  const [name, setName] = useState('')
  const [metric, setMetric] = useState('engine_unavailable')
  const [threshold, setThreshold] = useState('0')
  const [window, setWindow] = useState('1h')
  const [level, setLevel] = useState('warning')
  const [enabled, setEnabled] = useState(true)

  useEffect(() => {
    if (open) {
      setName(editing?.name ?? '')
      setMetric(editing?.metric ?? 'engine_unavailable')
      setThreshold(String(editing?.threshold ?? 0))
      setWindow(editing?.window ?? '1h')
      setLevel(editing?.level ?? 'warning')
      setEnabled(editing?.enabled ?? true)
    }
  }, [open, editing])

  const ok = async () => {
    if (!name.trim()) {
      toast.error(t('ragops.validation.nameRequired'))
      return
    }
    const n = Number(threshold)
    try {
      await save.mutateAsync({ id: editing?.id, data: { name: name.trim(), metric, threshold: Number.isFinite(n) ? n : 0, window, level, enabled } })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={editing ? t('ragops.alert.edit') : t('ragops.alert.add')}
      footer={<DialogFooter onCancel={() => onOpenChange(false)} onOk={ok} pending={save.isPending} okText={t('common.save')} cancelText={t('common.cancel')} />}>
      <div className="space-y-3">
        <Field label={t('ragops.field.name')}><Input value={name} onChange={(e) => setName(e.target.value)} /></Field>
        <Field label={t('ragops.field.metric')}>
          <Select value={metric} onValueChange={setMetric}>
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="engine_unavailable">{t('ragops.metric.engine_unavailable')}</SelectItem>
              <SelectItem value="model_unavailable">{t('ragops.metric.model_unavailable')}</SelectItem>
              <SelectItem value="ingest_fail_rate">{t('ragops.metric.ingest_fail_rate')}</SelectItem>
              <SelectItem value="over_quota">{t('ragops.metric.over_quota')}</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        <Field label={t('ragops.field.threshold')}><Input inputMode="decimal" value={threshold} onChange={(e) => setThreshold(e.target.value)} /></Field>
        <Field label={t('ragops.field.window')}><Input value={window} onChange={(e) => setWindow(e.target.value)} /></Field>
        <Field label={t('ragops.field.level')}>
          <Select value={level} onValueChange={setLevel}>
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="info">info</SelectItem>
              <SelectItem value="warning">warning</SelectItem>
              <SelectItem value="critical">critical</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        <div className="flex flex-row items-center justify-between rounded-lg border p-3">
          <span className="text-sm font-medium">{t('ragops.field.enabled')}</span>
          <Switch checked={enabled} onCheckedChange={setEnabled} />
        </div>
      </div>
    </ResponsiveDialog>
  )
}

// ---- 知识缺口（手动登记）----
export function GapDialog({ open, onOpenChange }: BaseDialogProps) {
  const { t } = useTranslation()
  const create = useCreateGap()
  const [question, setQuestion] = useState('')
  const [cluster, setCluster] = useState('')

  useEffect(() => {
    if (open) {
      setQuestion('')
      setCluster('')
    }
  }, [open])

  const ok = async () => {
    if (!question.trim()) {
      toast.error(t('ragops.validation.questionRequired'))
      return
    }
    try {
      await create.mutateAsync({ day: new Date().toISOString().slice(0, 10), question: question.trim(), hits: 0, topScore: 0, cluster, status: 'open' })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={t('ragops.gap.add')}
      footer={<DialogFooter onCancel={() => onOpenChange(false)} onOk={ok} pending={create.isPending} okText={t('common.save')} cancelText={t('common.cancel')} />}>
      <div className="space-y-3">
        <Field label={t('ragops.field.question')}><Textarea rows={2} value={question} onChange={(e) => setQuestion(e.target.value)} /></Field>
        <Field label={t('ragops.field.cluster')}><Input value={cluster} onChange={(e) => setCluster(e.target.value)} /></Field>
      </div>
    </ResponsiveDialog>
  )
}

// ---- 批量问答 ----
export function BatchJobDialog({ open, onOpenChange }: BaseDialogProps) {
  const { t } = useTranslation()
  const create = useCreateBatchJob()
  const apps = useRagappList({ page: 1, pageSize: 100 })
  const appList = apps.data?.list ?? []
  const fileRef = useRef<HTMLInputElement>(null)
  const [name, setName] = useState('')
  const [kbIds, setKbIds] = useState('')
  const [appId, setAppId] = useState('')
  const [questions, setQuestions] = useState('')
  const [fileName, setFileName] = useState('')
  const [content, setContent] = useState('')
  const [sheet, setSheet] = useState('')
  const [column, setColumn] = useState('')

  useEffect(() => {
    if (open) {
      setName('')
      setKbIds('')
      setAppId('')
      setQuestions('')
      setFileName('')
      setContent('')
      setSheet('')
      setColumn('')
      if (fileRef.current) fileRef.current.value = ''
    }
  }, [open])

  const onPickFile = (file: File | null) => {
    if (!file) {
      setFileName('')
      setContent('')
      return
    }
    const reader = new FileReader()
    reader.onload = () => {
      setFileName(file.name)
      setContent(typeof reader.result === 'string' ? reader.result : '')
    }
    reader.onerror = () => toast.error(t('common.operateFailed'))
    reader.readAsDataURL(file)
  }

  const clearFile = () => {
    setFileName('')
    setContent('')
    if (fileRef.current) fileRef.current.value = ''
  }

  const ok = async () => {
    const list = questions.split('\n').map((s) => s.trim()).filter(Boolean)
    if (!name.trim() || (list.length === 0 && !content)) {
      toast.error(t('ragops.validation.batchRequired'))
      return
    }
    try {
      await create.mutateAsync({
        name: name.trim(),
        questions: list,
        kbIds: splitIds(kbIds),
        ...(appId ? { appId } : {}),
        ...(fileName && content ? { fileName, content, ...(sheet.trim() ? { sheet: sheet.trim() } : {}), ...(column.trim() ? { column: column.trim() } : {}) } : {}),
      })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={t('ragops.batch.add')}
      footer={<DialogFooter onCancel={() => onOpenChange(false)} onOk={ok} pending={create.isPending} okText={t('common.save')} cancelText={t('common.cancel')} />}>
      <div className="space-y-3">
        <Field label={t('ragops.field.name')}><Input value={name} onChange={(e) => setName(e.target.value)} /></Field>
        <Field label={t('ragops.field.kbIds')}><Input value={kbIds} onChange={(e) => setKbIds(e.target.value)} placeholder="1895...,1895..." /></Field>
        <Field label={t('ragops.batch.app')}>
          <Select value={appId || '__none__'} onValueChange={(v) => setAppId(v === '__none__' ? '' : v)}>
            <SelectTrigger><SelectValue placeholder={t('ragops.batch.appNone')} /></SelectTrigger>
            <SelectContent>
              <SelectItem value="__none__">{t('ragops.batch.appNone')}</SelectItem>
              {appList.map((a) => (
                <SelectItem key={a.id} value={a.id}>{a.name}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field label={t('ragops.field.questions')}><Textarea rows={6} value={questions} onChange={(e) => setQuestions(e.target.value)} placeholder={t('ragops.batch.questionsPlaceholder')} /></Field>
        <Field label={t('ragops.batch.importFile')}>
          <input
            ref={fileRef}
            type="file"
            accept=".xlsx,.csv,.txt"
            className="flex min-h-11 w-full items-center rounded-md border border-input bg-background px-3 text-sm text-muted-foreground file:me-3 file:rounded-md file:border file:border-input file:bg-background file:px-3 file:py-2 file:text-sm file:text-foreground"
            onChange={(e) => onPickFile(e.target.files?.[0] ?? null)}
          />
        </Field>
        <Field label={t('ragops.batch.sheet')}><Input value={sheet} onChange={(e) => setSheet(e.target.value)} placeholder={t('ragops.batch.sheetPlaceholder')} /></Field>
        <Field label={t('ragops.batch.column')}><Input value={column} onChange={(e) => setColumn(e.target.value)} placeholder={t('ragops.batch.columnPlaceholder')} /></Field>
        {fileName ? (
          <div className="flex items-center justify-between gap-2 rounded-lg border p-3">
            <span className="min-w-0 truncate text-sm">
              {t('ragops.batch.selectedFile')}: <span className="font-medium">{fileName}</span>
            </span>
            <Button type="button" variant="outline" className="min-h-11 shrink-0" onClick={clearFile}>
              {t('ragops.batch.clearFile')}
            </Button>
          </div>
        ) : null}
      </div>
    </ResponsiveDialog>
  )
}

// ---- 护栏策略 ----
export function GuardPolicyDialog({ open, onOpenChange, editing }: BaseDialogProps & { editing?: GuardPolicy | null }) {
  const { t } = useTranslation()
  const save = useSaveGuardPolicy()
  const [name, setName] = useState('')
  const [words, setWords] = useState('')
  const [maskPii, setMaskPii] = useState(true)
  const [injection, setInjection] = useState(true)
  const [enabled, setEnabled] = useState(true)

  useEffect(() => {
    if (open) {
      setName(editing?.name ?? '')
      setWords(editing?.sensitiveWords ?? '')
      setMaskPii(editing?.maskPii ?? true)
      setInjection(editing?.injection ?? true)
      setEnabled(editing?.enabled ?? true)
    }
  }, [open, editing])

  const ok = async () => {
    if (!name.trim()) {
      toast.error(t('ragops.validation.nameRequired'))
      return
    }
    try {
      await save.mutateAsync({ id: editing?.id, data: { name: name.trim(), sensitiveWords: words, maskPii, injection, enabled } })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={editing ? t('ragops.guard.edit') : t('ragops.guard.add')}
      footer={<DialogFooter onCancel={() => onOpenChange(false)} onOk={ok} pending={save.isPending} okText={t('common.save')} cancelText={t('common.cancel')} />}>
      <div className="space-y-3">
        <Field label={t('ragops.field.name')}><Input value={name} onChange={(e) => setName(e.target.value)} /></Field>
        <Field label={t('ragops.field.sensitiveWords')}><Textarea rows={4} value={words} onChange={(e) => setWords(e.target.value)} placeholder={t('ragops.guard.wordsPlaceholder')} /></Field>
        <div className="flex flex-row items-center justify-between rounded-lg border p-3">
          <span className="text-sm font-medium">{t('ragops.field.maskPii')}</span>
          <Switch checked={maskPii} onCheckedChange={setMaskPii} />
        </div>
        <div className="flex flex-row items-center justify-between rounded-lg border p-3">
          <span className="text-sm font-medium">{t('ragops.field.injection')}</span>
          <Switch checked={injection} onCheckedChange={setInjection} />
        </div>
        <div className="flex flex-row items-center justify-between rounded-lg border p-3">
          <span className="text-sm font-medium">{t('ragops.field.enabled')}</span>
          <Switch checked={enabled} onCheckedChange={setEnabled} />
        </div>
      </div>
    </ResponsiveDialog>
  )
}
// ---- 主动推送订阅 ----
const PUSH_CHANNELS = ['webhook', 'im', 'email', 'sms']
const PUSH_EVENTS = ['answer', 'handoff', 'digest']

export function PushSubscriptionDialog({ open, onOpenChange, editing }: BaseDialogProps & { editing?: PushSubscription | null }) {
  const { t } = useTranslation()
  const save = useSavePushSubscription()
  const [name, setName] = useState('')
  const [channel, setChannel] = useState('webhook')
  const [target, setTarget] = useState('')
  const [event, setEvent] = useState('answer')
  const [appId, setAppId] = useState('')
  const [secret, setSecret] = useState('')
  const [enabled, setEnabled] = useState(true)

  useEffect(() => {
    if (open) {
      setName(editing?.name ?? '')
      setChannel(editing?.channel ?? 'webhook')
      setTarget(editing?.target ?? '')
      setEvent(editing?.event ?? 'answer')
      setAppId(editing?.appId && editing.appId !== '0' ? editing.appId : '')
      setSecret('')
      setEnabled(editing?.enabled ?? true)
    }
  }, [open, editing])

  const ok = async () => {
    if (!name.trim()) {
      toast.error(t('ragops.validation.nameRequired'))
      return
    }
    if (!target.trim()) {
      toast.error(t('ragops.validation.targetRequired'))
      return
    }
    try {
      await save.mutateAsync({ id: editing?.id, data: { name: name.trim(), channel, target: target.trim(), event, appId: appId.trim(), secret: secret.trim(), enabled } })
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={editing ? t('ragops.push.edit') : t('ragops.push.add')}
      footer={<DialogFooter onCancel={() => onOpenChange(false)} onOk={ok} pending={save.isPending} okText={t('common.save')} cancelText={t('common.cancel')} />}>
      <div className="space-y-3">
        <Field label={t('ragops.field.name')}><Input value={name} onChange={(e) => setName(e.target.value)} /></Field>
        <Field label={t('ragops.field.channel')}>
          <Select value={channel} onValueChange={setChannel}>
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent>
              {PUSH_CHANNELS.map((ch) => (
                <SelectItem key={ch} value={ch}>{t(`ragops.push.channel.${ch}`, { defaultValue: ch })}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field label={t('ragops.field.event')}>
          <Select value={event} onValueChange={setEvent}>
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent>
              {PUSH_EVENTS.map((ev) => (
                <SelectItem key={ev} value={ev}>{t(`ragops.push.event.${ev}`, { defaultValue: ev })}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field label={t('ragops.field.target')}>
          <Input value={target} onChange={(e) => setTarget(e.target.value)} placeholder={t('ragops.push.targetPlaceholder')} />
        </Field>
        <p className="text-xs text-muted-foreground">{t('ragops.push.targetHint')}</p>
        <Field label={t('ragops.field.secret')}>
          <Input
            type="text"
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
            placeholder={editing?.hasSecret ? t('ragops.push.secretSet') : t('ragops.push.secretPlaceholder')}
          />
        </Field>
        <p className="text-xs text-muted-foreground">{t('ragops.push.secretHint')}</p>
        <Field label={t('ragops.field.appId')}><Input value={appId} onChange={(e) => setAppId(e.target.value)} /></Field>
        <div className="flex flex-row items-center justify-between rounded-lg border p-3">
          <span className="text-sm font-medium">{t('ragops.field.enabled')}</span>
          <Switch checked={enabled} onCheckedChange={setEnabled} />
        </div>
      </div>
    </ResponsiveDialog>
  )
}
