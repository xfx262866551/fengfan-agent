import { get, post, put, refreshAccessTokenShared } from '@/utils/request'
import { getApiBaseUrl } from '@/utils/api-base'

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
  seat_kind?: 'human' | 'ai_agent' | 'ai_automation'
  ai_entity_id?: string
  job_title?: string
  job_category?: string
  seat_index?: number
  online_state?: 'working' | 'idle' | 'offline'
  focus_mode?: boolean
  progress_pct?: number
  latest_output_summary?: string
  since: string
  updated_at: string
}

/** 公司品牌与部门空间只读白名单（阶段 7）。 */
export interface OfficeCompanyBrand {
  name: string
  logo_url?: string
  slogan?: string
  accent_color?: string
  theme_preset?: string
}

export interface OfficeZoneRef {
  tenant_id: number
  name: string
  floor_no: number
  sort_order: number
  zone_color?: string
  zone_style?: string
  capacity?: number
  description?: string
  is_hq: boolean
  total_members: number
  working_members: number
  ai_seat_count: number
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
  /**
   * 本次视图范围（任务190/A101 新增两档）：
   *  - company / department：管理员视图；
   *  - department_peer：普通员工的本部门同僚 + 共享 AI 工位白名单态势；
   *  - unassigned：无部门 / 部门停用 → 隔离态，items 为空。
   */
  scope:
    | 'company'
    | 'department'
    | 'department_peer'
    | 'unassigned'
    | 'self'
    | string
  generated_at: string
  event_seq?: number
  total_members: number
  working_members: number
  items: OfficePresenceItem[] | null
  departments?: OfficeDepartmentRef[] | null
  org_version?: number
  company_brand?: OfficeCompanyBrand | null
  zones?: OfficeZoneRef[] | null
}

/** SSE 的 presence 帧携带当前部门裁剪后的完整快照字段。 */
export interface OfficePresenceFrame {
  type?: string
  event_kind?: string
  items?: OfficePresenceItem[] | null
  departments?: OfficeDepartmentRef[] | null
  zones?: OfficeZoneRef[] | null
  org_version?: number
  company_brand?: OfficeCompanyBrand | null
  total_members?: number
  working_members?: number
  scope?: string
  scope_tenant_id?: number
  generated_at?: string
  event_seq?: number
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

/** AI 工位活动类型（任务187/A98，白名单枚举）。 */
export type OfficeAIActivityKind = 'agent_chat' | 'agent_running' | 'automation_run'

/** AI 工位活动结果（白名单枚举，**不含原始错误串**）。 */
export type OfficeAIOutcome =
  | 'success'
  | 'failed'
  | 'running'
  | 'pending'
  | 'cancelled'
  | 'timeout'
  | 'unknown'

/**
 * AI 工位的一条脱敏活动（任务187/A98）。
 *
 * `label` 是 i18n key（由服务端生成），不是从运行数据截取的文本。
 * 本类型**刻意没有** prompt / answer / content / error / personal_kb_name
 * 字段——前端类型层面就不给越界留口子。
 */
export interface OfficeAIActivity {
  id: string
  kind: OfficeAIActivityKind
  outcome: OfficeAIOutcome
  label: string
  at: string
  duration_ms: number
}

/** /office/ai-seats/:user_id/activity 响应（白名单）。 */
export interface OfficeAISeatActivity {
  user_id: string
  entity_id: string
  seat_kind: 'ai_agent' | 'ai_automation'
  name: string
  dept_tenant_id: number
  dept_name: string
  status: OfficePresenceStatus
  screen_badge: string
  topic_label: string
  window_days: number
  success_count: number
  failed_count: number
  running_count: number
  activities: OfficeAIActivity[] | null
  generated_at: string
}

/** 指令类型（4 值）。 */
export type DirectiveType = 'instruct' | 'urge' | 'assign' | 'feedback'

/** 指令状态（5 态，只向前推进）。 */
export type DirectiveStatus = 'sent' | 'delivered' | 'read' | 'replied' | 'completed' | 'pending_confirmation' | 'executing' | 'failed'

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
  /** 任务194/A105：AI 目标字段。 */
  target_kind?: 'human' | 'ai_agent' | 'ai_automation'
  target_entity_id?: string
  execution_session_id?: string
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
  target_kind?: 'human' | 'ai_agent' | 'ai_automation' | ''
  target_entity_id?: string
  status?: DirectiveStatus | ''
  directive_type?: DirectiveType | ''
  since?: string
  until?: string
  limit?: number
  offset?: number
}

