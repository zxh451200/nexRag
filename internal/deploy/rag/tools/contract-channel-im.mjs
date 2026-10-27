// contract-channel-im.mjs — Telegram / Slack 渠道端到端契约（真实后端 + mockmodel 假上游）。
// 覆盖：入站回调验签/secret、检索问答、异步出站（sendMessage / chat.postMessage）确实打到上游、错误凭据被拒。
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-channel-im.mjs
import crypto from 'node:crypto'

const ORIGIN = (process.env.NEXRAG_BASE || 'http://127.0.0.1:18080').replace(/\/+$/, '').replace(/\/api\/v1$/, '')
const API = ORIGIN + '/api/v1'
const MOCK = (process.env.NEXRAG_MOCK_URL || 'http://127.0.0.1:19090').replace(/\/+$/, '').replace(/\/v1$/, '')
let pass = 0, fail = 0
function ok(name, cond, detail = '') { if (cond) { pass++; console.log('  PASS ' + name) } else { fail++; console.log('  FAIL ' + name + (detail ? ' :: ' + detail : '')) } }
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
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
async function rawPost(url, bodyStr, headers) {
  const r = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json', ...headers }, body: bodyStr })
  const text = await r.text()
  let json; try { json = JSON.parse(text) } catch { json = null }
  return { status: r.status, text, json }
}
const stamp = Date.now().toString(36)

const login = await api('POST', '/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const kb = await api('POST', '/ragkbs', { name: 'E2E-IM-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
const doc = await api('POST', '/ragdocs', {
  kbId, title: 'E2E IM 文档 ' + stamp, filename: 'im.txt', contentType: 'text/plain',
  content: Buffer.from('售后保修期为三年，报销五个工作日到账，年假入职满一年五天。', 'utf8').toString('base64'),
}, token)
const docId = doc.json?.data?.id
ok('kb + doc', !!kbId && !!docId)

const app = await api('POST', '/ragapps', { name: 'E2E IM App ' + stamp, mode: 'simple', kbIds: [kbId], enabled: true }, token)
const appId = app.json?.data?.id
ok('create app', app.status === 200 && !!appId, JSON.stringify(app.json).slice(0, 200))

async function lastSend() {
  const r = await fetch(MOCK + '/mock/lastsend')
  return await r.json()
}

// ---------- Telegram ----------
const tgSecret = 'tg-webhook-' + stamp
const tg = await api('POST', '/ragchannels', {
  name: 'E2E TG ' + stamp, provider: 'telegram', appId: 'tg-bot', secret: '123456:BOT-TOKEN',
  token: tgSecret, enabled: true, config: { apiBase: MOCK },
}, token)
const tgId = tg.json?.data?.id
ok('create telegram channel', tg.status === 200 && !!tgId, JSON.stringify(tg.json).slice(0, 200))
if (tgId) await api('POST', '/ragchannels/' + tgId + '/bindings', { appId }, token)

const tgBody = JSON.stringify({ update_id: 1, message: { message_id: Number('9' + Date.now().toString().slice(-6)), chat: { id: 42 }, text: '保修期多久？', from: { id: 7 } } })
const tgOk = await rawPost(API + '/ragchannels/' + tgId + '/callback/telegram', tgBody, { 'X-Telegram-Bot-Api-Secret-Token': tgSecret })
ok('telegram callback answered', tgOk.status === 200 && typeof tgOk.json?.answer === 'string' && tgOk.json.answer.length > 0, JSON.stringify(tgOk.json).slice(0, 200))
const tgBad = await rawPost(API + '/ragchannels/' + tgId + '/callback/telegram', tgBody, { 'X-Telegram-Bot-Api-Secret-Token': 'wrong' })
ok('telegram wrong secret -> 403', tgBad.status === 403, 'status=' + tgBad.status)
await sleep(900)
const tgSend = await lastSend()
ok('telegram outbound reached upstream', String(tgSend.path || '').includes('/sendMessage') && String(tgSend.body?.chat_id) === '42' && tgSend.body?.text === tgOk.json?.answer, JSON.stringify(tgSend).slice(0, 250))

// ---------- Slack ----------
const signingSecret = 'slack-signing-' + stamp
const sl = await api('POST', '/ragchannels', {
  name: 'E2E Slack ' + stamp, provider: 'slack', secret: 'xoxb-mock', token: signingSecret,
  enabled: true, config: { apiBase: MOCK + '/api' },
}, token)
const slId = sl.json?.data?.id
ok('create slack channel', sl.status === 200 && !!slId, JSON.stringify(sl.json).slice(0, 200))
if (slId) await api('POST', '/ragchannels/' + slId + '/bindings', { appId }, token)

const challenge = 'chal-' + stamp
const uv = await rawPost(API + '/ragchannels/' + slId + '/callback/slack', JSON.stringify({ type: 'url_verification', challenge, token: 't' }), {})
ok('slack url_verification echoes challenge', uv.status === 200 && uv.text === challenge, 'body=' + JSON.stringify(uv.text).slice(0, 120))

function slackSign(ts, bodyStr) {
  return 'v0=' + crypto.createHmac('sha256', signingSecret).update('v0:' + ts + ':' + bodyStr).digest('hex')
}
const evBody = JSON.stringify({ type: 'event_callback', event: { type: 'message', text: '年假怎么算？', user: 'U7', channel: 'C7' } })
const ts = String(Math.floor(Date.now() / 1000))
const evOk = await rawPost(API + '/ragchannels/' + slId + '/callback/slack', evBody, { 'X-Slack-Request-Timestamp': ts, 'X-Slack-Signature': slackSign(ts, evBody) })
ok('slack signed event accepted', evOk.status === 200 && evOk.text === 'OK', 'status=' + evOk.status + ' body=' + evOk.text)
const evBad = await rawPost(API + '/ragchannels/' + slId + '/callback/slack', evBody, { 'X-Slack-Request-Timestamp': ts, 'X-Slack-Signature': 'v0=deadbeef' })
ok('slack bad signature -> 403', evBad.status === 403, 'status=' + evBad.status)
await sleep(900)
const slSend = await lastSend()
ok('slack outbound reached upstream', String(slSend.path || '').includes('/chat.postMessage') && slSend.auth === 'Bearer xoxb-mock' && slSend.body?.channel === 'C7', JSON.stringify(slSend).slice(0, 250))

// ---------- 清理 ----------
if (tgId) await api('DELETE', '/ragchannels/' + tgId, undefined, token)
if (slId) await api('DELETE', '/ragchannels/' + slId, undefined, token)
if (appId) await api('DELETE', '/ragapps/' + appId, undefined, token)
if (docId) await api('DELETE', '/ragdocs/' + docId, undefined, token)
await api('DELETE', '/ragkbs/' + kbId, undefined, token)
const docs = await api('GET', '/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E IM 文档 ' + stamp), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))

console.log('contract-channel-im: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
