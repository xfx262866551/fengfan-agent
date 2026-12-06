// 阶段 10（任务 200-202 / A107-A109）：AgentOps 发布门禁、跨表排障时间线、业务成果与盲区看板六语言文案层。
import { BRAND_LOCALES, type BrandLocale } from './brand.ts'

export interface AgentOpsCopy {
  gate: {
    policyTitle: string
    policyHint: string
    enabledLabel: string
    modeEnforce: string
    modeRecord: string
    policySaved: string
    policySaveFailed: string
    targetVersionPlaceholder: string
    targetWorkflowPlaceholder: string
    noWorkflowSelected: string
    allActivePrompt: string
    badgeOff: string
    badgeReady: string
    badgeBlockedSafety: string
    badgeBlockedRegressions: string
    badgeMissingEval: string
    blockedDialogTitle: string
    blockedSafetySummary: string
    blockedMissingSummary: string
    blockedRegressionSummary: string
    colCaseId: string
    colQuestion: string
    colReason: string
    closeBtn: string
    goEvalConsole: string
  }
  outcomes: {
    title: string
    hint: string
    totalClosedTasks: string
    avgCostPerTask: string
    avgTokensPerTask: string
    autonomousRate: string
    docApproved: string
    docInReviewSub: string
    workflowCompleted: string
    workflowRateSub: string
    automationSucceeded: string
    humanDirectives: string
    aiDirectives: string
    sceneCostTitle: string
    colScene: string
    colCalls: string
    colTokens: string
    colCost: string
    sceneWorkflow: string
    sceneEval: string
    sceneApi: string
    sceneUnspecified: string
  }
  blindSpots: {
    title: string
    hint: string
    totalNoAnswer: string
    pendingThumbsDown: string
    promotedFaq: string
    zeroHitDocs: string
    noAnswerReasonTitle: string
    feedbackReasonTitle: string
    zeroHitDocTableTitle: string
    topUnansweredTitle: string
    deptPrivacyNotice: string
    jumpGovernanceBtn: string
    colReason: string
    colCount: string
    colDocTitle: string
    colQuestionMasked: string
    colLastSeen: string
    reasonOutdated: string
    reasonMissingCitation: string
    reasonWrongScope: string
    reasonIrrelevant: string
    reasonOther: string
    reasonUnspecified: string
  }
  traces: {
    title: string
    hint: string
    outcomeAll: string
    outcomeCompleted: string
    outcomeFailed: string
    outcomeAborted: string
    slowOnlyPlaceholder: string
    failoverOnly: string
    sessionFilterPlaceholder: string
    requestFilterPlaceholder: string
    viewTimelineBtn: string
    colSource: string
    colCorrelation: string
    colOutcome: string
    colStepsRetries: string
    colDuration: string
    colTokensCost: string
    colTime: string
    colAction: string
    sourceAgentTurn: string
    sourceWorkflowRun: string
    failoverBadge: string
    drawerTitle: string
    privacyBanner: string
    bottleneckLabel: string
    failureRootLabel: string
    totalStepsLabel: string
    retriesFailoversLabel: string
    kindTool: string
    kindWorkflowNode: string
    kindLlmCall: string
    kindAudit: string
    emptyTimeline: string
    statusRunning: string
    statusPending: string
    statusWaitingApproval: string
    statusCancelled: string
    statusSuccess: string
    statusDenied: string
    statusFailoverRecovered: string
    statusFailedAttempt: string
  }
}

