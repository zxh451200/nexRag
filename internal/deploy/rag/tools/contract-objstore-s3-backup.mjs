// contract-objstore-s3-backup.mjs — S3 对象存储端到端（备份落盘 → ListObjectsV2 列举 → 恢复预检）。
// 需要后端以 S3 对象存储启动（NEXRAG_OBJSTORE_KIND=s3，指向 mockmodel 的 path-style S3 端点）：
//   NEXRAG_OBJSTORE_KIND=s3 NEXRAG_OBJSTORE_ENDPOINT=http://127.0.0.1:19090 \
//   NEXRAG_OBJSTORE_BUCKET=nexrag NEXRAG_OBJSTORE_ACCESS_KEY=AKIDEXAMPLE \
//   NEXRAG_OBJSTORE_SECRET_KEY=secret NEXRAG_OBJSTORE_ALLOW_PRIVATE=true
// 用法: NEXRAG_BASE=http://127.0.0.1:18080 node contract-objstore-s3-backup.mjs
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

const login = await req('POST', '/api/v1/auth/login', { type: 'password', username: 'admin', password: 'Admin@12345' })
const token = login.json?.data?.accessToken
ok('login', login.status === 200 && !!token)
if (!token) process.exit(1)

const before = await req('GET', '/api/v1/ragops/maintenance/backups', undefined, token)
ok('list backups before', before.status === 200 && Array.isArray(before.json?.data?.items), JSON.stringify(before.json).slice(0, 200))
const beforeCount = before.json?.data?.total ?? 0

const backup = await req('POST', '/api/v1/ragops/maintenance/backup', {}, token)
const key = backup.json?.data?.key
ok('backup written to S3', backup.status === 200 && !!key && backup.json?.data?.size > 0, JSON.stringify(backup.json).slice(0, 300))
ok('backup key under maintenance/backup/', !!key && key.indexOf('maintenance/backup/') === 0, String(key))

const after = await req('GET', '/api/v1/ragops/maintenance/backups', undefined, token)
const items = after.json?.data?.items ?? []
const hit = items.find((x) => x.key === key)
ok('ListObjectsV2 returns new backup', after.status === 200 && !!hit, JSON.stringify(after.json).slice(0, 400))
ok('backup list grows', (after.json?.data?.total ?? 0) === beforeCount + 1, 'before=' + beforeCount + ' after=' + (after.json?.data?.total ?? 0))
ok('backup metadata present', !!hit && hit.size > 0 && !!hit.name && !!hit.modifiedAt, JSON.stringify(hit || {}))

const restore = await req('POST', '/api/v1/ragops/maintenance/restore', { key, dryRun: true, confirm: false }, token)
const tables = Object.keys(restore.json?.data?.tables ?? {})
ok('restore preflight reads S3 object', restore.status === 200 && tables.length > 0, JSON.stringify(restore.json).slice(0, 400))
ok('backup reports engine tables skipped', Array.isArray(backup.json?.data?.skipped) && backup.json.data.skipped.some((t) => t.indexOf('biz_rag_engine_') === 0), JSON.stringify(backup.json?.data?.skipped || []))

console.log('contract-objstore-s3-backup: PASS=' + pass + ' FAIL=' + fail)
process.exit(fail ? 1 : 0)
