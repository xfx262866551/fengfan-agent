import { get } from '@/utils/request'

// OperationsStats mirrors handler.opsStatsResponse (A18 运营统计报表).
export interface OperationsStats {
  success: boolean
  period: string
  input_tokens: number
  output_tokens: number
  web_search_requests: number
  no_answer_counts: Record<string, number>
  total_no_answer: number
}

export interface OpsRequestConfig {
  headers?: Record<string, string>
}

// getOperationsStats loads the tenant-scoped usage/no-answer aggregate.
export function getOperationsStats(tenantId: number | string, days: number, config?: OpsRequestConfig) {
  return get<OperationsStats>(`/api/v1/tenants/${tenantId}/operations/stats`, {
    params: { days },
    ...(config || {}),
  })
}

// ---------------------------------------------------------------------------
// 任务149/A75：运营看板 4 视图。
//
// 权限边界在后端（service.OpsService.ResolveScope）：
//   公司管理员 = 全公司 + 任意部门下钻；部门管理员 = 自己管理的部门；
//   普通员工 = 403。前端只按返回结果渲染，不做权限判断。
//
// 隐私：以下所有响应都只有计量元数据，**不含对话正文或检索原文**。
// ---------------------------------------------------------------------------

export interface OpsOverview {
  input_tokens: number
  output_tokens: number
  cache_read_tokens: number
  image_count: number
  voice_seconds: number
  active_users: number
  estimated_cost_micros: number
  failover_count: number
  total_calls: number
  avg_duration_ms: number
}

export interface OpsUserRow {
  user_id: string
  user_name: string
  tenant_id: number
  department_name: string
  active_days: number
  calls: number
  input_tokens: number
  output_tokens: number
  cache_read_tokens: number
  image_count: number
  web_searches: number
  estimated_cost_micros: number
  reasoning_on_calls: number
  last_active_at: string
  top_scenes: string
  top_agents: string
}

export interface OpsActivityRow {
  created_at: string
  scene: string
  agent_name: string
  tools_used: string
  reasoning_effort: string
  provider: string
  model: string
  model_id: string
  pool_id: string
  failover_from_model_id: string
  input_tokens: number
  output_tokens: number
  unit_count: number
  duration_ms: number
  estimated_cost_micros: number
}

export interface OpsModelRow {
  model_id: string
  model: string
  provider: string
  model_type: string
  calls: number
  input_tokens: number
  output_tokens: number
  failover_in_calls: number
  failover_out_calls: number
  avg_duration_ms: number
  estimated_cost_micros: number
}

interface WindowParams {
  days?: number
  from?: string
  to?: string
  departmentTenantId?: number
}

function windowQuery(params: WindowParams): Record<string, string | number> {
  const q: Record<string, string | number> = {}
  if (params.from && params.to) {
    q.from = params.from
    q.to = params.to
  } else if (params.days) {
    q.days = params.days
  }
  if (params.departmentTenantId) q.department_tenant_id = params.departmentTenantId
  return q
}

export function getOpsOverview(tenantId: number | string, params: WindowParams, config?: OpsRequestConfig) {
  return get<{ success: boolean; data: OpsOverview }>(
    `/api/v1/tenants/${tenantId}/operations/overview`,
    { params: windowQuery(params), ...(config || {}) },
  )
}

export function getOpsUsers(
  tenantId: number | string,
  params: WindowParams & { limit?: number; orderBy?: string; search?: string },
  config?: OpsRequestConfig,
) {
  return get<{ success: boolean; data: OpsUserRow[] }>(
    `/api/v1/tenants/${tenantId}/operations/users`,
    {
      params: {
        ...windowQuery(params),
        ...(params.limit ? { limit: params.limit } : {}),
        ...(params.orderBy ? { order_by: params.orderBy } : {}),
        ...(params.search ? { search: params.search } : {}),
      },
      ...(config || {}),
    },
  )
}

export function getOpsUserActivities(
  tenantId: number | string,
  userId: string,
  params: WindowParams & { limit?: number },
  config?: OpsRequestConfig,
) {
  return get<{ success: boolean; data: OpsActivityRow[] }>(
    `/api/v1/tenants/${tenantId}/operations/users/${encodeURIComponent(userId)}/activities`,
    {
      params: { ...windowQuery(params), ...(params.limit ? { limit: params.limit } : {}) },
      ...(config || {}),
    },
  )
}

export function getOpsModels(tenantId: number | string, params: WindowParams, config?: OpsRequestConfig) {
  return get<{ success: boolean; data: OpsModelRow[] }>(
    `/api/v1/tenants/${tenantId}/operations/models`,
    { params: windowQuery(params), ...(config || {}) },
  )
}

export interface OpsSceneCostRow {
  scene: string
  calls: number
  total_tokens: number
  estimated_cost_micros: number
}

export interface OpsOutcomeSummary {
  doc_approved_or_published: number
  doc_in_review: number
  workflow_runs_completed: number
  workflow_runs_failed: number
  workflow_success_rate: number
  automation_runs_succeeded: number
  automation_runs_failed: number
  human_directives_completed: number
  ai_directives_completed: number
  agent_completed_turns: number
  agent_total_turns: number
  autonomous_completion_rate: number
  total_closed_tasks: number
  total_tokens: number
  total_cost_micros: number
  avg_tokens_per_closed_task: number
  avg_cost_micros_per_closed_task: number
  scene_breakdown: OpsSceneCostRow[]
}

