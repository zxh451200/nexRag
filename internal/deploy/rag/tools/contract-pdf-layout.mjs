// contract-pdf-layout.mjs — 数字版 PDF 版面还原 + 表格提取端到端契约（native 引擎）。
// 用法: NEXRAG_BASE=http://127.0.0.1:18080 node contract-pdf-layout.mjs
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

function buildPDF(content) {
  const objs = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [3 0 R] /Count 1 >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>',
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',
    `<< /Length ${Buffer.byteLength(content, 'latin1')} >>\nstream\n${content}\nendstream`,
  ]
  let out = '%PDF-1.4\n'
  const offsets = []
  objs.forEach((o, i) => {
    offsets.push(Buffer.byteLength(out, 'latin1'))
    out += `${i + 1} 0 obj\n${o}\nendobj\n`
  })
  const xref = Buffer.byteLength(out, 'latin1')
  out += `xref\n0 ${objs.length + 1}\n0000000000 65535 f \n`
  for (const off of offsets) out += String(off).padStart(10, '0') + ' 00000 n \n'
  out += `trailer\n<< /Size ${objs.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`
  return Buffer.from(out, 'latin1')
}

const login = await req('POST', '/api/v1/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const kb = await req('POST', '/api/v1/ragkbs', { name: 'E2E-PDF版面-' + stamp, similarity: 0.2, vectorWeight: 0.7 }, token)
const kbId = kb.json?.data?.id
ok('create kb', kb.status === 200 && !!kbId, JSON.stringify(kb.json).slice(0, 200))

const content = [
  'BT /F1 12 Tf',
  '1 0 0 1 72 720 Tm (Name) Tj',
  '1 0 0 1 200 720 Tm (Age) Tj',
  '1 0 0 1 260 720 Tm (City) Tj',
  '1 0 0 1 72 700 Tm (Alice) Tj',
  '1 0 0 1 200 700 Tm (30) Tj',
  '1 0 0 1 260 700 Tm (Beijing) Tj',
  '1 0 0 1 72 680 Tm (Bob) Tj',
  '1 0 0 1 200 680 Tm (25) Tj',
  '1 0 0 1 260 680 Tm (Shanghai) Tj',
  '1 0 0 1 72 660 Tm (Carol) Tj',
  '1 0 0 1 200 660 Tm (40) Tj',
  '1 0 0 1 260 660 Tm (Shenzhen) Tj',
  '1 0 0 1 72 620 Tm (Policy text after the table.) Tj',
  'ET',
].join('\n')
const pdf = buildPDF(content)

const created = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E PDF 版面 ' + stamp, filename: 'layout.pdf', contentType: 'application/pdf',
  content: pdf.toString('base64'),
}, token)
const docId = created.json?.data?.id
ok('create digital pdf', created.status === 200 && !!docId && created.json?.data?.hasText === true && created.json?.data?.textSource === 'file', JSON.stringify(created.json).slice(0, 400))
console.log('   [info] status=' + created.json?.data?.status + ' chunks=' + created.json?.data?.chunkCount)

const textResp = await req('GET', '/api/v1/ragdocs/' + docId + '/text', undefined, token)
const text = String(textResp.json?.data?.text || '')
ok('layout text has markdown table', text.includes('| Name | Age | City |') && text.includes('| --- | --- | --- |'), text.slice(0, 300))
ok('layout text has rows', text.includes('| Alice | 30 | Beijing |') && text.includes('| Bob | 25 | Shanghai |'), text.slice(0, 400))
ok('layout text keeps paragraph', text.includes('Policy text after the table.'), text.slice(-200))

const chunks = await req('GET', '/api/v1/ragdocs/' + docId + '/chunks', undefined, token)
const chunkText = (chunks.json?.data ?? []).map((c) => c.content).join('\n')
ok('chunks contain table content', chunks.status === 200 && chunkText.includes('Alice') && chunkText.includes('Age'), chunkText.slice(0, 200))

// 双栏：左栏 10 行 + 右栏 10 行，断言先读完左栏再读右栏（不按 Y 交错）
const twoColLines = ['BT /F1 12 Tf', '1 0 0 1 72 780 Tm (Two Column Report Title) Tj']
for (let i = 0; i < 10; i++) {
  const y = 740 - i * 20
  twoColLines.push(`1 0 0 1 72 ${y} Tm (Left body text line ${i + 1} goes here.) Tj`)
  twoColLines.push(`1 0 0 1 330 ${y} Tm (Right body text line ${i + 1} goes here.) Tj`)
}
twoColLines.push('ET')
const twoColPdf = buildPDF(twoColLines.join('\n'))
const twoColDoc = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E PDF 双栏 ' + stamp, filename: 'two-column.pdf', contentType: 'application/pdf',
  content: twoColPdf.toString('base64'),
}, token)
const twoColId = twoColDoc.json?.data?.id
ok('create two-column pdf', twoColDoc.status === 200 && !!twoColId, JSON.stringify(twoColDoc.json).slice(0, 300))
const twoColTextResp = await req('GET', '/api/v1/ragdocs/' + twoColId + '/text', undefined, token)
const twoColText = String(twoColTextResp.json?.data?.text || '')
const l1 = twoColText.indexOf('Left body text line 1')
const l10 = twoColText.indexOf('Left body text line 10')
const r1 = twoColText.indexOf('Right body text line 1')
ok('two-column reading order', l1 >= 0 && l10 >= 0 && r1 >= 0 && l10 < r1, twoColText.slice(0, 400))
ok('two-column title first', twoColText.indexOf('Two Column Report Title') < l1, twoColText.slice(0, 200))

