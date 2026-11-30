import { get, post, put, patch, del } from '@/utils/request'

// 任务176/A87：企业实体别名归一词表。
//
// 作用域由请求显式给出：company / department 走 scope_tenant_id，kb 走 kb_id。
// 写权限完全由服务端判定（层级写门），前端不做任何"看起来能不能改"的猜测——
// 越权一律由服务端返回 403，前端只负责把它展示出来。

export type EntityAliasScope = 'company' | 'department' | 'kb'

export interface EntityAlias {
  id: string
  scope_type: EntityAliasScope
  scope_tenant_id: number
  kb_id: string
  canonical_name: string
  alias_name: string
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface EntityAliasWrite {
  scope_type: EntityAliasScope
  scope_tenant_id?: number
  kb_id?: string
  canonical_name: string
  alias_name: string
  enabled?: boolean
}

// 后端统一包一层 { success, data }；失败走 HTTP 状态码，由 request 层 reject。
export interface EntityAliasEnvelope<T> {
  success?: boolean
  message?: string
  data: T
}

export interface EntityAliasScopeQuery {
  scopeType: EntityAliasScope
  scopeTenantId: number
  kbId?: string
}

function scopeQueryString(q: EntityAliasScopeQuery): string {
  const params = new URLSearchParams({
    scope_type: q.scopeType,
    scope_tenant_id: String(q.scopeTenantId),
  })
  if (q.kbId) params.set('kb_id', q.kbId)
  return params.toString()
}

// 按作用域列出词表（含已停用）。
export function listEntityAliases(q: EntityAliasScopeQuery) {
  return get<EntityAliasEnvelope<EntityAlias[]>>(`/api/v1/entity-aliases?${scopeQueryString(q)}`)
}

export function createEntityAlias(data: EntityAliasWrite) {
  return post<EntityAliasEnvelope<EntityAlias>>('/api/v1/entity-aliases', data)
}

export function updateEntityAlias(id: string, data: EntityAliasWrite) {
  return put<EntityAliasEnvelope<EntityAlias>>(`/api/v1/entity-aliases/${encodeURIComponent(id)}`, data)
}

// 只切启停，不动文本。
export function setEntityAliasEnabled(q: EntityAliasScopeQuery, id: string, enabled: boolean) {
  return patch<EntityAliasEnvelope<EntityAlias>>(
    `/api/v1/entity-aliases/${encodeURIComponent(id)}?${scopeQueryString(q)}`,
    { enabled },
  )
}

export function deleteEntityAlias(q: EntityAliasScopeQuery, id: string) {
  return del<EntityAliasEnvelope<null>>(
    `/api/v1/entity-aliases/${encodeURIComponent(id)}?${scopeQueryString(q)}`,
  )
}
