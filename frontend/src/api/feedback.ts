import { get, post } from '@/utils/request'

// 任务156/A82：知识质量点踩闭环。
//
// 提交点踩对全体成员开放；待处理队列与转 FAQ 只对公司管理员开放
// （后端 AdminOrSystemAdmin + service 二次判定），前端不做权限判断。

export type FeedbackReason =
  | 'outdated'
  | 'missing_citation'
  | 'wrong_scope'
  | 'irrelevant'
  | 'other'

/** 五种结构化原因，顺序即 UI 展示顺序（与后端白名单一致）。 */
export const FEEDBACK_REASONS: FeedbackReason[] = [
  'outdated',
  'missing_citation',
  'wrong_scope',
  'irrelevant',
  'other',
]

export interface SubmitFeedbackPayload {
  question: string
  rating: 'up' | 'down'
  session_id?: string
  message_id?: string
  comment?: string
  /** 仅点踩有意义；空串/缺省 = 未分类。 */
  reason?: FeedbackReason | ''
}

export interface SubmitFeedbackResult {
  success: boolean
  id: string
  reason?: string
}

/** 提交一条答案反馈；点踩的问题会成为黄金集候选。 */
export function submitFeedback(
  tenantId: number | string,
  payload: SubmitFeedbackPayload,
) {
  return post<SubmitFeedbackResult>(`/api/v1/tenants/${tenantId}/feedback`, payload)
}

export interface PendingFeedbackRow {
  id: string
  tenant_id: number
  user_id: string
  session_id: string
  message_id: string
  question: string
  rating: string
  comment: string
  reason: string
  used_in_golden: boolean
  created_at: string
}

export interface PendingFeedbackQueue {
  items: PendingFeedbackRow[]
  total: number
  limit: number
  offset: number
  /** 原因桶；空串键 = 未分类。筛选时仍返回全部桶。 */
  reason_counts: Record<string, number>
}

/** 待处理点踩队列（按原因筛选、分页、倒序）。 */
export function listPendingFeedback(
  tenantId: number | string,
  params: { reason?: string; limit?: number; offset?: number } = {},
) {
  return get<{ success: boolean; data: PendingFeedbackQueue }>(
    `/api/v1/tenants/${tenantId}/feedback/pending`,
    { params },
  )
}

export interface PromoteFAQPayload {
  kb_id: string
  question: string
  answer: string
}

export interface PromoteFAQResult {
  success: boolean
  data: {
    feedback_id: string
    knowledge_base_id: string
    faq_entry_id: number
    question: string
  }
}

/** 把一条点踩写成目标库的 FAQ 条目；目标库无写权限时后端返回 403。 */
export function promoteFeedbackToFAQ(
  tenantId: number | string,
  feedbackId: string,
  payload: PromoteFAQPayload,
) {
  return post<PromoteFAQResult>(
    `/api/v1/tenants/${tenantId}/feedback/${feedbackId}/promote-faq`,
    payload,
  )
}

export interface ZeroHitDocRow {
  knowledge_id: string
  title: string
  file_name: string
  tenant_id: number
  knowledge_base_id: string
  hit_count: number
  last_hit_at: string | null
  created_at: string
  expires_at: string | null
}

export interface ZeroHitDocList {
  items: ZeroHitDocRow[]
  days: number
  max_hits: number
  total: number
  scope_tenant_count: number
}

/** 零命中/低命中文档巡检。只读：后端没有任何删除路径。 */
export function listZeroHitDocs(
  tenantId: number | string,
  params: { days?: number; max_hits?: number; limit?: number } = {},
) {
  return get<{ success: boolean; data: ZeroHitDocList }>(
    `/api/v1/tenants/${tenantId}/analytics/zero-hit-docs`,
    { params },
  )
}
