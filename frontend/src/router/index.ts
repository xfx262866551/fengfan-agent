import { createRouter, createWebHistory } from 'vue-router'
import { defineComponent } from 'vue'
import type { RouteLocationNormalized } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities'
import { useSettingsStore } from '@/stores/settings'
import { autoSetup, userInfoFromApi } from '@/api/auth'
import type { DeploymentCapabilityKey } from '@/config/deploymentCapabilities'
import { MessagePlugin } from 'tdesign-vue-next'
import i18n from '@/i18n'
import { normalizeSettingsSection } from '@/config/settingsRoute'
import { isToolboxSection, toolboxLocation } from '@/config/toolbox'

/** Lite /桌面 WebView 硬刷新时可能只打开 `/`，用 session 记住上次页面以便恢复 */
const LITE_LAST_PATH_KEY = 'weknora_lite_last_path'

// views/platform/index.vue always mounts the settings modal and opens it when
// the path is /platform/settings, so this route only has to own the URL.
// Rendering Settings.vue here would mount a second, independent copy.
const SettingsRouteOutlet = defineComponent({ name: 'SettingsRouteOutlet', render: () => null })

function isLiteEdition(authStore: ReturnType<typeof useAuthStore>) {
  return authStore.isLiteMode || localStorage.getItem('weknora_lite_mode') === 'true'
}

function isLiteSpaDefaultEntry(to: RouteLocationNormalized) {
  return (
    to.path === '/' ||
    to.path === '/platform' ||
    to.path === '/platform/knowledge-bases' ||
    to.name === 'knowledgeBaseList'
  )
}

function isSafeLiteRestoreTarget(path: string) {
  return path.startsWith('/platform/') && !path.startsWith('/platform/organizations')
}

