<template>
  <div class="portal-settings">
    <div class="portal-settings__header">
      <h3 class="portal-settings__title">{{ $t('portalSettings.title') }}</h3>
      <p class="portal-settings__desc">{{ $t('portalSettings.description') }}</p>
    </div>

    <!-- 任务179/A90 红线的可见版本：个人库根本不该走到这里（服务端 403），
         这里提前说清楚，避免管理员点下去才撞墙。 -->
    <t-alert v-if="!canPublish" theme="warning" class="portal-settings__notice">
      <template #message>{{ $t('portalSettings.personalForbidden') }}</template>
    </t-alert>
    <p v-else-if="!canWrite" class="portal-settings__readonly">{{ $t('portalSettings.readonlyHint') }}</p>

    <t-loading :loading="loading" size="small">
      <div class="portal-settings__form">
        <label class="portal-settings__field">
          <span class="portal-settings__label">{{ $t('portalSettings.fieldTitle') }}</span>
          <t-input v-model="title" :disabled="!editable" :placeholder="$t('portalSettings.titlePlaceholder')" />
        </label>
        <label class="portal-settings__field">
          <span class="portal-settings__label">{{ $t('portalSettings.fieldDescription') }}</span>
          <t-textarea v-model="description" :disabled="!editable" :autosize="{ minRows: 2, maxRows: 4 }" />
        </label>
        <div class="portal-settings__field">
          <span class="portal-settings__label">{{ $t('portalSettings.fieldAccessMode') }}</span>
          <t-radio-group v-model="accessMode" :disabled="!editable" class="portal-settings__modes">
            <div
              v-for="mode in accessModes"
              :key="mode.value"
              class="portal-access-option"
              :class="{ 'is-selected': accessMode === mode.value }"
            >
              <t-radio :value="mode.value">{{ $t(mode.labelKey) }}</t-radio>
              <p class="portal-access-option__desc">{{ $t(mode.descKey) }}</p>
            </div>
          </t-radio-group>
        </div>

        <!-- 任务190/A101（8-DEF-2）：有写权限但还没发布 —— 这是正常初始态，
             必须明确显示「未发布」而不是留白（留白会被误读成"加载失败/没权限"）。 -->
        <p v-if="!portal && unpublished && !loading"
          class="portal-settings__status-row portal-settings__unpublished">
          <span class="portal-settings__label">{{ $t('portalSettings.fieldStatus') }}</span>
          <t-tag theme="default" size="small">{{ $t('portalSettings.statusUnpublished') }}</t-tag>
        </p>

        <div v-if="portal" class="portal-settings__status">
          <p class="portal-settings__status-row">
            <span class="portal-settings__label">{{ $t('portalSettings.fieldLink') }}</span>
            <a :href="portalHref" target="_blank" rel="noopener noreferrer" class="portal-settings__link">
              {{ portalFullUrl || portalHref }}
            </a>
          </p>
          <p class="portal-settings__status-row">
            <span class="portal-settings__label">{{ $t('portalSettings.fieldStatus') }}</span>
            <t-tag :theme="portal.status === 'published' ? 'success' : 'default'" size="small">
              {{ portal.status === 'published' ? $t('portalSettings.statusPublished') : $t('portalSettings.statusRevoked') }}
            </t-tag>
          </p>
          <p class="portal-settings__status-row">
            <span class="portal-settings__label">{{ $t('portalSettings.fieldToken') }}</span>
            <span>{{ portal.has_token ? $t('portalSettings.tokenIssued') : $t('portalSettings.tokenNone') }}</span>
          </p>
        </div>

        <div class="portal-settings__actions">
          <t-button theme="primary" :loading="saving" :disabled="!editable" @click="publish">
            {{ portal ? $t('portalSettings.save') : $t('portalSettings.publish') }}
          </t-button>
          <t-button v-if="portal && portal.status === 'published'" theme="default" variant="outline"
            :disabled="!editable" @click="revoke">
            {{ $t('portalSettings.revoke') }}
          </t-button>
          <!-- 任务179/A90 返工 P2-2：未发布时没有门户可签发令牌，隐藏按钮
               避免点击落到 404。 -->
          <t-button v-if="portal" theme="default" variant="outline" :disabled="!editable" @click="rotateToken">
            {{ portal?.has_token ? $t('portalSettings.rotateToken') : $t('portalSettings.issueToken') }}
          </t-button>
          <t-button v-if="portal?.has_token" theme="danger" variant="outline" :disabled="!editable" @click="revokeToken">
            {{ $t('portalSettings.revokeToken') }}
          </t-button>
          <t-button v-if="portal" theme="danger" variant="text" :disabled="!editable" @click="unpublish">
            {{ $t('portalSettings.unpublish') }}
          </t-button>
        </div>
      </div>
    </t-loading>

    <!-- 明文令牌只在签发/轮换后出现一次：必须让用户看到并一键复制保存。 -->
    <t-dialog v-model:visible="tokenDialogVisible" :header="$t('portalSettings.tokenDialogTitle')"
      :confirm-btn="$t('portalSettings.tokenCopied')" attach="body" @confirm="tokenDialogVisible = false">
      <p class="portal-settings__token-hint">{{ $t('portalSettings.tokenDialogHint') }}</p>
      <div class="portal-settings__token-block">
        <span class="portal-settings__label">{{ $t('portalSettings.fieldToken') }}</span>
        <div class="portal-settings__copy-row">
          <t-input :value="issuedToken" readonly class="portal-settings__token-value" />
          <t-button variant="outline" size="small" @click="copyIssuedToken">
            <template #icon><t-icon name="file-copy" /></template>
            {{ $t('common.copy') }}
          </t-button>
        </div>
      </div>
      <div v-if="issuedTokenShareUrl" class="portal-settings__token-block">
        <span class="portal-settings__label">{{ $t('portalSettings.fieldLink') }}</span>
        <div class="portal-settings__copy-row">
          <t-input :value="issuedTokenShareUrl" readonly class="portal-settings__token-value" />
          <t-button theme="primary" variant="outline" size="small" @click="copyIssuedShareUrl">
            <template #icon><t-icon name="file-copy" /></template>
            {{ $t('common.copy') }}
          </t-button>
        </div>
      </div>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { copyWithToast } from '@/utils/clipboard'
