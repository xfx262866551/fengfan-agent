<template>
  <div class="pv-panel" data-testid="agent-prompt-version-panel">
    <div class="pv-header">
      <div>
        <h3 class="pv-title">{{ $t('agentEditor.promptVersions.title') }}</h3>
        <p class="pv-desc">{{ $t('agentEditor.promptVersions.desc') }}</p>
      </div>
      <div class="pv-create-bar">
        <t-input
          v-model="versionNote"
          size="small"
          class="pv-note-input"
          :disabled="isReadOnly"
          :placeholder="$t('agentEditor.promptVersions.notePlaceholder')"
        />
        <t-button
          theme="primary"
          size="small"
          :loading="creating"
          :disabled="isReadOnly || !currentPrompt?.trim()"
          @click="handleCreateVersion"
        >
          <template #icon><t-icon name="add" /></template>
          {{ $t('agentEditor.promptVersions.saveSnapshot') }}
        </t-button>
      </div>
    </div>

    <div v-if="loading" class="pv-empty">
      <t-loading size="small" />
      <span>{{ $t('common.loading') }}</span>
    </div>

    <div v-else-if="versions.length === 0" class="pv-empty">
      {{ $t('agentEditor.promptVersions.empty') }}
    </div>

    <template v-else>
      <t-alert v-if="abEnabled" theme="warning" style="margin-bottom: 12px;">
        <template #message>
          当前线上提示词由 A/B 实验分流接管（对照组 v{{ abControl }} vs 实验组 v{{ abVariant }}）。若需直接切换单一线上生效版本，请先关闭下方 A/B 实验开关。
        </template>
      </t-alert>
      <t-alert v-else-if="activeVersion && activeVersion > 0" theme="info" style="margin-bottom: 12px;">
        <template #message>
          当前线上生效版本为 v{{ activeVersion }}。上方提示词输入框仅用于编辑新版本快照草稿，点击「保存快照」并「设为生效」后才会更新线上提示词。
        </template>
      </t-alert>
      <div class="pv-list">
        <div
          v-for="item in versions"
          :key="item.id"
          class="pv-item"
          :class="{ 'is-active': activeVersion === item.version_number }"
        >
          <div class="pv-item-top">
            <div class="pv-item-meta">
              <t-tag size="small" theme="primary" variant="light">v{{ item.version_number }}</t-tag>
              <t-tag v-if="activeVersion === item.version_number" size="small" theme="success" variant="light">
                {{ $t('agentEditor.promptVersions.activeBadge') }}
              </t-tag>
              <span class="pv-item-note">{{ item.description || $t('agentEditor.promptVersions.noNote') }}</span>
              <span class="pv-item-time">{{ formatTime(item.created_at) }}</span>
            </div>
            <div class="pv-item-actions">
              <t-button size="small" variant="text" @click="$emit('apply-prompt', item.content)">
                {{ $t('agentEditor.promptVersions.loadIntoEditor') }}
              </t-button>
              <t-button
                v-if="activeVersion !== item.version_number"
                size="small"
                variant="outline"
                :disabled="isReadOnly || abEnabled"
                :loading="activatingVersion === item.version_number"
                @click="handleActivate(item.version_number)"
              >
                {{ $t('agentEditor.promptVersions.setActive') }}
              </t-button>
            </div>
          </div>
          <pre class="pv-item-preview">{{ item.content }}</pre>
        </div>
      </div>

      <!-- A/B Test Split Config -->
      <div class="pv-ab-card">
        <div class="pv-ab-head">
          <div>
            <div class="pv-ab-title">{{ $t('agentEditor.promptVersions.abTitle') }}</div>
            <div class="pv-ab-hint">{{ $t('agentEditor.promptVersions.abHint') }}</div>
          </div>
          <t-switch v-model="abEnabled" :disabled="isReadOnly" @change="handleToggleAB" />
        </div>

        <div v-if="abEnabled" class="pv-ab-form">
          <div class="pv-ab-grid">
            <div class="pv-field">
              <label class="pv-label">{{ $t('agentEditor.promptVersions.controlVersion') }}</label>
              <t-select v-model="abControl" size="small" :disabled="isReadOnly" :options="versionOptions" />
            </div>
            <div class="pv-field">
              <label class="pv-label">{{ $t('agentEditor.promptVersions.variantVersion') }}</label>
              <t-select v-model="abVariant" size="small" :disabled="isReadOnly" :options="versionOptions" />
            </div>
            <div class="pv-field">
              <label class="pv-label">
                {{ $t('agentEditor.promptVersions.splitRatio') }}: {{ Math.round(abSplit * 100) }}%
              </label>
              <t-slider v-model="abSplitPercent" :disabled="isReadOnly" :min="0" :max="100" :step="5" />
            </div>
          </div>
          <div class="pv-ab-footer">
            <span class="pv-ab-summary">
              Control v{{ abControl }} ({{ 100 - abSplitPercent }}%) / Variant v{{ abVariant }} ({{ abSplitPercent }}%) · Langfuse `prompt_variant`
            </span>
            <t-button theme="primary" size="small" :disabled="isReadOnly" :loading="savingAB" @click="handleSaveAB">
              {{ $t('agentEditor.promptVersions.saveAB') }}
            </t-button>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import {
  createAgentPromptVersion,
  getAgentABTest,
  listAgentPromptVersions,
  setActiveAgentPromptVersion,
  setAgentABTest,
  validateABTestDraft,
  type AgentPromptVersion,
} from '@/api/agentPromptAndPublish'