function hasPendingOIDCCallback() {
  if (typeof window === 'undefined') return false
  const hash = window.location.hash || ''
  return hash.includes('oidc_result=') || hash.includes('oidc_error=')
}

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: "/",
      // 任务191/A102（决策 1）：全角色登录后默认落在数字办公室。
      //
      // 旧入口全部保留为深链（直接访问 /platform/knowledge-bases 等仍可达），
      // 这里只改"裸根路径"的落点。Lite 版的「恢复上次路径」由守卫处理
      // （isSafeLiteRestoreTarget），不走这条 redirect。
      redirect: "/platform/office",
    },
    {
      path: "/login",
      name: "login",
      component: () => import("../views/auth/Login.vue"),
      meta: { requiresAuth: false, requiresInit: false }
    },
    // 任务179/A90：只读知识门户公开页。
    // requiresAuth: false —— scoped_token 档的访问者没有登录态；
    // 门控由服务端按 access_mode 完成（company/department 档无登录态会被拒）。
    {
      // 任务179/A90 返工 P1-4：既有 Wiki 页支持含 "/" 的层级 slug
      // （如 guides/travel-policy），单段参数会让这类页面路由不匹配。
      path: "/portal/:slug/pages/:pageSlug(.*)",
      name: "portalPage",
      component: () => import("../views/knowledge/PortalView.vue"),
      meta: { requiresAuth: false, requiresInit: false }
    },
    {
      path: "/portal/:slug",
      name: "portal",
      component: () => import("../views/knowledge/PortalView.vue"),
      meta: { requiresAuth: false, requiresInit: false }
    },
    // Embed chat is a separate entry (embed.html + embed-main.ts), not this SPA.
    {
      path: "/register",
      name: "registerByInvite",
      // Share-link landing page reuses the Login form: the same Vue
      // component renders both modes and detects ?token=xxx on mount
      // to switch into invite-register flow. Avoids a parallel page
      // that would duplicate the OIDC / language-switch / styling
      // surface for one extra field.
      component: () => import("../views/auth/Login.vue"),
      meta: { requiresAuth: false, requiresInit: false }
    },
    {
      path: "/onboarding/workspace",
      name: "workspaceOnboarding",
      component: () => import("../views/auth/WorkspaceOnboarding.vue"),
      meta: { requiresAuth: true, requiresInit: false, requiresTenant: false }
    },
    {
      path: "/join",
      name: "joinOrganization",
      // 重定向到组织列表页，并将 code 参数转换为 invite_code
      redirect: (to) => {
        const code = to.query.code as string
        return {
          path: '/platform/organizations',
          query: code ? { invite_code: code } : {}
        }
      },
      meta: { requiresInit: true, requiresAuth: true }
    },
    {
      path: "/knowledgeBase",
      name: "home",
      component: () => import("../views/knowledge/KnowledgeBase.vue"),
      meta: { requiresInit: true, requiresAuth: true }
    },
    {
      path: "/platform",
      name: "Platform",
      // 任务191/A102：/platform 裸路径同样落办公室（全角色默认首页）。
      redirect: "/platform/office",
      component: () => import("../views/platform/index.vue"),
      meta: { requiresInit: true, requiresAuth: true },
      children: [
        {
          path: "tenant",
          redirect: "/platform/settings"
        },
        {
          path: "settings",
          name: "settings",
          component: SettingsRouteOutlet,
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true }
        },
        {
          path: "knowledge-bases",
          name: "knowledgeBaseList",
          component: () => import("../views/knowledge/KnowledgeBaseList.vue"),
          meta: { requiresInit: true, requiresAuth: true, heavyManagement: true }
        },
        {
          path: "knowledge-bases/:kbId",
          name: "knowledgeBaseDetail",
          component: () => import("../views/knowledge/KnowledgeBase.vue"),
          meta: { requiresInit: true, requiresAuth: true, heavyManagement: true }
        },
        {
          path: "knowledge-search",
          // 旧路径保留为重定向，打开全局命令面板（⌘K），带上可选的 q 参数
          redirect: (to) => {
            const q = to.query.q
            return {
              path: '/platform/knowledge-bases',
              query: typeof q === 'string' ? { cmdk: q } : { cmdk: '' },
            }
          },
        },
        {
          path: "artifacts",
          name: "artifactLibrary",
          component: () => import("../views/artifacts/ArtifactLibrary.vue"),
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true }
        },
        {
          path: "toolbox/:section?",
          name: "toolbox",
          component: () => import("../views/toolbox/Toolbox.vue"),
          meta: { requiresInit: true, requiresAuth: true, heavyManagement: true }
        },
        {
          path: "automations/:automationId?",
          name: "automationList",
          component: () => import("../views/automation/AutomationList.vue"),
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true }
        },
        {
          path: "workflows/:workflowId?",
          name: "agentWorkflowOrchestrator",
          component: () => import("../views/workflow/WorkflowOrchestratorView.vue"),
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true }
        },
        {
          path: "operations",
          name: "operationsStats",
          component: () => import("../views/platform/OperationsStats.vue"),
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true }
        },
        {
          // 任务156/A82：知识质量运营治理（点踩队列 + 零命中巡检）。
          // 前端只做菜单隐藏；真正的 403 由后端 AdminOrSystemAdmin 与
          // service 的公司根管理员判定给出。
          path: "knowledge-quality",
          name: "knowledgeQuality",
          component: () => import("../views/platform/KnowledgeQuality.vue"),
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true }
        },
        {
          // 任务158/A84：平台审计日志与安全导出/保留清理入口。
          path: "audit",
          name: "auditLog",
          component: () => import("../views/system/SystemAuditLog.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          // 任务160/A86：平台健康体检面板（仅公司管理员可见，部门/员工后端 403）。
          path: "health",
          name: "healthOverview",
          component: () => import("../views/platform/HealthOverview.vue"),
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true }
        },
        {
          // 任务182/A93（design D7）：数字员工办公室。
          // **three 只存在于这条路由的异步 chunk 里**：路由组件本身 lazy，
          // 组件内部再 await import() 场景模块，主入口/登录/对话首屏零 3D 依赖。
          //
          // 任务191/A102 复核返工（P1-2）：**允许无部门/无空间用户进入**。
          // 这类用户正是决策 2 方案 A 要服务的对象（临时接待工位 + 入部申请
          // + 底部助手）。`requiresTenant: false` 只放行**路由**，不放行数据：
          // 组件按 `scope === 'unassigned'` 渲染隔离态，而后端 presence 接口
          // 对这类调用只返回空组织数据。
          path: "office",
          name: "officeCollaboration",
          component: () => import("../views/platform/OfficeCollaborationView.vue"),
          meta: { requiresInit: true, requiresAuth: true, requiresTenant: false }
        },
        {
          // 任务183/A94（R8.3）：普通员工的「我的协同与批示」精简视图。
          // 只呈现本人数据，因此不加角色门槛（管理员也可以用个人视角）。
          path: "my-collaboration",
          name: "myCollaboration",
          component: () => import("../views/platform/MyCollaborationView.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          // 外部数据源管理（阶段3）：客户 OA 库只读接入。
          // 后端全部端点要求 Admin，这里只做前端入口。
          path: "external-data-sources",
          name: "externalDataSources",
          component: () => import("../views/platform/ExternalDataSources.vue"),
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true }
        },
        {
          // 文档工作流（阶段2）：起草 → 人审 → 下发。
          // 未审不得下发由后端强制，前端只呈现状态与动作。
          path: "document-workflows",
          name: "documentWorkflows",
          component: () => import("../views/platform/DocumentWorkflows.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          // 营销出图已统一走 Agent 对话 + 右侧画布（任务115/140，PRD 7.2-53 / A67⑤），
          // 下线历史独立填表按钮页路由，URL 直达重定向至对话页。
          path: "marketing",
          redirect: "/platform/creatChat",
        },
        {
          path: "agents",
          name: "agentList",
          component: () => import("../views/agent/AgentList.vue"),
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true, requiredCapability: 'agents' }
        },
        {
          path: "integrations",
          redirect: (to) => {
            const tab = typeof to.query.tab === 'string' ? to.query.tab : undefined
            const incoming = typeof to.query.section === 'string' ? to.query.section : 'integrations'
            const rest = { ...to.query }
            delete rest.tab
            return {
              path: '/platform/settings',
              query: {
                ...rest,
                section: normalizeSettingsSection(incoming, tab),
              },
            }
          },
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "creatChat",
          name: "globalCreatChat",
          component: () => import("../views/creatChat/creatChat.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "knowledge-bases/:kbId/creatChat",
          name: "kbCreatChat",
          component: () => import("../views/creatChat/creatChat.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "chat/:chatid",
          name: "chat",
          component: () => import("../views/chat/index.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "organizations",
          name: "organizationList",
          component: () => import("../views/organization/OrganizationList.vue"),
          meta: { heavyManagement: true, requiresInit: true, requiresAuth: true, requiredCapability: 'organizations' }
        },
        // Compatibility redirects for /platform/system/* URLs. System
        // administration surfaces live as dedicated sections inside the
        // standard Settings modal; keep stable URLs for bookmarks and
        // external links.
        {
          path: "system",
          redirect: { path: "/platform/settings", query: { section: "system-global" } },
          meta: { requiresInit: true, requiresAuth: true, requiresSystemAdmin: true },
        },
        {
          path: "system/settings",
          name: "systemSettings",
          redirect: { path: "/platform/settings", query: { section: "system-global" } },
          meta: { requiresInit: true, requiresAuth: true, requiresSystemAdmin: true },
        },
        {
          path: "system/admins",
          name: "systemAdmins",
          redirect: { path: "/platform/settings", query: { section: "system-global" } },
          meta: { requiresInit: true, requiresAuth: true, requiresSystemAdmin: true },
        },
        {
          path: "system/queues",
          name: "systemQueues",
          redirect: { path: "/platform/settings", query: { section: "runtime-queues" } },
          meta: { requiresInit: true, requiresAuth: true, requiresSystemAdmin: true },
        },
      ],
    },
    // Dev-only markdown rendering test page
    ...(import.meta.env.DEV ? [{
      path: '/platform/dev/markdown',
      name: 'markdownTest',
      component: () => import('../views/dev/MarkdownTestPage.vue'),
      meta: { requiresAuth: false, requiresInit: false }
    }] : []),
  ],
});

