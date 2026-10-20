import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export interface Model {
  id: string
  kind: string
  name: string
  provider: string
  baseUrl: string
  model: string
  apiKey: string
  dimension: number
  enabled: boolean
  isDefault: boolean
  createdAt: string
  updatedAt: string
}

export interface ModelForm {
  kind: string
  name: string
  provider: string
  baseUrl: string
  model: string
  apiKey: string
  dimension: number
  enabled: boolean
  isDefault: boolean
}

export type ModelQuery = PageQuery

const KEY = ['ragmodel'] as const

export function useModelList(query: ModelQuery) {
  return useQuery({
    queryKey: [...KEY, 'list', query],
    queryFn: () => api.get<Page<Model>>('/ragmodels', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveModel() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: ModelForm }) =>
      id ? api.put<Model>(`/ragmodels/${id}`, data) : api.post<Model>('/ragmodels', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteModels() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1 ? api.del(`/ragmodels/${ids[0]}`) : api.del('/ragmodels', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}
/** 模型连通性测试结果；message 是后端返回的文案 key。 */
export interface TestResult {
  ok: boolean
  kind: string
  model: string
  latencyMs: number
  message: string
}

export function useTestModel() {
  return useMutation({
    mutationFn: (id: string) => api.post<TestResult>(`/ragmodels/${id}/test`),
  })
}

/** Embedding Profile：独立的 embedding 接入配置（apiKey 已打码）。 */
export interface EmbeddingProfile {
  id: string
  name: string
  provider: string
  model: string
  dimension: number
  baseUrl: string
  apiKey: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}

/** 表单体；apiKey 留空或为打码值时表示不修改。 */
export interface EmbeddingProfileForm {
  name: string
  provider: string
  model: string
  dimension: number
  baseUrl: string
  apiKey: string
  enabled: boolean
}

export function useEmbeddingProfiles() {
  return useQuery({
    queryKey: [...KEY, 'embedding-profiles'],
    queryFn: () => api.get<EmbeddingProfile[]>('/ragmodels/embedding-profiles'),
  })
}

export function useSaveEmbeddingProfile() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: EmbeddingProfileForm }) =>
      id
        ? api.put<EmbeddingProfile>(`/ragmodels/embedding-profiles/${id}`, data)
        : api.post<EmbeddingProfile>('/ragmodels/embedding-profiles', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteEmbeddingProfile() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragmodels/embedding-profiles/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}