import type {
  WorkflowEdge,
  WorkflowGraph,
  WorkflowNode,
  WorkflowNodeType,
} from '@/api/agentWorkflow'
import { getWorkflowModelCopy } from '../../i18n/workflowModelCopy.ts'

export type WorkflowNodeCategory = 'trigger' | 'ai' | 'data' | 'logic' | 'action'

export interface WorkflowHandleSpec {
  id: string
  label: string
}

export interface WorkflowNodeSpec {
  type: WorkflowNodeType
  category: WorkflowNodeCategory
  label: string
  shortDesc: string
  icon: string
  accent: string
  /** Output keys commonly produced by this node (for {{node.key}} quick chips). */
  outputKeys: string[]
  /** Optional named source handles for branching nodes. */
  sourceHandles?: WorkflowHandleSpec[]
  defaultConfig: () => Record<string, any>
}

/** Locale-aware category meta. */
export function getWorkflowCategoryMeta(locale?: string): ReadonlyArray<{ key: WorkflowNodeCategory; label: string }> {
  const copy = getWorkflowModelCopy(locale)
  return (['trigger', 'ai', 'data', 'logic', 'action'] as const).map((key) => ({ key, label: copy.categories[key] }))
}

/** Backward-compatible default (zh-CN in Node). */
export const WORKFLOW_CATEGORY_META: ReadonlyArray<{
  key: WorkflowNodeCategory
  label: string
}> = getWorkflowCategoryMeta()

