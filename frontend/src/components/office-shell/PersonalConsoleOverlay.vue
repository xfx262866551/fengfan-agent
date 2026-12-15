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
    :width="dialogWidth"
    placement="center"
    attach="body"
    :footer="false"
    @close="emit('update:visible', false)"
  >
    <div class="console">
      <!-- 顶部陶土 3D 个人铭牌与本地项目快捷坞 -->
      <section class="console__hero">
        <div class="console__hero-user">
          <span class="console__hero-avatar">
            <t-icon name="smile" size="20px" />
          </span>
          <div class="console__hero-meta">
            <span class="console__hero-name">
              {{ authStore.user?.username || authStore.user?.email || t('officeShell.console.title') }}
            </span>
            <span class="console__hero-sub">{{ authStore.tenant?.name || ui.console.defaultSpaceName }}</span>
          </div>
        </div>
        <div class="console__hero-right">
          <t-tooltip :content="ui.console.onboardingTip" placement="bottom">
            <button
              type="button"
              class="console__guide-btn"
              @click="openOnboardingGuide"
            >
              <t-icon name="help-circle" size="14px" />
              <span>{{ ui.console.onboardingBtn }}</span>
            </button>
          </t-tooltip>
          <t-tooltip :content="ui.console.localProjectTip" placement="bottom">
            <span><LocalProjectTriggerButton /></span>
          </t-tooltip>
          <t-tooltip :content="ui.console.tokenUsageTip" placement="bottom">
            <div class="console__usage-pill">
              <span class="console__usage-label">{{ t('officeShell.console.usageLabel') }}</span>
              <strong class="console__usage-value">
                {{ t('officeShell.console.usageValue', { tokens: formatTokens(usageTokens) }) }}
              </strong>
            </div>
          </t-tooltip>
          <button
            type="button"
            class="console__logout-btn"
            :disabled="loggingOut"
            @click="handleLogout"
          >
            <t-icon name="logout" size="14px" />
            <span>{{ t('menu.logout') }}</span>
          </button>
        </div>
      </section>

      <!-- 第一屏 -->
      <div class="console__first-screen">
        <!-- 左：我的事 -->
        <section class="console__card console__todos">
          <header class="console__card-header">
            <div class="console__card-head-main">
              <span class="console__card-title">{{ t('officeShell.console.myTasks') }}</span>
            </div>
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
            <div class="console__card-head-main">
              <span class="console__card-title">{{ t('officeShell.console.conversations') }}</span>
            </div>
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

      <!-- 第二屏：按业务场景分区的 3D 键帽功能台（每项直显一句话用途 + 悬停详述与助手示例） -->
      <section class="console__cards">
        <header class="console__card-header">
          <div class="console__card-head-main">
            <span class="console__card-title">{{ t('officeShell.console.features') }}</span>
          </div>
        </header>

        <div v-for="grp in groupedFeatureCards" :key="grp.key" class="console__group">
          <div class="console__group-head">
            <strong class="console__group-title">{{ grp.title }}</strong>
            <span class="console__group-hint">{{ grp.hint }}</span>
          </div>
          <div class="console__grid">
            <t-tooltip
              v-for="card in grp.items"
              :key="card.key"
              :content="
                card.allowed
                  ? fmtOfficeUi(ui.console.promptExampleHint, { tip: card.detailTip, prompt: card.fallbackPrompt })
                  : `${t('officeShell.console.roleRequired', { role: card.requiredRoleLabel })} · ${card.capabilityTip}`
              "
              placement="top"
            >
              <div
                class="console__feature-wrap"
                :class="[`is-tone-${card.toneIndex}`, { 'is-disabled': !card.allowed }]"
                @click="card.allowed && openFeature(card)"
              >
                <button
                  type="button"
                  class="console__feature"
                  :class="{ 'is-disabled': !card.allowed }"
                  :disabled="!card.allowed"
                  @click.stop="openFeature(card)"
                >
                  <span class="console__feature-icon" :class="`is-tone-${card.toneIndex}`">
                    <t-icon :name="card.icon" size="20px" />
                  </span>
                  <span class="console__feature-label">{{ card.label }}</span>
                  <span class="console__feature-tip">{{ card.capabilityTip }}</span>
                </button>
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
        </div>
      </section>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { fmtOfficeUi, getOfficeUiCopy } from '@/i18n/officeUiCopy'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { logout as logoutApi } from '@/api/auth'
