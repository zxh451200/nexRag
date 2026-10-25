// contract-doctext.mjs — 文档正文留存 / OCR 校对 / 重新入库 / 数据源同步间隔端到端契约（真实后端 + 真实 MySQL）
// 用法: NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-doctext.mjs
const BASE = process.env.NEXRAG_BASE || 'http://127.0.0.1:18080'
let pass = 0, fail = 0
function ok(name, cond, detail = '') { if (cond) { pass++; console.log('  PASS ' + name) } else { fail++; console.log('  FAIL ' + name + (detail ? ' :: ' + detail : '')) } }
async function req(method, path, body, token, extra = {}) {
  const headers = { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}), ...extra }
  const r = await fetch(BASE + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
  const text = await r.text()
  let json
  try { json = JSON.parse(text) } catch { json = { raw: text } }
  return { status: r.status, headers: r.headers, json }
}
const stamp = Date.now().toString(36)

const login = await req('POST', '/api/v1/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
ok('login', login.status === 200 && !!login.json?.data?.accessToken, JSON.stringify(login.json))
const token = login.json?.data?.accessToken
if (!token) process.exit(1)

// 新建知识库（保证 native 引擎 dataset 就绪），结束后删除
const kb = await req('POST', '/api/v1/ragkbs', { name: 'E2E-文本-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('kb ready', !!kbId, JSON.stringify(kb.json).slice(0, 300))

const original = '报销流程：提交发票后 3 个工作日到账。'
const created = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E 文本校对 ' + stamp, filename: 'e2e.txt', contentType: 'text/plain',
  content: Buffer.from(original, 'utf8').toString('base64'),
}, token)
const docId = created.json?.data?.id
ok('create text doc', created.status === 200 && !!docId, JSON.stringify(created.json).slice(0, 300))
console.log('   [info] created status=' + created.json?.data?.status + ' lastError=' + created.json?.data?.lastError)

const t1 = await req('GET', '/api/v1/ragdocs/' + docId + '/text', undefined, token)
ok('get text', t1.status === 200 && t1.json?.data?.text === original && t1.json?.data?.source === 'file', JSON.stringify(t1.json))

const edited = '人工校对后的正文：报销 5 个工作日到账。'
const saved = await req('PUT', '/api/v1/ragdocs/' + docId + '/text', { text: edited, reingest: true }, token)
ok('save text + reingest', saved.status === 200 && saved.json?.data?.hasText === true && saved.json?.data?.textSource === 'manual', JSON.stringify(saved.json).slice(0, 300))
console.log('   [info] saved status=' + saved.json?.data?.status + ' chunks=' + saved.json?.data?.chunkCount + ' lastError=' + saved.json?.data?.lastError)

const t2 = await req('GET', '/api/v1/ragdocs/' + docId + '/text', undefined, token)
ok('get edited text', t2.status === 200 && t2.json?.data?.text === edited, JSON.stringify(t2.json))

const chunks = await req('GET', '/api/v1/ragdocs/' + docId + '/chunks', undefined, token)
const chunkText = (chunks.json?.data ?? []).map((c) => c.content).join('\n')
ok('reingested chunks contain edited text', chunks.status === 200 && chunkText.includes('报销 5 个工作日'), chunkText.slice(0, 120))

const emptyReingest = await req('PUT', '/api/v1/ragdocs/' + docId + '/text', { text: '   ', reingest: true }, token)
ok('empty text + reingest rejected', emptyReingest.status === 400, JSON.stringify(emptyReingest.json))

// 数据源同步间隔 roundtrip
const src = await req('POST', '/api/v1/ragdocs/sync-sources', {
  kbId, kind: 'web', name: 'E2E interval ' + stamp, config: { url: 'http://example.com' }, enabled: false, intervalSec: 120,
}, token)
const srcId = src.json?.data?.id
ok('sync source interval 120', src.status === 200 && src.json?.data?.intervalSec === 120, JSON.stringify(src.json))

const srcUp = await req('PUT', '/api/v1/ragdocs/sync-sources/' + srcId, {
  kbId, kind: 'web', name: 'E2E interval ' + stamp, config: { url: 'http://example.com' }, enabled: false, intervalSec: 300,
}, token)
ok('sync source interval update 300', srcUp.status === 200 && srcUp.json?.data?.intervalSec === 300, JSON.stringify(srcUp.json))

// 备份列表（local 对象存储）
const backups = await req('GET', '/api/v1/ragops/maintenance/backups', undefined, token)
ok('maintenance backups', backups.status === 200 && Array.isArray(backups.json?.data?.items), JSON.stringify(backups.json).slice(0, 160))

// 请求 ID 头复核（已由 contract-trace 覆盖，这里做一次快速回归）
const trace = await req('GET', '/api/v1/ragkbs?page=1&pageSize=1', undefined, token, { 'X-Request-Id': 'e2e-text-' + stamp })
ok('request id header', trace.headers.get('x-request-id') === 'e2e-text-' + stamp)

// 清理
await req('DELETE', '/api/v1/ragdocs/sync-sources/' + srcId, undefined, token)
await req('DELETE', '/api/v1/ragdocs/' + docId, undefined, token)
await req('DELETE', '/api/v1/ragkbs/' + kbId, undefined, token)
const gone = await req('GET', '/api/v1/ragdocs/' + docId, undefined, token)
ok('cleanup doc', gone.status === 404, JSON.stringify(gone.json))
const srcList = await req('GET', '/api/v1/ragdocs/sync-sources?page=1&pageSize=50&keyword=' + encodeURIComponent('E2E interval ' + stamp), undefined, token)
ok('cleanup sync source', (srcList.json?.data?.total ?? -1) === 0, JSON.stringify(srcList.json))

console.log('contract-doctext: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
