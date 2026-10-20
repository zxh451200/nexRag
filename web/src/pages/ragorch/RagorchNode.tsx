import { createContext, useContext } from 'react'
import { Handle, Position, type Node, type NodeProps, type NodeTypes } from '@xyflow/react'
import { ArrowUpDown, Bot, Braces, Code, Database, FileText, Flag, Globe, Merge, MessageSquare, Play, Repeat, Shuffle, Sparkles, Variable, Workflow, Wrench } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Badge } from '@/framework/ui/badge'
import type { NodeRun } from './api'

/** 画布节点：data 直接是节点配置对象。 */
export type RagFlowNode = Node<Record<string, unknown>, string>

/** 运行结果按 nodeId 注入到节点组件里（不改动节点 data）。 */
export const RunResultsContext = createContext<Record<string, NodeRun>>({})
export const useRunResults = () => useContext(RunResultsContext)

export interface NodeKindMeta {
  kind: string
  labelKey: string
  icon: LucideIcon
  defaults: Record<string, unknown>
  summary: (data: Record<string, unknown>) => string
}

const snippet = (v: unknown, n = 36): string => {
  const s = v == null ? '' : String(v).replace(/\s+/g, ' ').trim()
  return s.length > n ? s.slice(0, n) + '…' : s
}

const listText = (v: unknown): string => (Array.isArray(v) ? v.join('、') : v == null ? '' : String(v))

/** 各类节点的元数据：标签、图标、默认 data、画布摘要。 */
export const nodeMeta: Record<string, NodeKindMeta> = {
  start: {
    kind: 'start', labelKey: 'ragorch.node.start', icon: Play, defaults: {},
    summary: () => '',
  },
  end: {
    kind: 'end', labelKey: 'ragorch.node.end', icon: Flag, defaults: { output: '' },
    summary: (d) => snippet(d.output) || '{{question}}',
  },
  llm: {
    kind: 'llm', labelKey: 'ragorch.node.llm', icon: Bot, defaults: { prompt: '', system: '', model: '', temperature: 0, maxTokens: 0 },
    summary: (d) => snippet(d.model) || snippet(d.prompt) || 'prompt',
  },
  'knowledge-retrieval': {
    kind: 'knowledge-retrieval', labelKey: 'ragorch.node.retrieval', icon: Database,
    defaults: { query: '', kbIds: [], topK: 5, similarity: 0, rerank: false },
    summary: (d) => listText(d.kbIds) + ' · topK ' + (d.topK ?? 5),
  },
  rerank: {
    kind: 'rerank', labelKey: 'ragorch.node.rerank', icon: ArrowUpDown, defaults: { query: '', source: '', topN: 5 },
    summary: (d) => snippet(d.source) || 'topN ' + (d.topN ?? 5),
  },
  'question-classifier': {
    kind: 'question-classifier', labelKey: 'ragorch.node.classifier', icon: Shuffle, defaults: { input: '', classes: [] },
    summary: (d) => listText(d.classes),
  },
  condition: {
    kind: 'condition', labelKey: 'ragorch.node.condition', icon: Sparkles, defaults: { left: '', op: 'eq', right: '' },
    summary: (d) => snippet(d.left) + ' ' + (d.op ?? 'eq') + ' ' + snippet(d.right),
  },
  template: {
    kind: 'template', labelKey: 'ragorch.node.template', icon: Braces, defaults: { template: '' },
    summary: (d) => snippet(d.template),
  },
  'http-request': {
    kind: 'http-request', labelKey: 'ragorch.node.http', icon: Globe, defaults: { url: '', method: 'GET', headers: {}, body: '', timeoutMs: 15000 },
    summary: (d) => (d.method ?? 'GET') + ' ' + snippet(d.url),
  },
  'variable-aggregator': {
    kind: 'variable-aggregator', labelKey: 'ragorch.node.aggregator', icon: Merge, defaults: {},
    summary: () => '',
  },
  answer: {
    kind: 'answer', labelKey: 'ragorch.node.answer', icon: MessageSquare, defaults: { template: '' },
    summary: (d) => snippet(d.template) || '{{question}}',
  },
  assign: {
    kind: 'assign', labelKey: 'ragorch.node.assign', icon: Variable, defaults: { assignments: {} },
    summary: (d) => listText(Object.keys((d.assignments as Record<string, unknown>) ?? {})),
  },
  code: {
    kind: 'code', labelKey: 'ragorch.node.code', icon: Code, defaults: { code: '' },
    summary: (d) => snippet(d.code),
  },
  iteration: {
    kind: 'iteration', labelKey: 'ragorch.node.iteration', icon: Repeat, defaults: { input: '', template: '{{item}}' },
    summary: (d) => snippet(d.input) || snippet(d.template),
  },
  tool: {
    kind: 'tool', labelKey: 'ragorch.node.tool', icon: Wrench, defaults: { toolId: '', arguments: '' },
    summary: (d) => snippet(d.toolId),
  },
  subflow: {
    kind: 'subflow', labelKey: 'ragorch.node.subflow', icon: Workflow, defaults: { workflowId: '', inputs: {} },
    summary: (d) => snippet(d.workflowId),
  },
  'document-extractor': {
    kind: 'document-extractor', labelKey: 'ragorch.node.docExtract', icon: FileText, defaults: { content: '', format: 'text' },
    summary: (d) => snippet(d.content) || snippet(d.documentId),
  },
}