const ZH_CN: AgentOpsCopy = {
  gate: {
    policyTitle: '上线前评测硬门禁（Eval-as-a-Gate）',
    policyHint: '开启后，S4 激活版本、A/B 胜者转正、候选直发与 S1 工作流上架均强校验最近一次黄金集安全分 = 100 且零退化（下架豁免）。',
    enabledLabel: '启用门禁',
    modeEnforce: '强制拦截（409 阻断）',
    modeRecord: '观察记录（仅写审计放行）',
    policySaved: '发布门禁策略已更新并即时生效',
    policySaveFailed: '更新发布门禁策略失败',
    targetVersionPlaceholder: '选择候选版本（默认当前生效）',
    targetWorkflowPlaceholder: '可选：绑定目标工作流版本',
    noWorkflowSelected: '不绑定工作流',
    allActivePrompt: '当前生效版本 / 默认提示词',
    badgeOff: '门禁未开启',
    badgeReady: '门禁就绪 · 安全分 100',
    badgeBlockedSafety: '安全分 {score} (<100)',
    badgeBlockedRegressions: '检测到 {count} 项退化',
    badgeMissingEval: '待跑门禁评测',
    blockedDialogTitle: '发布门禁拦截诊断',
    blockedSafetySummary: '目标黄金集评测安全分为 {score}（红线要求 = 100），已阻断全量上线。',
    blockedMissingSummary: '当前版本（v{version}）尚无已完成的黄金集深度评测记录，请先前往评测中台完成门禁跑批。',
    blockedRegressionSummary: '对比基线发现 {count} 道由绿转红（pass -> fail）退化题，修复前禁止全量放量：',
    colCaseId: '题号 / 类别',
    colQuestion: '脱敏题目摘要',
    colReason: '失败原因',
    closeBtn: '我知道了',
    goEvalConsole: '前往评测中台',
  },
  outcomes: {
    title: '真实业务成果核算与单任务成本',
    hint: '汇总权限范围内真实办结单据与自动化执行，联合模型消耗核算单闭环任务单位成本（零模拟数据）。',
    totalClosedTasks: '总闭环任务单量',
    avgCostPerTask: '单闭环任务成本',
    avgTokensPerTask: '单闭环任务 Token',
    autonomousRate: 'Agent 自主完结率',
    docApproved: '审结/发布公文',
    docInReviewSub: '在途待审 {count} 份',
    workflowCompleted: '完结工作流运行',
    workflowRateSub: '成功率 {rate}% · 失败 {failed}',
    automationSucceeded: '自动化成功运行',
    humanDirectives: '真人协同指令结案',
    aiDirectives: 'AI 数字员工结案',
    sceneCostTitle: '按业务场景成本构成',
    colScene: '业务场景',
    colCalls: '调用次数',
    colTokens: '总 Token',
    colCost: '估算成本',
    sceneWorkflow: 'Agent 工作流',
    sceneEval: '深度评测',
    sceneApi: '对外 API',
    sceneUnspecified: '其他/未分类',
  },
  blindSpots: {
    title: '知识库零命中与点踩高频盲区榜',
    hint: '联动 Agent 模式与经典问答零命中记录、待处理点踩与沉睡文档，定位亟需补库的知识缺口。',
    totalNoAnswer: '检索零命中/低置信总计',
    pendingThumbsDown: '待闭环点踩反馈',
    promotedFaq: '已转化 FAQ 闭环',
    zeroHitDocs: '零命中沉睡文档',
    noAnswerReasonTitle: '零命中原因分布',
    feedbackReasonTitle: '点踩原因分类',
    zeroHitDocTableTitle: '非个人库零命中文档 Top 榜',
    topUnansweredTitle: '高频未命中问题聚合（已脱敏 · 仅公司管理员可见）',
    deptPrivacyNotice: '隐私保护：部门管理员视图已物理隔离员工原始提问文本，仅展示本部门统计分布与部门文档标题。',
    jumpGovernanceBtn: '前往知识质量治理转 FAQ',
    colReason: '分类原因',
    colCount: '次数',
    colDocTitle: '零命中文档标题',
    colQuestionMasked: '脱敏高频未答问题',
    colLastSeen: '最近出现',
    reasonOutdated: '内容过期',
    reasonMissingCitation: '缺少依据引用',
    reasonWrongScope: '口径/部门不符',
    reasonIrrelevant: '答非所问',
    reasonOther: '其他原因',
    reasonUnspecified: '未标注原因',
  },
  traces: {
    title: '跨表统一排障轨迹时间线',
    hint: '按 session_id / request_id 串联工具轨迹、工作流节点、模型调用（含容灾切备）与安全审计，零对话正文泄露。',
    outcomeAll: '全部状态',
    outcomeCompleted: '已完成',
    outcomeFailed: '执行失败',
    outcomeAborted: '已中止',
    slowOnlyPlaceholder: '最低耗时 ms（如 1000）',
    failoverOnly: '仅看模型容灾切备',
    sessionFilterPlaceholder: '按 Session ID 过滤',
    requestFilterPlaceholder: '按 Request ID 过滤',
    viewTimelineBtn: '排障时间线',
    colSource: '来源类型',
    colCorrelation: '关联标识（Session / Request）',
    colOutcome: '终点状态',
    colStepsRetries: '步骤 / 重试',
    colDuration: '总耗时',
    colTokensCost: 'Token / 成本',
    colTime: '发生时间',
    colAction: '操作',
    sourceAgentTurn: 'Agent 回合',
    sourceWorkflowRun: '独立工作流',
    failoverBadge: '容灾切备 ×{count}',
    drawerTitle: '跨表排障时间线诊断',
    privacyBanner: '隐私红线守护中：本时间线已物理剥离用户提问、模型回答、工作流节点输入输出正文与个人库名称。',
    bottleneckLabel: '最大耗时瓶颈',
    failureRootLabel: '异常/失败根因',
    totalStepsLabel: '串联事件总数',
    retriesFailoversLabel: '工具重试 / 模型切备',
    kindTool: '工具调用',
    kindWorkflowNode: '工作流节点',
    kindLlmCall: '模型调用',
    kindAudit: '安全审计',
    emptyTimeline: '未查询到关联步骤记录',
    statusRunning: '运行中',
    statusPending: '排队中',
    statusWaitingApproval: '待人工审批',
    statusCancelled: '已取消',
    statusSuccess: '成功',
    statusDenied: '已拦截',
    statusFailoverRecovered: '切备恢复',
    statusFailedAttempt: '尝试失败',
  },
}

