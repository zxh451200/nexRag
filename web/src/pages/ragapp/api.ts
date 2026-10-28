import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export interface Ragapp {
  id: string
  name: string
  description: string
  mode: string
  kbIds: string[]
  systemPrompt: string
  model: string
  topk: number
  workflowId: string
  greeting: string
  brandColor: string
  brandLogoUrl: string
  hideBranding: boolean
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface RagappForm {
  name: string
  description: string
  mode: string
  kbIds: string[]
  systemPrompt: string
  model: string
  topk: number
  workflowId: string
  greeting: string
  brandColor: string
  brandLogoUrl: string
  hideBranding: boolean
  enabled: boolean
}

export interface Publish {
  id: string
  appId: string
  token: string
  channel: string
  enabled: boolean
  expireAt: string | null
  visitCount: number
  url: string
  askUrl: string
  iframe: string
  script: string
  createdAt: string
  updatedAt: string
}

export interface PublishForm {
  channel: string
  expireAt?: string | null
}

export interface Compliance {
  id: string
  name: string
  aiLabelEnabled: boolean
  labelText: string
  watermark: boolean
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface ComplianceForm {
  name: string
  aiLabelEnabled: boolean
  labelText: string
  watermark: boolean
  enabled: boolean
}

export interface AbTest {
  id: string
  name: string
  appId: string
  variantA: string
  variantB: string
  metric: string
  status: string
  result: string
  createdAt: string
  updatedAt: string
}

export interface AbTestForm {
  name: string
  appId: string
  variantA: string
  variantB: string
  metric: string
  status: string
  result: string
}

export type RagappQuery = PageQuery

const KEY = ['ragapp'] as const

// --- 应用 ---

export function useRagappList(query: RagappQuery) {
  return useQuery({
    queryKey: [...KEY, 'list', query],
    queryFn: () => api.get<Page<Ragapp>>('/ragapps', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveRagapp() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: RagappForm }) =>
      id ? api.put<Ragapp>(`/ragapps/${id}`, data) : api.post<Ragapp>('/ragapps', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteRagapps() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1 ? api.del(`/ragapps/${ids[0]}`) : api.del('/ragapps', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

// --- 发布 ---

export function usePublishList(appId?: string) {
  return useQuery({
    queryKey: [...KEY, 'publishes', appId],
    queryFn: () => api.get<Publish[]>(`/ragapps/${appId}/publishes`),
    enabled: !!appId,
  })
}

export function useCreatePublish(appId?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: PublishForm) => api.post<Publish>(`/ragapps/${appId}/publish`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeletePublish(appId?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragapps/publishes/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'publishes', appId] }),
  })
}

// --- 合规档案 ---

export function useComplianceList(query: RagappQuery) {
  return useQuery({
    queryKey: [...KEY, 'compliance', query],
    queryFn: () => api.get<Page<Compliance>>('/ragapps/compliance', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveCompliance() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: ComplianceForm }) =>
      id ? api.put<Compliance>(`/ragapps/compliance/${id}`, data) : api.post<Compliance>('/ragapps/compliance', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteCompliance() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragapps/compliance/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

// --- 灰度实验 ---

export function useAbTestList(query: RagappQuery) {
  return useQuery({
    queryKey: [...KEY, 'ab-tests', query],
    queryFn: () => api.get<Page<AbTest>>('/ragapps/ab-tests', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveAbTest() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: AbTestForm }) =>
      id ? api.put<AbTest>(`/ragapps/ab-tests/${id}`, data) : api.post<AbTest>('/ragapps/ab-tests', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteAbTest() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragapps/ab-tests/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

// --- 场景模板（三步向导）---

export interface ScenarioTemplate {
  key: string
  name: string
  category: string
  description: string
  suggestKb: string
  suggestApp: string
  systemPrompt: string
  topk: number
  greeting: string
  tags: string[]
  questions: string[]
}

export interface TemplateApplyForm {
  kbId?: string
  kbName?: string
  appName?: string
  publish?: boolean
}

export interface TemplateApplyResult {
  appId: string
  kbId: string
  appName: string
  kbName: string
  app: Ragapp
  publish?: Publish
}

export function useTemplates() {
  return useQuery({
    queryKey: [...KEY, 'templates'],
    queryFn: () => api.get<ScenarioTemplate[]>('/ragapps/templates'),
  })
}

export function useApplyTemplate() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ key, data }: { key: string; data: TemplateApplyForm }) =>
      api.post<TemplateApplyResult>(`/ragapps/templates/${key}/apply`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}
