/**
 * 任务191/A102 复核返工（P1-6）：`@` 按权提及 与 `/`「业务动作」分组的
 * **纯逻辑层**。
 *
 * 为什么单独一个模块：候选过滤与动作可见性全是「身份 + 数据 → 结果列表」
 * 的纯函数，塞进 4000 行的 Input-field.vue 里既测不动也容易在后续改动中
 * 静默失效。这里保持零依赖、可单测。
 *
 * 两条硬纪律（requirements R2.4 / 决策 7）：
 *  1. **无权项不出现**——跨部门成员、private 智能体、超出角色的动作一律不
 *     进入候选，避免"看得见点不动"或越权探测；
 *  2. **零原文**——候选只带 `id / name / 类型` 这类标识与展示名，
 *     不带任何任务正文、prompt、个人库名或文件路径。
 */

import { getAssistantSmallCopy } from '../i18n/assistantSmallCopy.ts'

/** 提及对象类型（与既有 MentionSelector 的类型集合保持一致，只增不改）。 */
export type MentionKind =
  | 'knowledgeBase'
  | 'file'
  | 'tag'
  | 'mcp'
  | 'skill'
  /** 同事（本部门/公司白名单）。 */
  | 'colleague'
  /** 部门共享 AI 数字员工工位。 */
  | 'ai_seat'
  /** 自动化。 */
  | 'automation'
  /** 文档工作流。 */
  | 'doc_workflow'
  /** 任务207/A113：已挂载浏览器本地项目内的非敏感文件。 */
  | 'local_file'

/** 一条可提及候选（白名单字段）。 */
export interface MentionCandidate {
  id: string
  name: string
  kind: MentionKind
  /** 可选的一行说明（部门名、岗位、状态等），同样不得含正文。 */
  detail?: string
  /** 该候选是否被当前身份的权限允许（false 时调用方必须过滤掉）。 */
  allowed: boolean
}

/** 过滤掉无权与空 id 的候选，并按键名去重（同 id 只留第一条）。 */
export function selectAllowedMentions(
  candidates: MentionCandidate[] | null | undefined,
): MentionCandidate[] {
  if (!Array.isArray(candidates)) return []
  const seen = new Set<string>()
  const out: MentionCandidate[] = []
  for (const item of candidates) {
    if (!item || !item.allowed) continue
    const id = String(item.id || '').trim()
    if (!id) continue
    const key = `${item.kind}:${id}`
    if (seen.has(key)) continue
    seen.add(key)
    out.push({
      id,
      name: String(item.name || id),
      kind: item.kind,
      detail: item.detail ? String(item.detail) : undefined,
      allowed: true,
    })
  }
  return out
}

/** 按关键词（不区分大小写）过滤候选名字与 detail。 */
export function filterMentionsByQuery(
  candidates: MentionCandidate[],
  query: string,
): MentionCandidate[] {
  const needle = String(query || '').trim().toLowerCase()
  if (!needle) return candidates
  return candidates.filter((item) => {
    const haystack = `${item.name} ${item.detail || ''}`.toLowerCase()
    return haystack.includes(needle)
  })
}

/**
 * 同事/共享 AI 工位的可见性判定。
 *
 * 与后端 `OfficeCollaborationService` 的 scope 口径一一对应：
 *  - 公司管理员：全公司；
 *  - 部门管理员：本部门；
 *  - 普通员工（`department_peer`）：**本部门**（不是只能看自己——
 *    决策 1 方案 A 明确允许看同僚的白名单态势）；
 *  - 无部门（`unassigned`）：谁都看不到，也看不到 AI 工位。
 *
 * 跨部门永远 false（无论角色），与「对真人发令 403」的后端一致。
 */
export interface MentionIdentity {
  isCompanyAdmin: boolean
  isDepartmentAdmin: boolean
  callerTenantId: number
  /** 办公室 scope（'company' | 'department' | 'department_peer' | 'unassigned' | ...）。 */
  officeScope?: string
}

