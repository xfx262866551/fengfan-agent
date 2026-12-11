<template>
  <!--
    企业级智能统一助手指令舱（OfficeBottomChatBar）。
    能力全部复用统一助手 Store 与白名单数据层（零平行接口、无租户零请求）：
      1. 实时态势主动教练条：根据待回复批示、聚焦工位、当前部门或无部门态主动推送一键行动；
      2. 动态情境快捷胶囊：随「园区总览 ↔ 部门 ↔ @点名对象 ↔ 角色权限」实时重组；
      3. 交互式智能填空引导卡（✦）：公文/批示/AI 派单/循证问答可视化选槽拼装，告别半截裸提示词；
      4. 输入实时意图联想 + `@` 按权点名 + `/` 11 项业务指令 + 权限档位/页面上下文/历史会话全甲板。
  -->
  <div
    ref="dockRoot"
    class="office-chatbar"
    :class="{ 'is-panel-open': assistant.visible && !isCompact }"
    @keydown.esc="onEscape"
  >
    <!-- 弹出层 1：`@` 点名同事 / AI 数字员工 / 知识库 -->
    <div v-if="popupMode === 'mention'" class="office-chatbar__popup" role="listbox">
      <div class="office-chatbar__popup-head">
        <span class="office-chatbar__popup-title">{{ cb.mentionTitle }}</span>
        <span class="office-chatbar__popup-hint">{{ cb.mentionHint }}</span>
      </div>
      <div v-if="filteredMentions.length" class="office-chatbar__popup-list">
        <button
          v-for="(item, idx) in filteredMentions"
          :key="`${item.kind}:${item.id}`"
          type="button"
          role="option"
          class="office-chatbar__popup-item"
          :class="{ 'is-active': idx === activeIndex }"
          :aria-selected="idx === activeIndex"
          @mouseenter="activeIndex = idx"
          @click="applyMention(item)"
        >
          <span class="office-chatbar__item-badge" :class="`is-${item.kind}`">
            {{ mentionBadgeText(item.kind) }}
          </span>
          <span class="office-chatbar__item-name">{{ item.name }}</span>
          <span v-if="item.detail" class="office-chatbar__item-detail">{{ item.detail }}</span>
        </button>
      </div>
      <p v-else class="office-chatbar__popup-empty">{{ cb.mentionEmpty }}</p>
    </div>

    <!-- 弹出层 2：`/` 快捷业务指令菜单 -->
    <div v-if="popupMode === 'slash'" class="office-chatbar__popup" role="listbox">
      <div class="office-chatbar__popup-head">
        <span class="office-chatbar__popup-title">{{ cb.slashTitle }}</span>
        <span class="office-chatbar__popup-hint">{{ cb.slashHint }}</span>
      </div>
      <div v-if="filteredActions.length" class="office-chatbar__popup-list">
        <button
          v-for="(act, idx) in filteredActions"
          :key="act.key"
          type="button"
          role="option"
          class="office-chatbar__popup-item"
          :class="{ 'is-active': idx === activeIndex }"
          :aria-selected="idx === activeIndex"
          @mouseenter="activeIndex = idx"
          @click="applySlashAction(act)"
        >
          <span class="office-chatbar__item-badge is-action">/</span>
          <span class="office-chatbar__item-name">{{ actionLabel(act) }}</span>
          <span class="office-chatbar__item-detail">{{ actionPrompt(act) }}</span>
        </button>
      </div>
      <p v-else class="office-chatbar__popup-empty">{{ cb.slashEmpty }}</p>
    </div>

    <!-- 弹出层 3：交互式智能填空引导卡（公文 / 批示 / AI 派单 / 知识循证） -->
    <div v-if="popupMode === 'template' && currentTemplate" class="office-chatbar__popup office-chatbar__template">
      <div class="office-chatbar__popup-head">
        <div class="office-chatbar__tpl-tabs" role="tablist">
          <button
            v-for="tpl in availableTemplates"
            :key="tpl.key"
            type="button"
            role="tab"
            class="office-chatbar__tpl-tab"
            :class="{ 'is-active': tpl.key === activeTemplateKey }"
            :aria-selected="tpl.key === activeTemplateKey"
            @click="openTemplate(tpl.key)"
          >
            {{ tpl.title }}
          </button>
        </div>
        <button
          type="button"
          class="office-chatbar__tpl-close"
          :aria-label="t('common.close')"
          @click="closePopup"
        >
          ×
        </button>
      </div>

      <div class="office-chatbar__tpl-body">
        <div
          v-for="slot in currentTemplate.slots"
          :key="slot.key"
          class="office-chatbar__tpl-row"
        >
          <span class="office-chatbar__tpl-label">{{ slot.label }}</span>
          <div class="office-chatbar__tpl-options">
            <button
              v-for="opt in slot.options"
              :key="opt"
              type="button"
              class="office-chatbar__tpl-opt"
              :class="{ 'is-picked': templateSlotValues[slot.key] === opt }"
              @click="templateSlotValues[slot.key] = opt"
            >
              {{ opt }}
            </button>
          </div>
        </div>

        <div v-if="templateCandidateTargets.length" class="office-chatbar__tpl-row">
          <span class="office-chatbar__tpl-label">{{ cb.targetLabel }}</span>
          <div class="office-chatbar__tpl-options">
            <button
              v-for="cand in templateCandidateTargets"
              :key="`${cand.kind}:${cand.id}`"
              type="button"
              class="office-chatbar__tpl-opt"
              :class="{ 'is-picked': selectedTarget?.id === cand.id }"
              @click="toggleTemplateTarget(cand)"
            >
              @{{ cand.name }}
            </button>
          </div>
        </div>

        <input
          v-model="templateTopic"
          type="text"
          class="office-chatbar__tpl-input"
          :placeholder="currentTemplate.topicPlaceholder"
          @keydown.enter.prevent="submitTemplateNow"
        />

        <div class="office-chatbar__tpl-footer">
          <span class="office-chatbar__tpl-preview">{{ composedPreview }}</span>
          <div class="office-chatbar__tpl-actions">
            <button type="button" class="office-chatbar__panel-btn" @click="fillTemplateToDraft">
              {{ cb.fillToEditBtn }}
            </button>
            <button type="button" class="office-chatbar__send-btn" @click="submitTemplateNow">
              <span>{{ cb.quickSendBtn }}</span>
              <t-icon name="send" size="14px" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 弹出层 4：上滑磨砂玻璃快捷百宝箱抽屉（收纳态势简报、场景引导胶囊与低频会话工具，让主对话条极致清爽） -->
    <div v-if="popupMode === 'drawer'" class="office-chatbar__popup office-chatbar__drawer">
      <div class="office-chatbar__popup-head">
        <span class="office-chatbar__popup-title">{{ cb.toolsDrawerTitle }}</span>
        <button
          type="button"
          class="office-chatbar__tpl-close"
          :aria-label="t('common.close')"
          @click="closePopup"
        >
          ×
        </button>
      </div>

      <div class="office-chatbar__drawer-body">
        <!-- 实时态势主动教练条 -->
        <div class="office-chatbar__briefing" :class="`is-${smartBriefing.tone}`">
          <span class="office-chatbar__briefing-badge">{{ smartBriefing.badge }}</span>
          <span class="office-chatbar__briefing-text">{{ smartBriefing.summary }}</span>
          <button
            type="button"
            class="office-chatbar__briefing-cta"
            @click="triggerBriefingAction"
          >
            <span>{{ smartBriefing.actionLabel }}</span>
            <t-icon name="chevron-right" size="14px" />
          </button>
        </div>

        <!-- 角色与场景自适应快捷引导胶囊 -->
        <div class="office-chatbar__drawer-section">
          <span class="office-chatbar__drawer-label">{{ fmtOfficeUi(cb.sceneQuickTitle, { scene: activeSceneLabel }) }}</span>
          <div class="office-chatbar__quick" role="list">
            <button
              v-for="chip in quickChips"
              :key="chip.key"
              type="button"
              class="office-chatbar__quick-chip"
              :class="{ 'is-highlight': chip.highlight }"
              @click="triggerGuidanceChip(chip)"
            >
              {{ chip.label }}
            </button>
          </div>
        </div>

        <!-- 会话能力与权限配置行 -->
        <div class="office-chatbar__drawer-tools">
          <button
            type="button"
            class="office-chatbar__tool-pill"
            @mousedown.prevent
            @click="toggleSlashPopup"
          >
            <span class="office-chatbar__tool-symbol">/</span>
            <span class="office-chatbar__tool-text">{{ cb.slashMenuBtn }}</span>
          </button>

          <button
            type="button"
            class="office-chatbar__tool-pill"
            @mousedown.prevent
            @click="toggleTemplatePopup"
          >
            <t-icon name="lightbulb" size="14px" />
            <span class="office-chatbar__tool-text">{{ cb.templatePickerBtn }}</span>
          </button>

          <button
            type="button"
            class="office-chatbar__tool-pill"
            @mousedown.prevent
            @click="openCmdk"
          >
            <t-icon name="search" size="14px" />
            <span class="office-chatbar__tool-text">{{ cb.globalSearchBtn }}</span>
          </button>

          <button
            type="button"
            class="office-chatbar__tool-pill"
            @click="openHistory"
          >
            <t-icon name="history" size="14px" />
            <span class="office-chatbar__tool-text">{{ t('assistant.history') }}</span>
          </button>

          <button
            type="button"
            class="office-chatbar__tool-pill"
            @click="reopenOnboardingDialogue"
          >
            <t-icon name="help-circle" size="14px" />
            <span class="office-chatbar__tool-text">{{ cb.onboardingBtn }}</span>
          </button>

          <button
            type="button"
            class="office-chatbar__tool-pill"
            @click="newConversation"
          >
            <t-icon name="chat-add" size="14px" />
            <span class="office-chatbar__tool-text">{{ t('officeShell.chat.newSession') }}</span>
          </button>

          <div class="office-chatbar__picker-wrap">
            <AssistantAccessPicker />
            <AssistantContextMenu />
          </div>
        </div>
      </div>
    </div>

    <!-- 输入实时意图识别提示条（仅在用户打字命中关键词时轻巧浮现） -->
    <button
      v-if="liveIntentHint && popupMode === 'none'"
      type="button"
      class="office-chatbar__intent-hint"
      @click="applyLiveHint(liveIntentHint)"
    >
      <t-icon name="lightbulb" size="14px" />
      <span>{{ liveIntentHint.label }}</span>
    </button>

    <!-- 新账号首次登录轻盈引导对话条（全局遮罩关闭后浮现，不挡 3D 沙盘与主输入） -->
    <div
      v-if="showOnboardingBanner && popupMode === 'none' && !liveIntentHint && !assistant.visible"
      class="office-chatbar__onboarding-banner"
      role="region"
      :aria-label="cb.onboardingAria"
    >
      <span class="office-chatbar__onboarding-badge">{{ onboardingDialogue.badge }}</span>
      <span class="office-chatbar__onboarding-text">{{ onboardingDialogue.bannerText }}</span>
      <div class="office-chatbar__onboarding-actions">
        <button
          type="button"
          class="office-chatbar__onboarding-cta is-primary"
          @click="triggerBannerPrimary"
        >
          {{ onboardingDialogue.bannerPrimaryLabel }}
        </button>
        <button
          type="button"
          class="office-chatbar__onboarding-cta"
          @click="triggerBannerSecondary"
        >
          {{ onboardingDialogue.bannerSecondaryLabel }}
        </button>
        <button
          type="button"
          class="office-chatbar__onboarding-close"
          :aria-label="cb.dismissOnboardingAria"
          @click="dismissOnboardingBanner"
        >
          ×
        </button>
      </div>
    </div>

    <!-- 精简常驻单行磨砂主舱：左百宝箱抽屉/@点名/本地项目 + 中自适应输入 + 右展开/发送 -->
    <div class="office-chatbar__main-row" data-guide="office-chatbar">
      <div class="office-chatbar__tools-left">
        <button
          type="button"
          class="office-chatbar__tool-pill office-chatbar__drawer-trigger"
          :class="{ 'is-active': popupMode === 'drawer' }"
          :title="cb.toolboxTitle"
          @mousedown.prevent
          @click="toggleDrawerPopup"
        >
          <t-icon name="app" size="14px" />
          <span class="office-chatbar__tool-text office-chatbar__hide-xs">{{ cb.toolboxLabel }}</span>
          <span
            v-if="smartBriefing.tone === 'warning'"
            class="office-chatbar__notify-dot"
            aria-hidden="true"
          ></span>
        </button>

        <template v-if="displayedPickedMentions.length">
          <span
            v-for="m in displayedPickedMentions"
            :key="`${m.kind}:${m.id}`"
            class="office-chatbar__target is-picked"
          >
            <span class="office-chatbar__target-dot" :class="`is-${m.kind}`"></span>
            <span>@{{ m.name }}</span>
            <button
              type="button"
              class="office-chatbar__target-clear"
              :aria-label="t('common.close')"
              @click="removePickedMention(m)"
            >
              ×
            </button>
          </span>
        </template>
        <button
          type="button"
          class="office-chatbar__tool-pill"
          :class="{ 'is-active': popupMode === 'mention' }"
          :title="cb.mentionBtnTitle"
          @mousedown.prevent
          @click="toggleMentionPopup"
        >
          <span class="office-chatbar__tool-symbol">@</span>
          <span v-if="!displayedPickedMentions.length" class="office-chatbar__tool-text office-chatbar__hide-xs">{{ cb.mentionBtnLabel }}</span>
        </button>

        <LocalProjectTriggerButton class="office-chatbar__hide-xs" />
      </div>

      <div class="office-chatbar__composer">
        <textarea
          ref="textareaRef"
          v-model="draft"
          class="office-chatbar__textarea"
          rows="1"
          :placeholder="composerPlaceholder"
          :disabled="!assistantEnabled"
          @input="onInput"
          @keydown="onKeydown"
        ></textarea>
      </div>

      <div class="office-chatbar__tools-right">
        <t-tooltip :content="assistant.visible ? cb.panelCollapseTip : cb.panelExpandTip" placement="top">
          <button
            type="button"
            class="office-chatbar__panel-btn office-chatbar__hide-xs"
            :class="{ 'is-open': assistant.visible }"
            data-guide="assistant-entry"
            @click="assistant.toggle()"
          >
            <t-icon name="chat" size="14px" />
            <span>{{ assistant.visible ? cb.panelCollapseLabel : cb.panelExpandLabel }}</span>
          </button>
        </t-tooltip>

        <button
          type="button"
          class="office-chatbar__send-btn"
          :disabled="!assistantEnabled || !draft.trim() || submitting"
          @click="submit"
        >
          <span>{{ t('officeShell.chat.send') }}</span>
          <t-icon name="send" size="14px" />
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { fmtOfficeUi, getOfficeUiCopy } from '@/i18n/officeUiCopy'

