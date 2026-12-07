<template>
  <div v-if="hasContent" class="dept-catalog">
    <!-- 可申请的部门库（任务67/A55、A56：批量勾选 + 天数 + 理由） -->
    <section v-if="entries.length" class="catalog-section">
      <header class="catalog-header">
        <span class="catalog-title">可申请的部门库</span>
        <span class="catalog-sub">全公司部门库（仅名称/所属部门/文档数，不含内容）</span>
        <div class="catalog-actions">
          <template v-if="selectedKbIds.length">
            <t-button size="small" theme="primary" @click="borrowVisible = true">
              申请借调（{{ selectedKbIds.length }}）
            </t-button>
          </template>
          <t-button size="small" variant="text" @click="toggleExpanded">
            {{ expanded ? '收起' : '展开' }}
          </t-button>
        </div>
      </header>
      <div v-if="expanded" class="catalog-list">
        <label
          v-for="entry in entries"
          :key="entry.kb_id"
          class="catalog-row"
          :class="{ 'is-mine-dept': ownDepartmentIds.has(entry.department_id) }"
        >
          <t-checkbox
            :checked="selectedKbIds.includes(entry.kb_id)"
            :disabled="ownDepartmentIds.has(entry.department_id)"
            @change="(checked: boolean) => toggleSelect(entry.kb_id, checked)"
          />
          <span class="catalog-name">{{ entry.kb_name }}</span>
          <t-tag size="small" variant="light" theme="primary">{{ entry.department_name }}</t-tag>
          <span class="catalog-count">{{ entry.document_count }} 篇文档</span>
          <span v-if="ownDepartmentIds.has(entry.department_id)" class="catalog-own-hint">本部门（已可读）</span>
        </label>
      </div>
    </section>

    <!-- 我的申请（任务39/A34：审批结果可见——状态/有效期/审批意见/审批人） -->
    <section v-if="myBorrowRequests.length" class="catalog-section">
      <header class="catalog-header">
        <span class="catalog-title">我的申请</span>
        <span class="catalog-sub">借调申请记录；批准后自动出现在「我的授权」</span>
      </header>
      <div class="grant-list">
        <div v-for="r in myBorrowRequests" :key="r.id" class="grant-row">
          <span class="catalog-name">{{ r.kb_name || r.kb_id }}</span>
          <t-tag size="small" variant="light" :theme="borrowStatusTheme(r.status)">
            {{ borrowStatusLabel(r.status) }}
          </t-tag>
          <span v-if="r.status === 'approved'" class="catalog-count">{{ remainingLabel(r.grant_expires_at) }}</span>
          <span v-if="r.review_comment" class="borrow-comment">意见：{{ r.review_comment }}</span>
          <span v-if="r.reviewed_by_name" class="catalog-count">{{ r.reviewed_by_name }} 审批</span>
        </div>
      </div>
    </section>

    <!-- 我的授权（借调/分享/分配；到期与撤销实时消失） -->
    <section v-if="grants.length" class="catalog-section">
      <header class="catalog-header">
        <span class="catalog-title">我的授权</span>
        <span class="catalog-sub">借调 / 分享 / 部门分配（到期后自动消失）</span>
      </header>
      <div class="grant-list">
        <div v-for="g in grants" :key="g.id" class="grant-row">
          <span class="catalog-name">{{ g.kb_name || g.kb_id }}</span>
          <t-tag size="small" variant="light" :theme="grantTagTheme(g.grant_kind)">
            {{ grantKindLabel(g.grant_kind) }}
          </t-tag>
          <span class="catalog-count">{{ remainingLabel(g.expires_at) }}</span>
        </div>
      </div>
    </section>

    <!-- 我发出的授权（取消入口） -->
    <section v-if="grantedByMe.length" class="catalog-section">
      <header class="catalog-header">
        <span class="catalog-title">我发出的授权</span>
        <span class="catalog-sub">随时可取消，立即生效</span>
      </header>
      <div class="grant-list">
        <div v-for="g in grantedByMe" :key="g.id" class="grant-row">
          <span class="catalog-name">{{ g.kb_name || g.kb_id }}</span>
          <t-tag size="small" variant="light">{{ grantKindLabel(g.grant_kind) }}</t-tag>
          <span class="catalog-count">{{ granteeLabel(g) }}</span>
          <t-button size="small" theme="danger" variant="text" @click="revoke(g)">取消</t-button>
        </div>
      </div>
    </section>

    <!-- 分享个人库（A58：本人分享给同事） -->
    <section v-if="personalKbs?.length" class="catalog-section">
      <header class="catalog-header">
        <span class="catalog-title">分享个人库</span>
        <span class="catalog-sub">个人库默认仅自己可见；可分享给本公司同事</span>
      </header>
      <div class="share-row">
        <t-select v-model="shareKbId" :options="personalKbOptions" placeholder="选择个人库" class="share-kb" />
        <t-select
          v-model="shareTargetUserId"
          :options="shareTargetOptions"
          :loading="companyMembersLoading"
          filterable
          clearable
          placeholder="搜索姓名或邮箱选择同事"
          class="share-target"
        />
        <t-select v-model="shareDays" :options="daysOptions" class="share-days" />
        <t-button size="small" theme="primary" :loading="sharing" @click="submitShare">分享</t-button>
      </div>
    </section>

    <!-- 借调申请对话框 -->
    <t-dialog
      v-model:visible="borrowVisible"
      header="申请借调部门库"
      :confirm-btn="{ content: '提交申请', loading: submittingBorrow }"
      @confirm="submitBorrow"
    >
      <t-form label-width="88px">
        <t-form-item label="已选知识库">{{ selectedKbIds.length }} 个</t-form-item>
        <t-form-item v-if="canBorrowForDepartment" label="借调对象">
          <t-radio-group v-model="borrowTarget">
            <t-radio value="self">仅自己</t-radio>
            <t-radio value="department">本部门共享</t-radio>
          </t-radio-group>
        </t-form-item>
        <t-form-item label="借调时长">
          <t-radio-group v-model="borrowDays">
            <t-radio :value="7">7 天</t-radio>
            <t-radio :value="30">30 天</t-radio>
            <t-radio :value="90">90 天</t-radio>
            <t-radio :value="0">永久</t-radio>
          </t-radio-group>
        </t-form-item>
        <t-form-item label="理由">
          <t-input v-model="borrowReason" placeholder="申请理由（可选）" />
        </t-form-item>
      </t-form>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
