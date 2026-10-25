import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, http } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export interface Ragdoc {
  id: string
  kbId: string
  title: string
  filename: string
  contentType: string
  size: number
  contentHash: string
  version: number
  engineDocId: string
  status: string
  progress: number
  chunkCount: number
  enabled: boolean
  lastError: string
  hasText: boolean
  textChars: number
  textSource: string
  expireAt: string | null
  createdAt: string
  updatedAt: string
}

export interface RagdocForm {
  kbId: string
  title: string
  filename: string
  contentType: string
  content: string
  expireAt?: string
}

export interface Chunk {
  id: string
  content: string
  enabled: boolean
  index: number
}

export type RagdocQuery = PageQuery

export interface RagdocTag {
  id: string
  documentId: string
  tag: string
  createdAt: string
}

export interface TagForm {
  tag: string
}

export interface QAPair {
  id: string
  kbId: string
  question: string
  answer: string
  sourceDocId: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface QAPairForm {
  kbId: string
  question: string
  answer: string
  sourceDocId: string
  enabled: boolean
}

export type QAPairQuery = PageQuery

export interface Annotation {
  id: string
  messageId: string
  question: string
  answer: string
  corrected: string
  status: string
  createdAt: string
  updatedAt: string
}

export interface AnnotationForm {
  messageId: string
  question: string
  answer: string
  corrected: string
  status: string
}

export type AnnotationQuery = PageQuery

export type SyncSourceKind =
  | 'confluence'
  | 'notion'
  | 'sharepoint'
  | 'feishu'
  | 'dingtalk'
  | 'gdrive'
  | 's3'
  | 'web'
  | 'db'
  | 'jira'
  | 'gitlab'

export interface SyncSource {
  id: string
  kbId: string
  kind: SyncSourceKind
  name: string
  config: Record<string, string>
  enabled: boolean
  status: string
  lastSyncAt: string | null
  intervalSec: number
  createdAt: string
  updatedAt: string
}

export interface SyncSourceForm {
  kbId: string
  kind: SyncSourceKind
  name: string
  config: Record<string, string>
  enabled?: boolean
  intervalSec?: number
}

export type SyncSourceQuery = PageQuery

const KEY = ['ragdoc'] as const

export function useRagdocList(query: RagdocQuery) {
  return useQuery({
    queryKey: [...KEY, 'list', query],
    queryFn: () => api.get<Page<Ragdoc>>('/ragdocs', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveRagdoc() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: RagdocForm }) =>
      id ? api.put<Ragdoc>(`/ragdocs/${id}`, data) : api.post<Ragdoc>('/ragdocs', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useRefreshRagdoc() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<Ragdoc>(`/ragdocs/${id}/refresh`),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useRagdocChunks(id: string, enabled: boolean) {
  return useQuery({
    queryKey: [...KEY, 'chunks', id],
    queryFn: () => api.get<Chunk[]>(`/ragdocs/${id}/chunks`),
    enabled: enabled && !!id,
  })
}

export interface DocumentText {
  text: string
  source: string
  chars: number
}

export interface MultiImageItem {
  filename: string
  contentType: string
  content: string
}

export interface MultiImageForm {
  kbId: string
  title: string
  images: MultiImageItem[]
  expireAt?: string | null
}

export function useCreateMultiImage() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: MultiImageForm) => api.post<Ragdoc>('/ragdocs/multi-image', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useRagdocText(id: string, enabled: boolean) {
  return useQuery({
    queryKey: [...KEY, 'text', id],
    queryFn: () => api.get<DocumentText>(`/ragdocs/${id}/text`),
    enabled: enabled && !!id,
  })
}

export function useSaveRagdocText() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, text, reingest }: { id: string; text: string; reingest: boolean }) =>
      api.put<Ragdoc>(`/ragdocs/${id}/text`, { text, reingest }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteRagdocs() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1 ? api.del(`/ragdocs/${ids[0]}`) : api.del('/ragdocs', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

// ---------- 文档标签 ----------

const TAG_KEY = [...KEY, 'tags'] as const

export function useRagdocTags(id: string, enabled: boolean) {
  return useQuery({
    queryKey: [...TAG_KEY, id],
    queryFn: () => api.get<RagdocTag[]>(`/ragdocs/${id}/tags`),
    enabled: enabled && !!id,
  })
}

export function useAddRagdocTag() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id: string; data: TagForm }) => api.post<RagdocTag>(`/ragdocs/${id}/tags`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: TAG_KEY }),
  })
}

export function useRemoveRagdocTag() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, tag }: { id: string; tag: string }) =>
      api.del(`/ragdocs/${id}/tags`, { tag }),
    onSuccess: () => qc.invalidateQueries({ queryKey: TAG_KEY }),
  })
}

// ---------- 自动标签 ----------

export interface AutoTagResult {
  added: string[]
}

export interface AutoTagBatchResult {
  total: number
  added: Record<string, string[]>
}

export function useAutoTagRagdoc() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<AutoTagResult>(`/ragdocs/${id}/auto-tag`),
    onSuccess: () => qc.invalidateQueries({ queryKey: TAG_KEY }),
  })
}

export function useAutoTagRagdocs() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) => api.post<AutoTagBatchResult>('/ragdocs/auto-tag', { ids }),
    onSuccess: () => qc.invalidateQueries({ queryKey: TAG_KEY }),
  })
}
// ---------- QA 对 ----------

