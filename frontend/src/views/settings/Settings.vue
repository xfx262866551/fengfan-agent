<template>
  <SettingsModalShell :visible="visible" :title="$t('general.settings')" overlay-class="all-settings-overlay"
    @close="modalShell.requestClose">
    <template #nav>
      <template v-for="group in navGroups" :key="group.key">
        <div class="nav-group-title">{{ group.label }}</div>
        <template v-for="item in group.items" :key="item.key">
          <div :class="['nav-item', {
            'active': currentSection === item.key,
            'has-submenu': item.children && item.children.length > 0,
            'expanded': expandedMenus.includes(item.key)
          }]" @click="handleNavClick(item)">
            <!-- 网络搜索使用自定义 SVG 图标 -->
            <svg v-if="item.key === 'websearch'" width="17" height="17" viewBox="0 0 18 18" fill="none"
              xmlns="http://www.w3.org/2000/svg" class="nav-icon">
              <circle cx="9" cy="9" r="7" stroke="currentColor" stroke-width="1.2" fill="none" />
              <path d="M 9 2 A 3.5 7 0 0 0 9 16" stroke="currentColor" stroke-width="1.2" fill="none" />
              <path d="M 9 2 A 3.5 7 0 0 1 9 16" stroke="currentColor" stroke-width="1.2" fill="none" />
              <line x1="2.94" y1="5.5" x2="15.06" y2="5.5" stroke="currentColor" stroke-width="1.2"
                stroke-linecap="round" />
              <line x1="2.94" y1="12.5" x2="15.06" y2="12.5" stroke="currentColor" stroke-width="1.2"
                stroke-linecap="round" />
            </svg>
            <!-- WeKnora Cloud 使用自定义 W 图标 -->
            <svg v-else-if="item.key === 'weknoracloud'" width="17" height="17" viewBox="0 0 18 18"
              fill="none" xmlns="http://www.w3.org/2000/svg" class="nav-icon">
              <rect x="1.5" y="1.5" width="15" height="15" rx="3.5" stroke="currentColor" stroke-width="1.2"
                fill="none" />
              <path d="M4.5 5.5L6.5 12.5L9 7.5L11.5 12.5L13.5 5.5" stroke="currentColor" stroke-width="1.3"
                stroke-linecap="round" stroke-linejoin="round" fill="none" />
            </svg>
            <!-- 沙箱：隔离运行窗口，避免和 Ollama / 系统设置共用 server -->
            <svg v-else-if="item.key === 'sandbox'" width="17" height="17" viewBox="0 0 18 18" fill="none"
              xmlns="http://www.w3.org/2000/svg" class="nav-icon">
              <rect x="2.5" y="3" width="13" height="12" rx="2" stroke="currentColor" stroke-width="1.2"
                fill="none" />
              <path d="M2.5 6.5h13" stroke="currentColor" stroke-width="1.2" />
              <path d="M5.5 10h4M5.5 12.5h2.5" stroke="currentColor" stroke-width="1.2"
                stroke-linecap="round" />
            </svg>
            <ResourceIcon v-else-if="item.key === 'assistant'" type="assistant" :size="17" class="nav-icon" />
            <span v-else-if="item.emoji" class="nav-icon nav-icon-emoji">{{ item.emoji }}</span>
            <t-icon v-else :name="item.icon" class="nav-icon" />
            <span class="nav-label">{{ item.label }}</span>
            <t-icon v-if="item.children && item.children.length > 0"
              :name="expandedMenus.includes(item.key) ? 'chevron-down' : 'chevron-right'"
              class="expand-icon" />
          </div>

          <!-- 子菜单 -->
          <Transition name="submenu">
            <div v-if="item.children && expandedMenus.includes(item.key)" class="submenu">
              <div v-for="(child, childIndex) in item.children" :key="childIndex"
                :class="['submenu-item', { 'active': currentSubSection === child.key }]"
                @click.stop="handleSubMenuClick(item.key, child.key)">
                <span class="submenu-label">{{ child.label }}</span>
              </div>
            </div>
          </Transition>
        </template>
      </template>
    </template>
    <div class="content-wrapper" :class="{
      'content-wrapper--wide': currentSection === 'members',
      'content-wrapper--resource-list': ['models', 'mymemory', 'prompt-templates', 'scenario-cards', 'platform-api-keys', 'model-catalog', 'members', 'sandbox'].includes(currentSection),
      'content-wrapper--full': SYSTEM_ADMIN_SECTIONS.has(currentSection) || isIntegrationSection(currentSection),
    }">
      <!-- 角色不允许访问当前 section（deep-link 进来 / 跨空间切换后角色降级）—— 优先于具体 section 渲染。
           正常导航走 navItems filter 不会到这里，但 watch(navItems) 的 fallback 会在角色降级
           的瞬间触发；这一段做兜底兼容旧 URL。 -->
      <div v-if="!canSeeSection(currentSection)" class="section role-denied">
        <div class="role-denied-icon">
          <t-icon name="lock-on" size="48px" />
        </div>
        <div class="role-denied-title">{{ $t('settings.roleDenied.title') }}</div>
        <div class="role-denied-desc">{{ $t('settings.roleDenied.desc') }}</div>
      </div>
      <template v-else>
        <!-- 评测中台（任务93/A72）。开关关闭时后端 404、入口由 isSectionSupported 隐藏。 -->
      <div v-if="currentSection === 'eval'" class="section">
        <EvalPanel />
      </div>
      <!-- 常规设置 -->
        <div v-if="currentSection === 'general'" class="section">
          <GeneralSettings />
        </div>

        <!-- Ollama 设置 -->
        <div v-if="currentSection === 'ollama'" class="section">
          <OllamaSettings />
        </div>

        <!-- WeKnora Cloud（任务96/A48：上游腾讯托管服务，界面隐藏、代码保留。
             currentSection 到不了这里：isSectionUnavailable 会先回退。 -->
        <div v-if="currentSection === 'weknoracloud'" class="section">
          <WeKnoraCloudSettings />
        </div>

        <!-- 模型配置 -->
        <div v-if="currentSection === 'models'" class="section">
          <ModelSettings />
        </div>

        <!-- 网络搜索配置 -->
        <div v-if="currentSection === 'websearch'" class="section">
          <WebSearchSettings />
        </div>

        <!-- 消息管理 -->
        <div v-if="currentSection === 'chathistory'" class="section">
          <ChatHistorySettings />
        </div>

        <!-- 默认配置（空间级默认模型与搜索引擎） -->
        <div v-if="currentSection === 'defaults'" class="section">
          <DefaultSettings />
        </div>

        <!-- 长期记忆（空间级开关） -->
        <div v-if="currentSection === 'memory'" class="section">
          <MemoryWorkspaceSettings />
        </div>

        <!-- 助手（个人偏好 + 空间名称与权限上限） -->
        <div v-if="currentSection === 'assistant'" class="section">
          <AssistantSettings />
        </div>

        <!-- 我的记忆（个人记忆管理） -->
        <div v-if="currentSection === 'mymemory'" class="section">
          <MemorySettings />
        </div>

        <!-- 提示词模板库（任务154/A80） -->
        <div v-if="currentSection === 'prompt-templates'" class="section">
          <PromptTemplateSettings />
        </div>

        <!-- 首页场景卡（任务154/A80） -->
        <div v-if="currentSection === 'scenario-cards'" class="section">
          <ScenarioCardSettings />
        </div>

        <!-- 沙箱密钥（成员自己的技能 / 沙箱密钥） -->
        <div v-if="currentSection === 'envvars'" class="section">
          <EnvVarSettings />
        </div>

        <div v-if="currentSection === 'credentialvault'" class="section">
          <CredentialVaultSettings />
        </div>

        <!-- 向量数据库引擎 -->
        <div v-if="currentSection === 'vectorstore'" class="section">
          <VectorStoreSettings />
        </div>

        <!-- 解析引擎 -->
        <div v-if="currentSection === 'parser'" class="section">
          <ParserEngineSettings />
        </div>

        <!-- 存储引擎 -->
        <div v-if="currentSection === 'storage'" class="section">
          <StorageBackendSettings />
        </div>

        <!-- 沙箱 -->
        <div v-if="currentSection === 'sandbox'" class="section">
          <SandboxSettings />
        </div>

        <!-- 系统信息 -->
        <div v-if="currentSection === 'system'" class="section">
          <SystemInfo />
        </div>

        <!-- 系统管理员可见的全局运行时设置 -->
        <div v-if="currentSection === 'system-global'" class="section">
          <SystemSettings />
        </div>

        <div v-if="currentSection === 'model-catalog'" class="section">
          <ModelCatalog />
        </div>

        <!-- 系统管理员可见的任务队列运行状态 -->
        <div v-if="currentSection === 'runtime-queues'" class="section">
          <RuntimeQueues />
        </div>

        <div v-if="currentSection === 'platform-api-keys'" class="section">
          <PlatformAPIKeys />
        </div>

        <div v-if="currentSection === 'system-audit-log'" class="section">
          <SystemAuditLog />
        </div>

        <!-- 用户信息（账户基础信息：ID / 用户名 / 邮箱 / 注册时间）。
           用户的基本信息不该跟 owner 权限绑定。 -->
        <div v-if="currentSection === 'userprofile'" class="section">
          <UserProfile />
        </div>

        <!-- 我的个人技能（任务172/A67）：仅本人可见的纯指令技能 -->
        <div v-if="currentSection === 'personal-skills'" class="section">
          <PersonalSkillSettings />
        </div>

        <!-- 空间信息 -->
        <div v-if="currentSection === 'tenant'" class="section">
          <TenantInfo />
        </div>

        <!-- 成员管理 (#1303 PR 3) -->
        <div v-if="currentSection === 'members'" class="section">
          <TenantMembers />
        </div>

        <!-- 阶段 1d（任务66）：部门管理（公司-部门两级组织架构） -->
        <div v-if="currentSection === 'departments'" class="section">
          <Departments />
        </div>

        <!-- 发布集成 -->
        <div v-if="isIntegrationSection(currentSection)" class="section">
          <IntegrationSettingsSection :tab="integrationTabFromSection(currentSection)" />
        </div>
      </template>
    </div>
  </SettingsModalShell>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, defineAsyncComponent } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { LocationQueryRaw } from 'vue-router'
