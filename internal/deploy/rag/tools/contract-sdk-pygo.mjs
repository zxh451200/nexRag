// contract-sdk-pygo.mjs — 官方 Python / Go SDK 真实后端端到端契约（真实后端 + mockmodel）。
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-sdk-pygo.mjs
// 依赖：本机 python3 与 go（无外部网络；Go 检查用 replace 指向仓库内 SDK 模块）。
import { execFileSync } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const HERE = path.dirname(fileURLToPath(import.meta.url))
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

const kb = await api('POST', '/ragkbs', { name: 'E2E-SDKPG-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 200))

const doc = await api('POST', '/ragdocs', {
  kbId, title: 'E2E SDKPG 文档 ' + stamp, filename: 'sdk.txt', contentType: 'text/plain',
  content: Buffer.from('售后保修期为三年，年假入职满一年五天。', 'utf8').toString('base64'),
}, token)
const docId = doc.json?.data?.id
ok('create doc', doc.status === 200 && !!docId, JSON.stringify(doc.json).slice(0, 200))

const embModel = await api('POST', '/ragmodels', {
  kind: 'embedding', name: 'E2E SDKPG Embed ' + stamp, provider: 'openai',
  baseUrl: MOCK + '/v1', model: 'mock-embed', dimension: 64, enabled: true, isDefault: true,
}, token)
const embModelId = embModel.json?.data?.id
ok('create embedding model', embModel.status === 200 && !!embModelId, JSON.stringify(embModel.json).slice(0, 200))

const rrModel = await api('POST', '/ragmodels', {
  kind: 'rerank', name: 'E2E SDKPG Rerank ' + stamp, provider: 'openai',
  baseUrl: MOCK + '/v1', model: 'mock-rerank', enabled: true, isDefault: true,
}, token)
const rrModelId = rrModel.json?.data?.id
ok('create rerank model', rrModel.status === 200 && !!rrModelId, JSON.stringify(rrModel.json).slice(0, 200))

const key = await api('POST', '/ragapis/keys', { name: 'E2E SDKPG Key ' + stamp, scopes: '', kbIds: [kbId], enabled: true }, token)
const rawKey = key.json?.data?.key
const keyId = key.json?.data?.id
ok('create api key', key.status === 200 && !!rawKey, JSON.stringify(key.json).slice(0, 200))

function run(cmd, args, opts) {
  try {
    const out = execFileSync(cmd, args, { encoding: 'utf8', stdio: 'pipe', ...opts })
    return { code: 0, out }
  } catch (e) {
    return { code: e.status ?? -1, out: (e.stdout || '') + (e.stderr || '') + (e.message || '') }
  }
}

// Python SDK
const pyDir = path.join(HERE, '..', 'sdk', 'python')
const py = run('python', [path.join(HERE, 'sdkcheck', 'py_check.py')], {
  env: { ...process.env, NEXRAG_BASE: API, NEXRAG_API_KEY: rawKey, NEXRAG_SDK_PY: pyDir },
})
for (const line of py.out.split(/\r?\n/)) { if (line.trim()) console.log('    ' + line.trim()) }
ok('python sdk e2e', py.code === 0 && py.out.includes('PY_CHECK_OK'), 'exit=' + py.code)

// Go SDK
const goDir = path.join(HERE, 'sdkcheck', 'go')
const go = run('go', ['run', '.'], { cwd: goDir, env: { ...process.env, NEXRAG_BASE: API, NEXRAG_API_KEY: rawKey, GOFLAGS: '-mod=mod' } })
for (const line of go.out.split(/\r?\n/)) { if (line.trim()) console.log('    ' + line.trim()) }
ok('go sdk e2e', go.code === 0 && go.out.includes('GO_CHECK_OK'), 'exit=' + go.code)

// 清理
if (keyId) await api('DELETE', '/ragapis/keys/' + keyId, undefined, token)
if (docId) await api('DELETE', '/ragdocs?ids=' + encodeURIComponent(docId), undefined, token)
if (embModelId) await api('DELETE', '/ragmodels/' + embModelId, undefined, token)
if (rrModelId) await api('DELETE', '/ragmodels/' + rrModelId, undefined, token)
await api('DELETE', '/ragkbs/' + kbId, undefined, token)
const docs = await api('GET', '/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E SDKPG 文档 ' + stamp), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))

console.log('contract-sdk-pygo: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
