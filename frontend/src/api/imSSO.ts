/**
 * 任务188/A99（design D5 第 2 条）：三端 IM 统一单点登录的前端接口层。
 *
 * 设计要点：
 *  1. **渠道同构**：钉钉沿用既有 `api/auth` 里的函数（100% 兼容），飞书/企微
 *     走这里；三者形状一致（config / url / callback / bind），组件不必分支。
 *  2. **回跳路径只传不安全输入**：`redirect_path` 由前端从 URL 取，服务端负责
 *     白名单归一；前端拿到响应的 `redirect_path` 后再跳转，**绝不自己拼 URL**。
 *  3. 所有失败都归一成 `{success:false}`，调用方只负责展示文案。
 */
import { get, post } from '@/utils/request'
import { getApiBaseUrl } from '@/utils/api-base'
import { sanitizeInternalRedirect } from '@/utils/safeInternalRedirect'
import type { LoginResponse } from '@/api/auth'

// 站内回跳白名单在 `@/utils/safeInternalRedirect`（零依赖纯函数，便于单测）。
// 这里 re-export，让调用方只需认一个模块。
export { sanitizeInternalRedirect } from '@/utils/safeInternalRedirect'

/** 三端 IM 渠道标识（与后端 external_identities.source 同值）。 */
export type IMSSOProvider = 'dingtalk' | 'feishu' | 'wecom'

/** 全部渠道（登录页按钮顺序即此顺序）。 */
export const IM_SSO_PROVIDERS: readonly IMSSOProvider[] = ['dingtalk', 'feishu', 'wecom'] as const

/** `/auth/{provider}/config` 响应。 */
export interface IMSSOConfigResponse {
  success: boolean
  enabled: boolean
  provider?: string
}

/** `/auth/{provider}/url` 响应。 */
export interface IMSSOAuthorizeURLResponse {
  success: boolean
  provider?: string
  authorize_url?: string
  state?: string
  /** 服务端归一后的站内回跳路径（非法时为空串）。 */
  redirect_path?: string
  message?: string
}

/** `/auth/{provider}/callback` 响应（在既有登录响应上补 provider 与回跳）。 */
export interface IMSSOCallbackResponse extends LoginResponse {
  provider?: string
  redirect_path?: string
  reason?: string
}

/**
 * 站内回跳白名单（前端侧）——实现见 `@/utils/safeInternalRedirect`。
 *
 * 与服务端 `ValidateSafeInternalRedirect` 保持**同一套拒绝规则**：
 * 双端都校验，任何一端被绕过时另一端仍能挡住。
 */

/** 取某渠道的登录配置。 */
export async function getIMSSOConfig(provider: IMSSOProvider): Promise<IMSSOConfigResponse> {
  try {
    const response = await get(`/api/v1/auth/${provider}/config`)
    return response as unknown as IMSSOConfigResponse
  } catch {
    return { success: false, enabled: false }
  }
}

/**
 * 取某渠道的授权 URL。
 *
 * `redirectPath` 是登录完成后要回的**站内路径**（例如 IM 批示卡片的
 * `/platform/my-collaboration?directive_id=x`）。它在服务端进 HMAC 签名载荷，
 * 客户端改不动。
 */
export async function getIMSSOAuthorizeURL(
  provider: IMSSOProvider,
  redirectURI: string,
  redirectPath?: string,
): Promise<IMSSOAuthorizeURLResponse> {
  try {
    const params = new URLSearchParams({ redirect_uri: redirectURI })
    const safePath = sanitizeInternalRedirect(redirectPath)
    if (safePath) params.set('redirect_path', safePath)
    const response = await get(`/api/v1/auth/${provider}/url?${params.toString()}`)
    return response as unknown as IMSSOAuthorizeURLResponse
  } catch (error: any) {
    return { success: false, message: error?.message || '' }
  }
}

/** 用授权码完成登录。 */
export async function imSSOCallback(
  provider: IMSSOProvider,
  data: { auth_code: string; state: string },
): Promise<IMSSOCallbackResponse> {
  try {
    const response = await post(`/api/v1/auth/${provider}/callback`, data)
    return response as unknown as IMSSOCallbackResponse
  } catch (error: any) {
    return { success: false, message: error?.message || '' } as IMSSOCallbackResponse
  }
}

/** 已登录用户扫码绑定该渠道。 */
export async function imSSOBind(
  provider: IMSSOProvider,
  data: { auth_code: string; state: string },
): Promise<{ success: boolean; message?: string }> {
  try {
    const response = await post(`/api/v1/auth/${provider}/bind`, data)
    return response as unknown as { success: boolean; message?: string }
  } catch (error: any) {
    return { success: false, message: error?.message || '' }
  }
}

/**
 * 计算某渠道的回调地址（IdP 会跳回这里，带 code/state）。
 *
 * 钉钉沿用 `window.location.pathname`（既有行为，保持兼容）；
 * 飞书/企微走**后端回调地址**，由后端交换身份后把结果交给前端。
 *
 * 说明：这里返回的是 `redirect_uri`（IdP → 我们），与 `redirect_path`
 * （我们 → 目标页面）是两件事，不要混用。
 */
export function imSSORedirectURI(provider: IMSSOProvider): string {
  const origin = window.location.origin
  const base = getApiBaseUrl()
  if (provider === 'dingtalk') {
    return `${origin}${window.location.pathname}`
  }
  return `${origin}${base}/api/v1/auth/${provider}/callback`
}

/**
 * 从当前 URL 解析渠道回调参数。
 *
 * 三端参数名不同（钉钉 `authCode`/`code`、飞书 `code`、企微 `code`），
 * 统一在这里归一，登录页不必各自判断。
 */
export function parseIMSSOCallbackQuery(query: Record<string, unknown>): {
  provider: IMSSOProvider | null
  code: string
  state: string
} {
  const code = String(query.authCode || query.code || '').trim()
  const state = String(query.state || '').trim()
  const explicit = String(query.sso || '').trim().toLowerCase()
  let provider: IMSSOProvider | null = null
  if (explicit === 'dingtalk' || explicit === 'feishu' || explicit === 'wecom') {
    provider = explicit
  } else if (code && state) {
    // 没有显式 sso 参数时按"钉钉兼容路径"处理（历史行为）。
    provider = 'dingtalk'
  }
  return { provider, code, state }
}
