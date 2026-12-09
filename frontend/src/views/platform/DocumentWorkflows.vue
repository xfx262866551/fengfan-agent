<template>
  <div class="docwf-container">
    <div class="docwf-content">
      <div class="docwf-header">
        <div>
          <h2>{{ t('documentWorkflows.title') }}</h2>
          <p class="docwf-desc">{{ t('documentWorkflows.description') }}</p>
        </div>
        <t-button v-if="canWrite" theme="primary" @click="openCreate">
          <template #icon><t-icon name="add" /></template>
          {{ t('documentWorkflows.create') }}
        </t-button>
      </div>

      <div class="docwf-orchestrator-banner">
        <div class="docwf-orchestrator-banner__text">
          <t-icon name="info-circle" />
          <span>{{ uiCommon.docWorkflowOrchestratorBanner }}</span>
        </div>
        <t-button size="small" variant="outline" @click="router.push('/platform/workflows')">
          {{ uiCommon.goToWorkflowStudioBtn }}
        </t-button>
      </div>

      <!-- 任务127/A67：总公司管理员的审批部门视角（任务116 后端的跨子租户审批
           在页面的入口）。部门管理员/成员看不到这个选择器。 -->
      <div v-if="authStore.isCompanyAdmin && departments.length" class="docwf-scope">
        <span class="docwf-scope__label">{{ t('documentWorkflows.scopeLabel') }}</span>
        <t-select v-model="selectedTenantId" size="small" class="docwf-scope__select">
          <!-- 0 = 全公司（总公司 + 全部下属部门聚合），总公司管理员默认视角 -->
          <t-option :value="0" :label="t('documentWorkflows.scopeCompany')" />
          <t-option
            v-if="tenantId && !departments.some((d) => d.id === tenantId)"
            :value="tenantId"
            :label="t('documentWorkflows.scopeAll')"
          />
          <t-option
            v-for="dept in departments"
            :key="dept.id"
            :value="dept.id"
            :label="dept.name"
          />
        </t-select>
      </div>

      <div v-if="!loading && !rows.length" class="docwf-empty">
        <t-icon name="file" size="40px" />
        <p>{{ t('documentWorkflows.empty') }}</p>
      </div>

      <t-table
        v-else
        row-key="id"
        :data="rows"
        :columns="columns"
        :loading="loading"
        :hover="true"
        table-layout="auto"
        :row-class-name="(ctx: any) => (ctx.row?.id === highlightedId ? 'docwf-row--highlighted' : '')"
        @row-click="(ctx: any) => openDetail(ctx.row.id, ctx.row.tenant_id)"
      >
        <template #status="{ row }">
          <t-tag :theme="statusTheme(row.status)" variant="light">
            {{ t(`documentWorkflows.status.${row.status}`) }}
          </t-tag>
        </template>
        <template #doc_type="{ row }">
          {{ t(`documentWorkflows.types.${row.doc_type}`) }}
        </template>
        <template #tenant_id="{ row }">{{ tenantLabel(row.tenant_id) }}</template>
        <template #version="{ row }">v{{ row.current_version }}</template>
        <template #updated_at="{ row }">{{ formatDate(row.updated_at) }}</template>
        <template #actions="{ row }">
          <t-button size="small" variant="text" @click.stop="openDetail(row.id, row.tenant_id)">
            {{ t('documentWorkflows.open') }}
          </t-button>
        </template>
      </t-table>
    </div>

    <!-- 新建 -->
    <t-dialog
      v-model:visible="createVisible"
      :header="t('documentWorkflows.create')"
      :confirm-btn="{ content: t('common.create'), loading: creating }"
      width="720px"
      @confirm="create"
    >
      <t-form label-align="top">
        <t-form-item :label="t('documentWorkflows.name')">
          <t-input v-model="form.title" :maxlength="200"
            :placeholder="t('documentWorkflows.namePlaceholder')" />
        </t-form-item>
        <t-form-item :label="t('documentWorkflows.docType')">
          <t-select v-model="form.doc_type">
            <t-option v-for="type in DOC_TYPES" :key="type" :value="type"
              :label="t(`documentWorkflows.types.${type}`)" />
          </t-select>
        </t-form-item>
        <t-form-item :label="t('documentWorkflows.requirements')">
          <t-textarea v-model="form.requirements" :autosize="{ minRows: 3, maxRows: 8 }"
            :placeholder="t('documentWorkflows.requirementsPlaceholder')" />
        </t-form-item>
        <t-form-item :label="t('documentWorkflows.content')">
          <t-textarea v-model="form.content" :autosize="{ minRows: 3, maxRows: 10 }"
            :placeholder="t('documentWorkflows.contentPlaceholder')" />
        </t-form-item>
      </t-form>
    </t-dialog>

    <!-- 详情 / 审核 -->
    <t-drawer
      v-model:visible="detailVisible"
      :header="detail?.workflow.title || t('documentWorkflows.detailTitle')"
      size="920px"
      :footer="false"
    >
      <t-loading :loading="detailLoading" size="small">
        <template v-if="detail">
          <div class="docwf-meta">
            <t-tag :theme="statusTheme(detail.workflow.status)" variant="light">
              {{ t(`documentWorkflows.status.${detail.workflow.status}`) }}
            </t-tag>
            <span>v{{ detail.workflow.current_version }}</span>
            <span class="docwf-muted">{{ t(`documentWorkflows.types.${detail.workflow.doc_type}`) }}</span>
            <span class="docwf-muted">{{ formatDate(detail.workflow.updated_at) }}</span>
          </div>

          <div class="docwf-actions">
            <t-button v-if="canGenerate" size="small" variant="outline" :loading="busy === 'generate'"
              @click="generate">
              {{ t('documentWorkflows.generate') }}
            </t-button>
            <t-button v-if="canEdit" size="small" variant="outline" @click="startEdit">
              {{ t('documentWorkflows.edit') }}
            </t-button>
            <t-button v-if="canSave" size="small" theme="primary" :loading="busy === 'save'" @click="saveDraft">
              {{ t('documentWorkflows.saveDraft') }}
            </t-button>
            <t-button v-if="canSubmit" size="small" variant="outline" :loading="busy === 'submit'"
              @click="submit">
              {{ t('documentWorkflows.submit') }}
            </t-button>
            <t-button v-if="canReview" size="small" theme="success" variant="outline"
              :loading="busy === 'approve'" @click="review(true)">
              {{ t('documentWorkflows.approve') }}
            </t-button>
            <t-button v-if="canReview" size="small" theme="danger" variant="outline"
              :loading="busy === 'reject'" @click="review(false)">
              {{ t('documentWorkflows.reject') }}
            </t-button>
            <t-button v-if="canPublish" size="small" theme="primary" :loading="busy === 'publish'"
              @click="publish">
              {{ t('documentWorkflows.publish') }}
            </t-button>
            <t-button v-if="canExport" size="small" variant="outline" :loading="busy === 'export'"
              @click="exportDoc">
              {{ t('documentWorkflows.export') }}
            </t-button>
            <t-button v-if="exported" size="small" variant="text" @click="copyExport">
              {{ t('documentWorkflows.copy') }}
            </t-button>
          </div>
          <p v-if="isAdmin && detail.workflow.status === 'in_review' && latest && latest.author_user_id === currentUserId"
            class="docwf-hint">
            {{ t('documentWorkflows.selfReviewHint') }}
          </p>

          <template v-if="canReview && detail.workflow.status === 'in_review'">
            <t-textarea v-model="reviewComment" class="docwf-comment"
              :autosize="{ minRows: 2, maxRows: 4 }"
              :placeholder="t('documentWorkflows.reviewCommentPlaceholder')" />
          </template>

          <div v-if="editing" class="docwf-pane">
            <t-textarea v-model="draftText" :autosize="{ minRows: 12, maxRows: 30 }" />
          </div>
          <pre v-else class="docwf-pane docwf-doc">{{ displayContent }}</pre>

          <h3 class="docwf-subtitle">{{ t('documentWorkflows.versions') }}</h3>
          <ul class="docwf-versions">
            <li v-for="v in (detail.versions || [])" :key="v.id"
              :class="['docwf-version', { 'is-active': v.id === selectedVersionId }]"
              @click="selectVersion(v.id)">
              <div class="docwf-version-head">
                <strong>v{{ v.version }}</strong>
                <t-tag size="small" :theme="statusTheme(v.status)" variant="light">
                  {{ t(`documentWorkflows.status.${v.status}`) }}
                </t-tag>
                <span class="docwf-muted">{{ v.note }}</span>
                <span class="docwf-muted">{{ formatDate(v.created_at) }}</span>
              </div>
              <p v-if="v.review_comment" class="docwf-comment-line">
                {{ t('documentWorkflows.reviewComment') }}：{{ v.review_comment }}
              </p>
            </li>
          </ul>
        </template>
      </t-loading>
    </t-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getUiPolishCopy } from '@/i18n/uiPolishCopy'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import {
  createDocumentWorkflow,
  exportDocumentWorkflow,
  generateDocumentDraft,
  getDocumentWorkflow,
  listDocumentWorkflowsForScope,
  publishDocumentWorkflow,
  reviewDocumentWorkflow,
  saveDocumentDraft,
  submitDocumentWorkflow,
  type DocumentType,
  type DocumentWorkflow,
  type DocumentWorkflowDetail,
  type DocumentWorkflowVersion,
} from '@/api/document-workflow'
import { listDepartments } from '@/api/organization/departments'

