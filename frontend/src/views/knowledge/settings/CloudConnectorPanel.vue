<template>
  <section class="cloud-connector-panel">
    <div class="cloud-connector-panel__head">
      <div class="cloud-connector-panel__titles">
        <h3 class="cloud-connector-panel__title">{{ t('cloudConnector.title') }}</h3>
        <p class="cloud-connector-panel__desc">{{ t('cloudConnector.subtitle') }}</p>
      </div>
      <div class="cloud-connector-panel__actions">
        <t-button variant="outline" size="small" :loading="loading" @click="loadConnectors()">
          <template #icon><t-icon name="refresh" /></template>
          {{ t('cloudConnector.refreshBtn') }}
        </t-button>
        <t-button v-if="canManage" theme="primary" size="small" @click="openCreateDialog">
          <template #icon><t-icon name="add" /></template>
          {{ t('cloudConnector.createBtn') }}
        </t-button>
      </div>
    </div>

    <t-loading :loading="loading" size="small">
      <div v-if="!loading && connectors.length === 0" class="cloud-connector-panel__empty">
        <t-empty :description="t('cloudConnector.empty')" />
      </div>

      <div v-else class="cloud-connector-list">
        <article
          v-for="item in connectors"
          :key="item.id"
          class="cloud-connector-card"
          :class="{ 'is-disabled': !item.enabled }"
        >
          <div class="cloud-connector-card__top">
            <div class="cloud-connector-card__identity">
              <t-tag size="small" variant="light" :theme="providerTheme(item.provider)">
                {{ providerLabel(item.provider) }}
              </t-tag>
              <strong class="cloud-connector-card__name" :title="item.name">{{ item.name }}</strong>
              <t-tag v-if="item.has_credentials" size="small" variant="outline" theme="success">
                {{ t('cloudConnector.credentialSaved') }}
              </t-tag>
            </div>

            <div class="cloud-connector-card__controls">
              <t-switch
                v-if="canManage"
                :value="item.enabled"
                :loading="togglingIds.has(item.id)"
                :aria-label="t('cloudConnector.enableLabel')"
                @change="(val: boolean) => handleToggleEnabled(item, Boolean(val))"
              />
              <t-tag v-else size="small" variant="light" :theme="item.enabled ? 'success' : 'default'">
                {{ item.enabled ? t('cloudConnector.enabled') : t('cloudConnector.paused') }}
              </t-tag>

              <t-button
                v-if="canManage"
                variant="outline"
                size="small"
                theme="primary"
                :loading="syncingIds.has(item.id)"
                @click="handleSyncNow(item)"
              >
                <template #icon><t-icon name="cloud-download" /></template>
                {{ t('cloudConnector.syncNowBtn') }}
              </t-button>

              <t-button
                v-if="canManage"
                variant="text"
                size="small"
                @click="openEditDialog(item)"
              >
                {{ t('common.edit') }}
              </t-button>

              <t-popconfirm
                v-if="canManage"
                theme="danger"
                :content="t('cloudConnector.deleteConfirm', { name: item.name })"
                :confirm-btn="{ content: t('common.delete'), theme: 'danger' }"
                :cancel-btn="t('common.cancel')"
                @confirm="handleDelete(item)"
              >
                <t-button variant="text" theme="danger" size="small">
                  {{ t('common.delete') }}
                </t-button>
              </t-popconfirm>
            </div>
          </div>

          <div class="cloud-connector-card__meta">
            <span v-if="item.space_or_folder_id" class="cloud-connector-card__meta-item">
              {{ t('cloudConnector.spaceOrFolderLabel') }}: <code>{{ item.space_or_folder_id }}</code>
            </span>
            <span v-if="item.base_url" class="cloud-connector-card__meta-item">
              {{ t('cloudConnector.baseUrlLabel') }}: <code>{{ item.base_url }}</code>
            </span>
            <span class="cloud-connector-card__meta-item">
              {{ t('cloudConnector.intervalBadge', { mins: item.sync_interval_mins || 60 }) }}
            </span>
          </div>

          <div class="cloud-connector-card__status-row">
            <t-tag size="small" variant="light" :theme="syncStatusTheme(item.last_sync_status)">
              {{ syncStatusLabel(item.last_sync_status) }}
            </t-tag>
            <span class="cloud-connector-card__stat">
              {{ t('cloudConnector.syncedDocsCount', { count: item.last_synced_docs ?? 0 }) }}
            </span>
            <span v-if="item.last_synced_at" class="cloud-connector-card__stat">
              {{ t('cloudConnector.lastSyncedAt', { time: formatTime(item.last_synced_at) }) }}
            </span>
          </div>

          <p v-if="item.last_sync_error" class="cloud-connector-card__error">
            {{ item.last_sync_error }}
          </p>
        </article>
      </div>
    </t-loading>

    <t-dialog
      v-model:visible="dialogVisible"
      attach="body"
      :destroy-on-close="true"
      :z-index="2500"
      width="560px"
      :close-on-overlay-click="false"
      :header="editingId ? t('cloudConnector.dialogEditTitle') : t('cloudConnector.dialogCreateTitle')"
      :confirm-btn="{ content: t('common.save'), loading: saving }"
      :cancel-btn="t('common.cancel')"
      @confirm="handleSubmit"
    >
      <div class="cloud-connector-form">
        <div class="cloud-connector-form__row">
          <label class="cloud-connector-form__label required">{{ t('cloudConnector.providerLabel') }}</label>
          <t-select v-model="form.provider" :disabled="Boolean(editingId)">
            <t-option
              v-for="opt in providerOptions"
              :key="opt.value"
              :value="opt.value"
              :label="opt.label"
            />
          </t-select>
        </div>

        <div class="cloud-connector-form__row">
          <label class="cloud-connector-form__label required">{{ t('cloudConnector.nameLabel') }}</label>
          <t-input
            v-model="form.name"
            :maxlength="120"
            :placeholder="t('cloudConnector.namePlaceholder')"
          />
        </div>

        <div class="cloud-connector-form__row">
          <label class="cloud-connector-form__label">{{ t('cloudConnector.spaceOrFolderLabel') }}</label>
          <t-input
            v-model="form.space_or_folder_id"
            :placeholder="t('cloudConnector.spaceOrFolderPlaceholder')"
          />
        </div>

        <div class="cloud-connector-form__row">
          <label class="cloud-connector-form__label">
            {{ t('cloudConnector.baseUrlLabel') }}
            <span v-if="form.provider === 'confluence'" class="required-mark">*</span>
          </label>
          <t-input
            v-model="form.base_url"
            :placeholder="
              form.provider === 'confluence'
                ? 'https://your-domain.atlassian.net/wiki'
                : t('cloudConnector.baseUrlOptionalPlaceholder')
            "
          />
        </div>

        <div class="cloud-connector-form__inline">
          <div class="cloud-connector-form__row cloud-connector-form__row--grow">
            <label class="cloud-connector-form__label">{{ t('cloudConnector.intervalLabel') }}</label>
            <t-input-number
              v-model="form.sync_interval_mins"
              :min="5"
              :max="1440"
              :step="5"
              theme="normal"
            />
          </div>
          <div class="cloud-connector-form__row cloud-connector-form__row--grow">
            <label class="cloud-connector-form__label">{{ t('cloudConnector.enableLabel') }}</label>
            <div class="cloud-connector-form__switch-wrap">
              <t-switch v-model="form.enabled" />
            </div>
          </div>
        </div>

        <div class="cloud-connector-form__divider" />
        <p class="cloud-connector-form__section-title">
          {{ t('cloudConnector.credentialsTitle') }}
        </p>
        <p v-if="editingId" class="cloud-connector-form__hint">
          {{ t('cloudConnector.editCredentialHint') }}
        </p>

        <template v-if="form.provider === 'confluence'">
          <div class="cloud-connector-form__row">
            <label class="cloud-connector-form__label">{{ t('cloudConnector.usernameLabel') }}</label>
            <t-input
              v-model="form.credentials.username"
              :placeholder="t('cloudConnector.usernamePlaceholder')"
            />
          </div>
          <div class="cloud-connector-form__row">
            <label class="cloud-connector-form__label">{{ t('cloudConnector.apiTokenLabel') }}</label>
            <t-input
              v-model="form.credentials.api_token"
              type="password"
              :placeholder="t('cloudConnector.apiTokenPlaceholder')"
            />
          </div>
        </template>

        <template v-else>
          <div class="cloud-connector-form__row">
            <label class="cloud-connector-form__label">{{ t('cloudConnector.appIdLabel') }}</label>
            <t-input
              v-model="form.credentials.app_id"
              :placeholder="t('cloudConnector.appIdPlaceholder')"
            />
          </div>
          <div class="cloud-connector-form__row">
            <label class="cloud-connector-form__label">{{ t('cloudConnector.appSecretLabel') }}</label>
            <t-input
              v-model="form.credentials.app_secret"
              type="password"
              :placeholder="t('cloudConnector.appSecretPlaceholder')"
            />
          </div>
          <div class="cloud-connector-form__row">
            <label class="cloud-connector-form__label">{{ t('cloudConnector.apiTokenOptionalLabel') }}</label>
            <t-input
              v-model="form.credentials.api_token"
              type="password"
              :placeholder="t('cloudConnector.apiTokenPlaceholder')"
            />
          </div>
        </template>
      </div>
    </t-dialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import {
  createCloudConnector,
  deleteCloudConnector,
  extractSyncedDocCount,
  listCloudConnectors,
  normalizeConnectorSyncStatus,
  sanitizeConnectorCredentials,
  syncCloudConnector,
  unwrapCloudResponse,
  updateCloudConnector,
  type CloudConnectorProvider,
  type CloudKnowledgeConnector,
  type SyncCloudConnectorResult,
} from '@/api/cloud-connector'

