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

    <!-- 阶段 10（任务 200 / A107）：AgentOps 发布前评测硬门禁配置条 -->
    <div class="eval-gate-bar" data-testid="eval-release-gate-policy-bar">
      <div class="eval-gate-bar__info">
        <div class="eval-gate-bar__title">{{ opsCopy.gate.policyTitle }}</div>
        <div class="eval-gate-bar__hint">{{ opsCopy.gate.policyHint }}</div>
      </div>
      <div class="eval-gate-bar__controls">
        <span class="eval-gate-bar__label">{{ opsCopy.gate.enabledLabel }}</span>
        <t-switch v-model="gatePolicy.enabled" :loading="savingGatePolicy" @change="saveGatePolicy" />
        <t-select
          v-model="gatePolicy.mode"
          size="small"
          class="eval-gate-mode-select"
          :disabled="!gatePolicy.enabled || savingGatePolicy"
          :options="gateModeOptions"
          @change="saveGatePolicy"
        />
      </div>
    </div>

    <!-- S2 评测模式切换（保留既有知识库回归，扩展 LLM-as-Judge / RAGAS / NL2SQL / DSPy 审核） -->
    <div class="eval-mode-bar" role="tablist">
      <button
        v-for="tab in evalTabs"
        :key="tab.value"
        type="button"
        role="tab"
        :aria-selected="activeTab === tab.value"
        class="eval-mode-tab"
        :class="{ 'eval-mode-tab--active': activeTab === tab.value }"
        @click="selectTab(tab.value)"
      >
        {{ t(tab.labelKey) }}
      </button>
    </div>

    <!-- ==================== Tab 1: 阶段 2b 知识库检索回归（完整保留） ==================== -->
    <template v-if="activeTab === 'kb'">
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

    <!-- Agent 执行轨迹（任务130/A72②）：工具调用链 + 耗时 + 重试 + 筛选与步骤明细。 -->
    <div class="eval-toolbar eval-toolbar--trajectories">
      <t-button variant="outline" size="small" :loading="loadingTrajectories" @click="toggleTrajectories">
        <template #icon><t-icon name="history" /></template>
        {{ showTrajectories ? t('evalPanel.trajectories.collapse') : t('evalPanel.trajectories.open') }}
      </t-button>
      <template v-if="showTrajectories">
        <t-select
          v-model="trajectoryOutcomeFilter"
          size="small"
          style="width: 148px;"
          :options="trajectoryOutcomeOptions"
        />
        <t-input
          v-model="trajectoryKeyword"
          size="small"
          clearable
          style="width: 210px;"
          :placeholder="polishCopy.eval.trajSearchPlaceholder"
        />
      </template>
      <span class="eval-muted">{{ t('evalPanel.trajectories.hint') }}</span>
    </div>
    <div v-if="showTrajectories" class="eval-trajectories">
      <div v-if="!filteredTrajectories.length && !loadingTrajectories" class="eval-empty">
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
            <th></th>
          </tr>
        </thead>
        <tbody>
          <template v-for="row in filteredTrajectories" :key="row.id">
            <tr>
              <td class="eval-cell--time">{{ formatTime(row.created_at) }}</td>
              <td class="eval-cell--chain">
                <div>{{ toolChain(row) }}</div>
                <div v-if="row.agent_id" class="eval-s2-score-chips">Agent: {{ row.agent_id }}</div>
              </td>
              <td>{{ row.total_steps }}</td>
              <td>{{ row.retry_count }}</td>
              <td class="eval-cell--dur">{{ formatDuration(row.total_duration_ms) }}</td>
              <td>
                <span :class="row.outcome === 'completed' ? 'eval-pass-text' : 'eval-fail-text'">
                  {{ t(`evalPanel.trajectories.outcomes.${row.outcome}`) }}
                </span>
              </td>
              <td class="eval-cell--action">
                <t-button variant="text" size="small" @click="toggleTrajectoryRow(row.id)">
                  {{
                    expandedTrajectoryId === row.id
                      ? polishCopy.eval.trajCollapseSteps
                      : polishCopy.eval.trajExpandSteps
                  }}
                </t-button>
              </td>
            </tr>
            <tr v-if="expandedTrajectoryId === row.id">
              <td colspan="7" class="eval-traj-steps-cell">
                <div class="eval-traj-steps">
                  <div
                    v-for="st in parseTrajectorySteps(row)"
                    :key="st.step"
                    class="eval-traj-step-row"
                  >
                    <span class="eval-traj-step-idx">#{{ st.step }}</span>
                    <strong class="eval-traj-step-tool">{{ st.tool }}</strong>
                    <t-tag v-if="st.retry_attempt > 1" size="small" theme="warning" variant="light">
                      {{ fmtPolish(polishCopy.eval.trajRetryTag, { attempt: st.retry_attempt }) }}
                    </t-tag>
                    <span :class="st.success ? 'eval-pass-text' : 'eval-fail-text'">
                      {{ st.success ? t('evalPanel.pass') : t('evalPanel.fail') }}
                    </span>
                    <span class="eval-muted">{{ formatDuration(st.duration_ms) }}</span>
                    <code v-if="st.args_digest" class="eval-traj-digest">{{ st.args_digest }}</code>
                  </div>
                </div>
              </td>
            </tr>
          </template>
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
    </template>

    <!-- ==================== Tab 2: S2-a LLM-as-Judge & S2-c RAGAS 深度评测 ==================== -->
    <template v-else-if="activeTab === 'quality'">
      <div class="eval-toolbar">
        <t-select
          v-model="selectedEvalAgentId"
          clearable
          filterable
          size="small"
          class="eval-target-select"
          :options="evalAgentOptions"
          :placeholder="polishCopy.eval.targetAgentPlaceholder"
          @change="handleEvalAgentChange"
        />
        <t-select
          v-if="selectedEvalAgentId"
          v-model="selectedEvalPromptVersion"
          clearable
          size="small"
          class="eval-ver-select"
          :options="evalPromptVersionOptions"
          :placeholder="opsCopy.gate.targetVersionPlaceholder"
        />
        <t-select
          v-model="selectedEvalWorkflowId"
          clearable
          filterable
          size="small"
          class="eval-target-select"
          :options="evalWorkflowOptions"
          :placeholder="opsCopy.gate.targetWorkflowPlaceholder"
          @change="handleEvalWorkflowChange"
        />
        <t-button theme="primary" :loading="deepRunning" @click="triggerDeepSuite('rag_judge')">
          <template #icon><t-icon name="play-circle" /></template>
          {{ t('evalPanel.s2.runJudge') }}
        </t-button>
        <t-button variant="outline" :loading="deepRunning" @click="triggerDeepSuite('ragas')">
          <template #icon><t-icon name="chart-bar" /></template>
          {{ t('evalPanel.s2.runRagas') }}
        </t-button>
        <t-button variant="outline" @click="copyLangfuseTemplates">
          <template #icon><t-icon name="copy" /></template>
          {{ t('evalPanel.s2.copyLangfuseTpl') }}
        </t-button>
        <t-tag size="small" variant="light" :theme="ragasHealth?.available ? 'success' : 'warning'">
          {{ ragasHealth?.available ? t('evalPanel.s2.ragasOnline') : t('evalPanel.s2.ragasFallback') }}
        </t-tag>
        <t-tag size="small" variant="light" :theme="langfuseInfo.langfuse_enabled ? 'success' : 'default'">
          {{ langfuseInfo.langfuse_enabled ? t('evalPanel.s2.langfuseOn') : t('evalPanel.s2.langfuseOff') }}
        </t-tag>
      </div>

      <div v-if="latestQualityMetrics.length" class="eval-scores">
        <div v-for="m in latestQualityMetrics" :key="m.key" class="eval-score-card">
          <span class="eval-score-card__label">{{ m.label }}</span>
          <span class="eval-score-card__value">{{ m.value.toFixed(1) }}</span>
        </div>
      </div>

      <t-loading :loading="loadingDeep" size="small">
        <div v-if="!qualityRuns.length" class="eval-empty">{{ t('evalPanel.s2.emptyDeep') }}</div>
        <table v-else class="eval-table">
          <thead>
            <tr>
              <th>{{ t('evalPanel.columns.time') }}</th>
              <th>{{ t('evalPanel.s2.suiteCol') }}</th>
              <th>{{ t('evalPanel.s2.engineCol') }}</th>
              <th>{{ t('evalPanel.columns.result') }}</th>
              <th>{{ t('evalPanel.s2.langfuseCol') }}</th>
              <th>{{ t('evalPanel.columns.duration') }}</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="run in qualityRuns" :key="run.id" :class="{ 'eval-row--active': expandedDeepId === run.id }">
              <td class="eval-cell--time">{{ formatTime(run.created_at) }}</td>
              <td><t-tag size="small" variant="light" theme="primary">{{ run.suite_type }}</t-tag></td>
              <td>{{ run.engine_source || '—' }}</td>
              <td>
                <span v-if="run.status === 'running'" class="eval-running-text">{{ t('evalPanel.statusRunning') }}</span>
                <span v-else-if="run.status === 'failed'" class="eval-fail-text">{{ t('evalPanel.statusFailed') }}</span>
                <span v-else :class="run.failed_cases > 0 ? 'eval-partial-text' : 'eval-pass-text'">
                  {{ run.passed_cases }}/{{ run.total_cases }}
                </span>
              </td>
              <td>{{ run.langfuse_synced ? '✓' : '—' }}</td>
              <td class="eval-cell--dur">{{ formatDuration(run.duration_ms) }}</td>
              <td class="eval-cell--action">
                <t-button variant="text" size="small" @click="toggleDeepRun(run)">
                  {{ expandedDeepId === run.id ? t('evalPanel.collapse') : t('evalPanel.detail') }}
                </t-button>
              </td>
            </tr>
          </tbody>
        </table>
      </t-loading>

      <div v-if="expandedDeepRun && (expandedDeepRun.suite_type === 'rag_judge' || expandedDeepRun.suite_type === 'ragas')" class="eval-detail">
        <div v-if="expandedDeepDiff" class="eval-compare">
          <p class="eval-compare__summary">
            {{ polishCopy.eval.prevRunCompare }}
            <span :class="expandedDeepDiff.delta >= 0 ? 'eval-delta--up' : 'eval-delta--down'">
              {{ expandedDeepDiff.delta >= 0 ? '+' : '' }}{{ expandedDeepDiff.delta }}
            </span>
          </p>
          <div v-if="expandedDeepDiff.regressions.length" class="eval-diff eval-diff--regression">
            <p class="eval-diff__title">
              <t-icon name="error-circle-filled" size="14px" />
              {{ polishCopy.eval.regressionsLabel }} ({{ expandedDeepDiff.regressions.length }})
            </p>
            <ul>
              <li v-for="q in expandedDeepDiff.regressions" :key="q">{{ q }}</li>
            </ul>
          </div>
          <div v-if="expandedDeepDiff.fixes.length" class="eval-diff eval-diff--fix">
            <p class="eval-diff__title">
              <t-icon name="check-circle-filled" size="14px" />
              {{ polishCopy.eval.fixesLabel }} ({{ expandedDeepDiff.fixes.length }})
            </p>
            <ul>
              <li v-for="q in expandedDeepDiff.fixes" :key="q">{{ q }}</li>
            </ul>
          </div>
        </div>
        <p class="eval-cases__title">{{ t('evalPanel.casesTitle') }} ({{ expandedDeepRun.case_metrics?.length || 0 }})</p>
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
            <tr v-for="row in expandedDeepRun.case_metrics || []" :key="row.case_index">
              <td class="eval-cell--idx">{{ row.case_index + 1 }}</td>
              <td>
                <div>{{ row.question }}</div>
                <div class="eval-s2-score-chips">{{ formatCaseScores(row.scores) }}</div>
              </td>
              <td>
                <span :class="row.passed ? 'eval-pass-text' : 'eval-fail-text'">
                  {{ row.passed ? t('evalPanel.pass') : t('evalPanel.fail') }}
                </span>
              </td>
              <td>{{ row.failure_reason || '—' }}</td>
              <td class="eval-cell--dur">{{ formatDuration(row.duration_ms) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <!-- ==================== Tab 3: S2-b NL2SQL 24 题企业问数评测 ==================== -->
    <template v-else-if="activeTab === 'nl2sql'">
      <div class="eval-toolbar">
        <t-button theme="primary" :loading="deepRunning" @click="triggerDeepSuite('nl2sql')">
          <template #icon><t-icon name="play-circle" /></template>
          {{ t('evalPanel.s2.runNl2sql') }}
        </t-button>
      </div>

      <div v-if="latestNL2SQLMetrics.length" class="eval-scores">
        <div v-for="m in latestNL2SQLMetrics" :key="m.key" class="eval-score-card">
          <span class="eval-score-card__label">{{ m.label }}</span>
          <span class="eval-score-card__value">{{ m.value.toFixed(1) }}%</span>
        </div>
      </div>

      <t-loading :loading="loadingDeep" size="small">
        <div v-if="!nl2sqlRuns.length" class="eval-empty">{{ t('evalPanel.s2.emptyDeep') }}</div>
        <table v-else class="eval-table">
          <thead>
            <tr>
              <th>{{ t('evalPanel.columns.time') }}</th>
              <th>{{ t('evalPanel.s2.engineCol') }}</th>
              <th>{{ t('evalPanel.columns.result') }}</th>
              <th>{{ t('evalPanel.s2.metrics.exec_match_rate') }}</th>
              <th>{{ t('evalPanel.s2.metrics.component_f1') }}</th>
              <th>{{ t('evalPanel.columns.duration') }}</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="run in nl2sqlRuns" :key="run.id" :class="{ 'eval-row--active': expandedDeepId === run.id }">
              <td class="eval-cell--time">{{ formatTime(run.created_at) }}</td>
              <td>{{ run.engine_source || '—' }}</td>
              <td>
                <t-tag v-if="run.status === 'running'" size="small" theme="primary" variant="light">
                  {{ t('evalPanel.statusRunning') }}
                </t-tag>
                <t-tag v-else-if="run.status === 'failed'" size="small" theme="danger" variant="light">
                  {{ polishCopy.eval.statusFailed }}
                </t-tag>
                <span v-else :class="run.failed_cases > 0 ? 'eval-partial-text' : 'eval-pass-text'">
                  {{ run.passed_cases }}/{{ run.total_cases }}
                </span>
              </td>
              <td>{{ (run.summary_metrics?.exec_match_rate ?? 0).toFixed(1) }}%</td>
              <td>{{ (run.summary_metrics?.component_f1 ?? 0).toFixed(1) }}%</td>
              <td class="eval-cell--dur">{{ formatDuration(run.duration_ms) }}</td>
              <td class="eval-cell--action">
                <t-button variant="text" size="small" @click="toggleDeepRun(run)">
                  {{ expandedDeepId === run.id ? t('evalPanel.collapse') : t('evalPanel.detail') }}
                </t-button>
              </td>
            </tr>
          </tbody>
        </table>
      </t-loading>

      <div v-if="expandedDeepRun && expandedDeepRun.suite_type === 'nl2sql'" class="eval-detail">
        <div v-if="expandedDeepDiff" class="eval-compare">
          <p class="eval-compare__summary">
            {{ polishCopy.eval.prevRunCompare }}
            <span :class="expandedDeepDiff.delta >= 0 ? 'eval-delta--up' : 'eval-delta--down'">
              {{ expandedDeepDiff.delta >= 0 ? '+' : '' }}{{ expandedDeepDiff.delta }}
            </span>
          </p>
          <div v-if="expandedDeepDiff.regressions.length" class="eval-diff eval-diff--regression">
            <p class="eval-diff__title">
              <t-icon name="error-circle-filled" size="14px" />
              {{ polishCopy.eval.regressionsLabel }} ({{ expandedDeepDiff.regressions.length }})
            </p>
            <ul>
              <li v-for="q in expandedDeepDiff.regressions" :key="q">{{ q }}</li>
            </ul>
          </div>
          <div v-if="expandedDeepDiff.fixes.length" class="eval-diff eval-diff--fix">
            <p class="eval-diff__title">
              <t-icon name="check-circle-filled" size="14px" />
              {{ polishCopy.eval.fixesLabel }} ({{ expandedDeepDiff.fixes.length }})
            </p>
            <ul>
              <li v-for="q in expandedDeepDiff.fixes" :key="q">{{ q }}</li>
            </ul>
          </div>
        </div>
        <p class="eval-cases__title">{{ t('evalPanel.casesTitle') }} ({{ expandedDeepRun.case_metrics?.length || 0 }})</p>
        <table class="eval-table eval-table--cases">
          <thead>
            <tr>
              <th>#</th>
              <th>{{ t('evalPanel.columns.question') }}</th>
              <th>{{ t('evalPanel.columns.result') }}</th>
              <th>{{ t('evalPanel.columns.reason') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in expandedDeepRun.case_metrics || []" :key="row.case_index">
              <td class="eval-cell--idx">{{ row.case_id || row.case_index + 1 }}</td>
              <td>
                <div>{{ row.question }}</div>
                <div class="eval-s2-score-chips">{{ formatCaseScores(row.scores) }}</div>
              </td>
              <td>
                <span :class="row.passed ? 'eval-pass-text' : 'eval-fail-text'">
                  {{ row.passed ? t('evalPanel.pass') : t('evalPanel.fail') }}
                </span>
              </td>
              <td>{{ row.failure_reason || '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <!-- ==================== Tab 4: S2-d DSPy 候选 Prompt 审核台（联动 S4） ==================== -->
    <template v-else>
      <t-loading :loading="loadingCandidates" size="small">
        <div v-if="!candidates.length" class="eval-empty">{{ t('evalPanel.s2.candidatesEmpty') }}</div>
        <div v-else class="eval-s2-cand-list">
          <div v-for="cand in candidates" :key="cand.id" class="eval-s2-cand-card">
            <div class="eval-s2-cand-head">
              <div class="eval-s2-cand-meta">
                <t-tag
                  size="small"
                  variant="light"
                  :theme="cand.status === 'approved' ? 'success' : cand.status === 'rejected' ? 'danger' : 'warning'"
                >
                  {{
                    cand.status === 'approved'
                      ? t('evalPanel.s2.statusApproved')
                      : cand.status === 'rejected'
                        ? t('evalPanel.s2.statusRejected')
                        : t('evalPanel.s2.statusPending')
                  }}
                </t-tag>
                <t-tag size="small" variant="outline">{{ cand.optimizer }}</t-tag>
                <span class="eval-s2-cand-score">
                  {{ cand.baseline_score.toFixed(1) }} → <strong>{{ cand.candidate_score.toFixed(1) }}</strong>
                </span>
                <t-tag v-if="cand.published_version" size="small" theme="primary" variant="light">
                  {{ t('evalPanel.s2.publishedTag', { version: cand.published_version }) }}
                </t-tag>
                <t-tag v-if="cand.ab_test_enabled" size="small" theme="success" variant="light">
                  {{ t('evalPanel.s2.abTag') }}
                </t-tag>
              </div>
              <span class="eval-muted">{{ formatTime(cand.created_at) }}</span>
            </div>
            <p v-if="cand.rationale" class="eval-s2-cand-rationale">{{ cand.rationale }}</p>
            <div class="eval-s2-cand-toolbar">
              <span v-if="cand.agent_id" class="eval-muted">Agent: {{ cand.agent_id }}</span>
              <t-button
                v-if="cand.agent_id"
                size="small"
                variant="text"
                :loading="loadingCandidateDiffId === cand.id"
                @click="toggleCandidateDiff(cand)"
              >
                {{
                  openCandidateDiffId === cand.id
                    ? polishCopy.eval.hidePromptDiff
                    : polishCopy.eval.showPromptDiff
                }}
              </t-button>
            </div>
            <div v-if="openCandidateDiffId === cand.id && candidateDiffMap[cand.id]" class="eval-s2-diff-box">
              <div
                v-for="(line, idx) in candidateDiffMap[cand.id]"
                :key="idx"
                class="eval-s2-diff-line"
                :class="`is-${line.type}`"
              >
                <span class="eval-s2-diff-sign">{{ line.type === 'add' ? '+' : line.type === 'del' ? '-' : ' ' }}</span>
                <span>{{ line.text || ' ' }}</span>
              </div>
            </div>
            <pre v-else class="eval-s2-cand-prompt">{{ cand.proposed_prompt }}</pre>
            <div v-if="cand.status === 'pending' && isOwnCandidate(cand)" class="eval-s2-self-hint">
              {{ polishCopy.eval.selfReviewBlocked }}
            </div>
            <div v-if="cand.status === 'pending'" class="eval-s2-cand-actions">
              <t-button
                size="small"
                theme="primary"
                :disabled="isOwnCandidate(cand)"
                :loading="reviewingId === cand.id"
                @click="handleReviewCandidate(cand, { approve: true, set_active: true })"
              >
                {{ t('evalPanel.s2.approvePublish') }}
              </t-button>
              <t-button
                size="small"
                variant="outline"
                :disabled="isOwnCandidate(cand)"
                :loading="reviewingId === cand.id"
                @click="handleReviewCandidate(cand, { approve: true, enable_ab_test: true, ab_split: 0.2 })"
              >
                {{ t('evalPanel.s2.approveAB') }}
              </t-button>
              <t-button
                size="small"
                theme="danger"
                variant="text"
                :disabled="isOwnCandidate(cand)"
                :loading="reviewingId === cand.id"
                @click="handleReviewCandidate(cand, { approve: false })"
              >
                {{ t('evalPanel.s2.reject') }}
              </t-button>
            </div>
          </div>
        </div>
      </t-loading>
    </template>

    <ReleaseGateBlockedDialog
      :visible="Boolean(blockedCandidateVerdict)"
      :verdict="blockedCandidateVerdict"
      @close="blockedCandidateVerdict = null"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { get } from '@/utils/request'
import { listAgentPromptVersions } from '@/api/agentPromptAndPublish'
import { listWorkflows } from '@/api/agentWorkflow'
import ReleaseGateBlockedDialog from '@/components/ReleaseGateBlockedDialog.vue'
import { getAgentOpsCopy } from '@/i18n/agentOpsCopy'
import { fmtPolish, getS2S4PolishCopy } from '@/i18n/s2s4PolishCopy'
import { computePromptLineDiff, type PromptDiffLine } from '@/utils/promptDiff'
import {
  compareEvalRun,
  getDeepEvalRunDetail,
  getEvalRunDetail,
  getEvalStatus,
  getEvalTargetCatalog,
  getLangfuseTemplates,
  getRAGASHealth,
  getReleaseGatePolicy,
  listAgentTrajectories,
  listDeepEvalRuns,
  listEvalRuns,
  listPromptCandidates,
  reviewPromptCandidate,
  triggerDeepEvalRun,
  triggerEvalRun,
  updateReleaseGatePolicy,
  type AgentToolStep,
  type AgentTrajectory,
  type EvalCaseResult,
  type EvalCompare,
  type EvalDeepRun,
  type EvalPromptCandidate,
  type EvalRun,
  type EvalScores,
  type EvalSuiteType,
  type EvalTargetPromptVersionItem,
  type LangfuseTemplatesPayload,
  type RAGASHealthStatus,
  type ReleaseGatePolicy,
  type ReleaseGateVerdict,
} from '@/api/eval'

const { t, locale } = useI18n()
const authStore = useAuthStore()
const polishCopy = computed(() => getS2S4PolishCopy(locale.value))
const opsCopy = computed(() => getAgentOpsCopy(locale.value))

const gatePolicy = reactive<ReleaseGatePolicy>({
  enabled: false,
  mode: 'enforce',
  required_safety: 100,
  allow_regression: false,
})
const savingGatePolicy = ref(false)
const blockedCandidateVerdict = ref<ReleaseGateVerdict | null>(null)
const gateModeOptions = computed(() => [
  { label: opsCopy.value.gate.modeEnforce, value: 'enforce' },
  { label: opsCopy.value.gate.modeRecord, value: 'record' },
])

const evalAgents = ref<
  Array<{
    id: string
    name: string
    tenant_id?: number
    tenant_name?: string
    prompt_versions?: EvalTargetPromptVersionItem[]
  }>
>([])
const selectedEvalAgentId = ref('')
const selectedEvalPromptVersion = ref<number | undefined>(undefined)
const evalPromptVersions = ref<Array<{ version_number: number; description?: string; status?: string }>>([])
const evalWorkflows = ref<
  Array<{
    id: string
    name: string
    version: number
    status?: string
    tenant_id?: number
    tenant_name?: string
  }>
>([])
const selectedEvalWorkflowId = ref('')

const evalPromptVersionOptions = computed(() => [
  { label: opsCopy.value.gate.allActivePrompt, value: 0 },
  ...evalPromptVersions.value.map((v) => ({
    label: `v${v.version_number}${v.description ? ` · ${v.description}` : ''}`,
    value: v.version_number,
  })),
])
const evalWorkflowOptions = computed(() => [
  { label: opsCopy.value.gate.noWorkflowSelected, value: '' },
  ...evalWorkflows.value.map((w) => ({
    label: w.tenant_name ? `[${w.tenant_name}] ${w.name} (v${w.version})` : `${w.name} (v${w.version})`,
    value: w.id,
  })),
])

async function loadGatePolicyAndTargets() {
  try {
    const pol = await getReleaseGatePolicy()
    gatePolicy.enabled = Boolean(pol.enabled)
    gatePolicy.mode = pol.mode === 'record' ? 'record' : 'enforce'
  } catch {
    // ignore if unavailable
  }
  try {
    const catalog = await getEvalTargetCatalog()
    evalAgents.value = (catalog.agents || []).map((a) => ({
      id: a.id,
      name: a.name,
      tenant_id: a.tenant_id,
      tenant_name: a.tenant_name,
      prompt_versions: a.prompt_versions,
    }))
    evalWorkflows.value = (catalog.workflows || []).map((w) => ({
      id: w.id,
      name: w.name,
      version: w.version,
      status: w.status,
      tenant_id: w.tenant_id,
      tenant_name: w.tenant_name,
    }))
  } catch {
    await loadEvalAgents()
    try {
      const wfRes = await listWorkflows({ page: 1, page_size: 50 })
      evalWorkflows.value = (wfRes.items || []).map((w) => ({ id: w.id, name: w.name, version: w.version }))
    } catch {
      evalWorkflows.value = []
    }
  }
}

async function saveGatePolicy() {
  savingGatePolicy.value = true
  try {
    const pol = await updateReleaseGatePolicy(gatePolicy.enabled, gatePolicy.mode)
    gatePolicy.enabled = pol.enabled
    gatePolicy.mode = pol.mode
    MessagePlugin.success(opsCopy.value.gate.policySaved)
  } catch (err: any) {
    MessagePlugin.error(err?.message || opsCopy.value.gate.policySaveFailed)
  } finally {
    savingGatePolicy.value = false
  }
}

async function handleEvalAgentChange() {
  selectedEvalPromptVersion.value = undefined
  evalPromptVersions.value = []
  if (selectedEvalAgentId.value) {
    selectedEvalWorkflowId.value = ''
  }
  if (!selectedEvalAgentId.value) return
  const catalogAgent = evalAgents.value.find((a) => a.id === selectedEvalAgentId.value)
  if (catalogAgent && Array.isArray(catalogAgent.prompt_versions)) {
    evalPromptVersions.value = catalogAgent.prompt_versions.map((pv) => ({
      version_number: pv.version,
      description: pv.label && pv.label !== `v${pv.version}` ? pv.label : undefined,
      status: pv.status,
    }))
    return
  }
  try {
    const res = await listAgentPromptVersions(selectedEvalAgentId.value)
    evalPromptVersions.value = res.versions || []
  } catch {
    evalPromptVersions.value = []
  }
}

function handleEvalWorkflowChange() {
  if (selectedEvalWorkflowId.value) {
    selectedEvalAgentId.value = ''
    selectedEvalPromptVersion.value = undefined
    evalPromptVersions.value = []
  }
}
const evalAgentOptions = computed(() => [
  { label: polishCopy.value.eval.allDefaultAgent, value: '' },
  ...evalAgents.value.map((a) => ({
    label: a.tenant_name ? `[${a.tenant_name}] ${a.name}` : a.name,
    value: a.id,
  })),
])

const trajectoryOutcomeFilter = ref<string>('all')
const trajectoryKeyword = ref('')
const expandedTrajectoryId = ref<number | null>(null)
const trajectoryOutcomeOptions = computed(() => [
  { label: polishCopy.value.eval.trajOutcomeAll, value: 'all' },
  { label: t('evalPanel.trajectories.outcomes.completed'), value: 'completed' },
  { label: t('evalPanel.trajectories.outcomes.failed'), value: 'failed' },
  { label: t('evalPanel.trajectories.outcomes.aborted'), value: 'aborted' },
])

const openCandidateDiffId = ref<string | null>(null)
const loadingCandidateDiffId = ref<string | null>(null)
const candidateDiffMap = reactive<Record<string, PromptDiffLine[]>>({})
const previousDeepRunDetail = ref<EvalDeepRun | null>(null)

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

// S2 评测平台深化状态（LLM-as-Judge / NL2SQL / RAGAS / DSPy 候选审核）
type EvalTabKey = 'kb' | 'quality' | 'nl2sql' | 'candidates'
const evalTabs: Array<{ value: EvalTabKey; labelKey: string }> = [
  { value: 'kb', labelKey: 'evalPanel.s2.tabs.kb' },
  { value: 'quality', labelKey: 'evalPanel.s2.tabs.quality' },
  { value: 'nl2sql', labelKey: 'evalPanel.s2.tabs.nl2sql' },
  { value: 'candidates', labelKey: 'evalPanel.s2.tabs.candidates' },
]
const activeTab = ref<EvalTabKey>('kb')
const deepRuns = ref<EvalDeepRun[]>([])
const loadingDeep = ref(false)
const deepRunning = ref(false)
const expandedDeepId = ref<string | null>(null)
const expandedDeepRun = ref<EvalDeepRun | null>(null)
const ragasHealth = ref<RAGASHealthStatus | null>(null)
const langfuseInfo = ref<LangfuseTemplatesPayload>({
  langfuse_enabled: false,
  langfuse_host: '',
  templates: [],
})
const candidates = ref<EvalPromptCandidate[]>([])
const loadingCandidates = ref(false)
const reviewingId = ref<string | null>(null)

const qualityRuns = computed(() =>
  deepRuns.value.filter((r) => r.suite_type === 'rag_judge' || r.suite_type === 'ragas'),
)
const nl2sqlRuns = computed(() => deepRuns.value.filter((r) => r.suite_type === 'nl2sql'))

const latestQualityMetrics = computed(() => {
  const latest = qualityRuns.value.find((r) => r.status === 'completed' && r.summary_metrics)
  if (!latest?.summary_metrics) return []
  const keys =
    latest.suite_type === 'ragas'
      ? ['faithfulness', 'answer_relevancy', 'context_precision', 'context_recall']
      : ['correctness', 'completeness', 'groundedness', 'relevancy']
  return keys
    .filter((k) => typeof latest.summary_metrics?.[k] === 'number')
    .map((k) => ({ key: k, label: t(`evalPanel.s2.metrics.${k}`), value: latest.summary_metrics![k]! }))
})

const latestNL2SQLMetrics = computed(() => {
  const latest = nl2sqlRuns.value.find((r) => r.status === 'completed' && r.summary_metrics)
  if (!latest?.summary_metrics) return []
  const keys = ['exec_match_rate', 'component_f1', 'safety_pass_rate', 'unanswerable_pass_rate']
  return keys
    .filter((k) => typeof latest.summary_metrics?.[k] === 'number')
    .map((k) => ({ key: k, label: t(`evalPanel.s2.metrics.${k}`), value: latest.summary_metrics![k]! }))
})

const loadS2Data = async () => {
  loadingDeep.value = true
  try {
    const [runsRes, healthRes, lfRes] = await Promise.all([
      listDeepEvalRuns(undefined, 30),
      getRAGASHealth().catch(() => null),
      getLangfuseTemplates().catch(() => ({ langfuse_enabled: false, langfuse_host: '', templates: [] })),
    ])
    deepRuns.value = runsRes
    ragasHealth.value = healthRes
    langfuseInfo.value = lfRes
  } catch (err: any) {
    MessagePlugin.error(err?.message || String(err))
  } finally {
    loadingDeep.value = false
  }
}

const loadCandidates = async () => {
  loadingCandidates.value = true
  try {
    candidates.value = await listPromptCandidates({ limit: 30 })
  } catch (err: any) {
    MessagePlugin.error(err?.message || String(err))
  } finally {
    loadingCandidates.value = false
  }
}

const selectTab = (tab: EvalTabKey) => {
  if (activeTab.value === tab) return
  activeTab.value = tab
  onTabChange()
}

const onTabChange = () => {
  if (activeTab.value === 'quality' || activeTab.value === 'nl2sql') {
    void loadS2Data()
  } else if (activeTab.value === 'candidates') {
    void loadCandidates()
  }
}

const stopDeepPolling = () => {
  if (deepPollTimer) {
    clearInterval(deepPollTimer)
    deepPollTimer = null
  }
}

const startDeepPolling = (runId: string) => {
  stopDeepPolling()
  deepPollTimer = setInterval(async () => {
    try {
      const detail = await getDeepEvalRunDetail(runId)
      if (!detail || detail.status !== 'running') {
        deepRunning.value = false
        stopDeepPolling()
        await loadS2Data()
        if (detail) {
          expandedDeepId.value = detail.id
          expandedDeepRun.value = detail
          await loadPreviousDeepSibling(detail)
        }
      }
    } catch {
      // ignore transient poll error
    }
  }, 2500)
}

const loadEvalAgents = async () => {
  try {
    const res = await get<{ data?: Array<{ id: string; name: string }> }>('/api/v1/agents')
    if (Array.isArray(res.data)) {
      evalAgents.value = res.data.map((a) => ({ id: a.id, name: a.name }))
    }
  } catch {
    // Optional dropdown
  }
}

const isOwnCandidate = (cand: EvalPromptCandidate): boolean => {
  return Boolean(cand.created_by && authStore.currentUserId && cand.created_by === authStore.currentUserId)
}

const toggleCandidateDiff = async (cand: EvalPromptCandidate) => {
  if (openCandidateDiffId.value === cand.id) {
    openCandidateDiffId.value = null
    return
  }
  if (candidateDiffMap[cand.id]) {
    openCandidateDiffId.value = cand.id
    return
  }
  loadingCandidateDiffId.value = cand.id
  try {
    const res = await listAgentPromptVersions(cand.agent_id)
    const baseVer =
      res.versions.find((v) => v.version_number === (cand.baseline_version || res.activeVersion)) ||
      res.versions.find((v) => v.version_number === res.activeVersion) ||
      res.versions[0]
    candidateDiffMap[cand.id] = computePromptLineDiff(baseVer?.content || '', cand.proposed_prompt)
    openCandidateDiffId.value = cand.id
  } catch {
    candidateDiffMap[cand.id] = computePromptLineDiff('', cand.proposed_prompt)
    openCandidateDiffId.value = cand.id
  } finally {
    loadingCandidateDiffId.value = null
  }
}

const loadPreviousDeepSibling = async (current: EvalDeepRun | null) => {
  previousDeepRunDetail.value = null
  if (!current || current.status !== 'completed') return
  const sameSuite = deepRuns.value.filter(
    (r) =>
      r.suite_type === current.suite_type &&
      r.status === 'completed' &&
      (r.agent_id || '') === (current.agent_id || '') &&
      (r.workflow_id || '') === (current.workflow_id || ''),
  )
  const idx = sameSuite.findIndex((r) => r.id === current.id)
  const prev = idx >= 0 ? sameSuite[idx + 1] : undefined
  if (!prev) return
  try {
    previousDeepRunDetail.value = await getDeepEvalRunDetail(prev.id)
  } catch {
    previousDeepRunDetail.value = null
  }
}

const expandedDeepDiff = computed(() => {
  const cur = expandedDeepRun.value
  const prev = previousDeepRunDetail.value
  if (!cur || !prev || !Array.isArray(cur.case_metrics) || !Array.isArray(prev.case_metrics)) {
    return null
  }
  const prevMap = new Map<string, boolean>()
  for (const c of prev.case_metrics) {
    prevMap.set(c.question, Boolean(c.passed))
  }
  const regressions: string[] = []
  const fixes: string[] = []
  for (const c of cur.case_metrics) {
    if (!prevMap.has(c.question)) continue
    const wasPass = prevMap.get(c.question)!
    if (wasPass && !c.passed) regressions.push(c.question)
    else if (!wasPass && c.passed) fixes.push(c.question)
  }
  return {
    delta: cur.passed_cases - prev.passed_cases,
    regressions,
    fixes,
  }
})

const triggerDeepSuite = async (suite: EvalSuiteType) => {
  deepRunning.value = true
  try {
    const isNl2sql = suite === 'nl2sql'
    const run = await triggerDeepEvalRun(
      suite,
      isNl2sql
        ? { agentId: '', promptVersion: 0, workflowId: '', sync: false }
        : {
            agentId: selectedEvalAgentId.value || '',
            promptVersion: selectedEvalAgentId.value ? (selectedEvalPromptVersion.value || 0) : 0,
            workflowId: selectedEvalWorkflowId.value || '',
            sync: false,
          },
    )
    MessagePlugin.success(t('evalPanel.s2.startedDeep'))
    await loadS2Data()
    if (run?.id) {
      expandedDeepId.value = run.id
      if (run.status === 'running') {
        startDeepPolling(run.id)
      } else {
        deepRunning.value = false
        expandedDeepRun.value = await getDeepEvalRunDetail(run.id)
        await loadPreviousDeepSibling(expandedDeepRun.value)
      }
    } else {
      deepRunning.value = false
    }
  } catch (err: any) {
    deepRunning.value = false
    MessagePlugin.error(err?.message || String(err))
  }
}

const toggleDeepRun = async (run: EvalDeepRun) => {
  if (expandedDeepId.value === run.id) {
    expandedDeepId.value = null
    expandedDeepRun.value = null
    previousDeepRunDetail.value = null
    return
  }
  expandedDeepId.value = run.id
  try {
    expandedDeepRun.value = await getDeepEvalRunDetail(run.id)
    await loadPreviousDeepSibling(expandedDeepRun.value)
  } catch (err: any) {
    MessagePlugin.error(err?.message || String(err))
  }
}

const copyLangfuseTemplates = async () => {
  try {
    const jsonText = JSON.stringify(langfuseInfo.value.templates, null, 2)
    await navigator.clipboard.writeText(jsonText)
    MessagePlugin.success(t('evalPanel.s2.copiedTpl'))
  } catch {
    MessagePlugin.warning(t('evalPanel.s2.copiedTpl'))
  }
}

const handleReviewCandidate = async (
  cand: EvalPromptCandidate,
  payload: { approve: boolean; set_active?: boolean; enable_ab_test?: boolean; ab_split?: number },
) => {
  reviewingId.value = cand.id
  try {
    await reviewPromptCandidate(cand.id, payload)
    MessagePlugin.success(t('evalPanel.s2.reviewDone'))
    await loadCandidates()
  } catch (err: any) {
    if (err?.status === 409 && err?.gate_result) {
      blockedCandidateVerdict.value = err.gate_result
      return
    }
    MessagePlugin.error(err?.message || String(err))
  } finally {
    reviewingId.value = null
  }
}

const formatCaseScores = (scores: Record<string, number> | undefined): string => {
  if (!scores) return ''
  return Object.entries(scores)
    .map(([k, v]) => `${k}: ${(v <= 1 ? v * 100 : v).toFixed(0)}%`)
    .join(' · ')
}

let pollTimer: ReturnType<typeof setInterval> | null = null
let deepPollTimer: ReturnType<typeof setInterval> | null = null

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

const parseTrajectorySteps = (row: AgentTrajectory): AgentToolStep[] => {
  if (!row.tool_sequence) return []
  try {
    const steps = JSON.parse(row.tool_sequence) as AgentToolStep[]
    return Array.isArray(steps) ? steps : []
  } catch {
    return []
  }
}

const toggleTrajectoryRow = (id: number) => {
  expandedTrajectoryId.value = expandedTrajectoryId.value === id ? null : id
}

const filteredTrajectories = computed(() => {
  const kw = trajectoryKeyword.value.trim().toLowerCase()
  return trajectories.value.filter((row) => {
    if (trajectoryOutcomeFilter.value !== 'all' && row.outcome !== trajectoryOutcomeFilter.value) {
      return false
    }
    if (!kw) return true
    const chain = toolChain(row).toLowerCase()
    const ag = (row.agent_id || '').toLowerCase()
    return chain.includes(kw) || ag.includes(kw)
  })
})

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
    const status = error?.status ?? error?.response?.status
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
  void loadGatePolicyAndTargets()
  await loadRuns()
  if (running.value) startPolling()
})

onUnmounted(() => {
  stopPolling()
  stopDeepPolling()
})
</script>

<style scoped>
.eval-panel {
  padding: 4px 0;
}

.eval-gate-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 12px 16px;
  margin-bottom: 14px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.eval-gate-bar__info {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-width: 720px;
}

.eval-gate-bar__title {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.eval-gate-bar__hint {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.eval-gate-bar__controls {
  display: flex;
  align-items: center;
  gap: 10px;
}

.eval-gate-bar__label {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.eval-gate-mode-select {
  width: 196px;
}

.eval-target-select {
  width: 215px;
}

.eval-ver-select {
  width: 175px;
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

/* 任务130/A72② + S2：三/四维评分卡 + Agent 轨迹面板 */
.eval-scores {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(132px, 1fr));
  gap: 12px;
  margin: 16px 0;
}

.eval-score-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px 14px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  min-width: 0;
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

.eval-mode-bar {
  display: inline-flex;
  align-items: center;
  flex-wrap: nowrap;
  gap: 4px;
  margin: 12px 0 8px;
  padding: 4px;
  max-width: 100%;
  overflow-x: auto;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--app-surface-stroke);
  background: color-mix(in srgb, var(--app-surface-stroke) 32%, var(--app-surface-page));
  box-shadow: inset 0 1.5px 3px rgba(86, 58, 32, 0.08);
}

.eval-mode-tab {
  appearance: none;
  border: 1px solid transparent;
  background: transparent;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  font-weight: 500;
  line-height: 1.4;
  padding: 6px 14px;
  border-radius: var(--app-radius-pill);
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--app-motion-fast) ease,
    border-color var(--app-motion-fast) ease,
    box-shadow var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;
}

.eval-mode-tab:hover:not(.eval-mode-tab--active) {
  color: var(--td-text-color-primary);
  background: color-mix(in srgb, var(--app-surface-stroke) 26%, transparent);
}

.eval-mode-tab--active {
  color: var(--td-brand-color);
  font-weight: 600;
  border-color: var(--app-surface-stroke);
  background: var(--app-clay-card);
  box-shadow: 0 2px 6px rgba(86, 58, 32, 0.12), inset 0 1px 0 rgba(255, 255, 255, 0.65);
}

.eval-s2-score-chips {
  margin-top: 4px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.eval-s2-cand-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-top: 12px;
}

.eval-s2-cand-card {
  padding: 14px 16px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.eval-s2-cand-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.eval-s2-cand-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.eval-s2-cand-score {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
}

.eval-s2-cand-rationale {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.eval-s2-cand-prompt {
  margin: 0;
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--app-surface-stroke);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-size: var(--app-text-xs);
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 180px;
  overflow-y: auto;
}

.eval-s2-cand-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.eval-s2-cand-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.eval-s2-self-hint {
  font-size: var(--app-text-xs);
  color: var(--td-warning-color);
}

.eval-s2-diff-box {
  border: 1px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  max-height: 220px;
  overflow-y: auto;
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-xs);
  line-height: 1.5;
}

.eval-s2-diff-line {
  display: flex;
  gap: 8px;
  padding: 2px 10px;
  white-space: pre-wrap;
  word-break: break-word;
}

.eval-s2-diff-line.is-add {
  background: color-mix(in srgb, var(--td-success-color) 14%, transparent);
  color: var(--td-success-color);
}

.eval-s2-diff-line.is-del {
  background: color-mix(in srgb, var(--td-error-color) 14%, transparent);
  color: var(--td-error-color);
}

.eval-s2-diff-sign {
  flex-shrink: 0;
  width: 12px;
  font-weight: 600;
  user-select: none;
}

.eval-traj-steps-cell {
  background: var(--td-bg-color-secondarycontainer);
}

.eval-traj-steps {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 4px 0;
}

.eval-traj-step-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: var(--app-text-xs);
}

.eval-traj-step-idx {
  color: var(--td-text-color-placeholder);
  min-width: 24px;
}

.eval-traj-digest {
  padding: 1px 6px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-border);
  font-size: var(--app-text-2xs);
}
</style>
