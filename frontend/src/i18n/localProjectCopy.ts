// 本地文件夹项目工作区 + 运行时 HTML 文档元数据六语言文案层（零上游 locales/*.ts 冲突）。
import { BRAND_LOCALES, BRAND_NAMES, type BrandLocale } from './brand.ts'

export interface DocumentMetaCopy {
  htmlLang: string
  title: string
  keywords: string
  description: string
}

export const DOCUMENT_META_BY_LOCALE: Record<BrandLocale, DocumentMetaCopy> = {
  'zh-CN': {
    htmlLang: 'zh-CN',
    title: BRAND_NAMES['zh-CN'],
    keywords: '知识问答、企业智能助手、文档问答、智能体、风帆',
    description: '风帆：大语言模型驱动的企业级智能知识库与协同助手平台。',
  },
  'zh-TW': {
    htmlLang: 'zh-TW',
    title: BRAND_NAMES['zh-TW'],
    keywords: '知識問答、企業智慧助理、文件問答、智慧體、風帆',
    description: '風帆：大型語言模型驅動的企業級智慧知識庫與協同助理平台。',
  },
  'en-US': {
    htmlLang: 'en-US',
    title: BRAND_NAMES['en-US'],
    keywords: 'Enterprise AI Assistant, Knowledge Base, RAG, Document Q&A, Agent, Fengfan',
    description: 'Fengfan: LLM-powered enterprise knowledge base and collaborative AI assistant platform.',
  },
  'ja-JP': {
    htmlLang: 'ja-JP',
    title: BRAND_NAMES['ja-JP'],
    keywords: 'エンタープライズAIアシスタント, ナレッジベース, RAG, 文書Q&A, エージェント, Fengfan',
    description: 'Fengfan：大規模言語モデルを活用した企業向けナレッジベース・協働AIアシスタント基盤。',
  },
  'ko-KR': {
    htmlLang: 'ko-KR',
    title: BRAND_NAMES['ko-KR'],
    keywords: '기업용 AI 어시스턴트, 지식 베이스, RAG, 문서 Q&A, 에이전트, Fengfan',
    description: 'Fengfan: 대규모 언어 모델 기반 엔터프라이즈 지식 베이스 및 협업 AI 어시스턴트 플랫폼.',
  },
  'ru-RU': {
    htmlLang: 'ru-RU',
    title: BRAND_NAMES['ru-RU'],
    keywords: 'корпоративный ИИ-ассистент, база знаний, RAG, вопросы по документам, агент, Fengfan',
    description: 'Fengfan: корпоративная платформа базы знаний и совместного ИИ-ассистента на базе LLM.',
  },
}

export function normalizeBrandLocale(locale: string | undefined | null): BrandLocale {
  const raw = String(locale || '').trim()
  if ((BRAND_LOCALES as readonly string[]).includes(raw)) {
    return raw as BrandLocale
  }
  const low = raw.toLowerCase()
  if (low.startsWith('zh-tw') || low.startsWith('zh-hk') || low.startsWith('zh-hant')) return 'zh-TW'
  if (low.startsWith('zh')) return 'zh-CN'
  if (low.startsWith('ja')) return 'ja-JP'
  if (low.startsWith('ko')) return 'ko-KR'
  if (low.startsWith('ru')) return 'ru-RU'
  return 'en-US'
}

/** Pure-TS runtime locale lookup usable inside utils/stores and Node unit tests without importing Vue. */
export function resolveActiveLocale(): BrandLocale {
  if (typeof document !== 'undefined' && document.documentElement?.lang) {
    return normalizeBrandLocale(document.documentElement.lang)
  }
  if (typeof localStorage !== 'undefined') {
    const saved = localStorage.getItem('locale')
    if (saved) return normalizeBrandLocale(saved)
  }
  return 'zh-CN'
}

export function syncDocumentMetaForLocale(locale: string): void {
  if (typeof document === 'undefined') return
  const meta = DOCUMENT_META_BY_LOCALE[normalizeBrandLocale(locale)]
  document.documentElement.lang = meta.htmlLang
  if (document.title !== meta.title) {
    document.title = meta.title
  }
  const updateMeta = (name: string, content: string) => {
    const el = document.querySelector(`meta[name="${name}"]`)
    if (el) el.setAttribute('content', content)
  }
  updateMeta('keywords', meta.keywords)
  updateMeta('description', meta.description)
}

export interface LocalProjectCopy {
  modes: {
    confirm: { label: string; desc: string }
    auto_edit: { label: string; desc: string }
    full_access: { label: string; desc: string }
  }
  fs: {
    pathEmpty: string
    absolutePathForbidden: string
    traversalForbidden: string
    gitReadForbidden: string
    gitWriteForbidden: string
    protectedDirForbidden: string
    fileTooLarge: string
    binaryUnsupported: string
    searchQueryEmpty: string
    oldTextEmpty: string
    oldTextNotFound: string
    oldTextMultiple: string
    dirNotFound: string
    fileNotFound: string
    entryNotFound: string
  }
  store: {
    cancelBtn: string
    readEntriesFailed: string
    browserUnsupported: string
    boundSuccess: string
    bindFailed: string
    readmeContent: string
    createdSessionProject: string
    importedFolder: string
    exportedZip: string
    permissionDenied: string
    reconnectedSuccess: string
    reconnectFailed: string
    notBoundError: string
    deleteConfirmHeader: string
    deleteConfirmBody: string
    deleteConfirmBtn: string
    agentNotBoundError: string
    sensitiveReadHeader: string
    sensitiveReadBody: string
    allowReadBtn: string
    sensitiveWriteHeader: string
    normalWriteHeader: string
    sensitiveWriteBody: string
    normalWriteBody: string
    allowWriteBtn: string
    sensitiveEditHeader: string
    normalEditHeader: string
    sensitiveEditBody: string
    normalEditBody: string
    allowEditBtn: string
    agentDeleteHeader: string
    agentDeleteBody: string
    operationFailed: string
  }
  modal: {
    header: string
    emptyTitle: string
    emptyDescPrefix: string
    emptyDescStrong: string
    emptyDescSuffix: string
    reconnectBtn: string
    authorizeBtn: string
    importBtn: string
    quickCreatePlaceholder: string
    quickCreateBtn: string
    ruleConfirm: string
    ruleDelete: string
    ruleSandbox: string
    boundSub: string
    exportZipBtn: string
    switchDirBtn: string
    disconnectBtn: string
    modesAriaLabel: string
    newFileBtn: string
    newFolderBtn: string
    filePathPlaceholder: string
    folderPathPlaceholder: string
    createBtn: string
    cancelBtn: string
    filterPlaceholder: string
    deleteTitle: string
    deleteAriaLabel: string
    emptyDirHint: string
    selectFileHint: string
    askAIBtn: string
    savingBtn: string
    saveBtn: string
    readyTitle: string
    samplePrompt1Prefix: string
    samplePrompt1Suffix: string
    samplePrompt2: string
    samplePrompt3Prefix: string
    samplePrompt3Suffix: string
    recentLogsLabel: string
    actorManual: string
    createdDirToast: string
    createdFileToast: string
    createFailedToast: string
    unsavedConfirm: string
    readFailedToast: string
    savedToast: string
    saveFailedToast: string
    deletedToast: string
    deleteFailedToast: string
    askAIPromptWithFile: string
    askAIPromptWorkspace: string
  }
  trigger: {
    titleBound: string
    titleReconnect: string
    titleUnbound: string
    labelReconnect: string
    labelUnbound: string
  }
}

