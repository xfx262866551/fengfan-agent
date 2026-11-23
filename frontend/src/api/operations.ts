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

// getOperationsStats loads the tenant-scoped usage/no-answer aggregate.
export function getOperationsStats(tenantId: number | string, days: number) {
  return get<OperationsStats>(`/api/v1/tenants/${tenantId}/operations/stats`, {
    params: { days },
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

export function getOpsOverview(tenantId: number | string, params: WindowParams) {
  return get<{ success: boolean; data: OpsOverview }>(
    `/api/v1/tenants/${tenantId}/operations/overview`,
    { params: windowQuery(params) },
  )
}

export function getOpsUsers(
  tenantId: number | string,
  params: WindowParams & { limit?: number; orderBy?: string; search?: string },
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
    },
  )
}

export function getOpsUserActivities(
  tenantId: number | string,
  userId: string,
  params: WindowParams & { limit?: number },
) {
  return get<{ success: boolean; data: OpsActivityRow[] }>(
    `/api/v1/tenants/${tenantId}/operations/users/${encodeURIComponent(userId)}/activities`,
    { params: { ...windowQuery(params), ...(params.limit ? { limit: params.limit } : {}) } },
  )
}

export function getOpsModels(tenantId: number | string, params: WindowParams) {
  return get<{ success: boolean; data: OpsModelRow[] }>(
    `/api/v1/tenants/${tenantId}/operations/models`,
    { params: windowQuery(params) },
  )
}

/** 微元 → 元，保留 4 位（估算值，不需要更多精度）。 */
export function microsToYuan(micros: number): string {
  return (micros / 1_000_000).toFixed(4)
}

/**
 * 生成 CSV 文本（带 UTF-8 BOM，Excel 打开不乱码）。
 *
 * 只导出计量字段；调用方负责传表头与行数据。
 */
export function buildCsv(headers: string[], rows: Array<Array<string | number>>): string {
  const escape = (v: string | number): string => {
    const s = String(v ?? '')
    // CSV 转义：含逗号/引号/换行时用双引号包裹，内部引号翻倍。
    return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [headers.map(escape).join(','), ...rows.map((row) => row.map(escape).join(','))]
  return '\uFEFF' + lines.join('\r\n')
}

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