import { listKnowledgeBases } from '@/api/knowledge-base'
import LocalProjectTriggerButton from '@/components/LocalProjectTriggerButton.vue'
import AssistantAccessPicker from '@/components/assistant/AssistantAccessPicker.vue'
import AssistantContextMenu from '@/components/assistant/AssistantContextMenu.vue'
import { useAssistantStore } from '@/stores/assistant'
import { useAuthStore } from '@/stores/auth'
import { useCommandPaletteStore } from '@/stores/commandPalette'
import { useLocalProjectStore } from '@/stores/localProject'
import { useOfficeCollaborationStore } from '@/stores/officeCollaboration'
import { isSensitiveCredentialProjectPath } from '@/utils/localProjectFs'
import {
  canSeeAISeat,
  canSeeColleague,
  filterMentionsByQuery,
  hasMentionTokenInText,
  matchTrailingMentionQuery,
  replaceTrailingMentionQuery,
  resolveActiveLocalFileMentions,
  selectAllowedMentions,
  visibleBusinessActions,
  type BusinessAction,
  type MentionCandidate,
  type MentionKind,
} from '@/utils/assistantMentions'
import {
  buildContextualQuickActions,
  buildNewAccountOnboardingDialogue,
  buildSmartBriefing,
  composeGuidedPrompt,
  matchLiveDraftIntent,
  OFFICE_NAVIGATE_EVENT,
  OFFICE_OPEN_SELF_AVATAR_EVENT,
  visiblePromptTemplates,
  type GuidanceIdentity,
  type LiveDraftHint,
  type OfficeGuidanceInput,
  type QuickGuidanceChip,
  type SmartTemplateKey,
} from '@/utils/assistantSmartGuidance'
import {
  currentGuideOwner,
  NEW_ACCOUNT_DIALOGUE_KEY_PREFIX,
  onGuideOwnerChange,
  openOnboardingDialogue,
} from '@/config/contextualGuides'