/** Base node specs with structural data (icons, accents, outputKeys, geometry). Labels are zh-CN defaults. */
export const WORKFLOW_NODE_SPECS: ReadonlyArray<WorkflowNodeSpec> = [
  {
    type: 'trigger',
    category: 'trigger',
    label: '触发器',
    shortDesc: '手动 / Cron 定时 / Webhook 入口',
    icon: 'play-circle',
    accent: '#2B6CB0',
    outputKeys: ['trigger_type', 'triggered_at'],
    defaultConfig: () => {
      const d = getWorkflowModelCopy().defaults
      return {
        trigger_type: 'manual',
        cron: '0 9 * * 1-5',
        timezone: 'Asia/Shanghai',
        input_schema: [
          { key: 'query', label: d.triggerInputLabel, default: d.triggerInputDefault },
        ],
      }
    },
  },
  {
    type: 'output',
    category: 'trigger',
    label: '输出终点',
    shortDesc: '整理并归档最终运行产物',
    icon: 'check-circle',
    accent: '#2F855A',
    outputKeys: ['result'],
    defaultConfig: () => ({
      outputs: [{ key: 'result', value_expr: '{{input.query}}' }],
    }),
  },
  {
    type: 'llm',
    category: 'ai',
    label: '大模型 LLM',
    shortDesc: '提示词生成、摘要或 JSON 提取',
    icon: 'chat',
    accent: '#6B46C1',
    outputKeys: ['text', 'parsed', 'model_id'],
    defaultConfig: () => {
      const d = getWorkflowModelCopy().defaults
      return {
        model_id: '',
        system_prompt: d.llmSystemPrompt,
        prompt: d.llmPrompt,
        temperature: 0.3,
        json_mode: false,
      }
    },
  },
  {
    type: 'sub_agent',
    category: 'ai',
    label: '子 Agent 协同',
    shortDesc: '委派同租户专属智能体执行子任务',
    icon: 'robot',
    accent: '#553C9A',
    outputKeys: ['text', 'agent_name', 'references'],
    defaultConfig: () => ({
      agent_id: 'builtin-smart-reasoning',
      prompt: getWorkflowModelCopy().defaults.subAgentPrompt,
    }),
  },
  {
    type: 'kb_retrieval',
    category: 'data',
    label: '知识库检索',
    shortDesc: '按权限隔离门混合检索企业知识库',
    icon: 'book',
    accent: '#0987A0',
    outputKeys: ['context_text', 'count', 'hits'],
    defaultConfig: () => ({
      query: '{{input.query}}',
      kb_ids: [],
      top_k: 5,
      threshold: 0.25,
    }),
  },
  {
    type: 'external_db',
    category: 'data',
    label: '外部库问数',
    shortDesc: '只读 NL2SQL 安全查询 OA/ERP 数据',
    icon: 'data',
    accent: '#0D9488',
    outputKeys: ['summary', 'sql', 'rows', 'row_count'],
    defaultConfig: () => ({
      datasource_id: '',
      question: '{{input.query}}',
    }),
  },
  {
    type: 'variable',
    category: 'data',
    label: '变量赋值',
    shortDesc: '读写共享变量 vars.* 或累积状态',
    icon: 'layers',
    accent: '#4A5568',
    outputKeys: ['variables'],
    defaultConfig: () => ({
      assignments: [{ key: 'summary', value_expr: '{{input.query}}', mode: 'set' }],
    }),
  },
  {
    type: 'condition',
    category: 'logic',
    label: '条件分支',
    shortDesc: 'If/Else 或 Switch 表达式路由',
    icon: 'fork',
    accent: '#C05621',
    outputKeys: ['matched_handle', 'result'],
    sourceHandles: [
      { id: 'true', label: '满足 (True)' },
      { id: 'false', label: '否则 (False)' },
    ],
    defaultConfig: () => ({
      mode: 'if_else',
      left_expr: '{{input.query}}',
      operator: 'not_empty',
      right_expr: '',
    }),
  },
  {
    type: 'loop',
    category: 'logic',
    label: '受控循环',
    shortDesc: 'For-Each / While（上限 50 次）',
    icon: 'refresh',
    accent: '#B7791F',
    outputKeys: ['results', 'count', 'truncated'],
    defaultConfig: () => ({
      mode: 'for_each',
      items_expr: '{{input.items}}',
      max_iterations: 10,
      item_template: getWorkflowModelCopy().defaults.loopItemTemplate,
    }),
  },
  {
    type: 'human_approval',
    category: 'logic',
    label: '人工审批门禁',
    shortDesc: '持久化暂停，审批批准/驳回后续跑',
    icon: 'user-checked',
    accent: '#C53030',
    outputKeys: ['approval_status', 'approval_comment', 'approved_by'],
    sourceHandles: [
      { id: 'approved', label: '批准' },
      { id: 'rejected', label: '驳回' },
    ],
    defaultConfig: () => {
      const d = getWorkflowModelCopy().defaults
      return {
        title: d.approvalTitle,
        prompt: d.approvalPrompt,
        summary: '{{input.query}}',
      }
    },
  },
  {
    type: 'http_request',
    category: 'action',
    label: 'HTTP 请求',
    shortDesc: 'SSRF 安全防护调用外部 Webhook/API',
    icon: 'link',
    accent: '#2B6CB0',
    outputKeys: ['status_code', 'body', 'json', 'ok'],
    defaultConfig: () => ({
      method: 'POST',
      url: 'https://example.com/webhook',
      timeout_sec: 15,
      headers: { 'Content-Type': 'application/json' },
      body: '{"text": "{{input.query}}"}',
    }),
  },
  {
    type: 'code',
    category: 'action',
    label: '沙箱代码',
    shortDesc: '仅限隔离沙箱执行数据清洗脚本',
    icon: 'code',
    accent: '#3182CE',
    outputKeys: ['stdout', 'result'],
    defaultConfig: () => ({
      language: 'python',
      code: 'print("hello workflow")',
    }),
  },
]

export const WORKFLOW_NODE_SPEC_MAP: Readonly<Record<WorkflowNodeType, WorkflowNodeSpec>> =
  Object.fromEntries(WORKFLOW_NODE_SPECS.map((s) => [s.type, s])) as Record<
    WorkflowNodeType,
    WorkflowNodeSpec
  >

export function getNodeSpec(type: string, locale?: string): WorkflowNodeSpec {
  const base = WORKFLOW_NODE_SPEC_MAP[type as WorkflowNodeType] || WORKFLOW_NODE_SPECS[0]
  const copy = getWorkflowModelCopy(locale)
  const nodeCopy = copy.nodes[type]
  const h = copy.handles
  let patched = nodeCopy ? { ...base, label: nodeCopy.label, shortDesc: nodeCopy.shortDesc } : base
  if (type === 'condition') {
    patched = { ...patched, sourceHandles: [{ id: 'true', label: h.conditionTrue }, { id: 'false', label: h.conditionFalse }] }
  }
  if (type === 'human_approval') {
    patched = { ...patched, sourceHandles: [{ id: 'approved', label: h.approvalApproved }, { id: 'rejected', label: h.approvalRejected }] }
  }
  return patched
}

