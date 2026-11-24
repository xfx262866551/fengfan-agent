<template>
  <div class="scenario-card-settings">
    <div class="section-header">
      <div class="section-header-row">
        <div class="section-header-titlewrap">
          <div class="title-with-badge">
            <h2>{{ t('scenarioCardSettings.title') }}</h2>
            <t-tag size="small" variant="light" theme="primary">
              {{ isRootWorkspace ? t('scenarioCardSettings.scopeCompanyBadge') : t('scenarioCardSettings.scopeDepartmentBadge') }}
            </t-tag>
          </div>
          <p class="section-description">{{ t('scenarioCardSettings.description') }}</p>
        </div>
        <div class="section-header-actions">
          <t-button variant="outline" size="small" :loading="loading" @click="loadCards">
            <template #icon><t-icon name="refresh" /></template>
            {{ t('scenarioCardSettings.refreshBtn') }}
          </t-button>
          <t-button theme="primary" size="small" :disabled="!canManage" @click="openCreateDialog">
            <template #icon><t-icon name="add" /></template>
            {{ t('scenarioCardSettings.createBtn') }}
          </t-button>
        </div>
      </div>
    </div>

    <div v-if="permissionDenied" class="permission-banner">
      <t-icon name="error-circle" size="16px" />
      <span>{{ t('scenarioCardSettings.noManagePermission') }}</span>
    </div>

    <div class="fallback-banner">
      <t-icon name="info-circle" size="16px" />
      <span>{{ t('scenarioCardSettings.fallbackBanner') }}</span>
    </div>

    <div class="list-scroll">
      <t-table
        v-if="cards.length > 0"
        size="small"
        row-key="id"
        :data="cards"
        :columns="columns"
        :bordered="false"
      >
        <template #emoji="{ row }">
          <span class="card-emoji">{{ row.emoji || '—' }}</span>
        </template>
        <template #title="{ row }">
          <div class="card-title-cell">
            <span class="card-title-text">{{ row.title }}</span>
            <span class="card-prompt-preview">{{ previewText(row.prompt) }}</span>
          </div>
        </template>
        <template #description="{ row }">
          <span class="card-desc-text">{{ row.description || '—' }}</span>
        </template>
        <template #enabled="{ row }">
          <t-tag :theme="row.enabled ? 'success' : 'default'" size="small" variant="light">
            {{ row.enabled ? t('scenarioCardSettings.enabled') : t('scenarioCardSettings.disabled') }}
          </t-tag>
        </template>
        <template #actions="{ row }">
          <t-space v-if="canManage" size="6px">
            <t-button variant="text" size="small" @click="openEditDialog(row)">
              {{ t('scenarioCardSettings.editBtn') }}
            </t-button>
            <t-button variant="text" size="small" @click="toggleEnabled(row)">
              {{ row.enabled ? t('scenarioCardSettings.disableBtn') : t('scenarioCardSettings.enableBtn') }}
            </t-button>
            <t-popconfirm
              theme="danger"
              :content="t('scenarioCardSettings.deleteConfirm', { title: row.title })"
              :confirm-btn="{ content: t('scenarioCardSettings.deleteBtn'), theme: 'danger' }"
              :cancel-btn="t('common.cancel')"
              @confirm="handleDelete(row)"
            >
              <t-button theme="danger" variant="text" size="small">
                {{ t('scenarioCardSettings.deleteBtn') }}
              </t-button>
            </t-popconfirm>
          </t-space>
        </template>
      </t-table>

      <div v-else-if="!loading && !permissionDenied" class="empty-state">
        {{ t('scenarioCardSettings.empty') }}
      </div>
    </div>

    <t-dialog
      v-model:visible="dialogVisible"
      attach="body"
      :destroy-on-close="true"
      :z-index="2600"
      :header="editingId ? t('scenarioCardSettings.dialogEditTitle') : t('scenarioCardSettings.dialogCreateTitle')"
      :confirm-btn="{ content: t('common.save'), loading: saving }"
      :cancel-btn="t('common.cancel')"
      width="560px"
      :close-on-overlay-click="false"
      @confirm="handleSubmit"
    >
      <div class="card-form">
        <div class="card-form-inline">
          <div class="card-form-row card-form-row--emoji">
            <label class="card-form-label">{{ t('scenarioCardSettings.fieldEmoji') }}</label>
            <t-input
              v-model="form.emoji"
              :placeholder="t('scenarioCardSettings.fieldEmojiPlaceholder')"
            />
          </div>
          <div class="card-form-row card-form-row--grow">
            <label class="card-form-label required">{{ t('scenarioCardSettings.fieldTitle') }}</label>
            <t-input
              v-model="form.title"
              :placeholder="t('scenarioCardSettings.fieldTitlePlaceholder')"
            />
          </div>
        </div>

        <div class="card-form-row">
          <label class="card-form-label">{{ t('scenarioCardSettings.fieldDesc') }}</label>
          <t-input
            v-model="form.description"
            :placeholder="t('scenarioCardSettings.fieldDescPlaceholder')"
          />
        </div>

        <div class="card-form-row">
          <label class="card-form-label required">{{ t('scenarioCardSettings.fieldPrompt') }}</label>
          <t-textarea
            v-model="form.prompt"
            :placeholder="t('scenarioCardSettings.fieldPromptPlaceholder')"
            :autosize="{ minRows: 3, maxRows: 8 }"
          />
        </div>

        <div class="card-form-inline">
          <div class="card-form-row card-form-row--grow">
            <label class="card-form-label">{{ t('scenarioCardSettings.fieldSortOrder') }}</label>
            <t-input-number v-model="form.sort_order" :min="0" :max="9999" theme="normal" />
          </div>
          <div class="card-form-row card-form-row--grow">
            <label class="card-form-label">{{ t('scenarioCardSettings.fieldEnabled') }}</label>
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
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import {
  createScenarioCard,
  deleteScenarioCard,
  listScenarioCardsForAdmin,
  updateScenarioCard,
  type ScenarioCard,
} from '@/api/prompt-template'
import { notifyScenarioCardsChanged } from '@/composables/slashTemplates'

