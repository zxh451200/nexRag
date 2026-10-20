import { useCallback, useEffect, useMemo, useState, type DragEvent, type ReactNode } from 'react'
import {
  Background,
  Controls,
  MarkerType,
  MiniMap,
  ReactFlow,
  ReactFlowProvider,
  addEdge,
  useEdgesState,
  useNodesState,
  useReactFlow,
  type Edge,
  type OnConnect,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { ArrowLeft, GitBranch, History, Play, Plus, Save, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Input } from '@/framework/ui/input'
import { Label } from '@/framework/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import { Skeleton } from '@/framework/ui/skeleton'
import { Switch } from '@/framework/ui/switch'
import { Textarea } from '@/framework/ui/textarea'
import {
  useRunDetail,
  useRunWorkflow,
  useSaveWorkflow,
  useValidateWorkflow,
  useWorkflow,
  useWorkflowRuns,
  type NodeRun,
  type RunDetail,
  type WorkflowGraph,
} from './api'
import { RunResultsContext, nodeMeta, nodeTypes, paletteKinds, mapToLines, linesToMap, type RagFlowNode } from './RagorchNode'
import { RagorchVersionsDialog } from './RagorchVersionsDialog'

const statusVariant: Record<string, 'success' | 'destructive' | 'secondary' | 'warning'> = {
  success: 'success',
  failed: 'destructive',
  skipped: 'secondary',
  pending: 'warning',
  running: 'warning',
}

function toFlowNodes(g?: WorkflowGraph): RagFlowNode[] {
  const list = g && Array.isArray(g.nodes) ? g.nodes : []
  return list.map((n, i) => ({
    id: n.id,
    type: n.type,
    position: n.position ?? { x: 60 + (i % 4) * 240, y: 60 + Math.floor(i / 4) * 140 },
    data: (n.data ?? {}) as Record<string, unknown>,
  }))
}

function toFlowEdges(g?: WorkflowGraph): Edge[] {
  const list = g && Array.isArray(g.edges) ? g.edges : []
  return list.map((e) => ({
    id: e.id,
    source: e.source,
    target: e.target,
    sourceHandle: e.sourceHandle ?? undefined,
    markerEnd: { type: MarkerType.ArrowClosed },
  }))
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1">
      <Label className="text-xs text-muted-foreground">{label}</Label>
      {children}
    </div>
  )
}

function resultToMap(run: RunDetail | null | undefined): Record<string, NodeRun> {
  const map: Record<string, NodeRun> = {}
  if (run && Array.isArray(run.nodes)) run.nodes.forEach((n) => { map[n.nodeId] = n })
  return map
}

