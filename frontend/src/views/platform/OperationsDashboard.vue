<template>
  <t-card class="ops-panel" :bordered="true">
    <!-- 任务149/A75 视图一：公司总览 & 容灾健康 -->
    <div class="ops-section">
      <div class="ops-section__head">
        <h3 class="ops-section__title">{{ t('operations.overview.title') }}</h3>
        <span class="ops-section__hint">{{ t('operations.overview.hint') }}</span>
      </div>
      <div class="ops-metrics">
        <div v-for="m in overviewMetrics" :key="m.key" class="ops-metric">
          <span class="ops-metric__label">{{ m.label }}</span>
          <span class="ops-metric__value">{{ m.value }}</span>
          <span v-if="m.hint" class="ops-metric__hint">{{ m.hint }}</span>
        </div>
      </div>
    </div>

    <!-- 视图二：员工消耗与行为画像 + CSV 导出 -->
    <div class="ops-section">
      <div class="ops-section__head">
        <h3 class="ops-section__title">{{ t('operations.users.title') }}</h3>
        <div class="ops-section__actions">
          <t-select
            v-if="authStore.isCompanyAdmin && departments.length > 0"
            v-model="departmentFilter"
            size="small"
            clearable
            :placeholder="t('operations.users.allDepartments')"
            class="ops-dept"
            @change="loadUsers"
          >
            <t-option v-for="dept in departments" :key="dept.id" :value="dept.id" :label="dept.name" />
          </t-select>
          <t-input v-model="userSearch" size="small" clearable
            :placeholder="t('operations.users.searchPlaceholder')"
            class="ops-search" @change="loadUsers" />
          <t-select v-model="userOrder" size="small" class="ops-order" @change="loadUsers">
            <t-option value="cost" :label="t('operations.users.orderCost')" />
            <t-option value="tokens" :label="t('operations.users.orderTokens')" />
            <t-option value="calls" :label="t('operations.users.orderCalls')" />
            <t-option value="active" :label="t('operations.users.orderActive')" />
          </t-select>
          <t-button size="small" variant="outline" :disabled="users.length === 0" @click="exportUsers">
            {{ t('operations.users.exportCsv') }}
          </t-button>
        </div>
      </div>
      <t-table row-key="user_id" size="small" :data="users" :columns="userColumns"
        :loading="usersLoading" @row-click="openActivities">
        <template #cost="{ row }">{{ microsToYuan(row.estimated_cost_micros) }}</template>
        <!-- 任务175/P2：user_name 为空时兜底短 ID / 本地化「已注销」文案 -->
        <template #userName="{ row }">
          <span :class="{ 'ops-muted': !row.user_name }">{{ userDisplayName(row) }}</span>
        </template>
        <template #reasoning="{ row }">
          {{ row.calls > 0 ? Math.round((row.reasoning_on_calls / row.calls) * 100) + '%' : '-' }}
        </template>
        <template #empty>
          <span class="ops-empty">{{ t('operations.empty') }}</span>
        </template>
      </t-table>
    </div>

    <!-- 视图四：按模型与供应商统计 -->
    <div class="ops-section">
      <div class="ops-section__head">
        <h3 class="ops-section__title">{{ t('operations.models.title') }}</h3>
        <span class="ops-section__hint">{{ t('operations.models.hint') }}</span>
      </div>
      <t-table row-key="model_id" size="small" :data="models" :columns="modelColumns"
        :loading="modelsLoading">
        <template #cost="{ row }">{{ microsToYuan(row.estimated_cost_micros) }}</template>
        <template #failover="{ row }">
          <span v-if="row.failover_in_calls > 0" class="ops-badge ops-badge--warn">
            {{ t('operations.models.failoverIn', { count: row.failover_in_calls }) }}
          </span>
          <span v-if="row.failover_out_calls > 0" class="ops-badge ops-badge--warn">
            {{ t('operations.models.failoverOut', { count: row.failover_out_calls }) }}
          </span>
          <span v-if="!row.failover_in_calls && !row.failover_out_calls" class="ops-muted">-</span>
        </template>
        <template #empty>
          <span class="ops-empty">{{ t('operations.empty') }}</span>
        </template>
      </t-table>
    </div>

    <!-- 阶段 10（任务 201-202 / A108-A109）：真实业务成果核算、知识盲区榜与跨表统一排障轨迹时间线 -->
    <AgentOpsGovernancePanel
      ref="governanceRef"
      :days="props.days"
      :department-tenant-id="authStore.isCompanyAdmin ? departmentFilter : undefined"
    />

    <!-- 视图三：单人行为流水抽屉 -->
    <t-drawer v-model:visible="activitiesVisible" size="900px"
      :header="activityHeader" :footer="false">
      <p class="ops-drawer__note">{{ t('operations.activities.privacyNote') }}</p>
      <t-table row-key="created_at" size="small" :data="activities"
        :columns="activityColumns" :loading="activitiesLoading">
        <template #time="{ row }">{{ formatTime(row.created_at) }}</template>
        <template #scene="{ row }">{{ sceneLabel(row.scene) }}</template>
        <template #tools="{ row }">{{ formatTools(row.tools_used) }}</template>
        <template #modelCell="{ row }">
          <span class="ops-model-cell">{{ row.model || '-' }}</span>
          <span v-if="row.failover_from_model_id" class="ops-badge ops-badge--warn">
            {{ t('operations.activities.failedOver') }}
          </span>
        </template>
        <template #cost="{ row }">{{ microsToYuan(row.estimated_cost_micros) }}</template>
        <template #empty>
          <span class="ops-empty">{{ t('operations.empty') }}</span>
        </template>
      </t-table>
    </t-drawer>
  </t-card>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { listDepartments, type Department } from '@/api/organization/departments'
