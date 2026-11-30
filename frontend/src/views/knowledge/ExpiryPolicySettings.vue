<template>
  <div class="expiry-policy-settings">
    <div class="expiry-policy-settings__header">
      <h3 class="expiry-policy-settings__title">{{ $t('expiryPolicy.title') }}</h3>
      <p class="expiry-policy-settings__desc">{{ $t('expiryPolicy.description') }}</p>
    </div>

    <t-alert theme="info" class="expiry-policy-settings__notice">
      <template #message>
        <span>{{ $t('expiryPolicy.noDeleteHint') }}</span>
      </template>
    </t-alert>

    <t-loading :loading="loading" size="small">
      <t-radio-group v-model="policy" :disabled="!canWrite || saving" class="expiry-policy-settings__options"
        @change="save">
        <div v-for="option in options" :key="option.value" class="expiry-policy-option">
          <t-radio :value="option.value">
            <span class="expiry-policy-option__label">{{ $t(option.labelKey) }}</span>
          </t-radio>
          <p class="expiry-policy-option__desc">{{ $t(option.descKey) }}</p>
        </div>
      </t-radio-group>
    </t-loading>

    <p v-if="!canWrite" class="expiry-policy-settings__readonly">
      {{ $t('expiryPolicy.readonlyHint') }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import {
  getExpiryRetrievalPolicy,
  setExpiryRetrievalPolicy,
  type ExpiryRetrievalPolicy,
} from '@/api/knowledge-base'

// 任务177/A88：文档过期检索策略选择。
//
// 写权限由服务端 A32 层级写门判定（个人库仅本人、部门库仅该部门管理员、
// 公司库仅公司管理员）。这里的 canWrite 只为不让普通成员点到必然 403 的控件。
const props = defineProps<{
  kbId: string
  canWrite: boolean
}>()

const { t } = useI18n()

const loading = ref(false)
const saving = ref(false)
const policy = ref<ExpiryRetrievalPolicy>('remind_only')

const options: Array<{ value: ExpiryRetrievalPolicy; labelKey: string; descKey: string }> = [
  { value: 'remind_only', labelKey: 'expiryPolicy.remindOnly', descKey: 'expiryPolicy.remindOnlyDesc' },
  { value: 'demote', labelKey: 'expiryPolicy.demote', descKey: 'expiryPolicy.demoteDesc' },
  { value: 'exclude', labelKey: 'expiryPolicy.exclude', descKey: 'expiryPolicy.excludeDesc' },
]

async function load() {
  if (!props.kbId) return
  loading.value = true
  try {
    const res = await getExpiryRetrievalPolicy(props.kbId)
    const value = res?.data?.expiry_retrieval_policy
    if (value) policy.value = value
  } catch (e: any) {
    // 读失败不阻断面板：退回默认档并提示，管理员仍可尝试写入。
    MessagePlugin.error(e?.message || t('expiryPolicy.loadFailed'))
    policy.value = 'remind_only'
  } finally {
    loading.value = false
  }
}

async function save() {
  if (!props.kbId) return
  saving.value = true
  try {
    const res = await setExpiryRetrievalPolicy(props.kbId, policy.value)
    const value = res?.data?.expiry_retrieval_policy
    if (value) policy.value = value
    MessagePlugin.success(t('expiryPolicy.saved'))
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('expiryPolicy.saveFailed'))
    await load()
  } finally {
    saving.value = false
  }
}

onMounted(load)

// 任务176/177 返工（P2-1）：切换知识库时组件实例会被复用，必须重新加载，
// 否则面板会显示上一个库的策略，管理员一保存就把策略写到别的库上。
watch(() => props.kbId, () => {
  policy.value = 'remind_only'
  load()
})
</script>

<style scoped lang="less">
.expiry-policy-settings {
  display: flex;
  flex-direction: column;
  gap: 16px;

  &__title {
    margin: 0 0 6px;
    font-size: var(--app-text-lg);
    font-weight: 600;
  }

  &__desc {
    margin: 0;
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm);
    line-height: 1.6;
  }

  &__options {
    display: flex;
    flex-direction: column;
    gap: 12px;
    align-items: flex-start;
  }

  &__readonly {
    margin: 0;
    font-size: var(--app-text-xs);
    color: var(--td-text-color-secondary);
  }
}

.expiry-policy-option {
  display: flex;
  flex-direction: column;
  gap: 2px;

  &__label {
    font-weight: 500;
  }

  &__desc {
    margin: 0 0 0 24px;
    font-size: var(--app-text-xs);
    color: var(--td-text-color-secondary);
    line-height: 1.6;
  }
}
</style>
