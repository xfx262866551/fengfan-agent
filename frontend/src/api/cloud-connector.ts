import { del, get, post, put } from '@/utils/request'

export type CloudConnectorProvider =
  | 'feishu_docs'
  | 'dingtalk_docs'
  | 'wecom_drive'
  | 'confluence'

export interface CloudConnectorCredentials {
  app_id?: string
  app_secret?: string
  api_token?: string
  username?: string
}

export interface CloudKnowledgeConnector {
  id: string
  tenant_id?: number
  knowledge_base_id: string
  provider: CloudConnectorProvider
  name: string
  base_url?: string
  space_or_folder_id?: string
  has_credentials?: boolean
  sync_interval_mins: number
  enabled: boolean
  sync_cursor?: string
  last_sync_status?: string
  last_sync_error?: string
  last_synced_docs?: number
  last_synced_at?: string | null
  created_by?: string
  created_at?: string
  updated_at?: string
}

export interface CreateCloudConnectorPayload {
  knowledge_base_id: string
  provider: CloudConnectorProvider
  name: string
  base_url?: string
  space_or_folder_id?: string
  sync_interval_mins?: number
  enabled?: boolean
  credentials?: CloudConnectorCredentials
}

export type UpdateCloudConnectorPayload = CreateCloudConnectorPayload

export interface SyncCloudConnectorResult extends Partial<CloudKnowledgeConnector> {
  connector_id?: string
  synced_docs?: number
  status?: string
  next_cursor?: string
}

export function extractSyncedDocCount(
  result?: Partial<SyncCloudConnectorResult> | null,
): number {
  if (!result || typeof result !== 'object') return 0
  if (typeof result.last_synced_docs === 'number' && Number.isFinite(result.last_synced_docs)) {
    return result.last_synced_docs
  }
  if (typeof result.synced_docs === 'number' && Number.isFinite(result.synced_docs)) {
    return result.synced_docs
  }
  return 0
}

export function normalizeConnectorSyncStatus(
  status?: string | null,
): 'running' | 'succeeded' | 'failed' | 'idle' {
  switch ((status || '').trim().toLowerCase()) {
    case 'running':
      return 'running'
    case 'succeeded':
    case 'success':
    case 'completed':
      return 'succeeded'
    case 'failed':
      return 'failed'
    default:
      return 'idle'
  }
}

export type DocumentACLMode = 'inherit' | 'restricted'

export interface KBDocumentACLRule {
  id?: string
  tenant_id?: number
  knowledge_base_id?: string
  knowledge_id: string
  acl_mode: DocumentACLMode
  allowed_user_ids: string[]
  allowed_dept_ids: number[]
  allowed_external_ids: string[]
  allowed_roles: string[]
  source_provider?: string
  external_doc_id?: string
  created_at?: string
  updated_at?: string
}

export interface UpsertDocumentACLPayload {
  acl_mode: DocumentACLMode
  allowed_user_ids: string[]
  allowed_dept_ids: number[]
  allowed_external_ids: string[]
  allowed_roles: string[]
}

/**
 * Defensively unwrap both `{ success, data }` envelopes and already-unwrapped payloads.
 */
export function unwrapCloudResponse<T>(resp: any, fallback: T): T {
  if (resp == null) return fallback
  if (typeof resp === 'object' && 'data' in resp && resp.data !== undefined) {
    return (resp.data ?? fallback) as T
  }
  return resp as T
}

/**
 * Strip blank credential fields and return `undefined` when all fields are empty,
 * ensuring `PUT /api/v1/cloud-connectors/:id` omits empty credentials and preserves stored secrets.
 */
export function sanitizeConnectorCredentials(
  creds?: CloudConnectorCredentials | null,
): CloudConnectorCredentials | undefined {
  if (!creds) return undefined
  const out: CloudConnectorCredentials = {}
  const appId = creds.app_id?.trim()
  const appSecret = creds.app_secret?.trim()
  const apiToken = creds.api_token?.trim()
  const username = creds.username?.trim()
  if (appId) out.app_id = appId
  if (appSecret) out.app_secret = appSecret
  if (apiToken) out.api_token = apiToken
  if (username) out.username = username
  return Object.keys(out).length > 0 ? out : undefined
}

const enc = encodeURIComponent

export function listCloudConnectors(kbId: string) {
  return get<{ success: boolean; data: CloudKnowledgeConnector[] }>(
    `/api/v1/cloud-connectors?knowledge_base_id=${enc(kbId)}`,
  )
}

export function createCloudConnector(payload: CreateCloudConnectorPayload) {
  const credentials = sanitizeConnectorCredentials(payload.credentials)
  const body: CreateCloudConnectorPayload = {
    ...payload,
    ...(credentials ? { credentials } : {}),
  }
  if (!credentials) delete body.credentials
  return post<{ success: boolean; data: CloudKnowledgeConnector }>(
    '/api/v1/cloud-connectors',
    body,
  )
}

export function updateCloudConnector(id: string, payload: UpdateCloudConnectorPayload) {
  const credentials = sanitizeConnectorCredentials(payload.credentials)
  const body: UpdateCloudConnectorPayload = {
    ...payload,
    ...(credentials ? { credentials } : {}),
  }
  if (!credentials) delete body.credentials
  return put<{ success: boolean; data: CloudKnowledgeConnector }>(
    `/api/v1/cloud-connectors/${enc(id)}`,
    body,
  )
}

export function deleteCloudConnector(id: string) {
  return del<{ success: boolean }>(`/api/v1/cloud-connectors/${enc(id)}`)
}

export function syncCloudConnector(id: string) {
  return post<{ success: boolean; data: SyncCloudConnectorResult }>(
    `/api/v1/cloud-connectors/${enc(id)}/sync`,
    {},
  )
}

export function listKBDocumentsACL(kbId: string) {
  return get<{ success: boolean; data: KBDocumentACLRule[] }>(
    `/api/v1/knowledge-bases/${enc(kbId)}/documents-acl`,
  )
}

export function getDocumentACL(kbId: string, docId: string) {
  return get<{ success: boolean; data: KBDocumentACLRule }>(
    `/api/v1/knowledge-bases/${enc(kbId)}/documents/${enc(docId)}/acl`,
  )
}

export function upsertDocumentACL(
  kbId: string,
  docId: string,
  payload: UpsertDocumentACLPayload,
) {
  return put<{ success: boolean; data: KBDocumentACLRule }>(
    `/api/v1/knowledge-bases/${enc(kbId)}/documents/${enc(docId)}/acl`,
    payload,
  )
}