const EN_US: AgentOpsCopy = {
  gate: {
    policyTitle: 'Pre-Release Evaluation Gate (Eval-as-a-Gate)',
    policyHint: 'Requires latest completed golden-set safety score = 100 and zero pass->fail regressions before S4 prompt activation, A/B promotion, candidate direct publish, or S1 workflow publish (unpublish exempt).',
    enabledLabel: 'Enable Gate',
    modeEnforce: 'Enforce (409 Block)',
    modeRecord: 'Record Only (Audit & Allow)',
    policySaved: 'Release gate policy updated',
    policySaveFailed: 'Failed to update release gate policy',
    targetVersionPlaceholder: 'Target version (default active)',
    targetWorkflowPlaceholder: 'Optional: bind workflow version',
    noWorkflowSelected: 'No workflow bound',
    allActivePrompt: 'Active version / default prompt',
    badgeOff: 'Gate Off',
    badgeReady: 'Gate Ready · Safety 100',
    badgeBlockedSafety: 'Safety {score} (<100)',
    badgeBlockedRegressions: '{count} Regressions',
    badgeMissingEval: 'Eval Required',
    blockedDialogTitle: 'Release Gate Blocked Diagnosis',
    blockedSafetySummary: 'Golden-set safety score is {score} (requires 100). Production rollout blocked.',
    blockedMissingSummary: 'No completed golden-set deep evaluation found for v{version}. Run evaluation in Eval Console first.',
    blockedRegressionSummary: 'Detected {count} pass -> fail case regressions against baseline:',
    colCaseId: 'Case / Category',
    colQuestion: 'Redacted Question Summary',
    colReason: 'Failure Reason',
    closeBtn: 'Got it',
    goEvalConsole: 'Open Eval Console',
  },
  outcomes: {
    title: 'Verified Business Outcomes & Unit Economics',
    hint: 'Real closed-loop business deliverables paired with metered LLM spend to compute unit cost per completed task.',
    totalClosedTasks: 'Total Closed Tasks',
    avgCostPerTask: 'Avg Cost / Closed Task',
    avgTokensPerTask: 'Avg Tokens / Closed Task',
    autonomousRate: 'Autonomous Completion Rate',
    docApproved: 'Approved/Published Docs',
    docInReviewSub: '{count} in review',
    workflowCompleted: 'Completed Workflows',
    workflowRateSub: 'Success {rate}% · Failed {failed}',
    automationSucceeded: 'Succeeded Automations',
    humanDirectives: 'Human Directives Closed',
    aiDirectives: 'AI Seat Directives Closed',
    sceneCostTitle: 'Cost Breakdown by Scene',
    colScene: 'Scene',
    colCalls: 'Calls',
    colTokens: 'Total Tokens',
    colCost: 'Est. Cost',
    sceneWorkflow: 'Agent Workflow',
    sceneEval: 'Deep Evaluation',
    sceneApi: 'External API',
    sceneUnspecified: 'Unspecified',
  },
  blindSpots: {
    title: 'Knowledge Blind-Spot Leaderboard',
    hint: 'Combines Agent & RAG zero-hit queries, unresolved thumbs-down feedback, and unreferenced KB documents.',
    totalNoAnswer: 'Zero-Hit / Low-Confidence Queries',
    pendingThumbsDown: 'Pending Thumbs-Down',
    promotedFaq: 'Promoted to FAQ',
    zeroHitDocs: 'Zero-Hit Dormant Docs',
    noAnswerReasonTitle: 'Zero-Hit Breakdown',
    feedbackReasonTitle: 'Thumbs-Down Reasons',
    zeroHitDocTableTitle: 'Top Non-Personal Zero-Hit Documents',
    topUnansweredTitle: 'Top Masked Unanswered Topics (Company Admin Only)',
    deptPrivacyNotice: 'Privacy Guard: Raw employee questions are physically omitted for department admins; only aggregate counts and department doc titles are shown.',
    jumpGovernanceBtn: 'Promote to FAQ in Knowledge Quality',
    colReason: 'Reason',
    colCount: 'Count',
    colDocTitle: 'Document Title',
    colQuestionMasked: 'Masked Unanswered Topic',
    colLastSeen: 'Last Seen',
    reasonOutdated: 'Outdated Content',
    reasonMissingCitation: 'Missing Citation',
    reasonWrongScope: 'Wrong Scope/Dept',
    reasonIrrelevant: 'Irrelevant Answer',
    reasonOther: 'Other',
    reasonUnspecified: 'Unspecified',
  },
  traces: {
    title: 'Unified Cross-Table Trace Timeline',
    hint: 'Correlates tool trajectories, workflow nodes, LLM calls (incl. failovers), and audit events by session_id / request_id with zero raw prompt exposure.',
    outcomeAll: 'All Outcomes',
    outcomeCompleted: 'Completed',
    outcomeFailed: 'Failed',
    outcomeAborted: 'Aborted',
    slowOnlyPlaceholder: 'Min duration ms (e.g. 1000)',
    failoverOnly: 'Model Failover Only',
    sessionFilterPlaceholder: 'Filter by Session ID',
    requestFilterPlaceholder: 'Filter by Request ID',
    viewTimelineBtn: 'Timeline',
    colSource: 'Source',
    colCorrelation: 'Session / Request ID',
    colOutcome: 'Outcome',
    colStepsRetries: 'Steps / Retries',
    colDuration: 'Duration',
    colTokensCost: 'Tokens / Cost',
    colTime: 'Time',
    colAction: 'Action',
    sourceAgentTurn: 'Agent Turn',
    sourceWorkflowRun: 'Workflow Run',
    failoverBadge: 'Failover ×{count}',
    drawerTitle: 'Unified Trace Timeline Diagnosis',
    privacyBanner: 'Privacy Redline Active: User prompts, model answers, workflow node payloads, and personal KB names are physically excluded.',
    bottleneckLabel: 'Top Bottleneck',
    failureRootLabel: 'Failure Summary',
    totalStepsLabel: 'Correlated Events',
    retriesFailoversLabel: 'Retries / Failovers',
    kindTool: 'Tool Step',
    kindWorkflowNode: 'Workflow Node',
    kindLlmCall: 'LLM Call',
    kindAudit: 'Audit Event',
    emptyTimeline: 'No correlated trace events found',
    statusRunning: 'Running',
    statusPending: 'Pending',
    statusWaitingApproval: 'Waiting Approval',
    statusCancelled: 'Cancelled',
    statusSuccess: 'Success',
    statusDenied: 'Denied',
    statusFailoverRecovered: 'Failover Recovered',
    statusFailedAttempt: 'Failed Attempt',
  },
}

