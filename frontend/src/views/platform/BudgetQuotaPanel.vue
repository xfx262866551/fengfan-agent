<template>
  <t-card class="budget-panel" :bordered="true">
    <div class="budget-panel__head">
      <div>
        <h3 class="budget-panel__title">{{ t('finopsBudget.title') }}</h3>
        <p class="budget-panel__subtitle">{{ t('finopsBudget.subtitle', { month: monthKey || '-' }) }}</p>
      </div>
      <div class="budget-panel__actions">
        <t-button variant="outline" size="small" :loading="loading" @click="loadAll">
          <template #icon><t-icon name="refresh" /></template>
          {{ t('finopsBudget.refreshBtn') }}
        </t-button>
        <t-button
          v-if="permissions?.can_manage_company || permissions?.can_manage_department"
          theme="primary"
          size="small"
          @click="openCreateDialog"
        >
          <template #icon><t-icon name="add" /></template>
          {{ t('finopsBudget.createBtn') }}
        </t-button>
      </div>
    </div>

    <div v-if="alerts.length > 0" class="budget-alerts">
      <t-tag
        v-for="a in alerts.slice(0, 5)"
        :key="a.id"
        size="small"
        theme="warning"
        variant="light"
      >
        {{ t('finopsBudget.alertBadge', { scope: scopeLabel(a.scope_type), threshold: a.threshold, month: a.month_key }) }}
      </t-tag>
    </div>

    <t-table
      row-key="id"
      size="small"
      :data="quotas"
      :columns="columns"
      :loading="loading"
    >
      <template #scope="{ row }">
        <div class="budget-scope-cell">
          <t-tag size="small" variant="light" :theme="scopeTagTheme(row.scope_type)">
            {{ scopeLabel(row.scope_type) }}
          </t-tag>
          <span class="budget-scope-name">{{ row.scope_name }}</span>
          <span v-if="row.department_name && row.scope_type === 'user'" class="budget-dept-hint">
            ({{ row.department_name }})
          </span>
        </div>
      </template>

      <template #usage="{ row }">
        <div class="budget-usage-cell">
          <div class="budget-usage-numbers">
            <span v-if="row.monthly_token_limit > 0">
              {{ tokensToDisplay(row.used_tokens) }} / {{ tokensToDisplay(row.monthly_token_limit) }} tok
            </span>
            <span v-if="row.monthly_cost_limit_micros > 0">
              {{ microsToYuanText(row.used_cost_micros) }} / {{ microsToYuanText(row.monthly_cost_limit_micros) }}
            </span>
          </div>
          <t-progress
            :percentage="Math.min(100, row.usage_percent)"
            size="small"
            :theme="progressTheme(row.status)"
            :label="`${row.usage_percent}%`"
          />
        </div>
      </template>

      <template #actionPolicy="{ row }">
        <div class="budget-policy-cell">
          <t-tag size="small" variant="light" :theme="actionTagTheme(row.over_limit_action)">
            {{ actionLabel(row.over_limit_action) }}
          </t-tag>
          <span v-if="row.over_limit_action === 'downgrade_pool' && row.downgrade_pool_name" class="budget-pool-name">
            → {{ row.downgrade_pool_name }}
          </span>
        </div>
      </template>

      <template #status="{ row }">
        <t-tag size="small" variant="light" :theme="statusTagTheme(row.status)">
          {{ statusLabel(row.status) }}
        </t-tag>
      </template>

      <template #actions="{ row }">
        <t-space v-if="canManageRow(row)" size="6px">
          <t-button variant="text" size="small" @click="openEditDialog(row)">
            {{ t('finopsBudget.editBtn') }}
          </t-button>
          <t-popconfirm
            theme="danger"
            :content="t('finopsBudget.deleteConfirm', { name: row.scope_name })"
            :confirm-btn="{ content: t('finopsBudget.deleteBtn'), theme: 'danger' }"
            :cancel-btn="t('common.cancel')"
            @confirm="handleDelete(row)"
          >
            <t-button theme="danger" variant="text" size="small">
              {{ t('finopsBudget.deleteBtn') }}
            </t-button>
          </t-popconfirm>
        </t-space>
        <span v-else>-</span>
      </template>

      <template #empty>
        <span class="budget-empty">{{ t('finopsBudget.empty') }}</span>
      </template>
    </t-table>

    <t-dialog
      v-model:visible="dialogVisible"
      attach="body"
      :destroy-on-close="true"
      :z-index="2600"
      :header="editingId ? t('finopsBudget.dialogEditTitle') : t('finopsBudget.dialogCreateTitle')"
      :confirm-btn="{ content: t('common.save'), loading: saving }"
      :cancel-btn="t('common.cancel')"
      width="560px"
      :close-on-overlay-click="false"
      @confirm="handleSubmit"
    >
      <div class="budget-form">
        <div v-if="!editingId" class="budget-form-row">
          <label class="budget-form-label required">{{ t('finopsBudget.fieldScopeType') }}</label>
          <t-radio-group v-model="form.scope_type">
            <t-radio-button v-if="permissions?.can_manage_company" value="company">
              {{ t('finopsBudget.scopeCompany') }}
            </t-radio-button>
            <t-radio-button value="department">
              {{ t('finopsBudget.scopeDepartment') }}
            </t-radio-button>
            <t-radio-button value="user">
              {{ t('finopsBudget.scopeUser') }}
            </t-radio-button>
          </t-radio-group>
        </div>

        <div v-if="!editingId && form.scope_type === 'department'" class="budget-form-row">
          <label class="budget-form-label required">{{ t('finopsBudget.fieldDepartment') }}</label>
          <t-select v-model="form.department_tenant_id" :placeholder="t('finopsBudget.departmentPlaceholder')">
            <t-option v-for="dept in visibleDepartments" :key="dept.id" :value="dept.id" :label="dept.name" />
          </t-select>
        </div>

        <div v-if="!editingId && form.scope_type === 'user'" class="budget-form-row">
          <label class="budget-form-label required">{{ t('finopsBudget.fieldUser') }}</label>
          <t-select
            v-model="form.scope_id"
            filterable
            :placeholder="t('finopsBudget.userPlaceholder')"
          >
            <t-option
              v-for="u in memberOptions"
              :key="u.user_id"
              :value="u.user_id"
              :label="u.label"
            />
          </t-select>
        </div>

        <div class="budget-form-inline">
          <div class="budget-form-row budget-form-row--grow">
            <label class="budget-form-label">{{ t('finopsBudget.fieldTokenLimit') }}</label>
            <t-input-number v-model="form.monthly_token_limit" :min="0" :step="10000" theme="normal" />
          </div>
          <div class="budget-form-row budget-form-row--grow">
            <label class="budget-form-label">{{ t('finopsBudget.fieldCostLimitYuan') }}</label>
            <t-input-number v-model="form.costLimitYuan" :min="0" :decimal-places="4" :step="1" theme="normal" />
          </div>
        </div>
        <p class="budget-form-tip">{{ t('finopsBudget.limitZeroHint') }}</p>

        <div class="budget-form-inline">
          <div class="budget-form-row budget-form-row--grow">
            <label class="budget-form-label">{{ t('finopsBudget.fieldWarnThreshold') }}</label>
            <t-input-number v-model="form.warn_threshold_percent" :min="1" :max="99" theme="normal" />
          </div>
          <div class="budget-form-row budget-form-row--grow">
            <label class="budget-form-label">{{ t('finopsBudget.fieldEnabled') }}</label>
            <div><t-switch v-model="form.enabled" /></div>
          </div>
        </div>

        <div class="budget-form-row">
          <label class="budget-form-label required">{{ t('finopsBudget.fieldOverLimitAction') }}</label>
          <t-select v-model="form.over_limit_action">
            <t-option value="warn_only" :label="t('finopsBudget.actionWarnOnly')" />
            <t-option value="downgrade_pool" :label="t('finopsBudget.actionDowngradePool')" />
            <t-option value="block" :label="t('finopsBudget.actionBlock')" />
          </t-select>
        </div>

        <div v-if="form.over_limit_action === 'downgrade_pool'" class="budget-form-row">
          <label class="budget-form-label required">{{ t('finopsBudget.fieldDowngradePool') }}</label>
          <t-select v-model="form.downgrade_pool_id" :placeholder="t('finopsBudget.poolPlaceholder')">
            <t-option
              v-for="pool in downgradePools"
              :key="pool.id"
              :value="pool.id"
              :label="`${pool.name} (${pool.enabled_member_count})`"
            />
          </t-select>
        </div>
      </div>
    </t-dialog>
  </t-card>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { get } from '@/utils/request'
