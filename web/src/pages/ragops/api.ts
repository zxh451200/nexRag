import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, http } from '@/framework/request/http'
import type { Page, PageQuery } from '@/framework/request/types'

export interface EvalSet {
  id: string
  name: string
  description: string
  caseCount: number
  createdAt: string
  updatedAt: string
}
export interface EvalSetForm {
  name: string
  description: string
}
export interface EvalCase {
  id: string
  setId: string
  question: string
  expected: string
  kbIds: string[]
  createdAt: string
  updatedAt: string
}
export interface EvalCaseForm {
  question: string
  expected: string
  kbIds: string[]
}
export interface EvalCaseResult {
  caseId: string
  question: string
  expected: string
  answer: string
  passed: boolean
  similarity: number
  citations: number
  error?: string
  faithfulness?: number
  contextRecall?: number
  contextPrecision?: number
  answerRelevancy?: number
}

export interface EvalRun {
  id: string
  setId: string
  status: string
  score: number
  total: number
  passed: number
  avgFaithfulness?: number
  avgContextRecall?: number
  avgContextPrecision?: number
  avgAnswerRelevancy?: number
  detail: EvalCaseResult[]
  startedAt: string | null
  finishedAt: string | null
  createdAt: string
}

export interface AlertRule {
  id: string
  name: string
  metric: string
  threshold: number
  window: string
  level: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}
export interface AlertRuleForm {
  name: string
  metric: string
  threshold: number
  window: string
  level: string
  enabled: boolean
}
export interface AlertEvent {
  id: string
  ruleId: string
  level: string
  message: string
  value: number
  status: string
  triggeredAt: string | null
  createdAt: string
}
export interface EvaluateResult {
  fired: boolean
  metric: string
  value: number
  message: string
  event?: AlertEvent
}

export interface Gap {
  id: string
  day: string
  question: string
  hits: number
  topScore: number
  cluster: string
  status: string
  createdAt: string
}
export interface GapForm {
  day: string
  question: string
  hits: number
  topScore: number
  cluster: string
  status: string
}
export interface GapAnalyzeResult {
  scanned: number
  created: number
  note?: string
}

export interface BatchJob {
  id: string
  name: string
  kbIds?: string[]
  appId?: string
  status: string
  total: number
  done: number
  resultFile: string
  error: string
  startedAt: string | null
  finishedAt: string | null
  createdAt: string
}
export interface BatchItem {
  id: string
  jobId: string
  question: string
  answer: string
  citations: unknown
  score: number
  status: string
}
export interface BatchJobDetail {
  job: BatchJob
  items: BatchItem[]
}

export interface GuardPolicy {
  id: string
  name: string
  sensitiveWords: string
  maskPii: boolean
  injection: boolean
  enabled: boolean
  createdAt: string
  updatedAt: string
}
export interface GuardPolicyForm {
  name: string
  sensitiveWords: string
  maskPii: boolean
  injection: boolean
  enabled: boolean
}
export interface GuardCheckResult {
  matched: string[]
  injection: boolean
  masked: string
  piiCount: number
  banned: boolean
}

export interface UsageRow {
  day: string
  source: string
  model: string
  requests: number
  promptTokens: number
  completionTokens: number
  totalTokens: number
}
export interface UsageSum {
  requests: number
  promptTokens: number
  completionTokens: number
  totalTokens: number
}
export interface UsageResult {
  rows: UsageRow[]
  summary: UsageSum
}

export type OpsQuery = PageQuery

const K = {
  evalSets: ['ragops', 'evalSets'] as const,
  evalRuns: ['ragops', 'evalRuns'] as const,
  alerts: ['ragops', 'alertRules'] as const,
  alertEvents: ['ragops', 'alertEvents'] as const,
  gaps: ['ragops', 'gaps'] as const,
  batch: ['ragops', 'batchJobs'] as const,
  guard: ['ragops', 'guardPolicies'] as const,
  push: ['ragops', 'pushSubscriptions'] as const,
  maintenance: ['ragops', 'maintenance'] as const,
  graph: ['ragops', 'graph'] as const,
}