import { useUIStore } from '@/stores/ui'
import { useEvalCapabilityStore } from '@/stores/evalCapability'
import { useAuthStore } from '@/stores/auth'
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useModalShell } from '@/composables/useModalShell'
import { useAssistantPageContext } from '@/composables/useAssistantPageContext'
import SettingsModalShell from '@/components/SettingsModalShell.vue'
import ResourceIcon from '@/components/icons/ResourceIcon.vue'
import GeneralSettings from './GeneralSettings.vue'
const SystemInfo = defineAsyncComponent(() => import('./SystemInfo.vue'))
const TenantInfo = defineAsyncComponent(() => import('./TenantInfo.vue'))
const UserProfile = defineAsyncComponent(() => import('./UserProfile.vue'))
const PersonalSkillSettings = defineAsyncComponent(() => import('./PersonalSkillSettings.vue'))
const ModelSettings = defineAsyncComponent(() => import('./ModelSettings.vue'))
const ModelCatalog = defineAsyncComponent(() => import('../system/ModelCatalog.vue'))
const OllamaSettings = defineAsyncComponent(() => import('./OllamaSettings.vue'))
const WebSearchSettings = defineAsyncComponent(() => import('./WebSearchSettings.vue'))
const ChatHistorySettings = defineAsyncComponent(() => import('./ChatHistorySettings.vue'))
const MemorySettings = defineAsyncComponent(() => import('./MemorySettings.vue'))
const EnvVarSettings = defineAsyncComponent(() => import('./EnvVarSettings.vue'))
const CredentialVaultSettings = defineAsyncComponent(() => import('./CredentialVaultSettings.vue'))
const MemoryWorkspaceSettings = defineAsyncComponent(() => import('./MemoryWorkspaceSettings.vue'))
const DefaultSettings = defineAsyncComponent(() => import('./DefaultSettings.vue'))
const AssistantSettings = defineAsyncComponent(() => import('./AssistantSettings.vue'))
const VectorStoreSettings = defineAsyncComponent(() => import('./VectorStoreSettings.vue'))
const ParserEngineSettings = defineAsyncComponent(() => import('./ParserEngineSettings.vue'))
const EvalPanel = defineAsyncComponent(() => import('./EvalPanel.vue'))
const StorageBackendSettings = defineAsyncComponent(() => import('./StorageBackendSettings.vue'))
const SandboxSettings = defineAsyncComponent(() => import('./SandboxSettings.vue'))
const WeKnoraCloudSettings = defineAsyncComponent(() => import('./WeKnoraCloudSettings.vue'))
const TenantMembers = defineAsyncComponent(() => import('./TenantMembers.vue'))
const Departments = defineAsyncComponent(() => import('./Departments.vue'))
const PromptTemplateSettings = defineAsyncComponent(() => import('./PromptTemplateSettings.vue'))
const ScenarioCardSettings = defineAsyncComponent(() => import('./ScenarioCardSettings.vue'))
const SystemSettings = defineAsyncComponent(() => import('@/views/system/SystemSettings.vue'))
const RuntimeQueues = defineAsyncComponent(() => import('@/views/system/RuntimeQueues.vue'))
const PlatformAPIKeys = defineAsyncComponent(() => import('@/views/system/PlatformAPIKeys.vue'))
const SystemAuditLog = defineAsyncComponent(() => import('@/views/system/SystemAuditLog.vue'))
const IntegrationSettingsSection = defineAsyncComponent(() => import('@/views/integrations/IntegrationSettingsSection.vue'))
import {
  INTEGRATION_PREVIEW_ITEMS,
  INTEGRATION_TAB_CAPABILITY,
  INTEGRATION_TAB_MIN_ROLE,
} from '@/config/integrations'
import {
  COMPANY_ADMIN_SETTINGS_SECTIONS,
  SETTINGS_SECTION_MIN_ROLE,
  SYSTEM_ADMIN_SETTINGS_SECTIONS,
} from '@/config/settingsAccess'
import { SETTINGS_SECTION_CAPABILITY } from '@/config/deploymentCapabilities'
import { isHiddenSettingsSection } from '@/config/hiddenUpstream'
import { isToolboxSection, toolboxLocation } from '@/config/toolbox'
import { hostSkillsOnly } from '@/utils/skillTarget'
import {
  buildSettingsRouteQuery,
  integrationSectionKey,
  integrationTabFromSection,
  isIntegrationSection,
  normalizeSettingsSection as normalizeSettingsSectionFromQuery,
  settingsQueryUnchanged,
} from '@/config/settingsRoute'

