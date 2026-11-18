import assert from 'node:assert/strict'
import test from 'node:test'
import {
  agentHasConfiguredChatModel,
  agentRequiresRerankModel,
  canLocallyConfigureAgent,
  getAgentNotReadyReasonKeys,
  resolveAgentNotReadySection,
  resolveAgentNotReadyHighlight,
} from './agent-readiness.ts'

test('does not treat an unrelated built-in chat model as agent configuration', () => {
  assert.equal(agentHasConfiguredChatModel(
    {},
    [{ id: 'builtin-chat', type: 'KnowledgeQA' }],
  ), false)
})

test('accepts the chat model explicitly configured on the agent', () => {
  assert.equal(agentHasConfiguredChatModel(
    { model_id: 'builtin-chat' },
    [{ id: 'builtin-chat', type: 'KnowledgeQA' }],
  ), true)
})

test('rejects a configured chat model that no longer exists', () => {
  assert.equal(agentHasConfiguredChatModel(
    { model_id: 'deleted-chat' },
    [{ id: 'builtin-chat', type: 'KnowledgeQA' }],
  ), false)
})

test('requires rerank when search_knowledge has a knowledge-base scope', () => {
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'all',
    allowed_tools: ['search_knowledge'],
  }), true)
})

test('still requires rerank for configs saved with the retired knowledge_search name', () => {
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'all',
    allowed_tools: ['knowledge_search'],
  }), true)
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'selected',
    allowed_tools: ['thinking', 'grep_chunks'],
  }), true)
})

test('does not require rerank for read-only document tools', () => {
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'all',
    allowed_tools: ['read_document', 'list_documents'],
  }), false)
})

test('does not require rerank when knowledge bases are disabled', () => {
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'none',
    allowed_tools: ['search_knowledge'],
  }), false)
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'none',
    allowed_tools: ['knowledge_search'],
  }), false)
})

test('does not require rerank for wiki-only tools', () => {
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'all',
    allowed_tools: ['wiki_search', 'wiki_read_page'],
  }), false)
})

test('matches backend default-tool behavior', () => {
  // Never set: the backend's default tools, which include search_knowledge.
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'all',
    allowed_tools: undefined,
  }), true)
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'all',
    allowed_tools: null,
  }), true)
  // Empty: no built-in tools, so nothing calls the reranker.
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'all',
    allowed_tools: [],
  }), false)
  assert.equal(agentRequiresRerankModel({
    kb_selection_mode: 'none',
    allowed_tools: [],
  }), false)
})

test('resolveAgentNotReadySection opens model config for model issues', () => {
  assert.equal(resolveAgentNotReadySection(['summary_model']), 'model')
  assert.equal(resolveAgentNotReadySection(['rerank_model']), 'model')
  assert.equal(resolveAgentNotReadySection(['summary_model', 'allowed_tools']), 'model')
})

test('resolveAgentNotReadySection opens tools config when only tools are missing', () => {
  assert.equal(resolveAgentNotReadySection(['allowed_tools']), 'tools')
})

test('resolveAgentNotReadyHighlight returns the first missing item', () => {
  assert.equal(resolveAgentNotReadyHighlight(['summary_model', 'rerank_model']), 'summary_model')
  assert.equal(resolveAgentNotReadyHighlight(['allowed_tools']), 'allowed_tools')
  assert.equal(resolveAgentNotReadyHighlight([]), undefined)
})

test('getAgentNotReadyReasonKeys flags missing chat model', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    {},
    [{ id: 'chat-1', type: 'KnowledgeQA' }],
    { isAgentMode: false, isSharedAgent: false },
  ), ['summary_model'])
})

test('getAgentNotReadyReasonKeys requires rerank only in agent mode with KB search', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    { kb_selection_mode: 'all', allowed_tools: ['search_knowledge'] },
    [{ id: 'chat-1', type: 'KnowledgeQA' }, { id: 'rerank-1', type: 'Rerank' }],
    { isAgentMode: true, isSharedAgent: false },
  ), ['summary_model', 'rerank_model'])
  assert.deepEqual(getAgentNotReadyReasonKeys(
    { kb_selection_mode: 'all', allowed_tools: ['knowledge_search'] },
    [{ id: 'chat-1', type: 'KnowledgeQA' }, { id: 'rerank-1', type: 'Rerank' }],
    { isAgentMode: true, isSharedAgent: false },
  ), ['summary_model', 'rerank_model'])
})

