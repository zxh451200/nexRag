import { defineMock, genId, mockError } from '@/framework/request/mock'
import type {
  Channel,
  ChannelBinding,
  ChannelBindingForm,
  ChannelForm,
  ChannelMessage,
  ChannelUser,
  ChannelUserForm,
} from './api'

const T = '2025-03-01T10:00:00.000Z'

let channels: Channel[] = [
  {
    id: '1880000000000003001',
    name: '企业微信客服',
    provider: 'wecom',
    appId: 'ww-demo-corp',
    agentId: '1000002',
    secret: '********',
    token: 'demo-token',
    aesKey: '',
    encodingAesKey: '',
    enabled: true,
    config: { kbIds: [] },
    callbackUrl: '/api/v1/ragchannels/1880000000000003001/callback/wecom',
    createdAt: T,
    updatedAt: T,
  },
]

const bindings: ChannelBinding[] = []
let channelUsers: ChannelUser[] = [
  { id: '1880000000000003201', channelId: '1880000000000003001', externalUserId: 'wxid_demo', nickname: '老王', boundUserId: '1880000000000001001', createdAt: T, updatedAt: T },
  { id: '1880000000000003202', channelId: '1880000000000003001', externalUserId: 'wxid_zhangsan', nickname: '张三', boundUserId: '', createdAt: T, updatedAt: T },
  { id: '1880000000000003203', channelId: '1880000000000003001', externalUserId: 'wxid_lisi', nickname: '李四', boundUserId: '', createdAt: T, updatedAt: T },
  { id: '1880000000000003204', channelId: '1880000000000003001', externalUserId: 'wxid_wangwu', nickname: '王五', boundUserId: '1880000000000001002', createdAt: T, updatedAt: T },
]

const findChannelUser = (channelId: string, userId: string) =>
  channelUsers.find((x) => x.id === userId && x.channelId === channelId) ?? mockError(404, 'Not found')

let messages: ChannelMessage[] = [
  {
    id: '1880000000000003101',
    channelId: '1880000000000003001',
    externalUserId: 'wxid_demo',
    direction: 'in',
    content: '你好，保修期多久？',
    msgId: 'msg-1',
    status: 'replied',
    reply: '',
    mediaKind: '',
    mediaName: '',
    mediaKey: '',
    mediaSize: 0,
    createdAt: T,
    updatedAt: T,
  },
  {
    id: '1880000000000003102',
    channelId: '1880000000000003001',
    externalUserId: 'wxid_demo',
    direction: 'out',
    content: '整机保修两年。',
    msgId: 'msg-1',
    status: 'replied',
    reply: '整机保修两年。',
    mediaKind: '',
    mediaName: '',
    mediaKey: '',
    mediaSize: 0,
    createdAt: T,
    updatedAt: T,
  },
]

const findChannel = (id: string) => channels.find((x) => x.id === id) ?? mockError(404, 'Not found')
const order = (a: { id: string }, b: { id: string }) => b.id.localeCompare(a.id)

