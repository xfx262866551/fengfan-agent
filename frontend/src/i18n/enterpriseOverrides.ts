// 企业二开文案覆盖层（任务119/121/122）：
// 1. 不修改上游 locales/*.ts（零冲突基础，后续合并上游 54 文件拆包也安全）；
// 2. 不把非品牌占位文案塞进 brand.ts（brand.test.ts 强制要求 BRAND_OVERRIDE_PATHS 跟随品牌改名）；
// 3. 新增 UI 文案通过 getEnterpriseCopy(locale) 读取，不污染 check-i18n 键审。

import { BRAND_LOCALES, type BrandLocale } from './brand.ts'

export interface EnterpriseScenarioCard {
  id: string
  emoji: string
  title: string
  desc: string
  prompt: string
}

export interface EnterpriseCopyBundle {
  onboarding: {
    title: string
    subtitle: string
    selectDept: string
    reasonPlaceholder: string
    submit: string
    selectWarning: string
    submitSuccess: string
    submitError: string
    myRequestsTitle: string
    statusPending: string
    statusApproved: string
    statusRejected: string
    refreshBtn: string
    approvedRedirectNotice: string
    pendingNotice: string
    noDepts: string
  }
  login: {
    dingtalkLogin: string
    dingtalkRedirecting: string
    dingtalkNotConfigured: string
    dingtalkFailed: string
    // 任务188/A99：飞书 / 企业微信登录按钮与"离职账号"提示。
    feishuLogin: string
    feishuRedirecting: string
    feishuNotConfigured: string
    feishuFailed: string
    wecomLogin: string
    wecomRedirecting: string
    wecomNotConfigured: string
    wecomFailed: string
    accountInactive: string
  }
  creatChat: {
    sectionTitle: string
    sectionHint: string
    cards: EnterpriseScenarioCard[]
  }
  canvas: {
    submitReview: string
    submitting: string
    pendingReview: string
    approved: string
    rejected: string
    draft: string
    published: string
    submitSuccess: string
    submitFailed: string
    defaultDocTitle: string
    defaultDocRequirements: string
    openInCanvas: string
    openingCanvas: string
    goToApprovalPage: string
    loadWorkflowFailed: string
    docTypes: Record<string, string>
  }
  externalDb: {
    badge: string
    tablesLabel: string
    rowCountLabel: string
    rowCountUnit: string
    truncatedHint: string
    sqlDigestLabel: string
    previewHint: string
    emptyRows: string
    openPivotCanvas: string
  }
}

const ENTERPRISE_LOCALES = BRAND_LOCALES

type LocaleOverrides = Record<BrandLocale, Record<string, unknown>>

