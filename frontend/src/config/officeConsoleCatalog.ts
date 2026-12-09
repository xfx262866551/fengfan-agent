/**
 * 任务191/A102（决策 2&7）：个人控制台第二屏的功能卡片目录。
 *
 * 纪律：
 *  1. **名称沿用原菜单**（`titleKey` 直接引用既有 `menu.*` 键，不新造文案）；
 *  2. **不含「数字员工办公室」重复卡**——用户已经在办公室里；
 *  3. 无权限卡片**灰调 + 悬停提示所需角色**（`requiredRoleLabelKey`）；
 *  4. 共享同一份权限判定：`isAllowed` 接收一个只读的身份快照，
 *     避免组件里散落 `v-if="isCompanyAdmin || ..."` 的判断漂移。
 *
 * 任务 193 会把这里扩成 13 张完整业务卡（含内嵌面板/全屏/迷你窗形态），
 * 本任务先把**骨架与权限口径**定下来。
 */
import { getOfficeCatalogCopy } from '../i18n/officeCatalogCopy.ts'

/** 卡片可用的身份快照（由组件传入，便于单测直接构造）。 */
export interface ConsoleIdentity {
  isCompanyAdmin: boolean
  isDepartmentAdmin: boolean
  isSystemAdmin?: boolean
  role?: string
  hasRole: (role: 'viewer' | 'auditor' | 'contributor' | 'admin' | 'owner') => boolean
}

/**
 * 卡片打开形态（任务193/A104 / D4）。
 *
 *  - `panel`：办公室内嵌面板（高频、轻量，办公室留在后面）；
 *  - `fullscreen`：重型管理页全屏打开，同时挂载可一键返回的悬浮迷你窗。
 *
 * 三态（`panel` / `fullscreen` / 深链）共用同一个入口：控制台点卡片时按
 * `presentation` 决定行为，旧路由深链 100% 保持可达。
 */
export type ConsoleCardPresentation = 'panel' | 'fullscreen'
export type ConsoleCardGroup = 'workspace' | 'automation' | 'governance'

export interface ConsoleFeatureCard {
  /** 稳定键（单测与埋点用）。 */
  key: string
  /** 所属业务分组（供个人控制台清晰分区陈列）。 */
  group: ConsoleCardGroup
  /** i18n 文案键（沿用既有 `menu.*`）。 */
  labelKey: string
  /** 未登记时的中文兜底（灰度期可见）。 */
  fallbackLabel: string
  /** 卡片内直显的一句话通俗用途说明（解决用户不知该入口能做什么的问题）。 */
  capabilityTip: string
  /** 悬停气泡详述（说明核心场景与「让助手处理」效果）。 */
  detailTip: string
  /** TDesign 图标名。 */
  icon: string
  /** `/platform/<path>` 的 path 段。 */
  path: string
  /** 所需角色的 i18n 键。 */
  requiredRoleLabelKey: string
  fallbackRoleLabel: string
  /** 纯函数判定：给身份快照，返回是否可用。 */
  isAllowed: (identity: ConsoleIdentity) => boolean
  /** 打开形态（任务193）：内嵌面板或全屏+迷你窗。 */
  presentation: ConsoleCardPresentation
  /** 「让助手做」的引导词 i18n 键（未登记时用 fallbackPrompt）。 */
  assistantPromptKey: string
  fallbackPrompt: string
}

/** 角色判定的小工具：公司管理员恒通过；否则按最低角色。 */
function roleAtLeast(min: 'viewer' | 'admin' | 'owner') {
  return (identity: ConsoleIdentity): boolean => identity.hasRole(min)
}

/** 仅公司管理员。 */
function companyAdminOnly(identity: ConsoleIdentity): boolean {
  return identity.isCompanyAdmin
}

/**
 * 全部卡片。顺序刻意与「高频 → 低频」大致对齐（spec 不强制顺序）。
 *
 * 每张卡都对应一个**既有** `/platform/*` 路由——本任务只做入口，
 * 不做内嵌面板（那是任务 193）。
 */