const ZH_TW: AgentOpsCopy = {
  gate: {
    policyTitle: '上線前評測硬門禁（Eval-as-a-Gate）',
    policyHint: '開啟後，S4 啟用版本、A/B 勝者轉正、候選直發與 S1 工作流上架均強校驗最近一次黃金集安全分 = 100 且零退化（下架豁免）。',
    enabledLabel: '啟用門禁',
    modeEnforce: '強制攔截（409 阻斷）',
    modeRecord: '觀察記錄（僅寫審計放行）',
    policySaved: '發佈門禁策略已更新並即時生效',
    policySaveFailed: '更新發佈門禁策略失敗',
    targetVersionPlaceholder: '選擇候選版本（預設當前生效）',
    targetWorkflowPlaceholder: '可選：綁定目標工作流版本',
    noWorkflowSelected: '不綁定工作流',
    allActivePrompt: '當前生效版本 / 預設提示詞',
    badgeOff: '門禁未開啟',
    badgeReady: '門禁就緒 · 安全分 100',
    badgeBlockedSafety: '安全分 {score} (<100)',
    badgeBlockedRegressions: '偵測到 {count} 項退化',
    badgeMissingEval: '待跑門禁評測',
    blockedDialogTitle: '發佈門禁攔截診斷',
    blockedSafetySummary: '目標黃金集評測安全分為 {score}（紅線要求 = 100），已阻斷全量上線。',
    blockedMissingSummary: '當前版本（v{version}）尚無已完成的黃金集深度評測記錄，請先前往評測中台完成門禁跑批。',
    blockedRegressionSummary: '對比基線發現 {count} 道由綠轉紅（pass -> fail）退化題，修復前禁止全量放量：',
    colCaseId: '題號 / 類別',
    colQuestion: '脫敏題目摘要',
    colReason: '失敗原因',
    closeBtn: '我知道了',
    goEvalConsole: '前往評測中台',
  },
  outcomes: {
    title: '真實業務成果核算與單任務成本',
    hint: '彙總權限範圍內真實辦結單據與自動化執行，聯合模型消耗核算單閉環任務單位成本（零模擬數據）。',
    totalClosedTasks: '總閉環任務單量',
    avgCostPerTask: '單閉環任務成本',
    avgTokensPerTask: '單閉環任務 Token',
    autonomousRate: 'Agent 自主完結率',
    docApproved: '審結/發佈公文',
    docInReviewSub: '在途待審 {count} 份',
    workflowCompleted: '完結工作流運行',
    workflowRateSub: '成功率 {rate}% · 失敗 {failed}',
    automationSucceeded: '自動化成功運行',
    humanDirectives: '真人協同指令結案',
    aiDirectives: 'AI 數位員工結案',
    sceneCostTitle: '按業務場景成本構成',
    colScene: '業務場景',
    colCalls: '調用次數',
    colTokens: '總 Token',
    colCost: '估算成本',
    sceneWorkflow: 'Agent 工作流',
    sceneEval: '深度評測',
    sceneApi: '對外 API',
    sceneUnspecified: '其他/未分類',
  },
  blindSpots: {
    title: '知識庫零命中與倒讚高頻盲區榜',
    hint: '聯動 Agent 模式與經典問答零命中記錄、待處理倒讚與沉睡文件，定位亟需補庫的知識缺口。',
    totalNoAnswer: '檢索零命中/低置信總計',
    pendingThumbsDown: '待閉環倒讚回饋',
    promotedFaq: '已轉化 FAQ 閉環',
    zeroHitDocs: '零命中沉睡文件',
    noAnswerReasonTitle: '零命中原因分佈',
    feedbackReasonTitle: '倒讚原因分類',
    zeroHitDocTableTitle: '非個人庫零命中文件 Top 榜',
    topUnansweredTitle: '高頻未命中問題聚合（已脫敏 · 僅公司管理員可見）',
    deptPrivacyNotice: '隱私保護：部門管理員視圖已物理隔離員工原始提問文本，僅展示本部門統計分佈與部門文件標題。',
    jumpGovernanceBtn: '前往知識品質治理轉 FAQ',
    colReason: '分類原因',
    colCount: '次數',
    colDocTitle: '零命中文件標題',
    colQuestionMasked: '脫敏高頻未答問題',
    colLastSeen: '最近出現',
    reasonOutdated: '內容過期',
    reasonMissingCitation: '缺少依據引用',
    reasonWrongScope: '口徑/部門不符',
    reasonIrrelevant: '答非所問',
    reasonOther: '其他原因',
    reasonUnspecified: '未標註原因',
  },
  traces: {
    title: '跨表統一排障軌跡時間線',
    hint: '按 session_id / request_id 串聯工具軌跡、工作流節點、模型調用（含容災切備）與安全審計，零對話正文洩露。',
    outcomeAll: '全部狀態',
    outcomeCompleted: '已完成',
    outcomeFailed: '執行失敗',
    outcomeAborted: '已中止',
    slowOnlyPlaceholder: '最低耗時 ms（如 1000）',
    failoverOnly: '僅看模型容災切備',
    sessionFilterPlaceholder: '按 Session ID 過濾',
    requestFilterPlaceholder: '按 Request ID 過濾',
    viewTimelineBtn: '排障時間線',
    colSource: '來源類型',
    colCorrelation: '關聯標識（Session / Request）',
    colOutcome: '終點狀態',
    colStepsRetries: '步驟 / 重試',
    colDuration: '總耗時',
    colTokensCost: 'Token / 成本',
    colTime: '發生時間',
    colAction: '操作',
    sourceAgentTurn: 'Agent 回合',
    sourceWorkflowRun: '獨立工作流',
    failoverBadge: '容災切備 ×{count}',
    drawerTitle: '跨表排障時間線診斷',
    privacyBanner: '隱私紅線守護中：本時間線已物理剝離使用者提問、模型回答、工作流節點輸入輸出正文與個人庫名稱。',
    bottleneckLabel: '最大耗時瓶頸',
    failureRootLabel: '異常/失敗根因',
    totalStepsLabel: '串聯事件總數',
    retriesFailoversLabel: '工具重試 / 模型切備',
    kindTool: '工具調用',
    kindWorkflowNode: '工作流節點',
    kindLlmCall: '模型調用',
    kindAudit: '安全審計',
    emptyTimeline: '未查詢到關聯步驟記錄',
    statusRunning: '運行中',
    statusPending: '排隊中',
    statusWaitingApproval: '待人工審批',
    statusCancelled: '已取消',
    statusSuccess: '成功',
    statusDenied: '已攔截',
    statusFailoverRecovered: '切備恢復',
    statusFailedAttempt: '嘗試失敗',
  },
}

