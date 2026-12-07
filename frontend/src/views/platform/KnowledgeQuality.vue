<template>
  <div class="knowledge-quality">
    <div class="knowledge-quality__head">
      <div>
        <h2 class="knowledge-quality__title">{{ t('knowledgeQuality.title') }}</h2>
        <p class="knowledge-quality__subtitle">{{ t('knowledgeQuality.subtitle') }}</p>
      </div>
      <t-button variant="outline" size="small" :loading="loadingQueue" @click="reloadAll">
        <template #icon><t-icon name="refresh" /></template>
        {{ t('knowledgeQuality.refresh') }}
      </t-button>
    </div>

    <div v-if="forbidden" class="knowledge-quality__forbidden">
      <t-icon name="error-circle" size="36px" class="knowledge-quality__forbidden-icon" />
      <h3 class="knowledge-quality__forbidden-title">{{ t('knowledgeQuality.forbiddenTitle') }}</h3>
      <p class="knowledge-quality__forbidden-desc">{{ t('knowledgeQuality.forbiddenDesc') }}</p>
    </div>

    <t-tabs v-else v-model="activeTab" class="knowledge-quality__tabs">
      <!-- 待处理点踩队列 -->
      <t-tab-panel value="queue" :label="t('knowledgeQuality.tabs.queue')">
        <div class="knowledge-quality__filters">
          <t-radio-group v-model="reasonFilter" variant="default-filled" size="small" @change="onReasonFilterChange">
            <t-radio-button value="">{{ t('knowledgeQuality.filterAll') }}</t-radio-button>
            <t-radio-button v-for="reason in reasons" :key="reason" :value="reason">
              {{ reasonLabel(reason) }} ({{ reasonCount(reason) }})
            </t-radio-button>
          </t-radio-group>
          <span v-if="reasonCount('') > 0" class="knowledge-quality__uncategorized">
            {{ t('knowledgeQuality.uncategorizedCount', { count: reasonCount('') }) }}
          </span>
        </div>

        <t-table
          row-key="id"
          size="small"
          :data="queue.items"
          :columns="queueColumns"
          :loading="loadingQueue"
        >
          <template #question="{ row }">
            <div class="knowledge-quality__question">{{ row.question }}</div>
            <div v-if="row.comment" class="knowledge-quality__comment">{{ row.comment }}</div>
          </template>
          <template #reason="{ row }">
            <t-tag v-if="row.reason" size="small" variant="light" theme="primary">
              {{ reasonLabel(row.reason) }}
            </t-tag>
            <t-tag v-else size="small" variant="light">{{ t('knowledgeQuality.reasonUncategorized') }}</t-tag>
          </template>
          <template #created_at="{ row }">
            {{ formatTime(row.created_at) }}
          </template>
          <template #op="{ row }">
            <t-button size="small" theme="primary" variant="outline" @click="openPromote(row)">
              {{ t('knowledgeQuality.promoteBtn') }}
            </t-button>
          </template>
          <template #empty>
            <span class="knowledge-quality__empty">{{ t('knowledgeQuality.queueEmpty') }}</span>
          </template>
        </t-table>

        <div class="knowledge-quality__pager">
          <t-pagination
            v-model="page"
            :total="queue.total"
            :page-size="pageSize"
            :total-content="t('knowledgeQuality.totalItems', { count: queue.total })"
            @change="onPageChange"
          />
        </div>
      </t-tab-panel>

      <!-- 零命中/低命中文档巡检 -->
      <t-tab-panel value="zero-hit" :label="t('knowledgeQuality.tabs.zeroHit')">
        <div class="knowledge-quality__filters">
          <t-radio-group v-model="maxHits" variant="default-filled" size="small" @change="loadZeroHit">
            <t-radio-button :value="0">{{ t('knowledgeQuality.zeroOnly') }}</t-radio-button>
            <t-radio-button :value="2">{{ t('knowledgeQuality.lowHitUpTo', { n: 2 }) }}</t-radio-button>
            <t-radio-button :value="5">{{ t('knowledgeQuality.lowHitUpTo', { n: 5 }) }}</t-radio-button>
          </t-radio-group>
          <span class="knowledge-quality__hint">
            {{ t('knowledgeQuality.zeroHitWindow', { days: zeroHit.days }) }}
          </span>
        </div>

        <t-alert theme="info" :message="t('knowledgeQuality.neverDeleteHint')" class="knowledge-quality__alert" />

        <t-table
          row-key="knowledge_id"
          size="small"
          :data="zeroHit.items"
          :columns="zeroHitColumns"
          :loading="loadingZeroHit"
        >
          <template #title="{ row }">
            <div class="knowledge-quality__question">{{ row.title || row.file_name || row.knowledge_id }}</div>
          </template>
          <template #hit_count="{ row }">
            <t-tag v-if="row.hit_count === 0" size="small" variant="light" theme="danger">0</t-tag>
            <span v-else>{{ row.hit_count }}</span>
          </template>
          <template #last_hit_at="{ row }">
            {{ row.last_hit_at ? formatTime(row.last_hit_at) : t('knowledgeQuality.neverHit') }}
          </template>
          <template #expires_at="{ row }">
            <span :class="expiryClass(row.expires_at)">{{ expiryLabel(row.expires_at) }}</span>
          </template>
          <template #empty>
            <span class="knowledge-quality__empty">{{ t('knowledgeQuality.zeroHitEmpty') }}</span>
          </template>
        </t-table>
      </t-tab-panel>
    </t-tabs>

    <!-- 一键转 FAQ -->
    <t-dialog
      v-model:visible="promoteVisible"
      :header="t('knowledgeQuality.promoteTitle')"
      :confirm-btn="{
        content: t('knowledgeQuality.promoteConfirm'),
        loading: promoting,
        disabled: kbsLoaded && kbOptions.length === 0,
      }"
      :cancel-btn="{ content: t('knowledgeQuality.cancel') }"
      width="560px"
      @confirm="submitPromote"
    >
      <t-form label-align="top">
        <t-form-item :label="t('knowledgeQuality.promoteQuestion')">
          <t-textarea v-model="promoteForm.question" :autosize="{ minRows: 2, maxRows: 5 }" />
        </t-form-item>
        <t-form-item :label="t('knowledgeQuality.promoteAnswer')">
          <t-textarea
            v-model="promoteForm.answer"
            :autosize="{ minRows: 3, maxRows: 8 }"
            :placeholder="t('knowledgeQuality.promoteAnswerPlaceholder')"
          />
        </t-form-item>
        <t-form-item :label="t('knowledgeQuality.promoteTargetKB')">
          <t-select
            v-model="promoteForm.kb_id"
            :options="kbOptions"
            :loading="loadingKBs"
            :placeholder="t('knowledgeQuality.promoteTargetKBPlaceholder')"
            filterable
          />
          <t-alert
            v-if="kbsLoaded && kbOptions.length === 0"
            theme="warning"
            :message="t('knowledgeQuality.promoteNoFaqKB')"
            class="knowledge-quality__form-alert"
          />
          <p class="knowledge-quality__form-hint">{{ t('knowledgeQuality.promoteTargetKBHint') }}</p>
        </t-form-item>
      </t-form>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { get, post } from '@/utils/request'
