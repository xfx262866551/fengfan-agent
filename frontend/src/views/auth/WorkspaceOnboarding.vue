<template>
  <main class="workspace-onboarding">
    <section class="workspace-card">
      <div class="workspace-mark" :class="{ 'workspace-mark--brand': orgModeEnabled }" aria-hidden="true">
        <img v-if="orgModeEnabled" :src="`${basePath}logo/icon.svg`" :alt="uiCommon.brandAlt" class="org-brand-mark" width="52"
          height="52" />
        <t-icon v-else name="system-sum" size="30px" />
      </div>

      <!-- 任务119/A51：组织架构开启时彻底屏蔽原版「创建工作空间 / 查看空间邀请」入口，
           新用户无部门仅见「欢迎加入公司，请申请加入所属部门」纯净界面。 -->
      <template v-if="orgModeEnabled">
        <h1>{{ copy.title }}</h1>
        <p class="workspace-description">{{ copy.subtitle }}</p>

        <div v-if="policyLoading" class="policy-loading">
          <t-loading size="small" />
          <span>{{ $t('auth.workspaceOnboarding.loadingPolicy') }}</span>
        </div>
        <div v-else-if="policyLoadFailed" class="policy-error" role="alert">
          <t-icon name="error-circle" size="20px" aria-hidden="true" />
          <span>{{ $t('auth.workspaceOnboarding.policyLoadFailed') }}</span>
          <t-button size="small" variant="text" @click="loadPolicy">
            {{ $t('auth.workspaceOnboarding.retry') }}
          </t-button>
        </div>

        <div v-else class="join-section join-section--primary">
          <div v-if="departments.length > 0" class="join-form">
            <!-- 选中后立刻收起下拉：默认弹层会盖住备注框与「提交入部申请」按钮。 -->
            <t-select v-model="selectedDepartmentId" v-model:popup-visible="deptPopupVisible"
              :options="departmentOptions" :placeholder="copy.selectDept" size="large" class="join-select-full"
              :popup-props="{ attach: 'body' }" @change="deptPopupVisible = false" />
            <t-input v-model="joinReason" :placeholder="copy.reasonPlaceholder" size="large" />
            <div class="join-btn-row">
              <t-button theme="primary" size="large" block :loading="submittingJoin" @click="submitJoin">
                {{ copy.submit }}
              </t-button>
              <t-button theme="default" variant="outline" size="large" :loading="checkingStatus"
                @click="refreshApprovalStatus">
                <template #icon><t-icon name="refresh" /></template>
                {{ copy.refreshBtn }}
              </t-button>
            </div>
          </div>
          <div v-else class="invite-only-notice">
            <t-icon name="info-circle" size="20px" aria-hidden="true" />
            <span>{{ copy.noDepts }}</span>
          </div>

          <div v-if="myRequests.length > 0" class="join-status">
            <div class="join-status__title">{{ copy.myRequestsTitle }}</div>
            <div v-for="r in myRequests" :key="r.id" class="join-status-row">
              <span>{{ departmentName(r.dept_tenant_id) }}</span>
              <t-tag
                :theme="r.status === 'pending' ? 'warning' : r.status === 'approved' ? 'success' : 'default'"
                size="small"
                variant="light"
              >
                {{ statusLabel(r.status) }}
              </t-tag>
            </div>
          </div>
        </div>
      </template>

      <template v-else>
        <h1 v-if="authStore.canCreateTenant">{{ $t('auth.workspaceOnboarding.title') }}</h1>
        <h1 v-else>{{ $t('auth.workspaceOnboarding.inviteOnlyTitle') }}</h1>
        <p v-if="authStore.canCreateTenant" class="workspace-description">
          {{ $t('auth.workspaceOnboarding.description') }}
        </p>
        <p v-else class="workspace-description">
          {{ $t('auth.workspaceOnboarding.inviteOnlyDescription') }}
        </p>

        <div v-if="policyLoading" class="policy-loading">
          <t-loading size="small" />
          <span>{{ $t('auth.workspaceOnboarding.loadingPolicy') }}</span>
        </div>
        <div v-else-if="policyLoadFailed" class="policy-error" role="alert">
          <t-icon name="error-circle" size="20px" aria-hidden="true" />
          <span>{{ $t('auth.workspaceOnboarding.policyLoadFailed') }}</span>
          <t-button size="small" variant="text" @click="loadPolicy">
            {{ $t('auth.workspaceOnboarding.retry') }}
          </t-button>
        </div>

        <template v-else>
          <div v-if="!authStore.canCreateTenant" class="invite-only-notice">
            <t-icon name="lock-on" size="20px" aria-hidden="true" />
            <span>{{ $t('auth.workspaceOnboarding.inviteOnlyNotice') }}</span>
          </div>

          <div class="workspace-actions" :class="{ 'workspace-actions--single': !authStore.canCreateTenant }">
            <t-button v-if="authStore.canCreateTenant" theme="primary" size="large" @click="createVisible = true">
              <template #icon><t-icon name="add" /></template>
              {{ $t('auth.workspaceOnboarding.create') }}
            </t-button>
            <t-button
              :theme="authStore.canCreateTenant ? 'default' : 'primary'"
              :variant="authStore.canCreateTenant ? 'outline' : 'base'"
              size="large"
              @click="invitationsVisible = true"
            >
              <template #icon><t-icon name="mail" /></template>
              {{ $t('auth.workspaceOnboarding.invitations') }}
              <template v-if="authStore.pendingInvitationCount > 0">
                ({{ authStore.pendingInvitationCount }})
              </template>
            </t-button>
          </div>
        </template>

        <p v-if="!policyLoading && !policyLoadFailed && authStore.canCreateTenant" class="workspace-help">
          {{ $t('auth.workspaceOnboarding.help') }}
        </p>
        <p v-else-if="!policyLoading && !policyLoadFailed" class="workspace-help">
          {{ $t('auth.workspaceOnboarding.inviteOnlyHelp') }}
        </p>
      </template>

      <button class="logout-link" type="button" @click="handleLogout">
        {{ $t('auth.logout') }}
      </button>
    </section>

    <CreateTenantDialog v-if="!orgModeEnabled" v-model:visible="createVisible" @created="onTenantCreated" />
    <MyInvitationsDialog v-if="!orgModeEnabled" v-model:visible="invitationsVisible" />
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getUiPolishCopy } from '@/i18n/uiPolishCopy'
import { MessagePlugin } from 'tdesign-vue-next'
import CreateTenantDialog from '@/components/CreateTenantDialog.vue'
import MyInvitationsDialog from '@/components/MyInvitationsDialog.vue'
import { logout as logoutApi } from '@/api/auth'
import type { TenantInfo } from '@/api/tenant'
import { useAuthStore } from '@/stores/auth'
import { getEnterpriseCopy } from '@/i18n/enterpriseOverrides'
import {
  createJoinRequest,
  listDepartments,
  listMyJoinRequests,
  type Department,
  type DepartmentJoinRequest,
} from '@/api/organization/departments'