import {
  deletePortal,
  getPortal,
  publishPortal,
  revokePortal as revokePortalApi,
  revokePortalToken,
  rotatePortalToken,
  type PortalAccessMode,
  type WikiPortal,
} from '@/api/knowledge-base/portal'

// 任务179/A90：只读知识门户的管理面板。
//
// canWrite 只是体验层（不让成员点到必然 403 的按钮）；真正的判定在服务端：
// 个人库禁发、跨部门禁发都由 PublishPortal 返回 403。
const props = defineProps<{
  kbId: string
  canWrite: boolean
  /** 个人库：根本不允许发布门户。 */
  isPersonal?: boolean
}>()

const { t } = useI18n()

const loading = ref(false)
const saving = ref(false)
const portal = ref<WikiPortal | null>(null)
/**
 * 任务190/A101（8-DEF-2）：写门通过但门户尚未发布。
 *
 * 与"无权访问"是两个不同的状态：这里是**正常初始态**（可以点发布），
 * 无权才是错误。服务端用 200 + `data:null` 表达前者。
 */
const unpublished = ref(false)
const title = ref('')
const description = ref('')
const accessMode = ref<PortalAccessMode>('department_auth')
const issuedToken = ref('')
const tokenDialogVisible = ref(false)

const accessModes: Array<{ value: PortalAccessMode; labelKey: string; descKey: string }> = [
  { value: 'department_auth', labelKey: 'portalSettings.modeDepartment', descKey: 'portalSettings.modeDepartmentDesc' },
  { value: 'company_auth', labelKey: 'portalSettings.modeCompany', descKey: 'portalSettings.modeCompanyDesc' },
  { value: 'scoped_token', labelKey: 'portalSettings.modeToken', descKey: 'portalSettings.modeTokenDesc' },
]

const canPublish = computed(() => !props.isPersonal)
const editable = computed(() => props.canWrite && canPublish.value)
function resolveSpaBasePrefix(): string {
  const raw = String((import.meta as any).env?.BASE_URL || '/').trim()
  if (!raw || raw === '/' || raw === './') return ''
  const withLead = raw.startsWith('/') ? raw : `/${raw}`
  return withLead.endsWith('/') ? withLead.slice(0, -1) : withLead
}

const portalHref = computed(() =>
  portal.value ? `${resolveSpaBasePrefix()}/portal/${encodeURIComponent(portal.value.slug)}` : '',
)
const portalFullUrl = computed(() => {
  if (!portalHref.value) return ''
  const origin = typeof window !== 'undefined' && window.location?.origin ? window.location.origin : ''
  return `${origin}${portalHref.value}`
})
const issuedTokenShareUrl = computed(() => {
  if (!portalFullUrl.value || !issuedToken.value) return ''
  return `${portalFullUrl.value}?token=${encodeURIComponent(issuedToken.value)}`
})

function copyIssuedToken() {
  if (!issuedToken.value) return
  void copyWithToast(issuedToken.value, t('common.copied'))
}

function copyIssuedShareUrl() {
  if (!issuedTokenShareUrl.value) return
  void copyWithToast(issuedTokenShareUrl.value, t('common.copied'))
}

