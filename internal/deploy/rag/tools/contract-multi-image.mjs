// contract-multi-image.mjs — 多图 OCR 合成文档端到端契约（真实后端 + mockmodel）
// 用法: NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-multi-image.mjs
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
const stamp = Date.now().toString(36)
const login = await req('POST', '/api/v1/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const model = await req('POST', '/api/v1/ragmodels', {
  kind: 'ocr', name: 'E2E OCR ' + stamp, provider: 'openai',
  baseUrl: (process.env.NEXRAG_MOCK_URL || 'http://127.0.0.1:19090') + '/v1', model: 'mock-ocr', enabled: true, isDefault: true,
}, token)
const modelId = model.json?.data?.id
ok('create ocr model', model.status === 200 && !!modelId, JSON.stringify(model.json).slice(0, 300))

const kb = await req('POST', '/api/v1/ragkbs', { name: 'E2E-多图-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 300))

const png = Buffer.from('89504e470d0a1a0a0000000d49484452000000010000000108060000001f15c4890000000a49444154789c6360000002000100ffff03000006000557bfabd40000000049454e44ae426082', 'hex').toString('base64')
const form = {
  kbId, title: 'E2E 多图文档 ' + stamp,
  images: [
    { filename: 'page1.png', contentType: 'image/png', content: png },
    { filename: 'page2.png', contentType: 'image/png', content: png },
  ],
}
const created = await req('POST', '/api/v1/ragdocs/multi-image', form, token)
const docId = created.json?.data?.id
ok('create multi-image doc', created.status === 200 && !!docId && created.json?.data?.hasText === true && created.json?.data?.textSource === 'ocr', JSON.stringify(created.json).slice(0, 400))
ok('original images bundled as zip', created.json?.data?.filename === 'multi-image.zip' && created.json?.data?.contentType === 'application/zip', JSON.stringify(created.json).slice(0, 200))

// 原始图片 zip：走既有 /download（对象存储 local 时为 /blob 回源）
const dl = await req('GET', '/api/v1/ragdocs/' + docId + '/download', undefined, token)
const dlUrl = dl.json?.data?.url
ok('download url available', dl.status === 200 && !!dlUrl, JSON.stringify(dl.json).slice(0, 200))
if (dlUrl) {
  const zipResp = await fetch(dlUrl.startsWith('http') ? dlUrl : BASE + dlUrl, { headers: { Authorization: 'Bearer ' + token } })
  const zipBuf = Buffer.from(await zipResp.arrayBuffer())
  const magic = zipBuf.slice(0, 4).toString('hex')
  ok('zip payload contains original images', zipResp.status === 200 && magic === '504b0304' && zipBuf.includes(Buffer.from('page1.png')) && zipBuf.includes(Buffer.from('page2.png')), 'status=' + zipResp.status + ' magic=' + magic + ' size=' + zipBuf.length)
} else {
  ok('zip payload contains original images', false, 'no download url')
}

const text = await req('GET', '/api/v1/ragdocs/' + docId + '/text', undefined, token)
const body = text.json?.data?.text ?? ''
const markerCount = (body.match(/OCR: 识别到图片文本/g) ?? []).length
ok('merged text has 2 OCR results', text.status === 200 && markerCount === 2, body.slice(0, 200))

const chunks = await req('GET', '/api/v1/ragdocs/' + docId + '/chunks', undefined, token)
const chunkText = (chunks.json?.data ?? []).map((c) => c.content).join('\n')
ok('chunks contain OCR text', chunks.status === 200 && chunkText.includes('OCR: 识别到图片文本'), chunkText.slice(0, 120))

const empty = await req('POST', '/api/v1/ragdocs/multi-image', { kbId, title: 'x', images: [] }, token)
ok('empty images rejected', empty.status === 400, JSON.stringify(empty.json))
const nonImage = await req('POST', '/api/v1/ragdocs/multi-image', {
  kbId, title: 'x', images: [{ filename: 'a.txt', contentType: 'text/plain', content: Buffer.from('hello').toString('base64') }],
}, token)
ok('non-image rejected', nonImage.status === 400, JSON.stringify(nonImage.json))

// 清理
await req('DELETE', '/api/v1/ragdocs/' + docId, undefined, token)
await req('DELETE', '/api/v1/ragkbs/' + kbId, undefined, token)
await req('DELETE', '/api/v1/ragmodels/' + modelId, undefined, token)
const docs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E 多图文档 ' + stamp), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))
const kbs = await req('GET', '/api/v1/ragkbs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E-多图-' + stamp), undefined, token)
ok('cleanup kb', (kbs.json?.data?.total ?? -1) === 0, JSON.stringify(kbs.json).slice(0, 200))

console.log('contract-multi-image: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
