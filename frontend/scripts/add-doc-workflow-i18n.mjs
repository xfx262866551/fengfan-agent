// 一次性脚本：把「文档工作流」文案写入 6 个语言包（menu + 顶层块）。
// 用法: node scripts/add-doc-workflow-i18n.mjs
import fs from 'node:fs'
import path from 'node:path'

const locales = {
  'zh-CN': {
    menu: '文档工作流',
    block: {
      title: '文档工作流',
      description: '起草 → 人审 → 下发。审批通过前不能下发；改出新版本会重新进入审核。',
      create: '新建文档',
      empty: '还没有文档，先新建一份草稿',
      name: '标题',
      namePlaceholder: '例如：服务器采购合同',
      docType: '文档类型',
      types: {
        general: '通用', gongwen: '公文', weekly: '周报', report: '报告', contract: '合同',
      },
      requirements: '写作要求',
      requirementsPlaceholder: '读者、结构、必须包含的内容、参考材料',
      content: '初始正文',
      contentPlaceholder: '可以先自己写一版，也可以留空后用模型生成',
      statusLabel: '状态',
      status: {
        draft: '草稿', in_review: '审核中', approved: '已通过', rejected: '已驳回', published: '已下发',
      },
      version: '版本',
      updatedAt: '更新时间',
      actions: '操作',
      open: '打开',
      detailTitle: '文档详情',
      generate: '生成草稿',
      edit: '编辑正文',
      saveDraft: '保存新版本',
      submit: '提交审核',
      approve: '通过',
      reject: '驳回',
      publish: '下发',
      export: '取已审批正文',
      copy: '复制',
      copied: '已复制',
      reviewComment: '审核意见',
      reviewCommentPlaceholder: '驳回时请说明需要修改什么',
      versions: '版本历史',
      loadFailed: '加载文档失败',
      actionFailed: '操作失败',
      nameRequired: '请填写标题',
      created: '已创建',
      saved: '已保存',
      generated: '已生成新草稿',
      submitted: '已提交审核',
      approved: '已审批通过',
      rejected: '已驳回',
      published: '已下发',
      exported: '已取到已审批正文',
      exportBlocked: '当前版本未通过审批，不能下发',
    },
  },
  'zh-TW': {
    menu: '文件工作流',
    block: {
      title: '文件工作流',
      description: '起草 → 人審 → 下發。審批通過前不能下發；改出新版本會重新進入審核。',
      create: '新增文件',
      empty: '尚無文件，先新增一份草稿',
      name: '標題',
      namePlaceholder: '例如：伺服器採購合約',
      docType: '文件類型',
      types: {
        general: '通用', gongwen: '公文', weekly: '週報', report: '報告', contract: '合約',
      },
      requirements: '寫作要求',
      requirementsPlaceholder: '讀者、結構、必須包含的內容、參考資料',
      content: '初始正文',
      contentPlaceholder: '可以先自己寫一版，也可以留空後用模型生成',
      statusLabel: '狀態',
      status: {
        draft: '草稿', in_review: '審核中', approved: '已通過', rejected: '已駁回', published: '已下發',
      },
      version: '版本',
      updatedAt: '更新時間',
      actions: '操作',
      open: '開啟',
      detailTitle: '文件詳情',
      generate: '生成草稿',
      edit: '編輯正文',
      saveDraft: '儲存新版本',
      submit: '提交審核',
      approve: '通過',
      reject: '駁回',
      publish: '下發',
      export: '取已審批正文',
      copy: '複製',
      copied: '已複製',
      reviewComment: '審核意見',
      reviewCommentPlaceholder: '駁回時請說明需要修改什麼',
      versions: '版本歷史',
      loadFailed: '載入文件失敗',
      actionFailed: '操作失敗',
      nameRequired: '請填寫標題',
      created: '已建立',
      saved: '已儲存',
      generated: '已生成新草稿',
      submitted: '已提交審核',
      approved: '已審批通過',
      rejected: '已駁回',
      published: '已下發',
      exported: '已取到已審批正文',
      exportBlocked: '目前版本未通過審批，不能下發',
    },
  },
  'en-US': {
    menu: 'Document workflows',
    block: {
      title: 'Document workflows',
      description: 'Draft → human review → release. Nothing can be released before approval; a new revision goes back to review.',
      create: 'New document',
      empty: 'No documents yet — create the first draft',
      name: 'Title',
      namePlaceholder: 'e.g. Server purchase contract',
      docType: 'Document type',
      types: {
        general: 'General', gongwen: 'Official letter', weekly: 'Weekly report', report: 'Report', contract: 'Contract',
      },
      requirements: 'Writing brief',
      requirementsPlaceholder: 'Audience, structure, must-have content, source material',
      content: 'Initial body',
      contentPlaceholder: 'Write a first version, or leave empty and generate one with the model',
      statusLabel: 'Status',
      status: {
        draft: 'Draft', in_review: 'In review', approved: 'Approved', rejected: 'Rejected', published: 'Released',
      },
      version: 'Version',
      updatedAt: 'Updated',
      actions: 'Actions',
      open: 'Open',
      detailTitle: 'Document',
      generate: 'Generate draft',
      edit: 'Edit body',
      saveDraft: 'Save new version',
      submit: 'Submit for review',
      approve: 'Approve',
      reject: 'Reject',
      publish: 'Release',
      export: 'Get approved text',
      copy: 'Copy',
      copied: 'Copied',
      reviewComment: 'Review comment',
      reviewCommentPlaceholder: 'When rejecting, say what must change',
      versions: 'Version history',
      loadFailed: 'Failed to load the document',
      actionFailed: 'Action failed',
      nameRequired: 'Enter a title',
      created: 'Created',
      saved: 'Saved',
      generated: 'New draft generated',
      submitted: 'Submitted for review',
      approved: 'Approved',
      rejected: 'Rejected',
      published: 'Released',
      exported: 'Approved text loaded',
      exportBlocked: 'The current version is not approved and cannot be released',
    },
  },
  'ja-JP': {
    menu: '文書ワークフロー',
    block: {
      title: '文書ワークフロー',
      description: '起草 → 人によるレビュー → 配布。承認前に配布できません。新しい版にすると再レビューになります。',
      create: '文書を作成',
      empty: 'まだ文書がありません。最初の草稿を作成してください',
      name: 'タイトル',
      namePlaceholder: '例：サーバー購入契約書',
      docType: '文書種別',
      types: {
        general: '汎用', gongwen: '公文', weekly: '週報', report: '報告書', contract: '契約書',
      },
      requirements: '執筆要件',
      requirementsPlaceholder: '読者、構成、必ず含める内容、参考資料',
      content: '初期本文',
      contentPlaceholder: '自分で書くか、空欄のままモデルに生成させます',
      statusLabel: '状態',
      status: {
        draft: '草稿', in_review: 'レビュー中', approved: '承認済み', rejected: '差戻し', published: '配布済み',
      },
      version: '版',
      updatedAt: '更新日時',
      actions: '操作',
      open: '開く',
      detailTitle: '文書の詳細',
      generate: '草稿を生成',
      edit: '本文を編集',
      saveDraft: '新しい版を保存',
      submit: 'レビューへ提出',
      approve: '承認',
      reject: '差戻し',
      publish: '配布',
      export: '承認済み本文を取得',
      copy: 'コピー',
      copied: 'コピーしました',
      reviewComment: 'レビューコメント',
      reviewCommentPlaceholder: '差戻しの場合は修正点を記入してください',
      versions: '版履歴',
      loadFailed: '文書の読み込みに失敗しました',
      actionFailed: '操作に失敗しました',
      nameRequired: 'タイトルを入力してください',
      created: '作成しました',
      saved: '保存しました',
      generated: '新しい草稿を生成しました',
      submitted: 'レビューへ提出しました',
      approved: '承認しました',
      rejected: '差戻しました',
      published: '配布しました',
      exported: '承認済み本文を取得しました',
      exportBlocked: '現在の版は未承認のため配布できません',
    },
  },
  'ko-KR': {
    menu: '문서 워크플로',
    block: {
      title: '문서 워크플로',
      description: '초안 → 사람 검토 → 배포. 승인 전에는 배포할 수 없고, 새 버전을 만들면 다시 검토합니다.',
      create: '문서 만들기',
      empty: '문서가 없습니다. 첫 초안을 만들어 보세요',
      name: '제목',
      namePlaceholder: '예: 서버 구매 계약서',
      docType: '문서 유형',
      types: {
        general: '일반', gongwen: '공문', weekly: '주간 보고', report: '보고서', contract: '계약서',
      },
      requirements: '작성 요구사항',
      requirementsPlaceholder: '독자, 구조, 반드시 포함할 내용, 참고 자료',
      content: '초기 본문',
      contentPlaceholder: '직접 작성하거나 비워 두고 모델로 생성할 수 있습니다',
      statusLabel: '상태',
      status: {
        draft: '초안', in_review: '검토 중', approved: '승인됨', rejected: '반려됨', published: '배포됨',
      },
      version: '버전',
      updatedAt: '수정 시각',
      actions: '작업',
      open: '열기',
      detailTitle: '문서 상세',
      generate: '초안 생성',
      edit: '본문 편집',
      saveDraft: '새 버전 저장',
      submit: '검토 요청',
      approve: '승인',
      reject: '반려',
      publish: '배포',
      export: '승인된 본문 가져오기',
      copy: '복사',
      copied: '복사됨',
      reviewComment: '검토 의견',
      reviewCommentPlaceholder: '반려 시 수정할 내용을 적어 주세요',
      versions: '버전 기록',
      loadFailed: '문서를 불러오지 못했습니다',
      actionFailed: '작업 실패',
      nameRequired: '제목을 입력하세요',
      created: '생성됨',
      saved: '저장됨',
      generated: '새 초안이 생성되었습니다',
      submitted: '검토 요청됨',
      approved: '승인되었습니다',
      rejected: '반려되었습니다',
      published: '배포되었습니다',
      exported: '승인된 본문을 가져왔습니다',
      exportBlocked: '현재 버전이 승인되지 않아 배포할 수 없습니다',
    },
  },
  'ru-RU': {
    menu: 'Документооборот',
    block: {
      title: 'Документооборот',
      description: 'Черновик → проверка человеком → выпуск. До утверждения выпуск невозможен; новая версия снова уходит на проверку.',
      create: 'Создать документ',
      empty: 'Документов пока нет — создайте первый черновик',
      name: 'Название',
      namePlaceholder: 'например, Договор на закупку серверов',
      docType: 'Тип документа',
      types: {
        general: 'Общий', gongwen: 'Служебное письмо', weekly: 'Недельный отчёт', report: 'Отчёт', contract: 'Договор',
      },
      requirements: 'Требования к тексту',
      requirementsPlaceholder: 'Читатели, структура, обязательные разделы, исходные материалы',
      content: 'Начальный текст',
      contentPlaceholder: 'Напишите первую версию или оставьте пустым для генерации моделью',
      statusLabel: 'Статус',
      status: {
        draft: 'Черновик', in_review: 'На проверке', approved: 'Утверждён', rejected: 'Отклонён', published: 'Выпущен',
      },
      version: 'Версия',
      updatedAt: 'Обновлён',
      actions: 'Действия',
      open: 'Открыть',
      detailTitle: 'Документ',
      generate: 'Сгенерировать черновик',
      edit: 'Редактировать текст',
      saveDraft: 'Сохранить новую версию',
      submit: 'Отправить на проверку',
      approve: 'Утвердить',
      reject: 'Отклонить',
      publish: 'Выпустить',
      export: 'Получить утверждённый текст',
      copy: 'Копировать',
      copied: 'Скопировано',
      reviewComment: 'Комментарий проверки',
      reviewCommentPlaceholder: 'При отклонении укажите, что исправить',
      versions: 'История версий',
      loadFailed: 'Не удалось загрузить документ',
      actionFailed: 'Действие не выполнено',
      nameRequired: 'Укажите название',
      created: 'Создано',
      saved: 'Сохранено',
      generated: 'Новый черновик создан',
      submitted: 'Отправлено на проверку',
      approved: 'Утверждено',
      rejected: 'Отклонено',
      published: 'Выпущено',
      exported: 'Утверждённый текст получен',
      exportBlocked: 'Текущая версия не утверждена — выпуск запрещён',
    },
  },
}