const ZH_CN: LocalProjectCopy = {
  modes: {
    confirm: { label: '变更前确认', desc: '只读自动放行；AI 新建或修改本地文件前弹窗确认' },
    auto_edit: { label: '自主读写', desc: 'AI 可直接新建与修改项目内文件（删除仍需二次确认）' },
    full_access: { label: '完全访问', desc: '允许批量创建目录与读写代码（删除仍强制二次确认）' },
  },
  fs: {
    pathEmpty: '文件路径不能为空',
    absolutePathForbidden: '禁止使用绝对路径或盘符路径，请使用相对于授权文件夹根目录的路径',
    traversalForbidden: '禁止使用 .. 越界访问授权文件夹以外的目录',
    gitReadForbidden: '安全策略禁止访问 .git 元数据目录',
    gitWriteForbidden: '安全策略禁止直接修改或删除 .git 元数据目录',
    protectedDirForbidden: '安全策略禁止自动修改受保护配置目录 ({seg})',
    fileTooLarge: '文件过大（{kb} KB），仅支持读取 <= 512 KB 的文本文件',
    binaryUnsupported: '当前文件为二进制格式，无法在文本编辑器中打开',
    searchQueryEmpty: '搜索关键词不能为空',
    oldTextEmpty: 'old_text 不能为空',
    oldTextNotFound: '在 {path} 中未找到完全匹配的 old_text，请先重新读取最新内容',
    oldTextMultiple: 'old_text 在 {path} 中出现多次，请附带更多上下文以确保唯一匹配',
    dirNotFound: '目录不存在: {name}',
    fileNotFound: '文件不存在: {name}',
    entryNotFound: '条目不存在: {name}',
  },
  store: {
    cancelBtn: '取消',
    readEntriesFailed: '读取本地文件夹目录失败，请重新授权',
    browserUnsupported: '当前浏览器不支持 File System Access API，请使用 Chrome 或 Edge 授权本地文件夹',
    boundSuccess: '已关联本地项目文件夹「{name}」',
    bindFailed: '关联本地文件夹失败',
    readmeContent: '# {name}\n\n在风帆会话工作区创建的本地项目，支持直接增删查改文件与 AI 协同编写。\n',
    createdSessionProject: '已在会话中创建项目「{name}」',
    importedFolder: '已导入本地文件夹「{name}」（{count} 个文件）',
    exportedZip: '已导出 {name}.zip',
    permissionDenied: '未授予本地文件夹读写权限',
    reconnectedSuccess: '已恢复本地项目「{name}」',
    reconnectFailed: '恢复目录授权失败，请重新选择文件夹',
    notBoundError: '尚未关联本地项目文件夹',
    deleteConfirmHeader: '确认删除本地文件',
    deleteConfirmBody: '即将从本地项目「{project}」永久删除「{path}」，此操作不可撤销，确认继续吗？',
    deleteConfirmBtn: '确认删除',
    agentNotBoundError: '当前会话尚未关联本地项目文件夹。请先点击对话输入栏上的「本地项目」按钮授权一个本地文件夹后再试。',
    sensitiveReadHeader: '安全提醒：AI 请求读取敏感凭据文件',
    sensitiveReadBody: 'AI 请求读取本地项目「{project}」中的敏感文件「{path}」。该文件可能包含密钥或令牌，是否明确允许读取？',
    allowReadBtn: '允许读取',
    sensitiveWriteHeader: '安全提醒：AI 请求写入敏感凭据文件',
    normalWriteHeader: 'AI 请求写入本地文件',
    sensitiveWriteBody: 'AI 请求新建或覆盖本地项目「{project}」中的敏感文件「{path}」（共 {length} 字符）。该文件可能包含密钥或令牌，是否明确允许写入？\n预览：{preview}',
    normalWriteBody: '项目「{project}」将新建或覆盖文件「{path}」（共 {length} 字符）。\n预览：{preview}',
    allowWriteBtn: '允许写入',
    sensitiveEditHeader: '安全提醒：AI 请求修改敏感凭据文件',
    normalEditHeader: 'AI 请求修改本地文件',
    sensitiveEditBody: 'AI 请求修改本地项目「{project}」中的敏感文件「{path}」（替换 {oldLen} 字符为 {newLen} 字符）。该文件可能包含密钥或令牌，是否明确允许修改？',
    normalEditBody: '项目「{project}」将修改文件「{path}」（替换 {oldLen} 字符为 {newLen} 字符）。是否允许？',
    allowEditBtn: '允许修改',
    agentDeleteHeader: '二次确认：AI 请求删除本地文件',
    agentDeleteBody: '警告：AI 请求从你的本地项目「{project}」永久删除「{path}」。任何权限档位下删除均需本人二次确认，是否确认删除？',
    operationFailed: '本地文件操作失败',
  },
  modal: {
    header: '本地文件夹项目工作区',
    emptyTitle: '授权本地文件夹，在会话中直接创建与读写项目',
    emptyDescPrefix: '通过浏览器本地目录授权后，你可以在此直接对本地文件进行',
    emptyDescStrong: '新建、读取、修改、删除',
    emptyDescSuffix: '，也可以在对话里让 AI 助手直接帮你生成项目骨架、修改代码或整理文档。文件夹路径与内容仅保留在你的本机浏览器，绝不上报公共办公室大屏。',
    reconnectBtn: '一键恢复上次项目「{name}」',
    authorizeBtn: '授权本地文件夹（直连读写）',
    importBtn: '导入本地文件夹',
    quickCreatePlaceholder: '或输入新项目名称（如 fengfan-demo），直接在会话中创建项目',
    quickCreateBtn: '在会话中新建项目',
    ruleConfirm: '默认开启「变更前确认」',
    ruleDelete: '删除文件始终需要二次确认',
    ruleSandbox: '禁止访问项目目录之外的路径',
    boundSub: '已授权读写 · 共 {count} 项',
    exportZipBtn: '导出 ZIP',
    switchDirBtn: '切换目录',
    disconnectBtn: '断开',
    modesAriaLabel: '本地项目权限档位',
    newFileBtn: '新建文件',
    newFolderBtn: '新建目录',
    filePathPlaceholder: '相对路径，如 src/app.ts 或 README.md',
    folderPathPlaceholder: '相对目录，如 docs/design',
    createBtn: '创建',
    cancelBtn: '取消',
    filterPlaceholder: '过滤文件名或路径…',
    deleteTitle: '删除（需二次确认）',
    deleteAriaLabel: '删除',
    emptyDirHint: '目录为空，点击上方「新建文件」或让 AI 助手生成项目结构',
    selectFileHint: '选择左侧文件查看/编辑，或直接让 AI 助手操作整个项目',
    askAIBtn: '让助手读写此项目',
    savingBtn: '保存中…',
    saveBtn: '保存修改',
    readyTitle: '已就绪！现在你可以在对话中直接发送例如：',
    samplePrompt1Prefix: '「浏览当前本地项目的目录结构，帮我创建一份 ',
    samplePrompt1Suffix: '」',
    samplePrompt2: '「读取项目里的配置文件并帮我补充注释」',
    samplePrompt3Prefix: '「在 ',
    samplePrompt3Suffix: ' 下新建项目实施方案草稿」',
    recentLogsLabel: '最近操作：',
    actorManual: '手动',
    createdDirToast: '已创建目录 {path}',
    createdFileToast: '已新建文件 {path}',
    createFailedToast: '创建失败',
    unsavedConfirm: '当前文件「{path}」有未保存的修改，切换文件将丢弃修改，是否继续？',
    readFailedToast: '读取文件失败',
    savedToast: '已保存 {path}',
    saveFailedToast: '保存失败',
    deletedToast: '已删除 {path}',
    deleteFailedToast: '删除失败',
    askAIPromptWithFile: '我已关联本地项目文件夹「{project}」，请使用 local_project_read 读取「{file}」并给出分析或改进建议。',
    askAIPromptWorkspace: '我已关联本地项目文件夹「{project}」，请先使用 local_project_list 查看项目目录结构，并询问我希望新建或修改哪些文件。',
  },
  trigger: {
    titleBound: '当前本地项目：{name}（点击管理本地文件增删查改与权限档位）',
    titleReconnect: '点击一键恢复上次本地项目「{name}」读写授权',
    titleUnbound: '关联本地文件夹创建项目，支持在会话中直接对本地文件增删查改',
    labelReconnect: '恢复 {name}',
    labelUnbound: '本地项目',
  },
}

