// 助手侧「小文案」六语言层：业务动作兜底、情境引导兜底、命令面板关键词。零上游 locales 冲突。
import type { BrandLocale } from './brand.ts'
import { normalizeBrandLocale, resolveActiveLocale } from './localProjectCopy.ts'

export interface AssistantSmallCopy {
  /** action.key -> [fallbackLabel, fallbackPrompt] */
  actions: Record<string, [string, string]>
  /** flat guide keys: "tourId.title", "tourId.stepKey.title", "tourId.stepKey.desc" */
  guides: Record<string, string>
  /** command id -> comma-separated locale-specific search keywords */
  cmdKw: Record<string, string>
}

// ===== zh-CN =====
const ZH_CN: AssistantSmallCopy = {
  actions: {
    'office.presence': ['查看团队态势', '总结一下我们部门当前的工作态势'],
    'office.directive': ['给同事下批示', '帮我给部门的同事下一条批示：'],
    'office.my_maintenance': ['看我的协同与批示', '列出等我处理的事项和待回复的批示'],
    'docs.submit': ['起草并提交公文', '帮我起草一份公文并进入审批：'],
    'docs.review': ['审批待审公文', '列出待我审批的公文，并帮我逐条看要点'],
    'automation.approve': ['授权自动化运行', '列出等我授权的自动化运行'],
    'ops.overview': ['看运营统计', '看一下本周的运营统计概况'],
    'quality.zero_hit': ['看零命中文档', '列出最近没人搜到的文档，我看看该补什么'],
    'budget.my_usage': ['看我的本月用量', '我这个月用了多少 token'],
    'org.departments': ['看组织架构', '列出公司现在的部门与人数'],
    'audit.trail': ['查审计日志', '看一下最近的审计事件'],
  },
  guides: {
    'kbList.title': '知识库列表', 'kbList.create.title': '创建知识库', 'kbList.create.desc': '点击这里创建你的第一个知识库',
    'kbCreate.title': '新建知识库', 'kbDetail.title': '知识库详情',
    'kbDetail.intro.title': '欢迎', 'kbDetail.intro.desc': '在这里管理你的文档和内容',
    'kbDetail.upload.title': '上传文档', 'kbDetail.upload.desc': '点击这里添加新文档',
    'kbDetail.done.title': '完成', 'kbDetail.done.desc': '你已掌握基本操作',
    'chat.title': '对话引导', 'chat.kb.title': '知识范围', 'chat.kb.desc': '选择要引用的知识库',
    'chat.input.title': '输入问题', 'chat.input.desc': '在这里输入你想问的问题',
    'chat.send.title': '发送', 'chat.send.desc': '点击或按回车发送',
    'chat.done.title': '开始对话', 'chat.done.desc': '你已准备好开始智能对话',
    'tenantModels.title': '模型配置',
    'agentList.title': '智能体', 'agentList.create.title': '创建智能体', 'agentList.create.desc': '点击这里创建你的第一个智能体',
    'agentCreate.title': '新建智能体',
  },
  cmdKw: {
    'open-assistant': '助手,帮助', 'new-chat': '新建,对话',
    'open-kb-list': '知识库,文档', 'open-agents': '智能体,数字员工',
    'open-organizations': '组织,共享', 'open-settings': '设置,配置',
    'open-product-tour': '引导,新手,教程', 'open-office': '办公室,首页',
    'open-console': '控制台,我的,待办',
  },
}

