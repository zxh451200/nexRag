import { useState } from 'react'
import { Check, Copy, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Label } from '@/framework/ui/label'
import { Switch } from '@/framework/ui/switch'
import { cn } from '@/lib/utils'
import { useKbList } from '@/pages/ragkb/api'
import { useApplyTemplate, useTemplates, type ScenarioTemplate, type TemplateApplyResult } from './api'

export interface TemplateWizardProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

// TemplateWizard —— 「建库 / 建应用 / 发布」三步向导：选场景模板 → 命名与知识库 → 完成（可一键发布）。
export function TemplateWizard({ open, onOpenChange }: TemplateWizardProps) {
  const { t } = useTranslation()
  const { data: templates = [] } = useTemplates()
  const { data: kbData } = useKbList({ page: 1, pageSize: 200 })
  const kbs = kbData?.list ?? []
  const apply = useApplyTemplate()

  const [step, setStep] = useState(1)
  const [tpl, setTpl] = useState<ScenarioTemplate | null>(null)
  const [kbMode, setKbMode] = useState<'new' | 'existing'>('new')
  const [kbId, setKbId] = useState('')
  const [kbName, setKbName] = useState('')
  const [appName, setAppName] = useState('')
  const [publish, setPublish] = useState(true)
  const [result, setResult] = useState<TemplateApplyResult | null>(null)

  const reset = () => {
    setStep(1)
    setTpl(null)
    setKbMode('new')
    setKbId('')
    setKbName('')
    setAppName('')
    setPublish(true)
    setResult(null)
  }

  const change = (o: boolean) => {
    if (!o) reset()
    onOpenChange(o)
  }

  const pick = (x: ScenarioTemplate) => {
    setTpl(x)
    setKbName(x.suggestKb)
    setAppName(x.suggestApp)
    setStep(2)
  }

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(t('common.copySuccess'))
    } catch {
      toast.error(text)
    }
  }

  const submit = async () => {
    if (!tpl) return
    try {
      const r = await apply.mutateAsync({
        key: tpl.key,
        data: {
          kbId: kbMode === 'existing' ? kbId : undefined,
          kbName: kbMode === 'new' ? kbName : undefined,
          appName,
          publish,
        },
      })
      setResult(r)
      setStep(3)
      toast.success(t('common.operateSuccess'))
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  const steps = [t('ragapp.template.step1'), t('ragapp.template.step2'), t('ragapp.template.step3')]

  const stepBadge = (n: number) => (
    <span
      className={cn(
        'flex size-6 shrink-0 items-center justify-center rounded-full text-xs font-medium',
        step > n ? 'bg-primary text-primary-foreground' : step === n ? 'bg-primary text-primary-foreground' : 'bg-muted text-muted-foreground',
      )}
    >
      {step > n ? <Check aria-hidden='true' className='size-3.5' /> : n}
    </span>
  )

  const footer =
    step === 1 ? (
      <Button type='button' variant='outline' onClick={() => change(false)}>
        {t('common.cancel')}
      </Button>
    ) : step === 2 ? (
      <>
        <Button type='button' variant='outline' onClick={() => setStep(1)}>
          {t('ragapp.template.back')}
        </Button>
        <Button
          type='button'
          onClick={submit}
          disabled={apply.isPending || appName.trim() === '' || (kbMode === 'new' ? kbName.trim() === '' : kbId === '')}
        >
          {t('ragapp.template.create')}
        </Button>
      </>
    ) : (
      <Button type='button' onClick={() => change(false)}>
        {t('ragapp.template.done')}
      </Button>
    )

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={change}
      size='lg'
      title={t('ragapp.template.title')}
      description={t('ragapp.template.description')}
      footer={footer}
    >
      <div className='flex flex-col gap-6'>
        <ol className='flex flex-col gap-2 md:flex-row md:items-center md:gap-4'>
          {steps.map((label, i) => (
            <li key={label} className='flex items-center gap-2 text-sm'>
              {stepBadge(i + 1)}
              <span className={step === i + 1 ? 'font-medium text-foreground' : 'text-muted-foreground'}>{label}</span>
            </li>
          ))}
        </ol>

        {step === 1 ? (
          <div className='flex flex-col gap-3'>
            <p className='text-sm text-muted-foreground'>{t('ragapp.template.pickHint')}</p>
            {templates.length === 0 ? (
              <p className='text-sm text-muted-foreground'>{t('ragapp.template.noTemplates')}</p>
            ) : (
              <div className='grid grid-cols-1 gap-3 md:grid-cols-2'>
                {templates.map((x) => (
                  <button
                    key={x.key}
                    type='button'
                    onClick={() => pick(x)}
                    className={cn(
                      'flex min-h-11 flex-col gap-1 rounded-lg border border-border p-4 text-start transition-colors hover:border-primary hover:bg-accent',
                      tpl?.key === x.key && 'border-primary bg-accent',
                    )}
                  >
                    <span className='flex items-center gap-2 font-medium text-foreground'>
                      <Sparkles aria-hidden='true' className='size-4 text-primary' />
                      {x.name}
                    </span>
                    <span className='text-xs text-muted-foreground'>{x.description}</span>
                    <span className='mt-1 flex flex-wrap gap-1'>
                      {x.tags.map((tag) => (
                        <Badge key={tag} variant='outline'>
                          {tag}
                        </Badge>
                      ))}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </div>
        ) : null}

        {step === 2 && tpl ? (
          <div className='flex flex-col gap-5'>
            <div className='flex flex-col gap-2'>
              <Label>{t('ragapp.template.kbMode')}</Label>
              <div className='flex flex-wrap gap-2'>
                <Button type='button' variant={kbMode === 'new' ? 'default' : 'outline'} onClick={() => setKbMode('new')}>
                  {t('ragapp.template.kbModeNew')}
                </Button>
                <Button
                  type='button'
                  variant={kbMode === 'existing' ? 'default' : 'outline'}
                  onClick={() => setKbMode('existing')}
                  disabled={kbs.length === 0}
                >
                  {t('ragapp.template.kbModeExisting')}
                </Button>
              </div>
            </div>

            {kbMode === 'new' ? (
              <div className='flex flex-col gap-2'>
                <Label htmlFor='tpl-kb-name'>{t('ragapp.template.kbName')}</Label>
                <Input id='tpl-kb-name' value={kbName} onChange={(e) => setKbName(e.target.value)} />
              </div>
            ) : (
              <div className='flex flex-col gap-2'>
                <Label>{t('ragapp.template.kbPick')}</Label>
                <div className='max-h-48 space-y-1 overflow-y-auto rounded-md border border-border p-2'>
                  {kbs.map((kb) => (
                    <button
                      key={kb.id}
                      type='button'
                      onClick={() => setKbId(kb.id)}
                      className={cn(
                        'flex min-h-11 w-full items-center gap-2 rounded-md px-3 text-start text-sm hover:bg-accent',
                        kbId === kb.id && 'bg-accent font-medium',
                      )}
                    >
                      {kbId === kb.id ? <Check aria-hidden='true' className='size-4 text-primary' /> : null}
                      {kb.name}
                    </button>
                  ))}
                </div>
              </div>
            )}

            <div className='flex flex-col gap-2'>
              <Label htmlFor='tpl-app-name'>{t('ragapp.template.appName')}</Label>
              <Input id='tpl-app-name' value={appName} onChange={(e) => setAppName(e.target.value)} />
            </div>

            <label className='flex min-h-11 items-center justify-between gap-3 rounded-md border border-border px-3 py-2'>
              <span className='text-sm text-foreground'>{t('ragapp.template.publish')}</span>
              <Switch checked={publish} onCheckedChange={setPublish} />
            </label>
          </div>
        ) : null}

        {step === 3 && result ? (
          <div className='flex flex-col gap-4'>
            <p className='text-sm text-foreground'>
              {t('ragapp.template.created', { app: result.appName, kb: result.kbName })}
            </p>
            {result.publish ? (
              <div className='flex flex-col gap-2 rounded-md border border-border p-3'>
                <span className='text-sm font-medium text-foreground'>{t('ragapp.template.published')}</span>
                <span className='break-all text-xs text-muted-foreground'>{result.publish.url}</span>
                <div className='flex flex-wrap gap-2'>
                  <Button type='button' size='sm' variant='outline' onClick={() => copy(result.publish!.url)}>
                    <Copy aria-hidden='true' />
                    {t('ragapp.template.copyLink')}
                  </Button>
                  <Button type='button' size='sm' variant='outline' onClick={() => copy(result.publish!.iframe)}>
                    <Copy aria-hidden='true' />
                    {t('ragapp.template.copyIframe')}
                  </Button>
                </div>
              </div>
            ) : (
              <p className='text-sm text-muted-foreground'>{t('ragapp.template.notPublished')}</p>
            )}
          </div>
        ) : null}
      </div>
    </ResponsiveDialog>
  )
}
