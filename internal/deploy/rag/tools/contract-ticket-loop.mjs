// contract-ticket-loop.mjs — 渠道转人工闭环端到端契约（真实后端 + 真实 MySQL + mockmodel 假上游）。
//
// 覆盖：① 渠道提问命中触发词 → 建 ragchat 工单（channel=provider / channelId / externalUser / replyTarget）
//   ② 转人工时不再自动回答，只回安抚话术（渠道 config 的 handoffKeywords/handoffReply 生效）
//   ③ 坐席 POST /ragchats/tickets/:id/reply → 回复真的发回来源渠道（Telegram sendMessage / Slack chat.postMessage），
//      工单列表的 delivery 显示 replied
//   ④ Slack 的回推目标是「频道 id」而不是「用户 id」（外部用户与发送目标分离，防发错地方）
//   ⑤ 渠道停用后坐席回复仍然成功（200），只有一条 failed 出站流水，绝不发给上游；
//      工单列表回读 delivery=failed+原因，停用期间重发仍失败且不外发，恢复后重发成功、无失败可重发时 400
//   ⑥ handoffEnabled=false 的渠道不建单，照常自动回答
//   ⑦ 未命中触发词的提问不建单；删会话级联删掉渠道工单
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-ticket-loop.mjs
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
async function lastSend() {
  const r = await fetch(MOCK + '/mock/lastsend')
  return await r.json()
}
// 出站是异步（deliverSend 走 goroutine），轮询代替固定 sleep。
async function waitLastSend(pred, tries = 12) {
  for (let i = 0; i < tries; i++) {
    const s = await lastSend()
    if (pred(s)) return s
    await sleep(250)
  }
  return await lastSend()
}
const stamp = Date.now().toString(36)
const ackTG = '已转人工（契约话术），坐席会在这里回复你。'
const ackClose = '本次咨询已由坐席关闭，如仍有问题欢迎再发消息。'
const keywords = '转人工,人工客服'