// 持久化 auto-setup / login 返回的认证信息到 store
function persistLoginResponse(authStore: ReturnType<typeof useAuthStore>, response: any) {
  const activeTenant = response.active_tenant || response.tenant
  if (response.user && response.token) {
    const homeTenantId = response.user.tenant_id ?? activeTenant?.id ?? ''
    authStore.setUser(userInfoFromApi(response.user, homeTenantId))
    authStore.setToken(response.token)
    if (response.refresh_token) {
      authStore.setRefreshToken(response.refresh_token)
    }
    if (activeTenant) {
      authStore.setTenant({
        id: String(activeTenant.id) || '',
        name: activeTenant.name || '',
        owner_id: response.user.id || '',
        created_at: activeTenant.created_at || new Date().toISOString(),
        updated_at: activeTenant.updated_at || new Date().toISOString()
      })
    } else {
      authStore.setTenant(null)
    }
    if (Array.isArray(response.memberships)) {
      authStore.setMemberships(response.memberships)
    }
  }
}

async function hydrateSessionFromToken(authStore: ReturnType<typeof useAuthStore>) {
  const token = localStorage.getItem('weknora_token')
  if (!token) return false

  if (!authStore.token) {
    authStore.setToken(token)
  }

  const storedRefreshToken = localStorage.getItem('weknora_refresh_token')
  if (storedRefreshToken && !authStore.refreshToken) {
    authStore.setRefreshToken(storedRefreshToken)
  }

  // /auth/me 的落库逻辑只在 auth store 里维护一份（user / tenant / memberships /
  // capabilities），这里只负责先把 token 放进 store。请求本身与启动、侧栏共用去重。
  return authStore.refreshFromAuthMe()
}

