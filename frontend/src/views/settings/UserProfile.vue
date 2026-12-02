<template>
  <div class="user-profile">
    <div class="section-header">
      <h2>{{ $t('userProfile.title') }}</h2>
      <p class="section-description">{{ $t('userProfile.description') }}</p>
    </div>

    <!-- Loading -->
    <div v-if="loading" class="loading-inline">
      <t-loading size="small" />
      <span>{{ $t('tenant.loadingInfo') }}</span>
    </div>

    <!-- Error -->
    <div v-else-if="error" class="error-inline">
      <t-alert theme="error" :message="error">
        <template #operation>
          <t-button size="small" @click="loadInfo">{{ $t('tenant.retry') }}</t-button>
        </template>
      </t-alert>
    </div>

    <!-- Content -->
    <div v-else class="settings-group">
      <!-- 用户 ID -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('tenant.api.userIdLabel') }}</label>
          <p class="desc">{{ $t('tenant.api.userIdDescription') }}</p>
        </div>
        <div class="setting-control">
          <span class="info-value">{{ userInfo?.id || '-' }}</span>
        </div>
      </div>

      <!-- 用户名 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('tenant.api.usernameLabel') }}</label>
          <p class="desc">{{ $t('tenant.api.usernameDescription') }}</p>
        </div>
        <div class="setting-control">
          <span class="info-value">{{ userInfo?.username || '-' }}</span>
        </div>
      </div>

      <!-- 邮箱 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('tenant.api.emailLabel') }}</label>
          <p class="desc">{{ $t('tenant.api.emailDescription') }}</p>
        </div>
        <div class="setting-control">
          <span class="info-value">{{ userInfo?.email || '-' }}</span>
        </div>
      </div>

      <!-- 注册时间 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('tenant.api.createdAtLabel') }}</label>
          <p class="desc">{{ $t('tenant.api.createdAtDescription') }}</p>
        </div>
        <div class="setting-control">
          <span class="info-value">{{ formatDate(userInfo?.created_at) }}</span>
        </div>
      </div>

      <!-- 修改密码：与其它 setting-row 同款只读行 + 编辑入口，表单进原地 popup -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('userProfile.changePassword.label') }}</label>
          <p class="desc">
            {{ oidcOnlyLogin
              ? $t('userProfile.changePassword.oidcOnlyDescription')
              : $t('userProfile.changePassword.description') }}
          </p>
        </div>
        <div class="setting-control">
          <template v-if="oidcOnlyLogin">
            <span class="info-value info-value--muted">—</span>
          </template>
          <template v-else>
            <span class="info-value password-mask" aria-hidden="true">••••••••</span>
            <t-popup
              v-model="passwordPopupVisible"
              trigger="click"
              placement="bottom-end"
              destroy-on-close
              overlay-class-name="wk-popover wk-popover--form user-profile-password-popup-overlay"
            >
              <t-button
                theme="default"
                variant="text"
                shape="square"
                size="small"
                class="edit-btn"
                :title="$t('userProfile.changePassword.label')"
                :aria-label="$t('userProfile.changePassword.label')"
              >
                <template #icon>
                  <t-icon name="edit" />
                </template>
              </t-button>
              <template #content>
                <div class="password-popup-inner" @click.stop>
                  <div class="password-popup-title">{{ $t('userProfile.changePassword.label') }}</div>
                  <p class="password-popup-hint">{{ $t('userProfile.changePassword.description') }}</p>
                  <t-form
                    ref="passwordFormRef"
                    :data="passwordForm"
                    :rules="passwordRules"
                    label-align="top"
                    class="password-popup-form"
                    @submit.prevent
                  >
                    <t-form-item :label="$t('userProfile.changePassword.currentLabel')" name="oldPassword">
                      <t-input
                        v-model="passwordForm.oldPassword"
                        type="password"
                        autocomplete="current-password"
                        :disabled="passwordSubmitting"
                        :placeholder="$t('userProfile.changePassword.currentPlaceholder')"
                      />
                    </t-form-item>
                    <t-form-item :label="$t('userProfile.changePassword.newLabel')" name="newPassword">
                      <t-input
                        v-model="passwordForm.newPassword"
                        type="password"
                        autocomplete="new-password"
                        :disabled="passwordSubmitting"
                        :placeholder="$t('userProfile.changePassword.newPlaceholder')"
                      />
                    </t-form-item>
                    <t-form-item :label="$t('userProfile.changePassword.confirmLabel')" name="confirmPassword">
                      <t-input
                        v-model="passwordForm.confirmPassword"
                        type="password"
                        autocomplete="new-password"
                        :disabled="passwordSubmitting"
                        :placeholder="$t('userProfile.changePassword.confirmPlaceholder')"
                        @enter="submitPasswordChange"
                      />
                    </t-form-item>
                  </t-form>
                  <div class="password-popup-footer">
                    <t-button
                      variant="outline"
                      :disabled="passwordSubmitting"
                      @click="closePasswordPopup"
                    >
                      {{ $t('common.cancel') }}
                    </t-button>
                    <t-button
                      theme="primary"
                      :loading="passwordSubmitting"
                      @click="submitPasswordChange"
                    >
                      {{ $t('userProfile.changePassword.submit') }}
                    </t-button>
                  </div>
                </div>
              </template>
            </t-popup>
          </template>
        </div>
      </div>

      <!-- 外部账号绑定（钉钉 / 飞书 / 企微） -->
      <div class="external-identities-section">
        <div class="external-identities-header">
          <div class="external-identities-title">
            {{ tt('userProfile.externalIdentities.title', '外部账号绑定（钉钉 / 飞书 / 企微）') }}
          </div>
          <p class="external-identities-desc">
            {{
              tt(
                'userProfile.externalIdentities.description',
                '每个外部渠道与平台账号严格 1 对 1 绑定；已绑定的外部账号可用于扫码登录或渠道身份映射。',
              )
            }}
          </p>
        </div>

        <div v-if="identitiesLoading" class="external-identities-loading">
          <t-loading size="small" />
          <span>{{ tt('userProfile.externalIdentities.loading', '正在加载绑定状态…') }}</span>
        </div>

        <t-alert
          v-else-if="identitiesError"
          theme="warning"
          :message="identitiesError"
          class="external-identities-alert"
        >
          <template #operation>
            <t-button size="small" @click="loadIdentities">{{ $t('tenant.retry') }}</t-button>
          </template>
        </t-alert>

        <div v-else class="external-identities-list">
          <div
            v-for="row in identityRows"
            :key="row.source"
            class="identity-card"
          >
            <div class="identity-card__main">
              <div class="identity-card__title-row">
                <span class="identity-card__name">{{ row.label }}</span>
                <t-tag
                  size="small"
                  variant="light"
                  :theme="row.binding ? 'success' : 'default'"
                >
                  {{
                    row.binding
                      ? tt('userProfile.externalIdentities.boundBadge', '已绑定')
                      : tt('userProfile.externalIdentities.unboundBadge', '未绑定')
                  }}
                </t-tag>
              </div>
              <div v-if="row.binding" class="identity-card__meta">
                <span>
                  {{ tt('userProfile.externalIdentities.externalUserIdLabel', '外部账号 ID') }}:
                  <code class="identity-code">{{ row.binding.external_user_id }}</code>
                </span>
                <span v-if="row.binding.external_union_id">
                  UnionID:
                  <code class="identity-code">{{ maskUnionId(row.binding.external_union_id) }}</code>
                </span>
                <span v-if="row.binding.updated_at || row.binding.created_at">
                  {{ tt('userProfile.externalIdentities.updatedAtLabel', '更新于') }}
                  {{ formatDate(row.binding.updated_at || row.binding.created_at) }}
                </span>
              </div>
              <div v-else class="identity-card__hint">
                <template v-if="row.source === 'dingtalk' && dingtalkEnabled">
                  {{ tt('userProfile.externalIdentities.dingtalkBindHint', '绑定后可使用钉钉扫码直接登录当前账号。') }}
                </template>
                <template v-else-if="row.source === 'dingtalk'">
                  {{
                    tt(
                      'userProfile.externalIdentities.dingtalkNotConfigured',
                      '暂未开启钉钉扫码配置（请联系管理员或由后台绑定）',
                    )
                  }}
                </template>
                <!-- 任务188/A99：飞书 / 企微与钉钉同构的绑定提示。 -->
                <template v-else-if="row.source === 'feishu' && imSSOEnabled.feishu">
                  {{ tt('userProfile.externalIdentities.feishuBindHint', '绑定后可使用飞书扫码直接登录当前账号。') }}
                </template>
                <template v-else-if="row.source === 'wecom' && imSSOEnabled.wecom">
                  {{ tt('userProfile.externalIdentities.wecomBindHint', '绑定后可使用企业微信扫码直接登录当前账号。') }}
                </template>
                <template v-else-if="row.source === 'feishu' || row.source === 'wecom'">
                  {{
                    tt(
                      'userProfile.externalIdentities.imNotConfigured',
                      '暂未开启该渠道的扫码配置（请联系管理员或由后台绑定）',
                    )
                  }}
                </template>
                <template v-else>
                  {{
                    tt(
                      'userProfile.externalIdentities.adminManagedHint',
                      '请由管理员在企业后台或通讯录同步中建立绑定关系',
                    )
                  }}
                </template>
              </div>
            </div>

            <div class="identity-card__actions">
              <template v-if="row.binding">
                <t-tooltip
                  v-if="onlyLoginLocked"
                  :content="
                    tt(
                      'userProfile.externalIdentities.onlyLoginLockoutHint',
                      '您当前尚未设置本地登录密码，无法解绑唯一的外部登录账号；请先设置密码后再解绑',
                    )
                  "
                >
                  <span>
                    <t-button
                      size="small"
                      variant="outline"
                      theme="danger"
                      disabled
                    >
                      {{ tt('userProfile.externalIdentities.unbind', '解除绑定') }}
                    </t-button>
                  </span>
                </t-tooltip>
                <t-popconfirm
                  v-else
                  theme="warning"
                  :content="
                    tt(
                      'userProfile.externalIdentities.unbindConfirm',
                      '解除绑定后，该外部账号将无法继续登录或映射当前平台账号，确认解除？',
                    )
                  "
                  @confirm="handleUnbind(row.source)"
                >
                  <t-button
                    size="small"
                    variant="outline"
                    theme="danger"
                    :loading="unbindingSource === row.source"
                  >
                    {{ tt('userProfile.externalIdentities.unbind', '解除绑定') }}
                  </t-button>
                </t-popconfirm>
              </template>
              <template v-else-if="row.source === 'dingtalk' && dingtalkEnabled">
                <t-button
                  size="small"
                  theme="primary"
                  variant="outline"
                  :loading="dingtalkBinding"
                  @click="handleBindDingTalk"
                >
                  {{ tt('userProfile.externalIdentities.bindDingTalk', '绑定钉钉') }}
                </t-button>
              </template>
              <!-- 任务188/A99：飞书 / 企业微信的绑定入口（与钉钉同构）。 -->
              <template v-else-if="row.source === 'feishu' && imSSOEnabled.feishu">
                <t-button
                  size="small"
                  theme="primary"
                  variant="outline"
                  :loading="feishuBinding"
                  @click="handleBindIMSSO('feishu')"
                >
                  {{ tt('userProfile.externalIdentities.bindFeishu', '绑定飞书') }}
                </t-button>
              </template>
              <template v-else-if="row.source === 'wecom' && imSSOEnabled.wecom">
                <t-button
                  size="small"
                  theme="primary"
                  variant="outline"
                  :loading="wecomBinding"
                  @click="handleBindIMSSO('wecom')"
                >
                  {{ tt('userProfile.externalIdentities.bindWeCom', '绑定企业微信') }}
                </t-button>
              </template>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import type { FormInstanceFunctions, FormRule } from 'tdesign-vue-next'
