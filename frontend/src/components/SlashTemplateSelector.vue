<template>
  <div v-if="visible" ref="menuRef" class="slash-menu" :style="style" @click.stop>
    <div class="slash-menu__head">
      <t-icon name="slash" />
      <span class="slash-menu__title">{{ $t('slashTemplates.title') }}</span>
      <span v-if="query" class="slash-menu__query">/{{ query }}</span>
    </div>

    <!-- 任务191/A102 定点返工（P1-C）：空态必须同时考虑业务动作。
         原条件只看 `grouped.length === 0`，于是租户 0 条自定义模板时整个
         菜单被换成「暂无模板」——业务动作分组永远看不见，`/` 形同虚设。 -->
    <div v-if="grouped.length === 0 && businessActions.length === 0" class="slash-menu__empty">
      {{ $t('slashTemplates.empty') }}
    </div>

    <div v-else class="slash-menu__list">
      <!-- 任务191/A102 复核返工（P1-6）：「业务动作」分组。
           与既有公司/部门/个人三级提示词模板**并存**，按当前角色过滤：
           无权动作不出现（决策 7）。点击后把引导词预填进输入框，
           由统一助手以发起人身份执行（风险动作仍有 ExecutionGuard
           与同源二次确认，真实门禁在服务端）。 -->
      <template v-if="businessActions.length">
        <div class="slash-menu__group">{{ t('officeActions.groupTitle') }}</div>
        <button
          v-for="action in businessActions"
          :key="action.key"
          type="button"
          class="slash-menu__item slash-menu__item--action"
          :class="{ 'is-active': actionId(action) === activeId }"
          @mouseenter="$emit('hover', actionId(action))"
          @click="selectAction(action)"
        >
          <span class="slash-menu__item-title">{{ actionLabel(action) }}</span>
          <span class="slash-menu__item-body">{{ actionDescription(action) }}</span>
        </button>
      </template>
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
// 任务191/A102（P1-6）：按角色过滤的业务动作目录（纯函数，可单测）。
import {
  visibleBusinessActions,
  type BusinessAction,
} from '@/utils/assistantMentions'
// 任务191/A102 定点返工（P1-C）：过滤/形状与键盘导航共用同一实现。
import { filterBusinessActions } from '@/utils/slashBusinessActions'
import { useAuthStore } from '@/stores/auth'

const { t, locale } = useI18n()

const props = defineProps<{
  visible: boolean
  style: Record<string, string>
  /** 只含提示词模板（业务动作由本组件按角色渲染）。 */
  items: PromptTemplate[]
  query: string
  activeIndex: number
  /**
   * 扁平可选序列里当前高亮的条目 id（含业务动作的 `action:*`）。
   * 由 Input-field 统一维护，保证"看到第几条"与"回车选中第几条"一致。
   */
  activeId: string
}>()

const emit = defineEmits<{
  (e: 'select', item: PromptTemplate): void
  (e: 'hover', id: string): void
  (e: 'close'): void
}>()

const menuRef = ref<HTMLElement | null>(null)
const authStore = useAuthStore()

const grouped = computed(() => groupTemplates(props.items))

/**
 * 当前身份可见的业务动作。
 *
 * 任务191/A102 定点返工（P1-C）：过滤逻辑与 Input-field 的键盘导航**共用**
 * `utils/slashBusinessActions`。两处各算一遍时，只要条件略有差异就会出现
 * "看得见选不中"（本轮实测的真实缺陷），共用后菜单顺序与可选项天然一致。
 */
const businessActions = computed(() => filterBusinessActions(
  visibleBusinessActions({
    isCompanyAdmin: authStore.isCompanyAdmin,
    isDepartmentAdmin: authStore.isDepartmentAdmin,
    hasRole: (role) => authStore.hasRole(role as 'viewer' | 'contributor' | 'admin' | 'owner'),
  }, locale.value),
  props.query,
  { label: actionLabel, description: actionDescription },
))

/** 动作标题：优先 i18n，未登记时用中文兜底（灰度期可见）。 */
function actionLabel(action: BusinessAction): string {
  const key = action.labelKey
  return t(key) === key ? action.fallbackLabel : t(key)
}

function actionDescription(action: BusinessAction): string {
  const key = `${action.promptKey}`
  return t(key) === key ? action.fallbackPrompt : t(key)
}

/**
 * 选中业务动作：把引导词作为「模板」交给父组件（与既有 select 同形）。
 *
 * 复用 PromptTemplate 的形状而不是新造事件：Input-field 已经会处理
 * "选中模板 → 插入正文 / 触发预填"，这里无需再改上层。
 */
function selectAction(action: BusinessAction) {
  const prompt = actionDescription(action)
  emit('select', {
    id: actionId(action),
    title: actionLabel(action),
    body: prompt,
    scope: 'personal',
    variables: [],
  } as unknown as PromptTemplate)
}

/** 业务动作在扁平可选序列里的 id（与 utils/slashBusinessActions 一致）。 */
function actionId(action: BusinessAction): string {
  return `action:${action.key}`
}

/**
 * 当前高亮的条目 id。
 *
 * 任务191/A102 定点返工（P1-C）：扁平序列由 Input-field 统一构建
 * （业务动作在前、模板在后）并作为 `activeId` 传入；这里不再用
 * `props.items[activeIndex]` 反推——那段索引只覆盖模板，动作永远高亮不了。
 */
const activeId = computed(() => props.activeId)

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
