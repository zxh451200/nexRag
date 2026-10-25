// contract-reindex-async.mjs — 异步重建索引（大批量）端到端契约（真实后端 + 真实 MySQL + native 引擎）。
// 用法: NEXRAG_BASE=http://127.0.0.1:18080 node contract-reindex-async.mjs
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
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const stamp = Date.now().toString(36)

const login = await req('POST', '/api/v1/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const kb = await req('POST', '/api/v1/ragkbs', { name: 'E2E-异步重建-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 200))

const ids = []
for (let i = 0; i < 22; i++) {
  const text = `异步重建测试文档 ${i + 1}：报销流程第 ${i + 1} 条。`
  const r = await req('POST', '/api/v1/ragdocs', {
    kbId, title: `E2E 异步重建 ${stamp} #${i + 1}`, filename: `async-${i + 1}.txt`, contentType: 'text/plain',
    content: Buffer.from(text, 'utf8').toString('base64'),
  }, token)
  if (r.json?.data?.id) ids.push(r.json.data.id)
}
ok('create 22 docs', ids.length === 22, ids.length + ' created')

const started = await req('POST', '/api/v1/ragops/maintenance/reindex-jobs', { kbId }, token)
const jobId = started.json?.data?.id
ok('start async job', started.status === 200 && !!jobId && started.json?.data?.status === 'running' && started.json?.data?.total >= 22, JSON.stringify(started.json).slice(0, 300))

let job = null
let polls = 0
for (; polls < 120; polls++) {
  await sleep(500)
  const r = await req('GET', '/api/v1/ragops/maintenance/reindex-jobs/' + jobId, undefined, token)
  if (r.status !== 200) { ok('poll job', false, JSON.stringify(r.json).slice(0, 200)); break }
  job = r.json.data
  if (job.status !== 'running') break
}
ok('job finished', !!job && job.status === 'done', JSON.stringify(job).slice(0, 300))
ok('job processed all docs', !!job && job.done === job.total && job.total >= 22, JSON.stringify(job).slice(0, 300))
ok('job reindexed all docs ok', !!job && job.ok >= 22 && job.failed === 0, JSON.stringify(job).slice(0, 300))
ok('job has timestamps', !!job && !!job.startedAt && !!job.finishedAt, JSON.stringify(job).slice(0, 200))

// 清理
if (ids.length > 0) await req('DELETE', '/api/v1/ragdocs?ids=' + ids.map(encodeURIComponent).join(','), undefined, token)
await req('DELETE', '/api/v1/ragkbs/' + kbId, undefined, token)
const docs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=50&keyword=' + encodeURIComponent('E2E 异步重建 ' + stamp), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))
const kbs = await req('GET', '/api/v1/ragkbs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E-异步重建-' + stamp), undefined, token)
ok('cleanup kb', (kbs.json?.data?.total ?? -1) === 0, JSON.stringify(kbs.json).slice(0, 200))

console.log('contract-reindex-async: PASS=' + pass + ' FAIL=' + fail + ' polls=' + polls)
process.exit(fail ? 1 : 0)
