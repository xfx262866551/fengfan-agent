// S2 / S3 / S4 深度打磨六语言文案层（零上游冲突）。
import { BRAND_LOCALES, type BrandLocale } from './brand.ts'

export interface S2S4PolishCopy {
  promptVersions: {
    abBanner: string
    activeBanner: string
    readOnlyOwnerNote: string
    diffVsActive: string
    hideDiff: string
    expandFull: string
    collapseFull: string
    promoteVariantBtn: string
    promotedOk: string
    loadFailed: string
    emptyPromptWarn: string
    savedSnapshot: string
    saveFailed: string
    activatedOk: string
    activateFailed: string
    abClosedOk: string
    abCloseFailed: string
    abSavedOk: string
    abSaveFailed: string
    invalidControl: string
    invalidVariant: string
    invalidSplit: string
  }
  apiRef: {
    copied: string
    manualCopy: string
  }
  apiKey: {
    agentScopeRequired: string
    agentScopeRequiredHint: string
    agentScopeOptionalFullHint: string
  }
  eval: {
    targetAgentPlaceholder: string
    allDefaultAgent: string
    selfReviewBlocked: string
    showPromptDiff: string
    hidePromptDiff: string
    loadingBaseline: string
    noBaselineHint: string
    prevRunCompare: string
    regressionsLabel: string
    fixesLabel: string
    trajOutcomeAll: string
    trajSearchPlaceholder: string
    trajExpandSteps: string
    trajCollapseSteps: string
    trajRetryTag: string
  }
  drawer: {
    currentTargetLabel: string
    aiSeatSuffix: string
    pendingCountSuffix: string
  }
}

const ZH_CN: S2S4PolishCopy = {
  promptVersions: {
    abBanner: '当前线上提示词由 A/B 实验分流接管（对照组 v{control} vs 实验组 v{variant}）。可点击下方「实验组胜出转正」一键定版，或关闭实验回退至原生效版本。',
    activeBanner: '当前线上生效版本为 v{version}。上方提示词输入框用于编辑新快照草稿，点击「保存快照」并「设为生效」后更新线上提示词。',
    readOnlyOwnerNote: '只读模式：仅该智能体创建者或空间管理员可保存版本、切换生效版本或调整 A/B 分流。',
    diffVsActive: '对比 v{version} 差异',
    hideDiff: '收起差异',
    expandFull: '展开全文',
    collapseFull: '收起长文',
    promoteVariantBtn: '实验组 v{variant} 胜出转正',
    promotedOk: '已结束 A/B 实验并将 v{version} 设为当前线上生效版本',
    loadFailed: '加载提示词版本失败',
    emptyPromptWarn: '请先在上方填写系统提示词内容',
    savedSnapshot: '已保存不可变版本 v{version}',
    saveFailed: '保存版本失败',
    activatedOk: '已切换当前线上生效版本为 v{version}',
    activateFailed: '切换生效版本失败',
    abClosedOk: '已关闭 A/B 实验，恢复使用原生效版本',
    abCloseFailed: '关闭 A/B 实验失败',
    abSavedOk: 'A/B 流量分割已保存（实验组 v{variant} 占 {percent}%）',
    abSaveFailed: '保存 A/B 配置失败',
    invalidControl: '请选择有效的对照组版本',
    invalidVariant: '请选择有效的实验组版本',
    invalidSplit: '分流比例必须在 0% 到 100% 之间',
  },
  apiRef: {
    copied: '已复制到剪贴板',
    manualCopy: '请手动选中复制',
  },
  apiKey: {
    agentScopeRequired: '勾选「对话调用」能力时，必须至少选择 1 个允许访问的智能体',
    agentScopeRequiredHint: '安全规范：受限密钥开启对话能力时必须显式勾选可调用的智能体（不可留空）。',
    agentScopeOptionalFullHint: '可选：全权密钥默认可调用空间内公开智能体；若勾选则进一步限定为所选智能体。',
  },
  eval: {
    targetAgentPlaceholder: '选择评测智能体（默认内置问答基线）',
    allDefaultAgent: '默认工作区问答基线',
    selfReviewBlocked: '四眼原则：您是该候选提示词的提交人，需由其他管理员审核批准。',
    showPromptDiff: '对比线上提示词差异',
    hidePromptDiff: '收起差异对比',
    loadingBaseline: '正在加载线上基线提示词…',
    noBaselineHint: '该智能体暂无历史版本快照，以下展示完整候选文本。',
    prevRunCompare: '对比上一轮同套件跑批',
    regressionsLabel: '由绿转红退化题',
    fixesLabel: '本轮修复通过题',
    trajOutcomeAll: '全部结果',
    trajSearchPlaceholder: '按工具名 / Agent ID 筛选…',
    trajExpandSteps: '步骤明细',
    trajCollapseSteps: '收起明细',
    trajRetryTag: '重试 #{attempt}',
  },
  drawer: {
    currentTargetLabel: '当前协同对象',
    aiSeatSuffix: '（AI 数字员工）',
    pendingCountSuffix: ' · 待办 {count}',
  },
}

