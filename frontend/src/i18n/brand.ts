// 品牌文案覆盖层（任务89/A48 补遗②）。
//
// 为什么要有这一层：品牌词散在上游 6 个语言包、13+ 个 key 里，改名要全文
// 搜索替换；上游正在拆 i18n 懒加载，混在通用 key 里的品牌词可能在他们的
// 重构中被当成未引用 key 裁掉。这里把所有品牌相关文案收口到本文件：
//   - 上游 locales/*.ts 一个字符都不改（它们继续作为「基线文案」）；
//   - index.ts 组装 messages 时叠加本文件；
//   - 改名只改 BRAND_NAMES，一处生效，全站跟随。
//
// 新增语言或上游新增品牌文案时：在 BRAND_NAMES 与 BRAND_TEMPLATES 补对应
// 条目，brand.test.ts 会拦住漏网（扫描上游语言包里的品牌词，未覆盖即失败）。

export const BRAND_LOCALES = ['zh-CN', 'zh-TW', 'en-US', 'ja-JP', 'ko-KR', 'ru-RU'] as const

export type BrandLocale = (typeof BRAND_LOCALES)[number]

/** 唯一品牌名来源：改名只改这里（6 个语言各自的名字）。 */
export const BRAND_NAMES: Record<BrandLocale, string> = {
  'zh-CN': '风帆',
  'zh-TW': '風帆',
  'en-US': 'Fengfan',
  'ja-JP': '風帆',
  'ko-KR': '펑판',
  'ru-RU': 'Фэнфань',
}

/**
 * 受品牌影响的 i18n key 全集。覆盖上游语言包里所有含品牌/旧产品名的文案，
 * 以及 newUserGuide 里仍写着 WeKnora 的两处（en/ja 已写 Fengfan，中/韩/俄
 * 还是 WeKnora——统一由覆盖层收口）。
 */
export const BRAND_OVERRIDE_PATHS = [
  'app.title',
  'app.description',
  'auth.productName',
  'createChat.title',
  'assistant.title',
  'assistant.help.title',
  'automation.description',
  'automation.addHint',
  'automation.editor.sections.basic.desc',
  'knowledgeEditor.activity.viaAssistant',
  'embedPublish.webhookUrlDesc',
  'newUserGuide.steps.assistant.title',
  'newUserGuide.steps.assistant.desc',
  'newUserGuide.steps.welcome.title',
  'newUserGuide.steps.knowledge.desc',
] as const

export type BrandOverridePath = (typeof BRAND_OVERRIDE_PATHS)[number]

/**
 * 品牌相关文案模板。`{brand}` 由 BRAND_NAMES 展开；模板本身不含任何写死的
 * 品牌名，改 BRAND_NAMES 一处即可全量跟随。
 */