/** Locale-aware node specs (resolves labels dynamically at call time). */
export function getWorkflowNodeSpecs(locale?: string): ReadonlyArray<WorkflowNodeSpec> {
  const copy = getWorkflowModelCopy(locale)
  const h = copy.handles
  return WORKFLOW_NODE_SPECS.map((spec) => {
    const nodeCopy = copy.nodes[spec.type]
    const patched = nodeCopy ? { ...spec, label: nodeCopy.label, shortDesc: nodeCopy.shortDesc } : spec
    // Also patch sourceHandles for condition/approval nodes
    if (spec.type === 'condition') {
      return { ...patched, sourceHandles: [{ id: 'true', label: h.conditionTrue }, { id: 'false', label: h.conditionFalse }] }
    }
    if (spec.type === 'human_approval') {
      return { ...patched, sourceHandles: [{ id: 'approved', label: h.approvalApproved }, { id: 'rejected', label: h.approvalRejected }] }
    }
    return patched
  })
}

/**
 * Instant frontend cycle guard before adding a directed edge source -> target.
 */
export function wouldCreateCycle(
  edges: ReadonlyArray<Pick<WorkflowEdge, 'source' | 'target'>>,
  source: string,
  target: string,
): boolean {
  if (!source || !target) return true
  if (source === target) return true

  const adj = new Map<string, string[]>()
  for (const e of edges) {
    const list = adj.get(e.source)
    if (list) list.push(e.target)
    else adj.set(e.source, [e.target])
  }

  const visited = new Set<string>()
  const stack = [target]
  while (stack.length > 0) {
    const curr = stack.pop()!
    if (curr === source) return true
    if (visited.has(curr)) continue
    visited.add(curr)
    const nexts = adj.get(curr)
    if (nexts) {
      for (const n of nexts) {
        if (!visited.has(n)) stack.push(n)
      }
    }
  }
  return false
}

/**
 * Deterministic left-to-right layered topological auto-layout.
 */
export function autoLayoutGraph(graph: WorkflowGraph): WorkflowGraph {
  const nodes = graph.nodes.map((n) => ({ ...n, position: { ...n.position } }))
  const edges = graph.edges.map((e) => ({ ...e }))
  if (nodes.length === 0) return { nodes, edges, viewport: graph.viewport }

  const inDeg = new Map<string, number>()
  const adj = new Map<string, string[]>()
  for (const n of nodes) {
    inDeg.set(n.id, 0)
    adj.set(n.id, [])
  }
  for (const e of edges) {
    if (!inDeg.has(e.source) || !inDeg.has(e.target)) continue
    adj.get(e.source)!.push(e.target)
    inDeg.set(e.target, (inDeg.get(e.target) || 0) + 1)
  }

  const layer = new Map<string, number>()
  const queue: string[] = []
  for (const [id, deg] of inDeg.entries()) {
    if (deg === 0) {
      queue.push(id)
      layer.set(id, 0)
    }
  }
  queue.sort()

  while (queue.length > 0) {
    const curr = queue.shift()!
    const currLayer = layer.get(curr) || 0
    for (const nxt of adj.get(curr) || []) {
      const nextLayer = Math.max(layer.get(nxt) || 0, currLayer + 1)
      layer.set(nxt, nextLayer)
      const remaining = (inDeg.get(nxt) || 1) - 1
      inDeg.set(nxt, remaining)
      if (remaining === 0) queue.push(nxt)
    }
  }

  const buckets = new Map<number, WorkflowNode[]>()
  for (const n of nodes) {
    const col = layer.get(n.id) ?? 0
    const list = buckets.get(col)
    if (list) list.push(n)
    else buckets.set(col, [n])
  }

  const colGap = 290
  const rowGap = 155
  const startX = 60
  const startY = 80

  for (const [col, list] of buckets.entries()) {
    list.sort((a, b) => a.position.y - b.position.y || a.id.localeCompare(b.id))
    const offsetY = Math.max(0, (3 - list.length) * 45)
    list.forEach((node, rowIdx) => {
      node.position = {
        x: startX + col * colGap,
        y: startY + offsetY + rowIdx * rowGap,
      }
    })
  }

  return { nodes, edges, viewport: graph.viewport }
}

/**
 * Generate a new node with a unique readable ID and default config.
 */
