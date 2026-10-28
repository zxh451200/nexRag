// contract-whitelabel.mjs — 应用级白标（品牌色 / logo / 隐藏署名）端到端契约（真实后端）。
// 断言公开页 HTML 注入品牌色、logo，非法色值回落默认，hideBranding 去掉「由 nexRAG 提供」署名。
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 node contract-whitelabel.mjs
const BASE = (process.env.NEXRAG_BASE || 'http://127.0.0.1:18080').replace(/\/+$/, '').replace(/\/api\/v1$/, '')
const API = BASE + '/api/v1'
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
  return { status: r.status, json, text }
}
const stamp = Date.now().toString(36)

const login = await api('POST', '/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

async function publish(name, extra) {
  const app = await api('POST', '/ragapps', { name, mode: 'simple', kbIds: [], enabled: true, ...extra }, token)
  const appId = app.json?.data?.id
  if (!appId) return { appId: null }
  const pub = await api('POST', '/ragapps/' + appId + '/publish', { channel: 'web' }, token)
  const tok = pub.json?.data?.token
  return { appId, tok }
}

// 应用 A：自定义品牌色 + logo + 保留署名
const a = await publish('E2E 白标A ' + stamp, { brandColor: '#0ea5e9', brandLogoUrl: 'https://cdn.example.com/acme.png', hideBranding: false })
ok('create+publish A', !!a.appId && !!a.tok, JSON.stringify(a).slice(0, 200))
const pageA = await fetch(API + '/ragapps/public/' + a.tok)
const htmlA = await pageA.text()
ok('A branded color applied', htmlA.includes('--brand:#0ea5e9'), htmlA.slice(0, 200))
ok('A logo rendered in header', htmlA.includes('src="https://cdn.example.com/acme.png"'), '')
ok('A shows provider footer', htmlA.includes('由 nexRAG 提供'), '')

// 应用 B：非法色值回落默认 + 隐藏署名（色值 ≤16 字符，绕过长度校验、验证归一化）
const b = await publish('E2E 白标B ' + stamp, { brandColor: 'red}body{x', hideBranding: true })
ok('create+publish B', !!b.appId && !!b.tok, JSON.stringify(b).slice(0, 200))
const pageB = await fetch(API + '/ragapps/public/' + b.tok)
const htmlB = await pageB.text()
ok('B invalid color falls back to default', htmlB.includes('--brand:#2563eb') && !htmlB.includes('display:none'), htmlB.slice(0, 200))
ok('B hides provider footer', !htmlB.includes('由 nexRAG 提供'), '')

// 管理接口回显品牌字段
const getA = await api('GET', '/ragapps/' + a.appId, undefined, token)
ok('A brand fields persisted', getA.json?.data?.brandColor === '#0ea5e9' && getA.json?.data?.hideBranding === false, JSON.stringify(getA.json?.data).slice(0, 250))

// 清理
if (a.appId) await api('DELETE', '/ragapps/' + a.appId, undefined, token)
if (b.appId) await api('DELETE', '/ragapps/' + b.appId, undefined, token)
const list = await api('GET', '/ragapps?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E 白标'), undefined, token)
ok('cleanup apps', (list.json?.data?.total ?? -1) === 0, JSON.stringify(list.json).slice(0, 200))

console.log('contract-whitelabel: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
