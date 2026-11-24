<template>
  <div v-if="visible" ref="menuRef" class="slash-menu" :style="style" @click.stop>
    <div class="slash-menu__head">
      <t-icon name="slash" />
      <span class="slash-menu__title">{{ $t('slashTemplates.title') }}</span>
      <span v-if="query" class="slash-menu__query">/{{ query }}</span>
    </div>

    <div v-if="grouped.length === 0" class="slash-menu__empty">
      {{ $t('slashTemplates.empty') }}
    </div>

    <div v-else class="slash-menu__list">
      <template v-for="group in grouped" :key="group.scope">
        <div class="slash-menu__group">{{ scopeLabel(group.scope) }}</div>
        <button
          v-for="item in group.items"
          :key="item.id"
          type="button"
          class="slash-menu__item"
          :class="{ 'is-active': item.id === activeId }"
          @mouseenter="$emit('hover', item.id)"
          @click="$emit('select', item)"
        >
          <span class="slash-menu__item-title">{{ item.title }}</span>
          <span v-if="item.variables.length" class="slash-menu__item-vars">{{ varsLabel(item) }}</span>
          <span class="slash-menu__item-body">{{ preview(item.body) }}</span>
        </button>
      </template>
    </div>

    <div class="slash-menu__foot">{{ $t('slashTemplates.hint') }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PromptTemplate } from '@/api/prompt-template'
import { groupTemplates } from '@/composables/slashTemplates'

const { t } = useI18n()

const props = defineProps<{
  visible: boolean
  style: Record<string, string>
  items: PromptTemplate[]
  query: string
  activeIndex: number
}>()

defineEmits<{
  (e: 'select', item: PromptTemplate): void
  (e: 'hover', id: string): void
  (e: 'close'): void
}>()

const menuRef = ref<HTMLElement | null>(null)

const grouped = computed(() => groupTemplates(props.items))

/** 把扁平索引映射成「当前高亮的是哪一个模板」——分组展示后索引不能直接用。 */
const activeId = computed(() => props.items[props.activeIndex]?.id ?? '')

watch(
  [() => props.visible, activeId],
  async ([vis, id]) => {
    if (!vis || !id) return
    await nextTick()
    const activeEl = menuRef.value?.querySelector<HTMLElement>('.slash-menu__item.is-active')
    activeEl?.scrollIntoView({ block: 'nearest' })
  },
)

function scopeLabel(scope: string): string {
  switch (scope) {
    case 'company':
      return t('slashTemplates.scopeCompany')
    case 'department':
      return t('slashTemplates.scopeDepartment')
    case 'personal':
      return t('slashTemplates.scopePersonal')
    default:
      return scope
  }
}

/** 预览截断：面板里每行只有一行位置，长正文会把标题挤没。 */
function preview(body: string): string {
  const flat = body.replace(/\s+/g, ' ').trim()
  return flat.length > 60 ? `${flat.slice(0, 60)}…` : flat
}

/**
 * varsLabel 拼出 `{{a}} {{b}}` 形式的变量提示。
 *
 * 为什么不在模板里直接写：Vue 模板会把 `{{ }}` 当插值，`{{${v}}}` 这种
 * 嵌套写法在编译期就报 "Unexpected token"。所以在这里拼好字符串再渲染。
 */
function varsLabel(item: PromptTemplate): string {
  return item.variables.map((v) => '\u007b\u007b' + v + '\u007d\u007d').join(' ')
}
</script>

<style scoped>
.slash-menu {
  position: fixed;
  z-index: 3000;
  width: 420px;
  max-width: calc(100vw - 16px);
  max-height: 380px;
  display: flex;
  flex-direction: column;
  /* 一律用主题令牌：字面量字号/圆角会被 styleGuard 拦住，也让深色模式失配。 */
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-md);
  box-shadow: 0 6px 24px rgba(0, 0, 0, 0.12);
  overflow: hidden;
  font-size: var(--app-text-md);
}

.slash-menu__head {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--td-component-border);
  color: var(--td-text-color-secondary);
}

.slash-menu__title {
  font-weight: 500;
}

.slash-menu__query {
  margin-left: auto;
  color: var(--td-text-color-placeholder);
}

.slash-menu__empty {
  padding: 24px 12px;
  text-align: center;
  color: var(--td-text-color-placeholder);
}

.slash-menu__list {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  padding: 4px 0;
}

.slash-menu__group {
  padding: 6px 12px 2px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.slash-menu__item {
  display: block;
  width: 100%;
  padding: 6px 12px;
  border: 0;
  background: transparent;
  text-align: left;
  cursor: pointer;
  line-height: 1.4;
}

.slash-menu__item.is-active {
  background: var(--td-bg-color-container-hover);
}

.slash-menu__item-title {
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.slash-menu__item-vars {
  margin-left: 6px;
  font-size: var(--app-text-sm);
  color: var(--td-brand-color);
}

.slash-menu__item-body {
  display: block;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.slash-menu__foot {
  flex-shrink: 0;
  padding: 6px 12px;
  border-top: 1px solid var(--td-component-border);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}
</style>