// ---- 评测 ----
export function useEvalSets(query: OpsQuery) {
  return useQuery({ queryKey: [...K.evalSets, query], queryFn: () => api.get<Page<EvalSet>>('/ragops/eval-sets', query), placeholderData: keepPreviousData })
}
export function useSaveEvalSet() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: EvalSetForm }) => (id ? api.put<EvalSet>(`/ragops/eval-sets/${id}`, data) : api.post<EvalSet>('/ragops/eval-sets', data)),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.evalSets }),
  })
}
export function useDeleteEvalSets() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) => (ids.length === 1 ? api.del(`/ragops/eval-sets/${ids[0]}`) : api.del('/ragops/eval-sets', { ids: ids.join(',') })),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.evalSets }),
  })
}
export function useEvalCases(setId: string | null) {
  return useQuery({
    queryKey: [...K.evalSets, 'cases', setId],
    queryFn: () => api.get<Page<EvalCase>>(`/ragops/eval-sets/${setId}/cases`, {}),
    enabled: !!setId,
  })
}
export function useSaveEvalCase() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ setId, id, data }: { setId: string; id?: string; data: EvalCaseForm }) =>
      id ? api.put<EvalCase>(`/ragops/eval-sets/${setId}/cases/${id}`, data) : api.post<EvalCase>(`/ragops/eval-sets/${setId}/cases`, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.evalSets }),
  })
}
export function useDeleteEvalCase() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ setId, id }: { setId: string; id: string }) => api.del(`/ragops/eval-sets/${setId}/cases/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.evalSets }),
  })
}
export function useRunEval() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (setId: string) => api.post<EvalRun>(`/ragops/eval-sets/${setId}/run`),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.evalRuns }),
  })
}
export function useEvalRuns(query: OpsQuery) {
  return useQuery({ queryKey: [...K.evalRuns, query], queryFn: () => api.get<Page<EvalRun>>('/ragops/eval-runs', query), placeholderData: keepPreviousData })
}

// ---- 用量 ----
export function useUsage(range: { start?: string; end?: string }) {
  return useQuery({ queryKey: ['ragops', 'usage', range], queryFn: () => api.get<UsageResult>('/ragops/usage', range) })
}

// ---- 告警 ----
export function useAlertRules(query: OpsQuery) {
  return useQuery({ queryKey: [...K.alerts, query], queryFn: () => api.get<Page<AlertRule>>('/ragops/alert-rules', query), placeholderData: keepPreviousData })
}
export function useSaveAlertRule() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: AlertRuleForm }) => (id ? api.put<AlertRule>(`/ragops/alert-rules/${id}`, data) : api.post<AlertRule>('/ragops/alert-rules', data)),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.alerts }),
  })
}
export function useDeleteAlertRule() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragops/alert-rules/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.alerts }),
  })
}
export function useEvaluateAlert() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<EvaluateResult>(`/ragops/alert-rules/${id}/evaluate`),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.alertEvents }),
  })
}
export function useAlertEvents(query: OpsQuery) {
  return useQuery({ queryKey: [...K.alertEvents, query], queryFn: () => api.get<Page<AlertEvent>>('/ragops/alert-events', query), placeholderData: keepPreviousData })
}

// ---- 知识缺口 ----
export function useGaps(query: OpsQuery) {
  return useQuery({ queryKey: [...K.gaps, query], queryFn: () => api.get<Page<Gap>>('/ragops/gaps', query), placeholderData: keepPreviousData })
}
export function useCreateGap() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: GapForm) => api.post<Gap>('/ragops/gaps', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.gaps }),
  })
}
export function useAnalyzeGaps() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.post<GapAnalyzeResult>('/ragops/gaps/analyze'),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.gaps }),
  })
}
export function useUpdateGap() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, status }: { id: string; status: string }) => api.put<Gap>(`/ragops/gaps/${id}`, { status }),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.gaps }),
  })
}
export function useDeleteGaps() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) => api.del('/ragops/gaps', { ids: ids.join(',') }),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.gaps }),
  })
}

// ---- 批量问答 ----
export function useBatchJobs(query: OpsQuery) {
  return useQuery({ queryKey: [...K.batch, query], queryFn: () => api.get<Page<BatchJob>>('/ragops/batch-jobs', query), placeholderData: keepPreviousData })
}
export function useCreateBatchJob() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: { name: string; questions: string[]; kbIds?: string[]; appId?: string; fileName?: string; content?: string; sheet?: string; column?: string }) => api.post<BatchJob>('/ragops/batch-jobs', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.batch }),
  })
}
export function useRunBatchJob() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<BatchJobDetail>(`/ragops/batch-jobs/${id}/run`),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.batch }),
  })
}
export function useDeleteBatchJob() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragops/batch-jobs/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.batch }),
  })
}
export async function exportBatchJob(id: string): Promise<Blob> {
  const res = await http.get(`/ragops/batch-jobs/${id}/export`, { responseType: 'blob' })
  const data = res.data as unknown
  if (data instanceof Blob) return data
  return new Blob([typeof data === 'string' ? data : JSON.stringify(data)], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' })
}

// ---- 护栏 ----
export function useGuardPolicies(query: OpsQuery) {
  return useQuery({ queryKey: [...K.guard, query], queryFn: () => api.get<Page<GuardPolicy>>('/ragops/guard-policies', query), placeholderData: keepPreviousData })
}
export function useSaveGuardPolicy() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: GuardPolicyForm }) => (id ? api.put<GuardPolicy>(`/ragops/guard-policies/${id}`, data) : api.post<GuardPolicy>('/ragops/guard-policies', data)),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.guard }),
  })
}
export function useDeleteGuardPolicy() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragops/guard-policies/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.guard }),
  })
}
export function useGuardCheck() {
  return useMutation({
    mutationFn: (data: { text: string; policyId?: string }) => api.post<GuardCheckResult>('/ragops/guard/check', data),
  })
}
// ---- 主动推送订阅 ----
export interface PushSubscription {
  id: string
  appId: string
  channel: string
  name: string
  target: string
  event: string
  hasSecret: boolean
  secretMask: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}
export interface PushSubscriptionForm {
  appId: string
  channel: string
  name: string
  target: string
  event: string
  secret: string
  enabled: boolean
}
export interface PushTestResult {
  channel: string
  delivered: boolean
  status?: number
  note: string
}

export function usePushSubscriptions(query: OpsQuery) {
  return useQuery({ queryKey: [...K.push, query], queryFn: () => api.get<Page<PushSubscription>>('/ragops/push-subscriptions', query), placeholderData: keepPreviousData })
}
export function useSavePushSubscription() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id?: string; data: PushSubscriptionForm }) => (id ? api.put<PushSubscription>(`/ragops/push-subscriptions/${id}`, data) : api.post<PushSubscription>('/ragops/push-subscriptions', data)),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.push }),
  })
}
export function useDeletePushSubscription() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.del(`/ragops/push-subscriptions/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.push }),
  })
}
export function useTestPushSubscription() {
  return useMutation({
    mutationFn: (id: string) => api.post<PushTestResult>(`/ragops/push-subscriptions/${id}/test`),
  })
}

