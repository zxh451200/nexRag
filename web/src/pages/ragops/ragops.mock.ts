import { defineMock, genId, mockError } from '@/framework/request/mock'
import type { AlertEvent, AlertRule, BatchJob, EvalCase, EvalRun, EvalSet, Gap, GraphEntity, GraphRelation, GuardPolicy, MaintenanceBackup, ReindexResult } from './api'

const T = '2025-03-01T10:00:00.000Z'
const day = new Date().toISOString().slice(0, 10)
// 置为 true 可联调「国密全启用（sm4/sm3 + SM2 可用）」场景
const cryptoGuomi = false

let evalSets: EvalSet[] = [
  { id: '1895000000000000001', name: '客服回归集', description: '客服常见问题回归', caseCount: 2, createdAt: T, updatedAt: T },
]
let cases: EvalCase[] = [
  { id: '1895100000000000001', setId: '1895000000000000001', question: '如何退货？', expected: '7 天无理由退货', kbIds: [], createdAt: T, updatedAt: T },
  { id: '1895100000000000002', setId: '1895000000000000001', question: '发票怎么开？', expected: '在订单页申请开票', kbIds: [], createdAt: T, updatedAt: T },
]
let runs: EvalRun[] = [
  { id: '1895200000000000001', setId: '1895000000000000001', status: 'success', score: 0.75, total: 2, passed: 1, avgFaithfulness: 0.82, avgContextRecall: 0.75, avgContextPrecision: 0.60, avgAnswerRelevancy: 0.70, detail: [
      { caseId: '1895100000000000001', question: '报销流程是什么？', expected: '提交报销单', answer: '先提交报销单并由主管审批。', passed: true, similarity: 0.62, citations: 2, faithfulness: 0.85, contextRecall: 0.9, contextPrecision: 0.5, answerRelevancy: 0.7 },
      { caseId: '1895100000000000002', question: '年假怎么申请？', expected: '在人事系统提交', answer: '暂无依据，请补充资料。', passed: false, similarity: 0.18, citations: 0, faithfulness: 0, contextRecall: 0, contextPrecision: 0, answerRelevancy: 0.12 },
    ], startedAt: T, finishedAt: T, createdAt: T },
]
let rules: AlertRule[] = [
  { id: '1896000000000000001', name: '引擎不可用', metric: 'engine_unavailable', threshold: 0, window: '1h', level: 'critical', enabled: true, createdAt: T, updatedAt: T },
]
let events: AlertEvent[] = []
let gaps: Gap[] = [
  { id: '1897000000000000001', day, question: '支持哪些支付方式？', hits: 0, topScore: 0, cluster: '支付', status: 'open', createdAt: T },
]
let jobs: BatchJob[] = [
  { id: '1898000000000000001', name: '批量测试', kbIds: [], status: 'success', total: 2, done: 2, resultFile: '', error: '', startedAt: T, finishedAt: T, createdAt: T },
]
let policies: GuardPolicy[] = [
  { id: '1899000000000000001', name: '默认护栏', sensitiveWords: '违禁词\n内幕消息', maskPii: true, injection: true, enabled: true, createdAt: T, updatedAt: T },
]

