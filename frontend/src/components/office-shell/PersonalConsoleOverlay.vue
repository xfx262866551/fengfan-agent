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
            <div class="console__feature-wrap">
              <button
                type="button"
                class="console__feature"
                :class="{ 'is-disabled': !card.allowed }"
                :disabled="!card.allowed"
                @click="openFeature(card)"
              >
                <t-icon :name="card.icon" size="20px" />
                <span>{{ card.label }}</span>
              </button>
              <!-- 任务193/A104：「让助手做」——每条卡片一个入口，开新会话。 -->
              <button
                type="button"
                class="console__feature-ask"
                :disabled="!card.allowed"
                :aria-label="t('officeShell.console.askAssistant')"
                @click.stop="askCardAssistant(card)"
              >
                {{ t('officeShell.console.askAssistant') }}
              </button>
            </div>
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
// 任务191/A102 复核返工（P1-3）：用量必须来自真实接口。
import { getMyBudgetStatus } from '@/api/budget-quota'
import { toHistoryItems, topSessionHistory } from '@/utils/sessionHistory'
import { consoleFeatureCards } from '@/config/officeConsoleCatalog'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  /** 任务193/A104：卡片要求就地打开内嵌面板（办公室留在后面）。 */
  (e: 'openPanel', path: string): void
}>()

const { t, te } = useI18n()
const router = useRouter()
const authStore = useAuthStore()
const assistant = useAssistantStore()

const todos = ref<MyTodoItem[]>([])
const todosLoading = ref(false)
const sessions = ref<SessionSummary[]>([])
const sessionsLoading = ref(false)
/**
 * 本人已消耗 token（任务191/A102 复核返工 P1-3）。
 *
 * 原实现读 `(authStore as any).sessionTokensUsed`——**这个字段不存在**，
 * 永远是 undefined → 界面恒显 "我用了 0 tokens"，是假接线。
 *
 * 现在改接既有 `GET /tenants/:id/budget-quotas/my` 的 `personal_tokens`：
 *   - 只取个人消耗一个数（决策 4：不显示模型名、配额上限、预算金额、百分比）；
 *   - 无有效租户（unassigned）时不发请求，安全展示 0。
 */
const usageTokens = ref(0)

async function loadUsage() {
  if (!hasTenant.value) {
    usageTokens.value = 0
    return
  }
  try {
    const res: any = await getMyBudgetStatus(authStore.effectiveTenantId as number)
    // 只读 personal_tokens；接口里同时有配额/预算等字段，这里**刻意不绑定**。
    usageTokens.value = Number(res?.data?.personal_tokens ?? 0) || 0
  } catch {
    // 未配预算或接口不可用：展示 0 而不是报错（用量是辅助信息）。
    usageTokens.value = 0
  }
}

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

/**
 * 是否有可用租户：无部门/无空间用户（`unassigned`）没有有效 tenantId。
 *
 * 任务191/A102 复核返工（P1-2）：这类用户也允许进办公室并打开控制台，
 * 但**必须跳过所有租户级 API**——否则每次打开控制台都会打一个必然
 * 400/403 的请求，控制台里留下一串噪音。
 */
const hasTenant = computed(() => {
  const id = authStore.effectiveTenantId
  return typeof id === 'number' && id > 0
})

async function loadTodos() {
  // 无租户：待办本身是租户级概念，直接呈现空态，不发请求。
  if (!hasTenant.value) {
    todos.value = []
    return
  }
  todosLoading.value = true
  try {
    const list = await getMyTodos()
    todos.value = list.items
  } finally {
    todosLoading.value = false
  }
}

/**
 * 拉取「我的最近对话」。
 *
 * 任务191/A102 定点返工（P1-A）：统一使用 **kind='all'**。
 *
 * 办公室底部对话栏与右侧助手都用 `kind:'assistant'` 建会话，而"不带 kind"
 * 等价于 `kind=''`，后端会把助手会话整批过滤掉——控制台因此看不到刚建的
 * 会话（"凭空消失"）。`'all'` = 本人的普通 + 助手会话一条时间线，置顶优先。
 * 点击后仍由统一助手 `getSession` 校验归属并加载历史消息。
 */
async function loadSessions() {
  if (!hasTenant.value) {
    sessions.value = []
    return
  }
  sessionsLoading.value = true
  try {
    const res: any = await getSessionsList(1, 20, undefined, 'all')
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

/**
 * 「全部会话历史」：打开**统一助手**的历史列表视图（任务191-P1-1）。
 *
 * 原来跳 `/platform/creatChat`（旧主聊天页）——那是个独立路由，进去后与
 * 右侧面板是两份互不相干的历史视图，与管理面"唯一会话体系"的设计相悖。
 * 现在改为：打开助手面板 + 打开它的历史视图（同一个 store，同一份列表）。
 */
function openAllHistory() {
  emit('update:visible', false)
  assistant.openHistory()
}

/**
 * 打开功能卡片（任务193/A104）。
 *
 * 按 `presentation` 分流：
 *  - `panel`：交给宿主（办公室页）就地弹内嵌面板，办公室留在后面；
 *  - `fullscreen`：跳旧深链全屏打开，宿主会挂悬浮迷你窗（一键返回）。
 *
 * 两条路都保留旧路由深链 100% 可达——全屏页就是原来的 `/platform/<path>`。
 */
function openFeature(card: { path: string; presentation: 'panel' | 'fullscreen' }) {
  emit('update:visible', false)
  if (card.presentation === 'panel') {
    emit('openPanel', card.path)
    return
  }
  router.push(`/platform/${card.path}`)
}

/**
 * 「让助手做」：开新会话并预填引导词。
 *
 * 复用 `assistant.open({ query })`——它在有 query 时会先清空 sessionId，
 * 也就是**强制新会话**，不会把这件事混进上一段对话。
 */
function askCardAssistant(card: { assistantPromptKey: string; fallbackPrompt: string }) {
  emit('update:visible', false)
  const prompt = te(card.assistantPromptKey) ? t(card.assistantPromptKey) : card.fallbackPrompt
  assistant.open({ query: prompt })
}

// 每次打开都刷新一次（待办与置顶状态会变）。
watch(
  () => props.visible,
  (visible) => {
    if (!visible) return
    void loadTodos()
    void loadSessions()
    void loadUsage()
  },
)

onMounted(() => {
  if (props.visible) {
    void loadTodos()
    void loadSessions()
    void loadUsage()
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