const { t, te, locale } = useI18n()
const cb = computed(() => getOfficeUiCopy(locale.value).chatBar)
const assistant = useAssistantStore()
const authStore = useAuthStore()
const officeStore = useOfficeCollaborationStore()
const commandPalette = useCommandPaletteStore()
const localProjectStore = useLocalProjectStore()

const dockRoot = ref<HTMLElement | null>(null)
const textareaRef = ref<HTMLTextAreaElement | null>(null)
const draft = ref('')
const submitting = ref(false)

const popupMode = ref<'none' | 'drawer' | 'mention' | 'slash' | 'template'>('none')
const popupFilter = ref('')
const activeIndex = ref(0)
const selectedTarget = ref<MentionCandidate | null>(null)
const targetFromDraft = ref(false)
const selectedLocalFiles = ref<MentionCandidate[]>([])
const kbCandidates = ref<MentionCandidate[]>([])
let kbLoadedForTenant = 0

const displayedPickedMentions = computed<MentionCandidate[]>(() => {
  const list: MentionCandidate[] = []
  if (selectedTarget.value) list.push(selectedTarget.value)
  for (const lf of selectedLocalFiles.value) {
    list.push(lf)
  }
  return list
})

function toggleTemplateTarget(cand: MentionCandidate) {
  if (selectedTarget.value?.id === cand.id) {
    selectedTarget.value = null
    targetFromDraft.value = false
  } else {
    selectedTarget.value = cand
    targetFromDraft.value = false
  }
}

function escapeRegExpInline(raw: string): string {
  return raw.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

function removePickedMention(item: MentionCandidate) {
  if (item.kind === 'local_file') {
    selectedLocalFiles.value = selectedLocalFiles.value.filter((f) => f.id !== item.id)
  } else if (selectedTarget.value?.id === item.id) {
    selectedTarget.value = null
    targetFromDraft.value = false
  }
  if (item.name && draft.value) {
    const tokenRe = new RegExp(`(^|\\s)@${escapeRegExpInline(item.name)}(?=\\s|$)`, 'g')
    draft.value = draft.value.replace(tokenRe, '$1').replace(/^\s+/, '')
    void nextTick(() => resizeTextarea())
  }
}

const activeTemplateKey = ref<SmartTemplateKey>('docs.submit')
const templateTopic = ref('')
const templateSlotValues = reactive<Record<string, string>>({})

const assistantEnabled = computed(() => true)

const COMPACT_MEDIA = '(max-width: 767px)'
const isCompact = ref(
  typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia(COMPACT_MEDIA).matches
    : false,
)
let compactMediaList: MediaQueryList | null = null
function onCompactMediaChange(ev: MediaQueryListEvent) {
  isCompact.value = ev.matches
}

const composerPlaceholder = computed(() => t('officeShell.chat.placeholder'))

const guidanceIdentity = computed<GuidanceIdentity>(() => ({
  isCompanyAdmin: authStore.isCompanyAdmin,
  isDepartmentAdmin: authStore.isDepartmentAdmin,
  isAdmin: authStore.hasRole('admin'),
}))

const availableTemplates = computed(() => visiblePromptTemplates(guidanceIdentity.value, locale.value))

const currentTemplate = computed(
  () =>
    availableTemplates.value.find((tpl) => tpl.key === activeTemplateKey.value) ??
    availableTemplates.value[0] ??
    null,
)

function syncDefaultTemplateSlots(key: SmartTemplateKey) {
  const tpl = availableTemplates.value.find((item) => item.key === key)
  if (!tpl) return
  for (const slot of tpl.slots) {
    templateSlotValues[slot.key] = slot.defaultValue
  }
}

watch(
  availableTemplates,
  (list) => {
    if (list.length && !list.some((item) => item.key === activeTemplateKey.value)) {
      activeTemplateKey.value = list[0]!.key
    }
    if (currentTemplate.value) syncDefaultTemplateSlots(currentTemplate.value.key)
  },
  { immediate: true },
)

const guidanceInput = computed<OfficeGuidanceInput>(() => {
  const ctx = assistant.pageContext
  const focusedUserId = ctx?.officeSeatUserId || ''
  const focusedRaw = focusedUserId
    ? officeStore.items.find((m) => m.user_id === focusedUserId)
    : undefined
  const pendingMembers = officeStore.items
    .filter((m) => (m.seat_kind ?? 'human') === 'human' && (m.pending_directive_count ?? 0) > 0)
    .map((m) => ({ userName: m.user_name, count: m.pending_directive_count ?? 0 }))
  const aiSeatCount = officeStore.items.filter((m) => (m.seat_kind ?? 'human') !== 'human').length
  const isUnassigned = officeStore.scope === 'unassigned' || !(authStore.effectiveTenantId ?? 0)

  return {
    identity: guidanceIdentity.value,
    isUnassigned,
    campusView: ctx?.officeCampusView === 'department' ? 'department' : 'overview',
    deptName: ctx?.officeDeptName || '',
    totalMembers: officeStore.totalMembers,
    workingMembers: officeStore.workingMembers,
    focusedSeat: focusedRaw
      ? {
          userId: focusedRaw.user_id,
          userName: focusedRaw.user_name,
          deptName: focusedRaw.dept_name,
          seatKind: focusedRaw.seat_kind,
          pendingDirectiveCount: focusedRaw.pending_directive_count,
          status: focusedRaw.status,
        }
      : ctx?.officeSeatName
        ? {
            userId: focusedUserId,
            userName: ctx.officeSeatName,
            seatKind: ctx.officeSeatKind,
          }
        : null,
    selectedMention: selectedTarget.value,
    pendingMembers,
    aiSeatCount,
  }
})

const smartBriefing = computed(() => buildSmartBriefing(guidanceInput.value, locale.value))
const quickChips = computed(() => buildContextualQuickActions(guidanceInput.value, locale.value))
const liveIntentHint = computed(() => matchLiveDraftIntent(draft.value, guidanceIdentity.value, locale.value))

function onboardingDoneKey(): string {
  const uid = authStore.user?.id || 'anon'
  return `${NEW_ACCOUNT_DIALOGUE_KEY_PREFIX}:${uid}`
}

function isOnboardingDialogueDone(): boolean {
  try {
    return typeof localStorage !== 'undefined' && localStorage.getItem(onboardingDoneKey()) === '1'
  } catch {
    return true
  }
}

const onboardingBannerDismissed = ref(isOnboardingDialogueDone())
const spotlightLockHolder = ref<string | null>(currentGuideOwner())
const unsubscribeGuideOwner = onGuideOwnerChange((holder) => {
  spotlightLockHolder.value = holder
})

const onboardingDialogue = computed(() =>
  buildNewAccountOnboardingDialogue({
    userName: authStore.user?.username || authStore.user?.email || '',
    deptName: guidanceInput.value.deptName || authStore.tenant?.name || '',
    isUnassigned: guidanceInput.value.isUnassigned,
    identity: guidanceIdentity.value,
    locale: locale.value,
  }),
)

const showOnboardingBanner = computed(
  () => !onboardingBannerDismissed.value && spotlightLockHolder.value === null,
)

function dismissOnboardingBanner() {
  onboardingBannerDismissed.value = true
  try {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(onboardingDoneKey(), '1')
    }
  } catch {
    // ignore storage errors
  }
}

