import { get, post, patch, del } from '@/utils/request'

/**
 * 任务148/A74：容灾模型池管理接口。
 *
 * 后端全部要求公司管理员（Owner 档）——池决定「谁来回答」，属公司级基础设施，
 * 部门管理员与普通员工看不到入口，直调会 403。
 *
 * 注意：健康状态里的 MemberID 是 models.id，不是 "pool:<id>"。
 * `pool:<id>` 只是路由标记，永远不出现在计量里。
 */

export type ModelPoolType =
  | 'KnowledgeQA'
  | 'Embedding'
  | 'Rerank'
  | 'VLLM'
  | 'ASR'
  | 'ImageGen'

export interface ModelPool {
  id: string
  tenant_id: number
  name: string
  model_type: ModelPoolType
  is_default: boolean
  default_for?: string
  strategy: string
  failure_threshold: number
  cooldown_seconds: number
  enabled: boolean
  created_at?: string
  updated_at?: string
}

export interface ModelPoolMember {
  id: string
  pool_id: string
  model_id: string
  priority: number
  weight: number
  enabled: boolean
}

/** 一个成员的实时健康态（绿 = 健康，红 = 冷却中）。 */
export interface ModelPoolMemberHealth {
  model_id: string
  priority: number
  weight: number
  enabled: boolean
  /** 是否为真实成员 id（恒等于 models.id，便于前端断言没有 pool:<id>）。 */
  Cooling: boolean
  Until?: string
  ConsecutiveFailures: number
  LastError?: string
}

export interface ModelPoolRequestConfig {
  headers?: Record<string, string>
}

export function listModelPools(modelType?: ModelPoolType, config?: ModelPoolRequestConfig) {
  const q = modelType ? `?model_type=${encodeURIComponent(modelType)}` : ''
  return get<{ success: boolean; data: ModelPool[] }>(`/api/v1/model-pools${q}`, config)
}

export function createModelPool(
  payload: {
    name: string
    model_type: ModelPoolType
    is_default?: boolean
    default_for?: string
    strategy?: string
    failure_threshold?: number
    cooldown_seconds?: number
  },
  config?: ModelPoolRequestConfig,
) {
  return post<{ success: boolean; data: ModelPool }>('/api/v1/model-pools', payload, config)
}

export function deleteModelPool(id: string, config?: ModelPoolRequestConfig) {
  return del<{ success: boolean }>(`/api/v1/model-pools/${id}`, undefined, config)
}

export function updateModelPool(
  id: string,
  payload: {
    name?: string
    is_default?: boolean
    default_for?: string
    strategy?: string
    enabled?: boolean
    failure_threshold?: number
    cooldown_seconds?: number
  },
  config?: ModelPoolRequestConfig,
) {
  return patch<{ success: boolean; data: ModelPool }>(`/api/v1/model-pools/${id}`, payload, config)
}

export function updatePoolMember(
  poolId: string,
  memberId: string,
  payload: { priority?: number; weight?: number; enabled?: boolean },
  config?: ModelPoolRequestConfig,
) {
  return patch<{ success: boolean; data: ModelPoolMember }>(
    `/api/v1/model-pools/${poolId}/members/${memberId}`,
    payload,
    config,
  )
}

export function listPoolMembers(poolId: string, config?: ModelPoolRequestConfig) {
  return get<{ success: boolean; data: ModelPoolMember[] }>(`/api/v1/model-pools/${poolId}/members`, config)
}

/** 加入成员。Embedding 池的「同款同维」由后端强校验，不一致返回 400。 */
export function addPoolMember(
  poolId: string,
  payload: { model_id: string; priority?: number; weight?: number },
  config?: ModelPoolRequestConfig,
) {
  return post<{ success: boolean; data: ModelPoolMember }>(
    `/api/v1/model-pools/${poolId}/members`,
    payload,
    config,
  )
}

export function removePoolMember(poolId: string, memberId: string, config?: ModelPoolRequestConfig) {
  return del<{ success: boolean }>(`/api/v1/model-pools/${poolId}/members/${memberId}`, undefined, config)
}

export function getPoolHealth(poolId: string, config?: ModelPoolRequestConfig) {
  return get<{ success: boolean; data: ModelPoolMemberHealth[] }>(
    `/api/v1/model-pools/${poolId}/health`,
    config,
  )
}

/** 手动解除冷却（管理端绿/黄/红徽标旁的一键操作）。 */
export function clearPoolMemberCooldown(poolId: string, modelId: string, config?: ModelPoolRequestConfig) {
  return post<{ success: boolean }>(
    `/api/v1/model-pools/${poolId}/members/${modelId}/clear-cooldown`,
    {},
    config,
  )
}
