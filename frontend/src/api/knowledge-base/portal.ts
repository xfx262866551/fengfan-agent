import { get, post, put, del } from '../../utils/request'

// 任务179/A90：Wiki 只读知识门户 API。
//
// 两组端点，权限模型不同：
//   - 管理面（/knowledge-bases/:id/portal*）走登录态，服务端按层级写门判定；
//   - 公开面（/portal/:slug*）按 access_mode 用登录态或 scoped_token。
//
// ⚠️ token_hash 永不出现在响应里；明文令牌只在签发/轮换的响应中出现一次。

export type PortalAccessMode = 'company_auth' | 'department_auth' | 'scoped_token'
export type PortalStatus = 'published' | 'revoked'

export interface WikiPortal {
  id: string
  kb_id: string
  slug: string
  title: string
  description: string
  access_mode: PortalAccessMode
  /** 是否已签发 scoped_token（只给布尔，绝不回显哈希或明文）。 */
  has_token: boolean
  expires_at?: string
  status: PortalStatus
  published_by: string
  created_at: string
  updated_at: string
}

export interface PortalPublishPayload {
  slug?: string
  title?: string
  description?: string
  access_mode?: PortalAccessMode
  expires_at?: string
}

export interface PortalCatalogNode {
  slug: string
  title: string
  page_type: string
  depth: number
  sort_order: number
  category?: string
  children?: PortalCatalogNode[]
}

export interface PortalPageRef {
  slug: string
  title: string
}

export interface PortalPageView {
  slug: string
  title: string
  summary: string
  content: string
  page_type: string
  category?: string
  updated_at: string
  in_links?: string[]
  out_links?: string[]
  backlinks?: PortalPageRef[]
}

export interface PortalSearchHit {
  slug: string
  title: string
  snippet: string
  page_type: string
}

export function getPortal(kbId: string) {
  // 任务190/A101（8-DEF-2）：`published:false` 表示「有写权限但还没发布」，
  // 与 403/404 是**完全不同**的语义。服务端现在对这种情况返回 200 + data:null，
  // 调用方据此显示「未发布」，不再误报为无权限。
  return get<{ success?: boolean; data: WikiPortal | null; published?: boolean }>(
    `/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/portal`,
  )
}

export function publishPortal(kbId: string, payload: PortalPublishPayload) {
  return put<{ success?: boolean; data: WikiPortal }>(
    `/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/portal`,
    payload,
  )
}

export function deletePortal(kbId: string) {
  return del<{ success?: boolean }>(
    `/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/portal`,
  )
}

export function revokePortal(kbId: string) {
  return post<{ success?: boolean; data: WikiPortal }>(
    `/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/portal/revoke`,
    {},
  )
}

/**
 * 签发/轮换 scoped_token。
 *
 * 返回的 `token` 是**明文**，只在这一次响应里出现：前端必须提示用户立即保存，
 * 之后服务端只有哈希，无法再次回显。
 */
export function rotatePortalToken(kbId: string, expiresAt?: string) {
  return post<{ success?: boolean; data: { portal: WikiPortal; token: string } }>(
    `/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/portal/token`,
    expiresAt ? { expires_at: expiresAt } : {},
  )
}

export function revokePortalToken(kbId: string) {
  return del<{ success?: boolean; data: WikiPortal }>(
    `/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/portal/token`,
  )
}

/** 公开面：门户元信息 + 目录树。token 仅在 scoped_token 档需要。 */
export function fetchPortalMeta(slug: string, token?: string) {
  return getPortalRequest<{ success?: boolean; data: {
    slug: string
    title: string
    description: string
    access_mode: PortalAccessMode
    catalog: PortalCatalogNode[]
  } }>(`/api/v1/portal/${encodeURIComponent(slug)}`, token)
}

/** 公开面：门户单页。 */
export function fetchPortalPage(slug: string, pageSlug: string, token?: string) {
  // 任务179/A90 返工 P1-4：页面 slug 可能是层级路径（guides/travel-policy），
  // 整体 encodeURIComponent 会把 "/" 编成 %2F 而服务端通配路由按路径段匹配，
  // 需要逐段编码后重新用 "/" 连接。
  const encodedPage = String(pageSlug || '')
    .split('/')
    .filter((segment) => segment !== '')
    .map(encodeURIComponent)
    .join('/')
  return getPortalRequest<{ success?: boolean; data: PortalPageView }>(
    `/api/v1/portal/${encodeURIComponent(slug)}/pages/${encodedPage}`,
    token,
  )
}

/** 公开面：门户内检索。 */
export function searchPortal(slug: string, query: string, token?: string, limit = 20) {
  const qs = `query=${encodeURIComponent(query)}&limit=${limit}`
  return getPortalRequest<{ success?: boolean; data: PortalSearchHit[] }>(
    `/api/v1/portal/${encodeURIComponent(slug)}/search?${qs}`,
    token,
  )
}

/**
 * 公开面统一走 X-Portal-Token 头而不是查询串。
 *
 * 查询串里的令牌会进访问日志、Referer 和浏览器历史；头部只在本次请求里出现。
 * 服务端两种都接受（链接分享场景需要查询串），但本客户端只用头。
 */
function getPortalRequest<T>(url: string, token?: string) {
  return get<T>(url, token ? { headers: { 'X-Portal-Token': token } } : undefined)
}
