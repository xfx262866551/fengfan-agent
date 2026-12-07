<template>
  <div class="ext-ds-page">
    <div class="ext-ds-header">
      <div>
        <h2 class="ext-ds-title">{{ t('datacenter.title') }}</h2>
        <p class="ext-ds-desc">{{ t('datacenter.description') }}</p>
      </div>
      <div class="ext-ds-header__actions">
        <!-- 任务124/137/A21：一键装载本地只读 OA 演练库（受后端 ENABLE_DEMO_SEED 控制，生产默认隐藏） -->
        <t-button v-if="isCompanyAdmin && demoSeedEnabled" variant="outline" :loading="seeding" @click="handleSeedDemo">
          <template #icon><t-icon name="flash" /></template>
          {{ t('datacenter.seedDemo') }}
        </t-button>
        <!-- 任务134/137/A21,A24,A25：一键装载本地只读 ERP 演练库（受后端 ENABLE_DEMO_SEED 控制，生产默认隐藏） -->
        <t-button v-if="isCompanyAdmin && demoSeedEnabled" variant="outline" :loading="seedingErp" @click="handleSeedErpDemo">
          <template #icon><t-icon name="flash" /></template>
          {{ t('datacenter.seedErpDemo') }}
        </t-button>
        <!-- 任务124/A25：在线问数试运行（Query Playground） -->
        <t-button variant="outline" @click="openPlayground">
          <template #icon><t-icon name="search" /></template>
          {{ t('datacenter.playground') }}
        </t-button>
        <t-button v-if="isCompanyAdmin" theme="primary" @click="openCreate">
          <template #icon><t-icon name="add" /></template>
          {{ t('externalDataSources.create') }}
        </t-button>
      </div>
    </div>

    <!-- 数据中台概览指标（任务124） -->
    <div class="ext-ds-stats">
      <div class="ext-ds-stat">
        <span class="ext-ds-stat__value">{{ stats.enabledSources }}</span>
        <span class="ext-ds-stat__label">{{ t('datacenter.statSources') }}</span>
      </div>
      <div class="ext-ds-stat">
        <span class="ext-ds-stat__value">{{ stats.enabledTables }}</span>
        <span class="ext-ds-stat__label">{{ t('datacenter.statTables') }}</span>
      </div>
      <div class="ext-ds-stat">
        <span class="ext-ds-stat__value">{{ stats.dictFields }}</span>
        <span class="ext-ds-stat__label">{{ t('datacenter.statDict') }}</span>
      </div>
      <div class="ext-ds-stat">
        <span class="ext-ds-stat__value">{{ stats.sensitiveColumns }}</span>
        <span class="ext-ds-stat__label">{{ t('datacenter.statSensitive') }}</span>
      </div>
    </div>

    <!-- 只读准入说明：这条规则是安全边界，页面上必须讲清楚 -->
    <t-alert theme="info" :message="t('externalDataSources.readOnlyNotice')" class="ext-ds-alert" />

    <t-loading :loading="loading" size="small">
      <t-table
        v-if="rows.length"
        row-key="id"
        :data="rows"
        :columns="columns"
        :hover="true"
        table-layout="auto"
      >
        <template #name="{ row }">
          <div class="ext-ds-name">
            <span class="ext-ds-name-text">{{ row.name }}</span>
            <span class="ext-ds-driver">{{ row.driver }}</span>
          </div>
        </template>

        <template #target="{ row }">
          <!-- 任务175/P2：列表只展示 driver · host:port，不裸露内部库名
               （演练数据源直接指向 WeKnora 自身库，展示库名等于暴露内部结构）。
               完整连接串在编辑弹窗里照常可查看和修改。 -->
          <code class="ext-ds-target">{{ row.driver }} · {{ row.host }}:{{ row.port }}</code>
        </template>

        <template #status="{ row }">
          <div class="ext-ds-status">
            <t-tag :theme="row.enabled ? 'success' : 'default'" variant="light">
              {{ row.enabled ? t('externalDataSources.enabled') : t('externalDataSources.disabled') }}
            </t-tag>
            <t-tag
              v-if="row.last_test_ok === true"
              theme="success"
              variant="outline"
            >{{ t('externalDataSources.testPassed') }}</t-tag>
            <t-tag
              v-else-if="row.last_test_ok === false"
              theme="danger"
              variant="outline"
            >{{ t('externalDataSources.testFailed') }}</t-tag>
            <t-tag v-else theme="warning" variant="outline">
              {{ t('externalDataSources.untested') }}
            </t-tag>
          </div>
          <div v-if="row.last_test_ok === false && row.last_test_error" class="ext-ds-error">
            {{ row.last_test_error }}
          </div>
        </template>

        <template #whitelist="{ row }">
          <span v-if="row.schema_scanned_at" class="ext-ds-scanned">
            {{ t('externalDataSources.scannedAt', [formatDate(row.schema_scanned_at)]) }}
          </span>
          <span v-else class="ext-ds-muted">{{ t('externalDataSources.notScanned') }}</span>
        </template>

        <template #actions="{ row }">
          <div class="ext-ds-actions">
            <!-- 测试是启用前置：未通过只读校验不允许启用 -->
            <t-button v-if="isCompanyAdmin" size="small" variant="outline" @click="runTest(row)">
              {{ t('externalDataSources.test') }}
            </t-button>
            <t-button v-if="isCompanyAdmin" size="small" variant="outline" @click="runScan(row)">
              {{ t('externalDataSources.scan') }}
            </t-button>
            <t-button size="small" variant="outline" @click="openWhitelist(row)">
              {{ t('externalDataSources.whitelist') }}
            </t-button>
            <template v-if="isCompanyAdmin">
              <t-button
                v-if="!row.enabled"
                size="small"
                theme="success"
                variant="outline"
                :disabled="row.last_test_ok !== true"
                @click="toggleEnabled(row, true)"
              >
                {{ t('externalDataSources.enable') }}
              </t-button>
              <t-button
                v-else
                size="small"
                variant="outline"
                @click="toggleEnabled(row, false)"
              >
                {{ t('externalDataSources.disable') }}
              </t-button>
              <t-button size="small" variant="text" @click="openEdit(row)">
                {{ t('common.edit') }}
              </t-button>
              <t-popconfirm :content="t('externalDataSources.deleteConfirm')" @confirm="remove(row)">
                <t-button size="small" theme="danger" variant="text">
                  {{ t('common.delete') }}
                </t-button>
              </t-popconfirm>
            </template>
          </div>
        </template>
      </t-table>

      <t-empty v-else-if="!loading" :description="t('externalDataSources.empty')" />
    </t-loading>

    <!-- 新建/编辑 -->
    <t-dialog
      v-model:visible="formVisible"
      :header="editing ? t('externalDataSources.edit') : t('externalDataSources.create')"
      width="600px"
      :confirm-btn="{ content: t('common.save'), loading: saving }"
      @confirm="save"
    >
      <t-form :data="form" label-align="top">
        <t-form-item :label="t('externalDataSources.name')" required-mark>
          <t-input v-model="form.name" :placeholder="t('externalDataSources.namePlaceholder')" />
        </t-form-item>
        <t-form-item :label="t('externalDataSources.driver')" required-mark>
          <!-- 任务139/A21,A22：后端已接入 go-mssqldb + SSRF 安全拨号器 + SQL Server 只读权限探测，
               正式解锁 SQL Server（金蝶 K/3 Cloud 常用）选项，切换驱动时自动联动默认端口 1433。 -->
          <t-select v-model="form.driver" @change="handleDriverChange">
            <t-option value="mysql" :label="t('externalDataSources.driverMysql')" />
            <t-option value="postgres" :label="t('externalDataSources.driverPostgres')" />
            <t-option value="sqlserver" :label="t('externalDataSources.driverSqlServer')" />
          </t-select>
        </t-form-item>
        <div class="ext-ds-form-row">
          <t-form-item :label="t('externalDataSources.host')" required-mark class="ext-ds-form-host">
            <t-input v-model="form.host" placeholder="oa-db.internal" />
          </t-form-item>
          <t-form-item :label="t('externalDataSources.port')" required-mark class="ext-ds-form-port">
            <t-input-number v-model="form.port" :min="1" :max="65535" />
          </t-form-item>
        </div>
        <t-form-item :label="t('externalDataSources.database')" required-mark>
          <t-input v-model="form.database_name" />
        </t-form-item>
        <t-form-item :label="t('externalDataSources.username')" required-mark>
          <t-input v-model="form.username" :placeholder="t('externalDataSources.readerHint')" />
        </t-form-item>
        <t-form-item :label="t('externalDataSources.password')" :required-mark="!editing">
          <t-input
            v-model="form.password"
            type="password"
            :placeholder="editing ? t('externalDataSources.passwordKeep') : ''"
          />
        </t-form-item>
        <t-form-item :label="t('externalDataSources.tlsMode')">
          <t-select v-model="form.tls_mode" clearable>
            <t-option value="" :label="t('externalDataSources.tlsDisable')" />
            <t-option value="require" label="require" />
            <t-option value="verify-ca" label="verify-ca" />
            <t-option value="verify-full" label="verify-full" />
          </t-select>
        </t-form-item>
      </t-form>
    </t-dialog>

    <!-- 只读校验结果 -->
    <t-dialog
      v-model:visible="testVisible"
      :header="t('externalDataSources.testResult')"
      :footer="false"
      width="560px"
    >
      <t-alert
        :theme="testResult?.read_only ? 'success' : 'error'"
        :message="testResult?.read_only
          ? t('externalDataSources.testPassedDetail')
          : t('externalDataSources.testFailedDetail', [testResult?.reason || ''])"
      />
      <ul v-if="testResult?.evidence?.length" class="ext-ds-evidence">
        <li v-for="(item, i) in testResult.evidence" :key="i">{{ item }}</li>
      </ul>
    </t-dialog>

    <!-- 表白名单 -->
    <t-drawer
      v-model:visible="whitelistVisible"
      :header="t('externalDataSources.whitelistTitle', [whitelistName])"
      size="900px"
      :footer="false"
    >
      <t-alert
        theme="warning"
        :message="t('externalDataSources.whitelistNotice')"
        class="ext-ds-alert"
      />
      <t-loading :loading="whitelistLoading" size="small">
        <div v-if="!tables.length && !whitelistLoading" class="ext-ds-muted">
          {{ t('externalDataSources.scanFirst') }}
        </div>
        <t-table
          v-else
          row-key="id"
          :data="tables"
          :columns="tableColumns"
          :hover="true"
          table-layout="auto"
        >
          <template #enabled="{ row }">
            <t-switch
              :value="row.enabled"
              :disabled="!isCompanyAdmin"
              @change="(v: boolean) => setTableEnabled(row, v)"
            />
          </template>
          <template #columns="{ row }">
            <!--
              列配置必须按需展开：真实 OA 库动辄上百张表、上千个字段，
              一次性渲染 1700+ 个输入框会让抽屉卡死（实测 drill 库 136 表/1728 列）。
            -->
            <t-button
              size="small"
              variant="text"
              @click="toggleColumns(row.table_name)"
            >
              {{
                expandedColumns[row.table_name]
                  ? t('externalDataSources.collapseColumns')
                  : t('externalDataSources.configureColumns', [
                      String(columnCounts[row.table_name] || 0)
                    ])
              }}
            </t-button>
            <div v-if="expandedColumns[row.table_name]" class="ext-ds-cols">
              <div
                v-for="col in columnsOf(row.table_name)"
                :key="col.id"
                class="ext-ds-col"
              >
                <code class="ext-ds-col-name">{{ col.column_name }}</code>
                <span class="ext-ds-col-type">{{ col.data_type }}</span>
                <t-input
                  class="ext-ds-col-business"
                  size="small"
                  :value="col.business_name"
                  :disabled="!isCompanyAdmin"
                  :placeholder="t('externalDataSources.businessNameHint')"
                  @blur="(v: string) => setColumnBusinessName(col, v)"
                />
                <t-checkbox
                  :checked="col.sensitive"
                  :disabled="!isCompanyAdmin"
                  @change="(v: boolean) => setColumnSensitive(col, v)"
                >
                  {{ t('externalDataSources.sensitive') }}
                </t-checkbox>
              </div>
            </div>
          </template>
        </t-table>
      </t-loading>
    </t-drawer>
    <!-- 任务124/A25：在线问数试运行抽屉。正对照展示结构化结果，
         负对照（索要敏感列/平台表）直接展示安全拦截原因。 -->
    <t-drawer v-model:visible="playgroundVisible" size="720px"
        :header="t('datacenter.playground')" :footer="false">
      <div class="pg-wrap">
        <p class="pg-hint">{{ t('datacenter.playgroundHint') }}</p>
        <div class="pg-source">
          <t-select
            v-model="pgDataSourceId"
            clearable
            :options="enabledDatasourceOptions"
            :placeholder="t('datacenter.selectDatasource')"
          />
        </div>
        <div class="pg-samples">
          <t-button
            v-for="(sample, idx) in playgroundSamples"
            :key="idx"
            size="small"
            variant="outline"
            @click="runSample(sample)"
          >{{ sample.label }}</t-button>
        </div>
        <div class="pg-input">
          <t-input
            v-model="pgQuestion"
            :placeholder="t('datacenter.playgroundPlaceholder')"
            @enter="runQuestion"
          />
          <t-button theme="primary" :loading="pgLoading" @click="runQuestion">
            {{ t('datacenter.run') }}
          </t-button>
        </div>

        <t-alert v-if="pgError" theme="error" class="pg-error" :message="pgError" />

        <div v-if="pgResult" class="pg-result">
          <div class="pg-meta">
            <span>{{ t('datacenter.source') }}: {{ pgResult.data_source_name }}</span>
            <span>{{ t('datacenter.tables') }}: {{ (pgResult.tables || []).join(', ') }}</span>
            <span>{{ t('datacenter.digest') }}: <code>{{ pgResult.sql_digest }}</code></span>
            <span>{{ t('datacenter.rows') }}: {{ pgResult.row_count }}</span>
          </div>
          <div class="pg-table-wrap">
            <table class="pg-table">
              <thead>
                <tr><th v-for="col in pgResult.columns" :key="col">{{ col }}</th></tr>
              </thead>
              <tbody>
                <tr v-for="(row, ri) in pgResult.rows" :key="ri">
                  <td v-for="(cell, ci) in row" :key="ci">{{ cell }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </t-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { post } from '@/utils/request'
import {
  createExternalDataSource,
  deleteExternalDataSource,
  disableExternalDataSource,
  enableExternalDataSource,
  listExternalDataSources,
  listExternalDBColumns,
  listExternalDBTables,
  scanExternalDBSchema,
  setExternalDBTableEnabled,
  testExternalDataSource,
  updateExternalDBColumnMeta,
  updateExternalDataSource,
  type ExternalDBColumn,
  type ExternalDBTable,
  type ExternalDBTestResult,
  type ExternalDataSource,
  type ExternalDataSourceInput
} from '@/api/external-datasource'
import type {
  DataCenterApiResponse,
  PlaygroundResult,
  SeedDemoResult,
} from '@/api/datacenter'

const { t } = useI18n()
const authStore = useAuthStore()

const isCompanyAdmin = computed(() => authStore.isCompanyAdmin === true)
const targetTenantId = computed(
  () => Number(authStore.companyRootTenantId || authStore.effectiveTenantId || authStore.currentTenantId) || 0,
)
const tenantRequestConfig = computed(() =>
  targetTenantId.value && targetTenantId.value !== Number(authStore.effectiveTenantId)
    ? { headers: { 'X-Tenant-ID': String(targetTenantId.value) } }
    : undefined,
)

const loading = ref(false)
const rows = ref<ExternalDataSource[]>([])

// ---------------------------------------------------- 任务124/134/137：数据中台
const demoSeedEnabled = ref(false)
const seeding = ref(false)
const seedingErp = ref(false)
const stats = reactive({
  enabledSources: 0,
  enabledTables: 0,
  dictFields: 0,
  sensitiveColumns: 0,
})

/** 只读问数试运行状态（Query Playground）。 */
const playgroundVisible = ref(false)
const pgDataSourceId = ref('')
const pgQuestion = ref('')
const pgLoading = ref(false)
const pgError = ref('')
const pgResult = ref<PlaygroundResult | null>(null)

const enabledDatasourceOptions = computed(() =>
  rows.value
    .filter((r) => r.enabled)
    .map((r) => ({ label: r.name, value: r.id })),
)

// 五个快捷样例：OA 两个正对照 + A24 敏感列负对照；ERP 缺货正对照 + A24 成本敏感列负对照。
const playgroundSamples = computed(() => [
  { label: t('datacenter.sampleOvertime'), target: 'OA' as const },
  { label: t('datacenter.sampleExpense'), target: 'OA' as const },
  { label: t('datacenter.sampleSensitive'), target: 'OA' as const },
  { label: t('datacenter.sampleErpStock'), target: 'ERP' as const },
  { label: t('datacenter.sampleErpSensitive'), target: 'ERP' as const },
])

/** 概览指标：数据源启用数来自列表，语义层计数按当前选中源实时统计。 */
async function refreshStats() {
  const enabled = rows.value.filter((r) => r.enabled)
  stats.enabledSources = enabled.length
  stats.enabledTables = 0
  stats.dictFields = 0
  stats.sensitiveColumns = 0
  for (const ds of enabled) {
    try {
      const tables = await listExternalDBTables(targetTenantId.value, ds.id, tenantRequestConfig.value)
      stats.enabledTables += (tables.data || []).filter((x) => x.enabled).length
      const cols = await listExternalDBColumns(targetTenantId.value, ds.id, tenantRequestConfig.value)
      for (const c of cols.data || []) {
        if (c.business_name) stats.dictFields += 1
        if (c.sensitive) stats.sensitiveColumns += 1
      }
    } catch {
      // 单个源统计失败不影响概览
    }
  }
}

/** 一键装载本地只读 OA 演练数据中台（幂等；仅公司管理员）。 */
async function handleSeedDemo() {
  if (!isCompanyAdmin.value || !targetTenantId.value) return
  seeding.value = true
  try {
    const resp = await post<DataCenterApiResponse<SeedDemoResult>>(
      `/api/v1/tenants/${targetTenantId.value}/external-data-sources/seed-demo`,
      {},
      tenantRequestConfig.value,
    )
    const data = resp.data ?? (resp as unknown as SeedDemoResult)
    MessagePlugin.success(
      t('datacenter.seedSuccess', {
        name: data.datasource.name,
        tables: data.enabled_tables,
        sensitive: data.sensitive_columns,
      }),
    )
    await load()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('datacenter.seedFailed'))
  } finally {
    seeding.value = false
  }
}

