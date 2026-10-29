// contract-channel-media.mjs — 渠道媒体消息端到端契约（真实后端 + 真实 MySQL + mockmodel 假上游 + 本地对象存储）。
//
// 覆盖：
//   ① Telegram 图片/文件：getFile 换地址 → 下载字节 → 落对象存储，流水里能看到 mediaKind/mediaName/mediaKey/mediaSize；
//   ② 只有媒体没有文字 → 回「已收到…」回执，不拿空问题跑检索；
//   ③ 媒体 + caption → 正常走检索问答，媒体照样落盘；
//   ④ 下载接口 GET /ragchannels/:id/messages/:messageId/media 返回原始字节（PNG 魔数）与附件名；
//   ⑤ Slack file_share：url_private 带 bot token 下载并落盘；
//   ⑥ 企微图片：只记元数据（mediaKey 为空），不下载；
//   ⑦ 删渠道级联清掉流水（含媒体记录）。
// 用法：NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-channel-media.mjs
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
async function rawPost(url, bodyStr, headers) {
  const r = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json', ...headers }, body: bodyStr })
  const text = await r.text()
  let json; try { json = JSON.parse(text) } catch { json = null }
  return { status: r.status, text, json }
}
async function rawPostXML(url, bodyStr) {
  const r = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'text/xml' }, body: bodyStr })
  return { status: r.status, text: await r.text() }
}
async function flow(chId, direction, token) {
  const r = await api('GET', `/ragchannels/${chId}/messages?page=1&pageSize=50&direction=${direction}`, undefined, token)
  return r.json?.data?.list ?? []
}
async function download(chId, messageId, token) {
  const r = await fetch(`${API}/ragchannels/${chId}/messages/${messageId}/media`, { headers: { Authorization: 'Bearer ' + token } })
  const buf = Buffer.from(await r.arrayBuffer())
  return { status: r.status, type: r.headers.get('content-type'), disp: r.headers.get('content-disposition'), bytes: buf }
}
const PNG_MAGIC = Buffer.from([0x89, 0x50, 0x4e, 0x47])
const stamp = Date.now().toString(36)