// ===== en-US =====
const EN_US: AssistantSmallCopy = {
  actions: {
    'office.presence': ['View team status', 'Summarize our department\'s current work status'],
    'office.directive': ['Send directive', 'Help me send a directive to a colleague:'],
    'office.my_maintenance': ['My collaboration & directives', 'List items pending my action and directives awaiting reply'],
    'docs.submit': ['Draft & submit document', 'Help me draft a document and submit for approval:'],
    'docs.review': ['Review pending documents', 'List documents pending my approval and summarize key points'],
    'automation.approve': ['Authorize automation run', 'List automation runs awaiting my authorization'],
    'ops.overview': ['Operations overview', 'Show this week\'s operations statistics'],
    'quality.zero_hit': ['Zero-hit documents', 'List recently unsearched documents to identify gaps'],
    'budget.my_usage': ['My monthly usage', 'How many tokens have I used this month'],
    'org.departments': ['Organization structure', 'List current departments and headcount'],
    'audit.trail': ['Audit log', 'Show recent audit events'],
  },
  guides: {
    'kbList.title': 'Knowledge bases', 'kbList.create.title': 'Create knowledge base', 'kbList.create.desc': 'Click here to create your first knowledge base',
    'kbCreate.title': 'New knowledge base', 'kbDetail.title': 'Knowledge base details',
    'kbDetail.intro.title': 'Welcome', 'kbDetail.intro.desc': 'Manage your documents and content here',
    'kbDetail.upload.title': 'Upload document', 'kbDetail.upload.desc': 'Click here to add a new document',
    'kbDetail.done.title': 'Done', 'kbDetail.done.desc': 'You have learned the basics',
    'chat.title': 'Chat guide', 'chat.kb.title': 'Knowledge scope', 'chat.kb.desc': 'Choose which knowledge base to reference',
    'chat.input.title': 'Ask a question', 'chat.input.desc': 'Type your question here',
    'chat.send.title': 'Send', 'chat.send.desc': 'Click or press Enter to send',
    'chat.done.title': 'Start chatting', 'chat.done.desc': 'You are ready to begin',
    'tenantModels.title': 'Model settings',
    'agentList.title': 'Agents', 'agentList.create.title': 'Create agent', 'agentList.create.desc': 'Click here to create your first agent',
    'agentCreate.title': 'New agent',
  },
  cmdKw: {
    'open-assistant': 'assistant,help', 'new-chat': 'new,conversation',
    'open-kb-list': 'knowledge,docs', 'open-agents': 'agent,bot',
    'open-organizations': 'org,team', 'open-settings': 'settings,preferences',
    'open-product-tour': 'guide,tour,onboarding', 'open-office': 'office,home',
    'open-console': 'console,me,todo',
  },
}

// ===== patch helper =====
type DeepPartial<T> = { [K in keyof T]?: T[K] extends Record<string, unknown> ? DeepPartial<T[K]> : T[K] }

function patchSmallCopy(base: AssistantSmallCopy, patch: DeepPartial<AssistantSmallCopy>): AssistantSmallCopy {
  return {
    actions: { ...base.actions, ...(patch.actions as Record<string, [string, string]> || {}) },
    guides: { ...base.guides, ...(patch.guides as Record<string, string> || {}) },
    cmdKw: { ...base.cmdKw, ...(patch.cmdKw as Record<string, string> || {}) },
  }
}