function triggerBannerPrimary() {
  dismissOnboardingBanner()
  openOnboardingDialogue()
}

function triggerBannerSecondary() {
  const dlg = onboardingDialogue.value
  dismissOnboardingBanner()
  if (dlg.bannerSecondaryKind === 'avatar') {
    window.dispatchEvent(new CustomEvent(OFFICE_OPEN_SELF_AVATAR_EVENT))
    return
  }
  if (dlg.bannerSecondaryKind === 'navigate' && dlg.bannerSecondaryTarget) {
    window.dispatchEvent(
      new CustomEvent(OFFICE_NAVIGATE_EVENT, { detail: { path: dlg.bannerSecondaryTarget } }),
    )
    return
  }
  openOnboardingDialogue()
}

function reopenOnboardingDialogue() {
  closePopup()
  openOnboardingDialogue()
}

/** 当前场景胶囊文案：优先展示正在聚焦的工位或部门名。 */
const activeSceneLabel = computed(() => {
  const ctx = assistant.pageContext
  if (ctx?.officeSeatName) {
    return fmtOfficeUi(cb.value.focusPrefix, { name: ctx.officeSeatName })
  }
  if (ctx?.officeCampusView === 'department' && ctx?.officeDeptName) {
    return fmtOfficeUi(cb.value.zonePrefix, { name: ctx.officeDeptName })
  }
  return t('assistant.welcomeTitle')
})

/** 按当前真实身份过滤可见的业务指令。 */
const permittedActions = computed<BusinessAction[]>(() =>
  visibleBusinessActions({
    isCompanyAdmin: authStore.isCompanyAdmin,
    isDepartmentAdmin: authStore.isDepartmentAdmin,
    hasRole: (role) => authStore.hasRole(role),
  }, locale.value),
)

function actionLabel(act: BusinessAction): string {
  return te(act.labelKey) ? t(act.labelKey) : act.fallbackLabel
}

function actionPrompt(act: BusinessAction): string {
  return te(act.promptKey) ? t(act.promptKey) : act.fallbackPrompt
}

/** 构造按权过滤的 `@` 提及候选（AI 数字员工优先，其次本部门/全公司同僚，再次可见知识库）。 */
const allMentions = computed<MentionCandidate[]>(() => {
  const callerTenantId = authStore.effectiveTenantId ?? 0
  const identity = {
    isCompanyAdmin: authStore.isCompanyAdmin,
    isDepartmentAdmin: authStore.isDepartmentAdmin,
    callerTenantId,
    officeScope: officeStore.scope,
  }
  const raw: MentionCandidate[] = []
  for (const item of officeStore.items) {
    const isAI = (item.seat_kind ?? 'human') !== 'human'
    if (isAI) {
      raw.push({
        id: item.user_id,
        name: item.user_name,
        kind: 'ai_seat',
        detail: `${item.dept_name || cb.value.aiWorkerFallback} · ${item.screen_badge || cb.value.sharedSeatFallback}`,
        allowed: canSeeAISeat(identity, item.dept_tenant_id),
      })
    } else if (item.user_id !== authStore.user?.id) {
      raw.push({
        id: item.user_id,
        name: item.user_name,
        kind: 'colleague',
        detail: item.job_title || item.dept_name || cb.value.colleagueFallback,
        allowed: canSeeColleague(identity, item.dept_tenant_id),
      })
    }
  }
  const localFileMentions: MentionCandidate[] = localProjectStore.hasProject
    ? localProjectStore.entries
        .filter((e) => e.kind === 'file' && !isSensitiveCredentialProjectPath(e.path))
        .map((e) => ({
          id: e.path,
          name: e.path,
          kind: 'local_file' as const,
          detail: fmtOfficeUi(cb.value.localProjectDetail, { name: localProjectStore.projectName }),
          allowed: true,
        }))
    : []
  return selectAllowedMentions([...raw, ...localFileMentions, ...kbCandidates.value])
})

const filteredMentions = computed(() =>
  filterMentionsByQuery(allMentions.value, popupFilter.value).slice(0, 8),
)

const templateCandidateTargets = computed<MentionCandidate[]>(() => {
  const key = activeTemplateKey.value
  if (key === 'office.directive') {
    return allMentions.value.filter((m) => m.kind === 'colleague').slice(0, 5)
  }
  if (key === 'ai.delegate') {
    return allMentions.value.filter((m) => m.kind === 'ai_seat').slice(0, 4)
  }
  if (key === 'kb.ask') {
    return allMentions.value.filter((m) => m.kind === 'knowledgeBase').slice(0, 4)
  }
  return []
})

const composedPreview = computed(() =>
  composeGuidedPrompt(
    activeTemplateKey.value,
    templateSlotValues,
    templateTopic.value,
    selectedTarget.value?.name,
    locale.value,
  ),
)

const filteredActions = computed(() => {
  const q = popupFilter.value.trim().toLowerCase()
  if (!q) return permittedActions.value
  return permittedActions.value.filter((act) => {
    const hay = `${actionLabel(act)} ${actionPrompt(act)}`.toLowerCase()
    return hay.includes(q)
  })
})

function mentionBadgeText(kind: MentionKind): string {
  if (kind === 'ai_seat') return 'AI'
  if (kind === 'knowledgeBase') return cb.value.badgeKb
  if (kind === 'local_file') return cb.value.badgeFile
  return cb.value.badgePerson
}

