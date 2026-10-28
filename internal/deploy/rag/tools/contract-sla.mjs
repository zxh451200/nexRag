// contract-sla.mjs — 工单首响 SLA 端到端契约（真实后端 + 真实 MySQL + mockmodel 假上游）。
//
// 覆盖：① 渠道工单按渠道 config 的 slaMinutes 计算首响截止（0 = 立即超时）；
//      ② 站内工单用全局默认（默认 60 分钟）且状态 pending；
//      ③ 超时未响应的工单被扫描催办一次（站内消息中心，收件人=能看工单的人/超管兜底），
//         同一张单不重复催；④ 坐席首响写入 firstReplyAt，之后 SLA 状态变为 breached/met 且不再催；
//      ⑤ 手动扫描接口可运维触发；⑥ 清理后工单与提醒消息都不残留。
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-sla.mjs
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
const stamp = Date.now().toString(36)
const secret = 'sla-' + stamp

const login = await api('POST', '/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

// ---------- 渠道工单：slaMinutes=0 -> 立即超时 ----------
const chForm = {
  name: 'E2E SLA TG ' + stamp, provider: 'telegram', appId: 'tg-sla', secret: '999:SLATOKEN',
  token: secret, enabled: true,
  config: { apiBase: MOCK, handoffKeywords: '转人工', slaMinutes: '0' },
}
const ch = await api('POST', '/ragchannels', chForm, token)
const chId = ch.json?.data?.id
ok('create channel', ch.status === 200 && !!chId, JSON.stringify(ch.json).slice(0, 200))

const q = 'E2E SLA ' + stamp + ' 这单我要转人工'
const body = JSON.stringify({ update_id: 1, message: { message_id: Number('6' + Date.now().toString().slice(-6)), chat: { id: 31415 }, text: q, from: { id: 5 } } })
const cb = await fetch(API + '/ragchannels/' + chId + '/callback/telegram', {
  method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Telegram-Bot-Api-Secret-Token': secret }, body,
})
ok('handoff callback accepted', cb.status === 200, 'status=' + cb.status)

async function listTickets() {
  const r = await api('GET', '/ragchats/tickets?page=1&pageSize=20&keyword=' + encodeURIComponent(stamp), undefined, token)
  return r.json?.data?.list ?? []
}
const [tk] = await listTickets()
ok('channel ticket created', !!tk, JSON.stringify(await listTickets()).slice(0, 200))
ok('sla due set from channel config (immediately overdue)', !!tk?.slaDueAt && tk?.slaStatus === 'overdue',
  JSON.stringify({ slaDueAt: tk?.slaDueAt, slaStatus: tk?.slaStatus }).slice(0, 220))
ok('no first reply yet', !tk?.firstReplyAt, JSON.stringify(tk?.firstReplyAt))

// ---------- 扫描催办 ----------
const scan1 = await api('POST', '/ragchats/sla/scan', {}, token)
ok('scan reports the overdue ticket', scan1.status === 200 && (scan1.json?.data?.scanned ?? 0) >= 1 && (scan1.json?.data?.notified ?? 0) >= 1,
  JSON.stringify(scan1.json).slice(0, 220))

const inbox = await api('GET', '/messages?page=1&pageSize=20&keyword=' + encodeURIComponent(stamp), undefined, token)
const msgs = inbox.json?.data?.list ?? []
const remind = msgs.find((m) => String(m.title || '').includes('超时'))
ok('reminder landed in message center', !!remind && String(remind.content || '').includes('首响') && remind.link === '/ragchat',
  JSON.stringify(msgs.map((m) => m.title)).slice(0, 220))
ok('reminder is unread business message', !!remind && remind.readAt === null && remind.category === 'business', JSON.stringify(remind ?? null).slice(0, 220))

const scan2 = await api('POST', '/ragchats/sla/scan', {}, token)
ok('second scan does not nag again', scan2.status === 200 && (scan2.json?.data?.notified ?? -1) === 0,
  JSON.stringify(scan2.json).slice(0, 200))

// ---------- 首响之后：状态从 overdue 变 breached，且不再被催 ----------
const rep = await api('POST', '/ragchats/tickets/' + tk.id + '/reply', { content: '已收到，马上处理。' }, token)
ok('agent reply accepted', rep.status === 200, JSON.stringify(rep.json).slice(0, 160))
const tkAfter = (await listTickets())[0]
ok('first reply recorded', !!tkAfter?.firstReplyAt, JSON.stringify(tkAfter?.firstReplyAt))
ok('sla turns breached after late reply', tkAfter?.slaStatus === 'breached', JSON.stringify({ status: tkAfter?.slaStatus, due: tkAfter?.slaDueAt, first: tkAfter?.firstReplyAt }).slice(0, 240))
const scan3 = await api('POST', '/ragchats/sla/scan', {}, token)
const inboxAfter = await api('GET', '/messages?page=1&pageSize=50&keyword=' + encodeURIComponent(stamp), undefined, token)
ok('replied ticket is never nagged', (scan3.json?.data?.notified ?? -1) === 0 && (inboxAfter.json?.data?.list ?? []).filter((m) => String(m.title || '').includes('超时')).length === 1,
  JSON.stringify(scan3.json).slice(0, 160))

// ---------- 站内工单：全局默认 60 分钟，状态 pending ----------
const conv = await api('POST', '/ragchats/conversations', { title: 'E2E SLA web ' + stamp, kbIds: [] }, token)
const convId = conv.json?.data?.id
const web = await api('POST', '/ragchats/conversations/' + convId + '/ticket', { question: 'E2E SLA web ' + stamp }, token)
const webTk = web.json?.data
const dueInMin = webTk?.slaDueAt ? Math.round((new Date(webTk.slaDueAt).getTime() - Date.now()) / 60000) : -999
ok('web ticket uses default sla (60m) and pending', !!webTk?.slaDueAt && webTk?.slaStatus === 'pending' && dueInMin >= 58 && dueInMin <= 60,
  JSON.stringify({ due: webTk?.slaDueAt, status: webTk?.slaStatus, dueInMin }).slice(0, 220))
const scan4 = await api('POST', '/ragchats/sla/scan', {}, token)
ok('pending web ticket is not nagged', (scan4.json?.data?.notified ?? -1) === 0, JSON.stringify(scan4.json).slice(0, 160))

// ---------- 清理 ----------
await api('DELETE', '/ragchats/conversations/' + convId, undefined, token)
const tkConv = await api('GET', '/ragchats/conversations?page=1&pageSize=20&keyword=' + encodeURIComponent(stamp), undefined, token)
// 渠道工单的会话标题是提问原文，按 id 删更稳（从工单取）
const tkFresh = (await listTickets()).find((x) => x.id === tk.id)
if (tkFresh?.conversationId) await api('DELETE', '/ragchats/conversations/' + tkFresh.conversationId, undefined, token)
if (remind) await api('DELETE', '/messages/' + remind.id, undefined, token)
if (chId) await api('DELETE', '/ragchannels/' + chId, undefined, token)
const leftTk = await listTickets()
const leftMsg = await api('GET', '/messages?page=1&pageSize=20&keyword=' + encodeURIComponent(stamp), undefined, token)
const leftConv = await api('GET', '/ragchats/conversations?page=1&pageSize=20&keyword=' + encodeURIComponent(stamp), undefined, token)
ok('cleanup tickets/conversations/messages',
  leftTk.length === 0 && ((leftMsg.json?.data?.list ?? []).length === 0) && (leftConv.json?.data?.total ?? -1) === 0,
  'tk=' + leftTk.length + ' msg=' + JSON.stringify(leftMsg.json).slice(0, 120) + ' conv=' + JSON.stringify(leftConv.json).slice(0, 120))

console.log('contract-sla: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