/** 回复门控：已回复/已完结的指令不能再次回复。 */
export function canReplyToDirective(directive: Pick<SupervisorDirective, 'status'>): boolean {
  return directive.status !== 'replied' && directive.status !== 'completed'
}

/** 单次批量发令上限，与后端 20/min 限流对齐。 */
export const MAX_BATCH_DIRECTIVE_TARGETS = 20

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
 * 拉取 AI 数字员工工位的只读脱敏运行摘要（任务187/A98）。
 *
 * 与人类员工 `/timeline` 是两条独立端点：AI 工位没有人类批示与时间轴，
 * 摘要只含活动类型/结果枚举/时间/耗时与计数，**物理上不含**提示词、
 * 原始问答、个人库名与运行错误原文（见 internal/types/office_ai_activity.go）。
 */
export function getOfficeAISeatActivity(
  tenantId: number | string,
  userId: string,
  deptTenantId?: number,
) {
  const url = `${officeBase(tenantId)}/ai-seats/${enc(userId)}/activity${toQuery({
    dept_tenant_id: deptTenantId || '',
  })}`
  return get<{ success: boolean; data: OfficeAISeatActivity }>(url)
}

/**
 * SSE 订阅地址。
 *
 * 返回相对路径，由 fetchEventSource 携带 Bearer / X-Tenant-ID 请求头订阅；
 * deptTenantId 为 0/undefined 时不附部门参数，由后端按调用者身份裁剪。
 */
