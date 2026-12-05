// S1 可视化工作流编排器六语言文案层（对齐 enterpriseOverrides 零上游冲突约定）。
import { BRAND_LOCALES, type BrandLocale } from './brand.ts'

export interface WorkflowStudioCopy {
  topbar: {
    backOffice: string
    workflowList: string
    createFromTemplate: string
    namePlaceholder: string
    published: string
    draft: string
    unsaved: string
    readOnlyBadge: string
    readOnlyOwnerHint: string
    undo: string
    redo: string
    autoLayout: string
    validate: string
    save: string
    saveTipEditable: string
    saveTipReadOnly: string
    publish: string
    unpublish: string
    publishTipAdmin: string
    publishTipNonAdmin: string
    testRun: string
    runHistory: string
    deleteSelectedEdge: string
  }
  categories: Record<'trigger' | 'ai' | 'data' | 'logic' | 'action', string>
  nodes: Record<
    | 'trigger'
    | 'output'
    | 'llm'
    | 'sub_agent'
    | 'kb_retrieval'
    | 'external_db'
    | 'variable'
    | 'condition'
    | 'loop'
    | 'human_approval'
    | 'http_request'
    | 'code',
    { label: string; shortDesc: string }
  >
  overview: {
    paletteTitle: string
    title: string
    descLabel: string
    descPlaceholder: string
    nodeCount: string
    edgeCount: string
    publishStatus: string
    publishedHint: string
    rotateSecret: string
    guideTitle: string
    guides: [string, string, string]
    latestRun: string
    clearOverlay: string
    validationBanner: string
    close: string
  }
  drawers: {
    listHeader: string
    newBlank: string
    newFromTemplate: string
    emptyList: string
    noDesc: string
    nodesUnit: string
    delete: string
    tplHeader: string
    useTemplate: string
    secretHeader: string
    secretConfirm: string
    secretHint: string
    copySecret: string
    unsavedConfirm: string
    savePublishedConfirm: string
  }
  inspector: {
    deleteNode: string
    readOnlyNote: string
    nodeName: string
    nodeNamePlaceholder: string
    upstreamVars: string
    addField: string
    remove: string
    triggerMode: string
    triggerOptions: Record<'manual' | 'scheduled' | 'webhook' | 'event', string>
    cronLabel: string
    timezoneLabel: string
    webhookCallout: string
    inputSchema: string
    keyPlaceholder: string
    labelPlaceholder: string
    defaultPlaceholder: string
    modelLabel: string
    modelPlaceholder: string
    sysPromptLabel: string
    sysPromptPlaceholder: string
    userPromptLabel: string
    userPromptPlaceholder: string
    temperatureLabel: string
    jsonModeLabel: string
    queryLabel: string
    targetKbLabel: string
    targetKbPlaceholder: string
    topKLabel: string
    thresholdLabel: string
    datasourceLabel: string
    datasourcePlaceholder: string
    nlQuestionLabel: string
    nlQuestionPlaceholder: string
    externalDbCallout: string
    scriptLangLabel: string
    scriptContentLabel: string
    scriptPlaceholder: string
    codeCallout: string
    httpMethodLabel: string
    httpTimeoutLabel: string
    httpUrlLabel: string
    httpHeadersLabel: string
    addHeader: string
    headerKeyPlaceholder: string
    headerValPlaceholder: string
    httpBodyLabel: string
    branchModeLabel: string
    ifElseOption: string
    switchOption: string
    leftExprLabel: string
    operatorLabel: string
    operators: Record<string, string>
    rightExprLabel: string
    switchCasesLabel: string
    addBranch: string
    matchValPlaceholder: string
    handlePlaceholder: string
    loopModeLabel: string
    forEachOption: string
    whileOption: string
    maxIterLabel: string
    itemsExprLabel: string
    stepTypeLabel: string
    stepTypes: Record<'tpl' | 'sub_agent' | 'llm' | 'code' | 'variable', string>
    itemTplLabel: string
    approvalTitleLabel: string
    approvalRolesLabel: string
    approvalRolesPlaceholder: string
    roleOwner: string
    roleAdmin: string
    roleContributor: string
    approverUsersLabel: string
    approverUsersPlaceholder: string
    approvalPromptLabel: string
    approvalSummaryLabel: string
    approvalCallout: string
    subAgentLabel: string
    subAgentPlaceholder: string
    subAgentPromptLabel: string
    varListLabel: string
    addVar: string
    varModeSet: string
    varModeAppend: string
    varModeIncr: string
    valExprPlaceholder: string
    outputMapLabel: string
    outputKeyPlaceholder: string
    outputExprPlaceholder: string
  }
  runDrawer: {
    header: string
    tabRun: string
    tabHistory: string
    inputTitle: string
    jsonInputLabel: string
    readOnlyHint: string
    startBtn: string
    cancelBtn: string
    statusPrefix: string
    approvalFallbackTitle: string
    approvalFallbackPrompt: string
    selfApprovalBlockedHint: string
    commentPlaceholder: string
    approveBtn: string
    rejectBtn: string
    traceTitle: string
    viewNodeJson: string
    finalOutputTitle: string
    recentRuns: string
    refresh: string
    emptyHistory: string
    statuses: Record<string, string>
  }
  card: {
    defaultBranch: string
    approveHandle: string
    rejectHandle: string
    trueHandle: string
    falseHandle: string
    durationPrefix: string
    unconfigured: string
    statuses: Record<string, string>
  }
  toasts: {
    cycleBlocked: string
    singleTrigger: string
    edgeDeleted: string
    autoLaidOut: string
    validOk: string
    validFailed: string
    nameRequired: string
    saved: string
    savedRevertedDraft: string
    saveFailed: string
    publishedOk: string
    unpublishedOk: string
    publishFailed: string
    secretRotated: string
    secretCopied: string
    manualCopy: string
    tplLoaded: string
    loadFailed: string
    deleted: string
    deleteFailed: string
    copiedVar: string
    saveFirst: string
    runFailed: string
    cancelSent: string
    approvedOk: string
    rejectedOk: string
    actionFailed: string
    untitledWorkflow: string
    newWorkflow: string
  }
}

