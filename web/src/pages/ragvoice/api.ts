import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, http } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export type VoiceKind = 'asr' | 'tts'

export interface VoiceProfile {
  id: string
  name: string
  kind: VoiceKind
  provider: string
  baseUrl: string
  model: string
  voice: string
  apiKey: string
  enabled: boolean
  isDefault: boolean
  createdAt: string
  updatedAt: string
}

export interface VoiceForm {
  name: string
  kind: VoiceKind
  provider: string
  baseUrl: string
  model: string
  voice: string
  apiKey: string
  enabled: boolean
  isDefault: boolean
}

export type VoiceQuery = PageQuery & { kind?: string }

const KEY = ['ragvoice', 'profiles'] as const

export function useVoiceList(query: VoiceQuery) {
  return useQuery({
    queryKey: [...KEY, 'list', query],
    queryFn: () => api.get<Page<VoiceProfile>>('/ragvoices/profiles', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveVoice() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: VoiceForm }) =>
      id ? api.put<VoiceProfile>(`/ragvoices/profiles/${id}`, data) : api.post<VoiceProfile>('/ragvoices/profiles', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteVoices() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1
        ? api.del(`/ragvoices/profiles/${ids[0]}`)
        : api.del('/ragvoices/profiles', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export interface TranscribeResult {
  text: string
}

/** 上传音频转写（multipart，字段名 file）。 */
export function transcribe(file: File): Promise<TranscribeResult> {
  const fd = new FormData()
  fd.append('file', file)
  return http.post('/ragvoices/transcribe', fd).then((r) => r.data as TranscribeResult)
}

/** 文本合成语音，返回可播放的 Blob。 */
export async function speech(text: string, voice?: string): Promise<Blob> {
  const res = await http.post('/ragvoices/speech', { text, voice }, { responseType: 'blob' })
  const data = res.data as unknown
  if (data instanceof Blob) return data
  return new Blob([typeof data === 'string' ? data : JSON.stringify(data)], { type: 'audio/mpeg' })
}