const route = useRoute()
const router = useRouter()
const uiStore = useUIStore()
const authStore = useAuthStore()
const deploymentCapabilities = useDeploymentCapabilitiesStore()
const evalCapability = useEvalCapabilityStore()
const { t, te } = useI18n()
const hostSkills = computed(() => hostSkillsOnly(
  deploymentCapabilities.isSupported('settings.sandbox.remote'),
  deploymentCapabilities.isSupported('settings.sandbox.host'),
))
function envNavLabel(): string {
  const hostKey = 'envVarSettings.host.title'
  if (hostSkills.value && te(hostKey)) return t(hostKey)
  return t('envVarSettings.title')
}

const currentSection = ref<string>('general')
const currentSubSection = ref<string>('')
const expandedMenus = ref<string[]>([])

type NavItem = {
  key: string
  icon: string
  label: string
  emoji?: string
  children?: Array<{ key: string; label: string }>
}

type NavGroup = {
  key: string
  label: string
  items: NavItem[]
}

// 设置二级导航的最低可见角色来自 settingsAccess.ts，和
// internal/router/router.go 的守卫矩阵对齐。
// 以「页面里至少有 1 个有意义的写操作所要求的最低角色」为基准，把基础设
// 施配置（models 写、ollama 下载、websearch 写、parser/storage/vector/mcp
// CRUD、sandbox 连接、skills 安装、chat-history 配置）统一收到 admin；只读类（general / system info /
// tenant-info / members 名册）保留 viewer 可见；最高敏感的 reset api
// key 是 owner-only。改这张表前请在 router.go 里复核对应路由组。
//
// 特别说明：
// - chathistory 页面唯一的「启用消息索引」开关 PUT /tenants/kv/chat-history-config
//   后端走 g.Admin()。给 viewer/contributor 看到入口、点开开关、保存时
//   403，体验很差，所以入口本身归 admin。
// - models 列表 viewer 可读，页面内的「+ 添加模型 / 编辑 / 删除」按钮在
//   ModelSettings.vue 里另用 hasRole('admin') 自己 gate，所以入口保留
//   viewer 是合理的（contributor 也能浏览模型列表）。
const SYSTEM_ADMIN_SECTIONS = SYSTEM_ADMIN_SETTINGS_SECTIONS

