import { get, post, put, del } from '@/utils/request'

// ---------------------------------------------------------------------------
// 任务154/A80：三级提示词模板库与首页场景卡。
//
// 权限边界全在后端（service.PromptTemplateService）：
//   company    → 仅公司管理员可写，全公司可读
//   department → 仅该部门管理员可写，本部门可读
//   personal   → 本人可写，仅自己可读
// 前端只按返回结果渲染，不做权限判断；越权时后端返回 403，前端提示即可。
//
// 注意 variables 是**已解析的字符串数组**（后端 DTO 解过 TEXT 列里的 JSON），
// 前端不需要再 JSON.parse。
// ---------------------------------------------------------------------------

export type PromptTemplateScope = 'company' | 'department' | 'personal'

export interface PromptTemplate {
  id: string
  tenant_id: number
  scope: PromptTemplateScope
  department_tenant_id?: number
  owner_user_id?: string
  title: string
  group_name?: string
  body: string
  variables: string[]
  sort_order: number
  enabled: boolean
  editable?: boolean
  current_version?: number
  created_by_user_id: string
  created_at: string
  updated_at: string
}

export interface PromptTemplateManagePermissions {
  can_manage_company: boolean
  can_manage_department: boolean
  can_manage_personal: boolean
  department_tenant_id?: number
  is_company_root: boolean
}

export interface PromptTemplateInput {
  scope: PromptTemplateScope
  department_tenant_id?: number
  title: string
  group_name?: string
  body: string
  sort_order?: number
  enabled?: boolean
}

export interface UpdatePromptTemplatePayload extends Partial<PromptTemplateInput> {
  expected_version?: number
}

export interface PromptTemplateVersion {
  id: string
  template_id: string
  version: number
  title: string
  group_name: string
  body: string
  variables: string[]
  sort_order: number
  enabled: boolean
  actor_user_id: string
  actor_name: string
  created_at: string
  operation: 'baseline' | 'create' | 'update' | 'rollback'
  restored_from_version?: number | null
}

export interface PromptTemplateVersionListResponse {
  success: boolean
  data: {
    template_id: string
    current_version: number
    can_rollback: boolean
    has_more: boolean
    next_before_version: number | null
    versions: PromptTemplateVersion[]
  }
}

export interface ScenarioCard {
  id: string
  tenant_id: number
  prompt: string
  emoji: string
  title: string
  description: string
  sort_order: number
  enabled: boolean
}

export interface ScenarioCardInput {
  /** 省略或等于根租户 → 公司卡（仅公司管理员）；部门租户 id → 部门卡（仅该部门管理员）。 */
  tenant_id?: number
  prompt: string
  emoji?: string
  title: string
  description?: string
  sort_order?: number
  enabled?: boolean
}

/** 卡片来源：department/company 表示后端已配，default 表示应回退前端默认 4 卡。 */
export type ScenarioCardSource = 'department' | 'company' | 'default'

export interface ScenarioCardsResult {
  success: boolean
  data: ScenarioCard[] | null
  source: ScenarioCardSource
}

// listPromptTemplates 返回当前身份可见的三级模板（公司 + 本部门 + 个人）。
export function listPromptTemplates(tenantId: number | string) {
  return get<{ success: boolean; data: PromptTemplate[] }>(
    `/api/v1/tenants/${tenantId}/prompt-templates`,
  )
}

// listPromptTemplatesForManage 返回管理页面可见的模板（含可管范围的停用项）与权威操作权限。
export function listPromptTemplatesForManage(tenantId: number | string) {
  return get<{
    success: boolean
    data: PromptTemplate[]
    permissions?: PromptTemplateManagePermissions
  }>(`/api/v1/tenants/${tenantId}/prompt-templates/manage`)
}

export function createPromptTemplate(tenantId: number | string, input: PromptTemplateInput) {
  return post<{ success: boolean; data: PromptTemplate }>(
    `/api/v1/tenants/${tenantId}/prompt-templates`,
    input,
  )
}

export function updatePromptTemplate(
  tenantId: number | string,
  id: string,
  input: UpdatePromptTemplatePayload,
) {
  return put<{ success: boolean; data: PromptTemplate }>(
    `/api/v1/tenants/${tenantId}/prompt-templates/${id}`,
    input,
  )
}

export function listPromptTemplateVersions(
  tenantId: number | string,
  templateId: string,
  params?: { before_version?: number; limit?: number },
) {
  return get<PromptTemplateVersionListResponse>(
    `/api/v1/tenants/${tenantId}/prompt-templates/${templateId}/versions`,
    { params },
  )
}

export function rollbackPromptTemplateVersion(
  tenantId: number | string,
  templateId: string,
  version: number,
  expectedVersion: number,
) {
  return post<{ success: boolean; data: PromptTemplate }>(
    `/api/v1/tenants/${tenantId}/prompt-templates/${templateId}/versions/${version}/rollback`,
    { expected_version: expectedVersion },
  )
}

export function deletePromptTemplate(tenantId: number | string, id: string) {
  return del<{ success: boolean }>(`/api/v1/tenants/${tenantId}/prompt-templates/${id}`)
}

// listScenarioCards 取首页生效卡片。source === 'default' 时必须回退默认 4 卡。
export function listScenarioCards(tenantId: number | string) {
  return get<ScenarioCardsResult>(`/api/v1/tenants/${tenantId}/scenario-cards`)
}

// listScenarioCardsForAdmin 取管理用卡片列表（含停用）。
export function listScenarioCardsForAdmin(tenantId: number | string, targetTenantId?: number) {
  return get<{ success: boolean; data: ScenarioCard[]; is_company_root?: boolean }>(
    `/api/v1/tenants/${tenantId}/scenario-cards/manage`,
    targetTenantId ? { params: { tenant_id: targetTenantId } } : undefined,
  )
}

export function createScenarioCard(tenantId: number | string, input: ScenarioCardInput) {
  return post<{ success: boolean; data: ScenarioCard }>(
    `/api/v1/tenants/${tenantId}/scenario-cards`,
    input,
  )
}

export function updateScenarioCard(
  tenantId: number | string,
  id: string,
  input: Partial<ScenarioCardInput>,
) {
  return put<{ success: boolean; data: ScenarioCard }>(
    `/api/v1/tenants/${tenantId}/scenario-cards/${id}`,
    input,
  )
}

export function deleteScenarioCard(tenantId: number | string, id: string) {
  return del<{ success: boolean }>(`/api/v1/tenants/${tenantId}/scenario-cards/${id}`)
}