import {
  listCompanyMembers,
  listDepartments,
  type CompanyMember,
  type Department,
} from '@/api/organization/departments'
import {
  createBudgetQuota,
  deleteBudgetQuota,
  listBudgetDowngradePools,
  listBudgetQuotas,
  microsToYuanText,
  tokensToDisplay,
  updateBudgetQuota,
  yuanToMicros,
  type BudgetAlertEvent,
  type BudgetDowngradePoolOption,
  type BudgetManagePermissions,
  type BudgetOverLimitAction,
  type BudgetQuotaView,
  type BudgetScopeType,
} from '@/api/budget-quota'

const { t } = useI18n()
const authStore = useAuthStore()

const adminScopeTenantId = computed(
  () => Number(authStore.preferredAdminTenantId || authStore.effectiveTenantId || authStore.currentTenantId) || 0,
)
const adminScopeConfig = computed(() =>
  adminScopeTenantId.value && adminScopeTenantId.value !== Number(authStore.effectiveTenantId)
    ? { headers: { 'X-Tenant-ID': String(adminScopeTenantId.value) } }
    : undefined,
)

const loading = ref(false)
const saving = ref(false)
const monthKey = ref('')
const quotas = ref<BudgetQuotaView[]>([])
const alerts = ref<BudgetAlertEvent[]>([])
const permissions = ref<BudgetManagePermissions | null>(null)
const downgradePools = ref<BudgetDowngradePoolOption[]>([])
const departments = ref<Department[]>([])
const memberOptions = ref<Array<{ user_id: string; label: string }>>([])