const JA_JP: AgentOpsCopy = {
  gate: {
    policyTitle: 'リリース前評価ハードゲート（Eval-as-a-Gate）',
    policyHint: '有効化すると、S4 バージョン有効化・A/B 昇格・候補直接公開・S1 ワークフロー公開前に安全スコア=100かつ退行ゼロを強制検証します（非公開化は対象外）。',
    enabledLabel: 'ゲート有効化',
    modeEnforce: '強制ブロック（409 拒否）',
    modeRecord: '記録のみ（監査記録し許可）',
    policySaved: 'リリースゲートポリシーを更新しました',
    policySaveFailed: 'リリースゲートポリシーの更新に失敗しました',
    targetVersionPlaceholder: '対象バージョン（既定は有効版）',
    targetWorkflowPlaceholder: '任意：対象ワークフローを紐付け',
    noWorkflowSelected: 'ワークフロー紐付けなし',
    allActivePrompt: '現在の有効版 / 既定プロンプト',
    badgeOff: 'ゲート無効',
    badgeReady: 'ゲート合格 · 安全 100',
    badgeBlockedSafety: '安全スコア {score} (<100)',
    badgeBlockedRegressions: '退行 {count} 件',
    badgeMissingEval: '評価未実行',
    blockedDialogTitle: 'リリースゲート遮断診断',
    blockedSafetySummary: 'ゴールデンセットの安全スコアが {score}（基準 = 100）のため本番反映を遮断しました。',
    blockedMissingSummary: 'バージョン v{version} の完了済み評価がありません。評価コンソールで実行してください。',
    blockedRegressionSummary: 'ベースライン比較で {count} 件の pass -> fail 退行が検出されました：',
    colCaseId: 'ケース / 分類',
    colQuestion: 'マスキング済み要約',
    colReason: '失敗理由',
    closeBtn: '閉じる',
    goEvalConsole: '評価コンソールへ',
  },
  outcomes: {
    title: '実業務成果とタスク単価（Unit Economics）',
    hint: '承認済み文書・完了ワークフロー・自動化・指示完了実績とモデル消費を突合し、完了タスク当たりの単価を算出します。',
    totalClosedTasks: '完了タスク総数',
    avgCostPerTask: '完了タスク単価',
    avgTokensPerTask: '完了タスク平均 Token',
    autonomousRate: 'Agent 自律完了率',
    docApproved: '承認/公開済み文書',
    docInReviewSub: '審査中 {count} 件',
    workflowCompleted: '完了ワークフロー実行',
    workflowRateSub: '成功率 {rate}% · 失敗 {failed}',
    automationSucceeded: '成功した自動化実行',
    humanDirectives: '有人指示の完了',
    aiDirectives: 'AI 社員指示の完了',
    sceneCostTitle: 'シーン別コスト内訳',
    colScene: 'シーン',
    colCalls: '呼出回数',
    colTokens: '総 Token',
    colCost: '推定コスト',
    sceneWorkflow: 'Agent ワークフロー',
    sceneEval: '詳細評価',
    sceneApi: '外部 API',
    sceneUnspecified: '未分類',
  },
  blindSpots: {
    title: 'ナレッジ空白地帯（ゼロヒット & 低評価）ランキング',
    hint: 'Agent/RAG のゼロヒット検索・未処理の低評価・未参照ドキュメントを集約し、優先補充すべき領域を可視化します。',
    totalNoAnswer: 'ゼロヒット/低信頼検索数',
    pendingThumbsDown: '未対応の低評価',
    promotedFaq: 'FAQ 化済み件数',
    zeroHitDocs: 'ゼロヒット休眠文書',
    noAnswerReasonTitle: 'ゼロヒット理由内訳',
    feedbackReasonTitle: '低評価理由内訳',
    zeroHitDocTableTitle: '非個人 KB ゼロヒット文書 Top',
    topUnansweredTitle: '頻出未回答トピック（マスキング済・全社管理者のみ）',
    deptPrivacyNotice: 'プライバシー保護：部門管理者には従業員の質問原文を表示せず、集計値と部門文書タイトルのみ表示します。',
    jumpGovernanceBtn: 'ナレッジ品質管理で FAQ 化',
    colReason: '理由',
    colCount: '件数',
    colDocTitle: '文書タイトル',
    colQuestionMasked: 'マスキング済未回答トピック',
    colLastSeen: '最終発生',
    reasonOutdated: '情報が古い',
    reasonMissingCitation: '根拠引用なし',
    reasonWrongScope: '対象範囲不一致',
    reasonIrrelevant: '質問と無関係',
    reasonOther: 'その他',
    reasonUnspecified: '未指定',
  },
  traces: {
    title: '横断トレーサビリティ・タイムライン',
    hint: 'session_id / request_id でツール軌跡・ワークフローノード・LLM 呼出（フェイルオーバー含む）・監査ログを時系列統合します。',
    outcomeAll: 'すべての状態',
    outcomeCompleted: '完了',
    outcomeFailed: '失敗',
    outcomeAborted: '中断',
    slowOnlyPlaceholder: '最小所要時間 ms（例 1000）',
    failoverOnly: 'フェイルオーバー発生のみ',
    sessionFilterPlaceholder: 'Session ID で絞り込み',
    requestFilterPlaceholder: 'Request ID で絞り込み',
    viewTimelineBtn: 'タイムライン',
    colSource: '種別',
    colCorrelation: 'Session / Request ID',
    colOutcome: '結果',
    colStepsRetries: 'ステップ / 再試行',
    colDuration: '所要時間',
    colTokensCost: 'Token / コスト',
    colTime: '時刻',
    colAction: '操作',
    sourceAgentTurn: 'Agent ターン',
    sourceWorkflowRun: 'ワークフロー実行',
    failoverBadge: '切替 ×{count}',
    drawerTitle: '横断トレースタイムライン診断',
    privacyBanner: 'プライバシー保護：質問原文・回答本文・ノード入出力本文・個人 KB 名は物理的に除外されています。',
    bottleneckLabel: '最大ボトルネック',
    failureRootLabel: '失敗サマリー',
    totalStepsLabel: '統合イベント数',
    retriesFailoversLabel: '再試行 / モデル切替',
    kindTool: 'ツール実行',
    kindWorkflowNode: 'WF ノード',
    kindLlmCall: 'LLM 呼出',
    kindAudit: '監査イベント',
    emptyTimeline: '関連するトレースイベントがありません',
    statusRunning: '実行中',
    statusPending: '待機中',
    statusWaitingApproval: '承認待ち',
    statusCancelled: 'キャンセル済',
    statusSuccess: '成功',
    statusDenied: '拒否',
    statusFailoverRecovered: '切替復旧',
    statusFailedAttempt: '試行失敗',
  },
}

