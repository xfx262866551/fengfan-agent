import type { CustomAgentConfig } from '@/api/agent'
import type { ModelConfig } from '@/api/model'
import { allowedToolsInclude } from './legacy-tool-names'
import { selectInitialModelId } from './modelDefaults'

export type AgentNotReadyReasonKey = 'summary_model' | 'rerank_model' | 'allowed_tools'

/**
 * Readiness inputs beyond the IDs on the model list: the workspace-default
 * projection (`default_for` / `is_default`) decides the fallback chain.
 */
type ReadinessModel = Pick<ModelConfig, 'id' | 'type'> &
  Partial<Pick<ModelConfig, 'status' | 'is_default' | 'default_for'>>

interface AgentReadinessOptions {
  isAgentMode: boolean
  isSharedAgent: boolean
  /**
   * Built-in agents ship without a model_id and are not configured per
   * workspace (任务83/A64⑦). When the ID is empty the backend resolves the
   * workspace default (default_for → is_default → first active), so an empty
   * ID is not an incomplete configuration for them. A configured-but-missing
   * ID is still a real error, and custom agents keep the strict rule.
   */
  isBuiltinAgent?: boolean
}

/**
 * An agent is chat-ready only when it explicitly references a usable chat
 * model. Merely having some built-in/default model in the tenant must not hide
 * incomplete agent configuration.
 *
 * For shared agents the model belongs to the source tenant, so the caller can
 * require a non-empty ID but must leave existence validation to the backend.
 */
export function agentHasConfiguredChatModel(
  config: Pick<CustomAgentConfig, 'model_id'> | undefined,
  models: Pick<ModelConfig, 'id' | 'type'>[],
  sourceModelIsRemote = false,
): boolean {
  const modelID = config?.model_id?.trim()
  if (!modelID) return false
  if (sourceModelIsRemote) return true
  return models.some(model => model.type === 'KnowledgeQA' && model.id === modelID)
}

/**
 * Keep this aligned with backend agentRequiresRerankModel.
 *
 * Rerank is needed only when search_knowledge can actually run. Explicitly
 * disabling the knowledge-base scope makes KB tools ineffective, even if an
 * older agent configuration still contains the tool in allowed_tools.
 *
 * Stored configs may still carry the retired `knowledge_search` name (and
 * `grep_chunks`, which was folded into search_knowledge); those count too.
 */
export function agentRequiresRerankModel(
  config: Pick<CustomAgentConfig, 'kb_selection_mode' | 'allowed_tools'> | undefined,
): boolean {
  if (!config || config.kb_selection_mode === 'none') return false

  // An unset list selects the backend's DefaultAllowedTools, which include
  // search_knowledge. An empty list registers no built-in tool.
  if (config.allowed_tools == null) return true

  return allowedToolsInclude(config.allowed_tools, 'search_knowledge')
}

export function getAgentNotReadyReasonKeys(
  config: Pick<
    CustomAgentConfig,
    'model_id' | 'rerank_model_id' | 'kb_selection_mode' | 'allowed_tools' | 'agent_mode'
  > | undefined,
  models: ReadinessModel[],
  options: AgentReadinessOptions,
): AgentNotReadyReasonKey[] {
  const reasons: AgentNotReadyReasonKey[] = []
  const builtinFallback = options.isBuiltinAgent === true && !options.isSharedAgent

  if (!agentHasConfiguredChatModel(config, models, options.isSharedAgent)) {
    // Only an EMPTY id falls back: a configured id that no longer exists is a
    // real dangling reference, and the backend rejects it rather than
    // silently running on another model.
    const hasFallback = builtinFallback
      && !config?.model_id?.trim()
      && !!selectInitialModelId(models, 'KnowledgeQA')
    if (!hasFallback) {
      reasons.push('summary_model')
    }
  }

  if (options.isAgentMode && agentRequiresRerankModel(config)) {
    const rerankModelID = config?.rerank_model_id?.trim()
    const rerankExists = !!rerankModelID && (
      options.isSharedAgent
      || models.some(model => model.type === 'Rerank' && model.id === rerankModelID)
    )
    // A built-in agent with no rerank_model_id never blocks: the run uses the
    // workspace default when present and searches without reranking when the
    // workspace has none (see agentRequiresRerankModel on the backend).
    // An explicitly configured but missing rerank model stays an error.
    const builtinHandlesMissingID = options.isBuiltinAgent === true
      && !options.isSharedAgent
      && !rerankModelID
    if (!rerankExists && !builtinHandlesMissingID) {
      reasons.push('rerank_model')
    }
  }

  return reasons
}

/** Shared agents are owned by another tenant; receivers cannot edit their config. */
export function canLocallyConfigureAgent(sourceTenantId?: string): boolean {
  return !sourceTenantId
}

/** Map missing-config reasons to the agent editor section that fixes them. */
export function resolveAgentNotReadySection(reasons: AgentNotReadyReasonKey[]): string {
  if (reasons.includes('summary_model') || reasons.includes('rerank_model')) {
    return 'model'
  }
  if (reasons.includes('allowed_tools')) {
    return 'tools'
  }
  return 'model'
}

/** First missing item — used to highlight the corresponding editor field after navigation. */
export function resolveAgentNotReadyHighlight(
  reasons: AgentNotReadyReasonKey[],
): AgentNotReadyReasonKey | undefined {
  return reasons[0]
}