const EN_US: S2S4PolishCopy = {
  promptVersions: {
    abBanner: 'Live prompt is governed by A/B split (Control v{control} vs Variant v{variant}). Click "Promote Variant" to finalize the winner, or turn off A/B to revert.',
    activeBanner: 'Active production version is v{version}. Edit drafts above, then Save Snapshot and Set Active to update production.',
    readOnlyOwnerNote: 'Read-only: only the agent creator or a workspace admin can create versions, switch active versions, or configure A/B tests.',
    diffVsActive: 'Diff vs v{version}',
    hideDiff: 'Hide Diff',
    expandFull: 'Expand',
    collapseFull: 'Collapse',
    promoteVariantBtn: 'Promote Variant v{variant}',
    promotedOk: 'Stopped A/B test and promoted v{version} to active production',
    loadFailed: 'Failed to load prompt versions',
    emptyPromptWarn: 'Please enter system prompt content above first',
    savedSnapshot: 'Saved immutable version v{version}',
    saveFailed: 'Failed to save prompt version',
    activatedOk: 'Switched active production version to v{version}',
    activateFailed: 'Failed to switch active version',
    abClosedOk: 'Closed A/B test and restored active version',
    abCloseFailed: 'Failed to close A/B test',
    abSavedOk: 'Saved A/B split (Variant v{variant} at {percent}%)',
    abSaveFailed: 'Failed to save A/B configuration',
    invalidControl: 'Please select a valid control version',
    invalidVariant: 'Please select a valid variant version',
    invalidSplit: 'Split ratio must be between 0% and 100%',
  },
  apiRef: {
    copied: 'Copied to clipboard',
    manualCopy: 'Please select and copy manually',
  },
  apiKey: {
    agentScopeRequired: 'At least one allowed agent must be selected when Chat capability is enabled',
    agentScopeRequiredHint: 'Required: restricted keys with Chat capability must explicitly select allowed agents.',
    agentScopeOptionalFullHint: 'Optional: leave empty to allow workspace agents, or select specific agents to restrict.',
  },
  eval: {
    targetAgentPlaceholder: 'Target Agent (default baseline)',
    allDefaultAgent: 'Default Workspace Baseline',
    selfReviewBlocked: 'Four-eyes rule: submitters cannot approve their own candidate prompt.',
    showPromptDiff: 'Diff vs Live Prompt',
    hidePromptDiff: 'Hide Diff',
    loadingBaseline: 'Loading live baseline prompt…',
    noBaselineHint: 'No prior version snapshot found; showing candidate prompt.',
    prevRunCompare: 'Compared with previous completed run',
    regressionsLabel: 'Regressions (Pass → Fail)',
    fixesLabel: 'Fixes (Fail → Pass)',
    trajOutcomeAll: 'All Outcomes',
    trajSearchPlaceholder: 'Filter by tool or agent ID…',
    trajExpandSteps: 'Steps',
    trajCollapseSteps: 'Hide',
    trajRetryTag: 'Retry #{attempt}',
  },
  drawer: {
    currentTargetLabel: 'Active Target',
    aiSeatSuffix: ' (AI Digital Worker)',
    pendingCountSuffix: ' · {count} pending',
  },
}