/** 一键装载本地只读 ERP 演练数据中台（金蝶/用友口径，幂等；仅公司管理员）。 */
async function handleSeedErpDemo() {
  if (!isCompanyAdmin.value || !targetTenantId.value) return
  seedingErp.value = true
  try {
    const resp = await post<DataCenterApiResponse<SeedDemoResult>>(
      `/api/v1/tenants/${targetTenantId.value}/external-data-sources/seed-erp-demo`,
      {},
      tenantRequestConfig.value,
    )
    const data = resp.data ?? (resp as unknown as SeedDemoResult)
    MessagePlugin.success(
      t('datacenter.seedSuccess', {
        name: data.datasource.name,
        tables: data.enabled_tables,
        sensitive: data.sensitive_columns,
      }),
    )
    await load()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('datacenter.seedFailed'))
  } finally {
    seedingErp.value = false
  }
}

function openPlayground() {
  playgroundVisible.value = true
  pgError.value = ''
  if (!pgDataSourceId.value && enabledDatasourceOptions.value.length > 0) {
    pgDataSourceId.value = enabledDatasourceOptions.value[0].value
  }
}

function runSample(sample: { label: string; target: 'OA' | 'ERP' }) {
  const matched = rows.value.find(
    (r) => r.enabled && r.name.toUpperCase().includes(sample.target),
  )
  if (matched) {
    pgDataSourceId.value = matched.id
  }
  pgQuestion.value = sample.label
  void runQuestion()
}

