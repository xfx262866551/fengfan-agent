// 数字办公室壳层 & 3D 视图六语言文案层（零上游 locales/*.ts 冲突，全 6 语言完整词条）。
import type { BrandLocale } from './brand.ts'
import { normalizeBrandLocale, resolveActiveLocale } from './localProjectCopy.ts'

export interface OfficeUiCopy {
  chatBar: {
    mentionTitle: string
    mentionHint: string
    mentionEmpty: string
    slashTitle: string
    slashHint: string
    slashEmpty: string
    targetLabel: string
    fillToEditBtn: string
    quickSendBtn: string
    toolsDrawerTitle: string
    sceneQuickTitle: string
    slashMenuBtn: string
    templatePickerBtn: string
    globalSearchBtn: string
    onboardingBtn: string
    onboardingAria: string
    dismissOnboardingAria: string
    toolboxTitle: string
    toolboxLabel: string
    mentionBtnTitle: string
    mentionBtnLabel: string
    panelCollapseTip: string
    panelExpandTip: string
    panelCollapseLabel: string
    panelExpandLabel: string
    focusPrefix: string
    zonePrefix: string
    aiWorkerFallback: string
    sharedSeatFallback: string
    colleagueFallback: string
    localProjectDetail: string
    badgeKb: string
    badgeFile: string
    badgePerson: string
    kbCompanyShared: string
    kbDeptShared: string
    kbPersonal: string
    kbVisible: string
    localSnippetHeader: string
  }
  topNav: {
    mainNavAria: string
    tabsNavAria: string
  }
  console: {
    defaultSpaceName: string
    onboardingTip: string
    onboardingBtn: string
    localProjectTip: string
    tokenUsageTip: string
    promptExampleHint: string
  }
  reception: {
    startOnboardingBtn: string
    editProfileBtn: string
  }
  hud: {
    floorSwitchAria: string
    atmosphereTriggerTitle: string
    timeSectionTitle: string
    weatherSectionTitle: string
    architectTitle: string
    architectExit: string
    architectOpen: string
    manageBtn: string
    avatarDesc: string
    screensaverDesc: string
    brandDesc: string
    ledgerDesc: string
  }
  floorPlan: {
    compassTitle: string
    deptFallbackInitial: string
    loungeZone: string
    receptionCorridor: string
    teaCorner: string
    atriumWater: string
    amenityDiscussion: string
    amenityWhiteboard: string
    amenityPantry: string
    standbyTopic: string
    styles: Record<string, string>
    defaultStyle: string
  }
  memberList: {
    kpisAria: string
    totalSeats: string
    workingCount: string
    aiWorkers: string
    pendingDirectives: string
    aiSeatPill: string
    seatNumber: string
    standbyHint: string
  }
  ledger: {
    allSendersPlaceholder: string
    allTargetsPlaceholder: string
    historicalAISeat: string
    historicalMember: string
  }
  atmosphere: {
    timeOptions: Record<'auto' | 'morning' | 'day' | 'dusk' | 'night', { label: string; hint: string }>
    weatherOptions: Record<'clear' | 'rain' | 'snow' | 'blossom', { label: string; hint: string }>
    weekdays: readonly [string, string, string, string, string, string, string]
    todayFallback: string
    periods: Record<'morning' | 'day' | 'dusk' | 'night', string>
    weathers: Record<'clear' | 'rain' | 'snow' | 'blossom', string>
    summaryOrder: 'weatherFirst' | 'weatherSpacePeriod'
  }
  realWeather: {
    clear: string
    partlyCloudy: string
    fog: string
    drizzle: string
    freezingDrizzle: string
    rain: string
    freezingRain: string
    snow: string
    snowGrains: string
    rainShowers: string
    snowShowers: string
    thunderstorm: string
    thunderstormHail: string
    unknown: string
    humidityFormat: string
  }
  workstation: {
    sleeping: string
    pendingDirective: string
    needHelp: string
    waitingApproval: string
    aiRunning: string
    workingFallback: string
    aiStandby: string
    idleRest: string
    sharedSeatName: string
    isoAIRunningFallback: string
    isoAIStandbyFallback: string
    isoMePill: string
    isoFocusPill: string
  }
  sceneAttention: {
    blocked: string
    pendingDirective: string
    approval: string
  }
}