const router = useRouter()
const { locale } = useI18n()
const authStore = useAuthStore()
const basePath = import.meta.env.BASE_URL || '/'
const copy = computed(() => getEnterpriseCopy(locale.value).onboarding)
const uiCommon = computed(() => getUiPolishCopy(locale.value).common)

const orgModeEnabled = ref(true)
const createVisible = ref(false)
const invitationsVisible = ref(false)
const policyLoading = ref(true)
const policyLoadFailed = ref(false)
const checkingStatus = ref(false)

// 阶段 1d（任务67/119/A51）：无部门用户的加入申请。
const departments = ref<Department[]>([])
const myRequests = ref<DepartmentJoinRequest[]>([])
const selectedDepartmentId = ref<number | null>(null)
// 受控弹层可见性：选完部门立即收起（t-select 默认不自动关）。
const deptPopupVisible = ref(false)
const joinReason = ref('')
const submittingJoin = ref(false)

const departmentOptions = ref<Array<{ value: number; label: string }>>([])

async function loadJoinContext() {
  try {
    const [deptResp, mineResp] = await Promise.all([listDepartments(), listMyJoinRequests()])
    orgModeEnabled.value = true
    const list: Department[] = deptResp?.data?.departments || deptResp?.departments || []
    departments.value = list.filter((d) => d.status === 'active')
    departmentOptions.value = departments.value.map((d) => ({ value: d.id, label: d.name }))
    myRequests.value = mineResp?.data?.requests || mineResp?.requests || []
  } catch {
    // 组织架构明确未启用时回退到原版多空间引导
    orgModeEnabled.value = false
    departments.value = []
    myRequests.value = []
  }
}

function departmentName(id: number) {
  return departments.value.find((d) => d.id === id)?.name || `#${id}`
}

function statusLabel(status: string) {
  if (status === 'pending') return copy.value.statusPending
  if (status === 'approved') return copy.value.statusApproved
  return copy.value.statusRejected
}

async function submitJoin() {
  if (!selectedDepartmentId.value) {
    MessagePlugin.warning(copy.value.selectWarning)
    return
  }
  submittingJoin.value = true
  try {
    await createJoinRequest(selectedDepartmentId.value, joinReason.value.trim())
    MessagePlugin.success(copy.value.submitSuccess)
    joinReason.value = ''
    await loadJoinContext()
  } catch (err: any) {
    MessagePlugin.error(err?.message || copy.value.submitError)
  } finally {
    submittingJoin.value = false
  }
}

