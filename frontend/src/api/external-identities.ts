import { del, get, post } from '@/utils/request'

export type ExternalIdentitySource = 'dingtalk' | 'feishu' | 'wecom'

export interface ExternalIdentityItem {
  id: string
  source: ExternalIdentitySource | string
  external_user_id: string
  external_union_id?: string
  org_node_external_id?: string
  created_at?: string
  updated_at?: string
}

export interface MyExternalIdentitiesResponse {
  success: boolean
  identities: ExternalIdentityItem[]
  message?: string
}

export interface UnbindExternalIdentityResponse {
  success: boolean
  message?: string
}

export interface DingTalkConfigResponse {
  success: boolean
  enabled: boolean
}

export interface DingTalkAuthorizeUrlResponse {
  success: boolean
  authorize_url?: string
  authorization_url?: string
  state?: string
  message?: string
}

export interface BindDingTalkCallbackPayload {
  auth_code: string
  state: string
}

export interface BindDingTalkCallbackResponse {
  success: boolean
  identity?: ExternalIdentityItem
  message?: string
}

export function listMyExternalIdentities(): Promise<MyExternalIdentitiesResponse> {
  return get<MyExternalIdentitiesResponse>('/api/v1/auth/external-identities/mine')
}

export function unbindMyExternalIdentity(source: string): Promise<UnbindExternalIdentityResponse> {
  return del<UnbindExternalIdentityResponse>(
    `/api/v1/auth/external-identities/mine/${encodeURIComponent(source)}`,
  )
}

export async function getDingTalkConfig(): Promise<DingTalkConfigResponse> {
  try {
    return await get<DingTalkConfigResponse>('/api/v1/auth/dingtalk/config')
  } catch {
    return { success: false, enabled: false }
  }
}

export function getDingTalkAuthorizeUrl(
  redirectUri: string,
  stateMode: 'bind' | 'login' = 'bind',
): Promise<DingTalkAuthorizeUrlResponse> {
  const params = new URLSearchParams({
    redirect_uri: redirectUri,
    state_mode: stateMode,
  })
  return get<DingTalkAuthorizeUrlResponse>(`/api/v1/auth/dingtalk/url?${params.toString()}`)
}

export const getDingTalkAuthorizeURL = getDingTalkAuthorizeUrl

export function bindDingTalkCallback(
  payload: BindDingTalkCallbackPayload,
): Promise<BindDingTalkCallbackResponse> {
  return post<BindDingTalkCallbackResponse>('/api/v1/auth/dingtalk/bind', payload)
}