const ZH_CN: OfficeUiCopy = {
  chatBar: {
    mentionTitle: '@ 选择对话或协作对象',
    mentionHint: '↑↓ 选择 · Enter 确认',
    mentionEmpty: '暂无可提及的同事、AI 工位或知识库',
    slashTitle: '/ 快捷业务指令（按当前角色授权可见）',
    slashHint: '↑↓ 选择 · Enter 触发',
    slashEmpty: '没有匹配的业务指令',
    targetLabel: '对象',
    fillToEditBtn: '填入微调',
    quickSendBtn: '一键发送',
    toolsDrawerTitle: '快捷指令与工具',
    sceneQuickTitle: '场景快捷发起（{scene}）',
    slashMenuBtn: '业务指令菜单',
    templatePickerBtn: '公文/批示填空模板',
    globalSearchBtn: '全局搜索 ⌘K',
    onboardingBtn: '入驻引导对话',
    onboardingAria: '新账号入驻引导对话',
    dismissOnboardingAria: '暂不需要入驻引导',
    toolboxTitle: '展开快捷场景引导、实时态势提醒与会话工具抽屉',
    toolboxLabel: '百宝箱',
    mentionBtnTitle: '@ 点名同事、AI 工位、知识库或本地项目文件',
    mentionBtnLabel: '点名',
    panelCollapseTip: '收起右侧会话面板',
    panelExpandTip: '展开右侧完整会话面板',
    panelCollapseLabel: '收起',
    panelExpandLabel: '对话窗',
    focusPrefix: '聚焦：{name}',
    zonePrefix: '区域：{name}',
    aiWorkerFallback: 'AI 数字员工',
    sharedSeatFallback: '共享工位',
    colleagueFallback: '同事',
    localProjectDetail: '本地项目 · {name}',
    badgeKb: '库',
    badgeFile: '文件',
    badgePerson: '人',
    kbCompanyShared: '公司共享知识库',
    kbDeptShared: '部门共享知识库',
    kbPersonal: '个人知识库',
    kbVisible: '可见知识库',
    localSnippetHeader: '[本地项目「{project}」文件片段：{file}]',
  },
  topNav: {
    mainNavAria: '企业工作台主导航',
    tabsNavAria: '核心模块快捷切换',
  },
  console: {
    defaultSpaceName: '数字办公空间',
    onboardingTip: '重开新号入驻引导对话或 3D 办公室轻导览',
    onboardingBtn: '入驻引导',
    localProjectTip: '关联本机目录或在会话内创建代码/文档项目，支持 AI 协同增删查改',
    tokenUsageTip: '当前空间内你本人累计消耗的大模型 Token 数',
    promptExampleHint: '{tip}（点击「让助手处理」示例：“{prompt}”）',
  },
  reception: {
    startOnboardingBtn: '开启入驻引导对话',
    editProfileBtn: '完善个人资料',
  },
  hud: {
    floorSwitchAria: '园区楼层切换',
    atmosphereTriggerTitle: '点击切换清晨/正午/黄昏/夜景光照与晴雨雪樱天气',
    timeSectionTitle: '时间与昼夜光影（联动 3D 钟楼与暖灯）',
    weatherSectionTitle: '园区天气氛围',
    architectTitle: '开启蓝图测绘网格，直接在办公室新建/装潢部门区域、排布工位与派驻 AI 员工',
    architectExit: '退出编排',
    architectOpen: '区域编排',
    manageBtn: '外观与管理',
    avatarDesc: '切换全员 3D 工位玩偶造型（萌宠雕塑 / Q 版人偶）',
    screensaverDesc: '切换工位电脑显示器空闲待机画面风格',
    brandDesc: '修改企业品牌名称、主色、Logo 与共享坐席',
    ledgerDesc: '多条件检索并导出上级工作批示与状态流水',
  },
  floorPlan: {
    compassTitle: 'N ↑ 建筑平面图',
    deptFallbackInitial: '部',
    loungeZone: '洽谈区',
    receptionCorridor: '接待台与主连廊',
    teaCorner: '茶水角',
    atriumWater: '中庭水景',
    amenityDiscussion: '讨论区',
    amenityWhiteboard: '项目白板',
    amenityPantry: '茶水间',
    standbyTopic: '待命就绪',
    styles: {
      executive_oak: '总裁茶席决策厅',
      tech_lab: '极客双联研发舱',
      creative_terrazzo: '天窗画架工坊',
      media_studio: '柔光摄影新媒体舱',
      finance_vault: '复古银行灯法务室',
      ops_command: '弧形大屏指挥中心',
      product_atelier: '阶梯路演共创室',
      hr_bookcafe: '原木书吧文化室',
      ops_carpet: '暖调协同办公厅',
    },
    defaultStyle: '标准办公区',
  },
  memberList: {
    kpisAria: '团队态势概览',
    totalSeats: '总在编席位',
    workingCount: '正在推进任务',
    aiWorkers: 'AI 数字员工',
    pendingDirectives: '待处理批示',
    aiSeatPill: 'AI 坐席',
    seatNumber: '#{index}号位',
    standbyHint: '当前工位待命，点击可查看推进时间轴或下发工作批示',
  },
  ledger: {
    allSendersPlaceholder: '全部发令人',
    allTargetsPlaceholder: '全部接收人 / AI 员工',
    historicalAISeat: '历史 AI 席位 #{id}',
    historicalMember: '历史成员 #{id}',
  },
  atmosphere: {
    timeOptions: {
      auto: { label: '跟随真实时间', hint: '按当前电脑时钟自动切换晨昏昼夜' },
      morning: { label: '清晨朝霞', hint: '08:30 柔和晨光与清爽薄雾' },
      day: { label: '暖阳正午', hint: '14:00 明快通透的陶土暖阳' },
      dusk: { label: '落日黄昏', hint: '18:15 琥珀夕照与初亮暖灯' },
      night: { label: '静谧夜景', hint: '21:30 靛蓝夜色与温馨室内灯火' },
    },
    weatherOptions: {
      clear: { label: '晴朗微风', hint: '暖金阳光微尘轻柔漂浮' },
      rain: { label: '听雨办公', hint: '庭院细雨斜织，室内更显温馨' },
      snow: { label: '瑞雪纷飞', hint: '轻盈雪绒飘落草坪与雨棚' },
      blossom: { label: '落英微醺', hint: '春日粉白花瓣随风掠过树梢' },
    },
    weekdays: ['周日', '周一', '周二', '周三', '周四', '周五', '周六'],
    todayFallback: '今日',
    periods: { morning: '清晨', day: '午后', dusk: '黄昏', night: '夜晚' },
    weathers: { clear: '晴朗', rain: '微雨', snow: '飘雪', blossom: '花风' },
    summaryOrder: 'weatherFirst',
  },
  realWeather: {
    clear: '晴朗无云',
    partlyCloudy: '少云到多云',
    fog: '有雾',
    drizzle: '毛毛雨',
    freezingDrizzle: '冻毛毛雨',
    rain: '降雨',
    freezingRain: '冻雨',
    snow: '降雪',
    snowGrains: '冰粒',
    rainShowers: '阵雨',
    snowShowers: '阵雪',
    thunderstorm: '雷暴',
    thunderstormHail: '雷暴伴冰雹',
    unknown: '未知天气',
    humidityFormat: '{desc} {temp}°C 湿度{humidity}%',
  },
  workstation: {
    sleeping: '💤 休眠中',
    pendingDirective: '❗ 待批示 ×{count}',
    needHelp: '⚠️ 需协助',
    waitingApproval: '📋 待验收',
    aiRunning: '⚡ AI 执行中',
    workingFallback: '工作中',
    aiStandby: '🤖 AI 待命',
    idleRest: '☕ 小憩待命',
    sharedSeatName: '共享工位 #{index}',
    isoAIRunningFallback: 'AI 运行中',
    isoAIStandbyFallback: 'AI 待命',
    isoMePill: '我',
    isoFocusPill: '专注',
  },
  sceneAttention: {
    blocked: '受阻',
    pendingDirective: '有待处理批示',
    approval: '待审批',
  },
}

