<template>
  <SpotlightGuide v-model:active="active" :steps="steps" :step-i18n-prefix="stepI18nPrefix"
    labels-prefix="contextualGuide" @finish="onFinish" @dismiss="onFinish" @step-change="onStepChange" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import SpotlightGuide from '@/components/SpotlightGuide.vue'
import {
  currentGuideOwner,
  isContextualGuideDone,
  isGlobalUserGuideDone,
  markContextualGuideDone,
  onGuideOwnerChange,
} from '@/config/contextualGuides'
import { useUIStore } from '@/stores/ui'
import type { SpotlightGuideStep } from '@/types/spotlightGuide'

const props = withDefaults(
  defineProps<{
    when: boolean
    /** documentKb：需对话+Embedding；agent：仅需对话模型 */
    variant?: 'documentKb' | 'agent'
  }>(),
  { variant: 'documentKb' },
)

const stepI18nPrefix = computed(() =>
  props.variant === 'agent'
    ? 'contextualGuide.tenantModels.stepsAgent'
    : 'contextualGuide.tenantModels.steps',
)

const uiStore = useUIStore()
const active = ref(false)
let settingsOpenedByGuide = false

const steps: SpotlightGuideStep[] = [
  { key: 'intro' },
  {
    key: 'addModel',
    target: '[data-guide="settings-add-model"], [data-guide="settings-models"]',
    placement: 'left',
    before: () => {
      uiStore.openSettings('models')
      settingsOpenedByGuide = true
    },
  },
  { key: 'done' },
]

let openTimer: ReturnType<typeof setTimeout> | null = null

const closeGuideSettings = () => {
  if (settingsOpenedByGuide) {
    uiStore.closeSettings()
    settingsOpenedByGuide = false
  }
}

const onFinish = () => {
  markContextualGuideDone('tenantModels')
  closeGuideSettings()
}

const onStepChange = ({ toKey }: { toKey: string }) => {
  if (toKey !== 'addModel') {
    closeGuideSettings()
  }
}

let waitGlobalTimer: ReturnType<typeof setTimeout> | null = null

const clearTimers = () => {
  if (openTimer) clearTimeout(openTimer)
  if (waitGlobalTimer) clearTimeout(waitGlobalTimer)
  openTimer = null
  waitGlobalTimer = null
}

/** 已有别的引导占着独占锁时不要抢（任务175返工 P2-2）。 */
const someoneElseHoldsLock = () => currentGuideOwner() !== null

const tryOpen = () => {
  if (active.value || !props.when || isContextualGuideDone('tenantModels')) return
  if (someoneElseHoldsLock()) return
  openTimer = setTimeout(() => {
    openTimer = null
    if (!props.when || isContextualGuideDone('tenantModels') || active.value) return
    if (someoneElseHoldsLock()) return
    active.value = true
  }, 500)
}

const scheduleOpen = () => {
  clearTimers()
  if (!props.when || isContextualGuideDone('tenantModels')) return
  if (isGlobalUserGuideDone()) {
    tryOpen()
    return
  }
  const poll = () => {
    if (!props.when || isContextualGuideDone('tenantModels')) {
      clearTimers()
      return
    }
    if (isGlobalUserGuideDone()) {
      waitGlobalTimer = null
      tryOpen()
      return
    }
    waitGlobalTimer = setTimeout(poll, 400)
  }
  waitGlobalTimer = setTimeout(poll, 400)
}

// 全局/其他引导释放锁后补开。
const unsubscribeOwner = onGuideOwnerChange(() => {
  if (!props.when || active.value || isContextualGuideDone('tenantModels')) return
  if (!isGlobalUserGuideDone() || someoneElseHoldsLock()) return
  tryOpen()
})

watch(
  () => props.when,
  (val) => {
    if (!val) {
      clearTimers()
      active.value = false
      closeGuideSettings()
      return
    }
    scheduleOpen()
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  clearTimers()
  // 组件卸载后不能留着「仍在激活」的状态与锁订阅（任务175返工 P2-2）。
  active.value = false
  unsubscribeOwner()
  closeGuideSettings()
})
</script>