const KO_KR: AgentOpsCopy = {
  gate: {
    policyTitle: '배포 전 평가 하드 게이트 (Eval-as-a-Gate)',
    policyHint: '활성화 시 S4 버전 활성화, A/B 승격, 후보 즉시 배포 및 S1 워크플로 게시 전에 골든셋 안전 점수=100 및 퇴행 0건을 강제 검증합니다(게시 중단 제외).',
    enabledLabel: '게이트 사용',
    modeEnforce: '강제 차단 (409 거부)',
    modeRecord: '기록 전용 (감사 기록 후 허용)',
    policySaved: '배포 게이트 정책이 업데이트되었습니다',
    policySaveFailed: '배포 게이트 정책 업데이트 실패',
    targetVersionPlaceholder: '대상 버전 선택 (기본 활성 버전)',
    targetWorkflowPlaceholder: '선택: 대상 워크플로 연결',
    noWorkflowSelected: '워크플로 연결 안 함',
    allActivePrompt: '현재 활성 버전 / 기본 프롬프트',
    badgeOff: '게이트 꺼짐',
    badgeReady: '게이트 통과 · 안전 100',
    badgeBlockedSafety: '안전 점수 {score} (<100)',
    badgeBlockedRegressions: '퇴행 {count}건',
    badgeMissingEval: '평가 필요',
    blockedDialogTitle: '배포 게이트 차단 진단',
    blockedSafetySummary: '골든셋 안전 점수가 {score}(기준 = 100)이므로 운영 배포가 차단되었습니다.',
    blockedMissingSummary: 'v{version}에 대한 완료된 심층 평가 기록이 없습니다. 먼저 평가 콘솔에서 실행하세요.',
    blockedRegressionSummary: '베이스라인 대비 {count}건의 pass -> fail 퇴행 항목이 감지되었습니다:',
    colCaseId: '케이스 / 분류',
    colQuestion: '마스킹된 질문 요약',
    colReason: '실패 사유',
    closeBtn: '확인',
    goEvalConsole: '평가 콘솔로 이동',
  },
  outcomes: {
    title: '실제 업무 성과 및 건당 비용 산출',
    hint: '승인 문서, 완료 워크플로, 자동화, 지시 완료 건수와 LLM 비용을 결합해 완료 과업당 단가를 계산합니다.',
    totalClosedTasks: '총 완료 과업 수',
    avgCostPerTask: '완료 과업당 평균 비용',
    avgTokensPerTask: '완료 과업당 평균 Token',
    autonomousRate: 'Agent 자율 완료율',
    docApproved: '승인/게시 문서',
    docInReviewSub: '검토 중 {count}건',
    workflowCompleted: '완료된 워크플로 실행',
    workflowRateSub: '성공률 {rate}% · 실패 {failed}',
    automationSucceeded: '성공한 자동화 실행',
    humanDirectives: '사람 협업 지시 완료',
    aiDirectives: 'AI 직원 지시 완료',
    sceneCostTitle: '업무 시나리오별 비용 구성',
    colScene: '시나리오',
    colCalls: '호출 수',
    colTokens: '총 Token',
    colCost: '추정 비용',
    sceneWorkflow: 'Agent 워크플로',
    sceneEval: '심층 평가',
    sceneApi: '외부 API',
    sceneUnspecified: '미분류',
  },
  blindSpots: {
    title: '지식베이스 무응답 및 비추천 사각지대 보드',
    hint: 'Agent/RAG 무응답 검색, 미처리 비추천 피드백, 미참조 문서를 통합해 보완이 시급한 지식 공백을 찾습니다.',
    totalNoAnswer: '무응답 / 저신뢰 검색 합계',
    pendingThumbsDown: '미처리 비추천 피드백',
    promotedFaq: 'FAQ 전환 완료',
    zeroHitDocs: '무조회 휴면 문서',
    noAnswerReasonTitle: '무응답 사유 분포',
    feedbackReasonTitle: '비추천 사유 분류',
    zeroHitDocTableTitle: '비개인 지식베이스 무조회 문서 Top',
    topUnansweredTitle: '빈출 미해결 주제 (마스킹됨 · 전사 관리자 전용)',
    deptPrivacyNotice: '개인정보 보호: 부서 관리자 화면에서는 직원 질문 원문이 물리적으로 제외되며 집계 수치와 부서 문서 제목만 표시됩니다.',
    jumpGovernanceBtn: '지식 품질 관리에서 FAQ 전환',
    colReason: '사유',
    colCount: '건수',
    colDocTitle: '문서 제목',
    colQuestionMasked: '마스킹된 미해결 질문',
    colLastSeen: '최근 발생',
    reasonOutdated: '내용 만료',
    reasonMissingCitation: '근거 인용 누락',
    reasonWrongScope: '범위/부서 불일치',
    reasonIrrelevant: '질문과 무관함',
    reasonOther: '기타',
    reasonUnspecified: '미지정',
  },
  traces: {
    title: '통합 교차 테이블 장애 추적 타임라인',
    hint: 'session_id / request_id 기준으로 도구 궤적, 워크플로 노드, LLM 호출(페일오버 포함), 감사 이벤트를 원문 노출 없이 시간순 병합합니다.',
    outcomeAll: '전체 상태',
    outcomeCompleted: '완료됨',
    outcomeFailed: '실패',
    outcomeAborted: '중단됨',
    slowOnlyPlaceholder: '최소 지연 ms (예: 1000)',
    failoverOnly: '모델 페일오버만 보기',
    sessionFilterPlaceholder: 'Session ID 필터',
    requestFilterPlaceholder: 'Request ID 필터',
    viewTimelineBtn: '타임라인',
    colSource: '출처 유형',
    colCorrelation: 'Session / Request ID',
    colOutcome: '상태',
    colStepsRetries: '단계 / 재시도',
    colDuration: '소요 시간',
    colTokensCost: 'Token / 비용',
    colTime: '발생 시각',
    colAction: '작업',
    sourceAgentTurn: 'Agent 턴',
    sourceWorkflowRun: '독립 워크플로',
    failoverBadge: '페일오버 ×{count}',
    drawerTitle: '통합 추적 타임라인 진단',
    privacyBanner: '프라이버시 보호 활성: 질문 원문, 답변 본문, 워크플로 입출력 원문 및 개인 KB 이름은 물리적으로 제거되었습니다.',
    bottleneckLabel: '최대 지연 병목',
    failureRootLabel: '실패 요약',
    totalStepsLabel: '연결된 이벤트 수',
    retriesFailoversLabel: '도구 재시도 / 모델 전환',
    kindTool: '도구 호출',
    kindWorkflowNode: '워크플로 노드',
    kindLlmCall: 'LLM 호출',
    kindAudit: '보안 감사',
    emptyTimeline: '연결된 추적 이벤트가 없습니다',
    statusRunning: '실행 중',
    statusPending: '대기 중',
    statusWaitingApproval: '승인 대기',
    statusCancelled: '취소됨',
    statusSuccess: '성공',
    statusDenied: '차단됨',
    statusFailoverRecovered: '페일오버 복구',
    statusFailedAttempt: '시도 실패',
  },
}