const normalizeSettingsSection = (section: string) => {
  return normalizeSettingsSectionFromQuery(section, route.query.tab as string | undefined)
}

const syncSettingsRoute = (sectionKey: string) => {
  if (route.path !== '/platform/settings') return
  const query = buildSettingsRouteQuery(sectionKey, route.query)
  if (settingsQueryUnchanged(route.query, query)) return
  void router.replace({
    path: '/platform/settings',
    query: query as LocationQueryRaw,
  })
}

const isSectionSupported = (key: string): boolean => {
  // 任务96/A48：上游腾讯托管服务（WeKnora Cloud）整段隐藏，代码保留。
  if (isHiddenSettingsSection(key)) return false
  // 任务93/A72⑥：评测中台的开关在后端（enterprise.eval_console，默认 false）。
  // 关闭时接口 404，这里同步隐藏入口。开关值不下发前端，靠一次探测判定；
  // 探测没完成前先不显示——避免入口闪一下又消失。
  //
  // 注意：这里读的是 store 里的 ref。`isSectionSupported` 是普通函数，
  // 但它被 `navItems`（computed）调用，Vue 会沿着这次执行收集依赖——
  // 所以在 setter 之外直接读 `.available` 就能让 computed 在探测完成后重算。
  if (key === 'eval') return evalCapability.available
  if (isIntegrationSection(key)) {
    return deploymentCapabilities.isSupported(
      INTEGRATION_TAB_CAPABILITY[integrationTabFromSection(key)],
    )
  }
  if (key === 'skills' || key === 'envvars') {
    return (
      deploymentCapabilities.isSupported('settings.sandbox') &&
      (deploymentCapabilities.isSupported('settings.sandbox.remote') ||
        deploymentCapabilities.isSupported('settings.sandbox.host'))
    )
  }
  return deploymentCapabilities.isSupported(SETTINGS_SECTION_CAPABILITY[key])
}

// 任务96/A48：隐藏页面不看部署能力探测结果——能力接口没返回前也必须拦住，
// 否则深链 ?section=weknoracloud 会先渲染出 WeKnora Cloud 凭证页。
//
// 任务93/A72⑥：`eval` 的开关来自异步探测（evalCapability），不能挂在
// deploymentCapabilities.loaded 上——否则探测还没回来就先把深链回退掉，
// 用户从历史记录点进来会莫名落到「常规设置」。改为「探测完成且不可用」才拦。
const isSectionUnavailable = (key: string): boolean => {
  if (isHiddenSettingsSection(key)) return true
  if (key === 'eval') return evalCapability.probed && !evalCapability.available
  return deploymentCapabilities.loaded && !isSectionSupported(key)
}

const canSeeSection = (key: string): boolean => {
  // 无空间（tenant_id == 0）用户仍可访问账户级 userprofile（改密 / 绑定三端 IM）与 general。
  if (key === 'userprofile' || key === 'general') {
    return true
  }
  if (isIntegrationSection(key)) {
    const min = INTEGRATION_TAB_MIN_ROLE[integrationTabFromSection(key)]
    if (!min) return true
    if (authStore.canAccessAllTenants) return true
    return authStore.hasRole(min)
  }
  if (SYSTEM_ADMIN_SECTIONS.has(key)) {
    if (key === 'system-audit-log') {
      return authStore.isSystemAdmin || authStore.canViewTenantAudit || authStore.isCompanyAdmin
    }
    return authStore.isSystemAdmin
  }
  // 模型/默认模型是公司级配置（PRD 7.2-52/A64）：部门管理员与员工看不到。
  if (COMPANY_ADMIN_SETTINGS_SECTIONS.has(key)) {
    return authStore.isCompanyAdmin
  }
  if (key === 'departments') {
    return (
      authStore.isCompanyAdmin ||
      authStore.isDepartmentAdmin ||
      authStore.canAccessAllTenants ||
      authStore.hasRole('admin')
    )
  }
  const min = SETTINGS_SECTION_MIN_ROLE[key] ?? 'viewer'
  // canAccessAllTenants（superuser）和路由层一样必须 bypass，否则 cross-tenant
  // 管理员看不到自己有权操作的入口（参考 TenantMembers.vue 的 canManage）。
  if (authStore.canAccessAllTenants) return true
  return authStore.hasRole(min)
}

