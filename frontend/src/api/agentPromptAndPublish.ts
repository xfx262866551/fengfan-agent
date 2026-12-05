import { get, post, put } from '@/utils/request'
import type { ReleaseGateVerdict } from '@/api/eval'

export interface AgentPromptVersion {
  id: string
  agent_id: string
  tenant_id: number
  version_number: number
  content: string
  description?: string
  created_by: string
  created_at: string
}

export interface AgentABTestConfig {
  control: number
  variant: number
  split: number
}

export interface AgentAPIReferenceDoc {
  agent_id: string
  agent_name: string
  agent_mode: string
  model: string
  base_url: string
  endpoint: string
  api_v1_endpoint: string
  authentication: string
  rate_limit: string
  supports_stream: boolean
  curl_example: string
  stream_example: string
  python_example: string
}

export async function listAgentPromptVersions(agentId: string): Promise<{
  versions: AgentPromptVersion[]
  activeVersion: number | null
}> {
  const res = await get<{
    success: boolean
    data?: AgentPromptVersion[]
    active_version?: number | null
  }>(`/api/v1/agents/${encodeURIComponent(agentId)}/prompt-versions`)
  return {
    versions: Array.isArray(res.data) ? res.data : [],
    activeVersion: typeof res.active_version === 'number' ? res.active_version : null,
  }
}

export async function createAgentPromptVersion(
  agentId: string,
  payload: { content: string; description?: string },
): Promise<AgentPromptVersion> {
  const res = await post<{ success: boolean; data: AgentPromptVersion }>(
    `/api/v1/agents/${encodeURIComponent(agentId)}/prompt-versions`,
    payload,
  )
  return res.data
}

export async function setActiveAgentPromptVersion(agentId: string, version: number): Promise<void> {
  await put(`/api/v1/agents/${encodeURIComponent(agentId)}/active-prompt-version`, { version })
}

export async function getAgentABTest(agentId: string): Promise<AgentABTestConfig | null> {
  const res = await get<{ success: boolean; data?: AgentABTestConfig | null }>(
    `/api/v1/agents/${encodeURIComponent(agentId)}/ab-test`,
  )
  return res.data ?? null
}

export async function setAgentABTest(
  agentId: string,
  config: AgentABTestConfig | null,
  promoteVersion?: number,
): Promise<{ config: AgentABTestConfig | null; activeVersion?: number }> {
  const payload = config ? config : promoteVersion && promoteVersion > 0 ? { promote_version: promoteVersion } : {}
  const res = await put<{ success: boolean; data?: AgentABTestConfig | null; active_version?: number }>(
    `/api/v1/agents/${encodeURIComponent(agentId)}/ab-test`,
    payload,
  )
  return {
    config: res.data ?? null,
    activeVersion: typeof res.active_version === 'number' ? res.active_version : undefined,
  }
}

export async function getAgentAPIReference(agentId: string): Promise<AgentAPIReferenceDoc> {
  const res = await get<{ success: boolean; data: AgentAPIReferenceDoc }>(
    `/api/v1/agents/${encodeURIComponent(agentId)}/api-reference`,
  )
  return res.data
}

export async function previewAgentPromptReleaseGate(
  agentId: string,
  version: number,
): Promise<ReleaseGateVerdict> {
  const res = await get<{ success: boolean; data: ReleaseGateVerdict }>(
    `/api/v1/agents/${encodeURIComponent(agentId)}/release-gate`,
    { params: { version } },
  )
  return res.data
}

export function validateABTestDraft(
  draft: AgentABTestConfig | null,
  availableVersions: number[],
): string | null {
  if (!draft) return null
  if (!availableVersions.includes(draft.control)) return '请选择有效的对照组版本'
  if (!availableVersions.includes(draft.variant)) return '请选择有效的实验组版本'
  if (Number.isNaN(draft.split) || draft.split < 0 || draft.split > 1) {
    return '分流比例必须在 0% 到 100% 之间'
  }
  return null
}