import { useAuthStore } from '@/stores/auth'
import { useAssistantStore } from '@/stores/assistant'
import { getMyTodos, type MyTodoItem } from '@/api/myTodos'
import { getSessionsList, type SessionSummary } from '@/api/chat'
import { SESSION_ARCHIVE_CHANGED_EVENT, type SessionArchiveChangedDetail } from '@/components/sessionMutations'
// 任务191/A102 复核返工（P1-3）：用量必须来自真实接口。
import { getMyBudgetStatus } from '@/api/budget-quota'
import { toHistoryItems, topSessionHistory } from '@/utils/sessionHistory'
import { consoleFeatureCards, getConsoleFeatureCards, getConsoleGroupMeta } from '@/config/officeConsoleCatalog'
import { openOnboardingDialogue } from '@/config/contextualGuides'
import LocalProjectTriggerButton from '@/components/LocalProjectTriggerButton.vue'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  /** 任务193/A104：卡片要求就地打开内嵌面板（办公室留在后面）。 */
  (e: 'openPanel', path: string): void
}>()

const { t, te, locale } = useI18n()
const ui = computed(() => getOfficeUiCopy(locale.value))
const router = useRouter()
const authStore = useAuthStore()
const assistant = useAssistantStore()

const viewportWidth = ref(typeof window !== 'undefined' ? window.innerWidth : 1280)
function onWindowResize() {
  if (typeof window !== 'undefined') viewportWidth.value = window.innerWidth
}
/** 桌面端最大 860px、窄分屏/平板自动留 32px 安全边距（如 873px -> 841px，390px -> 358px），消除 768–920px 双列挤压。 */
const dialogWidth = computed(() => `${Math.min(860, Math.max(320, viewportWidth.value - 32))}px`)

const todos = ref<MyTodoItem[]>([])
const todosLoading = ref(false)
const sessions = ref<SessionSummary[]>([])
const sessionsLoading = ref(false)
const loggingOut = ref(false)

function openOnboardingGuide() {
  emit('update:visible', false)
  openOnboardingDialogue()
}

