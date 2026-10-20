import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { VoiceProfile, VoiceForm } from './api'

const T = '2025-03-01T10:00:00.000Z'

let items: VoiceProfile[] = [
  { id: '1892000000000000001', name: '语音识别（faster-whisper）', kind: 'asr', provider: 'openai', baseUrl: 'http://localhost:9000/v1', model: 'faster-whisper', voice: '', apiKey: '********', enabled: true, isDefault: true, createdAt: T, updatedAt: T },
  { id: '1892000000000000002', name: '语音合成（CosyVoice）', kind: 'tts', provider: 'openai', baseUrl: 'http://localhost:9001/v1', model: 'cosyvoice', voice: '中文女', apiKey: '********', enabled: true, isDefault: true, createdAt: T, updatedAt: T },
]

const find = (id: string) => items.find((x) => x.id === id) ?? mockError(404, 'Not found')

defineMock([
  {
    method: 'GET',
    url: '/ragvoices/profiles',
    handler: ({ query }) => {
      let rows = items.slice()
      const kw = String(query.keyword ?? '').trim().toLowerCase()
      if (kw) rows = rows.filter((x) => x.name.toLowerCase().includes(kw))
      if (query.kind) rows = rows.filter((x) => x.kind === query.kind)
      rows.sort((a, b) => b.id.localeCompare(a.id))
      const page = Number(query.page ?? 1)
      const size = Number(query.pageSize ?? 10)
      return { list: rows.slice((page - 1) * size, page * size), total: rows.length, page, pageSize: size }
    },
  },
  { method: 'GET', url: '/ragvoices/profiles/:id', handler: ({ params }) => find(params.id) },
  {
    method: 'POST',
    url: '/ragvoices/profiles',
    handler: ({ body }) => {
      const now = new Date().toISOString()
      const f = body as VoiceForm
      const row: VoiceProfile = { ...f, id: genId(), apiKey: f.apiKey ? '********' : '', createdAt: now, updatedAt: now }
      items = [row, ...items]
      return row
    },
  },
  {
    method: 'PUT',
    url: '/ragvoices/profiles/:id',
    handler: ({ params, body }) => {
      const cur = find(params.id)
      const f = body as VoiceForm
      const next: VoiceProfile = { ...cur, ...f, id: cur.id, apiKey: f.apiKey === '********' ? cur.apiKey : '********', updatedAt: new Date().toISOString() }
      items = items.map((x) => (x.id === cur.id ? next : x))
      return next
    },
  },
  { method: 'DELETE', url: '/ragvoices/profiles/:id', handler: ({ params }) => { items = items.filter((x) => x.id !== params.id); return null } },
  {
    method: 'DELETE',
    url: '/ragvoices/profiles',
    handler: ({ query }) => {
      const ids = String(query.ids ?? '').split(',')
      items = items.filter((x) => !ids.includes(x.id))
      return null
    },
  },
  { method: 'POST', url: '/ragvoices/transcribe', handler: () => ({ text: '这是一段模拟的语音转写文本。' }) },
  { method: 'POST', url: '/ragvoices/speech', handler: () => ({ ok: true }) },
])