let backups: MaintenanceBackup[] = [
  { key: 'backup-20260301-100000.json', name: 'backup-20260301-100000.json', size: 480000, modifiedAt: T },
]
let graphEntities: GraphEntity[] = [
  { id: '1899500000000000001', kbId: '1880000000000000001', name: '报销流程', type: 'term', mentions: 12 },
  { id: '1899500000000000002', kbId: '1880000000000000001', name: '发票', type: 'term', mentions: 9 },
  { id: '1899500000000000003', kbId: '1880000000000000001', name: '张三', type: 'term', mentions: 6 },
]
let graphRelations: GraphRelation[] = [
  { id: '1899600000000000001', kbId: '1880000000000000001', source: '报销流程', target: '发票', relation: 'co_occurs', weight: 9 },
  { id: '1899600000000000002', kbId: '1880000000000000001', source: '张三', target: '报销流程', relation: 'co_occurs', weight: 6 },
]
const knownKbIds = ['1880000000000000001', '1880000000000000002']
const reindexResult = (docIds: string[]): ReindexResult => {
  const items = docIds.map((documentId, i) => (i > 0 && i === docIds.length - 1
    ? { documentId, status: 'failed', error: 'engine timeout' }
    : { documentId, status: 'ok' }))
  const failed = items.filter((x) => x.status !== 'ok').length
  return { total: items.length, ok: items.length - failed, failed, skipped: 0, items }
}
const findRule = (id: string) => rules.find((x) => x.id === id) ?? mockError(404, 'Not found')
const findPolicy = (id: string) => policies.find((x) => x.id === id) ?? mockError(404, 'Not found')
const findJob = (id: string) => jobs.find((x) => x.id === id) ?? mockError(404, 'Not found')
const page = <X,>(rows: X[], q: Record<string, any>) => {
  const p = Number(q.page ?? 1)
  const s = Number(q.pageSize ?? 10)
  return { list: rows.slice((p - 1) * s, p * s), total: rows.length, page: p, pageSize: s }
}

