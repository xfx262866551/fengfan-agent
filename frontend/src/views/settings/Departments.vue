<template>
  <div class="departments-settings">
    <div class="section-header">
      <div class="section-header-row">
        <div class="section-header-titlewrap">
          <h2>{{ d.pageTitle }}</h2>
          <p class="section-desc">
            {{ d.pageDesc }}
          </p>
        </div>
        <div class="departments-header-actions">
          <t-button v-if="isCompanyAdmin" variant="outline" size="small" @click="openConfig('brand')">
            {{ t('officeCollaboration.config.brand.tab') }}
          </t-button>
          <t-button v-if="canManageMembers" variant="outline" size="small" @click="openConfig('seats')">
            {{ t('officeCollaboration.config.seats.tab') }}
          </t-button>
          <t-button v-if="isCompanyAdmin" theme="primary" size="small" @click="openCreate">
            <template #icon><t-icon name="add" /></template>
            {{ d.createBtn }}
          </t-button>
        </div>
      </div>
    </div>

    <!-- 任务189/A100：三端 IM 组织同步状态条与一键触发（公司管理员专属）。
         刻意不做成独立菜单：组织同步是"部门管理"的一部分，放在这里管理员
         才会在同一屏里看到"同步来的部门"与"手工部门"的差别。 -->
    <section v-if="isCompanyAdmin" class="org-card im-sync-card">
      <header class="org-card-header">
        <span class="org-card-title">{{ t('imDirectorySync.title') }}</span>
        <t-button variant="text" size="small" :loading="imSyncLoading" @click="refreshIMSyncStatus">
          <template #icon><t-icon name="refresh" /></template>
          {{ t('imDirectorySync.refresh') }}
        </t-button>
      </header>
      <p class="im-sync-hint">{{ t('imDirectorySync.hint') }}</p>
      <div v-if="imSyncProviders.length" class="im-sync-list">
        <div v-for="item in imSyncProviders" :key="item.provider" class="im-sync-row">
          <div class="im-sync-row__main">
            <span class="im-sync-row__name">{{ providerLabel(item.provider) }}</span>
            <t-tag :theme="item.configured ? 'success' : 'default'" size="small" variant="light">
              {{ item.configured ? t('imDirectorySync.configured') : t('imDirectorySync.notConfigured') }}
            </t-tag>
            <span class="im-sync-row__meta">
              {{ item.last_sync_at
                ? t('imDirectorySync.lastSync', { time: formatSyncTime(item.last_sync_at) })
                : t('imDirectorySync.neverSynced') }}
            </span>
            <span v-if="item.last_error" class="im-sync-row__error">
              {{ t('imDirectorySync.lastError', { error: item.last_error }) }}
            </span>
          </div>
          <t-button
            size="small"
            variant="outline"
            :disabled="!item.configured || !!imSyncTriggering"
            :loading="imSyncTriggering === item.provider"
            @click="triggerIMSync(item.provider)"
          >
            {{ t('imDirectorySync.trigger') }}
          </t-button>
        </div>
      </div>
      <p v-else-if="!imSyncLoading" class="im-sync-empty">{{ t('imDirectorySync.empty') }}</p>
    </section>

    <!-- 部门列表 -->
    <section class="org-card">
      <header class="org-card-header">
        <span class="org-card-title">{{ d.listTitle }}</span>
        <t-button variant="text" size="small" :loading="loading" @click="refreshAll">
          <template #icon><t-icon name="refresh" /></template>
          {{ d.refreshBtn }}
        </t-button>
      </header>
      <t-table
        v-if="departments.length"
        size="small"
        row-key="id"
        :data="departments"
        :columns="departmentColumns"
        :bordered="false"
      >
        <template #status="{ row }">
          <t-tag :theme="row.status === 'active' ? 'success' : 'default'" size="small" variant="light">
            {{ row.status === 'active' ? d.statusActive : d.statusDisabled }}
          </t-tag>
        </template>
        <template #actions="{ row }">
          <t-space v-if="isCompanyAdmin" size="8px">
            <t-button variant="text" size="small" @click="openSpaceEditor(row)">
              {{ t('officeCollaboration.config.space.edit') }}
            </t-button>
            <t-button variant="text" size="small" @click="openManagers(row)">{{ d.managersBtn }}</t-button>
            <t-button
              v-if="row.status === 'active'"
              theme="danger"
              variant="text"
              size="small"
              @click="toggleStatus(row, 'disabled')"
            >
              {{ d.disableBtn }}
            </t-button>
            <t-button v-else theme="primary" variant="text" size="small" @click="toggleStatus(row, 'active')">
              {{ d.restoreBtn }}
            </t-button>
          </t-space>
        </template>
      </t-table>
      <div v-else class="org-empty">{{ d.emptyDepts }}</div>
    </section>

    <!-- 待审批区：加入申请（仅公司管理员可见与可操作） -->
    <section v-if="isCompanyAdmin" class="org-card">
      <header class="org-card-header">
        <span class="org-card-title">{{ d.joinPendingTitle }}</span>
        <span class="org-card-count">{{ pendingJoinRequests.length }}</span>
      </header>
      <t-table
        v-if="pendingJoinRequests.length"
        size="small"
        row-key="id"
        :data="pendingJoinRequests"
        :columns="joinRequestColumns"
        :bordered="false"
      >
        <template #applicant="{ row }">
          <span>{{ row.username || row.email || row.user_id }}</span>
          <span v-if="row.email && row.username" class="org-member-email"> ({{ row.email }})</span>
        </template>
        <template #dept="{ row }">{{ departmentName(row.dept_tenant_id) }}</template>
        <template #actions="{ row }">
          <t-space size="8px">
            <t-button theme="primary" variant="text" size="small" @click="reviewJoin(row, 'approve')">{{ d.approveBtn }}</t-button>
            <t-button theme="danger" variant="text" size="small" @click="reviewJoin(row, 'reject')">{{ d.rejectBtn }}</t-button>
          </t-space>
        </template>
      </t-table>
      <div v-else class="org-empty">{{ d.emptyJoinRequests }}</div>
    </section>

    <!-- 待审批区：借调申请 -->
    <section class="org-card org-card--borrow">
      <header class="org-card-header">
        <span class="org-card-title">{{ d.borrowPendingTitle }}</span>
        <span class="org-card-count">{{ pendingBorrowRequests.length }}</span>
      </header>
      <t-table
        v-if="pendingBorrowRequests.length"
        size="small"
        row-key="id"
        :data="pendingBorrowRequests"
        :columns="borrowRequestColumns"
        :bordered="false"
      >
        <template #kb="{ row }">{{ kbName(row.kb_id) }}</template>
        <!-- 任务175/P2：优先展示申请人真实姓名，兜底邮箱/短 ID；
             长理由悬浮可看全文（表格是 ellipsis 省略的）。 -->
        <template #requester="{ row }">
          <span class="borrow-requester">{{ requesterLabel(row) }}</span>
        </template>
        <template #days="{ row }">{{ row.days ? fmtUiPolish(d.daysUnit, { days: row.days }) : d.permanent }}</template>
        <template #reason="{ row }">
          <span class="borrow-reason" :title="row.reason || ''">{{ row.reason }}</span>
        </template>
        <template #actions="{ row }">
          <t-space size="8px">
            <t-button theme="primary" variant="text" size="small" @click="openBorrowReview(row, true)">
              {{ d.approveBtn }}
            </t-button>
            <t-button theme="danger" variant="text" size="small" @click="openBorrowReject(row)">{{ d.rejectBtn }}</t-button>
          </t-space>
        </template>
      </t-table>
      <div v-else class="org-empty">{{ d.emptyBorrowRequests }}</div>
    </section>

    <!-- 借到本部门授权：二次分配给本部门成员（PRD 8-37/8-41：先批准借到部门、再由本部门管理者分配成员） -->
    <section v-if="canManageMembers" class="org-card">
      <header class="org-card-header">
        <span class="org-card-title">{{ d.assignGrantsTitle }}</span>
        <span class="org-card-count">{{ assignableDepartmentGrants.length }}</span>
      </header>
      <p class="section-desc">{{ d.assignGrantsDesc }}</p>
      <t-table
        v-if="assignableDepartmentGrants.length"
        size="small"
        row-key="grant_id"
        :data="assignableDepartmentGrants"
        :columns="departmentGrantColumns"
        :bordered="false"
      >
        <template #kb="{ row }">{{ row.kb_name || kbName(row.kb_id) }}</template>
        <template #dept="{ row }">{{ row.grantee_tenant_id ? departmentName(row.grantee_tenant_id) : (tenantId ? departmentName(tenantId) : '-') }}</template>
        <template #expires="{ row }">{{ formatGrantExpiry(row.expires_at) }}</template>
        <template #actions="{ row }">
          <t-button theme="primary" variant="text" size="small" @click="openAssignGrant(row)">
            {{ d.assignMembersBtn }}
          </t-button>
        </template>
      </t-table>
      <div v-else class="org-empty">{{ d.emptyAssignGrants }}</div>
    </section>

    <!-- 岗位与工位：仅公司管理员或本部门管理员可见；普通员工不展示团队监控。 -->
    <section v-if="canManageMembers" class="org-card">
      <header class="org-card-header">
        <span class="org-card-title">{{ t('officeCollaboration.config.members.title') }}</span>
        <span class="org-card-count">{{ companyMembers.length }}</span>
      </header>
      <p class="section-desc">{{ t('officeCollaboration.config.members.hint') }}</p>
      <t-table
        v-if="companyMembers.length"
        class="dept-members-table"
        size="small"
        row-key="user_id"
        table-layout="fixed"
        :data="companyMembers"
        :columns="companyMemberColumns"
        :bordered="false"
      >
        <template #employee="{ row }">
          <div class="org-member-cell" :title="row.email ? `${row.username || ''} (${row.email})` : (row.username || row.user_id)">
            <span class="org-member-name">{{ row.username || row.email || row.user_id }}</span>
            <span v-if="row.email && row.username" class="org-member-email">{{ row.email }}</span>
          </div>
        </template>
        <template #role="{ row }">{{ memberRoleLabel(row.role) }}</template>
        <template #profile="{ row }">
          <div class="profile-editor">
            <t-input
              v-model="profileDrafts[row.user_id].job_title"
              size="small"
              :maxlength="64"
              :aria-label="t('officeCollaboration.config.members.jobTitle')"
            />
            <t-select v-model="profileDrafts[row.user_id].job_category" size="small">
              <t-option
                v-for="category in jobCategories"
                :key="category.value"
                :value="category.value"
                :label="t(`officeCollaboration.config.members.categories.${category.value}`)"
              />
            </t-select>
            <t-input-number
              v-model="profileDrafts[row.user_id].seat_index"
              size="small"
              :min="0"
              :max="999"
              :step="1"
              theme="normal"
              :aria-label="t('officeCollaboration.config.members.seatIndex')"
            />
          </div>
        </template>
        <template #actions="{ row }">
          <!-- 任务184/185 复核返工 P1-2：外层条件曾把部门管理员本人行的保存按钮一起隐藏。
               岗位编辑按 canEditProfile 判定（后端允许部门管理员改自己），
               只有调岗/离职这类高危操作才排除本人行。 -->
          <div
            v-if="canEditProfile(row) || (isCompanyAdmin && row.user_id !== currentUserId)"
            class="dept-member-actions"
          >
            <t-button
              v-if="canEditProfile(row)"
              variant="text"
              size="small"
              class="dept-action-btn"
              :loading="savingProfileId === row.user_id"
              @click="saveProfile(row)"
            >
              {{ t('officeCollaboration.config.save') }}
            </t-button>
            <template v-if="isCompanyAdmin && row.user_id !== currentUserId">
              <t-button variant="text" size="small" class="dept-action-btn" @click="openLifecycle('transfer', row)">
                {{ t('orgLifecycle.transfer.button') }}
              </t-button>
              <t-button theme="danger" variant="text" size="small" class="dept-action-btn" @click="openLifecycle('offboard', row)">
                {{ t('orgLifecycle.offboard.button') }}
              </t-button>
            </template>
          </div>
        </template>
      </t-table>
      <div v-else class="org-empty">{{ t('orgLifecycle.emptyMembers') }}</div>
    </section>

    <!-- 新建部门 -->
    <t-dialog
      v-model:visible="createVisible"
      :header="d.createDialogHeader"
      :confirm-btn="{ content: d.createConfirmBtn, loading: creating }"
      @confirm="submitCreate"
    >
      <t-form label-width="72px">
        <t-form-item :label="d.deptNameLabel">
          <t-input v-model="newDepartmentName" :placeholder="d.deptNamePlaceholder" :maxlength="64" />
        </t-form-item>
      </t-form>
    </t-dialog>

    <!-- 管理者管理 -->
    <t-dialog v-model:visible="managersVisible" :header="fmtUiPolish(d.managersDialogHeader, { name: activeDepartmentName })" :footer="false" width="560px">
      <div class="managers-body">
        <div v-if="managers.length" class="manager-list">
          <div v-for="m in managers" :key="m.user_id" class="manager-row">
            <span class="manager-name">{{ m.username || m.email || m.user_id }}</span>
            <t-button theme="danger" variant="text" size="small" @click="removeManager(m.user_id)">{{ d.removeManagerBtn }}</t-button>
          </div>
        </div>
        <div v-else class="org-empty">{{ d.emptyManagers }}</div>
        <div class="manager-add">
          <t-select
            v-model="managerUserId"
            :options="managerOptions"
            :loading="companyMembersLoading"
            filterable
            clearable
            :placeholder="d.managerPickerPlaceholder"
            class="manager-picker"
          />
          <t-button theme="primary" size="small" :loading="addingManager" @click="addManager">{{ d.addManagerBtn }}</t-button>
        </div>
      </div>
    </t-dialog>

    <!-- 借调审批：去向选择 -->
    <t-dialog
      v-model:visible="borrowReviewVisible"
      :header="d.approveBorrowHeader"
      :confirm-btn="{ content: d.approveBtn, loading: reviewingBorrow }"
      @confirm="submitBorrowReview"
      :body-style="{ paddingBottom: '24px' }"
    >
      <t-form label-width="96px">
        <t-form-item :label="d.kbLabel">{{ borrowReviewRow ? kbName(borrowReviewRow.kb_id) : '' }}</t-form-item>
        <t-form-item :label="d.requesterLabel">{{ borrowReviewRow ? requesterLabel(borrowReviewRow) : '' }}</t-form-item>
        <t-form-item :label="d.targetLabel">
          <t-radio-group v-model="borrowTarget">
            <t-radio value="self">{{ d.targetSelf }}</t-radio>
            <t-radio value="department">{{ d.targetDept }}</t-radio>
          </t-radio-group>
        </t-form-item>
        <t-form-item :label="d.commentLabel">
          <t-textarea v-model="borrowReviewComment" :placeholder="d.approveCommentPlaceholder" :autosize="{ minRows: 2, maxRows: 4 }" />
        </t-form-item>
      </t-form>
    </t-dialog>

    <!-- 借调审批：拒绝（任务39/A34：拒绝理由对申请人可见） -->
    <t-dialog
      v-model:visible="borrowRejectVisible"
      :header="d.rejectBorrowHeader"
      :confirm-btn="{ content: d.rejectBtn, loading: rejectingBorrow, theme: 'danger' }"
      @confirm="submitBorrowReject"
      :body-style="{ paddingBottom: '24px' }"
    >
      <t-form label-width="96px">
        <t-form-item :label="d.kbLabel">{{ borrowRejectRow ? kbName(borrowRejectRow.kb_id) : '' }}</t-form-item>
        <t-form-item :label="d.requesterLabel">{{ borrowRejectRow ? requesterLabel(borrowRejectRow) : '' }}</t-form-item>
        <t-form-item :label="d.commentLabel">
          <t-textarea v-model="borrowRejectComment" :placeholder="d.rejectCommentPlaceholder" :autosize="{ minRows: 2, maxRows: 4 }" />
        </t-form-item>
      </t-form>
    </t-dialog>

    <!-- 部门空间编辑（任务185/A96）：仅公司管理员可改。 -->
    <t-dialog
      v-model:visible="spaceVisible"
      :header="t('officeCollaboration.config.space.edit')"
      :confirm-btn="{ content: t('officeCollaboration.config.save'), loading: savingSpace }"
      @confirm="saveSpace"
    >
      <t-form label-width="120px">
        <t-form-item :label="t('officeCollaboration.config.space.name')">
          <t-input v-model="spaceForm.name" :maxlength="64" />
        </t-form-item>
        <t-form-item :label="t('officeCollaboration.config.space.color')">
          <div class="config-color-row">
            <t-input v-model="spaceForm.office_config.zone_color" :maxlength="7" />
            <input v-model="spaceForm.office_config.zone_color" type="color" :aria-label="t('officeCollaboration.config.space.color')" />
          </div>
        </t-form-item>
        <t-form-item :label="t('officeCollaboration.config.space.floor')">
          <t-input-number v-model="spaceForm.office_config.floor_no" :min="1" :max="20" :step="1" theme="normal" />
        </t-form-item>
        <t-form-item :label="t('officeCollaboration.config.space.sortOrder')">
          <!-- max 必须与后端校验一致（org_structure_office.go: SortOrder 0..999）。
               这里原先只设了 :min="0"，用户手输 1000 之类会被后端拒绝，
               表现为「新建部门」失败但看不出是哪一项不对。 -->
          <t-input-number v-model="spaceForm.office_config.sort_order" :min="0" :max="999" :step="1" theme="normal" />
        </t-form-item>
        <t-form-item :label="d.zoneStyleLabel">
          <t-select
            v-model="spaceForm.office_config.zone_style"
            :options="zoneStyleSelectOptions"
            :placeholder="d.zoneStylePlaceholder"
            clearable
          />
        </t-form-item>
      </t-form>
      <t-alert v-if="spaceError" theme="error" :message="spaceError" />
    </t-dialog>

    <!-- 借到本部门授权：二次分配成员弹窗（P2-13） -->
    <t-dialog
      v-model:visible="assignGrantVisible"
      :header="d.assignDialogHeader"
      :confirm-btn="{ content: d.assignConfirmBtn, loading: assigningGrant }"
      width="520px"
      @confirm="submitAssignGrant"
    >
      <t-form label-width="88px">
        <t-form-item :label="d.kbLabel">
          <span>{{ assignGrantTarget ? (assignGrantTarget.kb_name || kbName(assignGrantTarget.kb_id)) : '-' }}</span>
        </t-form-item>
        <t-form-item :label="d.assignMembersLabel">
          <div style="width: 100%; display: flex; flex-direction: column; gap: 8px">
            <t-select
              v-model="assignSelectedUserIds"
              multiple
              filterable
              clearable
              :loading="assignMembersLoading"
              :options="assignMemberOptions"
              :placeholder="d.assignMembersPlaceholder"
            />
            <div v-if="assignMemberOptions.length > 0">
              <t-button size="small" variant="text" theme="primary" @click="selectAllAssignMembers">
                {{ fmtUiPolish(d.selectAllDeptMembers, { count: assignMemberOptions.length }) }}
              </t-button>
            </div>
          </div>
        </t-form-item>
      </t-form>
    </t-dialog>

    <OfficeConfigDrawer
      v-model:visible="configVisible"
      :tenant-id="tenantId"
      :preset-dept-tenant-id="configDeptTenantId"
      :company-admin="isCompanyAdmin"
      :department-admin="isDepartmentAdmin && tenantId !== 0"
      :initial-tab="configInitialTab"
      @updated="handleConfigUpdated"
    />

    <MemberLifecycleDialog
      v-model:visible="lifecycleVisible"
      :mode="lifecycleMode"
      :member="lifecycleTarget"
      @completed="handleLifecycleCompleted"
    />
  </div>
