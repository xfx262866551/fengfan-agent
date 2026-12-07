import { post } from '@/utils/request'

/** 任务124/A21,A24,A25：数据中台 API（一键装载演练库 + 在线问数试运行）。 */

export type DataCenterApiResponse<T> = {
  success?: boolean
  data: T
  error?: string
  message?: string
}

export type SeedDemoResult = {
  datasource: {
    id: string
    name: string
    enabled: boolean
    last_test_ok?: boolean | null
  }
  enabled_tables: number
  dict_fields: number
  sensitive_columns: number
}

export type PlaygroundResult = {
  data_source_name: string
  tables: string[]
  sql_digest: string
  columns: string[]
  rows: string[][]
  row_count: number
  truncated: boolean
  summary: string
}

function base(tenantId: number | string) {
  return `/api/v1/tenants/${tenantId}/external-data-sources`
}

/** 一键装载演练数据中台（幂等；仅公司管理员）。 */
export function seedDemoOADataCenter(tenantId: number | string) {
  return post<DataCenterApiResponse<SeedDemoResult>>(`${base(tenantId)}/seed-demo`, {})
}

/** 一键装载 ERP 产供销与财务演练数据中台（金蝶/用友口径，幂等；仅公司管理员）。 */
export function seedDemoERPDataCenter(tenantId: number | string) {
  return post<DataCenterApiResponse<SeedDemoResult>>(`${base(tenantId)}/seed-erp-demo`, {})
}

/** 在线问数试运行：端到端 NL2SQL + 静态安全校验 + 只读执行。 */
export function runPlayground(
  tenantId: number | string,
  input: { question: string; data_source_id?: string; data_source_name?: string },
) {
  return post<DataCenterApiResponse<PlaygroundResult>>(`${base(tenantId)}/playground`, input)
}
