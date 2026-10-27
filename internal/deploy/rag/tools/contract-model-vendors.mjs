// contract-model-vendors.mjs — 多厂商模型适配器端到端契约（真实后端 + mockmodel 的 Anthropic / Gemini 端点）。
// 证明：把 kind=llm 模型的 provider 设为 anthropic / gemini 后，问答链路会走对应供应商的请求/流式映射。
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-model-vendors.mjs
const ORIGIN = (process.env.NEXRAG_BASE || 'http://127.0.0.1:18080').replace(/\/+$/, '').replace(/\/api\/v1$/, '')
const API = ORIGIN + '/api/v1'
const MOCK = (process.env.NEXRAG_MOCK_URL || 'http://127.0.0.1:19090').replace(/\/+$/, '').replace(/\/v1$/, '')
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

// 走 ragchat SSE，累加 delta 文本 + 读 done.mode
async function askStream(token, question, kbIds) {
  const resp = await fetch(API + '/ragchats/stream', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token },
    body: JSON.stringify({ question, kbIds }),
  })
  const reader = resp.body.getReader()
  const dec = new TextDecoder()
  let buf = '', text = '', mode = ''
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
        if (ev === 'delta') text += payload.text || ''
        else if (ev === 'done') mode = payload.mode || ''
      } catch { /* ignore */ }
    }
  }
  return { text, mode }
}

const stamp = Date.now().toString(36)
const login = await api('POST', '/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const kb = await api('POST', '/ragkbs', { name: 'E2E-Vendor-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 200))

const doc = await api('POST', '/ragdocs', {
  kbId, title: 'E2E 供应商文档 ' + stamp, filename: 'v.txt', contentType: 'text/plain',
  content: Buffer.from('售后保修期为三年，报销五个工作日到账，年假入职满一年五天。', 'utf8').toString('base64'),
}, token)
const docId = doc.json?.data?.id
ok('create doc', doc.status === 200 && !!docId, JSON.stringify(doc.json).slice(0, 200))

async function runProvider(provider, marker) {
  const model = await api('POST', '/ragmodels', {
    kind: 'llm', name: 'E2E ' + provider + ' ' + stamp, provider,
    baseUrl: MOCK, model: 'mock-' + provider, apiKey: 'vendor-test-key', enabled: true, isDefault: true,
  }, token)
  const modelId = model.json?.data?.id
  ok('create ' + provider + ' model', model.status === 200 && !!modelId, JSON.stringify(model.json).slice(0, 200))
  if (!modelId) return
  const { text, mode } = await askStream(token, '保修期多久？', [kbId])
  ok(provider + ' adapter used (mode=llm)', mode === 'llm', 'mode=' + mode)
  ok(provider + ' answer via native protocol', text.includes(marker), 'text=' + JSON.stringify(text).slice(0, 200))
  await api('DELETE', '/ragmodels/' + modelId, undefined, token)
}

await runProvider('anthropic', 'anthropic-mock')
await runProvider('gemini', 'gemini-mock')

// 清理
if (docId) await api('DELETE', '/ragdocs/' + docId, undefined, token)
await api('DELETE', '/ragkbs/' + kbId, undefined, token)
const docs = await api('GET', '/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E 供应商文档 ' + stamp), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))

console.log('contract-model-vendors: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