</template>

<script setup lang="ts">
// 阶段 1d（任务66/A49③、A50、A51）部门管理页。
// 说明：本组件文案暂用中文直写（本仓 i18n 六语言键位审计成本高，界面文案
// 后续统一迁移）；权限判定以后端为准，这里只做入口可见性。
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { del, get, post, put } from '@/utils/request'
import MemberLifecycleDialog, { type LifecycleMemberTarget } from '@/components/settings/MemberLifecycleDialog.vue'
import OfficeConfigDrawer from '@/components/office3d/OfficeConfigDrawer.vue'
import { OFFICE_JOB_CATEGORIES, updateOfficeMemberProfile, type OfficeMemberProfile } from '@/api/officeConfig'
// 任务189/A100：三端 IM 组织同步状态与手动触发。
import {
  getIMDirectorySyncStatus,
  triggerIMDirectorySync,
  type IMDirectoryProvider,
  type IMDirectorySyncProviderStatus,
} from '@/api/imDirectorySync'
import { validateDepartmentSpace, validateMemberProfile } from '@/components/office3d/officeConfigForm'
import {
  assignDepartmentGrant,
  createDepartment,
  listCompanyMembers,
  listDepartmentBorrowGrants,
  listDepartmentKBs,
  listDepartmentManagers,
  listDepartments,
  listPendingBorrowRequests,
  listPendingJoinRequests as listPendingJoinRequestsAPI,
  reviewBorrowRequest,
  reviewJoinRequest,
  setDepartmentManager,
  setDepartmentStatus,
  unsetDepartmentManager,
  type BorrowRequest,
  type CompanyMember,
  type Department,
  type DepartmentJoinRequest,
  type DepartmentManager,
  type KBGrant,
} from '@/api/organization/departments'