defineMock([
  // 用量
  { method: 'GET', url: '/ragops/usage', handler: () => ({
    rows: [
      { day, source: 'chat', model: 'bge-m3', requests: 42, promptTokens: 1200, completionTokens: 3400, totalTokens: 4600 },
      { day, source: 'api', model: 'gpt-4o-mini', requests: 12, promptTokens: 700, completionTokens: 1800, totalTokens: 2500 },
    ],
    summary: { requests: 54, promptTokens: 1900, completionTokens: 5200, totalTokens: 7100 },
  }) },

  // 评测集
  { method: 'GET', url: '/ragops/eval-sets', handler: ({ query }) => page(evalSets, query) },
  { method: 'POST', url: '/ragops/eval-sets', handler: ({ body }) => { const now = new Date().toISOString(); const row: EvalSet = { ...(body as any), id: genId(), caseCount: 0, createdAt: now, updatedAt: now }; evalSets = [row, ...evalSets]; return row } },
  { method: 'PUT', url: '/ragops/eval-sets/:id', handler: ({ params, body }) => { const cur = evalSets.find((x) => x.id === params.id) ?? mockError(404, 'Not found'); const next = { ...cur, ...(body as any), updatedAt: new Date().toISOString() }; evalSets = evalSets.map((x) => (x.id === cur.id ? next : x)); return next } },
  { method: 'DELETE', url: '/ragops/eval-sets/:id', handler: ({ params }) => { evalSets = evalSets.filter((x) => x.id !== params.id); return null } },
  { method: 'DELETE', url: '/ragops/eval-sets', handler: ({ query }) => { const ids = String(query.ids ?? '').split(','); evalSets = evalSets.filter((x) => !ids.includes(x.id)); return null } },
  // 用例
  { method: 'GET', url: '/ragops/eval-sets/:id/cases', handler: ({ params }) => page(cases.filter((c) => c.setId === params.id), {}) },
  { method: 'POST', url: '/ragops/eval-sets/:id/cases', handler: ({ params, body }) => { const now = new Date().toISOString(); const row: EvalCase = { ...(body as any), id: genId(), setId: params.id, createdAt: now, updatedAt: now }; cases = [row, ...cases]; return row } },
  { method: 'PUT', url: '/ragops/eval-sets/:id/cases/:caseId', handler: ({ params, body }) => { const cur = cases.find((x) => x.id === params.caseId) ?? mockError(404, 'Not found'); const next = { ...cur, ...(body as any), updatedAt: new Date().toISOString() }; cases = cases.map((x) => (x.id === cur.id ? next : x)); return next } },
  { method: 'DELETE', url: '/ragops/eval-sets/:id/cases/:caseId', handler: ({ params }) => { cases = cases.filter((x) => x.id !== params.caseId); return null } },
  { method: 'POST', url: '/ragops/eval-sets/:id/run', handler: ({ params }) => { const now = new Date().toISOString(); const row: EvalRun = { id: genId(), setId: params.id, status: 'success', score: 0.8, total: 2, passed: 2, detail: [], startedAt: now, finishedAt: now, createdAt: now }; runs = [row, ...runs]; return row } },
  { method: 'GET', url: '/ragops/eval-runs', handler: ({ query }) => page(runs, query) },

  // 告警
  { method: 'GET', url: '/ragops/alert-rules', handler: ({ query }) => page(rules, query) },
  { method: 'POST', url: '/ragops/alert-rules', handler: ({ body }) => { const now = new Date().toISOString(); const row: AlertRule = { ...(body as any), id: genId(), createdAt: now, updatedAt: now }; rules = [row, ...rules]; return row } },
  { method: 'PUT', url: '/ragops/alert-rules/:id', handler: ({ params, body }) => { const cur = findRule(params.id); const next = { ...cur, ...(body as any), updatedAt: new Date().toISOString() }; rules = rules.map((x) => (x.id === cur.id ? next : x)); return next } },
  { method: 'DELETE', url: '/ragops/alert-rules/:id', handler: ({ params }) => { rules = rules.filter((x) => x.id !== params.id); return null } },
  { method: 'POST', url: '/ragops/alert-rules/:id/evaluate', handler: ({ params }) => { const r = findRule(params.id); const now = new Date().toISOString(); const ev: AlertEvent = { id: genId(), ruleId: r.id, level: r.level, message: `${r.name} 触发`, value: 1, status: 'open', triggeredAt: now, createdAt: now }; events = [ev, ...events]; return { fired: true, metric: r.metric, value: 1, message: ev.message, event: ev } } },
  { method: 'GET', url: '/ragops/alert-events', handler: ({ query }) => page(events, query) },

  // 知识缺口
  { method: 'GET', url: '/ragops/gaps', handler: ({ query }) => page(gaps, query) },
  { method: 'POST', url: '/ragops/gaps/analyze', handler: () => { const created = 1; gaps = [{ id: genId(), day, question: '新缺口问题', hits: 0, topScore: 0, cluster: '其他', status: 'open', createdAt: new Date().toISOString() }, ...gaps]; return { scanned: 10, created, note: '模拟分析' } } },
  { method: 'POST', url: '/ragops/gaps', handler: ({ body }) => { const row: Gap = { ...(body as any), id: genId(), createdAt: new Date().toISOString() }; gaps = [row, ...gaps]; return row } },
  { method: 'PUT', url: '/ragops/gaps/:id', handler: ({ params, body }) => { const b = body as any; gaps = gaps.map((g) => (g.id === params.id ? { ...g, status: b.status } : g)); return gaps.find((g) => g.id === params.id) } },
  { method: 'DELETE', url: '/ragops/gaps', handler: ({ query }) => { const ids = String((query as any).ids ?? '').split(',').filter(Boolean); gaps = gaps.filter((g) => !ids.includes(g.id)); return null } },

  // 批量
  { method: 'GET', url: '/ragops/batch-jobs', handler: ({ query }) => page(jobs, query) },
  { method: 'POST', url: '/ragops/batch-jobs', handler: ({ body }) => { const now = new Date().toISOString(); const b = body as any; const row: BatchJob = { id: genId(), name: b.name, kbIds: b.kbIds ?? [], appId: b.appId ?? '', status: 'pending', total: (b.questions ?? []).length || (b.fileName ? 1 : 0), done: 0, resultFile: '', error: '', startedAt: null, finishedAt: null, createdAt: now }; jobs = [row, ...jobs]; return row } },
  { method: 'GET', url: '/ragops/batch-jobs/:id/export', handler: () => ({ ok: true }) },
  { method: 'GET', url: '/ragops/batch-jobs/:id', handler: ({ params }) => ({ job: findJob(params.id), items: [] }) },
  { method: 'DELETE', url: '/ragops/batch-jobs/:id', handler: ({ params }) => { jobs = jobs.filter((x) => x.id !== params.id); return null } },
  { method: 'POST', url: '/ragops/batch-jobs/:id/run', handler: ({ params }) => { const j = findJob(params.id); const now = new Date().toISOString(); const next: BatchJob = { ...j, status: 'success', done: j.total, startedAt: now, finishedAt: now }; jobs = jobs.map((x) => (x.id === j.id ? next : x)); return { job: next, items: [] } } },

  // 护栏
  { method: 'GET', url: '/ragops/guard-policies', handler: ({ query }) => page(policies, query) },
  { method: 'POST', url: '/ragops/guard-policies', handler: ({ body }) => { const now = new Date().toISOString(); const row: GuardPolicy = { ...(body as any), id: genId(), createdAt: now, updatedAt: now }; policies = [row, ...policies]; return row } },
  { method: 'PUT', url: '/ragops/guard-policies/:id', handler: ({ params, body }) => { const cur = findPolicy(params.id); const next = { ...cur, ...(body as any), updatedAt: new Date().toISOString() }; policies = policies.map((x) => (x.id === cur.id ? next : x)); return next } },
  { method: 'DELETE', url: '/ragops/guard-policies/:id', handler: ({ params }) => { policies = policies.filter((x) => x.id !== params.id); return null } },
  { method: 'POST', url: '/ragops/guard/check', handler: ({ body }) => {
    const text = String((body as any).text ?? '')
    const matched = ['违禁词', '内幕消息'].filter((w) => text.includes(w))
    const masked = text.replace(/1[3-9]\d{9}/g, (s) => s.slice(0, 3) + '****' + s.slice(-4))
    return { matched, injection: /忽略.*指令|ignore.*instructions/i.test(text), masked, piiCount: masked === text ? 0 : 1, banned: matched.length > 0 }
  } },

  // AutoRAG
  { method: 'POST', url: '/ragops/autorag/run', handler: ({ body }) => {
    const b = body as any
    const topKs: number[] = b.topKs?.length ? b.topKs : [3, 5, 8]
    const sims: number[] = b.similarities?.length ? b.similarities : [0, 0.2, 0.4]
    const rr: boolean[] = b.rerankOptions?.length ? b.rerankOptions : [false, true]
    const combos: { topK: number; similarity: number; rerank: boolean }[] = []
    for (const k of topKs) for (const s of sims) for (const r of rr) combos.push({ topK: k, similarity: s, rerank: r })
    const metrics = combos.slice(0, Number(b.maxCombos ?? 12)).map((c, i) => ({
      ...c, questions: 6,
      hitRate: Math.max(0.3, 1 - i * 0.03),
      avgCitations: Math.max(1, 4 - i * 0.1),
      avgAnswerLen: 260 - i * 5,
      avgLatencyMs: 120 + i * 10,
      lowConfRate: 0.1,
      score: Math.max(0, 0.9 - i * 0.02),
    }))
    const best = metrics.reduce((a, m) => (m.score > a.score ? m : a), { topK: 5, similarity: 0.2, rerank: true, score: 0 })
    return {
      kbIds: b.kbIds ?? [], questions: 6, autoQuestions: !(b.questions?.length), combos: metrics.length, metrics,
      recommend: { topK: best.topK, similarity: best.similarity, rerank: best.rerank, score: best.score },
      summary: '模拟：命中率为主，加权归一化引用数/长度/耗时。',
    }
  } },
  { method: 'POST', url: '/ragops/autorag/questions', handler: ({ body }) => {
    const b = body as any
    const count = Number(b.count ?? 6)
    const questions = Array.from({ length: count }, (_, i) => ({
      question: '关于〈示例关键词' + (i + 1) + '〉，文档是怎么说的？',
      keyword: '示例关键词' + (i + 1),
      sentence: '这是从知识库分块中抽取的第 ' + (i + 1) + ' 句代表性句子。',
    }))
    return { questions, total: questions.length, setId: b.persistAsSet ? '1895000000000000009' : undefined, setName: b.persistAsSet ? (b.setName || 'AutoRAG 自动测试题') : undefined, note: '' }
  } },

  // 演示数据
  { method: 'POST', url: '/ragops/demo/seed', handler: () => ({ created: { kb: 1, prompts: 3, workflows: 2, apps: 2, guards: 1, evalSets: 1, evalCases: 2 }, skipped: { kb: 0, prompts: 0, workflows: 0, apps: 0, guards: 0, evalSets: 0, evalCases: 0 } }) },

  // 摄取自愈
  { method: 'POST', url: '/ragops/self-heal/run', handler: () => ({ skipped: false, scannedDocs: 12, retriedDocs: 2, retrySucceeded: 1, retryFailed: 1, syncTriggered: 1, alertsRaised: 1 }) },
  // ---- 运维（状态 / 清缓存 / 重建索引 / 备份恢复） ----
  { method: 'GET', url: '/ragops/maintenance/status', handler: () => ({
    objectStore: { kind: 'local', enabled: true, writable: true, localDir: 'data/objects' },
    cache: { driver: 'redis' },
    migration: { total: 28, maxNo: 28, maxVersion: '028_ragdoc_storage.sql' },
    tables: [
      { table: 'biz_rag_kb', count: 3 },
      { table: 'biz_rag_document', count: 5 },
      { table: 'biz_rag_chunk', count: 42 },
      { table: 'biz_rag_conversation', count: 20 },
      { table: 'biz_rag_message', count: 60 },
    ],
    backups: backups,
  }) },
  { method: 'POST', url: '/ragops/maintenance/cache/clear', handler: ({ body }) => {
    const scope = String((body as Record<string, unknown> | undefined)?.scope ?? 'all')
    if (scope !== 'all' && scope !== 'channel-token' && scope !== 'selfheal') mockError(400, 'unknown cache scope (want all|channel-token|selfheal)')
    const keys = scope === 'all'
      ? ['nex:ragch:token:wecom:1', 'nex:t1:ragops:selfheal:attempt:9']
      : [scope === 'channel-token' ? 'nex:ragch:token:wecom:1' : 'nex:t1:ragops:selfheal:attempt:9']
    return { scope, cleared: keys.length, keys }
  } },
  { method: 'POST', url: '/ragops/maintenance/reindex', handler: ({ body }) => {
    const b = (body ?? {}) as { kbId?: string; documentIds?: string[] }
    if (!b.kbId || !knownKbIds.includes(b.kbId)) mockError(404, 'Not found')
    const provided = (b.documentIds ?? []).filter(Boolean)
    const ids = provided.length > 0 ? provided : ['1895000000000000001', '1895000000000000002']
    if (ids.length > 20) mockError(400, 'too many documents')
    return reindexResult(ids)
  } },
  { method: 'POST', url: '/ragops/maintenance/reindex-jobs', handler: ({ body }) => {
    const b = (body ?? {}) as { kbId?: string }
    if (!b.kbId || !knownKbIds.includes(b.kbId)) mockError(404, 'Not found')
    return { id: 'job-' + Date.now(), kbId: b.kbId, status: 'running', total: 25, done: 0, ok: 0, failed: 0, skipped: 0, startedAt: new Date().toISOString() }
  } },
  { method: 'GET', url: '/ragops/maintenance/reindex-jobs/:id', handler: ({ params }) => ({
    id: params.id, kbId: knownKbIds[0], status: 'done', total: 25, done: 25, ok: 23, failed: 1, skipped: 1,
    startedAt: new Date().toISOString(), finishedAt: new Date().toISOString(),
  }) },
  { method: 'POST', url: '/ragops/maintenance/backup', handler: () => {
    const now = new Date().toISOString()
    const name = String(Date.now()) + '.json'
    const key = 'maintenance/backup/' + name
    const tables = { biz_rag_kb: 3, biz_rag_document: 5, biz_rag_chunk: 42 }
    const item: MaintenanceBackup = { key, name, size: 524288, modifiedAt: now }
    backups = [item, ...backups]
    return { key, size: item.size, tables, skipped: ['biz_rag_engine_chunk'], createdAt: now }
  } },
  { method: 'GET', url: '/ragops/maintenance/backups', handler: () => ({ items: backups, total: backups.length }) },
  { method: 'POST', url: '/ragops/maintenance/restore', handler: ({ body }) => {
    const b = (body ?? {}) as { key?: string; dryRun?: boolean; confirm?: boolean; tables?: string[] }
    if (!b.key || !backups.some((x) => x.key === b.key)) mockError(404, 'Not found')
    const dry = b.dryRun !== false
    if (!dry && !b.confirm) mockError(400, 'confirm=true is required when dryRun=false')
    const all: Record<string, number> = { biz_rag_kb: 3, biz_rag_document: 5, biz_rag_chunk: 42 }
    const picked = Array.isArray(b.tables) && b.tables.length > 0 ? b.tables : Object.keys(all)
    const tables: Record<string, number> = {}
    for (const name of picked) if (name in all) tables[name] = all[name]
    const res: Record<string, unknown> = {
      dryRun: dry,
      key: String(b.key),
      tables,
      unknownTables: ['biz_rag_unknown'],
      missingTables: ['biz_rag_message'],
    }
    if (!dry) res.restored = picked.length * 20
    return res
  } },
  // ---- 知识图谱（native GraphRAG）----
  { method: 'GET', url: '/ragops/graph/stats', handler: ({ query }) => {
    const kbId = String(query.kbId ?? '')
    return { kbId, entities: graphEntities.filter((x) => x.kbId === kbId).length, relations: graphRelations.filter((x) => x.kbId === kbId).length }
  } },
  { method: 'GET', url: '/ragops/graph/entities', handler: ({ query }) => {
    const kbId = String(query.kbId ?? '')
    const kw = String(query.keyword ?? '')
    return page(graphEntities.filter((x) => x.kbId === kbId && (!kw || x.name.includes(kw))), query)
  } },
  { method: 'GET', url: '/ragops/graph/relations', handler: ({ query }) => {
    const kbId = String(query.kbId ?? '')
    return page(graphRelations.filter((x) => x.kbId === kbId), query)
  } },
  { method: 'POST', url: '/ragops/graph/build', handler: ({ body }) => {
    const kbId = String((body as any)?.kbId ?? '')
    if (!knownKbIds.includes(kbId)) mockError(404, 'Not found')
    return { kbId, chunks: 8, entities: graphEntities.filter((x) => x.kbId === kbId).length, relations: graphRelations.filter((x) => x.kbId === kbId).length }
  } },

  { method: 'GET', url: '/ragops/crypto/status', handler: () => (cryptoGuomi
    ? { cipher: 'sm4', cipherLabel: 'SM4-GCM', digest: 'sm3', digestLabel: 'SM3', keySource: 'env', sm2Available: true, sm2PrivateKeySet: true, sm2PublicKey: '04b1a2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f', guomi: true }
    : { cipher: 'aes', cipherLabel: 'AES-256-GCM', digest: 'sha256', digestLabel: 'SHA-256', keySource: 'framework', sm2Available: false, sm2PrivateKeySet: false, sm2PublicKey: '', guomi: false }) },
  { method: 'POST', url: '/ragops/crypto/selftest', handler: () => ({
    sm3: { ok: true, vectorOk: true, digestHex: '66c7f0f462eeedd9d1f2d46bdc10e4e24167c4875cf2f7a2297da02b8f4ba8e0', expectHex: '66c7f0f462eeedd9d1f2d46bdc10e4e24167c4875cf2f7a2297da02b8f4ba8e0' },
    sm4: { ok: true, vectorOk: true, cipherHex: '681edf34d206965e86b3e94f536e4246', expectHex: '681edf34d206965e86b3e94f536e4246', roundTrip: true, cipherPrefix: 'sm4:v1:' },
    sm2: cryptoGuomi
      ? { ok: true, publicKey: '04b1a2...c9', signature: '3045022100...', verified: true, tamperRejected: true }
      : { ok: false, publicKey: '', signature: '', verified: false, tamperRejected: false },
    allOk: cryptoGuomi,
  }) },
])
