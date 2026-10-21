import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export interface ApiKeyRow {
  id: string
  name: string
  keyPrefix: string
  scopes: string
  kbIds: string[]
  model: string
  enabled: boolean
  quotaDaily: number
  expireAt: string | null
  lastUsedAt: string | null
  createdAt: string
  updatedAt: string
}

export interface ApiKeyForm {
  name: string
  scopes: string
  kbIds: string[]
  model: string
  enabled: boolean
  quotaDaily: number
  expireAt: string | null
}

export interface ApiKeyCreated extends ApiKeyRow {
  key: string
}

export interface Quota {
  id: string
  scope: string
  refId: string
  dailyTokens: number
  dailyRequests: number
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface QuotaForm {
  scope: string
  refId: string
  dailyTokens: number
  dailyRequests: number
  enabled: boolean
}

export interface UsageRow {
  day: string
  source: string
  model: string
  requests: number
  promptTokens: number
  completionTokens: number
  totalTokens: number
}

export interface UsageSum {
  requests: number
  promptTokens: number
  completionTokens: number
  totalTokens: number
}

export interface UsageResponse {
  rows: UsageRow[]
  sum: UsageSum
}

export type KeyQuery = PageQuery
export type QuotaQuery = PageQuery & { scope?: string }

const KEYS = ['ragapi', 'keys'] as const
const QUOTAS = ['ragapi', 'quotas'] as const

export function useKeyList(query: KeyQuery) {
  return useQuery({
    queryKey: [...KEYS, 'list', query],
    queryFn: () => api.get<Page<ApiKeyRow>>('/ragapis/keys', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: ApiKeyForm }) =>
      id ? api.put<ApiKeyCreated>(`/ragapis/keys/${id}`, data) : api.post<ApiKeyCreated>('/ragapis/keys', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEYS }),
  })
}

export function useRotateKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<ApiKeyCreated>(`/ragapis/keys/${id}/rotate`),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEYS }),
  })
}

export function useDeleteKeys() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1 ? api.del(`/ragapis/keys/${ids[0]}`) : api.del('/ragapis/keys', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEYS }),
  })
}

export function useQuotaList(query: QuotaQuery) {
  return useQuery({
    queryKey: [...QUOTAS, 'list', query],
    queryFn: () => api.get<Page<Quota>>('/ragapis/quotas', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveQuota() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: QuotaForm }) =>
      id ? api.put<Quota>(`/ragapis/quotas/${id}`, data) : api.post<Quota>('/ragapis/quotas', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: QUOTAS }),
  })
}

export function useDeleteQuota() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragapis/quotas/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: QUOTAS }),
  })
}

export function useUsage(range: { start?: string; end?: string }) {
  return useQuery({
    queryKey: ['ragapi', 'usage', range],
    queryFn: () => api.get<UsageResponse>('/ragapis/usage', range),
  })
}