const BRAND_TEMPLATES: Record<BrandLocale, Record<BrandOverridePath, string>> = {
  'zh-CN': {
    'app.title': '{brand}',
    'app.description': '{brand}：大语言模型驱动的企业知识问答、智能体与文档工作流平台。',
    'auth.productName': '{brand}',
    'createChat.title': 'Hi，我是{brand}，让你的知识触手可及',
    'assistant.title': '{brand}助手',
    'assistant.help.title': '{brand}助手能做什么',
    'automation.description': '让{brand}助手按计划以你的身份执行任务，结果和待审批事项会通知你。',
    'automation.addHint': '也可以直接让{brand}助手帮你创建',
    'automation.editor.sections.basic.desc':
      '任务由{brand}助手执行。需要其他智能体时，请在任务中写明委派对象和工作。',
    'knowledgeEditor.activity.viaAssistant': '经{brand}助手',
    'embedPublish.webhookUrlDesc':
      '可选。访客发消息与助手回复完成时，{brand}会向该 HTTPS 地址 POST 事件（message_sent / message_received）。',
    'newUserGuide.steps.assistant.title': '认识{brand}助手',
    'newUserGuide.steps.assistant.desc':
      '可以问{brand}的版本、功能和配置，也可以结合当前页面，以你的身份创建智能体、设置定时任务或整理知识。',
    'newUserGuide.steps.welcome.title': '欢迎使用 {brand}',
    'newUserGuide.steps.knowledge.desc':
      '知识库是一切的起点：上传文档、网页或 FAQ，{brand} 会自动解析并建立索引。点击这里进入知识库。',
  },
  'zh-TW': {
    'app.title': '{brand}',
    'app.description': '{brand}：大型語言模型驅動的企業知識問答、智慧代理與文件工作流平台。',
    'auth.productName': '{brand}',
    'createChat.title': 'Hi，我是{brand}，讓你的知識觸手可及',
    'assistant.title': '{brand}助手',
    'assistant.help.title': '{brand}助手能做什麼',
    'automation.description': '讓{brand}助手按排程以你的身分執行任務，結果與待審批事項會通知你。',
    'automation.addHint': '也可以直接請{brand}助手幫你建立',
    'automation.editor.sections.basic.desc':
      '任務由{brand}助手執行。需要其他智慧代理時，請在任務中寫明委派對象與工作。',
    'knowledgeEditor.activity.viaAssistant': '經{brand}助手',
    'embedPublish.webhookUrlDesc':
      '可選。訪客發訊息與助手回覆完成時，{brand}會向該 HTTPS 地址 POST 事件（message_sent / message_received）。',
    'newUserGuide.steps.assistant.title': '認識{brand}助手',
    'newUserGuide.steps.assistant.desc':
      '可以詢問{brand}的版本、功能與設定，也可以結合目前頁面，以你的身分建立智慧代理、設定定時任務或整理知識。',
    'newUserGuide.steps.welcome.title': '歡迎使用 {brand}',
    'newUserGuide.steps.knowledge.desc':
      '知識庫是一切的起點：上傳文件、網頁或 FAQ，{brand} 會自動解析並建立索引。點擊這裡進入知識庫。',
  },
  'en-US': {
    'app.title': '{brand}',
    'app.description': '{brand}: an LLM-powered enterprise platform for knowledge Q&A, agents and document workflows.',
    'auth.productName': '{brand}',
    'createChat.title': 'Hi, I am {brand} — your knowledge, within reach',
    'assistant.title': '{brand} Assistant',
    'assistant.help.title': 'What the {brand} assistant can do',
    'automation.description':
      'Have the {brand} assistant run tasks on a schedule as you. You are notified of results and pending approvals.',
    'automation.addHint': 'Or ask the {brand} assistant to set one up',
    'automation.editor.sections.basic.desc':
      'The {brand} assistant runs each task. To delegate work, name the agents and their assignments in the task.',
    'knowledgeEditor.activity.viaAssistant': 'Via {brand} Assistant',
    'embedPublish.webhookUrlDesc':
      'Optional. {brand} POSTs message_sent / message_received events to this HTTPS endpoint.',
    'newUserGuide.steps.assistant.title': 'Meet the {brand} Assistant',
    'newUserGuide.steps.assistant.desc':
      'Ask about {brand} versions, features and setup. Using the current page as context, the assistant can create agents, schedule tasks and organize knowledge on your behalf, within your permissions.',
    'newUserGuide.steps.welcome.title': 'Welcome to {brand}',
    'newUserGuide.steps.knowledge.desc':
      'Everything starts here: upload documents, web pages or FAQs and {brand} parses and indexes them automatically. Click here to open knowledge bases.',
  },
  'ja-JP': {
    'app.title': '{brand}',
    'app.description':
      '{brand}：大規模言語モデルを活用した企業向けの知識问答、エージェント、ドキュメントワークフロープラットフォーム。',
    'auth.productName': '{brand}',
    'createChat.title': 'こんにちは、{brand}です。あなたのナレッジを、すぐそばに',
    'assistant.title': '{brand}アシスタント',
    'assistant.help.title': '{brand}アシスタントにできること',
    'automation.description':
      '{brand}アシスタントがあなたに代わって定期的にタスクを実行します。結果と承認待ちの操作を通知します。',
    'automation.addHint': '{brand}アシスタントに作成を頼むこともできます',
    'automation.editor.sections.basic.desc':
      '{brand}アシスタントがタスクを実行します。他のエージェントに委任する場合は、タスクに委任先と作業内容を記載してください。',
    'knowledgeEditor.activity.viaAssistant': '{brand}アシスタント経由',
    'embedPublish.webhookUrlDesc':
      '任意。{brand}がmessage_sent / message_receivedイベントをこのHTTPSエンドポイントにPOSTします。',
    'newUserGuide.steps.assistant.title': '{brand}アシスタントのご紹介',
    'newUserGuide.steps.assistant.desc':
      '{brand}のバージョン、機能、設定について質問できます。現在のページをもとに、あなたの権限でエージェントの作成、定期タスクの設定、ナレッジの整理も行えます。',
    'newUserGuide.steps.welcome.title': '{brand}へようこそ',
    'newUserGuide.steps.knowledge.desc':
      'すべてはここから始まります。ドキュメント、Webページ、FAQをアップロードすると、{brand}が自動で解析してインデックスを作成します。ここをクリックしてナレッジベースを開いてください。',
  },
  'ko-KR': {
    'app.title': '{brand}',
    'app.description': '{brand}: 대규모 언어 모델 기반의 기업 지식 Q&A, 에이전트, 문서 워크플로 플랫폼.',
    'auth.productName': '{brand}',
    'createChat.title': '안녕하세요, {brand}입니다 — 당신의 지식을 손끝에',
    'assistant.title': '{brand} 어시스턴트',
    'assistant.help.title': '{brand} 어시스턴트가 할 수 있는 일',
    'automation.description':
      '{brand} 도우미가 예약된 시간에 사용자를 대신해 작업을 실행합니다. 결과와 승인 대기 항목을 알려드립니다.',
    'automation.addHint': '{brand} 어시스턴트에게 만들어 달라고 할 수도 있습니다',
    'automation.editor.sections.basic.desc':
      '{brand} 도우미가 작업을 실행합니다. 다른 에이전트에 위임하려면 작업에 에이전트와 맡길 일을 명시하세요.',
    'knowledgeEditor.activity.viaAssistant': '{brand} 어시스턴트 경유',
    'embedPublish.webhookUrlDesc':
      'Optional. {brand} POSTs message_sent / message_received events to this HTTPS endpoint.',
    'newUserGuide.steps.assistant.title': '{brand} 어시스턴트를 만나보세요',
    'newUserGuide.steps.assistant.desc':
      '{brand}의 버전, 기능, 설정에 대해 질문할 수 있습니다. 현재 페이지를 바탕으로 사용자의 권한 내에서 에이전트를 만들고, 작업을 예약하고, 지식을 정리할 수도 있습니다.',
    'newUserGuide.steps.welcome.title': '{brand}에 오신 것을 환영합니다',
    'newUserGuide.steps.knowledge.desc':
      '모든 것의 시작점입니다. 문서, 웹페이지, FAQ를 업로드하면 {brand}에서 자동으로 분석하고 색인합니다. 여기를 클릭해 지식 베이스로 이동하세요.',
  },
  'ru-RU': {
    'app.title': '{brand}',
    'app.description':
      '{brand}: корпоративная платформа на базе больших языковых моделей для вопросов и ответов по знаниям, агентов и документооборота.',
    'auth.productName': '{brand}',
    'createChat.title': 'Привет, я {brand} — ваши знания всегда под рукой',
    'assistant.title': 'Ассистент {brand}',
    'assistant.help.title': 'Что умеет помощник {brand}',
    'automation.description':
      'Помощник {brand} выполняет задачи по расписанию от вашего имени. О результатах и ожидающих подтверждениях вы получите уведомление.',
    'automation.addHint': 'Или попросите ассистента {brand} создать её',
    'automation.editor.sections.basic.desc':
      'Задачи выполняет помощник {brand}. Для делегирования укажите в задаче агентов и порученную им работу.',
    'knowledgeEditor.activity.viaAssistant': 'Через ассистента {brand}',
    'embedPublish.webhookUrlDesc':
      'Optional. {brand} POSTs message_sent / message_received events to this HTTPS endpoint.',
    'newUserGuide.steps.assistant.title': 'Знакомьтесь: помощник {brand}',
    'newUserGuide.steps.assistant.desc':
      'Задавайте вопросы о версиях, функциях и настройке {brand}. Учитывая текущую страницу, помощник может создавать агентов, планировать задачи и упорядочивать знания от вашего имени, в пределах ваших прав.',
    'newUserGuide.steps.welcome.title': 'Добро пожаловать в {brand}',
    'newUserGuide.steps.knowledge.desc':
      'С этого всё начинается: загружайте документы, веб-страницы или FAQ, и {brand} автоматически разберёт и проиндексирует их. Нажмите здесь, чтобы открыть базы знаний.',
  },
}

