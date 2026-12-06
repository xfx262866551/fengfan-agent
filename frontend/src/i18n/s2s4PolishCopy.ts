// S2 / S3 / S4 深度打磨六语言文案层（全 6 语言完整词条，零简中/英文未译回退 — 任务203/R5-#28）。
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
    sameVersion: string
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
    statusFailed: string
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
    sameVersion: '对照组与实验组必须选择不同版本',
    invalidSplit: '小流量实验分流比例须在 1% 到 50% 之间（100% 全量发布请使用胜出转正或设为生效）',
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
    statusFailed: '失败',
    selfReviewBlocked: '四眼原则：您是该候选提示词的提交人，需由其他管理员审核批准。',
    showPromptDiff: '对比线上提示词差异',
    hidePromptDiff: '收起差异对比',
    loadingBaseline: '正在加载线上基线提示词…',
    noBaselineHint: '该智能体暂无历史版本快照，以下展示完整候选文本。',
    prevRunCompare: '对比上一轮同目标跑批',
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
    sameVersion: 'Control and variant versions must be distinct',
    invalidSplit: 'A/B experiment split must be between 1% and 50% (use Promote Variant for 100% full release)',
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
    statusFailed: 'Failed',
    selfReviewBlocked: 'Four-eyes rule: submitters cannot approve their own candidate prompt.',
    showPromptDiff: 'Diff vs Live Prompt',
    hidePromptDiff: 'Hide Diff',
    loadingBaseline: 'Loading live baseline prompt…',
    noBaselineHint: 'No prior version snapshot found; showing candidate prompt.',
    prevRunCompare: 'Compared with previous run of same target',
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
  promptVersions: {
    abBanner: '目前線上提示詞由 A/B 實驗分流接管（對照組 v{control} vs 實驗組 v{variant}）。可點擊下方「實驗組勝出轉正」一鍵定版，或關閉實驗回退至原生效版本。',
    activeBanner: '目前線上生效版本為 v{version}。上方輸入框用於編輯草稿，點擊「儲存快照」並「設為生效」後更新線上提示詞。',
    readOnlyOwnerNote: '唯讀模式：僅該智慧代理建立者或空間管理員可儲存版本、切換生效版本或調整 A/B 分流。',
    diffVsActive: '對比 v{version} 差異',
    hideDiff: '收起差異',
    expandFull: '展開全文',
    collapseFull: '收起長文',
    promoteVariantBtn: '實驗組 v{variant} 勝出轉正',
    promotedOk: '已結束 A/B 實驗並將 v{version} 設為目前線上生效版本',
    loadFailed: '載入提示詞版本失敗',
    emptyPromptWarn: '請先在上方填寫系統提示詞內容',
    savedSnapshot: '已儲存不可變版本 v{version}',
    saveFailed: '儲存版本失敗',
    activatedOk: '已切換目前線上生效版本為 v{version}',
    activateFailed: '切換生效版本失敗',
    abClosedOk: '已關閉 A/B 實驗，恢復使用原生效版本',
    abCloseFailed: '關閉 A/B 實驗失敗',
    abSavedOk: 'A/B 流量分割已儲存（實驗組 v{variant} 佔 {percent}%）',
    abSaveFailed: '儲存 A/B 設定失敗',
    invalidControl: '請選擇有效的對照組版本',
    invalidVariant: '請選擇有效的實驗組版本',
    sameVersion: '對照組與實驗組必須選擇不同版本',
    invalidSplit: '小流量實驗分流比例須介於 1% 到 50% 之間（100% 全量發佈請使用勝出轉正或設為生效）',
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
    targetAgentPlaceholder: '選擇評測智慧代理（預設內建問答基準）',
    allDefaultAgent: '預設工作區問答基準',
    statusFailed: '失敗',
    selfReviewBlocked: '四眼原則：您是該候選提示詞的提交人，需由其他管理員審核核准。',
    showPromptDiff: '對比線上提示詞差異',
    hidePromptDiff: '收起差異對比',
    loadingBaseline: '正在載入線上基準提示詞…',
    noBaselineHint: '該智慧代理暫無歷史版本快照，以下顯示完整候選內容。',
    prevRunCompare: '對比上一輪同目標執行',
    regressionsLabel: '由綠轉紅退化題',
    fixesLabel: '本輪修復通過題',
    trajOutcomeAll: '全部結果',
    trajSearchPlaceholder: '依工具名稱 / Agent ID 篩選…',
    trajExpandSteps: '步驟明細',
    trajCollapseSteps: '收起明細',
    trajRetryTag: '重試 #{attempt}',
  },
  drawer: {
    currentTargetLabel: '目前協同對象',
    aiSeatSuffix: '（AI 數位員工）',
    pendingCountSuffix: ' · 待辦 {count}',
  },
}