// ===== zh-TW =====
const ZH_TW: AssistantSmallCopy = patchSmallCopy(ZH_CN, {
  actions: {
    'office.presence': ['查看團隊態勢', '總結一下我們部門當前的工作態勢'],
    'office.directive': ['給同事下批示', '幫我給部門的同事下一條批示：'],
    'office.my_maintenance': ['看我的協同與批示', '列出等我處理的事項和待回覆的批示'],
    'docs.submit': ['起草並提交公文', '幫我起草一份公文並進入審批：'],
    'docs.review': ['審批待審公文', '列出待我審批的公文，並幫我逐條看要點'],
    'automation.approve': ['授權自動化運行', '列出等我授權的自動化運行'],
    'ops.overview': ['看營運統計', '看一下本週的營運統計概況'],
    'quality.zero_hit': ['看零命中文檔', '列出最近沒人搜到的文檔，我看看該補什麼'],
    'budget.my_usage': ['看我的本月用量', '我這個月用了多少 token'],
    'org.departments': ['看組織架構', '列出公司現在的部門與人數'],
    'audit.trail': ['查審計日誌', '看一下最近的審計事件'],
  },
  guides: {
    'kbList.title': '知識庫列表', 'kbList.create.title': '建立知識庫', 'kbList.create.desc': '點擊這裡建立你的第一個知識庫',
    'kbCreate.title': '新建知識庫', 'kbDetail.title': '知識庫詳情',
    'kbDetail.intro.title': '歡迎', 'kbDetail.intro.desc': '在這裡管理你的文件和內容',
    'kbDetail.upload.title': '上傳文件', 'kbDetail.upload.desc': '點擊這裡新增文件',
    'kbDetail.done.title': '完成', 'kbDetail.done.desc': '你已掌握基本操作',
    'chat.title': '對話引導', 'chat.kb.title': '知識範圍', 'chat.kb.desc': '選擇要引用的知識庫',
    'chat.input.title': '輸入問題', 'chat.input.desc': '在這裡輸入你想問的問題',
    'chat.send.title': '傳送', 'chat.send.desc': '點擊或按 Enter 傳送',
    'chat.done.title': '開始對話', 'chat.done.desc': '你已準備好開始智慧對話',
    'tenantModels.title': '模型設定',
    'agentList.title': '智慧體', 'agentList.create.title': '建立智慧體', 'agentList.create.desc': '點擊這裡建立你的第一個智慧體',
    'agentCreate.title': '新建智慧體',
  },
  cmdKw: {
    'open-assistant': '助手,幫助', 'new-chat': '新建,對話',
    'open-kb-list': '知識庫,文件', 'open-agents': '智慧體,數位員工',
    'open-organizations': '組織,共享', 'open-settings': '設定,配置',
    'open-product-tour': '引導,新手,教學', 'open-office': '辦公室,首頁',
    'open-console': '控制台,我的,待辦',
  },
})

// ===== ja-JP =====
const JA_JP: AssistantSmallCopy = patchSmallCopy(EN_US, {
  actions: {
    'office.presence': ['チーム状況を見る', '部門の現在の業務状況をまとめてください'],
    'office.directive': ['指示を出す', '部門の同僚に指示を出してください：'],
    'office.my_maintenance': ['協業と指示を見る', '対応待ちの項目と返信待ちの指示を一覧表示'],
    'docs.submit': ['公文を起草・提出', '公文を起草して承認に回してください：'],
    'docs.review': ['公文を承認', '承認待ちの公文を一覧し要点をまとめてください'],
    'automation.approve': ['自動化を承認', '承認待ちの自動化実行を一覧表示'],
    'ops.overview': ['運営統計を見る', '今週の運営統計の概要を表示'],
    'quality.zero_hit': ['ゼロヒット文書', '最近検索されていない文書を一覧表示'],
    'budget.my_usage': ['今月の使用量', '今月のトークン使用量を教えてください'],
    'org.departments': ['組織構成を見る', '現在の部門と人数を一覧表示'],
    'audit.trail': ['監査ログ', '最近の監査イベントを表示'],
  },
  guides: {
    'kbList.title': 'ナレッジベース一覧', 'kbList.create.title': 'ナレッジベースを作成', 'kbList.create.desc': 'ここをクリックして最初のナレッジベースを作成',
    'kbCreate.title': '新規ナレッジベース', 'kbDetail.title': 'ナレッジベース詳細',
    'kbDetail.intro.title': 'ようこそ', 'kbDetail.intro.desc': 'ここでドキュメントとコンテンツを管理します',
    'kbDetail.upload.title': 'ドキュメントをアップロード', 'kbDetail.upload.desc': 'ここをクリックして新しいドキュメントを追加',
    'kbDetail.done.title': '完了', 'kbDetail.done.desc': '基本操作を習得しました',
    'chat.title': 'チャットガイド', 'chat.kb.title': 'ナレッジ範囲', 'chat.kb.desc': '参照するナレッジベースを選択',
    'chat.input.title': '質問を入力', 'chat.input.desc': 'ここに質問を入力してください',
    'chat.send.title': '送信', 'chat.send.desc': 'クリックまたは Enter で送信',
    'chat.done.title': 'チャット開始', 'chat.done.desc': '準備が整いました',
    'tenantModels.title': 'モデル設定',
    'agentList.title': 'エージェント', 'agentList.create.title': 'エージェントを作成', 'agentList.create.desc': 'ここをクリックして最初のエージェントを作成',
    'agentCreate.title': '新規エージェント',
  },
  cmdKw: {
    'open-assistant': 'アシスタント,ヘルプ', 'new-chat': '新規,会話',
    'open-kb-list': 'ナレッジ,ドキュメント', 'open-agents': 'エージェント,ボット',
    'open-organizations': '組織,チーム', 'open-settings': '設定,環境設定',
    'open-product-tour': 'ガイド,ツアー,オンボーディング', 'open-office': 'オフィス,ホーム',
    'open-console': 'コンソール,マイページ,タスク',
  },
})