import { getAgentOpsCopy } from '@/i18n/agentOpsCopy'
import AgentOpsGovernancePanel from './AgentOpsGovernancePanel.vue'
import {
  buildCsv,
  downloadCsv,
  getOpsModels,
  getOpsOverview,
  getOpsUserActivities,
  getOpsUsers,
  microsToYuan,
  type OpsActivityRow,
  type OpsModelRow,
  type OpsOverview,
  type OpsUserRow,
} from '@/api/operations'

/**
 * 任务149/A75：运营看板的三个新视图（总览 / 员工榜 / 模型统计 + 行为抽屉）。
 *
 * 权限完全由后端决定：部门管理员拿到的就是本部门数据，越权返回 403，
 * 这里只负责把 403 显示成可读提示，不做任何前端过滤。
 */
const props = defineProps<{ days: number }>()

const { t, locale } = useI18n()
const authStore = useAuthStore()
const opsCopy = computed(() => getAgentOpsCopy(locale.value))

const overview = ref<OpsOverview | null>(null)
const users = ref<OpsUserRow[]>([])
const models = ref<OpsModelRow[]>([])
const activities = ref<OpsActivityRow[]>([])

const usersLoading = ref(false)
const modelsLoading = ref(false)
const activitiesLoading = ref(false)
const activitiesVisible = ref(false)
const activeUser = ref<OpsUserRow | null>(null)

const userSearch = ref('')
const userOrder = ref('cost')
const departmentFilter = ref<number | undefined>(undefined)
const departments = ref<Department[]>([])
const governanceRef = ref<InstanceType<typeof AgentOpsGovernancePanel> | null>(null)

const formatNumber = (value: number | undefined): string =>
  typeof value === 'number' ? value.toLocaleString() : '0'

const formatTime = (iso: string): string => {
  if (!iso) return '-'
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString()
}

/** 场景枚举 → 可读文案（与后端 types.AllScenes 一一对应）。 */
const sceneLabels = computed<Record<string, string>>(() => ({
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
  workflow: opsCopy.value.outcomes.sceneWorkflow,
  eval: opsCopy.value.outcomes.sceneEval,
  api: opsCopy.value.outcomes.sceneApi,
  // 历史数据里的旧标签，保留映射避免显示生肉。
  knowledge_qa: t('operations.scenes.chatRag'),
}))

const sceneLabel = (scene: string): string => sceneLabels.value[scene] || scene || '-'

/** 工具列表是 JSON 数组字符串；只显示名字，不显示参数。 */
const formatTools = (raw: string): string => {
  if (!raw) return '-'
  try {
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) return parsed.join(', ')
  } catch {
    return raw
  }
  return raw
}

const overviewMetrics = computed(() => [
  {
    key: 'tokens',
    label: t('operations.overview.totalTokens'),
    value: formatNumber((overview.value?.input_tokens || 0) + (overview.value?.output_tokens || 0)),
    hint: t('operations.overview.tokenBreakdown', {
      input: formatNumber(overview.value?.input_tokens),
      output: formatNumber(overview.value?.output_tokens),
    }),
  },
  {
    key: 'cache',
    label: t('operations.overview.cacheRead'),
    value: formatNumber(overview.value?.cache_read_tokens),
  },
  {
    key: 'users',
    label: t('operations.overview.activeUsers'),
    value: formatNumber(overview.value?.active_users),
  },
  {
    key: 'images',
    label: t('operations.overview.images'),
    value: formatNumber(overview.value?.image_count),
  },
  {
    key: 'voice',
    label: t('operations.overview.voiceSeconds'),
    value: formatNumber(overview.value?.voice_seconds),
  },
  {
    key: 'cost',
    label: t('operations.overview.estimatedCost'),
    value: microsToYuan(overview.value?.estimated_cost_micros || 0),
    hint: t('operations.overview.costUnit'),
  },
  {
    key: 'failover',
    label: t('operations.overview.failoverCount'),
    value: formatNumber(overview.value?.failover_count),
  },
  {
    key: 'latency',
    label: t('operations.overview.avgLatency'),
    value: Math.round(overview.value?.avg_duration_ms || 0) + ' ms',
  },
])

