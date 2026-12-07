<template>
  <div class="agentops-wrap" data-testid="agentops-governance-panel">
    <!-- ==================== 1. 真实业务成果核算与单任务成本 ==================== -->
    <div class="ops-block" data-testid="ops-outcomes-section">
      <div class="ops-block__head">
        <div>
          <h3 class="ops-block__title">{{ copy.outcomes.title }}</h3>
          <span class="ops-block__hint">{{ copy.outcomes.hint }}</span>
        </div>
      </div>

      <t-loading :loading="outcomesLoading" size="small">
        <div class="ops-kpi-grid">
          <div class="ops-kpi ops-kpi--highlight">
            <span class="ops-kpi__label">{{ copy.outcomes.totalClosedTasks }}</span>
            <span class="ops-kpi__value">{{ formatNumber(outcomes?.total_closed_tasks) }}</span>
          </div>
          <div class="ops-kpi ops-kpi--highlight">
            <span class="ops-kpi__label">{{ copy.outcomes.avgCostPerTask }}</span>
            <span class="ops-kpi__value">{{ microsToYuan(outcomes?.avg_cost_micros_per_closed_task || 0) }}</span>
          </div>
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.outcomes.avgTokensPerTask }}</span>
            <span class="ops-kpi__value">{{ formatNumber(outcomes?.avg_tokens_per_closed_task) }}</span>
          </div>
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.outcomes.autonomousRate }}</span>
            <span class="ops-kpi__value">{{ (outcomes?.autonomous_completion_rate ?? 0).toFixed(1) }}%</span>
            <span class="ops-kpi__sub">
              {{ formatNumber(outcomes?.agent_completed_turns) }} / {{ formatNumber(outcomes?.agent_total_turns) }}
            </span>
          </div>
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.outcomes.docApproved }}</span>
            <span class="ops-kpi__value">{{ formatNumber(outcomes?.doc_approved_or_published) }}</span>
            <span class="ops-kpi__sub">
              {{ fmtAgentOps(copy.outcomes.docInReviewSub, { count: outcomes?.doc_in_review || 0 }) }}
            </span>
          </div>
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.outcomes.workflowCompleted }}</span>
            <span class="ops-kpi__value">{{ formatNumber(outcomes?.workflow_runs_completed) }}</span>
            <span class="ops-kpi__sub">
              {{
                fmtAgentOps(copy.outcomes.workflowRateSub, {
                  rate: (outcomes?.workflow_success_rate ?? 0).toFixed(1),
                  failed: outcomes?.workflow_runs_failed || 0,
                })
              }}
            </span>
          </div>
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.outcomes.automationSucceeded }}</span>
            <span class="ops-kpi__value">{{ formatNumber(outcomes?.automation_runs_succeeded) }}</span>
          </div>
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.outcomes.humanDirectives }} / {{ copy.outcomes.aiDirectives }}</span>
            <span class="ops-kpi__value">
              {{ formatNumber(outcomes?.human_directives_completed) }} / {{ formatNumber(outcomes?.ai_directives_completed) }}
            </span>
          </div>
        </div>

        <div v-if="outcomes?.scene_breakdown && outcomes.scene_breakdown.length > 0" class="ops-subtable">
          <div class="ops-subtable__title">{{ copy.outcomes.sceneCostTitle }}</div>
          <t-table
            row-key="scene"
            size="small"
            :data="outcomes.scene_breakdown"
            :columns="sceneColumns"
          >
            <template #scene="{ row }">{{ formatScene(row.scene) }}</template>
            <template #tokens="{ row }">{{ formatNumber(row.total_tokens) }}</template>
            <template #cost="{ row }">{{ microsToYuan(row.estimated_cost_micros) }}</template>
          </t-table>
        </div>
      </t-loading>
    </div>

    <!-- ==================== 2. 知识库零命中与点踩高频盲区榜 ==================== -->
    <div class="ops-block" data-testid="ops-blindspots-section">
      <div class="ops-block__head">
        <div>
          <h3 class="ops-block__title">{{ copy.blindSpots.title }}</h3>
          <span class="ops-block__hint">{{ copy.blindSpots.hint }}</span>
        </div>
        <t-button
          v-if="authStore.isCompanyAdmin"
          size="small"
          variant="outline"
          @click="goKnowledgeQuality"
        >
          {{ copy.blindSpots.jumpGovernanceBtn }}
        </t-button>
      </div>

      <t-loading :loading="blindSpotsLoading" size="small">
        <div class="ops-kpi-grid ops-kpi-grid--four">
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.blindSpots.totalNoAnswer }}</span>
            <span class="ops-kpi__value">{{ formatNumber(blindSpots?.total_no_answer) }}</span>
          </div>
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.blindSpots.pendingThumbsDown }}</span>
            <span class="ops-kpi__value ops-kpi__value--warn">{{ formatNumber(blindSpots?.pending_thumbs_down) }}</span>
          </div>
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.blindSpots.promotedFaq }}</span>
            <span class="ops-kpi__value">{{ formatNumber(blindSpots?.promoted_faq_count) }}</span>
          </div>
          <div class="ops-kpi">
            <span class="ops-kpi__label">{{ copy.blindSpots.zeroHitDocs }}</span>
            <span class="ops-kpi__value">{{ formatNumber(blindSpots?.zero_hit_doc_count) }}</span>
          </div>
        </div>

        <div class="ops-dual-grid">
          <div class="ops-subcard">
            <div class="ops-subtable__title">{{ copy.blindSpots.noAnswerReasonTitle }}</div>
            <t-table
              row-key="reason"
              size="small"
              :data="blindSpots?.no_answer_by_reason || []"
              :columns="reasonColumns"
            >
              <template #reason="{ row }">{{ formatNoAnswerReason(row.reason) }}</template>
            </t-table>
          </div>
          <div class="ops-subcard">
            <div class="ops-subtable__title">{{ copy.blindSpots.feedbackReasonTitle }}</div>
            <t-table
              row-key="reason"
              size="small"
              :data="blindSpots?.thumbs_down_by_reason || []"
              :columns="reasonColumns"
            >
              <template #reason="{ row }">{{ formatFeedbackReason(row.reason) }}</template>
            </t-table>
          </div>
        </div>

        <div v-if="blindSpots?.zero_hit_docs && blindSpots.zero_hit_docs.length > 0" class="ops-subtable">
          <div class="ops-subtable__title">{{ copy.blindSpots.zeroHitDocTableTitle }}</div>
          <t-table
            row-key="knowledge_id"
            size="small"
            :data="blindSpots.zero_hit_docs"
            :columns="zeroHitDocColumns"
          >
            <template #createdAt="{ row }">{{ formatTime(row.created_at) }}</template>
          </t-table>
        </div>

        <div v-if="authStore.isCompanyAdmin" class="ops-subtable">
          <div class="ops-subtable__title">{{ copy.blindSpots.topUnansweredTitle }}</div>
          <t-table
            row-key="question_masked"
            size="small"
            :data="blindSpots?.top_unanswered_clusters || []"
            :columns="clusterColumns"
          >
            <template #dominantReason="{ row }">{{ formatNoAnswerReason(row.dominant_reason) }}</template>
            <template #lastSeen="{ row }">{{ formatTime(row.last_seen_at) }}</template>
          </t-table>
        </div>
        <div v-else class="ops-privacy-note" data-testid="dept-admin-blindspot-privacy-banner">
          {{ copy.blindSpots.deptPrivacyNotice }}
        </div>
      </t-loading>
    </div>

    <!-- ==================== 3. 跨表统一排障轨迹时间线 ==================== -->
    <div class="ops-block" data-testid="ops-traces-section">
      <div class="ops-block__head">
        <div>
          <h3 class="ops-block__title">{{ copy.traces.title }}</h3>
          <span class="ops-block__hint">{{ copy.traces.hint }}</span>
        </div>
        <div class="ops-trace-filters">
          <t-select
            v-model="traceOutcome"
            size="small"
            class="ops-filter-select"
            :options="traceOutcomeOptions"
            @change="loadTraces"
          />
          <t-input
            v-model="traceMinDuration"
            size="small"
            clearable
            class="ops-filter-input"
            :placeholder="copy.traces.slowOnlyPlaceholder"
            @change="loadTraces"
          />
          <t-input
            v-model="traceSessionFilter"
            size="small"
            clearable
            class="ops-filter-input"
            :placeholder="copy.traces.sessionFilterPlaceholder"
            @change="loadTraces"
          />
          <t-input
            v-model="traceRequestFilter"
            size="small"
            clearable
            class="ops-filter-input"
            :placeholder="copy.traces.requestFilterPlaceholder"
            @change="loadTraces"
          />
          <t-checkbox v-model="traceFailoverOnly" @change="loadTraces">
            {{ copy.traces.failoverOnly }}
          </t-checkbox>
        </div>
      </div>

      <t-table
        row-key="trace_key"
        size="small"
        :data="traces"
        :columns="traceColumns"
        :loading="tracesLoading"
      >
        <template #source="{ row }">
          <t-tag size="small" variant="light" :theme="row.source_kind === 'workflow_run' ? 'primary' : 'default'">
            {{ row.source_kind === 'workflow_run' ? copy.traces.sourceWorkflowRun : copy.traces.sourceAgentTurn }}
          </t-tag>
        </template>
        <template #correlation="{ row }">
          <div class="ops-corr-cell">
            <span v-if="row.session_id" class="ops-mono">S: {{ shortId(row.session_id) }}</span>
            <span v-if="row.request_id" class="ops-mono ops-muted">R: {{ shortId(row.request_id) }}</span>
            <span v-if="row.workflow_run_id && !row.session_id" class="ops-mono">WF: {{ shortId(row.workflow_run_id) }}</span>
          </div>
        </template>
        <template #outcome="{ row }">
          <t-tag
            size="small"
            variant="light"
            :theme="row.outcome === 'completed' ? 'success' : row.outcome === 'failed' ? 'danger' : 'warning'"
          >
            {{ formatStatusLabel(row.outcome) }}
          </t-tag>
          <span v-if="row.failover_count > 0" class="ops-failover-pill">
            {{ fmtAgentOps(copy.traces.failoverBadge, { count: row.failover_count }) }}
          </span>
        </template>
        <template #stepsRetries="{ row }">
          {{ row.total_steps }} / {{ row.retry_count }}
        </template>
        <template #duration="{ row }">{{ formatMs(row.duration_ms) }}</template>
        <template #tokensCost="{ row }">
          {{ formatNumber(row.total_tokens) }} · {{ microsToYuan(row.estimated_cost_micros) }}
        </template>
        <template #time="{ row }">{{ formatTime(row.created_at) }}</template>
        <template #action="{ row }">
          <t-button size="small" variant="text" theme="primary" @click="openTimeline(row)">
            {{ copy.traces.viewTimelineBtn }}
          </t-button>
        </template>
      </t-table>
    </div>

    <!-- 跨表排障时间线抽屉 -->
    <t-drawer
      v-model:visible="timelineVisible"
      size="min(780px, 100vw)"
      :header="copy.traces.drawerTitle"
      :footer="false"
    >
      <div class="tl-drawer" data-testid="trace-timeline-drawer">
        <div class="ops-privacy-note">{{ copy.traces.privacyBanner }}</div>

        <t-loading :loading="timelineLoading" size="small">
          <template v-if="timeline">
            <div class="ops-kpi-grid ops-kpi-grid--four">
              <div class="ops-kpi">
                <span class="ops-kpi__label">{{ copy.traces.bottleneckLabel }}</span>
                <span class="ops-kpi__value ops-kpi__value--sm">
                  {{ timeline.summary.bottleneck_name || '-' }}
                </span>
                <span class="ops-kpi__sub">{{ formatMs(timeline.summary.bottleneck_duration_ms) }}</span>
              </div>
              <div class="ops-kpi">
                <span class="ops-kpi__label">{{ copy.traces.failureRootLabel }}</span>
                <span class="ops-kpi__value ops-kpi__value--sm" :class="{ 'ops-kpi__value--warn': Boolean(timeline.summary.failure_summary) }">
                  {{ timeline.summary.failure_summary || '-' }}
                </span>
              </div>
              <div class="ops-kpi">
                <span class="ops-kpi__label">{{ copy.traces.totalStepsLabel }}</span>
                <span class="ops-kpi__value">{{ timeline.events.length }}</span>
                <span class="ops-kpi__sub">
                  {{ formatNumber(timeline.summary.total_input_tokens + timeline.summary.total_output_tokens) }} tok ·
                  {{ microsToYuan(timeline.summary.estimated_cost_micros) }}
                </span>
              </div>
              <div class="ops-kpi">
                <span class="ops-kpi__label">{{ copy.traces.retriesFailoversLabel }}</span>
                <span class="ops-kpi__value">
                  {{ timeline.summary.tool_retry_count }} / {{ timeline.summary.model_failover_count }}
                </span>
              </div>
            </div>

            <div v-if="timeline.events.length === 0" class="ops-empty-box">
              {{ copy.traces.emptyTimeline }}
            </div>
            <div v-else class="tl-list">
              <div
                v-for="(evt, idx) in timeline.events"
                :key="idx"
                class="tl-item"
                :class="`tl-item--${evt.kind}`"
              >
                <div class="tl-item__head">
                  <div class="tl-item__left">
                    <t-tag size="small" variant="outline">{{ kindLabel(evt.kind) }}</t-tag>
                    <span class="tl-item__title">{{ evt.title }}</span>
                    <t-tag
                      size="small"
                      variant="light"
                      :theme="evt.status === 'failed' || evt.status === 'denied' || evt.status === 'failed_attempt' ? 'danger' : evt.status === 'failover_recovered' ? 'warning' : 'success'"
                    >
                      {{ formatStatusLabel(evt.status) }}
                    </t-tag>
                    <span v-if="evt.attempt && evt.attempt > 1" class="ops-muted">#{{ evt.attempt }}</span>
                  </div>
                  <div class="tl-item__right">
                    <span v-if="evt.duration_ms" class="ops-mono">{{ formatMs(evt.duration_ms) }}</span>
                    <span class="ops-muted">{{ formatTime(evt.timestamp) }}</span>
                  </div>
                </div>
                <div v-if="evt.digest || evt.failover_from_model_id || evt.input_tokens || evt.error_summary" class="tl-item__meta">
                  <span v-if="evt.digest" class="ops-mono">{{ evt.digest }}</span>
                  <span v-if="evt.failover_from_model_id" class="ops-failover-pill">
                    {{ evt.failover_from_model_id }} -> {{ evt.model_id || evt.model }}
                  </span>
                  <span v-if="evt.input_tokens || evt.output_tokens" class="ops-muted">
                    in={{ evt.input_tokens || 0 }} / out={{ evt.output_tokens || 0 }} ({{ microsToYuan(evt.estimated_cost_micros || 0) }})
                  </span>
                  <span v-if="evt.error_summary" class="tl-item__err">{{ evt.error_summary }}</span>
                </div>
              </div>
            </div>
          </template>
        </t-loading>
      </div>
    </t-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import {
  getOpsBlindSpots,
  getOpsOutcomes,
  getOpsTraces,
  getOpsTraceTimeline,
  microsToYuan,
  type OpsBlindSpotSummary,
  type OpsOutcomeSummary,
  type OpsTraceListItem,
  type OpsTraceTimeline,
} from '@/api/operations'
import { fmtAgentOps, getAgentOpsCopy } from '@/i18n/agentOpsCopy'