/** 按需懒加载一次当前租户可见知识库（严格遵守无租户/unassigned 零请求红线）。 */
async function ensureKnowledgeBasesLoaded() {
  const tenant = authStore.effectiveTenantId ?? 0
  if (!tenant || officeStore.scope === 'unassigned') return
  if (kbLoadedForTenant === tenant) return
  kbLoadedForTenant = tenant
  try {
    const res = (await listKnowledgeBases()) as {
      data?: Array<{
        id?: string
        name?: string
        description?: string
        status?: string
        is_archived?: boolean
        archived_at?: string | null
        kb_level?: string
        scope?: string
      }>
    }
    const seenNames = new Set<string>()
    kbCandidates.value = (res?.data ?? [])
      .filter((kb) => {
        if (!kb.id || !kb.name) return false
        const name = String(kb.name).trim()
        if (!name || kb.is_archived || kb.archived_at || kb.status === 'archived') return false
        if (name.includes('已归档')) return false
        if (seenNames.has(name)) return false
        seenNames.add(name)
        return true
      })
      .slice(0, 8)
      .map((kb) => {
        const level = kb.kb_level || kb.scope || ''
        const detail =
          level === 'company'
            ? cb.value.kbCompanyShared
            : level === 'department'
              ? cb.value.kbDeptShared
              : level === 'personal'
                ? cb.value.kbPersonal
                : cb.value.kbVisible
        return {
          id: String(kb.id),
          name: String(kb.name).trim(),
          kind: 'knowledgeBase' as const,
          detail,
          allowed: true,
        }
      })
  } catch {
    kbCandidates.value = []
  }
}

function resizeTextarea() {
  const el = textareaRef.value
  if (!el) return
  el.style.height = 'auto'
  const clamped = Math.min(el.scrollHeight, 92)
  el.style.height = `${clamped}px`
  el.style.overflowY = el.scrollHeight > 92 ? 'auto' : 'hidden'
}

function closePopup() {
  popupMode.value = 'none'
  popupFilter.value = ''
  activeIndex.value = 0
}

function onEscape() {
  if (popupMode.value !== 'none') closePopup()
}

function openTemplate(key: SmartTemplateKey, seedTopic = '') {
  void ensureKnowledgeBasesLoaded()
  const allowed = availableTemplates.value.some((tpl) => tpl.key === key)
  activeTemplateKey.value = allowed ? key : (availableTemplates.value[0]?.key ?? 'docs.submit')
  syncDefaultTemplateSlots(activeTemplateKey.value)
  templateTopic.value = seedTopic
  popupMode.value = 'template'
}

function toggleDrawerPopup() {
  if (popupMode.value === 'drawer') {
    closePopup()
    return
  }
  popupMode.value = 'drawer'
}

function toggleTemplatePopup() {
  if (popupMode.value === 'template') {
    closePopup()
    return
  }
  openTemplate(activeTemplateKey.value, draft.value.trim())
}

function toggleMentionPopup() {
  if (popupMode.value === 'mention') {
    closePopup()
    return
  }
  void ensureKnowledgeBasesLoaded()
  popupMode.value = 'mention'
  popupFilter.value = ''
  activeIndex.value = 0
  textareaRef.value?.focus()
}

function toggleSlashPopup() {
  if (popupMode.value === 'slash') {
    closePopup()
    return
  }
  popupMode.value = 'slash'
  popupFilter.value = ''
  activeIndex.value = 0
  textareaRef.value?.focus()
}

function syncPickedMentionsWithDraft(val: string) {
  if (selectedLocalFiles.value.length > 0) {
    selectedLocalFiles.value = selectedLocalFiles.value.filter(
      (f) => hasMentionTokenInText(val, f.name) || hasMentionTokenInText(val, f.id),
    )
  }
  if (selectedTarget.value && targetFromDraft.value && !hasMentionTokenInText(val, selectedTarget.value.name)) {
    selectedTarget.value = null
    targetFromDraft.value = false
  }
}

function onInput() {
  resizeTextarea()
  const val = draft.value
  syncPickedMentionsWithDraft(val)
  const atQuery = matchTrailingMentionQuery(val)
  if (atQuery !== null) {
    void ensureKnowledgeBasesLoaded()
    popupMode.value = 'mention'
    popupFilter.value = atQuery
    activeIndex.value = 0
    return
  }
  const slashMatch = val.match(/^\/([^\s]*)$/)
  if (slashMatch) {
    popupMode.value = 'slash'
    popupFilter.value = slashMatch[1] ?? ''
    activeIndex.value = 0
    return
  }
  if (popupMode.value === 'mention' || popupMode.value === 'slash') {
    closePopup()
  }
}

function applyMention(item: MentionCandidate) {
  draft.value = replaceTrailingMentionQuery(draft.value, item.name)
  if (item.kind === 'local_file') {
    if (!selectedLocalFiles.value.some((f) => f.id === item.id)) {
      selectedLocalFiles.value = [...selectedLocalFiles.value, item]
    }
  } else {
    selectedTarget.value = item
    targetFromDraft.value = true
  }
  closePopup()
  void nextTick(() => {
    resizeTextarea()
    textareaRef.value?.focus()
  })
}

function applySlashAction(act: BusinessAction) {
  closePopup()
  if (act.key === 'docs.submit') {
    openTemplate('docs.submit')
    return
  }
  if (act.key === 'office.directive' && guidanceIdentity.value.isAdmin) {
    openTemplate('office.directive')
    return
  }
  const prompt = actionPrompt(act)
  if (prompt.endsWith('：') || prompt.endsWith(':')) {
    draft.value = prompt
    void nextTick(() => {
      resizeTextarea()
      textareaRef.value?.focus()
    })
    return
  }
  submitPrompt(prompt)
}

function triggerBriefingAction() {
  const brief = smartBriefing.value
  closePopup()
  if (brief.templateKey) {
    openTemplate(brief.templateKey)
    return
  }
  submitPrompt(brief.actionPrompt)
}

function triggerGuidanceChip(chip: QuickGuidanceChip) {
  closePopup()
  if (chip.templateKey) {
    openTemplate(chip.templateKey)
    return
  }
  submitPrompt(chip.prompt)
}

function applyLiveHint(hint: LiveDraftHint) {
  if (hint.templateKey) {
    openTemplate(hint.templateKey, draft.value.trim())
    draft.value = ''
    void nextTick(() => resizeTextarea())
  } else if (hint.openMention) {
    toggleMentionPopup()
  }
}

function fillTemplateToDraft() {
  draft.value = composedPreview.value
  closePopup()
  void nextTick(() => {
    resizeTextarea()
    textareaRef.value?.focus()
  })
}

function submitTemplateNow() {
  const text = composedPreview.value
  closePopup()
  templateTopic.value = ''
  submitPrompt(text)
}

function onKeydown(ev: KeyboardEvent) {
  if (popupMode.value === 'mention' || popupMode.value === 'slash') {
    const listLen =
      popupMode.value === 'mention' ? filteredMentions.value.length : filteredActions.value.length
    if (ev.key === 'ArrowDown' && listLen > 0) {
      ev.preventDefault()
      activeIndex.value = (activeIndex.value + 1) % listLen
      return
    }
    if (ev.key === 'ArrowUp' && listLen > 0) {
      ev.preventDefault()
      activeIndex.value = (activeIndex.value - 1 + listLen) % listLen
      return
    }
    if (ev.key === 'Enter' && !ev.shiftKey && listLen > 0) {
      ev.preventDefault()
      if (popupMode.value === 'mention') {
        const picked = filteredMentions.value[activeIndex.value]
        if (picked) applyMention(picked)
      } else {
        const picked = filteredActions.value[activeIndex.value]
        if (picked) applySlashAction(picked)
      }
      return
    }
    if (ev.key === 'Escape') {
      ev.preventDefault()
      closePopup()
      return
    }
  }

  if (ev.key === 'Enter' && !ev.shiftKey && !ev.isComposing) {
    ev.preventDefault()
    void submit()
  }
}

