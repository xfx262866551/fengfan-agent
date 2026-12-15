<template>
  <div class="prompt-template-settings">
    <div class="section-header">
      <div class="section-header-row">
        <div class="section-header-titlewrap">
          <h2>{{ t('promptTemplateSettings.title') }}</h2>
          <p class="section-description">{{ t('promptTemplateSettings.description') }}</p>
        </div>
        <div class="section-header-actions">
          <t-button variant="outline" size="small" :loading="loading" @click="loadTemplates">
            <template #icon><t-icon name="refresh" /></template>
            {{ t('promptTemplateSettings.refreshBtn') }}
          </t-button>
          <t-button v-if="canCreateInTab" theme="primary" size="small" @click="openCreateDialog">
            <template #icon><t-icon name="add" /></template>
            {{ t('promptTemplateSettings.createBtn') }}
          </t-button>
        </div>
      </div>
    </div>

    <t-tabs v-model="activeTab" class="scope-tabs">
      <t-tab-panel value="personal" :label="t('promptTemplateSettings.tabs.personal')" />
      <t-tab-panel value="department" :label="t('promptTemplateSettings.tabs.department')" />
      <t-tab-panel value="company" :label="t('promptTemplateSettings.tabs.company')" />
    </t-tabs>

    <div v-if="activeTab === 'department' && isCompanyRoot && !canManageDepartment" class="info-banner">
      <t-icon name="info-circle" size="16px" />
      <span>{{ t('promptTemplateSettings.deptRootNotice') }}</span>
    </div>
    <div v-else-if="!canCreateInTab" class="info-banner">
      <t-icon name="info-circle" size="16px" />
      <span>{{ t('promptTemplateSettings.readonlyNotice') }}</span>
    </div>

    <div class="list-scroll">
      <t-table
        v-if="currentRows.length > 0"
        size="small"
        row-key="id"
        :data="currentRows"
        :columns="columns"
        :bordered="false"
      >
        <template #title="{ row }">
          <div class="tpl-title-cell">
            <span class="tpl-title-text">{{ row.title }}</span>
            <span class="tpl-body-preview">{{ previewBody(row.body) }}</span>
          </div>
        </template>
        <template #group_name="{ row }">
          <span class="tpl-muted">{{ row.group_name || '—' }}</span>
        </template>
        <template #variables="{ row }">
          <div v-if="row.variables?.length" class="tpl-vars">
            <t-tag v-for="v in row.variables" :key="v" size="small" variant="light">{{ v }}</t-tag>
          </div>
          <span v-else class="tpl-muted">—</span>
        </template>
        <template #current_version="{ row }">
          <t-tag size="small" variant="light">v{{ row.current_version ?? 1 }}</t-tag>
        </template>
        <template #enabled="{ row }">
          <t-tag :theme="row.enabled ? 'success' : 'default'" size="small" variant="light">
            {{ row.enabled ? t('promptTemplateSettings.enabled') : t('promptTemplateSettings.disabled') }}
          </t-tag>
        </template>
        <template #actions="{ row }">
          <t-space v-if="row.editable" size="6px">
            <t-button variant="text" size="small" @click="openHistory(row)">
              {{ t('promptTemplateSettings.historyBtn') }}
            </t-button>
            <t-button variant="text" size="small" @click="openEditDialog(row)">
              {{ t('promptTemplateSettings.editBtn') }}
            </t-button>
            <t-button variant="text" size="small" @click="toggleEnabled(row)">
              {{ row.enabled ? t('promptTemplateSettings.disableBtn') : t('promptTemplateSettings.enableBtn') }}
            </t-button>
            <t-popconfirm
              theme="danger"
              :content="t('promptTemplateSettings.deleteConfirm', { title: row.title })"
              :confirm-btn="{ content: t('promptTemplateSettings.deleteBtn'), theme: 'danger' }"
              :cancel-btn="t('common.cancel')"
              @confirm="handleDelete(row)"
            >
              <t-button theme="danger" variant="text" size="small">
                {{ t('promptTemplateSettings.deleteBtn') }}
              </t-button>
            </t-popconfirm>
          </t-space>
        </template>
      </t-table>

      <div v-else-if="!loading" class="empty-state">
        {{ emptyText }}
      </div>
    </div>

    <PromptTemplateHistoryDrawer
      v-model:visible="historyVisible"
      :tenant-id="activeTenantId"
      :template="historyTemplate"
      @rolled-back="handleRolledBack"
    />

    <t-dialog
      v-model:visible="dialogVisible"
      attach="body"
      :destroy-on-close="true"
      :z-index="2600"
      :header="editingId ? t('promptTemplateSettings.dialogEditTitle') : t('promptTemplateSettings.dialogCreateTitle')"
      :confirm-btn="{ content: t('common.save'), loading: saving }"
      :cancel-btn="t('common.cancel')"
      width="580px"
      :close-on-overlay-click="false"
      @confirm="handleSubmit"
    >
      <div class="tpl-form">
        <div class="tpl-form-row">
          <label class="tpl-form-label">{{ t('promptTemplateSettings.fieldScope') }}</label>
          <t-tag variant="light" theme="primary">{{ activeScopeLabel }}</t-tag>
        </div>

        <div class="tpl-form-row">
          <label class="tpl-form-label required">{{ t('promptTemplateSettings.fieldTitle') }}</label>
          <t-input
            v-model="form.title"
            :placeholder="t('promptTemplateSettings.fieldTitlePlaceholder')"
          />
          <span class="tpl-form-tip">{{ t('promptTemplateSettings.fieldTitleTip') }}</span>
        </div>

        <div class="tpl-form-row">
          <label class="tpl-form-label">{{ t('promptTemplateSettings.fieldGroup') }}</label>
          <t-input
            v-model="form.group_name"
            :placeholder="t('promptTemplateSettings.fieldGroupPlaceholder')"
          />
          <span class="tpl-form-tip">{{ t('promptTemplateSettings.fieldGroupTip') }}</span>
        </div>

        <div class="tpl-form-row">
          <label class="tpl-form-label required">{{ t('promptTemplateSettings.fieldBody') }}</label>
          <t-textarea
            v-model="form.body"
            :placeholder="t('promptTemplateSettings.fieldBodyPlaceholder')"
            :autosize="{ minRows: 4, maxRows: 10 }"
          />
          <span class="tpl-form-tip">{{ t('promptTemplateSettings.fieldBodyTip') }}</span>
        </div>

        <div class="tpl-form-row">
          <label class="tpl-form-label">{{ t('promptTemplateSettings.varsPreview') }}</label>
          <div v-if="detectedVars.length" class="tpl-vars">
            <t-tag v-for="v in detectedVars" :key="v" size="small" theme="primary" variant="light">{{ v }}</t-tag>
          </div>
          <span v-else class="tpl-form-tip">{{ t('promptTemplateSettings.varsEmpty') }}</span>
        </div>

        <div class="tpl-form-inline">
          <div class="tpl-form-row tpl-form-row--half">
            <label class="tpl-form-label">{{ t('promptTemplateSettings.fieldSortOrder') }}</label>
            <t-input-number v-model="form.sort_order" :min="0" :max="9999" theme="normal" />
          </div>
          <div class="tpl-form-row tpl-form-row--half">
            <label class="tpl-form-label">{{ t('promptTemplateSettings.fieldEnabled') }}</label>
            <div>
              <t-switch v-model="form.enabled" />
            </div>
          </div>
        </div>
      </div>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import PromptTemplateHistoryDrawer from '@/components/PromptTemplateHistoryDrawer.vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import {
  createPromptTemplate,
  deletePromptTemplate,
  listPromptTemplatesForManage,
  updatePromptTemplate,
  type PromptTemplate,
  type PromptTemplateManagePermissions,
  type PromptTemplateScope,
} from '@/api/prompt-template'
import { extractVariables, notifyPromptTemplatesChanged } from '@/composables/slashTemplates'