const PLATFORM_OVERRIDES: LocaleOverrides = {
  'zh-CN': {
    platform: {
      subtitle: '企业级智能知识中枢与办公协作平台',
      description: '融合公司与部门分级知识库、品牌海报画布、公文起草审批与 OA 数据直连，让每一次回答与创作都有据可查',
      rag: '制度问答溯源',
      agent: '部门分级授权',
      wiki: '海报与公文画布',
      hybridSearch: 'OA 只读直连',
      multimodalParsing: '公司库、部门库、个人库分级隔离，跨部门限时借调',
      hybridSearchEngine: '回答必带原文出处，对话直出品牌海报与公文送审',
      ragQandA: '新员工实名申请入部门，全链路敏感脱敏与操作审计',
      independentTenant: '实名加入所属部门',
      fullApiAccess: '共享公司与部门知识资产',
      knowledgeBaseManagement: '个人专属知识库与智能办公',
      carousel: {
        agenticRagTitle: '企业制度问答与原文溯源',
        agenticRagDesc: '回答必带制度来源标注，一键定位原始条款',
        hybridSearchTitle: '公司 · 部门 · 个人分级知识架构',
        hybridSearchDesc: '部门严格隔离，跨部门限时借调与点对点安全分享',
        wikiTitle: '对话式品牌海报创作与多版本画布',
        wikiDesc: '自动检索部门品牌视觉规范，画布支持版本回看与修改',
        smartDocRetrievalTitle: '公文周报起草与人审门禁',
        smartDocRetrievalDesc: '国标公文自动成稿进画布，一键提交领导审批',
      },
    },
    tenant: {
      switcher: {
        menuLabel: '切换部门/组织',
      },
    },
    settings: {
      workspaceSettings: '组织与空间设置',
    },
    auth: {
      subtitle: '企业制度问答、部门知识库与智能办公协作平台',
    },
    agentStream: {
      operations: {
        names: {
          ops: {
            stats: '查看运营统计报表',
            department_stats: '查看部门消耗统计',
            traces: '查询近期执行轨迹',
            trace_timeline: '查看跨表排障时间线',
            outcomes: '查看业务成果与单任务成本',
            blind_spots: '查看知识库盲区榜',
          },
        },
      },
    },
  },
  'zh-TW': {
    platform: {
      subtitle: '企業級智能知識中樞與辦公協作平台',
      description: '融合公司與部門分級知識庫、品牌海報畫布、公文起草審批與 OA 數據直連，讓每一次回答與創作都有據可查',
      rag: '制度問答溯源',
      agent: '部門分級授權',
      wiki: '海報與公文畫布',
      hybridSearch: 'OA 只讀直連',
      multimodalParsing: '公司庫、部門庫、個人庫分級隔離，跨部門限時借調',
      hybridSearchEngine: '回答必帶原文出處，對話直出品牌海報與公文送審',
      ragQandA: '新員工實名申請入部門，全鏈路敏感脫敏與操作審計',
      independentTenant: '實名加入所屬部門',
      fullApiAccess: '共享公司與部門知識資產',
      knowledgeBaseManagement: '個人專屬知識庫與智能辦公',
      carousel: {
        agenticRagTitle: '企業制度問答與原文溯源',
        agenticRagDesc: '回答必帶制度來源標註，一鍵定位原始條款',
        hybridSearchTitle: '公司 · 部門 · 個人分級知識架構',
        hybridSearchDesc: '部門嚴格隔離，跨部門限時借調與點對點安全分享',
        wikiTitle: '對話式品牌海報創作與多版本畫布',
        wikiDesc: '自動檢索部門品牌視覺規範，畫布支援版本回看與修改',
        smartDocRetrievalTitle: '公文週報起草與人審門禁',
        smartDocRetrievalDesc: '標準公文自動成稿進畫布，一鍵提交主管審批',
      },
    },
    tenant: {
      switcher: {
        menuLabel: '切換部門/組織',
      },
    },
    settings: {
      workspaceSettings: '組織與空間設定',
    },
    auth: {
      subtitle: '企業制度問答、部門知識庫與智能辦公協作平台',
    },
    agentStream: {
      operations: {
        names: {
          ops: {
            stats: '查看營運統計報表',
            department_stats: '查看部門消耗統計',
            traces: '查詢近期執行軌跡',
            trace_timeline: '查看跨表排障時間線',
            outcomes: '查看業務成果與單任務成本',
            blind_spots: '查看知識庫盲區榜',
          },
        },
      },
    },
  },
  'en-US': {
    platform: {
      subtitle: 'Enterprise Intelligent Knowledge Hub & Workplace Collaboration Platform',
      description: 'Unified company and department knowledge bases, brand poster canvas, document approval workflows, and read-only OA insights — grounded in verifiable sources',
      rag: 'Verifiable Policy Q&A',
      agent: 'Department Access Control',
      wiki: 'Poster & Document Canvas',
      hybridSearch: 'Read-Only OA Query',
      multimodalParsing: 'Company, department & personal tiers with time-bound borrowing',
      hybridSearchEngine: 'Answers cite original policies; generate posters & submit drafts from chat',
      ragQandA: 'Verified onboarding into departments with redaction & full audit trail',
      independentTenant: 'Join your department directory',
      fullApiAccess: 'Access company & team knowledge securely',
      knowledgeBaseManagement: 'Personal workspace & AI workplace assistant',
      carousel: {
        agenticRagTitle: 'Verifiable Enterprise Policy Q&A',
        agenticRagDesc: 'Every answer cites the exact policy document and clause',
        hybridSearchTitle: 'Company · Department · Personal Tiers',
        hybridSearchDesc: 'Strict isolation with time-limited borrowing & peer sharing',
        wikiTitle: 'Conversational Brand Posters & Multi-Version Canvas',
        wikiDesc: 'Retrieves brand guidelines automatically with versioned canvas editing',
        smartDocRetrievalTitle: 'Document Drafting & Human Review Gate',
        smartDocRetrievalDesc: 'Draft official notices into canvas and submit for approval in one click',
      },
    },
    tenant: {
      switcher: {
        menuLabel: 'Switch Department / Org',
      },
    },
    settings: {
      workspaceSettings: 'Organization Settings',
    },
    auth: {
      subtitle: 'Enterprise policy Q&A, department knowledge bases & smart office collaboration',
    },
    agentStream: {
      operations: {
        names: {
          ops: {
            stats: 'Get operations stats',
            department_stats: 'Get department usage stats',
            traces: 'List execution traces',
            trace_timeline: 'Get unified trace timeline',
            outcomes: 'Get business outcomes & unit cost',
            blind_spots: 'Get knowledge blind spots',
          },
        },
      },
    },
  },
  'ja-JP': {
    platform: {
      subtitle: 'エンタープライズ知識ハブ＆業務協働プラットフォーム',
      description: '全社・部門別ナレッジベース、ブランドポスターキャンバス、稟議・公文書ワークフロー、読み取り専用 OA 連携を統合し、根拠ある回答と業務創出を実現',
      rag: '規程検索・出典追跡',
      agent: '部門階層権限',
      wiki: 'ポスター・文書キャンバス',
      hybridSearch: 'OA 読み取り連携',
      multimodalParsing: '全社・部門・個人の 3 層分離と期限付き部門間貸出',
      hybridSearchEngine: '原典出典付きの回答とチャット直結のポスター・公文書作成承認',
      ragQandA: '実名部門参加申請、機密マスキング、全操作監査ログ',
      independentTenant: '所属部門への参加申請',
      fullApiAccess: '全社・部門ナレッジの安全な共有',
      knowledgeBaseManagement: '個人専用ナレッジとスマート業務支援',
      carousel: {
        agenticRagTitle: '社内規程 Q&A と原典トレーサビリティ',
        agenticRagDesc: 'すべての回答に出典ドキュメントと該当条項を明示',
        hybridSearchTitle: '全社・部門・個人 3 層ナレッジ構造',
        hybridSearchDesc: '部門分離と期限付き閲覧承認による安全な共有',
        wikiTitle: '対話型ブランドポスター生成＆履歴キャンバス',
        wikiDesc: 'ブランドガイドラインを自動参照し、バージョン比較と修正に対応',
        smartDocRetrievalTitle: '公文書起案と承認ゲート',
        smartDocRetrievalDesc: 'チャットで起案し、キャンバスからワンクリックで承認申請',
      },
    },
    tenant: {
      switcher: {
        menuLabel: '部門・組織を切替',
      },
    },
    settings: {
      workspaceSettings: '組織・スペース設定',
    },
    auth: {
      subtitle: '社内規程Q&A、部門別ナレッジベース＆スマート業務協働プラットフォーム',
    },
    agentStream: {
      operations: {
        names: {
          ops: {
            stats: '運用統計を表示',
            department_stats: '部門別利用統計を表示',
            traces: '実行トレース一覧を取得',
            trace_timeline: '横断トレースタイムラインを取得',
            outcomes: '業務成果・タスク単価を取得',
            blind_spots: 'ナレッジ空白地帯を取得',
          },
        },
      },
    },
  },
  'ko-KR': {
    platform: {
      subtitle: '엔터프라이즈 지능형 지식 허브 및 업무 협업 플랫폼',
      description: '전사·부서 계층 지식 베이스, 브랜드 포스터 캔버스, 문서 결재 워크플로우 및 읽기 전용 OA 데이터 조회를 하나로 통합합니다',
      rag: '사규 검색 및 출처 추적',
      agent: '부서 계층 권한',
      wiki: '포스터·문서 캔버스',
      hybridSearch: 'OA 읽기 전용 연동',
      multimodalParsing: '전사·부서·개인 3단 격리 및 기간 한정 대여 승인',
      hybridSearchEngine: '원문 출처 기반 답변, 채팅에서 포스터 제작 및 문서 결재 상신',
      ragQandA: '부서 실명 가입 승인, 민감정보 마스킹 및 감사 로그',
      independentTenant: '소속 부서 가입 신청',
      fullApiAccess: '전사·부서 지식 자산 공유',
      knowledgeBaseManagement: '개인 전용 지식 베이스 및 스마트 오피스',
      carousel: {
        agenticRagTitle: '사내 규정 Q&A 및 원문 추적',
        agenticRagDesc: '모든 답변에 출처 문서와 조항을 정확히 표시',
        hybridSearchTitle: '전사 · 부서 · 개인 계층형 지식 구조',
        hybridSearchDesc: '부서 격리 및 기간 한정 부서 간 대여·안전 공유',
        wikiTitle: '대화형 브랜드 포스터 제작 및 버전 캔버스',
        wikiDesc: '브랜드 가이드라인을 자동 조회해 캔버스에서 버전별 수정',
        smartDocRetrievalTitle: '공문 기안 및 결재 승인 게이트',
        smartDocRetrievalDesc: '대화에서 기안하고 캔버스에서 원클릭으로 결재 상신',
      },
    },
    tenant: {
      switcher: {
        menuLabel: '부서/조직 전환',
      },
    },
    settings: {
      workspaceSettings: '조직 및 공간 설정',
    },
    auth: {
      subtitle: '사내 규정 Q&A, 부서별 지식 베이스 및 스마트 오피스 협업 플랫폼',
    },
    agentStream: {
      operations: {
        names: {
          ops: {
            stats: '운영 통계 조회',
            department_stats: '부서별 사용량 통계 조회',
            traces: '실행 궤적 목록 조회',
            trace_timeline: '통합 추적 타임라인 조회',
            outcomes: '업무 성과 및 건당 비용 조회',
            blind_spots: '지식 사각지대 보드 조회',
          },
        },
      },
    },
  },
  'ru-RU': {
    platform: {
      subtitle: 'Корпоративный центр знаний и интеллектуальная платформа совместной работы',
      description: 'Иерархия баз знаний компании и отделов, холст для бренд-постеров, согласование документов и безопасное чтение данных OA с проверкой источников',
      rag: 'Поиск по регламентам',
      agent: 'Права по отделам',
      wiki: 'Холст постеров и документов',
      hybridSearch: 'Запросы OA (чтение)',
      multimodalParsing: 'Разделение баз компании, отделов и личных пространств с временным доступом',
      hybridSearchEngine: 'Ответы со ссылками на источники, постеры и согласование прямо в чате',
      ragQandA: 'Заявки на вступление в отдел, маскирование данных и аудит действий',
      independentTenant: 'Вступление в свой отдел',
      fullApiAccess: 'Доступ к знаниям компании и команды',
      knowledgeBaseManagement: 'Личная база знаний и рабочий ассистент',
      carousel: {
        agenticRagTitle: 'Вопросы по регламентам с цитированием источников',
        agenticRagDesc: 'Каждый ответ подтверждён точным пунктом документа',
        hybridSearchTitle: 'Иерархия: Компания · Отдел · Личная база',
        hybridSearchDesc: 'Строгая изоляция и временное делегирование доступа',
        wikiTitle: 'Генерация бренд-постеров в диалоге и холст версий',
        wikiDesc: 'Автопоиск брендбука и сравнение версий на правом холсте',
        smartDocRetrievalTitle: 'Подготовка документов и контроль согласования',
        smartDocRetrievalDesc: 'Черновик в холсте и отправка руководителю в один клик',
      },
    },
    tenant: {
      switcher: {
        menuLabel: 'Сменить отдел / организацию',
      },
    },
    settings: {
      workspaceSettings: 'Настройки организации',
    },
    auth: {
      subtitle: 'Вопросы по регламентам, базы знаний отделов и умная корпоративная платформа',
    },
    agentStream: {
      operations: {
        names: {
          ops: {
            stats: 'Статистика эксплуатации',
            department_stats: 'Статистика по отделам',
            traces: 'Список трассировок выполнения',
            trace_timeline: 'Единый таймлайн трассировки',
            outcomes: 'Бизнес-результаты и стоимость задачи',
            blind_spots: 'Слепые зоны базы знаний',
          },
        },
      },
    },
  },
}

