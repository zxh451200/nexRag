import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

/** 画布里的一个节点；data 是各类型节点的配置（与后端 graph JSON 一致）。 */
export interface GraphNode {
  id: string
  type: string
  data: Record<string, unknown>
  position?: { x: number; y: number }
}

/** 画布里的连线；sourceHandle 用于分支（condition 的 true/false）。 */
export interface GraphEdge {
  id: string
  source: string
  target: string
  sourceHandle?: string | null
}

export interface WorkflowGraph {
  nodes: GraphNode[]
  edges: GraphEdge[]
}

export interface Workflow {
  id: string
  name: string
  description: string
  graph: WorkflowGraph
  version: number
  status: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface WorkflowForm {
  name: string
  description?: string
  graph?: WorkflowGraph
  status?: string
  enabled?: boolean
}

export interface NodeRun {
  id: string
  nodeId: string
  nodeType: string
  status: string
  input: unknown
  output: unknown
  error: string
  elapsedMs: number
}

export interface RunDetail {
  id: string
  workflowId: string
  status: string
  inputs: unknown
  outputs: unknown
  error: string
  elapsedMs: number
  startedAt?: string | null
  finishedAt?: string | null
  createdAt: string
  nodes: NodeRun[]
}

export interface RunListItem {
  id: string
  workflowId: string
  status: string
  error: string
  elapsedMs: number
  startedAt?: string | null
  finishedAt?: string | null
  createdAt: string
}

export interface ValidateResult {
  ok: boolean
  errors: string[]
  nodeCount: number
  edgeCount: number
}

export type WorkflowQuery = PageQuery

const KEY = ['ragorch'] as const

export function useWorkflowList(query: WorkflowQuery, enabled = true) {
  return useQuery({
    queryKey: [...KEY, 'list', query],
    queryFn: () => api.get<Page<Workflow>>('/ragorches/workflows', query),
    enabled,
    placeholderData: keepPreviousData,
  })
}

export function useWorkflow(id?: string) {
  return useQuery({
    queryKey: [...KEY, 'detail', id],
    queryFn: () => api.get<Workflow>('/ragorches/workflows/' + id),
    enabled: !!id,
  })
}

export function useSaveWorkflow() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: WorkflowForm }) =>
      id ? api.put<Workflow>('/ragorches/workflows/' + id, data) : api.post<Workflow>('/ragorches/workflows', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteWorkflows() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1
        ? api.del('/ragorches/workflows/' + ids[0])
        : api.del('/ragorches/workflows', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useValidateWorkflow() {
  return useMutation({
    mutationFn: (id: string) => api.post<ValidateResult>('/ragorches/workflows/' + id + '/validate'),
  })
}

export function useRunWorkflow() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, inputs }: { id: string; inputs: Record<string, unknown> }) =>
      api.post<RunDetail>('/ragorches/workflows/' + id + '/run', { inputs }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useWorkflowRuns(id: string | undefined, page: number, pageSize: number) {
  return useQuery({
    queryKey: [...KEY, 'runs', id, page, pageSize],
    queryFn: () => api.get<Page<RunListItem>>('/ragorches/workflows/' + id + '/runs', { page, pageSize }),
    enabled: !!id,
    placeholderData: keepPreviousData,
  })
}

export function useRunDetail(id?: string) {
  return useQuery({
    queryKey: [...KEY, 'run', id],
    queryFn: () => api.get<RunDetail>('/ragorches/runs/' + id),
    enabled: !!id,
  })
}
/** 工作流的一个版本快照（不含图）。 */
export interface WorkflowVersion {
  id: string
  workflowId: string
  version: number
  note: string
  status: string
  createdAt: string
  updatedAt: string
}

/** 版本详情（含图）。 */
export interface WorkflowVersionDetail extends WorkflowVersion {
  graph: WorkflowGraph
}

export function useWorkflowVersions(id: string | undefined) {
  return useQuery({
    queryKey: [...KEY, 'versions', id],
    queryFn: () => api.get<WorkflowVersion[]>('/ragorches/workflows/' + id + '/versions'),
    enabled: !!id,
  })
}

export function useVersionDetail(id: string | undefined, vid: string | undefined) {
  return useQuery({
    queryKey: [...KEY, 'version', id, vid],
    queryFn: () => api.get<WorkflowVersionDetail>('/ragorches/workflows/' + id + '/versions/' + vid),
    enabled: !!id && !!vid,
  })
}

export function useCreateVersion(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (note: string) => api.post<WorkflowVersion>('/ragorches/workflows/' + id + '/versions', { note }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function usePublishVersion(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (vid: string) => api.post<WorkflowVersionDetail>('/ragorches/workflows/' + id + '/versions/' + vid + '/publish'),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}
// ---------- 工作流触发器 ----------

export interface Trigger {
  id: string
  name: string
  kind: 'schedule' | 'webhook' | 'event'
  cron: string
  intervalSec: number
  event: string
  target: string
  question: string
  hasSecret: boolean
  enabled: boolean
  lastFiredAt: string | null
  nextFireAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface TriggerForm {
  name: string
  kind: 'schedule' | 'webhook' | 'event'
  cron?: string
  intervalSec?: number
  event?: string
  target: string
  question?: string
  secret?: string
  enabled?: boolean
}

export interface TriggerLog {
  id: string
  triggerId: string
  kind: string
  source: string
  status: string
  message: string
  firedAt: string
  createdAt: string
}

export function useTriggers(enabled = true) {
  return useQuery({
    queryKey: [...KEY, 'triggers'],
    queryFn: () => api.get<Page<Trigger>>('/ragorches/triggers', { page: 1, pageSize: 100 }),
    enabled,
  })
}

export function useSaveTrigger() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: TriggerForm }) =>
      id ? api.put<Trigger>('/ragorches/triggers/' + id, data) : api.post<Trigger>('/ragorches/triggers', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'triggers'] }),
  })
}

export function useDeleteTrigger() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del('/ragorches/triggers/' + id),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'triggers'] }),
  })
}

export function useFireTrigger() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id }: { id: string }) => api.post<TriggerLog>('/ragorches/triggers/' + id + '/fire', {}),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'triggers'] }),
  })
}

export function useTriggerLogs(id: string | null, page = 1, pageSize = 20) {
  return useQuery({
    queryKey: [...KEY, 'trigger-logs', id, page, pageSize],
    queryFn: () => api.get<Page<TriggerLog>>('/ragorches/triggers/' + id + '/logs', { page, pageSize }),
    enabled: !!id,
    placeholderData: keepPreviousData,
  })
}
