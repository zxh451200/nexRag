import { useRef, useState } from 'react'
import { Mic, Pencil, Plus, Trash2, Volume2 } from 'lucide-react'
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
import { Textarea } from '@/framework/ui/textarea'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/framework/ui/tabs'
import { RagvoiceFormDialog } from './RagvoiceFormDialog'
import { speech, transcribe, useDeleteVoices, useVoiceList, type VoiceProfile, type VoiceQuery } from './api'

function ProfilesTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<VoiceQuery>({})
  const [filters, setFilters] = useState<VoiceQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useVoiceList({ ...filters, page, pageSize })
  const remove = useDeleteVoices()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<VoiceProfile | null>(null)

  const openForm = (row: VoiceProfile | null) => {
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

  const columns: Column<VoiceProfile>[] = [
    { key: 'name', title: t('ragvoice.field.name'), mobile: 'title' },
    { key: 'kind', title: t('ragvoice.field.kind'), mobile: 'sub', render: (r) => <Badge variant="outline">{t(`ragvoice.kind.${r.kind}`, { defaultValue: r.kind })}</Badge> },
    { key: 'model', title: t('ragvoice.field.model'), mobile: 'hidden' },
    { key: 'baseUrl', title: t('ragvoice.field.baseUrl'), mobile: 'hidden', render: (r) => <span className="text-muted-foreground">{r.baseUrl || '-'}</span> },
    { key: 'isDefault', title: t('ragvoice.field.isDefault'), render: (r) => <Badge variant={r.isDefault ? 'success' : 'secondary'}>{r.isDefault ? t('common.yes') : t('common.no')}</Badge> },
    { key: 'enabled', title: t('ragvoice.field.enabled'), render: (r) => <Badge variant={r.enabled ? 'success' : 'secondary'}>{r.enabled ? t('common.enabled') : t('common.disabled')}</Badge> },
  ]

  return (
    <>
      <div className="flex justify-end">
        <Can perm="ragvoice:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragvoice.action.add')}
          </Button>
        </Can>
      </div>

      <FilterBar
        onSearch={() => { setFilters(draft); setPage(1); setSelected([]) }}
        onReset={() => { setDraft({}); setFilters({}); setPage(1); setSelected([]) }}
      >
        <Input className="md:w-56" value={draft.keyword ?? ''} onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))} placeholder={t('ragvoice.searchPlaceholder')} aria-label={t('common.keyword')} />
      </FilterBar>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragvoice-list"
        pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
        selection={{ selected, onChange: setSelected }}
        batchActions={(ids) => (
          <Can perm="ragvoice:delete">
            <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
              <Trash2 aria-hidden="true" />
              {t('common.delete')}
            </Button>
          </Can>
        )}
        emptyText={t('ragvoice.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragvoice:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragvoice:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <RagvoiceFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}

function PlaygroundTab() {
  const { t } = useTranslation()
  const fileRef = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [transcribing, setTranscribing] = useState(false)
  const [text, setText] = useState('')
  const [synthText, setSynthText] = useState('')
  const [voice, setVoice] = useState('')
  const [audioUrl, setAudioUrl] = useState('')
  const [synthesizing, setSynthesizing] = useState(false)

  const onTranscribe = async () => {
    if (!file) {
      toast.error(t('ragvoice.playground.chooseFile'))
      return
    }
    setTranscribing(true)
    try {
      const res = await transcribe(file)
      setText(res.text)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    } finally {
      setTranscribing(false)
    }
  }

  const onSpeech = async () => {
    if (!synthText.trim()) return
    setSynthesizing(true)
    try {
      const blob = await speech(synthText.trim(), voice.trim() || undefined)
      if (audioUrl) URL.revokeObjectURL(audioUrl)
      setAudioUrl(URL.createObjectURL(blob))
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    } finally {
      setSynthesizing(false)
    }
  }

  return (
    <div className="grid gap-4 md:grid-cols-2">
      <div className="space-y-3 rounded-lg border p-4">
        <div className="flex items-center gap-2 font-medium">
          <Mic aria-hidden="true" className="size-4" />
          {t('ragvoice.playground.transcribe')}
        </div>
        <input
          ref={fileRef}
          type="file"
          accept="audio/*"
          className="block w-full text-sm"
          onChange={(e) => setFile(e.target.files?.[0] ?? null)}
        />
        <Button onClick={onTranscribe} disabled={transcribing}>
          {t('ragvoice.playground.startTranscribe')}
        </Button>
        {text ? (
          <div className="rounded-md bg-muted p-3 text-sm">{text}</div>
        ) : null}
      </div>

      <div className="space-y-3 rounded-lg border p-4">
        <div className="flex items-center gap-2 font-medium">
          <Volume2 aria-hidden="true" className="size-4" />
          {t('ragvoice.playground.speech')}
        </div>
        <Textarea rows={4} value={synthText} onChange={(e) => setSynthText(e.target.value)} placeholder={t('ragvoice.playground.speechPlaceholder')} />
        <Input value={voice} onChange={(e) => setVoice(e.target.value)} placeholder={t('ragvoice.playground.voicePlaceholder')} />
        <Button onClick={onSpeech} disabled={synthesizing}>
          {t('ragvoice.playground.startSpeech')}
        </Button>
        {audioUrl ? <audio controls src={audioUrl} className="w-full" /> : null}
      </div>
    </div>
  )
}

export default function RagvoicePage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState('profiles')

  return (
    <PageContainer>
      <PageHeader title={t('ragvoice.menu')} description={t('ragvoice.description')} />

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="profiles">{t('ragvoice.tabs.profiles')}</TabsTrigger>
          <TabsTrigger value="playground">{t('ragvoice.tabs.playground')}</TabsTrigger>
        </TabsList>
        <TabsContent value="profiles">
          <ProfilesTab />
        </TabsContent>
        <TabsContent value="playground">
          <PlaygroundTab />
        </TabsContent>
      </Tabs>
    </PageContainer>
  )
}