const props = defineProps<{
  days: number
  departmentTenantId?: number
}>()

const { t, locale } = useI18n()
const router = useRouter()
const authStore = useAuthStore()
const copy = computed(() => getAgentOpsCopy(locale.value))

const outcomes = ref<OpsOutcomeSummary | null>(null)
const blindSpots = ref<OpsBlindSpotSummary | null>(null)
const traces = ref<OpsTraceListItem[]>([])
const timeline = ref<OpsTraceTimeline | null>(null)

const outcomesLoading = ref(false)
const blindSpotsLoading = ref(false)
const tracesLoading = ref(false)
const timelineLoading = ref(false)
const timelineVisible = ref(false)

const traceOutcome = ref('')
const traceMinDuration = ref('')
const traceSessionFilter = ref('')
const traceRequestFilter = ref('')
const traceFailoverOnly = ref(false)

const traceOutcomeOptions = computed(() => [
  { label: copy.value.traces.outcomeAll, value: '' },
  { label: copy.value.traces.outcomeCompleted, value: 'completed' },
  { label: copy.value.traces.outcomeFailed, value: 'failed' },
  { label: copy.value.traces.outcomeAborted, value: 'aborted' },
])

const sceneColumns = computed(() => [
  { colKey: 'scene', title: copy.value.outcomes.colScene },
  { colKey: 'calls', title: copy.value.outcomes.colCalls, width: 120, align: 'right' as const },
  { colKey: 'tokens', title: copy.value.outcomes.colTokens, width: 150, align: 'right' as const },
  { colKey: 'cost', title: copy.value.outcomes.colCost, width: 140, align: 'right' as const },
])

