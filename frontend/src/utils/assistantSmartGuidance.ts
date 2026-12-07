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

export function visiblePromptTemplates(identity: GuidanceIdentity): SmartPromptTemplate[] {
  const canWrite = hasContributorGuidanceAccess(identity)
  return SMART_PROMPT_TEMPLATES.filter(
    (tpl) => (!tpl.minAdmin || identity.isAdmin) && (!tpl.minContributor || canWrite),
  )
}

export function composeGuidedPrompt(
  templateKey: SmartTemplateKey,
  values: Record<string, string>,
  topic: string,
  targetName?: string,
): string {
  const cleanTopic = topic.trim()
  const atPrefix = targetName ? `@${targetName} ` : ''
  switch (templateKey) {
    case 'docs.submit': {
      const docType = values.docType || '通知公告'
      const style = values.style || '标准公文（GB/T 9704）'
      return cleanTopic
        ? `${atPrefix}请按【${style}】要求起草一份【${docType}】并进入公文审批流程，核心事由与要点：${cleanTopic}`
        : `${atPrefix}请按【${style}】要求帮我起草一份【${docType}】并进入公文审批流程，请先列出所需关键要素供我确认。`
    }
    case 'office.directive': {
      const kind = values.directiveKind || '任务交办'
      const deadline = values.deadline || '今日内反馈'
      const who = targetName ? `@${targetName}` : '本部门相关同事'
      return cleanTopic
        ? `请帮我向 ${who} 下发一条【${kind}】批示（反馈时效：${deadline}），具体要求：${cleanTopic}`
        : `请帮我拟定一条发给 ${who} 的【${kind}】批示（反馈时效：${deadline}），结合当前部门工作态势给出建议措辞。`
    }
    case 'ai.delegate': {
      const taskType = values.taskType || '资料检索与综述'
      const deliverable = values.deliverable || '结构化要点清单'
      const who = targetName ? `共享 AI 数字员工 @${targetName}` : '本部门共享 AI 数字员工'
      return cleanTopic
        ? `请向${who}创建一条【${taskType}】指令（期望产出：${deliverable}），任务内容：${cleanTopic}`
        : `请帮我梳理适合派发给${who}的【${taskType}】任务清单（期望产出：${deliverable}）。`
    }
    case 'kb.ask': {
      const format = values.format || '结论 + 制度原文依据'
      const scope = targetName ? `基于知识库 @${targetName}，` : '请检索我可见的企业与部门知识库，'
      return cleanTopic
        ? `${scope}以【${format}】形式回答：${cleanTopic}`
        : `${scope}盘点核心制度目录，并以【${format}】形式总结高频业务问答要点。`
    }
  }
}