const props = withDefaults(
  defineProps<{
    kbId: string
    canWrite?: boolean
  }>(),
  {
    canWrite: undefined,
  },
)

const emit = defineEmits<{
  (e: 'count', count: number): void
  (e: 'synced', connectorId: string, syncedDocs: number): void
}>()

const { t } = useI18n()
const authStore = useAuthStore()

const canManage = computed(() =>
  props.canWrite !== undefined ? props.canWrite : authStore.hasRole('admin'),
)

const connectors = ref<CloudKnowledgeConnector[]>([])
const loading = ref(false)
const dialogVisible = ref(false)
const saving = ref(false)
const editingId = ref('')
const syncingIds = ref(new Set<string>())
const togglingIds = ref(new Set<string>())

const form = reactive({
  provider: 'feishu_docs' as CloudConnectorProvider,
  name: '',
  base_url: '',
  space_or_folder_id: '',
  sync_interval_mins: 60,
  enabled: true,
  credentials: {
    app_id: '',
    app_secret: '',
    api_token: '',
    username: '',
  },
})

const providerOptions = computed(() => [
  { value: 'feishu_docs' as const, label: t('cloudConnector.providers.feishu_docs') },
  { value: 'dingtalk_docs' as const, label: t('cloudConnector.providers.dingtalk_docs') },
  { value: 'wecom_drive' as const, label: t('cloudConnector.providers.wecom_drive') },
  { value: 'confluence' as const, label: t('cloudConnector.providers.confluence') },
])

