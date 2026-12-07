import type { AxiosRequestConfig } from 'axios'
import { get, patch, postUpload, put, refreshAccessTokenShared } from '@/utils/request'
import { getApiBaseUrl } from '@/utils/api-base'

/** 任务185/A96：公司品牌、部门空间、成员岗位与 AI 工位配置。 */

export const OFFICE_JOB_CATEGORIES = [
  'engineering', 'product', 'design', 'ops', 'sales', 'finance_hr', 'executive', 'general',
] as const
export type OfficeJobCategory = (typeof OFFICE_JOB_CATEGORIES)[number]

export const OFFICE_THEME_PRESETS = ['modern_blue', 'warm_wood', 'slate_minimal'] as const
export type OfficeThemePreset = (typeof OFFICE_THEME_PRESETS)[number]

export const OFFICE_AI_SEAT_LIMIT = 8
export const OFFICE_LOGO_MAX_BYTES = 2 * 1024 * 1024
export const OFFICE_LOGO_TYPES = ['image/png', 'image/jpeg', 'image/webp']

export interface OfficeBrand {
  name: string
  logo_url?: string
  slogan?: string
  accent_color?: string
  theme_preset?: OfficeThemePreset | string
}

export interface OfficeBrandUpdate {
  name: string
  slogan?: string
  accent_color?: string
  theme_preset?: OfficeThemePreset
}

export interface TenantOfficeConfig {
  zone_color: string
  floor_no: number
  sort_order: number
  zone_style?: string
  capacity?: number
  description?: string
}

export interface OfficeDepartmentUpdate {
  name: string
  office_config: TenantOfficeConfig
}

export interface OfficeMemberProfile {
  job_title: string
  job_category: OfficeJobCategory
  seat_index: number
  avatar_variant?: string
  /**
   * 公司管理员编辑跨部门兼任员工时必填：指明要更新哪个空间的成员行。
   * 不传时后端回退到按 tenant_id 升序的第一条，可能与列表显示不一致。
   */
  target_tenant_id?: number
}

export interface OfficeWeatherBackendSnapshot {
  temperature_c: number
  humidity_pct: number
  precipitation_mm: number
  cloud_cover_pct: number
  wind_speed_kmh: number
  weather_code: number
  scene_weather: 'clear' | 'breeze' | 'rain' | 'snow'
  condition_label: string
  source: string
  degraded: boolean
  updated_at: string
}

export interface OfficeAISeatAgent {
  id: string
  name: string
  visibility?: string
  office_seat_enabled?: boolean
  enabled?: boolean
}

export interface OfficeAISeatAutomation {
  id: string
  name: string
  office_seat_enabled?: boolean
  enabled?: boolean
  status?: string
}

export interface OfficeAISeatConfig {
  agents: OfficeAISeatAgent[]
  automations: OfficeAISeatAutomation[]
}

export interface OfficeAISeatUpdate {
  agent_ids: string[]
  automation_ids: string[]
  create_agent?: {
    name: string
    description?: string
  }
}

type ApiEnvelope<T> = { success: boolean; data: T; message?: string }

function tenantBase(tenantId: number | string) {
  return `/api/v1/tenants/${encodeURIComponent(String(tenantId))}`
}

function departmentQuery(deptTenantId?: number) {
  return deptTenantId ? `?dept_tenant_id=${encodeURIComponent(String(deptTenantId))}` : ''
}

export function getOfficeBrand(tenantId: number | string) {
  return get<ApiEnvelope<OfficeBrand>>(`${tenantBase(tenantId)}/office/brand`)
}

export function updateOfficeBrand(tenantId: number | string, input: OfficeBrandUpdate) {
  return put<ApiEnvelope<OfficeBrand>>(`${tenantBase(tenantId)}/office/brand`, input)
}

export function uploadOfficeLogo(tenantId: number | string, file: File) {
  const form = new FormData()
  form.append('file', file)
  return postUpload(`${tenantBase(tenantId)}/office/brand/logo`, form)
}

/**
 * 受鉴权的 Logo Blob 读取。<img src> 无法携带 Bearer，必须由调用方创建
 * object URL；响应非 2xx 时抛错，不能把 JSON 错误体当图片渲染。
 */
export async function fetchOfficeLogoBlob(tenantId: number | string, logoUrl: string): Promise<Blob> {
  const token = localStorage.getItem('weknora_token')
  if (!token) throw new Error('Office logo requires authentication')
  const selectedTenantId = localStorage.getItem('weknora_selected_tenant_id')?.trim()
  const base = getApiBaseUrl()
  const url = logoUrl.startsWith('/api/') ? `${base}${logoUrl}` : logoUrl
  const doFetch = (bearer: string) =>
    fetch(url, {
      method: 'GET',
      credentials: 'same-origin',
      headers: {
        Authorization: `Bearer ${bearer}`,
        'X-Tenant-ID': selectedTenantId || String(tenantId),
        Accept: 'image/png,image/jpeg,image/webp',
      },
    })
  let response = await doFetch(token)
  if (response.status === 401 && typeof refreshAccessTokenShared === 'function') {
    try {
      const refreshed = await refreshAccessTokenShared()
      if (refreshed) {
        response = await doFetch(refreshed)
      }
    } catch {
      // Fall through to HTTP status rejection after refresh cleanup
    }
  }
  if (!response.ok) throw new Error(`Office logo fetch failed (HTTP ${response.status})`)
  return response.blob()
}

export function updateOfficeDepartment(
  tenantId: number | string,
  departmentId: number,
  input: OfficeDepartmentUpdate,
  config?: AxiosRequestConfig,
) {
  const endpoint = `${tenantBase(tenantId)}/departments/${encodeURIComponent(String(departmentId))}`
  return config !== undefined
    ? patch<ApiEnvelope<unknown>>(endpoint, input, config)
    : patch<ApiEnvelope<unknown>>(endpoint, input)
}

export function updateOfficeMemberProfile(
  tenantId: number | string,
  userId: string,
  input: OfficeMemberProfile,
) {
  return patch<ApiEnvelope<OfficeMemberProfile>>(
    `${tenantBase(tenantId)}/members/${encodeURIComponent(userId)}/profile`,
    input,
  )
}

export function getOfficeAISeats(tenantId: number | string, deptTenantId?: number) {
  return get<ApiEnvelope<OfficeAISeatConfig>>(
    `${tenantBase(tenantId)}/office/ai-seats${departmentQuery(deptTenantId)}`,
  )
}

export function updateOfficeAISeats(
  tenantId: number | string,
  deptTenantId: number | undefined,
  input: OfficeAISeatUpdate,
) {
  return put<ApiEnvelope<OfficeAISeatConfig>>(
    `${tenantBase(tenantId)}/office/ai-seats${departmentQuery(deptTenantId)}`,
    input,
  )
}

export function updateMyOfficeAvatar(avatarVariant: string) {
  return put<ApiEnvelope<{ avatar_variant: string }>>('/api/v1/me/office-avatar', {
    avatar_variant: avatarVariant,
  })
}

export function getOfficeWeather(lat?: number, lon?: number) {
  const params = new URLSearchParams()
  if (typeof lat === 'number' && Number.isFinite(lat)) params.set('lat', lat.toFixed(2))
  if (typeof lon === 'number' && Number.isFinite(lon)) params.set('lon', lon.toFixed(2))
  const qs = params.toString()
  return get<ApiEnvelope<OfficeWeatherBackendSnapshot>>(
    `/api/v1/office/weather${qs ? `?${qs}` : ''}`,
  )
}
