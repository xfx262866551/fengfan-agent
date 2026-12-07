<template>
  <SpotlightGuide v-model:active="active" :steps="steps" step-i18n-prefix="newUserGuide.steps"
    :labels-prefix="assistantOnly ? 'assistantEntryGuide' : 'newUserGuide'"
    @dismiss="onDismiss" @finish="onFinish" @step-change="onStepChange" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import SpotlightGuide from '@/components/SpotlightGuide.vue'
import {
  ASSISTANT_ENTRY_GUIDE_KEY,
  GLOBAL_USER_GUIDE_KEY,
  OPEN_NEW_USER_GUIDE_EVENT,
  currentGuideOwner,
  isGlobalUserGuideDone,
  onGuideOwnerChange,
  openOnboardingDialogue,
} from '@/config/contextualGuides'
import { useAssistantStore } from '@/stores/assistant'
import { useUIStore } from '@/stores/ui'
import type { SpotlightGuideStep } from '@/types/spotlightGuide'

const uiStore = useUIStore()
const assistant = useAssistantStore()
const active = ref(false)
const assistantOnly = ref(false)
let openTimer: ReturnType<typeof setTimeout> | null = null
// 独占锁被别人占着时，全局引导要等到对方结束后再补上（任务175/P1-3），
// 不能因为「抢锁失败」就永久跳过首次欢迎。
let waitingForLock = false
let dismissedCurrentRun = false
let currentStepKey = 'welcome'

const assistantStep = computed<SpotlightGuideStep>(() => ({
  key: 'assistant',
  target: assistantOnly.value
    ? '[data-guide="assistant-entry"]'
    : '[data-guide="office-chatbar"], [data-guide="assistant-entry"]',
  placement: assistant.entry === 'launcher' ? 'left' : 'top',
  interact: assistantOnly.value,
  optional: !assistantOnly.value,
}))

// 现代数字办公室 5 步实景轻导览（已移除退役的经典左栏死节点与越权强开模型设置）：
// 欢迎概览 → 3D 部门空间沙盘 → 底部统一 AI 指令舱 → 个人控制台与 3D 形象 → 开启角色定制引导对话。
const steps = computed<SpotlightGuideStep[]>(() => assistantOnly.value ? [assistantStep.value] : [
  { key: 'welcome' },
  {
    key: 'office',
    target: '[data-guide="office-campus-stage"]',
    placement: 'bottom',
    optional: true,
  },
  ...(assistant.entry !== 'palette' ? [assistantStep.value] : []),
  {
    key: 'console',
    target: '[data-guide="office-console-trigger"], [data-guide="office-avatar-trigger"]',
    placement: 'top',
    optional: true,
  },
  { key: 'done' },
])

const onDismiss = () => {
  dismissedCurrentRun = true
}

const onFinish = () => {
  const shouldLaunchDialogue = !dismissedCurrentRun && !assistantOnly.value && currentStepKey === 'done'
  dismissedCurrentRun = false
  localStorage.setItem(GLOBAL_USER_GUIDE_KEY, '1')
  localStorage.setItem(ASSISTANT_ENTRY_GUIDE_KEY, '1')
  if (shouldLaunchDialogue) {
    openOnboardingDialogue()
  }
}

const onStepChange = ({ toKey }: { toKey: string }) => {
  currentStepKey = toKey
}

const isOnUnassignedReception = (): boolean => {
  if (typeof document === 'undefined' || typeof document.querySelector !== 'function') return false
  return Boolean(document.querySelector('[data-guide="office-unassigned-reception"]'))
}

// 手动重播被锁挡住时记下来：锁释放后要按「完整引导」补开，而不是按自动
// 首次欢迎的 upgrading 逻辑重算（任务175返工 P2-2）。
let pendingManualReplay = false

const handleOpenEvent = () => {
  if (active.value) return
  if (openTimer) clearTimeout(openTimer)
  openTimer = null
  // 任务175返工 P2-2：手动重播时若已有页面情境引导占着独占锁，直接置
  // active = true 会被 SpotlightGuide.open() 的抢锁失败立刻打回 false，
  // 用户只看到闪一下。改为挂起等待，锁释放后由 unsubscribeOwner 补开。
  if (currentGuideOwner() !== null) {
    waitingForLock = true
    pendingManualReplay = true
    return
  }
  assistantOnly.value = false
  dismissedCurrentRun = false
  currentStepKey = 'welcome'
  active.value = true
}

const scheduleAutoGuide = () => {
  if (openTimer) clearTimeout(openTimer)
  openTimer = null
  if (active.value || isGlobalUserGuideDone()) return
  // 无部门临时接待页由 UnassignedReceptionCard + 入驻引导对话承接，不叠盖全局遮罩也不提前销掉首次标志
  if (isOnUnassignedReception()) return

  const upgrading = localStorage.getItem(GLOBAL_USER_GUIDE_KEY) === '1'
  if (upgrading && (assistant.visible || assistant.entry === 'palette')) {
    // The user has already opened the assistant, or chose to hide its entry.
    localStorage.setItem(ASSISTANT_ENTRY_GUIDE_KEY, '1')
    return
  }
  if (uiStore.showSettingsModal) return
  // 另有引导正在独占遮罩：等它结束（onGuideOwnerChange 会再调回这里）。
  if (currentGuideOwner() !== null) {
    waitingForLock = true
    return
  }

  openTimer = setTimeout(() => {
    openTimer = null
    if (active.value || isGlobalUserGuideDone() || isOnUnassignedReception()) return
    if (currentGuideOwner() !== null) {
      waitingForLock = true
      return
    }
    assistantOnly.value = upgrading
    dismissedCurrentRun = false
    currentStepKey = upgrading ? 'assistant' : 'welcome'
    active.value = true
  }, 700)
}

// 别的引导释放独占锁后，把被挡住的首次欢迎补上（任务175/P1-3）。
const unsubscribeOwner = onGuideOwnerChange(() => {
  if (!waitingForLock) return
  if (currentGuideOwner() !== null) return
  waitingForLock = false
  if (pendingManualReplay) {
    pendingManualReplay = false
    assistantOnly.value = false
    active.value = true
    return
  }
  scheduleAutoGuide()
})

watch(
  () => [assistant.visible, assistant.entry, uiStore.showSettingsModal],
  () => {
    if (active.value && assistantOnly.value && (assistant.visible || assistant.entry === 'palette')) {
      active.value = false
      onFinish()
      return
    }
    scheduleAutoGuide()
  },
)

onMounted(() => {
  window.addEventListener(OPEN_NEW_USER_GUIDE_EVENT, handleOpenEvent)
  scheduleAutoGuide()
})

onBeforeUnmount(() => {
  if (openTimer) clearTimeout(openTimer)
  window.removeEventListener(OPEN_NEW_USER_GUIDE_EVENT, handleOpenEvent)
  unsubscribeOwner()
})
</script>