function providerLabel(provider: string): string {
  switch (provider) {
    case 'feishu_docs':
      return t('cloudConnector.providers.feishu_docs')
    case 'dingtalk_docs':
      return t('cloudConnector.providers.dingtalk_docs')
    case 'wecom_drive':
      return t('cloudConnector.providers.wecom_drive')
    case 'confluence':
      return t('cloudConnector.providers.confluence')
    default:
      return provider
  }
}

function providerTheme(provider: string): 'primary' | 'success' | 'warning' | 'default' {
  switch (provider) {
    case 'feishu_docs':
      return 'primary'
    case 'dingtalk_docs':
      return 'warning'
    case 'wecom_drive':
      return 'success'
    default:
      return 'default'
  }
}

function syncStatusLabel(status?: string): string {
  switch (normalizeConnectorSyncStatus(status)) {
    case 'running':
      return t('cloudConnector.status.running')
    case 'succeeded':
      return t('cloudConnector.status.success')
    case 'failed':
      return t('cloudConnector.status.failed')
    default:
      return t('cloudConnector.status.idle')
  }
}

function syncStatusTheme(status?: string): 'primary' | 'success' | 'danger' | 'default' {
  switch (normalizeConnectorSyncStatus(status)) {
    case 'running':
      return 'primary'
    case 'succeeded':
      return 'success'
    case 'failed':
      return 'danger'
    default:
      return 'default'
  }
}

