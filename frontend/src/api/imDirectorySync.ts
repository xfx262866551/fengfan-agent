/**
 * 任务189/A100：三端 IM 组织同步管理面 API。
 *
 * 两个端点（公司管理员专属）：
 *   GET  /api/v1/tenants/:id/im-sync/status
 *   POST /api/v1/tenants/:id/im-sync/:provider/trigger
 *
 * 纪律：
 *  - 响应里**永远不含凭据**（后端只返回 configured 布尔）；
 *  - 409 表示同渠道已有同步在跑（前端应提示"进行中"而不是重试）。
 */
import { get, post } from '@/utils/request'

/** 三端渠道标识（与后端一致）。 */
export type IMDirectoryProvider = 'dingtalk' | 'feishu' | 'wecom'

/** 单渠道状态。 */
export interface IMDirectorySyncProviderStatus {
  provider: IMDirectoryProvider | string
  /** 凭据是否齐全（只报布尔，不报值）。 */
  configured: boolean
  /** 最近一次同步时间（RFC3339；从未同步时缺省）。 */
  last_sync_at?: string
  /** 最近一次失败摘要（成功时缺省）。 */
  last_error?: string
  /** 统计摘要（部门/成员/岗位/离职数）。 */
  summary?: Record<string, number>
}

export interface IMDirectorySyncStatusResponse {
  success: boolean
  providers?: IMDirectorySyncProviderStatus[]
  message?: string
}

/** 手动触发的结果摘要。 */
export interface IMDirectorySyncTriggerResult {
  provider: string
  tenants_created: number
  tenants_updated: number
  tenants_deactivated: number
  users_created: number
  members_added: number
  members_removed: number
  members_updated: number
  profiles_updated: number
  renamed_tenants: number
  offboarded: number
  warnings: number
}

export interface IMDirectorySyncTriggerResponse {
  success: boolean
  provider?: string
  result?: IMDirectorySyncTriggerResult
  message?: string
  /** 409 时后端会带这个标记，便于前端区分"进行中"与"失败"。 */
  status?: number
}

/** 取三端同步状态。失败返回空列表（UI 隐藏状态条而不是报错）。 */
export async function getIMDirectorySyncStatus(
  tenantId: number | string,
): Promise<IMDirectorySyncStatusResponse> {
  try {
    const response = await get(`/api/v1/tenants/${tenantId}/im-sync/status`)
    return response as unknown as IMDirectorySyncStatusResponse
  } catch (error: any) {
    return { success: false, message: error?.message || '' }
  }
}

/**
 * 触发一次同步。
 *
 * 返回值里带 `status` 便于调用方区分：
 *  - 409 → 已有同步在跑（提示"进行中"，不重试）；
 *  - 400 → 该渠道未配置（提示"未启用"）；
 *  - 其它 → 失败。
 */
export async function triggerIMDirectorySync(
  tenantId: number | string,
  provider: IMDirectoryProvider,
): Promise<IMDirectorySyncTriggerResponse> {
  try {
    const response = await post(
      `/api/v1/tenants/${tenantId}/im-sync/${encodeURIComponent(provider)}/trigger`,
    )
    return response as unknown as IMDirectorySyncTriggerResponse
  } catch (error: any) {
    const status = Number(error?.response?.status || error?.status || 0)
    return {
      success: false,
      status,
      message: error?.message || '',
    }
  }
}
