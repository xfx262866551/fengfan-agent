import { del, get, post, put } from '@/utils/request'

// 阶段 1d（组织架构与知识库授权）前端 API。
// 后端路由见 internal/router/routes_auth_tenant.go 的 /tenants/departments*、
// /tenants/join-requests*、/tenants/kb-borrow-requests*、/tenants/kb-grants*、
// /tenants/kb-shares-personal。所有 true-403 判定在后端，前端过滤仅为体验。

export interface Department {
  id: number
  name: string
  parent_id?: number
  status: string
  member_count: number
  office_config?: { zone_color?: string; floor_no?: number; sort_order?: number; zone_style?: string }
  created_at?: string
}

export interface DepartmentManager {
  user_id: string
  username?: string
  email?: string
  department_id: number
}

export interface DepartmentKB {
  kb_id: string
  kb_name: string
  department_id: number
  department_name: string
  document_count: number
}

// 任务70/A61：设部门管理者时的公司员工候选项。
export interface CompanyMember {
  user_id: string
  username?: string
  email?: string
  department_id?: number
  department_name?: string
  role?: string
  // 任务185/A96：岗位与固定工位配置。
  job_title?: string
  job_category?: string
  seat_index?: number
}

export interface DepartmentJoinRequest {
  id: string
  user_id: string
  username?: string
  email?: string
  dept_tenant_id: number
  reason?: string
  status: string
  reviewed_by?: string
  reviewed_at?: string
  created_at?: string
}

export interface BorrowRequest {
  id: string
  batch_id: string
  kb_id: string
  requester_user_id: string
  owner_tenant_id: number
  days?: number | null
  reason?: string
  status: string
  target?: string
  reviewed_by?: string
  reviewed_at?: string
  // 任务39/A34：审批意见（拒绝理由/批准说明，null = 未填写）。
  review_comment?: string | null
  grant_id?: string | null
  created_at?: string
  // /mine 视图回填字段（KBBorrowRequestView）。
  kb_name?: string
  grant_expires_at?: string | null
  reviewed_by_name?: string
  // 任务175/P2：待审批队列的申请人姓名/邮箱（后端按 users 表补全，
  // requester_user_id 仍保留用于兜底与向后兼容）。
  username?: string
  email?: string
}

export interface KBGrant {
  id: string
  kb_id: string
  kb_name?: string
  grant_kind: 'borrow' | 'share' | 'assign'
  grantee_user_id?: string
  grantee_tenant_id?: number
  access_level: string
  expires_at?: string | null
  parent_grant_id?: string | null
  granted_by: string
  approved_by?: string | null
  status: string
  created_at?: string
}

// ---- 部门管理（公司管理员） ----

export const listDepartments = (): Promise<any> => get('/api/v1/tenants/departments')

export const createDepartment = (name: string): Promise<any> => post('/api/v1/tenants/departments', { name })

export const setDepartmentStatus = (id: number, status: 'active' | 'disabled'): Promise<any> =>
  put(`/api/v1/tenants/departments/${id}/status`, { status })

export const listDepartmentManagers = (id: number): Promise<any> =>
  get(`/api/v1/tenants/departments/${id}/managers`)

export const setDepartmentManager = (id: number, userId: string): Promise<any> =>
  post(`/api/v1/tenants/departments/${id}/managers`, { user_id: userId })

export const unsetDepartmentManager = (id: number, userId: string): Promise<any> =>
  del(`/api/v1/tenants/departments/${id}/managers/${userId}`)

export interface AddDepartmentMemberPayload {
  email: string
  role?: 'contributor' | 'viewer' | 'admin'
  create_account?: boolean
  username?: string
  password?: string
  job_title?: string
  job_category?: string
}

export interface AddDepartmentMemberResult {
  user_id: string
  username: string
  email: string
  department_id: number
  department_name: string
  role: string
  job_title?: string
  job_category?: string
  generated_password?: string
}

export const addDepartmentMember = (
  id: number,
  payload: AddDepartmentMemberPayload,
): Promise<{ success?: boolean; data?: AddDepartmentMemberResult }> =>
  post(`/api/v1/tenants/departments/${id}/members`, payload)

export const listDepartmentKBs = (): Promise<any> => get('/api/v1/tenants/departments/kbs')

// 任务70/A61：公司员工列表（设部门管理者下拉用；仅公司管理者可读）。
export const listCompanyMembers = (): Promise<any> => get('/api/v1/tenants/company-members')