async function submitPrompt(rawQuery: string) {
  const text = rawQuery.trim()
  if (!text || submitting.value) return
  submitting.value = true
  try {
    const rawTarget = selectedTarget.value
    // 若非文件类对象最初来自输入框 `@` 选取，则仅在消息文本仍包含该 `@对象` 时生效；模板选取的对象照常前置。
    const target =
      rawTarget && (!targetFromDraft.value || hasMentionTokenInText(text, rawTarget.name))
        ? rawTarget
        : null
    const prefix =
      target && !hasMentionTokenInText(text, target.name)
        ? `@${target.name} `
        : ''
    let localContextBlock = ''
    if (localProjectStore.hasProject) {
      const activeFiles = resolveActiveLocalFileMentions(
        text,
        selectedLocalFiles.value,
        allMentions.value,
      )
      const blocks: string[] = []
      for (const fileItem of activeFiles) {
        const snippet = await localProjectStore.readBoundedMentionSnippet(fileItem.id)
        if (snippet) {
          const header = fmtOfficeUi(cb.value.localSnippetHeader, {
            project: localProjectStore.projectName,
            file: fileItem.id,
          })
          blocks.push(`${header}\n\`\`\`\n${snippet}\n\`\`\``)
        }
      }
      if (blocks.length > 0) {
        localContextBlock = `\n\n${blocks.join('\n\n')}`
      }
    }
    const knowledgeBaseIds = target?.kind === 'knowledgeBase' && target.id ? [target.id] : undefined
    const focus =
      target?.kind === 'knowledgeBase' && target.id
        ? { knowledgeBaseId: target.id, knowledgeBaseName: target.name }
        : target && (target.kind === 'colleague' || target.kind === 'ai_seat') && target.id
          ? {
              officeSeatUserId: target.id,
              officeSeatName: target.name,
              officeSeatKind: (target.kind === 'ai_seat' ? 'ai_agent' : 'human') as 'ai_agent' | 'human',
            }
          : undefined
    assistant.open({ query: `${prefix}${text}${localContextBlock}`, knowledgeBaseIds, focus })
    draft.value = ''
    selectedTarget.value = null
    targetFromDraft.value = false
    selectedLocalFiles.value = []
    closePopup()
    void nextTick(() => resizeTextarea())
  } finally {
    submitting.value = false
  }
}

async function submit() {
  submitPrompt(draft.value)
}

function newConversation() {
  closePopup()
  assistant.startNewConversation()
  assistant.open()
}

function openHistory() {
  closePopup()
  assistant.openHistory()
}

function openCmdk() {
  closePopup()
  commandPalette.openPalette('')
}

function handleOutsideClick(ev: MouseEvent) {
  if (popupMode.value === 'none') return
  const root = dockRoot.value
  if (root && !root.contains(ev.target as Node)) {
    closePopup()
  }
}

watch(
  () => [authStore.user?.id, authStore.effectiveTenantId] as const,
  () => {
    kbLoadedForTenant = 0
    kbCandidates.value = []
    selectedTarget.value = null
    onboardingBannerDismissed.value = isOnboardingDialogueDone()
  },
)

onMounted(() => {
  document.addEventListener('pointerdown', handleOutsideClick)
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    compactMediaList = window.matchMedia(COMPACT_MEDIA)
    compactMediaList.addEventListener('change', onCompactMediaChange)
  }
})

onBeforeUnmount(() => {
  unsubscribeGuideOwner()
  document.removeEventListener('pointerdown', handleOutsideClick)
  if (compactMediaList) {
    compactMediaList.removeEventListener('change', onCompactMediaChange)
    compactMediaList = null
  }
})
</script>

<style scoped>
/* 模拟经营游戏双层包边指挥舱（平时单行 ~52px 绝不遮挡 3D 沙盘；内嵌羊皮输入槽 + 立体键帽按钮） */
.office-chatbar {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 7px 11px;
  border: 2px solid #c9ae8c;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(
    180deg,
    rgba(255, 253, 248, 0.96) 0%,
    rgba(246, 235, 219, 0.95) 100%
  );
  backdrop-filter: blur(22px) saturate(1.45);
  -webkit-backdrop-filter: blur(22px) saturate(1.45);
  box-shadow:
    inset 0 2px 0 rgba(255, 255, 255, 0.96),
    inset 0 -2px 0 rgba(210, 184, 150, 0.5),
    0 4px 0 #b3946e,
    0 16px 32px rgba(46, 30, 14, 0.2);
  z-index: var(--office-z-assistant, 30);
}

:root[theme-mode="dark"] .office-chatbar {
  border-color: rgba(255, 255, 255, 0.14);
  background: rgba(30, 32, 36, 0.92);
  box-shadow: 0 14px 32px rgba(0, 0, 0, 0.44);
}

.office-chatbar__main-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-chatbar__main-row .office-chatbar__composer {
  flex: 1 1 auto;
  min-width: 0;
  padding: 2px 12px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(188, 158, 122, 0.52);
  background: rgba(237, 224, 206, 0.6);
  box-shadow:
    inset 0 2px 4px rgba(86, 58, 32, 0.11),
    0 1px 0 rgba(255, 255, 255, 0.88);
}

:root[theme-mode="dark"] .office-chatbar__main-row .office-chatbar__composer {
  border-color: var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
}

.office-chatbar__notify-dot {
  width: 7px;
  height: 7px;
  border-radius: var(--app-radius-pill);
  background: var(--td-warning-color);
  box-shadow: 0 0 0 2px rgba(255, 255, 255, 0.9);
}

.office-chatbar__popup.office-chatbar__drawer {
  max-height: 360px;
  background: color-mix(in srgb, var(--td-bg-color-container) 80%, rgba(255, 251, 245, 0.78));
  backdrop-filter: blur(28px) saturate(1.55);
  -webkit-backdrop-filter: blur(28px) saturate(1.55);
  border: 1.5px solid rgba(255, 255, 255, 0.78);
}

.office-chatbar__drawer-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  overflow-y: auto;
}

.office-chatbar__drawer-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.office-chatbar__drawer-label {
  font-size: var(--app-text-2xs);
  font-weight: 600;
  color: var(--td-text-color-placeholder);
}

.office-chatbar__drawer-tools {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding-top: 8px;
  border-top: 1px dashed var(--td-component-stroke);
}

/* 实时态势主动教练条 */
.office-chatbar__briefing {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 4px var(--app-space-2);
  border-radius: var(--app-radius-md);
  background: color-mix(in srgb, var(--td-brand-color) 6%, var(--td-bg-color-secondarycontainer));
  font-size: var(--app-text-xs);
}

.office-chatbar__briefing.is-warning {
  background: color-mix(in srgb, var(--td-warning-color) 11%, var(--td-bg-color-secondarycontainer));
}

.office-chatbar__briefing.is-ai {
  background: color-mix(in srgb, var(--app-accent-blue) 10%, var(--td-bg-color-secondarycontainer));
}

.office-chatbar__briefing-badge {
  flex: 0 0 auto;
  padding: 1px 7px;
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, var(--td-brand-color) 14%, var(--td-bg-color-container));
  color: var(--td-brand-color);
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-chatbar__briefing.is-warning .office-chatbar__briefing-badge {
  background: color-mix(in srgb, var(--td-warning-color) 18%, var(--td-bg-color-container));
  color: var(--td-warning-color);
}