/** 端到端问数：命中白名单才返回结构化结果，否则展示安全拦截原因。 */
async function runQuestion() {
  const question = pgQuestion.value.trim()
  if (!question || !targetTenantId.value) return
  pgLoading.value = true
  pgError.value = ''
  pgResult.value = null
  try {
    const resp = await post<DataCenterApiResponse<PlaygroundResult>>(
      `/api/v1/tenants/${targetTenantId.value}/external-data-sources/playground`,
      {
        question,
        data_source_id: pgDataSourceId.value || undefined,
      },
      tenantRequestConfig.value,
    )
    const raw = resp as unknown as {
      success?: boolean
      error?: string
      message?: string
      data?: PlaygroundResult
    }
    if (raw?.success === false) {
      pgError.value = raw.error || raw.message || t('datacenter.runFailed')
      return
    }
    const payload = raw?.data ?? (resp as unknown as PlaygroundResult)
    if (!payload || !Array.isArray(payload.columns)) {
      pgError.value = raw?.error || raw?.message || t('datacenter.runFailed')
      return
    }
    pgResult.value = {
      ...payload,
      tables: Array.isArray(payload.tables) ? payload.tables : [],
      columns: Array.isArray(payload.columns) ? payload.columns : [],
      rows: Array.isArray(payload.rows) ? payload.rows : [],
    }
  } catch (err: any) {
    // 静态检查器 / 问题守卫的拒绝原因要原样给管理员看（A23/A24 的可见证据）。
    pgError.value = err?.message || err?.error || t('datacenter.runFailed')
  } finally {
    pgLoading.value = false
  }
}

