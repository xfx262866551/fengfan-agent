<template>
  <!--
    任务148/A74：容灾模型池管理（仅公司管理员）。
    挂载在「设置 → 模型管理」下方，与模型列表同一页，避免再开一级菜单。
  -->
  <div class="pool-settings">
    <div class="pool-header">
      <div>
        <h2 class="pool-title">{{ t('modelPool.title') }}</h2>
        <p class="pool-desc">{{ t('modelPool.description') }}</p>
      </div>
      <t-button theme="primary" @click="openCreate">
        <template #icon><AddIcon /></template>
        {{ t('modelPool.createAction') }}
      </t-button>
    </div>

    <div class="pool-type-tabs">
      <t-radio-group v-model="activeType" variant="default-filled" size="small">
        <t-radio-button v-for="opt in typeOptions" :key="opt.value" :value="opt.value">
          {{ opt.label }}
        </t-radio-button>
      </t-radio-group>
    </div>

    <t-loading :loading="loading" size="small">
      <t-empty v-if="pools.length === 0" :description="t('modelPool.empty')" />

      <div v-for="pool in pools" :key="pool.id" class="pool-card">
        <div class="pool-card__head">
          <div class="pool-card__title-row">
            <h3 class="pool-card__title">{{ pool.name }}</h3>
            <t-tag v-if="pool.is_default" theme="success" variant="light" size="small">
              {{ t('modelPool.defaultBadge') }}
            </t-tag>
            <t-tag v-if="!pool.enabled" theme="warning" variant="light" size="small">
              {{ t('modelPool.disabledBadge') }}
            </t-tag>
            <t-tag theme="primary" variant="outline" size="small">{{ pool.model_type }}</t-tag>
          </div>
          <div class="pool-card__actions">
            <t-button
              v-if="!pool.is_default"
              size="small"
              variant="text"
              @click="setDefaultPool(pool)"
            >
              {{ t('modelPool.setDefault') }}
            </t-button>
            <t-button size="small" variant="text" @click="togglePoolEnabled(pool)">
              {{ pool.enabled ? t('modelPool.disablePool') : t('modelPool.enablePool') }}
            </t-button>
            <t-button size="small" variant="text" @click="openEdit(pool)">
              {{ t('common.edit') }}
            </t-button>
            <t-button size="small" variant="text" :loading="healthLoading[pool.id]" @click="refreshHealth(pool.id)">
              {{ t('modelPool.refreshHealth') }}
            </t-button>
            <t-popconfirm :content="t('modelPool.deleteConfirm')" @confirm="removePool(pool.id)">
              <t-button size="small" variant="text" theme="danger">{{ t('common.delete') }}</t-button>
            </t-popconfirm>
          </div>
        </div>

        <p class="pool-card__meta">
          {{ t('modelPool.metaLine', {
            threshold: pool.failure_threshold,
            cooldown: pool.cooldown_seconds,
            strategy: pool.strategy,
          }) }}
        </p>

        <p class="pool-hint">{{ t('modelPool.priorityHint') }}</p>
        <!-- 成员表：priority 降序分组（10 主力 / 1 备用），weight 组内加权 -->
        <table class="pool-members">
          <thead>
            <tr>
              <th>{{ t('modelPool.columnModel') }}</th>
              <th class="num">{{ t('modelPool.columnPriority') }}</th>
              <th class="num">{{ t('modelPool.columnWeight') }}</th>
              <th>{{ t('modelPool.columnEnabled') }}</th>
              <th>{{ t('modelPool.columnHealth') }}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            <tr v-for="member in memberRows(pool.id)" :key="member.id">
              <td>
                <span class="pool-member__name">{{ modelLabel(member.model_id) }}</span>
                <span class="pool-member__id">{{ member.model_id }}</span>
              </td>
              <td class="num">
                <t-input-number
                  v-model="member.priority"
                  :min="1"
                  :max="100"
                  :step="1"
                  size="small"
                  class="pool-add-row__num"
                  @change="(val: any) => saveMemberField(pool.id, member, { priority: Number(val) })"
                />
              </td>
              <td class="num">
                <t-input-number
                  v-model="member.weight"
                  :min="1"
                  :max="100"
                  :step="1"
                  size="small"
                  class="pool-add-row__num"
                  @change="(val: any) => saveMemberField(pool.id, member, { weight: Number(val) })"
                />
              </td>
              <td>
                <t-switch
                  v-model="member.enabled"
                  size="small"
                  @change="(val: any) => saveMemberField(pool.id, member, { enabled: Boolean(val) })"
                />
              </td>
              <td>
                <span class="health-badge" :class="healthClass(pool.id, member.model_id)">
                  {{ healthLabel(pool.id, member.model_id) }}
                </span>
                <span
                  v-if="healthOf(pool.id, member.model_id)?.LastError"
                  class="health-error"
                  :title="healthOf(pool.id, member.model_id)?.LastError"
                >{{ healthOf(pool.id, member.model_id)?.LastError }}</span>
                <t-button
                  v-if="healthOf(pool.id, member.model_id)?.Cooling"
                  size="small"
                  variant="text"
                  @click="clearCooldown(pool.id, member.model_id)"
                >{{ t('modelPool.clearCooldown') }}</t-button>
              </td>
              <td class="num">
                <t-button size="small" variant="text" theme="danger" @click="removeMember(pool.id, member.id)">
                  {{ t('modelPool.removeMember') }}
                </t-button>
              </td>
            </tr>
            <tr v-if="memberRows(pool.id).length === 0">
              <td colspan="6" class="pool-members__empty">{{ t('modelPool.noMembers') }}</td>
            </tr>
          </tbody>
        </table>

        <!-- 加入成员：只列同类型、且尚未入池的模型 -->
        <div class="pool-add-row">
          <t-select
            v-model="addState[pool.id].modelId"
            :options="candidateOptions(pool)"
            :placeholder="t('modelPool.addMemberPlaceholder')"
            filterable
            clearable
            size="small"
            class="pool-add-row__select"
          />
          <t-input-number
            v-model="addState[pool.id].priority"
            :min="1"
            :max="100"
            :step="1"
            size="small"
            :title="t('modelPool.priorityHint')"
            class="pool-add-row__num"
          />
          <t-input-number
            v-model="addState[pool.id].weight"
            :min="1"
            :max="100"
            :step="1"
            size="small"
            :title="t('modelPool.columnWeight')"
            class="pool-add-row__num"
          />
          <t-button
            size="small"
            theme="primary"
            variant="outline"
            :disabled="!addState[pool.id].modelId"
            :loading="addingMember[pool.id]"
            @click="addMember(pool)"
          >{{ t('modelPool.addMember') }}</t-button>
        </div>

        <p v-if="pool.model_type === 'Embedding'" class="pool-hint">
          {{ t('modelPool.embeddingHint') }}
        </p>
      </div>
    </t-loading>

    <!-- 新建池 -->
    <t-dialog
      v-model:visible="createVisible"
      :header="t('modelPool.createAction')"
      :confirm-btn="t('common.confirm')"
      :cancel-btn="t('common.cancel')"
      :confirm-loading="creating"
      @confirm="submitCreate"
    >
      <div class="pool-form">
        <div class="pool-form__row">
          <label>{{ t('modelPool.formName') }}</label>
          <t-input v-model="createForm.name" :placeholder="t('modelPool.formNamePlaceholder')" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formType') }}</label>
          <t-select v-model="createForm.modelType" :options="typeOptions" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formStrategy') }}</label>
          <t-select v-model="createForm.strategy" :options="strategyOptions" />
        </div>
        <p class="pool-hint">{{ t('modelPool.priorityHint') }}</p>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formDefaultFor') }}</label>
          <t-input v-model="createForm.defaultFor" :placeholder="t('modelPool.formDefaultForPlaceholder')" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formDefault') }}</label>
          <t-switch v-model="createForm.isDefault" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formThreshold') }}</label>
          <t-input-number v-model="createForm.failureThreshold" :min="1" :max="10" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formCooldown') }}</label>
          <t-input-number v-model="createForm.cooldownSeconds" :min="10" :max="900" :step="10" />
        </div>
      </div>
    </t-dialog>

    <!-- 编辑池 -->
    <t-dialog
      v-model:visible="editVisible"
      :header="t('modelPool.editPool')"
      :confirm-btn="t('common.confirm')"
      :cancel-btn="t('common.cancel')"
      :confirm-loading="updatingPool"
      @confirm="submitEdit"
    >
      <div class="pool-form">
        <div class="pool-form__row">
          <label>{{ t('modelPool.formName') }}</label>
          <t-input v-model="editForm.name" :placeholder="t('modelPool.formNamePlaceholder')" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formStrategy') }}</label>
          <t-select v-model="editForm.strategy" :options="editStrategyOptions" />
        </div>
        <p class="pool-hint">{{ t('modelPool.priorityHint') }}</p>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formDefaultFor') }}</label>
          <t-input v-model="editForm.defaultFor" :placeholder="t('modelPool.formDefaultForPlaceholder')" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formDefault') }}</label>
          <t-switch v-model="editForm.isDefault" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formEnabled') }}</label>
          <t-switch v-model="editForm.enabled" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formThreshold') }}</label>
          <t-input-number v-model="editForm.failureThreshold" :min="1" :max="10" />
        </div>
        <div class="pool-form__row">
          <label>{{ t('modelPool.formCooldown') }}</label>
          <t-input-number v-model="editForm.cooldownSeconds" :min="5" :max="900" :step="5" />
        </div>
      </div>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { AddIcon } from 'tdesign-icons-vue-next'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import {
  addPoolMember as addPoolMemberAPI,
  clearPoolMemberCooldown,
  createModelPool,
  deleteModelPool,
  getPoolHealth,
  listModelPools,
  listPoolMembers,
  removePoolMember,
  updateModelPool,
  updatePoolMember,
  type ModelPool,
  type ModelPoolMember,
  type ModelPoolMemberHealth,
  type ModelPoolType,
} from '@/api/model-pool'
import type { ModelConfig } from '@/api/model'