async function load() {
  if (!props.kbId) return
  // 任务179/A90 返工 P2-2：个人库根本没有门户，不必发一次注定 403 的请求。
  if (!canPublish.value) {
    portal.value = null
    title.value = ''
    description.value = ''
    accessMode.value = 'department_auth'
    issuedToken.value = ''
    loading.value = false
    return
  }
  loading.value = true
  try {
    const res = await getPortal(props.kbId)
    const data = res?.data
    if (data) {
      portal.value = data
      title.value = data.title
      description.value = data.description
      accessMode.value = data.access_mode
    } else {
      // 任务190/A101（8-DEF-2）：200 + data:null 表示「有写权限但尚未发布」，
      // 是正常初始态。显式清空并标记未发布，绝不当成错误。
      portal.value = null
      unpublished.value = true
      title.value = ''
      description.value = ''
      accessMode.value = 'department_auth'
      issuedToken.value = ''
    }
  } catch (e: any) {
    // 真正的错误（403 无权 / 404 库不存在 / 5xx）才清空并提示。
    // 服务端已不再用 404 表达"未发布"，因此这里不再对 404 做特殊放行——
    // 保留 404 分支只为兼容旧后端（灰度期）。
    const status = e?.response?.status ?? e?.status
    portal.value = null
    title.value = ''
    description.value = ''
    accessMode.value = 'department_auth'
    issuedToken.value = ''
    if (status !== 404) {
      unpublished.value = false
    } else {
      unpublished.value = true
    }
  } finally {
    loading.value = false
  }
}

async function publish() {
  if (!props.kbId) return
  saving.value = true
  try {
    const res = await publishPortal(props.kbId, {
      title: title.value,
      description: description.value,
      access_mode: accessMode.value,
    })
    if (res?.data) {
      portal.value = res.data
      unpublished.value = false
      MessagePlugin.success(t('portalSettings.published'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('portalSettings.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function revoke() {
  try {
    const res = await revokePortalApi(props.kbId)
    if (res?.data) portal.value = res.data
    MessagePlugin.success(t('portalSettings.revoked'))
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('portalSettings.saveFailed'))
  }
}

async function unpublish() {
  try {
    await deletePortal(props.kbId)
    portal.value = null
    unpublished.value = true
    title.value = ''
    description.value = ''
    accessMode.value = 'department_auth'
    MessagePlugin.success(t('portalSettings.unpublished'))
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('portalSettings.saveFailed'))
  }
}

async function rotateToken() {
  try {
    const res = await rotatePortalToken(props.kbId)
    const data = res?.data
    if (data?.portal) portal.value = data.portal
    if (data?.token) {
      issuedToken.value = data.token
      tokenDialogVisible.value = true
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('portalSettings.saveFailed'))
  }
}

async function revokeToken() {
  try {
    const res = await revokePortalToken(props.kbId)
    if (res?.data) portal.value = res.data
    MessagePlugin.success(t('portalSettings.tokenRevoked'))
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('portalSettings.saveFailed'))
  }
}

onMounted(load)

// 与任务176/177 一致：切库时组件实例会被复用，必须重新加载。
watch(() => props.kbId, () => {
  portal.value = null
  unpublished.value = false
  title.value = ''
  description.value = ''
  accessMode.value = 'department_auth'
  issuedToken.value = ''
  load()
})
</script>

<style scoped lang="less">
.portal-settings {
  display: flex;
  flex-direction: column;
  gap: 16px;

  &__title {
    margin: 0 0 6px;
    font-size: var(--app-text-lg);
    font-weight: 600;
  }

  &__desc {
    margin: 0;
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm);
    line-height: 1.6;
  }

  &__readonly {
    margin: 0;
    color: var(--td-text-color-placeholder);
    font-size: var(--app-text-sm);
  }

  &__form {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  &__field {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  &__label {
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm);
  }

  &__modes {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    width: 100%;
    gap: var(--app-space-2);
  }

  &__status {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 12px;
    border-radius: var(--app-radius-md);
    background: var(--td-bg-color-secondarycontainer);
  }

  &__status-row {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0;
    font-size: var(--app-text-sm);
  }

  &__link {
    color: var(--td-brand-color);
    word-break: break-all;
  }

  &__actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  &__token-hint {
    margin: 0 0 8px;
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm);
  }

  &__token-block {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-bottom: 12px;
  }

  &__copy-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  &__token-value {
    flex: 1;
    font-family: var(--td-font-family-code);
  }
}

/* 任务195/A106（8-DEF-2）：消除 TDesign t-radio-group 内联流产生的阶梯缩进，
   全部访问模式卡片统一左对齐并清晰区分选中态。 */
.portal-access-option {
  width: 100%;
  margin: 0;
  padding: var(--app-space-3);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  transition: border-color var(--app-motion-fast) ease, background var(--app-motion-fast) ease;

  &.is-selected {
    border-color: var(--td-brand-color);
    background: color-mix(in srgb, var(--td-brand-color) 6%, var(--td-bg-color-container));
  }

  :deep(.t-radio) {
    display: flex;
    align-items: center;
    margin: 0;
    padding: 0;
    width: 100%;
  }

  &__desc {
    margin: var(--app-space-1) 0 0 24px;
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm);
    line-height: 1.5;
  }
}
</style>
