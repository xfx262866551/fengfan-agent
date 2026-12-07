<template>
  <t-dialog
    v-model:visible="dialogVisible"
    attach="body"
    :destroy-on-close="true"
    :z-index="2500"
    width="560px"
    :close-on-overlay-click="false"
    :header="t('documentAcl.dialogTitle')"
    :confirm-btn="{ content: t('common.save'), loading: saving }"
    :cancel-btn="t('common.cancel')"
    @confirm="handleSave"
  >
    <t-loading :loading="loading" size="small">
      <div class="doc-acl-form">
        <div v-if="docTitle || docId" class="doc-acl-target">
          <t-icon name="file" size="16px" />
          <span class="doc-acl-target__title">{{ docTitle || docId }}</span>
        </div>

        <t-alert theme="info" :message="t('documentAcl.intersectionNotice')" />

        <div class="doc-acl-form__row">
          <label class="doc-acl-form__label">{{ t('documentAcl.modeLabel') }}</label>
          <t-radio-group v-model="form.acl_mode" variant="default-filled">
            <t-radio-button value="inherit">
              {{ t('documentAcl.modeInherit') }}
            </t-radio-button>
            <t-radio-button value="restricted">
              {{ t('documentAcl.modeRestricted') }}
            </t-radio-button>
          </t-radio-group>
          <p class="doc-acl-form__hint">
            {{
              form.acl_mode === 'restricted'
                ? t('documentAcl.modeRestrictedDesc')
                : t('documentAcl.modeInheritDesc')
            }}
          </p>
        </div>

        <template v-if="form.acl_mode === 'restricted'">
          <div class="doc-acl-form__row">
            <label class="doc-acl-form__label">{{ t('documentAcl.allowedUsersLabel') }}</label>
            <t-select
              v-model="form.allowed_user_ids"
              multiple
              filterable
              creatable
              clearable
              :placeholder="t('documentAcl.allowedUsersPlaceholder')"
            >
              <t-option
                v-for="u in memberOptions"
                :key="u.user_id"
                :value="u.user_id"
                :label="u.label"
              />
            </t-select>
          </div>

          <div class="doc-acl-form__row">
            <label class="doc-acl-form__label">{{ t('documentAcl.allowedDeptsLabel') }}</label>
            <t-select
              v-model="form.allowed_dept_ids"
              multiple
              filterable
              clearable
              :placeholder="t('documentAcl.allowedDeptsPlaceholder')"
            >
              <t-option
                v-for="dept in departmentOptions"
                :key="dept.id"
                :value="dept.id"
                :label="dept.name"
              />
            </t-select>
          </div>

          <div class="doc-acl-form__row">
            <label class="doc-acl-form__label">{{ t('documentAcl.allowedRolesLabel') }}</label>
            <t-select
              v-model="form.allowed_roles"
              multiple
              clearable
              :placeholder="t('documentAcl.allowedRolesPlaceholder')"
            >
              <t-option
                v-for="role in roleOptions"
                :key="role.value"
                :value="role.value"
                :label="role.label"
              />
            </t-select>
          </div>

          <div class="doc-acl-form__row">
            <label class="doc-acl-form__label">{{ t('documentAcl.allowedExternalIdsLabel') }}</label>
            <t-tag-input
              v-model="form.allowed_external_ids"
              clearable
              :placeholder="t('documentAcl.allowedExternalIdsPlaceholder')"
            />
            <p class="doc-acl-form__hint">{{ t('documentAcl.allowedExternalIdsHint') }}</p>
          </div>
        </template>

        <p v-if="sourceMetaText" class="doc-acl-form__source">
          {{ sourceMetaText }}
        </p>
      </div>
    </t-loading>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { listCompanyMembers, listDepartments, type Department } from '@/api/organization/departments'
import { listMembers } from '@/api/tenant/members'
import {
  getDocumentACL,
  unwrapCloudResponse,
  upsertDocumentACL,
  type DocumentACLMode,
  type KBDocumentACLRule,
} from '@/api/cloud-connector'

const props = defineProps<{
  visible: boolean
  kbId: string
  docId: string
  docTitle?: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'saved', rule: KBDocumentACLRule): void
}>()

const { t } = useI18n()
const authStore = useAuthStore()

const dialogVisible = computed({
  get: () => props.visible,
  set: (val: boolean) => emit('update:visible', val),
})

const loading = ref(false)
const saving = ref(false)
const sourceProvider = ref('')
const externalDocId = ref('')
const departmentOptions = ref<Department[]>([])
const memberOptions = ref<Array<{ user_id: string; label: string }>>([])

const form = reactive({
  acl_mode: 'inherit' as DocumentACLMode,
  allowed_user_ids: [] as string[],
  allowed_dept_ids: [] as number[],
  allowed_external_ids: [] as string[],
  allowed_roles: [] as string[],
})

const roleOptions = computed(() => [
  { value: 'owner', label: t('documentAcl.roles.owner') },
  { value: 'admin', label: t('documentAcl.roles.admin') },
  { value: 'contributor', label: t('documentAcl.roles.contributor') },
  { value: 'viewer', label: t('documentAcl.roles.viewer') },
])

