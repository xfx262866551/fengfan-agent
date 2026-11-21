import { get, post, put } from '@/utils/request'

// 文档工作流（阶段2）：起草 → 人审 → 下发。
// 形状对齐 internal/types/document_workflow.go。
// 「未审不得下发」由后端强制：export 在未审批时返回 409。

export type DocumentType = 'general' | 'gongwen' | 'weekly' | 'report' | 'contract'
export type DocumentWorkflowStatus = 'draft' | 'in_review' | 'approved' | 'rejected' | 'published'
export type DocumentVersionStatus = 'draft' | 'in_review' | 'approved' | 'rejected'

export interface DocumentWorkflow {
  id: string
  tenant_id: number
  owner_user_id: string
  title: string
  doc_type: DocumentType
  requirements: string
  model_id: string
  status: DocumentWorkflowStatus
  current_version: number
  created_at: string
  updated_at: string
}

export interface DocumentWorkflowVersion {
  id: string
  workflow_id: string
  tenant_id: number
  version: number
  content: string
  note: string
  status: DocumentVersionStatus
  author_user_id: string
  reviewer_user_id: string
  review_comment: string
  reviewed_at: string | null
  created_at: string
}

export interface DocumentWorkflowDetail {
  workflow: DocumentWorkflow
  versions: DocumentWorkflowVersion[]
}

export interface DocumentWorkflowInput {
  title: string
  doc_type: DocumentType
  requirements: string
  model_id?: string
  content?: string
  note?: string
}

const enc = encodeURIComponent

function base(tenantId: number | string) {
  return `/api/v1/tenants/${enc(String(tenantId))}/document-workflows`
}

export function listDocumentWorkflows(tenantId: number | string, limit = 100) {
  return get<{ success: boolean; data: DocumentWorkflow[] }>(`${base(tenantId)}?limit=${limit}`)
}

/**
 * 任务127 返工：审批部门视角列表。
 *
 * - `tenantId > 0`：按指定租户（部门）视角列举；后端在 reviewScopes 外
 *   直接 403（ErrDocForbidden），所以跨部门偷看不可能。
 * - `tenantId === 0`：携带 `scope=all`，总公司管理员聚合总公司 + 全部
 *   下属部门（非管理员退化为只看自己租户）。
 */
export function listDocumentWorkflowsForScope(
  tenantId: number | string,
  limit = 100,
): Promise<{ success: boolean; data: DocumentWorkflow[] }> {
  const id = Number(tenantId) || 0
  if (id <= 0) {
    // 路径里的 :id 是路由参数位，用 0 占位并明确要求聚合视角。
    return get<{ success: boolean; data: DocumentWorkflow[] }>(
      `${base(0)}?scope=all&limit=${limit}`,
    )
  }
  return get<{ success: boolean; data: DocumentWorkflow[] }>(
    `${base(id)}?limit=${limit}`,
  )
}

export function getDocumentWorkflow(tenantId: number | string, id: string) {
  return get<{ success: boolean; data: DocumentWorkflowDetail }>(`${base(tenantId)}/${enc(id)}`)
}

export function createDocumentWorkflow(tenantId: number | string, input: DocumentWorkflowInput) {
  return post<{ success: boolean; data: DocumentWorkflowDetail }>(base(tenantId), input)
}

/** 保存一版手写草稿（新版本）。审核中会被后端拒绝。 */
export function saveDocumentDraft(
  tenantId: number | string,
  id: string,
  input: Partial<DocumentWorkflowInput>,
) {
  return put<{ success: boolean; data: DocumentWorkflowDetail }>(
    `${base(tenantId)}/${enc(id)}/draft`,
    input,
  )
}

/** 用模型生成一版草稿（新版本）。 */
export function generateDocumentDraft(
  tenantId: number | string,
  id: string,
  input: { model_id?: string; note?: string } = {},
) {
  return post<{ success: boolean; data: DocumentWorkflowDetail }>(
    `${base(tenantId)}/${enc(id)}/generate`,
    input,
  )
}

export function submitDocumentWorkflow(tenantId: number | string, id: string) {
  return post<{ success: boolean; data: DocumentWorkflowDetail }>(
    `${base(tenantId)}/${enc(id)}/submit`,
    {},
  )
}

export function reviewDocumentWorkflow(
  tenantId: number | string,
  id: string,
  approve: boolean,
  comment: string,
) {
  const action = approve ? 'approve' : 'reject'
  return post<{ success: boolean; data: DocumentWorkflowDetail }>(
    `${base(tenantId)}/${enc(id)}/${action}`,
    { comment },
  )
}

export function publishDocumentWorkflow(tenantId: number | string, id: string) {
  return post<{ success: boolean; data: DocumentWorkflowDetail }>(
    `${base(tenantId)}/${enc(id)}/publish`,
    {},
  )
}

/** 取已审批正文；未审批时后端返回 409。 */
export function exportDocumentWorkflow(tenantId: number | string, id: string) {
  return get<{ success: boolean; data: DocumentWorkflowVersion }>(
    `${base(tenantId)}/${enc(id)}/export`,
  )
}
