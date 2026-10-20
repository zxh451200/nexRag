import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export type AgentKind = 'tool' | 'chat'
export type ToolType = 'http' | 'mcp'

export interface Agent {
  id: string
  name: string
  description: string
  kind: AgentKind
  model: string
  kbIds: string[]
  systemPrompt: string
  tools: string[]
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface AgentForm {
  name: string
  description: string
  kind: AgentKind
  model: string
  kbIds: string[]
  systemPrompt: string
  tools: string[]
  enabled: boolean
}

export interface Tool {
  id: string
  name: string
  type: ToolType
  description: string
  config: Record<string, unknown>
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface ToolForm {
  name: string
  type: ToolType
  description: string
  config: Record<string, unknown>
  enabled: boolean
}

export interface ToolTestResult {
  ok: boolean
  type: string
  status?: number
  summary?: string
  result?: unknown
  error?: string
}

export interface ToolMarketItem {
  key: string
  name: string
  description: string
  type: ToolType
  config: Record<string, unknown>
  category: string
  needAuth: boolean
  installed: boolean
}

export interface AgentRunStep {
  toolId: string
  name: string
  type: string
  ok: boolean
  detail?: unknown
  error?: string
}

export interface AgentCall {
  name: string
  arguments: string
  ok: boolean
  result: string
  error?: string
}

export interface AgentRunResult {
  agentId: string
  name: string
  model: string
  answer: string
  tools: AgentCall[]
  degraded: boolean
  steps: AgentRunStep[]
  note?: string
}

export type AgentQuery = PageQuery
export type ToolQuery = PageQuery

const AGENTS = ['ragagent', 'agents'] as const
const TOOLS = ['ragagent', 'tools'] as const
const MARKET = ['ragagent', 'tool-market'] as const

export function useAgentList(query: AgentQuery) {
  return useQuery({
    queryKey: [...AGENTS, 'list', query],
    queryFn: () => api.get<Page<Agent>>('/ragagents', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveAgent() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: AgentForm }) =>
      id ? api.put<Agent>(`/ragagents/${id}`, data) : api.post<Agent>('/ragagents', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: AGENTS }),
  })
}

export function useDeleteAgents() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1 ? api.del(`/ragagents/${ids[0]}`) : api.del('/ragagents', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: AGENTS }),
  })
}

export function useRunAgent() {
  return useMutation({ mutationFn: (id: string) => api.post<AgentRunResult>(`/ragagents/${id}/run`) })
}

export function useToolList(query: ToolQuery) {
  return useQuery({
    queryKey: [...TOOLS, 'list', query],
    queryFn: () => api.get<Page<Tool>>('/ragagents/tools', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveTool() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: ToolForm }) =>
      id ? api.put<Tool>(`/ragagents/tools/${id}`, data) : api.post<Tool>('/ragagents/tools', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: TOOLS }),
  })
}

export function useDeleteTools() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragagents/tools/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: TOOLS }),
  })
}

export function useTestTool() {
  return useMutation({ mutationFn: (id: string) => api.post<ToolTestResult>(`/ragagents/tools/${id}/test`) })
}

export function listToolMarket() {
  return api.get<ToolMarketItem[]>('/ragagents/tool-market')
}

export function installToolMarket(key: string) {
  return api.post<Tool>(`/ragagents/tool-market/${encodeURIComponent(key)}/install`)
}

export function useToolMarket() {
  return useQuery({ queryKey: [...MARKET, 'list'], queryFn: listToolMarket })
}

export function useInstallToolMarket() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: installToolMarket,
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: MARKET })
      qc.invalidateQueries({ queryKey: TOOLS })
    },
  })
}