export interface OpsReasonCount {
  reason: string
  count: number
}

export interface OpsZeroHitDocBrief {
  knowledge_id: string
  title: string
  knowledge_base_id: string
  tenant_id: number
  hit_count: number
  created_at: string
  expires_at?: string
}

export interface OpsUnansweredCluster {
  question_masked: string
  count: number
  dominant_reason: string
  last_seen_at: string
}

export interface OpsBlindSpotSummary {
  total_no_answer: number
  no_answer_by_reason: OpsReasonCount[]
  total_thumbs_down: number
  pending_thumbs_down: number
  promoted_faq_count: number
  thumbs_down_by_reason: OpsReasonCount[]
  zero_hit_doc_count: number
  zero_hit_docs: OpsZeroHitDocBrief[]
  top_unanswered_clusters: OpsUnansweredCluster[]
}

export interface OpsTraceListItem {
  trace_key: string
  source_kind: 'agent_turn' | 'workflow_run'
  tenant_id: number
  session_id?: string
  request_id?: string
  workflow_run_id?: string
  agent_id?: string
  outcome: string
  total_steps: number
  retry_count: number
  failover_count: number
  total_tokens: number
  estimated_cost_micros: number
  duration_ms: number
  created_at: string
}

export interface OpsTimelineEvent {
  kind: 'tool_step' | 'workflow_node' | 'llm_call' | 'audit_event'
  title: string
  status: string
  timestamp: string
  duration_ms?: number
  attempt?: number
  digest?: string
  node_id?: string
  node_type?: string
  workflow_run_id?: string
  scene?: string
  model?: string
  model_id?: string
  failover_from_model_id?: string
  input_tokens?: number
  output_tokens?: number
  estimated_cost_micros?: number
  error_summary?: string
}

export interface OpsTraceSummary {
  session_id?: string
  request_id?: string
  workflow_run_ids?: string[]
  total_duration_ms: number
  total_input_tokens: number
  total_output_tokens: number
  estimated_cost_micros: number
  tool_step_count: number
  workflow_node_count: number
  llm_call_count: number
  audit_event_count: number
  tool_retry_count: number
  model_failover_count: number
  bottleneck_kind?: string
  bottleneck_name?: string
  bottleneck_duration_ms: number
  failure_summary?: string
}

export interface OpsTraceTimeline {
  summary: OpsTraceSummary
  events: OpsTimelineEvent[]
}

export function getOpsOutcomes(tenantId: number | string, params: WindowParams, config?: OpsRequestConfig) {
  return get<{ success: boolean; data: OpsOutcomeSummary }>(
    `/api/v1/tenants/${tenantId}/operations/outcomes`,
    { params: windowQuery(params), ...(config || {}) },
  )
}

export function getOpsBlindSpots(tenantId: number | string, params: WindowParams, config?: OpsRequestConfig) {
  return get<{ success: boolean; data: OpsBlindSpotSummary }>(
    `/api/v1/tenants/${tenantId}/operations/blind-spots`,
    { params: windowQuery(params), ...(config || {}) },
  )
}

export function getOpsTraces(
  tenantId: number | string,
  params: WindowParams & {
    outcome?: string
    minDurationMs?: number
    hasFailover?: boolean
    sessionId?: string
    requestId?: string
    limit?: number
  },
  config?: OpsRequestConfig,
) {
  return get<{ success: boolean; data: OpsTraceListItem[] }>(
    `/api/v1/tenants/${tenantId}/operations/traces`,
    {
      params: {
        ...windowQuery(params),
        ...(params.outcome ? { outcome: params.outcome } : {}),
        ...(params.minDurationMs && params.minDurationMs > 0 ? { min_duration_ms: params.minDurationMs } : {}),
        ...(params.hasFailover ? { has_failover: 'true' } : {}),
        ...(params.sessionId ? { session_id: params.sessionId } : {}),
        ...(params.requestId ? { request_id: params.requestId } : {}),
        ...(params.limit ? { limit: params.limit } : {}),
      },
      ...(config || {}),
    },
  )
}

export function getOpsTraceTimeline(
  tenantId: number | string,
  params: { sessionId?: string; requestId?: string; workflowRunId?: string },
  config?: OpsRequestConfig,
) {
  return get<{ success: boolean; data: OpsTraceTimeline }>(
    `/api/v1/tenants/${tenantId}/operations/traces/timeline`,
    {
      params: {
        ...(params.sessionId ? { session_id: params.sessionId } : {}),
        ...(params.requestId ? { request_id: params.requestId } : {}),
        ...(params.workflowRunId ? { workflow_run_id: params.workflowRunId } : {}),
      },
      ...(config || {}),
    },
  )
}

export { buildCsv, microsToYuan } from './operationsCsv'

/** 触发浏览器下载。 */
export function downloadCsv(filename: string, csv: string): void {
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}
