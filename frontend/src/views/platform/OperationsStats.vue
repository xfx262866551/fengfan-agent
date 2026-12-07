<template>
  <div class="operations-container">
    <div class="operations-content">
      <div class="header">
        <div class="header-title">
          <div class="title-row">
            <h2>
              <img class="title-icon" :src="operationsIcon" alt="" />
              {{ $t('operations.title') }}
            </h2>
            <div class="header-actions">
              <t-radio-group v-model="days" variant="default-filled" size="small" @change="load">
                <t-radio-button :value="7">{{ $t('operations.days7') }}</t-radio-button>
                <t-radio-button :value="30">{{ $t('operations.days30') }}</t-radio-button>
                <t-radio-button :value="90">{{ $t('operations.days90') }}</t-radio-button>
              </t-radio-group>
              <t-button variant="outline" size="small" :loading="loading" @click="refreshAll">
                <template #icon><t-icon name="refresh" size="16px" /></template>
                {{ $t('operations.refresh') }}
              </t-button>
            </div>
          </div>
          <p class="header-subtitle">{{ $t('operations.subtitle') }}</p>
        </div>
      </div>

      <t-loading :loading="loading" size="small">
        <div class="stats-grid">
          <t-card v-for="card in cards" :key="card.key" class="stat-card" :bordered="true">
            <div class="stat-card-inner">
              <span class="stat-label">{{ card.label }}</span>
              <span class="stat-value">{{ card.value }}</span>
            </div>
          </t-card>
        </div>

        <!-- 任务149/A75：运营看板三视图（总览 / 员工榜 / 模型统计 + 行为抽屉）。
             权限由后端决定：部门管理员只看到本部门，越权 403。 -->
        <OperationsDashboard ref="dashboardRef" :days="days" />

        <!-- 任务155/A81：FinOps 三层月度预算配额与超限调控策略管理 -->
        <BudgetQuotaPanel ref="budgetPanelRef" />

        <t-card class="reason-card" :title="$t('operations.noAnswerTitle')" :bordered="true">
          <t-table
            row-key="reason"
            size="small"
            :data="reasonRows"
            :columns="reasonColumns"
            :loading="loading"
          >
            <template #empty>
              <span class="reason-empty">{{ $t('operations.empty') }}</span>
            </template>
          </t-table>
        </t-card>
      </t-loading>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { getOperationsStats, type OperationsStats } from '@/api/operations'
import operationsIcon from '@/assets/img/operations-green.svg'
import OperationsDashboard from './OperationsDashboard.vue'
import BudgetQuotaPanel from './BudgetQuotaPanel.vue'

const { t } = useI18n()
const authStore = useAuthStore()

const days = ref(30)
const loading = ref(false)
const stats = ref<OperationsStats | null>(null)
const dashboardRef = ref<InstanceType<typeof OperationsDashboard> | null>(null)
const budgetPanelRef = ref<InstanceType<typeof BudgetQuotaPanel> | null>(null)

const formatNumber = (value: number | undefined): string =>
  typeof value === 'number' ? value.toLocaleString() : '0'

const cards = computed(() => [
  { key: 'input', label: t('operations.inputTokens'), value: formatNumber(stats.value?.input_tokens) },
  { key: 'output', label: t('operations.outputTokens'), value: formatNumber(stats.value?.output_tokens) },
  { key: 'search', label: t('operations.webSearchRequests'), value: formatNumber(stats.value?.web_search_requests) },
  { key: 'noAnswer', label: t('operations.totalNoAnswer'), value: formatNumber(stats.value?.total_no_answer) },
])

// reasonLabels maps the backend enum to literal i18n keys so the locale
// audit can see every referenced key (no dynamic key concatenation).
const reasonLabels = computed<Record<string, string>>(() => ({
  no_results: t('operations.reasonNoResults'),
  low_confidence: t('operations.reasonLowConfidence'),
  gated: t('operations.reasonGated'),
}))

const reasonRows = computed(() => {
  const counts = stats.value?.no_answer_counts || {}
  return Object.entries(counts).map(([reason, count]) => ({
    reason,
    label: reasonLabels.value[reason] || reason,
    count,
  }))
})

const reasonColumns = computed(() => [
  { colKey: 'label', title: t('operations.reason'), width: 260 },
  { colKey: 'count', title: t('operations.reasonCount'), width: 140 },
])

const adminScopeTenantId = computed(
  () => Number(authStore.preferredAdminTenantId || authStore.effectiveTenantId || authStore.currentTenantId) || 0,
)
const adminScopeConfig = computed(() =>
  adminScopeTenantId.value && adminScopeTenantId.value !== Number(authStore.effectiveTenantId)
    ? { headers: { 'X-Tenant-ID': String(adminScopeTenantId.value) } }
    : undefined,
)

const load = async () => {
  const tenantId = adminScopeTenantId.value
  if (!tenantId) return
  loading.value = true
  try {
    const resp = await getOperationsStats(tenantId, days.value, adminScopeConfig.value)
    // request.get 直接返回响应体（WithStatus<T>），后端 opsStatsResponse
    // 也是顶层字段，没有 data 包裹层。曾写成 resp.data → 页面永远空表。
    stats.value = resp
  } catch (error) {
    console.error('Failed to load operations stats', error)
    MessagePlugin.error(t('operations.loadFailed'))
  } finally {
    loading.value = false
  }
}

const refreshAll = async () => {
  await Promise.all([load(), dashboardRef.value?.reload?.(), budgetPanelRef.value?.reload?.()])
}

watch(adminScopeTenantId, () => {
  void load()
})

onMounted(load)
</script>

<style scoped>
.operations-container {
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  overflow-y: auto;
  padding: var(--app-space-5) 28px var(--app-space-8);
  box-sizing: border-box;
  background: var(--app-surface-page, var(--td-bg-color-page));
}

.operations-content {
  max-width: 1360px;
  margin: 0 auto;
}

.header {
  margin-bottom: 20px;
}

.title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px 16px;
}

.title-row h2 {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  white-space: nowrap;
  font-size: var(--app-text-4xl);
  font-weight: 600;
}

.title-icon {
  width: 24px;
  height: 24px;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  /* 任务175/P2：时间窗按钮组与刷新按钮在桌面窄视口（1280）下不换行、不错位。 */
  flex-wrap: nowrap;
  white-space: nowrap;
}

@media (max-width: 767px) {
  .operations-container {
    padding: var(--app-space-4, 16px) 12px var(--app-space-6, 24px);
  }

  .header-actions {
    flex-wrap: wrap;
    gap: 8px;
  }
}

.header-subtitle {
  margin: 8px 0 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

.stats-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}

.stat-card-inner {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.stat-label {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

.stat-value {
  font-size: var(--app-text-4xl);
  font-weight: 600;
}

.reason-card {
  margin-bottom: 24px;
}

.reason-empty {
  color: var(--td-text-color-placeholder);
}
</style>