const ZH_CN: WorkflowStudioCopy = {
  topbar: {
    backOffice: '返回办公室',
    workflowList: '工作流列表',
    createFromTemplate: '从模板创建',
    namePlaceholder: '输入工作流名称...',
    published: '已发布',
    draft: '草稿',
    unsaved: '未保存',
    readOnlyBadge: '只读预览',
    readOnlyOwnerHint: '仅工作流创建者或空间管理员可编辑此工作流',
    undo: '撤销 (Undo)',
    redo: '重做 (Redo)',
    autoLayout: '自动布局',
    validate: '检查连线',
    save: '保存',
    saveTipEditable: '保存当前工作流草稿',
    saveTipReadOnly: '仅工作流创建者或管理员可保存修改',
    publish: '发布',
    unpublish: '下线',
    publishTipAdmin: '发布后可被助手与 Webhook 触发',
    publishTipNonAdmin: '仅空间管理员可发布或下线工作流',
    testRun: '试运行',
    runHistory: '运行记录',
    deleteSelectedEdge: '删除选中连线',
  },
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
  overview: {
    paletteTitle: '节点库',
    title: '工作流概览',
    descLabel: '工作流说明',
    descPlaceholder: '简要描述该工作流的业务目标、触发条件与使用方式...',
    nodeCount: '节点数',
    edgeCount: '连线数',
    publishStatus: '发布状态',
    publishedHint: '该工作流已发布：企业智能助手可直接通过内置工具 run_agent_workflow 发现并调用它。',
    rotateSecret: '重置 Webhook 密钥',
    guideTitle: '编排提示',
    guides: [
      '点击画布上任意节点即可配置提示词、知识库、条件分支或审批门禁。',
      '从右侧端口拖拽到目标左侧端口连线；点击连线后可按 Delete 或顶部按钮删除。',
      '点击「试运行」可在画布实时查看 SSE 节点高亮与人工审批续跑。',
    ],
    latestRun: '最近运行',
    clearOverlay: '清除高亮',
    validationBanner: '连线检查发现 {count} 项问题：{message}',
    close: '关闭',
  },
  drawers: {
    listHeader: '工作区工作流列表',
    newBlank: '新建空白工作流',
    newFromTemplate: '从模板新建',
    emptyList: '当前工作区还没有保存的工作流，可以从模板快速开始。',
    noDesc: '暂无描述',
    nodesUnit: '节点',
    delete: '删除',
    tplHeader: '选择企业工作流模板',
    useTemplate: '使用此模板创建',
    secretHeader: 'Webhook 密钥（仅展示一次，请妥善保存）',
    secretConfirm: '我已保存',
    secretHint: '调用外部 Webhook 触发该工作流时，请携带请求头 X-Workflow-Secret：',
    copySecret: '复制密钥',
    unsavedConfirm: '当前工作流有未保存的画布修改，确定放弃修改并离开吗？',
    savePublishedConfirm: '该工作流当前处于「已发布」状态，保存修改后将自动退回「草稿」并暂停线上触发，直到管理员重新发布。确定保存吗？',
  },
  inspector: {
    deleteNode: '删除',
    readOnlyNote: '当前工作流为只读模式（仅创建者或管理员可修改节点配置）。',
    nodeName: '节点名称',
    nodeNamePlaceholder: '输入节点名称',
    upstreamVars: '上游可用变量（点击复制插值表达式）',
    addField: '+ 字段',
    remove: '移除',
    triggerMode: '触发方式',
    triggerOptions: {
      manual: '手动 / 助手触发 (manual)',
      scheduled: '定时计划 (scheduled Cron)',
      webhook: '外部 Webhook 触发 (webhook)',
      event: '事件驱动 (event)',
    },
    cronLabel: 'Cron 表达式（5 段或 6 段）',
    timezoneLabel: '时区',
    webhookCallout: '发布工作流后自动生成独立 X-Workflow-Secret 密钥，支持外部 POST 调用。',
    inputSchema: '输入参数定义',
    keyPlaceholder: '字段键名 (如 query)',
    labelPlaceholder: '展示名',
    defaultPlaceholder: '试运行默认值',
    modelLabel: '对话模型（留空自动跟随工作区默认模型与容灾池）',
    modelPlaceholder: '跟随工作区默认模型（推荐）',
    sysPromptLabel: '系统提示词（System Prompt）',
    sysPromptPlaceholder: '设定角色与输出规范...',
    userPromptLabel: '用户提示词（支持 {{变量}} 插值）',
    userPromptPlaceholder: '例如：请结合 {{kb_1.context_text}} 总结 {{input.query}}',
    temperatureLabel: '温度 (0–2)',
    jsonModeLabel: 'JSON 解析模式',
    queryLabel: '检索词（支持变量插值）',
    targetKbLabel: '目标知识库（留空自动在可读库中检索）',
    targetKbPlaceholder: '选择有权限的知识库',
    topKLabel: 'Top-K (1–30)',
    thresholdLabel: '相似度阈值',
    datasourceLabel: '外部数据源（留空自动匹配已启用白名单库）',
    datasourcePlaceholder: '自动匹配已启用数据源',
    nlQuestionLabel: '自然语言查询问题',
    nlQuestionPlaceholder: '例如：查询本周审批超时的采购单数量',
    externalDbCallout: '严格复用平台只读 NL2SQL 安全检查器与表白名单，禁止任何写操作或平台敏感表访问。',
    scriptLangLabel: '脚本语言',
    scriptContentLabel: '脚本内容',
    scriptPlaceholder: '在隔离沙箱中执行的清洗脚本...',
    codeCallout: '安全红线：代码节点仅允许在隔离沙箱执行；未配置沙箱时将明确报错，绝不在宿主机裸跑。',
    httpMethodLabel: '请求方法',
    httpTimeoutLabel: '超时（秒，≤30）',
    httpUrlLabel: '目标 URL（支持变量插值，内置 SSRF 拦截）',
    httpHeadersLabel: '自定义请求头（Headers，支持变量插值）',
    addHeader: '+ 请求头',
    headerKeyPlaceholder: 'Header 名 (如 Authorization)',
    headerValPlaceholder: 'Header 值 (如 Bearer {{vars.token}})',
    httpBodyLabel: '请求体（Body）',
    branchModeLabel: '分支模式',
    ifElseOption: 'If / Else 二元分支',
    switchOption: 'Switch 多路分支',
    leftExprLabel: '左值表达式',
    operatorLabel: '比较运算符',
    operators: {
      not_empty: '非空 (not_empty)',
      is_empty: '为空 (is_empty)',
      eq: '等于 (eq)',
      neq: '不等于 (neq)',
      contains: '包含 (contains)',
      not_contains: '不包含 (not_contains)',
      gt: '大于 (gt)',
      gte: '大于等于 (gte)',
      lt: '小于 (lt)',
      lte: '小于等于 (lte)',
      regex: '正则匹配 (regex)',
    },
    rightExprLabel: '右值对比',
    switchCasesLabel: 'Switch 分支项',
    addBranch: '+ 分支',
    matchValPlaceholder: '匹配值',
    handlePlaceholder: '端口名 (如 high)',
    loopModeLabel: '循环模式',
    forEachOption: 'For-Each 遍历数组',
    whileOption: 'While 条件循环',
    maxIterLabel: '最大次数（≤50）',
    itemsExprLabel: '遍历集合表达式',
    stepTypeLabel: '单步执行方式',
    stepTypes: {
      tpl: '模板字符串渲染（默认）',
      sub_agent: '调用子智能体 (sub_agent)',
      llm: '调用大模型 (llm)',
      code: '隔离沙箱脚本 (code)',
      variable: '写入运行变量 (variable)',
    },
    itemTplLabel: '单次输出模板（可用 {{vars._loop_index}} / {{vars._loop_item}}）',
    approvalTitleLabel: '审批单标题',
    approvalRolesLabel: '允许审批的角色（留空默认仅管理员 Admin / Owner）',
    approvalRolesPlaceholder: '默认仅管理员可审批',
    roleOwner: '工作区所有者 (owner)',
    roleAdmin: '部门/公司管理员 (admin)',
    roleContributor: '正式成员 (contributor)',
    approverUsersLabel: '指定审批人（优先级高于角色，严禁发起人自审）',
    approverUsersPlaceholder: '选择或输入指定审批成员',
    approvalPromptLabel: '审批指引说明',
    approvalSummaryLabel: '待审材料摘要（支持插值）',
    approvalCallout: '执行到此节点将自动持久化暂停（waiting_approval），审批人点击批准/驳回后自动续跑下游分支。',
    subAgentLabel: '目标子智能体（仅限本租户可见）',
    subAgentPlaceholder: '选择专属子智能体',
    subAgentPromptLabel: '委派任务指令',
    varListLabel: '变量赋值清单（写入 vars.*）',
    addVar: '+ 变量',
    varModeSet: '覆盖 (set)',
    varModeAppend: '拼接 (append)',
    varModeIncr: '累加 (increment)',
    valExprPlaceholder: '值或 {{表达式}}',
    outputMapLabel: '最终输出字段映射',
    outputKeyPlaceholder: '输出键名',
    outputExprPlaceholder: '取值表达式 (如 {{llm_1.text}})',
  },
  runDrawer: {
    header: '试运行与执行追踪',
    tabRun: '试运行与实时状态',
    tabHistory: '运行历史',
    inputTitle: '触发入参',
    jsonInputLabel: 'JSON 入参',
    readOnlyHint: '当前账号无运行权限，仅可查看本人或被授权的历史运行轨迹。',
    startBtn: '立即运行工作流',
    cancelBtn: '取消运行',
    statusPrefix: '状态：',
    approvalFallbackTitle: '人工审批节点',
    approvalFallbackPrompt: '请审批是否继续执行下游节点。',
    selfApprovalBlockedHint: '四眼原则：本次运行由您本人发起，不可自审，请由管理员或指定审批人处理。',
    commentPlaceholder: '填写审批意见（选填）',
    approveBtn: '批准并续跑',
    rejectBtn: '驳回',
    traceTitle: '节点执行轨迹',
    viewNodeJson: '查看节点输出 JSON',
    finalOutputTitle: '最终输出',
    recentRuns: '最近运行记录',
    refresh: '刷新',
    emptyHistory: '暂无运行记录，请先保存并试运行一次。',
    statuses: {
      pending: '排队中',
      running: '运行中',
      waiting_approval: '待人工审批',
      completed: '已完成',
      failed: '执行失败',
      skipped: '已跳过',
      cancelled: '已取消',
    },
  },
  card: {
    defaultBranch: '默认 (Default)',
    approveHandle: '批准',
    rejectHandle: '驳回',
    trueHandle: '满足 (True)',
    falseHandle: '否则 (False)',
    durationPrefix: '耗时',
    unconfigured: '未配置',
    statuses: {
      running: '执行中',
      completed: '完成',
      waiting_approval: '待审批',
      failed: '失败',
      skipped: '跳过',
      cancelled: '已取消',
      pending: '等待',
    },
  },
  toasts: {
    cycleBlocked: '检测到回环依赖，已自动拦截该连线（DAG 不允许成环）',
    singleTrigger: '每个工作流仅允许包含 1 个触发器节点',
    edgeDeleted: '已删除选中连线',
    autoLaidOut: '已按 DAG 拓扑层级自动排版',
    validOk: 'DAG 校验通过（共 {count} 个节点，无环路）',
    validFailed: '工作流 DAG 校验未通过',
    nameRequired: '请填写工作流名称',
    saved: '已保存工作流（v{version}）',
    savedRevertedDraft: '已保存修改（v{version}），原已发布工作流已自动退回草稿，请核对后重新发布',
    saveFailed: '保存工作流失败',
    publishedOk: '工作流已发布上线',
    unpublishedOk: '工作流已取消发布',
    publishFailed: '更新发布状态失败',
    secretRotated: '已重新生成 Webhook 密钥',
    secretCopied: '密钥已复制到剪贴板',
    manualCopy: '请手动选中复制',
    tplLoaded: '已载入模板「{name}」，可直接保存或试运行',
    loadFailed: '加载工作流失败',
    deleted: '已删除「{name}」',
    deleteFailed: '删除工作流失败',
    copiedVar: '已复制变量 {expr}',
    saveFirst: '请先保存工作流后再试运行',
    runFailed: '启动工作流运行失败',
    cancelSent: '已发送取消指令',
    approvedOk: '已批准并续跑下游节点',
    rejectedOk: '已驳回该审批节点',
    actionFailed: '操作失败',
    untitledWorkflow: '未命名工作流',
    newWorkflow: '新 Agent 工作流',
  },
}

