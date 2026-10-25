import { useTranslation } from 'react-i18next'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Link2 } from 'lucide-react'
import type { AnswerTrace } from './api'

export function TraceDialog({
  trace,
  open,
  onOpenChange,
}: {
  trace: AnswerTrace | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  if (!trace) return null
  const stages = trace.stages ?? []
  const retrieval = trace.retrieval ?? []
  return (
    <ResponsiveDialog open={open} onOpenChange={onOpenChange} title={t('ragchat.trace.title')} size="lg">
      <div className="space-y-4">
        <div className="grid grid-cols-2 gap-2 text-sm sm:grid-cols-4">
          <div className="rounded-lg border p-2">
            <div className="text-xs text-muted-foreground">{t('ragchat.trace.mode')}</div>
            <Badge variant="outline">{trace.mode || '-'}</Badge>
          </div>
          <div className="rounded-lg border p-2">
            <div className="text-xs text-muted-foreground">{t('ragchat.trace.intent')}</div>
            <Badge variant="secondary">{trace.intent || '-'}</Badge>
          </div>
          <div className="rounded-lg border p-2">
            <div className="text-xs text-muted-foreground">{t('ragchat.trace.confidence')}</div>
            <span className="tabular-nums">{trace.confidence != null ? trace.confidence.toFixed(3) : '-'}</span>
          </div>
          <div className="rounded-lg border p-2">
            <div className="text-xs text-muted-foreground">{t('ragchat.trace.total')}</div>
            <span className="tabular-nums">{trace.totalMs} ms</span>
          </div>
        </div>

        <div className="space-y-1">
          <div className="text-xs font-medium text-muted-foreground">{t('ragchat.trace.question')}</div>
          <p className="text-sm">{trace.question}</p>
          {trace.rewritten && trace.rewritten !== trace.question ? (
            <p className="text-xs text-muted-foreground">{t('ragchat.trace.rewritten')}: {trace.rewritten}</p>
          ) : null}
        </div>

        {(trace.queries?.length ?? 0) > 0 ? (
          <div className="space-y-1">
            <div className="text-xs font-medium text-muted-foreground">{t('ragchat.trace.queries')}</div>
            <div className="flex flex-wrap gap-1">
              {trace.queries!.map((q) => (
                <Badge key={q} variant="outline" className="max-w-full truncate">{q}</Badge>
              ))}
            </div>
          </div>
        ) : null}

        <div className="space-y-1">
          <div className="text-xs font-medium text-muted-foreground">{t('ragchat.trace.stages')}</div>
          <ol className="space-y-1">
            {stages.map((s, i) => (
              <li key={s.name + i} className="flex flex-wrap items-center justify-between gap-2 rounded-md border px-2 py-1.5 text-sm">
                <span className="font-mono text-xs">{s.name}</span>
                <span className="text-xs text-muted-foreground tabular-nums">{s.elapsedMs} ms</span>
                {s.detail ? <span className="w-full break-all text-xs text-muted-foreground">{s.detail}</span> : null}
              </li>
            ))}
          </ol>
        </div>

        <div className="space-y-1">
          <div className="text-xs font-medium text-muted-foreground">{t('ragchat.trace.retrieval')} ({retrieval.length})</div>
          {retrieval.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('ragchat.trace.noRetrieval')}</p>
          ) : (
            <ul className="max-h-[40vh] space-y-2 overflow-auto">
              {retrieval.map((r) => (
                <li key={r.chunkId} className="rounded-md border p-2 text-sm">
                  <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                    <span className="flex items-center gap-1 truncate"><Link2 className="h-3 w-3" aria-hidden="true" />{r.documentId}</span>
                    <span className="tabular-nums">{r.score.toFixed(4)}</span>
                  </div>
                  <p className="mt-1 line-clamp-3 text-xs">{r.preview}</p>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </ResponsiveDialog>
  )
}