const navItems = computed(() => {
  // 一律走 SETTINGS_SECTION_MIN_ROLE 表，避免 ad-hoc isAdmin/isOwner 散落在多处。
  // 服务端在每条路由上仍以 g.Viewer/Admin/Owner 为准，这里只决定 UI 是
  // 否露入口；改动入口规则请同步更新 settingsAccess.ts 和对应后端路由。
  const integrationItems: NavItem[] = INTEGRATION_PREVIEW_ITEMS.map((item) => ({
    key: integrationSectionKey(item.key),
    icon: item.icon.type === 'icon' ? item.icon.name : 'integration',
    emoji: item.icon.type === 'emoji' ? item.icon.value : undefined,
    label: t(`integrations.tabs.${item.key}`),
  }))
  const all: NavItem[] = [
    { key: 'general', icon: 'setting', label: t('general.title') },
    { key: 'ollama', icon: 'server', label: 'Ollama' },
    // 任务96/A48：weknoracloud 的导航项保留在 all 里仅为兼容深链归一化，
    // navItems 的 filter（isSectionSupported）会把它滤掉，界面上看不到。
    { key: 'weknoracloud', icon: '', label: 'WeKnora Cloud' },
    { key: 'models', icon: 'control-platform', label: t('settings.modelManagement') },
    { key: 'websearch', icon: 'search', label: t('settings.webSearchConfig') },
    { key: 'chathistory', icon: 'chat', label: t('chatHistorySettings.title') },
    { key: 'defaults', icon: 'setting-1', label: t('defaultSettings.title') },
    { key: 'memory', icon: 'bulletpoint', label: t('memoryWorkspaceSettings.title') },
    { key: 'vectorstore', icon: 'data-base', label: t('settings.vectorStoreEngine') },
    { key: 'parser', icon: 'file-search', label: t('settings.parserEngine') },
    { key: 'storage', icon: 'cloud', label: t('settings.storageEngine') },
    { key: 'sandbox', icon: 'code', label: t('settings.sandbox.title') },
    // 评测中台（任务93/A72）：仅公司管理员 + 开关开启时可见（见 isSectionSupported）。
    { key: 'eval', icon: 'chart-bubble', label: t('evalPanel.nav') },
    { key: 'system', icon: 'info-circle', label: t('settings.versionInfo') },
    { key: 'system-global', icon: 'server', label: t('settings.system') },
    { key: 'model-catalog', icon: 'control-platform', label: t('modelCatalog.title') },
    { key: 'runtime-queues', icon: 'queue', label: t('settings.taskQueue') },
    { key: 'platform-api-keys', icon: 'secured', label: t('platformApiKeys.title') },
    { key: 'system-audit-log', icon: 'history', label: t('system.globalSettings.audit.tabLabel') },
    { key: 'userprofile', icon: 'user', label: t('userProfile.title') },
    { key: 'mymemory', icon: 'bookmark', label: t('memorySettings.title') },
    // 任务172/A67：纯指令型个人技能。所有登录用户都该看见——它按人隔离，
    // 与角色无关；读 Viewer+、写 Contributor+ 的口径在服务端。
    // 任务175/P1-2：图标用 file-code（tdesign-icons-vue-next 没有 folder-code，写错会渲染空白）。
    { key: 'personal-skills', icon: 'file-code', label: t('personalSkill.title') },
    { key: 'prompt-templates', icon: 'article', label: t('promptTemplateSettings.navTitle') },
    { key: 'assistant', icon: 'assistant', label: t('assistantSettings.title') },
    { key: 'envvars', icon: 'key', label: envNavLabel() },
    { key: 'credentialvault', icon: 'lock-on', label: t('credentialVault.title') },
    { key: 'tenant', icon: 'user-circle', label: t('settings.tenantInfo') },
    { key: 'members', icon: 'usergroup', label: t('tenantMember.title') },
    // 阶段 1d（任务66/A49③）：部门管理。入口仅 admin/owner 可见（后端权威）。
    { key: 'departments', icon: 'usergroup-add', label: t('settings.departments') },
    { key: 'scenario-cards', icon: 'view-module', label: t('scenarioCardSettings.navTitle') },
    ...integrationItems,
  ]
  // 无租户用户（!currentTenantRole）仅放行 canSeeSection 允许的账户/全局项（如 general、userprofile），
  // 不会闪烁空间级 viewer 菜单，同时保留未分配部门用户的改密与 IM 扫码绑定能力。
  return all.filter((it) => canSeeSection(it.key) && isSectionSupported(it.key))
})