const columns = computed(() => [
  // 任务175/P2：名称列加宽到 240，长数据源名不再折成三四行。
  { colKey: 'name', title: t('externalDataSources.name'), width: 240 },
  // 任务175/P2：目标列改为 driver · host:port 后更短，宽度同步收一点。
  { colKey: 'target', title: t('externalDataSources.target'), width: 240 },
  { colKey: 'status', title: t('externalDataSources.status'), width: 200 },
  { colKey: 'whitelist', title: t('externalDataSources.whitelist'), width: 160 },
  // 用本命名空间下的 key：common.actions 在本仓库并不存在，
  // 用了会在表头直接显示 "common.actions" 原文。
  { colKey: 'actions', title: t('externalDataSources.actions'), width: 420 }
])

function formatDate(value?: string) {
  if (!value) return '-'
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? value : d.toLocaleString()
}

async function load() {
  if (!targetTenantId.value) return
  loading.value = true
  try {
    const resp = await listExternalDataSources(targetTenantId.value, tenantRequestConfig.value)
    rows.value = resp.data || []
    if (typeof resp.demo_seed_enabled === 'boolean') {
      demoSeedEnabled.value = resp.demo_seed_enabled
    }
    await refreshStats()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('externalDataSources.loadFailed'))
  } finally {
    loading.value = false
  }
}

