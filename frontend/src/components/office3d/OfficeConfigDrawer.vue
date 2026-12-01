<template>
  <t-drawer
    :visible="visible"
    :header="t('officeCollaboration.config.title')"
    size="680px"
    :footer="false"
    @update:visible="emit('update:visible', $event)"
  >
    <t-tabs v-model:value="activeTab">
      <t-tab-panel v-if="companyAdmin" value="brand" :label="t('officeCollaboration.config.brand.tab')" />
      <t-tab-panel value="seats" :label="t('officeCollaboration.config.seats.tab')" />
    </t-tabs>

    <div v-if="activeTab === 'brand' && companyAdmin" class="config-panel">
      <t-form label-width="120px">
        <t-form-item :label="t('officeCollaboration.config.brand.name')">
          <t-input v-model="brand.name" :maxlength="64" />
        </t-form-item>
        <t-form-item :label="t('officeCollaboration.config.brand.slogan')">
          <t-input v-model="brand.slogan" :maxlength="48" />
        </t-form-item>
        <t-form-item :label="t('officeCollaboration.config.brand.accent')">
          <div class="config-color-row">
            <t-input v-model="brand.accent_color" :maxlength="7" />
            <input v-model="brand.accent_color" type="color" :aria-label="t('officeCollaboration.config.brand.accent')" />
          </div>
        </t-form-item>
        <t-form-item :label="t('officeCollaboration.config.brand.theme')">
          <t-select v-model="brand.theme_preset">
            <t-option v-for="theme in themes" :key="theme.value" :value="theme.value" :label="theme.label" />
          </t-select>
        </t-form-item>
        <t-form-item :label="t('officeCollaboration.config.brand.logo')">
          <div class="config-logo-row">
            <div class="config-logo-preview">
              <img v-if="logoSrc" :src="logoSrc" :alt="t('officeCollaboration.config.brand.logoPreview')" />
              <t-icon v-else name="image" size="32px" />
            </div>
            <div class="config-logo-actions">
              <t-button variant="outline" :loading="uploading" @click="logoInput?.click()">
                {{ t('officeCollaboration.config.brand.upload') }}
              </t-button>
              <input
                ref="logoInput"
                class="config-file-input"
                type="file"
                accept="image/png,image/jpeg,image/webp"
                @change="onLogoSelected"
              />
              <p class="config-help">{{ t('officeCollaboration.config.brand.logoHint') }}</p>
            </div>
          </div>
        </t-form-item>
      </t-form>
      <t-alert v-if="formError" theme="error" :message="formError" />
      <div class="config-actions">
        <t-button :loading="savingBrand" @click="saveBrand">{{ t('officeCollaboration.config.save') }}</t-button>
      </div>
    </div>

    <div v-else class="config-panel">
      <t-alert theme="warning" :message="t('officeCollaboration.config.seats.privateForbidden')" />
      <t-form label-width="120px">
        <t-form-item :label="t('officeCollaboration.config.seats.department')">
          <t-select
            v-if="companyAdmin"
            :model-value="selectedDeptId || undefined"
            :placeholder="t('officeCollaboration.config.seats.chooseDepartment')"
            @update:model-value="onDepartmentChange"
          >
            <t-option v-for="dept in departments" :key="dept.id" :value="dept.id" :label="dept.name" />
          </t-select>
          <span v-else>{{ activeDepartmentName || tenantId }}</span>
        </t-form-item>
      </t-form>
      <template v-if="selectedDeptId">
        <p class="config-help">{{ t('officeCollaboration.config.seats.count', { count: selectedCount, max: OFFICE_AI_SEAT_LIMIT }) }}</p>
        <h4>{{ t('officeCollaboration.config.seats.agents') }}</h4>
        <t-checkbox-group v-model="selectedAgentIds" :disabled="loadingSeats || savingSeats" @change="onSelectionChange">
          <div v-for="agent in eligible.agents" :key="agent.id" class="config-seat-row">
            <!-- 上限 8 时只禁「未选中」的项：已选中的必须还能取消，
                 否则用户会被锁死在满额状态（任务184/185 复核返工 P2-2）。 -->
            <t-checkbox :value="agent.id" :disabled="!selectedAgentIds.includes(agent.id) && selectedCount >= OFFICE_AI_SEAT_LIMIT">
              {{ agent.name }}
            </t-checkbox>
          </div>
        </t-checkbox-group>
        <p v-if="!eligible.agents.length" class="config-help">{{ t('officeCollaboration.config.seats.noAgents') }}</p>
        <h4>{{ t('officeCollaboration.config.seats.automations') }}</h4>
        <t-checkbox-group v-model="selectedAutomationIds" :disabled="loadingSeats || savingSeats" @change="onSelectionChange">
          <div v-for="automation in eligible.automations" :key="automation.id" class="config-seat-row">
            <t-checkbox :value="automation.id" :disabled="!selectedAutomationIds.includes(automation.id) && selectedCount >= OFFICE_AI_SEAT_LIMIT">
              {{ automation.name }}
            </t-checkbox>
          </div>
        </t-checkbox-group>
        <p v-if="!eligible.automations.length" class="config-help">{{ t('officeCollaboration.config.seats.noAutomations') }}</p>
        <t-alert v-if="formError" theme="error" :message="formError" />
        <div class="config-actions">
          <t-button :disabled="loadingSeats" :loading="savingSeats" @click="saveSeats">{{ t('officeCollaboration.config.save') }}</t-button>
        </div>
      </template>
      <p v-else class="config-help">{{ t('officeCollaboration.config.seats.chooseDepartment') }}</p>
    </div>
  </t-drawer>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import type { Department } from '@/api/organization/departments'