export function canSeeColleague(
  identity: MentionIdentity,
  colleagueTenantId: number,
): boolean {
  if (!identity || !colleagueTenantId) return false
  if (identity.officeScope === 'unassigned') return false
  if (identity.isCompanyAdmin) return true
  // 部门管理员与普通员工都只能看本部门。
  return colleagueTenantId === identity.callerTenantId
}

/** 共享 AI 工位与同事同口径（都是"部门内可见"）。 */
export function canSeeAISeat(
  identity: MentionIdentity,
  seatTenantId: number,
): boolean {
  return canSeeColleague(identity, seatTenantId)
}

// ---------------------------------------------------------------------------
// `/`「业务动作」分组
// ---------------------------------------------------------------------------

/** 业务动作所需的角色下限。 */
export type ActionMinRole = 'viewer' | 'contributor' | 'auditor' | 'admin' | 'deptAdmin' | 'companyAdmin'

/**
 * 一条业务动作。
 *
 * `prompt` 是**引导词**（用户点了之后预填到输入框、由统一助手以用户身份
 * 执行），不是"直接调用接口"——风险动作仍要经 `ExecutionGuard` 与同源
 * 二次确认，这条在助手侧已经实现，这里只负责"能不能看见这个入口"。
 */
export interface BusinessAction {
  key: string
  /** i18n 文案键（未登记时回落 `fallbackLabel`）。 */
  labelKey: string
  fallbackLabel: string
  /** 预填到输入的引导词（同样走 i18n 键，便于 6 语言）。 */
  promptKey: string
  fallbackPrompt: string
  minRole: ActionMinRole
  /** 是否为破坏性动作（前端提示需二次确认；真实门禁在服务端）。 */
  destructive?: boolean
  /**
   * 对应的后端操作 ID（`internal/agent/operations` 目录里的 `@x-agent` id）。
   *
   * 任务192/A103：让「前端能看到的动作」与「后端真能执行的操作」可对照。
   * 覆盖守护测试会逐条核对这个值确实在目录里，避免前端出现点不动的入口。
   */
  operationId: string
}

/**
 * 「业务动作」目录。
 *
 * 任务192/A103：这份目录与**后端操作目录**（`internal/agent/operations` 里
 * 带 `@x-agent` 的 handler）一一对应。每条动作的 `promptKey` 是一句引导词，
 * 交给统一助手以发起人身份执行；能否真正执行由后端的路由守卫 + RBAC +
 * ExecutionGuard 决定，前端这里只负责「按角色决定是否显示入口」。
 *
 * 为什么只列这些：每个 key 都要能在后端找到对应的操作 ID（见
 * `internal/router/operations_coverage_test.go` 的必选清单）。占位但点不动
 * 的入口比没有更糟，所以任务 192 只收录真正打通的能力。
 */
