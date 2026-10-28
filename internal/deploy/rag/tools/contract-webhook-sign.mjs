// contract-webhook-sign.mjs — Webhook HMAC 签名端到端契约（真实后端 + 本地真实接收端）。
// 证明：带 secret 的订阅投递时携带 X-NexRAG-Signature（对 timestamp.body 的 HMAC-SHA256），
// 接收端用同一 secret 能验真；密钥不匹配时接收端拒绝、投递判为未送达。
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 node contract-webhook-sign.mjs
import crypto from 'node:crypto'
import http from 'node:http'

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
  return { status: r.status, json }
}
const hmac = (secret, ts, body) => 'sha256=' + crypto.createHmac('sha256', secret).update(ts + '.' + body).digest('hex')

// 本地真实接收端：用 expectedSecret 验签，匹配 200、否则 401；记录最近一次请求。
let expectedSecret = 's3cr3t-A'
let last = null
const receiver = http.createServer((req, res) => {
  const chunks = []
  req.on('data', (c) => chunks.push(c))
  req.on('end', () => {
    const body = Buffer.concat(chunks).toString('utf8')
    const sig = req.headers['x-nexrag-signature'] || ''
    const ts = req.headers['x-nexrag-timestamp'] || ''
    const expect = expectedSecret ? hmac(expectedSecret, ts, body) : ''
    const valid = !!sig && !!expect && crypto.timingSafeEqual(Buffer.from(sig), Buffer.from(expect))
    last = { sig, ts, body, valid }
    res.statusCode = valid ? 200 : 401
    res.setHeader('Content-Type', 'application/json')
    res.end(JSON.stringify({ received: true, valid }))
  })
})
await new Promise((r) => receiver.listen(0, '127.0.0.1', r))
const port = receiver.address().port

const stamp = Date.now().toString(36)
const login = await api('POST', '/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

// 正向：订阅 secret 与接收端期望一致 → 投递成功且签名可独立验真
expectedSecret = 's3cr3t-A'
const sub1 = await api('POST', '/ragops/push-subscriptions', {
  name: 'E2E 签名A ' + stamp, channel: 'webhook', target: `http://127.0.0.1:${port}/hook`, event: 'answer', secret: 's3cr3t-A', enabled: true,
}, token)
const sub1Id = sub1.json?.data?.id
ok('create signed subscription', sub1.status === 200 && !!sub1Id && sub1.json?.data?.hasSecret === true, JSON.stringify(sub1.json).slice(0, 200))
ok('secret masked in view', sub1.json?.data?.secretMask === '********' && !JSON.stringify(sub1.json).includes('s3cr3t-A'), JSON.stringify(sub1.json?.data))

const test1 = await api('POST', `/ragops/push-subscriptions/${sub1Id}/test`, {}, token)
ok('signed delivery delivered', test1.status === 200 && test1.json?.data?.delivered === true, JSON.stringify(test1.json).slice(0, 200))
ok('receiver got signature header', !!last?.sig && last.sig.startsWith('sha256='), JSON.stringify(last?.sig))
ok('signature independently valid', !!last && last.valid === true && last.sig === hmac('s3cr3t-A', last.ts, last.body), JSON.stringify(last).slice(0, 200))

// 负向：订阅密钥与接收端期望不同 → 验签失败 → 接收端 401 → 判为未送达
expectedSecret = 'DIFFERENT'
const sub2 = await api('POST', '/ragops/push-subscriptions', {
  name: 'E2E 签名B ' + stamp, channel: 'webhook', target: `http://127.0.0.1:${port}/hook`, event: 'answer', secret: 's3cr3t-B', enabled: true,
}, token)
const sub2Id = sub2.json?.data?.id
const test2 = await api('POST', `/ragops/push-subscriptions/${sub2Id}/test`, {}, token)
ok('forged/mismatched signature rejected', test2.status === 200 && test2.json?.data?.delivered === false && test2.json?.data?.status === 401, JSON.stringify(test2.json).slice(0, 200))

// 无 secret：不带签名头，接收端（期望非空）判 401 → 未送达（证明只有配了密钥才签名）
expectedSecret = 's3cr3t-A'
const sub3 = await api('POST', '/ragops/push-subscriptions', {
  name: 'E2E 无签名 ' + stamp, channel: 'webhook', target: `http://127.0.0.1:${port}/hook`, event: 'answer', secret: '', enabled: true,
}, token)
const sub3Id = sub3.json?.data?.id
ok('unsigned subscription hasSecret false', sub3.json?.data?.hasSecret === false, JSON.stringify(sub3.json?.data))
const test3 = await api('POST', `/ragops/push-subscriptions/${sub3Id}/test`, {}, token)
ok('unsigned delivery carries no signature', test3.json?.data?.delivered === false && (!last || !last.sig), JSON.stringify(test3.json).slice(0, 150))

// 清理
for (const id of [sub1Id, sub2Id, sub3Id]) if (id) await api('DELETE', '/ragops/push-subscriptions/' + id, undefined, token)
const list = await api('GET', '/ragops/push-subscriptions?page=1&pageSize=50&keyword=' + encodeURIComponent(stamp), undefined, token)
ok('cleanup subs', (list.json?.data?.total ?? -1) === 0, JSON.stringify(list.json).slice(0, 200))

receiver.close()
console.log('contract-webhook-sign: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
