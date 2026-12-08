<template>
  <div class="model-settings">
    <div class="section-header">
      <div class="section-header__top">
        <div class="model-title">
          <h2>{{ $t('modelSettings.title') }}</h2>
          <t-popup placement="bottom-left" trigger="hover" show-arrow>
            <button type="button" class="model-title-help" :aria-label="$t('modelSettings.builtinModels.title')">
              <t-icon name="help-circle" size="16px" />
            </button>
            <template #content>
              <div class="builtin-models-hint" role="note">
                <p class="builtin-hint-label">{{ $t('modelSettings.builtinModels.title') }}</p>
                <p class="builtin-hint-text">
                  {{ $t(authStore.isSystemAdmin
                    ? 'modelSettings.builtinModels.descriptionAdmin'
                    : 'modelSettings.builtinModels.description') }}
                </p>
                <a class="doc-link" :href="docsUrl('models')" target="_blank"
                  rel="noopener noreferrer">
                  {{ $t('modelSettings.builtinModels.viewGuide') }}
                  <t-icon name="link" class="link-icon" />
                </a>
              </div>
            </template>
          </t-popup>
        </div>
        <div class="model-header-actions">
          <t-button
            v-if="authStore.isSystemAdmin"
            type="button"
            theme="default"
            variant="text"
            size="small"
            class="model-header-action"
            @click="uiStore.openSettings('model-catalog')"
          >
            <template #icon><t-icon name="control-platform" /></template>
            {{ $t('modelCatalog.title') }}
          </t-button>
          <t-button
            v-if="canManageWorkspaceModels"
            type="button"
            theme="default"
            variant="text"
            size="small"
            class="model-header-action"
            @click="showDebugDrawer = true"
          >
            <template #icon><play-circle-icon /></template>
            {{ $t('modelSettings.actions.debugModel') }}
          </t-button>
          <t-button v-if="canManageWorkspaceModels" theme="default" variant="text" size="small"
            class="model-header-action" @click="openAddDialog">
            <template #icon><add-icon /></template>
            {{ $t('modelSettings.actions.addModel') }}
          </t-button>
        </div>
      </div>
      <p class="section-description">{{ $t('modelSettings.description') }}</p>
    </div>

    <div class="model-tabbar" data-guide="settings-models">
      <t-tabs v-model="activeTypeFilter" class="model-type-tabs">
        <t-tab-panel v-for="tab in modelTypeTabs" :key="tab.value" :value="tab.value">
          <template #label>
            <span class="model-type-tab">
              <t-icon :name="tab.icon" size="16px" />
              <span>{{ tab.label }}</span>
              <span class="model-tab-count">{{ tab.count }}</span>
            </span>
          </template>
        </t-tab-panel>
      </t-tabs>
      <t-input v-model="modelQuery" class="model-search" :placeholder="$t('menu.search')"
        :aria-label="$t('menu.search')" clearable>
        <template #prefix-icon><t-icon name="search" size="16px" /></template>
      </t-input>
    </div>

    <div class="model-list">
      <t-loading :loading="loading" size="small" class="model-list-loading">
        <div v-if="!loading && filteredModels.length === 0 && modelQuery.trim()" class="empty-state">
          <t-empty :description="$t('common.noResult')" />
          <t-button variant="outline" @click="modelQuery = ''">{{ $t('common.clear') }}</t-button>
        </div>
        <div v-else-if="!loading && filteredModels.length === 0 && !canManageWorkspaceModels" class="empty-state">
          <t-empty :description="emptyHint" />
        </div>
        <div v-else-if="!loading" class="model-grid">
          <div v-for="model in filteredModels" :key="`${model._modelType}-${model.id}`" class="model-card" :class="[
            `model-card--${model._modelType}`,
            {
              'model-card--builtin': model.isBuiltin,
              'model-card--clickable': isModelCardClickable(model),
            },
          ]" :role="isModelCardClickable(model) ? 'button' : undefined"
            :tabindex="isModelCardClickable(model) ? 0 : undefined"
            @click="onModelCardClick($event, model._modelType, model)"
            @keydown.enter="onModelCardClick($event, model._modelType, model)">
            <div class="model-card__badge" :aria-label="typeLabel(model._modelType)">
              <t-icon :name="typeIcon(model._modelType)" size="16px" />
            </div>
            <div class="model-card__body">
              <div class="model-card__header">
                <h3 class="model-card__title" :title="modelDisplayName(model)">{{ modelDisplayName(model) }}</h3>
                <span v-if="isWorkspaceDefault(model)" class="model-card__default"
                  :title="$t('modelSettings.defaultTag')">
                  {{ $t('modelSettings.defaultTag') }}
                </span>
                <span v-if="model.isBuiltin" class="model-card__lock" :title="$t('modelSettings.builtinTag')"
                  :aria-label="$t('modelSettings.builtinTag')">
                  <t-icon :name="authStore.isSystemAdmin ? 'edit-1' : 'lock-on'" />
                </span>
                <div v-if="canManageModel(model)" class="model-card__actions" @click.stop>
                  <t-dropdown :options="getModelOptions(model._modelType, model)" placement="bottom-right" attach="body"
                    trigger="click"
                    @click="(data: any) => handleMenuAction({ value: data.value }, model._modelType, model)">
                    <t-button variant="text" shape="square" size="small" class="model-card__action-btn model-card__more">
                      <t-icon name="ellipsis" />
                    </t-button>
                  </t-dropdown>
                  <t-popconfirm
                    v-if="canDeleteModel(model)"
                    :content="$t('modelSettings.confirmDelete', { name: modelDisplayName(model) })"
                    :confirm-btn="{ content: $t('common.delete'), theme: 'danger' }"
                    :cancel-btn="{ content: $t('common.cancel') }"
                    placement="bottom-right"
                    @confirm="deleteModel(model._modelType, model.id)"
                  >
                    <t-tooltip :content="$t('common.delete')" placement="top">
                      <t-button
                        theme="danger"
                        shape="square"
                        variant="text"
                        size="small"
                        class="model-card__action-btn model-card__delete"
                        @click.stop
                      >
                        <template #icon><t-icon name="delete" /></template>
                      </t-button>
                    </t-tooltip>
                  </t-popconfirm>
                </div>
              </div>
              <p class="model-card__subtitle">
                <span class="model-card__vendor">
                  <img v-if="vendorIcon(model)" :src="vendorIcon(model)" class="model-card__vendor-icon" alt="" />
                  <span>{{ vendorLabel(model) }}</span>
                </span>
                <template v-if="model._modelType === 'embedding' && model.dimension">
                  <span class="model-card__sep">·</span>
                  <span>{{ $t('model.editor.dimensionLabel') }} {{ model.dimension }}</span>
                </template>
                <template v-if="model._modelType === 'chat' || model._modelType === 'vllm'">
                  <span class="model-card__sep">·</span>
                  <span
                    class="model-card__ctx"
                    :class="{ 'model-card__ctx--default': isDefaultContextWindow(model.contextWindow) }"
                    :title="contextWindowTitle(model.contextWindow)"
                  >{{ formatContextWindow(model.contextWindow) }}</span>
                </template>
                <template v-if="(model._modelType === 'chat' && model.supportsVision)
                  || (model._modelType === 'embedding' && model.capabilities?.input?.includes('image'))">
                  <span class="model-card__sep">·</span>
                  <span class="model-card__vision" :title="$t('model.editor.supportsVisionLabel')"
                    :aria-label="$t('model.editor.supportsVisionLabel')">
                    <t-icon name="image" size="12px" />
                  </span>
                </template>
              </p>
            </div>
          </div>
          <button
            v-if="canManageWorkspaceModels"
            type="button"
            class="model-card model-card--add"
            data-guide="settings-add-model"
            @click="openAddDialog"
          >
            <span class="model-card--add__icon" aria-hidden="true">
              <add-icon />
            </span>
            <span class="model-card--add__label">{{ $t('modelSettings.actions.addModel') }}</span>
          </button>
        </div>
      </t-loading>

      <!-- 任务148/A74 + 任务223/P1-06：容灾模型池纳入统一滚动区，避免挤压模型卡片列表高度至 0px。 -->
      <ModelPoolSettings v-if="authStore.isCompanyAdmin" ref="modelPoolSettingsRef" :models="allModels" />
    </div>

    <t-dialog
      v-model:visible="showUsageDialog"
      :header="$t('modelSettings.usage.title')"
      :footer="false"
      width="680px"
      destroy-on-close
    >
      <div v-if="usageConflict" class="model-usage-dialog">
        <p class="model-usage-dialog__description">
          {{ $t('modelSettings.usage.description', { name: usageConflictModelName }) }}
        </p>

        <div class="model-usage-dialog__content">
          <section v-if="usageConflict.knowledge_bases.length" class="model-usage-group">
            <h3>
              {{ $t('modelSettings.usage.knowledgeBases', {
                count: modelUsageResourceCount(usageConflict.knowledge_bases, usageConflict.knowledge_base_total)
              }) }}
            </h3>
            <ul>
              <li v-for="resource in usageConflict.knowledge_bases" :key="resource.id">
                <div class="model-usage-resource">
                  <strong>{{ resource.name || resource.id }}</strong>
                  <div class="model-usage-bindings">
                    <t-tag
                      v-for="(binding, index) in resource.bindings"
                      :key="`${binding}-${index}`"
                      size="small"
                      variant="light"
                    >
                      {{ $t(modelUsageBindingI18nKey(binding)) }}
                    </t-tag>
                  </div>
                </div>
                <t-button
                  theme="primary"
                  variant="text"
                  size="small"
                  @click="openUsageResource('knowledge_base', resource.id, resource.bindings)"
                >
                  {{ $t('modelSettings.usage.openConfiguration') }}
                </t-button>
              </li>
            </ul>
            <p
              v-if="modelUsageListTruncated(usageConflict.knowledge_bases, usageConflict.knowledge_base_total)"
              class="model-usage-truncated"
            >
              {{ $t('modelSettings.usage.truncated', {
                shown: usageConflict.knowledge_bases.length,
                total: modelUsageResourceCount(usageConflict.knowledge_bases, usageConflict.knowledge_base_total)
              }) }}
            </p>
          </section>

          <section v-if="usageConflict.agents.length" class="model-usage-group">
            <h3>{{ $t('modelSettings.usage.agents', {
              count: modelUsageResourceCount(usageConflict.agents, usageConflict.agent_total)
            }) }}</h3>
            <ul>
              <li v-for="resource in usageConflict.agents" :key="resource.id">
                <div class="model-usage-resource">
                  <strong>{{ resource.name || resource.id }}</strong>
                  <div class="model-usage-bindings">
                    <t-tag
                      v-for="(binding, index) in resource.bindings"
                      :key="`${binding}-${index}`"
                      size="small"
                      variant="light"
                    >
                      {{ $t(modelUsageBindingI18nKey(binding)) }}
                    </t-tag>
                  </div>
                </div>
                <t-button
                  theme="primary"
                  variant="text"
                  size="small"
                  @click="openUsageResource('agent', resource.id, resource.bindings)"
                >
                  {{ $t('modelSettings.usage.openConfiguration') }}
                </t-button>
              </li>
            </ul>
            <p
              v-if="modelUsageListTruncated(usageConflict.agents, usageConflict.agent_total)"
              class="model-usage-truncated"
            >
              {{ $t('modelSettings.usage.truncated', {
                shown: usageConflict.agents.length,
                total: modelUsageResourceCount(usageConflict.agents, usageConflict.agent_total)
              }) }}
            </p>
          </section>

          <section v-if="usageConflict.long_term_memory.bindings.length" class="model-usage-group">
            <h3>{{ $t('modelSettings.usage.longTermMemory') }}</h3>
            <div class="model-usage-memory">
              <div class="model-usage-bindings">
                <t-tag
                  v-for="(binding, index) in usageConflict.long_term_memory.bindings"
                  :key="`${binding}-${index}`"
                  size="small"
                  variant="light"
                >
                  {{ $t(modelUsageBindingI18nKey(binding)) }}
                </t-tag>
              </div>
            </div>
          </section>
        </div>

        <div class="model-usage-dialog__actions">
          <t-button @click="showUsageDialog = false">{{ $t('common.close') }}</t-button>
        </div>
      </div>
    </t-dialog>

    <!-- 任务85 方案 C：复制模型前输入新名字 -->
    <t-dialog
      v-model:visible="showCopyDialog"
      :header="$t('modelSettings.copyDialog.title', { name: copySourceLabel })"
      :footer="false"
      width="480px"
      destroy-on-close
    >
      <div class="model-copy-dialog">
        <label class="model-copy-dialog__label" for="model-copy-name">
          {{ $t('modelSettings.copyDialog.nameLabel') }}
        </label>
        <t-input
          id="model-copy-name"
          v-model="copyName"
          :placeholder="$t('modelSettings.copyDialog.namePlaceholder')"
          :maxlength="255"
          clearable
          @enter="confirmCopy"
        />
        <p class="model-copy-dialog__hint">{{ $t('modelSettings.copyDialog.hint') }}</p>
        <p v-if="copyNameError" class="model-copy-dialog__error" role="alert">{{ copyNameError }}</p>
        <div class="model-copy-dialog__actions">
          <t-button variant="outline" @click="showCopyDialog = false">
            {{ $t('common.cancel') }}
          </t-button>
          <t-button
            theme="primary"
            :disabled="!copyNameValid"
            :loading="copyingModelId !== null"
            @click="confirmCopy"
          >
            {{ $t('common.confirm') }}
          </t-button>
        </div>
      </div>
    </t-dialog>

    <!-- 模型编辑器抽屉 -->
    <ModelEditorDialog v-model:visible="showDialog" :model-type="currentModelType" :model-data="editingModel"
      :draft="modelDraft" :save-model="handleModelSave" />
    <ModelDebugDrawer v-model:visible="showDebugDrawer" :models="allModels" />

  </div>
