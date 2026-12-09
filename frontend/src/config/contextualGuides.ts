import type { SpotlightGuideStep } from '@/types/spotlightGuide'
import { getAssistantSmallCopy } from '../i18n/assistantSmallCopy.ts'

export const GLOBAL_USER_GUIDE_KEY = 'weknora:new-user-guide-done:v1'
export const ASSISTANT_ENTRY_GUIDE_KEY = 'weknora:assistant-entry-guide-done:v0.9.0'
export const NEW_ACCOUNT_DIALOGUE_KEY_PREFIX = 'weknora:new-account-dialogue-done:v1'
export const OPEN_NEW_USER_GUIDE_EVENT = 'weknora:open-new-user-guide'
export const OPEN_ONBOARDING_DIALOGUE_EVENT = 'weknora:open-onboarding-dialogue'

export function openNewUserGuide() {
  if (typeof window !== 'undefined' && typeof window.dispatchEvent === 'function' && typeof CustomEvent !== 'undefined') {
    window.dispatchEvent(new CustomEvent(OPEN_NEW_USER_GUIDE_EVENT))
  }
}

export function openOnboardingDialogue() {
  if (typeof window !== 'undefined' && typeof window.dispatchEvent === 'function' && typeof CustomEvent !== 'undefined') {
    window.dispatchEvent(new CustomEvent(OPEN_ONBOARDING_DIALOGUE_EVENT))
  }
}

/**
 * 引导独占锁（任务175/P1-3）。
 *
 * 同一时刻只允许一个 SpotlightGuide 处于激活态。首次进入 /platform/creatChat
 * 时全局新手引导（`1 / 8 欢迎使用 风帆`）与对话情境引导（`1 / 4 选择知识范围`）
 * 各自延时触发、互不知情，结果是两层遮罩叠加、焦点抢不到。
 *
 * 用响应式的 `activeGuideOwner` 让持锁方变化可被 watch —— 纯模块级布尔量
 * 无法触发组件重新判断。持锁方自己释放；组件卸载时也会兜底释放，
 * 避免热更新或路由切换把锁永远占住。
 */
export type GuideOwner = string

let owner: GuideOwner | null = null
const listeners = new Set<(current: GuideOwner | null) => void>()

/**
 * 锁 ID 分配器（任务175返工 P1-1）。
 *
 * 计数器必须是**模块级**的：写在 `<script setup>` 里会被编译进 setup() 函数体，
 * 每个组件实例各自从 0 开始，全站所有 SpotlightGuide 都拿到 `spotlight-guide-1`。
 * 后果有两个：① `acquireGuideLock` 的幂等分支（owner === id）直接放行第二个引导，
 * 互斥被击穿；② 未激活实例卸载时 `releaseGuideLock(同名 id)` 会把正在展示的
 * 引导的锁偷走。
 */
let guideSeq = 0

/** 分配一个进程内唯一的引导锁 ID。 */
export function allocateGuideLockId(prefix = 'spotlight-guide'): GuideOwner {
  guideSeq += 1
  return `${prefix}-${guideSeq}`
}

function notify() {
  listeners.forEach((listener) => listener(owner))
}

/** 当前持锁的引导标识，null 表示无人占用。 */
export function currentGuideOwner(): GuideOwner | null {
  return owner
}

/**
 * 申请独占锁。成功返回 true 并成为持锁方；已被他人持有时返回 false。
 * 同一持锁方重复申请是幂等的（返回 true）。
 */
export function acquireGuideLock(id: GuideOwner): boolean {
  if (owner !== null && owner !== id) return false
  owner = id
  notify()
  return true
}

/** 释放独占锁。只有持锁方本人能释放，别人的释放请求忽略。 */
export function releaseGuideLock(id: GuideOwner) {
  if (owner !== id) return
  owner = null
  notify()
}