const { t } = useI18n()
const authStore = useAuthStore()

const activeTenantId = computed(
  () => authStore.selectedTenantId ?? authStore.user?.tenant_id ?? authStore.tenant?.id ?? null,
)

const activeTab = ref<PromptTemplateScope>('personal')
const loading = ref(false)
const saving = ref(false)
const items = ref<PromptTemplate[]>([])
const permissions = ref<PromptTemplateManagePermissions>({
  can_manage_company: false,
  can_manage_department: false,
  can_manage_personal: true,
  is_company_root: false,
})

const canManageCompany = computed(() => permissions.value.can_manage_company)
const canManageDepartment = computed(() => permissions.value.can_manage_department)
const canManagePersonal = computed(() => permissions.value.can_manage_personal)
const isCompanyRoot = computed(() => permissions.value.is_company_root)
const departmentTenantId = computed(() => permissions.value.department_tenant_id ?? 0)

const canCreateInTab = computed(() => {
  if (activeTab.value === 'personal') return canManagePersonal.value
  if (activeTab.value === 'department') return canManageDepartment.value
  return canManageCompany.value
})

const currentRows = computed(() => items.value.filter((item) => item.scope === activeTab.value))

const activeScopeLabel = computed(() => {
  if (activeTab.value === 'company') return t('promptTemplateSettings.tabs.company')
  if (activeTab.value === 'department') return t('promptTemplateSettings.tabs.department')
  return t('promptTemplateSettings.tabs.personal')
})