const ENTERPRISE_COPY: Record<BrandLocale, EnterpriseCopyBundle> = {
  'zh-CN': {
    onboarding: {
      title: '欢迎加入公司，请申请加入所属部门',
      subtitle: '风帆平台已启用公司组织架构。请选择您所在的部门并提交入部申请，审批通过后即可自动开通知识库与智能办公权限。',
      selectDept: '请选择所属部门',
      reasonPlaceholder: '填写姓名/岗位等备注（可选）',
      submit: '提交入部申请',
      selectWarning: '请先选择要加入的部门',
      submitSuccess: '入部申请已提交，请等待管理员审批',
      submitError: '提交入部申请失败',
      myRequestsTitle: '我的申请记录',
      statusPending: '待审批',
      statusApproved: '已批准（请刷新状态进入）',
      statusRejected: '已拒绝（可重新提交）',
      refreshBtn: '刷新审批状态',
      approvedRedirectNotice: '您的入部申请已获批准，正在进入风帆办公台…',
      pendingNotice: '管理员尚未完成审批，请稍后再试',
      noDepts: '公司暂未配置启用中的部门，请联系公司管理员先创建部门',
    },
    login: {
      dingtalkLogin: '使用钉钉扫码登录',
      dingtalkRedirecting: '正在跳转钉钉授权…',
      dingtalkNotConfigured: '企业管理员尚未配置钉钉应用凭据（DINGTALK_APP_KEY），请先使用账号密码登录',
      dingtalkFailed: '钉钉登录失败，请重试',
      feishuLogin: '使用飞书扫码登录',
      feishuRedirecting: '正在跳转飞书授权…',
      feishuNotConfigured: '企业管理员尚未配置飞书应用凭据（FEISHU_APP_ID），请先使用账号密码登录',
      feishuFailed: '飞书登录失败，请重试',
      wecomLogin: '使用企业微信扫码登录',
      wecomRedirecting: '正在跳转企业微信授权…',
      wecomNotConfigured: '企业管理员尚未配置企业微信应用凭据（WECOM_CORP_ID），请先使用账号密码登录',
      wecomFailed: '企业微信登录失败，请重试',
      accountInactive: '账号已停用或已离职，无法通过单点登录进入；如需恢复请联系管理员',
    },
    creatChat: {
      sectionTitle: '企业高频办公场景，点击立即开始',
      sectionHint: '已默认开启智能推理，支持检索知识库、阅读内置技能、生成海报并提交公文审批',
      cards: [
        {
          id: 'policy',
          emoji: '📘',
          title: '查公司制度与考勤报销',
          desc: '精准检索公司与本部门制度库，回答必带原文条款出处',
          prompt: '员工入职满一年后有几天带薪年假？出差住宿和交通标准是什么？',
        },
        {
          id: 'poster',
          emoji: '🎨',
          title: '制作新品营销海报',
          desc: '自动检索部门品牌视觉规范，在右侧画布出图并支持多版本修改',
          prompt: '帮我制作一张风帆企业智能助手的新品宣传海报，自动套用我们的品牌视觉规范',
        },
        {
          id: 'doc',
          emoji: '📝',
          title: '起草公文 / 周报并提交审批',
          desc: '按国标公文或工作报告规范成稿，推入右侧画布并一键提交审批',
          prompt: '请按标准公文格式帮我起草一份《关于开展部门季度知识库盘点工作的通知》，完成后创建审批单',
        },
        {
          id: 'oa',
          emoji: '📊',
          title: '查询 OA 审批与考勤数据',
          desc: '只读直连企业 OA 数据库，用自然语言统计考勤、报销与流程数据',
          prompt: '帮我查询一下本部门最近一个月的考勤与报销统计情况',
        },
      ],
    },
    canvas: {
      submitReview: '提交审批',
      submitting: '提交中…',
      pendingReview: '待领导审批',
      approved: '已审批',
      rejected: '已驳回',
      draft: '草稿',
      published: '已发布',
      submitSuccess: '已提交至文档工作流，等待领导审批',
      submitFailed: '提交审批失败',
      defaultDocTitle: '画布起草文稿',
      defaultDocRequirements: '从对话画布一键提交领导审批',
      openInCanvas: '在画布中打开',
      openingCanvas: '加载正文中…',
      goToApprovalPage: '前往审批页',
      loadWorkflowFailed: '拉取文档正文失败',
      docTypes: {
        gongwen: '公文',
        weekly: '周报',
        report: '汇报',
        contract: '合同',
        general: '通用文档',
      },
    },
    externalDb: {
      badge: '数据中台问数',
      tablesLabel: '命中白名单表',
      rowCountLabel: '结果行数',
      rowCountUnit: '行',
      truncatedHint: '结果已截断（仅返回前部数据）',
      sqlDigestLabel: 'SQL 审计指纹',
      previewHint: '仅预览前 {count} 行（共 {total} 行），完整数据与 CSV 导出请前往右侧画布',
      emptyRows: '查询成功，但没有符合条件的记录',
      openPivotCanvas: '在画布中查看透视表',
    },
  },
  'zh-TW': {
    onboarding: {
      title: '歡迎加入公司，請申請加入所屬部門',
      subtitle: '風帆平台已啟用公司組織架構。請選擇您所在的部門並提交申請，審批通過後即可開通知識庫與智能辦公權限。',
      selectDept: '請選擇所屬部門',
      reasonPlaceholder: '填寫姓名/職位等備註（可選）',
      submit: '提交入部申請',
      selectWarning: '請先選擇要加入的部門',
      submitSuccess: '入部申請已提交，請等待管理員審批',
      submitError: '提交入部申請失敗',
      myRequestsTitle: '我的申請記錄',
      statusPending: '待審批',
      statusApproved: '已批准（請重新整理狀態進入）',
      statusRejected: '已拒絕（可重新提交）',
      refreshBtn: '重新整理審批狀態',
      approvedRedirectNotice: '您的入部申請已獲批准，正在進入風帆辦公台…',
      pendingNotice: '管理員尚未完成審批，請稍後再試',
      noDepts: '公司暫未設定啟用中的部門，請聯繫公司管理員建立部門',
    },
    login: {
      dingtalkLogin: '使用釘釘掃碼登入',
      dingtalkRedirecting: '正在跳轉釘釘授權…',
      dingtalkNotConfigured: '企業管理員尚未設定釘釘應用憑據，請先使用帳號密碼登入',
      dingtalkFailed: '釘釘登入失敗，請重試',
      feishuLogin: '使用飛書掃碼登入',
      feishuRedirecting: '正在跳轉飛書授權…',
      feishuNotConfigured: '企業管理員尚未設定飛書應用憑據（FEISHU_APP_ID），請先使用帳號密碼登入',
      feishuFailed: '飛書登入失敗，請重試',
      wecomLogin: '使用企業微信掃碼登入',
      wecomRedirecting: '正在跳轉企業微信授權…',
      wecomNotConfigured: '企業管理員尚未設定企業微信應用憑據（WECOM_CORP_ID），請先使用帳號密碼登入',
      wecomFailed: '企業微信登入失敗，請重試',
      accountInactive: '帳號已停用或已離職，無法透過單一登入進入；如需恢復請聯絡管理員',
    },
    creatChat: {
      sectionTitle: '企業高頻辦公場景，點擊立即開始',
      sectionHint: '已預設開啟智能推理，支援檢索知識庫、閱讀內建技能、生成海報並提交公文審批',
      cards: [
        {
          id: 'policy',
          emoji: '📘',
          title: '查公司制度與考勤報銷',
          desc: '精準檢索公司與本部門制度庫，回答必帶原文出處',
          prompt: '員工入職滿一年後有幾天帶薪年假？出差住宿和交通標準是什麼？',
        },
        {
          id: 'poster',
          emoji: '🎨',
          title: '製作新品行銷海報',
          desc: '自動檢索部門品牌視覺規範，在右側畫布出圖並支援多版本修改',
          prompt: '幫我製作一張風帆企業智能助手的新品宣傳海報，自動套用我們的品牌視覺規範',
        },
        {
          id: 'doc',
          emoji: '📝',
          title: '起草公文 / 週報並提審批',
          desc: '依標準公文或工作報告規範成稿，推入右側畫布並一鍵提交審批',
          prompt: '請依標準公文格式幫我起草一份《關於開展部門季度知識庫盤點工作的通知》，完成後建立審批單',
        },
        {
          id: 'oa',
          emoji: '📊',
          title: '查詢 OA 審批與考勤數據',
          desc: '只讀直連企業 OA 資料庫，用自然語言統計考勤與報銷資料',
          prompt: '幫我查詢本部門最近一個月的考勤與報銷統計情況',
        },
      ],
    },
    canvas: {
      submitReview: '提交審批',
      submitting: '提交中…',
      pendingReview: '待主管審批',
      approved: '已審批',
      rejected: '已駁回',
      draft: '草稿',
      published: '已發佈',
      submitSuccess: '已提交至文件工作流，等待主管審批',
      submitFailed: '提交審批失敗',
      defaultDocTitle: '畫布起草文稿',
      defaultDocRequirements: '從對話畫布一鍵提交主管審批',
      openInCanvas: '在畫布中打開',
      openingCanvas: '載入正文中…',
      goToApprovalPage: '前往審批頁',
      loadWorkflowFailed: '讀取文件正文失敗',
      docTypes: {
        gongwen: '公文',
        weekly: '週報',
        report: '匯報',
        contract: '合約',
        general: '通用文件',
      },
    },
    externalDb: {
      badge: '數據中台問數',
      tablesLabel: '命中白名單表',
      rowCountLabel: '結果行數',
      rowCountUnit: '行',
      truncatedHint: '結果已截斷（僅返回前部數據）',
      sqlDigestLabel: 'SQL 審計指紋',
      previewHint: '僅預覽前 {count} 行（共 {total} 行），完整資料與 CSV 匯出請前往右側畫布',
      emptyRows: '查詢成功，但沒有符合條件的記錄',
      openPivotCanvas: '在畫布中查看透視表',
    },
  },
  'en-US': {
    onboarding: {
      title: 'Welcome! Request to Join Your Department',
      subtitle: 'Organization directory is enabled. Select your department below to submit a join request. Access will unlock automatically once approved.',
      selectDept: 'Select your department',
      reasonPlaceholder: 'Optional note (e.g. role or team)',
      submit: 'Submit Join Request',
      selectWarning: 'Please select a department first',
      submitSuccess: 'Join request submitted. Waiting for administrator approval.',
      submitError: 'Failed to submit join request',
      myRequestsTitle: 'My Join Requests',
      statusPending: 'Pending Approval',
      statusApproved: 'Approved (click refresh)',
      statusRejected: 'Rejected (can re-apply)',
      refreshBtn: 'Refresh Status',
      approvedRedirectNotice: 'Your request is approved! Entering Fengfan…',
      pendingNotice: 'Still pending approval. Please check again shortly.',
      noDepts: 'No active departments configured yet. Contact your company admin.',
    },
    login: {
      dingtalkLogin: 'Sign in with DingTalk QR',
      dingtalkRedirecting: 'Redirecting to DingTalk…',
      dingtalkNotConfigured: 'DingTalk SSO credentials (DINGTALK_APP_KEY) are not configured yet. Please sign in with email & password.',
      dingtalkFailed: 'DingTalk login failed, please retry',
      feishuLogin: 'Sign in with Feishu QR',
      feishuRedirecting: 'Redirecting to Feishu…',
      feishuNotConfigured: 'Feishu SSO credentials (FEISHU_APP_ID) are not configured yet. Please sign in with email & password.',
      feishuFailed: 'Feishu login failed, please retry',
      wecomLogin: 'Sign in with WeCom QR',
      wecomRedirecting: 'Redirecting to WeCom…',
      wecomNotConfigured: 'WeCom SSO credentials (WECOM_CORP_ID) are not configured yet. Please sign in with email & password.',
      wecomFailed: 'WeCom login failed, please retry',
      accountInactive: 'This account is disabled or offboarded and cannot sign in via SSO. Contact your administrator to restore access.',
    },
    creatChat: {
      sectionTitle: 'Enterprise Quick-Start Scenarios',
      sectionHint: 'Smart Reasoning is ready with company knowledge search, built-in skills, poster generation & document approval',
      cards: [
        {
          id: 'policy',
          emoji: '📘',
          title: 'Company Policies & Leave Rules',
          desc: 'Search company & team policies with exact clause citations',
          prompt: 'How many days of paid annual leave do employees get after 1 year, and what are the travel reimbursement limits?',
        },
        {
          id: 'poster',
          emoji: '🎨',
          title: 'Design Brand Marketing Poster',
          desc: 'Auto-lookup brand guidelines and generate versioned posters in canvas',
          prompt: 'Create a launch poster for the Fengfan Enterprise AI Assistant using our brand visual guidelines',
        },
        {
          id: 'doc',
          emoji: '📝',
          title: 'Draft Notice / Weekly Report for Approval',
          desc: 'Use standard formatting skills, preview in canvas & submit for review',
          prompt: 'Draft an official notice on our quarterly department knowledge base audit and submit it for workflow review',
        },
        {
          id: 'oa',
          emoji: '📊',
          title: 'Query OA Attendance & Expenses',
          desc: 'Read-only natural language queries against enterprise OA tables',
          prompt: 'Summarize our department attendance and expense approval statistics over the past month',
        },
      ],
    },
    canvas: {
      submitReview: 'Submit for Review',
      submitting: 'Submitting…',
      pendingReview: 'In Review',
      approved: 'Approved',
      rejected: 'Rejected',
      draft: 'Draft',
      published: 'Published',
      submitSuccess: 'Submitted to document workflow for manager review',
      submitFailed: 'Failed to submit for review',
      defaultDocTitle: 'Canvas Draft Document',
      defaultDocRequirements: 'Submitted directly from chat canvas',
      openInCanvas: 'Open in Canvas',
      openingCanvas: 'Loading…',
      goToApprovalPage: 'Go to Approvals',
      loadWorkflowFailed: 'Failed to load document content',
      docTypes: {
        gongwen: 'Official Notice',
        weekly: 'Weekly Report',
        report: 'Report',
        contract: 'Contract',
        general: 'General',
      },
    },
    externalDb: {
      badge: 'Data Platform Query',
      tablesLabel: 'Allowlisted tables',
      rowCountLabel: 'Rows',
      rowCountUnit: 'rows',
      truncatedHint: 'Truncated (showing leading rows)',
      sqlDigestLabel: 'SQL audit digest',
      previewHint: 'Showing first {count} of {total} rows. Open canvas for full pivot table & CSV export.',
      emptyRows: 'Query succeeded with no matching records',
      openPivotCanvas: 'View Pivot Table in Canvas',
    },
  },
  'ja-JP': {
    onboarding: {
      title: 'ようこそ、所属部門への参加申請を行ってください',
      subtitle: '組織ディレクトリが有効です。所属部門を選択して参加申請を送信してください。承認後すぐに利用開始できます。',
      selectDept: '部門を選択',
      reasonPlaceholder: '氏名・役職などのメモ（任意）',
      submit: '参加申請を送信',
      selectWarning: '先に部門を選択してください',
      submitSuccess: '参加申請を送信しました。管理者の承認をお待ちください',
      submitError: '参加申請の送信に失敗しました',
      myRequestsTitle: '申請履歴',
      statusPending: '承認待ち',
      statusApproved: '承認済み（更新して入室）',
      statusRejected: '却下（再申請可）',
      refreshBtn: '承認状況を確認',
      approvedRedirectNotice: '承認が確認されました。ワークスペースへ移動します…',
      pendingNotice: 'まだ承認されていません。しばらくしてお試しください',
      noDepts: '有効な部門がまだありません。会社管理者へお問い合わせください',
    },
    login: {
      dingtalkLogin: 'DingTalk QR コードでログイン',
      dingtalkRedirecting: 'DingTalk へ移動中…',
      dingtalkNotConfigured: 'DingTalk SSO 資格情報が未設定です。メールアドレスとパスワードでログインしてください。',
      dingtalkFailed: 'DingTalk ログインに失敗しました',
      feishuLogin: 'Feishu QR コードでログイン',
      feishuRedirecting: 'Feishu へ移動中…',
      feishuNotConfigured: 'Feishu SSO 資格情報（FEISHU_APP_ID）が未設定です。メールアドレスとパスワードでログインしてください。',
      feishuFailed: 'Feishu ログインに失敗しました',
      wecomLogin: 'WeCom QR コードでログイン',
      wecomRedirecting: 'WeCom へ移動中…',
      wecomNotConfigured: 'WeCom SSO 資格情報（WECOM_CORP_ID）が未設定です。メールアドレスとパスワードでログインしてください。',
      wecomFailed: 'WeCom ログインに失敗しました',
      accountInactive: 'このアカウントは無効化または退職済みのため、SSO でログインできません。復旧は管理者にご連絡ください。',
    },
    creatChat: {
      sectionTitle: 'よく使う業務シナリオ（クリックで開始）',
      sectionHint: 'スマート推論は社内規程検索・内蔵スキル・ポスター生成・文書承認に対応しています',
      cards: [
        {
          id: 'policy',
          emoji: '📘',
          title: '社内規程・勤怠・経費ルール確認',
          desc: '全社・部門規程を出典付きで正確に回答します',
          prompt: '勤続1年後の有給休暇日数と出張旅費・宿泊上限の規程を教えてください。',
        },
        {
          id: 'poster',
          emoji: '🎨',
          title: '新製品プロモーションポスター作成',
          desc: 'ブランドガイドラインを参照し右キャンバスで生成・編集します',
          prompt: 'ブランドビジュアル規程に沿って、風帆エンタープライズAIアシスタントの告知ポスターを作成してください',
        },
        {
          id: 'doc',
          emoji: '📝',
          title: '公文書・週報の起案と承認提出',
          desc: '定型フォーマットで起案しキャンバスから承認フローへ提出します',
          prompt: '部門ナレッジベース四半期棚卸し通知の公文書を起案し、承認申請を作成してください',
        },
        {
          id: 'oa',
          emoji: '📊',
          title: 'OA 承認・勤怠データの集計照会',
          desc: '読み取り専用で OA データベースを自然言語から検索します',
          prompt: '直近1か月の自部門の勤怠および経費申請状況を集計してください',
        },
      ],
    },
    canvas: {
      submitReview: '承認へ提出',
      submitting: '送信中…',
      pendingReview: '承認待ち',
      approved: '承認済み',
      rejected: '差し戻し',
      draft: '下書き',
      published: '公開済み',
      submitSuccess: '文書ワークフローへ提出し承認待ちになりました',
      submitFailed: '承認提出に失敗しました',
      defaultDocTitle: 'キャンバス起案文書',
      defaultDocRequirements: 'チャットキャンバスからワンクリック承認提出',
      openInCanvas: 'キャンバスで開く',
      openingCanvas: '読み込み中…',
      goToApprovalPage: '承認ページへ',
      loadWorkflowFailed: '文書本文の取得に失敗しました',
      docTypes: {
        gongwen: '公文書',
        weekly: '週報',
        report: '報告書',
        contract: '契約書',
        general: '一般文書',
      },
    },
    externalDb: {
      badge: 'データ照会',
      tablesLabel: '対象テーブル',
      rowCountLabel: '取得行数',
      rowCountUnit: '行',
      truncatedHint: '上限により一部のみ表示',
      sqlDigestLabel: 'SQL 監査ダイジェスト',
      previewHint: '先頭 {count} 行（全 {total} 行）を表示中。全件と CSV 出力はキャンバスで確認できます。',
      emptyRows: '照会は成功しましたが、該当するレコードはありません',
      openPivotCanvas: 'キャンバスでピボット表を開く',
    },
  },
  'ko-KR': {
    onboarding: {
      title: '환영합니다! 소속 부서 가입을 신청해 주세요',
      subtitle: '회사 조직 구조가 활성화되어 있습니다. 소속 부서를 선택해 신청하면 관리자 승인 후 바로 이용할 수 있습니다.',
      selectDept: '소속 부서 선택',
      reasonPlaceholder: '이름/직무 등 메모 (선택)',
      submit: '가입 신청',
      selectWarning: '먼저 부서를 선택해 주세요',
      submitSuccess: '부서 가입 신청이 제출되었습니다. 승인을 기다려 주세요.',
      submitError: '가입 신청에 실패했습니다',
      myRequestsTitle: '내 신청 내역',
      statusPending: '승인 대기',
      statusApproved: '승인됨 (새로고침하여 입장)',
      statusRejected: '반려됨 (재신청 가능)',
      refreshBtn: '승인 상태 새로고침',
      approvedRedirectNotice: '가입이 승인되었습니다. 작업 공간으로 이동합니다…',
      pendingNotice: '아직 관리자 승인 대기 중입니다.',
      noDepts: '활성화된 부서가 없습니다. 회사 관리자에게 문의하세요.',
    },
    login: {
      dingtalkLogin: 'DingTalk QR 로그인',
      dingtalkRedirecting: 'DingTalk 인증 페이지로 이동 중…',
      dingtalkNotConfigured: 'DingTalk SSO 인증 정보가 아직 설정되지 않았습니다. 이메일과 비밀번호로 로그인해 주세요.',
      dingtalkFailed: 'DingTalk 로그인에 실패했습니다',
      feishuLogin: 'Feishu QR 코드로 로그인',
      feishuRedirecting: 'Feishu로 이동 중…',
      feishuNotConfigured: 'Feishu SSO 자격 증명(FEISHU_APP_ID)이 설정되지 않았습니다. 이메일과 비밀번호로 로그인하세요.',
      feishuFailed: 'Feishu 로그인에 실패했습니다',
      wecomLogin: 'WeCom QR 코드로 로그인',
      wecomRedirecting: 'WeCom으로 이동 중…',
      wecomNotConfigured: 'WeCom SSO 자격 증명(WECOM_CORP_ID)이 설정되지 않았습니다. 이메일과 비밀번호로 로그인하세요.',
      wecomFailed: 'WeCom 로그인에 실패했습니다',
      accountInactive: '이 계정은 비활성화되었거나 퇴사 처리되어 SSO로 로그인할 수 없습니다. 복구는 관리자에게 문의하세요.',
    },
    creatChat: {
      sectionTitle: '자주 쓰는 업무 시나리오',
      sectionHint: '스마트 추론에서 사규 검색, 내장 스킬, 포스터 제작 및 문서 결재 상신을 바로 사용할 수 있습니다',
      cards: [
        {
          id: 'policy',
          emoji: '📘',
          title: '사내 규정 · 근태 · 경비 기준 조회',
          desc: '원문 출처 조항과 함께 정확하게 답변합니다',
          prompt: '입사 1년 후 연차 휴가 일수와 출장 숙박·교통비 기준을 알려주세요.',
        },
        {
          id: 'poster',
          emoji: '🎨',
          title: '신제품 마케팅 포스터 제작',
          desc: '브랜드 가이드를 자동 조회해 우측 캔버스에 생성합니다',
          prompt: '브랜드 시각 가이드를 적용해 펑판 기업 AI 어시스턴트 신제품 홍보 포스터를 제작해 주세요',
        },
        {
          id: 'doc',
          emoji: '📝',
          title: '공문 · 주간보고 작성 및 결재 상신',
          desc: '표준 양식으로 초안을 작성해 원클릭으로 결재를 요청합니다',
          prompt: '분기별 부서 지식베이스 점검 안내 공문을 작성하고 결재 워크플로우에 제출해 주세요',
        },
        {
          id: 'oa',
          emoji: '📊',
          title: 'OA 결재 · 근태 현황 조회',
          desc: '읽기 전용으로 OA 데이터베이스를 자연어로 조회합니다',
          prompt: '우리 부서의 최근 한 달 근태 및 경비 정산 통계를 조회해 주세요',
        },
      ],
    },
    canvas: {
      submitReview: '결재 상신',
      submitting: '상신 중…',
      pendingReview: '결재 대기',
      approved: '승인 완료',
      rejected: '반려됨',
      draft: '초안',
      published: '게시됨',
      submitSuccess: '문서 워크플로우로 결재 상신되었습니다',
      submitFailed: '결재 상신에 실패했습니다',
      defaultDocTitle: '캔버스 초안 문서',
      defaultDocRequirements: '채팅 캔버스에서 원클릭 결재 상신',
      openInCanvas: '캔버스에서 열기',
      openingCanvas: '불러오는 중…',
      goToApprovalPage: '결재 페이지로 이동',
      loadWorkflowFailed: '문서 본문을 불러오지 못했습니다',
      docTypes: {
        gongwen: '공문',
        weekly: '주간보고',
        report: '보고서',
        contract: '계약서',
        general: '일반 문서',
      },
    },
    externalDb: {
      badge: '데이터 플랫폼 조회',
      tablesLabel: '허용 테이블',
      rowCountLabel: '결과 행 수',
      rowCountUnit: '행',
      truncatedHint: '행 제한으로 일부만 표시됨',
      sqlDigestLabel: 'SQL 감사 다이제스트',
      previewHint: '상위 {count}행(전체 {total}행)만 미리 보기 합니다. 전체 피벗 테이블과 CSV 내보내기는 캔버스에서 확인하세요.',
      emptyRows: '조회에 성공했지만 조건에 맞는 기록이 없습니다',
      openPivotCanvas: '캔버스에서 피벗 테이블 보기',
    },
  },
  'ru-RU': {
    onboarding: {
      title: 'Добро пожаловать! Подайте заявку в свой отдел',
      subtitle: 'Включена корпоративная структура организации. Выберите свой отдел и отправьте заявку — доступ откроется сразу после одобрения.',
      selectDept: 'Выберите отдел',
      reasonPlaceholder: 'Должность / комментарий (необязательно)',
      submit: 'Отправить заявку',
      selectWarning: 'Сначала выберите отдел',
      submitSuccess: 'Заявка отправлена. Ожидайте одобрения администратора.',
      submitError: 'Не удалось отправить заявку',
      myRequestsTitle: 'Мои заявки',
      statusPending: 'Ожидает проверки',
      statusApproved: 'Одобрено (обновите статус)',
      statusRejected: 'Отклонено (можно подать снова)',
      refreshBtn: 'Проверить статус',
      approvedRedirectNotice: 'Заявка одобрена! Входим в систему…',
      pendingNotice: 'Заявка ещё на рассмотрении, попробуйте чуть позже.',
      noDepts: 'Активные отделы не найдены. Обратитесь к администратору компании.',
    },
    login: {
      dingtalkLogin: 'Войти через DingTalk QR',
      dingtalkRedirecting: 'Переход к авторизации DingTalk…',
      dingtalkNotConfigured: 'Учетные данные DingTalk SSO ещё не настроены администратором. Используйте вход по почте и паролю.',
      dingtalkFailed: 'Ошибка входа через DingTalk',
      feishuLogin: 'Войти по QR-коду Feishu',
      feishuRedirecting: 'Переход к Feishu…',
      feishuNotConfigured: 'Учётные данные Feishu SSO (FEISHU_APP_ID) не настроены. Войдите по email и паролю.',
      feishuFailed: 'Ошибка входа через Feishu',
      wecomLogin: 'Войти по QR-коду WeCom',
      wecomRedirecting: 'Переход к WeCom…',
      wecomNotConfigured: 'Учётные данные WeCom SSO (WECOM_CORP_ID) не настроены. Войдите по email и паролю.',
      wecomFailed: 'Ошибка входа через WeCom',
      accountInactive: 'Учётная запись отключена или сотрудник уволен — вход через SSO невозможен. Для восстановления обратитесь к администратору.',
    },
    creatChat: {
      sectionTitle: 'Популярные рабочие сценарии',
      sectionHint: 'Умный агент поддерживает поиск по регламентам, встроенные навыки, генерацию постеров и отправку документов на согласование',
      cards: [
        {
          id: 'policy',
          emoji: '📘',
          title: 'Регламенты, отпуска и командировки',
          desc: 'Точный поиск по базам компании и отдела со ссылками на пункты',
          prompt: 'Сколько дней оплачиваемого отпуска положено после первого года работы и какие лимиты на командировки?',
        },
        {
          id: 'poster',
          emoji: '🎨',
          title: 'Брендовый постер на правом холсте',
          desc: 'Автоматический учёт брендбука компании и правки по версиям',
          prompt: 'Создай промо-постер корпоративного ИИ-ассистента Фэнфань с учётом наших бренд-стандартов',
        },
        {
          id: 'doc',
          emoji: '📝',
          title: 'Подготовить документ и отправить на согласование',
          desc: 'Черновик на холсте и отправка руководителю в один клик',
          prompt: 'Составь официальное уведомление о квартальной ревизии базы знаний отдела и отправь его на согласование',
        },
        {
          id: 'oa',
          emoji: '📊',
          title: 'Статистика посещаемости и заявок в OA',
          desc: 'Безопасные запросы только на чтение к базе OA на естественном языке',
          prompt: 'Покажи статистику посещаемости и авансовых отчётов нашего отдела за последний месяц',
        },
      ],
    },
    canvas: {
      submitReview: 'На согласование',
      submitting: 'Отправка…',
      pendingReview: 'На согласовании',
      approved: 'Согласовано',
      rejected: 'Отклонено',
      draft: 'Черновик',
      published: 'Опубликовано',
      submitSuccess: 'Отправлено на согласование руководителю',
      submitFailed: 'Ошибка отправки на согласование',
      defaultDocTitle: 'Черновик из холста',
      defaultDocRequirements: 'Отправлено с правого холста чата',
      openInCanvas: 'Открыть на холсте',
      openingCanvas: 'Загрузка…',
      goToApprovalPage: 'К согласованию',
      loadWorkflowFailed: 'Не удалось загрузить текст документа',
      docTypes: {
        gongwen: 'Официальный документ',
        weekly: 'Еженедельный отчёт',
        report: 'Отчёт',
        contract: 'Договор',
        general: 'Документ',
      },
    },
    externalDb: {
      badge: 'Запрос к данным',
      tablesLabel: 'Таблицы',
      rowCountLabel: 'Строк',
      rowCountUnit: 'строк',
      truncatedHint: 'Вывод усечён (показаны первые строки)',
      sqlDigestLabel: 'Дайджест SQL-аудита',
      previewHint: 'Показаны первые {count} из {total} строк. Откройте холст для полной сводной таблицы и экспорта CSV.',
      emptyRows: 'Запрос выполнен, но подходящих записей не найдено',
      openPivotCanvas: 'Открыть сводную таблицу на холсте',
    },
  },
}

