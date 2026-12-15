<template>
  <t-drawer
    :visible="visible"
    :header="t('promptTemplateSettings.history.title')"
    :footer="false"
    size="min(640px, 100vw)"
    :z-index="2700"
    @update:visible="handleVisibilityChange"
  >
    <div class="template-history" :aria-busy="loading">
      <h3 v-if="template">{{ template.title }}</h3>
      <t-loading :loading="loading && versions.length === 0" size="small">
        <div v-if="!loading && versions.length === 0" class="history-empty">
          {{ loadError ? t('promptTemplateSettings.history.loadFailed') : t('promptTemplateSettings.history.empty') }}
        </div>
        <article v-for="snapshot in versions" :key="snapshot.id" class="history-version" :data-version="snapshot.version">
          <div class="history-tags">
            <t-tag theme="primary" variant="light">v{{ snapshot.version }}</t-tag>
            <t-tag v-if="snapshot.version === currentVersion" theme="success" variant="light">
              {{ t('promptTemplateSettings.history.currentTag') }}
            </t-tag>
            <t-tag variant="light">{{ operationLabel(snapshot.operation) }}</t-tag>
            <span v-if="snapshot.operation === 'rollback' && snapshot.restored_from_version != null">
              {{ t('promptTemplateSettings.history.restoredFrom', { version: snapshot.restored_from_version }) }}
            </span>
          </div>
          <div class="history-meta">
            <span>{{ snapshot.actor_name || t('promptTemplateSettings.history.actorUnknown') }}</span>
            <time :datetime="snapshot.created_at">{{ formatTime(snapshot.created_at) }}</time>
          </div>
          <h4>{{ snapshot.title }}</h4>
          <div class="history-tags">
            <span>{{ t('promptTemplateSettings.fieldGroup') }}: {{ snapshot.group_name || '—' }}</span>
            <t-tag :theme="snapshot.enabled ? 'success' : 'default'" variant="light" size="small">
              {{ snapshot.enabled ? t('promptTemplateSettings.enabled') : t('promptTemplateSettings.disabled') }}
            </t-tag>
          </div>
          <div v-if="snapshot.variables?.length" class="history-tags history-variables">
            <t-tag v-for="variable in snapshot.variables" :key="variable" size="small" variant="light">{{ variable }}</t-tag>
          </div>
          <pre class="history-body">{{ snapshot.body }}</pre>
          <t-popconfirm
            v-if="canRollback && snapshot.version !== currentVersion"
            :key="`${snapshot.id}:${currentVersion}`"
            :disabled="rollingBack || loading"
            :content="t('promptTemplateSettings.history.rollbackConfirm', { version: snapshot.version })"
            :confirm-btn="{ content: t('promptTemplateSettings.history.rollbackBtn'), disabled: rollingBack || loading }"
            :cancel-btn="t('common.cancel')"
            @confirm="rollback(snapshot)"
          >
            <t-button
              variant="outline"
              size="small"
              :disabled="rollingBack || loading"
              :loading="rollbackVersion === snapshot.version"
            >
              {{ t('promptTemplateSettings.history.rollbackBtn') }}
            </t-button>
          </t-popconfirm>
        </article>
      </t-loading>
      <t-button
        v-if="hasMore"
        class="history-load-more"
        variant="outline"
        :loading="loading"
        :disabled="loading || rollingBack"
        @click="loadVersions(true)"
      >
        {{ t('promptTemplateSettings.history.loadMore') }}
      </t-button>
    </div>
  </t-drawer>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  listPromptTemplateVersions,
  rollbackPromptTemplateVersion,
  type PromptTemplate,
  type PromptTemplateVersion,
} from '@/api/prompt-template'

const props = defineProps<{
  visible: boolean
  tenantId: number | string | null
  template: PromptTemplate | null
}>()
const emit = defineEmits<{
  'update:visible': [visible: boolean]
  'rolled-back': [template: PromptTemplate]
}>()
const { t, locale } = useI18n()
const versions = ref<PromptTemplateVersion[]>([])
const currentVersion = ref(1)
const canRollback = ref(false)
const hasMore = ref(false)
const nextBeforeVersion = ref<number | null>(null)
const loading = ref(false)
const loadError = ref(false)
const rollingBack = ref(false)
const rollbackVersion = ref<number | null>(null)
let generation = 0
let requestId = 0
let closed = false

function reset() {
  ++generation
  ++requestId
  versions.value = []
  currentVersion.value = props.template?.current_version ?? 1
  canRollback.value = false
  hasMore.value = false
  nextBeforeVersion.value = null
  loading.value = false
  loadError.value = false
  rollingBack.value = false
  rollbackVersion.value = null
}