/** 订阅持锁方变化，返回取消订阅函数。 */
export function onGuideOwnerChange(listener: (current: GuideOwner | null) => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** 仅供单测重置模块级状态。 */
export function __resetGuideLockForTests() {
  owner = null
  listeners.clear()
  guideSeq = 0
}

export const KB_EDITOR_FOCUS_SECTION_EVENT = 'weknora:kb-editor-focus-section'
export const AGENT_EDITOR_FOCUS_SECTION_EVENT = 'weknora:agent-editor-focus-section'

export type ContextualGuideTourId =
  | 'kbList'
  | 'kbCreate'
  | 'kbDetail'
  | 'chat'
  | 'tenantModels'
  | 'agentList'
  | 'agentCreate'

export const focusKbEditorSection = (section: string) => {
  window.dispatchEvent(
    new CustomEvent(KB_EDITOR_FOCUS_SECTION_EVENT, { detail: { section } }),
  )
}

export const focusAgentEditorSection = (section: string) => {
  window.dispatchEvent(
    new CustomEvent(AGENT_EDITOR_FOCUS_SECTION_EVENT, { detail: { section } }),
  )
}

const focusKbEditorBasic = () => focusKbEditorSection('basic')

export interface ContextualGuideTourConfig {
  storageKey: string
  stepI18nPrefix: string
  steps: SpotlightGuideStep[]
  /** 首次展示前的延迟（毫秒） */
  openDelayMs: number
  /** 完成本引导时一并标记为已完成的其他引导 */
  alsoCompleteTours?: ContextualGuideTourId[]
}

export const CONTEXTUAL_GUIDE_TOURS: Record<ContextualGuideTourId, ContextualGuideTourConfig> = {
  kbList: {
    storageKey: 'weknora:contextual-guide-kb-list:v2',
    stepI18nPrefix: 'contextualGuide.kbList.steps',
    openDelayMs: 500,
    steps: [
      {
        key: 'create',
        // 空列表时优先高亮居中的主 CTA，否则退化为顶栏新建按钮
        target: '.empty-state-btn[data-guide="kb-list-create"], [data-guide="kb-list-create"]',
        placement: 'bottom',
        interact: true,
      },
    ],
  },
  // 步骤由 KbCreateContextualGuide.vue 按文档库/FAQ 动态组装
  kbCreate: {
    storageKey: 'weknora:contextual-guide-kb-create:v3',
    stepI18nPrefix: 'contextualGuide.kbCreate.steps',
    openDelayMs: 450,
    alsoCompleteTours: ['kbList'],
    steps: [],
  },
  tenantModels: {
    storageKey: 'weknora:contextual-guide-tenant-models:v1',
    stepI18nPrefix: 'contextualGuide.tenantModels.steps',
    openDelayMs: 500,
    steps: [],
  },
  kbDetail: {
    storageKey: 'weknora:contextual-guide-kb-detail:v1',
    stepI18nPrefix: 'contextualGuide.kbDetail.steps',
    openDelayMs: 600,
    steps: [
      {
        key: 'intro',
      },
      {
        key: 'upload',
        target: '[data-guide="kb-detail-add-doc"]',
        placement: 'bottom',
      },
      { key: 'done' },
    ],
  },
  chat: {
    storageKey: 'weknora:contextual-guide-chat:v1',
    stepI18nPrefix: 'contextualGuide.chat.steps',
    openDelayMs: 800,
    steps: [
      {
        key: 'kb',
        target: '[data-guide="chat-kb-mention"]',
        placement: 'top',
        optional: true,
      },
      {
        key: 'input',
        target: '[data-guide="chat-input"]',
        placement: 'top',
      },
      {
        key: 'send',
        target: '[data-guide="chat-send"]',
        placement: 'top',
      },
      { key: 'done' },
    ],
  },
  agentList: {
    storageKey: 'weknora:contextual-guide-agent-list:v1',
    stepI18nPrefix: 'contextualGuide.agentList.steps',
    openDelayMs: 500,
    steps: [
      {
        key: 'create',
        target: '.empty-state-btn[data-guide="agent-list-create"], [data-guide="agent-list-create"]',
        placement: 'bottom',
        interact: true,
      },
    ],
  },
  agentCreate: {
    storageKey: 'weknora:contextual-guide-agent-create:v1',
    stepI18nPrefix: 'contextualGuide.agentCreate.steps',
    openDelayMs: 450,
    alsoCompleteTours: ['agentList'],
    steps: [],
  },
}

export function isContextualGuideDone(tourId: ContextualGuideTourId): boolean {
  return localStorage.getItem(CONTEXTUAL_GUIDE_TOURS[tourId].storageKey) === '1'
}

export function markContextualGuideDone(tourId: ContextualGuideTourId) {
  const config = CONTEXTUAL_GUIDE_TOURS[tourId]
  localStorage.setItem(config.storageKey, '1')
  config.alsoCompleteTours?.forEach((id) => {
    localStorage.setItem(CONTEXTUAL_GUIDE_TOURS[id].storageKey, '1')
  })
}

export function isGlobalUserGuideDone(): boolean {
  // Page-specific tours wait until both the original tour and the new entry
  // introduction finish, so upgrading users never get two spotlight overlays.
  return localStorage.getItem(GLOBAL_USER_GUIDE_KEY) === '1'
    && localStorage.getItem(ASSISTANT_ENTRY_GUIDE_KEY) === '1'
}

/** Localized view of a contextual guide tour. */
export interface LocalizedContextualGuide {
  tourId: ContextualGuideTourId
  title: string
  steps: Array<{
    key: string
    title: string
    description: string
  }>
}

/**
 * Resolve a contextual guide with locale-aware title and step text from
 * `assistantSmallCopy`. Titles and descriptions fall back to the guide key
 * when no copy is registered.
 */
export function getContextualGuide(tourId: ContextualGuideTourId, locale?: string): LocalizedContextualGuide {
  const copy = getAssistantSmallCopy(locale)
  const config = CONTEXTUAL_GUIDE_TOURS[tourId]
  const title = copy.guides[`${tourId}.title`] || tourId
  const steps = config.steps.map((step) => ({
    key: step.key,
    title: copy.guides[`${tourId}.${step.key}.title`] || step.key,
    description: copy.guides[`${tourId}.${step.key}.desc`] || '',
  }))
  return { tourId, title, steps }
}
