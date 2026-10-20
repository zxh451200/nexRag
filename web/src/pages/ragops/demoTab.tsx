import { useState } from 'react'
import { Database } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { Button } from '@/framework/ui/button'
import { useSeedDemo, type DemoSeedResult, type DemoSeedStat } from './api'

const FIELDS = ['kb', 'prompts', 'workflows', 'apps', 'guards', 'evalSets', 'evalCases'] as const

function StatRow({ label, stat }: { label: string; stat: DemoSeedStat }) {
  const { t } = useTranslation()
  return (
    <div className="rounded-lg border p-3">
      <div className="mb-2 text-xs font-medium text-muted-foreground">{label}</div>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
        {FIELDS.map((k) => (
          <span key={k} className="tabular-nums">
            {t(`ragops.demo.${k}`)}
            {': '}
            {stat[k]}
          </span>
        ))}
      </div>
    </div>
  )
}

export default function DemoTab() {
  const { t } = useTranslation()
  const seed = useSeedDemo()
  const [res, setRes] = useState<DemoSeedResult | null>(null)

  const onSeed = async () => {
    try {
      const out = await seed.mutateAsync()
      setRes(out)
      toast.success(t('ragops.demo.done'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  return (
    <div className="space-y-4">
      <div className="rounded-lg border p-4">
        <h3 className="text-sm font-semibold">{t('ragops.demo.title')}</h3>
        <p className="mt-1 text-sm text-muted-foreground">{t('ragops.demo.description')}</p>
        <Can perm="ragops:edit">
          <Button className="mt-3 w-full sm:w-auto" onClick={() => void onSeed()} disabled={seed.isPending}>
            <Database aria-hidden="true" />
            {t('ragops.demo.seed')}
          </Button>
        </Can>
      </div>

      {res ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <StatRow label={t('ragops.demo.created')} stat={res.created} />
          <StatRow label={t('ragops.demo.skipped')} stat={res.skipped} />
        </div>
      ) : null}
    </div>
  )
}
