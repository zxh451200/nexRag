// contract-answer-trace.mjs — 回答级链路 trace 端到端契约（SSE done + 会话详情持久化）。
// 用法: NEXRAG_BASE=http://127.0.0.1:18080 node contract-answer-trace.mjs
const BASE = process.env.NEXRAG_BASE || 'http://127.0.0.1:18080'
let pass = 0, fail = 0
function ok(name, cond, detail = '') { if (cond) { pass++; console.log('  PASS ' + name) } else { fail++; console.log('  FAIL ' + name + (detail ? ' :: ' + detail : '')) } }
async function req(method, path, body, token) {
  const headers = { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) }
  const r = await fetch(BASE + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
  const text = await r.text()
  let json; try { json = JSON.parse(text) } catch { json = { raw: text } }
  return { status: r.status, json }
}
const stamp = Date.now().toString(36)

const login = await req('POST', '/api/v1/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const kb = await req('POST', '/api/v1/ragkbs', { name: 'E2E-链路-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 200))

const doc = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E 链路文档 ' + stamp, filename: 'trace.txt', contentType: 'text/plain',
  content: Buffer.from('售后保修期为三年，报销五个工作日到账，年假入职满一年五天。', 'utf8').toString('base64'),
}, token)
const docId = doc.json?.data?.id
ok('create doc', doc.status === 200 && !!docId, JSON.stringify(doc.json).slice(0, 200))

// SSE：POST /ragchats/stream，解析 done 事件
const streamResp = await fetch(BASE + '/api/v1/ragchats/stream', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token },
  body: JSON.stringify({ question: '保修期多久？', kbIds: [kbId] }),
})
ok('stream status', streamResp.status === 200, String(streamResp.status))
const reader = streamResp.body.getReader()
const dec = new TextDecoder()
let buf = '', doneEvent = null, citations = [], mode = ''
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
const messageId = doneEvent?.messageId
const conversationId = doneEvent?.conversationId
ok('sse done has message/conversation', !!messageId && !!conversationId, JSON.stringify(doneEvent).slice(0, 200))
ok('sse done carries trace', !!doneEvent?.trace && Array.isArray(doneEvent.trace.stages) && doneEvent.trace.stages.length >= 2, JSON.stringify(doneEvent?.trace).slice(0, 400))
ok('trace has retrieval hits', Array.isArray(doneEvent?.trace?.retrieval) && doneEvent.trace.retrieval.length >= 1, JSON.stringify(doneEvent?.trace?.retrieval || []).slice(0, 300))
ok('trace has queries', Array.isArray(doneEvent?.trace?.queries) && doneEvent.trace.queries.length >= 1, JSON.stringify(doneEvent?.trace?.queries || []))
ok('trace has mode', !!doneEvent?.trace?.mode, JSON.stringify(doneEvent?.trace?.mode))
ok('sse citations present', citations.length >= 1, JSON.stringify(citations).slice(0, 200))

const detail = await req('GET', '/api/v1/ragchats/conversations/' + conversationId, undefined, token)
const msgs = detail.json?.data?.messages ?? []
const assistant = msgs.find((m) => m.id === messageId)
ok('trace persisted on message', detail.status === 200 && !!assistant?.trace && Array.isArray(assistant.trace.stages), JSON.stringify(assistant?.trace || {}).slice(0, 300))

// 清理
await req('DELETE', '/api/v1/ragchats/conversations/' + conversationId, undefined, token)
await req('DELETE', '/api/v1/ragdocs/' + docId, undefined, token)
await req('DELETE', '/api/v1/ragkbs/' + kbId, undefined, token)
const docs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E 链路文档 ' + stamp), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))

console.log('contract-answer-trace: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
