<template>
  <!-- Floating panels must escape the app root's stacking context to sit above body-attached drawers. -->
  <Teleport to="body" :disabled="effectiveLayout === 'docked'">
  <!-- Hidden with a class, not v-if, so a reply keeps streaming while closed. -->
  <aside ref="panelElement" class="assistant-panel"
    :class="[`is-${effectiveLayout}`, { 'is-open': assistant.visible, 'is-resizing': resizing, 'is-dragging': dragging }]"
    :style="isMobileViewport ? {} : [{ width: `${panelWidth}px` }, effectiveLayout === 'floating' ? positionStyle : {}]" role="complementary" :aria-label="assistantName"
    :aria-hidden="!assistant.visible">
    <PanelResizeHandle edge="left" :label="t('assistant.resize')" :value="panelWidth"
      :min="ASSISTANT_PANEL_MIN_WIDTH" :max="ASSISTANT_PANEL_MAX_WIDTH"
      @start="startResize" @resize="resize" @end="resizing = false" />

    <header class="assistant-panel__header" @pointerdown="startPanelDrag" @pointermove="moveDrag"
      @pointerup="stopDrag" @pointercancel="stopDrag" @lostpointercapture="stopDrag">
      <ChildAgentTabBar header-mode :tabs="childTabs.tabs.value"
        :active-id="childTabs.activeId.value" :attention="childTabs.attention.value"
        @select="selectConversationTab" @close="childTabs.close">
        <template #parent>
          <span class="assistant-panel__header-icon" aria-hidden="true"><ResourceIcon type="assistant" :size="16" /></span>
          <span class="assistant-panel__title">{{ assistantName }}</span>
        </template>
        <template #beside>
          <t-popup placement="bottom-left" trigger="hover" show-arrow
            :overlay-inner-style="{ maxWidth: '320px', padding: '12px 14px' }">
            <button type="button" class="assistant-panel__help" :aria-label="t('assistant.help.label')"
              @click.stop @pointerdown.stop>
              <t-icon name="help-circle" size="16px" />
            </button>
            <template #content>
              <div class="assistant-help">
                <p class="assistant-help__title">{{ t('assistant.help.title') }}</p>
                <p>{{ t('assistant.help.identity') }}</p>
                <p>{{ t('assistant.help.page') }}</p>
                <p>{{ t('assistant.help.access') }}</p>
              </div>
            </template>
          </t-popup>
        </template>
      </ChildAgentTabBar>
      <t-tooltip :content="t('assistant.newConversation')" placement="bottom">
        <button type="button" class="assistant-panel__action" :disabled="!assistant.sessionId || starting"
          :aria-label="t('assistant.newConversation')" @click="startNewConversation">
          <t-icon name="chat-add" size="16px" />
        </button>
      </t-tooltip>
      <t-tooltip :content="t('assistant.history')" placement="bottom">
        <button type="button" class="assistant-panel__action" :aria-label="t('assistant.history')"
          :aria-pressed="showHistory" @click="toggleHistory">
          <t-icon name="history" size="16px" />
        </button>
      </t-tooltip>
      <t-tooltip v-if="canDock" :content="layoutToggleLabel" placement="bottom">
        <button type="button" class="assistant-panel__action" :aria-label="layoutToggleLabel"
          :aria-pressed="assistant.layout === 'docked'" @click="toggleLayout">
          <t-icon :name="assistant.layout === 'docked' ? 'pin-filled' : 'pin'" size="16px" />
        </button>
      </t-tooltip>
      <t-tooltip :content="t('common.close')" placement="bottom">
        <button type="button" class="assistant-panel__action" :aria-label="t('common.close')"
          @click="assistant.close()">
          <t-icon name="close" size="16px" />
        </button>
      </t-tooltip>
    </header>

    <div class="assistant-panel__body">
      <div v-if="showHistory" class="assistant-history">
        <div class="assistant-history__archive-tabs" role="tablist">
          <t-button role="tab" :aria-selected="!historyArchived" size="small"
            :variant="historyArchived ? 'text' : 'outline'" @click="switchHistoryArchive(false)">
            {{ t('menu.activeTab') }}
          </t-button>
          <t-button role="tab" :aria-selected="historyArchived" size="small"
            :variant="historyArchived ? 'outline' : 'text'" @click="switchHistoryArchive(true)">
            {{ t('menu.archivedTab') }}
          </t-button>
        </div>
        <!-- 任务191/A102（决策 3）：会话历史搜索。 -->
        <t-input
          v-model="historyKeyword"
          class="assistant-history__search"
          :placeholder="t('assistant.searchConversations')"
          clearable
          size="small"
        />
        <!-- 按「置顶 → 今天 → 昨天 → 近7天 → 近30天 → 更早」分组渲染。 -->
        <div v-for="group in historyGroups" :key="group.bucket" class="assistant-history__group">
          <p class="assistant-history__group-title">{{ t(`time.${group.bucket}`) }}</p>
          <div v-for="session in group.items" :key="session.id" class="assistant-history__row"
            :class="{ 'is-current': session.id === assistant.sessionId }">
            <!-- 行内重命名：点铅笔切到输入框，回车提交，Esc 取消。 -->
            <t-input
              v-if="renaming === session.id"
              v-model="renameDraft"
              size="small"
              class="assistant-history__rename"
              @enter="commitRename(session)"
              @keydown.esc="cancelRename"
              @blur="commitRename(session)"
            />
            <button v-else type="button" class="assistant-history__select" @click="selectSession(session.id)">
              <span>{{ session.title || t('assistant.untitledConversation') }}</span>
              <small>{{ t(`time.${classifyDateBucket(session.updated_at || session.created_at)}`) }}</small>
            </button>
            <t-tooltip :content="session.is_pinned ? t('assistant.unpin') : t('assistant.pin')">
              <button type="button" class="assistant-panel__action"
                :class="{ 'is-active': session.is_pinned }"
                :aria-label="session.is_pinned ? t('assistant.unpin') : t('assistant.pin')"
                :disabled="pinning === session.id" @click="togglePin(session)">
                <t-icon :name="session.is_pinned ? 'pin-filled' : 'pin'" size="16px" />
              </button>
            </t-tooltip>
            <t-tooltip :content="t('assistant.rename')">
              <button type="button" class="assistant-panel__action" :aria-label="t('assistant.rename')"
                :disabled="renaming === session.id" @click="beginRename(session)">
                <t-icon name="edit" size="16px" />
              </button>
            </t-tooltip>
            <t-dropdown
              :options="exportMenuOptions"
              trigger="click"
              @click="(option: any) => exportSession(session, option.value as 'md' | 'json')"
            >
              <button type="button" class="assistant-panel__action" :aria-label="t('assistant.export')"
                :disabled="exporting === session.id">
                <t-icon name="download" size="16px" />
              </button>
            </t-dropdown>
            <t-tooltip :content="t(historyArchived ? 'menu.unarchive' : 'menu.archive')">
              <button type="button" class="assistant-panel__action"
                :aria-label="t(historyArchived ? 'menu.unarchive' : 'menu.archive')"
                :disabled="Boolean(archiving)" @click="toggleHistoryArchive(session)">
                <t-icon name="folder" size="16px" />
              </button>
            </t-tooltip>
            <t-tooltip :content="t('common.delete')">
              <button type="button" class="assistant-panel__action" :aria-label="t('common.delete')"
                :disabled="deleting === session.id" @click="confirmDelete(session.id)">
                <t-icon name="delete" size="16px" />
              </button>
            </t-tooltip>
          </div>
        </div>
        <p v-if="historyError" role="alert">{{ t('assistant.historyFailed') }}</p>
        <p v-else-if="!historyLoading && !history.length" class="assistant-history__empty">
          {{ t(historyArchived ? 'menu.noArchivedSessions' : 'assistant.historyEmpty') }}
        </p>
        <p v-else-if="historySearching && !historyGroups.length" class="assistant-history__empty">
          {{ t('assistant.searchEmpty') }}
        </p>
        <!-- 搜索期间隐藏"加载更多"：结果集是本地过滤的，继续翻页会误导。 -->
        <t-button
          v-if="!historySearching && (historyError || history.length < historyTotal)"
          variant="text" block :loading="historyLoading" @click="loadHistory()">
          {{ historyError ? t('common.retry') : t('assistant.loadMore') }}
        </t-button>
        <t-loading v-else-if="!historySearching && historyLoading" size="small" />
      </div>
      <div v-show="!showHistory" class="assistant-panel__conversation">
        <section v-if="assistant.actionSuggestions && assistant.sessionId" class="assistant-suggestions"
          :aria-label="assistant.actionSuggestions.label">
          <div class="assistant-suggestions__header">
            <h3>{{ assistant.actionSuggestions.label }}</h3>
            <button type="button" class="assistant-panel__action" :aria-label="t('common.close')"
              @click="assistant.clearActionSuggestions()"><t-icon name="close" size="14px" /></button>
          </div>
          <p>{{ t('assistant.chooseAction') }}</p>
          <div class="assistant-starters">
            <button v-for="action in assistant.actionSuggestions.actions" :key="action.key" type="button"
              class="assistant-starter" :disabled="starting || action.disabled"
              @click="assistant.askSuggestedAction(action.key)">{{ action.label }}</button>
          </div>
        </section>
        <ChatView v-if="assistant.sessionId && readySessionId === assistant.sessionId"
          :key="assistant.sessionId" :session_id="assistant.sessionId"
          :agent-id="BUILTIN_WEKNORA_ASSISTANT_ID" :embedded-mode="true" :initial-query="initialQuery"
          :host-scope="hostScope" :default-model-id="defaultModelId">
          <template v-if="assistant.pageSelection" #composer-chips>
            <div class="assistant-composer-context">
              <AssistantSelectionChip />
            </div>
          </template>
          <template #composer-controls>
            <AssistantContextMenu />
            <AssistantAccessPicker />
          </template>
        </ChatView>

        <div v-else-if="assistant.sessionId" class="assistant-history">
          <template v-if="sessionLoadError">
            <p role="alert">{{ t('assistant.historyFailed') }}</p>
            <t-button variant="text" @click="validateSession(assistant.sessionId)">{{ t('common.retry') }}</t-button>
          </template>
          <t-loading v-else size="small" />
        </div>
        <div v-else class="assistant-welcome">
          <div v-if="showOnboardingDialogue" class="assistant-onboarding">
            <div class="assistant-onboarding__head">
              <div class="assistant-onboarding__sender">
                <span class="assistant-onboarding__avatar" aria-hidden="true">
                  <ResourceIcon type="assistant" :size="18" />
                </span>
                <div class="assistant-onboarding__meta">
                  <strong>{{ assistantName }}</strong>
                  <span class="assistant-onboarding__badge">{{ onboardingDialogue.badge }}</span>
                </div>
              </div>
              <button
                type="button"
                class="assistant-onboarding__skip"
                @click="dismissOnboardingDialogue"
              >
                {{ uiCommon.switchNormalChatBtn }}
              </button>
            </div>

            <div class="assistant-onboarding__bubble">
              <p class="assistant-onboarding__greeting">{{ onboardingDialogue.greeting }}</p>
            </div>

            <div class="assistant-onboarding__steps" role="list">
              <button
                v-for="step in onboardingDialogue.steps"
                :key="step.key"
                type="button"
                class="assistant-onboarding__step"
                :class="{ 'is-done': completedOnboardingStepKeys.includes(step.key) }"
                :disabled="starting"
                @click="runOnboardingStep(step)"
              >
                <span class="assistant-onboarding__step-no">{{ step.stepNo }}</span>
                <span class="assistant-onboarding__step-body">
                  <strong>{{ step.title }}</strong>
                  <small>{{ step.subtitle }}</small>
                </span>
                <span class="assistant-onboarding__step-cta">{{ step.ctaLabel }}</span>
              </button>
            </div>
          </div>

          <template v-else>
            <div class="assistant-welcome-body">
              <div class="assistant-welcome-icon">
                <ResourceIcon type="assistant" :size="28" />
              </div>
              <h3 class="assistant-welcome-title">{{ assistant.actionSuggestions?.label || t('assistant.welcomeTitle') }}</h3>
              <p class="assistant-welcome-desc">{{ assistant.actionSuggestions ? t('assistant.chooseAction') : welcomeContent.description }}</p>
            </div>
            <div v-if="assistant.actionSuggestions" class="assistant-starters">
              <button v-for="action in assistant.actionSuggestions.actions" :key="action.key" type="button"
                class="assistant-starter" :disabled="starting || action.disabled"
                @click="assistant.askSuggestedAction(action.key)">{{ action.label }}</button>
            </div>
            <div v-else class="assistant-starters">
              <button v-for="starter in welcomeContent.starters" :key="starter" type="button" class="assistant-starter"
                :disabled="starting" @click="startConversation(starter)">
                {{ starter }}
              </button>
            </div>
          </template>
          <div class="assistant-welcome-composer">
            <InputField ref="welcomeInput" :embedded-mode="true" compact :auto-focus="assistant.visible"
              :default-model-id="defaultModelId"
              @send-msg="onWelcomeSendMsg">
              <template v-if="assistant.pageSelection" #chips>
                <div class="assistant-composer-context">
                  <AssistantSelectionChip />
                </div>
              </template>
              <template #controls>
                <LocalProjectTriggerButton />
                <AssistantContextMenu />
                <AssistantAccessPicker />
              </template>
            </InputField>
          </div>
        </div>
      </div>
    </div>
  </aside>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, provide, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getUiPolishCopy } from '@/i18n/uiPolishCopy'