function EditorInner({ id, onBack }: { id: string; onBack: () => void }) {
  const { t } = useTranslation()
  const { data, isLoading } = useWorkflow(id)
  const save = useSaveWorkflow()
  const validate = useValidateWorkflow()
  const runMutation = useRunWorkflow()
  const { screenToFlowPosition } = useReactFlow()

  const [nodes, setNodes, onNodesChange] = useNodesState<RagFlowNode>([])
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([])
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [name, setName] = useState('')
  const [results, setResults] = useState<Record<string, NodeRun>>({})
  const [run, setRun] = useState<RunDetail | null>(null)
  const [runDialog, setRunDialog] = useState(false)
  const [historyDialog, setHistoryDialog] = useState(false)
  const [versionsOpen, setVersionsOpen] = useState(false)
  const [historyRunId, setHistoryRunId] = useState<string | undefined>(undefined)
  const [question, setQuestion] = useState('')
  const [headersText, setHeadersText] = useState('{}')

  useEffect(() => {
    if (!data) return
    setName(data.name)
    setNodes(toFlowNodes(data.graph))
    setEdges(toFlowEdges(data.graph))
  }, [data, setNodes, setEdges])

  const selected = useMemo(() => nodes.find((n) => n.id === selectedId) ?? null, [nodes, selectedId])
  const selectedKind = selected?.type ?? ''
  const data2 = (selected?.data ?? {}) as Record<string, unknown>

  useEffect(() => {
    setHeadersText(JSON.stringify((data2.headers as Record<string, unknown>) ?? {}, null, 0))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedId])

  const updateData = useCallback((patch: Record<string, unknown>) => {
    if (!selectedId) return
    setNodes((ns) => ns.map((n) => (n.id === selectedId ? { ...n, data: { ...n.data, ...patch } } : n)))
  }, [selectedId, setNodes])

  const buildGraph = useCallback((): WorkflowGraph => ({
    nodes: nodes.map((n) => ({
      id: n.id,
      type: n.type ?? 'default',
      data: (n.data ?? {}) as Record<string, unknown>,
      position: { x: Math.round(n.position.x), y: Math.round(n.position.y) },
    })),
    edges: edges.map((e) => ({ id: e.id, source: e.source, target: e.target, sourceHandle: e.sourceHandle ?? undefined })),
  }), [nodes, edges])

  const persist = useCallback(async () => {
    await save.mutateAsync({ id, data: { name, graph: buildGraph() } })
  }, [save, id, name, buildGraph])

  const loadGraph = useCallback((g: WorkflowGraph) => {
    setNodes(toFlowNodes(g))
    setEdges(toFlowEdges(g))
  }, [setNodes, setEdges])

  const onConnect: OnConnect = useCallback((c) => {
    setEdges((eds) => addEdge({
      ...c,
      id: 'e_' + c.source + '_' + (c.sourceHandle ?? '') + '_' + c.target + '_' + Date.now().toString(36),
      markerEnd: { type: MarkerType.ArrowClosed },
    }, eds))
  }, [setEdges])

  const addNode = useCallback((kind: string, position?: { x: number; y: number }) => {
    const meta = nodeMeta[kind]
    if (!meta) return
    const node: RagFlowNode = {
      id: 'n_' + kind.replace(/-/g, '') + '_' + Date.now().toString(36) + Math.floor(Math.random() * 1000).toString(36),
      type: kind,
      position: position ?? { x: 80 + Math.random() * 240, y: 80 + Math.random() * 220 },
      data: { ...meta.defaults },
    }
    setNodes((ns) => ns.concat(node))
    setSelectedId(node.id)
  }, [setNodes])

  const onDrop = useCallback((event: DragEvent) => {
    event.preventDefault()
    const kind = event.dataTransfer.getData('application/ragorch-node')
    if (!kind || !nodeMeta[kind]) return
    addNode(kind, screenToFlowPosition({ x: event.clientX, y: event.clientY }))
  }, [addNode, screenToFlowPosition])

  const onDragOver = useCallback((event: DragEvent) => {
    event.preventDefault()
    event.dataTransfer.dropEffect = 'move'
  }, [])

  const onValidateClick = async () => {
    try {
      await persist()
      const res = await validate.mutateAsync(id)
      if (res.ok) toast.success(t('ragorch.editor.validateOk', { count: res.nodeCount }))
      else toast.error(res.errors.join('；'))
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  const onRunClick = async () => {
    try {
      await persist()
      const res = await runMutation.mutateAsync({ id, inputs: { question } })
      setRun(res)
      setResults(resultToMap(res))
      setRunDialog(false)
      if (res.status === 'success') toast.success(t('ragorch.editor.runOk'))
      else toast.error(res.error || t('ragorch.editor.runFailed'))
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  const onSaveClick = async () => {
    try {
      await persist()
      toast.success(t('common.operateSuccess'))
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  }

  const history = useWorkflowRuns(historyDialog ? id : undefined, 1, 20)
  const runDetail = useRunDetail(historyRunId)

  useEffect(() => {
    if (runDetail.data) {
      setRun(runDetail.data)
      setResults(resultToMap(runDetail.data))
      setHistoryDialog(false)
      setHistoryRunId(undefined)
    }
  }, [runDetail.data])

  if (isLoading) {
    return (
      <div className="flex flex-col gap-3">
        <Skeleton className="h-10 w-64" />
        <Skeleton className="h-[70vh] w-full" />
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="ghost" size="sm" onClick={onBack}>
          <ArrowLeft aria-hidden="true" />
          {t('ragorch.editor.back')}
        </Button>
        <Input
          className="w-full md:w-64"
          value={name}
          onChange={(e) => setName(e.target.value)}
          aria-label={t('ragorch.field.name')}
        />
        <div className="ms-auto flex flex-wrap items-center gap-2">
          <Can perm="ragorch:edit">
            <Button variant="outline" onClick={() => setVersionsOpen(true)}>
              <GitBranch aria-hidden="true" />
              {t('ragorch.version.open')}
            </Button>
            <Button variant="outline" onClick={() => setHistoryDialog(true)}>
              <History aria-hidden="true" />
              {t('ragorch.editor.history')}
            </Button>
            <Button variant="outline" onClick={onValidateClick} disabled={validate.isPending}>
              <ShieldCheck aria-hidden="true" />
              {t('ragorch.editor.validate')}
            </Button>
            <Button variant="outline" onClick={() => setRunDialog(true)}>
              <Play aria-hidden="true" />
              {t('ragorch.editor.run')}
            </Button>
            <Button onClick={onSaveClick} disabled={save.isPending}>
              <Save aria-hidden="true" />
              {t('common.save')}
            </Button>
          </Can>
        </div>
      </div>

      <div className="flex flex-col gap-3 lg:flex-row">
        <div className="flex shrink-0 flex-row flex-wrap gap-2 lg:w-52 lg:flex-col lg:flex-nowrap">
          <p className="w-full text-xs font-medium text-muted-foreground">{t('ragorch.editor.palette')}</p>
          {paletteKinds.map((kind) => {
            const meta = nodeMeta[kind]
            const Icon = meta.icon
            return (
              <button
                key={kind}
                type="button"
                draggable
                onDragStart={(e) => {
                  e.dataTransfer.setData('application/ragorch-node', kind)
                  e.dataTransfer.effectAllowed = 'move'
                }}
                onClick={() => addNode(kind)}
                className="flex items-center gap-2 rounded-md border border-border bg-background px-3 py-2 text-xs text-foreground hover:bg-accent hover:text-accent-foreground"
              >
                <Icon className="h-3.5 w-3.5 text-primary" aria-hidden="true" />
                {t(meta.labelKey)}
                <Plus className="ms-auto h-3 w-3 opacity-50" aria-hidden="true" />
              </button>
            )
          })}
        </div>

        <div className="h-[70vh] min-h-[420px] flex-1 overflow-hidden rounded-md border border-border" onDrop={onDrop} onDragOver={onDragOver}>
          <RunResultsContext.Provider value={results}>
            <ReactFlow
              nodes={nodes}
              edges={edges}
              onNodesChange={onNodesChange}
              onEdgesChange={onEdgesChange}
              onConnect={onConnect}
              nodeTypes={nodeTypes}
              onNodeClick={(_, node) => setSelectedId(node.id)}
              onPaneClick={() => setSelectedId(null)}
              defaultEdgeOptions={{ markerEnd: { type: MarkerType.ArrowClosed } }}
              fitView
            >
              <Background />
              <Controls />
              <MiniMap pannable zoomable />
            </ReactFlow>
          </RunResultsContext.Provider>
        </div>

        <div className="flex flex-col gap-3 lg:w-80">
          <div className="rounded-md border border-border bg-background p-3">
            <p className="mb-2 text-xs font-medium text-muted-foreground">{t('ragorch.editor.properties')}</p>
            {!selected ? (
              <p className="text-xs text-muted-foreground">{t('ragorch.editor.selectNode')}</p>
            ) : (
              <div className="flex flex-col gap-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate text-sm font-medium text-foreground">{nodeMeta[selectedKind] ? t(nodeMeta[selectedKind].labelKey) : selectedKind}</span>
                  <Badge variant="outline">{selected.id}</Badge>
                </div>

                {selectedKind === 'llm' ? (
                  <>
                    <Field label={t('ragorch.field.prompt')}>
                      <Textarea value={String(data2.prompt ?? '')} onChange={(e) => updateData({ prompt: e.target.value })} />
                    </Field>
                    <Field label={t('ragorch.field.system')}>
                      <Textarea value={String(data2.system ?? '')} onChange={(e) => updateData({ system: e.target.value })} />
                    </Field>
                    <Field label={t('ragorch.field.model')}>
                      <Input value={String(data2.model ?? '')} onChange={(e) => updateData({ model: e.target.value })} />
                    </Field>
                    <div className="grid grid-cols-2 gap-2">
                      <Field label={t('ragorch.field.temperature')}>
                        <Input type="number" step="0.1" value={String(data2.temperature ?? 0)} onChange={(e) => updateData({ temperature: Number(e.target.value) })} />
                      </Field>
                      <Field label={t('ragorch.field.maxTokens')}>
                        <Input type="number" value={String(data2.maxTokens ?? 0)} onChange={(e) => updateData({ maxTokens: Number(e.target.value) })} />
                      </Field>
                    </div>
                  </>
                ) : null}

                {selectedKind === 'knowledge-retrieval' ? (
                  <>
                    <Field label={t('ragorch.field.query')}>
                      <Textarea value={String(data2.query ?? '')} onChange={(e) => updateData({ query: e.target.value })} />
                    </Field>
                    <Field label={t('ragorch.field.kbIds')}>
                      <Input
                        value={Array.isArray(data2.kbIds) ? (data2.kbIds as string[]).join(',') : String(data2.kbIds ?? '')}
                        onChange={(e) => updateData({ kbIds: e.target.value.split(',').map((s) => s.trim()).filter(Boolean) })}
                        placeholder="1880000000000000001, ..."
                      />
                    </Field>
                    <div className="grid grid-cols-2 gap-2">
                      <Field label={t('ragorch.field.topK')}>
                        <Input type="number" value={String(data2.topK ?? 5)} onChange={(e) => updateData({ topK: Number(e.target.value) })} />
                      </Field>
                      <Field label={t('ragorch.field.similarity')}>
                        <Input type="number" step="0.05" value={String(data2.similarity ?? 0)} onChange={(e) => updateData({ similarity: Number(e.target.value) })} />
                      </Field>
                    </div>
                    <label className="flex items-center justify-between gap-2 text-xs">
                      <span className="text-muted-foreground">{t('ragorch.field.rerank')}</span>
                      <Switch checked={Boolean(data2.rerank)} onCheckedChange={(v) => updateData({ rerank: v })} />
                    </label>
                  </>
                ) : null}

                {selectedKind === 'rerank' ? (
                  <>
                    <Field label={t('ragorch.field.query')}>
                      <Textarea value={String(data2.query ?? '')} onChange={(e) => updateData({ query: e.target.value })} />
                    </Field>
                    <Field label={t('ragorch.field.source')}>
                      <Input value={String(data2.source ?? '')} onChange={(e) => updateData({ source: e.target.value })} placeholder="retrieval_1" />
                    </Field>
                    <Field label={t('ragorch.field.topN')}>
                      <Input type="number" value={String(data2.topN ?? 5)} onChange={(e) => updateData({ topN: Number(e.target.value) })} />
                    </Field>
                  </>
                ) : null}

                {selectedKind === 'question-classifier' ? (
                  <>
                    <Field label={t('ragorch.field.input')}>
                      <Textarea value={String(data2.input ?? '')} onChange={(e) => updateData({ input: e.target.value })} />
                    </Field>
                    <Field label={t('ragorch.field.classes')}>
                      <Input
                        value={Array.isArray(data2.classes) ? (data2.classes as string[]).join(',') : String(data2.classes ?? '')}
                        onChange={(e) => updateData({ classes: e.target.value.split(',').map((s) => s.trim()).filter(Boolean) })}
                        placeholder="咨询, 投诉, 其它"
                      />
                    </Field>
                  </>
                ) : null}

                {selectedKind === 'condition' ? (
                  <>
                    <Field label={t('ragorch.field.left')}>
                      <Input value={String(data2.left ?? '')} onChange={(e) => updateData({ left: e.target.value })} placeholder="{{llm_1.text}}" />
                    </Field>
                    <Field label={t('ragorch.field.op')}>
                      <Select value={String(data2.op ?? 'eq')} onValueChange={(v) => updateData({ op: v })}>
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="eq">eq</SelectItem>
                          <SelectItem value="neq">neq</SelectItem>
                          <SelectItem value="gt">gt</SelectItem>
                          <SelectItem value="lt">lt</SelectItem>
                          <SelectItem value="contains">contains</SelectItem>
                        </SelectContent>
                      </Select>
                    </Field>
                    <Field label={t('ragorch.field.right')}>
                      <Input value={String(data2.right ?? '')} onChange={(e) => updateData({ right: e.target.value })} />
                    </Field>
                  </>
                ) : null}

                {selectedKind === 'template' ? (
                  <Field label={t('ragorch.field.template')}>
                    <Textarea value={String(data2.template ?? '')} onChange={(e) => updateData({ template: e.target.value })} placeholder="{{question}}" />
                  </Field>
                ) : null}

                {selectedKind === 'http-request' ? (
                  <>
                    <Field label={t('ragorch.field.url')}>
                      <Input value={String(data2.url ?? '')} onChange={(e) => updateData({ url: e.target.value })} placeholder="https://api.example.com/x" />
                    </Field>
                    <Field label={t('ragorch.field.method')}>
                      <Select value={String(data2.method ?? 'GET')} onValueChange={(v) => updateData({ method: v })}>
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="GET">GET</SelectItem>
                          <SelectItem value="POST">POST</SelectItem>
                          <SelectItem value="PUT">PUT</SelectItem>
                          <SelectItem value="DELETE">DELETE</SelectItem>
                        </SelectContent>
                      </Select>
                    </Field>
                    <Field label={t('ragorch.field.headers')}>
                      <Textarea
                        value={headersText}
                        onChange={(e) => setHeadersText(e.target.value)}
                        onBlur={() => {
                          try {
                            updateData({ headers: JSON.parse(headersText || '{}') })
                          } catch {
                            toast.error(t('ragorch.editor.badJson'))
                          }
                        }}
                        placeholder={'{"Content-Type":"application/json"}'}
                      />
                    </Field>
                    <Field label={t('ragorch.field.body')}>
                      <Textarea value={String(data2.body ?? '')} onChange={(e) => updateData({ body: e.target.value })} />
                    </Field>
                  </>
                ) : null}

                {selectedKind === 'end' ? (
                  <Field label={t('ragorch.field.output')}>
                    <Textarea value={String(data2.output ?? '')} onChange={(e) => updateData({ output: e.target.value })} placeholder="{{question}}" />
                  </Field>
                ) : null}

                {selectedKind === 'answer' ? (
                  <Field label={t('ragorch.field.template')}>
                    <Textarea value={String(data2.template ?? '')} onChange={(e) => updateData({ template: e.target.value })} placeholder="{{llm_1.text}}" />
                  </Field>
                ) : null}

                {selectedKind === 'assign' ? (
                  <Field label={t('ragorch.field.assignments')}>
                    <Textarea
                      value={mapToLines(data2.assignments)}
                      onChange={(e) => updateData({ assignments: linesToMap(e.target.value) })}
                      placeholder={'greeting=你好 {{question}}'}
                    />
                  </Field>
                ) : null}

                {selectedKind === 'code' ? (
                  <Field label={t('ragorch.field.code')}>
                    <Textarea value={String(data2.code ?? '')} onChange={(e) => updateData({ code: e.target.value })} placeholder="{{ upper .question }}" />
                  </Field>
                ) : null}

                {selectedKind === 'iteration' ? (
                  <>
                    <Field label={t('ragorch.field.input')}>
                      <Textarea value={String(data2.input ?? '')} onChange={(e) => updateData({ input: e.target.value })} placeholder="{{input.list}}" />
                    </Field>
                    <Field label={t('ragorch.field.template')}>
                      <Input value={String(data2.template ?? '')} onChange={(e) => updateData({ template: e.target.value })} placeholder="{{item}}" />
                    </Field>
                    <Field label={t('ragorch.field.workflowId')}>
                      <Input value={String(data2.workflowId ?? '')} onChange={(e) => updateData({ workflowId: e.target.value })} placeholder="(可选) 子流程 ID" />
                    </Field>
                  </>
                ) : null}

                {selectedKind === 'tool' ? (
                  <>
                    <Field label={t('ragorch.field.toolId')}>
                      <Input value={String(data2.toolId ?? '')} onChange={(e) => updateData({ toolId: e.target.value })} />
                    </Field>
                    <Field label={t('ragorch.field.arguments')}>
                      <Textarea value={String(data2.arguments ?? '')} onChange={(e) => updateData({ arguments: e.target.value })} placeholder={'{"text":"{{question}}"}'} />
                    </Field>
                  </>
                ) : null}

                {selectedKind === 'subflow' ? (
                  <>
                    <Field label={t('ragorch.field.workflowId')}>
                      <Input value={String(data2.workflowId ?? '')} onChange={(e) => updateData({ workflowId: e.target.value })} />
                    </Field>
                    <Field label={t('ragorch.field.inputs')}>
                      <Textarea value={mapToLines(data2.inputs)} onChange={(e) => updateData({ inputs: linesToMap(e.target.value) })} placeholder={'question={{question}}'} />
                    </Field>
                  </>
                ) : null}

                {selectedKind === 'document-extractor' ? (
                  <>
                    <Field label={t('ragorch.field.content')}>
                      <Textarea value={String(data2.content ?? '')} onChange={(e) => updateData({ content: e.target.value })} />
                    </Field>
                    <Field label={t('ragorch.field.documentId')}>
                      <Input value={String(data2.documentId ?? '')} onChange={(e) => updateData({ documentId: e.target.value })} />
                    </Field>
                    <Field label={t('ragorch.field.format')}>
                      <Select value={String(data2.format ?? 'text')} onValueChange={(v) => updateData({ format: v })}>
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="text">text</SelectItem>
                          <SelectItem value="html">html</SelectItem>
                        </SelectContent>
                      </Select>
                    </Field>
                  </>
                ) : null}
                <div className="border-t border-border pt-2">
                  <p className="mb-2 text-[11px] text-muted-foreground">{t('ragorch.editor.advanced')}</p>
                  <div className="grid grid-cols-2 gap-2">
                    <Field label={t('ragorch.field.timeoutMs')}>
                      <Input type="number" value={String(data2.timeoutMs ?? '')} onChange={(e) => updateData({ timeoutMs: e.target.value === '' ? undefined : Number(e.target.value) })} />
                    </Field>
                    <Field label={t('ragorch.field.retries')}>
                      <Input type="number" value={String(data2.retries ?? 0)} onChange={(e) => updateData({ retries: Number(e.target.value) })} />
                    </Field>
                  </div>
                  <div className="mt-2">
                    <Field label={t('ragorch.field.onError')}>
                      <Select value={String(data2.onError ?? 'fail')} onValueChange={(v) => updateData({ onError: v })}>
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="fail">{t('ragorch.onError.fail')}</SelectItem>
                          <SelectItem value="continue">{t('ragorch.onError.continue')}</SelectItem>
                        </SelectContent>
                      </Select>
                    </Field>
                  </div>
                </div>
              </div>
            )}
          </div>

          {run ? (
            <div className="rounded-md border border-border bg-background p-3">
              <div className="mb-2 flex items-center justify-between gap-2">
                <span className="text-xs font-medium text-muted-foreground">{t('ragorch.editor.runResult')}</span>
                <Badge variant={statusVariant[run.status] ?? 'secondary'}>{t('ragorch.runStatus.' + run.status, { defaultValue: run.status })}</Badge>
              </div>
              <p className="text-xs text-muted-foreground">{t('ragorch.field.elapsed')}: {run.elapsedMs} ms</p>
              {run.error ? <p className="mt-1 text-xs text-destructive">{run.error}</p> : null}
              <div className="mt-2 flex flex-col gap-2">
                {run.nodes.map((n) => (
                  <div key={n.id} className="rounded-md border border-border p-2">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate text-xs font-medium text-foreground">{n.nodeId}</span>
                      <Badge variant={statusVariant[n.status] ?? 'secondary'}>{t('ragorch.runStatus.' + n.status, { defaultValue: n.status })}</Badge>
                    </div>
                    <p className="mt-1 text-[11px] text-muted-foreground">{n.elapsedMs} ms</p>
                    {n.error ? <p className="mt-1 text-[11px] text-destructive">{n.error}</p> : null}
                    <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-all text-[11px] text-muted-foreground">{JSON.stringify(n.output)}</pre>
                  </div>
                ))}
              </div>
            </div>
          ) : null}
        </div>
      </div>

      <ResponsiveDialog
        open={runDialog}
        onOpenChange={setRunDialog}
        title={t('ragorch.editor.runTitle')}
        footer={
          <>
            <Button variant="outline" onClick={() => setRunDialog(false)}>{t('common.cancel')}</Button>
            <Button onClick={onRunClick} disabled={runMutation.isPending}>{t('ragorch.editor.run')}</Button>
          </>
        }
      >
        <div className="flex flex-col gap-3">
          <Field label={t('ragorch.field.question')}>
            <Textarea value={question} onChange={(e) => setQuestion(e.target.value)} placeholder={t('ragorch.editor.questionPlaceholder')} />
          </Field>
        </div>
      </ResponsiveDialog>

      <ResponsiveDialog
        open={historyDialog}
        onOpenChange={setHistoryDialog}
        title={t('ragorch.editor.history')}
        size="lg"
      >
        <div className="flex flex-col gap-2">
          {history.isLoading ? <Skeleton className="h-24 w-full" /> : null}
          {history.data && history.data.list.length === 0 ? (
            <p className="text-xs text-muted-foreground">{t('ragorch.editor.noRuns')}</p>
          ) : null}
          {(history.data?.list ?? []).map((r) => (
            <button
              key={r.id}
              type="button"
              onClick={() => setHistoryRunId(r.id)}
              className="flex items-center justify-between gap-2 rounded-md border border-border px-3 py-2 text-start text-xs hover:bg-accent"
            >
              <span className="truncate text-muted-foreground">{r.createdAt}</span>
              <span className="text-muted-foreground">{r.elapsedMs} ms</span>
              <Badge variant={statusVariant[r.status] ?? 'secondary'}>{t('ragorch.runStatus.' + r.status, { defaultValue: r.status })}</Badge>
            </button>
          ))}
        </div>
      </ResponsiveDialog>
      <RagorchVersionsDialog
        open={versionsOpen}
        onOpenChange={setVersionsOpen}
        workflowId={id}
        onLoadGraph={loadGraph}
        onBeforeCreate={persist}
      />
    </div>
  )
}

/** 画布编辑器：左侧节点面板、中间 ReactFlow、右侧属性与运行结果。 */
export default function RagorchEditor({ id, onBack }: { id: string; onBack: () => void }) {
  return (
    <ReactFlowProvider>
      <EditorInner id={id} onBack={onBack} />
    </ReactFlowProvider>
  )
}
