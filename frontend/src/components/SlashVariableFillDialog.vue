<template>
  <t-dialog
    v-model:visible="visibleModel"
    :header="$t('slashTemplates.fillHeader')"
    :confirm-btn="$t('slashTemplates.fillConfirm')"
    :cancel-btn="$t('common.cancel')"
    width="520px"
    :close-on-overlay-click="false"
    @confirm="onConfirm"
  >
    <div class="var-fill">
      <p class="var-fill__hint">{{ $t('slashTemplates.fillHint') }}</p>
      <div v-for="name in variables" :key="name" class="var-fill__row">
        <label class="var-fill__label">{{ name }}</label>
        <t-input
          :value="values[name] ?? ''"
          :placeholder="$t('slashTemplates.fillPlaceholder', { name })"
          @change="(v: string) => (values[name] = v)"
        />
      </div>
      <div class="var-fill__preview">
        <div class="var-fill__preview-label">{{ $t('slashTemplates.preview') }}</div>
        <pre class="var-fill__preview-body">{{ rendered }}</pre>
      </div>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import type { PromptTemplate } from '@/api/prompt-template'
import { renderTemplate } from '@/composables/slashTemplates'

const props = defineProps<{
  visible: boolean
  template: PromptTemplate | null
}>()

const emit = defineEmits<{
  (e: 'update:visible', v: boolean): void
  (e: 'apply', text: string): void
}>()

const visibleModel = computed({
  get: () => props.visible,
  set: (v: boolean) => emit('update:visible', v),
})

const values = reactive<Record<string, string>>({})

const variables = computed(() => props.template?.variables ?? [])

const rendered = computed(() => {
  if (!props.template) return ''
  return renderTemplate(props.template.body, { ...values })
})

// 换模板时清空上一次的取值：留着旧值会让人以为已经填过，
// 而旧值往往属于另一份模板的语义（「部门」在两个模板里未必同义）。
watch(
  () => props.template?.id,
  () => {
    for (const key of Object.keys(values)) delete values[key]
  },
)

const ready = ref(false)
watch(visibleModel, (v) => {
  if (v) ready.value = true
})

function onConfirm() {
  emit('apply', rendered.value)
  visibleModel.value = false
}
</script>

<style scoped>
.var-fill {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.var-fill__hint {
  margin: 0;
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
}

.var-fill__row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.var-fill__label {
  flex: 0 0 96px;
  font-weight: 500;
  word-break: break-all;
}

.var-fill__preview {
  border-top: 1px solid var(--td-component-border);
  padding-top: 10px;
}

.var-fill__preview-label {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  margin-bottom: 4px;
}

.var-fill__preview-body {
  margin: 0;
  max-height: 160px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: var(--app-text-md);
  background: var(--td-bg-color-container-hover);
  border-radius: var(--app-radius-xs);
  padding: 8px 10px;
}
</style>
