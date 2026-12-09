<template>
  <!--
    全站业务子页面统一顶部工作台导航栏（PlatformTopNav）。
    当用户从 `/platform/office` 进入任意子页面（对话、知识库、智能体、公文、协同、运营、审计等）时：
      - 提供统一的「返回数字办公室」主入口与高频模块页签切换，解决默认隐藏旧侧边栏后的导航孤岛问题；
      - 右侧统一挂载「我的控制台」全模块抽屉、「⌘K」全局跳转、「经典侧栏」开关、「系统设置」与「AI 助手」开关；
      - 与数字办公室的玻璃质感卡片共享 `--app-surface-glass` / `--app-surface-stroke` 视觉令牌。
  -->
  <header class="platform-topnav" role="navigation" :aria-label="ui.topNav.mainNavAria">
    <div class="platform-topnav__left">
      <button
        type="button"
        class="platform-topnav__home"
        @click="goOffice"
      >
        <span class="platform-topnav__home-dot">
          <t-icon name="home" size="15px" />
        </span>
        <span>{{ t('officeCollaboration.hud.title') }}</span>
      </button>

      <span class="platform-topnav__sep" aria-hidden="true"></span>

      <nav class="platform-topnav__tabs" :aria-label="ui.topNav.tabsNavAria">
        <button
          v-for="tab in visibleNavTabs"
          :key="tab.key"
          type="button"
          class="platform-topnav__tab"
          :class="{ 'is-active': isTabActive(tab.pathPrefix) }"
          @click="router.push(tab.to)"
        >
          <t-icon :name="tab.icon" size="15px" />
          <span>{{ tab.label }}</span>
        </button>
      </nav>
    </div>

    <div class="platform-topnav__right">
      <LocalProjectTriggerButton class="platform-topnav__hide-sm" />

      <button
        type="button"
        class="platform-topnav__pill"
        data-guide="office-console-trigger"
        @click="consoleVisible = true"
      >
        <t-icon name="app" size="14px" />
        <span class="platform-topnav__hide-sm">{{ t('officeShell.console.trigger') }}</span>
      </button>

      <button
        type="button"
        class="platform-topnav__pill platform-topnav__hide-sm"
        @click="commandPalette.openPalette('')"
      >
        <t-icon name="search" size="14px" />
        <span>⌘K</span>
      </button>

      <t-tooltip :content="t('menu.settings')" placement="bottom">
        <button
          type="button"
          class="platform-topnav__icon-btn"
          :aria-label="t('menu.settings')"
          @click="router.push('/platform/settings')"
        >
          <t-icon name="setting" size="16px" />
        </button>
      </t-tooltip>

      <button
        type="button"
        class="platform-topnav__assistant-btn"
        :class="{ 'is-open': assistant.visible }"
        @click="assistant.toggle()"
      >
        <t-icon name="chat" size="14px" />
        <span class="platform-topnav__hide-sm">{{ t('assistant.title') }}</span>
      </button>

      <t-tooltip :content="`${authStore.user?.username || authStore.user?.email || ''} · ${t('menu.logout')}`" placement="bottom">
        <button
          type="button"
          class="platform-topnav__logout-btn"
          :aria-label="t('menu.logout')"
          @click="handleTopNavLogout"
        >
          <t-icon name="logout" size="15px" />
          <span class="platform-topnav__hide-sm">{{ t('auth.logout') }}</span>
        </button>
      </t-tooltip>
    </div>

    <PersonalConsoleOverlay v-model:visible="consoleVisible" @open-panel="onConsoleOpenPanel" />
  </header>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getOfficeUiCopy } from '@/i18n/officeUiCopy'