/** 生成办公室顶部实时智能态势简报与一键跟进动作。 */
export function buildSmartBriefing(input: OfficeGuidanceInput): SmartBriefing {
  if (input.isUnassigned) {
    return {
      tone: 'warning',
      badge: '入驻引导',
      summary: '当前处于临时接待工位，加入部门空间后即可解锁团队知识库与协同工位',
      actionLabel: '如何加入部门？',
      actionPrompt: '我现在处于待分配接待区，请告诉我申请加入部门或联系管理员分配工位的具体步骤。',
    }
  }

  // 1. 用户主动用 `@` 锁定了协作对象或知识库时，优先给出针对该对象的精准智能动作
  if (input.selectedMention) {
    const m = input.selectedMention
    if (m.kind === 'ai_seat') {
      return {
        tone: 'ai',
        badge: 'AI 派单引导',
        summary: `已选定共享 AI 工位「${m.name}」，可下发受控任务并在线确认执行`,
        actionLabel: '配置派单槽位',
        actionPrompt: `请向共享 AI 数字员工 @${m.name} 派发一项资料整理任务`,
        templateKey: 'ai.delegate',
      }
    }
    if (m.kind === 'knowledgeBase') {
      return {
        tone: 'brand',
        badge: '知识循证',
        summary: `已关联知识库《${m.name}》，助手将优先基于该库原文依据作答`,
        actionLabel: '循证提问模板',
        actionPrompt: `基于知识库 @${m.name}，总结核心业务规范与高频注意事项`,
        templateKey: 'kb.ask',
      }
    }
    if (m.kind === 'colleague') {
      if (input.identity.isAdmin) {
        return {
          tone: 'brand',
          badge: '定向协同',
          summary: `已点名同事 @${m.name}${m.detail ? `（${m.detail}）` : ''}，可一键交办或督办事项`,
          actionLabel: '定制批示内容',
          actionPrompt: `请帮我给 @${m.name} 下发一条工作批示`,
          templateKey: 'office.directive',
        }
      }
      return {
        tone: 'info',
        badge: '同僚协作',
        summary: `已关联本部门同事 @${m.name}，可结合部门共享知识库准备协作资料`,
        actionLabel: '生成协作提纲',
        actionPrompt: `我准备与同事 @${m.name} 协同推进近期工作，请结合本部门知识库帮我梳理一份沟通与资料清单。`,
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
        badge: 'AI 数字员工',
        summary: `当前聚焦「${seat.userName}」工位，支持发起受控协同指令`,
        actionLabel: '一键派发任务',
        actionPrompt: `请向共享 AI 数字员工 @${seat.userName} 创建一条资料汇总指令`,
        templateKey: 'ai.delegate',
      }
    }
    if (input.identity.isAdmin && (seat.pendingDirectiveCount ?? 0) > 0) {
      return {
        tone: 'warning',
        badge: '待办督办',
        summary: `${seat.userName} 当前有 ${seat.pendingDirectiveCount} 条待反馈批示尚未闭环`,
        actionLabel: '生成跟进提醒',
        actionPrompt: `请查看同事 @${seat.userName} 当前未闭环的待回复批示概况，并帮我拟一条温和清晰的进度跟进批示。`,
      }
    }
  }

  // 3. 管理员视角下团队存在未反馈批示：主动浮出督办提醒！
  if (input.identity.isAdmin && input.pendingMembers.length > 0) {
    const totalPending = input.pendingMembers.reduce((acc, item) => acc + item.count, 0)
    const first = input.pendingMembers[0]!
    const whoText =
      input.pendingMembers.length > 1
        ? `${first.userName} 等 ${input.pendingMembers.length} 位成员`
        : first.userName
    return {
      tone: 'warning',
      badge: `待反馈 ×${totalPending}`,
      summary: `实时态势：${whoText}共有 ${totalPending} 条待回复批示待跟进`,
      actionLabel: '一键盘点跟进',
      actionPrompt: `总结当前尚未回复的 ${totalPending} 条工作批示（含 ${first.userName}），按优先级给出跟进建议。`,
    }
  }

  // 4. 单部门工作室情境 vs 园区总览情境
  if (input.campusView === 'department' && input.deptName) {
    return {
      tone: 'brand',
      badge: input.deptName,
      summary: `室内实时在岗：共 ${input.totalMembers} 席 · ${input.workingMembers} 席活跃推进中`,
      actionLabel: '生成部门晨会简报',
      actionPrompt: `结合「${input.deptName}」当前人员在岗态势与我的待办事项，帮我生成一份今日工作重点简报。`,
    }
  }

  return {
    tone: 'info',
    badge: '总部沙盘',
    summary: `全园区实时态势：共 ${input.totalMembers} 席（${input.workingMembers} 席推进中${input.aiSeatCount > 0 ? ` · 含 AI 工位 ${input.aiSeatCount} 席` : ''}）`,
    actionLabel: input.identity.isCompanyAdmin ? '全公司态势总览' : '查看我的今日待办',
    actionPrompt: input.identity.isCompanyAdmin
      ? '请汇总全公司各部门当前在岗工作态势、待审批公文与待回复批示概况。'
      : '列出等我处理的协同事项、待回复批示与今日优先任务建议。',
  }
}

