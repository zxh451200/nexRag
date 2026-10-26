import { useState } from 'react'
import { Network, RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { useKbList } from '@/pages/ragkb/api'
import {
  useBuildGraph,
  useGraphEntities,
  useGraphRelations,
  useGraphStats,
  type GraphBuildResult,
  type GraphEntity,
  type GraphRelation,
} from './api'

export default function GraphTab() {
  const { t } = useTranslation()
  const kbs = useKbList({ page: 1, pageSize: 200 })
  const [kbId, setKbId] = useState('')
  const [keyword, setKeyword] = useState('')
  const [draft, setDraft] = useState('')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [relPage, setRelPage] = useState(1)
  const [relPageSize, setRelPageSize] = useState(10)
  const [lastBuild, setLastBuild] = useState<GraphBuildResult | null>(null)

  const stats = useGraphStats(kbId)
  const entities = useGraphEntities(kbId, { page, pageSize, keyword })
  const relations = useGraphRelations(kbId, { page: relPage, pageSize: relPageSize })
  const build = useBuildGraph()

  const onBuild = async () => {
    if (!kbId) return
    try {
      const res = await build.mutateAsync(kbId)
      setLastBuild(res)
      if (res.note) toast.info(res.note)
      else toast.success(t('ragops.graph.buildDone', { entities: res.entities, relations: res.relations }))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const onSelect = (id: string) => {
    setKbId(id)
    setKeyword('')
    setDraft('')
    setPage(1)
    setRelPage(1)
    setLastBuild(null)
  }

  const entityCols: Column<GraphEntity>[] = [
    { key: 'name', title: t('ragops.graph.entity'), mobile: 'title' },
    { key: 'mentions', title: t('ragops.graph.mentions'), render: (r) => <span className="tabular-nums">{r.mentions}</span> },
  ]
  const relationCols: Column<GraphRelation>[] = [
    { key: 'source', title: t('ragops.graph.source'), mobile: 'title' },
    { key: 'target', title: t('ragops.graph.target'), mobile: 'sub' },
    { key: 'relation', title: t('ragops.graph.relation'), mobile: 'hidden' },
    { key: 'weight', title: t('ragops.graph.weight'), mobile: 'hidden', render: (r) => <span className="tabular-nums">{r.weight}</span> },
  ]

  return (
    <div className="space-y-5">
      <div className="rounded-lg border p-4">
        <h3 className="text-sm font-semibold">{t('ragops.graph.title')}</h3>
        <p className="mt-1 text-sm text-muted-foreground">{t('ragops.graph.description')}</p>
        <div className="mt-3 flex flex-col gap-2 sm:flex-row sm:items-end">
          <label className="block flex-1 space-y-1.5">
            <span className="text-sm font-medium">{t('ragops.graph.kb')}</span>
            <Select value={kbId} onValueChange={onSelect}>
              <SelectTrigger><SelectValue placeholder={t('common.pleaseSelect')} /></SelectTrigger>
              <SelectContent>
                {(kbs.data?.list ?? []).map((k) => (
                  <SelectItem key={k.id} value={k.id}>{k.name}</SelectItem>
                ))}
              </SelectContent>
            </Select>
          </label>
          <Can perm="ragops:edit">
            <Button className="min-h-11" disabled={!kbId || build.isPending} onClick={() => void onBuild()}>
              <RefreshCw aria-hidden="true" className={build.isPending ? 'animate-spin' : undefined} />
              {build.isPending ? t('common.loading') : t('ragops.graph.build')}
            </Button>
          </Can>
        </div>
        {!kbId ? <p className="mt-2 text-sm text-muted-foreground">{t('ragops.graph.selectHint')}</p> : null}
        {lastBuild && !lastBuild.note ? (
          <p className="mt-2 text-sm text-muted-foreground">
            {t('ragops.graph.buildSummary', { chunks: lastBuild.chunks, entities: lastBuild.entities, relations: lastBuild.relations })}
          </p>
        ) : null}
        {lastBuild?.note ? <p className="mt-2 text-sm text-muted-foreground">{lastBuild.note}</p> : null}
      </div>

      <div className="grid grid-cols-2 gap-3">
        <div className="rounded-lg border p-3">
          <div className="text-xs font-medium text-muted-foreground">{t('ragops.graph.entityCount')}</div>
          <div className="mt-1 text-xl font-semibold tabular-nums">{stats.data?.entities ?? 0}</div>
        </div>
        <div className="rounded-lg border p-3">
          <div className="text-xs font-medium text-muted-foreground">{t('ragops.graph.relationCount')}</div>
          <div className="mt-1 text-xl font-semibold tabular-nums">{stats.data?.relations ?? 0}</div>
        </div>
      </div>

      <div className="space-y-2">
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <h4 className="text-sm font-semibold">{t('ragops.graph.entities')}</h4>
          <Input
            className="sm:ms-auto sm:w-64"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => { if (e.key === 'Enter') { setKeyword(draft.trim()); setPage(1) } }}
            placeholder={t('ragops.graph.searchEntity')}
            aria-label={t('ragops.graph.searchEntity')}
          />
          <Button variant="outline" className="min-h-11" onClick={() => { setKeyword(draft.trim()); setPage(1) }}>
            {t('common.search')}
          </Button>
        </div>
        <DataTable
          columns={entityCols}
          data={entities.data?.list ?? []}
          rowKey="id"
          loading={entities.isLoading}
          columnSettingsKey="ragops-graph-entities"
          emptyText={t('ragops.graph.emptyEntities')}
          pagination={{ page, pageSize, total: entities.data?.total ?? 0, onChange: (p, s) => { setPage(p); setPageSize(s) } }}
        />
      </div>

      <div className="space-y-2">
        <h4 className="text-sm font-semibold">{t('ragops.graph.relations')}</h4>
        <DataTable
          columns={relationCols}
          data={relations.data?.list ?? []}
          rowKey="id"
          loading={relations.isLoading}
          columnSettingsKey="ragops-graph-relations"
          emptyText={t('ragops.graph.emptyRelations')}
          pagination={{ page: relPage, pageSize: relPageSize, total: relations.data?.total ?? 0, onChange: (p, s) => { setRelPage(p); setRelPageSize(s) } }}
        />
      </div>

      <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <Network aria-hidden="true" className="size-3.5" />
        {t('ragops.graph.hint')}
      </p>
    </div>
  )
}