</template>

<script setup lang="ts">
import { ref, computed, nextTick, onMounted, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { AddIcon, PlayCircleIcon } from 'tdesign-icons-vue-next'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { useAssistantPageContext } from '@/composables/useAssistantPageContext'
import { useAssistantStore, type AssistantModelDraft } from '@/stores/assistant'
import ModelEditorDialog from '@/components/ModelEditorDialog.vue'
import ModelDebugDrawer from '@/components/ModelDebugDrawer.vue'
import ModelPoolSettings from './ModelPoolSettings.vue'
import {
  listModels,
  createModel,
  copyModelConfig,
  updateModel as updateModelAPI,
  setModelDefault as setModelDefaultAPI,
  deleteModel as deleteModelAPI,
  ModelInUseError,
  modelUsageBindingI18nKey,
  modelUsageKnowledgeBaseSection,
  modelUsageListTruncated,
  modelUsageResourceCount,
  modelUsageResourceRoute,
  type ModelConfig,
  type ModelUsageDetails,
  type ModelUsageResourceKind,
} from '@/api/model'
import { useAuthStore } from '@/stores/auth'
import { modelCopyLabel } from '@/utils/modelCopyName'
import { useUIStore } from '@/stores/ui'
import { focusKbEditorSection } from '@/config/contextualGuides'
import { useChatResourcesStore } from '@/stores/chatResources'
import { useModelProvidersStore } from '@/stores/modelProviders'
import { docsUrl } from '@/utils/docsUrl'
import { matchesResourceQuery } from '@/utils/resourceListSearch'
import { useAssistantDataChange } from '@/utils/assistantDataChange'
import {
  formatContextWindow,
  isDefaultContextWindow,
  effectiveContextWindow,
} from '@/utils/contextWindow'

const { t, locale } = useI18n()
const authStore = useAuthStore()
const uiStore = useUIStore()
const chatResources = useChatResourcesStore()
const providersStore = useModelProvidersStore()
const router = useRouter()
const route = useRoute()
const assistant = useAssistantStore()
type ModelType = 'chat' | 'embedding' | 'rerank' | 'vllm' | 'asr' | 'imageGen'
type FilterType = 'all' | ModelType

const modelPoolSettingsRef = ref<{
  reload?: () => Promise<void>
  selectType?: (type: 'KnowledgeQA' | 'Embedding' | 'Rerank' | 'VLLM' | 'ASR' | 'ImageGen') => void
} | null>(null)

const showDialog = ref(false)
const showDebugDrawer = ref(false)
const showUsageDialog = ref(false)
const usageConflict = ref<ModelUsageDetails | null>(null)
const usageConflictModelName = ref('')
const currentModelType = ref<ModelType>('chat')
const editingModel = ref<any>(null)
const modelDraft = ref<Record<string, unknown> | null>(null)
const loading = ref(true)
const activeTypeFilter = ref<FilterType>('all')
const modelQuery = ref('')

const MODEL_TAB_TYPES: ModelType[] = ['chat', 'embedding', 'rerank', 'vllm', 'asr', 'imageGen']
const KNOWLEDGE_BASE_EDITOR_HOST_ROUTES = new Set([
  'home',
  'knowledgeBaseList',
  'knowledgeBaseDetail',
  'globalCreatChat',
  'kbCreatChat',
  'chat',
])
watch(
  () => uiStore.settingsInitialSubSection,
  (sub) => {
    if (sub && MODEL_TAB_TYPES.includes(sub as ModelType)) {
      activeTypeFilter.value = sub as FilterType
    }
  },
  { immediate: true },
)

// 模型列表数据
const allModels = ref<ModelConfig[]>([])
const copyingModelId = ref<string | null>(null)

// 任务85 方案 C：复制前让用户输入新模型名（像「另存为」）。
const showCopyDialog = ref(false)
const copySource = ref<ModelConfig | null>(null)
const copyName = ref('')
const copyNameServerError = ref('')

// 后端 type → 前端分组 type 的映射
const backendTypeToModelType: Record<string, ModelType> = {
  KnowledgeQA: 'chat',
  Embedding: 'embedding',
  Rerank: 'rerank',
  VLLM: 'vllm',
  ASR: 'asr',
  ImageGen: 'imageGen',
}

// 将后端模型格式转换为旧的前端格式（附带 _modelType 便于渲染）
// apiKey is always blank here: the server's main GET response does not
// include it (see internal/handler/dto/model.go — ModelParametersDTO omits
// secret fields). Credential read/write happens inside the editor dialog
// via the dedicated /credentials subresource.
function convertToLegacyFormat(model: ModelConfig) {
  return {
    id: model.id!,
    name: model.name,
    displayName: model.display_name || '',
    source: model.source,
    modelName: model.name,
    baseUrl: model.parameters.base_url || '',
    apiKey: '',
    provider: model.parameters.provider || '',
    dimension: model.parameters.embedding_parameters?.dimension,
    supportsDimensionOverride: model.parameters.embedding_parameters?.supports_dimension_override || false,
    isBuiltin: model.is_builtin || false,
    supportsVision: model.parameters.supports_vision || false,
    contextWindow: model.parameters.context_window || undefined,
    maxConcurrency: model.parameters.max_concurrency,
    maxOutputTokens: model.parameters.max_output_tokens || undefined,
    // 任务148：回填上游模型名，编辑时不至于把已有配置清空。
    upstreamModel: model.parameters.upstream_model || '',
    pricing: model.parameters.pricing ? { ...model.parameters.pricing } : {},
    customHeaders: model.parameters.custom_headers
      ? Object.entries(model.parameters.custom_headers).map(([key, value]) => ({ key, value: String(value) }))
      : [],
    // 厂商额外字段 / 高级覆盖原样带入编辑器（thinking_control 单独拆出，仅旧数据才有）
    extraConfig: Object.fromEntries(
      Object.entries(model.parameters.extra_config || {}).filter(([key]) => key !== 'thinking_control'),
    ) as Record<string, string>,
    thinkingControl: model.parameters.extra_config?.thinking_control || '',
    spec: model.parameters.spec || null,
    capabilities: model.capabilities,
    // 任务83/A64⑦：工作区默认标记。default_for 是后端按当前空间投影的
    // 「哪几类默认是这个模型」，is_default 是部署默认（模型自身的类型）。
    isDefault: model.is_default === true,
    defaultFor: model.default_for || [],
    _modelType: backendTypeToModelType[model.type] || 'chat' as ModelType,
    // Preserve the credential metadata map so the editor dialog can render
    // the "Configured" state without an extra round-trip.
    credentials: model.credentials,
  }
}

// 平铺 + 过滤
const allLegacyModels = computed(() => allModels.value.map(convertToLegacyFormat))
const filteredModels = computed(() => allLegacyModels.value.filter(model =>
  (activeTypeFilter.value === 'all' || model._modelType === activeTypeFilter.value)
  && matchesResourceQuery({ name: modelDisplayName(model), description: vendorLabel(model) }, modelQuery.value),
))

const modelTypeTabs = computed(() => [
  { value: 'all', label: t('common.all'), icon: 'view-module', count: allLegacyModels.value.length },
  ...MODEL_TAB_TYPES.map(value => ({ value, label: typeLabel(value), icon: typeIcon(value), count: countByType(value) })),
])

const countByType = (type: ModelType) => allLegacyModels.value.filter(m => m._modelType === type).length

// 类型徽章图标。沿用 TDesign 自带 icon name，避免再引第三方图标包。
const typeIcon = (type: ModelType): string => {
  const map: Record<ModelType, string> = {
    chat: 'chat',
    embedding: 'chart-bubble',
    rerank: 'filter-sort',
    vllm: 'image',
    asr: 'sound',
    imageGen: 'palette',
  }
  return map[type]
}

const typeLabel = (type: ModelType) => {
  const map: Record<ModelType, string> = {
    chat: t('modelSettings.typeShort.chat'),
    embedding: t('modelSettings.typeShort.embedding'),
    rerank: t('modelSettings.typeShort.rerank'),
    vllm: t('modelSettings.typeShort.vllm'),
    asr: t('modelSettings.typeShort.asr'),
    imageGen: t('modelSettings.typeShort.imageGen'),
  }
  return map[type]
}

const sourceLabel = (type: ModelType) => {
  // vllm / asr / imageGen 的 remote 文案特殊，其余走通用 remote 文案
  if (type === 'vllm' || type === 'asr' || type === 'imageGen') {
    return t('modelSettings.source.openaiCompatible')
  }
  return t('modelSettings.source.remote')
}

// Maps a backend `provider` id (e.g. "openai", "aliyun", "weknoracloud")
// to the vendor's localized name from the backend catalog (modelProviders
// store), so the model card and the editor dropdown always agree. Falls
// back to the raw id when the catalog has not loaded yet, and to '' when
// the backend didn't store a provider — caller falls back to sourceLabel().
const providerLabel = (model: any): string => {
  const id = model.provider
  if (!id) return ''
  return providersStore.labelFor(id, String(locale.value || '')) || id
}

const vendorIcon = (model: any): string => {
  if (model.source === 'local' || !model.provider) return ''
  return providersStore.iconFor(model.provider)
}

// What the vendor chip on a card shows. Keeps the chip text uniformly
// short so cards line up:
//   local  → "Ollama"
//   remote → provider's localized short name (e.g. "腾讯云 LKEAP",
//            "阿里云 DashScope"). For the catch-all "generic" provider
//            we render a single short word ("自定义" / "Custom") — the
//            editor dropdown's longer "自定义 (OpenAI兼容接口)" label
//            blows out the card chip row, and the "OpenAI 兼容" framing
//            isn't meaningful to most end users (they didn't pick "I
//            want OpenAI compatibility", they just pasted a base URL).
const vendorLabel = (model: any): string => {
  if (model.source === 'local') return 'Ollama'
  if (model.provider === 'generic') {
    return t('modelSettings.source.custom')
  }
  return providerLabel(model) || sourceLabel(model._modelType)
}

const modelDisplayName = (model: any) => {
  const displayName = typeof model.displayName === 'string' ? model.displayName.trim() : ''
  return displayName || model.name
}

// 任务83/A64⑦：这个模型是否已是「它自己这一类型」的工作区默认。
// 与后端 PickDefaultModel 的前两级对齐：default_for 命中该类型，
// 或该类型的 is_default。
const isWorkspaceDefault = (model: any): boolean => {
  const nativeType = getModelType(model._modelType)
  return (model.defaultFor || []).includes(nativeType) || model.isDefault === true
}

const canManageWorkspaceModels = computed(
  () => authStore.isCompanyAdmin || authStore.hasRole('admin'),
)
const rootModelRequestConfig = computed(() =>
  authStore.isCompanyAdmin &&
  authStore.companyRootTenantId &&
  Number(authStore.companyRootTenantId) !== Number(authStore.effectiveTenantId)
    ? { headers: { 'X-Tenant-ID': String(authStore.companyRootTenantId) } }
    : undefined,
)

const settingDefaultModelId = ref<string | null>(null)

// 「设为默认」只提交默认标记（default-only PUT），不动接入配置。
// 仅公司管理员可见/可用；部门管理员直调 API 由后端 403。
const setAsDefault = async (model: any) => {
  if (!authStore.isCompanyAdmin || !model?.id || settingDefaultModelId.value) return
  settingDefaultModelId.value = model.id
  try {
    await setModelDefaultAPI(model.id, true, rootModelRequestConfig.value)
    MessagePlugin.success(t('modelSettings.toasts.defaultSet'))
    await loadModels()
    if (model._modelType === 'imageGen') {
      modelPoolSettingsRef.value?.selectType?.('ImageGen')
    } else {
      void modelPoolSettingsRef.value?.reload?.()
    }
  } catch (error: any) {
    MessagePlugin.error(error.message || t('modelSettings.toasts.defaultFailed'))
  } finally {
    settingDefaultModelId.value = null
  }
}

useAssistantPageContext(() => {
  const model = showDialog.value ? editingModel.value : null
  return {
    page: 'settings_models',
    ...(model?.id ? { modelId: model.id, modelName: modelDisplayName(model) } : {}),
  }
})

const contextWindowTitle = (tokens?: number) => {
  if (isDefaultContextWindow(tokens)) {
    return t('model.editor.contextWindowDefaultHint', { value: formatContextWindow(tokens) })
  }
  return t('model.editor.contextWindowTokens', { count: effectiveContextWindow(tokens) })
}

const emptyHint = computed(() => {
  if (activeTypeFilter.value === 'all') return t('modelSettings.chat.empty')
  const map: Record<ModelType, string> = {
    chat: t('modelSettings.chat.empty'),
    embedding: t('modelSettings.embedding.empty'),
    rerank: t('modelSettings.rerank.empty'),
    vllm: t('modelSettings.vllm.empty'),
    asr: t('modelSettings.asr.empty'),
    imageGen: t('modelSettings.imageGen.empty'),
  }
  return map[activeTypeFilter.value as ModelType]
})

watch(activeTypeFilter, (next) => {
  if (next !== 'all') {
    modelPoolSettingsRef.value?.selectType?.(getModelType(next))
  }
})

// 加载模型列表
const loadModels = async () => {
  loading.value = true
  // 厂商图标 / 本地化名称来自目录 store；与模型列表并行加载，失败不影响卡片渲染。
  void providersStore.ensureLoaded('').catch(() => {})
  try {
    const models = await listModels(undefined, rootModelRequestConfig.value)
    allModels.value = models
    // 设置页自己 listModels 之后立刻写回空间级缓存。否则对话输入栏 /
    // 智能体编辑器会继续拿 60s TTL 里的旧 context_window，刷新页面才对。
    chatResources.replaceModels(models)
  } catch (error: any) {
    console.error('加载模型列表失败:', error)
    MessagePlugin.error(error.message)
  } finally {
    loading.value = false
  }
}

// 打开添加对话框；类型在抽屉内选择，此处仅按当前 Tab 预填默认值
const openAddDialog = () => {
  currentModelType.value = activeTypeFilter.value === 'all' ? 'chat' : activeTypeFilter.value
  editingModel.value = null
  showDialog.value = true
}

// Tenant Admin+ manages tenant models; only SystemAdmin manages shared
// built-in models. The backend repeats this distinction authoritatively.
const canEditModel = (model: any) =>
  model.isBuiltin ? authStore.isSystemAdmin : canManageWorkspaceModels.value

const isModelCardClickable = (model: any) => canEditModel(model)

const canManageModel = (model: any) => canEditModel(model)

// Built-in lifecycle remains deployment-managed (YAML / SQL). The UI only
// exposes configuration and credential editing to SystemAdmin.
const canDeleteModel = (model: any) =>
  canManageWorkspaceModels.value && !model.isBuiltin

const onModelCardClick = (event: Event, type: ModelType, model: any) => {
  if (!isModelCardClickable(model)) return
  if (event.type === 'keydown') {
    const ke = event as KeyboardEvent
    if (ke.key !== 'Enter' && ke.key !== ' ') return
    ke.preventDefault()
  }
  const target = event.target as HTMLElement | null
  if (target?.closest('.model-card__actions')) return
  editModel(type, model)
}

// 编辑模型
const editModel = (type: ModelType, model: any) => {
  if (model.isBuiltin && !authStore.isSystemAdmin) {
    MessagePlugin.warning(t('modelSettings.toasts.builtinCannotEdit'))
    return
  }
  if (!model.isBuiltin && !canManageWorkspaceModels.value) {
    return
  }
  currentModelType.value = type
  editingModel.value = { ...model }
  showDialog.value = true
}

// 保存模型
const handleModelSave = async (modelData: any) => {
  const saveType: ModelType = modelData.modelType ?? currentModelType.value
  currentModelType.value = saveType

  try {
    if (!modelData.modelName || !modelData.modelName.trim()) {
      throw new Error(t('modelSettings.toasts.nameRequired'))
    }

    if (modelData.modelName.trim().length > 100) {
      throw new Error(t('modelSettings.toasts.nameTooLong'))
    }

    if (modelData.displayName && modelData.displayName.trim().length > 100) {
      throw new Error(t('modelSettings.toasts.displayNameTooLong'))
    }

    if (modelData.source === 'remote') {
      if (!modelData.baseUrl || !modelData.baseUrl.trim()) {
        throw new Error(t('modelSettings.toasts.baseUrlRequired'))
      }

      try {
        new URL(modelData.baseUrl.trim())
      } catch {
        throw new Error(t('modelSettings.toasts.baseUrlInvalid'))
      }
    }

    if (saveType === 'embedding') {
      if (!modelData.dimension || modelData.dimension < 128 || modelData.dimension > 4096) {
        throw new Error(t('modelSettings.toasts.dimensionInvalid'))
      }
    }

    const customHeadersMap: Record<string, string> = {}
    if (Array.isArray(modelData.customHeaders)) {
      for (const item of modelData.customHeaders) {
        const key = (item?.key ?? '').trim()
        const value = (item?.value ?? '').trim()
        if (key && value) {
          customHeadersMap[key] = value
        }
      }
    }

    // api_key flows in only on initial create (modelData.apiKey is wiped on
    // every edit-mode open). Edits to existing models commit credentials via
    // the /credentials subresource (handled inside ModelEditorDialog).
    const trimmedApiKey = (modelData.apiKey ?? '').trim()
    const apiKeyFields: { api_key?: string } =
      !editingModel.value && trimmedApiKey ? { api_key: trimmedApiKey } : {}
    const trimmedAppSecret = (modelData.appSecret ?? '').trim()
    const appSecretFields: { app_secret?: string } =
      !editingModel.value && trimmedAppSecret ? { app_secret: trimmedAppSecret } : {}
    // extra_config: vendor extra fields + advanced overrides (already trimmed
    // by the editor) plus the legacy thinking_control for rows that still
    // carry it. Empty values are dropped so cleared keys disappear.
    const extraConfig: Record<string, string> = {}
    if (modelData.source === 'remote') {
      for (const [key, value] of Object.entries(modelData.extraConfig || {})) {
        const trimmed = String(value ?? '').trim()
        if (key && trimmed) extraConfig[key] = trimmed
      }
      const legacyThinking = String(modelData.thinkingControl || '').trim()
      if (saveType === 'chat' && legacyThinking) {
        extraConfig.thinking_control = legacyThinking
      } else {
        delete extraConfig.thinking_control
      }
    }
    // Always send extra_config for remote models, even when it ends up empty:
    // PUT /models/:id restores the stored map when the field is absent
    // (internal/handler/model.go), so omitting it would make "clear the last
    // vendor field / protocol override" silently no-op. Local rows keep the
    // omit-when-empty behaviour — this form never edits their extra_config.
    const extraConfigFields = modelData.source === 'remote'
      ? { extra_config: extraConfig }
      : {}

    // parameters.spec: keep whatever the row already had, replace compat with
    // the (validated) JSON from the advanced textarea; drop spec when empty.
    const specText = String(modelData.specCompat ?? '').trim()
    const baseSpec = (modelData.spec && typeof modelData.spec === 'object') ? { ...modelData.spec } : {}
    if (specText) {
      const compat = JSON.parse(specText)
      if (!compat || typeof compat !== 'object' || Array.isArray(compat)) {
        throw new Error(t('model.editor.advanced.compat.invalid'))
      }
      baseSpec.compat = compat
    } else {
      delete baseSpec.compat
    }
    const specFields = Object.keys(baseSpec).length > 0 ? { spec: baseSpec } : {}

    const apiModelData: ModelConfig = {
      name: modelData.modelName.trim(),
      display_name: modelData.displayName?.trim() || '',
      type: getModelType(saveType),
      source: modelData.source,
      description: '',
      parameters: {
        base_url: modelData.baseUrl?.trim() || '',
        ...apiKeyFields,
        ...appSecretFields,
        provider: modelData.provider || '',
        ...extraConfigFields,
        ...(Object.keys(customHeadersMap).length > 0 ? { custom_headers: customHeadersMap } : {}),
        ...(saveType === 'embedding' && modelData.dimension ? {
          embedding_parameters: {
            dimension: modelData.dimension,
            truncate_prompt_tokens: 0,
            supports_dimension_override: modelData.supportsDimensionOverride ?? false
          }
        } : {}),
        ...(saveType === 'vllm' ? {
          supports_vision: true
        } : saveType === 'chat' ? {
          supports_vision: modelData.supportsVision ?? false
        } : {}),
        ...((saveType === 'chat' || saveType === 'vllm')
          && Number(modelData.contextWindow) >= 1024
          ? { context_window: Math.round(Number(modelData.contextWindow)) }
          : {}),
        ...((saveType === 'chat' || saveType === 'vllm')
          && Number(modelData.maxOutputTokens) > 0
          ? { max_output_tokens: Math.round(Number(modelData.maxOutputTokens)) }
          : {}),
        // 任务148：跨供应商共用同一上游模型时，渠道名（name）必须租户+类型内唯一，
        // 真实型号走 upstream_model。留空即沿用渠道名（老记录行为不变）。
        ...(String(modelData.upstreamModel ?? '').trim()
          ? { upstream_model: String(modelData.upstreamModel).trim() }
          : {}),
        // 任务149/152：单价表（只写 >0 项，留空不覆盖或保持未配置）
        ...(() => {
          const raw = modelData.pricing && typeof modelData.pricing === 'object' ? modelData.pricing : null
          if (!raw) return {}
          const cleaned: Record<string, any> = {}
          for (const k of ['input_per_million', 'output_per_million', 'cache_read_per_million', 'per_image', 'per_minute']) {
            const num = Number(raw[k])
            if (Number.isFinite(num) && num > 0) cleaned[k] = num
          }
          if (Object.keys(cleaned).length === 0) return {}
          cleaned.currency = String(raw.currency || 'CNY').trim() || 'CNY'
          return { pricing: cleaned }
        })(),
        ...specFields,
        // 后台并发上限：仅 chat/embedding/vllm 受治理，>0 才写入（0/空沿用全局默认）。
        ...(['chat', 'embedding', 'vllm'].includes(saveType)
          && Number(modelData.maxConcurrency) > 0
          ? { max_concurrency: Number(modelData.maxConcurrency) }
          : {})
      }
    }

    if (editingModel.value && editingModel.value.id) {
      await updateModelAPI(editingModel.value.id, apiModelData, rootModelRequestConfig.value)
      MessagePlugin.success(t('modelSettings.toasts.updated'))
    } else {
      await createModel(apiModelData, rootModelRequestConfig.value)
      MessagePlugin.success(t('modelSettings.toasts.added'))
    }

    await loadModels()
    if (saveType === 'imageGen') {
      modelPoolSettingsRef.value?.selectType?.('ImageGen')
    } else {
      void modelPoolSettingsRef.value?.reload?.()
    }
  } catch (error: any) {
    console.error('保存模型失败:', error)
    throw error
  }
}

// 删除模型
const deleteModel = async (_type: ModelType, modelId: string) => {
  const model = allModels.value.find(m => m.id === modelId)
  if (model?.is_builtin) {
    MessagePlugin.warning(t('modelSettings.toasts.builtinCannotDelete'))
    return
  }

  try {
    await deleteModelAPI(modelId, rootModelRequestConfig.value)
    MessagePlugin.success(t('modelSettings.toasts.deleted'))
    await loadModels()
    void modelPoolSettingsRef.value?.reload?.()
  } catch (error: any) {
    console.error('删除模型失败:', error)
    if (error instanceof ModelInUseError) {
      usageConflict.value = error.details
      usageConflictModelName.value = model?.display_name || model?.name || modelId
      showUsageDialog.value = true
      return
    }
    MessagePlugin.error(error.message || t('modelSettings.toasts.deleteFailed'))
  }
}

const openUsageResource = async (
  kind: ModelUsageResourceKind,
  id: string,
  bindings: readonly string[] = [],
) => {
  showUsageDialog.value = false
  const knowledgeBaseSection = modelUsageKnowledgeBaseSection(bindings)
  // The UI store can outlive the route component that owns the KB editor.
  // Only focus an existing editor when the current route still mounts one;
  // otherwise a stale visible/id pair would make a direct Settings page no-op.
  const routeName = router.currentRoute.value.name
  const canFocusExistingKnowledgeBase = kind === 'knowledge_base'
    && uiStore.showKBEditorModal
    && uiStore.currentKBId === id
    && typeof routeName === 'string'
    && KNOWLEDGE_BASE_EDITOR_HOST_ROUTES.has(routeName)

  uiStore.closeSettings()
  await nextTick()

  if (canFocusExistingKnowledgeBase) {
    // Keep unsaved edits when the referenced KB is already open underneath
    // global Settings; only move the existing editor to the relevant section.
    focusKbEditorSection(knowledgeBaseSection)
    return
  }

  if (kind === 'knowledge_base') {
    uiStore.closeKBEditor()
    await nextTick()
  }
  // Both the KB editor and global Settings can already be open underneath the
  // usage dialog. Flush their false state before reusing either component so
  // its visible watcher reloads the target object instead of keeping stale data.
  await router.push(modelUsageResourceRoute(kind, id, bindings))
  if (kind === 'knowledge_base') {
    uiStore.openKBSettings(id, knowledgeBaseSection)
  }
}

// 获取模型操作菜单选项
const getModelOptions = (type: ModelType, model: any) => {
  const options: any[] = []

  // 任务83/A64⑦：「设为默认」是公司级配置，只有公司管理员可见。
  // 部门管理员的 role 也是 admin，但后端 requireCompanyModelWrite 会 403，
  // 所以这里用 isCompanyAdmin 而不是 hasRole('admin')。
  const canSetDefault = authStore.isCompanyAdmin && !isWorkspaceDefault(model)

  if (model.isBuiltin) {
    if (canSetDefault) {
      options.push({
        content: t('modelSettings.actions.setDefault'),
        value: `default-${type}-${model.id}`
      })
    }
    if (authStore.isSystemAdmin) {
      options.push({
        content: t('common.edit'),
        value: `edit-${type}-${model.id}`
      })
    }
    return options
  }

  // Models are tenant-wide infrastructure (LLM credentials); the
  // backend gates every mutation behind Admin+ (see RegisterModelRoutes).
  // Non-Admins get an empty action menu — viewing is fine, but editing,
  // copying (POST /models/:id/copy), and deleting are not.
  if (!canManageWorkspaceModels.value) {
    return options
  }

  if (canSetDefault) {
    options.push({
      content: t('modelSettings.actions.setDefault'),
      value: `default-${type}-${model.id}`
    })
  }

  options.push({
    content: t('common.edit'),
    value: `edit-${type}-${model.id}`
  })

  options.push({
    content: t('common.copy'),
    value: `copy-${type}-${model.id}`
  })

  return options
}

// 处理菜单操作
const handleMenuAction = (data: { value: string }, type: ModelType, model: any) => {
  const value = data.value

  if (value.indexOf('default-') === 0) {
    setAsDefault(model)
  } else if (value.indexOf('edit-') === 0) {
    editModel(type, model)
  } else if (value.indexOf('copy-') === 0) {
    copyModel(type, model.id)
  }
}

// 复制模型（任务85 方案 C）：先弹对话框让用户填新模型名，预填「源名-2」
// （被占用则 -3、-4…），确定后才调用复制接口。行名=调用名。
const suggestCopyName = (source: ModelConfig): string => {
  const base = (source.name || '').trim()
  if (!base) {
    return ''
  }
  const taken = new Set(
    allModels.value
      .filter(model => model.type === source.type && model.id !== source.id)
      .map(model => (model.name || '').trim().toLowerCase()),
  )
  let counter = 2
  let candidate = `${base}-${counter}`
  while (taken.has(candidate.toLowerCase()) && counter < 1000) {
    counter += 1
    candidate = `${base}-${counter}`
  }
  return candidate
}

const copySourceLabel = computed(() => (copySource.value ? modelCopyLabel(copySource.value) : ''))
const copyNameTrimmed = computed(() => copyName.value.trim())

// 同类型 + 同名（大小写不敏感）在前端先挡一次；后端 409 仍是最终判定。
// 副本是新增的一行，所以不排除源模型自己——名字与源行相同同样会撞。
const copyNameConflict = computed(() => {
  const source = copySource.value
  const name = copyNameTrimmed.value.toLowerCase()
  if (!source || !name) {
    return false
  }
  return allModels.value.some(model =>
    model.type === source.type
    && (model.name || '').trim().toLowerCase() === name)
})

const copyNameError = computed(() => {
  if (copyNameServerError.value) {
    return copyNameServerError.value
  }
  if (copyNameConflict.value) {
    return t('modelSettings.copyDialog.conflict', { name: copyNameTrimmed.value })
  }
  return ''
})

const copyNameValid = computed(() => copyNameTrimmed.value.length > 0 && !copyNameError.value)

watch(copyName, () => {
  copyNameServerError.value = ''
})

const copyModel = (_type: ModelType, modelId: string) => {
  const source = allModels.value.find(m => m.id === modelId)
  if (!source?.id || copyingModelId.value) {
    return
  }
  if (source.is_builtin) {
    MessagePlugin.warning(t('modelSettings.toasts.builtinCannotCopy'))
    return
  }
  copySource.value = source
  copyName.value = suggestCopyName(source)
  copyNameServerError.value = ''
  showCopyDialog.value = true
}

const confirmCopy = async () => {
  const source = copySource.value
  if (!source?.id || copyingModelId.value || !copyNameValid.value) {
    return
  }
  copyingModelId.value = source.id
  try {
    await copyModelConfig(source.id, copyNameTrimmed.value, rootModelRequestConfig.value)
    MessagePlugin.success(t('modelSettings.toasts.copied'))
    showCopyDialog.value = false
    await loadModels()
  } catch (error: any) {
    const message = error?.message || t('modelSettings.toasts.copyFailed')
    copyNameServerError.value = message
    MessagePlugin.error(message)
  } finally {
    copyingModelId.value = null
  }
}

// 获取后端模型类型
function getModelType(type: ModelType): 'KnowledgeQA' | 'Embedding' | 'Rerank' | 'VLLM' | 'ASR' | 'ImageGen' {
  const typeMap = {
    chat: 'KnowledgeQA' as const,
    embedding: 'Embedding' as const,
    rerank: 'Rerank' as const,
    vllm: 'VLLM' as const,
    asr: 'ASR' as const,
    imageGen: 'ImageGen' as const,
  }
  return typeMap[type]
}

// The assistant links here to edit a model (?model_id=) or to add one it
// filled in; the user enters the key and saves.
const openRequestedModel = () => {
  const id = typeof route.query.model_id === 'string' ? route.query.model_id : ''
  if (!id || loading.value) return
  const model = allLegacyModels.value.find(m => m.id === id)
  const { model_id: _id, ...rest } = route.query
  void router.replace({ path: route.path, query: rest })
  if (model) editModel(model._modelType, model)
  else MessagePlugin.warning(t('modelSettings.toasts.linkedModelMissing'))
}

const openModelDraft = (draft: AssistantModelDraft) => {
  if (!authStore.hasRole('admin')) return
  currentModelType.value = draft.type
  editingModel.value = null
  modelDraft.value = {
    ...(draft.source ? { source: draft.source } : {}),
    ...(draft.provider ? { provider: draft.provider } : {}),
    ...(draft.model_name ? { modelName: draft.model_name } : {}),
    ...(draft.display_name ? { displayName: draft.display_name } : {}),
    ...(draft.base_url ? { baseUrl: draft.base_url } : {}),
  }
  showDialog.value = true
}

watch(() => assistant.pageDraft, () => {
  const draft = assistant.takePageDraft('model')
  if (draft) openModelDraft(draft)
}, { immediate: true })
watch(showDialog, (open) => {
  if (!open) modelDraft.value = null
})
watch(() => route.query.model_id, openRequestedModel)

onMounted(async () => {
  await loadModels()
  openRequestedModel()
})
useAssistantDataChange(() => { void loadModels() }, { areas: ['model'] })
</script>

<style lang="less" scoped>
@import (reference) '@/components/css/provider-card.less';
@import (reference) '@/components/css/settings-section.less';

.model-settings {
  width: 100%;
  height: 100%;
  min-height: 0;
  display: flex;
  flex-direction: column;
  color: var(--td-text-color-primary);
  container-type: inline-size;
}

.section-header {
  .settings-section-header();
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-bottom: 12px;
  flex-shrink: 0;

  &__top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 12px;
    // 为设置弹窗右上角的关闭按钮留出空间。
    padding-right: 32px;
  }

  h2 {
    margin: 0;
  }

}

