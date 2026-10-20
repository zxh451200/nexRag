import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export interface Kb {
  id: string
  name: string
  description: string
  engineDatasetId: string
  embeddingModel: string
  chunkMethod: string
  chunkTokenNum: number
  similarity: number
  vectorWeight: number
  docCount: number
  status: string
  createdAt: string
  updatedAt: string
}

export interface KbForm {
  name: string
  description: string
  embeddingModel: string
  chunkMethod: string
  chunkTokenNum: number
  similarity: number
  vectorWeight: number
}

export interface Member {
  id: string
  kbId: string
  subjectType: string
  subjectId: string
  role: string
  createdAt: string
  updatedAt: string
}

export interface MemberForm {
  subjectType: string
  subjectId: string
  role: string
}

export interface Approval {
  id: string
  kbId: string
  docId: string
  action: string
  status: string
  applicantId: string
  approverId: string
  reason: string
  note: string
  decidedAt: string | null
  createdAt: string
  updatedAt: string
}

export interface ApprovalForm {
  kbId: string
  docId: string
  action: string
  reason: string
}

export type KbQuery = PageQuery

export interface ApprovalQuery extends PageQuery {
  status?: string
}

const KEY = ['ragkb'] as const

export function useKbList(query: KbQuery) {
  return useQuery({
    queryKey: [...KEY, 'list', query],
    queryFn: () => api.get<Page<Kb>>('/ragkbs', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveKb() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: KbForm }) =>
      id ? api.put<Kb>(`/ragkbs/${id}`, data) : api.post<Kb>('/ragkbs', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useSyncKb() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<Kb>(`/ragkbs/${id}/sync`),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteKbs() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1 ? api.del(`/ragkbs/${ids[0]}`) : api.del('/ragkbs', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

// ---- 成员 / ACL ----

export function useMemberList(kbId: string | null) {
  return useQuery({
    queryKey: [...KEY, 'members', kbId],
    queryFn: () => api.get<Member[]>(`/ragkbs/${kbId}/members`),
    enabled: !!kbId,
  })
}

export function useAddMember(kbId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: MemberForm) => api.post<Member>(`/ragkbs/${kbId}/members`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useUpdateMember(kbId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, role }: { id: string; role: string }) =>
      api.put<Member>(`/ragkbs/${kbId}/members/${id}`, { role }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteMember(kbId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragkbs/${kbId}/members/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

// ---- 审批流 ----

export function useApprovalList(query: ApprovalQuery) {
  return useQuery({
    queryKey: [...KEY, 'approvals', query],
    queryFn: () => api.get<Page<Approval>>('/ragkbs/approvals', query),
    placeholderData: keepPreviousData,
  })
}

export function useSubmitApproval() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: ApprovalForm) => api.post<Approval>('/ragkbs/approvals', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDecideApproval() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, approve, note }: { id: string; approve: boolean; note?: string }) =>
      api.post<Approval>(
        `/ragkbs/approvals/${id}/${approve ? 'approve' : 'reject'}`,
        approve ? {} : { note: note ?? '' },
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

// ---- 跨租户共享 ----

export interface KbShare {
  id: string
  kbId: string
  targetTenantId: string
  permission: string
  enabled: boolean
  remark: string
  createdAt: string
  updatedAt: string
}

export interface ShareForm {
  targetTenantId: string
  permission: string
  remark?: string
}

export interface SharedKb {
  id: string
  name: string
  description: string
  tenantId: string
  permission: string
  shareId: string
}

export function useShareList(kbId: string | null) {
  return useQuery({
    queryKey: [...KEY, 'shares', kbId],
    queryFn: () => api.get<KbShare[]>(`/ragkbs/${kbId}/shares`),
    enabled: !!kbId,
  })
}

export function useUpsertShare(kbId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: ShareForm) => api.post<KbShare>(`/ragkbs/${kbId}/shares`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useRevokeShare(kbId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (shareId: string) => api.del(`/ragkbs/${kbId}/shares/${shareId}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useSharedKbList() {
  return useQuery({
    queryKey: [...KEY, 'shared'],
    queryFn: () => api.get<SharedKb[]>('/ragkbs/shared'),
  })
}
