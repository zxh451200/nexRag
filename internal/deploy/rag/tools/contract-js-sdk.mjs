// contract-js-sdk.mjs — nexRag 官方 JS SDK + Web Widget 端到端契约（真实后端 + mockmodel）。
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-js-sdk.mjs
import { NexRAG } from '../sdk/js/nexrag.mjs'

const ORIGIN = (process.env.NEXRAG_BASE || 'http://127.0.0.1:18080').replace(/\/+$/, '').replace(/\/api\/v1$/, '')
const API = ORIGIN + '/api/v1'
const MOCK = process.env.NEXRAG_MOCK_URL || 'http://127.0.0.1:19090'
let pass = 0, fail = 0
function ok(name, cond, detail = '') { if (cond) { pass++; console.log('  PASS ' + name) } else { fail++; console.log('  FAIL ' + name + (detail ? ' :: ' + detail : '')) } }
async function api(method, p, body, token) {
  const r = await fetch(API + p, {
    method,
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await r.text()
  let json; try { json = JSON.parse(text) } catch { json = { raw: text } }
  return { status: r.status, json }
}
const stamp = Date.now().toString(36)

const login = await api('POST', '/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const kb = await api('POST', '/ragkbs', { name: 'E2E-SDK-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 200))

const doc = await api('POST', '/ragdocs', {
  kbId, title: 'E2E SDK 文档 ' + stamp, filename: 'sdk.txt', contentType: 'text/plain',
  content: Buffer.from('售后保修期为三年，年假入职满一年五天。', 'utf8').toString('base64'),
}, token)
const docId = doc.json?.data?.id
ok('create doc', doc.status === 200 && !!docId, JSON.stringify(doc.json).slice(0, 200))

const embModel = await api('POST', '/ragmodels', {
  kind: 'embedding', name: 'E2E SDK Embed ' + stamp, provider: 'openai',
  baseUrl: MOCK + '/v1', model: 'mock-embed', dimension: 64, enabled: true, isDefault: true,
}, token)
const embModelId = embModel.json?.data?.id
ok('create embedding model', embModel.status === 200 && !!embModelId, JSON.stringify(embModel.json).slice(0, 200))

const rrModel = await api('POST', '/ragmodels', {
  kind: 'rerank', name: 'E2E SDK Rerank ' + stamp, provider: 'openai',
  baseUrl: MOCK + '/v1', model: 'mock-rerank', enabled: true, isDefault: true,
}, token)
const rrModelId = rrModel.json?.data?.id
ok('create rerank model', rrModel.status === 200 && !!rrModelId, JSON.stringify(rrModel.json).slice(0, 200))

const key = await api('POST', '/ragapis/keys', { name: 'E2E SDK Key ' + stamp, scopes: '', kbIds: [kbId], enabled: true }, token)
const rawKey = key.json?.data?.key
const keyId = key.json?.data?.id
ok('create api key', key.status === 200 && !!rawKey, JSON.stringify(key.json).slice(0, 200))

const client = new NexRAG({ baseUrl: API, apiKey: rawKey })
try {
  const models = await client.models()
  ok('sdk models', Array.isArray(models.data) && models.data.length > 0, JSON.stringify(models).slice(0, 200))

  const chat = await client.chat({ messages: [{ role: 'user', content: '保修期多久？' }] })
  const answer = chat?.choices?.[0]?.message?.content ?? ''
  ok('sdk chat', answer.length > 0, JSON.stringify(chat).slice(0, 300))

  let streamed = ''
  let chunks = 0
  for await (const chunk of client.streamChat({ messages: [{ role: 'user', content: '保修期多久？' }] })) {
    chunks++
    streamed += chunk?.choices?.[0]?.delta?.content ?? ''
  }
  ok('sdk stream chat', chunks >= 1 && streamed.length > 0, 'chunks=' + chunks + ' chars=' + streamed.length)

  const emb = await client.embeddings(['hello'])
  ok('sdk embeddings', Array.isArray(emb.data) && emb.data[0]?.embedding?.length === 64, JSON.stringify(emb).slice(0, 200))

  const rr = await client.rerank('报销', ['报销流程', '年假制度'])
  ok('sdk rerank', Array.isArray(rr.results) && rr.results.length === 2, JSON.stringify(rr).slice(0, 200))
} catch (e) {
  ok('sdk calls', false, e?.message || String(e))
}

// Widget 脚本（匿名端点）
const widget = await fetch(API + '/ragapps/widget.js')
const widgetBody = await widget.text()
ok('widget script served', widget.status === 200 && /javascript/.test(widget.headers.get('content-type') || '') && widgetBody.includes('data-app-token') && widgetBody.includes('nexrag-fab'), widgetBody.slice(0, 120))

// 清理
if (keyId) await api('DELETE', '/ragapis/keys/' + keyId, undefined, token)
if (docId) await api('DELETE', '/ragdocs?ids=' + encodeURIComponent(docId), undefined, token)
if (kbId) await api('DELETE', '/ragkbs/' + kbId, undefined, token)
if (embModelId) await api('DELETE', '/ragmodels/' + embModelId, undefined, token)
if (rrModelId) await api('DELETE', '/ragmodels/' + rrModelId, undefined, token)

const kbs = await api('GET', '/ragkbs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E-SDK-' + stamp), undefined, token)
ok('cleanup', (kbs.json?.data?.total ?? -1) === 0, JSON.stringify(kbs.json).slice(0, 200))

console.log('contract-js-sdk: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