const visibleDepartments = computed(() => {
  const perms = permissions.value
  if (!perms) return []
  const depts = departments.value.filter((d) => !!d.parent_id)
  if (perms.can_manage_company) return depts
  const allowed = new Set(perms.managed_department_ids || [])
  return depts.filter((d) => allowed.has(d.id))
})

const columns = computed(() => [
  { colKey: 'scope', title: t('finopsBudget.colScope'), minWidth: 180 },
  { colKey: 'usage', title: t('finopsBudget.colUsage'), minWidth: 240 },
  { colKey: 'actionPolicy', title: t('finopsBudget.colPolicy'), minWidth: 180 },
  { colKey: 'status', title: t('finopsBudget.colStatus'), width: 96 },
  { colKey: 'actions', title: t('finopsBudget.colActions'), width: 130 },
])

const dialogVisible = ref(false)
const editingId = ref('')
const form = reactive({
  scope_type: 'department' as BudgetScopeType,
  scope_id: '',
  department_tenant_id: undefined as number | undefined,
  monthly_token_limit: 100000,
  costLimitYuan: 0,
  warn_threshold_percent: 80,
  over_limit_action: 'warn_only' as BudgetOverLimitAction,
  downgrade_pool_id: '',
  enabled: true,
})

function canManageRow(row: BudgetQuotaView): boolean {
  const perms = permissions.value
  if (!perms) return false
  if (perms.can_manage_company || perms.is_company_admin) return true
  if (row.scope_type === 'company') return false
  if (row.scope_type === 'department' || row.scope_type === 'user') {
    const deptId = row.department_tenant_id ?? (row.scope_type === 'department' ? Number(row.scope_id) : undefined)
    if (!deptId) return false
    return (perms.managed_department_ids || []).map(Number).includes(Number(deptId))
  }
  return false
}

function scopeLabel(scope: string): string {
  if (scope === 'company') return t('finopsBudget.scopeCompany')
  if (scope === 'department') return t('finopsBudget.scopeDepartment')
  return t('finopsBudget.scopeUser')
}

function scopeTagTheme(scope: string): 'primary' | 'warning' | 'default' {
  if (scope === 'company') return 'primary'
  if (scope === 'department') return 'warning'
  return 'default'
}

function actionLabel(action: string): string {
  if (action === 'block') return t('finopsBudget.actionBlock')
  if (action === 'downgrade_pool') return t('finopsBudget.actionDowngradePool')
  return t('finopsBudget.actionWarnOnly')
}