const ZH_TW: LocalProjectCopy = {
  modes: {
    confirm: { label: '變更前確認', desc: '唯讀自動放行；AI 新建或修改本機檔案前彈窗確認' },
    auto_edit: { label: '自主讀寫', desc: 'AI 可直接新建與修改專案內檔案（刪除仍需二次確認）' },
    full_access: { label: '完全存取', desc: '允許批次建立目錄與讀寫程式碼（刪除仍強制二次確認）' },
  },
  fs: {
    pathEmpty: '檔案路徑不可為空',
    absolutePathForbidden: '禁止使用絕對路徑或磁碟機路徑，請使用相對於授權資料夾根目錄的路徑',
    traversalForbidden: '禁止使用 .. 越界存取授權資料夾以外的目錄',
    gitReadForbidden: '安全策略禁止存取 .git 中繼資料目錄',
    gitWriteForbidden: '安全策略禁止直接修改或刪除 .git 中繼資料目錄',
    protectedDirForbidden: '安全策略禁止自動修改受保護設定目錄 ({seg})',
    fileTooLarge: '檔案過大（{kb} KB），僅支援讀取 <= 512 KB 的文字檔',
    binaryUnsupported: '目前檔案為二進位格式，無法在文字編輯器中開啟',
    searchQueryEmpty: '搜尋關鍵字不可為空',
    oldTextEmpty: 'old_text 不可為空',
    oldTextNotFound: '在 {path} 中找不到完全相符的 old_text，請先重新讀取最新內容',
    oldTextMultiple: 'old_text 在 {path} 中出現多次，請附帶更多上下文以確保唯一匹配',
    dirNotFound: '目錄不存在: {name}',
    fileNotFound: '檔案不存在: {name}',
    entryNotFound: '項目不存在: {name}',
  },
  store: {
    cancelBtn: '取消',
    readEntriesFailed: '讀取本機資料夾目錄失敗，請重新授權',
    browserUnsupported: '目前瀏覽器不支援 File System Access API，請使用 Chrome 或 Edge 授權本機資料夾',
    boundSuccess: '已關聯本機專案資料夾「{name}」',
    bindFailed: '關聯本機資料夾失敗',
    readmeContent: '# {name}\n\n在風帆工作階段工作區建立的本機專案，支援直接增刪查改檔案與 AI 協同編寫。\n',
    createdSessionProject: '已在工作階段中建立專案「{name}」',
    importedFolder: '已匯入本機資料夾「{name}」（{count} 個檔案）',
    exportedZip: '已匯出 {name}.zip',
    permissionDenied: '未授予本機資料夾讀寫權限',
    reconnectedSuccess: '已恢復本機專案「{name}」',
    reconnectFailed: '恢復目錄授權失敗，請重新選擇資料夾',
    notBoundError: '尚未關聯本機專案資料夾',
    deleteConfirmHeader: '確認刪除本機檔案',
    deleteConfirmBody: '即將從本機專案「{project}」永久刪除「{path}」，此操作無法復原，確認繼續嗎？',
    deleteConfirmBtn: '確認刪除',
    agentNotBoundError: '目前工作階段尚未關聯本機專案資料夾。請先點擊對話輸入列上的「本機專案」按鈕授權資料夾後再試。',
    sensitiveReadHeader: '安全提醒：AI 請求讀取敏感憑證檔案',
    sensitiveReadBody: 'AI 請求讀取本機專案「{project}」中的敏感檔案「{path}」。該檔案可能包含金鑰或權杖，是否明確允許讀取？',
    allowReadBtn: '允許讀取',
    sensitiveWriteHeader: '安全提醒：AI 請求寫入敏感憑證檔案',
    normalWriteHeader: 'AI 請求寫入本機檔案',
    sensitiveWriteBody: 'AI 請求新建或覆蓋本機專案「{project}」中的敏感檔案「{path}」（共 {length} 字元）。該檔案可能包含金鑰或權杖，是否明確允許寫入？\n預覽：{preview}',
    normalWriteBody: '專案「{project}」將新建或覆蓋檔案「{path}」（共 {length} 字元）。\n預覽：{preview}',
    allowWriteBtn: '允許寫入',
    sensitiveEditHeader: '安全提醒：AI 請求修改敏感憑證檔案',
    normalEditHeader: 'AI 請求修改本機檔案',
    sensitiveEditBody: 'AI 請求修改本機專案「{project}」中的敏感檔案「{path}」（替換 {oldLen} 字元為 {newLen} 字元）。該檔案可能包含金鑰或權杖，是否明確允許修改？',
    normalEditBody: '專案「{project}」將修改檔案「{path}」（替換 {oldLen} 字元為 {newLen} 字元）。是否允許？',
    allowEditBtn: '允許修改',
    agentDeleteHeader: '二次確認：AI 請求刪除本機檔案',
    agentDeleteBody: '警告：AI 請求從你的本機專案「{project}」永久刪除「{path}」。任何權限檔位下刪除均須本人二次確認，是否確認刪除？',
    operationFailed: '本機檔案操作失敗',
  },
  modal: {
    header: '本機資料夾專案工作區',
    emptyTitle: '授權本機資料夾，在工作階段中直接建立與讀寫專案',
    emptyDescPrefix: '透過瀏覽器本機目錄授權後，你可以在此直接對本機檔案進行',
    emptyDescStrong: '新建、讀取、修改、刪除',
    emptyDescSuffix: '，也可以在對話中讓 AI 助理協助產生專案架構、修改程式碼或整理文件。資料夾路徑與內容僅保留在本機瀏覽器，絕不上報公共辦公室大屏。',
    reconnectBtn: '一鍵恢復上次專案「{name}」',
    authorizeBtn: '授權本機資料夾（直連讀寫）',
    importBtn: '匯入本機資料夾',
    quickCreatePlaceholder: '或輸入新專案名稱（如 fengfan-demo），直接在工作階段中建立專案',
    quickCreateBtn: '在工作階段中新建專案',
    ruleConfirm: '預設開啟「變更前確認」',
    ruleDelete: '刪除檔案始終需要二次確認',
    ruleSandbox: '禁止存取專案目錄之外的路徑',
    boundSub: '已授權讀寫 · 共 {count} 項',
    exportZipBtn: '匯出 ZIP',
    switchDirBtn: '切換目錄',
    disconnectBtn: '中斷連線',
    modesAriaLabel: '本機專案權限檔位',
    newFileBtn: '新建檔案',
    newFolderBtn: '新建目錄',
    filePathPlaceholder: '相對路徑，如 src/app.ts 或 README.md',
    folderPathPlaceholder: '相對目錄，如 docs/design',
    createBtn: '建立',
    cancelBtn: '取消',
    filterPlaceholder: '篩選檔名或路徑…',
    deleteTitle: '刪除（需二次確認）',
    deleteAriaLabel: '刪除',
    emptyDirHint: '目錄為空，點擊上方「新建檔案」或讓 AI 助理產生專案結構',
    selectFileHint: '選擇左側檔案檢視/編輯，或直接讓 AI 助理操作整個專案',
    askAIBtn: '讓助理讀寫此專案',
    savingBtn: '儲存中…',
    saveBtn: '儲存修改',
    readyTitle: '已就緒！現在你可以在對話中直接傳送例如：',
    samplePrompt1Prefix: '「瀏覽目前本機專案的目錄結構，幫我建立一份 ',
    samplePrompt1Suffix: '」',
    samplePrompt2: '「讀取專案裡的設定檔並幫我補充註解」',
    samplePrompt3Prefix: '「在 ',
    samplePrompt3Suffix: ' 下新建專案實施方案草稿」',
    recentLogsLabel: '最近操作：',
    actorManual: '手動',
    createdDirToast: '已建立目錄 {path}',
    createdFileToast: '已新建檔案 {path}',
    createFailedToast: '建立失敗',
    unsavedConfirm: '目前檔案「{path}」有未儲存的修改，切換檔案將捨棄修改，是否繼續？',
    readFailedToast: '讀取檔案失敗',
    savedToast: '已儲存 {path}',
    saveFailedToast: '儲存失敗',
    deletedToast: '已刪除 {path}',
    deleteFailedToast: '刪除失敗',
    askAIPromptWithFile: '我已關聯本機專案資料夾「{project}」，請使用 local_project_read 讀取「{file}」並給出分析或改進建議。',
    askAIPromptWorkspace: '我已關聯本機專案資料夾「{project}」，請先使用 local_project_list 檢視專案目錄結構，並詢問我希望新建或修改哪些檔案。',
  },
  trigger: {
    titleBound: '目前本機專案：{name}（點擊管理本機檔案增刪查改與權限檔位）',
    titleReconnect: '點擊一鍵恢復上次本機專案「{name}」讀寫授權',
    titleUnbound: '關聯本機資料夾建立專案，支援在工作階段中直接對本機檔案增刪查改',
    labelReconnect: '恢復 {name}',
    labelUnbound: '本機專案',
  },
}