const { t } = useI18n()
const authStore = useAuthStore()

const activeTenantId = computed(
  () => authStore.selectedTenantId ?? authStore.user?.tenant_id ?? authStore.tenant?.id ?? null,
)

const currentMembership = computed(() => {
  const tid = activeTenantId.value
  if (!tid) return undefined
  return authStore.memberships.find((m) => String(m.tenant_id) === String(tid))
})

const hasLocalManageMembership = computed(() => {
  const m = currentMembership.value
  return !!m && (m.role === 'owner' || m.role === 'admin')
})

const loading = ref(false)
const saving = ref(false)
const cards = ref<ScenarioCard[]>([])
const serverIsRoot = ref<boolean | null>(null)
const permissionDenied = ref(false)
let loadSeq = 0

// 严禁在找不到 membership 时回退成 authStore.isCompanyAdmin：
// 公司管理员切入无 tenant_members 记录的部门视角时，应判定为非根/无写权限部门视角。
const isRootWorkspace = computed(() => {
  if (serverIsRoot.value !== null) {
    return serverIsRoot.value
  }
  if (currentMembership.value) {
    return currentMembership.value.is_company_root === true
  }
  return false
})

const canManage = computed(
  () => !permissionDenied.value && (authStore.memberships.length === 0 || hasLocalManageMembership.value),
)

const columns = computed(() => [
  { colKey: 'emoji', title: t('scenarioCardSettings.colEmoji'), width: 64 },
  { colKey: 'title', title: t('scenarioCardSettings.colTitle'), minWidth: 180 },
  { colKey: 'description', title: t('scenarioCardSettings.colDesc'), minWidth: 180 },
  { colKey: 'sort_order', title: t('scenarioCardSettings.colSort'), width: 72 },
  { colKey: 'enabled', title: t('scenarioCardSettings.colStatus'), width: 92 },
  { colKey: 'actions', title: t('scenarioCardSettings.colActions'), width: 190 },
])

const dialogVisible = ref(false)
const editingId = ref('')
const form = reactive({
  emoji: '',
  title: '',
  description: '',
  prompt: '',
  sort_order: 100,
  enabled: true,
})

function previewText(text: string): string {
  const flat = text.replace(/\s+/g, ' ').trim()
  return flat.length > 64 ? `${flat.slice(0, 64)}…` : flat
}

function isForbiddenError(err: any): boolean {
  return (
    err?.status === 403 ||
    err?.statusCode === 403 ||
    err?.code === 403 ||
    err?.response?.status === 403
  )
}

async function loadCards() {
  const seq = ++loadSeq
  cards.value = []
  serverIsRoot.value = null
  permissionDenied.value = false

  const tid = activeTenantId.value
  if (!tid) return

  // 在已掌握清晰 memberships 列表的前提下，切入无管理权限的部门视角直接提示无权，避免一进页弹 403。
  if (authStore.memberships.length > 0 && !hasLocalManageMembership.value) {
    permissionDenied.value = true
    loading.value = false
    return
  }

  loading.value = true
  try {
    // 务必显式传递 targetTenantId（第二个参数），否则部门管理员拉取时会被当成根租户返回 403。
    const resp = await listScenarioCardsForAdmin(tid, Number(tid))
    if (seq !== loadSeq) return
    cards.value = resp?.data ?? []
    if (typeof resp?.is_company_root === 'boolean') {
      serverIsRoot.value = resp.is_company_root
    }
  } catch (err: any) {
    if (seq !== loadSeq) return
    cards.value = []
    if (isForbiddenError(err)) {
      permissionDenied.value = true
    } else {
      MessagePlugin.error(err?.message || t('scenarioCardSettings.loadFailed'))
    }
  } finally {
    if (seq === loadSeq) {
      loading.value = false
    }
  }
}

