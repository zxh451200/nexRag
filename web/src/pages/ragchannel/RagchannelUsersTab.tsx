import { useEffect, useState } from 'react'
import { Pencil, Unlink } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { FilterBar } from '@/framework/components/FilterBar'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import {
  useChannelList,
  useChannelUserList,
  useDeleteChannelUser,
  useDeleteChannelUsers,
  type ChannelUser,
  type ChannelUserQuery,
} from './api'
import { RagchannelUserDialog } from './RagchannelUserDialog'

function ChannelPicker({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { t } = useTranslation()
  const { data } = useChannelList({ page: 1, pageSize: 100 })
  const rows = data?.list ?? []
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className="md:w-72">
        <SelectValue placeholder={t('ragchannel.pickChannel')} />
      </SelectTrigger>
      <SelectContent>
        {rows.map((c) => (
          <SelectItem key={c.id} value={c.id}>
            {c.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

export function RagchannelUsersTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const { data: channelData } = useChannelList({ page: 1, pageSize: 100 })
  const [channelId, setChannelId] = useState('')
  const [draft, setDraft] = useState<ChannelUserQuery>({})
  const [filters, setFilters] = useState<ChannelUserQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useChannelUserList(channelId || undefined, { ...filters, page, pageSize })
  const removeOne = useDeleteChannelUser(channelId || undefined)
  const removeMany = useDeleteChannelUsers(channelId || undefined)
  const [selected, setSelected] = useState<string[]>([])
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<ChannelUser | null>(null)

  useEffect(() => {
    if (!channelId && channelData?.list?.length) setChannelId(channelData.list[0].id)
  }, [channelId, channelData])

  const openEdit = (row: ChannelUser) => {
    setEditing(row)
    setDialogOpen(true)
  }

  const onUnbind = async (ids: string[]) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      if (ids.length === 1) await removeOne.mutateAsync(ids[0])
      else await removeMany.mutateAsync(ids)
      setSelected((s) => s.filter((x) => !ids.includes(x)))
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<ChannelUser>[] = [
    { key: 'externalUserId', title: t('ragchannel.users.externalUser'), mobile: 'title' },
    { key: 'nickname', title: t('ragchannel.users.nickname'), mobile: 'sub', render: (r) => r.nickname || '—' },
    {
      key: 'boundUserId',
      title: t('ragchannel.field.boundUser'),
      mobile: 'normal',
      render: (r) => r.boundUserId || '—',
    },
    { key: 'updatedAt', title: t('ragchannel.field.updatedAt'), mobile: 'hidden', width: 180 },
  ]

  return (
    <>
      <ChannelPicker
        value={channelId}
        onChange={(v) => {
          setChannelId(v)
          setPage(1)
          setSelected([])
        }}
      />

      <FilterBar
        onSearch={() => {
          setFilters(draft)
          setPage(1)
          setSelected([])
        }}
        onReset={() => {
          setDraft({})
          setFilters({})
          setPage(1)
          setSelected([])
        }}
      >
        <Input
          className="md:w-56"
          value={draft.keyword ?? ''}
          onChange={(e) => setDraft((d) => ({ ...d, keyword: e.target.value }))}
          placeholder={t('ragchannel.users.searchPlaceholder')}
          aria-label={t('common.keyword')}
        />
      </FilterBar>

      {channelId ? (
        <DataTable
          columns={columns}
          data={data?.list ?? []}
          rowKey="id"
          loading={isLoading}
          columnSettingsKey="ragchannel-user-list"
          pagination={{
            page,
            pageSize,
            total: data?.total ?? 0,
            onChange: (p, s) => {
              setPage(p)
              setPageSize(s)
            },
          }}
          selection={{ selected, onChange: setSelected }}
          batchActions={(ids) => (
            <Can perm="ragchannel:edit">
              <Button variant="destructive" size="sm" onClick={() => onUnbind(ids)}>
                <Unlink aria-hidden="true" />
                {t('ragchannel.users.unbind')}
              </Button>
            </Can>
          )}
          emptyText={t('ragchannel.users.empty')}
          rowActions={(r) => (
            <Can perm="ragchannel:edit">
              <Button variant="ghost" size="icon" aria-label={t('ragchannel.users.edit')} onClick={() => openEdit(r)}>
                <Pencil aria-hidden="true" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="text-destructive"
                aria-label={t('ragchannel.users.unbind')}
                onClick={() => onUnbind([r.id])}
              >
                <Unlink aria-hidden="true" />
              </Button>
            </Can>
          )}
        />
      ) : (
        <p className="text-sm text-muted-foreground">{t('ragchannel.users.pickChannelHint')}</p>
      )}

      {channelId ? (
        <RagchannelUserDialog open={dialogOpen} onOpenChange={setDialogOpen} channelId={channelId} editing={editing} />
      ) : null}
    </>
  )
}