import { listDepartments } from '@/api/organization/departments'
import {
  fetchOfficeLogoBlob,
  getOfficeAISeats,
  getOfficeBrand,
  updateOfficeAISeats,
  updateOfficeBrand,
  uploadOfficeLogo,
  type OfficeAISeatConfig,
  type OfficeBrand,
  type OfficeThemePreset,
} from '@/api/officeConfig'
import {
  aiSeatSelection,
  eligibleSeatEntities,
  OFFICE_AI_SEAT_LIMIT,
  validateBrand,
  validateLogo,
} from './officeConfigForm'

const props = defineProps<{
  visible: boolean
  tenantId: number
  presetDeptTenantId?: number
  companyAdmin: boolean
  departmentAdmin: boolean
  initialTab?: 'brand' | 'seats'
}>()
const emit = defineEmits<{ (e: 'update:visible', visible: boolean): void; (e: 'updated'): void }>()
const { t } = useI18n()

const activeTab = ref<'brand' | 'seats'>(props.companyAdmin ? 'brand' : 'seats')
const departments = ref<Department[]>([])
const selectedDeptId = ref(0)
const activeDepartmentName = ref('')
const loadingSeats = ref(false)
const savingBrand = ref(false)
const savingSeats = ref(false)
const uploading = ref(false)
const formError = ref('')
const logoInput = ref<HTMLInputElement | null>(null)
const logoSrc = ref('')
const brand = ref<OfficeBrand & { theme_preset: OfficeThemePreset }>({
  name: '', slogan: '', accent_color: '#0052D9', theme_preset: 'modern_blue',
})
const seats = ref<OfficeAISeatConfig>({ agents: [], automations: [] })
const selectedAgentIds = ref<string[]>([])
const selectedAutomationIds = ref<string[]>([])
const themes = computed(() => [
  { value: 'modern_blue' as const, label: t('officeCollaboration.config.brand.themes.modern_blue') },
  { value: 'warm_wood' as const, label: t('officeCollaboration.config.brand.themes.warm_wood') },
  { value: 'slate_minimal' as const, label: t('officeCollaboration.config.brand.themes.slate_minimal') },
])
const eligible = computed(() => eligibleSeatEntities(seats.value))
const selectedCount = computed(() => aiSeatSelection(selectedAgentIds.value, selectedAutomationIds.value).total)