const props = defineProps<{
  agentId: string
  currentPrompt: string
  readOnly?: boolean
}>()

const authStore = useAuthStore()
const isReadOnly = computed(
  () => Boolean(props.readOnly) || (!authStore.hasRole('contributor') && !authStore.isCompanyAdmin),
)

defineEmits<{
  (e: 'apply-prompt', content: string): void
}>()

const loading = ref(false)
const creating = ref(false)
const savingAB = ref(false)
const activatingVersion = ref<number | null>(null)
const versions = ref<AgentPromptVersion[]>([])
const activeVersion = ref<number | null>(null)
const versionNote = ref('')

const abEnabled = ref(false)
const abControl = ref<number>(1)
const abVariant = ref<number>(1)
const abSplitPercent = ref<number>(20)
const abSplit = computed(() => Math.max(0, Math.min(1, abSplitPercent.value / 100)))

const versionOptions = computed(() =>
  versions.value.map((v) => ({
    label: `v${v.version_number}${v.description ? ` · ${v.description}` : ''}`,
    value: v.version_number,
  })),
)

async function loadAll() {
  if (!props.agentId) return
  loading.value = true
  try {
    const [listRes, abRes] = await Promise.all([
      listAgentPromptVersions(props.agentId),
      getAgentABTest(props.agentId).catch(() => null),
    ])
    versions.value = listRes.versions
    activeVersion.value = listRes.activeVersion
    if (abRes && abRes.control > 0 && abRes.variant > 0) {
      abEnabled.value = true
      abControl.value = abRes.control
      abVariant.value = abRes.variant
      abSplitPercent.value = Math.round(abRes.split * 100)
    } else {
      abEnabled.value = false
      if (versions.value.length > 0) {
        abControl.value = versions.value[versions.value.length - 1].version_number
        abVariant.value = versions.value[0].version_number
      }
    }
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || '加载 Prompt 版本失败')
  } finally {
    loading.value = false
  }
}

watch(() => props.agentId, () => { void loadAll() }, { immediate: true })

async function handleCreateVersion() {
  const content = (props.currentPrompt || '').trim()
  if (!content) {
    MessagePlugin.warning('请先在上方填写系统提示词内容')
    return
  }
  creating.value = true
  try {
    const created = await createAgentPromptVersion(props.agentId, {
      content,
      description: versionNote.value.trim(),
    })
    versionNote.value = ''
    MessagePlugin.success(`已保存不可变版本 v${created.version_number}`)
    await loadAll()
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || '保存版本失败')
  } finally {
    creating.value = false
  }
}

async function handleActivate(versionNumber: number) {
  activatingVersion.value = versionNumber
  try {
    await setActiveAgentPromptVersion(props.agentId, versionNumber)
    activeVersion.value = versionNumber
    MessagePlugin.success(`已切换当前生产版本为 v${versionNumber}`)
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || '切换活跃版本失败')
  } finally {
    activatingVersion.value = null
  }
}

async function handleToggleAB(enabled: any) {
  if (!enabled) {
    savingAB.value = true
    try {
      await setAgentABTest(props.agentId, null)
      MessagePlugin.success('已关闭 A/B 测试，恢复使用活跃版本')
    } catch (err: any) {
      MessagePlugin.error(err?.error || err?.message || '关闭 A/B 测试失败')
      abEnabled.value = true
    } finally {
      savingAB.value = false
    }
  } else if (versions.value.length > 0) {
    abControl.value = activeVersion.value || versions.value[versions.value.length - 1].version_number
    abVariant.value = versions.value[0].version_number
  }
}

async function handleSaveAB() {
  const draft = { control: abControl.value, variant: abVariant.value, split: abSplit.value }
  const validationErr = validateABTestDraft(draft, versions.value.map((v) => v.version_number))
  if (validationErr) {
    MessagePlugin.warning(validationErr)
    return
  }
  savingAB.value = true
  try {
    await setAgentABTest(props.agentId, draft)
    MessagePlugin.success(`A/B 流量分割已保存（Variant v${draft.variant} 占 ${abSplitPercent.value}%）`)
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || '保存 A/B 配置失败')
  } finally {
    savingAB.value = false
  }
}

function formatTime(iso: string): string {
  return iso ? new Date(iso).toLocaleString() : ''
}
</script>

<style scoped>
.pv-panel {
  margin-top: 20px;
  padding: 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-secondarycontainer);
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.pv-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.pv-title {
  margin: 0;
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.pv-desc {
  margin: 4px 0 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.pv-create-bar {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pv-note-input {
  width: 190px;
}

.pv-empty {
  padding: 18px 0;
  text-align: center;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
}

.pv-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  max-height: 260px;
  overflow-y: auto;
}

.pv-item {
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.pv-item.is-active {
  border-color: var(--td-success-color);
}

.pv-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.pv-item-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.pv-item-note {
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.pv-item-time {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.pv-item-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.pv-item-preview {
  margin: 0;
  padding: 8px 10px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-xs);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
  white-space: pre-wrap;
  max-height: 92px;
  overflow-y: auto;
}

.pv-ab-card {
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.pv-ab-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.pv-ab-title {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.pv-ab-hint {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  margin-top: 2px;
}

.pv-ab-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.pv-ab-grid {
  display: grid;
  grid-template-columns: 1fr 1fr 1.2fr;
  gap: 12px;
  align-items: end;
}

.pv-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.pv-label {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  font-weight: 500;
}

.pv-ab-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.pv-ab-summary {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}
</style>