let autoSetupAttempted = false
let liteDeepLinkRestoreDone = false

// 路由守卫：检查认证状态和系统初始化状态
router.beforeEach(async (to, from, next) => {
  const authStore = useAuthStore()

  // OIDC 回跳登录结果依赖 App.vue 在挂载后消费 URL hash。
  // 如果这里先按“未登录”拦截到 /login，会导致回调结果没有机会落盘。
  if (hasPendingOIDCCallback()) {
    next()
    return
  }

  // Preserve bookmarks for tools that have moved out of Settings.
  if (to.path === '/platform/settings' && isToolboxSection(to.query.section)) {
    next({ ...toolboxLocation(to.query.section,
      typeof to.query.sandboxId === 'string' ? to.query.sandboxId : undefined), replace: true })
    return
  }

  // Lite：硬刷新后若落在默认首页，恢复本次会话中最后访问的 /platform 子路径
  if (!liteDeepLinkRestoreDone) {
    liteDeepLinkRestoreDone = true
    if (isLiteEdition(authStore)) {
      const saved = sessionStorage.getItem(LITE_LAST_PATH_KEY)
      if (saved && isSafeLiteRestoreTarget(saved) && isLiteSpaDefaultEntry(to)) {
        if (saved !== to.fullPath) {
          next(saved)
          return
        }
      }
    }
  }

  // Tenantless onboarding still requires a valid user token even though it
  // deliberately skips the normal tenant/system-initialization gates.
  if (to.path === '/onboarding/workspace') {
    if (!authStore.isLoggedIn) {
      const restored = await hydrateSessionFromToken(authStore)
      if (!restored) {
        next('/login')
        return
      }
    }
    if (authStore.hasValidTenant) {
      // 任务191/A102：有空间就走默认首页（办公室）。
      next('/platform/office')
    } else {
      next()
    }
    return
  }

  // 如果访问的是登录页面或初始化页面，直接放行
  if (to.meta.requiresAuth === false || to.meta.requiresInit === false) {
    // 已登录用户访问登录页：有空间去办公室（默认首页），无空间也去办公室
    // ——任务191/A102 复核返工（P1-2）：无部门用户由办公室壳层承接
    // 临时接待工位与助手，不再被强制送回 onboarding（那条引导页在
    // "有账号但没部门"的场景下是死循环）。
    if (to.path === '/login' && authStore.isLoggedIn) {
      next('/platform/office')
      return
    }
    next()
    return
  }

  const isUnassignedAllowedSettingsRoute =
    to.path === '/platform/settings' &&
    (to.query.section === 'userprofile' || to.query.section === 'general')

  // 检查用户认证状态
  if (to.meta.requiresAuth !== false) {
    if (!authStore.isLoggedIn) {
      const restored = await hydrateSessionFromToken(authStore)
      if (restored) {
        next(
          !authStore.hasValidTenant &&
            to.meta.requiresTenant !== false &&
            !isUnassignedAllowedSettingsRoute
            ? '/onboarding/workspace'
            : to.fullPath,
        )
        return
      }

      if (!autoSetupAttempted) {
        autoSetupAttempted = true
        localStorage.removeItem('weknora_auto_setup_failed')
        try {
          const response = await autoSetup()
          if (response.success) {
            persistLoginResponse(authStore, response)
            authStore.setLiteMode(true)
            next(to.fullPath)
            return
          }
        } catch {
          // Auto-setup may be unavailable outside the native Lite shell.
        }
      }
      // 任务188/A99：把站内目标路径带给登录页，SSO 登录后原路返回。
      //
      // 例如 IM 批示卡片链接 `/platform/my-collaboration?directive_id=x`
      // 在未登录时被拦到这里：丢掉 fullPath 就会出现"点了卡片却落在
      // 知识库首页"的断链。只传站内路径（fullPath 天然以 / 开头），
      // 登录页与服务端还会各自再走一遍白名单。
      const safeTarget = to.fullPath && to.fullPath.startsWith('/') ? to.fullPath : ''
      next({
        path: '/login',
        query: safeTarget ? { redirect: safeTarget } : undefined,
      })
      return
    }
  }

  if (
    to.meta.requiresTenant !== false &&
    !authStore.hasValidTenant &&
    !isUnassignedAllowedSettingsRoute
  ) {
    next('/onboarding/workspace')
    return
  }

  // 部署能力只描述“后端是否提供该功能”，不反映服务健康或是否已配置。
  // 探测失败时 Store 会 fail-open，真正的权限和可用性仍由后端接口校验。
  const deploymentCapabilities = useDeploymentCapabilitiesStore()
  await deploymentCapabilities.ensureLoaded()
  const requiredCapability = to.meta.requiredCapability as DeploymentCapabilityKey | undefined
  if (requiredCapability && !deploymentCapabilities.isSupported(requiredCapability)) {
    MessagePlugin.warning(i18n.global.t('settings.capabilityUnavailable'))
    next('/platform/knowledge-bases')
    return
  }

  // SystemAdmin gate — checked AFTER auth so a non-admin who's logged
  // out gets redirected to /login first (consistent with how the rest
  // of the auth flow works), and only an authenticated non-admin sees
  // the bounce. This is UI-only; the server enforces the real check.
  if (to.meta.requiresSystemAdmin === true) {
    if (!authStore.isSystemAdmin) {
      next('/platform/knowledge-bases')
      return
    }
  }

  next()
})