const actions: BusinessAction[] = [
  // —— 办公室与批示 ——
  {
    key: 'office.presence',
    labelKey: 'officeActions.items.teamStatus.label',
    fallbackLabel: '查看团队态势',
    promptKey: 'officeActions.items.teamStatus.prompt',
    fallbackPrompt: '总结一下我们部门当前的工作态势',
    minRole: 'viewer',
    operationId: 'office.presence',
  },
  {
    key: 'office.directive',
    labelKey: 'officeActions.items.sendDirective.label',
    fallbackLabel: '给同事下批示',
    promptKey: 'officeActions.items.sendDirective.prompt',
    fallbackPrompt: '帮我给部门的同事下一条批示：',
    minRole: 'admin',
    operationId: 'directive.create',
  },
  {
    key: 'office.my_maintenance',
    labelKey: 'officeActions.items.myCollaboration.label',
    fallbackLabel: '看我的协同与批示',
    promptKey: 'officeActions.items.myCollaboration.prompt',
    fallbackPrompt: '列出等我处理的事项和待回复的批示',
    minRole: 'viewer',
    operationId: 'directive.inbox',
  },
  // —— 文档工作流 ——
  {
    key: 'docs.submit',
    labelKey: 'officeActions.items.submitDocument.label',
    fallbackLabel: '起草并提交公文',
    promptKey: 'officeActions.items.submitDocument.prompt',
    fallbackPrompt: '帮我起草一份公文并进入审批：',
    minRole: 'contributor',
    operationId: 'document_workflow.create',
  },
  {
    key: 'docs.review',
    labelKey: 'officeActions.items.reviewDocument.label',
    fallbackLabel: '审批待审公文',
    promptKey: 'officeActions.items.reviewDocument.prompt',
    fallbackPrompt: '列出待我审批的公文，并帮我逐条看要点',
    minRole: 'admin',
    operationId: 'document_workflow.list',
  },
  // —— 自动化 ——
  {
    key: 'automation.approve',
    labelKey: 'officeActions.items.approveAutomation.label',
    fallbackLabel: '授权自动化运行',
    promptKey: 'officeActions.items.approveAutomation.prompt',
    fallbackPrompt: '列出等我授权的自动化运行',
    minRole: 'viewer',
    operationId: 'automation.list_runs',
  },
  // —— 运营与质量 ——
  {
    key: 'ops.overview',
    labelKey: 'officeActions.items.opsOverview.label',
    fallbackLabel: '看运营统计',
    promptKey: 'officeActions.items.opsOverview.prompt',
    fallbackPrompt: '看一下本周的运营统计概况',
    minRole: 'deptAdmin',
    operationId: 'ops.stats',
  },
  {
    key: 'quality.zero_hit',
    labelKey: 'officeActions.items.knowledgeQuality.label',
    fallbackLabel: '看零命中文档',
    promptKey: 'officeActions.items.knowledgeQuality.prompt',
    fallbackPrompt: '列出最近没人搜到的文档，我看看该补什么',
    minRole: 'companyAdmin',
    operationId: 'quality.zero_hit_docs',
  },
  // —— 预算 ——
  {
    key: 'budget.my_usage',
    labelKey: 'officeActions.items.myUsage.label',
    fallbackLabel: '看我的本月用量',
    promptKey: 'officeActions.items.myUsage.prompt',
    fallbackPrompt: '我这个月用了多少 token',
    minRole: 'viewer',
    operationId: 'budget.my_status',
  },
  // —— 组织 ——
  {
    key: 'org.departments',
    labelKey: 'officeActions.items.organization.label',
    fallbackLabel: '看组织架构',
    promptKey: 'officeActions.items.organization.prompt',
    fallbackPrompt: '列出公司现在的部门与人数',
    minRole: 'viewer',
    operationId: 'org.department_list',
  },
  // —— 审计 ——
  {
    key: 'audit.trail',
    labelKey: 'officeActions.items.auditLog.label',
    fallbackLabel: '查审计日志',
    promptKey: 'officeActions.items.auditLog.prompt',
    fallbackPrompt: '看一下最近的审计事件',
    minRole: 'auditor',
    operationId: 'audit.list',
  },
]

export const BUSINESS_ACTIONS: BusinessAction[] = actions

/** 角色判定（与 auth store 的 hasRole 同语义）。 */
export interface ActionIdentity {
  isCompanyAdmin: boolean
  isDepartmentAdmin: boolean
  hasRole: (role: 'viewer' | 'contributor' | 'admin' | 'owner') => boolean
  role?: string
  currentTenantRole?: string
  isAuditor?: boolean
}

function readStoredActiveTenantRole(): string {
  try {
    if (typeof localStorage === 'undefined' || typeof localStorage.getItem !== 'function') return ''
    const rawMemberships = localStorage.getItem('weknora_memberships')
    if (!rawMemberships) return ''
    const memberships = JSON.parse(rawMemberships)
    if (!Array.isArray(memberships)) return ''
    let tid = localStorage.getItem('weknora_selected_tenant_id') || ''
    if (!tid) {
      const rawTenant = localStorage.getItem('weknora_tenant')
      if (rawTenant) {
        const parsedTenant = JSON.parse(rawTenant)
        if (parsedTenant?.id) tid = String(parsedTenant.id)
      }
    }
    if (!tid) return ''
    const match = memberships.find((m: any) => String(m?.tenant_id) === String(tid))
    return typeof match?.role === 'string' ? match.role : ''
  } catch {
    return ''
  }
}

