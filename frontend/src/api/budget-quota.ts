import { del, get, post, put } from '@/utils/request'

export type BudgetScopeType = 'company' | 'department' | 'user'
export type BudgetOverLimitAction = 'warn_only' | 'downgrade_pool' | 'block'

export interface BudgetQuotaView {
  id: string
  root_tenant_id: number
  scope_type: BudgetScopeType
  scope_id: string
  scope_name: string
  department_tenant_id?: number
  department_name?: string
  monthly_token_limit: number
  monthly_cost_limit_micros: number
  warn_threshold_percent: number
  over_limit_action: BudgetOverLimitAction
  downgrade_pool_id?: string
  downgrade_pool_name?: string
  enabled: boolean
  used_tokens: number
  used_cost_micros: number
  usage_percent: number
  status: 'normal' | 'warning' | 'exceeded' | 'disabled'
  created_at: string
  updated_at: string
}

export interface BudgetAlertEvent {
  id: string
  quota_id: string
  root_tenant_id: number
  scope_type: BudgetScopeType
  scope_id: string
  month_key: string
  threshold: number
  used_tokens: number
  used_cost_micros: number
  limit_tokens: number
  limit_cost_micros: number
  notified_channels: string
  created_at: string
}

export interface BudgetManagePermissions {
  is_company_admin: boolean
  can_manage_company: boolean
  can_manage_department: boolean
  managed_department_ids: number[]
  root_tenant_id: number
}

export interface BudgetQuotaListResult {
  month_key: string
  items: BudgetQuotaView[]
  alerts: BudgetAlertEvent[]
  permissions: BudgetManagePermissions
}

export interface BudgetDowngradePoolOption {
  id: string
  name: string
  enabled_member_count: number
}

export interface MyBudgetQuotaItem {
  scope_type: BudgetScopeType
  scope_name: string
  monthly_token_limit: number
  monthly_cost_limit_micros: number
  used_tokens: number
  used_cost_micros: number
  usage_percent: number
  warn_threshold_percent: number
  over_limit_action: BudgetOverLimitAction
  status: 'normal' | 'warning' | 'exceeded'
}

export interface MyBudgetStatusResult {
  month_key: string
  has_quota: boolean
  personal_tokens: number
  personal_cost_micros: number
  highest_percent: number
  effective_action?: BudgetOverLimitAction
  overall_status: 'unlimited' | 'normal' | 'warning' | 'exceeded'
  quotas: MyBudgetQuotaItem[]
}

export interface BudgetQuotaCreatePayload {
  scope_type: BudgetScopeType
  scope_id?: string
  department_tenant_id?: number
  monthly_token_limit: number
  monthly_cost_limit_micros: number
  warn_threshold_percent?: number
  over_limit_action: BudgetOverLimitAction
  downgrade_pool_id?: string
  enabled?: boolean
}

export interface BudgetQuotaUpdatePayload {
  monthly_token_limit?: number
  monthly_cost_limit_micros?: number
  warn_threshold_percent?: number
  over_limit_action?: BudgetOverLimitAction
  downgrade_pool_id?: string
  enabled?: boolean
}

export interface BudgetQuotaRequestConfig {
  headers?: Record<string, string>
}

export function listBudgetQuotas(tenantId: number | string, config?: BudgetQuotaRequestConfig) {
  return get<{ success: boolean; data: BudgetQuotaListResult }>(
    `/api/v1/tenants/${tenantId}/budget-quotas`,
    config,
  )
}

export function getMyBudgetStatus(tenantId: number | string, config?: BudgetQuotaRequestConfig) {
  return get<{ success: boolean; data: MyBudgetStatusResult }>(
    `/api/v1/tenants/${tenantId}/budget-quotas/my`,
    config,
  )
}

export function listBudgetDowngradePools(tenantId: number | string, config?: BudgetQuotaRequestConfig) {
  return get<{ success: boolean; data: BudgetDowngradePoolOption[] }>(
    `/api/v1/tenants/${tenantId}/budget-quotas/downgrade-pools`,
    config,
  )
}

export function createBudgetQuota(
  tenantId: number | string,
  payload: BudgetQuotaCreatePayload,
  config?: BudgetQuotaRequestConfig,
) {
  return post<{ success: boolean; data: BudgetQuotaView }>(
    `/api/v1/tenants/${tenantId}/budget-quotas`,
    payload,
    config,
  )
}

export function updateBudgetQuota(
  tenantId: number | string,
  quotaId: string,
  payload: BudgetQuotaUpdatePayload,
  config?: BudgetQuotaRequestConfig,
) {
  return put<{ success: boolean; data: BudgetQuotaView }>(
    `/api/v1/tenants/${tenantId}/budget-quotas/${quotaId}`,
    payload,
    config,
  )
}

export function deleteBudgetQuota(
  tenantId: number | string,
  quotaId: string,
  config?: BudgetQuotaRequestConfig,
) {
  return del<{ success: boolean }>(`/api/v1/tenants/${tenantId}/budget-quotas/${quotaId}`, undefined, config)
}

export {
  microsToYuanText,
  yuanToMicros,
  tokensToDisplay,
  calcUsagePercent,
} from './budgetQuotaFormat'