import { listKnowledgeBases } from '@/api/knowledge-base'
import {
  FEEDBACK_REASONS,
  listPendingFeedback,
  listZeroHitDocs,
  promoteFeedbackToFAQ,
  type PendingFeedbackQueue,
  type PendingFeedbackRow,
  type PromoteFAQResult,
  type ZeroHitDocList,
} from '@/api/feedback'

// 任务156/A82：知识质量运营治理页。
//
// 权限：后端只对公司管理员开放（AdminOrSystemAdmin + service 判定公司根租户）。
// 前端不做权限判断，只按接口返回渲染——部门管理员/员工到这里拿到的就是 403。

const { t } = useI18n()
const authStore = useAuthStore()

const targetTenantId = computed(
  () => Number(authStore.companyRootTenantId || authStore.effectiveTenantId || authStore.currentTenantId) || 0,
)
const tenantRequestConfig = computed(() =>
  targetTenantId.value && targetTenantId.value !== Number(authStore.effectiveTenantId)
    ? { headers: { 'X-Tenant-ID': String(targetTenantId.value) } }
    : undefined,
)

const reasons = FEEDBACK_REASONS
const activeTab = ref<'queue' | 'zero-hit'>('queue')
const forbidden = ref(false)

const isForbiddenError = (error: any): boolean =>
  (error?.response?.status ?? error?.$httpStatus ?? error?.status) === 403

// ---- 队列 ----
const loadingQueue = ref(false)
const reasonFilter = ref('')
const page = ref(1)
const pageSize = 20
const queue = ref<PendingFeedbackQueue>({
  items: [],
  total: 0,
  limit: pageSize,
  offset: 0,
  reason_counts: {},
})

