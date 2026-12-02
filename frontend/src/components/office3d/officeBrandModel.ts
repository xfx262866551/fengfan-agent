/**
 * 任务186/187 复核返工 P2-1②：品牌纯逻辑层（**零 three / 零 DOM 绘制**）。
 *
 * 为什么单独一个文件：`OfficeCollaborationView.vue` 只用到
 * brandInputFrom / brandVersionOf / normalizeAccentColor / loadLogoBitmap
 * 四个工具，若从 `OfficeBrandRenderer.ts` 取，就会把整个 three 拖进
 * 视图组件的静态依赖图 —— 2D / 列表降级用户也要下载 vendor-three，
 * 与「three 严格懒加载」的构建契约（assert-three-lazy.mjs）冲突。
 *
 * 约束：
 *   - 本文件**不得** import three，也不得碰 WebGL；
 *   - 绘制/建材质留在 OfficeBrandRenderer.ts（那里才 import three）。
 *
 * 可测性：所有需要环境的能力（API 前缀、鉴权头）都通过**显式参数**注入，
 * 默认值才去读运行环境。这样单测可以直接 import 本文件并传入桩，
 * 不需要 vm/eval 之类的动态执行。
 */
import { getApiBaseUrl } from '../../utils/api-base'

import type { OfficeCompanyBrand } from '../../api/officeCollaboration'

/** 品牌渲染所需的最小输入（与后端白名单 DTO 对齐）。 */
export interface OfficeBrandInput {
  name?: string
  slogan?: string
  accentColor?: string
  logoUrl?: string
}

/** 企业主色兜底：未配置时用产品主色（与 TDesign 品牌色一致）。 */
export const DEFAULT_ACCENT_COLOR = '#0052d9'

/** 校验并规范化 Hex 主色（不合法时回落默认色，绝不把非法值喂给 three）。 */
export function normalizeAccentColor(raw?: string): string {
  if (!raw) return DEFAULT_ACCENT_COLOR
  const value = raw.trim()
  return /^#[0-9a-fA-F]{6}$/.test(value) ? value.toLowerCase() : DEFAULT_ACCENT_COLOR
}

/** 品牌版本串：参与 layoutSignature，变化即重建品牌层。 */
export function brandVersionOf(brand?: OfficeBrandInput | null): string {
  if (!brand) return 'none'
  return [
    brand.name || '',
    brand.slogan || '',
    normalizeAccentColor(brand.accentColor),
    brand.logoUrl || '',
  ].join('|')
}

/** 从白名单 DTO 取品牌输入。 */
export function brandInputFrom(brand?: OfficeCompanyBrand | null): OfficeBrandInput {
  if (!brand) return {}
  return {
    name: brand.name,
    slogan: brand.slogan,
    accentColor: brand.accent_color,
    logoUrl: brand.logo_url,
  }
}

/** Logo 位图类型别名（只在类型上用 CanvasImageSource，不引入任何 DOM 依赖）。 */
export type OfficeLogoBitmap = CanvasImageSource & { width: number; height: number }

/** 读取鉴权上下文的最小面（默认实现读 localStorage，测试直接注入）。 */
export interface LogoRequestContext {
  /** Bearer 令牌（`weknora_token`）。 */
  token?: string
  /** 当前选中租户（`weknora_selected_tenant_id`）。 */
  selectedTenantId?: string
}

/** 从浏览器存储读鉴权上下文（非浏览器环境返回空对象，不抛错）。 */
export function readLogoRequestContext(): LogoRequestContext {
  if (typeof localStorage === 'undefined') return {}
  return {
    token: localStorage.getItem('weknora_token') || '',
    selectedTenantId: localStorage.getItem('weknora_selected_tenant_id')?.trim() || '',
  }
}

/**
 * 把服务端 Logo 地址补成同源可请求的路径。
 *
 * 后端返回的是 `/api/v1/tenants/...`（不带部署前缀）；应用可能挂在
 * `/app/weknora/` 之类子路径下（getApiBaseUrl 从 BASE_URL 推导），
 * 所以必须补前缀，否则请求会打到站点根而 404。
 * 已经是绝对 URL 的（http/https/data/blob）原样返回。
 */