function expandTemplate(template: string, brandName: string): string {
  return template.split('{brand}').join(brandName)
}

function setAtPath(target: Record<string, unknown>, dottedPath: string, value: string): void {
  const parts = dottedPath.split('.')
  let cursor = target
  for (let i = 0; i < parts.length - 1; i += 1) {
    const part = parts[i]
    const existing = cursor[part]
    if (existing == null || typeof existing !== 'object') {
      cursor[part] = {}
    }
    cursor = cursor[part] as Record<string, unknown>
  }
  cursor[parts[parts.length - 1]] = value
}

/**
 * 按给定品牌名生成各语言的覆盖树。抽成函数是为了让「改名只改一处」可被
 * 测试直接断言（传一个改名后的 map 即可验证全量跟随）。
 */
export function buildBrandOverrides(
  names: Record<BrandLocale, string> = BRAND_NAMES,
): Record<BrandLocale, Record<string, unknown>> {
  const result = {} as Record<BrandLocale, Record<string, unknown>>
  for (const locale of BRAND_LOCALES) {
    const overrides: Record<string, unknown> = {}
    const templates = BRAND_TEMPLATES[locale]
    for (const path of BRAND_OVERRIDE_PATHS) {
      setAtPath(overrides, path, expandTemplate(templates[path], names[locale]))
    }
    result[locale] = overrides
  }
  return result
}

