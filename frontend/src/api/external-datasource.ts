import { get, post, put, del } from '@/utils/request'

// 外部数据源管理（阶段3 任务34/35）。
// 形状对齐 internal/types/external_datasource.go 与 external_schema.go。
// 注意：密码只写不读——服务端从不返回明文，只用 password_set 表示是否已配置。

export type ExternalDBDriver = 'mysql' | 'postgres' | 'sqlserver'

export interface ExternalDataSource {
  id: string
  name: string
  driver: ExternalDBDriver
  host: string
  port: number
  database_name: string
  username: string
  tls_mode: string
  schema_scanned_at?: string
  enabled: boolean
  last_test_at?: string
  last_test_ok?: boolean
  last_test_error: string
  created_at: string
  updated_at: string
  /** 已配置密码（值本身永不返回） */
  password_set: boolean
}

export interface ExternalDataSourceInput {
  name: string
  driver: ExternalDBDriver
  host: string
  port: number
  database_name: string
  username: string
  /** 留空表示更新时不修改密码 */
  password?: string
  tls_mode?: string
}

export interface ExternalDBTestResult {
  success: boolean
  read_only: boolean
  evidence: string[]
  reason: string
}

export interface ExternalDBTable {
  id: string
  table_name: string
  schema_name: string
  table_comment: string
  enabled: boolean
  row_estimate: number
}

export interface ExternalDBColumn {
  id: string
  table_name: string
  column_name: string
  data_type: string
  column_comment: string
  business_name: string
  sensitive: boolean
}

const enc = encodeURIComponent

// 租户作用域：后端路由挂在 /tenants/:id/external-data-sources 下。
function base(tenantId: number | string) {
  return `/api/v1/tenants/${enc(String(tenantId))}/external-data-sources`
}

export interface ExternalDataSourceRequestConfig {
  headers?: Record<string, string>
}

export function listExternalDataSources(tenantId: number | string, config?: ExternalDataSourceRequestConfig) {
  return get<{ success: boolean; data: ExternalDataSource[]; demo_seed_enabled?: boolean }>(base(tenantId), config)
}

export function getExternalDataSource(tenantId: number | string, id: string, config?: ExternalDataSourceRequestConfig) {
  return get<{ success: boolean; data: ExternalDataSource }>(`${base(tenantId)}/${enc(id)}`, config)
}

export function createExternalDataSource(
  tenantId: number | string,
  input: ExternalDataSourceInput,
  config?: ExternalDataSourceRequestConfig,
) {
  return post<{ success: boolean; data: ExternalDataSource }>(base(tenantId), input, config)
}

export function updateExternalDataSource(
  tenantId: number | string,
  id: string,
  input: ExternalDataSourceInput,
  config?: ExternalDataSourceRequestConfig,
) {
  return put<{ success: boolean; data: ExternalDataSource }>(`${base(tenantId)}/${enc(id)}`, input, config)
}

export function deleteExternalDataSource(
  tenantId: number | string,
  id: string,
  config?: ExternalDataSourceRequestConfig,
) {
  return del<{ success: boolean }>(`${base(tenantId)}/${enc(id)}`, undefined, config)
}

/** 建连 + 只读校验。read_only=false 时不得启用该数据源。 */
export function testExternalDataSource(
  tenantId: number | string,
  id: string,
  config?: ExternalDataSourceRequestConfig,
) {
  return post<ExternalDBTestResult>(`${base(tenantId)}/${enc(id)}/test`, {}, config)
}

export function enableExternalDataSource(
  tenantId: number | string,
  id: string,
  config?: ExternalDataSourceRequestConfig,
) {
  return post<{ success: boolean }>(`${base(tenantId)}/${enc(id)}/enable`, {}, config)
}

export function disableExternalDataSource(
  tenantId: number | string,
  id: string,
  config?: ExternalDataSourceRequestConfig,
) {
  return post<{ success: boolean }>(`${base(tenantId)}/${enc(id)}/disable`, {}, config)
}

/** 探测表/列结构；已配好的白名单与敏感标记不会被覆盖。 */
export function scanExternalDBSchema(
  tenantId: number | string,
  id: string,
  config?: ExternalDataSourceRequestConfig,
) {
  return post<{ success: boolean; tables: number; columns: number }>(
    `${base(tenantId)}/${enc(id)}/scan`,
    {},
    config,
  )
}

// 表白名单 ---------------------------------------------------------------

export function listExternalDBTables(
  tenantId: number | string,
  id: string,
  config?: ExternalDataSourceRequestConfig,
) {
  return get<{ success: boolean; data: ExternalDBTable[] }>(`${base(tenantId)}/${enc(id)}/tables`, config)
}

export function listExternalDBColumns(
  tenantId: number | string,
  id: string,
  config?: ExternalDataSourceRequestConfig,
) {
  return get<{ success: boolean; data: ExternalDBColumn[] }>(`${base(tenantId)}/${enc(id)}/columns`, config)
}

export function setExternalDBTableEnabled(
  tenantId: number | string,
  id: string,
  tableName: string,
  enabled: boolean,
  config?: ExternalDataSourceRequestConfig,
) {
  return put<{ success: boolean }>(`${base(tenantId)}/${enc(id)}/tables/${enc(tableName)}`, { enabled }, config)
}

export function updateExternalDBColumnMeta(
  tenantId: number | string,
  id: string,
  tableName: string,
  columnName: string,
  meta: { business_name: string; sensitive: boolean },
  config?: ExternalDataSourceRequestConfig,
) {
  return put<{ success: boolean }>(
    `${base(tenantId)}/${enc(id)}/tables/${enc(tableName)}/columns/${enc(columnName)}`,
    meta,
    config,
  )
}