const props = defineProps<{
  /** 全部模型（含各类型），用于成员名称展示与候选过滤。 */
  models: ModelConfig[]
}>()

const { t } = useI18n()
const authStore = useAuthStore()

const rootPoolRequestConfig = computed(() =>
  authStore.isCompanyAdmin &&
  authStore.companyRootTenantId &&
  Number(authStore.companyRootTenantId) !== Number(authStore.effectiveTenantId)
    ? { headers: { 'X-Tenant-ID': String(authStore.companyRootTenantId) } }
    : undefined,
)

const typeOptions = computed<Array<{ value: ModelPoolType; label: string }>>(() => [
  { value: 'KnowledgeQA', label: t('modelPool.types.chat') },
  { value: 'Embedding', label: t('modelPool.types.embedding') },
  { value: 'Rerank', label: t('modelPool.types.rerank') },
  { value: 'VLLM', label: t('modelPool.types.vllm') },
  { value: 'ASR', label: t('modelPool.types.asr') },
  { value: 'ImageGen', label: t('modelPool.types.imageGen') },
])

const strategyOptions = computed<Array<{ value: string; label: string }>>(() => [
  { value: 'priority_weighted', label: t('modelPool.strategies.priorityWeighted') },
])

const editStrategyOptions = computed<Array<{ value: string; label: string }>>(() => {
  const base = strategyOptions.value
  const current = editForm.strategy.trim()
  if (current && !base.some((o) => o.value === current)) {
    return [...base, { value: current, label: current }]
  }
  return base
})