// ---------------------------------------------------------------- 新建/编辑

const formVisible = ref(false)
const editing = ref<ExternalDataSource | null>(null)
const saving = ref(false)
const form = ref<ExternalDataSourceInput>(emptyForm())

const DEFAULT_PORT_BY_DRIVER: Record<string, number> = {
  mysql: 3306,
  postgres: 5432,
  sqlserver: 1433,
}

function emptyForm(): ExternalDataSourceInput {
  return {
    name: '',
    driver: 'mysql',
    host: '',
    port: 3306,
    database_name: '',
    username: '',
    password: '',
    tls_mode: ''
  }
}

function handleDriverChange(nextDriver: unknown) {
  const driverKey = String(nextDriver || 'mysql')
  const defaultPorts = new Set(Object.values(DEFAULT_PORT_BY_DRIVER))
  if (!form.value.port || defaultPorts.has(Number(form.value.port))) {
    form.value.port = DEFAULT_PORT_BY_DRIVER[driverKey] || 3306
  }
}

function openCreate() {
  if (!isCompanyAdmin.value) return
  editing.value = null
  form.value = emptyForm()
  formVisible.value = true
}

function openEdit(row: ExternalDataSource) {
  if (!isCompanyAdmin.value) return
  editing.value = row
  form.value = {
    name: row.name,
    driver: row.driver,
    host: row.host,
    port: row.port,
    database_name: row.database_name,
    username: row.username,
    password: '', // 留空 = 不修改
    tls_mode: row.tls_mode
  }
  formVisible.value = true
}