.model-title {
  display: flex;
  align-items: center;
  gap: 6px;
}

.model-title-help {
  .settings-title-help();
}

.model-header-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.model-header-action.t-button {
  flex-shrink: 0;
  min-height: 32px;
  padding: 0 12px;
  gap: 6px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-size: var(--app-text-md);

  &:hover:not(:disabled) {
    background: var(--td-bg-color-container-hover);
  }

  &:focus-visible {
    outline: 2px solid var(--td-brand-color);
    outline-offset: 2px;
  }

  :deep(.t-icon) {
    color: var(--td-brand-color);
  }
}

.builtin-models-hint {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-width: min(320px, calc(100vw - 64px));
  padding: 4px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  line-height: 20px;
}

.builtin-hint-label {
  margin: 0;
  color: var(--td-text-color-primary);
  font-weight: 500;
}

.builtin-hint-text {
  margin: 0;
}

.builtin-models-hint .doc-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--td-brand-color);
  text-decoration: none;

  &:hover { text-decoration: underline; }
}

.model-tabbar {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 16px;
  border-bottom: 1px solid var(--td-component-stroke);
}

.model-type-tabs {
  flex: 1;
  min-width: 0;
  background: transparent;

  :deep(.t-tabs__nav-container) { background: transparent; }
  :deep(.t-tabs__nav-container.t-is-top::after) { display: none; }
  :deep(.t-tabs__nav-item) {
    height: 44px;
    padding: 0;
    margin-right: 24px;
    font-size: var(--app-text-base);
    font-weight: 500;
    color: var(--td-text-color-secondary);

    &:last-child { margin-right: 0; }
    &:hover { background: transparent; color: var(--td-text-color-primary); }
  }
  :deep(.t-tabs__nav-item-wrapper) { padding: 0 2px; margin: 0; }
  :deep(.t-tabs__nav-item:not(.t-is-disabled):hover .t-tabs__nav-item-wrapper) { background: transparent; }
  :deep(.t-tabs__bar) { display: none; }
  :deep(.t-tabs__nav-item.t-is-active) {
    color: var(--td-text-color-primary);
    text-shadow: none;
    &::after {
      content: '';
      position: absolute;
      left: 0;
      right: 0;
      bottom: 0;
      height: 2px;
      border-radius: var(--app-radius-pill);
      background: var(--td-brand-color);
    }
    .t-icon { color: var(--td-brand-color); }
    .model-tab-count {
      background: var(--td-brand-color-light);
      color: var(--td-brand-color);
    }
  }
  :deep(.t-tabs__operations) { display: none; }
  :deep(.t-tabs__nav-scroll) {
    overflow-x: auto;
    scrollbar-width: none;
    &::-webkit-scrollbar { display: none; }
  }
  :deep(.t-tabs__content) { display: none; }
}

