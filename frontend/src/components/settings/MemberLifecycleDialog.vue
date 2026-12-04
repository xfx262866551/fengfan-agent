<template>
  <t-dialog
    :visible="visible"
    :header="dialogHeader"
    :confirm-btn="confirmBtnProps"
    :cancel-btn="cancelBtnProps"
    :close-on-overlay-click="!submitting"
    :close-btn="!submitting"
    placement="center"
    width="560px"
    @update:visible="onVisibleChange"
    @confirm="handlePrimaryClick"
    @cancel="handleSecondaryClick"
  >
    <div v-if="member" class="lifecycle-wizard">
      <div class="lifecycle-member-card">
        <div class="lifecycle-member-card__name">
          {{ member.username || member.email || member.user_id }}
        </div>
        <div class="lifecycle-member-card__meta">
          <span v-if="member.email">{{ member.email }}</span>
          <span v-if="member.department_name">
            <template v-if="member.email"> · </template>{{ member.department_name }}
          </span>
        </div>
      </div>

      <!-- 第一步：配置交接/调岗策略 -->
      <template v-if="step === 'form'">
        <template v-if="mode === 'offboard'">
          <t-form label-width="112px" class="lifecycle-form">
            <t-form-item :label="t('orgLifecycle.offboard.strategyLabel')">
              <t-radio-group v-model="assetStrategy" class="lifecycle-strategy-group">
                <t-radio value="transfer">
                  {{ t('orgLifecycle.offboard.strategyTransfer') }}
                </t-radio>
                <t-radio value="archive">
                  {{ t('orgLifecycle.offboard.strategyArchive') }}
                </t-radio>
              </t-radio-group>
            </t-form-item>

            <t-form-item v-if="assetStrategy === 'transfer'" :label="t('orgLifecycle.offboard.recipientLabel')">
              <t-select
                v-model="targetUserId"
                :options="recipientOptions"
                :loading="loadingOptions"
                :popup-props="selectPopupProps"
                filterable
                clearable
                :placeholder="t('orgLifecycle.offboard.recipientPlaceholder')"
              />
            </t-form-item>

            <t-form-item :label="t('orgLifecycle.common.reasonLabel')">
              <t-textarea
                v-model="reason"
                :maxlength="512"
                :autosize="{ minRows: 2, maxRows: 4 }"
                :placeholder="t('orgLifecycle.offboard.reasonPlaceholder')"
              />
            </t-form-item>
          </t-form>
        </template>

        <template v-else>
          <t-form label-width="112px" class="lifecycle-form">
            <t-form-item :label="t('orgLifecycle.transfer.targetDeptLabel')">
              <t-select
                v-model="targetDepartmentId"
                :options="departmentOptions"
                :loading="loadingOptions"
                :popup-props="selectPopupProps"
                filterable
                clearable
                :placeholder="t('orgLifecycle.transfer.targetDeptPlaceholder')"
              />
            </t-form-item>

            <t-form-item :label="t('orgLifecycle.transfer.roleLabel')">
              <t-select
                v-model="targetRole"
                :options="roleOptions"
                :popup-props="selectPopupProps"
              />
            </t-form-item>

            <t-form-item :label="t('orgLifecycle.transfer.keepGrantsLabel')">
              <div class="lifecycle-switch-wrap">
                <t-switch v-model="keepOldDepartmentGrants" />
                <span class="lifecycle-switch-hint">
                  {{ t('orgLifecycle.transfer.keepGrantsHint') }}
                </span>
              </div>
            </t-form-item>

            <t-form-item :label="t('orgLifecycle.common.reasonLabel')">
              <t-textarea
                v-model="reason"
                :maxlength="512"
                :autosize="{ minRows: 2, maxRows: 4 }"
                :placeholder="t('orgLifecycle.transfer.reasonPlaceholder')"
              />
            </t-form-item>
          </t-form>
        </template>
      </template>

      <!-- 第二步：二次确认摘要 -->
      <template v-else>
        <t-alert
          :theme="mode === 'offboard' ? 'error' : 'warning'"
          :message="mode === 'offboard' ? t('orgLifecycle.offboard.confirmWarning') : t('orgLifecycle.transfer.confirmWarning')"
          class="lifecycle-confirm-alert"
        />
        <dl class="lifecycle-summary-list">
          <div class="lifecycle-summary-row">
            <dt>{{ t('orgLifecycle.common.targetEmployee') }}</dt>
            <dd>{{ member.username || member.email || member.user_id }}</dd>
          </div>
          <template v-if="mode === 'offboard'">
            <div class="lifecycle-summary-row">
              <dt>{{ t('orgLifecycle.offboard.strategyLabel') }}</dt>
              <dd>
                {{
                  assetStrategy === 'transfer'
                    ? t('orgLifecycle.offboard.summaryTransfer', { name: selectedRecipientLabel })
                    : t('orgLifecycle.offboard.strategyArchive')
                }}
              </dd>
            </div>
            <div class="lifecycle-summary-row">
              <dt>{{ t('orgLifecycle.offboard.effectsLabel') }}</dt>
              <dd>{{ t('orgLifecycle.offboard.effectsDesc') }}</dd>
            </div>
          </template>
          <template v-else>
            <div class="lifecycle-summary-row">
              <dt>{{ t('orgLifecycle.transfer.targetDeptLabel') }}</dt>
              <dd>{{ selectedDepartmentLabel }}</dd>
            </div>
            <div class="lifecycle-summary-row">
              <dt>{{ t('orgLifecycle.transfer.roleLabel') }}</dt>
              <dd>{{ selectedRoleLabel }}</dd>
            </div>
            <div class="lifecycle-summary-row">
              <dt>{{ t('orgLifecycle.transfer.keepGrantsLabel') }}</dt>
              <dd>
                {{
                  keepOldDepartmentGrants
                    ? t('orgLifecycle.transfer.keepGrantsYes')
                    : t('orgLifecycle.transfer.keepGrantsNo')
                }}
              </dd>
            </div>
          </template>
          <div v-if="reason.trim()" class="lifecycle-summary-row">
            <dt>{{ t('orgLifecycle.common.reasonLabel') }}</dt>
            <dd>{{ reason.trim() }}</dd>
          </div>
        </dl>
      </template>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  listCompanyMembers,
  listDepartments,
  offboardCompanyMember,
  transferCompanyMemberDepartment,
  type CompanyMember,
  type Department,
  type OffboardAssetStrategy,
} from '@/api/organization/departments'