const sourceMetaText = computed(() => {
  if (!sourceProvider.value && !externalDocId.value) return ''
  return t('documentAcl.syncedFromHint', {
    provider: sourceProvider.value || '-',
    docId: externalDocId.value || '-',
  })
})

async function loadDirectoryCandidates() {
  const tid = Number(authStore.effectiveTenantId || authStore.currentTenantId || 0)
  const [deptResp, companyMemberResp, tenantMemberResp] = await Promise.all([
    listDepartments().catch(() => null),
    listCompanyMembers().catch(() => null),
    tid > 0 ? listMembers(tid, { page: 1, page_size: 100 }).catch(() => null) : Promise.resolve(null),
  ])

  const rawDepts =
    deptResp?.data?.departments ??
    deptResp?.departments ??
    (Array.isArray(deptResp?.data) ? deptResp.data : Array.isArray(deptResp) ? deptResp : [])
  departmentOptions.value = Array.isArray(rawDepts) ? rawDepts : []

  const mergedMembers = new Map<string, string>()
  const rawCompanyMembers =
    companyMemberResp?.data?.members ??
    companyMemberResp?.members ??
    (Array.isArray(companyMemberResp?.data)
      ? companyMemberResp.data
      : Array.isArray(companyMemberResp)
        ? companyMemberResp
        : [])
  for (const m of rawCompanyMembers) {
    if (!m?.user_id) continue
    const label = m.username
      ? `${m.username}${m.email ? ` (${m.email})` : ''}`
      : m.email || m.user_id
    mergedMembers.set(String(m.user_id), label)
  }

  const rawTenantMembers =
    tenantMemberResp?.data?.members ??
    (tenantMemberResp as any)?.members ??
    []
  for (const m of rawTenantMembers) {
    if (!m?.user_id || mergedMembers.has(String(m.user_id))) continue
    const label = m.username
      ? `${m.username}${m.email ? ` (${m.email})` : ''}`
      : m.email || m.user_id
    mergedMembers.set(String(m.user_id), label)
  }

  memberOptions.value = [...mergedMembers.entries()].map(([user_id, label]) => ({
    user_id,
    label,
  }))
}

async function loadRule() {
  if (!props.kbId || !props.docId) return
  loading.value = true
  try {
    const [aclResp] = await Promise.all([
      getDocumentACL(props.kbId, props.docId),
      loadDirectoryCandidates(),
    ])
    const rule = unwrapCloudResponse<Partial<KBDocumentACLRule>>(aclResp, {})
    form.acl_mode = rule?.acl_mode === 'restricted' ? 'restricted' : 'inherit'
    form.allowed_user_ids = Array.isArray(rule?.allowed_user_ids)
      ? rule.allowed_user_ids.map(String)
      : []
    form.allowed_dept_ids = Array.isArray(rule?.allowed_dept_ids)
      ? rule.allowed_dept_ids.map((n) => Number(n)).filter((n) => Number.isFinite(n) && n > 0)
      : []
    form.allowed_external_ids = Array.isArray(rule?.allowed_external_ids)
      ? rule.allowed_external_ids.map(String)
      : []
    form.allowed_roles = Array.isArray(rule?.allowed_roles)
      ? rule.allowed_roles.map(String)
      : []
    sourceProvider.value = rule?.source_provider || ''
    externalDocId.value = rule?.external_doc_id || ''
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentAcl.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function handleSave() {
  if (saving.value || !props.kbId || !props.docId) return
  saving.value = true
  try {
    const isRestricted = form.acl_mode === 'restricted'
    const payload = {
      acl_mode: form.acl_mode,
      allowed_user_ids: isRestricted
        ? form.allowed_user_ids.map((s) => String(s).trim()).filter(Boolean)
        : [],
      allowed_dept_ids: isRestricted
        ? form.allowed_dept_ids.map((n) => Number(n)).filter((n) => Number.isFinite(n) && n > 0)
        : [],
      allowed_external_ids: isRestricted
        ? form.allowed_external_ids.map((s) => String(s).trim()).filter(Boolean)
        : [],
      allowed_roles: isRestricted
        ? form.allowed_roles.map((s) => String(s).trim()).filter(Boolean)
        : [],
    }
    const resp = await upsertDocumentACL(props.kbId, props.docId, payload)
    const saved = unwrapCloudResponse<KBDocumentACLRule>(resp, {
      knowledge_base_id: props.kbId,
      knowledge_id: props.docId,
      ...payload,
    })
    MessagePlugin.success(t('documentAcl.saveSuccess'))
    emit('saved', saved)
    dialogVisible.value = false
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('documentAcl.saveFailed'))
  } finally {
    saving.value = false
  }
}

watch(
  () => [props.visible, props.kbId, props.docId] as const,
  ([visible]) => {
    if (visible) {
      void loadRule()
    }
  },
  { immediate: true },
)
</script>

<style scoped lang="less">
.doc-acl-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.doc-acl-target {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-primary);
}

.doc-acl-target__title {
  font-size: var(--app-text-base);
  font-weight: 600;
  word-break: break-all;
}

.doc-acl-form__row {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.doc-acl-form__label {
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.doc-acl-form__hint {
  margin: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.doc-acl-form__source {
  margin: 0;
  padding-top: 8px;
  border-top: 1px solid var(--td-component-stroke);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}
</style>