import { useRoute } from 'vue-router'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import ChatView from '@/views/chat/index.vue'
import ChildAgentTabBar from '@/views/chat/components/ChildAgentTabBar.vue'
import { createChildAgentTabs, childAgentTabsKey } from '@/composables/useChildAgentTabs'
import { useFloatingPreviewDrag } from '@/composables/useFloatingPreviewDrag'
import InputField from '@/components/Input-field.vue'
import LocalProjectTriggerButton from '@/components/LocalProjectTriggerButton.vue'
import PanelResizeHandle from '@/components/PanelResizeHandle.vue'
import ResourceIcon from '@/components/icons/ResourceIcon.vue'
import AssistantContextMenu from './AssistantContextMenu.vue'
import AssistantSelectionChip from './AssistantSelectionChip.vue'
import AssistantAccessPicker from './AssistantAccessPicker.vue'
import {
  createSessions,
  getSessionsList,
  getSession,
  pinSession,
  unpinSession,
  updateSession,
  getMessageList,
  type SessionSummary,
} from '@/api/chat'
import { classifyDateBucket } from '@/components/sessionGrouping'
// 任务191/A102（决策 3）：日期分组、置顶优先、导出与标题规整的纯函数。
import {
  filterSessionHistory,
  groupSessionHistory,
  normalizeSessionTitle,
  sessionExportFileName,
  sessionToJSON,
  sessionToMarkdown,
  toHistoryItems,
  type SessionHistoryItem,
} from '@/utils/sessionHistory'
import {
  buildNewAccountOnboardingDialogue,
  OFFICE_NAVIGATE_EVENT,
  OFFICE_OPEN_SELF_AVATAR_EVENT,
  resolveEnterpriseWelcome,
  type OnboardingDialogueStep,
} from '@/utils/assistantSmartGuidance'
import { BUILTIN_WEKNORA_ASSISTANT_ID } from '@/api/agent'
import { useAuthStore } from '@/stores/auth'
import { useAssistantDataChange } from '@/utils/assistantDataChange'
import {
  ASSISTANT_PANEL_MAX_WIDTH,
  ASSISTANT_PANEL_MIN_WIDTH,
  toPageContextPayload,
  toPageSelectionPayload,
  useAssistantStore,
  type AssistantOpenRequest,
} from '@/stores/assistant'
import {
  removeSession, SESSION_MUTATION_EVENT, type SessionMutationDetail,
  SESSION_ARCHIVE_CHANGED_EVENT, type SessionArchiveChangedDetail,
  setSessionArchived, isSessionArchiveBusy,
} from '@/components/sessionMutations'
import type { PageContextPayload } from '@/api/chat/streame'

const { t, te, locale } = useI18n()
const uiCommon = computed(() => getUiPolishCopy(locale.value).common)
const route = useRoute()
const childTabs = createChildAgentTabs()
provide(childAgentTabsKey, childTabs)
const assistant = useAssistantStore()
const auth = useAuthStore()
useAssistantDataChange(() => { void auth.refreshFromAuthMe() }, { areas: ['workspace'] })
const conversationOwner = computed(() => `${auth.user?.id}:${auth.effectiveTenantId}`)
const assistantName = computed(() => assistant.displayName || t('assistant.title'))

// Below this the page would be too cramped beside a docked panel, so the
// panel floats instead whatever the preference.
const DOCK_MIN_VIEWPORT = 1100
// The page keeps at least this much room beside a docked panel.
const DOCK_MIN_PAGE_WIDTH = 720
const FLOATING_MARGIN = 12

