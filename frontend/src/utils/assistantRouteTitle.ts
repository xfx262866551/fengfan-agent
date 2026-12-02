import { TOOLBOX_ITEMS } from '../config/toolbox'

/** The bits of a route that name the page; vue-router's route fits. */
export interface TitledRoute {
  name?: string | symbol | null
  params?: Record<string, unknown>
}

// The sidebar's names for the pages. Settings is left out: it is a dialog
// over the page, and the dialog names itself.
//
// 任务191/A102 复核返工（P1-5）：补齐全部企业 /platform/* 路由。
// 原来只覆盖 7 页，办公室/运营/知识质量/审计/健康/数据中台/文档工作流等
// 页面在助手侧显示为空标题——助手因此不知道"用户现在在哪"，
// 页面上下文与 run_operation 都失去抓手。
const ROUTE_TITLE_KEYS: Record<string, string> = {
  knowledgeBaseList: 'menu.knowledgeBase',
  knowledgeBaseDetail: 'menu.knowledgeBase',
  home: 'menu.knowledgeBase',
  artifactLibrary: 'menu.artifacts',
  agentList: 'menu.agents',
  automationList: 'menu.automations',
  toolbox: 'toolbox.title',
  globalCreatChat: 'menu.newChat',
  kbCreatChat: 'menu.newChat',
  chat: 'assistant.context.pages.chat',
  organizationList: 'menu.organizations',
  // —— 任务191/A102 补全 ——
  officeCollaboration: 'menu.office',
  myCollaboration: 'menu.myCollaboration',
  operationsStats: 'menu.operations',
  knowledgeQuality: 'menu.knowledgeQuality',
  // 审计日志是系统设置里的一个分区（没有独立菜单项），沿用「系统设置」。
  auditLog: 'menu.settings',
  healthOverview: 'menu.healthOverview',
  externalDataSources: 'menu.externalDataSources',
  documentWorkflows: 'menu.documentWorkflows',
  settings: 'menu.settings',
}

/** The page the route shows, as the sidebar names it; '' when it has no name. */
export function routeTitle(route: TitledRoute, t: (key: string) => string): string {
  const key = typeof route.name === 'string' ? ROUTE_TITLE_KEYS[route.name] : undefined
  if (!key) return ''
  const parts = [t(key)]
  if (route.name === 'toolbox') {
    const item = TOOLBOX_ITEMS.find(entry => entry.key === route.params?.section)
    if (item) parts.push(t(item.title))
  }
  return parts.join(' / ')
}