/** 运行期使用的覆盖表（上游语言包 + 本表 => messages）。 */
export const BRAND_OVERRIDES: Record<BrandLocale, Record<string, unknown>> = buildBrandOverrides()

function deepMerge<T extends Record<string, unknown>>(base: T, overrides: Record<string, unknown>): T {
  const merged: Record<string, unknown> = { ...base }
  for (const [key, value] of Object.entries(overrides)) {
    const current = merged[key]
    if (value != null && typeof value === 'object' && !Array.isArray(value)) {
      const currentObject =
        current != null && typeof current === 'object' && !Array.isArray(current)
          ? (current as Record<string, unknown>)
          : {}
      merged[key] = deepMerge(currentObject, value as Record<string, unknown>)
    } else {
      merged[key] = value
    }
  }
  return merged as T
}

/**
 * 把品牌覆盖层叠加到上游语言包上。返回新对象，不修改传入的 locale 模块
 * （上游对象保持原样，便于测试与热更新时对照）。
 */
export function applyBrandOverrides<T extends Record<BrandLocale, Record<string, unknown>>>(
  messages: T,
): T {
  const merged = {} as T
  for (const locale of BRAND_LOCALES) {
    const bundle = messages[locale]
    const overrides = BRAND_OVERRIDES[locale]
    merged[locale] = bundle && overrides ? deepMerge(bundle, overrides) : bundle
  }
  return merged
}