const EN_US: WorkflowStudioCopy = {
  topbar: {
    backOffice: 'Back to Office',
    workflowList: 'Workflows',
    createFromTemplate: 'From Template',
    namePlaceholder: 'Workflow name...',
    published: 'Published',
    draft: 'Draft',
    unsaved: 'Unsaved',
    readOnlyBadge: 'Read-only',
    readOnlyOwnerHint: 'Only the workflow creator or a workspace admin can edit this workflow',
    undo: 'Undo',
    redo: 'Redo',
    autoLayout: 'Auto Layout',
    validate: 'Validate DAG',
    save: 'Save',
    saveTipEditable: 'Save workflow draft',
    saveTipReadOnly: 'Only the workflow creator or an admin can save changes',
    publish: 'Publish',
    unpublish: 'Unpublish',
    publishTipAdmin: 'Publishing enables assistant tool & webhook triggers',
    publishTipNonAdmin: 'Only workspace admins can publish or unpublish workflows',
    testRun: 'Test Run',
    runHistory: 'Run History',
    deleteSelectedEdge: 'Delete Selected Edge',
  },
  categories: {
    trigger: 'Entry & Output',
    ai: 'AI & Sub-Agents',
    data: 'Knowledge & Data',
    logic: 'Control & Approval',
    action: 'Integrations & Compute',
  },
  nodes: {
    trigger: { label: 'Trigger', shortDesc: 'Manual / Cron / Webhook entry' },
    output: { label: 'Output', shortDesc: 'Collect and return final outputs' },
    llm: { label: 'LLM Call', shortDesc: 'Prompt generation, summary, or JSON' },
    sub_agent: { label: 'Sub-Agent', shortDesc: 'Delegate task to a scoped agent' },
    kb_retrieval: { label: 'KB Retrieval', shortDesc: 'Permission-gated hybrid KB search' },
    external_db: { label: 'External DB', shortDesc: 'Read-only NL2SQL query on OA/ERP' },
    variable: { label: 'Variables', shortDesc: 'Read/write shared vars.* state' },
    condition: { label: 'Condition', shortDesc: 'If/Else or Switch routing' },
    loop: { label: 'Bounded Loop', shortDesc: 'For-Each / While (max 50)' },
    human_approval: { label: 'Human Approval', shortDesc: 'Durable pause until approved/rejected' },
    http_request: { label: 'HTTP Request', shortDesc: 'SSRF-guarded external API call' },
    code: { label: 'Sandbox Code', shortDesc: 'Isolated sandbox script execution' },
  },
  overview: {
    paletteTitle: 'Nodes',
    title: 'Workflow Overview',
    descLabel: 'Description',
    descPlaceholder: 'Describe the goal, trigger conditions, and usage of this workflow...',
    nodeCount: 'Nodes',
    edgeCount: 'Edges',
    publishStatus: 'Publish Status',
    publishedHint: 'Published: the assistant can discover and invoke this workflow via run_agent_workflow.',
    rotateSecret: 'Rotate Webhook Secret',
    guideTitle: 'Quick Tips',
    guides: [
      'Click any node on the canvas to configure prompts, KBs, branches, or approval gates.',
      'Drag from a right handle to a left handle to connect; click an edge and press Delete to remove it.',
      'Use Test Run to stream live SSE node highlights and test human approval resumption.',
    ],
    latestRun: 'Latest Run',
    clearOverlay: 'Clear Overlay',
    validationBanner: 'Validation found {count} issue(s): {message}',
    close: 'Dismiss',
  },
  drawers: {
    listHeader: 'Workspace Workflows',
    newBlank: 'New Blank Workflow',
    newFromTemplate: 'New from Template',
    emptyList: 'No workflows saved in this workspace yet. Start from a template.',
    noDesc: 'No description',
    nodesUnit: 'nodes',
    delete: 'Delete',
    tplHeader: 'Starter Workflow Templates',
    useTemplate: 'Use Template',
    secretHeader: 'Webhook Secret (Shown Once)',
    secretConfirm: 'I Have Saved It',
    secretHint: 'Include header X-Workflow-Secret when calling this webhook:',
    copySecret: 'Copy Secret',
    unsavedConfirm: 'You have unsaved canvas changes. Discard changes and continue?',
    savePublishedConfirm: 'This workflow is currently Published. Saving edits will revert it to Draft until an admin re-publishes it. Save anyway?',
  },
  inspector: {
    deleteNode: 'Delete',
    readOnlyNote: 'Read-only mode: only the workflow creator or an admin can edit node settings.',
    nodeName: 'Node Name',
    nodeNamePlaceholder: 'Enter node name',
    upstreamVars: 'Upstream Variables (click to copy)',
    addField: '+ Field',
    remove: 'Remove',
    triggerMode: 'Trigger Type',
    triggerOptions: {
      manual: 'Manual / Assistant (manual)',
      scheduled: 'Scheduled Cron (scheduled)',
      webhook: 'External Webhook (webhook)',
      event: 'Event Driven (event)',
    },
    cronLabel: 'Cron Expression (5 or 6 fields)',
    timezoneLabel: 'Timezone',
    webhookCallout: 'Publishing generates a dedicated X-Workflow-Secret for external POST calls.',
    inputSchema: 'Input Parameters',
    keyPlaceholder: 'Field key (e.g. query)',
    labelPlaceholder: 'Display label',
    defaultPlaceholder: 'Default test value',
    modelLabel: 'Chat Model (leave empty for workspace default)',
    modelPlaceholder: 'Follow workspace default model (recommended)',
    sysPromptLabel: 'System Prompt',
    sysPromptPlaceholder: 'Define role and output format...',
    userPromptLabel: 'User Prompt (supports {{var}} interpolation)',
    userPromptPlaceholder: 'e.g. Summarize {{input.query}} using {{kb_1.context_text}}',
    temperatureLabel: 'Temperature (0–2)',
    jsonModeLabel: 'JSON Mode',
    queryLabel: 'Search Query (supports interpolation)',
    targetKbLabel: 'Target Knowledge Bases (empty = readable KBs)',
    targetKbPlaceholder: 'Select accessible knowledge bases',
    topKLabel: 'Top-K (1–30)',
    thresholdLabel: 'Score Threshold',
    datasourceLabel: 'External Data Source (empty = auto-match enabled DB)',
    datasourcePlaceholder: 'Auto-match enabled data source',
    nlQuestionLabel: 'Natural Language Question',
    nlQuestionPlaceholder: 'e.g. Count overdue purchase orders this week',
    externalDbCallout: 'Uses the read-only NL2SQL checker and table allowlist; write queries are blocked.',
    scriptLangLabel: 'Language',
    scriptContentLabel: 'Script Code',
    scriptPlaceholder: 'Data transformation script running in isolated sandbox...',
    codeCallout: 'Security rule: runs strictly inside an isolated sandbox; host execution is forbidden.',
    httpMethodLabel: 'HTTP Method',
    httpTimeoutLabel: 'Timeout (sec, ≤30)',
    httpUrlLabel: 'Target URL (SSRF protected)',
    httpHeadersLabel: 'Custom Headers (supports interpolation)',
    addHeader: '+ Header',
    headerKeyPlaceholder: 'Header name (e.g. Authorization)',
    headerValPlaceholder: 'Header value (e.g. Bearer {{vars.token}})',
    httpBodyLabel: 'Request Body',
    branchModeLabel: 'Branch Mode',
    ifElseOption: 'If / Else Binary',
    switchOption: 'Switch Multi-Branch',
    leftExprLabel: 'Left Expression',
    operatorLabel: 'Operator',
    operators: {
      not_empty: 'Not Empty (not_empty)',
      is_empty: 'Is Empty (is_empty)',
      eq: 'Equals (eq)',
      neq: 'Not Equals (neq)',
      contains: 'Contains (contains)',
      not_contains: 'Not Contains (not_contains)',
      gt: 'Greater Than (gt)',
      gte: 'Greater or Equal (gte)',
      lt: 'Less Than (lt)',
      lte: 'Less or Equal (lte)',
      regex: 'Regex Match (regex)',
    },
    rightExprLabel: 'Right Value',
    switchCasesLabel: 'Switch Cases',
    addBranch: '+ Case',
    matchValPlaceholder: 'Match value',
    handlePlaceholder: 'Handle ID (e.g. high)',
    loopModeLabel: 'Loop Mode',
    forEachOption: 'For-Each Array',
    whileOption: 'While Condition',
    maxIterLabel: 'Max Iterations (≤50)',
    itemsExprLabel: 'Items Expression',
    stepTypeLabel: 'Step Execution Mode',
    stepTypes: {
      tpl: 'Template Rendering (default)',
      sub_agent: 'Invoke Sub-Agent (sub_agent)',
      llm: 'Invoke LLM (llm)',
      code: 'Sandbox Script (code)',
      variable: 'Mutate Variables (variable)',
    },
    itemTplLabel: 'Item Template ({{vars._loop_index}} / {{vars._loop_item}})',
    approvalTitleLabel: 'Approval Title',
    approvalRolesLabel: 'Allowed Approver Roles (empty = Admin / Owner)',
    approvalRolesPlaceholder: 'Admins & Owners by default',
    roleOwner: 'Workspace Owner (owner)',
    roleAdmin: 'Admin (admin)',
    roleContributor: 'Contributor (contributor)',
    approverUsersLabel: 'Designated Approvers (overrides roles; no self-approval)',
    approverUsersPlaceholder: 'Select designated approvers',
    approvalPromptLabel: 'Approval Instructions',
    approvalSummaryLabel: 'Material Summary (supports interpolation)',
    approvalCallout: 'Pauses durably (waiting_approval) until an authorized approver approves or rejects.',
    subAgentLabel: 'Target Sub-Agent (same workspace)',
    subAgentPlaceholder: 'Select sub-agent',
    subAgentPromptLabel: 'Task Prompt',
    varListLabel: 'Variable Assignments (vars.*)',
    addVar: '+ Variable',
    varModeSet: 'Set (set)',
    varModeAppend: 'Append (append)',
    varModeIncr: 'Increment (increment)',
    valExprPlaceholder: 'Value or {{expr}}',
    outputMapLabel: 'Output Field Mappings',
    outputKeyPlaceholder: 'Output key',
    outputExprPlaceholder: 'Expression (e.g. {{llm_1.text}})',
  },
  runDrawer: {
    header: 'Test Run & Execution Trace',
    tabRun: 'Live Run',
    tabHistory: 'Run History',
    inputTitle: 'Trigger Inputs',
    jsonInputLabel: 'JSON Payload',
    readOnlyHint: 'Read-only access: you can inspect authorized run history but cannot start runs.',
    startBtn: 'Run Workflow Now',
    cancelBtn: 'Cancel Run',
    statusPrefix: 'Status: ',
    approvalFallbackTitle: 'Human Approval Gate',
    approvalFallbackPrompt: 'Review and approve or reject downstream execution.',
    selfApprovalBlockedHint: 'Four-eyes rule: you initiated this run and cannot self-approve it.',
    commentPlaceholder: 'Optional review comment',
    approveBtn: 'Approve & Resume',
    rejectBtn: 'Reject',
    traceTitle: 'Node Execution Trace',
    viewNodeJson: 'View Node Output JSON',
    finalOutputTitle: 'Final Output',
    recentRuns: 'Recent Runs',
    refresh: 'Refresh',
    emptyHistory: 'No runs yet. Save and run the workflow once.',
    statuses: {
      pending: 'Pending',
      running: 'Running',
      waiting_approval: 'Waiting Approval',
      completed: 'Completed',
      failed: 'Failed',
      skipped: 'Skipped',
      cancelled: 'Cancelled',
    },
  },
  card: {
    defaultBranch: 'Default',
    approveHandle: 'Approved',
    rejectHandle: 'Rejected',
    trueHandle: 'True',
    falseHandle: 'False',
    durationPrefix: 'Time',
    unconfigured: 'Unset',
    statuses: {
      running: 'Running',
      completed: 'Done',
      waiting_approval: 'Approval',
      failed: 'Failed',
      skipped: 'Skipped',
      cancelled: 'Cancelled',
      pending: 'Pending',
    },
  },
  toasts: {
    cycleBlocked: 'Cycle detected and blocked (DAG cannot contain loops)',
    singleTrigger: 'Only one Trigger node is allowed per workflow',
    edgeDeleted: 'Selected edge deleted',
    autoLaidOut: 'Auto-arranged by DAG topological layers',
    validOk: 'DAG valid ({count} nodes, cycle-free)',
    validFailed: 'Workflow DAG validation failed',
    nameRequired: 'Please enter a workflow name',
    saved: 'Workflow saved (v{version})',
    savedRevertedDraft: 'Saved (v{version}). Published workflow reverted to Draft until re-published.',
    saveFailed: 'Failed to save workflow',
    publishedOk: 'Workflow published',
    unpublishedOk: 'Workflow unpublished',
    publishFailed: 'Failed to update publish status',
    secretRotated: 'Webhook secret rotated',
    secretCopied: 'Secret copied to clipboard',
    manualCopy: 'Please select and copy manually',
    tplLoaded: 'Loaded template "{name}"',
    loadFailed: 'Failed to load workflow',
    deleted: 'Deleted "{name}"',
    deleteFailed: 'Failed to delete workflow',
    copiedVar: 'Copied {expr}',
    saveFirst: 'Please save the workflow before running',
    runFailed: 'Failed to start workflow run',
    cancelSent: 'Cancellation requested',
    approvedOk: 'Approved and resumed downstream nodes',
    rejectedOk: 'Approval rejected',
    actionFailed: 'Operation failed',
    untitledWorkflow: 'Untitled Workflow',
    newWorkflow: 'New Agent Workflow',
  },
}