const navGroups = computed<NavGroup[]>(() => {
  const itemMap = new Map(navItems.value.map((item) => [item.key, item]))
  const pickItems = (keys: string[]) => keys.map((key) => itemMap.get(key)).filter(Boolean) as NavItem[]
  // 分组：账户 → 空间 → 模型 → 发布集成 → 数据与扩展 → 系统管理 → 平台
  // 关键调整：把个人偏好(general)和用户信息收进「账户」；
  // 把空间内功能开关(chathistory)从「平台」挪到「空间」；
  // 把检索引擎和外部集成合并为「数据与扩展」，避免两个 2~3 项的窄分组。
  return [
    {
      key: 'account',
      label: t('settings.navGroups.account'),
      items: pickItems([
        'general', 'userprofile', 'assistant', 'mymemory',
        'prompt-templates', 'personal-skills', 'envvars', 'credentialvault',
      ]),
    },
    {
      key: 'workspace',
      label: t('settings.navGroups.workspace'),
      items: pickItems(['tenant', 'members', 'departments', 'scenario-cards', 'defaults', 'chathistory', 'memory']),
    },
    {
      key: 'models_runtime',
      label: t('settings.navGroups.modelsRuntime'),
      // 评测中台（任务93/A72）挂在这一组：它测的是检索链路，
      // 与模型/运行时配置同属「系统能力」而不是日常业务操作。
      items: pickItems(['models', 'ollama', 'weknoracloud', 'eval']),
    },
    {
      key: 'integrations',
      label: t('integrations.title'),
      items: pickItems(INTEGRATION_PREVIEW_ITEMS.map((item) => integrationSectionKey(item.key))),
    },
    {
      key: 'data_extensions',
      label: t('settings.navGroups.dataExtensions'),
      items: pickItems([
        'vectorstore',
        'parser',
        'storage',
        'sandbox',
        'websearch',
      ]),
    },
    {
      key: 'system_administration',
      label: t('settings.navGroups.systemAdministration'),
      items: pickItems(['system-global', 'model-catalog', 'runtime-queues', 'platform-api-keys', 'system-audit-log']),
    },
    {
      key: 'platform',
      label: t('settings.navGroups.platform'),
      items: pickItems(['system']),
    },
  ].filter((group) => group.items.length > 0)
})

// 导航项点击处理
const handleNavClick = (item: any) => {
  if (item.children && item.children.length > 0) {
    // 有子菜单，切换展开状态
    const index = expandedMenus.value.indexOf(item.key)
    if (index > -1) {
      expandedMenus.value.splice(index, 1)
    } else {
      expandedMenus.value.push(item.key)
    }
    currentSubSection.value = item.children[0].key
  } else {
    currentSubSection.value = ''
  }

  // 切换到对应页面，并同步 URL 为 ?section=<navKey>（含 integration-claw）。
  // 否则从其它 section 点进来时 query 不变，路由监听会把内容拉回去。
  currentSection.value = item.key
  syncSettingsRoute(item.key)
}

// 子菜单点击处理
const handleSubMenuClick = (parentKey: string, childKey: string) => {
  currentSection.value = parentKey
  currentSubSection.value = childKey

  // 滚动到对应的模型类型区域
  setTimeout(() => {
    const element = document.querySelector(`[data-model-type="${childKey}"]`)
    if (element) {
      element.scrollIntoView({ behavior: 'smooth', block: 'start' })
    }
  }, 100)
}

// 控制弹窗显示
const visible = computed(() => {
  return route.path === '/platform/settings' || uiStore.showSettingsModal
})

useAssistantPageContext(() => {
  if (!visible.value) return null
  const panel = typeof route.query.panel === 'string' ? route.query.panel : ''
  const section = currentSection.value === 'system-global' && panel
    ? `system-global-${panel}`
    : currentSection.value
  return { page: 'settings', section }
})

// 关闭弹窗
const handleClose = () => {
  // Blur before unmount so TDesign textarea autosize won't run on a detached node.
  if (document.activeElement instanceof HTMLElement) {
    document.activeElement.blur()
  }
  uiStore.closeSettings()
  // Only go back when Vue Router knows the previous route is inside the app.
  if (route.path === '/platform/settings') {
    if (!authStore.hasValidTenant) {
      router.push('/platform/office')
      return
    }
    const sec = route.query.section
    if (sec === 'model-catalog' || sec === 'system-global' || sec === 'runtime-queues' || sec === 'platform-api-keys' || sec === 'system-audit-log') {
      router.push('/platform/knowledge-bases')
    } else {
      const back = router.options.history.state.back
      if (typeof back === 'string' && back.startsWith('/platform/')) {
        router.back()
      } else {
        router.push('/platform/knowledge-bases')
      }
    }
  }
}

// Existing in-product shortcuts can still call openSettings; moved tools
// always navigate to the toolbox, with the requested sandbox selection intact.
const redirectToToolbox = (section: string, subSection?: string | null) => {
  if (!isToolboxSection(section)) return false
  uiStore.closeSettings()
  void router.push(toolboxLocation(section, subSection || undefined))
  return true
}

const isPendingEvalProbe = (sectionKey: string): boolean =>
  sectionKey === 'eval' && authStore.isCompanyAdmin && !evalCapability.probed