import { updateOfficeDepartment } from '@/api/officeConfig'
import { resolveCampusZoneStyle, getCampusZoneStyleOptions } from '@/components/office3d/officeCampusModel'
import { fetchAllTenantMembers } from '@/api/tenant/members'
import { departmentMembersToCompanyMembers } from './departmentMembers'
import { fmtUiPolish, getUiPolishCopy } from '@/i18n/uiPolishCopy'

const loading = ref(false)
const { t, te, locale } = useI18n()
const d = computed(() => getUiPolishCopy(locale.value).departments)
const authStore = useAuthStore()
const isCompanyAdmin = computed(() => authStore.isCompanyAdmin === true)
const isDepartmentAdmin = computed(() => authStore.isDepartmentAdmin === true)
const canManageMembers = computed(() => isCompanyAdmin.value || isDepartmentAdmin.value)
const tenantId = computed(() => authStore.effectiveTenantId ?? 0)
const companyRootTenantId = computed(
  () => Number(authStore.companyRootTenantId || authStore.effectiveTenantId || authStore.currentTenantId) || 0,
)
const companyAdminRequestConfig = computed(() =>
  isCompanyAdmin.value &&
  companyRootTenantId.value > 0 &&
  companyRootTenantId.value !== Number(authStore.effectiveTenantId)
    ? { headers: { 'X-Tenant-ID': String(companyRootTenantId.value) } }
    : undefined,
)
const currentUserId = computed(() => authStore.user?.id || '')
const configVisible = ref(false)
const configInitialTab = ref<'brand' | 'seats'>('brand')
const configDeptTenantId = ref<number | undefined>()

