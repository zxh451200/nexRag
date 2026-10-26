// contract-office.mjs — OOXML（docx / xlsx / pptx）原生正文抽取 + native 检索契约。
// 用法: NEXRAG_BASE=http://127.0.0.1:18080 node contract-office.mjs
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const BASE = process.env.NEXRAG_BASE || 'http://127.0.0.1:18080'
const HERE = path.dirname(fileURLToPath(import.meta.url))
const FIX = path.join(HERE, 'fixtures', 'office')
let pass = 0, fail = 0
function ok(name, cond, detail = '') { if (cond) { pass++; console.log('  PASS ' + name) } else { fail++; console.log('  FAIL ' + name + (detail ? ' :: ' + detail : '')) } }
async function req(method, pathname, body, token) {
  const headers = { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) }
  const r = await fetch(BASE + pathname, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
  const text = await r.text()
  let json; try { json = JSON.parse(text) } catch { json = { raw: text } }
  return { status: r.status, json }
}
const stamp = Date.now().toString(36)

const login = await req('POST', '/api/v1/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const kb = await req('POST', '/api/v1/ragkbs', { name: 'E2E-Office-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 200))

const CASES = [
  {
    file: 'report.docx',
    mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    markers: ['差旅报销制度', '十五个工作日', '| 住宿 | 每晚 500 元 |'],
  },
  {
    file: 'finance.xlsx',
    mime: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    markers: ['## 报销标准', '| 住宿 | 500 | 2024-01-01 |', '以财务最新通知为准'],
  },
  {
    file: 'deck.pptx',
    mime: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
    markers: ['## Slide 1', '2026 差旅政策', '| 餐饮 | 每天 100 元 |'],
  },
]

const docIDs = []
for (const c of CASES) {
  const raw = fs.readFileSync(path.join(FIX, c.file))
  const doc = await req('POST', '/api/v1/ragdocs', {
    kbId, title: 'E2E Office ' + c.file + ' ' + stamp, filename: c.file, contentType: c.mime,
    content: raw.toString('base64'),
  }, token)
  const docId = doc.json?.data?.id
  docIDs.push(docId)
  ok('create ' + c.file, doc.status === 200 && !!docId, JSON.stringify(doc.json).slice(0, 300))
  const view = doc.json?.data ?? {}
  ok(c.file + ' text stored', view.hasText === true && view.textSource === 'file' && (view.textChars ?? 0) > 20, JSON.stringify(view).slice(0, 300))
  ok(c.file + ' no extract error', !view.lastError, String(view.lastError || ''))

  const text = await req('GET', '/api/v1/ragdocs/' + docId + '/text', undefined, token)
  const body = text.json?.data?.text ?? ''
  ok(c.file + ' text endpoint', text.status === 200 && body.length > 20, JSON.stringify(text.json).slice(0, 200))
  for (const m of c.markers) {
    ok(c.file + ' contains ' + m, body.includes(m), body.slice(0, 400))
  }

  const chunks = await req('GET', '/api/v1/ragdocs/' + docId + '/chunks?page=1&pageSize=50', undefined, token)
  const chunkText = (chunks.json?.data ?? []).map((x) => x.content).join('\n')
  ok(c.file + ' ingested as searchable text', chunks.status === 200 && chunkText.length > 20 && c.markers.every((m) => chunkText.includes(m) || m.startsWith('##')), chunkText.slice(0, 300))
}

// 检索侧验证：docx 内容可被问答命中
const streamResp = await fetch(BASE + '/api/v1/ragchats/stream', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token },
  body: JSON.stringify({ question: '住宿标准是多少？', kbIds: [kbId] }),
})
ok('stream status', streamResp.status === 200, String(streamResp.status))
const reader = streamResp.body.getReader()
const dec = new TextDecoder()
let buf = '', doneEvent = null, citations = []
for (;;) {
  const { done, value } = await reader.read()
  if (done) break
  buf += dec.decode(value, { stream: true }).replace(/\r\n/g, '\n')
  let idx
  while ((idx = buf.indexOf('\n\n')) >= 0) {
    const block = buf.slice(0, idx)
    buf = buf.slice(idx + 2)
    let ev = 'message', data = ''
    for (const line of block.split('\n')) {
      if (line.startsWith('event: ')) ev = line.slice(7).trim()
      else if (line.startsWith('data: ')) data += line.slice(6)
    }
    if (!data) continue
    try {
      const payload = JSON.parse(data)
      if (ev === 'done') doneEvent = payload
      else if (ev === 'citations') citations = payload
    } catch { /* ignore */ }
  }
}
ok('answer has citations', Array.isArray(citations) && citations.length >= 1, JSON.stringify(citations).slice(0, 300))
ok('answer cites office chunk', citations.some((c) => /住宿|500/.test(c.content || '')), JSON.stringify(citations).slice(0, 500))
ok('answer not refused', doneEvent?.mode !== 'no_evidence', String(doneEvent?.mode))

// 清理
if (doneEvent?.conversationId) await req('DELETE', '/api/v1/ragchats/conversations/' + doneEvent.conversationId, undefined, token)
for (const id of docIDs) await req('DELETE', '/api/v1/ragdocs/' + id, undefined, token)
await req('DELETE', '/api/v1/ragkbs/' + kbId, undefined, token)
const docs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E Office'), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))

console.log('contract-office: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
