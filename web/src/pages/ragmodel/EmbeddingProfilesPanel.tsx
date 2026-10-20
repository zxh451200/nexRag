import { useState } from 'react'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { useDeleteEmbeddingProfile, useEmbeddingProfiles, type EmbeddingProfile } from './api'
import { EmbeddingProfileFormDialog } from './EmbeddingProfileFormDialog'

/** Embedding 配置面板：独立的 embedding 接入配置（增删改），启用的 profile 会被后端优先用于向量化。 */
export function EmbeddingProfilesPanel() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const { data, isLoading } = useEmbeddingProfiles()
  const remove = useDeleteEmbeddingProfile()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<EmbeddingProfile | null>(null)

  const openForm = (row: EmbeddingProfile | null) => {
    setEditing(row)
    setFormOpen(true)
  }

  const onDelete = async (row: EmbeddingProfile) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(row.id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<EmbeddingProfile>[] = [
    { key: 'name', title: t('ragmodel.field.name'), mobile: 'title' },
    { key: 'provider', title: t('ragmodel.field.provider'), mobile: 'sub' },
    { key: 'model', title: t('ragmodel.field.model'), mobile: 'hidden' },
    { key: 'dimension', title: t('ragmodel.field.dimension'), width: 100, mobile: 'hidden' },
    { key: 'baseUrl', title: t('ragmodel.field.baseUrl'), mobile: 'hidden' },
    {
      key: 'enabled',
      title: t('ragmodel.field.enabled'),
      width: 100,
      render: (r) => (
        <Badge variant={r.enabled ? 'success' : 'outline'}>
          {r.enabled ? t('ragmodel.status.on') : t('ragmodel.status.off')}
        </Badge>
      ),
    },
  ]

  return (
    <>
      <div className="mb-3 flex items-center justify-end">
        <Can perm="ragmodel:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragmodel.profile.add')}
          </Button>
        </Can>
      </div>

      <DataTable
        columns={columns}
        data={data ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragmodel-embedding-profiles"
        emptyText={t('ragmodel.profile.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragmodel:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragmodel:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <EmbeddingProfileFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}