// reasonLabel maps the backend enum to literal i18n keys so the locale audit
// can see every referenced key (no dynamic key concatenation).
const reasonLabelMap = computed<Record<string, string>>(() => ({
  outdated: t('knowledgeQuality.reasons.outdated'),
  missing_citation: t('knowledgeQuality.reasons.missing_citation'),
  wrong_scope: t('knowledgeQuality.reasons.wrong_scope'),
  irrelevant: t('knowledgeQuality.reasons.irrelevant'),
  other: t('knowledgeQuality.reasons.other'),
}))
const reasonLabel = (reason: string) =>
  reasonLabelMap.value[reason] || reason
const reasonCount = (reason: string) => queue.value.reason_counts?.[reason] || 0

const queueColumns = computed(() => [
  { colKey: 'question', title: t('knowledgeQuality.colQuestion'), width: 420 },
  { colKey: 'reason', title: t('knowledgeQuality.colReason'), width: 160 },
  { colKey: 'created_at', title: t('knowledgeQuality.colCreatedAt'), width: 180 },
  { colKey: 'op', title: t('knowledgeQuality.colAction'), width: 140 },
])

const loadQueue = async () => {
  const tenantId = targetTenantId.value
  if (!tenantId) return
  loadingQueue.value = true
  try {
    const params = {
      reason: reasonFilter.value || undefined,
      limit: pageSize,
      offset: (page.value - 1) * pageSize,
    }
    const resp = tenantRequestConfig.value
      ? await get<{ success: boolean; data: PendingFeedbackQueue }>(
          `/api/v1/tenants/${tenantId}/feedback/pending`,
          { params, ...tenantRequestConfig.value },
        )
      : await listPendingFeedback(tenantId, params)
    forbidden.value = false
    queue.value = resp.data
  } catch (error) {
    console.error('[knowledge-quality] load queue failed', error)
    queue.value = { items: [], total: 0, limit: pageSize, offset: 0, reason_counts: {} }
    if (isForbiddenError(error)) {
      forbidden.value = true
    } else {
      MessagePlugin.error(t('knowledgeQuality.loadFailed'))
    }
  } finally {
    loadingQueue.value = false
  }
}

const onReasonFilterChange = () => {
  page.value = 1
  loadQueue()
}

const onPageChange = (next: { current?: number } | number) => {
  const nextPage = typeof next === 'number' ? next : next?.current
  if (typeof nextPage === 'number' && nextPage > 0) {
    page.value = nextPage
  }
  loadQueue()
}

// ---- 零命中巡检 ----
const loadingZeroHit = ref(false)
const maxHits = ref(0)
const zeroHit = ref<ZeroHitDocList>({
  items: [],
  days: 30,
  max_hits: 0,
  total: 0,
  scope_tenant_count: 0,
})

const zeroHitColumns = computed(() => [
  { colKey: 'title', title: t('knowledgeQuality.colDocument'), width: 360 },
  { colKey: 'hit_count', title: t('knowledgeQuality.colHitCount'), width: 120 },
  { colKey: 'last_hit_at', title: t('knowledgeQuality.colLastHit'), width: 180 },
  { colKey: 'expires_at', title: t('knowledgeQuality.colExpiresAt'), width: 180 },
])

const loadZeroHit = async () => {
  const tenantId = targetTenantId.value
  if (!tenantId) return
  loadingZeroHit.value = true
  try {
    const params = { max_hits: maxHits.value, limit: 200 }
    const resp = tenantRequestConfig.value
      ? await get<{ success: boolean; data: ZeroHitDocList }>(
          `/api/v1/tenants/${tenantId}/analytics/zero-hit-docs`,
          { params, ...tenantRequestConfig.value },
        )
      : await listZeroHitDocs(tenantId, params)
    forbidden.value = false
    zeroHit.value = resp.data
  } catch (error) {
    console.error('[knowledge-quality] load zero-hit docs failed', error)
    zeroHit.value = { items: [], days: 30, max_hits: maxHits.value, total: 0, scope_tenant_count: 0 }
    if (isForbiddenError(error)) {
      forbidden.value = true
    } else {
      MessagePlugin.error(t('knowledgeQuality.loadFailed'))
    }
  } finally {
    loadingZeroHit.value = false
  }
}

// ---- 转 FAQ ----
const promoteVisible = ref(false)
const promoting = ref(false)
const loadingKBs = ref(false)
const kbsLoaded = ref(false)
const kbOptions = ref<{ label: string; value: string }[]>([])
const promoteForm = ref<{ feedbackId: string; question: string; answer: string; kb_id: string }>({
  feedbackId: '',
  question: '',
  answer: '',
  kb_id: '',
})