const reasonColumns = computed(() => [
  { colKey: 'reason', title: copy.value.blindSpots.colReason },
  { colKey: 'count', title: copy.value.blindSpots.colCount, width: 110, align: 'right' as const },
])

const zeroHitDocColumns = computed(() => [
  { colKey: 'title', title: copy.value.blindSpots.colDocTitle, ellipsis: true },
  { colKey: 'knowledge_base_id', title: 'KB ID', width: 200, ellipsis: true },
  { colKey: 'createdAt', title: copy.value.traces.colTime, width: 170 },
])

const clusterColumns = computed(() => [
  { colKey: 'question_masked', title: copy.value.blindSpots.colQuestionMasked, ellipsis: true },
  { colKey: 'dominantReason', title: copy.value.blindSpots.colReason, width: 150 },
  { colKey: 'count', title: copy.value.blindSpots.colCount, width: 100, align: 'right' as const },
  { colKey: 'lastSeen', title: copy.value.blindSpots.colLastSeen, width: 170 },
])

const traceColumns = computed(() => [
  { colKey: 'source', title: copy.value.traces.colSource, width: 120 },
  { colKey: 'correlation', title: copy.value.traces.colCorrelation, minWidth: 190 },
  { colKey: 'outcome', title: copy.value.traces.colOutcome, width: 160 },
  { colKey: 'stepsRetries', title: copy.value.traces.colStepsRetries, width: 110, align: 'right' as const },
  { colKey: 'duration', title: copy.value.traces.colDuration, width: 110, align: 'right' as const },
  { colKey: 'tokensCost', title: copy.value.traces.colTokensCost, width: 160, align: 'right' as const },
  { colKey: 'time', title: copy.value.traces.colTime, width: 165 },
  { colKey: 'action', title: copy.value.traces.colAction, width: 110 },
])