const viewportWidth = ref(typeof window !== 'undefined' ? window.innerWidth || 0 : 0)
const onViewportResize = () => { viewportWidth.value = window.innerWidth }
const isMobileViewport = computed(() => viewportWidth.value > 0 && viewportWidth.value < 768)
const canDock = computed(() => viewportWidth.value >= DOCK_MIN_VIEWPORT)
const effectiveLayout = computed(() => assistant.layout === 'docked' && canDock.value ? 'docked' : 'floating')
const docked = computed(() => assistant.visible && effectiveLayout.value === 'docked')
const panelElement = ref<HTMLElement | null>(null)
const { positionStyle, dragging, startDrag, moveDrag, stopDrag } = useFloatingPreviewDrag(
  computed(() => assistant.visible && effectiveLayout.value === 'floating' ? panelElement.value : null), 'viewport',
)

function startPanelDrag(event: PointerEvent) {
  if (effectiveLayout.value !== 'floating' || (event.target as Element).closest('button, a, input, select, textarea, [role="button"], [role="tab"]')) return
  startDrag(event)
}

const panelWidth = computed(() => {
  const room = effectiveLayout.value === 'docked'
    ? viewportWidth.value - DOCK_MIN_PAGE_WIDTH
    : viewportWidth.value - 2 * FLOATING_MARGIN
  return Math.max(ASSISTANT_PANEL_MIN_WIDTH, Math.min(assistant.width, room || assistant.width))
})

const layoutToggleLabel = computed(() => assistant.layout === 'docked'
  ? t('assistant.layout.float') : t('assistant.layout.dock'))
const toggleLayout = () => assistant.setLayout(assistant.layout === 'docked' ? 'floating' : 'docked')

const resizing = ref(false)
let resizeStartWidth = 0
const startResize = () => {
  resizeStartWidth = panelWidth.value
  resizing.value = true
}
const resize = (delta: number) => assistant.setWidth(resizeStartWidth - delta)

// Page overlays (drawers, dialogs, side panels) stop at a docked panel's edge
// instead of covering it: TDesign's in the unscoped styles below, ours by
// reading --assistant-dock-width in their own styles.
watch([docked, panelWidth], ([isDocked, width]) => {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  root.classList.toggle('has-assistant-dock', isDocked)
  root.style.setProperty('--assistant-dock-width', isDocked ? `${width}px` : '0px')
}, { immediate: true })

const defaultModelId = computed(() =>
  (assistant.contextAttached ? assistant.pageContext?.chatModelId : '') || '')

const starting = ref(false)
// A first message belongs to the session we created, never a restored one.
const initialMessage = ref<{
  sessionId: string
  query: string
  knowledgeBaseIds?: string[]
  focus?: AssistantOpenRequest['focus']
} | null>(null)
const initialQuery = computed(() => initialMessage.value?.sessionId === assistant.sessionId
  ? initialMessage.value.query : '')

function settingsWelcome(section: string) {
  const key = te(`assistant.settingsPages.${section}.q1`) ? section : 'fallback'
  return {
    description: t(`assistant.settingsPages.${key}.description`),
    starters: [t(`assistant.settingsPages.${key}.q1`), t(`assistant.settingsPages.${key}.q2`), t(`assistant.settingsPages.${key}.q3`)],
  }
}

const welcomeContent = computed(() => {
  const general = {
    description: t('assistant.welcomeDesc'),
    starters: [t('assistant.starters.releaseHighlights'), t('assistant.starters.gettingStarted'), t('assistant.starters.workflow')],
  }
  if (!assistant.pageAccess || !assistant.contextAttached) return general
  const c = assistant.pageContext
  // An open resource or settings dialog takes precedence over the page behind it.
  if (c?.messageId) return {
    description: t('assistant.welcomeDescriptions.message'),
    starters: [t('assistant.starters.messageSources'), t('assistant.starters.messageCheck'), t('assistant.starters.messageReuse')],
  }
  if (c?.modelId) return {
    description: t('assistant.welcomeDescriptions.model'),
    starters: [t('assistant.starters.modelFit'), t('assistant.starters.modelCheck'), t('assistant.starters.modelUsage')],
  }
  if (c?.mcpServiceId) return {
    description: t('assistant.welcomeDescriptions.mcp'),
    starters: [t('assistant.starters.mcpTools'), t('assistant.starters.mcpUsage'), t('assistant.starters.mcpCheck')],
  }
  if (c?.page === 'settings_models') return {
    description: t('assistant.welcomeDescriptions.model'),
    starters: [t('assistant.starters.modelSetup'), t('assistant.starters.modelTypes'), t('assistant.starters.modelUsage')],
  }
  if (c?.page === 'mcp_services') return {
    description: t('assistant.welcomeDescriptions.mcp'),
    starters: [t('assistant.starters.mcpFind'), t('assistant.starters.mcpSetup'), t('assistant.starters.mcpExamples')],
  }
  if (c?.page === 'settings') return settingsWelcome(c.section || 'fallback')
  if (route.name === 'settings') {
    const section = typeof route.query.section === 'string' ? route.query.section : 'general'
    const panel = typeof route.query.panel === 'string' ? route.query.panel : ''
    return settingsWelcome(section === 'system-global' && panel ? `system-global-${panel}` : section)
  }
  if (c?.agentId) return {
    description: t('assistant.agentWelcomeDesc'),
    starters: [t('assistant.starters.agentConfig'), t('assistant.starters.agentModel'), t('assistant.starters.agentKnowledge')],
  }
  if (c?.wikiSlug) return {
    description: t('assistant.welcomeDescriptions.wiki'),
    starters: [t('assistant.starters.wikiSummary'), t('assistant.starters.wikiSources'), t('assistant.starters.wikiIssues')],
  }
  if (c?.knowledgeId) return {
    description: t('assistant.welcomeDescriptions.document'),
    starters: [t('assistant.starters.documentSummary'), t('assistant.starters.documentSteps'), t('assistant.starters.documentFaq')],
  }
  if (c?.section === 'faq' && c.knowledgeBaseId) return {
    description: t('assistant.welcomeDescriptions.faq'),
    starters: [t('assistant.starters.faqCoverage'), t('assistant.starters.faqDuplicates'), t('assistant.starters.faqImprove')],
  }
  if (c?.page === 'chat') return {
    description: t('assistant.welcomeDescriptions.chat'),
    starters: [t('assistant.starters.chatSummary'), t('assistant.starters.chatCheck'), t('assistant.starters.chatFollowup')],
  }
  if (c?.knowledgeBaseId || route.name === 'knowledgeBaseDetail') return {
    description: t('assistant.welcomeDescriptions.knowledgeBase'),
    starters: [t('assistant.starters.knowledgeTopics'), t('assistant.starters.recentActivity'), t('assistant.starters.knowledgeGaps')],
  }
  if (route.name === 'artifactLibrary') return {
    description: t('assistant.welcomeDescriptions.artifacts'),
    starters: [t('assistant.starters.artifactRecent'), t('assistant.starters.artifactSources'), t('assistant.starters.artifactCreate')],
  }
  if (route.name === 'knowledgeBaseList' || route.name === 'home') return {
    description: t('assistant.welcomeDescriptions.knowledgeBases'),
    starters: [t('assistant.starters.knowledgeOverview'), t('assistant.starters.knowledgeType'), t('assistant.starters.knowledgeOrganize')],
  }
  if (route.name === 'agentList') return {
    description: t('assistant.welcomeDescriptions.agents'),
    starters: [t('assistant.starters.agents'), t('assistant.starters.agentCreate'), t('assistant.starters.agentChoose')],
  }
  if (route.name === 'organizationList') return {
    description: t('assistant.welcomeDescriptions.organizations'),
    starters: [t('assistant.starters.organizationShared'), t('assistant.starters.organizationJoin'), t('assistant.starters.organizationCreate')],
  }
  if (route.name === 'automationList') return {
    description: t('assistant.welcomeDescriptions.automation'),
    starters: route.params.automationId ? [
      t('assistant.starters.automationSummary'), t('assistant.starters.automationSchedule'), t('assistant.starters.automationImprove'),
    ] : [
      t('assistant.starters.automationIdeas'), t('assistant.starters.automationCreate'), t('assistant.starters.automationOverview'),
    ],
  }
  if (route.name === 'toolbox' && route.params.section === 'mcp') return {
    description: t('assistant.welcomeDescriptions.mcp'),
    starters: [t('assistant.starters.mcpFind'), t('assistant.starters.mcpSetup'), t('assistant.starters.mcpExamples')],
  }
  if (route.name === 'toolbox' && route.params.section === 'browserconnection') return {
    description: t('assistant.welcomeDescriptions.browser'),
    starters: [t('assistant.starters.browserConnect'), t('assistant.starters.browserTasks'), t('assistant.starters.browserReconnect')],
  }
  if (route.name === 'toolbox') return {
    description: t('assistant.welcomeDescriptions.skills'),
    starters: [t('assistant.starters.skillFind'), t('assistant.starters.skillAdd'), t('assistant.starters.skillUse')],
  }
  if (route.name === 'chat') return {
    description: t('assistant.welcomeDescriptions.chat'),
    starters: [t('assistant.starters.chatSummary'), t('assistant.starters.chatCheck'), t('assistant.starters.chatFollowup')],
  }
  const enterprise = resolveEnterpriseWelcome({
    routeName: typeof route.name === 'string' ? route.name : '',
    isUnassigned: !(auth.effectiveTenantId ?? 0),
    pageContext: c,
    identity: {
      isCompanyAdmin: Boolean((auth as { isCompanyAdmin?: boolean }).isCompanyAdmin),
      isDepartmentAdmin: Boolean((auth as { isDepartmentAdmin?: boolean }).isDepartmentAdmin),
      isAdmin: typeof (auth as { hasRole?: (r: string) => boolean }).hasRole === 'function'
        ? (auth as { hasRole: (r: string) => boolean }).hasRole('admin')
        : Boolean((auth as { isCompanyAdmin?: boolean }).isCompanyAdmin),
    },
    locale: locale?.value,
  })
  if (enterprise) return enterprise
  return general
})

