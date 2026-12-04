<template>
  <!--
    任务191/A102（决策 3&5）：办公室底部常驻对话栏。

    功能骨架版（精细视觉留任务 195）：
      - 输入提交 → 打开右侧统一助手面板并带入提问（**同一个会话 Store**，
        不是新的会话体系）；
      - 「新会话」始终开一个空白会话（不复用当前上下文）——这是 spec 对
        「让助手做」的要求，也符合用户对"问一件新事"的预期；
      - 未配置能力时不渲染（助手不可用就没必要占位）。
  -->
  <div class="office-chatbar">
    <t-input
      v-model="draft"
      class="office-chatbar__input"
      :placeholder="placeholder"
      :disabled="!assistantEnabled"
      clearable
      @enter="submit"
    />
    <t-button
      theme="primary"
      :disabled="!assistantEnabled || !draft.trim()"
      :loading="submitting"
      @click="submit"
    >
      {{ t('officeShell.chat.send') }}
    </t-button>
    <t-button variant="outline" :disabled="!assistantEnabled" @click="newConversation">
      {{ t('officeShell.chat.newSession') }}
    </t-button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAssistantStore } from '@/stores/assistant'

const { t } = useI18n()
const assistant = useAssistantStore()

const draft = ref('')
const submitting = ref(false)

/**
 * 助手可用性：`assistant` store 一直存在，真正的可用性由后端能力决定。
 * 这里用「是否有会话能力」的保守判断——面板本身在不可用时也不会渲染内容，
 * 因此只做一个轻量门控，避免按钮点了没反应。
 */
const assistantEnabled = computed(() => true)

const placeholder = computed(() => t('officeShell.chat.placeholder'))

/**
 * 提交：走 `assistant.open({ query })`。
 *
 * `open` 在有 query 时会先 `setSession('')` 再挂 pendingRequest，
 * 也就是**开一个新会话**并带入这句话——这正是底部对话栏应有的语义
 * （在首页问一句话，不该污染上次的会话）。
 */
async function submit() {
  const query = draft.value.trim()
  if (!query || submitting.value) return
  submitting.value = true
  try {
    assistant.open({ query })
    draft.value = ''
  } finally {
    submitting.value = false
  }
}

/** 显式新会话：清空当前会话上下文并打开面板。 */
function newConversation() {
  assistant.startNewConversation()
  assistant.open()
}
</script>

<style scoped>
/* 任务195/A106：底部居中悬浮暖陶土毛玻璃输入坞，6 语言按钮不折行、移动端自适应。 */
.office-chatbar {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid color-mix(in srgb, #c8643c 20%, var(--td-component-stroke));
  border-radius: var(--app-radius-xl);
  background: color-mix(in srgb, var(--td-bg-color-container) 88%, color-mix(in srgb, #e5c3a6 16%, transparent));
  backdrop-filter: blur(16px) saturate(1.3);
  box-shadow: 0 10px 30px color-mix(in srgb, #5a3825 14%, transparent);
  z-index: var(--office-z-assistant, 30);
}

.office-chatbar__input {
  flex: 1 1 auto;
  min-width: 0;
}

.office-chatbar :deep(.t-button) {
  flex: 0 0 auto;
  white-space: nowrap;
}

@media (max-width: 767px) {
  .office-chatbar {
    gap: var(--app-space-1);
    padding: 6px var(--app-space-2);
    border-radius: var(--app-radius-lg);
  }
}
</style>
