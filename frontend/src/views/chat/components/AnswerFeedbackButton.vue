<template>
  <span class="answer-feedback">
    <!--
      受控 popup：不用 trigger（TDesign 的合法取值只有 hover/click/focus/
      mousedown/context-menu，没有 manual），完全由 panelOpen 决定开关。

      早先的写法是「按钮 @click.stop + popup trigger="click"」两套机制并存：
      .stop 挡住了 popup 自己的 click 监听，而 openPanel() 又把 panelOpen
      置真、与 popup 内部状态打架，净效果是面板永远打不开（复核者 bsk 实测
      @layers 始终为 1）。现在只有一个开关来源。
    -->
    <t-popup
      v-model="panelOpen"
      placement="top"
      :show-arrow="false"
      overlay-class-name="answer-feedback-panel"
      @visible-change="onPanelVisibleChange"
    >
      <t-tooltip :content="tooltip" placement="top">
        <t-button
          size="small"
          variant="outline"
          shape="round"
          :class="{ 'is-submitted': submitted }"
          :disabled="submitted || submitting"
          :aria-label="tooltip"
          @click.stop="togglePanel"
        >
          <t-icon v-if="submitting" name="loading" />
          <ChatActionIcon v-else name="thumb-down" />
        </t-button>
      </t-tooltip>

      <template #content>
        <div class="answer-feedback-panel__body" role="group" :aria-label="t('chat.feedback.reasonTitle')">
          <div class="answer-feedback-panel__title">{{ t('chat.feedback.reasonTitle') }}</div>
          <button
            v-for="reason in reasons"
            :key="reason"
            type="button"
            class="answer-feedback-panel__option"
            :class="{ 'is-active': selectedReason === reason }"
            @click="submit(reason)"
          >
            {{ t(`chat.feedback.reasons.${reason}`) }}
          </button>
        </div>
      </template>
    </t-popup>
  </span>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import ChatActionIcon from '@/components/ChatActionIcon.vue'
import { useAuthStore } from '@/stores/auth'
import {
  FEEDBACK_REASONS,
  submitFeedback,
  type FeedbackReason,
} from '@/api/feedback'

// 任务156/A82：答案点踩按钮 + 结构化原因选择。
//
// 设计要点：
//   - 原因为空是合法的（旧客户端语义），但这里必须让用户选一个，运营队列才有分类；
//   - 提交成功即置为"已反馈"态并禁用按钮，避免同一消息重复写行（§4 ②）；
//   - 提交失败保持面板打开，让用户重试而不是以为已经反馈过；
//   - 跨标签页/换设备的重复由服务端 upsert 兜底（P1-1），前端不做跨端同步。

const props = defineProps({
  /** 用户提问原文，作为黄金集候选的题目。 */
  question: { type: String, default: '' },
  /** 助手消息 ID，用于在运营队列里回溯到这条回答。 */
  messageId: { type: String, default: '' },
  /** 会话 ID。 */
  sessionId: { type: String, default: '' },
  /** 嵌入模式（iframe 助手）不写反馈：那里没有空间上下文。 */
  embeddedMode: { type: Boolean, default: false },
})

const { t } = useI18n()
const authStore = useAuthStore()

const reasons = FEEDBACK_REASONS
const panelOpen = ref(false)
const submitting = ref(false)
const submitted = ref(false)
const selectedReason = ref<FeedbackReason | ''>('')

const tooltip = computed(() =>
  submitted.value ? t('chat.feedback.submitted') : t('chat.feedback.dislike'),
)

// 唯一的开关入口：按钮点击。已反馈/提交中一律不响应。
const togglePanel = () => {
  if (submitted.value || submitting.value) return
  panelOpen.value = !panelOpen.value
}

// 面板每次打开都清掉上次的高亮（上次可能失败重试过）。
const onPanelVisibleChange = (visible: boolean) => {
  if (visible) {
    selectedReason.value = ''
  }
}

const submit = async (reason: FeedbackReason) => {
  if (submitted.value || submitting.value) return
  const tenantId = authStore.effectiveTenantId
  const question = (props.question || '').trim()
  if (!tenantId || !question) {
    MessagePlugin.warning(t('chat.feedback.missingContext'))
    return
  }
  selectedReason.value = reason
  submitting.value = true
  try {
    await submitFeedback(tenantId, {
      question,
      rating: 'down',
      reason,
      session_id: props.sessionId || undefined,
      message_id: props.messageId || undefined,
    })
    submitted.value = true
    panelOpen.value = false
    MessagePlugin.success(t('chat.feedback.thanks'))
  } catch (error) {
    // 保持面板打开，让用户重试；不要谎报成功。
    console.error('[feedback] submit failed', error)
    MessagePlugin.error(t('chat.feedback.submitFailed'))
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.answer-feedback {
  display: inline-flex;
  align-items: center;
}

.answer-feedback .is-submitted {
  opacity: 0.55;
}
</style>

<style>
/* popup 内容渲染在 body 下，不能用 scoped。 */
.answer-feedback-panel .answer-feedback-panel__body {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 168px;
  padding: 6px;
}

.answer-feedback-panel .answer-feedback-panel__title {
  padding: 4px 8px 6px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.answer-feedback-panel .answer-feedback-panel__option {
  display: block;
  width: 100%;
  padding: 7px 8px;
  border: none;
  border-radius: var(--app-radius-xs);
  background: transparent;
  font-size: var(--app-text-md);
  text-align: left;
  cursor: pointer;
  color: var(--td-text-color-primary);
}

.answer-feedback-panel .answer-feedback-panel__option:hover,
.answer-feedback-panel .answer-feedback-panel__option.is-active {
  background: var(--td-bg-color-container-hover);
}
</style>