const { t, locale } = useI18n()
const uiCommon = computed(() => getUiPolishCopy(locale.value).common)
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()

const DOC_TYPES: DocumentType[] = ['general', 'gongwen', 'weekly', 'report', 'contract']

const rows = ref<DocumentWorkflow[]>([])
const loading = ref(false)
const highlightedId = ref('')
const tenantId = computed<number>(() => Number(authStore.effectiveTenantId || authStore.currentTenantId) || 0)
const canWrite = computed(() => authStore.hasRole('contributor') || authStore.isCompanyAdmin)

// 任务127/A67：总公司管理员的「审批部门视角」。
// 总公司管理员在根租户下只有公司库/个人库的业务，下属部门（租户）的待审公文
// 需要显式切视角才看得到；部门管理员/成员没有这个选择器，行为不变。
// 0 = 全公司聚合（后端 ?scope=all），是总公司管理员默认视角。
const selectedTenantId = ref<number | 0>(0)
const departments = ref<Array<{ id: number; name: string }>>([])
/** 实际查询用的租户：0 表示全公司聚合；选中部门则用该部门 ID。 */
const activeTenantId = computed<number>(() => {
  if (!authStore.isCompanyAdmin) return tenantId.value
  return selectedTenantId.value
})

/** 文档操作必须打到「文档所属租户」而不是当前视角租户（任务127 返工）。 */
function scopeTenantId(detailTenantId?: number): number {
  return Number(detailTenantId) || activeTenantId.value || tenantId.value
}

