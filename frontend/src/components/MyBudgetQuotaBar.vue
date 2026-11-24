<template>
  <div v-if="shouldRender" class="my-budget-bar" :class="[`is-${overallStatus}`, { 'is-compact': compact }]">
    <div class="my-budget-bar__main">
      <t-icon name="chart-pie" size="14px" class="my-budget-bar__icon" />
      <span class="my-budget-bar__title">{{ t('finopsBudget.myQuotaTitle') }}</span>
      <template v-if="status?.has_quota && primaryQuota">
        <span class="my-budget-bar__metric">
          <template v-if="primaryQuota.monthly_token_limit > 0">
            {{ tokensToDisplay(primaryQuota.used_tokens) }} / {{ tokensToDisplay(primaryQuota.monthly_token_limit) }} tok
          </template>
          <template v-if="primaryQuota.monthly_token_limit > 0 && primaryQuota.monthly_cost_limit_micros > 0"> · </template>
          <template v-if="primaryQuota.monthly_cost_limit_micros > 0">
            {{ microsToYuanText(primaryQuota.used_cost_micros) }} / {{ microsToYuanText(primaryQuota.monthly_cost_limit_micros) }}
          </template>
        </span>
        <span class="my-budget-bar__pct">{{ status.highest_percent }}%</span>
        <t-tag v-if="status.overall_status !== 'normal'" size="small" variant="light" :theme="statusTagTheme">
          {{ statusTagLabel }}
        </t-tag>
      </template>
      <template v-else>
        <span class="my-budget-bar__unlimited">{{ t('finopsBudget.unlimitedLabel') }}</span>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import {
  getMyBudgetStatus,
  microsToYuanText,
  tokensToDisplay,
  type MyBudgetStatusResult,
} from '@/api/budget-quota'

const props = withDefaults(defineProps<{
  showUnlimited?: boolean
  compact?: boolean
}>(), {
  showUnlimited: false,
  compact: false,
})

const { t } = useI18n()
const authStore = useAuthStore()

const status = ref<MyBudgetStatusResult | null>(null)

const activeTenantId = computed(
  () => authStore.selectedTenantId ?? authStore.user?.tenant_id ?? authStore.tenant?.id ?? null,
)

const overallStatus = computed(() => status.value?.overall_status || 'unlimited')

const primaryQuota = computed(() => {
  const list = status.value?.quotas || []
  if (!list.length) return null
  return list.reduce((best, cur) => (cur.usage_percent >= best.usage_percent ? cur : best), list[0])
})

const shouldRender = computed(() => {
  if (!authStore.isLoggedIn) return false
  if (status.value?.has_quota) return true
  return props.showUnlimited && status.value !== null
})

const statusTagTheme = computed<'danger' | 'warning' | 'default'>(() => {
  if (overallStatus.value === 'exceeded') return 'danger'
  if (overallStatus.value === 'warning') return 'warning'
  return 'default'
})

const statusTagLabel = computed(() => {
  if (overallStatus.value === 'exceeded') {
    if (status.value?.effective_action === 'block') return t('finopsBudget.actionBlock')
    if (status.value?.effective_action === 'downgrade_pool') return t('finopsBudget.actionDowngradePool')
    return t('finopsBudget.statusExceeded')
  }
  return t('finopsBudget.statusWarning')
})

async function refresh() {
  const tid = activeTenantId.value
  if (!tid || !authStore.isLoggedIn) return
  try {
    const resp = await getMyBudgetStatus(tid)
    status.value = resp?.data ?? null
  } catch {
    status.value = null
  }
}

const onBudgetEvent = () => { void refresh() }

watch(activeTenantId, () => { void refresh() })

onMounted(() => {
  void refresh()
  if (typeof window !== 'undefined') {
    window.addEventListener('weknora:budget-updated', onBudgetEvent)
  }
})

onUnmounted(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener('weknora:budget-updated', onBudgetEvent)
  }
})

defineExpose({ refresh })
</script>

<style scoped lang="less">
.my-budget-bar {
  display: flex;
  align-items: center;
  padding: 6px 12px;
  margin-bottom: 8px;
  border-radius: var(--app-radius-sm);
  border: 1px solid var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);

  &.is-warning {
    border-color: var(--td-warning-color);
    background: var(--td-warning-color-light);
  }

  &.is-exceeded {
    border-color: var(--td-error-color);
    background: var(--td-error-color-light);
  }

  &.is-compact {
    margin: 4px 10px 6px;
    padding: 5px 8px;
  }
}

.my-budget-bar__main {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  width: 100%;
}

.my-budget-bar__icon {
  color: var(--td-brand-color);
  flex-shrink: 0;
}

.my-budget-bar__title {
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.my-budget-bar__metric,
.my-budget-bar__unlimited {
  color: var(--td-text-color-secondary);
}

.my-budget-bar__pct {
  margin-left: auto;
  font-weight: 600;
  color: var(--td-text-color-primary);
}
</style>
