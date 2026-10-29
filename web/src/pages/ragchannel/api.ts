import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export type ChannelProvider = 'wecom' | 'wechat_mp' | 'dingtalk' | 'feishu' | 'telegram' | 'slack'

export interface Channel {
  id: string
  name: string
  provider: ChannelProvider | string
  appId: string
  agentId: string
  secret: string
  token: string
  aesKey: string
  encodingAesKey: string
  enabled: boolean
  config: Record<string, unknown>
  callbackUrl: string
  createdAt: string
  updatedAt: string
}

export interface ChannelForm {
  name: string
  provider: ChannelProvider
  appId: string
  agentId: string
  secret: string
  token: string
  aesKey: string
  encodingAesKey: string
  enabled: boolean
  config: Record<string, unknown>
}

export type ChannelQuery = PageQuery & { provider?: string }

export interface ChannelBinding {
  id: string
  channelId: string
  appId: string
  appName: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface ChannelBindingForm {
  appId: string
  enabled: boolean
}

export interface ChannelMessage {
  id: string
  channelId: string
  externalUserId: string
  direction: 'in' | 'out' | string
  content: string
  msgId: string
  status: string
  reply: string
  /** 媒体消息：kind=image|file|voice；mediaKey 非空表示已落对象存储、可下载 */
  mediaKind: string
  mediaName: string
  mediaKey: string
  mediaSize: number
  createdAt: string
  updatedAt: string
}

export interface MessageQuery extends PageQuery {
  direction?: string
}

const KEY = ['ragchannel'] as const

export function useChannelList(query: ChannelQuery) {
  return useQuery({
    queryKey: [...KEY, 'list', query],
    queryFn: () => api.get<Page<Channel>>('/ragchannels', query),
    placeholderData: keepPreviousData,
  })
}

export function useSaveChannel() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: ChannelForm }) =>
      id ? api.put<Channel>(`/ragchannels/${id}`, data) : api.post<Channel>('/ragchannels', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useDeleteChannels() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1 ? api.del(`/ragchannels/${ids[0]}`) : api.del('/ragchannels', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useBindingList(channelId?: string) {
  return useQuery({
    queryKey: [...KEY, 'bindings', channelId],
    queryFn: () => api.get<ChannelBinding[]>(`/ragchannels/${channelId}/bindings`),
    enabled: !!channelId,
  })
}

export function useSaveBinding(channelId?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: ChannelBindingForm }) =>
      id
        ? api.put<ChannelBinding>(`/ragchannels/${channelId}/bindings/${id}`, data)
        : api.post<ChannelBinding>(`/ragchannels/${channelId}/bindings`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'bindings'] }),
  })
}

export function useDeleteBinding(channelId?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragchannels/${channelId}/bindings/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'bindings'] }),
  })
}

export function useMessageList(channelId?: string, query?: MessageQuery) {
  return useQuery({
    queryKey: [...KEY, 'messages', channelId, query],
    queryFn: () => api.get<Page<ChannelMessage>>(`/ragchannels/${channelId}/messages`, query),
    enabled: !!channelId,
    placeholderData: keepPreviousData,
  })
}

export interface ChannelUser {
  id: string
  channelId: string
  externalUserId: string
  nickname: string
  boundUserId: string
  createdAt: string
  updatedAt: string
}

export type ChannelUserQuery = PageQuery & { keyword?: string }

export interface ChannelUserForm {
  boundUserId: string
  nickname: string
}

export function useChannelUserList(channelId?: string, query?: ChannelUserQuery) {
  return useQuery({
    queryKey: [...KEY, 'users', channelId, query],
    queryFn: () => api.get<Page<ChannelUser>>(`/ragchannels/${channelId}/users`, query),
    enabled: !!channelId,
    placeholderData: keepPreviousData,
  })
}

export function useSaveChannelUser(channelId?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id: string; data: ChannelUserForm }) =>
      api.put<ChannelUser>(`/ragchannels/${channelId}/users/${id}`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'users'] }),
  })
}

export function useDeleteChannelUser(channelId?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragchannels/${channelId}/users/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'users'] }),
  })
}

export function useDeleteChannelUsers(channelId?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      ids.length === 1
        ? api.del(`/ragchannels/${channelId}/users/${ids[0]}`)
        : api.del(`/ragchannels/${channelId}/users`, { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...KEY, 'users'] }),
  })
}