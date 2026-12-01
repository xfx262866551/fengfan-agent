import { get, post } from '@/utils/request'

// 任务182/183/A93·A94：数字员工办公室与上级指令的前端 API。
//
// 形状严格对齐 internal/types/office_collaboration.go 与 supervisor_directive.go。
// 两个红线在这里同样成立：
//   1. **隐私**：本文件只声明白名单字段，没有 prompt/answer/content/个人库名
//      这类字段可填——类型层面就不给越界留口子；
//   2. **不可篡改**：指令只有 create/read/reply/complete 四个写操作，
//      没有 update/delete 的函数（后端也没有对应路由）。

/** 7 种标准工作态（与后端 OfficePresenceStatus 一致）。 */
export type OfficePresenceStatus =
  | 'idle'
  | 'searching_kb'
  | 'drafting'
  | 'querying_data'
  | 'generating_image'
  | 'waiting_approval'
  | 'error'

/** 员工实时态势（白名单 DTO）。 */
export interface OfficePresenceItem {
  user_id: string
  user_name: string
  dept_tenant_id: number
  dept_name: string
  status: OfficePresenceStatus
  screen_badge: string
  topic_label: string
  pending_directive_count: number
  avatar_variant?: string
  since: string
  updated_at: string
}

/** 可下钻部门项。 */
export interface OfficeDepartmentRef {
  tenant_id: number
  name: string
  total_members: number
  working_count: number
}

/** /office/presence 响应（白名单）。 */
export interface OfficePresenceSnapshot {
  company_tenant_id: number
  scope_tenant_id: number
  scope: 'company' | 'department' | 'self' | string
  generated_at: string
  total_members: number
  working_members: number
  items: OfficePresenceItem[] | null
  departments?: OfficeDepartmentRef[] | null
}

/** 推进时间轴事件（白名单）。 */
export interface OfficeTimelineEvent {
  id: string
  kind: string
  label: string
  topic_label: string
  outcome: string
  at: string
}

/** 今日/近 7 日产出计数。 */
export interface OfficeTimelineCounters {
  today_events: number
  week_events: number
  today_searches: number
  today_drafts: number
  today_queries: number
  today_images: number
  today_approvals: number
  week_searches: number
  week_drafts: number
  week_queries: number
  week_images: number
  week_approvals: number
}

/** /office/members/:user_id/timeline 响应（白名单）。 */
export interface OfficeMemberTimeline {
  user_id: string
  user_name: string
  dept_tenant_id: number
  dept_name: string
  current?: OfficePresenceItem | null
  counters: OfficeTimelineCounters
  events: OfficeTimelineEvent[] | null
  generated_at: string
}

/** 指令类型（4 值）。 */
export type DirectiveType = 'instruct' | 'urge' | 'assign' | 'feedback'

/** 指令状态（5 态，只向前推进）。 */
export type DirectiveStatus = 'sent' | 'delivered' | 'read' | 'replied' | 'completed'

/** 一条上级指令。 */
export interface SupervisorDirective {
  id: string
  company_tenant_id: number
  sender_user_id: string
  sender_role: string
  target_user_id: string
  target_dept_tenant_id: number
  directive_type: DirectiveType
  title: string
  content: string
  related_entity_type?: string
  related_entity_id?: string
  batch_id?: string
  status: DirectiveStatus
  reply_summary?: string
  sent_at: string
  delivered_at?: string | null
  read_at?: string | null
  replied_at?: string | null
  completed_at?: string | null
  created_at: string
  updated_at: string
}

/** 只追加的指令事件流水。 */
export interface DirectiveEvent {
  id: string
  directive_id: string
  actor_user_id: string
  event_type: string
  channel: string
  note?: string
  created_at: string
}

/** 发令入参。 */
export interface DirectiveCreateInput {
  target_user_id?: string
  target_dept_tenant_id?: number
  broadcast?: boolean
  directive_type: DirectiveType
  title: string
  content: string
  related_entity_type?: string
  related_entity_id?: string
}

/** 台账检索条件（与后端 DirectiveListQuery 的 query 参数一一对应）。 */
export interface DirectiveListQuery {
  target_user_id?: string
  sender_user_id?: string
  target_dept_tenant_id?: number
  status?: DirectiveStatus | ''
  directive_type?: DirectiveType | ''
  since?: string
  until?: string
  limit?: number
  offset?: number
}

const enc = encodeURIComponent

function officeBase(tenantId: number | string) {
  return `/api/v1/tenants/${enc(String(tenantId))}/office`
}