const ZH_TW: OfficeUiCopy = {
  chatBar: {
    mentionTitle: '@ 選擇對話或協作對象',
    mentionHint: '↑↓ 選擇 · Enter 確認',
    mentionEmpty: '暫無可提及的同事、AI 工位或知識庫',
    slashTitle: '/ 快捷業務指令（依目前角色授權可見）',
    slashHint: '↑↓ 選擇 · Enter 觸發',
    slashEmpty: '沒有相符的業務指令',
    targetLabel: '對象',
    fillToEditBtn: '填入微調',
    quickSendBtn: '一鍵傳送',
    toolsDrawerTitle: '快捷指令與工具',
    sceneQuickTitle: '場景快捷發起（{scene}）',
    slashMenuBtn: '業務指令選單',
    templatePickerBtn: '公文/批示填空範本',
    globalSearchBtn: '全域搜尋 ⌘K',
    onboardingBtn: '入駐引導對話',
    onboardingAria: '新帳號入駐引導對話',
    dismissOnboardingAria: '暫不需要入駐引導',
    toolboxTitle: '展開快捷場景引導、即時態勢提醒與工作階段工具抽屜',
    toolboxLabel: '百寶箱',
    mentionBtnTitle: '@ 點名同事、AI 工位、知識庫或本機專案檔案',
    mentionBtnLabel: '點名',
    panelCollapseTip: '收合右側對話面板',
    panelExpandTip: '展開右側完整對話面板',
    panelCollapseLabel: '收合',
    panelExpandLabel: '對話窗',
    focusPrefix: '聚焦：{name}',
    zonePrefix: '區域：{name}',
    aiWorkerFallback: 'AI 數位員工',
    sharedSeatFallback: '共享工位',
    colleagueFallback: '同事',
    localProjectDetail: '本機專案 · {name}',
    badgeKb: '庫',
    badgeFile: '檔',
    badgePerson: '人',
    kbCompanyShared: '公司共享知識庫',
    kbDeptShared: '部門共享知識庫',
    kbPersonal: '個人知識庫',
    kbVisible: '可見知識庫',
    localSnippetHeader: '[本機專案「{project}」檔案片段：{file}]',
  },
  topNav: {
    mainNavAria: '企業工作台主導覽',
    tabsNavAria: '核心模組快捷切換',
  },
  console: {
    defaultSpaceName: '數位辦公空間',
    onboardingTip: '重開新帳號入駐引導對話或 3D 辦公室輕導覽',
    onboardingBtn: '入駐引導',
    localProjectTip: '關聯本機目錄或在工作階段內建立程式碼/文件專案，支援 AI 協同增刪查改',
    tokenUsageTip: '目前空間內你本人累計消耗的大模型 Token 數',
    promptExampleHint: '{tip}（點擊「讓助理處理」範例：“{prompt}”）',
  },
  reception: {
    startOnboardingBtn: '開啟入駐引導對話',
    editProfileBtn: '完善個人資料',
  },
  hud: {
    floorSwitchAria: '園區樓層切換',
    atmosphereTriggerTitle: '點擊切換清晨/正午/黃昏/夜景光照與晴雨雪櫻天氣',
    timeSectionTitle: '時間與晝夜光影（連動 3D 鐘樓與暖燈）',
    weatherSectionTitle: '園區天氣氛圍',
    architectTitle: '開啟藍圖測繪網格，直接在辦公室新建/裝潢部門區域、排布工位與派駐 AI 員工',
    architectExit: '結束編排',
    architectOpen: '區域編排',
    manageBtn: '外觀與管理',
    avatarDesc: '切換全員 3D 工位公仔造型（萌寵雕塑 / Q 版人偶）',
    screensaverDesc: '切換工位電腦顯示器閒置待機畫面風格',
    brandDesc: '修改企業品牌名稱、主色、Logo 與共享坐席',
    ledgerDesc: '多條件檢索並匯出上級工作批示與狀態流水',
  },
  floorPlan: {
    compassTitle: 'N ↑ 建築平面圖',
    deptFallbackInitial: '部',
    loungeZone: '洽談區',
    receptionCorridor: '接待台與主連廊',
    teaCorner: '茶水角',
    atriumWater: '中庭水景',
    amenityDiscussion: '討論區',
    amenityWhiteboard: '專案白板',
    amenityPantry: '茶水間',
    standbyTopic: '待命就緒',
    styles: {
      executive_oak: '總裁茶席決策廳',
      tech_lab: '極客雙聯研發艙',
      creative_terrazzo: '天窗畫架工坊',
      media_studio: '柔光攝影新媒體艙',
      finance_vault: '復古銀行燈法務室',
      ops_command: '弧形大屏指揮中心',
      product_atelier: '階梯路演共創室',
      hr_bookcafe: '原木書吧文化室',
      ops_carpet: '暖調協同辦公廳',
    },
    defaultStyle: '標準辦公區',
  },
  memberList: {
    kpisAria: '團隊態勢概覽',
    totalSeats: '總在編席位',
    workingCount: '正在推進任務',
    aiWorkers: 'AI 數位員工',
    pendingDirectives: '待處理批示',
    aiSeatPill: 'AI 坐席',
    seatNumber: '#{index}號位',
    standbyHint: '目前工位待命，點擊可檢視推進時間軸或下發工作批示',
  },
  ledger: {
    allSendersPlaceholder: '全部發令人',
    allTargetsPlaceholder: '全部接收人 / AI 員工',
    historicalAISeat: '歷史 AI 席位 #{id}',
    historicalMember: '歷史成員 #{id}',
  },
  atmosphere: {
    timeOptions: {
      auto: { label: '跟隨真實時間', hint: '依目前電腦時鐘自動切換晨昏晝夜' },
      morning: { label: '清晨朝霞', hint: '08:30 柔和晨光與清爽薄霧' },
      day: { label: '暖陽正午', hint: '14:00 明快通透的陶土暖陽' },
      dusk: { label: '落日黃昏', hint: '18:15 琥珀夕照與初亮暖燈' },
      night: { label: '靜謐夜景', hint: '21:30 靛藍夜色與溫馨室內燈火' },
    },
    weatherOptions: {
      clear: { label: '晴朗微風', hint: '暖金陽光微塵輕柔漂浮' },
      rain: { label: '聽雨辦公', hint: '庭院細雨斜織，室內更顯溫馨' },
      snow: { label: '瑞雪紛飛', hint: '輕盈雪絨飄落草坪與雨棚' },
      blossom: { label: '落英微醺', hint: '春日粉白花瓣隨風掠過樹梢' },
    },
    weekdays: ['週日', '週一', '週二', '週三', '週四', '週五', '週六'],
    todayFallback: '今日',
    periods: { morning: '清晨', day: '午後', dusk: '黃昏', night: '夜晚' },
    weathers: { clear: '晴朗', rain: '微雨', snow: '飄雪', blossom: '花風' },
    summaryOrder: 'weatherFirst',
  },
  realWeather: {
    clear: '晴朗無雲',
    partlyCloudy: '少雲到多雲',
    fog: '有霧',
    drizzle: '毛毛雨',
    freezingDrizzle: '凍毛毛雨',
    rain: '降雨',
    freezingRain: '凍雨',
    snow: '降雪',
    snowGrains: '冰粒',
    rainShowers: '陣雨',
    snowShowers: '陣雪',
    thunderstorm: '雷暴',
    thunderstormHail: '雷暴伴冰雹',
    unknown: '未知天氣',
    humidityFormat: '{desc} {temp}°C 濕度{humidity}%',
  },
  workstation: {
    sleeping: '💤 休眠中',
    pendingDirective: '❗ 待批示 ×{count}',
    needHelp: '⚠️ 需協助',
    waitingApproval: '📋 待驗收',
    aiRunning: '⚡ AI 執行中',
    workingFallback: '工作中',
    aiStandby: '🤖 AI 待命',
    idleRest: '☕ 小憩待命',
    sharedSeatName: '共享工位 #{index}',
    isoAIRunningFallback: 'AI 運行中',
    isoAIStandbyFallback: 'AI 待命',
    isoMePill: '我',
    isoFocusPill: '專注',
  },
  sceneAttention: {
    blocked: '受阻',
    pendingDirective: '有待處理批示',
    approval: '待審核',
  },
}