// 监听初始导航设置
watch(() => uiStore.settingsInitialSection, (section) => {
  if (section && visible.value) {
    const normalizedSection = normalizeSettingsSection(section)
    if (redirectToToolbox(normalizedSection, uiStore.settingsInitialSubSection)) return
    if (isPendingEvalProbe(normalizedSection)) {
      currentSection.value = normalizedSection
      currentSubSection.value = ''
      syncSettingsRoute(normalizedSection)
      return
    }
    const notInNav =
      navItems.value.length > 0 && !navItems.value.some((item) => item.key === normalizedSection)
    if (isSectionUnavailable(normalizedSection) || notInNav) {
      // 任务96：隐藏页或未知/无权限 section 静默回退；部署能力缺失才提示。
      if (isSectionUnavailable(normalizedSection) && !isHiddenSettingsSection(normalizedSection)) {
        MessagePlugin.warning(t('settings.capabilityUnavailable'))
      }
      const fallback = navItems.value[0]?.key || 'general'
      currentSection.value = fallback
      currentSubSection.value = ''
      syncSettingsRoute(fallback)
      return
    }
    currentSection.value = normalizedSection
    syncSettingsRoute(normalizedSection)
    const navItem = (navItems.value as any[]).find((item) => item.key === normalizedSection)
    if (navItem && navItem.children && navItem.children.length > 0) {
      if (!expandedMenus.value.includes(section)) {
        expandedMenus.value.push(section)
      }
      currentSubSection.value = uiStore.settingsInitialSubSection || navItem.children[0].key
      if (uiStore.settingsInitialSubSection) {
        setTimeout(() => {
          const element = document.querySelector(`[data-model-type="${uiStore.settingsInitialSubSection}"]`)
          if (element) {
            element.scrollIntoView({ behavior: 'smooth', block: 'start' })
          }
        }, 300)
      }
    } else {
      currentSubSection.value = ''
    }
  }
}, { immediate: true })

watch(
  () => [
    visible.value,
    route.path,
    route.query.section,
    deploymentCapabilities.loaded,
    evalCapability.probed,
  ] as const,
  ([isVisible, path, section]) => {
    if (!isVisible || path !== '/platform/settings') return
    if (typeof section !== 'string' || !section.trim()) {
      const fallback =
        navItems.value.length > 0 &&
        !isPendingEvalProbe(currentSection.value) &&
        !navItems.value.some((item) => item.key === currentSection.value)
          ? navItems.value[0]?.key || 'general'
          : currentSection.value || navItems.value[0]?.key || 'general'
      currentSection.value = fallback
      syncSettingsRoute(fallback)
      return
    }
    const normalizedSection = normalizeSettingsSectionFromQuery(
      section,
      typeof route.query.tab === 'string' ? route.query.tab : undefined,
    )
    if (redirectToToolbox(normalizedSection)) return
    if (isPendingEvalProbe(normalizedSection)) {
      currentSection.value = normalizedSection
      currentSubSection.value = ''
      syncSettingsRoute(normalizedSection)
      return
    }
    const notInNav =
      navItems.value.length > 0 && !navItems.value.some((item) => item.key === normalizedSection)
    if (isSectionUnavailable(normalizedSection) || notInNav) {
      if (isSectionUnavailable(normalizedSection) && !isHiddenSettingsSection(normalizedSection)) {
        MessagePlugin.warning(t('settings.capabilityUnavailable'))
      }
      const fallback = navItems.value[0]?.key || 'general'
      currentSection.value = fallback
      currentSubSection.value = ''
      syncSettingsRoute(fallback)
      return
    }
    currentSection.value = normalizedSection
    currentSubSection.value = ''
    syncSettingsRoute(normalizedSection)
  },
  { immediate: true },
)

// 切换空间后角色可能变化，原本可见的 admin-only 面板可能消失。
// 如果 currentSection 落到了不再显示的 key 上，就回退到第一个可见项。
watch(
  [navItems, () => evalCapability.probed] as const,
  ([items]) => {
    if (items.length === 0) return
    if (isPendingEvalProbe(currentSection.value)) return
    if (!items.some((item) => item.key === currentSection.value)) {
      const fallback = items[0]?.key || 'general'
      currentSection.value = fallback
      currentSubSection.value = ''
      syncSettingsRoute(fallback)
    }
  },
  { immediate: true },
)

// Esc / 遮罩点击关闭（与其他设置类弹窗共用同一壳层交互）
const modalShell = useModalShell({
  visible: () => visible.value,
  close: handleClose,
})

// 处理快捷导航事件
const handleSettingsNav = (e: CustomEvent) => {
  const { section, subsection } = e.detail
  if (section) {
    const normalizedSection = normalizeSettingsSection(section)
    if (redirectToToolbox(normalizedSection, subsection)) return
    if (isPendingEvalProbe(normalizedSection)) {
      currentSection.value = normalizedSection
      currentSubSection.value = ''
      syncSettingsRoute(normalizedSection)
      return
    }
    const notInNav =
      navItems.value.length > 0 && !navItems.value.some((item) => item.key === normalizedSection)
    if (isSectionUnavailable(normalizedSection) || notInNav) {
      if (isSectionUnavailable(normalizedSection) && !isHiddenSettingsSection(normalizedSection)) {
        MessagePlugin.warning(t('settings.capabilityUnavailable'))
      }
      const fallback = navItems.value[0]?.key || 'general'
      currentSection.value = fallback
      currentSubSection.value = ''
      syncSettingsRoute(fallback)
      return
    }
    currentSection.value = normalizedSection
    syncSettingsRoute(normalizedSection)
    // 如果有子菜单，自动展开
    const navItem = (navItems.value as any[]).find((item: any) => item.key === normalizedSection)
    if (navItem && navItem.children && navItem.children.length > 0) {
      if (!expandedMenus.value.includes(section)) {
        expandedMenus.value.push(section)
      }
      // 如果有 subsection，选中对应的子菜单项
      currentSubSection.value = subsection || navItem.children[0].key
    }
  }
}