const EN_US: LocalProjectCopy = {
  modes: {
    confirm: { label: 'Confirm edits', desc: 'Reads run automatically; prompt before AI creates or edits local files' },
    auto_edit: { label: 'Auto edit', desc: 'AI can create and edit files directly (deletions still require confirmation)' },
    full_access: { label: 'Full access', desc: 'Allow batch folder creation and code edits (deletions always require confirmation)' },
  },
  fs: {
    pathEmpty: 'File path cannot be empty',
    absolutePathForbidden: 'Absolute or drive paths are forbidden; use a path relative to the authorized folder root',
    traversalForbidden: 'Path traversal (..) outside the authorized folder is forbidden',
    gitReadForbidden: 'Security policy forbids accessing the .git metadata directory',
    gitWriteForbidden: 'Security policy forbids modifying or deleting the .git metadata directory',
    protectedDirForbidden: 'Security policy forbids modifying protected directory ({seg})',
    fileTooLarge: 'File is too large ({kb} KB); only text files <= 512 KB are supported',
    binaryUnsupported: 'Binary files cannot be opened in the text editor',
    searchQueryEmpty: 'Search query cannot be empty',
    oldTextEmpty: 'old_text cannot be empty',
    oldTextNotFound: 'Exact old_text match not found in {path}; re-read the latest file content first',
    oldTextMultiple: 'old_text matched multiple times in {path}; include more surrounding context',
    dirNotFound: 'Directory not found: {name}',
    fileNotFound: 'File not found: {name}',
    entryNotFound: 'Entry not found: {name}',
  },
  store: {
    cancelBtn: 'Cancel',
    readEntriesFailed: 'Failed to read local folder entries; please re-authorize',
    browserUnsupported: 'This browser does not support the File System Access API. Please use Chrome or Edge.',
    boundSuccess: 'Connected local project folder "{name}"',
    bindFailed: 'Failed to connect local folder',
    readmeContent: '# {name}\n\nLocal project created in the Fengfan session workspace for direct file editing and AI collaboration.\n',
    createdSessionProject: 'Created session project "{name}"',
    importedFolder: 'Imported local folder "{name}" ({count} files)',
    exportedZip: 'Exported {name}.zip',
    permissionDenied: 'Read/write permission for the local folder was not granted',
    reconnectedSuccess: 'Restored local project "{name}"',
    reconnectFailed: 'Failed to restore folder permission; please pick the folder again',
    notBoundError: 'No local project folder is connected',
    deleteConfirmHeader: 'Confirm Local File Deletion',
    deleteConfirmBody: 'Permanently delete "{path}" from local project "{project}"? This cannot be undone.',
    deleteConfirmBtn: 'Delete',
    agentNotBoundError: 'No local project folder is connected to this session. Click the "Local Project" button in the chat bar to authorize one first.',
    sensitiveReadHeader: 'Security Alert: AI Requested Sensitive File Read',
    sensitiveReadBody: 'AI requested to read sensitive file "{path}" in local project "{project}". It may contain secrets or tokens. Allow read?',
    allowReadBtn: 'Allow Read',
    sensitiveWriteHeader: 'Security Alert: AI Requested Sensitive File Write',
    normalWriteHeader: 'AI Requested Local File Write',
    sensitiveWriteBody: 'AI requested to create or overwrite sensitive file "{path}" in "{project}" ({length} chars). It may contain secrets or tokens. Allow write?\nPreview: {preview}',
    normalWriteBody: 'Create or overwrite "{path}" in project "{project}" ({length} chars).\nPreview: {preview}',
    allowWriteBtn: 'Allow Write',
    sensitiveEditHeader: 'Security Alert: AI Requested Sensitive File Edit',
    normalEditHeader: 'AI Requested Local File Edit',
    sensitiveEditBody: 'AI requested to edit sensitive file "{path}" in "{project}" (replacing {oldLen} chars with {newLen} chars). It may contain secrets or tokens. Allow edit?',
    normalEditBody: 'Edit "{path}" in project "{project}" (replacing {oldLen} chars with {newLen} chars). Allow?',
    allowEditBtn: 'Allow Edit',
    agentDeleteHeader: 'Confirm: AI Requested Local File Deletion',
    agentDeleteBody: 'Warning: AI requested to permanently delete "{path}" from local project "{project}". Deletions always require your confirmation. Continue?',
    operationFailed: 'Local file operation failed',
  },
  modal: {
    header: 'Local Project Workspace',
    emptyTitle: 'Authorize a local folder to create and edit projects directly in chat',
    emptyDescPrefix: 'After authorizing a local directory in your browser, you can directly ',
    emptyDescStrong: 'create, read, edit, and delete',
    emptyDescSuffix: ' files here, or ask the AI assistant to scaffold projects, edit code, and organize docs. Folder paths and contents stay strictly in your local browser.',
    reconnectBtn: 'Restore previous project "{name}"',
    authorizeBtn: 'Authorize Local Folder (Read/Write)',
    importBtn: 'Import Local Folder',
    quickCreatePlaceholder: 'Or enter a project name (e.g. fengfan-demo) to create one in-session',
    quickCreateBtn: 'Create In-Session Project',
    ruleConfirm: '"Confirm edits" enabled by default',
    ruleDelete: 'Deletions always require confirmation',
    ruleSandbox: 'Access outside the project directory is blocked',
    boundSub: 'Authorized · {count} items',
    exportZipBtn: 'Export ZIP',
    switchDirBtn: 'Switch Folder',
    disconnectBtn: 'Disconnect',
    modesAriaLabel: 'Local project permission mode',
    newFileBtn: 'New File',
    newFolderBtn: 'New Folder',
    filePathPlaceholder: 'Relative path, e.g. src/app.ts or README.md',
    folderPathPlaceholder: 'Relative folder, e.g. docs/design',
    createBtn: 'Create',
    cancelBtn: 'Cancel',
    filterPlaceholder: 'Filter files or paths…',
    deleteTitle: 'Delete (confirmation required)',
    deleteAriaLabel: 'Delete',
    emptyDirHint: 'Directory is empty. Click "New File" above or ask AI to scaffold the project.',
    selectFileHint: 'Select a file on the left to view/edit, or ask the AI assistant to work on the project',
    askAIBtn: 'Ask AI to Work on Project',
    savingBtn: 'Saving…',
    saveBtn: 'Save Changes',
    readyTitle: 'Ready! Try asking in chat, for example:',
    samplePrompt1Prefix: '"Inspect the local project structure and create a ',
    samplePrompt1Suffix: '"',
    samplePrompt2: '"Read the project configuration files and add clear comments"',
    samplePrompt3Prefix: '"Draft an implementation plan under ',
    samplePrompt3Suffix: '"',
    recentLogsLabel: 'Recent activity:',
    actorManual: 'User',
    createdDirToast: 'Created folder {path}',
    createdFileToast: 'Created file {path}',
    createFailedToast: 'Creation failed',
    unsavedConfirm: 'File "{path}" has unsaved changes. Switching files will discard them. Continue?',
    readFailedToast: 'Failed to read file',
    savedToast: 'Saved {path}',
    saveFailedToast: 'Failed to save file',
    deletedToast: 'Deleted {path}',
    deleteFailedToast: 'Failed to delete',
    askAIPromptWithFile: 'I connected the local project folder "{project}". Please use local_project_read to inspect "{file}" and suggest improvements.',
    askAIPromptWorkspace: 'I connected the local project folder "{project}". Please use local_project_list to review the directory layout and ask which files I would like to create or edit.',
  },
  trigger: {
    titleBound: 'Local project: {name} (click to manage files and permissions)',
    titleReconnect: 'Click to restore read/write permission for "{name}"',
    titleUnbound: 'Connect a local folder to create, read, edit, and delete files in chat',
    labelReconnect: 'Restore {name}',
    labelUnbound: 'Local Project',
  },
}