.office-chatbar__briefing-text {
  flex: 1 1 auto;
  min-width: 0;
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-chatbar__briefing-cta {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px 8px;
  border: 0;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  color: var(--td-brand-color);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  cursor: pointer;
}

.office-chatbar__briefing-cta:hover {
  background: color-mix(in srgb, var(--td-brand-color) 12%, var(--td-bg-color-container));
}

/* 顶部情境与快捷动作胶囊行 */
.office-chatbar__chips {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
  padding-right: var(--app-space-3);
  overflow-x: auto;
  scrollbar-width: none;
  mask-image: linear-gradient(90deg, #000 calc(100% - 18px), transparent 100%);
  -webkit-mask-image: linear-gradient(90deg, #000 calc(100% - 18px), transparent 100%);
}

.office-chatbar__chips::-webkit-scrollbar {
  display: none;
}

.office-chatbar__target {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, var(--td-brand-color) 10%, var(--td-bg-color-secondarycontainer));
  color: var(--td-brand-color);
  font-size: var(--app-text-xs);
  font-weight: 600;
  white-space: nowrap;
}

.office-chatbar__target.is-picked {
  background: color-mix(in srgb, var(--app-accent-blue) 14%, var(--td-bg-color-secondarycontainer));
  color: var(--td-brand-color);
}

.office-chatbar__target-dot {
  width: 6px;
  height: 6px;
  border-radius: var(--app-radius-pill);
  background: currentColor;
}

.office-chatbar__target-clear {
  border: 0;
  padding: 0 2px;
  background: transparent;
  color: inherit;
  font-size: var(--app-text-sm);
  line-height: 1;
  cursor: pointer;
}

.office-chatbar__quick {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.office-chatbar__quick-chip {
  flex: 0 0 auto;
  padding: 2px 10px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  white-space: nowrap;
  cursor: pointer;
}

.office-chatbar__quick-chip.is-highlight,
.office-chatbar__quick-chip:hover {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
  background: color-mix(in srgb, var(--td-brand-color) 6%, var(--td-bg-color-container));
}

.office-chatbar__intent-hint {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px var(--app-space-2);
  border: 1px dashed color-mix(in srgb, var(--td-brand-color) 40%, var(--td-component-stroke));
  border-radius: var(--app-radius-md);
  background: color-mix(in srgb, var(--td-brand-color) 6%, var(--td-bg-color-container));
  color: var(--td-brand-color);
  font-family: inherit;
  font-size: var(--app-text-xs);
  text-align: left;
  cursor: pointer;
}

/* 输入框主体 */
.office-chatbar__composer {
  display: flex;
  align-items: center;
  padding: 2px var(--app-space-1);
}

.office-chatbar__textarea {
  width: 100%;
  min-height: 26px;
  max-height: 92px;
  padding: 2px 0;
  border: 0;
  outline: none;
  resize: none;
  overflow-y: hidden;
  background: transparent;
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-base);
  line-height: 1.5;
}

.office-chatbar__textarea::placeholder {
  color: var(--td-text-color-placeholder);
}

/* 底部工具甲板 */
.office-chatbar__deck {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  min-width: 0;
  gap: var(--app-space-2);
  padding-top: 4px;
  border-top: 1px solid var(--td-component-stroke);
}

/* 当右侧 AssistantPanel 已展开时（自带完整输入框），底栏自动收敛为精简情境与快捷引导胶囊条，
   避免双输入框并存并在 1280px 窄主画布下与左下镜头栏、右下控制台按钮发生拥挤重叠。 */
.office-chatbar.is-panel-open {
  flex-direction: row;
  align-items: center;
  gap: var(--app-space-2);
  padding: 6px var(--app-space-3);
}

.office-chatbar.is-panel-open > .office-chatbar__briefing,
.office-chatbar.is-panel-open > .office-chatbar__intent-hint,
.office-chatbar.is-panel-open > .office-chatbar__main-row .office-chatbar__composer,
.office-chatbar.is-panel-open > .office-chatbar__main-row .office-chatbar__picker-wrap,
.office-chatbar.is-panel-open > .office-chatbar__main-row .office-chatbar__divider,
.office-chatbar.is-panel-open > .office-chatbar__main-row .office-chatbar__send-btn,
.office-chatbar.is-panel-open > .office-chatbar__main-row .office-chatbar__icon-btn {
  display: none;
}

.office-chatbar.is-panel-open .office-chatbar__chips {
  flex: 1 1 auto;
}

.office-chatbar.is-panel-open .office-chatbar__deck {
  flex: 0 0 auto;
  padding-top: 0;
  border-top: 0;
}

.office-chatbar__tools-left,
.office-chatbar__tools-right {
  display: flex;
  align-items: center;
  gap: 6px;
}

.office-chatbar__picker-wrap {
  display: inline-flex;
  align-items: center;
  gap: 2px;
}

.office-chatbar__divider {
  width: 1px;
  height: 16px;
  background: var(--td-component-stroke);
}

.office-chatbar__tool-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 30px;
  padding: 0 10px;
  border: 1.5px solid #cfb492;
  border-radius: var(--app-radius-pill);
  outline: none;
  background: linear-gradient(180deg, #ffffff 0%, #f8efe2 100%);
  box-shadow:
    inset 0 1.5px 0 #ffffff,
    0 2.5px 0 #b89a74;
  color: #3a2a1b;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

:root[theme-mode="dark"] .office-chatbar__tool-pill {
  border-color: var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
  color: var(--td-text-color-primary);
}

.office-chatbar__tool-pill:hover {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
  transform: translateY(-1px);
}

.office-chatbar__tool-pill.is-active {
  border-color: #1d4ed8;
  color: #ffffff;
  background: linear-gradient(180deg, #4f86f7 0%, var(--td-brand-color) 100%);
  box-shadow: 0 2px 0 #1e3a8a;
}

.office-chatbar__tool-symbol {
  font-weight: 700;
  font-size: var(--app-text-sm);
}

.office-chatbar__icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: var(--app-radius-md);
  background: transparent;
  color: var(--td-text-color-secondary);
  cursor: pointer;
}

.office-chatbar__icon-btn:hover {
  background: var(--td-bg-color-container-hover);
  color: var(--td-text-color-primary);
}

.office-chatbar__panel-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 11px;
  border: 1.5px solid #cfb492;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #ffffff 0%, #f8efe2 100%);
  box-shadow:
    inset 0 1.5px 0 #ffffff,
    0 2.5px 0 #b89a74;
  color: #3a2a1b;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

:root[theme-mode="dark"] .office-chatbar__panel-btn {
  border-color: var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
  color: var(--td-text-color-primary);
}

.office-chatbar__panel-btn:hover,
.office-chatbar__panel-btn.is-open {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
  transform: translateY(-1px);
}

.office-chatbar__send-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 32px;
  padding: 0 15px;
  border: 1.5px solid #1d4ed8;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #528bfa 0%, #2563eb 100%);
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.48),
    0 3px 0 #1e3a8a,
    0 6px 12px rgba(37, 99, 235, 0.24);
  color: var(--td-text-color-anti);
  font-family: inherit;
  font-size: var(--app-text-sm);
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, background-color var(--app-motion-fast) ease;
}

.office-chatbar__send-btn:hover:not(:disabled) {
  background: var(--td-brand-color-active);
}

.office-chatbar__send-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

/* 上方悬浮 `@` / `/` / `智能模板` 选择卡片 */
.office-chatbar__popup {
  position: absolute;
  left: 0;
  right: 0;
  bottom: calc(100% + 10px);
  max-height: 280px;
  display: flex;
  flex-direction: column;
  border: 1.5px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-xl);
  background: var(--app-clay-shell);
  box-shadow: var(--app-clay-shadow);
  overflow: hidden;
}

