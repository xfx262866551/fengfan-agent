<template>
  <div class="health-overview">
    <div class="health-overview__head">
      <div>
        <h2 class="health-overview__title">{{ t('healthOverview.title') }}</h2>
        <p class="health-overview__subtitle">{{ t('healthOverview.subtitle') }}</p>
      </div>
      <div v-if="!forbidden && overview" class="health-overview__actions">
        <t-tag
          v-if="overview"
          size="medium"
          variant="light"
          :theme="statusTagTheme(overview.overall_status)"
        >
          {{ t(`healthOverview.status.${overview.overall_status}`) }}
        </t-tag>
        <span v-if="overview?.checked_at" class="health-overview__time">
          {{ t('healthOverview.checkedAt', { time: formatTime(overview.checked_at) }) }}
        </span>
        <t-button
          theme="primary"
          variant="outline"
          size="small"
          :loading="probing"
          @click="runProbe"
        >
          <template #icon><t-icon name="refresh" /></template>
          {{ t('healthOverview.reprobeBtn') }}
        </t-button>
      </div>
    </div>

    <div v-if="forbidden" class="health-overview__forbidden">
      <t-icon name="error-circle" size="36px" class="health-overview__forbidden-icon" />
      <h3 class="health-overview__forbidden-title">{{ t('healthOverview.forbiddenTitle') }}</h3>
      <p class="health-overview__forbidden-desc">{{ t('healthOverview.forbiddenDesc') }}</p>
    </div>

    <div v-else-if="loadError" class="health-overview__error" role="alert">
      <t-icon name="close-circle" size="36px" class="health-overview__error-icon" />
      <h3 class="health-overview__forbidden-title">{{ loadError }}</h3>
      <t-button
        theme="primary"
        variant="outline"
        size="small"
        :loading="loading"
        class="health-overview__retry-btn"
        @click="loadOverview"
      >
        <template #icon><t-icon name="refresh" /></template>
        {{ t('healthOverview.reprobeBtn') }}
      </t-button>
    </div>

    <div v-else class="health-overview__body">
      <t-alert
        theme="info"
        :message="t('healthOverview.redactionHint')"
        class="health-overview__alert"
      />

      <t-loading :loading="loading && !overview">
        <div class="health-overview__grid">
          <div
            v-for="item in components"
            :key="item.key"
            class="health-overview__card"
            :data-component-key="item.key"
          >
            <div class="health-overview__card-head">
              <div class="health-overview__card-title">{{ componentLabel(item.key, item.name) }}</div>
              <t-tag size="small" variant="light" :theme="statusTagTheme(item.status)">
                {{ t(`healthOverview.status.${item.status}`) }}
              </t-tag>
            </div>

            <div class="health-overview__metrics">
              <span class="health-overview__metric">
                {{ t('healthOverview.latencyLabel', { ms: item.latency_ms ?? 0 }) }}
              </span>
              <span v-if="item.key === 'model_pool' && item.details" class="health-overview__metric">
                {{
                  t('healthOverview.modelPoolSummary', {
                    pools: item.details.pool_count ?? 0,
                    healthy: item.details.healthy_members ?? 0,
                    cooling: item.details.cooling_members ?? 0,
                  })
                }}
              </span>
              <span v-if="item.key === 'vector_store' && item.details?.driver" class="health-overview__metric">
                {{ t('healthOverview.vectorDriverLabel', { driver: item.details.driver }) }}
              </span>
              <span v-if="item.key === 'external_datasources' && item.details" class="health-overview__metric">
                {{
                  t('healthOverview.externalDSSummary', {
                    healthy: item.details.healthy_count ?? 0,
                    total: item.details.enabled_count ?? 0,
                  })
                }}
              </span>
            </div>

            <div v-if="item.key === 'im_channels' && Array.isArray(item.details?.platforms)" class="health-overview__sublist">
              <t-tag
                v-for="plat in item.details.platforms"
                :key="plat.platform"
                size="small"
                variant="light"
                :theme="plat.configured ? 'success' : 'default'"
              >
                {{ imPlatformLabel(plat.platform) }} · {{ plat.configured ? t('healthOverview.configured') : t('healthOverview.notConfigured') }}
              </t-tag>
            </div>

            <div v-if="item.key === 'external_datasources' && Array.isArray(item.details?.sources) && item.details.sources.length" class="health-overview__sublist">
              <div v-for="src in item.details.sources" :key="src.id" class="health-overview__source-row">
                <span class="health-overview__source-name">{{ src.name }} ({{ src.driver }})</span>
                <t-tag size="small" variant="light" :theme="statusTagTheme(src.status)">
                  {{ t(`healthOverview.status.${src.status}`) }}
                </t-tag>
              </div>
            </div>

            <p
              v-if="item.message"
              class="health-overview__message"
              :class="{ 'health-overview__message--muted': item.status === 'unconfigured' }"
            >
              {{ localizedMessage(item.message) }}
            </p>
            <p v-else-if="item.status === 'unconfigured'" class="health-overview__message health-overview__message--muted">
              {{ t('healthOverview.notConfigured') }}
            </p>
            <p v-else-if="item.status === 'healthy'" class="health-overview__message health-overview__message--ok">
              {{ t('healthOverview.noIssues') }}
            </p>
          </div>
        </div>
      </t-loading>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  getHealthOverview,
  probeHealthOverview,
  type HealthComponentItem,
  type HealthComponentStatus,
  type HealthOverviewData,
} from '@/api/system/health'

