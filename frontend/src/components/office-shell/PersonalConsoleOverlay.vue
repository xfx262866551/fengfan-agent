<template>
  <!--
    任务191/A102（决策 2&3&4）：浮层式「个人控制台」。

    第一屏左右并排：左「我的事」（对接 GET /api/v1/me/todos，每条附
    「让助手处理」）+ 右「对话」（快捷新建 + 置顶优先前 4 条 + 全部历史）。
    第二屏：原菜单名称的功能卡片网格（无权限灰调、悬停提示所需角色）。
    用量区：只显示「我用了多少」，不显示模型名、配额或预算。

    功能骨架版——布局与质感在任务 195 统一精修。
  -->
  <t-dialog
    :visible="visible"
    :header="t('officeShell.console.title')"
    width="880px"
    :footer="false"
    @close="emit('update:visible', false)"
  >
    <div class="console">
      <!-- 第一屏 -->
      <div class="console__first-screen">
        <!-- 左：我的事 -->
        <section class="console__card console__todos">
          <header class="console__card-header">
            <span class="console__card-title">{{ t('officeShell.console.myTasks') }}</span>
            <t-button variant="text" size="small" :loading="todosLoading" @click="loadTodos">
              {{ t('common.refresh') }}
            </t-button>
          </header>
          <p v-if="!todos.length && !todosLoading" class="console__empty">
            {{ t('officeShell.console.tasksEmpty') }}
          </p>
          <ul v-else class="console__todo-list">
            <li v-for="todo in todos" :key="todo.id" class="console__todo">
              <span class="console__todo-urgency" :class="`is-${todo.urgency}`"></span>
              <div class="console__todo-body">
                <span class="console__todo-title">{{ todo.title }}</span>
                <span v-if="todo.summary" class="console__todo-summary">{{ todo.summary }}</span>
              </div>
              <div class="console__todo-actions">
                <t-button variant="text" size="small" @click="openTodo(todo)">
                  {{ t('officeShell.console.open') }}
                </t-button>
                <t-button variant="text" size="small" theme="primary" @click="askAssistant(todo)">
                  {{ t('officeShell.console.askAssistant') }}
                </t-button>
              </div>
            </li>
          </ul>
        </section>

        <!-- 右：对话（置顶优先前 4 条） -->
        <section class="console__card console__conversations">
          <header class="console__card-header">
            <span class="console__card-title">{{ t('officeShell.console.conversations') }}</span>
            <t-button variant="text" size="small" @click="newConversation">
              {{ t('officeShell.chat.newSession') }}
            </t-button>
          </header>
          <p v-if="!recentSessions.length && !sessionsLoading" class="console__empty">
            {{ t('officeShell.console.conversationsEmpty') }}
          </p>
          <ul v-else class="console__session-list">
            <li v-for="session in recentSessions" :key="session.id" class="console__session">
              <t-icon v-if="session.is_pinned" name="pin" size="14px" />
              <button type="button" class="console__session-select" @click="openSession(session.id)">
                {{ session.title || t('assistant.untitledConversation') }}
              </button>
            </li>
          </ul>
          <t-button variant="text" size="small" block @click="openAllHistory">
            {{ t('officeShell.console.allHistory') }}
          </t-button>
        </section>
      </div>

      <!-- 第二屏：功能卡片网格（无权限灰调 + 悬停提示） -->
      <section class="console__cards">
        <header class="console__card-header">
          <span class="console__card-title">{{ t('officeShell.console.features') }}</span>
        </header>
        <div class="console__grid">
          <t-tooltip
            v-for="card in featureCards"
            :key="card.key"
            :content="card.allowed ? '' : t('officeShell.console.roleRequired', { role: card.requiredRoleLabel })"
            :disabled="card.allowed"
            placement="top"
          >
            <button
              type="button"
              class="console__feature"
              :class="{ 'is-disabled': !card.allowed }"
              :disabled="!card.allowed"
              @click="openFeature(card.path)"
            >
              <t-icon :name="card.icon" size="20px" />
              <span>{{ card.label }}</span>
            </button>
          </t-tooltip>
        </div>
      </section>

      <!-- 用量：只显本人消耗 -->
      <section class="console__usage">
        <span class="console__usage-label">{{ t('officeShell.console.usageLabel') }}</span>
        <span class="console__usage-value">
          {{ t('officeShell.console.usageValue', { tokens: formatTokens(usageTokens) }) }}
        </span>
      </section>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useAssistantStore } from '@/stores/assistant'
import { getMyTodos, type MyTodoItem } from '@/api/myTodos'
import { getSessionsList, type SessionSummary } from '@/api/chat'
import { toHistoryItems, topSessionHistory } from '@/utils/sessionHistory'
import { consoleFeatureCards } from '@/config/officeConsoleCatalog'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{ (e: 'update:visible', value: boolean): void }>()

const { t, te } = useI18n()
const router = useRouter()
const authStore = useAuthStore()
const assistant = useAssistantStore()

