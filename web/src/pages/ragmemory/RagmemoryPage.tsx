import { useState } from 'react'
import { Brain, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { FilterBar } from '@/framework/components/FilterBar'
import { FormGrid, FormLayout } from '@/framework/components/FormLayout'
import { PageContainer, PageHeader } from '@/framework/components/PageHeader'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Textarea } from '@/framework/ui/textarea'
import { useDeleteMemory, useMemoryList, useSaveMemory, type MemoryForm, type MemoryQuery, type MemoryRow } from './api'

const emptyForm: MemoryForm = { userRef: '', content: '', tags: '' }

export default function RagmemoryPage() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<MemoryQuery>({})
  const [filters, setFilters] = useState<MemoryQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useMemoryList({ ...filters, page, pageSize })
  const remove = useDeleteMemory()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)

  const onDelete = async (ids: string[]) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      for (const id of ids) await remove.mutateAsync(id)
      setSelected((s) => s.filter((x) => !ids.includes(x)))
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<MemoryRow>[] = [
    { key: 'content', title: t('ragmemory.field.content'), mobile: 'title' },
    { key: 'userRef', title: t('ragmemory.field.userRef'), mobile: 'sub' },
    { key: 'tags', title: t('ragmemory.field.tags'), mobile: 'hidden' },
    { key: 'source', title: t('ragmemory.field.source'), mobile: 'hidden' },
    { key: 'hitCount', title: t('ragmemory.field.hitCount'), mobile: 'hidden' },
  ]

  return (
    <PageContainer>
      <PageHeader
        title={t('ragmemory.menu')}
        description={t('ragmemory.description')}
        actions={<Brain aria-hidden="true" className="hidden size-5 text-muted-foreground md:block" />}
      />

      <div className="flex justify-end">
        <Can perm="ragchat:edit">
          <Button onClick={() => setFormOpen(true)}>
            <Plus aria-hidden="true" />
            {t('ragmemory.action.add')}
          </Button>
        </Can>
      </div>

      <FilterBar
        onSearch={() => { setFilters(draft); setPage(1); setSelected([]) }}
        onReset={() => { setDraft({}); setFilters({}); setPage(1); setSelected([]) }}
      >
        <Input className="md:w-56" value={draft.keyword ?? ''} onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))} placeholder={t('ragmemory.searchPlaceholder')} aria-label={t('common.keyword')} />
      </FilterBar>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragmemory-list"
        pagination={{ page, pageSize, total: data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
        selection={{ selected, onChange: setSelected }}
        batchActions={(ids) => (
          <Can perm="ragchat:delete">
            <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
              <Trash2 aria-hidden="true" />
              {t('common.delete')}
            </Button>
          </Can>
        )}
        emptyText={t('ragmemory.empty')}
        rowActions={(r) => (
          <Can perm="ragchat:delete">
            <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
              <Trash2 aria-hidden="true" />
            </Button>
          </Can>
        )}
      />

      <MemoryFormDialog open={formOpen} onOpenChange={setFormOpen} />
    </PageContainer>
  )
}

function MemoryFormDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const save = useSaveMemory()
  const [form, setForm] = useState<MemoryForm>(emptyForm)

  const submit = async () => {
    if (!form.content.trim()) {
      toast.error(t('ragmemory.validation.contentRequired'))
      return
    }
    try {
      await save.mutateAsync({ userRef: form.userRef.trim(), content: form.content.trim(), tags: form.tags.trim() })
      toast.success(t('common.operateSuccess'))
      setForm(emptyForm)
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  const formId = 'ragmemory-form'

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('ragmemory.action.add')}
      footer={(
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button type="button" disabled={save.isPending} onClick={submit}>
            {t('common.save')}
          </Button>
        </>
      )}
    >
      <FormLayout id={formId} onSubmit={(e) => { e.preventDefault(); void submit() }}>
        <FormGrid cols={1}>
          <label className="text-sm font-medium" htmlFor="ragmemory-userRef">{t('ragmemory.field.userRef')}</label>
          <Input id="ragmemory-userRef" value={form.userRef} onChange={(e) => setForm((f) => ({ ...f, userRef: e.target.value }))} placeholder={t('ragmemory.field.userRefHint')} />
          <label className="text-sm font-medium" htmlFor="ragmemory-content">{t('ragmemory.field.content')}</label>
          <Textarea
            id="ragmemory-content"
            className="min-h-24"
            value={form.content}
            onChange={(e) => setForm((f) => ({ ...f, content: e.target.value }))}
            placeholder={t('ragmemory.field.contentHint')}
          />
          <label className="text-sm font-medium" htmlFor="ragmemory-tags">{t('ragmemory.field.tags')}</label>
          <Input id="ragmemory-tags" value={form.tags} onChange={(e) => setForm((f) => ({ ...f, tags: e.target.value }))} />
        </FormGrid>
      </FormLayout>
    </ResponsiveDialog>
  )
}