const { t, te } = useI18n()

const loading = ref(false)
const probing = ref(false)
const forbidden = ref(false)
const loadError = ref<string | null>(null)
const overview = ref<HealthOverviewData | null>(null)

const components = computed<HealthComponentItem[]>(() => overview.value?.components ?? [])

function isForbiddenError(err: any): boolean {
  const status = err?.status ?? err?.response?.status
  return status === 403 || String(err?.message || '').includes('403')
}

function statusTagTheme(status: HealthComponentStatus): 'success' | 'warning' | 'danger' | 'default' {
  switch (status) {
    case 'healthy':
      return 'success'
    case 'degraded':
      return 'warning'
    case 'down':
      return 'danger'
    default:
      return 'default'
  }
}

function componentLabel(key: string, fallback: string): string {
  const fullKey = `healthOverview.components.${key}`
  return te(fullKey) ? t(fullKey) : fallback
}

// 任务175/P2：后端三个英文「未配置」诊断在本层映射成本地化文案。
// 刻意不改 Go 侧字符串——已有 Go 断言按英文字面匹配，改后端会连带打破。
const KNOWN_HEALTH_MESSAGES: Record<string, string> = {
  'docreader and mineru not configured': 'healthOverview.messageKeys.docreaderNotConfigured',
  'no IM channel credentials configured': 'healthOverview.messageKeys.imNotConfigured',
  'enabled IM channels missing credentials': 'healthOverview.messageKeys.imPartialCredentials',
  'redis client not configured': 'healthOverview.messageKeys.redisNotConfigured',
  'database not initialized': 'healthOverview.messageKeys.databaseNotInitialized',
  'RETRIEVE_DRIVER not set': 'healthOverview.messageKeys.retrieveDriverNotSet',
  'unsupported or unconfigured RETRIEVE_DRIVER': 'healthOverview.messageKeys.retrieveDriverUnsupported',
  'enabled model pools have zero active members': 'healthOverview.messageKeys.modelPoolEmpty',
  'all model pool members are cooling': 'healthOverview.messageKeys.modelPoolAllCooling',
  'some model pool members are cooling': 'healthOverview.messageKeys.modelPoolSomeCooling',
}