const userColumns = computed(() => [
  // 任务175/P2：user_name 为空时用 userDisplayName 兜底，不再留白。
  { colKey: 'user_name', title: t('operations.users.name'), width: 180, cell: 'userName' },
  { colKey: 'department_name', title: t('operations.users.department'), width: 130 },
  { colKey: 'calls', title: t('operations.users.calls'), width: 90 },
  { colKey: 'input_tokens', title: t('operations.users.inputTokens'), width: 120 },
  { colKey: 'output_tokens', title: t('operations.users.outputTokens'), width: 120 },
  { colKey: 'image_count', title: t('operations.users.images'), width: 90 },
  // 任务175/P2：列宽 110 → 150 让「占比」不折行，表头再配 nowrap。
  { colKey: 'reasoning_on_calls', title: t('operations.users.reasoningRatio'), width: 150, cell: 'reasoning' },
  { colKey: 'estimated_cost_micros', title: t('operations.users.cost'), width: 120, cell: 'cost' },
])

const modelColumns = computed(() => [
  { colKey: 'model', title: t('operations.models.model'), width: 200 },
  { colKey: 'provider', title: t('operations.models.provider'), width: 130 },
  { colKey: 'model_type', title: t('operations.models.type'), width: 120 },
  { colKey: 'calls', title: t('operations.models.calls'), width: 100 },
  { colKey: 'input_tokens', title: t('operations.models.inputTokens'), width: 120 },
  { colKey: 'output_tokens', title: t('operations.models.outputTokens'), width: 120 },
  { colKey: 'failover_in_calls', title: t('operations.models.failover'), width: 150, cell: 'failover' },
  { colKey: 'avg_duration_ms', title: t('operations.models.avgLatency'), width: 110,
    cell: (h: any, { row }: any) => h('span', Math.round(row.avg_duration_ms || 0) + ' ms') },
  { colKey: 'estimated_cost_micros', title: t('operations.models.cost'), width: 120, cell: 'cost' },
])

const activityColumns = computed(() => [
  { colKey: 'created_at', title: t('operations.activities.time'), width: 170, cell: 'time' },
  { colKey: 'scene', title: t('operations.activities.scene'), width: 120, cell: 'scene' },
  { colKey: 'agent_name', title: t('operations.activities.agent'), width: 130 },
  { colKey: 'tools_used', title: t('operations.activities.tools'), width: 180, cell: 'tools' },
  { colKey: 'reasoning_effort', title: t('operations.activities.reasoning'), width: 100 },
  { colKey: 'model', title: t('operations.activities.model'), width: 200, cell: 'modelCell' },
  { colKey: 'input_tokens', title: t('operations.activities.inputTokens'), width: 110 },
  { colKey: 'output_tokens', title: t('operations.activities.outputTokens'), width: 110 },
  { colKey: 'duration_ms', title: t('operations.activities.duration'), width: 100,
    cell: (h: any, { row }: any) => h('span', `${row.duration_ms || 0} ms`) },
  { colKey: 'estimated_cost_micros', title: t('operations.activities.cost'), width: 110, cell: 'cost' },
])

const activityHeader = computed(() =>
  activeUser.value
    ? t('operations.activities.title', { name: userDisplayName(activeUser.value) })
    : t('operations.activities.titleFallback'))

const adminScopeTenantId = computed(
  () => Number(authStore.preferredAdminTenantId || authStore.effectiveTenantId || authStore.currentTenantId) || 0,
)
const adminScopeConfig = computed(() =>
  adminScopeTenantId.value && adminScopeTenantId.value !== Number(authStore.effectiveTenantId)
    ? { headers: { 'X-Tenant-ID': String(adminScopeTenantId.value) } }
    : undefined,
)

/**
 * 任务175/P2：员工展示名兜底。
 * 数据未关联到用户（账号已注销 / 统计行只有 user_id）时，不再留白：
 * 有短 ID 就显示短 ID，ID 也没有就用本地化的「已注销 / 未知员工」。
 */
function userDisplayName(row: { user_name?: string; user_id?: string }): string {
  const name = (row.user_name || '').trim()
  if (name) return name
  const id = (row.user_id || '').trim()
  if (id) return `${id.slice(0, 8)}…`
  return t('operations.users.unknownUser')
}

async function loadOverview() {
  if (!adminScopeTenantId.value) return
  try {
    const resp = await getOpsOverview(adminScopeTenantId.value, { days: props.days }, adminScopeConfig.value)
    overview.value = resp.data || null
  } catch (error) {
    // 部门管理员允许看本部门总览；403 只可能来自无权限角色。
    console.warn('Failed to load ops overview', error)
    overview.value = null
  }
}