const ZH_TW: WorkflowStudioCopy = {
  ...ZH_CN,
  topbar: {
    ...ZH_CN.topbar,
    backOffice: '返回辦公室',
    workflowList: '工作流列表',
    createFromTemplate: '從範本建立',
    namePlaceholder: '輸入工作流名稱...',
    published: '已發佈',
    unsaved: '未儲存',
    readOnlyBadge: '唯讀預覽',
    readOnlyOwnerHint: '僅工作流建立者或空間管理員可編輯此工作流',
    undo: '復原 (Undo)',
    autoLayout: '自動佈局',
    validate: '檢查連線',
    save: '儲存',
    saveTipEditable: '儲存目前工作流草稿',
    saveTipReadOnly: '僅工作流建立者或管理員可儲存修改',
    publish: '發佈',
    unpublish: '下線',
    testRun: '試運行',
    runHistory: '運行記錄',
    deleteSelectedEdge: '刪除選取連線',
  },
  runDrawer: {
    ...ZH_CN.runDrawer,
    header: '試運行與執行追蹤',
    selfApprovalBlockedHint: '四眼原則：本次運行由您本人發起，不可自審，請由管理員或指定審批人處理。',
    approveBtn: '核准並續跑',
    rejectBtn: '駁回',
  },
}

const JA_JP: WorkflowStudioCopy = {
  ...EN_US,
  topbar: {
    ...EN_US.topbar,
    backOffice: 'オフィスへ戻る',
    workflowList: 'ワークフロー一覧',
    createFromTemplate: 'テンプレートから作成',
    published: '公開中',
    draft: '下書き',
    unsaved: '未保存',
    readOnlyBadge: '閲覧のみ',
    autoLayout: '自動整列',
    validate: '接続チェック',
    save: '保存',
    publish: '公開',
    unpublish: '非公開',
    testRun: 'テスト実行',
    runHistory: '実行履歴',
    deleteSelectedEdge: '選択した線を削除',
  },
  runDrawer: {
    ...EN_US.runDrawer,
    header: 'テスト実行とトレース',
    startBtn: '今すぐ実行',
    cancelBtn: 'キャンセル',
    approveBtn: '承認して再開',
    rejectBtn: '却下',
  },
}

