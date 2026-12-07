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

    <div v-if="isReadOnly" class="pv-readonly-banner">
      {{ copy.promptVersions.readOnlyOwnerNote }}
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
          {{ fmtPolish(copy.promptVersions.abBanner, { control: abControl, variant: abVariant }) }}
        </template>
      </t-alert>
      <t-alert v-else-if="activeVersion && activeVersion > 0" theme="info" style="margin-bottom: 12px;">
        <template #message>
          {{ fmtPolish(copy.promptVersions.activeBanner, { version: activeVersion }) }}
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
              <t-tag
                v-else-if="versionGateMap[item.version_number]?.gate_enabled"
                size="small"
                variant="light"
                :theme="versionGateMap[item.version_number]?.passed ? 'success' : versionGateMap[item.version_number]?.reason === 'missing_eval_run' ? 'warning' : 'danger'"
              >
                {{ formatGateBadge(versionGateMap[item.version_number]!) }}
              </t-tag>
              <span class="pv-item-note">{{ item.description || $t('agentEditor.promptVersions.noNote') }}</span>
              <span class="pv-item-time">{{ formatTime(item.created_at) }}</span>
            </div>
            <div class="pv-item-actions">
              <t-button
                v-if="activeVersion && activeVersion !== item.version_number"
                size="small"
                variant="text"
                @click="toggleDiff(item.version_number)"
              >
                {{
                  diffVersion === item.version_number
                    ? copy.promptVersions.hideDiff
                    : fmtPolish(copy.promptVersions.diffVsActive, { version: activeVersion })
                }}
              </t-button>
              <t-button
                v-if="item.content.length > 160 || item.content.includes('\n')"
                size="small"
                variant="text"
                @click="toggleExpand(item.version_number)"
              >
                {{
                  expandedVersions[item.version_number]
                    ? copy.promptVersions.collapseFull
                    : copy.promptVersions.expandFull
                }}
              </t-button>
              <t-button size="small" variant="text" :disabled="isReadOnly" @click="$emit('apply-prompt', item.content)">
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

          <div v-if="diffVersion === item.version_number && activePromptContent !== null" class="pv-diff-box">
            <div
              v-for="(line, idx) in getVersionDiffLines(item.content)"
              :key="idx"
              class="pv-diff-line"
              :class="`pv-diff-line--${line.type}`"
            >
              <span class="pv-diff-sign">{{ line.type === 'add' ? '+' : line.type === 'del' ? '-' : ' ' }}</span>
              <span>{{ line.text || ' ' }}</span>
            </div>
          </div>
          <pre
            v-else
            class="pv-item-preview"
            :class="{ 'is-expanded': Boolean(expandedVersions[item.version_number]) }"
          >{{ item.content }}</pre>
        </div>
      </div>

      <!-- A/B Test Split Config -->
      <div class="pv-ab-card">
        <div class="pv-ab-head">
          <div>
            <div class="pv-ab-title">{{ $t('agentEditor.promptVersions.abTitle') }}</div>
            <div class="pv-ab-hint">{{ $t('agentEditor.promptVersions.abHint') }}</div>
          </div>
          <t-switch v-model="abEnabled" :disabled="isReadOnly || versions.length < 2" @change="handleToggleAB" />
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
              <t-slider v-model="abSplitPercent" :disabled="isReadOnly" :min="5" :max="50" :step="5" />
            </div>
          </div>
          <div class="pv-ab-footer">
            <span class="pv-ab-summary">
              Control v{{ abControl }} ({{ 100 - abSplitPercent }}%) / Variant v{{ abVariant }} ({{ abSplitPercent }}%) · Langfuse `prompt_variant`
            </span>
            <div class="pv-ab-btns">
              <t-button
                theme="success"
                variant="outline"
                size="small"
                :disabled="isReadOnly"
                :loading="promotingAB"
                @click="handlePromoteVariant"
              >
                {{ fmtPolish(copy.promptVersions.promoteVariantBtn, { variant: abVariant }) }}
              </t-button>
              <t-button theme="primary" size="small" :disabled="isReadOnly" :loading="savingAB" @click="handleSaveAB">
                {{ $t('agentEditor.promptVersions.saveAB') }}
              </t-button>
            </div>
          </div>
        </div>
      </div>
    </template>

    <ReleaseGateBlockedDialog
      :visible="Boolean(blockedGateVerdict)"
      :verdict="blockedGateVerdict"
      @close="blockedGateVerdict = null"
      @navigate-eval="emit('close-modal')"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { fmtAgentOps, getAgentOpsCopy } from '@/i18n/agentOpsCopy'