const EN_US: OfficeUiCopy = {
  chatBar: {
    mentionTitle: '@ Mention a colleague, AI seat, or KB',
    mentionHint: '↑↓ Select · Enter Confirm',
    mentionEmpty: 'No colleagues, AI seats, or KBs available',
    slashTitle: '/ Quick Business Commands (role-scoped)',
    slashHint: '↑↓ Select · Enter Run',
    slashEmpty: 'No matching commands',
    targetLabel: 'Target',
    fillToEditBtn: 'Fill & Edit',
    quickSendBtn: 'Send Now',
    toolsDrawerTitle: 'Quick Actions & Tools',
    sceneQuickTitle: 'Quick Launch ({scene})',
    slashMenuBtn: 'Command Menu',
    templatePickerBtn: 'Doc / Directive Templates',
    globalSearchBtn: 'Global Search ⌘K',
    onboardingBtn: 'Onboarding Chat',
    onboardingAria: 'New account onboarding dialogue',
    dismissOnboardingAria: 'Skip onboarding for now',
    toolboxTitle: 'Open quick prompts, live status alerts, and session tools',
    toolboxLabel: 'Toolbox',
    mentionBtnTitle: '@ Mention colleague, AI seat, KB, or local file',
    mentionBtnLabel: 'Mention',
    panelCollapseTip: 'Collapse assistant panel',
    panelExpandTip: 'Expand full assistant panel',
    panelCollapseLabel: 'Hide',
    panelExpandLabel: 'Chat',
    focusPrefix: 'Focus: {name}',
    zonePrefix: 'Zone: {name}',
    aiWorkerFallback: 'AI Digital Worker',
    sharedSeatFallback: 'Shared Seat',
    colleagueFallback: 'Colleague',
    localProjectDetail: 'Local Project · {name}',
    badgeKb: 'KB',
    badgeFile: 'File',
    badgePerson: 'User',
    kbCompanyShared: 'Company Shared KB',
    kbDeptShared: 'Department Shared KB',
    kbPersonal: 'Personal KB',
    kbVisible: 'Accessible KB',
    localSnippetHeader: '[Local project "{project}" file snippet: {file}]',
  },
  topNav: {
    mainNavAria: 'Enterprise Workspace Primary Navigation',
    tabsNavAria: 'Core Module Quick Switcher',
  },
  console: {
    defaultSpaceName: 'Digital Office',
    onboardingTip: 'Restart onboarding dialogue or 3D office tour',
    onboardingBtn: 'Onboarding',
    localProjectTip: 'Connect a local folder or create a session code/doc project with AI assistance',
    tokenUsageTip: 'Your cumulative LLM tokens consumed in this workspace',
    promptExampleHint: '{tip} (Example: "{prompt}")',
  },
  reception: {
    startOnboardingBtn: 'Start Onboarding Chat',
    editProfileBtn: 'Complete Profile',
  },
  hud: {
    floorSwitchAria: 'Campus floor switcher',
    atmosphereTriggerTitle: 'Switch morning/day/dusk/night lighting & weather',
    timeSectionTitle: 'Time & Lighting (synced with 3D clock tower)',
    weatherSectionTitle: 'Campus Weather',
    architectTitle: 'Open blueprint grid to add/decorate departments, arrange seats, and deploy AI workers',
    architectExit: 'Exit Layout',
    architectOpen: 'Layout Mode',
    manageBtn: 'Appearance & Admin',
    avatarDesc: 'Switch 3D desk figurine style (Pets / Chibi Avatars)',
    screensaverDesc: 'Switch idle monitor screen theme',
    brandDesc: 'Edit company brand name, accent color, logo, and AI seats',
    ledgerDesc: 'Filter and export directive records and status history',
  },
  floorPlan: {
    compassTitle: 'N ↑ Floor Plan',
    deptFallbackInitial: 'D',
    loungeZone: 'Lounge',
    receptionCorridor: 'Reception & Main Corridor',
    teaCorner: 'Tea Bar',
    atriumWater: 'Atrium Courtyard',
    amenityDiscussion: 'Discussion',
    amenityWhiteboard: 'Whiteboard',
    amenityPantry: 'Pantry',
    standbyTopic: 'Standby',
    styles: {
      executive_oak: 'Executive Oak Suite',
      tech_lab: 'Engineering Tech Lab',
      creative_terrazzo: 'Creative Skylight Studio',
      media_studio: 'Media Production Pod',
      finance_vault: 'Finance & Legal Study',
      ops_command: 'Operations Command Deck',
      product_atelier: 'Product Pitch Atelier',
      hr_bookcafe: 'People & Culture Bookcafe',
      ops_carpet: 'Warm Collaboration Hall',
    },
    defaultStyle: 'Standard Workspace',
  },
  memberList: {
    kpisAria: 'Team Status Overview',
    totalSeats: 'Total Seats',
    workingCount: 'Active Tasks',
    aiWorkers: 'AI Digital Workers',
    pendingDirectives: 'Pending Directives',
    aiSeatPill: 'AI Seat',
    seatNumber: 'Seat #{index}',
    standbyHint: 'Seat on standby — click to inspect timeline or issue a directive',
  },
  ledger: {
    allSendersPlaceholder: 'All issuers',
    allTargetsPlaceholder: 'All recipients / AI seats',
    historicalAISeat: 'Archived AI Seat #{id}',
    historicalMember: 'Archived Member #{id}',
  },
  atmosphere: {
    timeOptions: {
      auto: { label: 'Follow Real Time', hint: 'Sync lighting automatically with your local clock' },
      morning: { label: 'Morning Glow', hint: '08:30 soft morning light and mist' },
      day: { label: 'Sunny Midday', hint: '14:00 bright warm clay sunlight' },
      dusk: { label: 'Golden Dusk', hint: '18:15 amber sunset and warm lamps' },
      night: { label: 'Quiet Night', hint: '21:30 indigo night and cozy interior lights' },
    },
    weatherOptions: {
      clear: { label: 'Clear Breeze', hint: 'Warm sunlit particles drifting gently' },
      rain: { label: 'Rainy Focus', hint: 'Soft courtyard rain with cozy indoor warmth' },
      snow: { label: 'Gentle Snow', hint: 'Light snowflakes across lawns and canopies' },
      blossom: { label: 'Spring Blossoms', hint: 'Pink petals drifting past the trees' },
    },
    weekdays: ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'],
    todayFallback: 'Today',
    periods: { morning: 'Morning', day: 'Afternoon', dusk: 'Dusk', night: 'Night' },
    weathers: { clear: 'Clear', rain: 'Rainy', snow: 'Snowy', blossom: 'Blossom' },
    summaryOrder: 'weatherSpacePeriod',
  },
  realWeather: {
    clear: 'Clear sky',
    partlyCloudy: 'Partly cloudy',
    fog: 'Foggy',
    drizzle: 'Drizzle',
    freezingDrizzle: 'Freezing drizzle',
    rain: 'Rain',
    freezingRain: 'Freezing rain',
    snow: 'Snow',
    snowGrains: 'Snow grains',
    rainShowers: 'Rain showers',
    snowShowers: 'Snow showers',
    thunderstorm: 'Thunderstorm',
    thunderstormHail: 'Thunderstorm with hail',
    unknown: 'Unknown weather',
    humidityFormat: '{desc} {temp}°C RH {humidity}%',
  },
  workstation: {
    sleeping: '💤 Offline',
    pendingDirective: '❗ Directive ×{count}',
    needHelp: '⚠️ Needs Help',
    waitingApproval: '📋 Pending Review',
    aiRunning: '⚡ AI Running',
    workingFallback: 'Working',
    aiStandby: '🤖 AI Ready',
    idleRest: '☕ On Break',
    sharedSeatName: 'Shared Seat #{index}',
    isoAIRunningFallback: 'AI Running',
    isoAIStandbyFallback: 'AI Ready',
    isoMePill: 'Me',
    isoFocusPill: 'Focus',
  },
  sceneAttention: {
    blocked: 'Blocked',
    pendingDirective: 'Pending directives',
    approval: 'Pending approval',
  },
}