const ZH_TW: S2S4PolishCopy = {
  ...ZH_CN,
  promptVersions: {
    ...ZH_CN.promptVersions,
    abBanner: '目前線上提示詞由 A/B 實驗分流接管（對照組 v{control} vs 實驗組 v{variant}）。可點擊下方「實驗組勝出轉正」一鍵定版，或關閉實驗回退。',
    activeBanner: '目前線上生效版本為 v{version}。上方輸入框用於編輯草稿，點擊「儲存快照」並「設為生效」後更新線上提示詞。',
    readOnlyOwnerNote: '唯讀模式：僅該智慧代理建立者或空間管理員可儲存版本、切換生效版本或調整 A/B 分流。',
    diffVsActive: '對比 v{version} 差異',
    hideDiff: '收起差異',
    expandFull: '展開全文',
    collapseFull: '收起長文',
    promoteVariantBtn: '實驗組 v{variant} 勝出轉正',
    promotedOk: '已結束 A/B 實驗並將 v{version} 設為目前線上生效版本',
  },
  apiRef: {
    copied: '已複製到剪貼簿',
    manualCopy: '請手動選取複製',
  },
  apiKey: {
    agentScopeRequired: '勾選「對話呼叫」能力時，必須至少選擇 1 個允許存取的智慧代理',
    agentScopeRequiredHint: '安全規範：受限金鑰開啟對話能力時必須明確勾選可呼叫的智慧代理（不可留空）。',
    agentScopeOptionalFullHint: '可選：全權金鑰預設可呼叫空間內公開智慧代理；若勾選則進一步限定為所選項目。',
  },
  eval: {
    ...ZH_CN.eval,
    selfReviewBlocked: '四眼原則：您是該候選提示詞的提交人，需由其他管理員審核核准。',
    showPromptDiff: '對比線上提示詞差異',
    hidePromptDiff: '收起差異對比',
  },
  drawer: {
    currentTargetLabel: '目前協同對象',
    aiSeatSuffix: '（AI 數位員工）',
    pendingCountSuffix: ' · 待辦 {count}',
  },
}

const JA_JP: S2S4PolishCopy = {
  ...EN_US,
  promptVersions: {
    ...EN_US.promptVersions,
    diffVsActive: 'v{version} との差分',
    hideDiff: '差分を閉じる',
    expandFull: '全文表示',
    collapseFull: '折りたたむ',
    promoteVariantBtn: 'Variant v{variant} を本番採用',
  },
  apiRef: {
    copied: 'クリップボードにコピーしました',
    manualCopy: '手動でコピーしてください',
  },
  drawer: {
    currentTargetLabel: '対象メンバー',
    aiSeatSuffix: '（AI社員）',
    pendingCountSuffix: ' · 未処理 {count}',
  },
}

const KO_KR: S2S4PolishCopy = {
  ...EN_US,
  promptVersions: {
    ...EN_US.promptVersions,
    diffVsActive: 'v{version} 변경 비교',
    hideDiff: '비교 닫기',
    expandFull: '전체 보기',
    collapseFull: '접기',
    promoteVariantBtn: '실험군 v{variant} 정식 적용',
  },
  apiRef: {
    copied: '클립보드에 복사되었습니다',
    manualCopy: '직접 선택하여 복사해 주세요',
  },
  drawer: {
    currentTargetLabel: '협업 대상',
    aiSeatSuffix: ' (AI 디지털 직원)',
    pendingCountSuffix: ' · 대기 {count}',
  },
}

const RU_RU: S2S4PolishCopy = {
  ...EN_US,
  promptVersions: {
    ...EN_US.promptVersions,
    diffVsActive: 'Сравнить с v{version}',
    hideDiff: 'Скрыть',
    expandFull: 'Развернуть',
    collapseFull: 'Свернуть',
    promoteVariantBtn: 'Применить v{variant} в прод',
  },
  apiRef: {
    copied: 'Скопировано в буфер обмена',
    manualCopy: 'Выделите и скопируйте вручную',
  },
  drawer: {
    currentTargetLabel: 'Выбранный сотрудник',
    aiSeatSuffix: ' (ИИ-сотрудник)',
    pendingCountSuffix: ' · задач: {count}',
  },
}

const BUNDLES: Record<BrandLocale, S2S4PolishCopy> = {
  'zh-CN': ZH_CN,
  'zh-TW': ZH_TW,
  'en-US': EN_US,
  'ja-JP': JA_JP,
  'ko-KR': KO_KR,
  'ru-RU': RU_RU,
}

export function getS2S4PolishCopy(locale: string): S2S4PolishCopy {
  if ((BRAND_LOCALES as readonly string[]).includes(locale)) {
    return BUNDLES[locale as BrandLocale]
  }
  if (locale.startsWith('zh-TW') || locale.startsWith('zh-HK')) return ZH_TW
  if (locale.startsWith('zh')) return ZH_CN
  if (locale.startsWith('ja')) return JA_JP
  if (locale.startsWith('ko')) return KO_KR
  if (locale.startsWith('ru')) return RU_RU
  return EN_US
}

export function fmtPolish(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}