async function loadUsers() {
  if (!adminScopeTenantId.value) return
  usersLoading.value = true
  try {
    const resp = await getOpsUsers(adminScopeTenantId.value, {
      days: props.days,
      orderBy: userOrder.value,
      search: userSearch.value.trim() || undefined,
      departmentTenantId: authStore.isCompanyAdmin ? departmentFilter.value : undefined,
    }, adminScopeConfig.value)
    users.value = resp.data || []
  } catch (error: any) {
    console.error('Failed to load ops users', error)
    MessagePlugin.error(t('operations.loadFailed'))
    users.value = []
  } finally {
    usersLoading.value = false
  }
}

async function loadModels() {
  if (!adminScopeTenantId.value) return
  modelsLoading.value = true
  try {
    const resp = await getOpsModels(adminScopeTenantId.value, { days: props.days }, adminScopeConfig.value)
    models.value = resp.data || []
  } catch (error: any) {
    console.error('Failed to load ops models', error)
    models.value = []
  } finally {
    modelsLoading.value = false
  }
}

async function openActivities({ row }: { row: OpsUserRow }) {
  if (!adminScopeTenantId.value || !row?.user_id) return
  activeUser.value = row
  activitiesVisible.value = true
  activitiesLoading.value = true
  activities.value = []
  try {
    const resp = await getOpsUserActivities(
      adminScopeTenantId.value,
      row.user_id,
      { days: props.days },
      adminScopeConfig.value,
    )
    activities.value = resp.data || []
  } catch (error: any) {
    // 越权由后端 403 拒绝；这里透出可读提示。
    MessagePlugin.error(t('operations.activities.loadFailed'))
  } finally {
    activitiesLoading.value = false
  }
}

/** 导出员工榜为 CSV（UTF-8 BOM，Excel 直接可读）。 */
function exportUsers() {
  if (users.value.length === 0) return
  const headers = [
    t('operations.users.name'),
    t('operations.users.department'),
    t('operations.users.calls'),
    t('operations.users.inputTokens'),
    t('operations.users.outputTokens'),
    t('operations.users.images'),
    t('operations.users.cost'),
  ]
  const rows = users.value.map((u) => [
    userDisplayName(u),
    u.department_name || '',
    u.calls,
    u.input_tokens,
    u.output_tokens,
    u.image_count,
    microsToYuan(u.estimated_cost_micros),
  ])
  downloadCsv(`operations-users-${props.days}d.csv`, buildCsv(headers, rows))
}

async function loadDepartments() {
  if (!authStore.isCompanyAdmin) return
  try {
    const resp = await listDepartments()
    departments.value = Array.isArray(resp?.departments)
      ? resp.departments
      : (Array.isArray(resp?.data) ? resp.data : (Array.isArray(resp) ? resp : []))
  } catch {
    departments.value = []
  }
}

async function reloadAll() {
  await Promise.all([loadOverview(), loadUsers(), loadModels(), governanceRef.value?.reload?.()])
}

defineExpose({ reload: reloadAll })

watch([() => props.days, adminScopeTenantId], () => {
  reloadAll()
})

onMounted(() => {
  loadDepartments()
  reloadAll()
})
</script>

<style scoped>
.ops-panel {
  margin-top: 20px;
}

/* 任务175/P2：表头不折行——「开启深度思考占比」列曾出现「比」单独成行。 */
.ops-panel :deep(.t-table thead th) {
  white-space: nowrap;
}

.ops-muted {
  color: var(--td-text-color-placeholder);
}

.ops-section + .ops-section {
  margin-top: 28px;
  padding-top: 24px;
  border-top: 1px solid var(--td-component-stroke);
}

.ops-section__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}

.ops-section__title {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 600;
}

.ops-section__hint {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.ops-section__actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ops-search {
  width: 180px;
}

.ops-dept {
  width: 150px;
}

.ops-order {
  width: 130px;
}

.ops-metrics {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
  gap: 16px;
}

.ops-metric {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px 14px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
}

.ops-metric__label {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.ops-metric__value {
  font-size: var(--app-text-3xl);
  font-weight: 600;
}

.ops-metric__hint {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
}

.ops-badge {
  display: inline-block;
  padding: 0 6px;
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-xs);
}

.ops-badge--warn {
  color: var(--td-warning-color);
  background: var(--td-warning-color-light);
}

.ops-muted,
.ops-model-cell {
  color: var(--td-text-color-placeholder);
}

.ops-empty {
  color: var(--td-text-color-placeholder);
}

.ops-drawer__note {
  margin: 0 0 12px;
  padding: 8px 12px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}
</style>
