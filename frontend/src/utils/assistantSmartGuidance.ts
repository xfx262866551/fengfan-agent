/**
 * 智能情境会话引导与结构化槽位拼装纯函数引擎（零 DOM / 零 Pinia 依赖，可纯 Node 单测）。
 *
 * 解决痛点（「会话的引导也不够智能」）：
 *   1. 实时态势主动教练（buildSmartBriefing）：根据待回复批示、当前聚焦同事/AI 工位、所在部门或无部门隔离态，
 *      主动生成可一键执行的行动建议，告别千篇一律的静态提示；
 *   2. 情境自适应快捷胶囊（buildContextualQuickActions）：随「园区总览 ↔ 具体部门 ↔ @选中对象 ↔ 真实角色权限」动态切换；
 *   3. 交互式填空模板（SMART_PROMPT_TEMPLATES + composeGuidedPrompt）：对公文起草、工作批示、AI 工位派单、
 *      知识库循证问答提供可视化槽位点选（文种/风格/紧迫度/输出格式），告别裸半截提示词；
 *   4. 输入实时意图联想（matchLiveDraftIntent）：随用户输入关键词即时推荐结构化模板或 @关联操作；
 *   5. 全站企业子页面欢迎引导（resolveEnterpriseWelcome）：覆盖办公室（人/AI/部门/总览）与 7 大企业治理子路由。
 */

import { getAssistantGuidanceCopy, fmtAssistantGuidance } from '../i18n/assistantGuidanceCopy.ts'

export interface GuidanceIdentity {
  isCompanyAdmin: boolean
  isDepartmentAdmin: boolean
  isAdmin: boolean
  isContributor?: boolean
  role?: string
  hasRole?: (role: 'viewer' | 'contributor' | 'admin' | 'owner') => boolean
}

export interface GuidanceSeatSummary {
  userId: string
  userName: string
  deptName?: string
  seatKind?: 'human' | 'ai_agent' | 'ai_automation' | string
  pendingDirectiveCount?: number
  status?: string
}

export interface OfficeGuidanceInput {
  identity: GuidanceIdentity
  isUnassigned: boolean
  campusView: 'overview' | 'department'
  deptName?: string
  totalMembers: number
  workingMembers: number
  focusedSeat?: GuidanceSeatSummary | null
  selectedMention?: {
    id: string
    name: string
    kind: string
    detail?: string
  } | null
  pendingMembers: ReadonlyArray<{ userName: string; count: number }>
  aiSeatCount: number
}

export interface SmartBriefing {
  tone: 'info' | 'warning' | 'ai' | 'brand'
  badge: string
  summary: string
  actionLabel: string
  actionPrompt: string
  /** 若该动作适合打开结构化槽位模板，附模板 key。 */
  templateKey?: SmartTemplateKey
}

export interface QuickGuidanceChip {
  key: string
  label: string
  prompt: string
  templateKey?: SmartTemplateKey
  highlight?: boolean
}

export type SmartTemplateKey = 'docs.submit' | 'office.directive' | 'ai.delegate' | 'kb.ask'

export interface SmartTemplateSlot {
  key: string
  label: string
  options: readonly string[]
  defaultValue: string
}

export interface SmartPromptTemplate {
  key: SmartTemplateKey
  title: string
  minAdmin?: boolean
  minContributor?: boolean
  topicPlaceholder: string
  slots: readonly SmartTemplateSlot[]
}