async function loadDepartments() {
  if (!authStore.isCompanyAdmin) return
  try {
    const resp = await listDepartments()
    const list = (resp?.data?.departments ?? resp?.departments ?? resp?.data ?? resp ?? []) as any[]
    departments.value = (Array.isArray(list) ? list : [])
      .filter((d) => d && (!d.status || d.status === 'active'))
      .map((d) => ({ id: Number(d.id), name: String(d.name ?? d.id) }))
  } catch {
    // 部门列表拉不到不影响本部门视角
  }
}

const columns = computed(() => [
  ...(authStore.isCompanyAdmin
    ? [{ colKey: 'tenant_id', title: t('documentWorkflows.ownerDept'), width: 140 }]
    : []),
  { colKey: 'title', title: t('documentWorkflows.name'), width: 260 },
  { colKey: 'doc_type', title: t('documentWorkflows.docType'), width: 120 },
  { colKey: 'status', title: t('documentWorkflows.statusLabel'), width: 130 },
  { colKey: 'version', title: t('documentWorkflows.version'), width: 90 },
  { colKey: 'updated_at', title: t('documentWorkflows.updatedAt'), width: 180 },
  { colKey: 'actions', title: t('documentWorkflows.actions'), width: 100 },
])

/** 任务127：把文档归属租户显示成部门名（总公司显示「总公司」）。 */
function tenantLabel(rowTenantId?: number) {
  if (!rowTenantId) return '-'
  if (rowTenantId === tenantId.value) return t('documentWorkflows.scopeAll')
  const dept = departments.value.find((d) => d.id === rowTenantId)
  return dept?.name || `#${rowTenantId}`
}