// ---------------------------------------------------------------------------
// 任务189/A100：三端 IM 组织同步
// ---------------------------------------------------------------------------
const imSyncLoading = ref(false)
const imSyncProviders = ref<IMDirectorySyncProviderStatus[]>([])
/** 正在触发的渠道（null 表示空闲；用于按钮 loading 与全局禁用）。 */
const imSyncTriggering = ref<string | null>(null)

/** 渠道中文名（走 i18n，未登记时回落硬编码以便灰度期可见）。 */
function providerLabel(provider: string): string {
  const key = `imDirectorySync.providers.${provider}`
  return te(key) ? t(key) : provider
}

/** 同步时间显示：本地化短格式；非法值原样返回（不抛错）。 */
function formatSyncTime(raw: string): string {
  const parsed = new Date(raw)
  if (Number.isNaN(parsed.getTime())) return raw
  return parsed.toLocaleString()
}

const refreshIMSyncStatus = async () => {
  const targetId = isCompanyAdmin.value ? companyRootTenantId.value : tenantId.value
  if (!targetId) return
  imSyncLoading.value = true
  try {
    const resp = companyAdminRequestConfig.value
      ? await get<{ success: boolean; providers?: IMDirectorySyncProviderStatus[] }>(
          `/api/v1/tenants/${targetId}/im-sync/status`,
          companyAdminRequestConfig.value,
        ).catch(() => ({ success: false, providers: [] }))
      : await getIMDirectorySyncStatus(targetId)
    imSyncProviders.value = resp.success ? (resp.providers ?? []) : []
  } finally {
    imSyncLoading.value = false
  }
}