async function save() {
  if (!isCompanyAdmin.value) return
  if (!form.value.name || !form.value.host || !form.value.username) {
    MessagePlugin.warning(t('externalDataSources.requiredFields'))
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      await updateExternalDataSource(targetTenantId.value, editing.value.id, form.value, tenantRequestConfig.value)
    } else {
      await createExternalDataSource(targetTenantId.value, form.value, tenantRequestConfig.value)
    }
    formVisible.value = false
    MessagePlugin.success(t('common.saved'))
    await load()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('externalDataSources.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function remove(row: ExternalDataSource) {
  if (!isCompanyAdmin.value) return
  try {
    await deleteExternalDataSource(targetTenantId.value, row.id, tenantRequestConfig.value)
    MessagePlugin.success(t('externalDataSources.deleted'))
    await load()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('externalDataSources.deleteFailed'))
  }
}

// ---------------------------------------------------------------- 测试/启用

const testVisible = ref(false)
const testResult = ref<ExternalDBTestResult | null>(null)

async function runTest(row: ExternalDataSource) {
  if (!isCompanyAdmin.value) return
  try {
    const resp = await testExternalDataSource(targetTenantId.value, row.id, tenantRequestConfig.value)
    testResult.value = resp
    testVisible.value = true
    await load()
  } catch (err: any) {
    // 连接失败/可写账号会走错误响应，同样要把结论展示出来
    testResult.value = {
      success: false,
      read_only: false,
      evidence: [],
      reason: err?.message || t('externalDataSources.testFailed')
    }
    testVisible.value = true
    await load()
  }
}