function formatNumber(val: number | undefined): string {
  return typeof val === 'number' ? val.toLocaleString() : '0'
}

function formatMs(ms: number | undefined): string {
  if (!ms || ms <= 0) return '0 ms'
  if (ms < 1000) return `${ms} ms`
  return `${(ms / 1000).toFixed(2)} s`
}

function formatTime(iso: string | undefined): string {
  if (!iso) return '-'
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString()
}

function shortId(id: string): string {
  return id.length > 14 ? `${id.slice(0, 12)}…` : id
}

function formatScene(scene: string): string {
  const map: Record<string, string> = {
    chat_rag: t('operations.scenes.chatRag'),
    chat_agent: t('operations.scenes.chatAgent'),
    doc_workflow: t('operations.scenes.docWorkflow'),
    external_db: t('operations.scenes.externalDb'),
    marketing_image: t('operations.scenes.marketingImage'),
    automation: t('operations.scenes.automation'),
    kb_ingest: t('operations.scenes.kbIngest'),
    kb_rerank: t('operations.scenes.kbRerank'),
    vlm_vision: t('operations.scenes.vlmVision'),
    asr_voice: t('operations.scenes.asrVoice'),
    knowledge_qa: t('operations.scenes.chatRag'),
    workflow: copy.value.outcomes.sceneWorkflow,
    eval: copy.value.outcomes.sceneEval,
    api: copy.value.outcomes.sceneApi,
    unspecified: copy.value.outcomes.sceneUnspecified,
  }
  return map[scene] || scene
}