export function resolveLogoRequestUrl(logoUrl: string, baseUrl?: string): string {
  if (!logoUrl) return ''
  if (/^(https?:|data:|blob:)/i.test(logoUrl)) return logoUrl
  const base = (baseUrl ?? getApiBaseUrl()).replace(/\/+$/, '')
  const path = logoUrl.startsWith('/') ? logoUrl : `/${logoUrl}`
  return base ? `${base}${path}` : path
}

/**
 * Logo 请求头：Bearer + X-Tenant-ID。
 *
 * 任务186/187 复核返工 P1-4：旧实现只带 Bearer，漏了 `X-Tenant-ID`，
 * 在多租户/子路径部署下后端解析不到租户 → 401/403 → 品牌层永远回落帆标。
 * 租户 ID 取 `weknora_selected_tenant_id`，兜底用调用方传入的 tenantId。
 */
export function logoRequestHeaders(
  tenantId?: number | string,
  context?: LogoRequestContext,
): Record<string, string> {
  const ctx = context ?? readLogoRequestContext()
  const headers: Record<string, string> = {}
  if (ctx.token) headers.Authorization = `Bearer ${ctx.token}`
  const selected = ctx.selectedTenantId?.trim() || ''
  const resolved = selected || (tenantId === undefined || tenantId === null ? '' : String(tenantId))
  if (resolved) headers['X-Tenant-ID'] = resolved
  return headers
}

/** 服务端允许的位图 MIME 白名单（后端已挡 SVG/HTML，这里再兜一层）。 */
const LOGO_MIME_RE = /^image\/(png|jpeg|webp)$/

/** Logo 加载的注入面（测试用；生产走默认实现）。 */
export interface LogoLoadOptions {
  tenantId?: number | string
  baseUrl?: string
  context?: LogoRequestContext
  fetchImpl?: typeof fetch
  createBitmapImpl?: (blob: Blob) => Promise<ImageBitmap>
}

/**
 * 异步加载受鉴权保护的 Logo 为位图。
 *
 * 用 `fetch` + `createImageBitmap` 而不是 `THREE.TextureLoader`：
 * Logo 端点要求 `Authorization: Bearer` 与 `X-Tenant-ID`，且必须同源
 * （避免污染 canvas）。任何失败都返回 null，由调用方走兜底帆标。
 *
 * 调用方负责在替换/卸载时 `close()` 旧位图（ImageBitmap 持有解码后的
 * 图像内存，不 close 会随品牌刷新累积）。
 */
export async function loadLogoBitmap(
  logoUrl?: string,
  options: LogoLoadOptions = {},
): Promise<ImageBitmap | null> {
  const doFetch = options.fetchImpl ?? (typeof fetch === 'function' ? fetch : undefined)
  const createBitmap =
    options.createBitmapImpl
    ?? (typeof createImageBitmap === 'function' ? createImageBitmap : undefined)
  if (!logoUrl || !doFetch || !createBitmap) return null
  const url = resolveLogoRequestUrl(logoUrl, options.baseUrl)
  if (!url) return null
  try {
    const response = await doFetch(url, {
      method: 'GET',
      credentials: 'same-origin',
      headers: logoRequestHeaders(options.tenantId, options.context),
    })
    if (!response.ok) return null
    const blob = await response.blob()
    // 只接受位图：显式拒绝 SVG（服务端已挡，这里再兜一层）。
    if (!LOGO_MIME_RE.test(blob.type)) return null
    return await createBitmap(blob)
  } catch {
    return null
  }
}

/** 释放 ImageBitmap（无 close 的实现/普通 CanvasImageSource 也能安全调用）。 */
export function closeLogoBitmap(bitmap: OfficeLogoBitmap | null | undefined): void {
  if (!bitmap) return
  const closable = bitmap as unknown as { close?: () => void }
  if (typeof closable.close === 'function') closable.close()
}