export const SMART_PROMPT_TEMPLATES: readonly SmartPromptTemplate[] = [
  {
    key: 'docs.submit',
    title: '智能起草并提交公文',
    minContributor: true,
    topicPlaceholder: '补充公文事由或要点（如：五一值班安排、服务器采购立项）…',
    slots: [
      {
        key: 'docType',
        label: '文种',
        options: ['通知公告', '请示报告', '会议纪要', '制度规范', '项目方案'],
        defaultValue: '通知公告',
      },
      {
        key: 'style',
        label: '文风',
        options: ['标准公文（GB/T 9704）', '精炼务实', '宣贯解读'],
        defaultValue: '标准公文（GB/T 9704）',
      },
    ],
  },
  {
    key: 'office.directive',
    title: '结构化下发工作批示',
    minAdmin: true,
    topicPlaceholder: '补充具体交办事项或交付物要求…',
    slots: [
      {
        key: 'directiveKind',
        label: '类型',
        options: ['任务交办', '进度督办', '风险提醒', '资料补充'],
        defaultValue: '任务交办',
      },
      {
        key: 'deadline',
        label: '时效',
        options: ['今日内反馈', '本周内闭环', '常规跟进'],
        defaultValue: '今日内反馈',
      },
    ],
  },
  {
    key: 'ai.delegate',
    title: '向共享 AI 数字员工派单',
    topicPlaceholder: '描述希望 AI 数字员工协助完成的任务目标…',
    slots: [
      {
        key: 'taskType',
        label: '任务',
        options: ['资料检索与综述', '初稿起草', '合规与口径核对', '周期巡检摘要'],
        defaultValue: '资料检索与综述',
      },
      {
        key: 'deliverable',
        label: '产出',
        options: ['结构化要点清单', '可直接审阅正文', '问题与风险对照表'],
        defaultValue: '结构化要点清单',
      },
    ],
  },
  {
    key: 'kb.ask',
    title: '企业知识库循证问答',
    topicPlaceholder: '输入业务问题（如：差旅报销标准、合同审批权限、研发发版规范）…',
    slots: [
      {
        key: 'format',
        label: '呈现',
        options: ['结论 + 制度原文依据', '分步执行指南', '多方案对比表'],
        defaultValue: '结论 + 制度原文依据',
      },
    ],
  },
]