const emptyText = computed(() => {
  if (activeTab.value === 'personal') return t('promptTemplateSettings.emptyPersonal')
  if (activeTab.value === 'department') return t('promptTemplateSettings.emptyDepartment')
  return t('promptTemplateSettings.emptyCompany')
})

const hasEditableRows = computed(() => currentRows.value.some((r) => r.editable))

const columns = computed(() => {
  const base = [
    { colKey: 'title', title: t('promptTemplateSettings.colTitle'), minWidth: 220 },
    { colKey: 'group_name', title: t('promptTemplateSettings.colGroup'), width: 120 },
    { colKey: 'variables', title: t('promptTemplateSettings.colVars'), minWidth: 140 },
    { colKey: 'sort_order', title: t('promptTemplateSettings.colSort'), width: 72 },
    { colKey: 'current_version', title: t('promptTemplateSettings.versionCol'), width: 80 },
    { colKey: 'enabled', title: t('promptTemplateSettings.colStatus'), width: 92 },
  ]
  if (canCreateInTab.value || hasEditableRows.value) {
    base.push({ colKey: 'actions', title: t('promptTemplateSettings.colActions'), width: 250 })
  }
  return base
})

const historyVisible = ref(false)
const historyTemplate = ref<PromptTemplate | null>(null)

function openHistory(row: PromptTemplate) {
  if (!row.editable) return
  historyTemplate.value = row
  historyVisible.value = true
}

function closeHistory() {
  historyVisible.value = false
  historyTemplate.value = null
}

async function handleRolledBack() {
  notifyPromptTemplatesChanged()
  await loadTemplates()
}

function isVersionConflict(err: any): boolean {
  return (err?.$httpStatus ?? err?.status ?? err?.response?.status) === 409
}

const dialogVisible = ref(false)
const editingId = ref('')
const editingVersion = ref(1)
const form = reactive({
  title: '',
  group_name: '',
  body: '',
  sort_order: 100,
  enabled: true,
})

const detectedVars = computed(() => extractVariables(form.body))

function previewBody(body: string): string {
  const flat = body.replace(/\s+/g, ' ').trim()
  return flat.length > 72 ? `${flat.slice(0, 72)}…` : flat
}

let listRequest = 0
async function loadTemplates() {
  const request = ++listRequest
  const tid = activeTenantId.value
  if (!tid) {
    items.value = []
    loading.value = false
    return
  }
  loading.value = true
  try {
    const resp = await listPromptTemplatesForManage(tid)
    if (request !== listRequest || tid !== activeTenantId.value) return
    items.value = resp?.data ?? []
    if (resp?.permissions) {
      permissions.value = resp.permissions
    }
  } catch (err: any) {
    if (request === listRequest && tid === activeTenantId.value) {
      MessagePlugin.error(err?.message || t('promptTemplateSettings.loadFailed'))
    }
  } finally {
    if (request === listRequest) loading.value = false
  }
}

function openCreateDialog() {
  editingId.value = ''
  form.title = ''
  form.group_name = ''
  form.body = ''
  form.sort_order = 100
  form.enabled = true
  dialogVisible.value = true
}

function openEditDialog(row: PromptTemplate) {
  editingId.value = row.id
  editingVersion.value = row.current_version ?? 1
  form.title = row.title
  form.group_name = row.group_name ?? ''
  form.body = row.body
  form.sort_order = row.sort_order ?? 0
  form.enabled = row.enabled
  dialogVisible.value = true
}

