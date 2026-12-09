// 工作流模型 + 画布历史恢复 六语言文案层（零上游 locales/*.ts 冲突）。
import type { BrandLocale } from './brand.ts'
import { normalizeBrandLocale, resolveActiveLocale } from './localProjectCopy.ts'

export interface WorkflowCategoryLabelCopy {
  trigger: string
  ai: string
  data: string
  logic: string
  action: string
}

export interface WorkflowNodeLabelCopy {
  label: string
  shortDesc: string
}

export interface WorkflowHandleLabelCopy {
  conditionTrue: string
  conditionFalse: string
  approvalApproved: string
  approvalRejected: string
}

export interface WorkflowDefaultsCopy {
  triggerInputLabel: string
  triggerInputDefault: string
  llmSystemPrompt: string
  llmPrompt: string
  subAgentPrompt: string
  loopItemTemplate: string
  approvalTitle: string
  approvalPrompt: string
  starterTriggerLabel: string
  starterLLMLabel: string
  starterOutputLabel: string
  chipInputPrefix: string
  chipVarPrefix: string
}

export interface CanvasHistoryCopy {
  dataPivotQueryWithQuestion: string
  dataPivotQueryDefault: string
  dataSourcePrefix: string
  whitelistTablesPrefix: string
  sqlDigestPrefix: string
  emptyResult: string
}

export interface WorkflowModelCopy {
  categories: WorkflowCategoryLabelCopy
  nodes: Record<string, WorkflowNodeLabelCopy>
  handles: WorkflowHandleLabelCopy
  defaults: WorkflowDefaultsCopy
  canvas: CanvasHistoryCopy
}

// ===== zh-CN =====
const ZH_CN: WorkflowModelCopy = {
  categories: {
    trigger: '入口与输出',
    ai: 'AI 与子智能体',
    data: '知识与数据',
    logic: '控制与人工门禁',
    action: '外部集成与计算',
  },
  nodes: {
    trigger: { label: '触发器', shortDesc: '手动 / Cron 定时 / Webhook 入口' },
    output: { label: '输出终点', shortDesc: '整理并归档最终运行产物' },
    llm: { label: '大模型 LLM', shortDesc: '提示词生成、摘要或 JSON 提取' },
    sub_agent: { label: '子 Agent 协同', shortDesc: '委派同租户专属智能体执行子任务' },
    kb_retrieval: { label: '知识库检索', shortDesc: '按权限隔离门混合检索企业知识库' },
    external_db: { label: '外部库问数', shortDesc: '只读 NL2SQL 安全查询 OA/ERP 数据' },
    variable: { label: '变量赋值', shortDesc: '读写共享变量 vars.* 或累积状态' },
    condition: { label: '条件分支', shortDesc: 'If/Else 或 Switch 表达式路由' },
    loop: { label: '受控循环', shortDesc: 'For-Each / While（上限 50 次）' },
    human_approval: { label: '人工审批门禁', shortDesc: '持久化暂停，审批批准/驳回后续跑' },
    http_request: { label: 'HTTP 请求', shortDesc: 'SSRF 安全防护调用外部 Webhook/API' },
    code: { label: '沙箱代码', shortDesc: '仅限隔离沙箱执行数据清洗脚本' },
  },
  handles: {
    conditionTrue: '满足 (True)',
    conditionFalse: '否则 (False)',
    approvalApproved: '批准',
    approvalRejected: '驳回',
  },
  defaults: {
    triggerInputLabel: '输入主题',
    triggerInputDefault: '请汇总本周业务重点',
    llmSystemPrompt: '你是企业级智能知识助手，请输出准确、结构化的结论。',
    llmPrompt: '请分析以下内容：{{input.query}}',
    subAgentPrompt: '请从专业视角处理：{{input.query}}',
    loopItemTemplate: '条目 {{vars._loop_index}}: {{vars._loop_item}}',
    approvalTitle: '请审批工作流节点',
    approvalPrompt: '请核对上游结论并选择批准或驳回。',
    starterTriggerLabel: '手动触发',
    starterLLMLabel: 'AI 智能处理',
    starterOutputLabel: '输出结果',
    chipInputPrefix: '入参 · ',
    chipVarPrefix: '变量 · ',
  },
  canvas: {
    dataPivotQueryWithQuestion: '数据中台查询：{question}',
    dataPivotQueryDefault: '数据中台查询',
    dataSourcePrefix: '数据源：{name}',
    whitelistTablesPrefix: '命中白名单表：{tables}',
    sqlDigestPrefix: 'SQL 审计指纹：`{digest}`',
    emptyResult: '（空结果）',
  },
}