const loadKnowledgeBases = async () => {
  if (kbsLoaded.value) return
  loadingKBs.value = true
  try {
    const resp = await listKnowledgeBases(undefined, tenantRequestConfig.value)
    const rows = (resp as any)?.data || []
    // 转 FAQ 目标必须过滤为 faq 类型库，避免列出文档/Wiki 库导致提交 400（任务156 审计 P2-1）。
    kbOptions.value = (Array.isArray(rows) ? rows : [])
      .filter((kb: any) => kb?.type === 'faq')
      .map((kb: any) => ({
        label: kb.name || kb.id,
        value: kb.id,
      }))
    kbsLoaded.value = true
  } catch (error) {
    console.error('[knowledge-quality] load knowledge bases failed', error)
  } finally {
    loadingKBs.value = false
  }
}

const openPromote = async (row: PendingFeedbackRow) => {
  promoteForm.value = {
    feedbackId: row.id,
    question: row.question,
    answer: '',
    kb_id: '',
  }
  promoteVisible.value = true
  await loadKnowledgeBases()
}

const submitPromote = async () => {
  const tenantId = targetTenantId.value
  const { feedbackId, question, answer, kb_id: kbId } = promoteForm.value
  if (!tenantId) return
  if (!question.trim() || !answer.trim() || !kbId) {
    MessagePlugin.warning(t('knowledgeQuality.promoteRequired'))
    return
  }
  promoting.value = true
  try {
    const payload = {
      kb_id: kbId,
      question: question.trim(),
      answer: answer.trim(),
    }
    if (tenantRequestConfig.value) {
      await post<PromoteFAQResult>(
        `/api/v1/tenants/${tenantId}/feedback/${feedbackId}/promote-faq`,
        payload,
        tenantRequestConfig.value,
      )
    } else {
      await promoteFeedbackToFAQ(tenantId, feedbackId, payload)
    }
    MessagePlugin.success(t('knowledgeQuality.promoteSuccess'))
    promoteVisible.value = false
    await loadQueue()
  } catch (error: any) {
    // 403 = 目标库只读（A32 层级写判定）。这是必须如实告知用户的分支。
    const status = error?.response?.status ?? error?.$httpStatus
    if (status === 403) {
      MessagePlugin.error(t('knowledgeQuality.promoteForbidden'))
    } else {
      console.error('[knowledge-quality] promote failed', error)
      MessagePlugin.error(t('knowledgeQuality.promoteFailed'))
    }
  } finally {
    promoting.value = false
  }
}

// ---- 共用 ----
const formatTime = (value: string | null | undefined) => {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString()
}

const expiryClass = (value: string | null | undefined) => {
  if (!value) return ''
  const deadline = new Date(value).getTime()
  if (Number.isNaN(deadline)) return ''
  if (deadline <= Date.now()) return 'is-expired'
  return ''
}

const expiryLabel = (value: string | null | undefined) => {
  if (!value) return t('knowledgeQuality.neverExpires')
  return formatTime(value)
}

const reloadAll = async () => {
  await Promise.all([loadQueue(), loadZeroHit()])
}

watch(targetTenantId, () => {
  kbsLoaded.value = false
  void reloadAll()
})

onMounted(reloadAll)
</script>

<style scoped>
.knowledge-quality {
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  overflow-y: auto;
  padding: var(--app-space-5) 28px var(--app-space-8);
  box-sizing: border-box;
  background: var(--app-surface-page, var(--td-bg-color-page));
}

.knowledge-quality__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}

.knowledge-quality__title {
  margin: 0;
  font-size: var(--app-text-4xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.knowledge-quality__subtitle {
  margin: 6px 0 0;
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
}

.knowledge-quality__tabs {
  margin-top: 8px;
}

.knowledge-quality__filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  margin: 12px 0;
}

.knowledge-quality__uncategorized,
.knowledge-quality__hint {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.knowledge-quality__alert {
  margin-bottom: 12px;
}

.knowledge-quality__question {
  font-weight: 500;
  word-break: break-word;
}

.knowledge-quality__comment {
  margin-top: 4px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  word-break: break-word;
}

.knowledge-quality__empty {
  color: var(--td-text-color-placeholder);
}

.knowledge-quality__pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}

.knowledge-quality__form-alert {
  margin-top: 8px;
}

.knowledge-quality__form-hint {
  margin: 4px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.knowledge-quality__forbidden {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 56px 24px;
  text-align: center;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

.knowledge-quality__forbidden-icon {
  color: var(--td-warning-color);
  margin-bottom: 12px;
}

.knowledge-quality__forbidden-title {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.knowledge-quality__forbidden-desc {
  margin: 8px 0 0;
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
}

.knowledge-quality .is-expired {
  color: var(--td-error-color);
  font-weight: 600;
}
</style>
