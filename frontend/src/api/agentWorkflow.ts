import { fetchEventSource } from '@microsoft/fetch-event-source'
import { del, get, post, put } from '@/utils/request'
import { getApiBaseUrl } from '@/utils/api-base'
import type { ReleaseGateVerdict } from '@/api/eval'

export type WorkflowNodeType =
  | 'trigger'
  | 'llm'
  | 'kb_retrieval'
  | 'external_db'
  | 'code'
  | 'http_request'
  | 'condition'
  | 'loop'
  | 'human_approval'
  | 'sub_agent'
  | 'variable'
  | 'output'

export type WorkflowRunStatus =
  | 'pending'
  | 'running'
  | 'waiting_approval'
  | 'completed'
  | 'failed'
  | 'cancelled'

export type WorkflowNodeStatus =
  | 'pending'
  | 'running'
  | 'waiting_approval'
  | 'completed'
  | 'failed'
  | 'skipped'
  | 'cancelled'

export interface WorkflowPosition {
  x: number
  y: number
}

export interface WorkflowNode {
  id: string
  type: WorkflowNodeType
  label: string
  position: WorkflowPosition
  config?: Record<string, any>
}

export interface WorkflowEdge {
  id: string
  source: string
  target: string
  sourceHandle?: string
  targetHandle?: string
  label?: string
}

export interface WorkflowViewport {
  x: number
  y: number
  zoom: number
}

export interface WorkflowGraph {
  nodes: WorkflowNode[]
  edges: WorkflowEdge[]
  viewport?: WorkflowViewport
}

export interface WorkflowDefinition {
  id: string
  tenant_id: number
  name: string
  description: string
  graph: WorkflowGraph
  trigger_type: string
  trigger_config: Record<string, any>
  has_webhook_secret: boolean
  version: number
  is_published: boolean
  created_by: string
  created_at: string
  updated_at: string
}

export interface WorkflowNodeExecution {
  id: string
  run_id: string
  node_id: string
  node_type: WorkflowNodeType
  node_label: string
  status: WorkflowNodeStatus
  attempt: number
  input?: Record<string, any>
  output?: Record<string, any>
  error_message?: string
  approval_status?: string
  approved_by?: string
  approval_comment?: string
  started_at?: string
  completed_at?: string
  duration_ms: number
}

export interface WorkflowRun {
  id: string
  workflow_id: string
  workflow_version: number
  tenant_id: number
  trigger_type: string
  status: WorkflowRunStatus
  input?: Record<string, any>
  output?: Record<string, any>
  variables?: Record<string, any>
  error_message?: string
  started_at?: string
  completed_at?: string
  created_by: string
  created_at: string
  updated_at: string
  nodes?: WorkflowNodeExecution[]
}

export interface WorkflowValidationIssue {
  node_id?: string
  edge_id?: string
  code: string
  message: string
}

export interface WorkflowValidationResult {
  valid: boolean
  topological_order?: string[]
  errors?: WorkflowValidationIssue[]
}

export interface WorkflowTemplate {
  id: string
  name: string
  category: string
  description: string
  trigger_type: string
  graph: WorkflowGraph
}

export interface WorkflowRunEvent {
  type: string
  run_id: string
  status?: WorkflowRunStatus
  node_id?: string
  node_type?: string
  node_label?: string
  node_status?: WorkflowNodeStatus
  duration_ms?: number
  output?: Record<string, any>
  error?: string
  timestamp?: string
}

export interface WorkflowPublishResponse {
  workflow: WorkflowDefinition
  webhook_secret?: string
}

export async function listWorkflowTemplates(): Promise<WorkflowTemplate[]> {
  const res = await get<{ success: boolean; data: WorkflowTemplate[] }>('/api/v1/workflows/templates')
  return res.data || []
}

export async function validateWorkflowGraph(graph: WorkflowGraph): Promise<WorkflowValidationResult> {
  const res = await post<{ success: boolean; data: WorkflowValidationResult }>(
    '/api/v1/workflows/validate',
    { graph },
  )
  return res.data
}

export async function listWorkflows(params?: {
  page?: number
  page_size?: number
  published_only?: boolean
}): Promise<{ items: WorkflowDefinition[]; total: number }> {
  const res = await get<{ success: boolean; data: { items: WorkflowDefinition[]; total: number } }>(
    '/api/v1/workflows',
    { params },
  )
  return res.data || { items: [], total: 0 }
}

export async function getWorkflow(id: string): Promise<WorkflowDefinition> {
  const res = await get<{ success: boolean; data: WorkflowDefinition }>(
    `/api/v1/workflows/${encodeURIComponent(id)}`,
  )
  return res.data
}

export async function createWorkflow(payload: {
  name: string
  description?: string
  graph: WorkflowGraph
}): Promise<WorkflowDefinition> {
  const res = await post<{ success: boolean; data: WorkflowDefinition }>('/api/v1/workflows', payload)
  return res.data
}