const OPEN_ONBOARDING_EVENT = 'weknora:open-onboarding-dialogue'
const ONBOARDING_DONE_PREFIX = 'weknora:new-account-dialogue-done:v1'

function onboardingStorageKey(): string {
  const uid = (auth.user as { id?: string } | null)?.id || 'anon'
  return `${ONBOARDING_DONE_PREFIX}:${uid}`
}

function readOnboardingDone(): boolean {
  try {
    if (typeof localStorage === 'undefined' || typeof localStorage.getItem !== 'function') return true
    return localStorage.getItem(onboardingStorageKey()) === '1'
  } catch {
    return true
  }
}

const onboardingDismissed = ref(readOnboardingDone())
const onboardingRequested = ref(false)
const completedOnboardingStepKeys = ref<string[]>([])

const isOnOfficeRoute = computed(() => {
  const rn = typeof route.name === 'string' ? route.name : ''
  return rn === 'officeCollaboration' || assistant.pageContext?.page === 'office_collaboration'
})

const showOnboardingDialogue = computed(
  () =>
    !assistant.actionSuggestions &&
    (onboardingRequested.value || (isOnOfficeRoute.value && !onboardingDismissed.value)),
)

const onboardingDialogue = computed(() => {
  const userObj = auth.user as { username?: string; email?: string } | null
  const tenantObj = (auth as { tenant?: { name?: string } | null }).tenant
  const ctx = assistant.pageContext
  return buildNewAccountOnboardingDialogue({
    userName: userObj?.username || userObj?.email || '',
    deptName: ctx?.officeDeptName || tenantObj?.name || '',
    isUnassigned: !(auth.effectiveTenantId ?? 0),
    identity: {
      isCompanyAdmin: Boolean((auth as { isCompanyAdmin?: boolean }).isCompanyAdmin),
      isDepartmentAdmin: Boolean((auth as { isDepartmentAdmin?: boolean }).isDepartmentAdmin),
      isAdmin:
        typeof (auth as { hasRole?: (r: string) => boolean }).hasRole === 'function'
          ? (auth as { hasRole: (r: string) => boolean }).hasRole('admin')
          : Boolean((auth as { isCompanyAdmin?: boolean }).isCompanyAdmin),
    },
    locale: locale?.value,
  })
})

function markOnboardingDone() {
  onboardingDismissed.value = true
  onboardingRequested.value = false
  try {
    if (typeof localStorage !== 'undefined' && typeof localStorage.setItem === 'function') {
      localStorage.setItem(onboardingStorageKey(), '1')
    }
  } catch {
    // ignore storage errors
  }
}

function dismissOnboardingDialogue() {
  markOnboardingDone()
}

function runOnboardingStep(step: OnboardingDialogueStep) {
  if (!completedOnboardingStepKeys.value.includes(step.key)) {
    completedOnboardingStepKeys.value = [...completedOnboardingStepKeys.value, step.key]
  }
  if (step.actionKind === 'avatar') {
    if (
      isOnOfficeRoute.value &&
      typeof window !== 'undefined' &&
      typeof window.dispatchEvent === 'function' &&
      typeof CustomEvent !== 'undefined'
    ) {
      window.dispatchEvent(new CustomEvent(OFFICE_OPEN_SELF_AVATAR_EVENT))
      return
    }
    markOnboardingDone()
    void startConversation(step.prompt)
    return
  }
  if (step.actionKind === 'navigate' && step.targetPath) {
    if (
      typeof window !== 'undefined' &&
      typeof window.dispatchEvent === 'function' &&
      typeof CustomEvent !== 'undefined'
    ) {
      window.dispatchEvent(
        new CustomEvent(OFFICE_NAVIGATE_EVENT, { detail: { path: step.targetPath } }),
      )
      return
    }
  }
  markOnboardingDone()
  void startConversation(step.prompt)
}

function handleOpenOnboardingDialogue() {
  onboardingRequested.value = true
  showHistory.value = false
  if (assistant.sessionId) {
    assistant.startNewConversation()
  }
  assistant.open()
}

// Page context is a hint, not an explicit retrieval selection. The backend
// validates it against the agent's scope; only user selections narrow that scope.
const hostScope = () => {
  assistant.clearActionSuggestions()
  const context = assistant.contextAttached ? assistant.pageContext : null
  const title = assistant.contextAttached ? assistant.pageTitle : ''
  const view = assistant.contextAttached ? assistant.pageView : ''
  const selection = assistant.pageSelection
  // A selection goes with one message; the next is about what is selected then.
  if (selection) assistant.setPageSelection(null)
  const focus = initialMessage.value?.sessionId === assistant.sessionId ? initialMessage.value.focus : undefined
  const initKBs = initialMessage.value?.sessionId === assistant.sessionId ? (initialMessage.value.knowledgeBaseIds || []) : []
  initialMessage.value = null
  const assistantAccess = assistant.effectiveAccessLevel
  if (!context && !title && !view && !selection && !focus) {
    return { knowledgeBaseIds: initKBs, pageContext: null, assistantAccess }
  }
  const mergedCtx = context ? (focus ? { ...context, ...focus } : context) : (focus as any)
  const pageContext: PageContextPayload = mergedCtx ? toPageContextPayload(mergedCtx) : {}
  if (title) pageContext.title = title
  if (view) pageContext.view = view
  if (selection) pageContext.selection = toPageSelectionPayload(selection)
  return {
    knowledgeBaseIds: initKBs,
    pageContext,
    assistantAccess,
  }
}

const welcomeInput = ref<{ focusInput?: () => void } | null>(null)
watch(() => assistant.focusRequest, () => {
  showHistory.value = false
  childTabs.select('')
  if (!assistant.sessionId) welcomeInput.value?.focusInput?.()
}, { flush: 'post' })

async function startConversation(
  query: string,
  focus?: AssistantOpenRequest['focus'],
  knowledgeBaseIds?: string[],
) {
  const text = query.trim()
  if (!text || starting.value) return
  const owner = conversationOwner.value
  starting.value = true
  try {
    const res: any = await createSessions({ kind: 'assistant' })
    // A workspace switch can complete while session creation is in flight.
    if (conversationOwner.value !== owner) return
    const sessionId = res?.data?.id
    if (!sessionId) throw new Error('missing session id')
    initialMessage.value = { sessionId, query: text, focus, knowledgeBaseIds }
    showHistory.value = false
    assistant.setSession(sessionId)
  } catch (e) {
    console.error('[Assistant] Failed to start a conversation', e)
    MessagePlugin.error(t('assistant.startFailed'))
  } finally {
    starting.value = false
  }
}

function onWelcomeSendMsg(
  query: string,
  _modelId?: string,
  mentionedItems?: Array<{ id?: string; name?: string; type?: string }>,
) {
  const kbIds = (mentionedItems || [])
    .filter((m) => (m.type === 'kb' || m.type === 'knowledgeBase') && m.id)
    .map((m) => String(m.id))
  const seatItem = (mentionedItems || []).find((m) => (m.type === 'colleague' || m.type === 'ai_seat') && m.id)
  const focus: AssistantOpenRequest['focus'] | undefined = seatItem
    ? {
        officeSeatUserId: seatItem.id,
        officeSeatName: seatItem.name,
        officeSeatKind: seatItem.type === 'ai_seat' ? 'ai_agent' : 'human',
      }
    : kbIds.length === 1
      ? { knowledgeBaseId: kbIds[0] }
      : undefined
  void startConversation(query, focus, kbIds.length ? kbIds : undefined)
}