function isActive(epoch: number, tenantId: number | string, templateId: string) {
  return epoch === generation && !closed && props.visible
    && tenantId === props.tenantId && templateId === props.template?.id
}

async function loadVersions(more = false) {
  const tenantId = props.tenantId
  const templateId = props.template?.id
  if (closed || !props.visible || !tenantId || !templateId || loading.value) return
  if (more && (!hasMore.value || nextBeforeVersion.value == null)) return
  const epoch = generation
  const request = ++requestId
  loading.value = true
  loadError.value = false
  try {
    const response = await listPromptTemplateVersions(tenantId, templateId, {
      limit: 20,
      ...(more ? { before_version: nextBeforeVersion.value! } : {}),
    })
    if (request !== requestId || !isActive(epoch, tenantId, templateId)) return
    if (!response.success || response.data.template_id !== templateId) throw new Error('Invalid version history response')
    const data = response.data
    const merged = new Map<number, PromptTemplateVersion>()
    for (const snapshot of [...(more ? versions.value : []), ...(data.versions ?? [])]) {
      merged.set(snapshot.version, snapshot)
    }
    versions.value = [...merged.values()].sort((a, b) => b.version - a.version)
    currentVersion.value = data.current_version
    canRollback.value = data.can_rollback
    hasMore.value = data.has_more
    nextBeforeVersion.value = data.next_before_version
  } catch {
    if (request !== requestId || !isActive(epoch, tenantId, templateId)) return
    loadError.value = true
    MessagePlugin.error(t('promptTemplateSettings.history.loadFailed'))
  } finally {
    if (request === requestId && isActive(epoch, tenantId, templateId)) loading.value = false
  }
}

async function rollback(snapshot: PromptTemplateVersion) {
  const tenantId = props.tenantId
  const templateId = props.template?.id
  if (closed || !props.visible || !tenantId || !templateId || rollingBack.value || loading.value
    || !canRollback.value || snapshot.version === currentVersion.value) return
  const epoch = generation
  rollingBack.value = true
  rollbackVersion.value = snapshot.version
  try {
    const response = await rollbackPromptTemplateVersion(tenantId, templateId, snapshot.version, currentVersion.value)
    if (!isActive(epoch, tenantId, templateId)) return
    if (!response.success) throw new Error('Rollback failed')
    const nextVersion = response.data.current_version ?? currentVersion.value + 1
    MessagePlugin.success(t('promptTemplateSettings.history.rollbackSuccess', { version: nextVersion }))
    currentVersion.value = nextVersion
    canRollback.value = false
    emit('rolled-back', response.data)
    await loadVersions()
  } catch (err: any) {
    if (!isActive(epoch, tenantId, templateId)) return
    if ((err?.$httpStatus ?? err?.status ?? err?.response?.status) === 409) {
      MessagePlugin.warning(t('promptTemplateSettings.history.rollbackConflict'))
      // Do not permit another write if refreshing authoritative history fails.
      canRollback.value = false
      await loadVersions()
    } else {
      MessagePlugin.error(t('promptTemplateSettings.history.rollbackFailed'))
    }
  } finally {
    if (isActive(epoch, tenantId, templateId)) {
      rollingBack.value = false
      rollbackVersion.value = null
    }
  }
}

function handleVisibilityChange(visible: boolean) {
  if (!visible) {
    closed = true
    reset()
  }
  emit('update:visible', visible)
}

function operationLabel(operation: PromptTemplateVersion['operation']) {
  const keys = {
    baseline: 'opBaseline', create: 'opCreate', update: 'opUpdate', rollback: 'opRollback',
  } as const
  return t(`promptTemplateSettings.history.${keys[operation]}`)
}

function formatTime(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(locale.value)
}

watch(() => [props.visible, props.tenantId, props.template?.id], () => {
  closed = !props.visible
  reset()
  if (props.visible) void loadVersions()
}, { immediate: true, flush: 'sync' })

onBeforeUnmount(() => {
  closed = true
  reset()
})
</script>

<style scoped lang="less">
.template-history { min-width: 0; }
.history-version {
  padding: 16px 0;
  border-bottom: 1px solid var(--td-component-border);
  h4 { margin: 12px 0 8px; overflow-wrap: anywhere; }
}
.history-tags { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.history-meta {
  display: flex; flex-wrap: wrap; gap: 12px; margin-top: 8px;
  color: var(--td-text-color-secondary); font-size: var(--app-text-sm);
}
.history-variables { margin-top: 8px; }
.history-body {
  max-height: 240px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere;
  padding: 12px; background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-sm); font-family: inherit;
}
.history-empty { padding: 32px 0; text-align: center; color: var(--td-text-color-secondary); }
.history-load-more { margin-top: 16px; }
</style>