export function createWorkflowNode(
  type: WorkflowNodeType,
  existingNodes: ReadonlyArray<WorkflowNode>,
  position?: { x: number; y: number },
): WorkflowNode {
  const spec = getNodeSpec(type)
  const existingIds = new Set(existingNodes.map((n) => n.id))
  let idx = 1
  let id = `${type}_${idx}`
  while (existingIds.has(id)) {
    idx += 1
    id = `${type}_${idx}`
  }
  const fallbackX = 120 + (existingNodes.length % 4) * 260
  const fallbackY = 120 + Math.floor(existingNodes.length / 4) * 150
  return {
    id,
    type,
    label: spec.label,
    position: position || { x: fallbackX, y: fallbackY },
    config: spec.defaultConfig(),
  }
}

export interface VariableChip {
  expr: string
  label: string
}

/**
 * Collect upstream variable chips available to a node inside the Inspector.
 */
export function collectUpstreamVariableChips(
  graph: WorkflowGraph,
  targetNodeId: string,
  locale?: string,
): VariableChip[] {
  const chips: VariableChip[] = []
  const nodeMap = new Map(graph.nodes.map((n) => [n.id, n]))
  const copy = getWorkflowModelCopy(locale)

  // 1. Trigger input schema fields -> {{input.<key>}}
  const trigger = graph.nodes.find((n) => n.type === 'trigger')
  const schema = Array.isArray(trigger?.config?.input_schema)
    ? trigger.config.input_schema
    : []
  for (const field of schema) {
    if (field && typeof field.key === 'string' && field.key.trim()) {
      chips.push({
        expr: `{{input.${field.key.trim()}}}`,
        label: `${copy.defaults.chipInputPrefix}${field.label || field.key}`,
      })
    }
  }
  if (chips.length === 0) {
    chips.push({ expr: '{{input.query}}', label: copy.defaults.chipInputPrefix + 'query' })
  }

  // 2. Walk upstream ancestors via reverse BFS
  const revAdj = new Map<string, string[]>()
  for (const e of graph.edges) {
    const list = revAdj.get(e.target)
    if (list) list.push(e.source)
    else revAdj.set(e.target, [e.source])
  }

  const ancestors: WorkflowNode[] = []
  const visited = new Set<string>([targetNodeId])
  const stack = [...(revAdj.get(targetNodeId) || [])]
  while (stack.length > 0) {
    const id = stack.pop()!
    if (visited.has(id)) continue
    visited.add(id)
    const node = nodeMap.get(id)
    if (node) ancestors.push(node)
    for (const parent of revAdj.get(id) || []) {
      if (!visited.has(parent)) stack.push(parent)
    }
  }

  for (const anc of ancestors) {
    if (anc.type === 'variable' && Array.isArray(anc.config?.assignments)) {
      for (const a of anc.config.assignments) {
        if (a && typeof a.key === 'string' && a.key.trim()) {
          chips.push({
            expr: `{{vars.${a.key.trim()}}}`,
            label: `${copy.defaults.chipVarPrefix}${a.key.trim()}`,
          })
        }
      }
      continue
    }
    const spec = getNodeSpec(anc.type, locale)
    for (const outKey of spec.outputKeys) {
      chips.push({
        expr: `{{${anc.id}.${outKey}}}`,
        label: `${anc.label || anc.id}.${outKey}`,
      })
    }
  }

  return chips
}

export function createStarterBlankGraph(locale?: string): WorkflowGraph {
  const d = getWorkflowModelCopy(locale).defaults
  return {
    nodes: [
      {
        id: 'trigger_1',
        type: 'trigger',
        label: d.starterTriggerLabel,
        position: { x: 80, y: 180 },
        config: getNodeSpec('trigger').defaultConfig(),
      },
      {
        id: 'llm_1',
        type: 'llm',
        label: d.starterLLMLabel,
        position: { x: 380, y: 180 },
        config: getNodeSpec('llm').defaultConfig(),
      },
      {
        id: 'output_1',
        type: 'output',
        label: d.starterOutputLabel,
        position: { x: 690, y: 180 },
        config: {
          outputs: [{ key: 'answer', value_expr: '{{llm_1.text}}' }],
        },
      },
    ],
    edges: [
      { id: 'edge_1', source: 'trigger_1', target: 'llm_1' },
      { id: 'edge_2', source: 'llm_1', target: 'output_1' },
    ],
  }
}