const triggerIMSync = async (provider: string) => {
  const targetId = isCompanyAdmin.value ? companyRootTenantId.value : tenantId.value
  if (!targetId || imSyncTriggering.value) return
  imSyncTriggering.value = provider
  try {
    const resp = companyAdminRequestConfig.value
      ? await post<any>(
          `/api/v1/tenants/${targetId}/im-sync/${encodeURIComponent(provider)}/trigger`,
          {},
          companyAdminRequestConfig.value,
        ).catch((error: any) => ({
          success: false,
          status: Number(error?.response?.status || error?.status || 0),
          message: error?.message || '',
        }))
      : await triggerIMDirectorySync(
          targetId,
          provider as IMDirectoryProvider,
        )
    if (resp.success) {
      // 结果摘要直接展示关键计数，管理员不必再去翻日志。
      const r = resp.result
      MessagePlugin.success(
        r
          ? t('imDirectorySync.triggered', {
              provider: providerLabel(provider),
              members: r.members_added + r.members_updated,
              offboarded: r.offboarded,
            })
          : t('imDirectorySync.triggeredPlain', { provider: providerLabel(provider) }),
      )
      await refreshIMSyncStatus()
      await refreshAll()
      return
    }
    // 409 = 已有同步在跑；400 = 该渠道未配置。两者都要给出不同的提示。
    if (resp.status === 409) {
      MessagePlugin.info(t('imDirectorySync.alreadyRunning'))
      return
    }
    if (resp.status === 400) {
      MessagePlugin.warning(t('imDirectorySync.notConfigured'))
      return
    }
    MessagePlugin.error(resp.message || t('imDirectorySync.triggerFailed'))
  } finally {
    imSyncTriggering.value = null
  }
}

const jobCategories = OFFICE_JOB_CATEGORIES.map((value) => ({ value }))
const profileDrafts = ref<Record<string, OfficeMemberProfile>>({})
const savingProfileId = ref('')
const spaceVisible = ref(false)
const savingSpace = ref(false)
const spaceError = ref('')
const spaceDepartmentId = ref(0)
const zoneStyleSelectOptions = computed(() => getCampusZoneStyleOptions(locale.value).map((item) => ({
  value: item.value,
  label: `${item.label}（${item.archBadge}）`,
})))
const spaceForm = ref<{
  name: string
  office_config: {
    zone_color: string
    floor_no: number
    sort_order: number
    zone_style?: string
    capacity?: number
  }
}>({
  name: '',
  office_config: { zone_color: '#0052D9', floor_no: 1, sort_order: 0, zone_style: 'tech_lab' },
})
const lifecycleVisible = ref(false)
const lifecycleMode = ref<'offboard' | 'transfer'>('offboard')
const lifecycleTarget = ref<LifecycleMemberTarget | null>(null)
const departments = ref<Department[]>([])
const pendingJoinRequests = ref<DepartmentJoinRequest[]>([])
const pendingBorrowRequests = ref<BorrowRequest[]>([])
const departmentKBMap = ref<Record<string, string>>({})

const createVisible = ref(false)
const creating = ref(false)
const newDepartmentName = ref('')

const managersVisible = ref(false)
const activeDepartmentId = ref<number | null>(null)
const activeDepartmentName = ref('')
const managers = ref<DepartmentManager[]>([])
const managerUserId = ref('')
const companyMembers = ref<CompanyMember[]>([])
const companyMembersLoading = ref(false)
const addingManager = ref(false)

const borrowReviewVisible = ref(false)
const borrowReviewRow = ref<BorrowRequest | null>(null)
const borrowTarget = ref<'self' | 'department'>('self')
const reviewingBorrow = ref(false)
const borrowReviewComment = ref('')
// 任务39/A34：拒绝理由对申请人可见。
const borrowRejectVisible = ref(false)
const borrowRejectRow = ref<BorrowRequest | null>(null)
const borrowRejectComment = ref('')
const rejectingBorrow = ref(false)

interface AssignableDepartmentGrant {
  grant_id: string
  kb_id: string
  kb_name?: string
  grantee_tenant_id?: number
  expires_at?: string | null
}

const deptBorrowGrants = ref<KBGrant[]>([])
const assignGrantVisible = ref(false)
const assignGrantTarget = ref<AssignableDepartmentGrant | null>(null)
const assignSelectedUserIds = ref<string[]>([])
const assignDeptMembers = ref<CompanyMember[]>([])
const assignMembersLoading = ref(false)
const assigningGrant = ref(false)

const managedDeptIds = computed(() => {
  const ids = new Set<number>()
  for (const m of authStore.memberships || []) {
    if (!m.is_company_root && (m.role === 'owner' || m.role === 'admin') && m.tenant_id) {
      ids.add(Number(m.tenant_id))
    }
  }
  if (isDepartmentAdmin.value && tenantId.value > 0) ids.add(tenantId.value)
  return ids
})

const assignableDepartmentGrants = computed<AssignableDepartmentGrant[]>(() => {
  const seen = new Map<string, AssignableDepartmentGrant>()
  for (const g of deptBorrowGrants.value) {
    if (g.grant_kind !== 'borrow' || !g.grantee_tenant_id || g.status !== 'active') continue
    if (!isCompanyAdmin.value && !managedDeptIds.value.has(Number(g.grantee_tenant_id))) continue
    seen.set(g.id, {
      grant_id: g.id,
      kb_id: g.kb_id,
      kb_name: g.kb_name,
      grantee_tenant_id: Number(g.grantee_tenant_id),
      expires_at: g.expires_at,
    })
  }
  return Array.from(seen.values())
})

const assignMemberOptions = computed(() =>
  assignDeptMembers.value.map((m) => {
    const name = m.username || m.email || m.user_id
    const email = m.username && m.email ? `（${m.email}）` : ''
    return { value: m.user_id, label: `${name}${email}` }
  }),
)

const departmentGrantColumns = computed(() => [
  { colKey: 'kb', title: d.value.colKb, ellipsis: true },
  { colKey: 'dept', title: d.value.colBorrowDept, width: 140 },
  { colKey: 'expires', title: d.value.colExpiry, width: 120 },
  { colKey: 'actions', title: d.value.colActions, width: 120 },
])

function formatGrantExpiry(expiresAt?: string | null) {
  if (!expiresAt) return d.value.permanentValid
  const diff = new Date(expiresAt).getTime() - Date.now()
  if (diff <= 0) return d.value.expired
  return fmtUiPolish(d.value.remainingDays, { days: Math.ceil(diff / 86400000) })
}

const departmentColumns = computed(() => [
  { colKey: 'name', title: d.value.colName, ellipsis: true },
  { colKey: 'member_count', title: d.value.colMemberCount, width: 96 },
  { colKey: 'status', title: d.value.colStatus, width: 110 },
  ...(isCompanyAdmin.value ? [{ colKey: 'actions', title: d.value.colActions, width: 300 }] : []),
])