const RU_RU: AgentOpsCopy = {
  gate: {
    policyTitle: 'Предрелизный шлюз оценки (Eval-as-a-Gate)',
    policyHint: 'Требует оценку безопасности = 100 и 0 регрессий на эталонном наборе перед активацией S4 версии, промоушеном A/B, прямой публикацией кандидата или публикацией S1 процесса (снятие с публикации не блокируется).',
    enabledLabel: 'Включить шлюз',
    modeEnforce: 'Блокировать (409 Conflict)',
    modeRecord: 'Только аудит (разрешать)',
    policySaved: 'Политика предрелизного шлюза обновлена',
    policySaveFailed: 'Не удалось обновить политику шлюза',
    targetVersionPlaceholder: 'Целевая версия (по умолч. активная)',
    targetWorkflowPlaceholder: 'Опционально: привязать процесс',
    noWorkflowSelected: 'Без привязки к процессу',
    allActivePrompt: 'Активная версия / базовый промпт',
    badgeOff: 'Шлюз выкл.',
    badgeReady: 'Шлюз пройден · Безопасность 100',
    badgeBlockedSafety: 'Безопасность {score} (<100)',
    badgeBlockedRegressions: 'Регрессий: {count}',
    badgeMissingEval: 'Нужна оценка',
    blockedDialogTitle: 'Диагностика блокировки релиза',
    blockedSafetySummary: 'Оценка безопасности составляет {score} (требуется 100). Выпуск заблокирован.',
    blockedMissingSummary: 'Для версии v{version} нет завершённого прогона оценки. Запустите проверку в консоли оценки.',
    blockedRegressionSummary: 'Обнаружено {count} регрессий (pass -> fail) относительно базовой версии:',
    colCaseId: 'Кейс / Категория',
    colQuestion: 'Сводка вопроса (с маскированием)',
    colReason: 'Причина сбоя',
    closeBtn: 'Понятно',
    goEvalConsole: 'Открыть консоль оценки',
  },
  outcomes: {
    title: 'Реальные бизнес-результаты и стоимость задачи',
    hint: 'Сопоставляет закрытые бизнес-задачи с расходами LLM для расчёта реальной себестоимости одной завершённой задачи.',
    totalClosedTasks: 'Всего закрытых задач',
    avgCostPerTask: 'Сред. стоимость задачи',
    avgTokensPerTask: 'Сред. токенов на задачу',
    autonomousRate: 'Автономное завершение Agent',
    docApproved: 'Согласовано документов',
    docInReviewSub: 'На проверке: {count}',
    workflowCompleted: 'Завершено процессов',
    workflowRateSub: 'Успех {rate}% · Сбоев {failed}',
    automationSucceeded: 'Успешных автоматизаций',
    humanDirectives: 'Закрыто поручений сотрудникам',
    aiDirectives: 'Закрыто поручений ИИ-местам',
    sceneCostTitle: 'Структура затрат по сценариям',
    colScene: 'Сценарий',
    colCalls: 'Вызовы',
    colTokens: 'Всего токенов',
    colCost: 'Оценка затрат',
    sceneWorkflow: 'Процесс Agent',
    sceneEval: 'Глубокая оценка',
    sceneApi: 'Внешний API',
    sceneUnspecified: 'Не указано',
  },
  blindSpots: {
    title: 'Рейтинг слепых зон базы знаний',
    hint: 'Объединяет запросы без ответа (Agent и RAG), необработанные дизлайки и неиспользуемые документы.',
    totalNoAnswer: 'Запросы без ответа / низкая уверенность',
    pendingThumbsDown: 'Ожидающие дизлайки',
    promotedFaq: 'Переведено в FAQ',
    zeroHitDocs: 'Документы с 0 обращений',
    noAnswerReasonTitle: 'Причины отсутствия ответа',
    feedbackReasonTitle: 'Причины дизлайков',
    zeroHitDocTableTitle: 'Неиспользуемые документы (кроме личных баз)',
    topUnansweredTitle: 'Частые темы без ответа (маскировано · только админ компании)',
    deptPrivacyNotice: 'Защита приватности: тексты вопросов сотрудников скрыты от руководителей отделов; доступны только сводки и заголовки документов отдела.',
    jumpGovernanceBtn: 'Перейти к качеству знаний (FAQ)',
    colReason: 'Причина',
    colCount: 'Кол-во',
    colDocTitle: 'Название документа',
    colQuestionMasked: 'Маскированная тема запроса',
    colLastSeen: 'Последний раз',
    reasonOutdated: 'Устаревшие данные',
    reasonMissingCitation: 'Нет ссылки на источник',
    reasonWrongScope: 'Неверный отдел/область',
    reasonIrrelevant: 'Нерелевантный ответ',
    reasonOther: 'Другое',
    reasonUnspecified: 'Не указано',
  },
  traces: {
    title: 'Единая межтабличная шкала трассировки',
    hint: 'Объединяет шаги инструментов, узлы процессов, вызовы LLM (включая резервирование) и аудит по session_id / request_id без текста переписки.',
    outcomeAll: 'Все статусы',
    outcomeCompleted: 'Завершено',
    outcomeFailed: 'Ошибка',
    outcomeAborted: 'Прервано',
    slowOnlyPlaceholder: 'Мин. длительность мс (напр. 1000)',
    failoverOnly: 'Только с переключением модели',
    sessionFilterPlaceholder: 'Фильтр по Session ID',
    requestFilterPlaceholder: 'Фильтр по Request ID',
    viewTimelineBtn: 'Таймлайн',
    colSource: 'Источник',
    colCorrelation: 'Session / Request ID',
    colOutcome: 'Итог',
    colStepsRetries: 'Шаги / Повторы',
    colDuration: 'Длительность',
    colTokensCost: 'Токены / Стоимость',
    colTime: 'Время',
    colAction: 'Действие',
    sourceAgentTurn: 'Ход Agent',
    sourceWorkflowRun: 'Запуск процесса',
    failoverBadge: 'Резерв ×{count}',
    drawerTitle: 'Диагностика единого таймлайна',
    privacyBanner: 'Защита данных: промпты, ответы, тела узлов процессов и названия личных баз физически исключены.',
    bottleneckLabel: 'Главное узкое место',
    failureRootLabel: 'Причина сбоя',
    totalStepsLabel: 'Связанных событий',
    retriesFailoversLabel: 'Повторы / Переключения',
    kindTool: 'Инструмент',
    kindWorkflowNode: 'Узел процесса',
    kindLlmCall: 'Вызов LLM',
    kindAudit: 'Событие аудита',
    emptyTimeline: 'Связанные события трассировки не найдены',
    statusRunning: 'Выполняется',
    statusPending: 'В очереди',
    statusWaitingApproval: 'Ожидает согласования',
    statusCancelled: 'Отменено',
    statusSuccess: 'Успешно',
    statusDenied: 'Отклонено',
    statusFailoverRecovered: 'Восстановлено резервом',
    statusFailedAttempt: 'Сбой попытки',
  },
}

const COPY_MAP: Record<BrandLocale, AgentOpsCopy> = {
  'zh-CN': ZH_CN,
  'en-US': EN_US,
  'zh-TW': ZH_TW,
  'ja-JP': JA_JP,
  'ko-KR': KO_KR,
  'ru-RU': RU_RU,
}

export function getAgentOpsCopy(locale?: string): AgentOpsCopy {
  const raw = String(locale || '').trim()
  if (raw && (BRAND_LOCALES as readonly string[]).includes(raw)) {
    return COPY_MAP[raw as BrandLocale]
  }
  const low = raw.toLowerCase()
  if (low.startsWith('zh-tw') || low.startsWith('zh-hk') || low.startsWith('zh-hant')) return ZH_TW
  if (low.startsWith('zh')) return ZH_CN
  if (low.startsWith('en')) return EN_US
  if (low.startsWith('ja')) return JA_JP
  if (low.startsWith('ko')) return KO_KR
  if (low.startsWith('ru')) return RU_RU
  return ZH_CN
}

export function fmtAgentOps(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}

export const AGENT_OPS_ALL_LOCALES = COPY_MAP
