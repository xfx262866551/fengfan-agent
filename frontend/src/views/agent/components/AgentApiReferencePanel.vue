<template>
  <div class="api-ref-panel" data-testid="agent-api-reference-panel">
    <div class="api-ref-head">
      <div>
        <h3 class="api-ref-title">{{ $t('agentEditor.apiReference.title') }}</h3>
        <p class="api-ref-desc">{{ $t('agentEditor.apiReference.desc') }}</p>
      </div>
      <t-tag size="small" theme="primary" variant="light">OpenAI Compatible</t-tag>
    </div>

    <div v-if="loading" class="api-ref-loading">
      <t-loading size="small" />
      <span>{{ $t('common.loading') }}</span>
    </div>

    <div v-else-if="doc" class="api-ref-body">
      <div class="api-ref-kv">
        <div class="api-ref-row">
          <span class="api-ref-key">{{ $t('agentEditor.apiReference.endpoint') }}</span>
          <code class="api-ref-val">{{ doc.endpoint }}</code>
          <t-button size="small" variant="text" @click="copyText(doc.endpoint)">
            {{ $t('common.copy') }}
          </t-button>
        </div>
        <div class="api-ref-row">
          <span class="api-ref-key">{{ $t('agentEditor.apiReference.model') }}</span>
          <code class="api-ref-val">{{ doc.model }}</code>
          <t-button size="small" variant="text" @click="copyText(doc.model)">
            {{ $t('common.copy') }}
          </t-button>
        </div>
        <div class="api-ref-row">
          <span class="api-ref-key">{{ $t('agentEditor.apiReference.rateLimit') }}</span>
          <span class="api-ref-text">{{ doc.rate_limit }}</span>
        </div>
      </div>

      <t-tabs v-model="snippetTab" size="small">
        <t-tab-panel value="curl" label="cURL">
          <div class="api-ref-code-wrap">
            <pre class="api-ref-code">{{ doc.curl_example }}</pre>
            <t-button size="small" variant="outline" @click="copyText(doc.curl_example)">
              {{ $t('common.copy') }}
            </t-button>
          </div>
        </t-tab-panel>
        <t-tab-panel value="stream" label="SSE Stream">
          <div class="api-ref-code-wrap">
            <pre class="api-ref-code">{{ doc.stream_example }}</pre>
            <t-button size="small" variant="outline" @click="copyText(doc.stream_example)">
              {{ $t('common.copy') }}
            </t-button>
          </div>
        </t-tab-panel>
        <t-tab-panel value="python" label="Python OpenAI SDK">
          <div class="api-ref-code-wrap">
            <pre class="api-ref-code">{{ doc.python_example }}</pre>
            <t-button size="small" variant="outline" @click="copyText(doc.python_example)">
              {{ $t('common.copy') }}
            </t-button>
          </div>
        </t-tab-panel>
      </t-tabs>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { getS2S4PolishCopy } from '@/i18n/s2s4PolishCopy'
import { getAgentAPIReference, type AgentAPIReferenceDoc } from '@/api/agentPromptAndPublish'

const props = defineProps<{
  agentId: string
}>()

const { locale } = useI18n()
const copy = computed(() => getS2S4PolishCopy(locale.value))

const loading = ref(false)
const doc = ref<AgentAPIReferenceDoc | null>(null)
const snippetTab = ref('curl')

async function loadDoc() {
  if (!props.agentId) return
  loading.value = true
  try {
    doc.value = await getAgentAPIReference(props.agentId)
  } catch {
    doc.value = null
  } finally {
    loading.value = false
  }
}

watch(() => props.agentId, () => { void loadDoc() }, { immediate: true })

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    MessagePlugin.success(copy.value.apiRef.copied)
  } catch {
    MessagePlugin.info(copy.value.apiRef.manualCopy)
  }
}
</script>

<style scoped>
.api-ref-panel {
  margin-top: 20px;
  padding: 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-secondarycontainer);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.api-ref-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.api-ref-title {
  margin: 0;
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.api-ref-desc {
  margin: 4px 0 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.api-ref-loading {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  padding: 12px 0;
}

.api-ref-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.api-ref-kv {
  display: flex;
  flex-direction: column;
  gap: 8px;
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-md);
  padding: 10px 12px;
}

.api-ref-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.api-ref-key {
  min-width: 78px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  font-weight: 600;
}

.api-ref-val {
  flex: 1;
  font-size: var(--app-text-xs);
  color: var(--td-brand-color);
  word-break: break-all;
}

.api-ref-text {
  flex: 1;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.api-ref-code-wrap {
  padding-top: 8px;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 8px;
}

.api-ref-code {
  width: 100%;
  margin: 0;
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-border);
  font-size: var(--app-text-xs);
  line-height: 1.5;
  overflow-x: auto;
  color: var(--td-text-color-primary);
}
</style>