function actionTagTheme(action: string): 'danger' | 'warning' | 'primary' {
  if (action === 'block') return 'danger'
  if (action === 'downgrade_pool') return 'warning'
  return 'primary'
}

function statusLabel(status: string): string {
  if (status === 'exceeded') return t('finopsBudget.statusExceeded')
  if (status === 'warning') return t('finopsBudget.statusWarning')
  if (status === 'disabled') return t('finopsBudget.statusDisabled')
  return t('finopsBudget.statusNormal')
}

function statusTagTheme(status: string): 'danger' | 'warning' | 'success' | 'default' {
  if (status === 'exceeded') return 'danger'
  if (status === 'warning') return 'warning'
  if (status === 'disabled') return 'default'
  return 'success'
}

function progressTheme(status: string): 'error' | 'warning' | 'success' | 'default' {
  if (status === 'exceeded') return 'error'
  if (status === 'warning') return 'warning'
  if (status === 'disabled') return 'default'
  return 'success'
}

async function loadOptions(perms: BudgetManagePermissions | null) {
  const tid = adminScopeTenantId.value
  if (!tid || !perms) return
  try {
    const [poolsResp, deptResp] = await Promise.all([
      listBudgetDowngradePools(tid, adminScopeConfig.value),
      adminScopeConfig.value
        ? get('/api/v1/tenants/departments', adminScopeConfig.value)
        : listDepartments(),
    ])
    downgradePools.value = poolsResp?.data ?? []
    departments.value =
      deptResp?.data?.departments ?? deptResp?.departments ?? (Array.isArray(deptResp) ? deptResp : [])
  } catch {
    downgradePools.value = []
  }

  try {
    if (perms.can_manage_company || perms.managed_department_ids?.length) {
      const mResp = adminScopeConfig.value
        ? await get('/api/v1/tenants/company-members', adminScopeConfig.value)
        : await listCompanyMembers()
      const list: CompanyMember[] =
        mResp?.data?.members ?? mResp?.members ?? (Array.isArray(mResp) ? mResp : [])
      const filtered = perms.can_manage_company
        ? list
        : (() => {
            const allowedDepts = new Set((perms.managed_department_ids || []).map(Number))
            return list.filter(
              (m) => m.department_id != null && allowedDepts.has(Number(m.department_id)),
            )
          })()
      const byUser = new Map<string, { name: string; depts: Set<string> }>()
      for (const m of filtered) {
        if (!m?.user_id) continue
        const name = m.username || m.email || m.user_id
        const existing = byUser.get(m.user_id)
        if (existing) {
          if (m.department_name) existing.depts.add(m.department_name)
        } else {
          byUser.set(m.user_id, {
            name,
            depts: new Set(m.department_name ? [m.department_name] : []),
          })
        }
      }
      memberOptions.value = Array.from(byUser.entries()).map(([user_id, info]) => ({
        user_id,
        label: [info.name, ...Array.from(info.depts)].filter(Boolean).join(' · '),
      }))
    } else {
      memberOptions.value = []
    }
  } catch {
    memberOptions.value = []
  }
}

async function loadAll() {
  const tid = adminScopeTenantId.value
  if (!tid) return
  loading.value = true
  try {
    const resp = await listBudgetQuotas(tid, adminScopeConfig.value)
    const data = resp?.data
    monthKey.value = data?.month_key ?? ''
    quotas.value = data?.items ?? []
    alerts.value = data?.alerts ?? []
    permissions.value = data?.permissions ?? null
    await loadOptions(permissions.value)
  } catch (err: any) {
    if (err?.status !== 403 && err?.statusCode !== 403) {
      MessagePlugin.error(err?.message || t('finopsBudget.loadFailed'))
    }
  } finally {
    loading.value = false
  }
}

function openCreateDialog() {
  editingId.value = ''
  form.scope_type = permissions.value?.can_manage_company ? 'company' : 'department'
  form.scope_id = ''
  form.department_tenant_id = visibleDepartments.value[0]?.id
  form.monthly_token_limit = 100000
  form.costLimitYuan = 0
  form.warn_threshold_percent = 80
  form.over_limit_action = 'warn_only'
  form.downgrade_pool_id = ''
  form.enabled = true
  dialogVisible.value = true
}