watch(() => [assistant.visible, assistant.pendingRequest] as const, ([visible, request]) => {
  if (!visible || !request) return
  const { query, focus, knowledgeBaseIds } = assistant.takePendingRequest() || {}
  assistant.restorePageContext()
  if (query) void startConversation(query, focus, knowledgeBaseIds)
}, { immediate: true })

const showHistory = ref(false)
const selectConversationTab = (id: string) => { showHistory.value = false; childTabs.select(id) }
const history = ref<SessionSummary[]>([])
const historyArchived = ref(false)
const archiving = ref('')
function switchHistoryArchive(archived: boolean) {
  if (historyArchived.value === archived) return
  historyArchived.value = archived
  void loadHistory(true)
}
async function toggleHistoryArchive(session: { id: string }) {
  if (archiving.value) return
  const archived = !historyArchived.value
  archiving.value = session.id
  try {
    await setSessionArchived(session.id, archived)
    MessagePlugin.success(t(archived ? 'menu.archiveSuccess' : 'menu.unarchiveSuccess'))
  } catch (error) {
    MessagePlugin.error(t(archived && isSessionArchiveBusy(error)
      ? 'menu.archiveBusy' : archived ? 'menu.archiveFailed' : 'menu.unarchiveFailed'))
  } finally {
    archiving.value = ''
  }
}
const historyPage = ref(0)
const historyTotal = ref(0)
const historyLoading = ref(false)
const historyError = ref(false)
const deleting = ref('')
const readySessionId = ref('')
const sessionLoadError = ref(false)
let historyGeneration = 0

// ---------------------------------------------------------------------------
// 任务191/A102（决策 3）：会话历史增强——搜索 / 置顶 / 重命名 / 日期分组 / 导出。
// ---------------------------------------------------------------------------
/** 搜索关键词（服务端 keyword + 本地兜底双保险）。 */
const historyKeyword = ref('')
/** 正在置顶/取消置顶的会话 id（按钮 loading）。 */
const pinning = ref('')
/** 正在重命名的会话 id 与草稿值。 */
const renaming = ref('')
const renameDraft = ref('')
/** 正在导出的会话 id。 */
const exporting = ref('')

/**
 * 分组后的历史：置顶优先 + 日期分桶。
 *
 * 搜索时先按关键词过滤（本地兜底），再分组——这样即使服务端 keyword
 * 还没返回，输入框也立刻有反馈。
 */
const historyGroups = computed(() =>
  groupSessionHistory(toHistoryItems(filterSessionHistory(history.value, historyKeyword.value))),
)

/** 是否处于"搜索中"（决定是否隐藏"加载更多"）。 */
const historySearching = computed(() => historyKeyword.value.trim().length > 0)

/** 导出格式菜单（只做本机下载，无外链分享——spec 决策 3）。 */
const exportMenuOptions = computed(() => [
  { content: t('assistant.exportMarkdown'), value: 'md' },
  { content: t('assistant.exportJSON'), value: 'json' },
])

/** 置顶/取消置顶。 */
async function togglePin(session: SessionHistoryItem) {
  if (pinning.value) return
  pinning.value = session.id
  const next = session.is_pinned !== true
  try {
    if (next) await pinSession(session.id)
    else await unpinSession(session.id)
    // 就地更新，避免整表重载（分组会立刻重排）。
    const row = history.value.find((item) => item.id === session.id)
    if (row) {
      row.is_pinned = next
      row.pinned_at = next ? new Date().toISOString() : null
    }
  } catch {
    MessagePlugin.error(t('assistant.pinFailed'))
  } finally {
    pinning.value = ''
  }
}

/** 进入重命名（行内编辑）。 */
function beginRename(session: SessionHistoryItem) {
  renaming.value = session.id
  renameDraft.value = session.title || ''
}

/** 取消重命名。 */
function cancelRename() {
  renaming.value = ''
  renameDraft.value = ''
}

/** 提交重命名：空标题拒绝，成功后就地更新。 */
async function commitRename(session: SessionHistoryItem) {
  const title = normalizeSessionTitle(renameDraft.value)
  if (!title) {
    MessagePlugin.warning(t('assistant.renameEmpty'))
    return
  }
  if (title === (session.title || '')) {
    cancelRename()
    return
  }
  try {
    await updateSession(session.id, { title })
    const row = history.value.find((item) => item.id === session.id)
    if (row) row.title = title
    cancelRename()
  } catch {
    MessagePlugin.error(t('assistant.renameFailed'))
  }
}

/**
 * 导出**本人单会话**的 MD 或 JSON。
 *
 * 不做外链分享（spec 决策 3）：只生成 Blob 让浏览器下载到本机。
 * 消息体从既有 `getMessageList` 拉取；只取 role/content/created_at。
 */
async function exportSession(session: SessionHistoryItem, format: 'md' | 'json') {
  if (exporting.value) return
  exporting.value = session.id
  try {
    const res: any = await getMessageList({ session_id: session.id, limit: 1000, created_at: '' })
    const rows: any[] = Array.isArray(res?.data) ? res.data : []
    const messages = rows.map((row) => ({
      role: String(row?.role || ''),
      content: String(row?.content || ''),
      created_at: row?.created_at ? String(row.created_at) : undefined,
    }))
    const title = session.title || t('assistant.untitledConversation')
    const text = format === 'md'
      ? sessionToMarkdown(title, messages)
      : sessionToJSON(title, messages)
    const blob = new Blob([text], {
      type: format === 'md' ? 'text/markdown;charset=utf-8' : 'application/json;charset=utf-8',
    })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = sessionExportFileName(title, format)
    link.rel = 'noopener'
    document.body.appendChild(link)
    link.click()
    link.remove()
    // 立刻释放：下载已触发，blob URL 不再需要。
    URL.revokeObjectURL(url)
  } catch {
    MessagePlugin.error(t('assistant.exportFailed'))
  } finally {
    exporting.value = ''
  }
}

/**
 * 加载历史列表。
 *
 * 任务191/A102 定点返工（P1-A）：**kind 必须传 `'all'`**。
 *
 * `startConversation` 用 `kind:'assistant'` 建会话，而后端在不带 kind 时按
 * `s.kind = ''` 过滤——于是面板自己新建的会话在它自己的历史里凭空消失
 * （个人控制台同理）。`'all'` 让后端返回"本人的 '' + 'assistant'"一条
 * 时间线，并保留置顶优先（is_pinned DESC, pinned_at DESC, updated_at DESC）。
 * `keyword` 同时下发后端，避免只过滤本地已加载的 20 条。
 */
async function loadHistory(reset = false, keyword?: string) {
  if (historyLoading.value && !reset) return
  const generation = reset ? ++historyGeneration : historyGeneration
  const owner = conversationOwner.value
  const activeKeyword = keyword !== undefined ? keyword : historyKeyword.value
  if (reset) {
    history.value = []
    historyPage.value = 0
    historyTotal.value = 0
  }
  historyLoading.value = true
  historyError.value = false
  try {
    const res: any = await getSessionsList(
      historyPage.value + 1, 20, undefined, 'all', {
        keyword: activeKeyword, archived: historyArchived.value ? 'true' : 'false',
      },
    )
    if (generation !== historyGeneration || owner !== conversationOwner.value) return
    if (!res?.success) throw new Error('session list failed')
    // 关键词变了的话，服务端结果与本地残留不是同一集合：reset 时才追加。
    if (reset) {
      history.value = (res.data as SessionSummary[]) ?? []
    } else {
      const seen = new Set(history.value.map(session => session.id))
      history.value.push(...(res.data as SessionSummary[]).filter(session => !seen.has(session.id)))
    }
    historyTotal.value = res.total
    historyPage.value++
  } catch {
    if (generation === historyGeneration && owner === conversationOwner.value) historyError.value = true
  } finally {
    if (generation === historyGeneration && owner === conversationOwner.value) historyLoading.value = false
  }
}

function toggleHistory() {
  showHistory.value = !showHistory.value
  if (showHistory.value) void loadHistory(true)
}

// 任务191/A102 复核返工（P1-1）：外部（个人控制台的「全部会话历史」）可以
// 请求直接切到历史列表。用递增计数而不是布尔，保证面板已经打开时再次请求
// 仍然生效。
watch(
  () => assistant.takeHistoryRequest(),
  (tick) => {
    if (!tick) return
    showHistory.value = true
    void loadHistory(true)
  },
)

// 搜索：**把 keyword 传给后端**（不再只过滤本地已加载的 20 条）。
//
// 防抖 300ms：输入每个字符都打一次服务端的代价与体验都不划算。
// 搜索时页码归零并重载首页；清空关键词后回到未过滤列表。
let searchTimer = 0
watch(historyKeyword, (keyword) => {
  window.clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => {
    if (!showHistory.value) return
    void loadHistory(true, keyword)
  }, 300)
})