// ===== en-US =====
const EN_US: WorkflowModelCopy = {
  categories: {
    trigger: 'Entry & Output',
    ai: 'AI & Sub-Agents',
    data: 'Knowledge & Data',
    logic: 'Control & Human Gates',
    action: 'External Integration & Compute',
  },
  nodes: {
    trigger: { label: 'Trigger', shortDesc: 'Manual / Cron / Webhook entry' },
    output: { label: 'Output', shortDesc: 'Organize and archive final run artifacts' },
    llm: { label: 'LLM', shortDesc: 'Prompt generation, summary or JSON extraction' },
    sub_agent: { label: 'Sub-Agent', shortDesc: 'Delegate to a tenant agent for sub-tasks' },
    kb_retrieval: { label: 'KB Retrieval', shortDesc: 'Permission-scoped hybrid enterprise KB search' },
    external_db: { label: 'External DB Query', shortDesc: 'Read-only NL2SQL secure OA/ERP query' },
    variable: { label: 'Variable Assignment', shortDesc: 'Read/write shared vars.* or accumulate state' },
    condition: { label: 'Condition Branch', shortDesc: 'If/Else or Switch expression routing' },
    loop: { label: 'Controlled Loop', shortDesc: 'For-Each / While (max 50 iterations)' },
    human_approval: { label: 'Human Approval Gate', shortDesc: 'Persistent pause, resume on approve/reject' },
    http_request: { label: 'HTTP Request', shortDesc: 'SSRF-protected external Webhook/API call' },
    code: { label: 'Sandbox Code', shortDesc: 'Isolated sandbox data-cleaning script only' },
  },
  handles: {
    conditionTrue: 'True',
    conditionFalse: 'False',
    approvalApproved: 'Approved',
    approvalRejected: 'Rejected',
  },
  defaults: {
    triggerInputLabel: 'Input topic',
    triggerInputDefault: 'Summarize this week business highlights',
    llmSystemPrompt: 'You are an enterprise intelligent knowledge assistant. Produce accurate, structured conclusions.',
    llmPrompt: 'Analyze the following: {{input.query}}',
    subAgentPrompt: 'Handle from a professional perspective: {{input.query}}',
    loopItemTemplate: 'Item {{vars._loop_index}}: {{vars._loop_item}}',
    approvalTitle: 'Please approve workflow node',
    approvalPrompt: 'Review upstream conclusions and choose approve or reject.',
    starterTriggerLabel: 'Manual Trigger',
    starterLLMLabel: 'AI Processing',
    starterOutputLabel: 'Output Result',
    chipInputPrefix: 'Input: ',
    chipVarPrefix: 'Var: ',
  },
  canvas: {
    dataPivotQueryWithQuestion: 'Data Hub Query: {question}',
    dataPivotQueryDefault: 'Data Hub Query',
    dataSourcePrefix: 'Data source: {name}',
    whitelistTablesPrefix: 'Matched tables: {tables}',
    sqlDigestPrefix: 'SQL audit digest: `{digest}`',
    emptyResult: '(empty result)',
  },
}

function patchWorkflow(
  base: WorkflowModelCopy,
  patch: Partial<{
    categories: Partial<WorkflowCategoryLabelCopy>
    nodes: Partial<Record<string, Partial<WorkflowNodeLabelCopy>>>
    handles: Partial<WorkflowHandleLabelCopy>
    defaults: Partial<WorkflowDefaultsCopy>
    canvas: Partial<CanvasHistoryCopy>
  }>,
): WorkflowModelCopy {
  const nodes = { ...base.nodes }
  if (patch.nodes) {
    for (const [k, v] of Object.entries(patch.nodes)) {
      if (v && nodes[k]) nodes[k] = { ...nodes[k]!, ...v }
    }
  }
  return {
    categories: { ...base.categories, ...(patch.categories || {}) },
    nodes,
    handles: { ...base.handles, ...(patch.handles || {}) },
    defaults: { ...base.defaults, ...(patch.defaults || {}) },
    canvas: { ...base.canvas, ...(patch.canvas || {}) },
  }
}