/** 随角色、分区与选中对象动态编排底部快捷引导胶囊（最多 5 枚，高价值置顶）。 */
export function buildContextualQuickActions(input: OfficeGuidanceInput): QuickGuidanceChip[] {
  if (input.isUnassigned) {
    return [
      {
        key: 'unassigned.join',
        label: '如何加入部门空间',
        prompt: '请告诉我如何申请加入部门空间并获取团队知识库权限。',
        highlight: true,
      },
      {
        key: 'unassigned.capabilities',
        label: '当前可用功能说明',
        prompt: '在未分配部门之前，我可以使用哪些个人功能？',
      },
    ]
  }

  const chips: QuickGuidanceChip[] = []
  const deptLabel =
    input.campusView === 'department' && input.deptName ? `「${input.deptName}」` : '团队'

  // 1. 若点名了特定对象，优先插入与该对象强绑定的快捷胶囊
  if (input.selectedMention?.kind === 'colleague') {
    const name = input.selectedMention.name
    if (input.identity.isAdmin) {
      chips.push({
        key: 'ctx.directive_target',
        label: `给 @${name} 下批示`,
        prompt: `帮我向 @${name} 下发一条工作批示`,
        templateKey: 'office.directive',
        highlight: true,
      })
    }
    chips.push({
      key: 'ctx.colleague_collab',
      label: `与 @${name} 协同准备`,
      prompt: `请结合可见知识库，帮我整理与 @${name} 对接工作的要点清单。`,
    })
  } else if (input.selectedMention?.kind === 'ai_seat') {
    const name = input.selectedMention.name
    chips.push({
      key: 'ctx.ai_delegate',
      label: `向 @${name} 派单`,
      prompt: `请向共享 AI 数字员工 @${name} 创建一条受控指令`,
      templateKey: 'ai.delegate',
      highlight: true,
    })
  } else if (input.selectedMention?.kind === 'knowledgeBase') {
    const name = input.selectedMention.name
    chips.push({
      key: 'ctx.kb_ask',
      label: `查《${name}》规范`,
      prompt: `基于知识库 @${name} 检索核心制度并附原文依据`,
      templateKey: 'kb.ask',
      highlight: true,
    })
  }

  // 2. 常规角色与场景核心动作（带智能填空入口）
  chips.push({
    key: 'scene.status',
    label: input.campusView === 'department' && input.deptName ? `盘点${input.deptName}态势` : '查看团队态势',
    prompt: `总结一下${deptLabel}当前的工作态势与优先关注事项`,
  })

  if (input.identity.isAdmin) {
    chips.push({
      key: 'tpl.directive',
      label: '下发工作批示',
      prompt: '帮我给部门同事下发一条结构化批示',
      templateKey: 'office.directive',
    })
  } else {
    chips.push({
      key: 'scene.my_todos',
      label: '看我的协同与批示',
      prompt: '列出等我处理的事项和待回复的批示，并帮我拟定回复草稿',
    })
  }

  if (hasContributorGuidanceAccess(input.identity)) {
    chips.push({
      key: 'tpl.doc_submit',
      label: '起草公文',
      prompt: '帮我起草一份标准公文并进入审批',
      templateKey: 'docs.submit',
    })
  } else {
    chips.push({
      key: 'scene.doc_read',
      label: '查阅公文规范',
      prompt: '检索可见知识库中的公文格式与审批流程规范',
      templateKey: 'kb.ask',
    })
  }

  if (input.identity.isAdmin) {
    chips.push({
      key: 'scene.doc_review',
      label: '审批待审公文',
      prompt: '列出待我审批的公文，并帮我逐条提炼审阅要点与合规风险',
    })
  } else {
    chips.push({
      key: 'tpl.ai_delegate',
      label: '指派 AI 员工',
      prompt: '向本部门共享 AI 数字员工派发受控任务',
      templateKey: 'ai.delegate',
    })
  }

  chips.push({
    key: 'tpl.kb_ask',
    label: '制度问答',
    prompt: '检索可见知识库并附制度依据作答',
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
): LiveDraftHint | null {
  const q = draft.trim()
  if (!q || q.startsWith('/') || /(?:^|\s)@[^\s]*$/.test(q)) return null

  if (/公文|通知|请示|纪要|红头|发文|报告|方案/.test(q)) {
    if (hasContributorGuidanceAccess(identity)) {
      return {
        label: '识别到公文写作意图：点此展开「文种 + 文风」智能填空引导',
        templateKey: 'docs.submit',
      }
    }
    return {
      label: '当前为只读视角：点此启用「结论 + 制度原文依据」检索公文规范',
      templateKey: 'kb.ask',
    }
  }
  if (identity.isAdmin && /批示|督办|催办|交办|派单给|跟进/.test(q)) {
    return {
      label: '识别到工作交办意图：点此展开「批示类型 + 时效」结构化模板',
      templateKey: 'office.directive',
    }
  }
  if (/数字员工|AI工位|AI员工|自动汇总|巡检/.test(q)) {
    return {
      label: '识别到 AI 协同派单意图：点此配置共享 AI 数字员工任务槽位',
      templateKey: 'ai.delegate',
    }
  }
  if (/报销|差旅|采购|考勤|年假|制度|规范|流程|怎么申请/.test(q)) {
    return {
      label: '识别到企业制度查询：点此启用「结论 + 制度原文依据」循证问答',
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
}): EnterpriseWelcomeResult | null {
  const { routeName, isUnassigned, pageContext: ctx, identity } = params

  if (ctx?.page === 'office_collaboration' || routeName === 'officeCollaboration') {
    if (isUnassigned) {
      return {
        description:
          '你当前位于临时接待工位，尚未归属任何业务部门。我可以先帮你了解入驻申请流程、权限边界，以及获批入驻后将解锁的部门知识库与 AI 数字员工能力。',
        starters: [
          '我现在处于待分配接待区，如何申请加入所属部门？',
          '入驻部门批准后，我将解锁哪些数字办公室与知识库能力？',
          '在未分配部门之前，我可以先完成哪些个人设置与准备？',
        ],
      }
    }
    if (ctx?.officeSeatUserId && ctx.officeSeatName) {
      const isAI = (ctx.officeSeatKind ?? 'human') !== 'human'
      if (isAI) {
        return {
          description: `已关联共享 AI 数字员工「${ctx.officeSeatName}」。你可以直接以本人身份向该工位创建受控指令，在线确认后自动执行。`,
          starters: [
            `向 @${ctx.officeSeatName} 派发一项部门资料检索与要点汇总任务`,
            `查看共享 AI 工位「${ctx.officeSeatName}」近期的公开执行统计`,
            '共享 AI 数字员工的在线确认与权限边界是如何保障安全的？',
          ],
        }
      }
      if (identity.isAdmin) {
        return {
          description: `已聚焦同事「${ctx.officeSeatName}」${ctx.officeDeptName ? `（${ctx.officeDeptName}）` : ''}。你可以查看其公开工作态势、下发工作批示或核对未闭环事项。`,
          starters: [
            `帮我向 @${ctx.officeSeatName} 下发一条今日优先的工作批示`,
            `查看 @${ctx.officeSeatName} 近期的工作推进与待反馈批示概况`,
            `结合部门知识库梳理与 @${ctx.officeSeatName} 相关的业务协作要点`,
          ],
        }
      }
      return {
        description: `正在查看同事「${ctx.officeSeatName}」的公开在岗态势。你可以结合本部门共享知识库准备协作资料或查看自己的待办事项。`,
        starters: [
          `结合本部门知识库整理一份与 @${ctx.officeSeatName} 对接工作的资料提纲`,
          '列出等我处理的协同事项和待回复批示',
          '检索本部门常用工作规范与流程模板',
        ],
      }
    }

    if (ctx?.officeCampusView === 'department' && ctx.officeDeptName) {
      const dept = ctx.officeDeptName
      const canWrite = hasContributorGuidanceAccess(identity)
      return {
        description: `当前位于「${dept}」数字工作室。助手已感知本部门公开态势，可协助盘点进度、${canWrite ? '起草公文、' : ''}检索部门知识库或派发任务。`,
        starters: identity.isAdmin
          ? [
              `总结「${dept}」当前人员在岗态势与待回复批示`,
              `帮我起草一份面向「${dept}」的工作通知公文并提交审批`,
              `列出待我审批的公文与待授权的自动化运行`,
            ]
          : canWrite
            ? [
                '列出等我处理的事项和待回复的批示',
                `检索「${dept}」共享知识库中的核心业务制度与流程`,
                '帮我按标准公文格式起草一份工作请示报告',
              ]
            : [
                '列出等我处理的事项和待回复的批示',
                `检索「${dept}」共享知识库中的核心业务制度与流程`,
                '总结本部门当前的人员在岗工作态势',
              ],
      }
    }

    const canWriteOffice = hasContributorGuidanceAccess(identity)
    return {
      description: identity.isCompanyAdmin
        ? '当前位于企业数字办公室总部沙盘。我可以帮你巡检各部门工作态势、督办批示、审批公文或诊断知识库与运营指标。'
        : canWriteOffice
          ? '欢迎回到数字办公室。我可以帮你处理待办批示、循证检索企业知识库、起草标准公文或调度部门共享 AI 数字员工。'
          : '欢迎回到数字办公室。我可以帮你查看协同待办、循证检索企业知识库或查询本月模型配额用量。',
      starters: identity.isCompanyAdmin
        ? [
            '汇总全公司各部门当前工作态势与待反馈批示概况',
            '列出待我审批的公文，并逐条提炼核心审阅要点',
            '看一下本周全公司 AI 运营统计与零命中知识缺口',
          ]
        : canWriteOffice
          ? [
              '列出等我处理的协同事项和待回复批示',
              '帮我按 GB/T 9704 规范起草一份通知公文并提交审批',
              '我这个月用了多少模型 Token 配额？',
            ]
          : [
              '列出等我处理的协同事项和待回复批示',
              '检索我可见的企业与部门知识库核心制度目录',
              '我这个月用了多少模型 Token 配额？',
            ],
    }
  }

  switch (routeName) {
    case 'myCollaboration':
      return {
        description: '这里汇总了发给你的上级批示、协同待办与借调授权提醒。我可以帮你梳理优先级或直接拟定批示回复草稿。',
        starters: [
          '列出我当前所有未回复的批示，按紧急程度排序并给出回复建议',
          '帮我针对最新一条待办批示起草一段简明务实的进展回复',
          '查看我近期已闭环的协同事项记录',
        ],
      }
    case 'documentWorkflows': {
      const canWriteDoc = hasContributorGuidanceAccess(identity)
      return {
        description: canWriteDoc
          ? '当前位于公文与文档工作流中心。我可以按企业标准格式为你起草公文送审，或辅助提炼待审公文的合规风险点。'
          : '当前位于公文与文档工作流中心（只读视角）。我可以协助你查询可见公文的流转状态或检索企业公文格式规范。',
        starters: identity.isAdmin
          ? [
              '列出当前待我审批的公文，逐份总结核心诉求与合规要点',
              '帮我起草一份标准部门工作通知公文并提交审批流',
              '核查近期公文流转中有哪些被退回修改的记录及原因',
            ]
          : canWriteDoc
            ? [
                '帮我按标准公文要素起草一份项目立项请示并进入审批',
                '查看我提交的公文当前处于哪个审批节点',
                '起草正式通知公告时需要包含哪些标准格式要素？',
              ]
            : [
                '查看当前我可见的公文审批流转状态',
                '检索企业正式通知公告的标准格式要素与制度规范',
                '列出等我处理的协同事项和待回复批示',
              ],
      }
    }
    case 'knowledgeQuality':
      return {
        description: '当前位于知识质量治理台。我可以协助分析员工点踩反馈根因、定位过期失效文档，并识别高频搜索但零命中的知识盲区。',
        starters: [
          '列出最近高频被搜但零命中的词条，建议优先补充哪些制度文档？',
          '汇总当前待处理的回答点踩反馈，归纳主要问题类型',
          '排查近期即将到期或需要复审更新的企业知识文档',
        ],
      }
    case 'operationsStats':
      return {
        description: '当前位于企业运营与 FinOps 消耗看板。我可以帮你解读各部门活跃度、检索命中率趋势及模型预算配额使用水位。',
        starters: [
          '总结本周企业整体问答活跃度、命中率与高效协同亮点',
          '查看各部门本月的 Token 预算消耗占比与异常波动情况',
          '结合问答质量指标，给出提升团队知识库利用率的改进建议',
        ],
      }
    case 'externalDataSources':
      return {
        description: '当前位于外部数据源与 OA/ERP 只读连接器管理台。我可以协助梳理表白名单同步策略、排查连接状态或验证数据检索链路。',
        starters: [
          '检查当前已接入外部数据源的连接健康状态与最近同步结果',
          '企业接入 OA / ERP 只读数据源时如何配置安全的表字段白名单？',
          '如何把同步进来的外部业务数据与部门知识库结合用于智能问答？',
        ],
      }
    case 'healthOverview':
      return {
        description: '当前位于平台健康体检中心。我可以帮你巡检核心存储、模型池容灾节点、异步队列水位与外部依赖连通性。',
        starters: [
          '全面解读当前平台各核心组件与模型池节点的健康体检状态',
          '如果某个主模型节点响应变慢，容灾模型池是如何自动熔断切换的？',
          '检查当前异步解析队列与向量检索服务是否存在积压或告警',
        ],
      }
    case 'auditLog':
      return {
        description: '当前位于企业安全审计台账。我可以协助检索关键权限变更、越权拦截事件、敏感文档导出与批示流转记录。',
        starters: [
          '查看最近发生的关键管理操作与安全审计事件摘要',
          '排查近期是否有越权访问拒绝（rbac.access_denied）记录',
          '汇总近期知识库导出与跨部门授权相关的审计轨迹',
        ],
      }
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
}): NewAccountOnboardingDialogue {
  const cleanName = (params.userName || '').trim() || '新同事'
  const cleanDept = (params.deptName || '').trim()

  if (params.isUnassigned) {
    return {
      persona: 'unassigned',
      badge: '新号入驻向导',
      title: `你好，${cleanName} · 欢迎来到数字办公室`,
      greeting: `你好，${cleanName}！账号已登录成功，你当前位于临时接待工位。提交所属部门的入驻申请并获批后，即可解锁 3D 部门空间、团队共享知识库与 AI 数字员工。建议按以下 3 步开启体验：`,
      bannerText: `你好，${cleanName}！当前处于接待区，可快速申请入部或开启对话`,
      bannerPrimaryLabel: '开启入驻引导对话',
      bannerSecondaryLabel: '立即申请加入部门',
      bannerSecondaryKind: 'navigate',
      bannerSecondaryTarget: '/onboarding/workspace',
      steps: [
        {
          key: 'unassigned.apply',
          stepNo: '01',
          title: '提交部门入驻申请',
          subtitle: '选择所属业务部门并填写备注，管理员批准后自动开通部门工位与个人知识库。',
          ctaLabel: '前往选择部门',
          actionKind: 'navigate',
          targetPath: '/onboarding/workspace',
          prompt: '请告诉我申请加入所属部门的具体步骤，以及审核通过后如何刷新进入部门空间。',
        },
        {
          key: 'unassigned.tour_chat',
          stepNo: '02',
          title: '首轮对话：了解入驻流程与解锁能力',
          subtitle: '让助手用清单说明待分配状态的边界，以及入驻后可用的知识库、批示与 AI 工位能力。',
          ctaLabel: '发起引导对话',
          actionKind: 'prompt',
          prompt:
            '我是刚登录尚未分配部门的新账号，请用简明清单告诉我：如何申请加入部门？获批入驻后我将解锁哪些数字办公室与知识库能力？',
        },
        {
          key: 'unassigned.profile',
          stepNo: '03',
          title: '完善个人资料与界面偏好',
          subtitle: '确认显示昵称、语言与深浅色主题设置，提前做好入驻准备。',
          ctaLabel: '打开个人设置',
          actionKind: 'navigate',
          targetPath: '/platform/settings?section=userprofile',
          prompt: '在未分配部门之前，我可以先在个人设置里完善哪些资料与偏好？',
        },
      ],
    }
  }

  if (params.identity.isCompanyAdmin || params.identity.isDepartmentAdmin || params.identity.isAdmin) {
    const scopeText = params.identity.isCompanyAdmin
      ? '全公司'
      : cleanDept
        ? `「${cleanDept}」`
        : '本部门'
    return {
      persona: 'admin',
      badge: '管理员首轮向导',
      title: `欢迎主理${scopeText}，${cleanName}`,
      greeting: `你好，${cleanName}！欢迎进入${scopeText}数字办公室。我是你的专属 AI 筹建助手，可以陪你通过对话一步步体检模型与知识库就绪度、定制 3D 空间与角色形象，并派驻团队首位共享 AI 数字员工：`,
      bannerText: `欢迎主理${scopeText}，${cleanName}！一键开启首轮对话，体检模型与空间`,
      bannerPrimaryLabel: '开启管理员引导对话',
      bannerSecondaryLabel: '挑选我的 3D 形象',
      bannerSecondaryKind: 'avatar',
      steps: [
        {
          key: 'admin.readiness',
          stepNo: '01',
          title: '首轮对话：诊断模型与知识库就绪度',
          subtitle: '自动核查对话 / 向量模型连通状态与部门知识库覆盖情况，生成优先初始化清单。',
          ctaLabel: '让助手一键体检',
          actionKind: 'prompt',
          prompt:
            '我刚进入数字办公室管理岗位，请帮我诊断当前工作区的模型配置、部门空间与知识库就绪概况，并给出优先完成的 3 项初始化建议。',
        },
        {
          key: 'admin.avatar_space',
          stepNo: '02',
          title: '认领我的 3D 手办 / 治愈萌宠形象',
          subtitle: '挑选 10 款设计师手办或 9 款全新 Blender 精雕治愈萌宠，在 3D 园区中快速锁定自己。',
          ctaLabel: '挑选我的 3D 形象',
          actionKind: 'avatar',
          prompt:
            '请告诉我如何在数字办公室切换个人 3D 形象、配置 8 套部门建筑空间模板以及审批新成员入驻。',
        },
        {
          key: 'admin.ai_seat',
          stepNo: '03',
          title: '派驻共享 AI 数字员工与试发协同批示',
          subtitle: '将共享智能体或定时巡检自动化上架到部门 3D 工位，开启全员 @点名 协同。',
          ctaLabel: '开启建站引导对话',
          actionKind: 'prompt',
          prompt:
            '请列出当前工作区可用的智能体与定时自动化概况，并教我如何把共享 AI 数字员工派驻到部门 3D 工位、高效协同处理团队公文与批示。',
        },
      ],
    }
  }

  const deptLabel = cleanDept ? `「${cleanDept}」` : '团队'
  return {
    persona: 'employee',
    badge: '新同事入驻向导',
    title: `欢迎入驻${deptLabel}，${cleanName}`,
    greeting: `欢迎加入${deptLabel}，${cleanName}！我是你的随身企业 AI 助手。你可以随时在下方输入框用自然语言查制度、看批示或 @点名 部门共享 AI 数字员工。先挑一项开启你的首轮入驻引导对话吧：`,
    bannerText: `欢迎入职${deptLabel}，${cleanName}！1 分钟熟悉办公并定制 3D 萌宠形象`,
    bannerPrimaryLabel: '开启入驻引导对话',
    bannerSecondaryLabel: '挑选我的 3D 形象',
    bannerSecondaryKind: 'avatar',
    steps: [
      {
        key: 'employee.avatar',
        stepNo: '01',
        title: '认领工位专属 3D 手办 / 治愈萌宠',
        subtitle: '从 10 款设计师手办与 9 款全新 Blender 精雕治愈萌宠（柴犬/卡皮巴拉/小熊猫等）中挑一个代表自己。',
        ctaLabel: '挑选 3D 形象',
        actionKind: 'avatar',
        prompt: '请告诉我如何在数字办公室更换自己的 3D 角色形象，以及如何定位我和同部门同事的工位。',
      },
      {
        key: 'employee.kb',
        stepNo: '02',
        title: '首轮对话：盘点新人必读知识与办事规范',
        subtitle: `检索${deptLabel}与公司共享知识库目录，快速掌握报销、请假与业务流程依据。`,
        ctaLabel: '让助手带我熟悉',
        actionKind: 'prompt',
        prompt: `我是刚入驻${deptLabel}的新同事，请帮我盘点当前我可访问的企业与部门共享知识库目录，并总结新人最常用的核心制度与办事流程。`,
      },
      {
        key: 'employee.collab',
        stepNo: '03',
        title: '首轮对话：查看待办批示与 @点名 技巧',
        subtitle: '检查是否有上级交办事项，顺手掌握 @点名 同事/AI 员工与 /快捷指令 用法。',
        ctaLabel: '体验协同引导对话',
        actionKind: 'prompt',
        prompt:
          '请帮我查看当前是否有发给我的工作批示或协同待办，并用 3 条简明示例教我如何在数字办公室用 @点名（同事、共享 AI 员工、知识库）和 /业务指令 高效办公。',
      },
    ],
  }
}