function deepMerge<T extends Record<string, unknown>>(base: T, overrides: Record<string, unknown>): T {
  const merged: Record<string, unknown> = { ...base }
  for (const [key, value] of Object.entries(overrides)) {
    const current = merged[key]
    if (value != null && typeof value === 'object' && !Array.isArray(value)) {
      const currentObj =
        current != null && typeof current === 'object' && !Array.isArray(current)
          ? (current as Record<string, unknown>)
          : {}
      merged[key] = deepMerge(currentObj, value as Record<string, unknown>)
    } else {
      merged[key] = value
    }
  }
  return merged as T
}

/**
 * 在品牌覆盖层之前把企业业务文案叠加到语言包上（不改动上游 locales/*.ts）。
 */
export function applyEnterpriseOverrides<T extends Record<BrandLocale, Record<string, unknown>>>(
  messages: T,
): T {
  const merged = {} as T
  for (const locale of ENTERPRISE_LOCALES) {
    const bundle = messages[locale]
    const overrides = PLATFORM_OVERRIDES[locale]
    merged[locale] = bundle && overrides ? deepMerge(bundle, overrides) : bundle
  }
  return merged
}

/**
 * 读取不走上游 localeKeyAudit 的企业扩展界面文案。
 */
export function getEnterpriseCopy(locale: string): EnterpriseCopyBundle {
  if ((ENTERPRISE_LOCALES as readonly string[]).includes(locale)) {
    return ENTERPRISE_COPY[locale as BrandLocale]
  }
  if (locale.startsWith('zh-TW') || locale.startsWith('zh-HK')) {
    return ENTERPRISE_COPY['zh-TW']
  }
  if (locale.startsWith('zh')) {
    return ENTERPRISE_COPY['zh-CN']
  }
  return ENTERPRISE_COPY['en-US']
}
