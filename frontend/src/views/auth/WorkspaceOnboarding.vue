<template>
  <main class="workspace-onboarding">
    <section class="workspace-card">
      <div class="workspace-mark" aria-hidden="true">
        <t-icon name="system-sum" size="30px" />
      </div>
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

      <!-- 阶段 1d（任务67/A51②③）：无部门用户在这里提交加入申请。
           组织架构开启时新用户没有独立空间，只能看到申请入口（A51①）。 -->
      <div v-if="departments.length" class="join-section">
        <h3 class="join-title">申请加入部门</h3>
        <p class="join-desc">组织架构已启用：选择部门提交加入申请，审批通过后即可使用知识库。</p>
        <div class="join-row">
          <t-select v-model="selectedDepartmentId" :options="departmentOptions" placeholder="选择部门" class="join-select" />
          <t-input v-model="joinReason" placeholder="申请理由（可选）" class="join-reason" />
          <t-button theme="primary" :loading="submittingJoin" @click="submitJoin">提交申请</t-button>
        </div>
        <div v-if="myRequests.length" class="join-status">
          <div v-for="r in myRequests" :key="r.id" class="join-status-row">
            <span>{{ departmentName(r.dept_tenant_id) }}</span>
            <t-tag
              :theme="r.status === 'pending' ? 'warning' : r.status === 'approved' ? 'success' : 'default'"
              size="small"
              variant="light"
            >
              {{ r.status === 'pending' ? '待审批' : r.status === 'approved' ? '已批准（请刷新）' : '已拒绝，可重新申请' }}
            </t-tag>
          </div>
        </div>
      </div>

      <button class="logout-link" type="button" @click="handleLogout">
        {{ $t('auth.logout') }}
      </button>
    </section>

    <CreateTenantDialog v-model:visible="createVisible" @created="onTenantCreated" />
    <MyInvitationsDialog v-model:visible="invitationsVisible" />
  </main>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import CreateTenantDialog from '@/components/CreateTenantDialog.vue'
import MyInvitationsDialog from '@/components/MyInvitationsDialog.vue'
import { logout as logoutApi } from '@/api/auth'
import type { TenantInfo } from '@/api/tenant'
import { useAuthStore } from '@/stores/auth'
import {
  createJoinRequest,
  listDepartments,
  listMyJoinRequests,
  type Department,
  type DepartmentJoinRequest,
} from '@/api/organization/departments'

const router = useRouter()
const authStore = useAuthStore()
const createVisible = ref(false)
const invitationsVisible = ref(false)
const policyLoading = ref(true)
const policyLoadFailed = ref(false)

// 阶段 1d（任务67/A51②③）：无部门用户的加入申请。
const departments = ref<Department[]>([])
const myRequests = ref<DepartmentJoinRequest[]>([])
const selectedDepartmentId = ref<number | null>(null)
const joinReason = ref('')
const submittingJoin = ref(false)

const departmentOptions = ref<Array<{ value: number; label: string }>>([])

async function loadJoinContext() {
  try {
    const [deptResp, mineResp] = await Promise.all([listDepartments(), listMyJoinRequests()])
    const list: Department[] = deptResp?.data?.departments || deptResp?.departments || []
    // 只允许申请启用中的部门。
    departments.value = list.filter((d) => d.status === 'active')
    departmentOptions.value = departments.value.map((d) => ({ value: d.id, label: d.name }))
    myRequests.value = mineResp?.data?.requests || mineResp?.requests || []
  } catch {
    // 组织架构未开启（403）或网络失败：静默——此区块不显示。
    departments.value = []
    myRequests.value = []
  }
}

function departmentName(id: number) {
  return departments.value.find((d) => d.id === id)?.name || `#${id}`
}

async function submitJoin() {
  if (!selectedDepartmentId.value) {
    MessagePlugin.warning('请选择部门')
    return
  }
  submittingJoin.value = true
  try {
    await createJoinRequest(selectedDepartmentId.value, joinReason.value.trim())
    MessagePlugin.success('申请已提交，等待公司管理员审批')
    joinReason.value = ''
    await loadJoinContext()
  } catch (err: any) {
    MessagePlugin.error(err?.message || '提交申请失败')
  } finally {
    submittingJoin.value = false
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
    await authStore.fetchPendingInvitationCount()
  } finally {
    policyLoading.value = false
  }
}

onMounted(async () => {
  await loadPolicy()
  await loadJoinContext()
})

watch(
  () => authStore.hasValidTenant,
  (ready) => {
    if (ready) router.replace('/platform/knowledge-bases')
  },
)

async function onTenantCreated(tenant: TenantInfo) {
  await authStore.refreshFromAuthMe()
  authStore.setSelectedTenant(tenant.id, tenant.name)
  await router.replace('/platform/knowledge-bases')
}

async function handleLogout() {
  await logoutApi()
  authStore.logout()
  await router.replace('/login')
}
</script>

<style scoped lang="less">
.workspace-onboarding {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 32px 20px;
  background:
    radial-gradient(circle at 20% 10%, color-mix(in srgb, var(--td-brand-color) 12%, transparent), transparent 38%),
    var(--td-bg-color-page);
}

.workspace-card {
  width: min(520px, 100%);
  padding: 44px;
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

h1 {
  margin: 0;
  color: var(--td-text-color-primary);
  font-size: 26px;
  line-height: 1.3;
}

.workspace-description,
.workspace-help {
  color: var(--td-text-color-secondary);
  line-height: 1.7;
}

.workspace-description {
  margin: 14px 0 28px;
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
  border: 0;
  padding: 6px 10px;
  color: var(--td-text-color-secondary);
  background: transparent;
  cursor: pointer;
}

.logout-link:hover {
  color: var(--td-brand-color);
}

/* 阶段 1d：加入申请区块 */
.join-section {
  margin-top: 20px;
  padding-top: 16px;
  border-top: 1px dashed var(--td-component-stroke);
  text-align: left;
}

.join-title {
  margin: 0 0 4px;
  font-size: var(--app-text-lg);
  font-weight: 600;
}

.join-desc {
  margin: 0 0 12px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.join-row {
  display: flex;
  gap: 8px;
  align-items: center;
}

.join-select {
  width: 180px;
  flex-shrink: 0;
}

.join-reason {
  flex: 1;
}

.join-status {
  margin-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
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

  .workspace-actions {
    grid-template-columns: 1fr;
  }
}
</style>