// ===== zh-TW =====
const ZH_TW: WorkflowModelCopy = patchWorkflow(ZH_CN, {
  categories: {
    trigger: '入口與輸出',
    ai: 'AI 與子智能體',
    data: '知識與資料',
    logic: '控制與人工門禁',
    action: '外部整合與運算',
  },
  nodes: {
    trigger: { label: '觸發器', shortDesc: '手動 / Cron 定時 / Webhook 入口' },
    output: { label: '輸出終點', shortDesc: '整理並歸檔最終運行產物' },
    llm: { label: '大模型 LLM', shortDesc: '提示詞生成、摘要或 JSON 提取' },
    sub_agent: { label: '子 Agent 協同', shortDesc: '委派同租戶專屬智能體執行子任務' },
    kb_retrieval: { label: '知識庫檢索', shortDesc: '按權限隔離門混合檢索企業知識庫' },
    external_db: { label: '外部庫問數', shortDesc: '唯讀 NL2SQL 安全查詢 OA/ERP 資料' },
    variable: { label: '變數賦值', shortDesc: '讀寫共享變數 vars.* 或累積狀態' },
    condition: { label: '條件分支', shortDesc: 'If/Else 或 Switch 運算式路由' },
    loop: { label: '受控迴圈', shortDesc: 'For-Each / While（上限 50 次）' },
    human_approval: { label: '人工審批門禁', shortDesc: '持久化暫停，審批批准/駁回後續跑' },
    http_request: { label: 'HTTP 請求', shortDesc: 'SSRF 安全防護呼叫外部 Webhook/API' },
    code: { label: '沙箱程式碼', shortDesc: '僅限隔離沙箱執行資料清洗腳本' },
  },
  handles: {
    conditionTrue: '滿足 (True)',
    conditionFalse: '否則 (False)',
    approvalApproved: '批准',
    approvalRejected: '駁回',
  },
  defaults: {
    triggerInputLabel: '輸入主題',
    triggerInputDefault: '請彙總本週業務重點',
    llmSystemPrompt: '你是企業級智能知識助手，請輸出準確、結構化的結論。',
    llmPrompt: '請分析以下內容：{{input.query}}',
    subAgentPrompt: '請從專業視角處理：{{input.query}}',
    loopItemTemplate: '條目 {{vars._loop_index}}: {{vars._loop_item}}',
    approvalTitle: '請審批工作流節點',
    approvalPrompt: '請核對上游結論並選擇批准或駁回。',
    starterTriggerLabel: '手動觸發',
    starterLLMLabel: 'AI 智能處理',
    starterOutputLabel: '輸出結果',
    chipInputPrefix: '入參 · ',
    chipVarPrefix: '變數 · ',
  },
  canvas: {
    dataPivotQueryWithQuestion: '資料中台查詢：{question}',
    dataPivotQueryDefault: '資料中台查詢',
    dataSourcePrefix: '資料來源：{name}',
    whitelistTablesPrefix: '命中白名單表：{tables}',
    sqlDigestPrefix: 'SQL 稽核指紋：`{digest}`',
    emptyResult: '（空結果）',
  },
})

// ===== ja-JP =====
const JA_JP: WorkflowModelCopy = patchWorkflow(EN_US, {
  categories: {
    trigger: 'Entry & Output',
    ai: 'AI & Sub-Agents',
    data: 'Knowledge & Data',
    logic: 'Control & Human Gates',
    action: 'External Integration & Compute',
  },
  defaults: {
    starterTriggerLabel: 'Manual Trigger',
    starterLLMLabel: 'AI Processing',
    starterOutputLabel: 'Output Result',
    chipInputPrefix: 'Input: ',
    chipVarPrefix: 'Var: ',
  },
})

// ===== ko-KR =====
const KO_KR: WorkflowModelCopy = patchWorkflow(EN_US, {})

// ===== ru-RU =====
const RU_RU: WorkflowModelCopy = patchWorkflow(EN_US, {})

const BUNDLES: Record<BrandLocale, WorkflowModelCopy> = {
  'zh-CN': ZH_CN,
  'zh-TW': ZH_TW,
  'en-US': EN_US,
  'ja-JP': JA_JP,
  'ko-KR': KO_KR,
  'ru-RU': RU_RU,
}

export function getWorkflowModelCopy(locale?: string): WorkflowModelCopy {
  return BUNDLES[normalizeBrandLocale(locale ?? resolveActiveLocale())]
}

export function fmtWorkflowModel(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}