export const consoleFeatureCards: ConsoleFeatureCard[] = [
  {
    key: 'knowledge-bases',
    group: 'workspace',
    labelKey: 'menu.knowledgeBase',
    fallbackLabel: '知识库',
    capabilityTip: '沉淀制度与业务资料，问答自动溯源',
    detailTip: '上传与管理公司/部门/个人文档库，助手回答时自动引用原文段落与页码，支持跨部门申请借调。',
    icon: 'book',
    path: 'knowledge-bases',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    // 高频：在办公室里就地看到知识库列表（R4.2/D4）。
    presentation: 'panel' as const,
    assistantPromptKey: 'officeShell.console.prompts.knowledgeBase',
    fallbackPrompt: '请列出当前我可访问的知识库与共享知识库概况，并告诉我如何快速检索制度或上传文档',
  },
  {
    key: 'agents',
    group: 'workspace',
    labelKey: 'menu.agents',
    fallbackLabel: '智能体',
    capabilityTip: '定制专属岗位助手并派驻部门工位',
    detailTip: '配置具备特定提示词、知识库范围与工具权限的岗位智能体，可设为部门共享并派驻到 3D 办公室工位。',
    icon: 'robot',
    path: 'agents',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.agents',
    fallbackPrompt: '请列出当前工作区可用的内置与自定义智能体清单，并简要说明各自擅长的办公场景',
  },
  {
    key: 'document-workflows',
    group: 'workspace',
    labelKey: 'menu.documentWorkflows',
    fallbackLabel: '文档工作流',
    capabilityTip: '按国标起草公文报告并在线送审',
    detailTip: '支持通知、请示、纪要等标准公文 AI 拟稿、版式校验、多级流转审批与归档入库。',
    icon: 'file',
    path: 'document-workflows',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'panel' as const,
    assistantPromptKey: 'officeShell.console.prompts.documentWorkflows',
    fallbackPrompt: '请查询当前工作区的公文工作流列表，汇总待审批和起草中的公文状态',
  },
  {
    key: 'my-collaboration',
    group: 'workspace',
    labelKey: 'menu.myCollaboration',
    fallbackLabel: '我的协同与批示',
    capabilityTip: '查收回复上级工作批示与交办事项',
    detailTip: '集中处理收到的工作批示、催办提醒与任务交办，一键标记已读、填写回执或交由助手拟写进展汇报。',
    icon: 'chat',
    path: 'my-collaboration',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'panel' as const,
    assistantPromptKey: 'officeShell.console.prompts.myCollaboration',
    fallbackPrompt: '请查看我的统一待办与收到的工作批示收件箱，汇总当前需要我跟进回复的事项',
  },
  {
    key: 'automations',
    group: 'automation',
    labelKey: 'menu.automations',
    fallbackLabel: '自动化',
    capabilityTip: '配置定时巡检、周报汇总与触发流',
    detailTip: '按 Cron 计划或事件自动执行日报汇总、数据巡检与通知推送，支持人工确认门禁与办公室工位可视化运行。',
    icon: 'time',
    path: 'automations',
    requiredRoleLabelKey: 'officeShell.console.roles.admin',
    fallbackRoleLabel: '管理员',
    isAllowed: roleAtLeast('admin'),
    presentation: 'panel' as const,
    assistantPromptKey: 'officeShell.console.prompts.automations',
    fallbackPrompt: '请列出我当前的定时自动化任务及待处理事项，并汇总各任务的启停与运行概况',
  },
  {
    key: 'workflows',
    group: 'automation',
    labelKey: 'menu.workflows',
    fallbackLabel: '工作流编排',
    capabilityTip: '拖拽编排多节点 Agent DAG、人工审批与子智能体协同',
    detailTip: '通过可视化画布串联大模型、知识库检索、外部库问数、条件分支、人工审批断点、Webhook 与子智能体协同节点，支持 SSE 实时追踪。',
    icon: 'fork',
    path: 'workflows',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.workflows',
    fallbackPrompt: '请查询当前工作区的可视化工作流编排列表，汇总各工作流的发布状态与触发方式',
  },
  {
    key: 'artifacts',
    group: 'workspace',
    labelKey: 'menu.artifacts',
    fallbackLabel: '产物',
    capabilityTip: '浏览下载会话生成的海报、表格与文档',
    detailTip: '统一归档你在对话中生成的品牌宣传海报、Word/PDF 公文草稿、图表与分析报告，支持在线预览与二次编辑。',
    icon: 'layers',
    path: 'artifacts',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.artifacts',
    fallbackPrompt: '请列出我最近在对话中生成的产物文件清单，并提供打开产物库入口',
  },
  {
    key: 'toolbox',
    group: 'automation',
    labelKey: 'toolbox.title',
    fallbackLabel: '工具箱',
    capabilityTip: '管理本地浏览器连接、内置技能包与 MCP 服务',
    detailTip: '连接本地浏览器供助手协同操作，管理员可同时启停企业技能包（Skills）与外部 MCP 工具服务。',
    icon: 'tools',
    path: 'toolbox',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.toolbox',
    fallbackPrompt: '看看工具箱里有哪些技能和 MCP 服务',
  },
  {
    key: 'operations',
    group: 'governance',
    labelKey: 'menu.operations',
    fallbackLabel: '运营统计',
    capabilityTip: '洞察团队问答活跃度、采纳率与效能',
    detailTip: '按部门与时间段查看知识问答频次、公文流转效率、模型调用趋势及成员活跃概况。',
    icon: 'chart',
    path: 'operations',
    requiredRoleLabelKey: 'officeShell.console.roles.deptAdmin',
    fallbackRoleLabel: '部门管理员',
    isAllowed: (identity) => identity.isCompanyAdmin || identity.isDepartmentAdmin,
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.operations',
    fallbackPrompt: '看一下本周的运营统计概况',
  },
  {
    key: 'external-data-sources',
    group: 'automation',
    labelKey: 'menu.externalDataSources',
    fallbackLabel: '数据中台',
    capabilityTip: '只读直连 OA/ERP 业务库实现自然语言问数',
    detailTip: '安全接入企业外部数据库与业务只读视图，支持在对话中直接用大白话查询经营指标、库存与审批台账。',
    icon: 'data',
    path: 'external-data-sources',
    requiredRoleLabelKey: 'officeShell.console.roles.companyAdmin',
    fallbackRoleLabel: '公司管理员',
    isAllowed: companyAdminOnly,
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.externalDataSources',
    fallbackPrompt: '数据中台现在接了哪些库',
  },
  {
    key: 'knowledge-quality',
    group: 'governance',
    labelKey: 'menu.knowledgeQuality',
    fallbackLabel: '知识质量治理',
    capabilityTip: '体检过期制度、零命中冷门文档与负反馈',
    detailTip: '自动识别长期未被检索、即将过期或被员工点踩的知识条目，闭环提升企业知识库准确率。',
    icon: 'filter',
    path: 'knowledge-quality',
    requiredRoleLabelKey: 'officeShell.console.roles.companyAdmin',
    fallbackRoleLabel: '公司管理员',
    isAllowed: companyAdminOnly,
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.knowledgeQuality',
    fallbackPrompt: '列出最近没人搜到的文档',
  },
  {
    key: 'health',
    group: 'governance',
    labelKey: 'menu.healthOverview',
    fallbackLabel: '平台健康体检',
    capabilityTip: '实时巡检模型池、存储队列与依赖状态',
    detailTip: '一览数据库、向量引擎、模型池节点健康度与后台解析队列负载，异常项支持一键自检诊断。',
    icon: 'heart',
    path: 'health',
    requiredRoleLabelKey: 'officeShell.console.roles.companyAdmin',
    fallbackRoleLabel: '公司管理员',
    isAllowed: companyAdminOnly,
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.health',
    fallbackPrompt: '平台现在健康吗，有没有异常',
  },
  {
    key: 'audit',
    group: 'governance',
    labelKey: 'system.globalSettings.audit.tabLabel',
    fallbackLabel: '审计日志',
    capabilityTip: '审阅全公司操作审计流水、导出与保留清理',
    detailTip: '追踪知识库借调、公文审批、人员离职调岗、模型配置及敏感操作留痕，支持 CSV/JSONL 合规导出。',
    icon: 'history',
    path: 'audit',
    requiredRoleLabelKey: 'officeShell.console.roles.admin',
    fallbackRoleLabel: '管理员 / 审计员',
    isAllowed: (identity) =>
      identity.role === 'auditor' ||
      identity.isCompanyAdmin ||
      Boolean(identity.isSystemAdmin) ||
      roleAtLeast('admin')(identity) ||
      (identity.role === undefined && identity.hasRole('auditor') && !identity.hasRole('contributor')),
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.audit',
    fallbackPrompt: '请查看最近的平台审计日志概况，汇总关键管理与安全事件',
  },
  {
    key: 'organizations',
    group: 'governance',
    labelKey: 'settings.departments',
    fallbackLabel: '部门管理',
    capabilityTip: '管理公司部门架构、管理者任命与跨部门借调审批',
    detailTip: '配置公司-部门两级组织架构、工位归属、部门管理者权限及知识库借调与入部审批。',
    icon: 'usergroup',
    path: 'settings?section=departments',
    requiredRoleLabelKey: 'officeShell.console.roles.deptAdmin',
    fallbackRoleLabel: '部门管理员',
    isAllowed: (identity) => identity.isCompanyAdmin || identity.isDepartmentAdmin,
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.organizations',
    fallbackPrompt: '列出公司现在的部门与人数',
  },
  {
    key: 'settings',
    group: 'governance',
    labelKey: 'menu.settings',
    fallbackLabel: '系统设置',
    capabilityTip: '配置模型池、预算配额、IM 同步与个人偏好',
    detailTip: '集中管理大模型接入密钥、租户 Token 配额、企微/飞书/钉钉组织同步、安全审计与个人账号设置。',
    icon: 'setting',
    path: 'settings',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: (identity) =>
      identity.role === '' || identity.role === undefined || roleAtLeast('viewer')(identity),
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.settings',
    fallbackPrompt: '我可以在系统设置里配置什么',
  },
]

