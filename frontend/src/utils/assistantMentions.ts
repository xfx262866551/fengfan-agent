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
export type ActionMinRole = 'viewer' | 'admin' | 'deptAdmin' | 'companyAdmin'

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
}

/**
 * 「业务动作」目录（本任务先立**框架**，任务 192 补齐 11 组 @x-agent 后
 * 直接复用此结构扩充）。
 *
 * 刻意只收录**当前已有可执行入口**的几类动作：占位但点不动的按钮比没有
 * 按钮更糟。任务 192 会把 11 组补齐到这张表里。
 */
export const BUSINESS_ACTIONS: BusinessAction[] = [
  {
    key: 'office.directive',
    labelKey: 'officeActions.items.sendDirective.label',
    fallbackLabel: '给同事下批示',
    promptKey: 'officeActions.items.sendDirective.prompt',
    fallbackPrompt: '帮我给部门的同事下一条批示：',
    minRole: 'admin',
  },
  {
    key: 'office.presence',
    labelKey: 'officeActions.items.teamStatus.label',
    fallbackLabel: '查看团队态势',
    promptKey: 'officeActions.items.teamStatus.prompt',
    fallbackPrompt: '总结一下我们部门当前的工作态势',
    minRole: 'viewer',
  },
  {
    key: 'docs.submit',
    labelKey: 'officeActions.items.submitDocument.label',
    fallbackLabel: '起草并提交公文',
    promptKey: 'officeActions.items.submitDocument.prompt',
    fallbackPrompt: '帮我起草一份公文并进入审批：',
    minRole: 'viewer',
  },
  {
    key: 'docs.review',
    labelKey: 'officeActions.items.reviewDocument.label',
    fallbackLabel: '审批待审公文',
    promptKey: 'officeActions.items.reviewDocument.prompt',
    fallbackPrompt: '列出待我审批的公文，并帮我逐条看要点',
    minRole: 'admin',
  },
  {
    key: 'automation.approve',
    labelKey: 'officeActions.items.approveAutomation.label',
    fallbackLabel: '授权自动化运行',
    promptKey: 'officeActions.items.approveAutomation.prompt',
    fallbackPrompt: '列出等我授权的自动化运行',
    minRole: 'viewer',
  },
  {
    key: 'ops.overview',
    labelKey: 'officeActions.items.opsOverview.label',
    fallbackLabel: '看运营统计',
    promptKey: 'officeActions.items.opsOverview.prompt',
    fallbackPrompt: '看一下本周的运营统计概况',
    minRole: 'deptAdmin',
  },
]

/** 角色判定（与 auth store 的 hasRole 同语义）。 */
export interface ActionIdentity {
  isCompanyAdmin: boolean
  isDepartmentAdmin: boolean
  hasRole: (role: 'viewer' | 'contributor' | 'admin' | 'owner') => boolean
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
    default:
      return identity.hasRole('viewer')
  }
}

/** 过滤出当前身份可见的动作（保持目录顺序）。 */
export function visibleBusinessActions(identity: ActionIdentity): BusinessAction[] {
  return BUSINESS_ACTIONS.filter((action) => isActionVisible(action, identity))
}