const JA_JP: LocalProjectCopy = {
  modes: {
    confirm: { label: '変更前に確認', desc: '読み取りは自動許可、AIによる作成・編集前に確認ダイアログを表示' },
    auto_edit: { label: '自動読み書き', desc: 'AIがファイルを直接作成・編集可能（削除時は常に再確認）' },
    full_access: { label: 'フルアクセス', desc: 'フォルダ一括作成やコード編集を許可（削除時は常に再確認）' },
  },
  fs: {
    pathEmpty: 'ファイルパスを入力してください',
    absolutePathForbidden: '絶対パスやドライブパスは禁止です。許可フォルダからの相対パスを使用してください',
    traversalForbidden: '許可フォルダ外への .. パストラバーサルは禁止されています',
    gitReadForbidden: 'セキュリティポリシーにより .git ディレクトリへのアクセスは禁止されています',
    gitWriteForbidden: 'セキュリティポリシーにより .git ディレクトリの変更・削除は禁止されています',
    protectedDirForbidden: 'セキュリティポリシーにより保護ディレクトリ ({seg}) の自動変更は禁止されています',
    fileTooLarge: 'ファイルサイズが大きすぎます（{kb} KB）。512 KB 以下のテキストファイルのみ対応しています',
    binaryUnsupported: 'バイナリファイルはテキストエディタで開けません',
    searchQueryEmpty: '検索キーワードを入力してください',
    oldTextEmpty: 'old_text を空にすることはできません',
    oldTextNotFound: '{path} に完全一致する old_text が見つかりません。最新の内容を再読み込みしてください',
    oldTextMultiple: '{path} 内で old_text が複数箇所一致しました。前後の文脈を追加してください',
    dirNotFound: 'ディレクトリが見つかりません: {name}',
    fileNotFound: 'ファイルが見つかりません: {name}',
    entryNotFound: '項目が見つかりません: {name}',
  },
  store: {
    cancelBtn: 'キャンセル',
    readEntriesFailed: 'ローカルフォルダの読み込みに失敗しました。再度許可してください',
    browserUnsupported: 'お使いのブラウザは File System Access API に非対応です。Chrome または Edge をご利用ください',
    boundSuccess: 'ローカルプロジェクト「{name}」を接続しました',
    bindFailed: 'ローカルフォルダの接続に失敗しました',
    readmeContent: '# {name}\n\nFengfan セッションワークスペースで作成されたローカルプロジェクトです。\n',
    createdSessionProject: 'セッションプロジェクト「{name}」を作成しました',
    importedFolder: 'ローカルフォルダ「{name}」をインポートしました（{count} 件）',
    exportedZip: '{name}.zip をエクスポートしました',
    permissionDenied: 'ローカルフォルダの読み書き権限が付与されませんでした',
    reconnectedSuccess: 'ローカルプロジェクト「{name}」を復元しました',
    reconnectFailed: 'フォルダ権限の復元に失敗しました。再度フォルダを選択してください',
    notBoundError: 'ローカルプロジェクトフォルダが接続されていません',
    deleteConfirmHeader: 'ローカルファイル削除の確認',
    deleteConfirmBody: 'ローカルプロジェクト「{project}」から「{path}」を完全に削除しますか？この操作は元に戻せません。',
    deleteConfirmBtn: '削除する',
    agentNotBoundError: 'このセッションにはローカルフォルダが接続されていません。チャット欄の「ローカルプロジェクト」ボタンから許可してください。',
    sensitiveReadHeader: 'セキュリティ警告：AIによる機密ファイル読み取り要求',
    sensitiveReadBody: 'AIが「{project}」内の機密ファイル「{path}」の読み取りを要求しています。鍵やトークンが含まれる可能性があります。許可しますか？',
    allowReadBtn: '読み取りを許可',
    sensitiveWriteHeader: 'セキュリティ警告：AIによる機密ファイル書き込み要求',
    normalWriteHeader: 'AIによるローカルファイル書き込み要求',
    sensitiveWriteBody: 'AIが「{project}」内の機密ファイル「{path}」（{length}文字）の作成・上書きを要求しています。許可しますか？\nプレビュー：{preview}',
    normalWriteBody: 'プロジェクト「{project}」に「{path}」（{length}文字）を作成・上書きします。\nプレビュー：{preview}',
    allowWriteBtn: '書き込みを許可',
    sensitiveEditHeader: 'セキュリティ警告：AIによる機密ファイル編集要求',
    normalEditHeader: 'AIによるローカルファイル編集要求',
    sensitiveEditBody: 'AIが「{project}」内の機密ファイル「{path}」（{oldLen}文字→{newLen}文字）の編集を要求しています。許可しますか？',
    normalEditBody: 'プロジェクト「{project}」の「{path}」（{oldLen}文字→{newLen}文字）を編集しますか？',
    allowEditBtn: '編集を許可',
    agentDeleteHeader: '再確認：AIによるローカルファイル削除要求',
    agentDeleteBody: '警告：AIが「{project}」から「{path}」の完全削除を要求しています。削除には常に本人の確認が必要です。続行しますか？',
    operationFailed: 'ローカルファイル操作に失敗しました',
  },
  modal: {
    header: 'ローカルプロジェクトワークスペース',
    emptyTitle: 'ローカルフォルダを許可し、チャットから直接プロジェクトを編集',
    emptyDescPrefix: 'ブラウザでローカルディレクトリを許可すると、ファイルの作成・閲覧・編集・削除（',
    emptyDescStrong: '新規・閲覧・編集・削除',
    emptyDescSuffix: '）やAIによるコード生成・文書整理が行えます。パスと内容はローカルブラウザ内に留まり、共有画面には送信されません。',
    reconnectBtn: '前回のプロジェクト「{name}」を復元',
    authorizeBtn: 'ローカルフォルダを許可（直接読み書き）',
    importBtn: 'ローカルフォルダをインポート',
    quickCreatePlaceholder: 'または新規プロジェクト名（例: fengfan-demo）を入力してセッション内に作成',
    quickCreateBtn: 'セッション内に新規作成',
    ruleConfirm: '既定で「変更前に確認」が有効',
    ruleDelete: 'ファイル削除は常に再確認',
    ruleSandbox: 'プロジェクト外のパスへのアクセスを禁止',
    boundSub: '読み書き許可済み · 計 {count} 件',
    exportZipBtn: 'ZIP出力',
    switchDirBtn: 'フォルダ切替',
    disconnectBtn: '切断',
    modesAriaLabel: 'ローカルプロジェクト権限モード',
    newFileBtn: '新規ファイル',
    newFolderBtn: '新規フォルダ',
    filePathPlaceholder: '相対パス（例: src/app.ts、README.md）',
    folderPathPlaceholder: '相対フォルダ（例: docs/design）',
    createBtn: '作成',
    cancelBtn: 'キャンセル',
    filterPlaceholder: 'ファイル名・パスで絞り込み…',
    deleteTitle: '削除（確認が必要）',
    deleteAriaLabel: '削除',
    emptyDirHint: 'フォルダが空です。「新規ファイル」を押すかAIに構成を作成させてください',
    selectFileHint: '左側のファイルを選択して編集するか、AIにプロジェクト全体を依頼できます',
    askAIBtn: 'AIにこのプロジェクトを依頼',
    savingBtn: '保存中…',
    saveBtn: '変更を保存',
    readyTitle: '準備完了！チャットで次のように依頼できます：',
    samplePrompt1Prefix: '「ローカルプロジェクトの構成を確認し、',
    samplePrompt1Suffix: ' を作成して」',
    samplePrompt2: '「設定ファイルを読み込んでコメントを追記して」',
    samplePrompt3Prefix: '「',
    samplePrompt3Suffix: ' 配下に実装計画のドラフトを作成して」',
    recentLogsLabel: '最近の操作：',
    actorManual: '手動',
    createdDirToast: 'フォルダを作成しました: {path}',
    createdFileToast: 'ファイルを作成しました: {path}',
    createFailedToast: '作成に失敗しました',
    unsavedConfirm: 'ファイル「{path}」に未保存の変更があります。切り替えると破棄されますが続行しますか？',
    readFailedToast: 'ファイルの読み込みに失敗しました',
    savedToast: '保存しました: {path}',
    saveFailedToast: '保存に失敗しました',
    deletedToast: '削除しました: {path}',
    deleteFailedToast: '削除に失敗しました',
    askAIPromptWithFile: 'ローカルプロジェクト「{project}」を接続しました。local_project_read で「{file}」を読み取り、改善案を提示してください。',
    askAIPromptWorkspace: 'ローカルプロジェクト「{project}」を接続しました。まず local_project_list でディレクトリ構成を確認し、作成・編集したいファイルを尋ねてください。',
  },
  trigger: {
    titleBound: 'ローカルプロジェクト：{name}（クリックしてファイルと権限を管理）',
    titleReconnect: 'クリックして「{name}」の読み書き権限を復元',
    titleUnbound: 'ローカルフォルダを接続してチャット内でファイルを直接操作',
    labelReconnect: '{name} を復元',
    labelUnbound: 'ローカルプロジェクト',
  },
}

