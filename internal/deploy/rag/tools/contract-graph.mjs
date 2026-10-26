// contract-graph.mjs — native GraphRAG 端到端契约：建图 -> 统计/实体/关系 -> 图谱增强问答 trace。
// 用法: NEXRAG_BASE=http://127.0.0.1:18080 node contract-graph.mjs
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

const kb = await req('POST', '/api/v1/ragkbs', { name: 'E2E-图谱-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 200))

const text = '张三负责报销流程。报销流程需要发票。张三提交发票。发票由财务审核。'
const doc = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E 图谱文档 ' + stamp, filename: 'graph.txt', contentType: 'text/plain',
  content: Buffer.from(text, 'utf8').toString('base64'),
}, token)
const docId = doc.json?.data?.id
ok('create doc', doc.status === 200 && !!docId, JSON.stringify(doc.json).slice(0, 200))

const built = await req('POST', '/api/v1/ragops/graph/build', { kbId }, token)
const b = built.json?.data
ok('build graph', built.status === 200 && !!b && !b.note, JSON.stringify(built.json).slice(0, 300))
ok('build scans native chunks', (b?.chunks ?? 0) >= 1, JSON.stringify(b))
ok('build extracts entities', (b?.entities ?? 0) >= 3, JSON.stringify(b))
ok('build extracts relations', (b?.relations ?? 0) >= 1, JSON.stringify(b))

const stats = await req('GET', '/api/v1/ragops/graph/stats?kbId=' + encodeURIComponent(kbId), undefined, token)
const st = stats.json?.data
ok('stats matches build', stats.status === 200 && st?.entities === b?.entities && st?.relations === b?.relations, JSON.stringify(stats.json).slice(0, 300))

const ents = await req('GET', '/api/v1/ragops/graph/entities?page=1&pageSize=50&kbId=' + encodeURIComponent(kbId), undefined, token)
const entList = ents.json?.data?.list ?? []
const names = entList.map((x) => x.name)
ok('entities listed', ents.status === 200 && entList.length >= 3, JSON.stringify(ents.json).slice(0, 300))
ok('entity 报销流程 present', names.includes('报销流程'), JSON.stringify(names).slice(0, 300))
ok('entity mentions counted', entList.every((x) => x.mentions >= 1), JSON.stringify(entList.slice(0, 3)))

const filtered = await req('GET', '/api/v1/ragops/graph/entities?page=1&pageSize=50&keyword=' + encodeURIComponent('发票') + '&kbId=' + encodeURIComponent(kbId), undefined, token)
const fnames = (filtered.json?.data?.list ?? []).map((x) => x.name)
ok('entity keyword filter', filtered.status === 200 && fnames.length >= 1 && fnames.every((n) => n.includes('发票')), JSON.stringify(fnames))

const rels = await req('GET', '/api/v1/ragops/graph/relations?page=1&pageSize=50&kbId=' + encodeURIComponent(kbId), undefined, token)
const relList = rels.json?.data?.list ?? []
ok('relations listed', rels.status === 200 && relList.length >= 1, JSON.stringify(rels.json).slice(0, 300))
ok('relation co_occurs 报销流程-发票', relList.some((r) => r.relation === 'co_occurs' && ((r.source === '报销流程' && r.target === '发票') || (r.source === '发票' && r.target === '报销流程'))), JSON.stringify(relList.slice(0, 3)))

// 图谱增强问答：问题命中实体「报销流程」，trace 应带上 1-hop 邻居查询
const streamResp = await fetch(BASE + '/api/v1/ragchats/stream', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token },
  body: JSON.stringify({ question: '报销流程需要什么？', kbIds: [kbId], graphRag: true }),
})
ok('graph stream status', streamResp.status === 200, String(streamResp.status))
const reader = streamResp.body.getReader()
const dec = new TextDecoder()
let buf = '', doneEvent = null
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
    if (ev !== 'done' || !data) continue
    try { doneEvent = JSON.parse(data) } catch { /* ignore */ }
  }
}
const trace = doneEvent?.trace
ok('trace has graph stage', Array.isArray(trace?.stages) && trace.stages.some((s) => s.name === 'graph'), JSON.stringify(trace?.stages || []).slice(0, 400))
ok('trace graphQueries non-empty', Array.isArray(trace?.graphQueries) && trace.graphQueries.length >= 1, JSON.stringify(trace?.graphQueries || []))

// 清理
if (doneEvent?.conversationId) await req('DELETE', '/api/v1/ragchats/conversations/' + doneEvent.conversationId, undefined, token)
await req('DELETE', '/api/v1/ragdocs/' + docId, undefined, token)
await req('DELETE', '/api/v1/ragkbs/' + kbId, undefined, token)
const docs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E 图谱文档 ' + stamp), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))

console.log('contract-graph: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