function startNewConversation() {
  showHistory.value = false
  assistant.startNewConversation()
}

function selectSession(id: string) {
  assistant.setSession(id)
  showHistory.value = false
}

function confirmDelete(id: string) {
  const owner = conversationOwner.value
  const dialog = DialogPlugin.confirm({
    header: t('chatHeader.deleteConfirmTitle'),
    body: t('chatHeader.deleteConfirmBody'),
    confirmBtn: { content: t('common.delete'), theme: 'danger' },
    cancelBtn: t('common.cancel'),
    theme: 'warning',
    onConfirm: async () => {
      if (deleting.value || owner !== conversationOwner.value) return
      deleting.value = id
      try {
        await removeSession(id)
        if (owner !== conversationOwner.value) return
        if (id === assistant.sessionId) startNewConversation()
        if (showHistory.value) await loadHistory(true)
        dialog.destroy()
      } catch {
        if (owner === conversationOwner.value) MessagePlugin.error(t('chat.deleteSessionFailed'))
      } finally {
        deleting.value = ''
      }
    },
    onClose: () => dialog.destroy(),
  })
}

async function validateSession(id: string) {
  const owner = conversationOwner.value
  readySessionId.value = ''
  sessionLoadError.value = false
  if (!id) return
  if (id === initialMessage.value?.sessionId) {
    readySessionId.value = id
    return
  }
  try {
    const res: any = await getSession(id)
    if (owner !== conversationOwner.value || id !== assistant.sessionId) return
    // 任务191/A102 复核返工（P1-1）：**不再按 kind 硬拒**。
    //
    // 原实现要求 `data.kind === 'assistant'`，否则调用 startNewConversation()
    // ——结果是个人控制台用 getSessionsList() 不带 kind 拿到的普通会话
    // （kind 为空串）点进来必然被重置成空白页，两处口径 100% 错配。
    //
    // 现在统一为「调用者有权读到的会话都能在统一助手里打开」：
    //   - 会话归属与租户隔离由 `getSession` 服务端校验（越权走下面的
    //     403/404 分支回到新会话，不会泄露内容）；
    //   - 普通会话与助手会话共用同一套 Message 表，没有"只有 assistant
    //     才能渲染"的真实约束。
    // 于是个人控制台、右侧面板与 /platform/chat/:chatid 三处口径一致。
    readySessionId.value = id
  } catch (error: any) {
    if (owner !== conversationOwner.value || id !== assistant.sessionId) return
    const status = error?.$httpStatus ?? error?.response?.status ?? error?.status
    if (status === 403 || status === 404) startNewConversation()
    else sessionLoadError.value = true
  }
}

watch(() => assistant.sessionId, (id) => {
  childTabs.reset()
  if (id !== initialMessage.value?.sessionId) initialMessage.value = null
  void validateSession(id)
}, { immediate: true })

watch(conversationOwner, () => {
  childTabs.reset()
  ++historyGeneration
  history.value = []
  historyTotal.value = 0
  historyPage.value = 0
  historyLoading.value = false
  historyError.value = false
  showHistory.value = false
  onboardingDismissed.value = readOnboardingDone()
  onboardingRequested.value = false
  completedOnboardingStepKeys.value = []
})

const handleSessionArchiveChanged = (event: Event) => {
  const detail = (event as CustomEvent<SessionArchiveChangedDetail>).detail
  if (!detail?.sessionId) return
  // The open ChatView stays mounted; InputField consumes the same archive event.
  history.value = history.value.filter(session => session.id !== detail.sessionId)
  if (showHistory.value) void loadHistory(true)
  else ++historyGeneration
}
const handleSessionMutation = (event: Event) => {
  const detail = (event as CustomEvent<SessionMutationDetail>).detail
  if (detail?.removed && detail.sessionId === assistant.sessionId) startNewConversation()
}
onMounted(() => {
  window.addEventListener(SESSION_MUTATION_EVENT, handleSessionMutation)
  window.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleSessionArchiveChanged)
  window.addEventListener(OPEN_ONBOARDING_EVENT, handleOpenOnboardingDialogue)
  window.addEventListener('resize', onViewportResize)
})
onUnmounted(() => {
  window.removeEventListener(SESSION_MUTATION_EVENT, handleSessionMutation)
  window.removeEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleSessionArchiveChanged)
  window.removeEventListener(OPEN_ONBOARDING_EVENT, handleOpenOnboardingDialogue)
  window.removeEventListener('resize', onViewportResize)
  if (typeof document !== 'undefined') {
    document.documentElement.classList.remove('has-assistant-dock')
    document.documentElement.style.removeProperty('--assistant-dock-width')
  }
})
</script>

<style lang="less" scoped>
@import (reference) '../css/suggested-questions.less';
@import (reference) '../css/settings-section.less';
.assistant-panel {
  display: none;
  position: relative;
  flex-direction: column;
  min-height: 0;
  box-sizing: border-box;
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  transition:
    background-color var(--app-motion-base) ease,
    border-color var(--app-motion-base) ease,
    color var(--app-motion-base) ease;

  &.is-open {
    display: flex;
  }

  // A column of the platform layout: the page to its left narrows.
  &.is-docked {
    flex-shrink: 0;
    height: 100%;
    border-left: 1px solid var(--td-component-stroke);
  }

  // Above document/model drawers (2100/2300), below confirmation dialogs (2500).
  &.is-floating {
    position: fixed;
    right: 12px;
    bottom: 12px;
    height: min(720px, calc(100% - 24px));
    max-width: calc(100% - 24px);
    z-index: 2400;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-xl, 16px);
    box-shadow: var(--td-shadow-3);
    overflow: hidden;

    .assistant-panel__header {
      cursor: grab;
      touch-action: none;
      user-select: none;
    }

    &.is-dragging .assistant-panel__header {
      cursor: grabbing;
    }

    @media (max-width: 767px) {
      inset: 0;
      width: 100%;
      max-width: none;
      height: 100%;
      border: 0;
      border-radius: 0;
    }
  }

  &.is-resizing {
    user-select: none;

    .assistant-panel__body {
      pointer-events: none;
    }
  }
}

.assistant-composer-context {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-width: 0;
  height: 28px;
  flex: 0 0 100%;

  :deep(.assistant-selection-chip) {
    flex: 0 1 auto;
    max-width: 100%;
    height: 26px;
  }
}

.assistant-panel__header {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: 0 0 var(--app-chat-header-height);
  min-width: 0;
  padding: 0 12px 0 16px;
  box-sizing: border-box;
  border-bottom: 1px solid var(--td-component-stroke);
}

.assistant-panel__header-icon {
  flex-shrink: 0;
  width: 24px;
  height: 24px;
  margin-right: 4px;
  border-radius: var(--app-radius-sm);
  display: flex;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, var(--td-brand-color) 10%, transparent);
  color: var(--td-brand-color);
  font-size: var(--app-text-lg);
}

.assistant-panel__help {
  .settings-title-help();
  width: 22px;
  height: 22px;
  margin-right: 4px;
}

.assistant-help {
  display: flex;
  flex-direction: column;
  gap: 8px;

  p {
    margin: 0;
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm);
    line-height: 1.6;
  }

  p.assistant-help__title {
    color: var(--td-text-color-primary);
    font-size: var(--app-text-md);
    font-weight: 600;
  }
}

