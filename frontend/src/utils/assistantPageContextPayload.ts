/**
 * 任务191/A102 定点返工（P1-B）：把页面上下文序列化成**真正发出去的**
 * HTTP 载荷。
 *
 * 为什么单独拆出来：`stores/assistant.ts` 依赖 pinia / auth store / 后端
 * 接口，无法在纯 node 环境里直接单测；而"哪些字段会被序列化"恰恰是最容易
 * 在重构中静默丢失的一层（上一轮 office* 字段就只留在本地 store 里，从未
 * 离开浏览器）。这里保持零依赖，可被 `tsx --test` 直接覆盖。
 *
 * 两条纪律：
 *  1. **白名单**——只映射下面这些字段，新字段必须显式加进来；
 *  2. **零原文**——办公室字段只有视图模式/分区/部门名与工位名/ID/类型，
 *     绝不携带正文、prompt、个人知识库名或文件路径。
 */

/** 与 `@/api/chat/streame` 的 `PageContextPayload` 保持结构一致（避免循环依赖，这里重复声明字段）。 */
export interface PageContextPayloadShape {
  page?: string
  section?: string
  agent_id?: string
  knowledge_base_id?: string
  knowledge_id?: string
  wiki_slug?: string
  wiki_issue_ids?: string[]
  model_id?: string
  mcp_service_id?: string
  session_id?: string
  message_id?: string
  title?: string
  view?: string
  office_view_mode?: '3d' | '2d' | 'list'
  office_campus_view?: 'overview' | 'department'
  office_dept_tenant_id?: number
  office_dept_name?: string
  office_seat_user_id?: string
  office_seat_name?: string
  office_seat_kind?: 'human' | 'ai_agent' | 'ai_automation'
}

/** `stores/assistant.ts` 里 `AssistantPageContext` 的可序列化子集。 */
export interface AssistablePageContext {
  page?: string
  section?: string
  agentId?: string
  knowledgeBaseId?: string
  knowledgeId?: string
  wikiSlug?: string
  wikiIssueIds?: string[]
  modelId?: string
  mcpServiceId?: string
  chatSessionId?: string
  messageId?: string
  officeViewMode?: '3d' | '2d' | 'list'
  officeCampusView?: 'overview' | 'department'
  officeDeptTenantId?: number
  officeDeptName?: string
  officeSeatUserId?: string
  officeSeatName?: string
  officeSeatKind?: 'human' | 'ai_agent' | 'ai_automation'
}

export function buildPageContextPayload(context: AssistablePageContext): PageContextPayloadShape {
  const message = !!context.chatSessionId && !!context.messageId
  return {
    page: context.page || undefined,
    section: (context.page && context.section) || undefined,
    agent_id: context.agentId || undefined,
    knowledge_base_id: context.knowledgeBaseId || undefined,
    knowledge_id: context.knowledgeId || undefined,
    wiki_slug: context.wikiSlug || undefined,
    wiki_issue_ids: context.wikiIssueIds?.length ? [...context.wikiIssueIds] : undefined,
    model_id: context.modelId || undefined,
    mcp_service_id: context.mcpServiceId || undefined,
    session_id: message ? context.chatSessionId : undefined,
    message_id: message ? context.messageId : undefined,
    // —— 办公室白名单（P1-B 的核心）——
    office_view_mode: context.officeViewMode || undefined,
    office_campus_view: context.officeCampusView || undefined,
    office_dept_tenant_id:
      typeof context.officeDeptTenantId === 'number' && Number.isFinite(context.officeDeptTenantId)
        ? context.officeDeptTenantId
        : undefined,
    office_dept_name: context.officeDeptName || undefined,
    office_seat_user_id: context.officeSeatUserId || undefined,
    office_seat_name: context.officeSeatName || undefined,
    office_seat_kind: context.officeSeatKind || undefined,
  }
}

/**
 * 「已忽略的页面上下文」用的键。办公室字段必须参与：换工位/换部门/换视图
 * 都应当让旧页面的"已忽略"失效。
 */
export function pageContextKey(context: AssistablePageContext | null): string {
  if (!context) return ''
  return [
    context.page, context.section, context.agentId, context.knowledgeBaseId, context.knowledgeId, context.wikiSlug,
    context.modelId, context.mcpServiceId, context.messageId,
    context.officeViewMode, context.officeCampusView, context.officeDeptTenantId,
    context.officeSeatUserId, context.officeSeatKind,
  ].map(part => (part === undefined || part === null ? '' : String(part))).join('|')
}