const activeType = ref<ModelPoolType>('KnowledgeQA')
const loading = ref(false)
const pools = ref<ModelPool[]>([])
const membersByPool = reactive<Record<string, ModelPoolMember[]>>({})
const healthByPool = reactive<Record<string, ModelPoolMemberHealth[]>>({})
const healthLoading = reactive<Record<string, boolean>>({})
const addingMember = reactive<Record<string, boolean>>({})
const addState = reactive<Record<string, { modelId: string; priority: number; weight: number }>>({})

const createVisible = ref(false)
const creating = ref(false)
const createForm = reactive({
  name: '',
  modelType: 'KnowledgeQA' as ModelPoolType,
  strategy: 'priority_weighted',
  defaultFor: '',
  isDefault: false,
  failureThreshold: 2,
  cooldownSeconds: 60,
})

const editVisible = ref(false)
const updatingPool = ref(false)
const editForm = reactive({
  id: '',
  name: '',
  strategy: 'priority_weighted',
  defaultFor: '',
  isDefault: false,
  enabled: true,
  failureThreshold: 2,
  cooldownSeconds: 60,
})

function ensureAddState(poolId: string) {
  if (!addState[poolId]) addState[poolId] = { modelId: '', priority: 10, weight: 1 }
}

/** 模型展示名：优先 display_name，其次 name。 */
function modelLabel(modelId: string): string {
  const m = props.models.find((x) => x.id === modelId)
  return m?.display_name?.trim() || m?.name || modelId
}

function memberRows(poolId: string): ModelPoolMember[] {
  return (membersByPool[poolId] || []).slice().sort((a, b) => b.priority - a.priority || b.weight - a.weight)
}

