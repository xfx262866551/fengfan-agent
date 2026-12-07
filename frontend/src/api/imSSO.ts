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
import { sanitizeInternalRedirect } from '@/utils/safeInternalRedirect'
import type { LoginResponse } from '@/api/auth'

// 站内回跳白名单在 `@/utils/safeInternalRedirect`（零依赖纯函数，便于单测）。
// 这里 re-export，让调用方只需认一个模块。
export { sanitizeInternalRedirect } from '@/utils/safeInternalRedirect'

/** 三端 IM 渠道标识（与后端 external_identities.source 同值）。 */
export type IMSSOProvider = 'dingtalk' | 'feishu' | 'wecom'

/** 全部渠道（登录页按钮顺序即此顺序）。 */
export const IM_SSO_PROVIDERS: readonly IMSSOProvider[] = ['dingtalk', 'feishu', 'wecom'] as const

/**
 * state 的用途模式（返工 P1-3）。
 *
 * 服务端签发的 state 里带 `mode`，回调端点据此校验"这次授权是拿来登录的
 * 还是拿来绑定的"。两个入口必须传对，否则回调必然 400。
 */
export type IMSSOStateMode = 'login' | 'bind'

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
 *
 * `stateMode`（返工 P1-3）决定服务端签发哪种 state：
 *  - `login`（默认）：回调走 `/auth/{provider}/callback` 换登录态；
 *  - `bind`：回调走 `/auth/{provider}/bind` 把身份绑到**已登录**用户。
 * 绑定入口漏传 bind 时服务端按 login 签发，BindCallback 校验 bind 必然
 * 失败返回 400——这是 :18081 实测复现过的"绑定必败"。
 */
export async function getIMSSOAuthorizeURL(
  provider: IMSSOProvider,
  redirectURI: string,
  redirectPath?: string,
  stateMode: IMSSOStateMode = 'login',
): Promise<IMSSOAuthorizeURLResponse> {
  try {
    const params = new URLSearchParams({ redirect_uri: redirectURI })
    const safePath = sanitizeInternalRedirect(redirectPath)
    if (safePath) params.set('redirect_path', safePath)
    params.set('state_mode', stateMode)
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
    return {
      success: false,
      message: error?.message || '',
      ...(error?.reason ? { reason: error.reason } : {}),
    } as IMSSOCallbackResponse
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
 * **三端统一指向前端登录页**（返工 P1-2）。原因：飞书/企微的 IdP 走的是
 * 浏览器 **GET** 跳转，而后端只注册了 POST JSON 回调——把 redirect_uri
 * 指到后端 `/api/v1/auth/{provider}/callback` 必然被全局 Auth 拦成 401。
 * 正确的链路是：IdP → GET 登录页（带 code/state）→ 登录页解析出渠道
 * （从 state 签名载荷读，或 `?sso=` 显式指定）→ 前端 POST 调后端换身份。
 *
 * 钉钉沿用同一形态（历史上 redirect_uri 就是登录页），因此三端一致，
 * 登录页不必按渠道分支计算回调地址。
 *
 * 说明：这里返回的是 `redirect_uri`（IdP → 我们），与 `redirect_path`
 * （我们 → 目标页面）是两件事，不要混用。
 */
export function imSSORedirectURI(_provider: IMSSOProvider): string {
  return `${window.location.origin}${window.location.pathname}`
}

/** 从 state 载荷里读出渠道名（base64url(payload).hmac 的第一段）。 */
export function providerFromState(state: string): IMSSOProvider | null {
  const raw = String(state || '').trim()
  if (!raw.includes('.')) return null
  try {
    const payloadPart = raw.split('.')[0]
    // base64url → base64（补齐 padding），再按 UTF-8 解码。
    const b64 = payloadPart.replace(/-/g, '+').replace(/_/g, '/')
    const padded = b64 + '='.repeat((4 - (b64.length % 4)) % 4)
    const binary = atob(padded)
    const bytes = Uint8Array.from(binary, (ch) => ch.charCodeAt(0))
    const json = new TextDecoder().decode(bytes)
    const payload = JSON.parse(json) as { provider?: unknown }
    const provider = String(payload?.provider ?? '').trim().toLowerCase()
    if (provider === 'dingtalk' || provider === 'feishu' || provider === 'wecom') {
      return provider
    }
    return null
  } catch {
    // 载荷不是可解析 JSON：交给调用方的兜底逻辑（或按非法 state 处理）。
    return null
  }
}

/**
 * 从当前 URL 解析渠道回调参数。
 *
 * 渠道判定优先级（返工 P1-2）：
 *  1. `?sso=` 显式参数（我们自己的回跳可带）；
 *  2. **state 载荷里的 provider**（IdP 回跳只带 code/state，这是唯一可靠来源）；
 *  3. 兼容兜底：有 code+state 但两处都没有渠道信息时按钉钉处理（历史行为）。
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
  } else {
    provider = providerFromState(state)
  }
  if (!provider && code && state) {
    // 没有渠道信息时按"钉钉兼容路径"处理（历史行为）。
    provider = 'dingtalk'
  }
  return { provider, code, state }
}
