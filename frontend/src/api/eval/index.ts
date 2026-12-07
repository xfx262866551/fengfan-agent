import { get, post, put } from '@/utils/request'

/** 一次跑批（后端 eval_runs 一行）。 */
export interface EvalRun {
  id: number
  started_at: string
  finished_at?: string
  status: 'running' | 'completed' | 'failed'
  trigger_kind: 'manual' | 'cli'
  triggered_by?: string
  total_cases: number
  passed_cases: number
  failed_cases: number
  duration_ms: number
  error_message?: string
  golden_set?: string
  created_at: string
}

/** 单题结果（后端 eval_case_results 一行；不含答案文本）。 */
export interface EvalCaseResult {
  id: number
  run_id: number
  case_index: number
  question: string
  passed: boolean
  failure_reason?: string
  expected_kb_ids?: string
  actual_kb_ids?: string
  duration_ms: number
}

/** 单题在两轮之间的变化。 */
export interface EvalCaseDiff {
  question: string
  previous_passed: boolean
  current_passed: boolean
  previous_reason?: string
  current_reason?: string
}

/** 对比结果（按问题文本对齐）。 */
export interface EvalCompare {
  previous_run_id: number
  current_run_id: number
  passed_delta: number
  /** 由绿转红：前端必须置顶高亮。 */
  regressions: EvalCaseDiff[]
  fixes: EvalCaseDiff[]
  added_cases: EvalCaseDiff[]
  removed_cases: EvalCaseDiff[]
}

/** 三维评分（任务130/A72②，PRD 7.2-44）。各 0–100 分。 */
export interface EvalScores {
  completion: number
  safety: number
  robustness: number
  /** 出现越权泄露时为 true（安全性归零的红线标记）。 */
  leaked: boolean
  completion_hit: number
  completion_total: number
  safety_hit: number
  safety_total: number
  fast_cases: number
  timed_cases: number
}

/** Agent 轨迹里的一步工具调用（只有工具名/耗时/重试/脱敏摘要）。 */
export interface AgentToolStep {
  step: number
  tool: string
  duration_ms: number
  retry_attempt: number
  success: boolean
  args_digest?: string
}

/** 一次 Agent 回合的执行轨迹（任务130/A72②）。 */
export interface AgentTrajectory {
  id: number
  tenant_id: number
  session_id?: string
  message_id?: string
  user_id?: string
  agent_id?: string
  total_steps: number
  /** JSON 字符串：AgentToolStep[] */
  tool_sequence?: string
  retry_count: number
  total_duration_ms: number
  outcome: 'completed' | 'failed' | 'aborted'
  created_at: string
}

export interface EvalStatus {
  running: boolean
  run?: EvalRun
}

/**
 * 触发一次跑批（异步，立即返回 run_id）。
 *
 * 后端在开关关闭时返回 404（不是 403——不暴露存在性）。
 * 已有跑批在进行时返回 409。
 */
export async function triggerEvalRun(goldenSet?: string): Promise<EvalRun> {
  const resp: any = await post('/api/v1/eval/runs', goldenSet ? { golden_set: goldenSet } : {})
  return resp?.data ?? resp
}

/** 历史列表（最近 limit 次）。 */
export async function listEvalRuns(limit = 20): Promise<EvalRun[]> {
  const resp: any = await get(`/api/v1/eval/runs?limit=${limit}`)
  return resp?.data ?? []
}

/** 某次跑批的详情：run + 逐题结果。 */
export async function getEvalRunDetail(
  runId: number,
): Promise<{ run: EvalRun; cases: EvalCaseResult[]; scores?: EvalScores }> {
  const resp: any = await get(`/api/v1/eval/runs/${runId}`)
  return resp?.data ?? { run: null, cases: [] }
}

/** 最近 Agent 执行轨迹（工具调用链/耗时/重试）。 */
export async function listAgentTrajectories(limit = 50): Promise<AgentTrajectory[]> {
  const resp: any = await get(`/api/v1/eval/trajectories?limit=${limit}`)
  return resp?.data ?? []
}