const JA_JP: OfficeUiCopy = {
  chatBar: {
    mentionTitle: '@ 同僚・AI席・ナレッジベースを指定',
    mentionHint: '↑↓ 選択 · Enter 確定',
    mentionEmpty: '指定可能な同僚・AI席・KBがありません',
    slashTitle: '/ クイック業務コマンド（権限に応じて表示）',
    slashHint: '↑↓ 選択 · Enter 実行',
    slashEmpty: '一致する業務コマンドがありません',
    targetLabel: '対象',
    fillToEditBtn: '入力欄で編集',
    quickSendBtn: '今すぐ送信',
    toolsDrawerTitle: 'クイックコマンド＆ツール',
    sceneQuickTitle: 'シーン別クイック起動（{scene}）',
    slashMenuBtn: '業務コマンド一覧',
    templatePickerBtn: '公文・指示テンプレート',
    globalSearchBtn: 'グローバル検索 ⌘K',
    onboardingBtn: 'オンボーディング会話',
    onboardingAria: '新規アカウント向けオンボーディング会話',
    dismissOnboardingAria: '今はスキップ',
    toolboxTitle: 'クイック案内・リアルタイム通知・ツールを開く',
    toolboxLabel: 'ツール箱',
    mentionBtnTitle: '@ 同僚・AI席・KB・ローカルファイルを指定',
    mentionBtnLabel: 'メンション',
    panelCollapseTip: '右側のチャットパネルを閉じる',
    panelExpandTip: '右側のチャットパネルを開く',
    panelCollapseLabel: '閉じる',
    panelExpandLabel: 'チャット',
    focusPrefix: 'フォーカス：{name}',
    zonePrefix: 'エリア：{name}',
    aiWorkerFallback: 'AIデジタル社員',
    sharedSeatFallback: '共有席',
    colleagueFallback: '同僚',
    localProjectDetail: 'ローカルプロジェクト · {name}',
    badgeKb: 'KB',
    badgeFile: 'ファイル',
    badgePerson: '人',
    kbCompanyShared: '全社共有KB',
    kbDeptShared: '部門共有KB',
    kbPersonal: '個人KB',
    kbVisible: '参照可能KB',
    localSnippetHeader: '[ローカルプロジェクト「{project}」抜粋：{file}]',
  },
  topNav: {
    mainNavAria: 'エンタープライズワークスペース主ナビゲーション',
    tabsNavAria: '主要モジュール切替',
  },
  console: {
    defaultSpaceName: 'デジタルオフィス',
    onboardingTip: 'オンボーディング会話または3Dオフィス案内を再開',
    onboardingBtn: '導入ガイド',
    localProjectTip: 'ローカルフォルダを接続してAIとコード・文書を共同編集',
    tokenUsageTip: 'このワークスペースで消費した累計LLMトークン数',
    promptExampleHint: '{tip}（例：「{prompt}」）',
  },
  reception: {
    startOnboardingBtn: '導入ガイド会話を開始',
    editProfileBtn: 'プロフィールを充実',
  },
  hud: {
    floorSwitchAria: 'フロア切替',
    atmosphereTriggerTitle: '時間帯の照明と天気を切り替え',
    timeSectionTitle: '時間帯とライティング（3D時計塔連動）',
    weatherSectionTitle: 'キャンパスの天気',
    architectTitle: '設計グリッドを開き部門レイアウトやAI社員配置を編集',
    architectExit: '配置終了',
    architectOpen: 'エリア配置',
    manageBtn: '外観と管理',
    avatarDesc: '3Dデスクフィギュア外観を切替（ペット / デフォルメ人型）',
    screensaverDesc: '待機時モニター画面スタイルを切替',
    brandDesc: 'ブランド名・テーマ色・ロゴ・共有席を編集',
    ledgerDesc: '業務指示とステータス履歴を検索・エクスポート',
  },
  floorPlan: {
    compassTitle: 'N ↑ フロア平面図',
    deptFallbackInitial: '部',
    loungeZone: '商談エリア',
    receptionCorridor: '受付・メイン回廊',
    teaCorner: 'ティーコーナー',
    atriumWater: '中庭水景',
    amenityDiscussion: '会議スペース',
    amenityWhiteboard: 'ホワイトボード',
    amenityPantry: 'パントリー',
    standbyTopic: '待機中',
    styles: {
      executive_oak: '役員応接ラウンジ',
      tech_lab: '開発エンジニアラボ',
      creative_terrazzo: '天窓クリエイティブ工房',
      media_studio: '新メディア撮影ポッド',
      finance_vault: '財務・法務スタディ',
      ops_command: '運用コマンドセンター',
      product_atelier: '製品ピッチアトリエ',
      hr_bookcafe: '木調ブックカフェ室',
      ops_carpet: '協働オフィスホール',
    },
    defaultStyle: '標準オフィス',
  },
  memberList: {
    kpisAria: 'チーム状況サマリー',
    totalSeats: '総在籍席',
    workingCount: '進行中タスク',
    aiWorkers: 'AIデジタル社員',
    pendingDirectives: '未対応指示',
    aiSeatPill: 'AI席',
    seatNumber: '#{index}番席',
    standbyHint: '待機中です。クリックしてタイムライン確認や指示発行ができます',
  },
  ledger: {
    allSendersPlaceholder: 'すべての発行者',
    allTargetsPlaceholder: 'すべての対象者 / AI社員',
    historicalAISeat: '過去のAI席 #{id}',
    historicalMember: '過去のメンバー #{id}',
  },
  atmosphere: {
    timeOptions: {
      auto: { label: '実時間に連動', hint: 'ローカル時刻に合わせて朝昼夕夜を自動切替' },
      morning: { label: '朝の光', hint: '08:30 柔らかな朝陽と爽やかな朝霧' },
      day: { label: '暖かな日中', hint: '14:00 明るく澄んだクレイの陽射し' },
      dusk: { label: '夕暮れ', hint: '18:15 琥珀色の夕日と暖色ランプ' },
      night: { label: '静かな夜', hint: '21:30 藍色の夜空と温かい室内照明' },
    },
    weatherOptions: {
      clear: { label: '晴れ・そよ風', hint: '暖かな陽射しが穏やかに差し込む' },
      rain: { label: '雨音のオフィス', hint: '中庭の細雨と落ち着いた室内空間' },
      snow: { label: '舞う雪', hint: '芝生や庇に舞い降りる軽やかな雪' },
      blossom: { label: '桜吹雪', hint: '春の淡い花びらが梢を舞う' },
    },
    weekdays: ['日', '月', '火', '水', '木', '金', '土'],
    todayFallback: '今日',
    periods: { morning: '朝', day: '午後', dusk: '夕方', night: '夜' },
    weathers: { clear: '晴れ', rain: '小雨', snow: '雪', blossom: '桜風' },
    summaryOrder: 'weatherSpacePeriod',
  },
  realWeather: {
    clear: '快晴',
    partlyCloudy: '晴れ時々曇り',
    fog: '霧',
    drizzle: '霧雨',
    freezingDrizzle: '着氷性霧雨',
    rain: '雨',
    freezingRain: '着氷性の雨',
    snow: '雪',
    snowGrains: '霧雪',
    rainShowers: 'にわか雨',
    snowShowers: 'にわか雪',
    thunderstorm: '雷雨',
    thunderstormHail: 'ひょうを伴う雷雨',
    unknown: '不明な天気',
    humidityFormat: '{desc} {temp}°C 湿度{humidity}%',
  },
  workstation: {
    sleeping: '💤 オフライン',
    pendingDirective: '❗ 指示 ×{count}',
    needHelp: '⚠️ 要支援',
    waitingApproval: '📋 確認待ち',
    aiRunning: '⚡ AI稼働中',
    workingFallback: '作業中',
    aiStandby: '🤖 AI待機',
    idleRest: '☕ 休憩中',
    sharedSeatName: '共有席 #{index}',
    isoAIRunningFallback: 'AI稼働中',
    isoAIStandbyFallback: 'AI待機',
    isoMePill: '自分',
    isoFocusPill: '集中',
  },
  sceneAttention: {
    blocked: 'ブロック中',
    pendingDirective: '未対応の指示あり',
    approval: '承認待ち',
  },
}