function resolveStoredActiveRole(): string {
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

export function hasContributorGuidanceAccess(identity: GuidanceIdentity): boolean {
  if (identity.isAdmin || identity.isDepartmentAdmin || identity.isCompanyAdmin) return true
  if (typeof identity.isContributor === 'boolean') return identity.isContributor
  if (typeof identity.hasRole === 'function') return identity.hasRole('contributor')
  if (typeof identity.role === 'string' && identity.role) {
    return identity.role === 'contributor' || identity.role === 'admin' || identity.role === 'owner'
  }
  const storedRole = resolveStoredActiveRole()
  if (storedRole) {
    return storedRole === 'contributor' || storedRole === 'admin' || storedRole === 'owner'
  }
  return false
}

export function visiblePromptTemplates(identity: GuidanceIdentity, locale?: string): SmartPromptTemplate[] {
  const canWrite = hasContributorGuidanceAccess(identity)
  const copy = getAssistantGuidanceCopy(locale)
  return SMART_PROMPT_TEMPLATES.filter(
    (tpl) => (!tpl.minAdmin || identity.isAdmin) && (!tpl.minContributor || canWrite),
  ).map((tpl) => {
    const ct = copy.templates[tpl.key]
    if (!ct) return tpl
    return {
      ...tpl,
      title: ct.title,
      topicPlaceholder: ct.topicPlaceholder,
      slots: Object.entries(ct.slots).map(([k, v]) => ({ key: k, label: v.label, options: v.options, defaultValue: v.defaultValue })),
    }
  })
}

export function composeGuidedPrompt(
  templateKey: SmartTemplateKey,
  values: Record<string, string>,
  topic: string,
  targetName?: string,
  locale?: string,
): string {
  const cleanTopic = topic.trim()
  const copy = getAssistantGuidanceCopy(locale)
  const c = copy.compose
  const ct = copy.templates[templateKey]
  const atPrefix = targetName ? `@${targetName} ` : ''
  switch (templateKey) {
    case 'docs.submit': {
      const docType = values.docType || (ct?.slots.docType?.defaultValue ?? '')
      const style = values.style || (ct?.slots.style?.defaultValue ?? '')
      return cleanTopic
        ? fmtAssistantGuidance(c.docsWithTopic, { atPrefix, style, docType, topic: cleanTopic })
        : fmtAssistantGuidance(c.docsNoTopic, { atPrefix, style, docType })
    }
    case 'office.directive': {
      const kind = values.directiveKind || (ct?.slots.directiveKind?.defaultValue ?? '')
      const deadline = values.deadline || (ct?.slots.deadline?.defaultValue ?? '')
      const who = targetName ? `@${targetName}` : c.directiveWhoFallback
      return cleanTopic
        ? fmtAssistantGuidance(c.directiveWithTopic, { who, kind, deadline, topic: cleanTopic })
        : fmtAssistantGuidance(c.directiveNoTopic, { who, kind, deadline })
    }
    case 'ai.delegate': {
      const taskType = values.taskType || (ct?.slots.taskType?.defaultValue ?? '')
      const deliverable = values.deliverable || (ct?.slots.deliverable?.defaultValue ?? '')
      const who = targetName ? fmtAssistantGuidance(c.aiDelegateWhoNamed, { name: targetName }) : c.aiDelegateWhoFallback
      return cleanTopic
        ? fmtAssistantGuidance(c.aiDelegateWithTopic, { who, taskType, deliverable, topic: cleanTopic })
        : fmtAssistantGuidance(c.aiDelegateNoTopic, { who, taskType, deliverable })
    }
    case 'kb.ask': {
      const format = values.format || (ct?.slots.format?.defaultValue ?? '')
      const scope = targetName ? fmtAssistantGuidance(c.kbScopeNamed, { name: targetName }) : c.kbScopeFallback
      return cleanTopic
        ? fmtAssistantGuidance(c.kbWithTopic, { scope, format, topic: cleanTopic })
        : fmtAssistantGuidance(c.kbNoTopic, { scope, format })
    }
  }
}

/** 生成办公室顶部实时智能态势简报与一键跟进动作。 */
export function buildSmartBriefing(input: OfficeGuidanceInput, locale?: string): SmartBriefing {
  const copy = getAssistantGuidanceCopy(locale)
  const b = copy.briefing
  const f = fmtAssistantGuidance

  if (input.isUnassigned) {
    return {
      tone: 'warning',
      badge: b.unassignedBadge,
      summary: b.unassignedSummary,
      actionLabel: b.unassignedAction,
      actionPrompt: b.unassignedPrompt,
    }
  }

  // 1. 用户主动用 `@` 锁定了协作对象或知识库时，优先给出针对该对象的精准智能动作
  if (input.selectedMention) {
    const m = input.selectedMention
    if (m.kind === 'ai_seat') {
      return {
        tone: 'ai',
        badge: b.mentionAiBadge,
        summary: f(b.mentionAiSummary, { name: m.name }),
        actionLabel: b.mentionAiAction,
        actionPrompt: f(b.mentionAiPrompt, { name: m.name }),
        templateKey: 'ai.delegate',
      }
    }
    if (m.kind === 'knowledgeBase') {
      return {
        tone: 'brand',
        badge: b.mentionKbBadge,
        summary: f(b.mentionKbSummary, { name: m.name }),
        actionLabel: b.mentionKbAction,
        actionPrompt: f(b.mentionKbPrompt, { name: m.name }),
        templateKey: 'kb.ask',
      }
    }
    if (m.kind === 'colleague') {
      if (input.identity.isAdmin) {
        return {
          tone: 'brand',
          badge: b.mentionColleagueAdminBadge,
          summary: f(b.mentionColleagueAdminSummary, { name: m.name, detail: m.detail ? `（${m.detail}）` : '' }),
          actionLabel: b.mentionColleagueAdminAction,
          actionPrompt: f(b.mentionColleagueAdminPrompt, { name: m.name }),
          templateKey: 'office.directive',
        }
      }
      return {
        tone: 'info',
        badge: b.mentionColleagueBadge,
        summary: f(b.mentionColleagueSummary, { name: m.name }),
        actionLabel: b.mentionColleagueAction,
        actionPrompt: f(b.mentionColleaguePrompt, { name: m.name }),
      }
    }
  }

  // 2. 3D/抽屉正在聚焦某张工位
  if (input.focusedSeat && input.focusedSeat.userName) {
    const seat = input.focusedSeat
    const isAI = (seat.seatKind ?? 'human') !== 'human'
    if (isAI) {
      return {
        tone: 'ai',
        badge: b.focusAiBadge,
        summary: f(b.focusAiSummary, { name: seat.userName }),
        actionLabel: b.focusAiAction,
        actionPrompt: f(b.focusAiPrompt, { name: seat.userName }),
        templateKey: 'ai.delegate',
      }
    }
    if (input.identity.isAdmin && (seat.pendingDirectiveCount ?? 0) > 0) {
      return {
        tone: 'warning',
        badge: b.focusPendingBadge,
        summary: f(b.focusPendingSummary, { name: seat.userName, count: seat.pendingDirectiveCount ?? 0 }),
        actionLabel: b.focusPendingAction,
        actionPrompt: f(b.focusPendingPrompt, { name: seat.userName }),
      }
    }
  }

  // 3. 管理员视角下团队存在未反馈批示：主动浮出督办提醒！
  if (input.identity.isAdmin && input.pendingMembers.length > 0) {
    const totalPending = input.pendingMembers.reduce((acc, item) => acc + item.count, 0)
    const first = input.pendingMembers[0]!
    const whoText =
      input.pendingMembers.length > 1
        ? f(b.pendingWhoMulti, { first: first.userName, count: input.pendingMembers.length })
        : first.userName
    return {
      tone: 'warning',
      badge: f(b.pendingBadge, { count: totalPending }),
      summary: f(b.pendingSummary, { who: whoText, count: totalPending }),
      actionLabel: b.pendingAction,
      actionPrompt: f(b.pendingPrompt, { count: totalPending, first: first.userName }),
    }
  }

  // 4. 单部门工作室情境 vs 园区总览情境
  if (input.campusView === 'department' && input.deptName) {
    return {
      tone: 'brand',
      badge: input.deptName,
      summary: f(b.deptSummary, { total: input.totalMembers, working: input.workingMembers }),
      actionLabel: b.deptAction,
      actionPrompt: f(b.deptActionPrompt, { dept: input.deptName }),
    }
  }

  return {
    tone: 'info',
    badge: b.overviewBadge,
    summary: f(b.overviewSummary, { total: input.totalMembers, working: input.workingMembers, aiExtra: input.aiSeatCount > 0 ? f(b.overviewAiExtra, { count: input.aiSeatCount }) : '' }),
    actionLabel: input.identity.isCompanyAdmin ? b.overviewAdminAction : b.overviewUserAction,
    actionPrompt: input.identity.isCompanyAdmin ? b.overviewAdminPrompt : b.overviewUserPrompt,
  }
}

/** 随角色、分区与选中对象动态编排底部快捷引导胶囊（最多 5 枚，高价值置顶）。 */
export function buildContextualQuickActions(input: OfficeGuidanceInput, locale?: string): QuickGuidanceChip[] {
  const copy = getAssistantGuidanceCopy(locale)
  const ch = copy.chips
  const f = fmtAssistantGuidance

  if (input.isUnassigned) {
    return [
      {
        key: 'unassigned.join',
        label: ch.unassignedJoinLabel,
        prompt: ch.unassignedJoinPrompt,
        highlight: true,
      },
      {
        key: 'unassigned.capabilities',
        label: ch.unassignedCapLabel,
        prompt: ch.unassignedCapPrompt,
      },
    ]
  }

  const chips: QuickGuidanceChip[] = []
  const deptLabel =
    input.campusView === 'department' && input.deptName ? `「${input.deptName}」` : ch.teamFallback

  // 1. 若点名了特定对象，优先插入与该对象强绑定的快捷胶囊
  if (input.selectedMention?.kind === 'colleague') {
    const name = input.selectedMention.name
    if (input.identity.isAdmin) {
      chips.push({
        key: 'ctx.directive_target',
        label: f(ch.ctxDirectiveLabel, { name }),
        prompt: f(ch.ctxDirectivePrompt, { name }),
        templateKey: 'office.directive',
        highlight: true,
      })
    }
    chips.push({
      key: 'ctx.colleague_collab',
      label: f(ch.ctxCollabLabel, { name }),
      prompt: f(ch.ctxCollabPrompt, { name }),
    })
  } else if (input.selectedMention?.kind === 'ai_seat') {
    const name = input.selectedMention.name
    chips.push({
      key: 'ctx.ai_delegate',
      label: f(ch.ctxAiDelegateLabel, { name }),
      prompt: f(ch.ctxAiDelegatePrompt, { name }),
      templateKey: 'ai.delegate',
      highlight: true,
    })
  } else if (input.selectedMention?.kind === 'knowledgeBase') {
    const name = input.selectedMention.name
    chips.push({
      key: 'ctx.kb_ask',
      label: f(ch.ctxKbLabel, { name }),
      prompt: f(ch.ctxKbPrompt, { name }),
      templateKey: 'kb.ask',
      highlight: true,
    })
  }

  // 2. 常规角色与场景核心动作（带智能填空入口）
  chips.push({
    key: 'scene.status',
    label: input.campusView === 'department' && input.deptName ? f(ch.sceneStatusDept, { dept: input.deptName }) : ch.sceneStatusTeam,
    prompt: f(ch.sceneStatusPrompt, { deptLabel }),
  })

  if (input.identity.isAdmin) {
    chips.push({
      key: 'tpl.directive',
      label: ch.tplDirectiveLabel,
      prompt: ch.tplDirectivePrompt,
      templateKey: 'office.directive',
    })
  } else {
    chips.push({
      key: 'scene.my_todos',
      label: ch.myTodosLabel,
      prompt: ch.myTodosPrompt,
    })
  }

  if (hasContributorGuidanceAccess(input.identity)) {
    chips.push({
      key: 'tpl.doc_submit',
      label: ch.tplDocLabel,
      prompt: ch.tplDocPrompt,
      templateKey: 'docs.submit',
    })
  } else {
    chips.push({
      key: 'scene.doc_read',
      label: ch.docReadLabel,
      prompt: ch.docReadPrompt,
      templateKey: 'kb.ask',
    })
  }

  if (input.identity.isAdmin) {
    chips.push({
      key: 'scene.doc_review',
      label: ch.docReviewLabel,
      prompt: ch.docReviewPrompt,
    })
  } else {
    chips.push({
      key: 'tpl.ai_delegate',
      label: ch.tplAiLabel,
      prompt: ch.tplAiPrompt,
      templateKey: 'ai.delegate',
    })
  }

  chips.push({
    key: 'tpl.kb_ask',
    label: ch.kbAskLabel,
    prompt: ch.kbAskPrompt,
    templateKey: 'kb.ask',
  })

  return chips.slice(0, 5)
}

export interface LiveDraftHint {
  label: string
  templateKey?: SmartTemplateKey
  openMention?: boolean
}

/** 随用户自由输入实时识别业务意图，推荐切入结构化填空模板或点名对象。 */
export function matchLiveDraftIntent(
  draft: string,
  identity: GuidanceIdentity,
  locale?: string,
): LiveDraftHint | null {
  const q = draft.trim()
  if (!q || q.startsWith('/') || /(?:^|\s)@[^\s]*$/.test(q)) return null
  const copy = getAssistantGuidanceCopy(locale)
  const it = copy.intent

  if (/公文|通知|请示|纪要|红头|发文|报告|方案|document|draft|notice|report|proposal/i.test(q)) {
    if (hasContributorGuidanceAccess(identity)) {
      return {
        label: it.docsWriter,
        templateKey: 'docs.submit',
      }
    }
    return {
      label: it.docsReader,
      templateKey: 'kb.ask',
    }
  }
  if (identity.isAdmin && /批示|督办|催办|交办|派单给|跟进|directive|assign|follow.?up/i.test(q)) {
    return {
      label: it.directive,
      templateKey: 'office.directive',
    }
  }
  if (/数字员工|AI工位|AI员工|自动汇总|巡检|ai.?worker|dispatch|inspection/i.test(q)) {
    return {
      label: it.aiDelegate,
      templateKey: 'ai.delegate',
    }
  }
  if (/报销|差旅|采购|考勤|年假|制度|规范|流程|怎么申请|reimburse|travel|policy|regulation|procedure|how.?to.?apply/i.test(q)) {
    return {
      label: it.kbQuery,
      templateKey: 'kb.ask',
    }
  }
  return null
}

export interface EnterpriseWelcomeResult {
  description: string
  starters: string[]
}

/**
 * 为右侧统一助手面板（AssistantPanel）提供全覆盖的企业子页面与办公室对象级欢迎引导。
 * 返回 null 时交回原有知识库/设置页通用分支处理。
 */
export function resolveEnterpriseWelcome(params: {
  routeName: string
  isUnassigned?: boolean
  pageContext?: {
    page?: string
    officeCampusView?: 'overview' | 'department'
    officeDeptName?: string
    officeSeatUserId?: string
    officeSeatName?: string
    officeSeatKind?: string
  } | null
  identity: GuidanceIdentity
  locale?: string
}): EnterpriseWelcomeResult | null {
  const { routeName, isUnassigned, pageContext: ctx, identity, locale } = params
  const copy = getAssistantGuidanceCopy(locale)
  const w = copy.welcome
  const f = fmtAssistantGuidance

  if (ctx?.page === 'office_collaboration' || routeName === 'officeCollaboration') {
    if (isUnassigned) {
      return {
        description: w.unassignedDesc,
        starters: [...w.unassignedStarters],
      }
    }
    if (ctx?.officeSeatUserId && ctx.officeSeatName) {
      const seatName = ctx.officeSeatName
      const isAI = (ctx.officeSeatKind ?? 'human') !== 'human'
      if (isAI) {
        return {
          description: f(w.aiSeatDesc, { seatName }),
          starters: w.aiSeatStarters.map(s => f(s, { seatName })),
        }
      }
      if (identity.isAdmin) {
        const deptExtra = ctx.officeDeptName ? `（${ctx.officeDeptName}）` : ''
        return {
          description: f(w.colleagueAdminDesc, { seatName, deptExtra }),
          starters: w.colleagueAdminStarters.map(s => f(s, { seatName })),
        }
      }
      return {
        description: f(w.colleagueDesc, { seatName }),
        starters: w.colleagueStarters.map(s => f(s, { seatName })),
      }
    }

    if (ctx?.officeCampusView === 'department' && ctx.officeDeptName) {
      const dept = ctx.officeDeptName
      const canWrite = hasContributorGuidanceAccess(identity)
      return {
        description: identity.isAdmin || canWrite
          ? f(w.deptAdminDesc, { dept })
          : f(w.deptReaderDesc, { dept }),
        starters: identity.isAdmin
          ? w.deptAdminStarters.map(s => f(s, { dept }))
          : canWrite
            ? w.deptWriterStarters.map(s => f(s, { dept }))
            : w.deptReaderStarters.map(s => f(s, { dept })),
      }
    }

    const canWriteOffice = hasContributorGuidanceAccess(identity)
    return {
      description: identity.isCompanyAdmin
        ? w.overviewCompanyAdminDesc
        : canWriteOffice
          ? w.overviewWriterDesc
          : w.overviewReaderDesc,
      starters: identity.isCompanyAdmin
        ? [...w.overviewCompanyAdminStarters]
        : canWriteOffice
          ? [...w.overviewWriterStarters]
          : [...w.overviewReaderStarters],
    }
  }

  switch (routeName) {
    case 'myCollaboration':
      return { description: w.myCollabDesc, starters: [...w.myCollabStarters] }
    case 'documentWorkflows': {
      const canWriteDoc = hasContributorGuidanceAccess(identity)
      return {
        description: canWriteDoc ? w.docAdminDesc : w.docReaderDesc,
        starters: identity.isAdmin
          ? [...w.docAdminStarters]
          : canWriteDoc
            ? [...w.docWriterStarters]
            : [...w.docReaderStarters],
      }
    }
    case 'knowledgeQuality':
      return { description: w.kqDesc, starters: [...w.kqStarters] }
    case 'operationsStats':
      return { description: w.opsDesc, starters: [...w.opsStarters] }
    case 'externalDataSources':
      return { description: w.extDataDesc, starters: [...w.extDataStarters] }
    case 'healthOverview':
      return { description: w.healthDesc, starters: [...w.healthStarters] }
    case 'auditLog':
      return { description: w.auditDesc, starters: [...w.auditStarters] }
    default:
      return null
  }
}

export type OnboardingPersona = 'unassigned' | 'admin' | 'employee'

export interface OnboardingDialogueStep {
  key: string
  stepNo: string
  title: string
  subtitle: string
  ctaLabel: string
  actionKind: 'prompt' | 'avatar' | 'navigate'
  prompt: string
  targetPath?: string
}

export interface NewAccountOnboardingDialogue {
  persona: OnboardingPersona
  badge: string
  title: string
  greeting: string
  bannerText: string
  bannerPrimaryLabel: string
  bannerSecondaryLabel: string
  bannerSecondaryKind: 'avatar' | 'navigate' | 'prompt'
  bannerSecondaryTarget?: string
  bannerSecondaryPrompt?: string
  steps: readonly OnboardingDialogueStep[]
}

export const OFFICE_OPEN_SELF_AVATAR_EVENT = 'weknora:office-open-self-avatar'
export const OFFICE_NAVIGATE_EVENT = 'weknora:office-navigate'

/**
 * 为首次登录数字办公室的新账号生成角色定制化「入驻引导对话」数据结构（零 DOM/Pinia 依赖）。
 * 覆盖三类真实新号角色：
 *   1. unassigned：新注册/待分配部门账号，引导提交入部申请并明确权限边界；
 *   2. admin：新初始化企业或部门管理员，引导核查模型与知识底座、规划空间模板及派驻 AI 数字员工；
 *   3. employee：新入职部门员工，引导认领 3D 萌宠/手办形象、熟悉本部门知识库与 @点名 / 批示协同。
 */
export function buildNewAccountOnboardingDialogue(params: {
  userName?: string
  deptName?: string
  isUnassigned: boolean
  identity: GuidanceIdentity
  locale?: string
}): NewAccountOnboardingDialogue {
  const copy = getAssistantGuidanceCopy(params.locale)
  const ob = copy.onboarding
  const f = fmtAssistantGuidance
  const cleanName = (params.userName || '').trim() || ob.defaultName
  const cleanDept = (params.deptName || '').trim()

  if (params.isUnassigned) {
    return {
      persona: 'unassigned',
      badge: ob.unassignedBadge,
      title: f(ob.unassignedTitle, { name: cleanName }),
      greeting: f(ob.unassignedGreeting, { name: cleanName }),
      bannerText: f(ob.unassignedBanner, { name: cleanName }),
      bannerPrimaryLabel: ob.unassignedPrimaryLabel,
      bannerSecondaryLabel: ob.unassignedSecondaryLabel,
      bannerSecondaryKind: 'navigate',
      bannerSecondaryTarget: '/onboarding/workspace',
      steps: [
        {
          key: 'unassigned.apply',
          stepNo: '01',
          title: ob.unassignedStep1Title,
          subtitle: ob.unassignedStep1Subtitle,
          ctaLabel: ob.unassignedStep1Cta,
          actionKind: 'navigate',
          targetPath: '/onboarding/workspace',
          prompt: ob.unassignedStep1Prompt,
        },
        {
          key: 'unassigned.tour_chat',
          stepNo: '02',
          title: ob.unassignedStep2Title,
          subtitle: ob.unassignedStep2Subtitle,
          ctaLabel: ob.unassignedStep2Cta,
          actionKind: 'prompt',
          prompt: ob.unassignedStep2Prompt,
        },
        {
          key: 'unassigned.profile',
          stepNo: '03',
          title: ob.unassignedStep3Title,
          subtitle: ob.unassignedStep3Subtitle,
          ctaLabel: ob.unassignedStep3Cta,
          actionKind: 'navigate',
          targetPath: '/platform/settings?section=userprofile',
          prompt: ob.unassignedStep3Prompt,
        },
      ],
    }
  }

  if (params.identity.isCompanyAdmin || params.identity.isDepartmentAdmin || params.identity.isAdmin) {
    const scopeText = params.identity.isCompanyAdmin
      ? ob.adminScopeCompany
      : cleanDept
        ? `「${cleanDept}」`
        : ob.adminScopeDept
    return {
      persona: 'admin',
      badge: ob.adminBadge,
      title: f(ob.adminTitle, { scope: scopeText, name: cleanName }),
      greeting: f(ob.adminGreeting, { scope: scopeText, name: cleanName }),
      bannerText: f(ob.adminBanner, { scope: scopeText, name: cleanName }),
      bannerPrimaryLabel: ob.adminPrimaryLabel,
      bannerSecondaryLabel: ob.adminSecondaryLabel,
      bannerSecondaryKind: 'avatar',
      steps: [
        {
          key: 'admin.readiness',
          stepNo: '01',
          title: ob.adminStep1Title,
          subtitle: ob.adminStep1Subtitle,
          ctaLabel: ob.adminStep1Cta,
          actionKind: 'prompt',
          prompt: ob.adminStep1Prompt,
        },
        {
          key: 'admin.avatar_space',
          stepNo: '02',
          title: ob.adminStep2Title,
          subtitle: ob.adminStep2Subtitle,
          ctaLabel: ob.adminStep2Cta,
          actionKind: 'avatar',
          prompt: ob.adminStep2Prompt,
        },
        {
          key: 'admin.ai_seat',
          stepNo: '03',
          title: ob.adminStep3Title,
          subtitle: ob.adminStep3Subtitle,
          ctaLabel: ob.adminStep3Cta,
          actionKind: 'prompt',
          prompt: ob.adminStep3Prompt,
        },
      ],
    }
  }

  const deptLabel = cleanDept ? `「${cleanDept}」` : ob.deptFallback
  return {
    persona: 'employee',
    badge: ob.employeeBadge,
    title: f(ob.employeeTitle, { deptLabel, name: cleanName }),
    greeting: f(ob.employeeGreeting, { deptLabel, name: cleanName }),
    bannerText: f(ob.employeeBanner, { deptLabel, name: cleanName }),
    bannerPrimaryLabel: ob.employeePrimaryLabel,
    bannerSecondaryLabel: ob.employeeSecondaryLabel,
    bannerSecondaryKind: 'avatar',
    steps: [
      {
        key: 'employee.avatar',
        stepNo: '01',
        title: ob.employeeStep1Title,
        subtitle: ob.employeeStep1Subtitle,
        ctaLabel: ob.employeeStep1Cta,
        actionKind: 'avatar',
        prompt: ob.employeeStep1Prompt,
      },
      {
        key: 'employee.kb',
        stepNo: '02',
        title: ob.employeeStep2Title,
        subtitle: f(ob.employeeStep2Subtitle, { deptLabel }),
        ctaLabel: ob.employeeStep2Cta,
        actionKind: 'prompt',
        prompt: f(ob.employeeStep2Prompt, { deptLabel }),
      },
      {
        key: 'employee.collab',
        stepNo: '03',
        title: ob.employeeStep3Title,
        subtitle: ob.employeeStep3Subtitle,
        ctaLabel: ob.employeeStep3Cta,
        actionKind: 'prompt',
        prompt: ob.employeeStep3Prompt,
      },
    ],
  }
}