import { useRoute, useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'

import { logout as logoutApi } from '@/api/auth'
import LocalProjectTriggerButton from '@/components/LocalProjectTriggerButton.vue'
import PersonalConsoleOverlay from '@/components/office-shell/PersonalConsoleOverlay.vue'
import { useAssistantStore } from '@/stores/assistant'
import { useAuthStore } from '@/stores/auth'
import { useCommandPaletteStore } from '@/stores/commandPalette'

const { t, locale } = useI18n()
const ui = computed(() => getOfficeUiCopy(locale.value))
const route = useRoute()
const router = useRouter()
const assistant = useAssistantStore()
const authStore = useAuthStore()
const commandPalette = useCommandPaletteStore()

const consoleVisible = ref(false)

interface NavTab {
  key: string
  label: string
  icon: string
  to: string
  pathPrefix: string
  minAdmin?: boolean
}

const visibleNavTabs = computed<NavTab[]>(() => {
  const base: NavTab[] = [
    {
      key: 'chat',
      label: t('menu.myChats'),
      icon: 'chat',
      to: '/platform/creatChat',
      pathPrefix: '/platform/chat|/platform/creatChat',
    },
    {
      key: 'kb',
      label: t('menu.knowledgeBase'),
      icon: 'book',
      to: '/platform/knowledge-bases',
      pathPrefix: '/platform/knowledge-bases',
    },
    {
      key: 'agents',
      label: t('menu.agents'),
      icon: 'robot',
      to: '/platform/agents',
      pathPrefix: '/platform/agents',
    },
    {
      key: 'workflows',
      label: t('menu.workflows'),
      icon: 'share',
      to: '/platform/workflows',
      pathPrefix: '/platform/workflows',
    },
    {
      key: 'docwf',
      label: t('menu.documentWorkflows'),
      icon: 'file',
      to: '/platform/document-workflows',
      pathPrefix: '/platform/document-workflows',
    },
    {
      key: 'mycollab',
      label: t('menu.myCollaboration'),
      icon: 'chat',
      to: '/platform/my-collaboration',
      pathPrefix: '/platform/my-collaboration',
    },
  ]
  if (authStore.isCompanyAdmin || authStore.isDepartmentAdmin) {
    base.push({
      key: 'ops',
      label: t('menu.operations'),
      icon: 'chart',
      to: '/platform/operations',
      pathPrefix: '/platform/operations',
      minAdmin: true,
    })
  }
  return base
})

function isTabActive(prefixes: string): boolean {
  const cur = route.path
  return prefixes.split('|').some((p) => cur === p || cur.startsWith(`${p}/`))
}

function goOffice() {
  void router.push('/platform/office')
}

function onConsoleOpenPanel(path: string) {
  consoleVisible.value = false
  void router.push(`/platform/${path}`)
}

async function handleTopNavLogout() {
  try {
    await logoutApi()
  } catch {
    // 清理本地令牌并回退登录页
  }
  authStore.logout()
  MessagePlugin.success(t('menu.logoutSuccess'))
  await router.replace('/login')
}
</script>

<style scoped>
.platform-topnav {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-3);
  height: 54px;
  padding: 0 var(--app-space-5);
  border-bottom: 2px solid #d2b99b;
  background: var(--app-clay-shell);
  box-shadow:
    inset 0 2px 1.5px rgba(255, 255, 255, 0.95),
    inset 0 -3px 6px rgba(164, 126, 86, 0.18),
    0 8px 20px rgba(62, 38, 16, 0.14);
  backdrop-filter: blur(16px);
  z-index: var(--z-sticky);
  box-sizing: border-box;
}

.platform-topnav__left {
  flex: 1 1 auto;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
  overflow: hidden;
}

.platform-topnav__right {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.platform-topnav__logout-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 32px;
  padding: 0 11px;
  border-radius: var(--app-radius-pill);
  border: 1.5px solid rgba(220, 38, 38, 0.28);
  background: rgba(254, 242, 242, 0.9);
  color: #b91c1c;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  cursor: pointer;
}

.platform-topnav__logout-btn:hover {
  background: #fee2e2;
  border-color: rgba(220, 38, 38, 0.5);
}

.platform-topnav__home {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 14px 0 6px;
  border: 1.5px solid #fff9f0;
  border-radius: var(--app-radius-pill);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-sm);
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
}

.platform-topnav__home:hover {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
}

.platform-topnav__home-dot {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: var(--app-radius-pill);
  background: var(--td-brand-color);
  color: var(--td-text-color-anti);
}

.platform-topnav__sep {
  width: 1px;
  height: 18px;
  background: var(--td-component-stroke);
  flex: 0 0 auto;
}

.platform-topnav__tabs {
  flex: 1 1 auto;
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
  padding-right: var(--app-space-3);
  overflow-x: auto;
  scrollbar-width: none;
  mask-image: linear-gradient(90deg, #000 calc(100% - 16px), transparent 100%);
  -webkit-mask-image: linear-gradient(90deg, #000 calc(100% - 16px), transparent 100%);
}

.platform-topnav__tabs::-webkit-scrollbar {
  display: none;
}

.platform-topnav__tab {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 32px;
  padding: 0 10px;
  border: 1px solid transparent;
  border-radius: var(--app-radius-md);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-sm);
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
}

.platform-topnav__tab:hover {
  background: var(--td-bg-color-container-hover);
  color: var(--td-text-color-primary);
}

.platform-topnav__tab.is-active {
  border-color: #fff9f0;
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
  color: var(--td-brand-color);
  font-weight: 700;
}

.platform-topnav__pill {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 32px;
  padding: 0 12px;
  border: 1.5px solid #fff9f0;
  border-radius: var(--app-radius-lg);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
}

.platform-topnav__pill:hover {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
}

.platform-topnav__icon-btn {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  padding: 0;
  border: 1.5px solid #fff9f0;
  border-radius: var(--app-radius-lg);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
  color: var(--td-text-color-secondary);
  cursor: pointer;
}

.platform-topnav__icon-btn:hover,
.platform-topnav__icon-btn.is-active {
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-brand-color);
}

.platform-topnav__assistant-btn {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 32px;
  padding: 0 14px;
  border: 1.5px solid #93c5fd;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #eff6ff 0%, #dbeafe 100%);
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.9),
    0 2.5px 0 #93c5fd,
    0 5px 12px rgba(37, 99, 235, 0.16);
  color: var(--td-brand-color);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
}

.platform-topnav__assistant-btn.is-open,
.platform-topnav__assistant-btn:hover {
  background: var(--td-brand-color);
  color: var(--td-text-color-anti);
}

@container (max-width: 980px) {
  .platform-topnav {
    padding: 0 var(--app-space-3);
  }

  .platform-topnav__hide-sm {
    display: none;
  }
}

@media (max-width: 900px) {
  .platform-topnav {
    padding: 0 var(--app-space-3);
  }

  .platform-topnav__hide-sm {
    display: none;
  }
}
</style>