async function handleLogout() {
  if (loggingOut.value) return
  loggingOut.value = true
  try {
    await logoutApi()
  } catch {
    // 即使后端会话已过期也必须清理本地登录态并回到登录页
  } finally {
    loggingOut.value = false
  }
  emit('update:visible', false)
  authStore.logout()
  MessagePlugin.success(t('menu.logoutSuccess'))
  await router.replace('/login')
}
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
  getConsoleFeatureCards(locale.value).map((card, idx) => ({
    ...card,
    toneIndex: idx % 5,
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

const groupedFeatureCards = computed(() =>
  getConsoleGroupMeta(locale.value).map((grp) => ({
    ...grp,
    items: featureCards.value.filter((c) => c.group === grp.key),
  })).filter((grp) => grp.items.length > 0),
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
let sessionsGeneration = 0
async function loadSessions() {
  const generation = ++sessionsGeneration
  if (!hasTenant.value) {
    sessions.value = []
    return
  }
  sessionsLoading.value = true
  try {
    const res: any = await getSessionsList(1, 20, undefined, 'all', { archived: 'false' })
    if (generation !== sessionsGeneration) return
    if (!res?.success) throw new Error('session list failed')
    sessions.value = Array.isArray(res?.data) ? res.data : []
  } catch {
    // Keep the confirmed list on failure instead of dropping the current state.
  } finally {
    if (generation === sessionsGeneration) sessionsLoading.value = false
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
  const targetPath = `/platform/${card.path}`
  void router.push(targetPath).catch((err) => {
    const msg = String((err as Error | undefined)?.message || err || '')
    if (
      typeof window !== 'undefined' &&
      (msg.includes('Failed to fetch dynamically imported module') ||
        msg.includes('Importing a module script failed') ||
        msg.includes('ChunkLoadError'))
    ) {
      window.location.assign(targetPath)
    }
  })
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

const handleSessionArchiveChanged = (event: Event) => {
  const detail = (event as CustomEvent<SessionArchiveChangedDetail>).detail
  if (!detail?.sessionId) return
  ++sessionsGeneration
  if (detail.archived_at) sessions.value = sessions.value.filter(session => session.id !== detail.sessionId)
  // Restored sessions may be outside the loaded page; re-query using the same active-only contract.
  void loadSessions()
}

onMounted(() => {
  if (typeof window !== 'undefined') {
    viewportWidth.value = window.innerWidth
    window.addEventListener('resize', onWindowResize)
    window.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleSessionArchiveChanged)
  }
  if (props.visible) {
    void loadTodos()
    void loadSessions()
    void loadUsage()
  }
})

onBeforeUnmount(() => {
  if (typeof window !== 'undefined') {
    ++sessionsGeneration
    window.removeEventListener('resize', onWindowResize)
    window.removeEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleSessionArchiveChanged)
  }
})
</script>

<style scoped>
/* 任务195/A106：个人控制台暖陶土扁平精修、紧急度层级、双栏卡片质感与移动端单列响应。 */
.console {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  max-height: calc(100vh - 148px);
  overflow-y: auto;
  padding: 2px 6px 6px 2px;
}

.console__hero {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--app-space-3);
  padding: var(--app-space-3) var(--app-space-4);
  border-radius: var(--app-radius-xl);
  border: 1.5px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

.console__hero-user,
.console__hero-right {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  flex-wrap: wrap;
}

.console__hero-avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  border-radius: var(--app-radius-lg);
  background: linear-gradient(180deg, #f29a76 0%, #d96946 100%);
  color: #ffffff;
  box-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.52),
    0 3px 0 #b34d2e;
}

.console__hero-meta {
  display: flex;
  flex-direction: column;
}

.console__hero-name {
  font-size: var(--app-text-base);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.console__hero-sub {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.console__usage-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  padding: 0 12px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--app-surface-stroke);
  background: linear-gradient(180deg, #fff8e6 0%, #f7e6c4 100%);
  box-shadow: inset 0 1px 1px rgba(255, 255, 255, 0.85), 0 2px 0 #dfcaa3;
  font-size: var(--app-text-xs);
}

.console__guide-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 11px;
  border-radius: var(--app-radius-pill);
  border: 1px solid color-mix(in srgb, #2f5d62 32%, transparent);
  background: color-mix(in srgb, #2f5d62 10%, var(--td-bg-color-container));
  color: #2f5d62;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  cursor: pointer;
}

.console__guide-btn:hover {
  background: #2f5d62;
  border-color: #2f5d62;
  color: #ffffff;
}

.console__logout-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 11px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(220, 38, 38, 0.28);
  background: rgba(254, 242, 242, 0.92);
  color: #b91c1c;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  cursor: pointer;
}

.console__logout-btn:hover:not(:disabled) {
  background: #fee2e2;
  border-color: rgba(220, 38, 38, 0.5);
}

.console__first-screen {
  display: grid;
  grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr);
  gap: var(--app-space-3);
}

.console__card {
  min-width: 0;
  overflow: hidden;
  border: 1.5px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-xl);
  padding: var(--app-space-3) var(--app-space-4);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
  min-height: 208px;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.console__card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
  padding-bottom: var(--app-space-1);
  border-bottom: 1px solid var(--td-component-stroke);
}

.console__card-title {
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.console__empty {
  margin: auto 0;
  padding: var(--app-space-4) 0;
  text-align: center;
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
  gap: var(--app-space-2);
  padding: 7px 10px;
  border: 1px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

.console__todo:hover,
.console__session:hover {
  border-color: var(--td-brand-color);
  transform: translateY(-1px);
}

.console__todo-urgency {
  width: 8px;
  height: 8px;
  border-radius: var(--app-radius-pill);
  flex: 0 0 auto;
  background: var(--td-text-color-placeholder);
}

.console__todo-urgency.is-critical {
  background: var(--td-error-color);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--td-error-color) 18%, transparent);
}

.console__todo-urgency.is-high {
  background: var(--td-warning-color);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--td-warning-color) 18%, transparent);
}