// ===== ko-KR =====
const KO_KR: AssistantSmallCopy = patchSmallCopy(EN_US, {
  actions: {
    'office.presence': ['팀 현황 보기', '우리 부서의 현재 업무 현황을 요약해 주세요'],
    'office.directive': ['지시 내리기', '부서 동료에게 지시를 내려 주세요:'],
    'office.my_maintenance': ['내 협업 및 지시', '처리 대기 항목과 회신 대기 지시를 나열해 주세요'],
    'docs.submit': ['공문 기안 및 제출', '공문을 기안하고 결재에 올려 주세요:'],
    'docs.review': ['공문 결재', '결재 대기 공문을 나열하고 요점을 정리해 주세요'],
    'automation.approve': ['자동화 승인', '승인 대기 자동화 실행을 나열해 주세요'],
    'ops.overview': ['운영 통계 보기', '이번 주 운영 통계 개요를 보여 주세요'],
    'quality.zero_hit': ['미검색 문서 보기', '최근 검색되지 않은 문서를 나열해 주세요'],
    'budget.my_usage': ['이번 달 사용량', '이번 달 토큰 사용량을 알려 주세요'],
    'org.departments': ['조직 구조 보기', '현재 부서와 인원을 나열해 주세요'],
    'audit.trail': ['감사 로그', '최근 감사 이벤트를 보여 주세요'],
  },
  guides: {
    'kbList.title': '지식 베이스 목록', 'kbList.create.title': '지식 베이스 만들기', 'kbList.create.desc': '여기를 클릭하여 첫 번째 지식 베이스를 만드세요',
    'kbCreate.title': '새 지식 베이스', 'kbDetail.title': '지식 베이스 상세',
    'kbDetail.intro.title': '환영합니다', 'kbDetail.intro.desc': '여기에서 문서와 콘텐츠를 관리합니다',
    'kbDetail.upload.title': '문서 업로드', 'kbDetail.upload.desc': '여기를 클릭하여 새 문서를 추가하세요',
    'kbDetail.done.title': '완료', 'kbDetail.done.desc': '기본 작업을 익혔습니다',
    'chat.title': '대화 가이드', 'chat.kb.title': '지식 범위', 'chat.kb.desc': '참조할 지식 베이스를 선택하세요',
    'chat.input.title': '질문 입력', 'chat.input.desc': '여기에 질문을 입력하세요',
    'chat.send.title': '보내기', 'chat.send.desc': '클릭하거나 Enter를 눌러 전송',
    'chat.done.title': '대화 시작', 'chat.done.desc': '시작할 준비가 되었습니다',
    'tenantModels.title': '모델 설정',
    'agentList.title': '에이전트', 'agentList.create.title': '에이전트 만들기', 'agentList.create.desc': '여기를 클릭하여 첫 번째 에이전트를 만드세요',
    'agentCreate.title': '새 에이전트',
  },
  cmdKw: {
    'open-assistant': '어시스턴트,도움말', 'new-chat': '새로 만들기,대화',
    'open-kb-list': '지식 베이스,문서', 'open-agents': '에이전트,봇',
    'open-organizations': '조직,팀', 'open-settings': '설정,환경설정',
    'open-product-tour': '가이드,투어,온보딩', 'open-office': '오피스,홈',
    'open-console': '콘솔,나의,할 일',
  },
})