function directiveBase(tenantId: number | string) {
  return `/api/v1/tenants/${enc(String(tenantId))}/directives`
}

/** 拼 query 串：空值一律不发送（后端把缺省视为「不限」）。 */
function toQuery(query: Record<string, unknown> | undefined): string {
  if (!query) return ''
  const parts: string[] = []
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === '') continue
    parts.push(`${enc(key)}=${enc(String(value))}`)
  }
  return parts.length ? `?${parts.join('&')}` : ''
}

/** 拉取实时态势快照；deptTenantId 为 0/undefined 表示按调用者身份裁剪。 */
export function getOfficePresence(tenantId: number | string, deptTenantId?: number) {
  const url = `${officeBase(tenantId)}/presence${toQuery({ dept_tenant_id: deptTenantId || '' })}`
  return get<{ success: boolean; data: OfficePresenceSnapshot }>(url)
}

/** 拉取某员工的近 7 日脱敏推进时间轴。 */
export function getOfficeMemberTimeline(
  tenantId: number | string,
  userId: string,
  deptTenantId?: number,
) {
  const url = `${officeBase(tenantId)}/members/${enc(userId)}/timeline${toQuery({
    dept_tenant_id: deptTenantId || '',
  })}`
  return get<{ success: boolean; data: OfficeMemberTimeline }>(url)
}

/**
 * SSE 订阅地址。
 *
 * 这里返回**相对路径**而不是绝对 URL：EventSource 直接用它即可走同源
 * Cookie/网关代理，和生产部署里 /api 反代一致。token 由调用方以
 * query 参数追加（EventSource 无法自定义 header）。
 */
export function officeStreamPath(tenantId: number | string) {
  return `${officeBase(tenantId)}/stream`
}

/** 下发上级指令（单发或本部门群发）。 */
export function createDirective(tenantId: number | string, input: DirectiveCreateInput) {
  return post<{ success: boolean; data: SupervisorDirective[] }>(
    directiveBase(tenantId),
    input,
  )
}

/** 台账检索（按调用者角色裁剪）。 */
export function listDirectives(tenantId: number | string, query?: DirectiveListQuery) {
  const url = `${directiveBase(tenantId)}${toQuery(query as Record<string, unknown>)}`
  return get<{ success: boolean; data: { items: SupervisorDirective[] | null; total: number } }>(url)
}

/** 我的待办指令（仅收件人本人）。 */
export function getDirectiveInbox(tenantId: number | string, limit = 50) {
  const url = `${directiveBase(tenantId)}/inbox${toQuery({ limit })}`
  return get<{ success: boolean; data: { items: SupervisorDirective[] | null; pending_count: number } }>(url)
}

/** 标记已读（仅收件人）。 */
export function markDirectiveRead(tenantId: number | string, directiveId: string) {
  return post<{ success: boolean; data: SupervisorDirective }>(
    `${directiveBase(tenantId)}/${enc(directiveId)}/read`,
    {},
  )
}

/** 回复进展（仅收件人）。 */
export function replyDirective(tenantId: number | string, directiveId: string, summary: string) {
  return post<{ success: boolean; data: SupervisorDirective }>(
    `${directiveBase(tenantId)}/${enc(directiveId)}/reply`,
    { summary },
  )
}

/** 完结指令（仅发令人）。 */
export function completeDirective(tenantId: number | string, directiveId: string) {
  return post<{ success: boolean; data: SupervisorDirective }>(
    `${directiveBase(tenantId)}/${enc(directiveId)}/complete`,
    {},
  )
}

/** 指令完整状态流水（只追加事件）。 */
export function listDirectiveEvents(tenantId: number | string, directiveId: string) {
  return get<{ success: boolean; data: DirectiveEvent[] | null }>(
    `${directiveBase(tenantId)}/${enc(directiveId)}/events`,
  )
}

/**
 * 追溯台账导出地址（CSV / JSONL）。
 *
 * 导出是浏览器直下（Content-Disposition: attachment），所以这里只拼 URL，
 * 由调用方用 <a download> 触发，避免把整份台账塞进内存再拼 Blob。
 * CSV 的公式注入中和在服务层完成，前端不做二次加工。
 */
export function directiveExportUrl(
  tenantId: number | string,
  format: 'csv' | 'jsonl',
  query?: DirectiveListQuery,
) {
  const qs = toQuery({ ...(query as Record<string, unknown>), format })
  return `${directiveBase(tenantId)}/export${qs}`
}