test('getAgentNotReadyReasonKeys does not treat current shared context as shared without sourceTenantId', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    { model_id: 'deleted-chat' },
    [{ id: 'chat-1', type: 'KnowledgeQA' }],
    { isAgentMode: false, isSharedAgent: false },
  ), ['summary_model'])
})

test('getAgentNotReadyReasonKeys treats an empty allowed_tools with a rerank model as ready', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    {
      model_id: 'chat-1',
      rerank_model_id: 'rerank-1',
      kb_selection_mode: 'all',
      allowed_tools: [],
    },
    [{ id: 'chat-1', type: 'KnowledgeQA' }, { id: 'rerank-1', type: 'Rerank' }],
    { isAgentMode: true, isSharedAgent: false },
  ), [])
})

test('canLocallyConfigureAgent is false for shared agents', () => {
  assert.equal(canLocallyConfigureAgent('42'), false)
  assert.equal(canLocallyConfigureAgent(undefined), true)
  assert.equal(canLocallyConfigureAgent(''), true)
})

// 任务83/A64⑦：内置智能体没有 model_id 时走工作区默认模型兜底，不算未就绪。
test('builtin agent with no model_id is ready when the workspace has a chat model', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    { kb_selection_mode: 'all', allowed_tools: ['search_knowledge'] },
    [
      { id: 'chat-default', type: 'KnowledgeQA', is_default: true },
      { id: 'rerank-default', type: 'Rerank', is_default: true },
    ],
    { isAgentMode: true, isSharedAgent: false, isBuiltinAgent: true },
  ), [])
})

test('builtin agent falls back through default_for and the first active model', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    {},
    [
      { id: 'chat-plain', type: 'KnowledgeQA' },
      { id: 'chat-flagged', type: 'KnowledgeQA', default_for: ['KnowledgeQA'] },
    ],
    { isAgentMode: false, isSharedAgent: false, isBuiltinAgent: true },
  ), [])
})

// 负对照：模型全删光时内置智能体仍要拦下并提示配置（后端也会报
// 「请联系管理员配置模型」），不能出现空模型请求。
test('builtin agent with no models at all is not ready', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    {},
    [],
    { isAgentMode: false, isSharedAgent: false, isBuiltinAgent: true },
  ), ['summary_model'])
})

// 负对照：自定义智能体的空 model_id 仍须报错，不能因为同空间有默认模型就放行。
test('custom agent with an empty model_id stays not ready despite workspace defaults', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    {},
    [{ id: 'chat-default', type: 'KnowledgeQA', is_default: true }],
    { isAgentMode: false, isSharedAgent: false, isBuiltinAgent: false },
  ), ['summary_model'])
})

test('builtin agent with a configured but deleted model is still not ready', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    { model_id: 'deleted-chat' },
    [{ id: 'chat-default', type: 'KnowledgeQA', is_default: true }],
    { isAgentMode: false, isSharedAgent: false, isBuiltinAgent: true },
  ), ['summary_model'])
})

test('builtin agent without a rerank_model_id does not require one', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    { kb_selection_mode: 'all', allowed_tools: ['search_knowledge'] },
    [{ id: 'chat-1', type: 'KnowledgeQA' }],
    { isAgentMode: true, isSharedAgent: false, isBuiltinAgent: true },
  ), [])
})

test('builtin agent with a configured but deleted rerank model stays not ready', () => {
  assert.deepEqual(getAgentNotReadyReasonKeys(
    {
      model_id: 'chat-1',
      rerank_model_id: 'deleted-rerank',
      kb_selection_mode: 'all',
      allowed_tools: ['search_knowledge'],
    },
    [{ id: 'chat-1', type: 'KnowledgeQA' }, { id: 'rerank-1', type: 'Rerank' }],
    { isAgentMode: true, isSharedAgent: false, isBuiltinAgent: true },
  ), ['rerank_model'])
})
