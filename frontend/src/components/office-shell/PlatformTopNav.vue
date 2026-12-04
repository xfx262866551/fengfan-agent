<template>
  <!--
    全站业务子页面统一顶部工作台导航栏（PlatformTopNav）。
    当用户从 `/platform/office` 进入任意子页面（对话、知识库、智能体、公文、协同、运营、审计等）时：
      - 提供统一的「返回数字办公室」主入口与高频模块页签切换，解决默认隐藏旧侧边栏后的导航孤岛问题；
      - 右侧统一挂载「我的控制台」全模块抽屉、「⌘K」全局跳转、「经典侧栏」开关、「系统设置」与「AI 助手」开关；
      - 与数字办公室的玻璃质感卡片共享 `--app-surface-glass` / `--app-surface-stroke` 视觉令牌。
  -->
  <header class="platform-topnav" role="navigation" aria-label="企业工作台主导航">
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

      <nav class="platform-topnav__tabs" aria-label="核心模块快捷切换">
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

      <t-tooltip :content="uiStore.classicSidebarVisible ? '收起经典侧栏' : '展开经典侧栏'" placement="bottom">
        <button
          type="button"
          class="platform-topnav__icon-btn platform-topnav__hide-sm"
          :class="{ 'is-active': uiStore.classicSidebarVisible }"
          :aria-label="uiStore.classicSidebarVisible ? '收起经典侧栏' : '展开经典侧栏'"
          @click="uiStore.setClassicSidebarVisible(!uiStore.classicSidebarVisible)"
        >
          <t-icon name="view-list" size="16px" />
        </button>
      </t-tooltip>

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
    </div>

    <PersonalConsoleOverlay v-model:visible="consoleVisible" @open-panel="onConsoleOpenPanel" />
  </header>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'

import LocalProjectTriggerButton from '@/components/LocalProjectTriggerButton.vue'
import PersonalConsoleOverlay from '@/components/office-shell/PersonalConsoleOverlay.vue'
import { useAssistantStore } from '@/stores/assistant'
import { useAuthStore } from '@/stores/auth'
import { useCommandPaletteStore } from '@/stores/commandPalette'
import { useUIStore } from '@/stores/ui'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const assistant = useAssistantStore()
const authStore = useAuthStore()
const commandPalette = useCommandPaletteStore()
const uiStore = useUIStore()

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
</script>

<style scoped>
.platform-topnav {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-3);
  height: 50px;
  padding: 0 var(--app-space-5);
  border-bottom: 1px solid var(--app-surface-stroke, var(--td-component-stroke));
  background: var(--app-surface-glass, var(--td-bg-color-container));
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

.platform-topnav__home {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 12px 0 6px;
  border: 1px solid var(--app-surface-stroke, var(--td-component-stroke));
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  box-shadow: 0 2px 0 color-mix(in srgb, var(--td-text-color-primary) 6%, transparent);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-sm);
  font-weight: 600;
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
  border-color: color-mix(in srgb, var(--td-brand-color) 24%, var(--td-component-stroke));
  background: color-mix(in srgb, var(--td-brand-color) 10%, var(--td-bg-color-container));
  color: var(--td-brand-color);
  font-weight: 600;
}

.platform-topnav__pill {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 10px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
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
  width: 30px;
  height: 30px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: var(--app-radius-md);
  background: transparent;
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
  height: 30px;
  padding: 0 12px;
  border: 1px solid color-mix(in srgb, var(--td-brand-color) 32%, var(--td-component-stroke));
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, var(--td-brand-color) 10%, var(--td-bg-color-container));
  color: var(--td-brand-color);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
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