.model-type-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.model-tab-count {
  min-width: 20px;
  height: 20px;
  box-sizing: border-box;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
  font-weight: 500;
  line-height: 20px;
  text-align: center;
  font-variant-numeric: tabular-nums;
}

.model-search {
  flex: 0 0 240px;
  width: 240px;
  :deep(.t-input) { border-radius: var(--app-radius-sm); }
}

.model-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding: var(--app-space-4) 0 var(--app-space-8);
}

.model-list-loading {
  display: block;
  min-height: 120px;
}

.model-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 320px), 1fr));
  gap: 10px;
  align-items: stretch;

  .model-card--add { width: 100%; height: 100%; }
}

@container (max-width: 900px) {
  .model-tabbar { flex-wrap: wrap; gap: 0; }
  .model-type-tabs { flex-basis: 100%; }
  .model-search { flex: 1 1 100%; width: 100%; margin: 8px 0; }
}

// 模型卡片沿用工具箱的紧凑间距、圆角和悬浮反馈。
.model-card {
  .provider-card();
  align-items: center;
  min-height: 88px;
  padding: 12px;
  gap: 10px;
  box-sizing: border-box;
  border-radius: var(--app-radius-md);

  &--add {
    .provider-card-add();
    min-height: 88px;
    gap: 6px;

    &:hover,
    &:focus-visible {
      box-shadow: none;
    }

    &__icon {
      display: flex;
      align-items: center;
      justify-content: center;
      width: 32px;
      height: 32px;
      border-radius: var(--app-radius-md);
      background: var(--td-bg-color-secondarycontainer);
      color: var(--td-text-color-secondary);
      font-size: var(--app-text-2xl);
    }

    &__label {
      font-size: var(--app-text-md);
      font-weight: 500;
      line-height: 1.4;
    }
  }

  &--clickable {
    .provider-card-interactive();

    &:hover {
      border-color: color-mix(in srgb, var(--td-brand-color) 40%, var(--td-component-stroke));
      box-shadow: 0 3px 12px color-mix(in srgb, var(--td-text-color-primary) 6%, transparent);
    }
  }
}