/** 已知英文诊断 → 本地化文案；未知（含脱敏后的错误原文）原样展示。 */
function localizedMessage(message?: string): string {
  if (!message) return ''
  const key = KNOWN_HEALTH_MESSAGES[message.trim()]
  if (key && te(key)) return t(key)
  return message
}

// IM 渠道标识 → 本地化名称。
const IM_PLATFORM_KEYS: Record<string, string> = {
  dingtalk: 'healthOverview.imPlatforms.dingtalk',
  feishu: 'healthOverview.imPlatforms.feishu',
  wecom: 'healthOverview.imPlatforms.wecom',
  email: 'healthOverview.imPlatforms.email',
}

function imPlatformLabel(platform?: string): string {
  if (!platform) return ''
  const key = IM_PLATFORM_KEYS[platform]
  if (key && te(key)) return t(key)
  return platform
}

function formatTime(iso?: string): string {
  if (!iso) return ''
  try {
    return new Date(iso).toLocaleString()
  } catch {
    return iso
  }
}

async function loadOverview() {
  loading.value = true
  forbidden.value = false
  loadError.value = null
  try {
    const res = await getHealthOverview()
    overview.value = res?.data ?? null
  } catch (err: any) {
    if (isForbiddenError(err)) {
      forbidden.value = true
    } else {
      loadError.value = t('healthOverview.loadFailed')
      MessagePlugin.error(t('healthOverview.loadFailed'))
    }
  } finally {
    loading.value = false
  }
}

async function runProbe() {
  probing.value = true
  loadError.value = null
  try {
    const res = await probeHealthOverview()
    overview.value = res?.data ?? null
    MessagePlugin.success(t('healthOverview.probeSuccess'))
  } catch (err: any) {
    if (isForbiddenError(err)) {
      forbidden.value = true
    } else {
      MessagePlugin.error(t('healthOverview.probeFailed'))
    }
  } finally {
    probing.value = false
  }
}

onMounted(loadOverview)
</script>

<style scoped>
.health-overview {
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  overflow-y: auto;
  padding: var(--app-space-5) 28px var(--app-space-8);
  box-sizing: border-box;
  background: var(--app-surface-page, var(--td-bg-color-page));
}

.health-overview__head {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--app-space-4);
  margin-bottom: var(--app-space-4);
}

.health-overview__title {
  margin: 0;
  font-size: var(--app-text-4xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.health-overview__subtitle {
  margin: var(--app-space-2) 0 0;
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
}

.health-overview__actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-3);
}

.health-overview__time {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.health-overview__alert {
  margin-bottom: var(--app-space-4);
}

.health-overview__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: var(--app-space-4);
}

.health-overview__card {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  min-width: 0;
  padding: var(--app-space-4);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

.health-overview__card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
}

.health-overview__card-title {
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.health-overview__metrics {
  display: flex;
  flex-wrap: wrap;
  gap: var(--app-space-3);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.health-overview__sublist {
  display: flex;
  flex-wrap: wrap;
  gap: var(--app-space-2);
}

.health-overview__source-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  gap: var(--app-space-2);
  font-size: var(--app-text-sm);
}

.health-overview__source-name {
  color: var(--td-text-color-primary);
  word-break: break-word;
}

.health-overview__message {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--td-error-color);
  word-break: break-word;
}

.health-overview__message--ok,
.health-overview__message--muted {
  color: var(--td-text-color-placeholder);
}

.health-overview__error {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-3);
  padding: var(--app-space-8) var(--app-space-6);
  text-align: center;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

.health-overview__error-icon {
  color: var(--td-error-color);
}

.health-overview__retry-btn {
  margin-top: var(--app-space-1);
}

.health-overview__forbidden {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: var(--app-space-8) var(--app-space-6);
  text-align: center;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

.health-overview__forbidden-icon {
  color: var(--td-warning-color);
  margin-bottom: var(--app-space-3);
}

.health-overview__forbidden-title {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.health-overview__forbidden-desc {
  margin: var(--app-space-2) 0 0;
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
}
</style>
