import { get, post } from '@/utils/request'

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
): Promise<{ run: EvalRun; cases: EvalCaseResult[] }> {
  const resp: any = await get(`/api/v1/eval/runs/${runId}`)
  return resp?.data ?? { run: null, cases: [] }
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