async function handleSubmit() {
  const tid = activeTenantId.value
  if (!tid || saving.value) return
  const title = form.title.trim()
  const body = form.body.trim()
  if (!title) {
    MessagePlugin.warning(t('promptTemplateSettings.titleRequired'))
    return
  }
  if (!body) {
    MessagePlugin.warning(t('promptTemplateSettings.bodyRequired'))
    return
  }
  const sortOrder = Number.isFinite(Number(form.sort_order)) ? Number(form.sort_order) : 0
  saving.value = true
  try {
    if (editingId.value) {
      await updatePromptTemplate(tid, editingId.value, {
        expected_version: editingVersion.value,
        title: form.title,
        group_name: form.group_name,
        body: form.body,
        sort_order: sortOrder,
        enabled: form.enabled,
      })
      MessagePlugin.success(t('promptTemplateSettings.saveSuccess'))
    } else {
      await createPromptTemplate(tid, {
        scope: activeTab.value,
        department_tenant_id: activeTab.value === 'department' ? departmentTenantId.value || Number(tid) : undefined,
        title: form.title,
        group_name: form.group_name,
        body: form.body,
        sort_order: sortOrder,
        enabled: form.enabled,
      })
      MessagePlugin.success(t('promptTemplateSettings.createSuccess'))
    }
    dialogVisible.value = false
    notifyPromptTemplatesChanged()
    await loadTemplates()
  } catch (err: any) {
    if (isVersionConflict(err)) {
      MessagePlugin.warning(t('promptTemplateSettings.versionConflict'))
      dialogVisible.value = false
      await loadTemplates()
    } else {
      MessagePlugin.error(err?.message || t('promptTemplateSettings.saveFailed'))
    }
  } finally {
    saving.value = false
  }
}

async function toggleEnabled(row: PromptTemplate) {
  const tid = activeTenantId.value
  if (!tid) return
  try {
    await updatePromptTemplate(tid, row.id, { enabled: !row.enabled, expected_version: row.current_version ?? 1 })
    MessagePlugin.success(t('promptTemplateSettings.toggleSuccess'))
    notifyPromptTemplatesChanged()
    await loadTemplates()
  } catch (err: any) {
    if (isVersionConflict(err)) {
      MessagePlugin.warning(t('promptTemplateSettings.versionConflict'))
      await loadTemplates()
    } else {
      MessagePlugin.error(err?.message || t('promptTemplateSettings.saveFailed'))
    }
  }
}

async function handleDelete(row: PromptTemplate) {
  const tid = activeTenantId.value
  if (!tid) return
  try {
    await deletePromptTemplate(tid, row.id)
    MessagePlugin.success(t('promptTemplateSettings.deleteSuccess'))
    notifyPromptTemplatesChanged()
    await loadTemplates()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('promptTemplateSettings.saveFailed'))
  }
}

watch(historyVisible, (visible) => {
  if (!visible) historyTemplate.value = null
}, { flush: 'sync' })

watch(activeTab, closeHistory, { flush: 'sync' })

watch(activeTenantId, () => {
  closeHistory()
  dialogVisible.value = false
  items.value = []
  void loadTemplates()
}, { flush: 'sync' })

onBeforeUnmount(() => { ++listRequest })

onMounted(() => {
  void loadTemplates()
})
</script>

<style scoped lang="less">
.prompt-template-settings {
  height: 100%;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.section-header {
  flex-shrink: 0;
}

.section-header-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding-right: 40px;
}

.section-header-titlewrap {
  h2 {
    margin: 0 0 4px;
    font-size: var(--app-text-2xl);
    font-weight: 600;
    color: var(--td-text-color-primary);
  }
}

.section-description {
  margin: 0;
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
}

.section-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.scope-tabs {
  flex-shrink: 0;

  :deep(.t-tabs__content) {
    display: none;
  }
}

.info-banner {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-radius: var(--app-radius-sm);
  border: 1px solid var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.list-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding-bottom: 24px;
}

.tpl-title-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.tpl-title-text {
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.tpl-body-preview {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 340px;
}

.tpl-muted {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.tpl-vars {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.empty-state {
  padding: 36px 16px;
  text-align: center;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-md);
  border: 1px dashed var(--td-component-border);
  border-radius: var(--app-radius-md);
}

.tpl-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.tpl-form-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.tpl-form-inline {
  display: flex;
  gap: 16px;
}

.tpl-form-row--half {
  flex: 1;
}

.tpl-form-label {
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--td-text-color-primary);

  &.required::after {
    content: ' *';
    color: var(--td-error-color);
  }
}

.tpl-form-tip {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}
</style>
