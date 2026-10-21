import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export interface MemoryRow {
  id: string
  userRef: string
  content: string
  tags: string
  source: string
  hitCount: number
  expireAt: string | null
  createdAt: string
  updatedAt: string
}

export interface MemoryForm {
  userRef: string
  content: string
  tags: string
}

export type MemoryQuery = PageQuery

const MEM = ['ragmemory', 'memories'] as const

export function useMemoryList(query: MemoryQuery) {
  return useQuery({
    queryKey: [...MEM, 'list', query],
    queryFn: () => api.get<Page<MemoryRow>>('/ragchats/memories', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveMemory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: MemoryForm) => api.post<MemoryRow>('/ragchats/memories', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: MEM }),
  })
}

export function useDeleteMemory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragchats/memories/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: MEM }),
  })
}