import { fmtPolish, getS2S4PolishCopy } from '@/i18n/s2s4PolishCopy'
import { computePromptLineDiff, type PromptDiffLine } from '@/utils/promptDiff'
import ReleaseGateBlockedDialog from '@/components/ReleaseGateBlockedDialog.vue'
import type { ReleaseGateVerdict } from '@/api/eval'
import {
  createAgentPromptVersion,
  getAgentABTest,
  listAgentPromptVersions,
  previewAgentPromptReleaseGate,
  setActiveAgentPromptVersion,
  setAgentABTest,
  validateABTestDraft,
  type AgentPromptVersion,
} from '@/api/agentPromptAndPublish'

const props = defineProps<{
  agentId: string
  createdBy?: string
  currentPrompt: string
  readOnly?: boolean
}>()

const { locale } = useI18n()
const authStore = useAuthStore()
const copy = computed(() => getS2S4PolishCopy(locale.value))
const opsCopy = computed(() => getAgentOpsCopy(locale.value))
const versionGateMap = reactive<Record<number, ReleaseGateVerdict>>({})
const blockedGateVerdict = ref<ReleaseGateVerdict | null>(null)

function formatGateBadge(v: ReleaseGateVerdict): string {
  if (v.passed) return opsCopy.value.gate.badgeReady
  if (v.reason === 'safety_below_100') {
    return fmtAgentOps(opsCopy.value.gate.badgeBlockedSafety, { score: v.safety_score.toFixed(0) })
  }
  if (v.reason === 'case_regressions') {
    return fmtAgentOps(opsCopy.value.gate.badgeBlockedRegressions, { count: v.regressions?.length || 0 })
  }
  return opsCopy.value.gate.badgeMissingEval
}

const canManageAgent = computed(() => {
  if (authStore.hasRole('admin') || authStore.isCompanyAdmin) return true
  if (!authStore.hasRole('contributor')) return false
  if (!props.createdBy) return true
  return props.createdBy === authStore.currentUserId
})

const isReadOnly = computed(() => Boolean(props.readOnly) || !canManageAgent.value)

let gateBadgeEpoch = 0

async function refreshGateBadges() {
  if (isReadOnly.value) return
  const targetAgentId = props.agentId
  const epoch = ++gateBadgeEpoch
  for (const k of Object.keys(versionGateMap)) {
    delete versionGateMap[Number(k)]
  }
  if (!targetAgentId || versions.value.length === 0) return
  await Promise.all(
    versions.value.slice(0, 12).map(async (item) => {
      try {
        const verdict = await previewAgentPromptReleaseGate(targetAgentId, item.version_number)
        if (epoch === gateBadgeEpoch && props.agentId === targetAgentId) {
          versionGateMap[item.version_number] = verdict
        }
      } catch {
        // Ignore preview error when gate is unconfigured
      }
    }),
  )
}

const emit = defineEmits<{
  (e: 'apply-prompt', content: string): void
  (e: 'close-modal'): void
}>()

const loading = ref(false)
const creating = ref(false)
const savingAB = ref(false)
const promotingAB = ref(false)
const activatingVersion = ref<number | null>(null)
const versions = ref<AgentPromptVersion[]>([])
const activeVersion = ref<number | null>(null)
const versionNote = ref('')
const diffVersion = ref<number | null>(null)
const expandedVersions = reactive<Record<number, boolean>>({})

const activePromptContent = computed<string | null>(() => {
  if (!activeVersion.value) return null
  const found = versions.value.find((v) => v.version_number === activeVersion.value)
  return found ? found.content : null
})

function toggleDiff(vNum: number) {
  diffVersion.value = diffVersion.value === vNum ? null : vNum
}

function toggleExpand(vNum: number) {
  expandedVersions[vNum] = !expandedVersions[vNum]
}

function getVersionDiffLines(candidateContent: string): PromptDiffLine[] {
  return computePromptLineDiff(activePromptContent.value || '', candidateContent)
}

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
    void refreshGateBadges()
    if (abRes && abRes.control > 0 && abRes.variant > 0 && abRes.control !== abRes.variant) {
      abEnabled.value = true
      abControl.value = abRes.control
      abVariant.value = abRes.variant
      abSplitPercent.value = Math.min(50, Math.max(5, Math.round(abRes.split * 100)))
    } else {
      abEnabled.value = false
      if (versions.value.length >= 2) {
        abControl.value = versions.value[versions.value.length - 1].version_number
        abVariant.value = versions.value[0].version_number
      } else if (versions.value.length === 1) {
        abControl.value = versions.value[0].version_number
        abVariant.value = versions.value[0].version_number
      }
    }
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.promptVersions.loadFailed)
  } finally {
    loading.value = false
  }
}

watch(
  () => props.agentId,
  () => {
    for (const k of Object.keys(versionGateMap)) {
      delete versionGateMap[Number(k)]
    }
    diffVersion.value = null
    void loadAll()
  },
  { immediate: true },
)