const joinRequestColumns = computed(() => [
  { colKey: 'applicant', title: d.value.colApplicant, ellipsis: true },
  { colKey: 'dept', title: d.value.colApplyDept, width: 140 },
  { colKey: 'reason', title: d.value.colReason, ellipsis: true },
  { colKey: 'actions', title: d.value.colActions, width: 140 },
])

const borrowRequestColumns = computed(() => [
  // 任务175/P2：列键改成 requester（优先姓名），不再直接展示 UUID。
  { colKey: 'requester', title: d.value.colApplicant, width: 180, ellipsis: true },
  { colKey: 'kb', title: d.value.colKb, ellipsis: true },
  { colKey: 'days', title: d.value.colDays, width: 90 },
  { colKey: 'reason', title: d.value.colReason, ellipsis: true },
  { colKey: 'actions', title: d.value.colActions, width: 140 },
])

// 任务175/P2：申请人展示名——姓名 → 邮箱 → 短 ID（审批人至少能区分是谁）。
function requesterLabel(row: { username?: string; email?: string; requester_user_id?: string }) {
  if (row.username) return row.email ? `${row.username}（${row.email}）` : row.username
  if (row.email) return row.email
  const id = row.requester_user_id || ''
  return id ? `${id.slice(0, 8)}…` : '-'
}

// 任务195/A106（8-DEF-5）：收敛列宽适配设置弹窗（1440×900 下零横向滚动条，操作列完整直达）。
const companyMemberColumns = computed(() => [
  { colKey: 'employee', title: t('orgLifecycle.columns.employee'), minWidth: 108, ellipsis: true },
  { colKey: 'department_name', title: t('orgLifecycle.columns.department'), width: 90, ellipsis: true },
  { colKey: 'role', title: t('orgLifecycle.columns.role'), width: 76, ellipsis: true },
  { colKey: 'profile', title: t('officeCollaboration.config.members.profile'), width: 266 },
  { colKey: 'actions', title: t('orgLifecycle.columns.actions'), width: isCompanyAdmin.value ? 142 : 68 },
])

function memberRoleLabel(role?: string): string {
  if (!role) return '-'
  const key = `tenantMember.role.${role}`
  return te(key) ? t(key) : role
}

const departmentName = (id: number) =>
  departments.value.find((d) => d.id === id)?.name || `#${id}`

// 任务70/A61：管理者候选来自公司员工列表（姓名/邮箱/所属部门），
// 不再要求管理员手填 UUID。
const managerOptions = computed(() =>
  companyMembers.value.map((m) => {
    const name = m.username || m.email || m.user_id
    const email = m.username && m.email ? `（${m.email}）` : ''
    const dept = m.department_name ? ` · ${m.department_name}` : ''
    return { value: m.user_id, label: `${name}${email}${dept}` }
  }),
)

const kbName = (id: string) => departmentKBMap.value[id] || id

const listPendingJoinRequests = () =>
  companyAdminRequestConfig.value
    ? get('/api/v1/tenants/join-requests', companyAdminRequestConfig.value)
    : listPendingJoinRequestsAPI()

async function refreshAll() {
  loading.value = true
  try {
    const [deptResp, joinResp, borrowResp, kbResp, deptGrantsResp] = await Promise.all([
      companyAdminRequestConfig.value
        ? get('/api/v1/tenants/departments', companyAdminRequestConfig.value)
        : listDepartments(),
      isCompanyAdmin.value ? listPendingJoinRequests().catch(() => null) : Promise.resolve(null),
      listPendingBorrowRequests().catch(() => null),
      // 目录接口同时用于把 kb_id 映射成名称（仅元数据）。
      listDepartmentKBs().catch(() => null),
      canManageMembers.value ? listDepartmentBorrowGrants().catch(() => null) : Promise.resolve(null),
    ])
    departments.value = deptResp?.data?.departments || deptResp?.departments || []
    pendingJoinRequests.value = joinResp?.data?.requests || joinResp?.requests || []
    pendingBorrowRequests.value = borrowResp?.data?.requests || borrowResp?.requests || []
    deptBorrowGrants.value = deptGrantsResp?.data?.grants || deptGrantsResp?.grants || []
    const entries = kbResp?.data?.entries || kbResp?.entries || []
    const map: Record<string, string> = {}
    for (const entry of entries) map[entry.kb_id] = `${entry.kb_name}（${entry.department_name}）`
    departmentKBMap.value = map
    if (canManageMembers.value) {
      setCompanyMembers(await loadManageableMembers())
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.loadOrgFailed)
  } finally {
    loading.value = false
  }
}

async function loadManageableMembers(): Promise<CompanyMember[]> {
  if (isCompanyAdmin.value) {
    // 公司管理员沿用原公司成员接口，保持原有成员集合与字段不变。
    const resp = companyAdminRequestConfig.value
      ? await get('/api/v1/tenants/company-members', companyAdminRequestConfig.value)
      : await listCompanyMembers()
    return resp?.data?.members || resp?.members || []
  }
  if (isDepartmentAdmin.value && tenantId.value > 0) {
    const members = await fetchAllTenantMembers(tenantId.value)
    const departmentName = departments.value.find((department) => department.id === tenantId.value)?.name || ''
    return departmentMembersToCompanyMembers(members, tenantId.value, departmentName)
  }
  return []
}

function setCompanyMembers(members: CompanyMember[]) {
  companyMembers.value = isCompanyAdmin.value
    ? members
    : members.filter((member) => member.department_id === tenantId.value)
  profileDrafts.value = Object.fromEntries(companyMembers.value.map((member) => [member.user_id, {
    job_title: member.job_title || '',
    job_category: (member.job_category || 'general') as OfficeMemberProfile['job_category'],
    seat_index: member.seat_index ?? 0,
  }]))
}

function canEditProfile(row: CompanyMember) {
  return isCompanyAdmin.value || (isDepartmentAdmin.value && row.department_id === tenantId.value)
}

async function saveProfile(row: CompanyMember) {
  if (!canEditProfile(row)) return
  const input = profileDrafts.value[row.user_id]
  if (!input) return
  const error = validateMemberProfile(input)
  if (error) {
    MessagePlugin.warning(t(`officeCollaboration.config.validation.${error}`))
    return
  }
  savingProfileId.value = row.user_id
  try {
    // 任务184/185 复核返工 P1-3：透传该行所属部门，避免跨部门兼任成员写错行。
    await updateOfficeMemberProfile(tenantId.value, row.user_id, {
      ...input,
      target_tenant_id: row.department_id || undefined,
    })
    MessagePlugin.success(t('officeCollaboration.config.members.saved'))
    await refreshAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.config.saveFailed'))
  } finally {
    savingProfileId.value = ''
  }
}