const JA_JP: S2S4PolishCopy = {
  promptVersions: {
    abBanner: '現在の本番プロンプトは A/B テスト中（対照 v{control} vs 実験 v{variant}）です。「本番採用」で確定するか、テストをオフにして戻せます。',
    activeBanner: '現在の本番有効バージョンは v{version} です。上で下書きを編集し、スナップショット保存後に有効化してください。',
    readOnlyOwnerNote: '閲覧専用：作成者またはスペース管理者のみがバージョンの保存・切替・A/B 設定を行えます。',
    diffVsActive: 'v{version} との差分',
    hideDiff: '差分を閉じる',
    expandFull: '全文表示',
    collapseFull: '折りたたむ',
    promoteVariantBtn: '実験版 v{variant} を本番採用',
    promotedOk: 'A/B テストを終了し、v{version} を本番有効に設定しました',
    loadFailed: 'プロンプトバージョンの読み込みに失敗しました',
    emptyPromptWarn: '先にシステムプロンプトを入力してください',
    savedSnapshot: '不変バージョン v{version} を保存しました',
    saveFailed: 'バージョンの保存に失敗しました',
    activatedOk: '本番有効バージョンを v{version} に切り替えました',
    activateFailed: '有効バージョンの切り替えに失敗しました',
    abClosedOk: 'A/B テストを停止し、元の有効バージョンに戻しました',
    abCloseFailed: 'A/B テストの停止に失敗しました',
    abSavedOk: 'A/B 配分を保存しました（v{variant}: {percent}%）',
    abSaveFailed: 'A/B 設定の保存に失敗しました',
    invalidControl: '有効な対照バージョンを選択してください',
    invalidVariant: '有効な実験バージョンを選択してください',
    sameVersion: '対照版と実験版には異なるバージョンを選択してください',
    invalidSplit: 'A/B テスト配分は 1%〜50% の範囲で指定してください（100% 切替は本番採用を使用）',
  },
  apiRef: {
    copied: 'クリップボードにコピーしました',
    manualCopy: '手動で選択してコピーしてください',
  },
  apiKey: {
    agentScopeRequired: 'チャット機能を有効にする場合、許可するエージェントを少なくとも 1 つ選択してください',
    agentScopeRequiredHint: '必須：制限付きキーでチャットを許可する場合は対象エージェントの選択が必要です。',
    agentScopeOptionalFullHint: '任意：未選択の場合はスペース内の公開エージェントを許可し、選択すると対象に限定します。',
  },
  eval: {
    targetAgentPlaceholder: '評価対象エージェント（既定ベースライン）',
    allDefaultAgent: 'ワークスペース既定ベースライン',
    statusFailed: '失敗',
    selfReviewBlocked: '四眼原則：自身の提案プロンプトは別の管理者が承認する必要があります。',
    showPromptDiff: '本番プロンプトとの差分',
    hidePromptDiff: '差分を閉じる',
    loadingBaseline: '本番ベースラインを読み込み中…',
    noBaselineHint: '過去のスナップショットがないため、候補全文を表示しています。',
    prevRunCompare: '同一対象の前回実行との比較',
    regressionsLabel: '悪化した設問（Pass → Fail）',
    fixesLabel: '改善した設問（Fail → Pass）',
    trajOutcomeAll: 'すべての結果',
    trajSearchPlaceholder: 'ツール名 / Agent ID で絞り込み…',
    trajExpandSteps: 'ステップ詳細',
    trajCollapseSteps: '閉じる',
    trajRetryTag: '再試行 #{attempt}',
  },
  drawer: {
    currentTargetLabel: '対象メンバー',
    aiSeatSuffix: '（AI社員）',
    pendingCountSuffix: ' · 未処理 {count}',
  },
}