const KO_KR: OfficeUiCopy = {
  chatBar: {
    mentionTitle: '@ 동료, AI 좌석 또는 지식 베이스 선택',
    mentionHint: '↑↓ 선택 · Enter 확인',
    mentionEmpty: '멘션 가능한 동료, AI 좌석 또는 KB가 없습니다',
    slashTitle: '/ 빠른 업무 명령(권한별 표시)',
    slashHint: '↑↓ 선택 · Enter 실행',
    slashEmpty: '일치하는 업무 명령이 없습니다',
    targetLabel: '대상',
    fillToEditBtn: '입력창에 채우기',
    quickSendBtn: '바로 보내기',
    toolsDrawerTitle: '빠른 명령 및 도구',
    sceneQuickTitle: '상황별 빠른 실행 ({scene})',
    slashMenuBtn: '업무 명령 메뉴',
    templatePickerBtn: '공문/지시 템플릿',
    globalSearchBtn: '전역 검색 ⌘K',
    onboardingBtn: '온보딩 대화',
    onboardingAria: '신규 계정 온보딩 대화',
    dismissOnboardingAria: '온보딩 건너뛰기',
    toolboxTitle: '빠른 안내, 실시간 알림 및 세션 도구 열기',
    toolboxLabel: '도구함',
    mentionBtnTitle: '@ 동료, AI 좌석, KB 또는 로컬 파일 멘션',
    mentionBtnLabel: '멘션',
    panelCollapseTip: '오른쪽 채팅 패널 접기',
    panelExpandTip: '오른쪽 채팅 패널 펼치기',
    panelCollapseLabel: '접기',
    panelExpandLabel: '채팅창',
    focusPrefix: '포커스: {name}',
    zonePrefix: '구역: {name}',
    aiWorkerFallback: 'AI 디지털 직원',
    sharedSeatFallback: '공유 좌석',
    colleagueFallback: '동료',
    localProjectDetail: '로컬 프로젝트 · {name}',
    badgeKb: 'KB',
    badgeFile: '파일',
    badgePerson: '사람',
    kbCompanyShared: '전사 공유 KB',
    kbDeptShared: '부서 공유 KB',
    kbPersonal: '개인 KB',
    kbVisible: '열람 가능 KB',
    localSnippetHeader: '[로컬 프로젝트 "{project}" 파일 일부: {file}]',
  },
  topNav: {
    mainNavAria: '엔터프라이즈 워크스페이스 주 탐색',
    tabsNavAria: '핵심 모듈 빠른 전환',
  },
  console: {
    defaultSpaceName: '디지털 오피스',
    onboardingTip: '온보딩 대화 또는 3D 오피스 안내 다시 열기',
    onboardingBtn: '온보딩',
    localProjectTip: '로컬 폴더를 연결해 AI와 코드/문서를 공동 편집',
    tokenUsageTip: '현재 공간에서 본인이 누적 사용한 LLM 토큰 수',
    promptExampleHint: '{tip} (예시: "{prompt}")',
  },
  reception: {
    startOnboardingBtn: '온보딩 대화 시작',
    editProfileBtn: '프로필 완성',
  },
  hud: {
    floorSwitchAria: '캠퍼스 층 전환',
    atmosphereTriggerTitle: '시간대 조명 및 날씨 분위기 전환',
    timeSectionTitle: '시간 및 조명 (3D 시계탑 연동)',
    weatherSectionTitle: '캠퍼스 날씨',
    architectTitle: '설계 그리드를 열어 부서 공간, 좌석 및 AI 직원을 배치',
    architectExit: '배치 종료',
    architectOpen: '공간 배치',
    manageBtn: '외관 및 관리',
    avatarDesc: '3D 데스크 피규어 스타일 전환 (펫 / SD 캐릭터)',
    screensaverDesc: '유휴 모니터 대기 화면 테마 전환',
    brandDesc: '브랜드명, 테마 색상, 로고 및 공유 좌석 편집',
    ledgerDesc: '업무 지시 및 상태 이력 검색/내보내기',
  },
  floorPlan: {
    compassTitle: 'N ↑ 건축 평면도',
    deptFallbackInitial: '부',
    loungeZone: '미팅 라운지',
    receptionCorridor: '리셉션 및 메인 복도',
    teaCorner: '티 바',
    atriumWater: '아트리움 수경',
    amenityDiscussion: '토론 구역',
    amenityWhiteboard: '화이트보드',
    amenityPantry: '탕비실',
    standbyTopic: '대기 중',
    styles: {
      executive_oak: '임원 다실 의사결정홀',
      tech_lab: '엔지니어링 테크 랩',
      creative_terrazzo: '채광 크리에이티브 공방',
      media_studio: '뉴미디어 스튜디오 포드',
      finance_vault: '재무·법무 서재',
      ops_command: '운영 지휘 센터',
      product_atelier: '프로덕트 피치 아틀리에',
      hr_bookcafe: '원목 북카페 문화실',
      ops_carpet: '협업 오피스 홀',
    },
    defaultStyle: '표준 업무 공간',
  },
  memberList: {
    kpisAria: '팀 현황 개요',
    totalSeats: '전체 좌석',
    workingCount: '진행 중 작업',
    aiWorkers: 'AI 디지털 직원',
    pendingDirectives: '대기 중 지시',
    aiSeatPill: 'AI 좌석',
    seatNumber: '#{index}번 자리',
    standbyHint: '대기 중입니다. 클릭하여 타임라인을 보거나 지시를 내릴 수 있습니다',
  },
  ledger: {
    allSendersPlaceholder: '전체 발신자',
    allTargetsPlaceholder: '전체 수신자 / AI 직원',
    historicalAISeat: '이전 AI 좌석 #{id}',
    historicalMember: '이전 구성원 #{id}',
  },
  atmosphere: {
    timeOptions: {
      auto: { label: '실시간 연동', hint: '로컬 시계에 맞춰 아침/낮/저녁/밤 자동 전환' },
      morning: { label: '아침 햇살', hint: '08:30 부드러운 아침 빛과 상쾌한 안개' },
      day: { label: '따뜻한 한낮', hint: '14:00 밝고 선명한 클레이 햇빛' },
      dusk: { label: '황금 노을', hint: '18:15 호박빛 노을과 따뜻한 조명' },
      night: { label: '고요한 밤', hint: '21:30 남색 밤하늘과 아늑한 실내등' },
    },
    weatherOptions: {
      clear: { label: '맑고 산들바람', hint: '따뜻한 햇살 먼지가 부드럽게 떠다님' },
      rain: { label: '빗소리 오피스', hint: '안뜰의 가는 빗줄기와 아늑한 실내' },
      snow: { label: '내리는 눈', hint: '잔디와 처마 위로 흩날리는 눈송이' },
      blossom: { label: '벚꽃 흩날림', hint: '봄바람에 날리는 분홍 꽃잎' },
    },
    weekdays: ['일', '월', '화', '수', '목', '금', '토'],
    todayFallback: '오늘',
    periods: { morning: '아침', day: '오후', dusk: '저녁', night: '밤' },
    weathers: { clear: '맑음', rain: '비', snow: '눈', blossom: '꽃바람' },
    summaryOrder: 'weatherSpacePeriod',
  },
  realWeather: {
    clear: '맑음',
    partlyCloudy: '구름 조금',
    fog: '안개',
    drizzle: '이슬비',
    freezingDrizzle: '어는 이슬비',
    rain: '비',
    freezingRain: '어는 비',
    snow: '눈',
    snowGrains: '싸락눈',
    rainShowers: '소나기',
    snowShowers: '소낙눈',
    thunderstorm: '뇌우',
    thunderstormHail: '우박 동반 뇌우',
    unknown: '알 수 없는 날씨',
    humidityFormat: '{desc} {temp}°C 습도 {humidity}%',
  },
  workstation: {
    sleeping: '💤 오프라인',
    pendingDirective: '❗ 지시 ×{count}',
    needHelp: '⚠️ 지원 필요',
    waitingApproval: '📋 검토 대기',
    aiRunning: '⚡ AI 실행 중',
    workingFallback: '업무 중',
    aiStandby: '🤖 AI 대기',
    idleRest: '☕ 휴식 중',
    sharedSeatName: '공유 좌석 #{index}',
    isoAIRunningFallback: 'AI 실행 중',
    isoAIStandbyFallback: 'AI 대기',
    isoMePill: '나',
    isoFocusPill: '집중',
  },
  sceneAttention: {
    blocked: '차단됨',
    pendingDirective: '대기 중 지시 있음',
    approval: '승인 대기',
  },
}

