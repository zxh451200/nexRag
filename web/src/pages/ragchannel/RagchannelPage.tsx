import { useEffect, useState } from 'react'
import { Copy, Download, Pencil, Plus, Trash2 } from 'lucide-react'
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
import { tokenStore } from '@/framework/request/http'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/framework/ui/tabs'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import {
  useBindingList,
  useChannelList,
  useDeleteBinding,
  useDeleteChannels,
  useMessageList,
  type Channel,
  type ChannelBinding,
  type ChannelMessage,
  type ChannelQuery,
} from './api'
import { RagchannelFormDialog } from './RagchannelFormDialog'
import { RagchannelBindingDialog } from './RagchannelBindingDialog'
import { RagchannelUsersTab } from './RagchannelUsersTab'

type TabKey = 'channels' | 'bindings' | 'messages' | 'users'

export default function RagchannelPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState<TabKey>('channels')

  return (
    <PageContainer>
      <PageHeader title={t('ragchannel.menu')} description={t('ragchannel.description')} />
      <Tabs value={tab} onValueChange={(v) => setTab(v as TabKey)}>
        <TabsList>
          <TabsTrigger value="channels">{t('ragchannel.tabs.channels')}</TabsTrigger>
          <TabsTrigger value="bindings">{t('ragchannel.tabs.bindings')}</TabsTrigger>
          <TabsTrigger value="messages">{t('ragchannel.tabs.messages')}</TabsTrigger>
          <TabsTrigger value="users">{t('ragchannel.tabs.users')}</TabsTrigger>
        </TabsList>
        <TabsContent value="channels" className="flex flex-col gap-4">
          <ChannelsTab />
        </TabsContent>
        <TabsContent value="bindings" className="flex flex-col gap-4">
          <BindingsTab />
        </TabsContent>
        <TabsContent value="messages" className="flex flex-col gap-4">
          <MessagesTab />
        </TabsContent>
        <TabsContent value="users" className="flex flex-col gap-4">
          <RagchannelUsersTab />
        </TabsContent>
      </Tabs>
    </PageContainer>
  )
}

function ChannelsTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<ChannelQuery>({})
  const [filters, setFilters] = useState<ChannelQuery>({})
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useChannelList({ ...filters, page, pageSize })
  const remove = useDeleteChannels()
  const [selected, setSelected] = useState<string[]>([])
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Channel | null>(null)

  const openForm = (row: Channel | null) => {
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

  const copyCallback = async (row: Channel) => {
    const url = `${window.location.origin}${row.callbackUrl}`
    try {
      await navigator.clipboard.writeText(url)
      toast.success(t('common.copySuccess'))
    } catch {
      toast.error(url)
    }
  }

  const columns: Column<Channel>[] = [
    { key: 'name', title: t('ragchannel.field.name'), mobile: 'title' },
    {
      key: 'provider',
      title: t('ragchannel.field.provider'),
      width: 120,
      mobile: 'sub',
      render: (r) => <Badge variant="secondary">{t(`ragchannel.provider.${r.provider}`, { defaultValue: r.provider })}</Badge>,
    },
    { key: 'appId', title: t('ragchannel.field.appId'), mobile: 'normal' },
    {
      key: 'enabled',
      title: t('ragchannel.field.enabled'),
      width: 100,
      render: (r) => (
        <Badge variant={r.enabled ? 'success' : 'outline'}>
          {r.enabled ? t('ragchannel.status.on') : t('ragchannel.status.off')}
        </Badge>
      ),
    },
    {
      key: 'callbackUrl',
      title: t('ragchannel.field.callbackUrl'),
      mobile: 'hidden',
      render: (r) => (
        <div className="flex items-center gap-2">
          <code className="max-w-[28rem] truncate text-xs text-muted-foreground">{`${window.location.origin}${r.callbackUrl}`}</code>
          <Button variant="ghost" size="icon" aria-label={t('common.copy')} onClick={() => copyCallback(r)}>
            <Copy aria-hidden="true" />
          </Button>
        </div>
      ),
    },
  ]

  return (
    <>
      <div className="flex justify-end">
        <Can perm="ragchannel:edit">
          <Button onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragchannel.action.add')}
          </Button>
        </Can>
      </div>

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
          placeholder={t('ragchannel.searchPlaceholder')}
          aria-label={t('common.keyword')}
        />
      </FilterBar>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragchannel-list"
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
          <Can perm="ragchannel:delete">
            <Button variant="destructive" size="sm" onClick={() => onDelete(ids)}>
              <Trash2 aria-hidden="true" />
              {t('common.delete')}
            </Button>
          </Can>
        )}
        emptyText={t('ragchannel.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragchannel:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragchannel:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete([r.id])}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      <RagchannelFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
    </>
  )
}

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

function BindingsTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const { data: channelData } = useChannelList({ page: 1, pageSize: 100 })
  const [channelId, setChannelId] = useState('')
  const { data, isLoading } = useBindingList(channelId || undefined)
  const remove = useDeleteBinding(channelId || undefined)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<ChannelBinding | null>(null)

  useEffect(() => {
    if (!channelId && channelData?.list?.length) setChannelId(channelData.list[0].id)
  }, [channelId, channelData])

  const openForm = (row: ChannelBinding | null) => {
    setEditing(row)
    setDialogOpen(true)
  }

  const onDelete = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const columns: Column<ChannelBinding>[] = [
    { key: 'appName', title: t('ragchannel.binding.appName'), mobile: 'title', render: (r) => r.appName || r.appId },
    { key: 'appId', title: t('ragchannel.binding.appId'), mobile: 'normal' },
    {
      key: 'enabled',
      title: t('ragchannel.field.enabled'),
      width: 100,
      render: (r) => (
        <Badge variant={r.enabled ? 'success' : 'outline'}>
          {r.enabled ? t('ragchannel.status.on') : t('ragchannel.status.off')}
        </Badge>
      ),
    },
  ]

  return (
    <>
      <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
        <ChannelPicker value={channelId} onChange={setChannelId} />
        <Can perm="ragchannel:edit">
          <Button disabled={!channelId} onClick={() => openForm(null)}>
            <Plus aria-hidden="true" />
            {t('ragchannel.binding.add')}
          </Button>
        </Can>
      </div>

      <DataTable
        columns={columns}
        data={data ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragchannel-binding-list"
        emptyText={t('ragchannel.binding.empty')}
        rowActions={(r) => (
          <>
            <Can perm="ragchannel:edit">
              <Button variant="ghost" size="icon" aria-label={t('common.edit')} onClick={() => openForm(r)}>
                <Pencil aria-hidden="true" />
              </Button>
            </Can>
            <Can perm="ragchannel:delete">
              <Button variant="ghost" size="icon" className="text-destructive" aria-label={t('common.delete')} onClick={() => onDelete(r.id)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </Can>
          </>
        )}
      />

      {channelId ? (
        <RagchannelBindingDialog open={dialogOpen} onOpenChange={setDialogOpen} channelId={channelId} editing={editing} />
      ) : null}
    </>
  )
}

function MessagesTab() {
  const { t } = useTranslation()
  const { data: channelData } = useChannelList({ page: 1, pageSize: 100 })
  const [channelId, setChannelId] = useState('')
  const [direction, setDirection] = useState('')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const { data, isLoading } = useMessageList(channelId || undefined, { direction: direction || undefined, page, pageSize })

  // 媒体下载走带鉴权的 fetch（对象存储字节不经浏览器直链），再触发浏览器保存。
  const onDownload = async (m: ChannelMessage) => {
    try {
      const res = await fetch(`/api/v1/ragchannels/${m.channelId}/messages/${m.id}/media`, {
        headers: { Authorization: `Bearer ${tokenStore.access ?? ''}` },
      })
      if (!res.ok) throw new Error(String(res.status))
      const blob = await res.blob()
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = m.mediaName || 'media'
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(url)
    } catch {
      toast.error(t('ragchannel.message.downloadFailed'))
    }
  }

  useEffect(() => {
    if (!channelId && channelData?.list?.length) setChannelId(channelData.list[0].id)
  }, [channelId, channelData])

  const columns: Column<ChannelMessage>[] = [
    {
      key: 'direction',
      title: t('ragchannel.message.direction'),
      width: 90,
      render: (r) => (
        <Badge variant={r.direction === 'out' ? 'success' : 'secondary'}>
          {t(`ragchannel.message.dir.${r.direction}`, { defaultValue: r.direction })}
        </Badge>
      ),
    },
    { key: 'externalUserId', title: t('ragchannel.message.externalUser'), mobile: 'sub' },
    { key: 'content', title: t('ragchannel.message.content'), mobile: 'title' },
    {
      key: 'media',
      title: t('ragchannel.message.media'),
      mobile: 'hidden',
      render: (r) =>
        r.mediaKind ? (
          <span className="flex flex-row items-center gap-2">
            <Badge variant="outline">{t(`ragchannel.message.mediaKind.${r.mediaKind}`, { defaultValue: r.mediaKind })}</Badge>
            <span className="max-w-40 truncate text-xs text-muted-foreground">{r.mediaName || '-'}</span>
            {r.mediaKey ? (
              <Button variant="ghost" size="sm" className="min-h-9" onClick={() => void onDownload(r)}>
                <Download aria-hidden="true" />
                {t('ragchannel.message.download')}
              </Button>
            ) : (
              <span className="text-xs text-muted-foreground">{t('ragchannel.message.mediaNoBlob')}</span>
            )}
          </span>
        ) : null,
    },
    { key: 'status', title: t('ragchannel.message.status'), mobile: 'hidden', width: 110 },
  ]

  return (
    <>
      <div className="flex flex-col gap-3 md:flex-row md:items-center">
        <ChannelPicker value={channelId} onChange={setChannelId} />
        <Select
          value={direction || 'all'}
          onValueChange={(v) => {
            setDirection(v === 'all' ? '' : v)
            setPage(1)
          }}
        >
          <SelectTrigger className="md:w-40">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t('ragchannel.message.allDirections')}</SelectItem>
            <SelectItem value="in">{t('ragchannel.message.dir.in')}</SelectItem>
            <SelectItem value="out">{t('ragchannel.message.dir.out')}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <DataTable
        columns={columns}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        columnSettingsKey="ragchannel-message-list"
        pagination={{
          page,
          pageSize,
          total: data?.total ?? 0,
          onChange: (p, s) => {
            setPage(p)
            setPageSize(s)
          },
        }}
        emptyText={t('ragchannel.message.empty')}
      />
    </>
  )
}