// 阶段 1d（任务67/A55-A58）知识库列表页的部门库分区：
//   「可申请的部门库」= 全公司部门库目录（元数据），批量申请借调；
//   「我的授权」= 借调/分享/分配（角标剩余天数，到期消失）；
//   「我发出的授权」= 取消入口（授权方随时可取消，立即生效）；
//   「分享个人库」= 本人把个人库分享给本公司同事。
// 文案暂中文直写（与 Departments.vue 同策略）。
import { computed, onMounted, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import {
  createBorrowRequest,
  listCompanyMembers,
  listDepartmentKBs,
  listGrantedByMe,
  listMyBorrowRequests,
  listMyGrants,
  revokeGrant,
  sharePersonalKB,
  type BorrowRequest,
  type BorrowTarget,
  type CompanyMember,
  type DepartmentKB,
  type KBGrant,
} from '@/api/organization/departments'

const props = defineProps<{
  /** 当前用户名下的个人库（父组件从已加载列表传入） */
  personalKbs?: Array<{ id: string; name: string }>
}>()

const authStore = useAuthStore()
const entries = ref<DepartmentKB[]>([])
const grants = ref<KBGrant[]>([])
const grantedByMe = ref<KBGrant[]>([])
// 任务39/A34：我的借调申请记录（状态/有效期/审批意见/审批人）。
const myBorrowRequests = ref<BorrowRequest[]>([])
const selectedKbIds = ref<string[]>([])
const expanded = ref(true)
const ownDepartmentIds = computed<Set<number>>(() => {
  const ids = new Set<number>()
  for (const m of authStore.memberships || []) {
    if (m && m.is_company_root !== true && Number(m.tenant_id) > 0) {
      ids.add(Number(m.tenant_id))
    }
  }
  const deptSet = new Set(entries.value.map((e) => Number(e.department_id)))
  for (const candidate of [Number(authStore.tenant?.id || 0), Number(authStore.effectiveTenantId || 0)]) {
    if (candidate > 0 && deptSet.has(candidate) && !authStore.isCompanyAdmin) {
      ids.add(candidate)
    }
  }
  return ids
})

const borrowVisible = ref(false)
const submittingBorrow = ref(false)
const borrowDays = ref<number>(30)
const borrowReason = ref('')
const borrowTarget = ref<BorrowTarget>('self')
const canBorrowForDepartment = computed(() => authStore.hasRole('admin') || authStore.isCompanyAdmin)

const shareKbId = ref<string>('')
const shareTargetUserId = ref('')
const shareDays = ref<number | null>(30)
const sharing = ref(false)
const companyMembers = ref<CompanyMember[]>([])
const companyMembersLoading = ref(false)

const daysOptions = [
  { value: 7, label: '7 天' },
  { value: 30, label: '30 天' },
  { value: 90, label: '90 天' },
  { value: null, label: '永久' },
]

const personalKbOptions = computed(() =>
  (props.personalKbs || []).map((kb) => ({ value: kb.id, label: kb.name })),
)
// 任务74/A66：分享对象改为公司员工下拉（姓名/邮箱/部门）。
const shareTargetOptions = computed(() =>
  companyMembers.value.map((m) => {
    const name = m.username || m.email || m.user_id
    const email = m.username && m.email ? `（${m.email}）` : ''
    const dept = m.department_name ? ` · ${m.department_name}` : ''
    return { value: m.user_id, label: `${name}${email}${dept}` }
  }),
)
const hasContent = computed(
  () =>
    entries.value.length > 0 ||
    grants.value.length > 0 ||
    grantedByMe.value.length > 0 ||
    myBorrowRequests.value.length > 0 ||
    Boolean(props.personalKbs?.length),
)

function toggleExpanded() {
  expanded.value = !expanded.value
}

function toggleSelect(kbId: string, checked: boolean) {
  if (checked) {
    if (!selectedKbIds.value.includes(kbId)) selectedKbIds.value.push(kbId)
  } else {
    selectedKbIds.value = selectedKbIds.value.filter((id) => id !== kbId)
  }
}

function grantKindLabel(kind: string) {
  return kind === 'borrow' ? '借调' : kind === 'share' ? '分享' : '部门分配'
}

// 任务74/A66②：已分享列表显示人名而不是裸 UUID。
function granteeLabel(grant: KBGrant) {
  if (grant.grantee_user_id) {
    const member = companyMembers.value.find((m) => m.user_id === grant.grantee_user_id)
    return member ? member.username || member.email || member.user_id : grant.grantee_user_id
  }
  return grant.grantee_tenant_id ? `部门 #${grant.grantee_tenant_id}` : ''
}

function grantTagTheme(kind: string) {
  return kind === 'borrow' ? 'warning' : kind === 'share' ? 'success' : 'primary'
}

function remainingLabel(expiresAt?: string | null) {
  if (!expiresAt) return '永久有效'
  const diff = new Date(expiresAt).getTime() - Date.now()
  if (diff <= 0) return '已到期'
  const days = Math.ceil(diff / 86400000)
  return `剩 ${days} 天`
}

// 任务39/A34：申请记录的状态文案与配色。
function borrowStatusLabel(status: string) {
  if (status === 'approved') return '已批准'
  if (status === 'rejected') return '已拒绝'
  return '待审批'
}

function borrowStatusTheme(status: string) {
  if (status === 'approved') return 'success'
  if (status === 'rejected') return 'danger'
  return 'warning'
}

async function refresh() {
  try {
    const [kbResp, mineResp, grantedResp, borrowResp] = await Promise.all([
      listDepartmentKBs(),
      listMyGrants(),
      listGrantedByMe(),
      listMyBorrowRequests(),
    ])
    entries.value = kbResp?.data?.entries || kbResp?.entries || []
    grants.value = mineResp?.data?.grants || mineResp?.grants || []
    grantedByMe.value = grantedResp?.data?.grants || grantedResp?.grants || []
    myBorrowRequests.value = borrowResp?.data?.requests || borrowResp?.requests || []
  } catch {
    // 组织架构未开启（403）：整个面板不显示。
    entries.value = []
    grants.value = []
    grantedByMe.value = []
    myBorrowRequests.value = []
  }
}

async function loadCompanyMembers() {
  if (companyMembers.value.length > 0) return
  companyMembersLoading.value = true
  try {
    const resp = await listCompanyMembers()
    companyMembers.value = resp?.data?.members || resp?.members || []
  } catch {
    // 组织架构未开启或非公司员工：分享区没有候选，保持空列表。
    companyMembers.value = []
  } finally {
    companyMembersLoading.value = false
  }
}

async function submitBorrow() {
  if (!selectedKbIds.value.length) return
  submittingBorrow.value = true
  try {
    const days = borrowDays.value === 0 ? null : borrowDays.value
    const target: BorrowTarget = canBorrowForDepartment.value ? borrowTarget.value : 'self'
    await createBorrowRequest(selectedKbIds.value, days, borrowReason.value.trim(), target)
    MessagePlugin.success('借调申请已提交，等待库所属部门的管理者审批')
    borrowVisible.value = false
    selectedKbIds.value = []
    borrowReason.value = ''
    borrowTarget.value = 'self'
    await refresh()
  } catch (err: any) {
    MessagePlugin.error(err?.message || '提交失败')
  } finally {
    submittingBorrow.value = false
  }
}

async function revoke(grant: KBGrant) {
  try {
    await revokeGrant(grant.id)
    MessagePlugin.success('已取消，立即生效')
    await refresh()
  } catch (err: any) {
    MessagePlugin.error(err?.message || '取消失败')
  }
}

async function submitShare() {
  const targetUserId = (shareTargetUserId.value || '').trim()
  if (!shareKbId.value || !targetUserId) {
    MessagePlugin.warning('请选择个人库和分享对象')
    return
  }
  sharing.value = true
  try {
    await sharePersonalKB(shareKbId.value, targetUserId, shareDays.value)
    MessagePlugin.success('已分享')
    shareTargetUserId.value = ''
    await refresh()
  } catch (err: any) {
    MessagePlugin.error(err?.message || '分享失败')
  } finally {
    sharing.value = false
  }
}

onMounted(() => {
  void refresh()
  void loadCompanyMembers()
})
</script>

<style scoped>
.dept-catalog {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-bottom: 16px;
}

.catalog-section {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  padding: 10px 14px;
  background: var(--td-bg-color-container);
}

.catalog-header {
  display: flex;
  align-items: center;
  gap: 10px;
}

.catalog-title {
  font-weight: 600;
  font-size: var(--app-text-base);
}

.catalog-sub {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
  flex: 1;
}

.catalog-list {
  margin-top: 8px;
  display: flex;
  flex-direction: column;
}

.catalog-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 0;
  border-bottom: 1px dashed var(--td-component-stroke);
  cursor: pointer;
}

.catalog-name {
  flex: 1;
  font-size: var(--app-text-md);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.catalog-count {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.catalog-own-hint {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.grant-list {
  margin-top: 8px;
  display: flex;
  flex-direction: column;
}

.grant-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 0;
  border-bottom: 1px dashed var(--td-component-stroke);
}

.share-row {
  margin-top: 8px;
  display: flex;
  gap: 8px;
  align-items: center;
}

.share-kb {
  width: 200px;
}

.share-target {
  flex: 1;
}

.share-days {
  width: 110px;
}

/* 任务39/A34：申请记录里的审批意见，稍暗以区别于主字段。 */
.borrow-comment {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 320px;
}

</style>