const esc = (v) => String(v).replace(/\\/g, '\\\\').replace(/'/g, "\\'")

function skipString(src, i) {
  const quote = src[i]
  i++
  while (i < src.length) {
    if (src[i] === '\\') { i += 2; continue }
    if (src[i] === quote) return i + 1
    i++
  }
  return i
}

function findMatchingBrace(src, i) {
  let depth = 0
  while (i < src.length) {
    const ch = src[i]
    const next = src[i + 1]
    if (ch === '/' && next === '/') {
      const nl = src.indexOf('\n', i)
      i = nl < 0 ? src.length : nl + 1
      continue
    }
    if (ch === '/' && next === '*') {
      const end = src.indexOf('*/', i + 2)
      i = end < 0 ? src.length : end + 2
      continue
    }
    if (ch === "'" || ch === '"' || ch === '`') { i = skipString(src, i); continue }
    if (ch === '{') depth++
    else if (ch === '}') {
      depth--
      if (depth === 0) return i
    }
    i++
  }
  return -1
}

/** 顶层（depth 1）key 对象。 */
function findTopLevelKeyObject(src, key) {
  const start = src.indexOf('export default')
  if (start < 0) return null
  let depth = 0
  let i = start
  while (i < src.length) {
    const ch = src[i]
    const next = src[i + 1]
    if (ch === '/' && next === '/') {
      const nl = src.indexOf('\n', i)
      i = nl < 0 ? src.length : nl + 1
      continue
    }
    if (ch === '/' && next === '*') {
      const end = src.indexOf('*/', i + 2)
      i = end < 0 ? src.length : end + 2
      continue
    }
    if (ch === "'" || ch === '"' || ch === '`') { i = skipString(src, i); continue }
    if (ch === '{') { depth++; i++; continue }
    if (ch === '}') { depth--; i++; continue }
    if (depth === 1 && src.startsWith(key, i) && !/[A-Za-z0-9_$]/.test(src[i - 1] ?? '')) {
      let j = i + key.length
      while (j < src.length && /\s/.test(src[j])) j++
      if (src[j] === ':') {
        j++
        while (j < src.length && /\s/.test(src[j])) j++
        if (src[j] === '{') {
          const close = findMatchingBrace(src, j)
          if (close > j) return { open: j, close }
        }
      }
    }
    i++
  }
  return null
}

function insertBeforeClose(src, closeIndex, text) {
  const head = src.slice(0, closeIndex)
  const lineStart = head.lastIndexOf('\n') + 1
  const closeIndent = head.slice(lineStart).replace(/[^\s].*$/, '')
  const trimmed = head.replace(/\s+$/, '')
  const needsComma = !trimmed.endsWith('{') && !trimmed.endsWith(',')
  return trimmed + (needsComma ? ',' : '') + '\n' + text + '\n' + closeIndent + src.slice(closeIndex)
}

function kv(obj, indent) {
  return Object.entries(obj)
    .map(([k, v]) => {
      if (v && typeof v === 'object') {
        return `${indent}${k}: {\n${kv(v, indent + '  ')}\n${indent}},`
      }
      return `${indent}${k}: '${esc(v)}',`
    })
    .join('\n')
}

const dir = path.join(process.cwd(), 'src', 'i18n', 'locales')
for (const [code, spec] of Object.entries(locales)) {
  const file = path.join(dir, `${code}.ts`)
  let src = fs.readFileSync(file, 'utf8')
  if (src.includes('documentWorkflows: {')) {
    console.log(`${code}: already present, skipped`)
    continue
  }
  // menu.documentWorkflows
  const menu = findTopLevelKeyObject(src, 'menu')
  if (menu) {
    src = insertBeforeClose(src, menu.close, `    documentWorkflows: '${esc(spec.menu)}',`)
  } else {
    console.warn(`${code}: menu block not found`)
  }
  // 顶层 documentWorkflows 块
  const close = (() => {
    const start = src.indexOf('export default')
    let depth = 0
    for (let i = start; i < src.length; i++) {
      const ch = src[i]
      if (ch === "'" || ch === '"' || ch === '`') { i = skipString(src, i) - 1; continue }
      if (ch === '/' && src[i + 1] === '/') { const nl = src.indexOf('\n', i); i = (nl < 0 ? src.length : nl) - 1; continue }
      if (ch === '/' && src[i + 1] === '*') { const end = src.indexOf('*/', i + 2); i = (end < 0 ? src.length : end + 1); continue }
      if (ch === '{') depth++
      else if (ch === '}') { depth--; if (depth === 0) return i }
    }
    return -1
  })()
  if (close < 0) {
    console.error(`${code}: cannot locate export default close`)
    continue
  }
  src = insertBeforeClose(src, close, `  documentWorkflows: {\n${kv(spec.block, '    ')}\n  },`)
  fs.writeFileSync(file, src, 'utf8')
  console.log(`${code}: added documentWorkflows`)
}