const RU_RU: OfficeUiCopy = {
  chatBar: {
    mentionTitle: '@ Упомянуть коллегу, ИИ-место или БЗ',
    mentionHint: '↑↓ Выбор · Enter Подтвердить',
    mentionEmpty: 'Нет доступных коллег, ИИ-мест или БЗ',
    slashTitle: '/ Быстрые бизнес-команды (по роли)',
    slashHint: '↑↓ Выбор · Enter Запустить',
    slashEmpty: 'Нет подходящих команд',
    targetLabel: 'Объект',
    fillToEditBtn: 'Заполнить',
    quickSendBtn: 'Отправить',
    toolsDrawerTitle: 'Быстрые команды и инструменты',
    sceneQuickTitle: 'Быстрый запуск ({scene})',
    slashMenuBtn: 'Меню команд',
    templatePickerBtn: 'Шаблоны документов/поручений',
    globalSearchBtn: 'Глобальный поиск ⌘K',
    onboardingBtn: 'Вводный диалог',
    onboardingAria: 'Вводный диалог для нового аккаунта',
    dismissOnboardingAria: 'Пропустить вводный гид',
    toolboxTitle: 'Открыть быстрые сценарии, сводку и инструменты сеанса',
    toolboxLabel: 'Инструменты',
    mentionBtnTitle: '@ Упомянуть коллегу, ИИ-место, БЗ или локальный файл',
    mentionBtnLabel: 'Упомянуть',
    panelCollapseTip: 'Свернуть панель чата',
    panelExpandTip: 'Развернуть панель чата',
    panelCollapseLabel: 'Скрыть',
    panelExpandLabel: 'Чат',
    focusPrefix: 'Фокус: {name}',
    zonePrefix: 'Зона: {name}',
    aiWorkerFallback: 'ИИ-сотрудник',
    sharedSeatFallback: 'Общее место',
    colleagueFallback: 'Коллега',
    localProjectDetail: 'Локальный проект · {name}',
    badgeKb: 'БЗ',
    badgeFile: 'Файл',
    badgePerson: 'Чел.',
    kbCompanyShared: 'Общая БЗ компании',
    kbDeptShared: 'Общая БЗ отдела',
    kbPersonal: 'Личная БЗ',
    kbVisible: 'Доступная БЗ',
    localSnippetHeader: '[Фрагмент файла локального проекта «{project}»: {file}]',
  },
  topNav: {
    mainNavAria: 'Основная навигация рабочего пространства',
    tabsNavAria: 'Быстрое переключение модулей',
  },
  console: {
    defaultSpaceName: 'Цифровой офис',
    onboardingTip: 'Перезапустить вводный диалог или тур по 3D-офису',
    onboardingBtn: 'Гид',
    localProjectTip: 'Подключить локальную папку или создать проект кода/документов с ИИ',
    tokenUsageTip: 'Ваш суммарный расход токенов LLM в этом пространстве',
    promptExampleHint: '{tip} (Пример: «{prompt}»)',
  },
  reception: {
    startOnboardingBtn: 'Начать вводный диалог',
    editProfileBtn: 'Заполнить профиль',
  },
  hud: {
    floorSwitchAria: 'Переключение этажей кампуса',
    atmosphereTriggerTitle: 'Переключить освещение и погоду кампуса',
    timeSectionTitle: 'Время и освещение (синхронизировано с 3D-башней)',
    weatherSectionTitle: 'Погода кампуса',
    architectTitle: 'Открыть чертёжную сетку для планировки отделов и ИИ-мест',
    architectExit: 'Выйти из плана',
    architectOpen: 'Планировка',
    manageBtn: 'Вид и управление',
    avatarDesc: 'Стиль 3D-фигурок на рабочих местах (Питомцы / Персонажи)',
    screensaverDesc: 'Стиль заставки мониторов в режиме ожидания',
    brandDesc: 'Изменить название бренда, цвет, логотип и общие места',
    ledgerDesc: 'Поиск и экспорт журнала поручений и статусов',
  },
  floorPlan: {
    compassTitle: 'N ↑ План этажа',
    deptFallbackInitial: 'О',
    loungeZone: 'Переговорная',
    receptionCorridor: 'Ресепшн и главный коридор',
    teaCorner: 'Чайный уголок',
    atriumWater: 'Атриум',
    amenityDiscussion: 'Обсуждения',
    amenityWhiteboard: 'Доска',
    amenityPantry: 'Кухня',
    standbyTopic: 'Готов к работе',
    styles: {
      executive_oak: 'Кабинет руководства',
      tech_lab: 'Инженерная лаборатория',
      creative_terrazzo: 'Творческая студия',
      media_studio: 'Медиа-студия',
      finance_vault: 'Финансово-правовой зал',
      ops_command: 'Операционный центр',
      product_atelier: 'Продуктовое ателье',
      hr_bookcafe: 'Книжное кафе HR',
      ops_carpet: 'Зал совместной работы',
    },
    defaultStyle: 'Стандартная зона',
  },
  memberList: {
    kpisAria: 'Сводка состояния команды',
    totalSeats: 'Всего мест',
    workingCount: 'В работе',
    aiWorkers: 'ИИ-сотрудники',
    pendingDirectives: 'Ожидают поручений',
    aiSeatPill: 'ИИ-место',
    seatNumber: 'Место #{index}',
    standbyHint: 'Место в режиме ожидания — нажмите для просмотра ленты или поручения',
  },
  ledger: {
    allSendersPlaceholder: 'Все отправители',
    allTargetsPlaceholder: 'Все получатели / ИИ',
    historicalAISeat: 'Архивное ИИ-место #{id}',
    historicalMember: 'Архивный участник #{id}',
  },
  atmosphere: {
    timeOptions: {
      auto: { label: 'Реальное время', hint: 'Автоматическое освещение по локальным часам' },
      morning: { label: 'Утренний свет', hint: '08:30 мягкий утренний свет и лёгкая дымка' },
      day: { label: 'Солнечный день', hint: '14:00 яркий тёплый дневной свет' },
      dusk: { label: 'Золотой закат', hint: '18:15 янтарный закат и тёплые лампы' },
      night: { label: 'Тихая ночь', hint: '21:30 тёмно-синяя ночь и уютный свет внутри' },
    },
    weatherOptions: {
      clear: { label: 'Ясно и бриз', hint: 'Тёплый солнечный свет и лёгкий воздух' },
      rain: { label: 'Дождь во дворе', hint: 'Лёгкий дождь за окном и уют внутри' },
      snow: { label: 'Лёгкий снег', hint: 'Снежинки кружатся над газоном и навесами' },
      blossom: { label: 'Весенние лепестки', hint: 'Розовые лепестки летят по ветру' },
    },
    weekdays: ['Вс', 'Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб'],
    todayFallback: 'Сегодня',
    periods: { morning: 'Утро', day: 'День', dusk: 'Закат', night: 'Ночь' },
    weathers: { clear: 'Ясно', rain: 'Дождь', snow: 'Снег', blossom: 'Цветение' },
    summaryOrder: 'weatherSpacePeriod',
  },
  realWeather: {
    clear: 'Ясно',
    partlyCloudy: 'Переменная облачность',
    fog: 'Туман',
    drizzle: 'Морось',
    freezingDrizzle: 'Ледяная морось',
    rain: 'Дождь',
    freezingRain: 'Ледяной дождь',
    snow: 'Снег',
    snowGrains: 'Снежная крупа',
    rainShowers: 'Ливень',
    snowShowers: 'Снегопад',
    thunderstorm: 'Гроза',
    thunderstormHail: 'Гроза с градом',
    unknown: 'Неизвестная погода',
    humidityFormat: '{desc} {temp}°C влажн. {humidity}%',
  },
  workstation: {
    sleeping: '💤 Офлайн',
    pendingDirective: '❗ Поруч. ×{count}',
    needHelp: '⚠️ Нужна помощь',
    waitingApproval: '📋 На проверке',
    aiRunning: '⚡ ИИ работает',
    workingFallback: 'В работе',
    aiStandby: '🤖 ИИ готов',
    idleRest: '☕ Перерыв',
    sharedSeatName: 'Общее место #{index}',
    isoAIRunningFallback: 'ИИ работает',
    isoAIStandbyFallback: 'ИИ готов',
    isoMePill: 'Я',
    isoFocusPill: 'Фокус',
  },
  sceneAttention: {
    blocked: 'Заблокировано',
    pendingDirective: 'Есть поручения',
    approval: 'Ждёт одобрения',
  },
}

const BUNDLES: Record<BrandLocale, OfficeUiCopy> = {
  'zh-CN': ZH_CN,
  'zh-TW': ZH_TW,
  'en-US': EN_US,
  'ja-JP': JA_JP,
  'ko-KR': KO_KR,
  'ru-RU': RU_RU,
}

export function getOfficeUiCopy(locale?: string): OfficeUiCopy {
  return BUNDLES[normalizeBrandLocale(locale ?? resolveActiveLocale())]
}

export function fmtOfficeUi(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}