// ---- AutoRAG ----
export interface AutoRagComboMetrics {
  topK: number
  similarity: number
  rerank: boolean
  questions: number
  hitRate: number
  avgCitations: number
  avgAnswerLen: number
  avgLatencyMs: number
  lowConfRate: number
  score: number
}
export interface AutoRagRecommendation {
  topK: number
  similarity: number
  rerank: boolean
  score: number
}
export interface AutoRagReport {
  kbIds: string[]
  questions: number
  autoQuestions: boolean
  combos: number
  metrics: AutoRagComboMetrics[]
  recommend: AutoRagRecommendation
  summary: string
}
export interface AutoRagRunForm {
  kbIds: string[]
  questions?: string[]
  topKs?: number[]
  similarities?: number[]
  rerankOptions?: boolean[]
  maxCombos?: number
}
export interface AutoRagQuestion {
  question: string
  keyword: string
  sentence: string
}
export interface AutoRagQuestionsResult {
  questions: AutoRagQuestion[]
  total: number
  setId?: string
  setName?: string
  note?: string
}
export interface AutoRagQuestionsForm {
  kbIds: string[]
  count?: number
  persistAsSet?: boolean
  setName?: string
}

export function useRunAutoRag() {
  return useMutation({
    mutationFn: (data: AutoRagRunForm) => api.post<AutoRagReport>('/ragops/autorag/run', data),
  })
}
export function useGenerateAutoRagQuestions() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: AutoRagQuestionsForm) => api.post<AutoRagQuestionsResult>('/ragops/autorag/questions', data),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.evalSets }),
  })
}