export interface LifecycleMemberTarget {
  user_id: string
  username?: string
  email?: string
  department_id?: number
  department_name?: string
}

const props = defineProps<{
  visible: boolean
  mode: 'offboard' | 'transfer'
  member: LifecycleMemberTarget | null
}>()

const emit = defineEmits<{
  'update:visible': [value: boolean]
  completed: []
}>()

const { t } = useI18n()

const step = ref<'form' | 'confirm'>('form')
const submitting = ref(false)
const loadingOptions = ref(false)

const assetStrategy = ref<OffboardAssetStrategy>('transfer')
const targetUserId = ref('')
const targetDepartmentId = ref<number | undefined>(undefined)
const targetRole = ref<'viewer' | 'contributor' | 'admin'>('contributor')
const keepOldDepartmentGrants = ref(false)
const reason = ref('')

const companyMembers = ref<CompanyMember[]>([])
const departments = ref<Department[]>([])

const selectPopupProps = {
  zIndex: 6400,
  overlayClassName: 'member-lifecycle-select-popup',
}

const dialogHeader = computed(() =>
  props.mode === 'offboard'
    ? t('orgLifecycle.offboard.dialogTitle')
    : t('orgLifecycle.transfer.dialogTitle'),
)

const recipientOptions = computed(() => {
  const selfId = props.member?.user_id || ''
  return companyMembers.value
    .filter((m) => m.user_id && m.user_id !== selfId)
    .map((m) => {
      const name = m.username || m.email || m.user_id
      const mail = m.username && m.email ? ` (${m.email})` : ''
      const dept = m.department_name ? ` · ${m.department_name}` : ''
      return { value: m.user_id, label: `${name}${mail}${dept}` }
    })
})

const departmentOptions = computed(() => {
  const curDept = props.member?.department_id
  return departments.value
    .filter((d) => d.status === 'active' && d.id !== curDept)
    .map((d) => ({ value: d.id, label: d.name }))
})

const roleOptions = computed(() => [
  { value: 'contributor' as const, label: t('tenantMember.role.contributor') },
  { value: 'viewer' as const, label: t('tenantMember.role.viewer') },
  { value: 'admin' as const, label: t('tenantMember.role.admin') },
])

const selectedRecipientLabel = computed(
  () => recipientOptions.value.find((o) => o.value === targetUserId.value)?.label || targetUserId.value,
)

const selectedDepartmentLabel = computed(
  () => departmentOptions.value.find((o) => o.value === targetDepartmentId.value)?.label || String(targetDepartmentId.value || ''),
)

const selectedRoleLabel = computed(
  () => roleOptions.value.find((o) => o.value === targetRole.value)?.label || targetRole.value,
)

const canProceed = computed(() => {
  if (!props.member) return false
  if (props.mode === 'offboard') {
    return assetStrategy.value === 'archive' || Boolean(targetUserId.value.trim())
  }
  return typeof targetDepartmentId.value === 'number' && targetDepartmentId.value > 0
})