function openConfig(tab: 'brand' | 'seats') {
  configInitialTab.value = tab
  configDeptTenantId.value = isDepartmentAdmin.value ? tenantId.value : undefined
  configVisible.value = true
}

function handleConfigUpdated() {
  void refreshAll()
}

function openSpaceEditor(row: Department) {
  if (!isCompanyAdmin.value) return
  spaceDepartmentId.value = row.id
  spaceError.value = ''
  const rawCfg = row.office_config as
    | { zone_color?: string; floor_no?: number; sort_order?: number; zone_style?: string; capacity?: number }
    | undefined
  spaceForm.value = {
    name: row.name,
    office_config: {
      zone_color: rawCfg?.zone_color || '#0052D9',
      floor_no: rawCfg?.floor_no || 1,
      sort_order: rawCfg?.sort_order ?? 0,
      zone_style: resolveCampusZoneStyle({ zone_style: rawCfg?.zone_style, name: row.name }),
      ...(typeof rawCfg?.capacity === 'number' ? { capacity: rawCfg.capacity } : {}),
    },
  }
  spaceVisible.value = true
}

async function saveSpace() {
  const error = validateDepartmentSpace(spaceForm.value)
  if (error) {
    spaceError.value = t(`officeCollaboration.config.validation.${error}`)
    return
  }
  savingSpace.value = true
  try {
    const targetId = isCompanyAdmin.value ? companyRootTenantId.value : tenantId.value
    await updateOfficeDepartment(
      targetId,
      spaceDepartmentId.value,
      spaceForm.value,
      companyAdminRequestConfig.value || undefined,
    )
    MessagePlugin.success(t('officeCollaboration.config.space.saved'))
    spaceVisible.value = false
    await refreshAll()
  } catch (err: any) {
    spaceError.value = err?.message || t('officeCollaboration.config.saveFailed')
  } finally {
    savingSpace.value = false
  }
}

function openCreate() {
  newDepartmentName.value = ''
  createVisible.value = true
}

async function submitCreate() {
  const name = newDepartmentName.value.trim()
  if (!name) {
    MessagePlugin.warning(d.value.deptNameRequired)
    return
  }
  creating.value = true
  try {
    if (companyAdminRequestConfig.value) {
      await post('/api/v1/tenants/departments', { name }, companyAdminRequestConfig.value)
    } else {
      await createDepartment(name)
    }
    MessagePlugin.success(d.value.deptCreated)
    createVisible.value = false
    await refreshAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.deptCreateFailed)
  } finally {
    creating.value = false
  }
}

async function toggleStatus(row: Department, status: 'active' | 'disabled') {
  try {
    if (companyAdminRequestConfig.value) {
      await put(`/api/v1/tenants/departments/${row.id}/status`, { status }, companyAdminRequestConfig.value)
    } else {
      await setDepartmentStatus(row.id, status)
    }
    MessagePlugin.success(status === 'active' ? d.value.deptRestored : d.value.deptDisabled)
    await refreshAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.actionFailed)
  }
}

async function openManagers(row: Department) {
  activeDepartmentId.value = row.id
  activeDepartmentName.value = row.name
  managerUserId.value = ''
  managersVisible.value = true
  await Promise.all([loadManagers(), loadCompanyMembers()])
}

async function loadCompanyMembers() {
  if (companyMembers.value.length > 0) return
  companyMembersLoading.value = true
  try {
    setCompanyMembers(await loadManageableMembers())
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.loadMembersFailed)
  } finally {
    companyMembersLoading.value = false
  }
}

async function loadManagers() {
  if (!activeDepartmentId.value) return
  try {
    const resp = companyAdminRequestConfig.value
      ? await get(`/api/v1/tenants/departments/${activeDepartmentId.value}/managers`, companyAdminRequestConfig.value)
      : await listDepartmentManagers(activeDepartmentId.value)
    managers.value = resp?.data?.managers || resp?.managers || []
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.loadManagersFailed)
  }
}

async function addManager() {
  const userId = managerUserId.value.trim()
  if (!activeDepartmentId.value || !userId) {
    MessagePlugin.warning(d.value.selectMemberWarn)
    return
  }
  addingManager.value = true
  try {
    if (companyAdminRequestConfig.value) {
      await post(
        `/api/v1/tenants/departments/${activeDepartmentId.value}/managers`,
        { user_id: userId },
        companyAdminRequestConfig.value,
      )
    } else {
      await setDepartmentManager(activeDepartmentId.value, userId)
    }
    MessagePlugin.success(d.value.managerAdded)
    managerUserId.value = ''
    await loadManagers()
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.managerAddFailed)
  } finally {
    addingManager.value = false
  }
}

async function removeManager(userId: string) {
  if (!activeDepartmentId.value) return
  try {
    if (companyAdminRequestConfig.value) {
      await del(
        `/api/v1/tenants/departments/${activeDepartmentId.value}/managers/${userId}`,
        undefined,
        companyAdminRequestConfig.value,
      )
    } else {
      await unsetDepartmentManager(activeDepartmentId.value, userId)
    }
    MessagePlugin.success(d.value.managerRemoved)
    await loadManagers()
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.actionFailed)
  }
}

async function reviewJoin(row: DepartmentJoinRequest, action: 'approve' | 'reject') {
  try {
    if (companyAdminRequestConfig.value) {
      await post(
        `/api/v1/tenants/join-requests/${row.id}/review`,
        { action },
        companyAdminRequestConfig.value,
      )
    } else {
      await reviewJoinRequest(row.id, action)
    }
    MessagePlugin.success(action === 'approve' ? d.value.approvedToast : d.value.rejectedToast)
    await refreshAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.reviewFailed)
  }
}

function openBorrowReview(row: BorrowRequest, approve: boolean) {
  if (!approve) {
    openBorrowReject(row)
    return
  }
  borrowReviewRow.value = row
  borrowTarget.value = 'self'
  borrowReviewComment.value = ''
  borrowReviewVisible.value = true
}

// 任务39/A34：批准时带上审批意见（可空）。
async function submitBorrowReview() {
  if (!borrowReviewRow.value) return
  reviewingBorrow.value = true
  try {
    await reviewBorrowRequest(borrowReviewRow.value.id, 'approve', borrowTarget.value, undefined, borrowReviewComment.value)
    MessagePlugin.success(d.value.borrowApprovedToast)
    borrowReviewVisible.value = false
    await refreshAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.reviewFailed)
  } finally {
    reviewingBorrow.value = false
  }
}

