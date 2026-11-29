<template>
  <SpotlightGuide v-model:active="active" :steps="guideSteps" step-i18n-prefix="contextualGuide.agentCreate.steps"
    labels-prefix="contextualGuide" @finish="onFinish" @dismiss="onFinish" @step-change="onStepChange" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import SpotlightGuide from '@/components/SpotlightGuide.vue'
import {
  currentGuideOwner,
  focusAgentEditorSection,
  markContextualGuideDone,
  isContextualGuideDone,
  isGlobalUserGuideDone,
  onGuideOwnerChange,
} from '@/config/contextualGuides'
import type { SpotlightGuideStep } from '@/types/spotlightGuide'

const props = defineProps<{
  when: boolean
  isAgentMode: boolean
  /** 编辑器当前分栏。用户手动切走后，引导要收起来，不能悬在原地（任务175/P1-3）。 */
  currentSection?: string
}>()

const active = ref(false)
// 引导自己把编辑器切到了哪个分栏。用来区分「引导步骤切换导致的切栏」与
// 「用户手动切栏」——后者才需要收起引导气泡。
let sectionDemandedByGuide = ref<string | null>(null)

// 每个步骤对应编辑器里的哪个分栏。某项为空表示该步骤不依赖分栏。
const STEP_SECTIONS: Record<string, string | null> = {
  mode: 'basic',
  agentType: 'basic',
  name: 'basic',
  navModel: 'model',
  model: 'model',
  navKnowledge: 'knowledge',
  knowledge: 'knowledge',
  navWebsearch: 'websearch',
  navMultimodal: 'multimodal',
  multimodal: 'multimodal',
  navTools: 'tools',
  submit: 'basic',
}

const guideSteps = computed<SpotlightGuideStep[]>(() => {
  const steps: SpotlightGuideStep[] = [
    {
      key: 'mode',
      target: '[data-guide="agent-create-mode"]',
      placement: 'right',
      before: () => focusAgentEditorSection('basic'),
    },
    {
      key: 'agentType',
      target: '[data-guide="agent-create-agent-type"]',
      placement: 'right',
      before: () => focusAgentEditorSection('basic'),
      optional: true,
    },
    {
      key: 'name',
      target: '[data-guide="agent-create-name"]',
      placement: 'right',
      before: () => focusAgentEditorSection('basic'),
    },
    {
      key: 'navModel',
      target: '[data-guide="agent-editor-nav-model"]',
      placement: 'right',
      before: () => focusAgentEditorSection('model'),
      // 任务171 之后普通员工没有模型下拉框，这两个步骤必须可跳过。
      optional: true,
    },
    {
      key: 'model',
      target: '[data-guide="agent-create-model"]',
      placement: 'right',
      before: () => focusAgentEditorSection('model'),
      optional: true,
    },
    {
      key: 'navKnowledge',
      target: '[data-guide="agent-editor-nav-knowledge"]',
      placement: 'right',
      before: () => focusAgentEditorSection('knowledge'),
    },
    {
      key: 'knowledge',
      target: '[data-guide="agent-create-knowledge"]',
      placement: 'right',
      before: () => focusAgentEditorSection('knowledge'),
    },
    {
      key: 'navWebsearch',
      target: '[data-guide="agent-editor-nav-websearch"]',
      placement: 'right',
      before: () => focusAgentEditorSection('websearch'),
      optional: true,
    },
    {
      key: 'navMultimodal',
      target: '[data-guide="agent-editor-nav-multimodal"]',
      placement: 'right',
      before: () => focusAgentEditorSection('multimodal'),
      optional: true,
    },
    {
      key: 'multimodal',
      target: '[data-guide="agent-create-multimodal"]',
      placement: 'right',
      before: () => focusAgentEditorSection('multimodal'),
      optional: true,
    },
  ]

  if (props.isAgentMode) {
    steps.push({
      key: 'navTools',
      target: '[data-guide="agent-editor-nav-tools"]',
      placement: 'right',
      before: () => focusAgentEditorSection('tools'),
      optional: true,
    })
  }

  steps.push({
    key: 'submit',
    target: '[data-guide="agent-create-submit"]',
    placement: 'top',
    before: () => focusAgentEditorSection('basic'),
    interact: true,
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
  markContextualGuideDone('agentCreate')
}

/** 当前引导步骤对应的编辑器分栏（未知步骤视为不依赖分栏）。 */
const sectionForStep = (stepKey: string): string | null => STEP_SECTIONS[stepKey] ?? null

const onStepChange = ({ toKey }: { toKey: string }) => {
  sectionDemandedByGuide.value = sectionForStep(toKey)
}

const tryOpen = () => {
  if (!props.when || isContextualGuideDone('agentCreate') || active.value) return
  if (currentGuideOwner() !== null) return
  openTimer = setTimeout(() => {
    if (!props.when || isContextualGuideDone('agentCreate')) return
    if (currentGuideOwner() !== null) return
    active.value = true
  }, 450)
}

const scheduleOpen = () => {
  clearTimers()
  if (!props.when || isContextualGuideDone('agentCreate')) return
  if (isGlobalUserGuideDone()) {
    tryOpen()
    return
  }
  const poll = () => {
    if (!props.when || isContextualGuideDone('agentCreate')) {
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

// 全局引导结束释放独锁后补开，避免 400ms 轮询错过时机。
const unsubscribeOwner = onGuideOwnerChange(() => {
  if (!props.when || active.value || isContextualGuideDone('agentCreate')) return
  if (!isGlobalUserGuideDone() || currentGuideOwner() !== null) return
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

// 用户手动切换分栏：引导气泡脱离目标后会悬在「运行沙箱 / 温度」上，
// 且继续讲原分栏的文案容易误导。切栏即收掉本引导并标记完成。
// 只有「引导没主动要求切到这个分栏」才算用户手动切。
watch(
  () => props.currentSection,
  (next, prev) => {
    if (!active.value || !next || next === prev) return
    if (next === sectionDemandedByGuide.value) return
    active.value = false
    onFinish()
  },
)

onBeforeUnmount(() => {
  // 缺这段清理时，关闭编辑器后定时器仍会触发把 active 置回 true，
  // 于是重新打开编辑器会看到一个脱离目标的悬浮气泡。
  clearTimers()
  active.value = false
  unsubscribeOwner()
})
</script>