const KO_KR: LocalProjectCopy = {
  modes: {
    confirm: { label: '변경 전 확인', desc: '읽기는 자동 허용, AI 파일 생성/수정 전 확인 대화상자 표시' },
    auto_edit: { label: '자율 읽기/쓰기', desc: 'AI가 프로젝트 내 파일을 직접 생성/수정 (삭제는 항상 재확인)' },
    full_access: { label: '전체 접근', desc: '일괄 폴더 생성 및 코드 편집 허용 (삭제는 항상 재확인)' },
  },
  fs: {
    pathEmpty: '파일 경로는 비어 있을 수 없습니다',
    absolutePathForbidden: '절대 경로나 드라이브 경로는 금지됩니다. 승인된 폴더 기준 상대 경로를 사용하세요',
    traversalForbidden: '승인된 폴더 외부로의 .. 경로 탐색은 금지됩니다',
    gitReadForbidden: '보안 정책에 따라 .git 메타데이터 디렉터리 접근이 금지됩니다',
    gitWriteForbidden: '보안 정책에 따라 .git 메타데이터 디렉터리 수정/삭제가 금지됩니다',
    protectedDirForbidden: '보안 정책에 따라 보호된 디렉터리({seg}) 자동 수정이 금지됩니다',
    fileTooLarge: '파일이 너무 큽니다({kb} KB). 512 KB 이하 텍스트 파일만 지원합니다',
    binaryUnsupported: '바이너리 파일은 텍스트 편집기에서 열 수 없습니다',
    searchQueryEmpty: '검색어를 입력하세요',
    oldTextEmpty: 'old_text는 비어 있을 수 없습니다',
    oldTextNotFound: '{path}에서 정확히 일치하는 old_text를 찾을 수 없습니다. 최신 내용을 다시 읽어주세요',
    oldTextMultiple: '{path}에서 old_text가 여러 번 일치했습니다. 더 많은 컨텍스트를 포함하세요',
    dirNotFound: '디렉터리를 찾을 수 없음: {name}',
    fileNotFound: '파일을 찾을 수 없음: {name}',
    entryNotFound: '항목을 찾을 수 없음: {name}',
  },
  store: {
    cancelBtn: '취소',
    readEntriesFailed: '로컬 폴더 목록을 읽지 못했습니다. 다시 권한을 부여하세요',
    browserUnsupported: '현재 브라우저는 File System Access API를 지원하지 않습니다. Chrome 또는 Edge를 사용하세요',
    boundSuccess: '로컬 프로젝트 폴더 "{name}" 연결됨',
    bindFailed: '로컬 폴더 연결 실패',
    readmeContent: '# {name}\n\nFengfan 세션 워크스페이스에서 생성된 로컬 프로젝트입니다.\n',
    createdSessionProject: '세션 프로젝트 "{name}" 생성됨',
    importedFolder: '로컬 폴더 "{name}" 가져옴 ({count}개 파일)',
    exportedZip: '{name}.zip 내보내기 완료',
    permissionDenied: '로컬 폴더 읽기/쓰기 권한이 거부되었습니다',
    reconnectedSuccess: '로컬 프로젝트 "{name}" 복원됨',
    reconnectFailed: '폴더 권한 복원 실패. 폴더를 다시 선택하세요',
    notBoundError: '연결된 로컬 프로젝트 폴더가 없습니다',
    deleteConfirmHeader: '로컬 파일 삭제 확인',
    deleteConfirmBody: '로컬 프로젝트 "{project}"에서 "{path}"을(를) 영구 삭제할까요? 이 작업은 되돌릴 수 없습니다.',
    deleteConfirmBtn: '삭제',
    agentNotBoundError: '현재 세션에 로컬 프로젝트 폴더가 연결되어 있지 않습니다. 채팅 입력창의 "로컬 프로젝트" 버튼으로 먼저 폴더를 연결하세요.',
    sensitiveReadHeader: '보안 경고: AI가 민감한 파일 읽기를 요청함',
    sensitiveReadBody: 'AI가 "{project}"의 민감한 파일 "{path}" 읽기를 요청했습니다. 키나 토큰이 포함될 수 있습니다. 허용할까요?',
    allowReadBtn: '읽기 허용',
    sensitiveWriteHeader: '보안 경고: AI가 민감한 파일 쓰기를 요청함',
    normalWriteHeader: 'AI가 로컬 파일 쓰기를 요청함',
    sensitiveWriteBody: 'AI가 "{project}"의 민감한 파일 "{path}"({length}자)을 생성/덮어쓰려 합니다. 허용할까요?\n미리보기: {preview}',
    normalWriteBody: '프로젝트 "{project}"에 "{path}"({length}자)을 생성/덮어씁니다.\n미리보기: {preview}',
    allowWriteBtn: '쓰기 허용',
    sensitiveEditHeader: '보안 경고: AI가 민감한 파일 수정을 요청함',
    normalEditHeader: 'AI가 로컬 파일 수정을 요청함',
    sensitiveEditBody: 'AI가 "{project}"의 민감한 파일 "{path}"({oldLen}자→{newLen}자) 수정을 요청했습니다. 허용할까요?',
    normalEditBody: '프로젝트 "{project}"의 "{path}"({oldLen}자→{newLen}자)을 수정할까요?',
    allowEditBtn: '수정 허용',
    agentDeleteHeader: '재확인: AI가 로컬 파일 삭제를 요청함',
    agentDeleteBody: '경고: AI가 "{project}"에서 "{path}"을(를) 영구 삭제하려 합니다. 삭제는 항상 본인 확인이 필요합니다. 계속할까요?',
    operationFailed: '로컬 파일 작업 실패',
  },
  modal: {
    header: '로컬 프로젝트 워크스페이스',
    emptyTitle: '로컬 폴더를 연결해 채팅에서 직접 프로젝트 생성 및 편집',
    emptyDescPrefix: '브라우저에서 로컬 폴더를 승인하면 여기에서 직접 파일을 ',
    emptyDescStrong: '생성, 읽기, 수정, 삭제',
    emptyDescSuffix: '하거나 AI 어시스턴트와 협업할 수 있습니다. 폴더 경로와 내용은 로컬 브라우저에만 보관됩니다.',
    reconnectBtn: '이전 프로젝트 "{name}" 복원',
    authorizeBtn: '로컬 폴더 권한 부여 (직접 읽기/쓰기)',
    importBtn: '로컬 폴더 가져오기',
    quickCreatePlaceholder: '또는 새 프로젝트 이름(예: fengfan-demo)을 입력해 세션 내 생성',
    quickCreateBtn: '세션 내 프로젝트 생성',
    ruleConfirm: '기본값: "변경 전 확인" 활성화',
    ruleDelete: '파일 삭제는 항상 재확인 필요',
    ruleSandbox: '프로젝트 폴더 외부 경로 접근 차단',
    boundSub: '권한 부여됨 · 총 {count}개',
    exportZipBtn: 'ZIP 내보내기',
    switchDirBtn: '폴더 변경',
    disconnectBtn: '연결 해제',
    modesAriaLabel: '로컬 프로젝트 권한 수준',
    newFileBtn: '새 파일',
    newFolderBtn: '새 폴더',
    filePathPlaceholder: '상대 경로 (예: src/app.ts, README.md)',
    folderPathPlaceholder: '상대 폴더 (예: docs/design)',
    createBtn: '생성',
    cancelBtn: '취소',
    filterPlaceholder: '파일명 또는 경로 필터…',
    deleteTitle: '삭제 (확인 필요)',
    deleteAriaLabel: '삭제',
    emptyDirHint: '폴더가 비어 있습니다. "새 파일"을 누르거나 AI에게 프로젝트 생성을 요청하세요.',
    selectFileHint: '왼쪽 파일을 선택해 편집하거나 AI에게 프로젝트 전체 작업을 요청하세요',
    askAIBtn: 'AI에게 프로젝트 작업 요청',
    savingBtn: '저장 중…',
    saveBtn: '변경 사항 저장',
    readyTitle: '준비 완료! 채팅에서 다음과 같이 요청해 보세요:',
    samplePrompt1Prefix: '"현재 로컬 프로젝트 구조를 살펴보고 ',
    samplePrompt1Suffix: ' 파일을 작성해 줘"',
    samplePrompt2: '"프로젝트 설정 파일을 읽고 주석을 추가해 줘"',
    samplePrompt3Prefix: '"',
    samplePrompt3Suffix: ' 아래에 구현 계획 초안을 작성해 줘"',
    recentLogsLabel: '최근 작업:',
    actorManual: '수동',
    createdDirToast: '폴더 생성됨: {path}',
    createdFileToast: '파일 생성됨: {path}',
    createFailedToast: '생성 실패',
    unsavedConfirm: '"{path}"에 저장되지 않은 변경 사항이 있습니다. 전환하면 변경 내용이 사라집니다. 계속할까요?',
    readFailedToast: '파일 읽기 실패',
    savedToast: '저장됨: {path}',
    saveFailedToast: '저장 실패',
    deletedToast: '삭제됨: {path}',
    deleteFailedToast: '삭제 실패',
    askAIPromptWithFile: '로컬 프로젝트 폴더 "{project}"를 연결했습니다. local_project_read로 "{file}"을 읽고 분석 및 개선안을 제안해 주세요.',
    askAIPromptWorkspace: '로컬 프로젝트 폴더 "{project}"를 연결했습니다. 먼저 local_project_list로 디렉터리 구조를 확인하고 어떤 파일을 생성/수정할지 물어봐 주세요.',
  },
  trigger: {
    titleBound: '로컬 프로젝트: {name} (클릭하여 파일 및 권한 관리)',
    titleReconnect: '클릭하여 "{name}" 읽기/쓰기 권한 복원',
    titleUnbound: '로컬 폴더를 연결해 채팅에서 직접 파일 생성/편집/삭제',
    labelReconnect: '{name} 복원',
    labelUnbound: '로컬 프로젝트',
  },
}