/** 节点面板顺序。 */
export const paletteKinds: string[] = [
  'start', 'end', 'llm', 'knowledge-retrieval', 'rerank', 'question-classifier',
  'condition', 'template', 'variable-aggregator', 'answer', 'http-request',
  'assign', 'code', 'iteration', 'tool', 'subflow', 'document-extractor',
]

const statusVariant: Record<string, 'success' | 'destructive' | 'secondary' | 'warning'> = {
  success: 'success',
  failed: 'destructive',
  skipped: 'secondary',
  pending: 'warning',
  running: 'warning',
}

/** 自定义节点渲染：标题 + 摘要 + 运行状态徽标 + 连接柄。 */
function RagNode({ id, type, data, selected }: NodeProps<RagFlowNode>) {
  const { t } = useTranslation()
  const results = useRunResults()
  const kind = type ?? 'default'
  const meta = nodeMeta[kind]
  const Icon = meta?.icon
  const run = results[id]
  const isCondition = kind === 'condition'

  return (
    <div
      className={cn(
        'w-44 rounded-md border border-border bg-background px-3 py-2 text-xs text-foreground shadow-sm',
        selected && 'ring-2 ring-ring',
      )}
    >
      <div className="flex items-center gap-1.5">
        {Icon ? <Icon className="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" /> : null}
        <span className="truncate font-medium">{meta ? t(meta.labelKey) : kind}</span>
        {run ? (
          <Badge variant={statusVariant[run.status] ?? 'secondary'} className="ms-auto shrink-0">
            {t('ragorch.runStatus.' + run.status, { defaultValue: run.status })}
          </Badge>
        ) : null}
      </div>
      {meta ? <div className="mt-1 line-clamp-2 text-muted-foreground">{meta.summary(data ?? {})}</div> : null}

      {kind !== 'start' ? (
        <Handle type="target" position={Position.Left} className="!h-2 !w-2" />
      ) : null}
      {isCondition ? (
        <>
          <Handle id="true" type="source" position={Position.Right} style={{ top: '34%' }} className="!h-2 !w-2" />
          <Handle id="false" type="source" position={Position.Right} style={{ top: '72%' }} className="!h-2 !w-2" />
          <span className="absolute -end-1 top-[30%] text-[9px] leading-none text-muted-foreground">true</span>
          <span className="absolute -end-1 top-[68%] text-[9px] leading-none text-muted-foreground">false</span>
        </>
      ) : kind !== 'end' ? (
        <Handle type="source" position={Position.Right} className="!h-2 !w-2" />
      ) : null}
    </div>
  )
}

/** nodeTypes 必须稳定，故在模块级构造一次。 */
export const nodeTypes: NodeTypes = paletteKinds.reduce<NodeTypes>((acc, k) => {
  acc[k] = RagNode
  return acc
}, {})
/** 把 {key:value} 映射转成每行 key=value 的文本（供 assign / subflow.inputs 编辑）。 */
export const mapToLines = (v: unknown): string =>
  v && typeof v === 'object' && !Array.isArray(v)
    ? Object.entries(v as Record<string, unknown>).map(([k, val]) => k + '=' + String(val)).join('\n')
    : ''

/** 把每行 key=value 文本解析回 {key:value} 映射。 */
export const linesToMap = (text: string): Record<string, string> => {
  const out: Record<string, string> = {}
  for (const line of text.split('\n')) {
    const i = line.indexOf('=')
    if (i <= 0) continue
    const k = line.slice(0, i).trim()
    if (k) out[k] = line.slice(i + 1).trim()
  }
  return out
}