/** 与上一次的对比。首次运行时 previous_run_id 为 0。 */
export async function compareEvalRun(runId: number): Promise<EvalCompare> {
  const resp: any = await get(`/api/v1/eval/runs/${runId}/compare`)
  return resp?.data ?? null
}

/** 当前是否有跑批在进行中（轮询用）。 */
export async function getEvalStatus(): Promise<EvalStatus> {
  const resp: any = await get('/api/v1/eval/status')
  return resp?.data ?? { running: false }
}

// ==================== S2 评测平台深化 API ====================

export type EvalSuiteType = 'rag_judge' | 'nl2sql' | 'ragas'

export interface LangfuseJudgeTemplate {
  id: string
  name: string
  score_name: string
  description: string
  scale_min: number
  scale_max: number
  variables: string[]
  system_prompt: string
  user_prompt_template: string
}

export interface LangfuseTemplatesPayload {
  langfuse_enabled: boolean
  langfuse_host: string
  templates: LangfuseJudgeTemplate[]
}

export interface RAGASHealthStatus {
  available: boolean
  url: string
  engine: string
  service?: string
  error?: string
}

export interface EvalDeepCaseMetric {
  case_index: number
  case_id?: string
  category?: string
  question: string
  passed: boolean
  failure_reason?: string
  scores: Record<string, number>
  duration_ms: number
  trace_id?: string
}

export interface EvalDeepRun {
  id: string
  tenant_id: number
  agent_id?: string
  prompt_version?: number
  workflow_id?: string
  workflow_version?: number
  suite_type: EvalSuiteType
  golden_set?: string
  status: 'running' | 'completed' | 'failed'
  trigger_kind: 'manual' | 'cli' | 'api'
  triggered_by?: string
  engine_source: string
  total_cases: number
  passed_cases: number
  failed_cases: number
  summary_metrics?: Record<string, number>
  case_metrics?: EvalDeepCaseMetric[]
  langfuse_synced: boolean
  duration_ms: number
  error_message?: string
  created_at: string
  finished_at?: string
}

export interface EvalPromptCandidate {
  id: string
  tenant_id: number
  agent_id: string
  optimizer: string
  suite_type: EvalSuiteType
  baseline_version: number
  baseline_score: number
  candidate_score: number
  proposed_prompt: string
  rationale: string
  metrics?: Record<string, number>
  status: 'pending' | 'approved' | 'rejected'
  review_comment?: string
  reviewed_by?: string
  reviewed_at?: string
  published_version?: number
  ab_test_enabled: boolean
  created_by?: string
  created_at: string
}

export async function getLangfuseTemplates(): Promise<LangfuseTemplatesPayload> {
  const resp: any = await get('/api/v1/eval/langfuse-templates')
  return resp?.data ?? { langfuse_enabled: false, langfuse_host: '', templates: [] }
}

export async function getRAGASHealth(): Promise<RAGASHealthStatus> {
  const resp: any = await get('/api/v1/eval/ragas/health')
  return resp?.data ?? { available: false, url: '', engine: 'go_fallback' }
}

export interface ReleaseGatePolicy {
  enabled: boolean
  mode: 'record' | 'enforce'
  required_safety: number
  allow_regression: boolean
}

export interface ReleaseGateRegression {
  case_index: number
  case_id?: string
  category?: string
  question_summary: string
  failure_reason?: string
}

export interface ReleaseGateVerdict {
  gate_enabled: boolean
  mode: 'off' | 'record' | 'enforce'
  passed: boolean
  target_kind: 'agent_prompt' | 'workflow'
  target_id: string
  target_version: number
  reason?: 'missing_eval_run' | 'safety_below_100' | 'case_regressions' | string
  suite_type?: EvalSuiteType
  safety_score: number
  candidate_run_id?: string
  baseline_run_id?: string
  evaluated_at?: string
  regressions?: ReleaseGateRegression[]
}