import {
  getCurrentUser,
  getAuthConfig,
  changePassword,
  logout as logoutApi,
  type UserInfo,
} from '@/api/auth'
import {
  listMyExternalIdentities,
  unbindMyExternalIdentity,
  getDingTalkConfig,
  getDingTalkAuthorizeUrl,
  bindDingTalkCallback,
  type ExternalIdentityItem,
  type ExternalIdentitySource,
} from '@/api/external-identities'
// 任务188/A99：飞书 / 企业微信绑定复用同一套渠道接口。
import { getIMSSOConfig, getIMSSOAuthorizeURL, imSSOBind } from '@/api/imSSO'
import { useAuthStore } from '@/stores/auth'
import { useI18n } from 'vue-i18n'
import { newPasswordRules } from '@/utils/passwordPolicy'

const DINGTALK_BIND_PENDING_KEY = 'weknora_dingtalk_bind'

const { t, te, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()

const tt = (key: string, fallback: string) => (te(key) ? t(key) : fallback)

const userInfo = ref<UserInfo | null>(null)
const complexPasswordEnabled = ref(false)
const loading = ref(true)
const error = ref('')

const passwordPopupVisible = ref(false)
const passwordFormRef = ref<FormInstanceFunctions | null>(null)
const passwordSubmitting = ref(false)
const passwordForm = reactive({
  oldPassword: '',
  newPassword: '',
  confirmPassword: '',
})

const identitiesLoading = ref(false)
const identitiesError = ref('')
const identities = ref<ExternalIdentityItem[]>([])
const dingtalkEnabled = ref(false)
const dingtalkBinding = ref(false)
const unbindingSource = ref('')

const extractErrorMessage = (err: any, fallback: string): string =>
  err?.response?.data?.error?.message || err?.error?.message || err?.message || fallback

const maskUnionId = (unionId?: string): string => {
  if (!unionId) return ''
  if (unionId.length <= 12) return unionId
  return `${unionId.slice(0, 6)}...${unionId.slice(-4)}`
}

const loadPasswordPolicy = async () => {
  try {
    const resp = await getAuthConfig()
    complexPasswordEnabled.value = !!resp.complex_password_enabled
  } catch {
    complexPasswordEnabled.value = false
  }
}

const oidcOnlyLogin = computed(
  () => userInfo.value?.preferences?.oidc_only_login === true,
)

const boundCount = computed(() => identities.value.length)
const onlyLoginLocked = computed(() => oidcOnlyLogin.value && boundCount.value <= 1)

const identityRows = computed<Array<{
  source: ExternalIdentitySource
  label: string
  binding: ExternalIdentityItem | null
}>>(() => {
  const bySource = new Map<string, ExternalIdentityItem>()
  for (const item of identities.value) {
    if (item?.source) {
      bySource.set(item.source.toLowerCase(), item)
    }
  }
  const defs: Array<{ source: ExternalIdentitySource; labelKey: string; fallback: string }> = [
    { source: 'dingtalk', labelKey: 'userProfile.externalIdentities.sources.dingtalk', fallback: '钉钉' },
    { source: 'feishu', labelKey: 'userProfile.externalIdentities.sources.feishu', fallback: '飞书' },
    { source: 'wecom', labelKey: 'userProfile.externalIdentities.sources.wecom', fallback: '企业微信' },
  ]
  return defs.map((d) => ({
    source: d.source,
    label: tt(d.labelKey, d.fallback),
    binding: bySource.get(d.source) ?? null,
  }))
})

watch(passwordPopupVisible, (open) => {
  if (!open) {
    resetPasswordForm()
    return
  }
  resetPasswordForm()
  void loadPasswordPolicy()
})

const passwordRules = computed<Record<string, FormRule[]>>(() => ({
  oldPassword: [
    { required: true, message: t('userProfile.changePassword.currentRequired'), type: 'error' },
  ],
  newPassword: newPasswordRules(t, complexPasswordEnabled.value, [
    {
      validator: (val: string) => val !== passwordForm.oldPassword,
      message: t('userProfile.changePassword.sameAsCurrent'),
      type: 'error',
    },
  ]),
  confirmPassword: [
    { required: true, message: t('auth.confirmPasswordRequired'), type: 'error' },
    {
      validator: (val: string) => val === passwordForm.newPassword,
      message: t('auth.passwordMismatch'),
      type: 'error',
      trigger: 'blur',
    },
  ],
}))

const loadIdentities = async () => {
  identitiesLoading.value = true
  identitiesError.value = ''
  try {
    const [mineRes, dtConfigRes] = await Promise.allSettled([
      listMyExternalIdentities(),
      getDingTalkConfig(),
    ])
    if (mineRes.status === 'fulfilled' && mineRes.value?.success) {
      identities.value = Array.isArray(mineRes.value.identities) ? mineRes.value.identities : []
    } else if (mineRes.status === 'fulfilled') {
      identitiesError.value =
        mineRes.value?.message || tt('userProfile.externalIdentities.loadFailed', '加载外部账号绑定失败')
    } else {
      identitiesError.value = extractErrorMessage(
        mineRes.reason,
        tt('userProfile.externalIdentities.loadFailed', '加载外部账号绑定失败'),
      )
    }
    if (dtConfigRes.status === 'fulfilled') {
      dingtalkEnabled.value = !!dtConfigRes.value?.success && !!dtConfigRes.value?.enabled
    } else {
      dingtalkEnabled.value = false
    }
  } finally {
    identitiesLoading.value = false
  }
}

const loadInfo = async () => {
  try {
    loading.value = true
    error.value = ''
    const resp = await getCurrentUser()
    if ((resp as any).success && resp.data) {
      userInfo.value = resp.data.user
      await loadIdentities()
    } else {
      error.value = resp.message || t('tenant.messages.fetchFailed')
    }
  } catch (err: any) {
    error.value = err?.message || t('tenant.messages.networkError')
  } finally {
    loading.value = false
  }
}

const handleDingTalkBindReturn = async () => {
  if (typeof window === 'undefined') return
  const pendingBind = sessionStorage.getItem(DINGTALK_BIND_PENDING_KEY) === '1'
  if (!pendingBind) return

  const searchParams = new URLSearchParams(window.location.search)
  const dtCode = String(
    route.query.authCode || route.query.code || searchParams.get('authCode') || searchParams.get('code') || '',
  ).trim()
  const dtState = String(route.query.state || searchParams.get('state') || '').trim()
  const dtError = String(route.query.error || searchParams.get('error') || '').trim()

  if (!dtCode && !dtError) return

  sessionStorage.removeItem(DINGTALK_BIND_PENDING_KEY)

  const cleanedQuery = { ...route.query }
  delete cleanedQuery.code
  delete cleanedQuery.authCode
  delete cleanedQuery.state
  delete cleanedQuery.error
  if (!cleanedQuery.section) {
    cleanedQuery.section = 'userprofile'
  }
  void router.replace({ path: route.path, query: cleanedQuery })

  if (dtError) {
    MessagePlugin.error(tt('userProfile.externalIdentities.bindFailed', '钉钉账号绑定失败，请重试'))
    return
  }
  if (!dtCode || !dtState) return

  try {
    dingtalkBinding.value = true
    const resp = await bindDingTalkCallback({ auth_code: dtCode, state: dtState })
    if (resp?.success) {
      MessagePlugin.success(tt('userProfile.externalIdentities.bindSuccess', '钉钉账号绑定成功'))
      await loadIdentities()
    } else {
      MessagePlugin.error(
        resp?.message || tt('userProfile.externalIdentities.bindFailed', '钉钉账号绑定失败'),
      )
    }
  } catch (err: any) {
    MessagePlugin.error(
      extractErrorMessage(err, tt('userProfile.externalIdentities.bindFailed', '钉钉账号绑定失败')),
    )
  } finally {
    dingtalkBinding.value = false
  }
}

const handleBindDingTalk = async () => {
  if (dingtalkBinding.value) return
  try {
    dingtalkBinding.value = true
    const redirectUri = `${window.location.origin}/platform/settings?section=userprofile`
    const resp = await getDingTalkAuthorizeUrl(redirectUri, 'bind')
    const authorizeUrl = resp?.authorize_url || resp?.authorization_url
    if (!resp?.success || !authorizeUrl) {
      MessagePlugin.error(
        resp?.message || tt('userProfile.externalIdentities.authorizeFailed', '获取钉钉授权链接失败'),
      )
      return
    }
    sessionStorage.setItem(DINGTALK_BIND_PENDING_KEY, '1')
    window.location.href = authorizeUrl
  } catch (err: any) {
    sessionStorage.removeItem(DINGTALK_BIND_PENDING_KEY)
    MessagePlugin.error(
      extractErrorMessage(err, tt('userProfile.externalIdentities.authorizeFailed', '获取钉钉授权链接失败')),
    )
  } finally {
    dingtalkBinding.value = false
  }
}

const handleUnbind = async (source: ExternalIdentitySource) => {
  if (unbindingSource.value) return
  unbindingSource.value = source
  try {
    const resp = await unbindMyExternalIdentity(source)
    if (resp?.success) {
      MessagePlugin.success(tt('userProfile.externalIdentities.unbindSuccess', '已解除外部账号绑定'))
      await loadIdentities()
    } else {
      MessagePlugin.error(
        resp?.message || tt('userProfile.externalIdentities.unbindFailed', '解绑外部账号失败'),
      )
    }
  } catch (err: any) {
    MessagePlugin.error(
      extractErrorMessage(err, tt('userProfile.externalIdentities.unbindFailed', '解绑外部账号失败')),
    )
  } finally {
    unbindingSource.value = ''
  }
}

// ---------------------------------------------------------------------------
// 任务188/A99：飞书 / 企业微信绑定（与钉钉同构）。
//
// 三处必须一致，否则会出现"某个渠道能登不能绑"的半成品：
//   1. 授权 URL 带 state_mode=bind（服务端把它签进载荷，回调侧据此拒绝 login 态混用）；
//   2. 跳转前在 sessionStorage 记 pending 标记，回到设置页时据此识别回调；
//   3. 回调完成后清标记、清 URL 参数、刷新绑定列表。
// ---------------------------------------------------------------------------

const IM_BIND_PENDING_KEY: Record<'feishu' | 'wecom', string> = {
  feishu: 'weknora_feishu_bind',
  wecom: 'weknora_wecom_bind',
}

const feishuBinding = ref(false)
const wecomBinding = ref(false)
/** 各渠道的启用态（未配置时只显示"请联系管理员"）。 */
const imSSOEnabled = reactive<{ feishu: boolean; wecom: boolean }>({
  feishu: false,
  wecom: false,
})

const loadIMSSOConfigs = async () => {
  const [feishu, wecom] = await Promise.all([
    getIMSSOConfig('feishu'),
    getIMSSOConfig('wecom'),
  ])
  imSSOEnabled.feishu = !!feishu.success && !!feishu.enabled
  imSSOEnabled.wecom = !!wecom.success && !!wecom.enabled
}

const handleBindIMSSO = async (provider: 'feishu' | 'wecom') => {
  const loadingRef = provider === 'feishu' ? feishuBinding : wecomBinding
  if (loadingRef.value) return
  const bindLabel = provider === 'feishu' ? '飞书' : '企业微信'
  try {
    loadingRef.value = true
    // 绑定回调回到设置页自身（与钉钉一致），URL 里带 code/state 由
    // handleIMSSOBindReturn 消费。
    const redirectUri = `${window.location.origin}/platform/settings?section=userprofile`
    // 返工 P1-3：必须显式传 'bind'。漏传时服务端按 login 签发 state，
    // BindCallback 校验 mode 失败 → 绑定恒 400（:18081 实测复现）。
    const resp = await getIMSSOAuthorizeURL(provider, redirectUri, '', 'bind')
    const authorizeUrl = resp?.authorize_url
    if (!resp?.success || !authorizeUrl) {
      MessagePlugin.error(
        resp?.message || tt('userProfile.externalIdentities.authorizeFailed', `获取${bindLabel}授权链接失败`),
      )
      return
    }
    sessionStorage.setItem(IM_BIND_PENDING_KEY[provider], '1')
    window.location.href = authorizeUrl
  } catch (err: any) {
    sessionStorage.removeItem(IM_BIND_PENDING_KEY[provider])
    MessagePlugin.error(
      extractErrorMessage(err, tt('userProfile.externalIdentities.authorizeFailed', `获取${bindLabel}授权链接失败`)),
    )
  } finally {
    loadingRef.value = false
  }
}

/** 处理飞书/企微绑定回调（与 handleDingTalkBindReturn 同构）。 */
const handleIMSSOBindReturn = async (provider: 'feishu' | 'wecom') => {
  if (typeof window === 'undefined') return
  if (sessionStorage.getItem(IM_BIND_PENDING_KEY[provider]) !== '1') return

  const searchParams = new URLSearchParams(window.location.search)
  const code = String(
    route.query.code || route.query.authCode || searchParams.get('code') || searchParams.get('authCode') || '',
  ).trim()
  const state = String(route.query.state || searchParams.get('state') || '').trim()
  const oauthError = String(route.query.error || searchParams.get('error') || '').trim()
  if (!code && !oauthError) return

  sessionStorage.removeItem(IM_BIND_PENDING_KEY[provider])

  const cleanedQuery = { ...route.query }
  delete cleanedQuery.code
  delete cleanedQuery.authCode
  delete cleanedQuery.state
  delete cleanedQuery.error
  delete cleanedQuery.sso
  if (!cleanedQuery.section) cleanedQuery.section = 'userprofile'
  void router.replace({ path: route.path, query: cleanedQuery })

  const label = provider === 'feishu' ? '飞书' : '企业微信'
  if (oauthError) {
    MessagePlugin.error(tt('userProfile.externalIdentities.bindFailed', `${label}账号绑定失败，请重试`))
    return
  }
  if (!code || !state) return

  const loadingRef = provider === 'feishu' ? feishuBinding : wecomBinding
  try {
    loadingRef.value = true
    const resp = await imSSOBind(provider, { auth_code: code, state })
    if (resp?.success) {
      MessagePlugin.success(tt('userProfile.externalIdentities.bindSuccess', `${label}账号绑定成功`))
      await loadIdentities()
    } else {
      MessagePlugin.error(
        resp?.message || tt('userProfile.externalIdentities.bindFailed', `${label}账号绑定失败`),
      )
    }
  } catch (err: any) {
    MessagePlugin.error(
      extractErrorMessage(err, tt('userProfile.externalIdentities.bindFailed', `${label}账号绑定失败`)),
    )
  } finally {
    loadingRef.value = false
  }
}

const formatDate = (dateStr: string | undefined) => {
  if (!dateStr) return t('tenant.unknown')
  try {
    const d = new Date(dateStr)
    const fmt = new Intl.DateTimeFormat(locale.value || 'zh-CN', {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    })
    return fmt.format(d)
  } catch {
    return t('tenant.formatError')
  }
}

const resetPasswordForm = () => {
  passwordForm.oldPassword = ''
  passwordForm.newPassword = ''
  passwordForm.confirmPassword = ''
  passwordFormRef.value?.clearValidate?.()
}

const closePasswordPopup = () => {
  if (passwordSubmitting.value) return
  passwordPopupVisible.value = false
  resetPasswordForm()
}

const submitPasswordChange = async () => {
  if (passwordSubmitting.value) return
  const result = await passwordFormRef.value?.validate?.()
  if (result !== true) return

  passwordSubmitting.value = true
  try {
    const resp = await changePassword({
      old_password: passwordForm.oldPassword,
      new_password: passwordForm.newPassword,
    })
    if (!resp.success) {
      MessagePlugin.error(resp.message || t('userProfile.changePassword.failed'))
      return
    }

    passwordPopupVisible.value = false
    MessagePlugin.success(t('userProfile.changePassword.success'))
    resetPasswordForm()

    // Backend revokes all sessions on success; mirror that locally and
    // force a fresh login with the new credential.
    try {
      await logoutApi()
    } catch {
      /* ignore — local cleanup still proceeds */
    }
    authStore.logout()
    router.push('/login')
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('userProfile.changePassword.failed'))
  } finally {
    passwordSubmitting.value = false
  }
}