.office-chatbar__popup.office-chatbar__template {
  max-height: 340px;
}

.office-chatbar__popup-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-3);
  border-bottom: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
}

.office-chatbar__popup-title {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.office-chatbar__popup-hint {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.office-chatbar__popup-list {
  overflow-y: auto;
  padding: 6px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  scrollbar-width: thin;
  scrollbar-color: var(--td-component-border) transparent;
}

.office-chatbar__popup-list::-webkit-scrollbar {
  width: 5px;
}

.office-chatbar__popup-list::-webkit-scrollbar-thumb {
  border-radius: var(--app-radius-pill);
  background: var(--td-component-border);
}

.office-chatbar__popup-item {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  width: 100%;
  padding: 7px var(--app-space-2);
  border: 0;
  border-radius: var(--app-radius-md);
  background: transparent;
  text-align: left;
  cursor: pointer;
}

.office-chatbar__popup-item.is-active,
.office-chatbar__popup-item:hover {
  background: color-mix(in srgb, var(--td-brand-color) 9%, var(--td-bg-color-container-hover));
}

.office-chatbar__item-badge {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 24px;
  height: 20px;
  padding: 0 5px;
  border-radius: var(--app-radius-sm);
  background: color-mix(in srgb, var(--td-brand-color) 14%, transparent);
  color: var(--td-brand-color);
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-chatbar__item-badge.is-ai_seat {
  background: color-mix(in srgb, var(--app-accent-blue) 16%, transparent);
  color: var(--td-brand-color);
}

.office-chatbar__item-badge.is-knowledgeBase {
  background: color-mix(in srgb, var(--td-warning-color) 16%, transparent);
  color: var(--td-warning-color);
}

.office-chatbar__item-name {
  flex: 0 0 auto;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.office-chatbar__item-detail {
  flex: 1 1 auto;
  min-width: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-chatbar__popup-empty {
  margin: 0;
  padding: var(--app-space-4);
  text-align: center;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

/* 智能填空引导卡内部样式 */
.office-chatbar__tpl-tabs {
  display: flex;
  align-items: center;
  gap: 6px;
  overflow-x: auto;
  scrollbar-width: none;
}

.office-chatbar__tpl-tab {
  flex: 0 0 auto;
  padding: 3px 10px;
  border: 1px solid transparent;
  border-radius: var(--app-radius-pill);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  cursor: pointer;
}

.office-chatbar__tpl-tab.is-active {
  border-color: color-mix(in srgb, var(--td-brand-color) 30%, var(--td-component-stroke));
  background: var(--td-bg-color-container);
  color: var(--td-brand-color);
}

.office-chatbar__tpl-close {
  border: 0;
  background: transparent;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xl);
  line-height: 1;
  cursor: pointer;
}

.office-chatbar__tpl-body {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  padding: var(--app-space-3);
  overflow-y: auto;
}

.office-chatbar__tpl-row {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.office-chatbar__tpl-label {
  flex: 0 0 auto;
  width: 38px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
  font-weight: 600;
}

.office-chatbar__tpl-options {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.office-chatbar__tpl-opt {
  padding: 2px 10px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  cursor: pointer;
}

.office-chatbar__tpl-opt.is-picked {
  border-color: var(--td-brand-color);
  background: color-mix(in srgb, var(--td-brand-color) 12%, var(--td-bg-color-container));
  color: var(--td-brand-color);
  font-weight: 600;
}

.office-chatbar__tpl-input {
  width: 100%;
  height: 32px;
  padding: 0 var(--app-space-2);
  box-sizing: border-box;
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-sm);
  outline: none;
}

.office-chatbar__tpl-input:focus {
  border-color: var(--td-brand-color);
}

.office-chatbar__tpl-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-3);
  padding-top: 4px;
}

.office-chatbar__tpl-preview {
  flex: 1 1 auto;
  min-width: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-chatbar__tpl-actions {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.office-chatbar__onboarding-banner {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  /* 父级 .office-chatbar 已是 pill 圆角 + 7px/11px 内边距，横幅若再加一层
     横向 padding 和 lg 圆角，左右两端就会顶到父级弧线外侧，看起来像溢出。
     这里只保留纵向 padding，横向贴合父级内边距，圆角降到 md 跟随父级曲率。 */
  padding: var(--app-space-1) var(--app-space-2);
  border-radius: var(--app-radius-md);
  border: 1px solid color-mix(in srgb, #2f5d62 28%, var(--td-component-stroke));
  background: color-mix(in srgb, #2f5d62 8%, var(--td-bg-color-container));
  /* 关键：作为 flex 子项必须允许收缩，否则长文案会把整条撑破父容器 */
  min-width: 0;
  max-width: 100%;
  box-sizing: border-box;
  overflow: hidden;
}

.office-chatbar__onboarding-badge {
  flex: 0 0 auto;
  padding: 2px 8px;
  border-radius: var(--app-radius-pill);
  background: #2f5d62;
  color: #ffffff;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  white-space: nowrap;
}

.office-chatbar__onboarding-text {
  flex: 1 1 auto;
  min-width: 0;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-xs);
  line-height: 1.45;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-chatbar__onboarding-actions {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 6px;
  /* 按钮优先保持原尺寸（文案不换行、不被截断），溢出压力交给左侧文字省略号承担 */
  flex-shrink: 0;
  white-space: nowrap;
}

.office-chatbar__onboarding-cta {
  padding: 4px 10px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--td-component-border);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;
}

.office-chatbar__onboarding-cta:hover {
  border-color: #2f5d62;
  color: #2f5d62;
}

.office-chatbar__onboarding-cta.is-primary {
  border-color: #2f5d62;
  background: #2f5d62;
  color: #ffffff;
}

.office-chatbar__onboarding-cta.is-primary:hover {
  background: #244a4e;
  color: #ffffff;
}

.office-chatbar__onboarding-close {
  border: none;
  background: transparent;
  padding: 0 4px;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-base);
  line-height: 1;
  cursor: pointer;
}

.office-chatbar__onboarding-close:hover {
  color: var(--td-text-color-primary);
}

/* 中等宽度就开始换行：pill 外观的父容器在 ~1100px 以下横向空间会明显不足，
   等 767px 才换行意味着 768–1100px 这段区间必然挤压溢出。 */
@media (max-width: 1100px) {
  .office-chatbar__onboarding-banner {
    flex-wrap: wrap;
  }

  .office-chatbar__onboarding-text {
    white-space: normal;
    /* 换行后不再需要单行省略号，让文字自然撑满剩余宽度 */
    text-overflow: clip;
    flex: 1 1 100%;
  }
}

@media (max-width: 767px) {
  .office-chatbar__onboarding-banner {
    flex-wrap: wrap;
  }

  .office-chatbar__onboarding-text {
    white-space: normal;
  }
  .office-chatbar {
    gap: 4px;
    padding: var(--app-space-2);
    border-radius: var(--app-radius-lg);
  }

  .office-chatbar__hide-xs {
    display: none;
  }

  .office-chatbar__tool-text {
    display: none;
  }
}
</style>