function statusTheme(status: string) {
  switch (status) {
    case 'in_review':
      return 'warning'
    case 'approved':
      return 'success'
    case 'rejected':
      return 'danger'
    case 'published':
      return 'primary'
  }
  return 'default'
}

function formatDate(value?: string) {
  if (!value) return '-'
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? value : d.toLocaleString()
}

async function load() {
  if (!authStore.isCompanyAdmin && !tenantId.value) return
  loading.value = true
  try {
    const resp = await listDocumentWorkflowsForScope(activeTenantId.value)
    rows.value = resp.data || []
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentWorkflows.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function consumeRouteHighlight() {
  const id = typeof route.query.highlight === 'string' ? route.query.highlight.trim() : ''
  if (!id) return
  highlightedId.value = id
  const matched = rows.value.find((r) => r.id === id)
  await openDetail(id, matched?.tenant_id)
  void nextTick(() => {
    if (typeof document !== 'undefined') {
      document.querySelector('.docwf-row--highlighted')?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
    }
  })
  const rest = { ...route.query }
  delete rest.highlight
  void router.replace({ path: route.path, query: rest })
}

onMounted(async () => {
  void loadDepartments()
  await load()
  await consumeRouteHighlight()
})

watch(
  () => route.query.highlight,
  () => {
    if (!loading.value) void consumeRouteHighlight()
  },
)

// 切换审批视角后重新拉列表。
watch(activeTenantId, () => {
  void load()
})

// ---------------------------------------------------------------- 新建

const createVisible = ref(false)
const creating = ref(false)
const form = reactive({
  title: '',
  doc_type: 'general' as DocumentType,
  requirements: '',
  content: '',
})

function openCreate() {
  if (!canWrite.value) return
  form.title = ''
  form.doc_type = 'general'
  form.requirements = ''
  form.content = ''
  createVisible.value = true
}

async function create() {
  if (!canWrite.value) return
  if (!form.title.trim()) {
    MessagePlugin.warning(t('documentWorkflows.nameRequired'))
    return
  }
  creating.value = true
  try {
    const resp = await createDocumentWorkflow(tenantId.value, {
      title: form.title.trim(),
      doc_type: form.doc_type,
      requirements: form.requirements,
      content: form.content,
    })
    MessagePlugin.success(t('documentWorkflows.created'))
    createVisible.value = false
    await load()
    if (resp.data?.workflow) await openDetail(resp.data.workflow.id, resp.data.workflow.tenant_id)
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentWorkflows.actionFailed'))
  } finally {
    creating.value = false
  }
}

// ---------------------------------------------------------------- 详情

const detailVisible = ref(false)
const detailLoading = ref(false)
const detail = ref<DocumentWorkflowDetail | null>(null)
const selectedVersionId = ref('')
const editing = ref(false)
const draftText = ref('')
const reviewComment = ref('')
const exported = ref<DocumentWorkflowVersion | null>(null)
const busy = ref('')

const selectedVersion = computed<DocumentWorkflowVersion | null>(() => {
  const versions = detail.value?.versions || []
  return versions.find((v) => v.id === selectedVersionId.value) || versions[0] || null
})

const displayContent = computed(() => {
  if (exported.value) return exported.value.content
  return selectedVersion.value?.content || ''
})

const latest = computed<DocumentWorkflowVersion | null>(() => detail.value?.versions?.[0] ?? null)

// 任务127/A67：总公司管理员（公司根租户 owner/admin 成员）也是审批人——
// 任务116 后端已放开跨子租户审批，前端判定必须同口径，否则按钮不出现。
const isAdmin = computed(
  () => authStore.hasRole('admin') || authStore.hasRole('owner') || authStore.isCompanyAdmin,
)
const currentUserId = computed(() => authStore.user?.id || '')
const canEdit = computed(() => {
  if (!canWrite.value) return false
  const status = detail.value?.workflow.status
  return !!status && ['draft', 'rejected', 'approved', 'published'].includes(status) && !!latest.value
})
const canSave = computed(() => canWrite.value && editing.value)
const canSubmit = computed(() => canWrite.value && detail.value?.workflow.status === 'draft' && !!latest.value)
const canGenerate = computed(() => canEdit.value)
// 职责分离：作者不能审批自己的稿子，前端也不该把按钮摆出来（后端仍会 403）。
const canReview = computed(
  () =>
    isAdmin.value &&
    detail.value?.workflow.status === 'in_review' &&
    !!latest.value &&
    latest.value.author_user_id !== currentUserId.value,
)
const canPublish = computed(() => canWrite.value && detail.value?.workflow.status === 'approved')
const canExport = computed(
  () => detail.value?.workflow.status === 'approved' || detail.value?.workflow.status === 'published',
)

async function openDetail(id: string, rowTenantId?: number) {
  detailVisible.value = true
  detailLoading.value = true
  editing.value = false
  exported.value = null
  reviewComment.value = ''
  try {
    const resp = await getDocumentWorkflow(scopeTenantId(rowTenantId), id)
    detail.value = resp.data
    selectedVersionId.value = resp.data?.versions?.[0]?.id || ''
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentWorkflows.loadFailed'))
  } finally {
    detailLoading.value = false
  }
}

function selectVersion(id: string) {
  selectedVersionId.value = id
  editing.value = false
  exported.value = null
}

function startEdit() {
  draftText.value = selectedVersion.value?.content || ''
  editing.value = true
  exported.value = null
}

async function refresh(id: string) {
  const resp = await getDocumentWorkflow(scopeTenantId(detail.value?.workflow.tenant_id), id)
  detail.value = resp.data
  selectedVersionId.value = resp.data?.versions?.[0]?.id || ''
  await load()
}

/** 当前文档所属租户：所有详情操作都打到这里，而不是当前筛选视角（任务127 返工）。 */
function currentDocTenantId(): number {
  return scopeTenantId(detail.value?.workflow.tenant_id)
}

async function saveDraft() {
  const id = detail.value?.workflow.id
  if (!id || busy.value) return
  busy.value = 'save'
  try {
    await saveDocumentDraft(currentDocTenantId(), id, { content: draftText.value, note: 'manual edit' })
    editing.value = false
    MessagePlugin.success(t('documentWorkflows.saved'))
    await refresh(id)
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentWorkflows.actionFailed'))
  } finally {
    busy.value = ''
  }
}

async function generate() {
  const id = detail.value?.workflow.id
  if (!id || busy.value) return
  busy.value = 'generate'
  try {
    await generateDocumentDraft(currentDocTenantId(), id, {})
    MessagePlugin.success(t('documentWorkflows.generated'))
    await refresh(id)
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentWorkflows.actionFailed'))
  } finally {
    busy.value = ''
  }
}

async function submit() {
  const id = detail.value?.workflow.id
  if (!id || busy.value) return
  busy.value = 'submit'
  try {
    await submitDocumentWorkflow(currentDocTenantId(), id)
    MessagePlugin.success(t('documentWorkflows.submitted'))
    await refresh(id)
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentWorkflows.actionFailed'))
  } finally {
    busy.value = ''
  }
}

async function review(approve: boolean) {
  const id = detail.value?.workflow.id
  if (!id || busy.value) return
  busy.value = approve ? 'approve' : 'reject'
  try {
    await reviewDocumentWorkflow(currentDocTenantId(), id, approve, reviewComment.value.trim())
    MessagePlugin.success(
      approve ? t('documentWorkflows.approved') : t('documentWorkflows.rejected'),
    )
    reviewComment.value = ''
    await refresh(id)
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentWorkflows.actionFailed'))
  } finally {
    busy.value = ''
  }
}

async function publish() {
  const id = detail.value?.workflow.id
  if (!id || busy.value) return
  busy.value = 'publish'
  try {
    await publishDocumentWorkflow(currentDocTenantId(), id)
    MessagePlugin.success(t('documentWorkflows.published'))
    await refresh(id)
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentWorkflows.actionFailed'))
  } finally {
    busy.value = ''
  }
}

async function exportDoc() {
  const id = detail.value?.workflow.id
  if (!id || busy.value) return
  busy.value = 'export'
  try {
    const resp = await exportDocumentWorkflow(currentDocTenantId(), id)
    exported.value = resp.data
    editing.value = false
    MessagePlugin.success(t('documentWorkflows.exported'))
  } catch (err: any) {
    // 未审批时后端返回 409：这条提示就是「未审不得下发」的对外表现。
    MessagePlugin.error(err?.message || t('documentWorkflows.exportBlocked'))
  } finally {
    busy.value = ''
  }
}

async function copyExport() {
  if (!exported.value) return
  try {
    await navigator.clipboard.writeText(exported.value.content)
    MessagePlugin.success(t('documentWorkflows.copied'))
  } catch {
    MessagePlugin.error(t('documentWorkflows.actionFailed'))
  }
}
</script>

<style scoped>
.docwf-container {
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  overflow-y: auto;
  padding: var(--app-space-5) 28px var(--app-space-8);
  box-sizing: border-box;
  background: var(--app-surface-page, var(--td-bg-color-page));
}

.docwf-content {
  max-width: 1360px;
  margin: 0 auto;
}

.docwf-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 20px;
}

.docwf-header h2 {
  margin: 0 0 6px;
  font-size: var(--app-text-4xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.docwf-desc {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

.docwf-orchestrator-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 16px;
  padding: 10px 14px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.docwf-orchestrator-banner__text {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--td-text-color-primary);
}

.docwf-empty {
  padding: 80px 0;
  text-align: center;
  color: var(--td-text-color-placeholder);
}

.docwf-meta {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

.docwf-muted {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.docwf-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}

.docwf-comment {
  margin-bottom: 12px;
}

.docwf-hint {
  margin: -4px 0 12px;
  font-size: var(--app-text-sm);
  color: var(--td-warning-color);
}

.docwf-pane {
  max-height: 420px;
  overflow: auto;
  padding: 14px 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.docwf-doc {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
  font-family: inherit;
  font-size: var(--app-text-md);
  line-height: 1.7;
}

.docwf-subtitle {
  margin: 20px 0 10px;
  font-size: var(--app-text-lg);
}

.docwf-versions {
  margin: 0;
  padding: 0;
  list-style: none;
}

.docwf-version {
  padding: 10px 12px;
  border-radius: var(--app-radius-sm);
  cursor: pointer;
}

.docwf-version:hover,
.docwf-version.is-active {
  background: var(--td-bg-color-container-hover);
}

.docwf-version-head {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: var(--app-text-md);
}

.docwf-comment-line {
  margin: 6px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

:deep(.docwf-row--highlighted td) {
  background: color-mix(in srgb, var(--td-brand-color) 10%, transparent) !important;
}
</style>