.model-card__badge {
  .provider-card-badge(28px, 8px);
  .provider-card-badge-color(#0052d9);
}

// 5 种类型的徽章配色 —— 比原 tag 配色饱和度低一档，避免炫光
.model-card--chat .model-card__badge {
  .provider-card-badge-color(#0052d9);
}

.model-card--embedding .model-card__badge {
  .provider-card-badge-color(#6235bb);
}

.model-card--rerank .model-card__badge {
  .provider-card-badge-color(#b85c00);
}

.model-card--vllm .model-card__badge {
  .provider-card-badge-color(#c93e3e);
}

.model-card--asr .model-card__badge {
  .provider-card-badge-color(#118053);
}

.model-card--imageGen .model-card__badge {
  .provider-card-badge-color(#a83882);
}

.model-card__body {
  .provider-card-body();
}

.model-card__header {
  .provider-card-header();
}

.model-card__title {
  .provider-card-title();
}

/*
  Built-in lock indicator. Most cards in a typical install ARE built-in,
  so loud styling everywhere becomes noise — instead the lock is muted
  and small by default, and lights up on hover. The signal that matters
  to users is "which models did I add" → user-added cards stand out by
  the absence of the lock.
*/
.model-card__lock {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  color: var(--td-text-color-placeholder);
  opacity: 0.6;
  transition: color var(--app-motion-fast) ease, opacity var(--app-motion-fast) ease;

  .t-icon {
    font-size: var(--app-text-md);
  }
}

.model-card:hover .model-card__lock {
  opacity: 1;
  color: var(--td-text-color-secondary);
}

/* 任务83/A64⑦：工作区「默认」标记。比锁更显眼一档——它回答的是
   「内置智能体/快速问答没配模型时会落到谁」。 */
.model-card__default {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  padding: 0 6px;
  height: 18px;
  border-radius: var(--app-radius-pill);
  font-size: var(--app-text-xs);
  line-height: 1;
  color: var(--td-brand-color);
  background: var(--td-brand-color-light);
  white-space: nowrap;
}

.model-card__subtitle {
  // A flex row, not inline text: .model-card__vendor is an inline-flex box
  // whose baseline comes from its first item — the 14px icon, whose baseline
  // is its bottom edge — so as inline content it sat a couple of pixels off
  // the "· 200K" beside it. Aligning the row by centre instead of by
  // baseline puts every part of the line on one optical line.
  display: flex;
  align-items: center;
  min-width: 0;
  margin: 2px 0 0;
  font-size: var(--app-text-sm);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
}

.model-card__vendor {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;

  // The vendor name is the only part long enough to need truncating; the
  // context window and the badges after it must stay readable.
  > span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.model-card__sep,
.model-card__ctx,
.model-card__vision {
  flex: none;
  white-space: nowrap;
}

.model-card__vendor-icon {
  width: 14px;
  height: 14px;
  flex-shrink: 0;
  border-radius: 3px;
  object-fit: contain;
}

.model-card__sep {
  margin: 0 4px;
  color: var(--td-text-color-placeholder);
}

.model-card__vision {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}

.model-card__ctx {
  font-variant-numeric: tabular-nums;
}

.model-card__ctx--default {
  color: var(--td-text-color-placeholder);
}

.model-card__actions {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 2px;
}

.model-card__action-btn {
  flex-shrink: 0;
  padding: 2px;
  opacity: 0;
  transition: opacity var(--app-motion-fast) ease;
}

.model-card__more {
  color: var(--td-text-color-placeholder);

  &:hover,
  &:focus-visible {
    background: var(--td-bg-color-secondarycontainer);
    color: var(--td-text-color-primary);
  }
}

// Hover / 键盘焦点 时显示操作按钮，避免静态卡片上有"杂物"。
.model-card:hover .model-card__action-btn,
.model-card:focus-within .model-card__action-btn,
.model-card__actions:focus-within .model-card__action-btn {
  opacity: 1;
}

.empty-state {
  padding: 64px 0;
  text-align: center;

  :deep(.t-empty__description) {
    font-size: var(--app-text-base);
    color: var(--td-text-color-placeholder);
    margin-bottom: 16px;
  }
}

.model-copy-dialog__label {
  display: block;
  margin-bottom: 8px;
  font-size: var(--app-text-base);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.model-copy-dialog__hint {
  margin: 8px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  line-height: 1.5;
}

.model-copy-dialog__error {
  margin: 8px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-error-color);
  line-height: 1.5;
}

.model-copy-dialog__actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 20px;
}

.model-usage-dialog__description {
  margin: 0 0 16px;
  color: var(--td-text-color-secondary);
  line-height: 1.6;
}

.model-usage-dialog__content {
  max-height: min(58vh, 560px);
  overflow-y: auto;
  padding-right: 4px;
}

.model-usage-group {
  & + & {
    margin-top: 20px;
  }

  h3 {
    margin: 0 0 8px;
    font-size: var(--app-text-base);
    font-weight: 600;
    color: var(--td-text-color-primary);
  }

  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-md);
    overflow: hidden;
  }

  li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 10px 12px;

    & + li {
      border-top: 1px solid var(--td-component-stroke);
    }
  }
}

.model-usage-truncated {
  margin: 8px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  line-height: 1.5;
}

.model-usage-resource {
  min-width: 0;

  strong {
    display: block;
    margin-bottom: 6px;
    overflow: hidden;
    color: var(--td-text-color-primary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.model-usage-bindings {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.model-usage-memory {
  padding: 10px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
}

.model-usage-dialog__actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 20px;
}
</style>
