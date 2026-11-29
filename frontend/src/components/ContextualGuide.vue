<template>
  <SpotlightGuide v-model:active="active" :steps="config.steps" :step-i18n-prefix="config.stepI18nPrefix"
    labels-prefix="contextualGuide" @finish="onFinish" @dismiss="onFinish" />
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import SpotlightGuide from '@/components/SpotlightGuide.vue'
import {
  CONTEXTUAL_GUIDE_TOURS,
  currentGuideOwner,
  isContextualGuideDone,
  isGlobalUserGuideDone,
  onGuideOwnerChange,
  type ContextualGuideTourConfig,
  type ContextualGuideTourId,
} from '@/config/contextualGuides'

const props = defineProps<{
  tour: ContextualGuideTourId
  /** 为 true 且未完成过该情境引导时，在满足全局引导已结束后自动打开 */
  when: boolean
}>()

const config: ContextualGuideTourConfig = CONTEXTUAL_GUIDE_TOURS[props.tour]
const active = ref(false)

let openTimer: ReturnType<typeof setTimeout> | null = null
let waitGlobalTimer: ReturnType<typeof setTimeout> | null = null

const clearTimers = () => {
  if (openTimer) {
    clearTimeout(openTimer)
    openTimer = null
  }
  if (waitGlobalTimer) {
    clearTimeout(waitGlobalTimer)
    waitGlobalTimer = null
  }
}

/** 已有别的引导占着独占锁时不要再开（任务175/P1-3）。 */
const someoneElseHoldsLock = () => {
  const holder = currentGuideOwner()
  return holder !== null
}

const tryOpen = () => {
  if (active.value) return
  if (!props.when) return
  if (isContextualGuideDone(props.tour)) return
  if (!isGlobalUserGuideDone()) return
  if (someoneElseHoldsLock()) return

  openTimer = setTimeout(() => {
    if (!props.when || isContextualGuideDone(props.tour) || active.value) return
    if (someoneElseHoldsLock()) return
    active.value = true
  }, config.openDelayMs)
}

const scheduleOpen = () => {
  clearTimers()
  if (!props.when || isContextualGuideDone(props.tour)) return

  if (isGlobalUserGuideDone()) {
    tryOpen()
    return
  }

  // 等待全局新手引导结束后再展示情境引导，避免两层遮罩叠加
  const poll = () => {
    if (!props.when || isContextualGuideDone(props.tour)) {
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

const onFinish = () => {
  localStorage.setItem(config.storageKey, '1')
  config.alsoCompleteTours?.forEach((id) => {
    localStorage.setItem(CONTEXTUAL_GUIDE_TOURS[id].storageKey, '1')
  })
}

// 全局引导结束时释放独占锁会触发这里：被它挡住的页面引导在这个时机补开，
// 而不是指望自己的 400ms 轮询恰好赶上（那样会错过 → 引导永远不出来）。
const unsubscribeOwner = onGuideOwnerChange(() => {
  if (!props.when || active.value || isContextualGuideDone(props.tour)) return
  if (!isGlobalUserGuideDone()) return
  if (someoneElseHoldsLock()) return
  tryOpen()
})

watch(
  () => props.when,
  (val) => {
    if (val) {
      scheduleOpen()
    } else {
      clearTimers()
      active.value = false
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  clearTimers()
  unsubscribeOwner()
})
</script>