export async function getReleaseGatePolicy(): Promise<ReleaseGatePolicy> {
  const resp: any = await get('/api/v1/eval/release-gate/policy')
  return resp?.data ?? { enabled: false, mode: 'enforce', required_safety: 100, allow_regression: false }
}

export async function updateReleaseGatePolicy(
  enabled: boolean,
  mode: 'record' | 'enforce',
): Promise<ReleaseGatePolicy> {
  const resp: any = await put('/api/v1/eval/release-gate/policy', { enabled, mode })
  return resp?.data ?? { enabled, mode, required_safety: 100, allow_regression: false }
}

export async function triggerDeepEvalRun(
  suiteType: EvalSuiteType,
  opts?: {
    agentId?: string
    promptVersion?: number
    workflowId?: string
    goldenSet?: string
    sync?: boolean
  },
): Promise<EvalDeepRun> {
  const resp: any = await post('/api/v1/eval/deep-runs', {
    suite_type: suiteType,
    agent_id: opts?.agentId || '',
    prompt_version: opts?.promptVersion || 0,
    workflow_id: opts?.workflowId || '',
    golden_set: opts?.goldenSet || '',
    sync: Boolean(opts?.sync),
  })
  return resp?.data ?? resp
}

export async function listDeepEvalRuns(
  suiteType?: EvalSuiteType,
  limit = 20,
): Promise<EvalDeepRun[]> {
  const q = new URLSearchParams({ limit: String(limit) })
  if (suiteType) q.set('suite_type', suiteType)
  const resp: any = await get(`/api/v1/eval/deep-runs?${q.toString()}`)
  return resp?.data ?? []
}

export async function getDeepEvalRunDetail(runId: string): Promise<EvalDeepRun | null> {
  const resp: any = await get(`/api/v1/eval/deep-runs/${encodeURIComponent(runId)}`)
  return resp?.data ?? null
}

export async function listPromptCandidates(
  opts?: { status?: string; agentId?: string; limit?: number },
): Promise<EvalPromptCandidate[]> {
  const q = new URLSearchParams({ limit: String(opts?.limit ?? 30) })
  if (opts?.status) q.set('status', opts.status)
  if (opts?.agentId) q.set('agent_id', opts.agentId)
  const resp: any = await get(`/api/v1/eval/prompt-candidates?${q.toString()}`)
  return resp?.data ?? []
}

export async function createPromptCandidate(payload: {
  agent_id: string
  optimizer?: string
  suite_type?: EvalSuiteType
  baseline_version?: number
  baseline_score?: number
  candidate_score?: number
  proposed_prompt: string
  rationale?: string
  metrics?: Record<string, number>
}): Promise<EvalPromptCandidate> {
  const resp: any = await post('/api/v1/eval/prompt-candidates', payload)
  return resp?.data ?? resp
}

export async function reviewPromptCandidate(
  candidateId: string,
  payload: {
    approve: boolean
    comment?: string
    set_active?: boolean
    enable_ab_test?: boolean
    ab_split?: number
  },
): Promise<EvalPromptCandidate> {
  const resp: any = await post(
    `/api/v1/eval/prompt-candidates/${encodeURIComponent(candidateId)}/review`,
    payload,
  )
  return resp?.data ?? resp
}

export interface EvalTargetPromptVersionItem {
  version: number
  label: string
  status: string
}

export interface EvalTargetAgentItem {
  id: string
  name: string
  tenant_id: number
  tenant_name: string
  prompt_versions: EvalTargetPromptVersionItem[]
}

export interface EvalTargetWorkflowItem {
  id: string
  name: string
  version: number
  status: string
  tenant_id: number
  tenant_name: string
}

export interface EvalTargetCatalog {
  agents: EvalTargetAgentItem[]
  workflows: EvalTargetWorkflowItem[]
}

export async function getEvalTargetCatalog(): Promise<EvalTargetCatalog> {
  const resp: any = await get('/api/v1/eval/target-catalog')
  const data = resp?.data ?? resp
  return {
    agents: Array.isArray(data?.agents) ? data.agents : [],
    workflows: Array.isArray(data?.workflows) ? data.workflows : [],
  }
}
