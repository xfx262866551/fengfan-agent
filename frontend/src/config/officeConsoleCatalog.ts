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

/** 卡片可用的身份快照（由组件传入，便于单测直接构造）。 */
export interface ConsoleIdentity {
  isCompanyAdmin: boolean
  isDepartmentAdmin: boolean
  hasRole: (role: 'viewer' | 'contributor' | 'admin' | 'owner') => boolean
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

export interface ConsoleFeatureCard {
  /** 稳定键（单测与埋点用）。 */
  key: string
  /** i18n 文案键（沿用既有 `menu.*`）。 */
  labelKey: string
  /** 未登记时的中文兜底（灰度期可见）。 */
  fallbackLabel: string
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
    labelKey: 'menu.knowledgeBase',
    fallbackLabel: '知识库',
    icon: 'zhishiku',
    path: 'knowledge-bases',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    // 高频：在办公室里就地看到知识库列表（R4.2/D4）。
    presentation: 'panel' as const,
    assistantPromptKey: 'officeShell.console.prompts.knowledgeBase',
    fallbackPrompt: '帮我找一下公司制度里关于这件事的规定',
  },
  {
    key: 'agents',
    labelKey: 'menu.agents',
    fallbackLabel: '智能体',
    icon: 'agent',
    path: 'agents',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.agents',
    fallbackPrompt: '有哪些智能体能帮我处理这类任务',
  },
  {
    key: 'document-workflows',
    labelKey: 'menu.documentWorkflows',
    fallbackLabel: '文档工作流',
    icon: 'file',
    path: 'document-workflows',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'panel' as const,
    assistantPromptKey: 'officeShell.console.prompts.documentWorkflows',
    fallbackPrompt: '列出等我审批的公文',
  },
  {
    key: 'my-collaboration',
    labelKey: 'menu.myCollaboration',
    fallbackLabel: '我的协同与批示',
    icon: 'chat',
    path: 'my-collaboration',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'panel' as const,
    assistantPromptKey: 'officeShell.console.prompts.myCollaboration',
    fallbackPrompt: '列出等我处理的事项和待回复的批示',
  },
  {
    key: 'automations',
    labelKey: 'menu.automations',
    fallbackLabel: '自动化',
    icon: 'automation',
    path: 'automations',
    requiredRoleLabelKey: 'officeShell.console.roles.admin',
    fallbackRoleLabel: '管理员',
    isAllowed: roleAtLeast('admin'),
    presentation: 'panel' as const,
    assistantPromptKey: 'officeShell.console.prompts.automations',
    fallbackPrompt: '列出等我授权的自动化运行',
  },
  {
    key: 'artifacts',
    labelKey: 'menu.artifacts',
    fallbackLabel: '产物',
    icon: 'artifact',
    path: 'artifacts',
    requiredRoleLabelKey: 'officeShell.console.roles.admin',
    fallbackRoleLabel: '管理员',
    isAllowed: roleAtLeast('admin'),
    // 产物库是带文件列表与大预览的重型页，塞进内嵌面板只能看到一个空壳；
    // 走全屏并挂迷你窗，用户一键就能回办公室。
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.artifacts',
    fallbackPrompt: '列出我最近生成的产物',
  },
  {
    key: 'toolbox',
    labelKey: 'toolbox.title',
    fallbackLabel: '工具箱',
    icon: 'toolbox',
    path: 'toolbox',
    requiredRoleLabelKey: 'officeShell.console.roles.admin',
    fallbackRoleLabel: '管理员',
    isAllowed: roleAtLeast('admin'),
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.toolbox',
    fallbackPrompt: '看看工具箱里有哪些技能和 MCP 服务',
  },
  {
    key: 'operations',
    labelKey: 'menu.operations',
    fallbackLabel: '运营统计',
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
    labelKey: 'menu.externalDataSources',
    fallbackLabel: '数据中台',
    icon: 'database',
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
    labelKey: 'menu.knowledgeQuality',
    fallbackLabel: '知识质量治理',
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
    labelKey: 'menu.healthOverview',
    fallbackLabel: '平台健康体检',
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
    key: 'organizations',
    labelKey: 'menu.organizations',
    fallbackLabel: '组织架构',
    icon: 'organization',
    path: 'organizations',
    requiredRoleLabelKey: 'officeShell.console.roles.companyAdmin',
    fallbackRoleLabel: '公司管理员',
    isAllowed: companyAdminOnly,
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.organizations',
    fallbackPrompt: '列出公司现在的部门与人数',
  },
  {
    key: 'settings',
    labelKey: 'menu.settings',
    fallbackLabel: '系统设置',
    icon: 'setting',
    path: 'settings',
    requiredRoleLabelKey: 'officeShell.console.roles.viewer',
    fallbackRoleLabel: '成员',
    isAllowed: roleAtLeast('viewer'),
    presentation: 'fullscreen' as const,
    assistantPromptKey: 'officeShell.console.prompts.settings',
    fallbackPrompt: '我可以在系统设置里配置什么',
  },
]

/** 目录里**不得**出现的卡（自检用：办公室自己不该再出现一次）。 */
export const forbiddenConsoleCardPaths = ['office'] as const
