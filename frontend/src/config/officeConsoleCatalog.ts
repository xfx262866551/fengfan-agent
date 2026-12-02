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
  },
]

/** 目录里**不得**出现的卡（自检用：办公室自己不该再出现一次）。 */
export const forbiddenConsoleCardPaths = ['office'] as const