defineMock([
  {
    method: 'GET',
    url: '/ragchannels',
    handler: ({ query }) => {
      let rows = channels.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw) || x.appId.toLowerCase().includes(kw))
      const provider = String(query.provider ?? '')
      if (provider) rows = rows.filter((x) => x.provider === provider)
      rows.sort(order)
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
    },
  },
  { method: 'GET', url: '/ragchannels/:id', handler: ({ params }) => findChannel(params.id) },
  {
    method: 'POST',
    url: '/ragchannels',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as ChannelForm
      const id = genId()
      const row: Channel = {
        ...f,
        secret: f.secret ? '********' : '',
        id,
        callbackUrl: `/api/v1/ragchannels/${id}/callback/${f.provider}`,
        createdAt: now,
        updatedAt: now,
      }
      channels = [...channels, row]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragchannels/:id',
    handler: ({ params, body }) => {
      const cur = findChannel(params.id)
      const f = body as ChannelForm
      const next: Channel = {
        ...cur,
        ...f,
        secret: f.secret && f.secret !== '********' ? '********' : cur.secret,
        id: cur.id,
        callbackUrl: `/api/v1/ragchannels/${cur.id}/callback/${f.provider}`,
        updatedAt: new Date().toISOString(),
      }
      channels = channels.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragchannels/:id',
    handler: ({ params }) => {
      channels = channels.filter((x) => x.id !== params.id)
      messages = messages.filter((x) => x.channelId !== params.id)
      return null
    },
  },
  {
    method: 'DELETE',
    url: '/ragchannels',
    handler: ({ query }) => {
      const ids = String(query.ids ?? '').split(',')
      channels = channels.filter((x) => !ids.includes(x.id))
      return null
    },
  },
  {
    method: 'GET',
    url: '/ragchannels/:id/bindings',
    handler: ({ params }) => bindings.filter((x) => x.channelId === params.id).sort(order),
  },
  {
    method: 'POST',
    url: '/ragchannels/:id/bindings',
    handler: ({ params, body }) => {
      const now = new Date().toISOString()
      const f = body as ChannelBindingForm
      const row: ChannelBinding = {
        id: genId(),
        channelId: params.id,
        appId: f.appId,
        appName: `应用 ${f.appId}`,
        enabled: f.enabled,
        createdAt: now,
        updatedAt: now,
      }
      bindings.push(row)
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragchannels/:id/bindings/:bindingId',
    handler: ({ params, body }) => {
      const idx = bindings.findIndex((x) => x.id === params.bindingId)
      if (idx < 0) mockError(404, 'Not found')
      const f = body as ChannelBindingForm
      bindings[idx] = { ...bindings[idx], appId: f.appId, enabled: f.enabled, updatedAt: new Date().toISOString() }
      return bindings[idx]
    },
  },
  {
    method: 'DELETE',
    url: '/ragchannels/:id/bindings/:bindingId',
    handler: ({ params }) => {
      const idx = bindings.findIndex((x) => x.id === params.bindingId)
      if (idx >= 0) bindings.splice(idx, 1)
      return null
    },
  },
  {
    method: 'GET',
    url: '/ragchannels/:id/messages',
    handler: ({ params, query }) => {
      let rows = messages.filter((x) => x.channelId === params.id)
      const direction = String(query.direction ?? '')
      if (direction) rows = rows.filter((x) => x.direction === direction)
      rows.sort(order)
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
    },
  },
  {
    method: 'GET',
    url: '/ragchannels/:id/users',
    handler: ({ params, query }) => {
      let rows = channelUsers.filter((x) => x.channelId === params.id)
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw)
        rows = rows.filter(
          (x) => x.externalUserId.toLowerCase().includes(kw) || x.nickname.toLowerCase().includes(kw),
        )
      rows.sort(order)
      const page = Number(query.page ?? 1)
      const pageSize = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * pageSize, page * pageSize), total: rows.length, page, pageSize }
    },
  },
  {
    method: 'GET',
    url: '/ragchannels/:id/users/:userId',
    handler: ({ params }) => findChannelUser(params.id, params.userId),
  },
  {
    method: 'PUT',
    url: '/ragchannels/:id/users/:userId',
    handler: ({ params, body }) => {
      const cur = findChannelUser(params.id, params.userId)
      const f = body as ChannelUserForm
      const next: ChannelUser = {
        ...cur,
        nickname: f.nickname,
        boundUserId: f.boundUserId,
        updatedAt: new Date().toISOString(),
      }
      channelUsers = channelUsers.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  {
    method: 'DELETE',
    url: '/ragchannels/:id/users/:userId',
    handler: ({ params }) => {
      const cur = findChannelUser(params.id, params.userId)
      channelUsers = channelUsers.filter((x) => x.id !== cur.id)
      return null
    },
  },
  {
    method: 'DELETE',
    url: '/ragchannels/:id/users',
    handler: ({ params, query }) => {
      const ids = String(query.ids ?? '').split(',').filter(Boolean)
      channelUsers = channelUsers.filter((x) => !(x.channelId === params.id && ids.includes(x.id)))
      return null
    },
  },

])