const QA_KEY = [...KEY, 'qa-pairs'] as const

export function useQAPairList(query: QAPairQuery) {
  return useQuery({
    queryKey: [...QA_KEY, 'list', query],
    queryFn: () => api.get<Page<QAPair>>('/ragdocs/qa-pairs', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveQAPair() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: QAPairForm }) =>
      id ? api.put<QAPair>(`/ragdocs/qa-pairs/${id}`, data) : api.post<QAPair>('/ragdocs/qa-pairs', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: QA_KEY }),
  })
}

export function useDeleteQAPairs() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1
        ? api.del(`/ragdocs/qa-pairs/${ids[0]}`)
        : api.del('/ragdocs/qa-pairs', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: QA_KEY }),
  })
}

// ---------- 标注 ----------

const ANN_KEY = [...KEY, 'annotations'] as const

export function useAnnotationList(query: AnnotationQuery) {
  return useQuery({
    queryKey: [...ANN_KEY, 'list', query],
    queryFn: () => api.get<Page<Annotation>>('/ragdocs/annotations', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveAnnotation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: AnnotationForm }) =>
      id ? api.put<Annotation>(`/ragdocs/annotations/${id}`, data) : api.post<Annotation>('/ragdocs/annotations', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: ANN_KEY }),
  })
}

export function useDeleteAnnotations() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1
        ? api.del(`/ragdocs/annotations/${ids[0]}`)
        : api.del('/ragdocs/annotations', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ANN_KEY }),
  })
}

// ---------- 数据源 ----------

const SYNC_KEY = [...KEY, 'sync-sources'] as const

export function useSyncSourceList(query: SyncSourceQuery) {
  return useQuery({
    queryKey: [...SYNC_KEY, 'list', query],
    queryFn: () => api.get<Page<SyncSource>>('/ragdocs/sync-sources', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveSyncSource() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: SyncSourceForm }) =>
      id ? api.put<SyncSource>(`/ragdocs/sync-sources/${id}`, data) : api.post<SyncSource>('/ragdocs/sync-sources', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: SYNC_KEY }),
  })
}

export function useDeleteSyncSources() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1
        ? api.del(`/ragdocs/sync-sources/${ids[0]}`)
        : api.del('/ragdocs/sync-sources', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: SYNC_KEY }),
  })
}

export function useRunSyncSource() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<SyncSource>(`/ragdocs/sync-sources/${id}/run`),
    onSuccess: () => qc.invalidateQueries({ queryKey: SYNC_KEY }),
  })
}

// ---------- 大文件分片上传 ----------

/** 分片大小：1 MiB */
export const UPLOAD_CHUNK_SIZE = 1024 * 1024

export interface UploadInitRequest {
  kbId: string
  title: string
  filename: string
  contentType: string
  size: number
  expireAt: string | null
}

export interface UploadInitResult {
  uploadId: string
  expiresIn: number
}

export interface UploadChunkResult {
  offset: number
  done: boolean
  documentId: string
}

/** HEAD 查询到的上传进度（断点续传用） */
export interface UploadStatus {
  offset: number
  length: number
}

export interface DownloadResult {
  url: string
  expiresIn: number
}

/** 发起分片上传，返回 uploadId */
export function uploadInit(data: UploadInitRequest): Promise<UploadInitResult> {
  return api.post<UploadInitResult>('/ragdocs/upload-init', data)
}

/** 顺序上传一个分片：请求体为原始字节，Upload-Offset 头带当前偏移量 */
export function uploadChunk(uploadId: string, offset: number, chunk: Blob, signal?: AbortSignal): Promise<UploadChunkResult> {
  return http
    .patch<UploadChunkResult>(`/ragdocs/upload/${uploadId}`, chunk, {
      headers: { 'Upload-Offset': String(offset), 'Content-Type': 'application/octet-stream' },
      signal,
    })
    .then((r) => r.data)
}

/** 查询已上传偏移量（断点续传用，HEAD 读响应头） */
export function uploadStatus(uploadId: string, signal?: AbortSignal): Promise<UploadStatus> {
  return http.head<UploadStatus>(`/ragdocs/upload/${uploadId}`, { signal }).then((r) => {
    const headers = r.headers as Record<string, string | string[] | undefined>
    const offset = Number(headers['upload-offset'] ?? headers['Upload-Offset'])
    const length = Number(headers['upload-length'] ?? headers['Upload-Length'])
    // 部分环境（前端 mock）不返回响应头，退化为读取响应体
    const body = (r.data ?? {}) as Partial<UploadStatus>
    return {
      offset: Number.isFinite(offset) ? offset : Number(body.offset) || 0,
      length: Number.isFinite(length) ? length : Number(body.length) || 0,
    }
  })
}

/** 取消/清理未完成的分片上传 */
export function uploadCancel(uploadId: string): Promise<unknown> {
  return api.del(`/ragdocs/upload/${uploadId}`)
}

/** 取文档下载地址（一次性签名 URL） */
export function useDownloadRagdoc() {
  return useMutation({
    mutationFn: (id: string) => api.get<DownloadResult>(`/ragdocs/${id}/download`, undefined, { silent: true }),
  })
}