onMounted(() => {
  window.addEventListener('settings-nav', handleSettingsNav as EventListener)
})

// 任务93/A72⑥：评测入口的可见性依赖后端开关，开关值不下发前端，靠一次
// 404 探测判定。只在「公司管理员」身份下探测（员工看不到入口，不必多发请求）。
//
// 用 watch 而不是 onMounted：挂载时 currentTenantRole 常常还没加载完，
// 那时 isCompanyAdmin 仍是 false，一次性判断会永远错过。
//
// 任务190/A101（8-DEF-6）：**必须同时要求设置面板真的打开**才探测。
// 本组件挂在 `platform/index.vue` 上（所有平台路由都活着），只按身份判断
// 会让每次进任何页面都发一次 `GET /api/v1/eval/status`；后端开关关闭时
// 该端点按设计返回 404（见 RegisterEvalConsoleRoutes 注释），于是全平台
// 控制台都刷一条 404 噪音。加上 `visible` 后，只有真正打开设置页的管理员
// 才会触发——既消除噪音，又保留了"开关关闭时入口不出现"的原有语义。
watch(
  () => [authStore.isCompanyAdmin, visible.value] as const,
  ([isAdmin, isVisible]) => {
    if (isAdmin && isVisible) void evalCapability.ensureProbed()
  },
  { immediate: true },
)

watch(currentSection, () => {
  if (document.activeElement instanceof HTMLElement) {
    document.activeElement.blur()
  }
})

onUnmounted(() => {
  window.removeEventListener('settings-nav', handleSettingsNav as EventListener)
})
</script>

<style lang="less">
.settings-modal-shell.all-settings-overlay > .settings-modal {
  max-width: 1280px;
  height: 900px;
}
</style>

<style lang="less" scoped>
/* 遮罩层 */
/* 弹窗容器 */
/* 关闭按钮 */
/* 左侧导航栏：略紧凑于最初版，字号与留白适中 */
.expand-icon {
  margin-left: 4px;
  font-size: var(--app-text-base);
  transition: transform var(--app-motion-base) ease;
}

/* 子菜单 */
.submenu {
  margin-left: 28px;
  margin-bottom: 3px;
  overflow: hidden;
}

.submenu-item {
  padding: 5px 12px;
  margin-bottom: 2px;
  border-radius: var(--app-radius-xs);
  cursor: pointer;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-md);
  transition: all var(--app-motion-base) ease;
  user-select: none;

  &:hover {
    background-color: var(--td-bg-color-container-hover);
    color: var(--td-text-color-primary);
  }

  &.active {
    background-color: var(--td-bg-color-secondarycontainer);
    color: var(--td-brand-color);
    font-weight: 500;
  }
}

.submenu-label {
  display: block;
}

/* 子菜单动画 */
.submenu-enter-active,
.submenu-leave-active {
  transition: all var(--app-motion-base) ease;
}

.submenu-enter-from {
  opacity: 0;
  max-height: 0;
}

.submenu-enter-to {
  opacity: 1;
  max-height: 300px;
}

.submenu-leave-from {
  opacity: 1;
  max-height: 300px;
}

.submenu-leave-to {
  opacity: 0;
  max-height: 0;
}

/* 右侧内容区域 */
.content-wrapper {
  width: 100%;
  min-width: 0;
  box-sizing: border-box;
  padding: 40px 48px;

  /* 表格页面缩小内边距，为多列内容留出空间。 */
  &--wide {
    padding: 32px 36px 40px;
  }

  &--full {
    padding: 30px 34px 40px;
  }

  &--resource-list {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    padding: 20px 28px 0;

    > .section {
      flex: 1;
      min-height: 0;
    }

    @media (max-width: 720px) {
      padding: 16px 16px 0;
    }
  }
}

.section {
  animation: fadeIn 0.3s ease;
}

@keyframes fadeIn {
  from {
    opacity: 0;
    transform: translateY(10px);
  }

  to {
    opacity: 1;
    transform: translateY(0);
  }
}

/* 弹窗动画 */
/* 滚动条样式 */
.role-denied {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  padding: 64px 24px;
  gap: 12px;
  min-height: 240px;

  .role-denied-icon {
    color: var(--td-text-color-placeholder);
  }

  .role-denied-title {
    font-size: var(--app-text-xl);
    font-weight: 600;
    color: var(--td-text-color-primary);
  }

  .role-denied-desc {
    font-size: var(--app-text-md);
    color: var(--td-text-color-secondary);
    max-width: 360px;
    line-height: 1.6;
  }
}
</style>
