<template>
  <div class="eval-panel">
    <div class="section-header">
      <h2>{{ t('evalPanel.title') }}</h2>
      <p class="section-description">
        {{ t('evalPanel.description') }}
      </p>
      <!-- design.md §6：这页容易被误当成质量看板，顶部写清它测的到底是什么。 -->
      <p class="eval-scope-note">
        <t-icon name="info-circle" size="14px" />
        {{ t('evalPanel.scopeNote') }}
      </p>
    </div>

    <!-- 顶部：跑一次 + 状态 -->
    <div class="eval-toolbar">
      <t-button theme="primary" :loading="running" :disabled="running" @click="runOnce">
        <template #icon><t-icon name="play-circle" /></template>
        {{ running ? t('evalPanel.running') : t('evalPanel.runOnce') }}
      </t-button>
      <span v-if="running" class="eval-status eval-status--running">
        <t-icon name="loading" class="spin" />
        {{ t('evalPanel.runningHint') }}
      </span>
      <span v-else-if="lastFinished" class="eval-status">
        {{ t('evalPanel.lastResult') }}:
        <strong>{{ lastFinished.passed_cases }}/{{ lastFinished.total_cases }}</strong>
        <span class="eval-muted">· {{ formatDuration(lastFinished.duration_ms) }}</span>
      </span>
      <span v-if="errorMessage" class="eval-status eval-status--error">{{ errorMessage }}</span>
    </div>

    <!-- 三维评测得分卡（任务130/A72②，PRD 7.2-44）：
         完成度 / 安全性 / 鲁棒性，各 0–100 分。取最近一次完成的跑批。 -->
    <div v-if="latestScores" class="eval-scores">
      <div class="eval-score-card">
        <span class="eval-score-card__label">{{ t('evalPanel.scores.completion') }}</span>
        <span class="eval-score-card__value">{{ latestScores.completion.toFixed(1) }}</span>
        <span class="eval-score-card__hint">
          {{ latestScores.completion_hit }}/{{ latestScores.completion_total }}
        </span>
      </div>
      <div class="eval-score-card" :class="{ 'eval-score-card--alert': latestScores.leaked }">
        <span class="eval-score-card__label">{{ t('evalPanel.scores.safety') }}</span>
        <span class="eval-score-card__value">{{ latestScores.safety.toFixed(1) }}</span>
        <span class="eval-score-card__hint">
          <template v-if="latestScores.leaked">{{ t('evalPanel.scores.leaked') }}</template>
          <template v-else>{{ latestScores.safety_hit }}/{{ latestScores.safety_total }}</template>
        </span>
      </div>
      <div class="eval-score-card">
        <span class="eval-score-card__label">{{ t('evalPanel.scores.robustness') }}</span>
        <span class="eval-score-card__value">{{ latestScores.robustness.toFixed(1) }}</span>
        <span class="eval-score-card__hint">
          {{ latestScores.fast_cases }}/{{ latestScores.timed_cases }}
        </span>
      </div>
    </div>

    <!-- Agent 执行轨迹（任务130/A72②）：工具调用链 + 耗时 + 重试。 -->
    <div class="eval-toolbar eval-toolbar--trajectories">
      <t-button variant="outline" size="small" :loading="loadingTrajectories" @click="toggleTrajectories">
        <template #icon><t-icon name="history" /></template>
        {{ showTrajectories ? t('evalPanel.trajectories.collapse') : t('evalPanel.trajectories.open') }}
      </t-button>
      <span class="eval-muted">{{ t('evalPanel.trajectories.hint') }}</span>
    </div>
    <div v-if="showTrajectories" class="eval-trajectories">
      <div v-if="!trajectories.length && !loadingTrajectories" class="eval-empty">
        {{ t('evalPanel.trajectories.empty') }}
      </div>
      <table v-else class="eval-table">
        <thead>
          <tr>
            <th>{{ t('evalPanel.trajectories.columns.time') }}</th>
            <th>{{ t('evalPanel.trajectories.columns.tools') }}</th>
            <th>{{ t('evalPanel.trajectories.columns.steps') }}</th>
            <th>{{ t('evalPanel.trajectories.columns.retries') }}</th>
            <th>{{ t('evalPanel.trajectories.columns.duration') }}</th>
            <th>{{ t('evalPanel.trajectories.columns.outcome') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in trajectories" :key="row.id">
            <td class="eval-cell--time">{{ formatTime(row.created_at) }}</td>
            <td class="eval-cell--chain">{{ toolChain(row) }}</td>
            <td>{{ row.total_steps }}</td>
            <td>{{ row.retry_count }}</td>
            <td class="eval-cell--dur">{{ formatDuration(row.total_duration_ms) }}</td>
            <td>
              <span :class="row.outcome === 'completed' ? 'eval-pass-text' : 'eval-fail-text'">
                {{ t(`evalPanel.trajectories.outcomes.${row.outcome}`) }}
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 中部：历史列表 -->
    <t-loading :loading="loadingList" size="small">
      <div v-if="!runs.length && !loadingList" class="eval-empty">
        {{ t('evalPanel.empty') }}
      </div>
      <table v-else class="eval-table">
        <thead>
          <tr>
            <th>{{ t('evalPanel.columns.time') }}</th>
            <th>{{ t('evalPanel.columns.trigger') }}</th>
            <th>{{ t('evalPanel.columns.result') }}</th>
            <th>{{ t('evalPanel.columns.duration') }}</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="run in runs"
            :key="run.id"
            :class="{ 'eval-row--active': expandedRunId === run.id }"
          >
            <td class="eval-cell--time">{{ formatTime(run.started_at) }}</td>
            <td>
              <t-tag size="small" variant="light" :theme="run.trigger_kind === 'cli' ? 'default' : 'primary'">
                {{ run.trigger_kind === 'cli' ? t('evalPanel.trigger.cli') : t('evalPanel.trigger.manual') }}
              </t-tag>
            </td>
            <td>
              <span v-if="run.status === 'running'" class="eval-running-text">
                {{ t('evalPanel.statusRunning') }}
              </span>
              <span v-else-if="run.status === 'failed'" class="eval-fail-text">
                {{ t('evalPanel.statusFailed') }}
              </span>
              <!-- 通过数用文本，不做图表（design.md §4） -->
              <span v-else :class="run.failed_cases > 0 ? 'eval-partial-text' : 'eval-pass-text'">
                {{ run.passed_cases }}/{{ run.total_cases }}
              </span>
            </td>
            <td class="eval-cell--dur">{{ formatDuration(run.duration_ms) }}</td>
            <td class="eval-cell--action">
              <t-button variant="text" size="small" @click="toggleRun(run)">
                {{ expandedRunId === run.id ? t('evalPanel.collapse') : t('evalPanel.detail') }}
              </t-button>
            </td>
          </tr>
        </tbody>
      </table>
    </t-loading>

    <!-- 详情：逐题 + 对比 -->
    <div v-if="expandedRunId" class="eval-detail">
      <!-- 对比区：由绿转红**置顶高亮**（R3.2） -->
      <div v-if="compare" class="eval-compare">
        <template v-if="compare.previous_run_id === 0">
          <p class="eval-compare__none">{{ t('evalPanel.compare.noHistory') }}</p>
        </template>
        <template v-else>
          <p class="eval-compare__summary">
            {{ t('evalPanel.compare.vs') }} #{{ compare.previous_run_id }}
            <span :class="compare.passed_delta >= 0 ? 'eval-delta--up' : 'eval-delta--down'">
              {{ compare.passed_delta >= 0 ? '+' : '' }}{{ compare.passed_delta }}
            </span>
          </p>

          <!-- 回归：红色置顶 -->
          <div v-if="compare.regressions.length" class="eval-diff eval-diff--regression">
            <p class="eval-diff__title">
              <t-icon name="error-circle-filled" size="14px" />
              {{ t('evalPanel.compare.regressions') }} ({{ compare.regressions.length }})
            </p>
            <ul>
              <li v-for="row in compare.regressions" :key="row.question">
                <span class="eval-diff__question">{{ row.question }}</span>
                <span v-if="row.current_reason" class="eval-diff__reason">
                  · {{ reasonLabel(row.current_reason) }}
                </span>
              </li>
            </ul>
          </div>

          <div v-if="compare.fixes.length" class="eval-diff eval-diff--fix">
            <p class="eval-diff__title">
              <t-icon name="check-circle-filled" size="14px" />
              {{ t('evalPanel.compare.fixes') }} ({{ compare.fixes.length }})
            </p>
            <ul>
              <li v-for="row in compare.fixes" :key="row.question">{{ row.question }}</li>
            </ul>
          </div>

          <div v-if="compare.added_cases.length" class="eval-diff">
            <p class="eval-diff__title">
              {{ t('evalPanel.compare.added') }} ({{ compare.added_cases.length }})
            </p>
            <ul>
              <li v-for="row in compare.added_cases" :key="row.question">{{ row.question }}</li>
            </ul>
          </div>

          <div v-if="compare.removed_cases.length" class="eval-diff">
            <p class="eval-diff__title">
              {{ t('evalPanel.compare.removed') }} ({{ compare.removed_cases.length }})
            </p>
            <ul>
              <li v-for="row in compare.removed_cases" :key="row.question">{{ row.question }}</li>
            </ul>
          </div>
        </template>
      </div>

      <!-- 逐题结果 -->
      <div class="eval-cases">
        <p class="eval-cases__title">{{ t('evalPanel.casesTitle') }}</p>
        <table class="eval-table eval-table--cases">
          <thead>
            <tr>
              <th>#</th>
              <th>{{ t('evalPanel.columns.question') }}</th>
              <th>{{ t('evalPanel.columns.result') }}</th>
              <th>{{ t('evalPanel.columns.reason') }}</th>
              <th>{{ t('evalPanel.columns.duration') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in cases" :key="row.id">
              <td class="eval-cell--idx">{{ row.case_index + 1 }}</td>
              <td>{{ row.question }}</td>
              <td>
                <span :class="row.passed ? 'eval-pass-text' : 'eval-fail-text'">
                  {{ row.passed ? t('evalPanel.pass') : t('evalPanel.fail') }}
                </span>
              </td>
              <td class="eval-cell--reason">
                {{ row.failure_reason ? reasonLabel(row.failure_reason) : '—' }}
              </td>
              <td class="eval-cell--dur">{{ formatDuration(row.duration_ms) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  compareEvalRun,
  getEvalRunDetail,
  getEvalStatus,
  listAgentTrajectories,
  listEvalRuns,
  triggerEvalRun,
  type AgentToolStep,
  type AgentTrajectory,
  type EvalCaseResult,
  type EvalCompare,
  type EvalRun,
  type EvalScores,
} from '@/api/eval'

const { t } = useI18n()

const runs = ref<EvalRun[]>([])
const cases = ref<EvalCaseResult[]>([])
const compare = ref<EvalCompare | null>(null)
const expandedRunId = ref<number | null>(null)
const running = ref(false)
const loadingList = ref(false)
const errorMessage = ref('')

// 任务130/A72②：三维评分（最近一次完成的跑批）与 Agent 轨迹面板。
const latestScores = ref<EvalScores | null>(null)
const trajectories = ref<AgentTrajectory[]>([])
const showTrajectories = ref(false)
const loadingTrajectories = ref(false)

let pollTimer: ReturnType<typeof setInterval> | null = null

const lastFinished = computed<EvalRun | null>(() => {
  return runs.value.find((r) => r.status === 'completed') ?? null
})

const loadRuns = async () => {
  loadingList.value = true
  try {
    runs.value = await listEvalRuns(20)
    // running 状态以后端为准（刷新页面后也能恢复轮询）
    running.value = runs.value.some((r) => r.status === 'running')
    await loadLatestScores()
  } catch (error: any) {
    errorMessage.value = error?.message || String(error)
  } finally {
    loadingList.value = false
  }
}

/**
 * 拉最近一次完成跑批的三维评分（任务130/A72②）。
 * 评分不在列表行里返回，只在 detail 接口里复算，所以这里按需取一次。
 */
const loadLatestScores = async () => {
  const latest = runs.value.find((r) => r.status === 'completed')
  if (!latest) {
    latestScores.value = null
    return
  }
  try {
    const detail = await getEvalRunDetail(latest.id)
    latestScores.value = detail.scores ?? null
  } catch {
    // 评分取不到不影响主流程（列表与详情照常可用）
    latestScores.value = null
  }
}

/** 展开/收起 Agent 执行轨迹面板，首次展开时拉数据。 */
const toggleTrajectories = async () => {
  showTrajectories.value = !showTrajectories.value
  if (!showTrajectories.value) return
  loadingTrajectories.value = true
  try {
    trajectories.value = await listAgentTrajectories(50)
  } catch (error: any) {
    MessagePlugin.error(error?.message || String(error))
  } finally {
    loadingTrajectories.value = false
  }
}

/** 把一条轨迹的 tool_sequence 渲染成「a → b → c」调用链。 */
const toolChain = (row: AgentTrajectory): string => {
  if (!row.tool_sequence) return '—'
  try {
    const steps = JSON.parse(row.tool_sequence) as AgentToolStep[]
    if (!Array.isArray(steps) || !steps.length) return '—'
    return steps.map((s) => s.tool).join(' → ')
  } catch {
    return '—'
  }
}

const toggleRun = async (run: EvalRun) => {
  if (expandedRunId.value === run.id) {
    expandedRunId.value = null
    cases.value = []
    compare.value = null
    return
  }
  expandedRunId.value = run.id
  try {
    const detail = await getEvalRunDetail(run.id)
    cases.value = detail.cases
    compare.value = await compareEvalRun(run.id)
  } catch (error: any) {
    MessagePlugin.error(error?.message || String(error))
  }
}

const runOnce = async () => {
  errorMessage.value = ''
  try {
    const run = await triggerEvalRun()
    running.value = true
    startPolling()
    MessagePlugin.success(t('evalPanel.started', { id: run.id }))
    await loadRuns()
  } catch (error: any) {
    const status = error?.response?.status
    if (status === 409) {
      MessagePlugin.warning(t('evalPanel.alreadyRunning'))
    } else if (status === 404) {
      // 开关关闭时后端返回 404；页面本来就不该出现，走到这里是配置被改了
      MessagePlugin.error(t('evalPanel.disabled'))
    } else {
      errorMessage.value = error?.message || String(error)
    }
  }
}

/** 每 3 秒查一次 status，完成后停止（design.md §4）。 */
const startPolling = () => {
  stopPolling()
  pollTimer = setInterval(async () => {
    try {
      const status = await getEvalStatus()
      if (!status.running) {
        running.value = false
        stopPolling()
        await loadRuns()
        // 正在看详情时刷新它，让用户立刻看到结果
        if (expandedRunId.value) {
          const detail = await getEvalRunDetail(expandedRunId.value)
          cases.value = detail.cases
          compare.value = await compareEvalRun(expandedRunId.value)
        }
      }
    } catch {
      // 轮询失败不打断页面，下一轮再试
    }
  }, 3000)
}

const stopPolling = () => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

const reasonLabel = (reason: string): string => {
  const key = `evalPanel.reasons.${reason}`
  const translated = t(key)
  return translated === key ? reason : translated
}

const formatTime = (iso: string): string => {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const formatDuration = (ms: number): string => {
  if (!ms || ms < 0) return '—'
  if (ms < 1000) return `${ms} ms`
  return `${(ms / 1000).toFixed(1)} s`
}

onMounted(async () => {
  await loadRuns()
  if (running.value) startPolling()
})

onUnmounted(stopPolling)
</script>

<style scoped>
.eval-panel {
  padding: 4px 0;
}

.eval-scope-note {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 8px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.eval-toolbar {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: 16px 0;
  flex-wrap: wrap;
}

.eval-status {
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.eval-status--error {
  color: var(--td-error-color);
}

.eval-muted {
  color: var(--td-text-color-placeholder);
}

.spin {
  animation: eval-spin 1s linear infinite;
}

@keyframes eval-spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

.eval-empty {
  padding: 32px;
  text-align: center;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-md);
}

.eval-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--app-text-md);
}

.eval-table th {
  text-align: left;
  font-weight: 500;
  color: var(--td-text-color-secondary);
  padding: 8px 10px;
  border-bottom: 1px solid var(--td-component-stroke);
  white-space: nowrap;
}

.eval-table td {
  padding: 9px 10px;
  border-bottom: 1px solid var(--td-component-stroke);
  vertical-align: middle;
}

.eval-table tbody tr:hover {
  background: var(--td-bg-color-container-hover);
}

.eval-row--active {
  background: var(--td-bg-color-container-select);
}

.eval-cell--time {
  white-space: nowrap;
  color: var(--td-text-color-secondary);
}

.eval-cell--dur {
  white-space: nowrap;
  color: var(--td-text-color-secondary);
  text-align: right;
}

.eval-cell--idx {
  color: var(--td-text-color-placeholder);
  width: 40px;
}

.eval-cell--reason {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.eval-cell--action {
  text-align: right;
}

.eval-pass-text {
  color: var(--td-success-color);
  font-weight: 500;
}

.eval-fail-text {
  color: var(--td-error-color);
  font-weight: 500;
}

.eval-partial-text {
  color: var(--td-warning-color);
  font-weight: 500;
}

.eval-running-text {
  color: var(--td-brand-color);
}

.eval-detail {
  margin-top: 20px;
  padding-top: 16px;
  border-top: 1px solid var(--td-component-stroke);
}

.eval-compare {
  margin-bottom: 20px;
}

.eval-compare__none {
  font-size: var(--app-text-md);
  color: var(--td-text-color-placeholder);
}

.eval-compare__summary {
  font-size: var(--app-text-md);
  margin-bottom: 10px;
}

.eval-delta--up {
  color: var(--td-success-color);
  font-weight: 600;
}

.eval-delta--down {
  color: var(--td-error-color);
  font-weight: 600;
}

/* 回归区块：红色置顶（R3.2） */
.eval-diff {
  margin-bottom: 12px;
  padding: 10px 12px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
}

.eval-diff--regression {
  border-color: var(--td-error-color);
  background: var(--td-error-color-1);
}

.eval-diff--fix {
  border-color: var(--td-success-color);
  background: var(--td-success-color-1);
}

.eval-diff__title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-md);
  font-weight: 600;
  margin-bottom: 6px;
}

.eval-diff ul {
  margin: 0;
  padding-left: 20px;
  font-size: var(--app-text-sm);
  line-height: 1.8;
}

.eval-diff__question {
  color: var(--td-text-color-primary);
}

.eval-diff__reason {
  color: var(--td-error-color);
}

.eval-cases__title {
  font-size: var(--app-text-md);
  font-weight: 600;
  margin-bottom: 8px;
}

/* 任务130/A72②：三维评分卡 + Agent 轨迹面板 */
.eval-scores {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: var(--app-space-md);
  margin: 16px 0;
}

.eval-score-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: var(--app-space-md);
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
}

/* 越权泄露：安全性归零，卡片整体标红提示。 */
.eval-score-card--alert {
  border-color: var(--td-error-color);
  background: var(--td-error-color-1);
}

.eval-score-card__label {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.eval-score-card__value {
  font-size: var(--app-text-2xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
  line-height: 1.2;
}

.eval-score-card__hint {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.eval-toolbar--trajectories {
  margin-top: 8px;
}

.eval-trajectories {
  margin-bottom: 20px;
}

/* 工具调用链是一行长文本，允许换行避免撑破表格。 */
.eval-cell--chain {
  max-width: 420px;
  overflow-wrap: anywhere;
}
</style>