const KO_KR: S2S4PolishCopy = {
  promptVersions: {
    abBanner: '현재 운영 프롬프트는 A/B 실험 중입니다(대조군 v{control} vs 실험군 v{variant}). 아래에서 정식 적용하거나 실험을 종료할 수 있습니다.',
    activeBanner: '현재 운영 적용 버전은 v{version}입니다. 위에서 초안을 수정한 뒤 스냅샷 저장 및 활성화하세요.',
    readOnlyOwnerNote: '읽기 전용: 에이전트 생성자 또는 공간 관리자만 버전 저장, 활성화 및 A/B 설정이 가능합니다.',
    diffVsActive: 'v{version} 변경 비교',
    hideDiff: '비교 닫기',
    expandFull: '전체 보기',
    collapseFull: '접기',
    promoteVariantBtn: '실험군 v{variant} 정식 적용',
    promotedOk: 'A/B 실험을 종료하고 v{version} 버전을 운영에 적용했습니다',
    loadFailed: '프롬프트 버전을 불러오지 못했습니다',
    emptyPromptWarn: '먼저 시스템 프롬프트 내용을 입력해 주세요',
    savedSnapshot: '불변 버전 v{version} 저장 완료',
    saveFailed: '버전 저장 실패',
    activatedOk: '운영 활성 버전을 v{version}으로 전환했습니다',
    activateFailed: '활성 버전 전환 실패',
    abClosedOk: 'A/B 실험을 종료하고 기존 활성 버전으로 복원했습니다',
    abCloseFailed: 'A/B 실험 종료 실패',
    abSavedOk: 'A/B 비율 저장 완료 (실험군 v{variant}: {percent}%)',
    abSaveFailed: 'A/B 설정 저장 실패',
    invalidControl: '유효한 대조군 버전을 선택해 주세요',
    invalidVariant: '유효한 실험군 버전을 선택해 주세요',
    sameVersion: '대조군과 실험군은 서로 다른 버전이어야 합니다',
    invalidSplit: 'A/B 실험 비율은 1%~50% 사이여야 합니다 (100% 배포는 정식 적용을 사용하세요)',
  },
  apiRef: {
    copied: '클립보드에 복사되었습니다',
    manualCopy: '직접 선택하여 복사해 주세요',
  },
  apiKey: {
    agentScopeRequired: '대화 호출 권한 활성화 시 최소 1개 이상의 허용 에이전트를 선택해야 합니다',
    agentScopeRequiredHint: '필수: 제한된 키에 대화 기능을 켜려면 호출 가능한 에이전트를 명시적으로 지정해야 합니다.',
    agentScopeOptionalFullHint: '선택: 비워두면 공간 내 공개 에이전트를 허용하며, 선택 시 해당 에이전트로 제한합니다.',
  },
  eval: {
    targetAgentPlaceholder: '평가 에이전트 선택 (기본 베이스라인)',
    allDefaultAgent: '워크스페이스 기본 베이스라인',
    statusFailed: '실패',
    selfReviewBlocked: '4-Eyes 원칙: 본인이 제출한 후보 프롬프트는 다른 관리자가 승인해야 합니다.',
    showPromptDiff: '운영 프롬프트와 비교',
    hidePromptDiff: '비교 닫기',
    loadingBaseline: '운영 베이스라인 불러오는 중…',
    noBaselineHint: '이전 버전 스냅샷이 없어 후보 프롬프트 전문을 표시합니다.',
    prevRunCompare: '동일 대상 이전 실행과 비교',
    regressionsLabel: '퇴보 항목 (Pass → Fail)',
    fixesLabel: '개선 항목 (Fail → Pass)',
    trajOutcomeAll: '전체 결과',
    trajSearchPlaceholder: '도구명 / Agent ID 필터…',
    trajExpandSteps: '단계 상세',
    trajCollapseSteps: '접기',
    trajRetryTag: '재시도 #{attempt}',
  },
  drawer: {
    currentTargetLabel: '협업 대상',
    aiSeatSuffix: ' (AI 디지털 직원)',
    pendingCountSuffix: ' · 대기 {count}',
  },
}