// ---- 摄取自愈 ----
export interface SelfHealResult {
  skipped: boolean
  scannedDocs: number
  retriedDocs: number
  retrySucceeded: number
  retryFailed: number
  syncTriggered: number
  alertsRaised: number
}

export function useRunSelfHeal() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.post<SelfHealResult>('/ragops/self-heal/run'),
    onSuccess: () => qc.invalidateQueries({ queryKey: K.alertEvents }),
  })
}


// ---- 演示数据 ----
export interface DemoSeedStat {
  kb: number
  prompts: number
  workflows: number
  apps: number
  guards: number
  evalSets: number
  evalCases: number
}
export interface DemoSeedResult {
  created: DemoSeedStat
  skipped: DemoSeedStat
}

export function useSeedDemo() {
  return useMutation({
    mutationFn: () => api.post<DemoSeedResult>('/ragops/demo/seed'),
  })
}


// ---- 运维：状态 / 清缓存 / 重建索引 / 备份恢复 ----
export interface MaintenanceObjectStore {
  kind: string
  enabled: boolean
  writable: boolean
  localDir?: string
  bucket?: string
  endpoint?: string
}
export interface MaintenanceCache {
  driver: string
}
export interface MaintenanceMigration {
  total: number
  maxNo: number
  maxVersion: string
}
export interface MaintenanceTableCount {
  table: string
  count: number
}
export interface MaintenanceBackup {
  key: string
  name: string
  size: number
  modifiedAt: string
}
export interface MaintenanceStatus {
  objectStore: MaintenanceObjectStore
  cache: MaintenanceCache
  migration: MaintenanceMigration
  tables: MaintenanceTableCount[]
  backups: MaintenanceBackup[]
}

export interface ClearCacheResult {
  scope: string
  cleared: number
  keys: string[]
}

export interface ReindexInput {
  kbId: string
  documentIds?: string[]
}
export interface ReindexItem {
  documentId: string
  status: string
  error?: string
}
export interface ReindexResult {
  total: number
  ok: number
  failed: number
  skipped: number
  items: ReindexItem[]
}

export interface ReindexJob {
  id: string
  kbId: string
  status: 'running' | 'done' | 'failed'
  total: number
  done: number
  ok: number
  failed: number
  skipped: number
  current?: string
  error?: string
  startedAt: string
  finishedAt?: string
}

export interface BackupResult {
  key: string
  size: number
  tables: Record<string, number>
  skipped: string[]
  createdAt: string
}

export interface BackupListResult {
  items: MaintenanceBackup[]
  total: number
}

export interface RestoreInput {
  key: string
  dryRun: boolean
  confirm: boolean
  tables?: string[]
}
export interface RestoreResult {
  dryRun: boolean
  key: string
  tables: Record<string, number>
  unknownTables: string[]
  missingTables: string[]
  restored?: number
}

function invalidateMaintenance(qc: ReturnType<typeof useQueryClient>) {
  qc.invalidateQueries({ queryKey: [...K.maintenance, 'status'] })
  qc.invalidateQueries({ queryKey: [...K.maintenance, 'backups'] })
}

export function useMaintenanceStatus() {
  return useQuery({ queryKey: [...K.maintenance, 'status'], queryFn: () => api.get<MaintenanceStatus>('/ragops/maintenance/status') })
}
export function useClearCache() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (scope: string) => api.post<ClearCacheResult>('/ragops/maintenance/cache/clear', { scope }),
    onSuccess: () => invalidateMaintenance(qc),
  })
}
export function useReindex() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: ReindexInput) => api.post<ReindexResult>('/ragops/maintenance/reindex', data),
    onSuccess: () => invalidateMaintenance(qc),
  })
}

