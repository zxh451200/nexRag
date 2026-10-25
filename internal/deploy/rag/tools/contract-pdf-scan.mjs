// contract-pdf-scan.mjs — PDF 扫描件（内嵌 JPEG 页图）OCR 入库端到端契约。
// 需要 mockmodel 提供多模态 OCR；用法:
//   NEXRAG_BASE=http://127.0.0.1:18080 NEXRAG_MOCK_URL=http://127.0.0.1:19090 node contract-pdf-scan.mjs
import fs from 'node:fs'
import zlib from 'node:zlib'
import { fileURLToPath } from 'node:url'

const BASE = process.env.NEXRAG_BASE || 'http://127.0.0.1:18080'
const MOCK = process.env.NEXRAG_MOCK_URL || 'http://127.0.0.1:19090'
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
  kind: 'ocr', name: 'E2E PDF OCR ' + stamp, provider: 'openai',
  baseUrl: MOCK + '/v1', model: 'mock-ocr', enabled: true, isDefault: true,
}, token)
const modelId = model.json?.data?.id
ok('create ocr model', model.status === 200 && !!modelId, JSON.stringify(model.json).slice(0, 200))

const kb = await req('POST', '/api/v1/ragkbs', { name: 'E2E-PDF扫描-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 200))

const jpg = fs.readFileSync(fileURLToPath(new URL('./fixtures/scan.jpg', import.meta.url)))
const head = Buffer.from(`%PDF-1.4\n1 0 obj\n<< /Type /XObject /Subtype /Image /Width 220 /Height 220 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${jpg.length} >>\nstream\n`)
const tail = Buffer.from('\nendstream\nendobj\n%%EOF\n')
const pdf = Buffer.concat([head, jpg, tail])

const created = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E PDF 扫描件 ' + stamp, filename: 'scan.pdf', contentType: 'application/pdf',
  content: pdf.toString('base64'),
}, token)
const docId = created.json?.data?.id
ok('create scanned pdf', created.status === 200 && !!docId && created.json?.data?.hasText === true && created.json?.data?.textSource === 'ocr', JSON.stringify(created.json).slice(0, 400))
console.log('   [info] status=' + created.json?.data?.status + ' chunks=' + created.json?.data?.chunkCount + ' lastError=' + created.json?.data?.lastError)

const text = await req('GET', '/api/v1/ragdocs/' + docId + '/text', undefined, token)
ok('pdf ocr text stored', text.status === 200 && String(text.json?.data?.text || '').includes('OCR: 识别到图片文本'), JSON.stringify(text.json).slice(0, 200))

const chunks = await req('GET', '/api/v1/ragdocs/' + docId + '/chunks', undefined, token)
const chunkText = (chunks.json?.data ?? []).map((c) => c.content).join('\n')
ok('pdf chunks searchable', chunks.status === 200 && chunkText.includes('OCR: 识别到图片文本'), chunkText.slice(0, 120))

// FlateDecode 1-bit 位图页（非 JPEG 扫描件）：解压 -> PNG -> OCR
function buildImagePDF(dict, raw) {
  const fixed = dict.replace(/\/Length\s+\d+/, '/Length ' + raw.length)
  const head = Buffer.from(`%PDF-1.4\n1 0 obj\n${fixed}\nstream\n`)
  const tail = Buffer.from('\nendstream\nendobj\n%%EOF\n')
  return Buffer.concat([head, raw, tail])
}
function buildFlatePDF(w, h) {
  const rowBytes = Math.ceil(w / 8)
  const raw = Buffer.alloc(rowBytes * h)
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      if ((Math.floor(x / 10) + Math.floor(y / 10)) % 2 === 0) {
        raw[y * rowBytes + Math.floor(x / 8)] |= 1 << (7 - (x % 8))
      }
    }
  }
  const comp = zlib.deflateSync(raw)
  const dict = `<< /Type /XObject /Subtype /Image /Width ${w} /Height ${h} /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /FlateDecode /Length 0 >>`
  return buildImagePDF(dict, comp)
}
const flatePdf = buildFlatePDF(400, 400)
const flate = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E PDF Flate 扫描 ' + stamp, filename: 'flate-scan.pdf', contentType: 'application/pdf',
  content: flatePdf.toString('base64'),
}, token)
const flateId = flate.json?.data?.id
ok('create flate scanned pdf', flate.status === 200 && !!flateId && flate.json?.data?.hasText === true && flate.json?.data?.textSource === 'ocr', JSON.stringify(flate.json).slice(0, 300))
const flateText = await req('GET', '/api/v1/ragdocs/' + flateId + '/text', undefined, token)
ok('flate page ocr text stored', flateText.status === 200 && String(flateText.json?.data?.text || '').includes('OCR: 识别到图片文本'), JSON.stringify(flateText.json).slice(0, 160))