router.beforeResolve((to, from) => {
  if ((to.name === 'globalCreatChat' || to.name === 'kbCreatChat') && to.fullPath !== from.fullPath) {
    const settingsStore = useSettingsStore()
    const references = settingsStore.consumeNewChatReferences()
    if (references) settingsStore.setNewChatReferences(references.kbIds, references.fileIds)
    else settingsStore.clearChatReferences()
  }
})

router.afterEach((to) => {
  if (!isLiteEdition(useAuthStore())) return
  if (to.path === '/login') return
  if (!to.path.startsWith('/platform')) return
  sessionStorage.setItem(LITE_LAST_PATH_KEY, to.fullPath)
})

const CHUNK_RELOAD_GUARD_KEY = 'weknora_chunk_reload_guard'
router.onError((error, to) => {
  const msg = String((error as Error | undefined)?.message || error || '')
  const isDynamicImportError =
    msg.includes('Failed to fetch dynamically imported module') ||
    msg.includes('Importing a module script failed') ||
    msg.includes('Unable to preload CSS') ||
    msg.includes('ChunkLoadError')
  if (isDynamicImportError && typeof window !== 'undefined' && to?.fullPath) {
    try {
      const last = Number(sessionStorage.getItem(CHUNK_RELOAD_GUARD_KEY) || '0')
      const now = Date.now()
      if (now - last > 10_000) {
        sessionStorage.setItem(CHUNK_RELOAD_GUARD_KEY, String(now))
        window.location.assign(to.fullPath)
        return
      }
    } catch {
      window.location.assign(to.fullPath)
      return
    }
  }
  console.error('[router] navigation error:', error)
})

export default router
