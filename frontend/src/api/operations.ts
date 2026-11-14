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