.assistant-panel__title {
  flex: 0 1 auto;
  min-width: 0;
  font-size: var(--app-text-base);
  font-weight: 500;
  line-height: 20px;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.assistant-panel__action {
  flex-shrink: 0;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 0;
  border-radius: var(--app-radius-md);
  background: transparent;
  color: var(--td-text-color-secondary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background var(--app-motion-fast) ease, color var(--app-motion-fast) ease;

  &:hover:not(:disabled) {
    background: var(--td-bg-color-container-hover);
    color: var(--td-text-color-primary);
  }

  &:disabled {
    cursor: not-allowed;
    color: var(--td-text-color-disabled);
  }

  &[aria-pressed='true'] {
    color: var(--td-text-color-primary);
  }
}

.assistant-panel__body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.assistant-panel__conversation {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;

  // Align the assistant composer with the main conversation composer.
  :deep(.input-container.is-embedded) {
    padding-bottom: max(8px, env(safe-area-inset-bottom));
  }
}

.assistant-history {
  overflow-y: auto;
  padding: 12px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.assistant-history__row {
  display: flex;
  align-items: center;
  gap: 4px;
  border-radius: var(--app-radius-md);

  &:hover, &.is-current {
    background: var(--td-bg-color-container-hover);
  }

  &.is-current {
    color: var(--td-brand-color);
  }
}

.assistant-history__select {
  flex: 1;
  min-width: 0;
  padding: 10px 8px;
  border: 0;
  background: transparent;
  color: inherit;
  text-align: left;
  cursor: pointer;

  span, small {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  small {
    margin-top: 4px;
    color: var(--td-text-color-placeholder);
  }
}

.assistant-welcome {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  background: radial-gradient(ellipse 115% 65% at 50% 100%,
    color-mix(in srgb, var(--td-brand-color) 8%, transparent), transparent 75%);

  > .assistant-starters {
    flex: 0 0 auto;
    flex-direction: column;
    align-items: flex-start;
    gap: 10px;
    margin: 0;
    padding: 0 16px 4px;
  }

  .assistant-starter {
    display: inline-flex;
    align-items: center;
    max-width: 100%;
    padding: 8px 14px;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-lg);
    background: var(--td-bg-color-container);
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.04);
    font-size: var(--app-text-md);
    line-height: 1.5;
    text-align: left;
    white-space: normal;
    transition: border-color var(--app-motion-base) ease, box-shadow var(--app-motion-base) ease, background var(--app-motion-base) ease;

    &:hover:not(:disabled) {
      .suggestion-chip-hover();
    }

    &:active:not(:disabled) {
      .suggestion-chip-active();
    }
  }
}

.assistant-welcome-body {
  flex: 1;
  min-height: 120px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 24px 24px 20px;
  text-align: center;
}

.assistant-onboarding {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px 16px 12px;
  text-align: left;

  &__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  &__sender {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
  }

  &__avatar {
    flex-shrink: 0;
    width: 34px;
    height: 34px;
    border-radius: var(--app-radius-pill);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: color-mix(in srgb, var(--td-brand-color) 14%, var(--td-bg-color-secondarycontainer));
    color: var(--td-brand-color);
  }

  &__meta {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;

    strong {
      font-size: var(--app-text-sm);
      font-weight: 600;
      color: var(--td-text-color-primary);
    }
  }

  &__badge {
    padding: 2px 8px;
    border-radius: var(--app-radius-pill);
    background: color-mix(in srgb, #2f5d62 12%, var(--td-bg-color-secondarycontainer));
    color: #2f5d62;
    font-size: var(--app-text-2xs);
    font-weight: 600;
  }

  &__skip {
    flex-shrink: 0;
    border: none;
    background: transparent;
    padding: 4px 6px;
    border-radius: var(--app-radius-sm);
    color: var(--td-text-color-placeholder);
    font-family: inherit;
    font-size: var(--app-text-xs);
    cursor: pointer;
    transition: color var(--app-motion-fast), background-color var(--app-motion-fast);

    &:hover {
      color: var(--td-text-color-primary);
      background: var(--td-bg-color-container-hover);
    }
  }

  &__bubble {
    padding: 12px 14px;
    border-radius: var(--app-radius-lg);
    border: 1px solid color-mix(in srgb, var(--td-brand-color) 18%, var(--td-component-stroke));
    background: color-mix(in srgb, var(--td-brand-color) 5%, var(--td-bg-color-secondarycontainer));
  }

  &__greeting {
    margin: 0;
    font-size: var(--app-text-sm);
    line-height: 1.65;
    color: var(--td-text-color-primary);
  }

  &__steps {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  &__step {
    width: 100%;
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: 10px;
    padding: 12px;
    border-radius: var(--app-radius-lg);
    border: 1px solid var(--td-component-stroke);
    background: var(--td-bg-color-container);
    text-align: left;
    font-family: inherit;
    cursor: pointer;
    transition:
      border-color var(--app-motion-fast) ease,
      background-color var(--app-motion-fast) ease,
      transform var(--app-motion-fast) ease;

    &:hover:not(:disabled) {
      border-color: var(--td-brand-color);
      background: color-mix(in srgb, var(--td-brand-color) 4%, var(--td-bg-color-container));
      transform: translateY(-1px);
    }

    &.is-done {
      border-color: color-mix(in srgb, #10b981 42%, var(--td-component-stroke));
      background: color-mix(in srgb, #10b981 5%, var(--td-bg-color-container));
    }

    &:disabled {
      opacity: 0.6;
      cursor: not-allowed;
    }
  }

  &__step-no {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    border-radius: var(--app-radius-pill);
    background: color-mix(in srgb, #2f5d62 12%, var(--td-bg-color-secondarycontainer));
    color: #2f5d62;
    font-size: var(--app-text-2xs);
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }

  &__step-body {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;

    strong {
      font-size: var(--app-text-sm);
      font-weight: 600;
      color: var(--td-text-color-primary);
      line-height: 1.35;
    }

    small {
      font-size: var(--app-text-xs);
      color: var(--td-text-color-secondary);
      line-height: 1.45;
    }
  }

  &__step-cta {
    flex-shrink: 0;
    padding: 4px 10px;
    border-radius: var(--app-radius-pill);
    background: #2f5d62;
    color: #ffffff;
    font-size: var(--app-text-2xs);
    font-weight: 600;
    white-space: nowrap;
  }
}

.assistant-welcome-icon {
  width: 40px;
  height: 40px;
  border-radius: var(--app-radius-md, 8px);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--td-brand-color);
}

.assistant-welcome-title {
  margin: 8px 0 0;
  font-size: var(--app-text-2xl);
  font-weight: 500;
  line-height: 1.5;
  color: var(--td-text-color-primary);
}

.assistant-welcome-desc {
  margin: 0;
  max-width: 360px;
  font-size: var(--app-text-sm);
  line-height: 1.7;
  color: var(--td-text-color-secondary);
  text-wrap: balance;
}

.assistant-starters {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
  margin-top: 12px;
}

.assistant-starter {
  padding: 6px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--td-radius-medium);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-sm);
  line-height: 18px;
  cursor: pointer;
  transition: background var(--app-motion-fast), border-color var(--app-motion-fast);

  &:hover:not(:disabled) {
    background: var(--td-bg-color-container-hover);
    border-color: var(--td-component-border);
  }

  &:disabled {
    cursor: not-allowed;
    color: var(--td-text-color-disabled);
  }
}

.assistant-suggestions {
  flex-shrink: 0;
  padding: 16px;
  border-bottom: 1px solid var(--td-component-stroke);

  &__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;

    h3 {
      margin: 0;
      font-size: var(--app-text-base);
      font-weight: 500;
      color: var(--td-text-color-primary);
    }
  }

  p {
    margin: 4px 0 0;
    font-size: var(--app-text-sm);
    line-height: 1.6;
    color: var(--td-text-color-secondary);
  }

  .assistant-starters {
    justify-content: flex-start;
  }
}

// Same inset as the composer inside a conversation.
.assistant-welcome-composer {
  margin-top: auto;
  flex-shrink: 0;
  padding: 12px 16px max(8px, env(safe-area-inset-bottom));
}

// Opening only changes presentation; the mounted conversation keeps streaming.
@media (prefers-reduced-motion: no-preference) {
  .assistant-panel.is-open {
    animation: assistant-panel-in var(--app-motion-slow) cubic-bezier(0.16, 1, 0.3, 1);

    .assistant-welcome-title,
    .assistant-welcome-desc,
    .assistant-welcome > .assistant-starters,
    .assistant-welcome-composer,
    .assistant-suggestions {
      animation: assistant-content-in var(--app-motion-slow) cubic-bezier(0.16, 1, 0.3, 1) backwards;
      animation-delay: var(--app-motion-instant);
    }

    .assistant-welcome-desc {
      animation-delay: var(--app-motion-fast);
    }

    .assistant-welcome > .assistant-starters {
      animation-delay: var(--app-motion-base);
    }
  }
}

@keyframes assistant-panel-in {
  from {
    opacity: 0;
    transform: translateX(24px);
  }

  to {
    opacity: 1;
    transform: none;
  }
}

@keyframes assistant-content-in {
  from {
    opacity: 0;
    transform: translateY(8px);
  }

  to {
    opacity: 1;
    transform: none;
  }
}
</style>

<style lang="less">
html.has-assistant-dock {
  .t-drawer:not(.t-drawer--attach):not(.chat-artifacts-drawer),
  .t-dialog__ctx--fixed .t-dialog__mask,
  .t-dialog__ctx--fixed .t-dialog__wrap {
    width: calc(100% - var(--assistant-dock-width));
  }

  .t-drawer--right:not(.t-drawer--attach):not(.chat-artifacts-drawer) {
    right: var(--assistant-dock-width);
  }
}

/* ==================== 风帆助手对话框 4A 办公室日间/夜间风格统一 ==================== */
html[data-office-theme="day"] .assistant-panel {
  --td-bg-color-container: #fbf7f1;
  --td-bg-color-container-hover: #f2e8da;
  --td-bg-color-container-active: #e8dac6;
  --td-bg-color-secondarycontainer: #f2e9dc;
  --td-bg-color-secondarycontainer-hover: #e9dcc9;
  --td-bg-color-component: #ece1d1;
  --td-bg-color-component-hover: #e2d3be;
  --td-component-stroke: rgba(186, 160, 128, 0.42);
  --td-component-border: rgba(176, 148, 114, 0.56);
  --td-text-color-primary: #2c2219;
  --td-text-color-secondary: #5e5043;
  --td-text-color-placeholder: #8a7968;
  --td-brand-color: #2563eb;
  --td-brand-color-light: rgba(37, 99, 235, 0.1);

  background: linear-gradient(180deg, #fffdf9 0%, #f6ede0 100%);
  box-shadow:
    inset 1px 0 0 rgba(255, 255, 255, 0.85),
    -10px 0 28px rgba(56, 36, 14, 0.12);

  &.is-docked {
    border-left: 1.5px solid rgba(203, 178, 147, 0.65);
  }

  &.is-floating {
    border: 1.5px solid #fff9f0;
    box-shadow:
      inset 0 2px 2px rgba(255, 255, 255, 0.94),
      0 18px 42px rgba(52, 30, 10, 0.24);
  }

  .assistant-panel__header {
    background: linear-gradient(180deg, rgba(255, 254, 251, 0.94) 0%, rgba(246, 236, 222, 0.9) 100%);
    border-bottom: 1px solid rgba(196, 170, 138, 0.42);
  }

  .assistant-panel__header-icon {
    border-radius: var(--app-radius-md);
    background: linear-gradient(180deg, #8ec9bf 0%, #5da89b 100%);
    color: #ffffff;
    box-shadow: 0 2px 6px rgba(66, 131, 119, 0.28);
  }

  .assistant-panel__title {
    font-weight: 700;
    letter-spacing: 0.01em;
  }

  .assistant-suggestions {
    background: rgba(255, 252, 246, 0.85);
    border-bottom: 1px solid rgba(196, 170, 138, 0.36);
  }

  .assistant-starter {
    border-radius: var(--app-radius-lg);
    border-color: rgba(196, 170, 138, 0.5);
    background: linear-gradient(180deg, #ffffff 0%, #f6ece0 100%);
    box-shadow: 0 2px 0 rgba(203, 178, 147, 0.55);

    &:hover:not(:disabled) {
      border-color: #3b82f6;
      background: linear-gradient(180deg, #ffffff 0%, #eff6ff 100%);
      color: #1d4ed8;
    }
  }

  .chat.is-embedded,
  .chat_scroll_box {
    background: transparent;
  }

  .user_msg {
    background: linear-gradient(180deg, #f3e7d6 0%, #ead9c3 100%);
    border: 1px solid rgba(196, 170, 138, 0.45);
    color: #2c2219;
    border-radius: var(--app-radius-xl);
  }

  .rich-input-container {
    background: #fffefb;
    border-color: rgba(196, 170, 138, 0.58);
    border-radius: var(--app-radius-xl);
    box-shadow:
      inset 0 1px 0 rgba(255, 255, 255, 0.92),
      0 6px 18px rgba(56, 36, 14, 0.08);
  }
}

html[data-office-theme="night"] .assistant-panel {
  --td-bg-color-container: #151f33;
  --td-bg-color-container-hover: #1e2c47;
  --td-bg-color-container-active: #273859;
  --td-bg-color-secondarycontainer: #1b2840;
  --td-bg-color-secondarycontainer-hover: #243554;
  --td-bg-color-component: #23324f;
  --td-bg-color-component-hover: #2d4063;
  --td-bg-color-component-disabled: #182338;
  --td-component-stroke: rgba(148, 163, 184, 0.2);
  --td-component-border: rgba(148, 163, 184, 0.28);
  --td-text-color-primary: #f1f5f9;
  --td-text-color-secondary: #cbd5e1;
  --td-text-color-placeholder: #94a3b8;
  --td-text-color-disabled: rgba(148, 163, 184, 0.42);
  --td-brand-color: #60a5fa;
  --td-brand-color-hover: #93c5fd;
  --td-brand-color-active: #3b82f6;
  --td-brand-color-light: rgba(59, 130, 246, 0.2);
  --td-brand-color-2: rgba(96, 165, 250, 0.34);
  --td-success-color: #34d399;
  --td-warning-color: #fbbf24;
  --td-error-color: #f87171;

  background: linear-gradient(180deg, rgba(22, 32, 52, 0.98) 0%, rgba(13, 20, 36, 0.99) 100%);
  color: #f1f5f9;
  box-shadow:
    inset 1px 0 0 rgba(255, 255, 255, 0.08),
    -14px 0 36px rgba(2, 6, 23, 0.62);

  &.is-docked {
    border-left: 1px solid rgba(148, 163, 184, 0.22);
  }

  &.is-floating {
    border: 1px solid rgba(148, 163, 184, 0.24);
    box-shadow:
      inset 0 1px 0 rgba(255, 255, 255, 0.12),
      0 22px 48px rgba(2, 6, 23, 0.72);
  }

  .assistant-panel__header {
    background: linear-gradient(180deg, rgba(30, 43, 68, 0.95) 0%, rgba(20, 30, 49, 0.95) 100%);
    border-bottom: 1px solid rgba(148, 163, 184, 0.18);
  }

  .assistant-panel__header-icon {
    border-radius: var(--app-radius-md);
    background: linear-gradient(180deg, rgba(56, 189, 248, 0.28) 0%, rgba(37, 99, 235, 0.32) 100%);
    border: 1px solid rgba(125, 211, 252, 0.32);
    color: #7dd3fc;
  }

  .assistant-panel__title {
    color: #f8fafc;
    font-weight: 700;
    letter-spacing: 0.01em;
  }

  .assistant-panel__action {
    color: #94a3b8;

    &:hover:not(:disabled) {
      background: rgba(148, 163, 184, 0.16);
      color: #f8fafc;
    }
  }

  .assistant-suggestions {
    background: rgba(24, 35, 58, 0.85);
    border-bottom: 1px solid rgba(148, 163, 184, 0.18);

    h3 {
      color: #f8fafc;
    }

    p {
      color: #94a3b8;
    }
  }

  .assistant-starter {
    border-radius: var(--app-radius-lg);
    border-color: rgba(148, 163, 184, 0.24);
    background: linear-gradient(180deg, rgba(35, 49, 77, 0.92) 0%, rgba(24, 34, 56, 0.92) 100%);
    color: #e2e8f0;
    box-shadow: 0 2px 0 rgba(2, 6, 23, 0.45);

    &:hover:not(:disabled) {
      border-color: rgba(96, 165, 250, 0.65);
      background: linear-gradient(180deg, rgba(37, 99, 235, 0.26) 0%, rgba(30, 58, 138, 0.3) 100%);
      color: #ffffff;
    }
  }

  .assistant-welcome {
    background: radial-gradient(ellipse 115% 65% at 50% 100%, rgba(56, 189, 248, 0.12), transparent 75%);
  }

  .chat.is-embedded,
  .chat_scroll_box {
    background: transparent;
    color: #f1f5f9;
  }

  .user_msg {
    background: linear-gradient(180deg, rgba(37, 99, 235, 0.28) 0%, rgba(29, 78, 216, 0.22) 100%);
    border: 1px solid rgba(96, 165, 250, 0.34);
    color: #f8fafc;
    border-radius: var(--app-radius-xl);
  }

  .rich-input-container {
    background: rgba(24, 35, 56, 0.96);
    border-color: rgba(148, 163, 184, 0.28);
    border-radius: var(--app-radius-xl);
    box-shadow:
      inset 0 1px 0 rgba(255, 255, 255, 0.08),
      0 8px 24px rgba(2, 6, 23, 0.44);
  }

  textarea,
  input {
    color: #f1f5f9;

    &::placeholder {
      color: #94a3b8;
    }
  }

  .lp-trigger {
    border-color: rgba(148, 163, 184, 0.26);
    background: linear-gradient(180deg, #243350 0%, #1a253b 100%);
    box-shadow:
      inset 0 1px 0 rgba(255, 255, 255, 0.1),
      0 2px 0 rgba(2, 6, 23, 0.5);
    color: #cbd5e1;

    &:hover {
      border-color: rgba(96, 165, 250, 0.6);
      color: #93c5fd;
    }
  }

  &::-webkit-scrollbar-thumb,
  *::-webkit-scrollbar-thumb {
    background-color: rgba(148, 163, 184, 0.3);
  }
}
</style>