export function useStartReindexJob() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: ReindexInput) => api.post<ReindexJob>('/ragops/maintenance/reindex-jobs', data),
    onSuccess: () => invalidateMaintenance(qc),
  })
}

export function useReindexJob(id: string | null) {
  return useQuery({
    queryKey: ['ragops', 'reindex-job', id],
    queryFn: () => api.get<ReindexJob>(`/ragops/maintenance/reindex-jobs/${id}`),
    enabled: !!id,
    refetchInterval: (query) => {
      const d = query.state.data as ReindexJob | undefined
      return d && d.status === 'running' ? 1500 : false
    },
  })
}
export function useBackup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.post<BackupResult>('/ragops/maintenance/backup'),
    onSuccess: () => invalidateMaintenance(qc),
  })
}
export function useBackups() {
  return useQuery({
    queryKey: [...K.maintenance, 'backups'],
    queryFn: async () => {
      const res = await api.get<BackupListResult>('/ragops/maintenance/backups')
      return res.items ?? []
    },
  })
}
export function useRestore() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (data: RestoreInput) => api.post<RestoreResult>('/ragops/maintenance/restore', data),
    onSuccess: () => invalidateMaintenance(qc),
  })
}

// ---- 国密 / 加密 ----
export interface CryptoStatus {
  cipher: string
  cipherLabel: string
  digest: string
  digestLabel: string
  keySource: string
  sm2Available: boolean
  sm2PrivateKeySet: boolean
  sm2PublicKey: string
  guomi: boolean
}
export interface CryptoCheck {
  ok: boolean
  vectorOk: boolean
  digestHex?: string
  expectHex?: string
  cipherHex?: string
  roundTrip?: boolean
  cipherPrefix?: string
  publicKey?: string
  signature?: string
  verified?: boolean
  tamperRejected?: boolean
}
export interface CryptoSelfTestResult {
  sm3: CryptoCheck
  sm4: CryptoCheck
  sm2: CryptoCheck
  allOk: boolean
}

export function useCryptoStatus() {
  return useQuery({ queryKey: [...K.maintenance, 'crypto'], queryFn: () => api.get<CryptoStatus>('/ragops/crypto/status') })
}
export function useCryptoSelfTest() {
  return useMutation({ mutationFn: () => api.post<CryptoSelfTestResult>('/ragops/crypto/selftest') })
}

// ---- 知识图谱（native GraphRAG）----
export interface GraphStats {
  kbId: string
  entities: number
  relations: number
}
export interface GraphEntity {
  id: string
  kbId: string
  name: string
  type: string
  mentions: number
}
export interface GraphRelation {
  id: string
  kbId: string
  source: string
  target: string
  relation: string
  weight: number
}
export interface GraphBuildResult {
  kbId: string
  chunks: number
  entities: number
  relations: number
  note?: string
}

function invalidateGraph(qc: ReturnType<typeof useQueryClient>) {
  qc.invalidateQueries({ queryKey: K.graph })
}

export function useGraphStats(kbId: string) {
  return useQuery({
    queryKey: [...K.graph, 'stats', kbId],
    queryFn: () => api.get<GraphStats>('/ragops/graph/stats', { kbId }),
    enabled: !!kbId,
  })
}
export function useGraphEntities(kbId: string, query: OpsQuery) {
  return useQuery({
    queryKey: [...K.graph, 'entities', kbId, query],
    queryFn: () => api.get<Page<GraphEntity>>('/ragops/graph/entities', { kbId, ...query }),
    enabled: !!kbId,
    placeholderData: keepPreviousData,
  })
}
export function useGraphRelations(kbId: string, query: OpsQuery) {
  return useQuery({
    queryKey: [...K.graph, 'relations', kbId, query],
    queryFn: () => api.get<Page<GraphRelation>>('/ragops/graph/relations', { kbId, ...query }),
    enabled: !!kbId,
    placeholderData: keepPreviousData,
  })
}
export function useBuildGraph() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (kbId: string) => api.post<GraphBuildResult>('/ragops/graph/build', { kbId }),
    onSuccess: () => invalidateGraph(qc),
  })
}