const login = await api('POST', '/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

// 问答底座（③ 需要真的检索回答）
const kb = await api('POST', '/ragkbs', { name: 'E2E-MEDIA-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
const doc = await api('POST', '/ragdocs', {
  kbId, title: 'E2E 媒体文档 ' + stamp, filename: 'media.txt', contentType: 'text/plain',
  content: Buffer.from('售后保修期为三年，报销五个工作日到账。', 'utf8').toString('base64'),
}, token)
const docId = doc.json?.data?.id
const app = await api('POST', '/ragapps', { name: 'E2E Media App ' + stamp, mode: 'simple', kbIds: [kbId], enabled: true }, token)
const appId = app.json?.data?.id
ok('kb + doc + app', !!kbId && !!docId && !!appId)

// ---------- ① Telegram：图片（无文字） ----------
const tgSecret = 'media-' + stamp
const tg = await api('POST', '/ragchannels', {
  name: 'E2E Media TG ' + stamp, provider: 'telegram', appId: 'tg-media', secret: '555:MEDIATOKEN',
  token: tgSecret, enabled: true, config: { apiBase: MOCK },
}, token)
const tgId = tg.json?.data?.id
ok('create telegram channel', tg.status === 200 && !!tgId, JSON.stringify(tg.json).slice(0, 180))
if (tgId) await api('POST', '/ragchannels/' + tgId + '/bindings', { appId }, token)

const photoID = Number('5' + Date.now().toString().slice(-6))
const photoBody = JSON.stringify({ update_id: 1, message: { message_id: photoID, chat: { id: 777001 }, photo: [{ file_id: 'ph-small', file_size: 10 }, { file_id: 'ph-large', file_size: 200 }], from: { id: 9 } } })
const photoRes = await rawPost(API + '/ragchannels/' + tgId + '/callback/telegram', photoBody, { 'X-Telegram-Bot-Api-Secret-Token': tgSecret })
ok('photo-only message gets media ack', photoRes.status === 200 && String(photoRes.json?.answer || '').includes('已收到你的图片'),
  JSON.stringify(photoRes.json).slice(0, 180))

const inRows = await flow(tgId, 'in', token)
const photoRow = inRows.find((m) => m.msgId === String(photoID))
ok('inbound photo row records media metadata',
  !!photoRow && photoRow.mediaKind === 'image' && photoRow.mediaName.startsWith('telegram-photo-') && photoRow.mediaSize > 0 && !!photoRow.mediaKey,
  JSON.stringify(photoRow ?? null).slice(0, 260))
ok('photo row status is replied', photoRow?.status === 'replied', JSON.stringify(photoRow?.status))

const dl = await download(tgId, photoRow?.id, token)
ok('media download returns the stored bytes', dl.status === 200 && dl.type === 'image/png' && dl.bytes.subarray(0, 4).equals(PNG_MAGIC),
  'status=' + dl.status + ' type=' + dl.type + ' len=' + dl.bytes.length)
ok('download is an attachment with the media name', String(dl.disp || '').includes(photoRow?.mediaName || '#'), String(dl.disp))

// ---------- ③ Telegram：文件 + caption 走检索 ----------
const docID = Number('4' + Date.now().toString().slice(-6))
const docBody = JSON.stringify({ update_id: 2, message: { message_id: docID, chat: { id: 777002 }, caption: '保修期多久？', document: { file_id: 'doc-1', file_name: '合同.pdf', mime_type: 'application/pdf', file_size: 1024 }, from: { id: 9 } } })
const docRes = await rawPost(API + '/ragchannels/' + tgId + '/callback/telegram', docBody, { 'X-Telegram-Bot-Api-Secret-Token': tgSecret })
ok('document with caption is answered by RAG', docRes.status === 200 && String(docRes.json?.answer || '').length > 0 && !String(docRes.json.answer).includes('已收到你发来的文件'),
  JSON.stringify(docRes.json).slice(0, 200))
const docRow = (await flow(tgId, 'in', token)).find((m) => m.msgId === String(docID))
ok('document row keeps name and stored key', !!docRow && docRow.mediaKind === 'file' && docRow.mediaName === '合同.pdf' && !!docRow.mediaKey,
  JSON.stringify(docRow ?? null).slice(0, 240))
const docDl = await download(tgId, docRow?.id, token)
ok('document bytes downloadable', docDl.status === 200 && docDl.bytes.subarray(0, 4).equals(PNG_MAGIC), 'status=' + docDl.status)

// ---------- ⑤ Slack：file_share ----------
// Slack 渠道：token 留空跳过事件验签（验签路径由 contract-channel-im 覆盖），secret 是下载用的 bot token。
const sl2 = await api('POST', '/ragchannels', {
  name: 'E2E Media Slack ' + stamp, provider: 'slack', secret: 'xoxb-media', token: '',
  enabled: true, config: { apiBase: MOCK + '/api' },
}, token)
const sl2Id = sl2.json?.data?.id
ok('create slack channel', sl2.status === 200 && !!sl2Id, JSON.stringify(sl2.json).slice(0, 160))
if (sl2Id) await api('POST', '/ragchannels/' + sl2Id + '/bindings', { appId }, token)
const slackBody = JSON.stringify({
  type: 'event_callback',
  event: { type: 'message', subtype: 'file_share', user: 'U9', channel: 'C9', files: [{ url_private: MOCK + '/files/mock.png', name: '截图.png', mimetype: 'image/png', size: 70 }] },
})
const slRes2 = await rawPost(API + '/ragchannels/' + sl2Id + '/callback/slack', slackBody, {})
ok('slack file_share accepted', slRes2.status === 200 && slRes2.text === 'OK', 'status=' + slRes2.status + ' body=' + slRes2.text)
const slRow = (await flow(sl2Id, 'in', token)).find((m) => m.mediaKind === 'image')
ok('slack file stored as image media', !!slRow && slRow.mediaName === '截图.png' && !!slRow.mediaKey && slRow.mediaSize > 0,
  JSON.stringify(slRow ?? null).slice(0, 240))
const slDl = await download(sl2Id, slRow?.id, token)
ok('slack media bytes downloadable', slDl.status === 200 && slDl.bytes.subarray(0, 4).equals(PNG_MAGIC), 'status=' + slDl.status)

// ---------- ⑥ 企微图片：只记元数据 ----------
const wc = await api('POST', '/ragchannels', {
  name: 'E2E Media Wecom ' + stamp, provider: 'wecom', appId: 'corp-media', secret: 'wx-secret',
  token: '', enabled: true, config: { apiBase: MOCK },
}, token)
const wcId = wc.json?.data?.id
ok('create wecom channel', wc.status === 200 && !!wcId, JSON.stringify(wc.json).slice(0, 160))
const wxBody = `<xml><ToUserName>corp</ToUserName><FromUserName>wxid_media</FromUserName><CreateTime>1</CreateTime><MsgType>image</MsgType><PicUrl>http://example.invalid/p.jpg</PicUrl><MediaId>media-1</MediaId><MsgId>9001</MsgId></xml>`
const wxRes = await rawPostXML(API + '/ragchannels/' + wcId + '/callback/wecom', wxBody)
ok('wecom image gets media ack', wxRes.status === 200 && wxRes.text.includes('已收到你的图片'), wxRes.text.slice(0, 200))
const wcRow = (await flow(wcId, 'in', token)).find((m) => m.msgId === '9001')
ok('wecom image keeps metadata only (no blob)', !!wcRow && wcRow.mediaKind === 'image' && wcRow.mediaKey === '' && wcRow.mediaSize === 0,
  JSON.stringify(wcRow ?? null).slice(0, 240))
const wcDl = await download(wcId, wcRow?.id, token)
ok('wecom media download 404 (metadata only)', wcDl.status === 404, 'status=' + wcDl.status)

// ---------- ⑦ 清理 ----------
for (const id of [tgId, sl2Id, wcId]) if (id) await api('DELETE', '/ragchannels/' + id, undefined, token)
const leftTg = await flow(tgId, '', token)
ok('deleting channels cascades media rows', leftTg.length === 0, 'left=' + leftTg.length)
if (appId) await api('DELETE', '/ragapps/' + appId, undefined, token)
if (docId) await api('DELETE', '/ragdocs/' + docId, undefined, token)
if (kbId) await api('DELETE', '/ragkbs/' + kbId, undefined, token)
const leftCh = await api('GET', '/ragchannels?page=1&pageSize=50&keyword=' + encodeURIComponent(stamp), undefined, token)
ok('cleanup channels', (leftCh.json?.data?.total ?? -1) === 0, JSON.stringify(leftCh.json).slice(0, 160))

console.log('contract-channel-media: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