async function toggleEnabled(row: ExternalDataSource, enabled: boolean) {
  if (!isCompanyAdmin.value) return
  try {
    if (enabled) {
      await enableExternalDataSource(targetTenantId.value, row.id, tenantRequestConfig.value)
    } else {
      await disableExternalDataSource(targetTenantId.value, row.id, tenantRequestConfig.value)
    }
    await load()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('externalDataSources.toggleFailed'))
  }
}

async function runScan(row: ExternalDataSource) {
  if (!isCompanyAdmin.value) return
  try {
    const resp = await scanExternalDBSchema(targetTenantId.value, row.id, tenantRequestConfig.value)
    MessagePlugin.success(
      t('externalDataSources.scanDone', [String(resp.tables), String(resp.columns)])
    )
    await load()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('externalDataSources.scanFailed'))
  }
}

// ---------------------------------------------------------------- 白名单

const whitelistVisible = ref(false)
const whitelistLoading = ref(false)
const whitelistID = ref('')
const whitelistName = ref('')
const tables = ref<ExternalDBTable[]>([])
const cols = ref<ExternalDBColumn[]>([])
// 展开哪些表的列配置。默认全收起：上百张表全展开会一次渲染上千个输入框。
const expandedColumns = reactive<Record<string, boolean>>({})

const tableColumns = computed(() => [
  { colKey: 'enabled', title: t('externalDataSources.allow'), width: 90 },
  { colKey: 'table_name', title: t('externalDataSources.tableName'), width: 200 },
  { colKey: 'table_comment', title: t('externalDataSources.tableComment'), width: 180 },
  { colKey: 'columns', title: t('externalDataSources.columnMeta'), width: 420 }
])

// 每张表的列数（一次聚合，避免每行都过滤整份列表）
const columnCounts = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = {}
  for (const c of cols.value) {
    counts[c.table_name] = (counts[c.table_name] || 0) + 1
  }
  return counts
})

function columnsOf(tableName: string) {
  return cols.value.filter(c => c.table_name === tableName)
}

function toggleColumns(tableName: string) {
  expandedColumns[tableName] = !expandedColumns[tableName]
}

async function openWhitelist(row: ExternalDataSource) {
  whitelistID.value = row.id
  whitelistName.value = row.name
  whitelistVisible.value = true
  // 换数据源时清掉上一份展开状态，避免同名表的展开态串台
  for (const key of Object.keys(expandedColumns)) delete expandedColumns[key]
  await loadWhitelist()
}

async function loadWhitelist() {
  whitelistLoading.value = true
  try {
    const [tResp, cResp] = await Promise.all([
      listExternalDBTables(targetTenantId.value, whitelistID.value, tenantRequestConfig.value),
      listExternalDBColumns(targetTenantId.value, whitelistID.value, tenantRequestConfig.value)
    ])
    tables.value = tResp.data || []
    cols.value = cResp.data || []
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('externalDataSources.loadFailed'))
  } finally {
    whitelistLoading.value = false
  }
}

async function setTableEnabled(row: ExternalDBTable, enabled: boolean) {
  if (!isCompanyAdmin.value) return
  // 先本地翻转，失败再回滚：开关操作需要即时反馈
  const prev = row.enabled
  row.enabled = enabled
  try {
    await setExternalDBTableEnabled(targetTenantId.value, whitelistID.value, row.table_name, enabled, tenantRequestConfig.value)
    await refreshStats()
  } catch (err: any) {
    row.enabled = prev
    MessagePlugin.error(err?.message || t('externalDataSources.saveFailed'))
  }
}