// ===== ru-RU =====
const RU_RU: AssistantSmallCopy = patchSmallCopy(EN_US, {
  actions: {
    'office.presence': ['Статус команды', 'Подведите итог текущей рабочей ситуации в отделе'],
    'office.directive': ['Дать указание', 'Помогите мне дать указание коллеге:'],
    'office.my_maintenance': ['Мои задачи и указания', 'Покажите ожидающие моего действия элементы и указания'],
    'docs.submit': ['Подготовить и подать документ', 'Помогите мне составить документ и отправить на утверждение:'],
    'docs.review': ['Утвердить документы', 'Покажите документы на утверждение и выделите ключевые моменты'],
    'automation.approve': ['Разрешить автоматизацию', 'Покажите автоматизации, ожидающие моего разрешения'],
    'ops.overview': ['Обзор операций', 'Покажите статистику операций за эту неделю'],
    'quality.zero_hit': ['Ненайденные документы', 'Покажите документы, которые никто не искал'],
    'budget.my_usage': ['Мой расход за месяц', 'Сколько токенов я использовал в этом месяце'],
    'org.departments': ['Структура организации', 'Покажите текущие отделы и численность'],
    'audit.trail': ['Журнал аудита', 'Покажите последние события аудита'],
  },
  guides: {
    'kbList.title': 'Базы знаний', 'kbList.create.title': 'Создать базу знаний', 'kbList.create.desc': 'Нажмите здесь, чтобы создать первую базу знаний',
    'kbCreate.title': 'Новая база знаний', 'kbDetail.title': 'Сведения о базе знаний',
    'kbDetail.intro.title': 'Добро пожаловать', 'kbDetail.intro.desc': 'Здесь вы управляете документами и контентом',
    'kbDetail.upload.title': 'Загрузить документ', 'kbDetail.upload.desc': 'Нажмите здесь, чтобы добавить документ',
    'kbDetail.done.title': 'Готово', 'kbDetail.done.desc': 'Вы освоили основные действия',
    'chat.title': 'Руководство по чату', 'chat.kb.title': 'Область знаний', 'chat.kb.desc': 'Выберите базу знаний для ссылки',
    'chat.input.title': 'Задайте вопрос', 'chat.input.desc': 'Введите свой вопрос здесь',
    'chat.send.title': 'Отправить', 'chat.send.desc': 'Нажмите или нажмите Enter для отправки',
    'chat.done.title': 'Начать чат', 'chat.done.desc': 'Вы готовы к началу',
    'tenantModels.title': 'Настройки моделей',
    'agentList.title': 'Агенты', 'agentList.create.title': 'Создать агента', 'agentList.create.desc': 'Нажмите здесь, чтобы создать первого агента',
    'agentCreate.title': 'Новый агент',
  },
  cmdKw: {
    'open-assistant': 'ассистент,помощь', 'new-chat': 'создать,беседа',
    'open-kb-list': 'база знаний,документы', 'open-agents': 'агент,бот',
    'open-organizations': 'организация,команда', 'open-settings': 'настройки,конфигурация',
    'open-product-tour': 'руководство,тур,онбординг', 'open-office': 'офис,главная',
    'open-console': 'консоль,мои,задачи',
  },
})

const BUNDLES: Record<BrandLocale, AssistantSmallCopy> = {
  'zh-CN': ZH_CN, 'zh-TW': ZH_TW, 'en-US': EN_US,
  'ja-JP': JA_JP, 'ko-KR': KO_KR, 'ru-RU': RU_RU,
}

export function getAssistantSmallCopy(locale?: string): AssistantSmallCopy {
  return BUNDLES[normalizeBrandLocale(locale ?? resolveActiveLocale())]
}

export function fmtAssistantSmall(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}

/** Split comma-separated keywords for a command id, trimming whitespace. */
export function getCommandKeywords(id: string, locale?: string): string[] {
  const copy = getAssistantSmallCopy(locale)
  const raw = copy.cmdKw[id]
  if (!raw) return []
  return raw.split(',').map((s) => s.trim()).filter(Boolean)
}