const login = await api('POST', '/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

// ---- 问答底座（未命中触发词时要能真的自动回答）----
const kb = await api('POST', '/ragkbs', { name: 'E2E-LOOP-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
const doc = await api('POST', '/ragdocs', {
  kbId, title: 'E2E 闭环文档 ' + stamp, filename: 'loop.txt', contentType: 'text/plain',
  content: Buffer.from('售后保修期为三年，报销五个工作日到账，年假入职满一年五天。', 'utf8').toString('base64'),
}, token)
const docId = doc.json?.data?.id
const app = await api('POST', '/ragapps', { name: 'E2E Loop App ' + stamp, mode: 'simple', kbIds: [kbId], enabled: true }, token)
const appId = app.json?.data?.id
ok('kb + doc + app', !!kbId && !!docId && !!appId)

async function listTickets(keyword, channel) {
  let u = '/ragchats/tickets?page=1&pageSize=50&keyword=' + encodeURIComponent(keyword)
  if (channel) u += '&channel=' + encodeURIComponent(channel)
  const r = await api('GET', u, undefined, token)
  return r.json?.data?.list ?? []
}
async function listFlow(id, dir) {
  const r = await api('GET', '/ragchannels/' + id + '/messages?page=1&pageSize=50&direction=' + dir, undefined, token)
  return r.json?.data?.list ?? []
}

// ---- Telegram 渠道（自定义触发词与安抚话术）----
const tgSecret = 'tg-loop-' + stamp
const tgForm = {
  name: 'E2E Loop TG ' + stamp, provider: 'telegram', appId: 'tg-bot', secret: '123456:BOT-TOKEN',
  token: tgSecret, enabled: true,
  config: { apiBase: MOCK, handoffKeywords: keywords, handoffReply: ackTG, closeReply: ackClose },
}
const tg = await api('POST', '/ragchannels', tgForm, token)
const tgId = tg.json?.data?.id
ok('create telegram channel', tg.status === 200 && !!tgId, JSON.stringify(tg.json).slice(0, 200))
if (tgId) await api('POST', '/ragchannels/' + tgId + '/bindings', { appId }, token)

function tgPost(chatID, text, msgID) {
  const body = JSON.stringify({ update_id: 1, message: { message_id: msgID, chat: { id: chatID }, text, from: { id: 7 } } })
  return rawPost(API + '/ragchannels/' + tgId + '/callback/telegram', body, { 'X-Telegram-Bot-Api-Secret-Token': tgSecret })
}

// ① 对照：普通提问照常自动回答，且不建单
const qNormal = '保修期多久？'
const rNormal = await tgPost(42, qNormal, Number('9' + Date.now().toString().slice(-6)))
ok('normal question still auto-answered', rNormal.status === 200 && typeof rNormal.json?.answer === 'string' && rNormal.json.answer.length > 0, JSON.stringify(rNormal.json).slice(0, 160))
ok('normal question creates no ticket', (await listTickets(qNormal)).length === 0, JSON.stringify(await listTickets(qNormal)).slice(0, 200))

// ② 转人工：命中触发词 → 只回安抚话术 + 建工单
const qHandoff = '我这单一直没发，我要转人工'
const mid = Number('8' + Date.now().toString().slice(-6))
const rH = await tgPost(1234567, qHandoff, mid)
ok('handoff replies the configured ack', rH.status === 200 && rH.json?.answer === ackTG, JSON.stringify(rH.json).slice(0, 200))
const tickets = await listTickets('我要转人工')
const tk = tickets[0]
ok('handoff created exactly one ticket', tickets.length === 1, JSON.stringify(tickets).slice(0, 200))
ok('ticket carries channel coordinates', tk && tk.channel === 'telegram' && tk.channelId === tgId && tk.externalUser === '1234567' && tk.replyTarget === '1234567' && tk.replyable === true,
  JSON.stringify(tk).slice(0, 260))
const inFlow = (await listFlow(tgId, 'in')).filter((m) => m.msgId === String(mid))
ok('inbound flow marked handoff', inFlow.length === 1 && inFlow[0].status === 'handoff', JSON.stringify(inFlow).slice(0, 220))
const ackSend = await waitLastSend((s) => String(s.body?.text || '') === ackTG)
ok('ack delivered to telegram chat', String(ackSend.path || '').includes('/sendMessage') && String(ackSend.body?.chat_id) === '1234567', JSON.stringify(ackSend).slice(0, 220))

// ③ 坐席回复 → 原路发回渠道
const replyText = '已核实：今天下午 18 点前发出，单号随后补发。'
const rep = await api('POST', '/ragchats/tickets/' + tk.id + '/reply', { content: replyText }, token)
ok('agent reply accepted', rep.status === 200 && rep.json?.data?.role === 'agent' && rep.json?.data?.content === replyText, JSON.stringify(rep.json).slice(0, 200))
const backSend = await waitLastSend((s) => String(s.body?.text || '') === replyText)
ok('agent reply delivered back to channel', String(backSend.path || '').includes('/sendMessage') && String(backSend.body?.chat_id) === '1234567' && backSend.body?.text === replyText,
  JSON.stringify(backSend).slice(0, 260))
const outFlow = (await listFlow(tgId, 'out')).filter((m) => m.content === replyText)
ok('reply recorded as replied outbound flow', outFlow.length === 1 && outFlow[0].status === 'replied', JSON.stringify(outFlow).slice(0, 220))
const convDetail = await api('GET', '/ragchats/conversations/' + tk.conversationId, undefined, token)
const roles = (convDetail.json?.data?.messages ?? []).map((m) => m.role + ':' + m.content.slice(0, 6))
ok('channel ticket conversation keeps question + agent reply',
  (convDetail.json?.data?.messages ?? []).some((m) => m.role === 'user' && m.content === qHandoff) &&
  (convDetail.json?.data?.messages ?? []).some((m) => m.role === 'agent' && m.content === replyText), JSON.stringify(roles).slice(0, 200))

// ③b 送达状态：工单列表里能看到最近一次外发的结果（replied + 时间）
const tkAfterSend = (await listTickets('我要转人工', 'telegram')).find((x) => x.id === tk.id)
ok('ticket exposes last delivery status',
  !!tkAfterSend?.delivery && tkAfterSend.delivery.status === 'replied' && !!tkAfterSend.delivery.at && !tkAfterSend.delivery.error,
  JSON.stringify(tkAfterSend?.delivery ?? null).slice(0, 200))

// ⑤ 渠道停用：坐席回复仍成功，只是不外发
const off = await api('PUT', '/ragchannels/' + tgId, { ...tgForm, enabled: false }, token)
ok('disable channel', off.status === 200, JSON.stringify(off.json).slice(0, 160))
const before = await lastSend()
const rep2 = await api('POST', '/ragchats/tickets/' + tk.id + '/reply', { content: '渠道停用时的第二条回复。' }, token)
ok('reply still 200 when channel disabled', rep2.status === 200, JSON.stringify(rep2.json).slice(0, 160))
await sleep(500)
const after = await lastSend()
ok('no outbound while channel disabled', JSON.stringify(after) === JSON.stringify(before), 'before=' + JSON.stringify(before).slice(0, 120) + ' after=' + JSON.stringify(after).slice(0, 120))
const failFlow = (await listFlow(tgId, 'out')).filter((m) => m.content === '渠道停用时的第二条回复。')
ok('disabled dispatch logged as failed flow', failFlow.length === 1 && failFlow[0].status === 'failed', JSON.stringify(failFlow).slice(0, 220))
ok('failed flow carries the reason', String(failFlow[0]?.error || '').includes('停用'), JSON.stringify(failFlow[0] || null).slice(0, 220))

const tkFailed = (await listTickets('我要转人工', 'telegram')).find((x) => x.id === tk.id)
ok('ticket exposes failed delivery with reason',
  !!tkFailed?.delivery && tkFailed.delivery.status === 'failed' && String(tkFailed.delivery.error || '').includes('停用'),
  JSON.stringify(tkFailed?.delivery ?? null).slice(0, 220))

// 渠道还没恢复时重发：仍然失败，且绝不打到上游（前后快照相等）
const beforeResend = await lastSend()
const resendOff = await api('POST', '/ragchats/tickets/' + tk.id + '/resend', undefined, token)
await sleep(400)
const afterResend = await lastSend()
ok('resend while disabled reports failed', resendOff.status === 200 && resendOff.json?.data?.status === 'failed' && String(resendOff.json?.data?.error || '').includes('停用'),
  JSON.stringify(resendOff.json).slice(0, 220))
ok('resend while disabled sends nothing upstream', JSON.stringify(afterResend) === JSON.stringify(beforeResend),
  'before=' + JSON.stringify(beforeResend).slice(0, 120) + ' after=' + JSON.stringify(afterResend).slice(0, 120))

await api('PUT', '/ragchannels/' + tgId, { ...tgForm, enabled: true }, token)
const resendOk = await api('POST', '/ragchats/tickets/' + tk.id + '/resend', undefined, token)
ok('resend after re-enable delivers', resendOk.status === 200 && resendOk.json?.data?.status === 'replied', JSON.stringify(resendOk.json).slice(0, 220))
const resendSend = await waitLastSend((x) => String(x.body?.text || '') === '渠道停用时的第二条回复。')
ok('resent text reached the same chat', String(resendSend.body?.chat_id) === '1234567' && resendSend.body?.text === '渠道停用时的第二条回复。',
  JSON.stringify(resendSend).slice(0, 220))
const resentFlow = (await listFlow(tgId, 'out')).filter((m) => m.content === '渠道停用时的第二条回复。')
// 两条失败（停用时的原发 + 停用期间的重发）+ 一条成功（恢复后的重发），流水按追加写，不改历史
ok('resend appends a replied flow row', resentFlow.filter((m) => m.status === 'replied').length === 1 && resentFlow.filter((m) => m.status === 'failed').length === 2,
  JSON.stringify(resentFlow.map((m) => m.status)).slice(0, 120))
const resendIdle = await api('POST', '/ragchats/tickets/' + tk.id + '/resend', undefined, token)
ok('resend with nothing failed -> 400', resendIdle.status === 400, 'status=' + resendIdle.status + ' body=' + JSON.stringify(resendIdle.json).slice(0, 160))

// ④ Slack：回推目标是频道 id，不是用户 id
const slSecret = 'slack-loop-' + stamp
const sl = await api('POST', '/ragchannels', {
  name: 'E2E Loop Slack ' + stamp, provider: 'slack', secret: 'xoxb-mock', token: slSecret,
  enabled: true, config: { apiBase: MOCK + '/api', handoffKeywords: keywords },
}, token)
const slId = sl.json?.data?.id
ok('create slack channel', sl.status === 200 && !!slId, JSON.stringify(sl.json).slice(0, 160))
if (slId) await api('POST', '/ragchannels/' + slId + '/bindings', { appId }, token)
function slackSign(ts, bodyStr) {
  return 'v0=' + crypto.createHmac('sha256', slSecret).update('v0:' + ts + ':' + bodyStr).digest('hex')
}
const slQ = '报销进度查不到，麻烦人工客服看下'
const slBody = JSON.stringify({ type: 'event_callback', event: { type: 'message', text: slQ, user: 'U9', channel: 'C55' } })
const slTs = String(Math.floor(Date.now() / 1000))
const slR = await rawPost(API + '/ragchannels/' + slId + '/callback/slack', slBody, { 'X-Slack-Request-Timestamp': slTs, 'X-Slack-Signature': slackSign(slTs, slBody) })
ok('slack handoff accepted', slR.status === 200 && slR.text === 'OK', 'status=' + slR.status)
const slTk = (await listTickets('人工客服看下'))[0]
ok('slack ticket splits sender and reply target', !!slTk && slTk.channel === 'slack' && slTk.externalUser === 'U9' && slTk.replyTarget === 'C55' && slTk.replyable === true,
  JSON.stringify(slTk).slice(0, 260))
const slReply = '报销已提交财务，预计今天到账。'
const slRep = await api('POST', '/ragchats/tickets/' + slTk.id + '/reply', { content: slReply }, token)
ok('slack agent reply accepted', slRep.status === 200, JSON.stringify(slRep.json).slice(0, 160))
const slBack = await waitLastSend((s) => String(s.body?.text || '') === slReply)
ok('slack reply posted to the channel id (not the user)', String(slBack.path || '').includes('/chat.postMessage') && slBack.body?.channel === 'C55' && slBack.auth === 'Bearer xoxb-mock',
  JSON.stringify(slBack).slice(0, 260))

// ⑥ handoffEnabled=false：不建单，照常回答
const off2 = await api('POST', '/ragchannels', {
  name: 'E2E Loop TG-off ' + stamp, provider: 'telegram', appId: 'tg-bot2', secret: '999:BOT2',
  token: tgSecret + 'b', enabled: true, config: { apiBase: MOCK, handoffEnabled: 'false' },
}, token)
const offId = off2.json?.data?.id
if (offId) await api('POST', '/ragchannels/' + offId + '/bindings', { appId }, token)
const offBody = JSON.stringify({ update_id: 2, message: { message_id: Number('7' + Date.now().toString().slice(-6)), chat: { id: 88 }, text: '我要转人工', from: { id: 7 } } })
const offR = await rawPost(API + '/ragchannels/' + offId + '/callback/telegram', offBody, { 'X-Telegram-Bot-Api-Secret-Token': tgSecret + 'b' })
ok('handoff-disabled channel answers normally', offR.status === 200 && typeof offR.json?.answer === 'string' && offR.json.answer.length > 0 && offR.json.answer !== ackTG,
  JSON.stringify(offR.json).slice(0, 200))
const offTk = await api('GET', '/ragchats/tickets?page=1&pageSize=50&keyword=我要转人工', undefined, token)
ok('handoff-disabled channel created no extra ticket', (offTk.json?.data?.list ?? []).length === tickets.length, 'count=' + (offTk.json?.data?.list ?? []).length)

// ⑧ 关闭工单：配置了 closeReply 的渠道回一条结束语；重复关闭不重发；未配置的渠道什么都不发
const close1 = await api('PUT', '/ragchats/tickets/' + tk.id, { status: 'closed' }, token)
ok('close channel ticket', close1.status === 200 && close1.json?.data?.status === 'closed', JSON.stringify(close1.json).slice(0, 160))
const closeSend = await waitLastSend((s) => String(s.body?.text || '') === ackClose)
ok('close reply delivered to the same chat', String(closeSend.path || '').includes('/sendMessage') && String(closeSend.body?.chat_id) === '1234567' && closeSend.body?.text === ackClose,
  JSON.stringify(closeSend).slice(0, 240))
const beforeRe = await lastSend()
const close2 = await api('PUT', '/ragchats/tickets/' + tk.id, { status: 'closed' }, token)
await sleep(400)
const afterRe = await lastSend()
ok('re-closing does not resend the close note', close2.status === 200 && JSON.stringify(afterRe) === JSON.stringify(beforeRe),
  'before=' + JSON.stringify(beforeRe).slice(0, 120) + ' after=' + JSON.stringify(afterRe).slice(0, 120))
const closeFlow = (await listFlow(tgId, 'out')).filter((m) => m.content === ackClose)
ok('close note recorded as replied outbound flow', closeFlow.length === 1 && closeFlow[0].status === 'replied', JSON.stringify(closeFlow).slice(0, 200))
const beforeSl = await lastSend()
const slClose = await api('PUT', '/ragchats/tickets/' + slTk.id, { status: 'closed' }, token)
await sleep(400)
const afterSl = await lastSend()
ok('channel without closeReply sends nothing when closing',
  slClose.status === 200 && slClose.json?.data?.status === 'closed' && JSON.stringify(afterSl) === JSON.stringify(beforeSl),
  'before=' + JSON.stringify(beforeSl).slice(0, 140) + ' after=' + JSON.stringify(afterSl).slice(0, 140))

// ⑨ 工单列表按来源渠道过滤
const tgFiltered = await listTickets('我要转人工', 'telegram')
const webFiltered = await listTickets('我要转人工', 'web')
const allWeb = await api('GET', '/ragchats/tickets?page=1&pageSize=50&channel=web', undefined, token)
ok('channel filter keeps telegram tickets', tgFiltered.some((x) => x.id === tk.id), JSON.stringify(tgFiltered.map((x) => x.id)).slice(0, 120))
ok('channel filter excludes telegram when asking web', !webFiltered.some((x) => x.id === tk.id), JSON.stringify(webFiltered.map((x) => x.id)).slice(0, 120))
ok('web filter returns only web rows', (allWeb.json?.data?.list ?? []).every((x) => x.channel === 'web'),
  JSON.stringify((allWeb.json?.data?.list ?? []).map((x) => x.channel)).slice(0, 160))

// ⑦ 删会话级联删工单（工单是渠道建的，也要一样被清掉）
const delConv = await api('DELETE', '/ragchats/conversations/' + tk.conversationId, undefined, token)
const goneTk = await api('GET', '/ragchats/tickets/' + tk.id + '/notes', undefined, token)
ok('deleting conversation removes the channel ticket too', delConv.status === 200 && [404, 200].includes(goneTk.status) && ((goneTk.json?.data ?? []).length === 0 || goneTk.status === 404),
  'del=' + delConv.status + ' notes=' + JSON.stringify(goneTk.json).slice(0, 120))

// ---- 清理 ----
for (const id of [tgId, slId, offId]) if (id) await api('DELETE', '/ragchannels/' + id, undefined, token)
// 删渠道要连带清掉进出站流水：否则流水挂在已不存在的渠道上，既查不到也无人清理。
const tgFlow = await api('GET', '/ragchannels/' + tgId + '/messages?page=1&pageSize=50', undefined, token)
const slFlow = await api('GET', '/ragchannels/' + slId + '/messages?page=1&pageSize=50', undefined, token)
ok('deleting channel cascades its message flow',
  (tgFlow.json?.data?.list ?? []).length === 0 && (slFlow.json?.data?.list ?? []).length === 0,
  'tg=' + JSON.stringify(tgFlow.json).slice(0, 120) + ' sl=' + JSON.stringify(slFlow.json).slice(0, 120))
await api('DELETE', '/ragchats/conversations/' + slTk.conversationId, undefined, token)
if (appId) await api('DELETE', '/ragapps/' + appId, undefined, token)
if (docId) await api('DELETE', '/ragdocs/' + docId, undefined, token)
if (kbId) await api('DELETE', '/ragkbs/' + kbId, undefined, token)
const leftT = await api('GET', '/ragchats/tickets?page=1&pageSize=50&keyword=' + encodeURIComponent(stamp), undefined, token)
const leftC = await api('GET', '/ragchats/conversations?page=1&pageSize=50&keyword=' + encodeURIComponent(stamp), undefined, token)
ok('cleanup tickets & conversations', (leftT.json?.data?.total ?? -1) === 0 && (leftC.json?.data?.total ?? -1) === 0,
  't=' + JSON.stringify(leftT.json).slice(0, 100) + ' c=' + JSON.stringify(leftC.json).slice(0, 100))

console.log('contract-ticket-loop: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