function formatStatusLabel(status: string): string {
  const c = copy.value.traces
  const map: Record<string, string> = {
    completed: c.outcomeCompleted,
    succeeded: c.outcomeCompleted,
    success: c.statusSuccess,
    failed: c.outcomeFailed,
    aborted: c.outcomeAborted,
    running: c.statusRunning,
    pending: c.statusPending,
    waiting_approval: c.statusWaitingApproval,
    cancelled: c.statusCancelled,
    denied: c.statusDenied,
    failover_recovered: c.statusFailoverRecovered,
    failed_attempt: c.statusFailedAttempt,
  }
  return map[status] || status
}

function formatNoAnswerReason(reason: string): string {
  if (reason === 'no_results') return t('operations.reasonNoResults')
  if (reason === 'low_confidence') return t('operations.reasonLowConfidence')
  if (reason === 'gated') return t('operations.reasonGated')
  return reason
}

function formatFeedbackReason(reason: string): string {
  const c = copy.value.blindSpots
  const map: Record<string, string> = {
    outdated: c.reasonOutdated,
    missing_citation: c.reasonMissingCitation,
    wrong_scope: c.reasonWrongScope,
    irrelevant: c.reasonIrrelevant,
    other: c.reasonOther,
    unspecified: c.reasonUnspecified,
  }
  return map[reason] || reason
}