async function refreshApprovalStatus() {
  checkingStatus.value = true
  try {
    await authStore.refreshFromAuthMe()
    await loadJoinContext()
    if (authStore.hasValidTenant) {
      MessagePlugin.success(copy.value.approvedRedirectNotice)
      await router.replace('/platform/office')
    } else {
      MessagePlugin.info(copy.value.pendingNotice)
    }
  } finally {
    checkingStatus.value = false
  }
}

async function loadPolicy() {
  policyLoading.value = true
  policyLoadFailed.value = false
  try {
    const refreshed = await authStore.refreshFromAuthMe()
    if (!refreshed) {
      policyLoadFailed.value = true
      return
    }
    if (!orgModeEnabled.value) {
      await authStore.fetchPendingInvitationCount()
    }
  } finally {
    policyLoading.value = false
  }
}

onMounted(async () => {
  await loadJoinContext()
  await loadPolicy()
})

watch(
  () => authStore.hasValidTenant,
  (ready) => {
    if (ready) router.replace('/platform/office')
  },
)

async function onTenantCreated(tenant: TenantInfo) {
  await authStore.refreshFromAuthMe()
  authStore.setSelectedTenant(tenant.id, tenant.name)
  await router.replace('/platform/office')
}

async function handleLogout() {
  try {
    await logoutApi()
  } catch {
    // Ignore expired token 401 or network failures so local session is always cleared.
  } finally {
    authStore.logout()
    await router.replace('/login')
  }
}
</script>

<style scoped lang="less">
.workspace-onboarding {
  min-height: 100vh;
  display: grid;
  place-items: center;
  // 1440×900 与 1280×720 下都不该冒出无意义的页面级滚动条：
  // 上下留白收紧，卡片自身高度足够时正好一屏放下。
  padding: 24px 20px;
  background:
    radial-gradient(circle at 20% 10%, rgba(29, 78, 216, 0.14), transparent 42%),
    radial-gradient(circle at 80% 90%, rgba(56, 189, 248, 0.12), transparent 40%),
    var(--td-bg-color-page);
}

.workspace-card {
  width: min(540px, 100%);
  padding: 42px;
  border: 1px solid var(--td-component-stroke);
  border-radius: 20px;
  background: var(--td-bg-color-container);
  box-shadow: var(--td-shadow-2);
  text-align: center;
}

.workspace-mark {
  width: 64px;
  height: 64px;
  margin: 0 auto 22px;
  display: grid;
  place-items: center;
  border-radius: 18px;
  color: var(--td-brand-color);
  background: var(--td-brand-color-light);
}

.workspace-mark--brand {
  background: rgba(29, 78, 216, 0.08);
}

.org-brand-mark {
  display: block;
  object-fit: contain;
}

h1 {
  margin: 0;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-4xl);
  line-height: 1.35;
}

.workspace-description,
.workspace-help {
  color: var(--td-text-color-secondary);
  line-height: 1.7;
}

.workspace-description {
  margin: 12px 0 24px;
  font-size: var(--app-text-base);
}

.workspace-actions {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.workspace-actions--single {
  grid-template-columns: minmax(220px, 1fr);
}

.policy-loading,
.invite-only-notice,
.policy-error {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 52px;
  margin-bottom: 18px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
}

.policy-error {
  flex-wrap: wrap;
  padding: 12px 16px;
  border-radius: var(--app-radius-lg);
  color: var(--td-error-color);
  background: var(--td-error-color-light);
}

.invite-only-notice {
  padding: 12px 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  color: var(--td-text-color-primary);
  background: var(--td-bg-color-secondarycontainer);
  line-height: 1.5;
}

.invite-only-notice :deep(.t-icon) {
  flex: 0 0 auto;
  color: var(--td-text-color-secondary);
}

.workspace-help {
  margin: 24px 0 8px;
  font-size: var(--app-text-md);
}

.logout-link {
  margin-top: 20px;
  border: 0;
  padding: 6px 10px;
  color: var(--td-text-color-secondary);
  background: transparent;
  cursor: pointer;
}

.logout-link:hover {
  color: var(--td-brand-color);
}

/* 阶段 1d：纯净入部申请表单 */
.join-section {
  margin-top: 8px;
  text-align: left;
}

.join-section--primary {
  padding-top: 8px;
}

.join-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.join-select-full {
  width: 100%;
}

.join-btn-row {
  display: flex;
  gap: 10px;
  align-items: center;
  margin-top: 4px;
}

.join-status {
  margin-top: 18px;
  padding-top: 14px;
  border-top: 1px dashed var(--td-component-stroke);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.join-status__title {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.join-status-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

@media (max-width: 560px) {
  .workspace-card {
    padding: 32px 22px;
  }

  .workspace-actions,
  .join-btn-row {
    grid-template-columns: 1fr;
    flex-direction: column;
  }
}
</style>