const todos = ref<MyTodoItem[]>([])
const todosLoading = ref(false)
const sessions = ref<SessionSummary[]>([])
const sessionsLoading = ref(false)
/** 本人本会话已消耗 token（来自 auth store 的会话内估算；不显模型/配额）。 */
const usageTokens = computed(() => Number((authStore as any).sessionTokensUsed ?? 0) || 0)

/** 置顶优先的前 4 条（spec 明确要求 4 条）。 */
const recentSessions = computed(() => topSessionHistory(toHistoryItems(sessions.value), 4))

/**
 * 功能卡片：复用菜单目录的角色条件（`consoleFeatureCards`），
 * 并按当前身份算 allowed。无「数字员工办公室」重复卡（spec 要求）。
 */
const featureCards = computed(() =>
  consoleFeatureCards.map((card) => ({
    ...card,
    label: te(card.labelKey) ? t(card.labelKey) : card.fallbackLabel,
    requiredRoleLabel: te(card.requiredRoleLabelKey)
      ? t(card.requiredRoleLabelKey)
      : card.fallbackRoleLabel,
    allowed: card.isAllowed({
      isCompanyAdmin: authStore.isCompanyAdmin,
      isDepartmentAdmin: authStore.isDepartmentAdmin,
      hasRole: (role) => authStore.hasRole(role as 'viewer' | 'contributor' | 'admin' | 'owner'),
    }),
  })),
)

async function loadTodos() {
  todosLoading.value = true
  try {
    const list = await getMyTodos()
    todos.value = list.items
  } finally {
    todosLoading.value = false
  }
}

async function loadSessions() {
  sessionsLoading.value = true
  try {
    const res: any = await getSessionsList(1, 20)
    sessions.value = Array.isArray(res?.data) ? res.data : []
  } catch {
    sessions.value = []
  } finally {
    sessionsLoading.value = false
  }
}

function formatTokens(tokens: number): string {
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(1)}M`
  if (tokens >= 1_000) return `${(tokens / 1_000).toFixed(1)}k`
  return String(tokens)
}

/** 打开待办深链（站内相对路径，服务端与前端双端白名单在别处已守）。 */
function openTodo(todo: MyTodoItem) {
  if (!todo.deep_link || !todo.deep_link.startsWith('/')) return
  emit('update:visible', false)
  router.push(todo.deep_link)
}

/**
 * 「让助手处理」：**必须开新会话**（spec：绝不混入旧会话），
 * 并把待办的预填引导词带进去。
 */
function askAssistant(todo: MyTodoItem) {
  emit('update:visible', false)
  assistant.open({ query: todo.assistant_prompt })
}

function openSession(id: string) {
  emit('update:visible', false)
  assistant.setSession(id)
  assistant.open()
}

function newConversation() {
  emit('update:visible', false)
  assistant.startNewConversation()
  assistant.open()
}

function openAllHistory() {
  emit('update:visible', false)
  router.push('/platform/creatChat')
}

function openFeature(path: string) {
  emit('update:visible', false)
  router.push(`/platform/${path}`)
}

// 每次打开都刷新一次（待办与置顶状态会变）。
watch(
  () => props.visible,
  (visible) => {
    if (!visible) return
    void loadTodos()
    void loadSessions()
    if (!usageTokens.value) void authStore.refreshFromAuthMe?.()
  },
)

onMounted(() => {
  if (props.visible) {
    void loadTodos()
    void loadSessions()
  }
})
</script>

<style scoped>
.console {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.console__first-screen {
  display: grid;
  grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr);
  gap: var(--app-space-3);
}

.console__card {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  padding: var(--app-space-3);
  min-height: 220px;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.console__card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
}

.console__card-title {
  font-size: var(--app-text-md);
  font-weight: 600;
}

.console__empty {
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.console__todo-list,
.console__session-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
  overflow-y: auto;
  max-height: 240px;
}

.console__todo,
.console__session {
  display: flex;
  align-items: center;
  gap: 8px;
}

.console__todo-urgency {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex: 0 0 auto;
  background: var(--td-text-color-placeholder);
}

.console__todo-urgency.is-critical {
  background: var(--td-error-color);
}

.console__todo-urgency.is-high {
  background: var(--td-warning-color);
}

.console__todo-body {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1 1 auto;
}

.console__todo-title {
  font-size: var(--app-text-sm);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.console__todo-summary {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.console__todo-actions {
  display: flex;
  gap: 2px;
  flex: 0 0 auto;
}

.console__session-select {
  flex: 1 1 auto;
  min-width: 0;
  text-align: left;
  border: 0;
  background: none;
  padding: 2px 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
  cursor: pointer;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.console__session-select:hover {
  color: var(--td-brand-color);
}

.console__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(120px, 1fr));
  gap: var(--app-space-2);
}

.console__feature {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: var(--app-space-3) var(--app-space-2);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
  cursor: pointer;
}

.console__feature.is-disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.console__usage {
  display: flex;
  align-items: baseline;
  gap: var(--app-space-2);
  padding-top: var(--app-space-2);
  border-top: 1px solid var(--td-component-stroke);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.console__usage-label {
  color: var(--td-text-color-placeholder);
}

.console__usage-value {
  font-weight: 600;
  color: var(--td-text-color-primary);
}
</style>