async function setColumnBusinessName(col: ExternalDBColumn, value: string) {
  if (!isCompanyAdmin.value) return
  if (value === col.business_name) return
  try {
    await updateExternalDBColumnMeta(targetTenantId.value, whitelistID.value, col.table_name, col.column_name, {
      business_name: value,
      sensitive: col.sensitive
    }, tenantRequestConfig.value)
    col.business_name = value
    await refreshStats()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('externalDataSources.saveFailed'))
  }
}

async function setColumnSensitive(col: ExternalDBColumn, value: boolean) {
  if (!isCompanyAdmin.value) return
  const prev = col.sensitive
  col.sensitive = value
  try {
    await updateExternalDBColumnMeta(targetTenantId.value, whitelistID.value, col.table_name, col.column_name, {
      business_name: col.business_name,
      sensitive: value
    }, tenantRequestConfig.value)
    await refreshStats()
  } catch (err: any) {
    col.sensitive = prev
    MessagePlugin.error(err?.message || t('externalDataSources.saveFailed'))
  }
}

watch(targetTenantId, () => {
  void load()
})

onMounted(load)
</script>

<style scoped>
.ext-ds-page {
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  width: 100%;
  overflow-y: auto;
  padding: var(--app-space-5) 28px var(--app-space-8);
  box-sizing: border-box;
  background: var(--app-surface-page, var(--td-bg-color-page));
}
.ext-ds-header,
.ext-ds-stats,
.ext-ds-alert {
  max-width: 1360px;
  margin-left: auto;
  margin-right: auto;
}
.ext-ds-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}
.ext-ds-header__actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
/* 任务124：数据中台概览指标卡 */
.ext-ds-stats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}
.ext-ds-stat {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}
.ext-ds-stat__value {
  font-size: var(--app-text-xl);
  font-weight: 600;
  color: var(--td-brand-color);
}
.ext-ds-stat__label {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}
/* 任务124：问数试运行抽屉 */
.pg-wrap {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.pg-hint {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}
.pg-samples {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
}
.pg-input {
  display: flex;
  gap: 8px;
  align-items: center;
}
.pg-error {
  margin-top: 8px;
}
.pg-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  margin-bottom: 8px;
}
.pg-table-wrap {
  overflow-x: auto;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
}
.pg-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--app-text-sm);
}
.pg-table th,
.pg-table td {
  padding: 8px 12px;
  text-align: left;
  border-bottom: 1px solid var(--td-component-stroke);
  white-space: nowrap;
}
.pg-table tbody tr:nth-child(even) {
  background: var(--td-bg-color-secondarycontainer);
}
.ext-ds-title {
  margin: 0 0 4px;
  font-size: var(--app-text-4xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}
.ext-ds-desc {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}
.ext-ds-alert {
  margin-bottom: 16px;
}
.ext-ds-name {
  display: flex;
  align-items: center;
  gap: 8px;
}
.ext-ds-name-text {
  font-weight: 500;
}
.ext-ds-driver {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  text-transform: uppercase;
}
.ext-ds-target {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  word-break: break-all;
}
.ext-ds-status {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.ext-ds-error {
  margin-top: 4px;
  font-size: var(--app-text-sm);
  color: var(--td-error-color);
  word-break: break-all;
}
.ext-ds-muted {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-md);
}
.ext-ds-scanned {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}
.ext-ds-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.ext-ds-form-row {
  display: flex;
  gap: 12px;
}
.ext-ds-form-host {
  flex: 1;
}
.ext-ds-form-port {
  width: 140px;
}
.ext-ds-evidence {
  margin: 12px 0 0;
  padding-left: 20px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}
.ext-ds-cols {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 240px;
  overflow-y: auto;
}
.ext-ds-col {
  display: flex;
  align-items: center;
  gap: 8px;
}
.ext-ds-col-name {
  min-width: 110px;
  font-size: var(--app-text-sm);
}
.ext-ds-col-type {
  min-width: 70px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}
.ext-ds-col-business {
  flex: 1;
}
</style>