const KO_KR: WorkflowStudioCopy = {
  ...EN_US,
  topbar: {
    ...EN_US.topbar,
    backOffice: '오피스로 돌아가기',
    workflowList: '워크플로 목록',
    createFromTemplate: '템플릿으로 생성',
    published: '배포됨',
    draft: '초안',
    unsaved: '미저장',
    readOnlyBadge: '읽기 전용',
    autoLayout: '자동 정렬',
    validate: '연결 검사',
    save: '저장',
    publish: '배포',
    unpublish: '배포 중지',
    testRun: '테스트 실행',
    runHistory: '실행 기록',
    deleteSelectedEdge: '선택 연결선 삭제',
  },
  runDrawer: {
    ...EN_US.runDrawer,
    header: '테스트 실행 및 추적',
    startBtn: '지금 실행',
    cancelBtn: '실행 취소',
    approveBtn: '승인 및 재개',
    rejectBtn: '반려',
  },
}

const RU_RU: WorkflowStudioCopy = {
  ...EN_US,
  topbar: {
    ...EN_US.topbar,
    backOffice: 'В офис',
    workflowList: 'Процессы',
    createFromTemplate: 'Из шаблона',
    published: 'Опубликован',
    draft: 'Черновик',
    unsaved: 'Не сохранено',
    readOnlyBadge: 'Только чтение',
    autoLayout: 'Авторазметка',
    validate: 'Проверить граф',
    save: 'Сохранить',
    publish: 'Опубликовать',
    unpublish: 'Снять с публикации',
    testRun: 'Тестовый запуск',
    runHistory: 'История запусков',
    deleteSelectedEdge: 'Удалить связь',
  },
  runDrawer: {
    ...EN_US.runDrawer,
    header: 'Тестовый запуск и трассировка',
    startBtn: 'Запустить сейчас',
    cancelBtn: 'Отменить',
    approveBtn: 'Одобрить и продолжить',
    rejectBtn: 'Отклонить',
  },
}

const WORKFLOW_COPY_BUNDLES: Record<BrandLocale, WorkflowStudioCopy> = {
  'zh-CN': ZH_CN,
  'zh-TW': ZH_TW,
  'en-US': EN_US,
  'ja-JP': JA_JP,
  'ko-KR': KO_KR,
  'ru-RU': RU_RU,
}

export function getWorkflowStudioCopy(locale: string): WorkflowStudioCopy {
  if ((BRAND_LOCALES as readonly string[]).includes(locale)) {
    return WORKFLOW_COPY_BUNDLES[locale as BrandLocale]
  }
  if (locale.startsWith('zh-TW') || locale.startsWith('zh-HK')) return ZH_TW
  if (locale.startsWith('zh')) return ZH_CN
  if (locale.startsWith('ja')) return JA_JP
  if (locale.startsWith('ko')) return KO_KR
  if (locale.startsWith('ru')) return RU_RU
  return EN_US
}

export function formatWfText(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}