export async function updateWorkflow(
  id: string,
  payload: { name: string; description?: string; graph: WorkflowGraph },
): Promise<WorkflowDefinition> {
  const res = await put<{ success: boolean; data: WorkflowDefinition }>(
    `/api/v1/workflows/${encodeURIComponent(id)}`,
    payload,
  )
  return res.data
}

export async function deleteWorkflow(id: string): Promise<void> {
  await del(`/api/v1/workflows/${encodeURIComponent(id)}`)
}

export async function publishWorkflow(
  id: string,
  published: boolean,
  rotateSecret = false,
): Promise<WorkflowPublishResponse> {
  const res = await post<{ success: boolean; data: WorkflowPublishResponse }>(
    `/api/v1/workflows/${encodeURIComponent(id)}/publish`,
    { published, rotate_secret: rotateSecret },
  )
  return res.data
}

export async function runWorkflow(
  id: string,
  inputs: Record<string, any> = {},
  sync = false,
): Promise<WorkflowRun> {
  const res = await post<{ success: boolean; data: WorkflowRun }>(
    `/api/v1/workflows/${encodeURIComponent(id)}/run`,
    { inputs, sync },
  )
  return res.data
}

export async function listWorkflowRuns(
  workflowId: string,
  params?: { page?: number; page_size?: number },
): Promise<{ items: WorkflowRun[]; total: number }> {
  const res = await get<{ success: boolean; data: { items: WorkflowRun[]; total: number } }>(
    `/api/v1/workflows/${encodeURIComponent(workflowId)}/runs`,
    { params },
  )
  return res.data || { items: [], total: 0 }
}

export async function getWorkflowRun(runId: string): Promise<WorkflowRun> {
  const res = await get<{ success: boolean; data: WorkflowRun }>(
    `/api/v1/workflow-runs/${encodeURIComponent(runId)}`,
  )
  return res.data
}

export async function cancelWorkflowRun(runId: string): Promise<void> {
  await post(`/api/v1/workflow-runs/${encodeURIComponent(runId)}/cancel`, {})
}

export async function approveWorkflowNode(
  runId: string,
  nodeId: string,
  comment = '',
  sync = false,
): Promise<WorkflowRun> {
  const res = await post<{ success: boolean; data: WorkflowRun }>(
    `/api/v1/workflow-runs/${encodeURIComponent(runId)}/nodes/${encodeURIComponent(nodeId)}/approve`,
    { comment, sync },
  )
  return res.data
}

export async function rejectWorkflowNode(
  runId: string,
  nodeId: string,
  comment = '',
  sync = false,
): Promise<WorkflowRun> {
  const res = await post<{ success: boolean; data: WorkflowRun }>(
    `/api/v1/workflow-runs/${encodeURIComponent(runId)}/nodes/${encodeURIComponent(nodeId)}/reject`,
    { comment, sync },
  )
  return res.data
}

/**
 * Subscribe to live SSE updates for a workflow run.
 * Returns a stop() disposer to close the stream cleanly.
 */
export function streamWorkflowRun(
  runId: string,
  handlers: {
    onSnapshot?: (run: WorkflowRun) => void
    onEvent?: (evt: WorkflowRunEvent) => void
    onError?: (err: unknown) => void
    onClose?: () => void
  },
): () => void {
  const controller = new AbortController()
  const baseUrl = getApiBaseUrl()
  const url = `${baseUrl}/api/v1/workflow-runs/${encodeURIComponent(runId)}/stream`

  const headers: Record<string, string> = {
    Accept: 'text/event-stream',
  }
  const token = localStorage.getItem('weknora_token')
  if (token) {
    headers.Authorization = `Bearer ${token}`
  }
  const selectedTenantId = localStorage.getItem('weknora_selected_tenant_id')
  if (selectedTenantId) {
    headers['X-Tenant-ID'] = selectedTenantId
  }

  void fetchEventSource(url, {
    method: 'GET',
    headers,
    signal: controller.signal,
    openWhenHidden: true,
    onmessage(msg) {
      if (!msg.data) return
      try {
        const parsed = JSON.parse(msg.data)
        if (msg.event === 'snapshot') {
          handlers.onSnapshot?.(parsed as WorkflowRun)
        } else {
          handlers.onEvent?.(parsed as WorkflowRunEvent)
        }
      } catch {
        // Ignore non-JSON keepalive payloads
      }
    },
    onclose() {
      handlers.onClose?.()
    },
    onerror(err) {
      handlers.onError?.(err)
      // Do not infinitely retry on auth/404/terminal disconnect
      throw err
    },
  }).catch(() => {
    // Abort or explicit error handled via callbacks
  })

  return () => controller.abort()
}

export async function previewWorkflowReleaseGate(workflowId: string): Promise<ReleaseGateVerdict> {
  const res = await get<{ success: boolean; data: ReleaseGateVerdict }>(
    `/api/v1/workflows/${encodeURIComponent(workflowId)}/release-gate`,
  )
  return res.data
}