function kindLabel(kind: string): string {
  const c = copy.value.traces
  if (kind === 'tool_step') return c.kindTool
  if (kind === 'workflow_node') return c.kindWorkflowNode
  if (kind === 'llm_call') return c.kindLlmCall
  if (kind === 'audit_event') return c.kindAudit
  return kind
}

function goKnowledgeQuality() {
  void router.push('/platform/knowledge-quality')
}

const adminScopeTenantId = computed(
  () => Number(authStore.preferredAdminTenantId || authStore.effectiveTenantId || authStore.currentTenantId) || 0,
)
const adminScopeConfig = computed(() =>
  adminScopeTenantId.value && adminScopeTenantId.value !== Number(authStore.effectiveTenantId)
    ? { headers: { 'X-Tenant-ID': String(adminScopeTenantId.value) } }
    : undefined,
)

async function loadOutcomesAndBlindSpots() {
  const tenantId = adminScopeTenantId.value
  if (!tenantId) return
  outcomesLoading.value = true
  blindSpotsLoading.value = true
  try {
    const [oRes, bRes] = await Promise.all([
      getOpsOutcomes(tenantId, { days: props.days, departmentTenantId: props.departmentTenantId }, adminScopeConfig.value),
      getOpsBlindSpots(tenantId, { days: props.days, departmentTenantId: props.departmentTenantId }, adminScopeConfig.value),
    ])
    outcomes.value = oRes.data
    blindSpots.value = bRes.data
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('operations.loadFailed'))
  } finally {
    outcomesLoading.value = false
    blindSpotsLoading.value = false
  }
}

