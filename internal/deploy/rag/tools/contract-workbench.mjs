// contract-workbench.mjs — 人工坐席工作台端到端契约（真实后端 + 真实 MySQL）。
// 覆盖：转人工建工单 → 坐席回复（追加 agent 消息 + 推进 processing + 认领）→ 会话详情回读 → 认领接口。
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 node contract-workbench.mjs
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
const stamp = Date.now().toString(36)

const login = await api('POST', '/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const conv = await api('POST', '/ragchats/conversations', { title: 'E2E 工作台 ' + stamp, kbIds: [] }, token)
const convId = conv.json?.data?.id
ok('create conversation', conv.status === 200 && !!convId, JSON.stringify(conv.json).slice(0, 200))

const tk = await api('POST', '/ragchats/conversations/' + convId + '/ticket', { question: '转人工：订单异常', note: '客户催办' }, token)
const ticketId = tk.json?.data?.id
ok('create ticket', tk.status === 200 && !!ticketId && tk.json?.data?.status === 'open', JSON.stringify(tk.json).slice(0, 200))

const replyText = '人工答复：已为您重新下单，请留意短信。'
const rep = await api('POST', '/ragchats/tickets/' + ticketId + '/reply', { content: replyText }, token)
ok('agent reply accepted', rep.status === 200 && rep.json?.data?.role === 'agent' && rep.json?.data?.content === replyText, JSON.stringify(rep.json).slice(0, 250))

const repEmpty = await api('POST', '/ragchats/tickets/' + ticketId + '/reply', { content: '   ' }, token)
ok('empty reply rejected', repEmpty.status === 400, 'status=' + repEmpty.status)

const detail = await api('GET', '/ragchats/conversations/' + convId, undefined, token)
const msgs = detail.json?.data?.messages ?? []
ok('transcript has agent message', msgs.some((m) => m.role === 'agent' && m.content === replyText), JSON.stringify(msgs.map((m) => m.role)))

const tkAfter = await api('GET', '/ragchats/tickets?status=processing&page=1&pageSize=50', undefined, token)
const listed = (tkAfter.json?.data?.list ?? []).find((x) => x.id === ticketId)
ok('ticket advanced to processing', !!listed && listed.status === 'processing', JSON.stringify(listed).slice(0, 200))
ok('ticket claimed on reply', !!listed && !!listed.assigneeId && listed.assigneeId !== '0', JSON.stringify(listed?.assigneeId))

// 认领接口（新工单）
const tk2 = await api('POST', '/ragchats/conversations/' + convId + '/ticket', { question: '第二条转人工' }, token)
const ticket2Id = tk2.json?.data?.id
const claim = await api('POST', '/ragchats/tickets/' + ticket2Id + '/claim', {}, token)
ok('claim sets assignee + processing', claim.status === 200 && claim.json?.data?.status === 'processing' && claim.json?.data?.assigneeId && claim.json?.data?.assigneeId !== '0', JSON.stringify(claim.json).slice(0, 200))

// ---------- 内部备注 / 坐席协作 ----------
const noteText = '内部备注：已联系仓库核实库存，等待补货通知。'
const addNote = await api('POST', '/ragchats/tickets/' + ticketId + '/notes', { content: noteText }, token)
ok('add internal note', addNote.status === 200 && addNote.json?.data?.content === noteText && addNote.json?.data?.authorName, JSON.stringify(addNote.json).slice(0, 200))
const noteId = addNote.json?.data?.id

const listNotes = await api('GET', '/ragchats/tickets/' + ticketId + '/notes', undefined, token)
ok('list internal notes', listNotes.status === 200 && (listNotes.json?.data ?? []).some((n) => n.id === noteId), JSON.stringify(listNotes.json).slice(0, 200))

// 隔离性：内部备注不得出现在终端用户可见的会话记录里
const detail2 = await api('GET', '/ragchats/conversations/' + convId, undefined, token)
const convText = (detail2.json?.data?.messages ?? []).map((m) => m.content).join('\n')
ok('note isolated from conversation transcript', !convText.includes(noteText), JSON.stringify(convText).slice(0, 200))

const addEmpty = await api('POST', '/ragchats/tickets/' + ticketId + '/notes', { content: '  ' }, token)
ok('empty note rejected', addEmpty.status === 400, 'status=' + addEmpty.status)

const delNote = await api('DELETE', '/ragchats/tickets/' + ticketId + '/notes/' + noteId, undefined, token)
const listAfter = await api('GET', '/ragchats/tickets/' + ticketId + '/notes', undefined, token)
ok('delete internal note', delNote.status === 200 && !(listAfter.json?.data ?? []).some((n) => n.id === noteId), JSON.stringify(listAfter.json).slice(0, 200))

// 清理
await api('DELETE', '/ragchats/conversations/' + convId, undefined, token)
const convs = await api('GET', '/ragchats/conversations?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E 工作台 ' + stamp), undefined, token)
ok('cleanup conversation', (convs.json?.data?.total ?? -1) === 0, JSON.stringify(convs.json).slice(0, 200))

// 级联：会话删除后工单与其内部备注都不应残留（备注是坐席数据，孤儿行既不可见也无人清理）
const notesAfter = await api('GET', '/ragchats/tickets/' + ticketId + '/notes', undefined, token)
const ticketAfter = await api('GET', '/ragchats/tickets?status=processing&page=1&pageSize=100', undefined, token)
const stillListed = (ticketAfter.json?.data?.list ?? []).some((x) => x.id === ticketId)
ok('deleting conversation cascades tickets', [404, 200].includes(notesAfter.status) && ((notesAfter.json?.data ?? []).length === 0 || notesAfter.status === 404) && !stillListed,
  'notesStatus=' + notesAfter.status + ' body=' + JSON.stringify(notesAfter.json).slice(0, 120) + ' listed=' + stillListed)

console.log('contract-workbench: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