/**
 * 候选成员：类型与池一致、且当前不在池内。
 * Embedding 的「同款同维」由后端强校验（不一致 400），前端不重复实现同一判定，
 * 避免两处规则漂移。
 */
function candidateOptions(pool: ModelPool) {
  const taken = new Set((membersByPool[pool.id] || []).map((m) => m.model_id))
  return props.models
    .filter((m) => m.type === pool.model_type && m.id && !taken.has(m.id))
    .map((m) => ({
      value: m.id as string,
      label: `${m.display_name?.trim() || m.name} · ${m.parameters?.provider || m.source}`,
    }))
}

function healthOf(poolId: string, modelId: string): ModelPoolMemberHealth | undefined {
  return (healthByPool[poolId] || []).find((h) => h.model_id === modelId)
}

function healthClass(poolId: string, modelId: string): string {
  const h = healthOf(poolId, modelId)
  if (!h) return 'health-badge--unknown'
  return h.Cooling ? 'health-badge--hot' : 'health-badge--ok'
}

function healthLabel(poolId: string, modelId: string): string {
  const h = healthOf(poolId, modelId)
  if (!h) return t('modelPool.healthUnknown')
  if (h.Cooling) return t('modelPool.healthCooling')
  if (h.ConsecutiveFailures > 0) return t('modelPool.healthDegraded', { count: h.ConsecutiveFailures })
  return t('modelPool.healthOk')
}

async function loadPools() {
  loading.value = true
  try {
    const res = await listModelPools(activeType.value, rootPoolRequestConfig.value)
    pools.value = res.data || []
    await Promise.all(
      pools.value.map(async (p) => {
        ensureAddState(p.id)
        const [members, health] = await Promise.all([
          listPoolMembers(p.id, rootPoolRequestConfig.value).then((r) => r.data || []).catch(() => []),
          getPoolHealth(p.id, rootPoolRequestConfig.value).then((r) => r.data || []).catch(() => []),
        ])
        membersByPool[p.id] = members
        healthByPool[p.id] = health
        // 服务端刚返回的就是权威状态，重置每个成员的「已保存」基线，
        // 否则失败回滚后 loadPools 拿到新值，基线仍停在旧值会导致误判。
        members.forEach((m) => rememberMemberSaved(m))
      }),
    )
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.loadFailed'))
    pools.value = []
  } finally {
    loading.value = false
  }
}

async function refreshHealth(poolId: string) {
  healthLoading[poolId] = true
  try {
    const res = await getPoolHealth(poolId, rootPoolRequestConfig.value)
    healthByPool[poolId] = res.data || []
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.loadFailed'))
  } finally {
    healthLoading[poolId] = false
  }
}

function openCreate() {
  createForm.name = ''
  createForm.modelType = activeType.value
  createForm.strategy = 'priority_weighted'
  createForm.defaultFor = ''
  createForm.isDefault = false
  createForm.failureThreshold = 2
  createForm.cooldownSeconds = 60
  createVisible.value = true
}

async function submitCreate() {
  if (!createForm.name.trim()) {
    MessagePlugin.warning(t('modelPool.formNameRequired'))
    return
  }
  creating.value = true
  try {
    await createModelPool({
      name: createForm.name.trim(),
      model_type: createForm.modelType,
      strategy: createForm.strategy || 'priority_weighted',
      default_for: createForm.defaultFor.trim() || undefined,
      is_default: createForm.isDefault,
      failure_threshold: createForm.failureThreshold,
      cooldown_seconds: createForm.cooldownSeconds,
    }, rootPoolRequestConfig.value)
    MessagePlugin.success(t('modelPool.created'))
    createVisible.value = false
    activeType.value = createForm.modelType
    await loadPools()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.createFailed'))
  } finally {
    creating.value = false
  }
}

async function removePool(poolId: string) {
  try {
    await deleteModelPool(poolId, rootPoolRequestConfig.value)
    MessagePlugin.success(t('modelPool.deleted'))
    await loadPools()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.deleteFailed'))
  }
}

function openEdit(pool: ModelPool) {
  editForm.id = pool.id
  editForm.name = pool.name
  editForm.strategy = pool.strategy || 'priority_weighted'
  editForm.defaultFor = pool.default_for || ''
  editForm.isDefault = pool.is_default
  editForm.enabled = pool.enabled
  editForm.failureThreshold = pool.failure_threshold
  editForm.cooldownSeconds = pool.cooldown_seconds
  editVisible.value = true
}