async function loadDepartments() {
  if (!props.companyAdmin) return
  // 该端点直接返回 { departments: [...] }，不套 success/data 信封。
  const response = await listDepartments()
  const rows = response?.departments || response?.data?.departments || []
  departments.value = (Array.isArray(rows) ? rows : []).filter(
    (dept: Department) => dept.status !== 'disabled',
  )
}

function replaceLogoSrc(next: string) {
  if (logoSrc.value) URL.revokeObjectURL(logoSrc.value)
  logoSrc.value = next
}

async function loadBrand() {
  if (!props.companyAdmin) return
  const response = await getOfficeBrand(props.tenantId)
  const data = response?.data || response
  if (!data?.name) return
  brand.value = {
    name: data.name,
    slogan: data.slogan || '',
    accent_color: data.accent_color || '#0052D9',
    theme_preset: (data.theme_preset || 'modern_blue') as OfficeThemePreset,
  }
  // 无 Logo 或重新加载时先释放旧 object URL，避免重复打开抽屉累积。
  replaceLogoSrc('')
  if (data.logo_url) {
    try {
      const blob = await fetchOfficeLogoBlob(props.tenantId, data.logo_url)
      replaceLogoSrc(URL.createObjectURL(blob))
    } catch {
      MessagePlugin.warning(t('officeCollaboration.config.brand.logoLoadFailed'))
    }
  }
}

async function loadSeats() {
  if (!selectedDeptId.value) return
  loadingSeats.value = true
  formError.value = ''
  try {
    const response = await getOfficeAISeats(props.tenantId, selectedDeptId.value)
    const data = response?.data || response
    if (!data) return
    seats.value = data
    selectedAgentIds.value = eligible.value.agents.filter((agent) => agent.office_seat_enabled).map((agent) => agent.id)
    selectedAutomationIds.value = eligible.value.automations.filter((automation) => automation.office_seat_enabled).map((automation) => automation.id)
  } catch (err: any) {
    formError.value = err?.message || t('officeCollaboration.config.loadFailed')
  } finally {
    loadingSeats.value = false
  }
}

async function onDepartmentChange(value: unknown) {
  selectedDeptId.value = Number(value) || 0
  activeDepartmentName.value = departments.value.find((dept) => dept.id === selectedDeptId.value)?.name || ''
  selectedAgentIds.value = []
  selectedAutomationIds.value = []
  seats.value = { agents: [], automations: [] }
  await loadSeats()
}

async function initialize() {
  // 公司管理员默认进品牌页（「办公室配置」的第一入口）；
  // 只有显式要求 seats 或非公司管理员才落到 AI 工位页。
  activeTab.value = props.companyAdmin && props.initialTab !== 'seats' ? 'brand' : 'seats'
  formError.value = ''
  if (!props.visible) return
  try {
    await loadDepartments()
    if (props.companyAdmin) {
      selectedDeptId.value = props.presetDeptTenantId || 0
      activeDepartmentName.value = departments.value.find((dept) => dept.id === selectedDeptId.value)?.name || ''
    } else if (props.departmentAdmin) {
      selectedDeptId.value = props.tenantId
    }
    await Promise.all([loadBrand(), loadSeats()])
  } catch (err: any) {
    formError.value = err?.message || t('officeCollaboration.config.loadFailed')
  }
}

async function saveBrand() {
  const error = validateBrand(brand.value)
  if (error) {
    formError.value = t(`officeCollaboration.config.validation.${error}`)
    return
  }
  savingBrand.value = true
  formError.value = ''
  try {
    await updateOfficeBrand(props.tenantId, {
      name: brand.value.name,
      slogan: brand.value.slogan,
      accent_color: brand.value.accent_color,
      theme_preset: brand.value.theme_preset,
    })
    MessagePlugin.success(t('officeCollaboration.config.brand.saved'))
    emit('updated')
  } catch (err: any) {
    formError.value = err?.message || t('officeCollaboration.config.saveFailed')
  } finally {
    savingBrand.value = false
  }
}