async function handleCreateVersion() {
  const content = (props.currentPrompt || '').trim()
  if (!content) {
    MessagePlugin.warning(copy.value.promptVersions.emptyPromptWarn)
    return
  }
  creating.value = true
  try {
    const created = await createAgentPromptVersion(props.agentId, {
      content,
      description: versionNote.value.trim(),
    })
    versionNote.value = ''
    MessagePlugin.success(fmtPolish(copy.value.promptVersions.savedSnapshot, { version: created.version_number }))
    await loadAll()
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.promptVersions.saveFailed)
  } finally {
    creating.value = false
  }
}

async function handleActivate(versionNumber: number) {
  activatingVersion.value = versionNumber
  try {
    await setActiveAgentPromptVersion(props.agentId, versionNumber)
    activeVersion.value = versionNumber
    diffVersion.value = null
    const target = versions.value.find((v) => v.version_number === versionNumber)
    if (target) emit('apply-prompt', target.content)
    MessagePlugin.success(fmtPolish(copy.value.promptVersions.activatedOk, { version: versionNumber }))
    void refreshGateBadges()
  } catch (err: any) {
    if (err?.status === 409 && err?.gate_result) {
      blockedGateVerdict.value = err.gate_result
      return
    }
    MessagePlugin.error(err?.error || err?.message || copy.value.promptVersions.activateFailed)
  } finally {
    activatingVersion.value = null
  }
}

async function handleToggleAB(enabled: any) {
  if (!enabled) {
    savingAB.value = true
    try {
      await setAgentABTest(props.agentId, null)
      MessagePlugin.success(copy.value.promptVersions.abClosedOk)
    } catch (err: any) {
      MessagePlugin.error(err?.error || err?.message || copy.value.promptVersions.abCloseFailed)
      abEnabled.value = true
    } finally {
      savingAB.value = false
    }
  } else if (versions.value.length > 0) {
    abControl.value = activeVersion.value || versions.value[versions.value.length - 1].version_number
    abVariant.value = versions.value[0].version_number
  }
}

async function handlePromoteVariant() {
  if (isReadOnly.value || !abVariant.value) return
  promotingAB.value = true
  try {
    const targetVer = abVariant.value
    const res = await setAgentABTest(props.agentId, null, targetVer)
    abEnabled.value = false
    activeVersion.value = res.activeVersion ?? targetVer
    diffVersion.value = null
    const promoted = versions.value.find((v) => v.version_number === activeVersion.value)
    if (promoted) emit('apply-prompt', promoted.content)
    MessagePlugin.success(fmtPolish(copy.value.promptVersions.promotedOk, { version: activeVersion.value }))
    void refreshGateBadges()
  } catch (err: any) {
    if (err?.status === 409 && err?.gate_result) {
      blockedGateVerdict.value = err.gate_result
      return
    }
    MessagePlugin.error(err?.error || err?.message || copy.value.promptVersions.activateFailed)
  } finally {
    promotingAB.value = false
  }
}

async function handleSaveAB() {
  const draft = { control: abControl.value, variant: abVariant.value, split: abSplit.value }
  const validationErr = validateABTestDraft(
    draft,
    versions.value.map((v) => v.version_number),
    {
      invalidControl: copy.value.promptVersions.invalidControl,
      invalidVariant: copy.value.promptVersions.invalidVariant,
      sameVersion: copy.value.promptVersions.sameVersion,
      invalidSplit: copy.value.promptVersions.invalidSplit,
    },
  )
  if (validationErr) {
    MessagePlugin.warning(validationErr)
    return
  }
  savingAB.value = true
  try {
    await setAgentABTest(props.agentId, draft)
    MessagePlugin.success(
      fmtPolish(copy.value.promptVersions.abSavedOk, { variant: draft.variant, percent: abSplitPercent.value }),
    )
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.promptVersions.abSaveFailed)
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

.pv-item-preview.is-expanded {
  max-height: 360px;
}

.pv-readonly-banner {
  padding: 8px 12px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-border);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.pv-diff-box {
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-secondarycontainer);
  max-height: 240px;
  overflow-y: auto;
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-xs);
  line-height: 1.5;
}

.pv-diff-line {
  display: flex;
  gap: 8px;
  padding: 2px 10px;
  white-space: pre-wrap;
  word-break: break-word;
}

.pv-diff-line--add {
  background: color-mix(in srgb, var(--td-success-color) 14%, transparent);
  color: var(--td-success-color);
}

.pv-diff-line--del {
  background: color-mix(in srgb, var(--td-error-color) 14%, transparent);
  color: var(--td-error-color);
}

.pv-diff-sign {
  flex-shrink: 0;
  width: 12px;
  user-select: none;
  font-weight: 600;
}

.pv-ab-btns {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pv-ab-summary {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}
</style>