function openEditDialog(row: BudgetQuotaView) {
  editingId.value = row.id
  form.scope_type = row.scope_type
  form.scope_id = row.scope_id
  form.department_tenant_id = row.department_tenant_id
  form.monthly_token_limit = row.monthly_token_limit
  form.costLimitYuan = Number((row.monthly_cost_limit_micros / 1_000_000).toFixed(4))
  form.warn_threshold_percent = row.warn_threshold_percent || 80
  form.over_limit_action = row.over_limit_action
  form.downgrade_pool_id = row.downgrade_pool_id || ''
  form.enabled = row.enabled
  dialogVisible.value = true
}

async function handleSubmit() {
  const tid = adminScopeTenantId.value
  if (!tid) return
  if (!editingId.value) {
    if (form.scope_type === 'department' && !form.department_tenant_id) {
      MessagePlugin.warning(t('finopsBudget.departmentRequired'))
      return
    }
    if (form.scope_type === 'user' && !String(form.scope_id || '').trim()) {
      MessagePlugin.warning(t('finopsBudget.userRequired'))
      return
    }
  }
  const tokenLimit = Math.max(0, Math.trunc(Number(form.monthly_token_limit) || 0))
  const costMicros = yuanToMicros(Number(form.costLimitYuan) || 0)
  if (tokenLimit === 0 && costMicros === 0) {
    MessagePlugin.warning(t('finopsBudget.limitZeroHint'))
    return
  }
  if (form.over_limit_action === 'downgrade_pool' && !form.downgrade_pool_id) {
    MessagePlugin.warning(t('finopsBudget.poolRequired'))
    return
  }

  saving.value = true
  try {
    if (editingId.value) {
      await updateBudgetQuota(tid, editingId.value, {
        monthly_token_limit: tokenLimit,
        monthly_cost_limit_micros: costMicros,
        warn_threshold_percent: form.warn_threshold_percent,
        over_limit_action: form.over_limit_action,
        downgrade_pool_id: form.over_limit_action === 'downgrade_pool' ? form.downgrade_pool_id : '',
        enabled: form.enabled,
      }, adminScopeConfig.value)
      MessagePlugin.success(t('finopsBudget.saveSuccess'))
    } else {
      await createBudgetQuota(tid, {
        scope_type: form.scope_type,
        scope_id: form.scope_type === 'user' ? form.scope_id : undefined,
        department_tenant_id: form.scope_type === 'department' ? form.department_tenant_id : undefined,
        monthly_token_limit: tokenLimit,
        monthly_cost_limit_micros: costMicros,
        warn_threshold_percent: form.warn_threshold_percent,
        over_limit_action: form.over_limit_action,
        downgrade_pool_id: form.over_limit_action === 'downgrade_pool' ? form.downgrade_pool_id : '',
        enabled: form.enabled,
      }, adminScopeConfig.value)
      MessagePlugin.success(t('finopsBudget.createSuccess'))
    }
    dialogVisible.value = false
    await loadAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('finopsBudget.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function handleDelete(row: BudgetQuotaView) {
  const tid = adminScopeTenantId.value
  if (!tid) return
  try {
    await deleteBudgetQuota(tid, row.id, adminScopeConfig.value)
    MessagePlugin.success(t('finopsBudget.deleteSuccess'))
    await loadAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('finopsBudget.saveFailed'))
  }
}

watch(adminScopeTenantId, () => {
  void loadAll()
})

onMounted(loadAll)

defineExpose({ reload: loadAll })
</script>

<style scoped lang="less">
.budget-panel {
  margin-top: 16px;
}

.budget-panel__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}

.budget-panel__title {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.budget-panel__subtitle {
  margin: 4px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.budget-panel__actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.budget-alerts {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 12px;
}

.budget-scope-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.budget-scope-name {
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.budget-dept-hint,
.budget-pool-name {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.budget-usage-cell {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.budget-usage-numbers {
  display: flex;
  gap: 10px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.budget-policy-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.budget-empty {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.budget-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.budget-form-inline {
  display: flex;
  gap: 12px;
}

.budget-form-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.budget-form-row--grow {
  flex: 1;
  min-width: 0;
}

.budget-form-label {
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--td-text-color-primary);

  &.required::after {
    content: ' *';
    color: var(--td-error-color);
  }
}

.budget-form-tip {
  margin: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}
</style>