// ---- 加入申请（A51） ----

export const createJoinRequest = (deptTenantId: number, reason?: string): Promise<any> =>
  post('/api/v1/tenants/join-requests', { dept_tenant_id: deptTenantId, reason: reason || '' })

export const listMyJoinRequests = (): Promise<any> => get('/api/v1/tenants/join-requests/mine')

export const listPendingJoinRequests = (): Promise<any> => get('/api/v1/tenants/join-requests')

export const reviewJoinRequest = (id: string, action: 'approve' | 'reject'): Promise<any> =>
  post(`/api/v1/tenants/join-requests/${id}/review`, { action })

// ---- 借调（A56/A57） ----

export type BorrowTarget = 'self' | 'department'

export const createBorrowRequest = (
  kbIds: string[],
  days: number | null,
  reason?: string,
  target?: BorrowTarget,
): Promise<any> =>
  post('/api/v1/tenants/kb-borrow-requests', {
    kb_ids: kbIds,
    days,
    reason: reason || '',
    ...(target ? { target } : {}),
  })

export const listPendingBorrowRequests = (): Promise<any> => get('/api/v1/tenants/kb-borrow-requests/pending')

export const listMyBorrowRequests = (): Promise<any> => get('/api/v1/tenants/kb-borrow-requests/mine')

export const reviewBorrowRequest = (
  id: string,
  action: 'approve' | 'reject',
  target?: 'self' | 'department',
  days?: number | null,
  comment?: string,
): Promise<any> =>
  post(`/api/v1/tenants/kb-borrow-requests/${id}/review`, {
    action,
    target,
    days,
    comment: comment || '',
  })

// ---- 授权（我的/我发出的/分配/取消） ----

export const listMyGrants = (): Promise<any> => get('/api/v1/tenants/kb-grants/mine')

export const listGrantedByMe = (): Promise<any> => get('/api/v1/tenants/kb-grants/granted-by-me')

export const listDepartmentBorrowGrants = (): Promise<any> =>
  get('/api/v1/tenants/kb-grants/department-active')

export const assignDepartmentGrant = (grantId: string, userIds: string[]): Promise<any> =>
  post(`/api/v1/tenants/kb-grants/${grantId}/assign`, { user_ids: userIds })

export const revokeGrant = (grantId: string): Promise<any> => del(`/api/v1/tenants/kb-grants/${grantId}`)

// ---- 个人库分享（A58） ----

export const sharePersonalKB = (
  kbId: string,
  targetUserId: string,
  days: number | null,
): Promise<any> => post('/api/v1/tenants/kb-shares-personal', { kb_id: kbId, target_user_id: targetUserId, days })

// ---- 人员离职冻结与跨部门调岗（任务157/A83） ----

export type OffboardAssetStrategy = 'transfer' | 'archive'

export interface OffboardMemberPayload {
  asset_strategy: OffboardAssetStrategy
  target_user_id?: string
  reason?: string
}

export interface OffboardMemberResult {
  user_id: string
  username: string
  email: string
  asset_strategy: OffboardAssetStrategy
  target_user_id?: string
  target_username?: string
  revoked_at: string
  revoked_grants_count: number
  transferred_kb_ids: string[]
  archived_kb_ids: string[]
  transferred_agent_ids: string[]
  archived_agent_ids: string[]
  removed_tenant_ids: number[]
}

export interface TransferDepartmentPayload {
  target_department_id: number
  keep_old_department_grants?: boolean
  role?: 'viewer' | 'contributor' | 'admin'
  reason?: string
}

export interface TransferDepartmentResult {
  user_id: string
  username: string
  email: string
  from_department_ids: number[]
  target_department_id: number
  target_department_name: string
  role: string
  keep_old_department_grants: boolean
  revoked_grants_count: number
  moved_personal_kb_ids: string[]
  moved_custom_agent_ids: string[]
}

export const offboardCompanyMember = (
  userId: string,
  payload: OffboardMemberPayload,
): Promise<{ success: boolean; data?: OffboardMemberResult; message?: string }> =>
  post(`/api/v1/company/members/${encodeURIComponent(userId)}/offboard`, payload)

export const transferCompanyMemberDepartment = (
  userId: string,
  payload: TransferDepartmentPayload,
): Promise<{ success: boolean; data?: TransferDepartmentResult; message?: string }> =>
  post(`/api/v1/company/members/${encodeURIComponent(userId)}/transfer-department`, payload)
