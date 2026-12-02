/**
 * 任务190/A101（R1.3）：统一待办聚合 API。
 *
 * `GET /api/v1/me/todos` 一次返回当前登录人的 5 类待办：
 *   批示 / 公文审批 / Agent 确认 / 自动化授权 / 未读通知
 *
 * 纪律：
 *  - 服务端按调用者身份裁剪，前端**不得**传 user_id / tenant_id；
 *  - 响应是白名单 DTO（不含正文/提示词/个人库名），前端按 deep_link 跳转。
 */
import { get } from '@/utils/request'

/** 待办类别（与后端 MyTodoKind 同值）。 */
export type MyTodoKind =
  | 'directive'
  | 'document_review'
  | 'agent_prompt'
  | 'automation_approval'
  | 'notification'

/** 紧急度（排序主键，critical 最靠前）。 */
export type MyTodoUrgency = 'critical' | 'high' | 'normal'

/** 单条待办（白名单 DTO）。 */
export interface MyTodoItem {
  id: string
  kind: MyTodoKind | string
  urgency: MyTodoUrgency | string
  title: string
  summary?: string
  created_at?: string
  /** 站内深链（以 `/` 开头）。 */
  deep_link: string
  /** 「让助手处理」时预填的引导词（不含正文）。 */
  assistant_prompt: string
}

export interface MyTodoList {
  items: MyTodoItem[]
  counts: Record<string, number>
}

/** 取我的统一待办。失败返回空列表（首页静默降级，不顶错误条）。 */
export async function getMyTodos(): Promise<MyTodoList> {
  try {
    const response = await get('/api/v1/me/todos')
    const data = (response as any)?.data
    return {
      items: Array.isArray(data?.items) ? data.items : [],
      counts: data?.counts && typeof data.counts === 'object' ? data.counts : {},
    }
  } catch {
    return { items: [], counts: {} }
  }
}