const confirmBtnProps = computed(() => ({
  content:
    step.value === 'form'
      ? t('orgLifecycle.common.nextStep')
      : props.mode === 'offboard'
        ? t('orgLifecycle.offboard.confirmButton')
        : t('orgLifecycle.transfer.confirmButton'),
  theme: (props.mode === 'offboard' && step.value === 'confirm' ? 'danger' : 'primary') as 'danger' | 'primary',
  disabled: step.value === 'form' && !canProceed.value,
  loading: submitting.value,
}))

const cancelBtnProps = computed(() => ({
  content: step.value === 'confirm' ? t('common.back') : t('common.cancel'),
  disabled: submitting.value,
}))

function resetForm() {
  step.value = 'form'
  assetStrategy.value = 'transfer'
  targetUserId.value = ''
  targetDepartmentId.value = undefined
  targetRole.value = 'contributor'
  keepOldDepartmentGrants.value = false
  reason.value = ''
}

async function loadPickerOptions() {
  loadingOptions.value = true
  try {
    if (props.mode === 'offboard') {
      const resp = await listCompanyMembers()
      companyMembers.value = resp?.data?.members || resp?.members || []
    } else {
      const resp = await listDepartments()
      departments.value = resp?.data?.departments || resp?.departments || []
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('orgLifecycle.common.loadFailed'))
  } finally {
    loadingOptions.value = false
  }
}

watch(
  () => [props.visible, props.mode, props.member?.user_id] as const,
  ([vis]) => {
    if (vis) {
      resetForm()
      void loadPickerOptions()
    }
  },
  { immediate: true },
)

function onVisibleChange(v: boolean) {
  if (!v && submitting.value) return
  emit('update:visible', v)
}

function handleSecondaryClick() {
  if (submitting.value) return
  if (step.value === 'confirm') {
    step.value = 'form'
    return
  }
  emit('update:visible', false)
}

async function handlePrimaryClick() {
  if (step.value === 'form') {
    if (!canProceed.value) {
      MessagePlugin.warning(
        props.mode === 'offboard'
          ? t('orgLifecycle.offboard.recipientRequired')
          : t('orgLifecycle.transfer.targetDeptRequired'),
      )
      return
    }
    step.value = 'confirm'
    return
  }
  if (!props.member || submitting.value) return
  submitting.value = true
  try {
    if (props.mode === 'offboard') {
      const resp = await offboardCompanyMember(props.member.user_id, {
        asset_strategy: assetStrategy.value,
        target_user_id: assetStrategy.value === 'transfer' ? targetUserId.value.trim() : undefined,
        reason: reason.value.trim(),
      })
      if (resp?.success === false) {
        MessagePlugin.error(resp?.message || t('orgLifecycle.offboard.failed'))
        return
      }
      MessagePlugin.success(t('orgLifecycle.offboard.success'))
    } else {
      if (!targetDepartmentId.value) return
      const resp = await transferCompanyMemberDepartment(props.member.user_id, {
        target_department_id: targetDepartmentId.value,
        keep_old_department_grants: keepOldDepartmentGrants.value,
        role: targetRole.value,
        reason: reason.value.trim(),
      })
      if (resp?.success === false) {
        MessagePlugin.error(resp?.message || t('orgLifecycle.transfer.failed'))
        return
      }
      MessagePlugin.success(t('orgLifecycle.transfer.success'))
    }
    emit('completed')
    emit('update:visible', false)
  } catch (err: any) {
    MessagePlugin.error(
      err?.message ||
        (props.mode === 'offboard' ? t('orgLifecycle.offboard.failed') : t('orgLifecycle.transfer.failed')),
    )
  } finally {
    submitting.value = false
  }
}
</script>

<style lang="less" scoped>
.lifecycle-wizard {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);
}

.lifecycle-member-card {
  padding: var(--app-space-3) var(--app-space-4);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
  border: 1px solid var(--td-component-stroke);

  &__name {
    font-size: var(--app-text-base);
    font-weight: 600;
    color: var(--td-text-color-primary);
  }

  &__meta {
    margin-top: var(--app-space-1);
    font-size: var(--app-text-sm);
    color: var(--td-text-color-secondary);
  }
}

.lifecycle-strategy-group {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.lifecycle-switch-wrap {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.lifecycle-switch-hint {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.lifecycle-summary-list {
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  padding: var(--app-space-3) var(--app-space-4);
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
}

.lifecycle-summary-row {
  display: flex;
  gap: var(--app-space-3);
  font-size: var(--app-text-md);
  line-height: 1.5;

  dt {
    flex: 0 0 108px;
    color: var(--td-text-color-secondary);
    margin: 0;
  }

  dd {
    flex: 1;
    margin: 0;
    color: var(--td-text-color-primary);
    word-break: break-word;
  }
}
</style>
