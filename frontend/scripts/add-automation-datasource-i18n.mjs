// 一次性脚本：把「自动化 · 外部数据源/阈值/推送」文案写进 6 个语言包。
// 用法: node scripts/add-automation-datasource-i18n.mjs
//
// 与 add-ext-ds-i18n.mjs 同一套括号扫描思路：只认 automation 块内指定路径的
// 对象，按缩进在闭合 } 前插入，避免正则命中同名键（例如别处的 fields）。
import fs from 'node:fs'
import path from 'node:path'

const locales = {
  'zh-CN': {
    fields: {
      datasource: '外部数据源',
      datasourceNone: '不查询外部库',
      threshold: '推送阈值',
      thresholdColumn: '指标列',
      thresholdRowCount: '结果行数',
      notifyChannel: '推送渠道',
      notifyChannelNone: '不推送',
      notifyTarget: 'Webhook 地址',
    },
    editor: {
      datasourceHint: '选择客户 OA 的只读库后，任务内容就是“要查什么”；执行时直接走 NL2SQL 查询，不启动助理对话。',
      thresholdHint: '不配置则每次运行都推送；配置后只在满足条件时推送（失败仍会告警）。',
      thresholdColumnHelp: '留空用结果行数；填列名则取第一行该列的数值。',
      notifyChannelHelp: '结果推送到群机器人；失败告警也走这个渠道。',
      notifyTargetHelp: '群机器人 Webhook 地址（含 token，仅你可见）。',
      notifyTargetPlaceholder: 'https://…',
    },
    datasourceSection: {
      title: '外部数据源',
      desc: '绑定 OA 只读库后，到点直接执行一次查询（不启动助理对话），并按阈值决定是否推送。',
    },
    errors: {
      thresholdValue: '请填写阈值数值',
      notifyTarget: '请填写推送 Webhook 地址',
    },
    push: { sent: '已推送', skipped: '未达阈值', failed: '推送失败' },
  },
  'zh-TW': {
    fields: {
      datasource: '外部資料源',
      datasourceNone: '不查詢外部庫',
      threshold: '推送閾值',
      thresholdColumn: '指標欄位',
      thresholdRowCount: '結果列數',
      notifyChannel: '推送管道',
      notifyChannelNone: '不推送',
      notifyTarget: 'Webhook 位址',
    },
    editor: {
      datasourceHint: '選擇客戶 OA 的唯讀庫後，任務內容就是「要查什麼」；執行時直接走 NL2SQL 查詢，不啟動助理對話。',
      thresholdHint: '未設定則每次執行都推送；設定後只在符合條件時推送（失敗仍會告警）。',
      thresholdColumnHelp: '留空用結果列數；填欄位名則取第一列該欄位的數值。',
      notifyChannelHelp: '結果推送到群機器人；失敗告警也走這個管道。',
      notifyTargetHelp: '群機器人 Webhook 位址（含 token，僅你可見）。',
      notifyTargetPlaceholder: 'https://…',
    },
    datasourceSection: {
      title: '外部資料源',
      desc: '綁定 OA 唯讀庫後，到點直接執行一次查詢（不啟動助理對話），並依閾值決定是否推送。',
    },
    errors: {
      thresholdValue: '請填寫閾值數值',
      notifyTarget: '請填寫推送 Webhook 位址',
    },
    push: { sent: '已推送', skipped: '未達閾值', failed: '推送失敗' },
  },
  'en-US': {
    fields: {
      datasource: 'External datasource',
      datasourceNone: 'No external query',
      threshold: 'Push threshold',
      thresholdColumn: 'Metric column',
      thresholdRowCount: 'Result rows',
      notifyChannel: 'Push channel',
      notifyChannelNone: 'Do not push',
      notifyTarget: 'Webhook URL',
    },
    editor: {
      datasourceHint: 'With a read-only OA datasource selected the task text is the question; runs query it directly without an assistant conversation.',
      thresholdHint: 'Without a threshold every run pushes; with one, only runs that meet it push (failures always alert).',
      thresholdColumnHelp: 'Leave empty to compare the row count; name a column to compare the first row’s value.',
      notifyChannelHelp: 'Results go to a group bot; failure alerts use the same channel.',
      notifyTargetHelp: 'Group-bot webhook URL (contains a token, visible only to you).',
      notifyTargetPlaceholder: 'https://…',
    },
    datasourceSection: {
      title: 'External datasource',
      desc: 'Runs a read-only query against the bound OA datasource on schedule (no assistant conversation) and pushes only when the threshold is met.',
    },
    errors: {
      thresholdValue: 'Enter a threshold value',
      notifyTarget: 'Enter the webhook URL',
    },
    push: { sent: 'Pushed', skipped: 'Below threshold', failed: 'Push failed' },
  },
  'ja-JP': {
    fields: {
      datasource: '外部データソース',
      datasourceNone: '外部クエリなし',
      threshold: 'プッシュ閾値',
      thresholdColumn: '指標列',
      thresholdRowCount: '結果行数',
      notifyChannel: 'プッシュ経路',
      notifyChannelNone: 'プッシュしない',
      notifyTarget: 'Webhook URL',
    },
    editor: {
      datasourceHint: '顧客 OA の読み取り専用 DB を選ぶと、タスク本文が「何を問い合わせるか」になります。実行時は NL2SQL を直接使い、アシスタント会話は開始しません。',
      thresholdHint: '未設定なら毎回プッシュ。設定すると条件を満たした時だけプッシュします（失敗は常に通知）。',
      thresholdColumnHelp: '空欄なら結果行数、列名を書くと先頭行のその列の値を使います。',
      notifyChannelHelp: '結果はグループボットへ送信。失敗通知も同じ経路です。',
      notifyTargetHelp: 'グループボットの Webhook URL（トークンを含むため本人のみ表示）。',
      notifyTargetPlaceholder: 'https://…',
    },
    datasourceSection: {
      title: '外部データソース',
      desc: 'OA の読み取り専用 DB を紐付けると、定刻にクエリを直接実行し（アシスタント会話なし）、閾値を満たす時だけプッシュします。',
    },
    errors: {
      thresholdValue: '閾値を入力してください',
      notifyTarget: 'Webhook URL を入力してください',
    },
    push: { sent: '送信済み', skipped: '閾値未満', failed: '送信失敗' },
  },
  'ko-KR': {
    fields: {
      datasource: '외부 데이터 소스',
      datasourceNone: '외부 쿼리 안 함',
      threshold: '푸시 임계값',
      thresholdColumn: '지표 열',
      thresholdRowCount: '결과 행 수',
      notifyChannel: '푸시 채널',
      notifyChannelNone: '푸시 안 함',
      notifyTarget: 'Webhook 주소',
    },
    editor: {
      datasourceHint: '고객 OA 읽기 전용 DB를 선택하면 작업 내용이 "무엇을 조회할지"가 됩니다. 실행 시 NL2SQL을 직접 사용하며 어시스턴트 대화를 시작하지 않습니다.',
      thresholdHint: '설정하지 않으면 매번 푸시하고, 설정하면 조건을 만족할 때만 푸시합니다(실패는 항상 알림).',
      thresholdColumnHelp: '비우면 결과 행 수, 열 이름을 쓰면 첫 행의 해당 값과 비교합니다.',
      notifyChannelHelp: '결과는 그룹 봇으로 전송되며 실패 알림도 같은 채널을 씁니다.',
      notifyTargetHelp: '그룹 봇 Webhook 주소(토큰 포함, 본인만 표시).',
      notifyTargetPlaceholder: 'https://…',
    },
    datasourceSection: {
      title: '외부 데이터 소스',
      desc: 'OA 읽기 전용 DB를 연결하면 정해진 시각에 쿼리를 직접 실행하고(어시스턴트 대화 없음) 임계값을 만족할 때만 푸시합니다.',
    },
    errors: {
      thresholdValue: '임계값을 입력하세요',
      notifyTarget: 'Webhook 주소를 입력하세요',
    },
    push: { sent: '전송됨', skipped: '임계값 미만', failed: '전송 실패' },
  },
  'ru-RU': {
    fields: {
      datasource: 'Внешний источник',
      datasourceNone: 'Без внешнего запроса',
      threshold: 'Порог отправки',
      thresholdColumn: 'Столбец метрики',
      thresholdRowCount: 'Число строк',
      notifyChannel: 'Канал отправки',
      notifyChannelNone: 'Не отправлять',
      notifyTarget: 'URL webhook',
    },
    editor: {
      datasourceHint: 'Если выбран источник OA «только чтение», текст задачи — это вопрос; выполняется прямой NL2SQL-запрос без диалога с ассистентом.',
      thresholdHint: 'Без порога результат отправляется всегда; с порогом — только при выполнении условия (ошибки уведомляются всегда).',
      thresholdColumnHelp: 'Пусто — сравнение по числу строк; имя столбца — значение в первой строке.',
      notifyChannelHelp: 'Результаты уходят в группового бота; туда же приходят оповещения об ошибках.',
      notifyTargetHelp: 'URL webhook группового бота (содержит токен, виден только вам).',
      notifyTargetPlaceholder: 'https://…',
    },
    datasourceSection: {
      title: 'Внешний источник',
      desc: 'С привязанной базой OA «только чтение» задача выполняет запрос по расписанию (без диалога) и отправляет результат только при выполнении порога.',
    },
    errors: {
      thresholdValue: 'Укажите пороговое значение',
      notifyTarget: 'Укажите URL webhook',
    },
    push: { sent: 'Отправлено', skipped: 'Ниже порога', failed: 'Ошибка отправки' },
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

/** src[i] 是 '{'：返回配对 '}' 的下标。 */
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

/** 在对象区间 [open, close] 内按深度找 key 的对象。depth 为 key 所在层的相对深度（顶层键=1）。 */
function findChildObject(src, open, close, key, depth = 1) {
  let d = 0
  let i = open
  while (i < close) {
    const ch = src[i]
    const next = src[i + 1]
    if (ch === '/' && next === '/') {
      const nl = src.indexOf('\n', i)
      i = nl < 0 ? close : nl + 1
      continue
    }
    if (ch === '/' && next === '*') {
      const end = src.indexOf('*/', i + 2)
      i = end < 0 ? close : end + 2
      continue
    }
    if (ch === "'" || ch === '"' || ch === '`') { i = skipString(src, i); continue }
    if (ch === '{') { d++; i++; continue }
    if (ch === '}') { d--; i++; continue }
    if (d === depth && src.startsWith(key, i) && !/[A-Za-z0-9_$]/.test(src[i - 1] ?? '')) {
      let j = i + key.length
      while (j < close && /\s/.test(src[j])) j++
      if (src[j] === ':') {
        j++
        while (j < close && /\s/.test(src[j])) j++
        if (src[j] === '{') {
          const end = findMatchingBrace(src, j)
          if (end > j) return { open: j, close: end }
        }
      }
    }
    i++
  }
  return null
}

/** 在对象闭合 } 前插入内容，自动补逗号并按闭合括号缩进对齐。 */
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
    .map(([k, v]) => `${indent}${k}: '${esc(v)}',`)
    .join('\n')
}

const dir = path.join(process.cwd(), 'src', 'i18n', 'locales')
for (const [code, spec] of Object.entries(locales)) {
  const file = path.join(dir, `${code}.ts`)
  let src = fs.readFileSync(file, 'utf8')
  if (src.includes(`datasourceHint:`)) {
    console.log(`${code}: already present, skipped`)
    continue
  }
  // 顶层 automation 块
  const auto = (() => {
    const start = src.indexOf('\n  automation: {')
    if (start < 0) return null
    const open = src.indexOf('{', start)
    const close = findMatchingBrace(src, open)
    return close > open ? { open, close } : null
  })()
  if (!auto) {
    console.error(`${code}: automation block not found, skipped`)
    continue
  }
  const fields = findChildObject(src, auto.open, auto.close, 'fields')
  const editor = findChildObject(src, auto.open, auto.close, 'editor')
  const detail = findChildObject(src, auto.open, auto.close, 'detail')
  const sections = editor && findChildObject(src, editor.open, editor.close, 'sections')
  const errors = editor && findChildObject(src, editor.open, editor.close, 'errors')
  if (!fields || !editor || !detail || !sections || !errors) {
    console.error(`${code}: missing blocks fields/editor/detail/sections/errors, skipped`)
    continue
  }

  // 逐个插入：每次插入都改变下标，必须从后往前或重新定位。
  const insertions = []
  insertions.push([fields.close, kv(spec.fields, '      ')])
  insertions.push([detail.close, `      push: {\n${kv(spec.push, '        ')}\n      },`])
  insertions.push([errors.close, kv(spec.errors, '        ')])
  insertions.push([sections.close, `        datasource: {\n${kv(spec.datasourceSection, '          ')}\n        },`])
  insertions.push([editor.close, kv(spec.editor, '      ')])
  insertions.sort((a, b) => b[0] - a[0])
  for (const [at, text] of insertions) src = insertBeforeClose(src, at, text)

  fs.writeFileSync(file, src, 'utf8')
  console.log(`${code}: added automation datasource keys`)
}