async function loadTraces() {
  const tenantId = adminScopeTenantId.value
  if (!tenantId) return
  tracesLoading.value = true
  try {
    const minMs = Number.parseInt(traceMinDuration.value, 10)
    const res = await getOpsTraces(tenantId, {
      days: props.days,
      departmentTenantId: props.departmentTenantId,
      outcome: traceOutcome.value || undefined,
      minDurationMs: Number.isFinite(minMs) && minMs > 0 ? minMs : undefined,
      hasFailover: traceFailoverOnly.value,
      sessionId: traceSessionFilter.value.trim() || undefined,
      requestId: traceRequestFilter.value.trim() || undefined,
      limit: 50,
    }, adminScopeConfig.value)
    traces.value = res.data || []
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('operations.loadFailed'))
  } finally {
    tracesLoading.value = false
  }
}

async function openTimeline(row: OpsTraceListItem) {
  const tenantId = adminScopeTenantId.value
  if (!tenantId) return
  timelineVisible.value = true
  timelineLoading.value = true
  timeline.value = null
  try {
    // Scope strictly by request_id when present so multi-turn conversations show only this turn's events.
    const queryParams = row.request_id
      ? { requestId: row.request_id }
      : { sessionId: row.session_id, workflowRunId: row.workflow_run_id }
    const res = await getOpsTraceTimeline(tenantId, queryParams, adminScopeConfig.value)
    timeline.value = res.data
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('operations.loadFailed'))
  } finally {
    timelineLoading.value = false
  }
}

async function reload() {
  await Promise.all([loadOutcomesAndBlindSpots(), loadTraces()])
}

defineExpose({ reload })

watch(() => [props.days, props.departmentTenantId], () => {
  void reload()
})

onMounted(() => {
  void reload()
})
</script>

<style scoped>
.agentops-wrap {
  display: flex;
  flex-direction: column;
  gap: 24px;
  margin-top: 24px;
}

.ops-block {
  padding-top: 20px;
  border-top: 1px solid var(--td-component-stroke);
}

.ops-block__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 14px;
}

.ops-block__title {
  margin: 0 0 4px;
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.ops-block__hint {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.ops-kpi-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(195px, 1fr));
  gap: 12px;
  margin-bottom: 14px;
}

.ops-kpi-grid--four {
  grid-template-columns: repeat(auto-fit, minmax(165px, 1fr));
}

.ops-kpi {
  padding: 12px 14px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.ops-kpi--highlight {
  background: var(--td-bg-color-secondarycontainer);
}

.ops-kpi__label {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.ops-kpi__value {
  font-size: var(--app-text-xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.ops-kpi__value--sm {
  font-size: var(--app-text-sm);
  word-break: break-word;
}

.ops-kpi__value--warn {
  color: var(--td-error-color);
}

.ops-kpi__sub {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.ops-subtable {
  margin-top: 14px;
}

.ops-subtable__title {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
  margin-bottom: 8px;
}

.ops-dual-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 14px;
}

.ops-subcard {
  padding: 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.ops-privacy-note {
  margin-top: 12px;
  padding: 8px 12px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.ops-trace-filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.ops-filter-select {
  width: 136px;
}

.ops-filter-input {
  width: 158px;
}

.ops-corr-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.ops-mono {
  font-family: var(--app-font-mono, monospace);
  font-size: var(--app-text-xs);
}

.ops-muted {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
}

.ops-failover-pill {
  display: inline-block;
  margin-left: 6px;
  padding: 1px 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-warning-color-light);
  color: var(--td-warning-color);
  font-size: var(--app-text-2xs);
}

.tl-drawer {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.tl-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.tl-item {
  padding: 10px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.tl-item__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}

.tl-item__left,
.tl-item__right {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.tl-item__title {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.tl-item__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  font-size: var(--app-text-xs);
}

.tl-item__err {
  color: var(--td-error-color);
}

.ops-empty-box {
  padding: 24px;
  text-align: center;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}
</style>