function isAuditorOrAdminIdentity(identity: ActionIdentity): boolean {
  if (identity.isCompanyAdmin || identity.hasRole('admin')) return true
  if (
    identity.isAuditor === true ||
    identity.role === 'auditor' ||
    identity.currentTenantRole === 'auditor'
  ) {
    return true
  }
  // Explicitly exclude contributor (level 20 > auditor 15 in numeric ROLE_LEVEL ladder).
  if (identity.hasRole('contributor')) return false
  if ((identity.hasRole as (role: string) => boolean)('auditor')) return true
  return readStoredActiveTenantRole() === 'auditor'
}

/** 某动作对当前身份是否可见。 */
export function isActionVisible(action: BusinessAction, identity: ActionIdentity): boolean {
  switch (action.minRole) {
    case 'companyAdmin':
      return identity.isCompanyAdmin
    case 'deptAdmin':
      return identity.isCompanyAdmin || identity.isDepartmentAdmin
    case 'admin':
      return identity.hasRole('admin')
    case 'auditor':
      return isAuditorOrAdminIdentity(identity)
    case 'contributor':
      return identity.isCompanyAdmin || identity.hasRole('contributor') || identity.hasRole('admin')
    default:
      return identity.hasRole('viewer')
  }
}

/** 过滤出当前身份可见的动作（保持目录顺序），按 locale 解析 fallback 文案。 */
export function visibleBusinessActions(identity: ActionIdentity, locale?: string): BusinessAction[] {
  const copy = getAssistantSmallCopy(locale)
  return BUSINESS_ACTIONS
    .filter((action) => isActionVisible(action, identity))
    .map((action) => {
      const localized = copy.actions[action.key]
      if (!localized) return action
      return { ...action, fallbackLabel: localized[0], fallbackPrompt: localized[1] }
    })
}

/**
 * 任务223/P1-10：匹配输入末尾正在键入的 `@` 提及词，允许子目录路径字符 `/`、`.`、`-`、`_`，
 * 使得键入 `@src/components/` 时不会提前关闭候选弹窗。
 */
export const TRAILING_MENTION_REGEX = /(?:^|\s)@([^\s@]*)$/

export function matchTrailingMentionQuery(draft: string): string | null {
  const m = String(draft ?? '').match(TRAILING_MENTION_REGEX)
  return m ? (m[1] ?? '') : null
}

export function replaceTrailingMentionQuery(draft: string, mentionName: string): string {
  const src = String(draft ?? '')
  if (TRAILING_MENTION_REGEX.test(src)) {
    return src.replace(/(^|\s)@([^\s@]*)$/, `$1@${mentionName} `)
  }
  if (!hasMentionTokenInText(src, mentionName)) {
    return `${src ? `${src.trimEnd()} ` : ''}@${mentionName} `
  }
  return src
}

function escapeRegExp(raw: string): string {
  return raw.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

/** 判断消息正文中是否仍完整保留 `@<name>` 词元（退格删掉后返回 false）。 */
export function hasMentionTokenInText(text: string, mentionName: string): boolean {
  const name = String(mentionName || '').trim()
  if (!name || !text) return false
  const re = new RegExp(`(?:^|\\s)@${escapeRegExp(name)}(?=\\s|$)`)
  return re.test(text)
}

/**
 * 发送前按消息正文实时对账仍存在的 `@path` 本地文件提及：
 *  - 支持同条消息选择多个 `@path` 文件（不再被最后一个覆盖）；
 *  - 用户在输入框退格删除 `@foo.ts` 后，该文件立即从注入列表中剔除。
 */
export function resolveActiveLocalFileMentions(
  text: string,
  pickedMentions: MentionCandidate[],
  catalogMentions: MentionCandidate[] = [],
): MentionCandidate[] {
  if (!text) return []
  const byId = new Map<string, MentionCandidate>()
  for (const item of [...pickedMentions, ...catalogMentions]) {
    if (!item || item.kind !== 'local_file' || !item.allowed || !item.id) continue
    if (byId.has(item.id)) continue
    if (hasMentionTokenInText(text, item.name) || hasMentionTokenInText(text, item.id)) {
      byId.set(item.id, item)
    }
  }
  return Array.from(byId.values())
}