async function submitEdit() {
  if (!editForm.name.trim()) {
    MessagePlugin.warning(t('modelPool.formNameRequired'))
    return
  }
  updatingPool.value = true
  try {
    await updateModelPool(editForm.id, {
      name: editForm.name.trim(),
      strategy: editForm.strategy || 'priority_weighted',
      is_default: editForm.isDefault,
      default_for: editForm.defaultFor.trim(),
      enabled: editForm.enabled,
      failure_threshold: editForm.failureThreshold,
      cooldown_seconds: editForm.cooldownSeconds,
    }, rootPoolRequestConfig.value)
    MessagePlugin.success(t('modelPool.updated'))
    editVisible.value = false
    await loadPools()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.updateFailed'))
  } finally {
    updatingPool.value = false
  }
}

async function setDefaultPool(pool: ModelPool) {
  try {
    await updateModelPool(pool.id, { is_default: true }, rootPoolRequestConfig.value)
    MessagePlugin.success(t('modelPool.updated'))
    await loadPools()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.updateFailed'))
  }
}

async function togglePoolEnabled(pool: ModelPool) {
  try {
    await updateModelPool(pool.id, { enabled: !pool.enabled }, rootPoolRequestConfig.value)
    MessagePlugin.success(t('modelPool.updated'))
    await loadPools()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.updateFailed'))
  }
}

// 每个成员最近一次「已确认写入成功」的值。
//
// 为什么需要：输入框改成 v-model 之后，用户一按 +/- 就把 member.priority 改了，
// 再拿它跟 patchFields 比较永远相等，防重复判断会失效。这里单独记住服务端
// 确认过的值，用它做比较——只有真正偏离已保存状态时才发请求。
const savedMemberFields = reactive<Record<string, { priority: number; weight: number; enabled: boolean }>>({})

// 同一成员的在途保存请求。快速连点时后一次点击等前一次完成，
// 避免乱序响应把界面数值覆盖回旧值（表现为「点了没变化」）。
const pendingMemberSaves = new Map<string, Promise<void>>()

function rememberMemberSaved(member: ModelPoolMember) {
  savedMemberFields[member.id] = {
    priority: member.priority,
    weight: member.weight,
    enabled: member.enabled,
  }
}

async function saveMemberField(
  poolId: string,
  member: ModelPoolMember,
  patchFields: { priority?: number; weight?: number; enabled?: boolean },
) {
  // 同步阶段先做一次快速判断：值没变就立刻返回，避免用户点了个已经
  // 在边界上的按钮时还要等一拍。
  const saved = savedMemberFields[member.id]
  const baseline = saved ?? {
    priority: member.priority,
    weight: member.weight,
    enabled: member.enabled,
  }
  const nextPriority = patchFields.priority ?? baseline.priority
  const nextWeight = patchFields.weight ?? baseline.weight
  const nextEnabled = patchFields.enabled ?? baseline.enabled
  if (
    nextPriority === baseline.priority &&
    nextWeight === baseline.weight &&
    nextEnabled === baseline.enabled
  ) {
    return
  }

  // 同一成员同时只允许一个在途请求：快速连点时后一次点击会等待前一次完成，
  // 避免乱序响应把界面数值覆盖回旧值（表现为「点了没变化」）。
  const pending = pendingMemberSaves.get(member.id)
  if (pending) {
    await pending.catch(() => undefined)
  }

  // 注意：baseline 必须在 await 之后再取。等待期间前一个请求可能已经成功并
  // 刷新了 savedMemberFields，用 await 之前的旧基线算 committed 会把前一次的
  // 成果覆盖掉。
  const current = savedMemberFields[member.id] ?? {
    priority: member.priority,
    weight: member.weight,
    enabled: member.enabled,
  }

  // 等待结束后重新判断是否还有实际变化：等前一次请求落盘时，用户可能已经把
  // 值改回原样了，这种情况不该再发一次请求。
  const afterPriority = patchFields.priority ?? current.priority
  const afterWeight = patchFields.weight ?? current.weight
  const afterEnabled = patchFields.enabled ?? current.enabled
  if (
    afterPriority === current.priority &&
    afterWeight === current.weight &&
    afterEnabled === current.enabled
  ) {
    return
  }

  // 本次提交的完整状态：未出现在 patchFields 里的字段沿用当前基线，
  // 这样一次只改 weight 时不会把 priority 的基线也刷新掉。
  const committed = {
    priority: afterPriority,
    weight: afterWeight,
    enabled: afterEnabled,
  }

  const task = (async () => {
    await updatePoolMember(poolId, member.id, patchFields, rootPoolRequestConfig.value)
    // 基线只记录本次请求真正提交的值。不能在这里展开 member —— 等待期间
    // 用户可能又点了 +/-，member 上已是最新值，把它当基线会让下一次比较
    // 认为「没有变化」而丢掉这次改动。
    savedMemberFields[member.id] = { ...committed }
  })()
  pendingMemberSaves.set(member.id, task)

  try {
    await task
    MessagePlugin.success(t('modelPool.memberUpdated'))
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.memberUpdateFailed'))
    await loadPools()
  } finally {
    if (pendingMemberSaves.get(member.id) === task) {
      pendingMemberSaves.delete(member.id)
    }
  }
}