function formatTime(raw?: string | null): string {
  if (!raw) return '--'
  const d = new Date(raw)
  return Number.isNaN(d.getTime()) ? raw : d.toLocaleString()
}

async function loadConnectors(silent = false) {
  if (!props.kbId || !canManage.value) {
    connectors.value = []
    emit('count', 0)
    return
  }
  if (!silent) loading.value = true
  try {
    const resp = await listCloudConnectors(props.kbId)
    const list = unwrapCloudResponse<CloudKnowledgeConnector[]>(resp, [])
    connectors.value = Array.isArray(list) ? list : []
    emit('count', connectors.value.length)
  } catch (err: any) {
    if (!silent) {
      MessagePlugin.error(err?.message || t('cloudConnector.loadFailed'))
    }
  } finally {
    if (!silent) loading.value = false
  }
}

function resetForm() {
  editingId.value = ''
  form.provider = 'feishu_docs'
  form.name = ''
  form.base_url = ''
  form.space_or_folder_id = ''
  form.sync_interval_mins = 60
  form.enabled = true
  form.credentials.app_id = ''
  form.credentials.app_secret = ''
  form.credentials.api_token = ''
  form.credentials.username = ''
}

function openCreateDialog() {
  resetForm()
  dialogVisible.value = true
}

function openEditDialog(row: CloudKnowledgeConnector) {
  resetForm()
  editingId.value = row.id
  form.provider = row.provider
  form.name = row.name || ''
  form.base_url = row.base_url || ''
  form.space_or_folder_id = row.space_or_folder_id || ''
  form.sync_interval_mins = row.sync_interval_mins || 60
  form.enabled = Boolean(row.enabled)
  dialogVisible.value = true
}