// 矢量线表格 + 合并表头：用 re 画网格，表头行缺少内部竖线（合并单元格）
const vectorContent = [
  '72 700 300 1 re',
  '72 600 300 1 re',
  '72 650 300 1 re',
  '72 680 300 1 re',
  '72 600 1 100 re',
  '372 600 1 100 re',
  '172 600 1 80 re',
  '272 600 1 80 re',
  'BT /F1 12 Tf',
  '1 0 0 1 150 690 Tm (Merged Header) Tj',
  '1 0 0 1 90 660 Tm (A) Tj',
  '1 0 0 1 190 660 Tm (B) Tj',
  '1 0 0 1 290 660 Tm (C) Tj',
  '1 0 0 1 90 620 Tm (1) Tj',
  '1 0 0 1 190 620 Tm (2) Tj',
  '1 0 0 1 290 620 Tm (3) Tj',
  'ET',
].join('\n')
const vectorPdf = buildPDF(vectorContent)
const vectorDoc = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E PDF 矢量表格 ' + stamp, filename: 'vector-table.pdf', contentType: 'application/pdf',
  content: vectorPdf.toString('base64'),
}, token)
const vectorId = vectorDoc.json?.data?.id
ok('create vector table pdf', vectorDoc.status === 200 && !!vectorId && vectorDoc.json?.data?.hasText === true, JSON.stringify(vectorDoc.json).slice(0, 300))
const vectorTextResp = await req('GET', '/api/v1/ragdocs/' + vectorId + '/text', undefined, token)
const vectorText = String(vectorTextResp.json?.data?.text || '')
ok('vector table merged caption', vectorText.includes('Merged Header') && vectorText.includes('| A | B | C |'), vectorText.slice(0, 300))
ok('vector table data rows', vectorText.includes('| 1 | 2 | 3 |'), vectorText.slice(-300))

// m/l 路径画线（不是 re 矩形）：同一套网格，表头行缺少内部竖线
const mlContent = [
  '72 700 m 372 700 l S',
  '72 600 m 372 600 l S',
  '72 650 m 372 650 l S',
  '72 680 m 372 680 l S',
  '72 600 m 72 700 l S',
  '372 600 m 372 700 l S',
  '172 600 m 172 680 l S',
  '272 600 m 272 680 l S',
  'BT /F1 12 Tf',
  '1 0 0 1 150 690 Tm (Merged Header M/L) Tj',
  '1 0 0 1 90 660 Tm (A) Tj',
  '1 0 0 1 190 660 Tm (B) Tj',
  '1 0 0 1 290 660 Tm (C) Tj',
  '1 0 0 1 90 620 Tm (1) Tj',
  '1 0 0 1 190 620 Tm (2) Tj',
  '1 0 0 1 290 620 Tm (3) Tj',
  'ET',
].join('\n')
const mlPdf = buildPDF(mlContent)
const mlDoc = await req('POST', '/api/v1/ragdocs', {
  kbId, title: 'E2E PDF m/l 表格 ' + stamp, filename: 'ml-table.pdf', contentType: 'application/pdf',
  content: mlPdf.toString('base64'),
}, token)
const mlId = mlDoc.json?.data?.id
ok('create m/l table pdf', mlDoc.status === 200 && !!mlId && mlDoc.json?.data?.hasText === true, JSON.stringify(mlDoc.json).slice(0, 300))
const mlTextResp = await req('GET', '/api/v1/ragdocs/' + mlId + '/text', undefined, token)
const mlText = String(mlTextResp.json?.data?.text || '')
ok('m/l table merged caption', mlText.includes('Merged Header M/L') && mlText.includes('| A | B | C |'), mlText.slice(0, 300))
ok('m/l table data rows', mlText.includes('| 1 | 2 | 3 |'), mlText.slice(-300))

// 清理
await req('DELETE', '/api/v1/ragdocs/' + docId, undefined, token)
if (twoColId) await req('DELETE', '/api/v1/ragdocs/' + twoColId, undefined, token)
if (vectorId) await req('DELETE', '/api/v1/ragdocs/' + vectorId, undefined, token)
if (mlId) await req('DELETE', '/api/v1/ragdocs/' + mlId, undefined, token)
await req('DELETE', '/api/v1/ragkbs/' + kbId, undefined, token)
const docs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E PDF 版面 ' + stamp), undefined, token)
ok('cleanup docs', (docs.json?.data?.total ?? -1) === 0, JSON.stringify(docs.json).slice(0, 200))
const vectorDocs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E PDF 矢量表格 ' + stamp), undefined, token)
ok('cleanup vector docs', (vectorDocs.json?.data?.total ?? -1) === 0, JSON.stringify(vectorDocs.json).slice(0, 200))
const mlDocs = await req('GET', '/api/v1/ragdocs?page=1&pageSize=20&keyword=' + encodeURIComponent('E2E PDF m/l 表格 ' + stamp), undefined, token)
ok('cleanup m/l docs', (mlDocs.json?.data?.total ?? -1) === 0, JSON.stringify(mlDocs.json).slice(0, 200))

console.log('contract-pdf-layout: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
