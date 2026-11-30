<template>
  <SpotlightGuide v-model:active="active" :steps="guideSteps" step-i18n-prefix="contextualGuide.kbCreate.steps"
    labels-prefix="contextualGuide" @finish="onFinish" @dismiss="onFinish" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import SpotlightGuide from '@/components/SpotlightGuide.vue'
import {
  currentGuideOwner,
  focusKbEditorSection,
  markContextualGuideDone,
  isContextualGuideDone,
  isGlobalUserGuideDone,
  onGuideOwnerChange,
} from '@/config/contextualGuides'
import type { SpotlightGuideStep } from '@/types/spotlightGuide'

const props = defineProps<{
  when: boolean
  isFaq: boolean
  needsEmbedding: boolean
}>()

const active = ref(false)

const guideSteps = computed<SpotlightGuideStep[]>(() => {
  const steps: SpotlightGuideStep[] = [
    {
      key: 'type',
      target: '[data-guide="kb-create-type"]',
      placement: 'right',
      before: () => focusKbEditorSection('basic'),
    },
    {
      key: 'name',
      target: '[data-guide="kb-create-name"]',
      placement: 'right',
      before: () => focusKbEditorSection('basic'),
    },
  ]

  if (!props.isFaq) {
    steps.push({
      key: 'indexing',
      target: '[data-guide="kb-create-indexing"]',
      placement: 'right',
      before: () => focusKbEditorSection('basic'),
    })
  }

  steps.push(
    {
      key: 'navModels',
      target: '[data-guide="kb-editor-nav-models"]',
      placement: 'right',
      before: () => focusKbEditorSection('models'),
    },
    {
      key: 'llm',
      target: '[data-guide="kb-create-llm"]',
      placement: 'right',
      before: () => focusKbEditorSection('models'),
    },
  )

  if (props.needsEmbedding) {
    steps.push({
      key: 'embedding',
      target: '[data-guide="kb-create-embedding"]',
      placement: 'right',
      before: () => focusKbEditorSection('models'),
      optional: true,
    })
  }

  if (!props.isFaq) {
    steps.push(
      {
        key: 'parser',
        target: '[data-guide="kb-editor-nav-parser"]',
        placement: 'right',
        before: () => focusKbEditorSection('parser'),
        optional: true,
      },
      {
        key: 'chunking',
        target: '[data-guide="kb-editor-nav-chunking"]',
        placement: 'right',
        before: () => focusKbEditorSection('chunking'),
        optional: true,
      },
      {
        key: 'storage',
        target: '[data-guide="kb-editor-nav-storage"]',
        placement: 'right',
        before: () => focusKbEditorSection('storage'),
        optional: true,
      },
      {
        key: 'navMultimodal',
        target: '[data-guide="kb-editor-nav-multimodal"]',
        placement: 'right',
        before: () => focusKbEditorSection('multimodal'),
        optional: true,
      },
      {
        key: 'multimodalToggle',
        target: '[data-guide="kb-create-multimodal-toggle"]',
        placement: 'right',
        before: () => focusKbEditorSection('multimodal'),
        optional: true,
      },
      {
        key: 'multimodalVllm',
        target: '[data-guide="kb-create-multimodal-vllm"]',
        placement: 'right',
        before: () => focusKbEditorSection('multimodal'),
        optional: true,
      },
    )
  } else {
    steps.push({
      key: 'faq',
      target: '[data-guide="kb-editor-nav-faq"]',
      placement: 'right',
      before: () => focusKbEditorSection('faq'),
      optional: true,
    })
  }

  steps.push({
    key: 'submit',
    target: '[data-guide="kb-create-submit"]',
    placement: 'top',
    before: () => focusKbEditorSection('basic'),
  })

  return steps
})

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

const onFinish = () => {
  markContextualGuideDone('kbCreate')
}

/** 已有别的引导占着独占锁时不要抢（任务175返工 P2-2）。 */
const someoneElseHoldsLock = () => currentGuideOwner() !== null

const tryOpen = () => {
  if (!props.when || isContextualGuideDone('kbCreate') || active.value) return
  if (someoneElseHoldsLock()) return
  openTimer = setTimeout(() => {
    openTimer = null
    if (!props.when || isContextualGuideDone('kbCreate') || active.value) return
    if (someoneElseHoldsLock()) return
    active.value = true
  }, 450)
}

const scheduleOpen = () => {
  clearTimers()
  if (!props.when || isContextualGuideDone('kbCreate')) return
  if (isGlobalUserGuideDone()) {
    tryOpen()
    return
  }
  const poll = () => {
    if (!props.when || isContextualGuideDone('kbCreate')) {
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

// 全局/其他引导释放锁后补开，避免 400ms 轮询错过时机。
const unsubscribeOwner = onGuideOwnerChange(() => {
  if (!props.when || active.value || isContextualGuideDone('kbCreate')) return
  if (!isGlobalUserGuideDone() || someoneElseHoldsLock()) return
  tryOpen()
})

watch(
  () => props.when,
  (val) => {
    if (!val) {
      clearTimers()
      active.value = false
      return
    }
    scheduleOpen()
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  // 关掉新建知识库弹窗后，450ms / 400ms 的定时器不能再触发，也不能留着
  // 锁订阅与「仍在激活」的状态（任务175返工 P2-2）。
  clearTimers()
  active.value = false
  unsubscribeOwner()
})
</script>