/** Locale-aware group meta. */
export function getConsoleGroupMeta(locale?: string): ReadonlyArray<{ key: ConsoleCardGroup; title: string; hint: string }> {
  const copy = getOfficeCatalogCopy(locale)
  return (['workspace', 'automation', 'governance'] as const).map((key) => ({
    key,
    title: copy.console.groups[key]?.title ?? key,
    hint: copy.console.groups[key]?.hint ?? '',
  }))
}

/** Backward-compatible default (zh-CN in Node). */
export const CONSOLE_GROUP_META: ReadonlyArray<{
  key: ConsoleCardGroup
  title: string
  hint: string
}> = getConsoleGroupMeta()

/** Locale-aware console feature cards with translated fallback text. */
export function getConsoleFeatureCards(locale?: string): ConsoleFeatureCard[] {
  const copy = getOfficeCatalogCopy(locale)
  return consoleFeatureCards.map((card) => {
    const cardCopy = copy.console.cards[card.key]
    if (!cardCopy) return card
    return {
      ...card,
      fallbackLabel: cardCopy.fallbackLabel,
      capabilityTip: cardCopy.capabilityTip,
      detailTip: cardCopy.detailTip,
      fallbackRoleLabel: cardCopy.fallbackRoleLabel,
      fallbackPrompt: cardCopy.fallbackPrompt,
    }
  })
}

/** 目录里**不得**出现的卡（自检用：办公室自己不该再出现一次）。 */
export const forbiddenConsoleCardPaths = ['office'] as const
