<template>
  <!--
    任务193/A104（D4）：办公室内嵌业务面板。

    四类高频业务（知识库、自动化、文档工作流、我的协同）在办公室里**就地打开**，
    办公室留在后面。**功能骨架版**——精细视觉留任务 195。

    为什么不直接复用整页：那四页都带自己的侧栏与面包屑，塞进浮层会双重导航。
    这里只暴露「这类业务当前要处理什么」与两个出口：
      - 「打开完整页」→ 旧深链 100% 可达（全屏也不会丢）；
      - 「让助手做」→ 开新会话，把引导词交给统一助手。
  -->
  <div v-if="visible" class="office-business-panel" role="dialog" :aria-label="title">
    <header class="office-business-panel__head">
      <span class="office-business-panel__title">{{ title }}</span>
      <button type="button" class="office-business-panel__close" :aria-label="closeLabel" @click="$emit('close')">
        ✕
      </button>
    </header>

    <div class="office-business-panel__body">
      <p v-if="description" class="office-business-panel__desc">{{ description }}</p>
      <ul v-if="items.length" class="office-business-panel__list">
        <li v-for="item in items" :key="item.id" class="office-business-panel__item">
          <button type="button" class="office-business-panel__item-main" @click="$emit('openItem', item)">
            <span class="office-business-panel__item-title">{{ item.title }}</span>
            <span v-if="item.meta" class="office-business-panel__item-meta">{{ item.meta }}</span>
          </button>
        </li>
      </ul>
      <p v-else class="office-business-panel__empty">{{ emptyLabel }}</p>
    </div>

    <footer class="office-business-panel__foot">
      <t-button variant="outline" size="small" @click="$emit('openFull')">{{ openFullLabel }}</t-button>
      <t-button theme="primary" size="small" @click="$emit('askAssistant')">{{ askLabel }}</t-button>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

/** 面板里的一行（白名单字段：只有标题与一行元信息）。 */
export interface BusinessPanelItem {
  id: string
  title: string
  meta?: string
}

const props = defineProps<{
  visible: boolean
  /** 面板标题（已按 i18n 解析好的文案）。 */
  title: string
  /** 一句话说明这类业务当前关注什么。 */
  description?: string
  /** 列表行（可为空，走空态）。 */
  items: BusinessPanelItem[]
}>()

defineEmits<{
  (e: 'close'): void
  (e: 'openFull'): void
  (e: 'askAssistant'): void
  (e: 'openItem', item: BusinessPanelItem): void
}>()

const { t, te } = useI18n()

const closeLabel = computed(() => (te('common.close') ? t('common.close') : '关闭'))
const emptyLabel = computed(() =>
  te('officeShell.panel.empty') ? t('officeShell.panel.empty') : '暂时没有需要处理的事项',
)
const openFullLabel = computed(() =>
  te('officeShell.panel.openFull') ? t('officeShell.panel.openFull') : '打开完整页',
)
const askLabel = computed(() =>
  te('officeShell.console.askAssistant') ? t('officeShell.console.askAssistant') : '让助手做',
)

// props 仅用于模板；显式引用避免 noUnusedLocals 误报。
void props
</script>

<style scoped>
.office-business-panel {
  position: fixed;
  right: 24px;
  bottom: 24px;
  width: min(380px, calc(100vw - 32px));
  max-height: min(60vh, 520px);
  display: flex;
  flex-direction: column;
  z-index: var(--app-z-overlay, 40);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-lg);
  box-shadow: var(--td-shadow-2);
}

.office-business-panel__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 14px;
  border-bottom: 1px solid var(--td-component-border);
}

.office-business-panel__title {
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.office-business-panel__close {
  border: 0;
  background: transparent;
  color: var(--td-text-color-secondary);
  cursor: pointer;
  font-size: var(--app-text-sm);
}

.office-business-panel__body {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  padding: 10px 14px;
}

.office-business-panel__desc {
  margin: 0 0 8px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.office-business-panel__list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.office-business-panel__item-main {
  display: flex;
  width: 100%;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  padding: 8px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  text-align: left;
  cursor: pointer;
}

.office-business-panel__item-main:hover {
  background: var(--td-bg-color-container-hover);
}

.office-business-panel__item-title {
  color: var(--td-text-color-primary);
  font-size: var(--app-text-md);
}

.office-business-panel__item-meta,
.office-business-panel__empty {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.office-business-panel__foot {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  padding: 10px 14px;
  border-top: 1px solid var(--td-component-border);
}
</style>