// 任务39/A34：拒绝必须走弹窗，拒绝理由写进 review_comment，申请人在「我的申请」可见。
function openBorrowReject(row: BorrowRequest) {
  borrowRejectRow.value = row
  borrowRejectComment.value = ''
  borrowRejectVisible.value = true
}

async function submitBorrowReject() {
  if (!borrowRejectRow.value) return
  rejectingBorrow.value = true
  try {
    await reviewBorrowRequest(borrowRejectRow.value.id, 'reject', undefined, undefined, borrowRejectComment.value)
    MessagePlugin.success(d.value.borrowRejectedToast)
    borrowRejectVisible.value = false
    await refreshAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.reviewFailed)
  } finally {
    rejectingBorrow.value = false
  }
}

function openLifecycle(mode: 'offboard' | 'transfer', row: CompanyMember) {
  lifecycleMode.value = mode
  lifecycleTarget.value = {
    user_id: row.user_id,
    username: row.username,
    email: row.email,
    department_id: row.department_id,
    department_name: row.department_name,
  }
  lifecycleVisible.value = true
}

async function openAssignGrant(row: AssignableDepartmentGrant) {
  assignGrantTarget.value = row
  assignSelectedUserIds.value = []
  assignGrantVisible.value = true
  const targetDeptId = row.grantee_tenant_id || tenantId.value
  const fromLoaded = targetDeptId
    ? companyMembers.value.filter((m) => Number(m.department_id) === Number(targetDeptId))
    : companyMembers.value
  if (fromLoaded.length > 0) {
    assignDeptMembers.value = fromLoaded
    return
  }
  if (targetDeptId > 0) {
    assignMembersLoading.value = true
    try {
      const members = await fetchAllTenantMembers(targetDeptId)
      const deptName = departmentName(targetDeptId)
      assignDeptMembers.value = departmentMembersToCompanyMembers(members, targetDeptId, deptName)
    } catch {
      assignDeptMembers.value = []
    } finally {
      assignMembersLoading.value = false
    }
  } else {
    assignDeptMembers.value = companyMembers.value
  }
}

function selectAllAssignMembers() {
  assignSelectedUserIds.value = assignMemberOptions.value.map((opt) => opt.value)
}

async function submitAssignGrant() {
  if (!assignGrantTarget.value) return
  if (!assignSelectedUserIds.value.length) {
    MessagePlugin.warning(d.value.selectAssignMemberWarn)
    return
  }
  assigningGrant.value = true
  try {
    await assignDepartmentGrant(assignGrantTarget.value.grant_id, assignSelectedUserIds.value)
    MessagePlugin.success(d.value.assignSuccessToast)
    assignGrantVisible.value = false
    await refreshAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || d.value.assignFailedToast)
  } finally {
    assigningGrant.value = false
  }
}

function handleLifecycleCompleted() {
  companyMembers.value = []
  void refreshAll()
}

// 挂载时同时拉部门列表与 IM 同步状态（后者仅公司管理员可见，
// 非管理员调用也只会拿到 403 并被归一成空列表，不阻塞页面）。
watch(
  () => authStore.effectiveTenantId,
  () => {
    companyMembers.value = []
    void refreshAll()
    if (isCompanyAdmin.value) void refreshIMSyncStatus()
  },
)

onMounted(async () => {
  await refreshAll()
  if (isCompanyAdmin.value) await refreshIMSyncStatus()
})
</script>

<style scoped>
.departments-settings {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.section-desc {
  margin: 4px 0 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

.departments-header-actions {
  display: flex;
  gap: 8px;
}

.org-card {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  padding: 12px 16px;
  background: var(--td-bg-color-container);
}

/* 任务189/A100：IM 组织同步状态条。
   与部门列表同卡片风格，但行内布局更紧凑（一行放渠道/状态/时间/按钮）。 */
.im-sync-card {
  margin-bottom: 12px;
}

.im-sync-hint {
  margin: 0 0 10px;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  line-height: 1.5;
}

.im-sync-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.im-sync-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 10px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container-hover);
}

.im-sync-row__main {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
}

.im-sync-row__name {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.im-sync-row__meta {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.im-sync-row__error {
  font-size: var(--app-text-2xs);
  color: var(--td-error-color);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 420px;
}

.im-sync-empty {
  margin: 0;
  padding: 10px 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.org-card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.org-card-title {
  font-weight: 600;
  font-size: var(--app-text-base);
}

.org-card-count {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.org-empty {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-md);
  padding: 12px 0;
}

/* 任务175/P2：借调待审表底部留白，避免最后一行被卡片圆角裁切。 */
.org-card--borrow {
  padding-bottom: 20px;
}

.borrow-requester {
  color: var(--td-text-color-primary);
  font-weight: 500;
}

.borrow-reason {
  color: var(--td-text-color-secondary);
  cursor: help;
}

.managers-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.manager-list {
  display: flex;
  flex-direction: column;
}

.manager-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 0;
  border-bottom: 1px dashed var(--td-component-stroke);
}

.manager-add {
  display: flex;
  gap: 8px;
}

.manager-picker {
  flex: 1;
  min-width: 0;
}

.profile-editor {
  display: grid;
  grid-template-columns: minmax(74px, 1fr) minmax(80px, 1fr) 58px;
  gap: var(--app-space-1);
  align-items: center;
}

.profile-editor :deep(.t-input-number),
.profile-editor :deep(.t-input),
.profile-editor :deep(.t-select) {
  width: 100%;
  min-width: 0;
}

.dept-members-table :deep(.t-table__cell),
.dept-members-table :deep(th),
.dept-members-table :deep(td) {
  padding-left: var(--app-space-2);
  padding-right: var(--app-space-2);
}

.dept-member-actions {
  display: inline-flex;
  align-items: center;
  flex-wrap: nowrap;
  gap: 2px;
}

.dept-action-btn {
  padding-left: var(--app-space-1);
  padding-right: var(--app-space-1);
  min-width: auto;
}

.org-member-cell {
  display: flex;
  flex-direction: column;
  min-width: 0;
  line-height: 1.35;
}

.org-member-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.config-color-row {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.config-color-row input[type='color'] {
  width: 48px;
  height: 32px;
  padding: 0;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
}

.org-member-email {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