const RU_RU: S2S4PolishCopy = {
  promptVersions: {
    abBanner: 'Рабочий промпт управляется A/B-тестом (контроль v{control} против варианта v{variant}). Нажмите «Применить в прод» для фиксации победителя или отключите тест.',
    activeBanner: 'Активная версия в проде — v{version}. Отредактируйте черновик выше, сохраните снимок и сделайте его активным.',
    readOnlyOwnerNote: 'Только чтение: сохранять версии, переключать активную версию и настраивать A/B может только автор агента или администратор.',
    diffVsActive: 'Сравнить с v{version}',
    hideDiff: 'Скрыть различия',
    expandFull: 'Развернуть',
    collapseFull: 'Свернуть',
    promoteVariantBtn: 'Применить v{variant} в прод',
    promotedOk: 'A/B-тест завершён, версия v{version} активирована в проде',
    loadFailed: 'Не удалось загрузить версии промпта',
    emptyPromptWarn: 'Сначала введите текст системного промпта выше',
    savedSnapshot: 'Сохранена неизменяемая версия v{version}',
    saveFailed: 'Не удалось сохранить версию',
    activatedOk: 'Активная версия переключена на v{version}',
    activateFailed: 'Не удалось переключить активную версию',
    abClosedOk: 'A/B-тест отключён, восстановлена прежняя активная версия',
    abCloseFailed: 'Не удалось отключить A/B-тест',
    abSavedOk: 'Доля A/B сохранена (вариант v{variant}: {percent}%)',
    abSaveFailed: 'Не удалось сохранить настройки A/B',
    invalidControl: 'Выберите корректную контрольную версию',
    invalidVariant: 'Выберите корректную экспериментальную версию',
    sameVersion: 'Контрольная и экспериментальная версии должны различаться',
    invalidSplit: 'Доля A/B-эксперимента должна быть от 1% до 50% (для 100% релиза используйте перевод в прод)',
  },
  apiRef: {
    copied: 'Скопировано в буфер обмена',
    manualCopy: 'Выделите и скопируйте вручную',
  },
  apiKey: {
    agentScopeRequired: 'При включении вызовов чата необходимо выбрать хотя бы одного разрешённого агента',
    agentScopeRequiredHint: 'Обязательно: для ограниченных ключей с доступом к чату укажите разрешённых агентов.',
    agentScopeOptionalFullHint: 'Необязательно: оставьте пустым для доступа к общим агентам пространства или ограничьте список.',
  },
  eval: {
    targetAgentPlaceholder: 'Целевой агент (базовый по умолчанию)',
    allDefaultAgent: 'Базовый агент пространства',
    statusFailed: 'Ошибка',
    selfReviewBlocked: 'Принцип четырёх глаз: автор не может сам утвердить предложенный промпт.',
    showPromptDiff: 'Сравнить с текущим промптом',
    hidePromptDiff: 'Скрыть сравнение',
    loadingBaseline: 'Загрузка базового промпта…',
    noBaselineHint: 'Предыдущих снимков версий нет; показан полный текст кандидата.',
    prevRunCompare: 'Сравнение с прошлым запуском той же цели',
    regressionsLabel: 'Регрессии (Pass → Fail)',
    fixesLabel: 'Исправления (Fail → Pass)',
    trajOutcomeAll: 'Все исходы',
    trajSearchPlaceholder: 'Фильтр по инструменту / Agent ID…',
    trajExpandSteps: 'Шаги',
    trajCollapseSteps: 'Скрыть',
    trajRetryTag: 'Повтор #{attempt}',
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
  const raw = String(locale || '').trim()
  if ((BRAND_LOCALES as readonly string[]).includes(raw)) {
    return BUNDLES[raw as BrandLocale]
  }
  const low = raw.toLowerCase()
  if (low.startsWith('zh-tw') || low.startsWith('zh-hk') || low.startsWith('zh-hant')) return ZH_TW
  if (low.startsWith('zh')) return ZH_CN
  if (low.startsWith('ja')) return JA_JP
  if (low.startsWith('ko')) return KO_KR
  if (low.startsWith('ru')) return RU_RU
  return EN_US
}

export function fmtPolish(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}