const RU_RU: LocalProjectCopy = {
  modes: {
    confirm: { label: 'Подтверждать правки', desc: 'Чтение разрешено автоматически; запрос перед созданием или изменением файлов ИИ' },
    auto_edit: { label: 'Авто-правка', desc: 'ИИ может создавать и изменять файлы напрямую (удаление всегда требует подтверждения)' },
    full_access: { label: 'Полный доступ', desc: 'Пакетное создание каталогов и редактирование кода (удаление всегда требует подтверждения)' },
  },
  fs: {
    pathEmpty: 'Путь к файлу не может быть пустым',
    absolutePathForbidden: 'Абсолютные пути и буквы дисков запрещены; используйте путь относительно корня проекта',
    traversalForbidden: 'Выход за пределы разрешённой папки через .. запрещён',
    gitReadForbidden: 'Политика безопасности запрещает доступ к каталогу метаданных .git',
    gitWriteForbidden: 'Политика безопасности запрещает изменение или удаление каталога .git',
    protectedDirForbidden: 'Политика безопасности запрещает изменять защищённый каталог ({seg})',
    fileTooLarge: 'Файл слишком большой ({kb} КБ); поддерживаются текстовые файлы <= 512 КБ',
    binaryUnsupported: 'Двоичные файлы нельзя открыть в текстовом редакторе',
    searchQueryEmpty: 'Поисковый запрос не может быть пустым',
    oldTextEmpty: 'old_text не может быть пустым',
    oldTextNotFound: 'Точное совпадение old_text не найдено в {path}; перечитайте актуальное содержимое',
    oldTextMultiple: 'old_text найден в {path} несколько раз; добавьте больше контекста',
    dirNotFound: 'Каталог не найден: {name}',
    fileNotFound: 'Файл не найден: {name}',
    entryNotFound: 'Запись не найдена: {name}',
  },
  store: {
    cancelBtn: 'Отмена',
    readEntriesFailed: 'Не удалось прочитать каталог; предоставьте доступ повторно',
    browserUnsupported: 'Браузер не поддерживает File System Access API. Используйте Chrome или Edge.',
    boundSuccess: 'Подключена локальная папка проекта «{name}»',
    bindFailed: 'Не удалось подключить локальную папку',
    readmeContent: '# {name}\n\nЛокальный проект, созданный в рабочей области Fengfan для совместной работы с ИИ.\n',
    createdSessionProject: 'Создан проект сеанса «{name}»',
    importedFolder: 'Импортирована папка «{name}» ({count} файлов)',
    exportedZip: 'Экспортирован архив {name}.zip',
    permissionDenied: 'Разрешение на чтение/запись папки не предоставлено',
    reconnectedSuccess: 'Восстановлен локальный проект «{name}»',
    reconnectFailed: 'Не удалось восстановить доступ; выберите папку снова',
    notBoundError: 'Локальная папка проекта не подключена',
    deleteConfirmHeader: 'Подтверждение удаления локального файла',
    deleteConfirmBody: 'Безвозвратно удалить «{path}» из проекта «{project}»? Отменить это действие невозможно.',
    deleteConfirmBtn: 'Удалить',
    agentNotBoundError: 'К сеансу не подключена локальная папка проекта. Нажмите кнопку «Локальный проект» на панели чата.',
    sensitiveReadHeader: 'Безопасность: ИИ запрашивает чтение конфиденциального файла',
    sensitiveReadBody: 'ИИ запрашивает чтение чувствительного файла «{path}» в проекте «{project}». Он может содержать ключи или токены. Разрешить чтение?',
    allowReadBtn: 'Разрешить чтение',
    sensitiveWriteHeader: 'Безопасность: ИИ запрашивает запись конфиденциального файла',
    normalWriteHeader: 'ИИ запрашивает запись локального файла',
    sensitiveWriteBody: 'ИИ запрашивает создание/перезапись файла «{path}» в «{project}» ({length} симв.). Он может содержать секреты. Разрешить?\nПредпросмотр: {preview}',
    normalWriteBody: 'Создать или перезаписать «{path}» в проекте «{project}» ({length} симв.).\nПредпросмотр: {preview}',
    allowWriteBtn: 'Разрешить запись',
    sensitiveEditHeader: 'Безопасность: ИИ запрашивает правку конфиденциального файла',
    normalEditHeader: 'ИИ запрашивает правку локального файла',
    sensitiveEditBody: 'ИИ запрашивает изменение файла «{path}» в «{project}» (замена {oldLen} симв. на {newLen} симв.). Разрешить?',
    normalEditBody: 'Изменить «{path}» в проекте «{project}» (замена {oldLen} симв. на {newLen} симв.). Разрешить?',
    allowEditBtn: 'Разрешить правку',
    agentDeleteHeader: 'Подтверждение: ИИ запрашивает удаление локального файла',
    agentDeleteBody: 'Внимание: ИИ запрашивает безвозвратное удаление «{path}» из «{project}». Удаление всегда требует подтверждения. Продолжить?',
    operationFailed: 'Ошибка операции с локальным файлом',
  },
  modal: {
    header: 'Локальная рабочая область проекта',
    emptyTitle: 'Предоставьте доступ к папке для редактирования проекта прямо в чате',
    emptyDescPrefix: 'После предоставления доступа вы сможете напрямую ',
    emptyDescStrong: 'создавать, читать, изменять и удалять',
    emptyDescSuffix: ' файлы или поручить ИИ-ассистенту генерацию кода и документов. Пути и файлы остаются только в вашем браузере.',
    reconnectBtn: 'Восстановить прошлый проект «{name}»',
    authorizeBtn: 'Подключить локальную папку (чтение/запись)',
    importBtn: 'Импортировать локальную папку',
    quickCreatePlaceholder: 'Или введите имя проекта (напр. fengfan-demo) для создания в сеансе',
    quickCreateBtn: 'Создать проект в сеансе',
    ruleConfirm: 'По умолчанию включено «Подтверждать правки»',
    ruleDelete: 'Удаление файлов всегда требует подтверждения',
    ruleSandbox: 'Доступ за пределы каталога проекта заблокирован',
    boundSub: 'Доступ разрешён · {count} элементов',
    exportZipBtn: 'Экспорт ZIP',
    switchDirBtn: 'Сменить папку',
    disconnectBtn: 'Отключить',
    modesAriaLabel: 'Уровень прав локального проекта',
    newFileBtn: 'Новый файл',
    newFolderBtn: 'Новая папка',
    filePathPlaceholder: 'Относительный путь, напр. src/app.ts или README.md',
    folderPathPlaceholder: 'Относительный каталог, напр. docs/design',
    createBtn: 'Создать',
    cancelBtn: 'Отмена',
    filterPlaceholder: 'Фильтр файлов и путей…',
    deleteTitle: 'Удалить (требуется подтверждение)',
    deleteAriaLabel: 'Удалить',
    emptyDirHint: 'Каталог пуст. Нажмите «Новый файл» или попросите ИИ создать структуру проекта.',
    selectFileHint: 'Выберите файл слева для просмотра/правки или поручите проект ИИ-ассистенту',
    askAIBtn: 'Поручить проект ИИ',
    savingBtn: 'Сохранение…',
    saveBtn: 'Сохранить',
    readyTitle: 'Готово! Попробуйте написать в чате, например:',
    samplePrompt1Prefix: '«Просмотри структуру локального проекта и создай ',
    samplePrompt1Suffix: '»',
    samplePrompt2: '«Прочитай конфигурационные файлы проекта и добавь комментарии»',
    samplePrompt3Prefix: '«Создай черновик плана реализации в каталоге ',
    samplePrompt3Suffix: '»',
    recentLogsLabel: 'Недавние действия:',
    actorManual: 'Вручную',
    createdDirToast: 'Создан каталог {path}',
    createdFileToast: 'Создан файл {path}',
    createFailedToast: 'Не удалось создать',
    unsavedConfirm: 'В файле «{path}» есть несохранённые изменения. Переключение приведёт к их потере. Продолжить?',
    readFailedToast: 'Не удалось прочитать файл',
    savedToast: 'Сохранено: {path}',
    saveFailedToast: 'Ошибка сохранения',
    deletedToast: 'Удалено: {path}',
    deleteFailedToast: 'Ошибка удаления',
    askAIPromptWithFile: 'Я подключил локальную папку проекта «{project}». Используй local_project_read для чтения «{file}» и предложи улучшения.',
    askAIPromptWorkspace: 'Я подключил локальную папку проекта «{project}». Сначала используй local_project_list для обзора структуры и спроси, какие файлы создать или изменить.',
  },
  trigger: {
    titleBound: 'Локальный проект: {name} (управление файлами и правами)',
    titleReconnect: 'Нажмите, чтобы восстановить доступ к «{name}»',
    titleUnbound: 'Подключить локальную папку для работы с файлами прямо в чате',
    labelReconnect: 'Восстановить {name}',
    labelUnbound: 'Локальный проект',
  },
}

const BUNDLES: Record<BrandLocale, LocalProjectCopy> = {
  'zh-CN': ZH_CN,
  'zh-TW': ZH_TW,
  'en-US': EN_US,
  'ja-JP': JA_JP,
  'ko-KR': KO_KR,
  'ru-RU': RU_RU,
}

export function getLocalProjectCopy(locale?: string): LocalProjectCopy {
  return BUNDLES[normalizeBrandLocale(locale ?? resolveActiveLocale())]
}

export function fmtLocalProject(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}