function openCreateDialog() {
  if (!canManage.value) return
  editingId.value = ''
  form.emoji = ''
  form.title = ''
  form.description = ''
  form.prompt = ''
  form.sort_order = 100
  form.enabled = true
  dialogVisible.value = true
}

function openEditDialog(row: ScenarioCard) {
  if (!canManage.value) return
  editingId.value = row.id
  form.emoji = row.emoji ?? ''
  form.title = row.title
  form.description = row.description ?? ''
  form.prompt = row.prompt
  form.sort_order = row.sort_order ?? 0
  form.enabled = row.enabled
  dialogVisible.value = true
}

async function handleSubmit() {
  if (!canManage.value) return
  const tid = activeTenantId.value
  if (!tid) return
  if (!form.title.trim()) {
    MessagePlugin.warning(t('scenarioCardSettings.titleRequired'))
    return
  }
  if (!form.prompt.trim()) {
    MessagePlugin.warning(t('scenarioCardSettings.promptRequired'))
    return
  }
  const sortOrder = Number.isFinite(Number(form.sort_order)) ? Number(form.sort_order) : 0
  saving.value = true
  try {
    if (editingId.value) {
      await updateScenarioCard(tid, editingId.value, {
        emoji: form.emoji,
        title: form.title,
        description: form.description,
        prompt: form.prompt,
        sort_order: sortOrder,
        enabled: form.enabled,
      })
      MessagePlugin.success(t('scenarioCardSettings.saveSuccess'))
    } else {
      await createScenarioCard(tid, {
        tenant_id: Number(tid),
        emoji: form.emoji,
        title: form.title,
        description: form.description,
        prompt: form.prompt,
        sort_order: sortOrder,
        enabled: form.enabled,
      })
      MessagePlugin.success(t('scenarioCardSettings.createSuccess'))
    }
    dialogVisible.value = false
    notifyScenarioCardsChanged()
    await loadCards()
  } catch (err: any) {
    if (isForbiddenError(err)) {
      permissionDenied.value = true
      cards.value = []
      dialogVisible.value = false
    }
    MessagePlugin.error(err?.message || t('scenarioCardSettings.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function toggleEnabled(row: ScenarioCard) {
  if (!canManage.value) return
  const tid = activeTenantId.value
  if (!tid) return
  try {
    await updateScenarioCard(tid, row.id, { enabled: !row.enabled })
    MessagePlugin.success(t('scenarioCardSettings.toggleSuccess'))
    notifyScenarioCardsChanged()
    await loadCards()
  } catch (err: any) {
    if (isForbiddenError(err)) {
      permissionDenied.value = true
      cards.value = []
    }
    MessagePlugin.error(err?.message || t('scenarioCardSettings.saveFailed'))
  }
}

async function handleDelete(row: ScenarioCard) {
  if (!canManage.value) return
  const tid = activeTenantId.value
  if (!tid) return
  try {
    await deleteScenarioCard(tid, row.id)
    MessagePlugin.success(t('scenarioCardSettings.deleteSuccess'))
    notifyScenarioCardsChanged()
    await loadCards()
  } catch (err: any) {
    if (isForbiddenError(err)) {
      permissionDenied.value = true
      cards.value = []
    }
    MessagePlugin.error(err?.message || t('scenarioCardSettings.saveFailed'))
  }
}

watch(activeTenantId, () => {
  void loadCards()
})

onMounted(() => {
  void loadCards()
})
</script>

<style scoped lang="less">
.scenario-card-settings {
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

.title-with-badge {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 4px;

  h2 {
    margin: 0;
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

.permission-banner {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border-radius: var(--app-radius-sm);
  border: 1px solid var(--td-warning-color);
  background: var(--td-warning-color-light);
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
}

.fallback-banner {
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

.card-emoji {
  font-size: var(--app-text-base);
}

.card-title-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.card-title-text {
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.card-prompt-preview {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 280px;
}

.card-desc-text {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.empty-state {
  padding: 36px 16px;
  text-align: center;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-md);
  border: 1px dashed var(--td-component-border);
  border-radius: var(--app-radius-md);
}

.card-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.card-form-inline {
  display: flex;
  gap: 12px;
}

.card-form-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.card-form-row--emoji {
  width: 140px;
  flex-shrink: 0;
}

.card-form-row--grow {
  flex: 1;
  min-width: 0;
}

.card-form-label {
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--td-text-color-primary);

  &.required::after {
    content: ' *';
    color: var(--td-error-color);
  }
}
</style>