onMounted(async () => {
  await loadInfo()
  await handleDingTalkBindReturn()
  // 任务188/A99：飞书/企微的绑定回调与启用态探测。
  await handleIMSSOBindReturn('feishu')
  await handleIMSSOBindReturn('wecom')
  await loadIMSSOConfigs()
})
</script>

<style lang="less" scoped>
@import (reference) '@/components/css/settings-section.less';

.user-profile {
  width: 100%;
}

.section-header {
  .settings-section-header();
}

.loading-inline {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 40px 0;
  justify-content: center;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
}

.error-inline {
  padding: 20px 0;
}

.settings-group {
  display: flex;
  flex-direction: column;
  gap: 0;
}

.setting-row {
  .setting-row();
}

.setting-info {
  .setting-info();
}

.setting-control {
  .setting-control();

  .info-value {
    font-size: var(--app-text-base);
    color: var(--td-text-color-primary);
    text-align: right;
    word-break: break-word;
  }

  .info-value--muted {
    color: var(--td-text-color-placeholder);
  }

  .edit-btn {
    flex-shrink: 0;
  }
}

.password-mask {
  letter-spacing: 0.12em;
  color: var(--td-text-color-secondary);
}

.password-popup-inner {
  max-width: 100%;
}

.password-popup-title {
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--td-text-color-primary);
  margin: 0 0 8px;
  line-height: 1.35;
}