// CCITTFaxDecode G4 扫描页：ccitt 解码 -> PNG -> OCR
const ccittRaw = fs.readFileSync(fileURLToPath(new URL('./fixtures/ccitt_g4_400.bin', import.meta.url)))
const ccittDict = '<< /Type /XObject /Subtype /Image /Width 400 /Height 400 /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /CCITTFaxDecode /DecodeParms << /K -1 /Columns 400 /Rows 400 /BlackIs1 false >> /Length 0 >>'
const ccittPdf = buildImagePDF(ccittDict, ccittRaw)
const ccitt = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E PDF CCITT 扫描 ' + stamp, filename: 'ccitt-scan.pdf', contentType: 'application/pdf',
  content: ccittPdf.toString('base64'),
}, token)
const ccittId = ccitt.json?.data?.id
ok('create ccitt scanned pdf', ccitt.status === 200 && !!ccittId && ccitt.json?.data?.hasText === true && ccitt.json?.data?.textSource === 'ocr', JSON.stringify(ccitt.json).slice(0, 300))
const ccittText = await req('GET', '/api/v1/ragdocs/' + ccittId + '/text', undefined, token)
ok('ccitt page ocr text stored', ccittText.status === 200 && String(ccittText.json?.data?.text || '').includes('OCR: 识别到图片文本'), JSON.stringify(ccittText.json).slice(0, 160))

// JBIG2：无解码器，必须明确降级（last_error 指明编码），不能假装 OCR 成功
const jbig2Dict = '<< /Type /XObject /Subtype /Image /Width 400 /Height 400 /Filter /JBIG2Decode /Length 0 >>'
const jbig2Pdf = buildImagePDF(jbig2Dict, Buffer.from('fake-jbig2-stream'))
const jbig2 = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E PDF JBIG2 扫描 ' + stamp, filename: 'jbig2-scan.pdf', contentType: 'application/pdf',
  content: jbig2Pdf.toString('base64'),
}, token)
const jbig2Id = jbig2.json?.data?.id
ok('jbig2 degrades with clear error', jbig2.status === 200 && !!jbig2Id && jbig2.json?.data?.hasText === false && String(jbig2.json?.data?.lastError || '').includes('JBIG2'), JSON.stringify(jbig2.json).slice(0, 300))

// 清理
await req('DELETE', '/api/v1/ragdocs/' + docId, undefined, token)
if (flateId) await req('DELETE', '/api/v1/ragdocs/' + flateId, undefined, token)
if (ccittId) await req('DELETE', '/api/v1/ragdocs/' + ccittId, undefined, token)
if (jbig2Id) await req('DELETE', '/api/v1/ragdocs/' + jbig2Id, undefined, token)
await req('DELETE', '/api/v1/ragkbs/' + kbId, undefined, token)
await req('DELETE', '/api/v1/ragmodels/' + modelId, undefined, token)
const docs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E PDF 扫描件 ' + stamp), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))
const flateDocs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E PDF Flate 扫描 ' + stamp), undefined, token)
ok('cleanup flate docs', (flateDocs.json?.data?.total ?? -1) === 0, JSON.stringify(flateDocs.json).slice(0, 200))
const ccittDocs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E PDF CCITT 扫描 ' + stamp), undefined, token)
ok('cleanup ccitt docs', (ccittDocs.json?.data?.total ?? -1) === 0, JSON.stringify(ccittDocs.json).slice(0, 200))
const jbig2Docs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E PDF JBIG2 扫描 ' + stamp), undefined, token)
ok('cleanup jbig2 docs', (jbig2Docs.json?.data?.total ?? -1) === 0, JSON.stringify(jbig2Docs.json).slice(0, 200))
const kbs = await req('GET', '/api/v1/ragkbs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E-PDF扫描-' + stamp), undefined, token)
ok('cleanup kb', (kbs.json?.data?.total ?? -1) === 0, JSON.stringify(kbs.json).slice(0, 200))

console.log('contract-pdf-scan: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
