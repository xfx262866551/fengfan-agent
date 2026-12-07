export type SettingsRoleKey = 'viewer' | 'contributor' | 'admin' | 'owner'

/**
 * Workspace-scoped settings access policy.
 *
 * Keep this as the single frontend source of truth for both the complete
 * Settings navigation and any shortcuts that lead into it. Backend route
 * guards remain authoritative.
 */
export const SETTINGS_SECTION_MIN_ROLE: Record<string, SettingsRoleKey> = {
  general: 'viewer',
  ollama: 'admin',
  weknoracloud: 'admin',
  models: 'viewer',
  // 评测中台（任务93/A72）：入口只对公司管理员显示；
  // 后端 handler 再判一次公司管理员 + 开关（前端过滤不是安全边界）。
  eval: 'admin',
  websearch: 'admin',
  chathistory: 'admin',
  vectorstore: 'admin',
  parser: 'admin',
  storage: 'admin',
  sandbox: 'admin',
  // Install writes a root shell into the sandbox image every session of
  // that config boots. Same Admin+ bar as the sandbox editor itself.
  skills: 'admin',
  mcp: 'admin',
  system: 'viewer',
  userprofile: 'viewer',
  browserconnection: 'viewer',
  tenant: 'viewer',
  members: 'viewer',
  // 阶段 1d（任务66/A49③）：部门管理是公司级管理面，入口只给 admin/owner；
  // 后端 service 层再做公司管理者判定（前端过滤不是安全边界）。
  departments: 'admin',
  mymemory: 'viewer',
  memory: 'admin',
  // Members read which model each feature falls back to; editing is Admin+ inside.
  defaults: 'viewer',
  // Everyone sets their own preferences; the workspace part is Admin+ inside.
  assistant: 'viewer',
  // Every member fills in their own environment variables; the workspace-wide
  // values stay on the Admin+ skills page.
  envvars: 'viewer',
  // Personal browser credential vault is isolated per-user (Viewer+); remote sandbox capability gates deployment support.
  credentialvault: 'viewer',
  // 任务154/A80：提示词模板（account 组，全员可管个人模板、浏览公司/部门模板）；
  // 首页场景卡（workspace 组，公司管理员/部门管理员按当前空间维护）。
  'prompt-templates': 'viewer',
  'scenario-cards': 'admin',
  // 任务172/A67：个人技能按人隔离，与角色无关，全员可见。读 Viewer+、
  // 写 Contributor+ 的口径在服务端路由上，这里只决定入口是否露出。
  'personal-skills': 'viewer',
}

/**
 * A management-labelled avatar shortcut has a stricter threshold than the
 * corresponding read-only Settings page.
 */
export const SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE = {
  members: 'owner',
  models: 'admin',
} as const satisfies Record<string, SettingsRoleKey>

export const SYSTEM_ADMIN_SETTINGS_SECTIONS = new Set([
  'system-global',
  'model-catalog',
  'runtime-queues',
  'platform-api-keys',
  'system-audit-log',
])

/**
 * 公司级配置：PRD 7.2-52 / A64 / 任务147（A73③）。
 *
 * - 模型相关（`models` / `ollama` / `weknoracloud` / `defaults`）：只有公司管理员
 *   （公司根租户的 owner/admin）能看模型相关入口；部门管理员与普通员工看不到。
 *   后端模型写接口会再次校验当前租户是否为根租户。
 * - 知识库底层基础设施（`parser` / `vectorstore` / `storage`）：自任务147 起同样
 *   收归公司管理员。普通员工与部门管理员不再面对「解析引擎 / 向量库 / 存储引擎」
 *   这类技术配置，建库与上传自动继承公司默认值（设计 §3.2 / §3.3）。
 */
export const COMPANY_ADMIN_SETTINGS_SECTIONS = new Set([
  'models',
  'ollama',
  'weknoracloud',
  'defaults',
  // 评测中台（任务93/A72⑤）：公司级运维动作，只有公司管理员能看。
  'eval',
  // 任务147/A73③：知识库解析引擎 / 向量库 / 对象存储统一收口为基础设施配置。
  'parser',
  'vectorstore',
  'storage',
])