.password-popup-hint {
  margin: 0 0 12px;
  font-size: var(--app-text-md);
  line-height: 1.55;
  color: var(--td-text-color-secondary);
}

.password-popup-form {
  :deep(.t-form__item) {
    margin-bottom: 14px;

    &:last-child {
      margin-bottom: 4px;
    }
  }
}

.password-popup-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 16px;
}

.external-identities-section {
  margin-top: 24px;
  padding-top: 24px;
  border-top: 1px solid var(--td-component-stroke);
}

.external-identities-header {
  margin-bottom: 16px;
}

.external-identities-title {
  font-size: var(--app-text-lg);
  font-weight: 500;
  color: var(--td-text-color-primary);
  line-height: 1.4;
  margin-bottom: 4px;
}

.external-identities-desc {
  margin: 0;
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
  line-height: 1.5;
}

.external-identities-loading {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 16px 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

.external-identities-alert {
  margin-top: 8px;
}

.external-identities-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.identity-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 14px 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.identity-card__main {
  flex: 1;
  min-width: 0;
}

.identity-card__title-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}

.identity-card__name {
  font-size: var(--app-text-base);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.identity-card__meta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  line-height: 1.5;
}

.identity-card__hint {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  line-height: 1.5;
}

.identity-code {
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);
}

.identity-card__actions {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>

<style lang="less">
/* t-popup 挂到 body，需全局样式；z-index 需高于设置全屏遮罩（2000）。 */
.user-profile-password-popup-overlay {
  z-index: 3050 !important;
}

:root[theme-mode='dark'] .user-profile-password-popup-overlay .t-popup__content {
  background: rgba(36, 36, 36, 0.92) !important;
  border-color: rgba(255, 255, 255, 0.08) !important;
  box-shadow:
    0 0 0 0.5px rgba(255, 255, 255, 0.05),
    0 2px 4px rgba(0, 0, 0, 0.12),
    0 8px 32px rgba(0, 0, 0, 0.28) !important;
}
</style>