async function handleSubmit() {
  if (saving.value || !props.kbId) return
  const trimmedName = form.name.trim()
  if (!trimmedName) {
    MessagePlugin.warning(t('cloudConnector.nameRequired'))
    return
  }
  if (form.provider === 'confluence' && !form.base_url.trim()) {
    MessagePlugin.warning(t('cloudConnector.baseUrlRequired'))
    return
  }

  saving.value = true
  try {
    const credentials = sanitizeConnectorCredentials(form.credentials)
    const payload = {
      knowledge_base_id: props.kbId,
      provider: form.provider,
      name: trimmedName,
      base_url: form.base_url.trim(),
      space_or_folder_id: form.space_or_folder_id.trim(),
      sync_interval_mins: Math.max(5, Math.min(1440, Number(form.sync_interval_mins) || 60)),
      enabled: form.enabled,
      ...(credentials ? { credentials } : {}),
    }

    if (editingId.value) {
      await updateCloudConnector(editingId.value, payload)
      MessagePlugin.success(t('cloudConnector.updateSuccess'))
    } else {
      await createCloudConnector(payload)
      MessagePlugin.success(t('cloudConnector.createSuccess'))
    }
    dialogVisible.value = false
    await loadConnectors()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('cloudConnector.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function handleToggleEnabled(row: CloudKnowledgeConnector, nextEnabled: boolean) {
  if (!canManage.value || togglingIds.value.has(row.id)) return
  togglingIds.value.add(row.id)
  try {
    await updateCloudConnector(row.id, {
      knowledge_base_id: props.kbId,
      provider: row.provider,
      name: row.name,
      base_url: row.base_url || '',
      space_or_folder_id: row.space_or_folder_id || '',
      sync_interval_mins: row.sync_interval_mins || 60,
      enabled: nextEnabled,
    })
    row.enabled = nextEnabled
    MessagePlugin.success(nextEnabled ? t('cloudConnector.enabledToast') : t('cloudConnector.pausedToast'))
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('cloudConnector.saveFailed'))
  } finally {
    togglingIds.value.delete(row.id)
  }
}

async function handleSyncNow(row: CloudKnowledgeConnector) {
  if (!canManage.value || syncingIds.value.has(row.id)) return
  syncingIds.value.add(row.id)
  try {
    const resp = await syncCloudConnector(row.id)
    const result = unwrapCloudResponse<SyncCloudConnectorResult>(resp, {
      id: row.id,
      last_synced_docs: 0,
      last_sync_status: 'succeeded',
    })
    const syncedCount = extractSyncedDocCount(result)
    MessagePlugin.success(
      t('cloudConnector.syncSuccessToast', { count: syncedCount }),
    )
    await loadConnectors(true)
    emit('synced', row.id, syncedCount)
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('cloudConnector.syncFailed'))
    await loadConnectors(true)
  } finally {
    syncingIds.value.delete(row.id)
  }
}

async function handleDelete(row: CloudKnowledgeConnector) {
  if (!canManage.value) return
  try {
    await deleteCloudConnector(row.id)
    MessagePlugin.success(t('cloudConnector.deleteSuccess'))
    await loadConnectors()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('cloudConnector.deleteFailed'))
  }
}

watch(
  () => [props.kbId, canManage.value] as const,
  () => {
    void loadConnectors()
  },
)

onMounted(() => {
  void loadConnectors()
})
</script>

<style scoped lang="less">
.cloud-connector-panel {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

.cloud-connector-panel__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.cloud-connector-panel__titles {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.cloud-connector-panel__title {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.cloud-connector-panel__desc {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.cloud-connector-panel__actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.cloud-connector-panel__empty {
  padding: 20px 0;
}

.cloud-connector-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.cloud-connector-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
  transition: border-color var(--app-motion-fast) ease;

  &.is-disabled {
    opacity: 0.72;
  }
}

.cloud-connector-card__top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.cloud-connector-card__identity {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex-wrap: wrap;
}

.cloud-connector-card__name {
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.cloud-connector-card__controls {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.cloud-connector-card__meta {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);

  code {
    padding: 1px 5px;
    border-radius: var(--app-radius-xs);
    background: var(--td-bg-color-container);
    font-size: var(--app-text-xs);
  }
}

.cloud-connector-card__status-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.cloud-connector-card__error {
  margin: 0;
  padding: 6px 10px;
  border-radius: var(--app-radius-sm);
  background: var(--td-error-color-1);
  color: var(--td-error-color-6);
  font-size: var(--app-text-xs);
  word-break: break-word;
}

.cloud-connector-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.cloud-connector-form__row {
  display: flex;
  flex-direction: column;
  gap: 6px;

  &--grow {
    flex: 1;
    min-width: 0;
  }
}

.cloud-connector-form__inline {
  display: flex;
  align-items: flex-start;
  gap: 12px;
}

.cloud-connector-form__switch-wrap {
  display: flex;
  align-items: center;
  min-height: 32px;
}

.cloud-connector-form__label {
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-primary);

  &.required::before,
  .required-mark {
    content: '*';
    color: var(--td-error-color);
    margin-right: 4px;
  }
}

.cloud-connector-form__divider {
  height: 1px;
  background: var(--td-component-stroke);
}

.cloud-connector-form__section-title {
  margin: 0;
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.cloud-connector-form__hint {
  margin: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}
</style>