.console__todo-body {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1 1 auto;
}

.console__todo-title {
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-primary);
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
  white-space: nowrap;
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

.console__cards {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.console__card-head-main {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.console__card-tip {
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--td-text-color-placeholder);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.console__group {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.console__group-head {
  display: flex;
  align-items: baseline;
  gap: var(--app-space-2);
  flex-wrap: wrap;
}

.console__group-title {
  font-size: var(--app-text-sm);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.console__group-hint {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.console__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(154px, 1fr));
  gap: var(--app-space-3);
}

.console__feature-wrap {
  display: flex;
  flex-direction: column;
  padding: 4px;
  border: 1.5px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-xl);
  background: var(--app-clay-card);
  box-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.94),
    0 4px 0 #dbd0be,
    0 8px 16px rgba(86, 58, 32, 0.08);
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

.console__feature-wrap:hover:not(.is-disabled) {
  border-color: var(--td-brand-color);
  transform: translateY(-2px);
}

.console__feature-wrap:active:not(.is-disabled) {
  transform: translateY(1px);
}

.console__feature-wrap.is-disabled {
  border-style: dashed;
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
  opacity: 0.56;
}

.console__feature {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  flex: 1 1 auto;
  width: 100%;
  padding: var(--app-space-3) var(--app-space-2) var(--app-space-2);
  border: 0;
  background: transparent;
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-sm);
  font-weight: 700;
  text-align: center;
  cursor: pointer;
}

.console__feature-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 42px;
  height: 42px;
  border-radius: var(--app-radius-lg);
  background: linear-gradient(180deg, #63b3ed 0%, #3182ce 100%);
  color: #ffffff;
  box-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.52),
    0 3px 0 rgba(30, 58, 95, 0.24);
}

.console__feature-icon.is-tone-1 {
  background: linear-gradient(180deg, #f29675 0%, #d96643 100%);
}

.console__feature-icon.is-tone-2 {
  background: linear-gradient(180deg, #79c499 0%, #44926a 100%);
}

.console__feature-icon.is-tone-3 {
  background: linear-gradient(180deg, #f6bd60 0%, #dd8d2b 100%);
}

.console__feature-icon.is-tone-4 {
  background: linear-gradient(180deg, #a288eb 0%, #7457c9 100%);
}

.console__feature-label {
  line-height: 1.3;
  display: -webkit-box;
  -webkit-line-clamp: 1;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-word;
}

.console__feature-tip {
  font-size: var(--app-text-2xs);
  font-weight: 400;
  line-height: 1.38;
  color: var(--td-text-color-secondary);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.console__feature.is-disabled {
  cursor: not-allowed;
}

.console__feature-ask {
  width: 100%;
  padding: 5px var(--app-space-2);
  border: 0;
  border-radius: var(--app-radius-md);
  background: color-mix(in srgb, var(--td-brand-color) 8%, var(--td-bg-color-secondarycontainer));
  color: var(--td-brand-color);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.console__feature-ask:hover:not(:disabled) {
  background: color-mix(in srgb, var(--td-brand-color) 16%, var(--td-bg-color-secondarycontainer));
}

.console__feature-ask:disabled {
  color: var(--td-text-color-disabled);
  cursor: not-allowed;
}

.console__usage-label {
  color: var(--td-text-color-secondary);
}

.console__usage-value {
  font-weight: 600;
  color: var(--td-text-color-primary);
}

@media (max-width: 820px) {
  .console__first-screen {
    grid-template-columns: minmax(0, 1fr);
  }

  .console__card {
    min-height: 160px;
    padding: var(--app-space-3);
  }

  .console__grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