async function onLogoSelected(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  const error = validateLogo(file)
  if (error) {
    MessagePlugin.warning(t(`officeCollaboration.config.validation.${error}`))
    return
  }
  uploading.value = true
  try {
    const response = await uploadOfficeLogo(props.tenantId, file)
    const data = response?.data || response
    if (data?.logo_url) {
      const blob = await fetchOfficeLogoBlob(props.tenantId, data.logo_url)
      replaceLogoSrc(URL.createObjectURL(blob))
    } else {
      replaceLogoSrc('')
    }
    MessagePlugin.success(t('officeCollaboration.config.brand.logoUploaded'))
    emit('updated')
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.config.brand.logoUploadFailed'))
  } finally {
    uploading.value = false
  }
}

function onSelectionChange() {
  const selection = aiSeatSelection(selectedAgentIds.value, selectedAutomationIds.value)
  if (selection.total > OFFICE_AI_SEAT_LIMIT) {
    selectedAgentIds.value = selection.agent_ids.slice(0, OFFICE_AI_SEAT_LIMIT)
    selectedAutomationIds.value = selection.automation_ids.slice(0, Math.max(0, OFFICE_AI_SEAT_LIMIT - selectedAgentIds.value.length))
    MessagePlugin.warning(t('officeCollaboration.config.seats.limitReached'))
  }
}

async function saveSeats() {
  if (!selectedDeptId.value) return
  savingSeats.value = true
  formError.value = ''
  try {
    const selection = aiSeatSelection(selectedAgentIds.value, selectedAutomationIds.value)
    if (selection.total > OFFICE_AI_SEAT_LIMIT) throw new Error(t('officeCollaboration.config.seats.limitReached'))
    await updateOfficeAISeats(props.tenantId, selectedDeptId.value, {
      agent_ids: selection.agent_ids,
      automation_ids: selection.automation_ids,
    })
    MessagePlugin.success(t('officeCollaboration.config.seats.saved'))
    emit('updated')
  } catch (err: any) {
    formError.value = err?.message || t('officeCollaboration.config.saveFailed')
  } finally {
    savingSeats.value = false
  }
}

watch(() => props.visible, initialize)
watch(() => props.presetDeptTenantId, initialize)
onBeforeUnmount(() => {
  if (logoSrc.value) URL.revokeObjectURL(logoSrc.value)
})
</script>

<style scoped>
.config-panel { display: flex; flex-direction: column; gap: var(--app-space-4); padding-top: var(--app-space-4); }
.config-color-row { display: flex; align-items: center; gap: var(--app-space-2); }
.config-color-row input[type='color'] { width: 48px; height: 32px; padding: 0; border: 1px solid var(--td-component-stroke); border-radius: var(--app-radius-sm); background: var(--td-bg-color-container); }
.config-logo-row { display: flex; align-items: center; gap: var(--app-space-4); }
.config-logo-preview { display: flex; align-items: center; justify-content: center; width: 96px; height: 72px; border: 1px solid var(--td-component-stroke); border-radius: var(--app-radius-md); background: var(--td-bg-color-container-hover); color: var(--td-text-color-placeholder); }
.config-logo-preview img { max-width: 100%; max-height: 100%; object-fit: contain; }
.config-logo-actions { flex: 1; min-width: 0; }
.config-file-input { display: none; }
.config-help { margin: var(--app-space-1) 0; color: var(--td-text-color-secondary); font-size: var(--app-text-sm); }
.config-actions { display: flex; justify-content: flex-end; margin-top: var(--app-space-4); }
.config-seat-row { padding: var(--app-space-2) 0; }
.config-panel h4 { margin: var(--app-space-2) 0; font-size: var(--app-text-base); }
</style>
