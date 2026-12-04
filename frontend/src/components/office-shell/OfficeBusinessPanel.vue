<template>
  <!--
    任务193/A104（D4）：办公室内嵌业务面板。

    四类高频业务（知识库、自动化、文档工作流、我的协同）在办公室里**就地打开**，
    办公室留在后面。**功能骨架版**——精细视觉留任务 195。

    为什么不自建列表数据：面板必须显示**这类业务当前有什么**，所以它按需
    拉真实白名单接口（知识库列表 / 自动化列表 / 文档工作流列表 / 我的待回复
    批示），而不是复用办公室同事列表冒充业务数据。空态只在真的没有数据时出现。

    为什么每类都只取白名单字段：面板是「扫一眼」的入口，不放正文、文件名、
    路径或提问原文，完整检索与分页留在完整页。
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
      <div v-if="loading" class="office-business-panel__loading">
        <t-icon name="loading" />
        <span>{{ loadingLabel }}</span>
      </div>
      <ul v-else-if="items.length" class="office-business-panel__list">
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
  /** 列表行（由宿主按需加载真实业务列表后传入；空数组才走空态）。 */
  items: BusinessPanelItem[]
  /** 正在加载真实列表。 */
  loading?: boolean
}>()

defineEmits<{
  (e: 'close'): void
  (e: 'openFull'): void
  (e: 'askAssistant'): void
  (e: 'openItem', item: BusinessPanelItem): void
}>()

const { t, te } = useI18n()

const closeLabel = computed(() => (te('officeShell.panel.close') ? t('officeShell.panel.close') : '关闭'))
const loadingLabel = computed(() =>
  te('officeShell.panel.loading') ? t('officeShell.panel.loading') : '加载中…',
)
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
/* 任务195/A106：暖陶土毛玻璃内嵌业务面板，上移 bottom 避让底部对话坞。 */
.office-business-panel {
  position: fixed;
  right: var(--app-space-6);
  bottom: 84px;
  width: min(392px, calc(100vw - 24px));
  max-height: min(60vh, 520px);
  display: flex;
  flex-direction: column;
  z-index: var(--app-z-overlay, 40);
  background: color-mix(in srgb, var(--td-bg-color-container) 94%, color-mix(in srgb, #e5c3a6 12%, transparent));
  backdrop-filter: blur(14px);
  border: 1px solid color-mix(in srgb, #c8643c 20%, var(--td-component-stroke));
  border-radius: var(--app-radius-xl);
  box-shadow: 0 12px 32px color-mix(in srgb, #5a3825 14%, transparent);
  overflow: hidden;
}

.office-business-panel__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--app-space-3) var(--app-space-4);
  border-bottom: 1px solid var(--td-component-stroke);
}

.office-business-panel__title {
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.office-business-panel__close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-secondary);
  cursor: pointer;
  font-size: var(--app-text-sm);
  transition: background var(--app-motion-fast) ease, color var(--app-motion-fast) ease;
}

.office-business-panel__close:hover {
  background: var(--td-bg-color-container-hover);
  color: var(--td-text-color-primary);
}

.office-business-panel__body {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-3) var(--app-space-4);
}

.office-business-panel__desc {
  margin: 0 0 var(--app-space-2);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  line-height: 1.5;
}

.office-business-panel__loading {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: var(--app-space-3) 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.office-business-panel__list {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
}

.office-business-panel__item-main {
  display: flex;
  width: 100%;
  flex-direction: column;
  align-items: flex-start;
  gap: 3px;
  padding: var(--app-space-2) 10px;
  border: 1px solid transparent;
  border-radius: var(--app-radius-md);
  background: transparent;
  text-align: left;
  cursor: pointer;
  transition: background var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;
}

.office-business-panel__item-main:hover {
  background: var(--td-bg-color-container-hover);
  border-color: var(--td-component-stroke);
}

.office-business-panel__item-title {
  color: var(--td-text-color-primary);
  font-size: var(--app-text-md);
  font-weight: 500;
}

.office-business-panel__item-meta,
.office-business-panel__empty {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.office-business-panel__foot {
  display: flex;
  justify-content: flex-end;
  gap: var(--app-space-2);
  padding: var(--app-space-3) var(--app-space-4);
  border-top: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
}

@media (max-width: 767px) {
  .office-business-panel {
    right: var(--app-space-3);
    bottom: 72px;
  }
}
</style>