export function officeStreamPath(tenantId: number | string, deptTenantId?: number) {
  return `${officeBase(tenantId)}/stream${toQuery({ dept_tenant_id: deptTenantId || '' })}`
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

/** 任务194/A105：向 AI 工位下发指令（进入 pending_confirmation 状态）。 */
export function createAIDirective(
  tenantId: number | string,
  input: { target_kind: string; target_entity_id: string; directive_type: string; title: string; content: string },
) {
  return post<{ success: boolean; data: SupervisorDirective }>(
    `${directiveBase(tenantId)}/ai`,
    input,
  )
}

/** 任务194/A105：发起人在线确认执行 AI 指令。 */
export function confirmAIDirective(tenantId: number | string, directiveId: string) {
  return post<{ success: boolean; data: SupervisorDirective }>(
    `${directiveBase(tenantId)}/${enc(directiveId)}/confirm`,
    {},
  )
}

/** 追溯台账导出地址（CSV / JSONL）；仅用于受控 fetch，不直接绑定到下载链接。 */
export function directiveExportUrl(
  tenantId: number | string,
  format: 'csv' | 'jsonl',
  query?: DirectiveListQuery,
) {
  const filters: Record<string, unknown> = { ...((query ?? {}) as Record<string, unknown>) }
  // 导出必须覆盖全部命中记录，不能把列表分页参数误带成导出上限。
  delete filters.limit
  delete filters.offset
  const qs = toQuery({ ...filters, format })
  return `${directiveBase(tenantId)}/export${qs}`
}

function directiveExportError(status: number, statusText: string, body: string): Error {
  let detail = body.trim().slice(0, 300)
  if (detail) {
    try {
      const parsed = JSON.parse(detail) as {
        message?: unknown
        error?: string | { message?: unknown }
      }
      const parsedMessage =
        typeof parsed.error === 'string'
          ? parsed.error
          : parsed.error?.message ?? parsed.message
      if (typeof parsedMessage === 'string' && parsedMessage.trim()) {
        detail = parsedMessage.trim()
      }
    } catch {
      // 网关可能返回纯文本错误，保留截断后的原文即可。
    }
  }
  const statusLabel = `HTTP ${status}${statusText ? ` ${statusText}` : ''}`
  return new Error(`Directive export failed (${statusLabel})${detail ? `: ${detail}` : ''}`)
}

/**
 * 带鉴权头拉取台账导出 Blob。
 *
 * 导出接口不能依赖浏览器地址栏请求：它需要 Authorization: Bearer 与
 * X-Tenant-ID。这里显式校验 HTTP 状态，非 2xx 抛出可展示错误，调用方只负责
 * 创建/撤销 object URL 并触发下载。
 */
export async function exportDirectivesBlob(
  tenantId: number | string,
  format: 'csv' | 'jsonl',
  query?: DirectiveListQuery,
): Promise<Blob> {
  const token = localStorage.getItem('weknora_token')
  if (!token) throw new Error('Directive export requires authentication')

  const selectedTenantId = localStorage.getItem('weknora_selected_tenant_id')?.trim()
  const url = `${getApiBaseUrl()}${directiveExportUrl(tenantId, format, query)}`
  const doFetch = (bearer: string) =>
    fetch(url, {
      method: 'GET',
      credentials: 'same-origin',
      headers: {
        Authorization: `Bearer ${bearer}`,
        'X-Tenant-ID': selectedTenantId || String(tenantId),
        Accept: format === 'csv' ? 'text/csv' : 'application/x-ndjson',
      },
    })

  let response = await doFetch(token)
  if (response.status === 401 && typeof refreshAccessTokenShared === 'function') {
    try {
      const refreshed = await refreshAccessTokenShared()
      if (refreshed) {
        response = await doFetch(refreshed)
      }
    } catch {
      // Fall through to HTTP error reporting after refresh cleanup
    }
  }

  if (!response.ok) {
    throw directiveExportError(response.status, response.statusText, await response.text())
  }
  return response.blob()
}

/** 任务220/A126：3D 数字办公室「空间轻协同（Knock Huddle）」白名单 DTO。 */
export interface OfficeKnockItem {
  id: string
  company_tenant_id: number
  sender_user_id: string
  sender_name: string
  sender_dept_id: number
  target_user_id: string
  topic: string
  knowledge_id?: string
  knowledge_base_id?: string
  knowledge_title?: string
  canvas_title?: string
  session_hint?: string
  status: 'pending' | 'accepted' | 'dismissed'
  created_at: string
  expires_at: string
}

export async function sendOfficeKnock(
  tenantId: number | string,
  payload: {
    target_user_id: string
    topic: string
    knowledge_id?: string
    canvas_title?: string
    session_hint?: string
  },
): Promise<{ success: boolean; data: OfficeKnockItem }> {
  return post(`/api/v1/tenants/${encodeURIComponent(String(tenantId))}/office/knocks`, payload)
}

export async function listOfficeKnocksInbox(
  tenantId: number | string,
): Promise<{ success: boolean; data: OfficeKnockItem[] }> {
  return get(`/api/v1/tenants/${encodeURIComponent(String(tenantId))}/office/knocks/inbox`)
}

export async function ackOfficeKnock(
  tenantId: number | string,
  knockId: string,
  action: 'accepted' | 'dismissed',
): Promise<{ success: boolean; data: OfficeKnockItem }> {
  return post(
    `/api/v1/tenants/${encodeURIComponent(String(tenantId))}/office/knocks/${encodeURIComponent(knockId)}/ack`,
    { action },
  )
}

export async function setOfficeFocusMode(
  focusMode: boolean,
): Promise<{ success: boolean; data?: { focus_mode: boolean; user_id?: string } }> {
  return put('/api/v1/office/focus', { focus_mode: focusMode })
}