async function addMember(pool: ModelPool) {
  const state = addState[pool.id]
  if (!state?.modelId) return
  addingMember[pool.id] = true
  try {
    await addPoolMemberAPI(pool.id, {
      model_id: state.modelId,
      priority: state.priority,
      weight: state.weight,
    }, rootPoolRequestConfig.value)
    MessagePlugin.success(t('modelPool.memberAdded'))
    state.modelId = ''
    state.priority = 10
    state.weight = 1
    await loadPools()
  } catch (err: any) {
    // Embedding 同款同维失败会返回 400，这里原样透出可读文案。
    MessagePlugin.error(err?.message || t('modelPool.memberAddFailed'))
  } finally {
    addingMember[pool.id] = false
  }
}

async function removeMember(poolId: string, memberId: string) {
  try {
    await removePoolMember(poolId, memberId, rootPoolRequestConfig.value)
    MessagePlugin.success(t('modelPool.memberRemoved'))
    await loadPools()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.memberRemoveFailed'))
  }
}

async function clearCooldown(poolId: string, modelId: string) {
  try {
    await clearPoolMemberCooldown(poolId, modelId, rootPoolRequestConfig.value)
    MessagePlugin.success(t('modelPool.cooldownCleared'))
    await refreshHealth(poolId)
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('modelPool.clearCooldownFailed'))
  }
}

watch(activeType, loadPools)
onMounted(loadPools)
function selectType(type: ModelPoolType) {
  if (activeType.value === type) {
    void loadPools()
  } else {
    activeType.value = type
  }
}
defineExpose({ reload: loadPools, selectType })
</script>

<style scoped>
.pool-settings {
  margin-top: var(--app-space-lg);
  padding-top: var(--app-space-lg);
  border-top: 1px solid var(--td-component-stroke);
}

.pool-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--app-space-md);
}

.pool-title {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.pool-desc {
  margin: 4px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.pool-type-tabs {
  margin: var(--app-space-md) 0;
}

.pool-card {
  padding: var(--app-space-md);
  margin-bottom: var(--app-space-md);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
}

.pool-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.pool-card__title-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pool-card__title {
  margin: 0;
  font-size: var(--app-text-md);
  font-weight: 600;
}

.pool-card__meta {
  margin: 6px 0 var(--app-space-sm);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.pool-members {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--app-text-sm);
}

.pool-members th,
.pool-members td {
  padding: 8px;
  text-align: left;
  border-bottom: 1px solid var(--td-component-stroke);
}

.pool-members th.num,
.pool-members td.num {
  text-align: right;
  width: 72px;
}

.pool-members__empty {
  text-align: center;
  color: var(--td-text-color-placeholder);
}

.pool-member__name {
  display: block;
  color: var(--td-text-color-primary);
}

.pool-member__id {
  display: block;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.health-badge {
  display: inline-block;
  padding: 0 6px;
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-xs);
}

.health-badge--ok {
  color: var(--td-success-color);
  background: var(--td-success-color-light);
}

.health-badge--hot {
  color: var(--td-error-color);
  background: var(--td-error-color-light);
}

.health-badge--unknown {
  color: var(--td-text-color-placeholder);
  background: var(--td-bg-color-secondarycontainer);
}

.health-error {
  display: block;
  margin-top: 2px;
  max-width: 320px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.pool-add-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: var(--app-space-sm);
}

.pool-add-row__select {
  flex: 1;
  min-width: 0;
}

.pool-add-row__num {
  width: 88px;
}

.pool-hint {
  margin: 6px 0 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.pool-form__row {
  display: flex;
  align-items: center;
  gap: var(--app-space-md);
  margin-bottom: var(--app-space-sm);
}

.pool-form__row label {
  width: 120px;
  flex-shrink: 0;
  color: var(--td-text-color-secondary);
}
</style>
