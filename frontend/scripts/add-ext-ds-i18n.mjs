// 一次性脚本：把 externalDataSources 文案写入 6 个语言包。
// 用法: node scripts/add-ext-ds-i18n.mjs
//
// 定位方式：从 `export default {` 起做括号深度扫描（跳过字符串与注释），
// 找到深度归零的那个 `}`，在它之前插入新键。
// 上一版用 lastIndexOf('}') 插错位置（落在嵌套对象后、缺逗号），已废弃。

import fs from 'node:fs'
import path from 'node:path'

const locales = {
  'zh-CN': {
    menu: '外部数据源',
    block: {
      title: '外部数据源',
      description: '接入客户 OA 系统的只读数据库，让业务数据可以直接被提问。',
      readOnlyNotice: '接入前会校验账号是否真的只读。可写账号无法启用 —— 这是防止误改客户生产数据的最后一道保证。',
      create: '接入数据源',
      name: '名称',
      namePlaceholder: '例如：OA 生产库',
      driver: '数据库类型',
      driverMysql: 'MySQL',
      driverPostgres: 'PostgreSQL',
      driverSqlServer: 'SQL Server',
      host: '主机',
      port: '端口',
      database: '数据库名',
      username: '账号',
      readerHint: '请使用只读账号',
      password: '密码',
      passwordKeep: '留空表示不修改',
      tlsMode: 'TLS 模式',
      tlsDisable: '不启用',
      target: '连接地址',
      status: '状态',
      enabled: '已启用',
      disabled: '未启用',
      testPassed: '只读校验通过',
      testFailed: '只读校验未通过',
      untested: '未测试',
      whitelist: '表白名单',
      scannedAt: '已探测 {0}',
      notScanned: '尚未探测',
      test: '测试连接',
      scan: '探测结构',
      enable: '启用',
      disable: '停用',
      deleteConfirm: '删除后该数据源及其白名单配置将不可用，确定删除？',
      empty: '还没有接入任何外部数据源',
      testResult: '连接与只读校验结果',
      testPassedDetail: '连接成功，已确认该账号没有写权限，可以启用。',
      testFailedDetail: '校验未通过：{0}',
      whitelistTitle: '{0} · 表白名单',
      whitelistNotice: '未被勾选的表完全不会出现在模型的上下文里；标记为敏感的列不会进 prompt，生成的 SQL 出现该列也会被拦下。',
      allow: '可问',
      tableName: '表名',
      tableComment: '注释',
      columnMeta: '列（业务名 / 敏感）',
      configureColumns: '配置列（{0}）',
      collapseColumns: '收起',
      businessNameHint: '业务名（如：审批状态）',
      sensitive: '敏感',
      actions: '操作',
      scanFirst: '请先点「探测结构」，读取到表结构后才能配置白名单。',
      scanDone: '已探测 {0} 张表、{1} 个字段',
      scanFailed: '探测失败',
      loadFailed: '加载数据源失败',
      saveFailed: '保存失败',
      deleteFailed: '删除失败',
      deleted: '已删除',
      toggleFailed: '切换状态失败',
      requiredFields: '名称、主机、账号为必填项'
    }
  },
  'zh-TW': {
    menu: '外部資料源',
    block: {
      title: '外部資料源',
      description: '接入客戶 OA 系統的唯讀資料庫，讓業務資料可以直接被提問。',
      readOnlyNotice: '接入前會驗證帳號是否真的唯讀。可寫帳號無法啟用 —— 這是防止誤改客戶生產資料的最後一道保證。',
      create: '接入資料源',
      name: '名稱',
      namePlaceholder: '例如：OA 生產庫',
      driver: '資料庫類型',
      driverMysql: 'MySQL',
      driverPostgres: 'PostgreSQL',
      driverSqlServer: 'SQL Server',
      host: '主機',
      port: '連接埠',
      database: '資料庫名稱',
      username: '帳號',
      readerHint: '請使用唯讀帳號',
      password: '密碼',
      passwordKeep: '留空表示不修改',
      tlsMode: 'TLS 模式',
      tlsDisable: '不啟用',
      target: '連線位址',
      status: '狀態',
      enabled: '已啟用',
      disabled: '未啟用',
      testPassed: '唯讀驗證通過',
      testFailed: '唯讀驗證未通過',
      untested: '未測試',
      whitelist: '表白名單',
      scannedAt: '已探測 {0}',
      notScanned: '尚未探測',
      test: '測試連線',
      scan: '探測結構',
      enable: '啟用',
      disable: '停用',
      deleteConfirm: '刪除後該資料源及其白名單設定將無法使用，確定刪除？',
      empty: '尚未接入任何外部資料源',
      testResult: '連線與唯讀驗證結果',
      testPassedDetail: '連線成功，已確認該帳號沒有寫入權限，可以啟用。',
      testFailedDetail: '驗證未通過：{0}',
      whitelistTitle: '{0} · 表白名單',
      whitelistNotice: '未被勾選的表完全不會出現在模型的上下文中；標記為敏感的欄位不會進入 prompt，產生的 SQL 出現該欄位也會被攔下。',
      allow: '可問',
      tableName: '表名',
      tableComment: '註解',
      columnMeta: '欄位（業務名 / 敏感）',
      configureColumns: '配置欄位（{0}）',
      collapseColumns: '收起',
      businessNameHint: '業務名（如：審批狀態）',
      sensitive: '敏感',
      actions: '操作',
      scanFirst: '請先點「探測結構」，讀取到表結構後才能設定白名單。',
      scanDone: '已探測 {0} 張表、{1} 個欄位',
      scanFailed: '探測失敗',
      loadFailed: '載入資料源失敗',
      saveFailed: '儲存失敗',
      deleteFailed: '刪除失敗',
      deleted: '已刪除',
      toggleFailed: '切換狀態失敗',
      requiredFields: '名稱、主機、帳號為必填項'
    }
  },
  'en-US': {
    menu: 'External data sources',
    block: {
      title: 'External data sources',
      description: 'Connect read-only customer OA databases so business data can be asked about directly.',
      readOnlyNotice: 'Every datasource is verified to be read-only before it can be enabled. A writable credential cannot be enabled — this is the last line of defence against modifying the customer’s production data.',
      create: 'Add datasource',
      name: 'Name',
      namePlaceholder: 'e.g. OA production',
      driver: 'Database type',
      driverMysql: 'MySQL',
      driverPostgres: 'PostgreSQL',
      driverSqlServer: 'SQL Server',
      host: 'Host',
      port: 'Port',
      database: 'Database',
      username: 'Username',
      readerHint: 'Use a read-only account',
      password: 'Password',
      passwordKeep: 'Leave blank to keep the current password',
      tlsMode: 'TLS mode',
      tlsDisable: 'Disabled',
      target: 'Endpoint',
      status: 'Status',
      enabled: 'Enabled',
      disabled: 'Disabled',
      testPassed: 'Read-only verified',
      testFailed: 'Read-only check failed',
      untested: 'Not tested',
      whitelist: 'Table allowlist',
      scannedAt: 'Scanned {0}',
      notScanned: 'Not scanned yet',
      test: 'Test connection',
      scan: 'Scan schema',
      enable: 'Enable',
      disable: 'Disable',
      deleteConfirm: 'Deleting this datasource also discards its allowlist configuration. Continue?',
      empty: 'No external datasource has been added yet',
      testResult: 'Connection and read-only check',
      testPassedDetail: 'Connected successfully; the credential has no write privilege, so it can be enabled.',
      testFailedDetail: 'Check failed: {0}',
      whitelistTitle: '{0} · Table allowlist',
      whitelistNotice: 'Tables that are not checked never appear in the model’s context. Columns marked sensitive are left out of the prompt, and generated SQL mentioning them is rejected.',
      allow: 'Allowed',
      tableName: 'Table',
      tableComment: 'Comment',
      columnMeta: 'Columns (business name / sensitive)',
      configureColumns: 'Configure columns ({0})',
      collapseColumns: 'Hide columns',
      businessNameHint: 'Business name (e.g. approval status)',
      sensitive: 'Sensitive',
      actions: 'Actions',
      scanFirst: 'Run “Scan schema” first — the allowlist is configured from the discovered structure.',
      scanDone: 'Discovered {0} tables and {1} columns',
      scanFailed: 'Scan failed',
      loadFailed: 'Failed to load datasources',
      saveFailed: 'Failed to save',
      deleteFailed: 'Failed to delete',
      deleted: 'Deleted',
      toggleFailed: 'Failed to change status',
      requiredFields: 'Name, host and username are required'
    }
  },
  'ja-JP': {
    menu: '外部データソース',
    block: {
      title: '外部データソース',
      description: '顧客 OA の読み取り専用データベースを接続し、業務データへ直接問い合わせできるようにします。',
      readOnlyNotice: '接続前にアカウントが本当に読み取り専用か検証します。書き込み可能なアカウントは有効化できません。顧客の本番データを誤って変更しないための最後の砦です。',
      create: 'データソースを追加',
      name: '名前',
      namePlaceholder: '例：OA 本番DB',
      driver: 'データベース種別',
      driverMysql: 'MySQL',
      driverPostgres: 'PostgreSQL',
      driverSqlServer: 'SQL Server',
      host: 'ホスト',
      port: 'ポート',
      database: 'データベース名',
      username: 'ユーザー',
      readerHint: '読み取り専用アカウントを使用してください',
      password: 'パスワード',
      passwordKeep: '空欄の場合は変更しません',
      tlsMode: 'TLS モード',
      tlsDisable: '無効',
      target: '接続先',
      status: '状態',
      enabled: '有効',
      disabled: '無効',
      testPassed: '読み取り専用を確認済み',
      testFailed: '読み取り専用の確認に失敗',
      untested: '未テスト',
      whitelist: 'テーブル許可リスト',
      scannedAt: '{0} にスキャン済み',
      notScanned: '未スキャン',
      test: '接続テスト',
      scan: 'スキーマをスキャン',
      enable: '有効化',
      disable: '無効化',
      deleteConfirm: '削除すると許可リストの設定も失われます。続行しますか？',
      empty: '外部データソースはまだありません',
      testResult: '接続と読み取り専用の確認結果',
      testPassedDetail: '接続に成功し、書き込み権限がないことを確認しました。有効化できます。',
      testFailedDetail: '確認に失敗しました：{0}',
      whitelistTitle: '{0} · テーブル許可リスト',
      whitelistNotice: 'チェックしていないテーブルはモデルのコンテキストに一切現れません。機密指定した列はプロンプトに含めず、生成 SQL に現れた場合も拒否します。',
      allow: '許可',
      tableName: 'テーブル',
      tableComment: 'コメント',
      columnMeta: '列（業務名 / 機密）',
      configureColumns: '列を設定（{0}）',
      collapseColumns: '折りたたむ',
      businessNameHint: '業務名（例：承認状態）',
      sensitive: '機密',
      actions: '操作',
      scanFirst: '先に「スキーマをスキャン」を実行してください。',
      scanDone: '{0} テーブル、{1} 列を検出しました',
      scanFailed: 'スキャンに失敗しました',
      loadFailed: 'データソースの読み込みに失敗しました',
      saveFailed: '保存に失敗しました',
      deleteFailed: '削除に失敗しました',
      deleted: '削除しました',
      toggleFailed: '状態の変更に失敗しました',
      requiredFields: '名前・ホスト・ユーザーは必須です'
    }
  },
  'ko-KR': {
    menu: '외부 데이터 소스',
    block: {
      title: '외부 데이터 소스',
      description: '고객 OA의 읽기 전용 데이터베이스를 연결해 업무 데이터를 직접 질의할 수 있게 합니다.',
      readOnlyNotice: '연결 전에 계정이 실제로 읽기 전용인지 검증합니다. 쓰기 가능한 계정은 활성화할 수 없습니다. 고객 운영 데이터를 실수로 변경하지 않기 위한 마지막 방어선입니다.',
      create: '데이터 소스 추가',
      name: '이름',
      namePlaceholder: '예: OA 운영 DB',
      driver: '데이터베이스 종류',
      driverMysql: 'MySQL',
      driverPostgres: 'PostgreSQL',
      driverSqlServer: 'SQL Server',
      host: '호스트',
      port: '포트',
      database: '데이터베이스',
      username: '계정',
      readerHint: '읽기 전용 계정을 사용하세요',
      password: '비밀번호',
      passwordKeep: '비워 두면 변경하지 않습니다',
      tlsMode: 'TLS 모드',
      tlsDisable: '사용 안 함',
      target: '연결 주소',
      status: '상태',
      enabled: '활성',
      disabled: '비활성',
      testPassed: '읽기 전용 확인됨',
      testFailed: '읽기 전용 확인 실패',
      untested: '미테스트',
      whitelist: '테이블 허용 목록',
      scannedAt: '{0} 스캔됨',
      notScanned: '아직 스캔하지 않음',
      test: '연결 테스트',
      scan: '스키마 스캔',
      enable: '활성화',
      disable: '비활성화',
      deleteConfirm: '삭제하면 허용 목록 설정도 사라집니다. 계속할까요?',
      empty: '아직 연결된 외부 데이터 소스가 없습니다',
      testResult: '연결 및 읽기 전용 확인 결과',
      testPassedDetail: '연결에 성공했고 쓰기 권한이 없음을 확인했습니다. 활성화할 수 있습니다.',
      testFailedDetail: '확인 실패: {0}',
      whitelistTitle: '{0} · 테이블 허용 목록',
      whitelistNotice: '체크하지 않은 테이블은 모델 컨텍스트에 전혀 나타나지 않습니다. 민감으로 표시한 열은 프롬프트에 포함되지 않으며 생성된 SQL에 나타나도 거부됩니다.',
      allow: '허용',
      tableName: '테이블',
      tableComment: '설명',
      columnMeta: '열(업무명 / 민감)',
      configureColumns: '열 설정({0})',
      collapseColumns: '접기',
      businessNameHint: '업무명(예: 결재 상태)',
      sensitive: '민감',
      actions: '작업',
      scanFirst: '먼저 "스키마 스캔"을 실행하세요.',
      scanDone: '테이블 {0}개, 열 {1}개를 찾았습니다',
      scanFailed: '스캔 실패',
      loadFailed: '데이터 소스를 불러오지 못했습니다',
      saveFailed: '저장 실패',
      deleteFailed: '삭제 실패',
      deleted: '삭제되었습니다',
      toggleFailed: '상태 변경 실패',
      requiredFields: '이름, 호스트, 계정은 필수입니다'
    }
  },
  'ru-RU': {
    menu: 'Внешние источники',
    block: {
      title: 'Внешние источники данных',
      description: 'Подключение баз данных OA заказчика только для чтения, чтобы можно было задавать вопросы по бизнес-данным.',
      readOnlyNotice: 'Перед подключением проверяется, что учётная запись действительно доступна только для чтения. Запись с правами изменения включить нельзя — это последняя защита от изменения рабочих данных заказчика.',
      create: 'Добавить источник',
      name: 'Название',
      namePlaceholder: 'например, OA production',
      driver: 'Тип базы',
      driverMysql: 'MySQL',
      driverPostgres: 'PostgreSQL',
      driverSqlServer: 'SQL Server',
      host: 'Хост',
      port: 'Порт',
      database: 'База данных',
      username: 'Пользователь',
      readerHint: 'Используйте учётную запись только для чтения',
      password: 'Пароль',
      passwordKeep: 'Оставьте пустым, чтобы не менять',
      tlsMode: 'Режим TLS',
      tlsDisable: 'Отключён',
      target: 'Адрес',
      status: 'Состояние',
      enabled: 'Включён',
      disabled: 'Выключен',
      testPassed: 'Только чтение подтверждено',
      testFailed: 'Проверка только чтения не пройдена',
      untested: 'Не проверялся',
      whitelist: 'Список таблиц',
      scannedAt: 'Сканировано {0}',
      notScanned: 'Ещё не сканировалось',
      test: 'Проверить подключение',
      scan: 'Сканировать схему',
      enable: 'Включить',
      disable: 'Выключить',
      deleteConfirm: 'При удалении будут потеряны настройки списка таблиц. Продолжить?',
      empty: 'Внешние источники ещё не подключены',
      testResult: 'Подключение и проверка только чтения',
      testPassedDetail: 'Подключение успешно, прав на запись нет — источник можно включить.',
      testFailedDetail: 'Проверка не пройдена: {0}',
      whitelistTitle: '{0} · Список таблиц',
      whitelistNotice: 'Таблицы без отметки вообще не попадают в контекст модели. Столбцы, помеченные как конфиденциальные, исключаются из запроса, а SQL с ними отклоняется.',
      allow: 'Разрешено',
      tableName: 'Таблица',
      tableComment: 'Комментарий',
      columnMeta: 'Столбцы (бизнес-имя / конфиденциальность)',
      configureColumns: 'Настроить столбцы ({0})',
      collapseColumns: 'Свернуть',
      businessNameHint: 'Бизнес-имя (например, статус согласования)',
      sensitive: 'Конфиденциально',
      actions: 'Действия',
      scanFirst: 'Сначала выполните «Сканировать схему».',
      scanDone: 'Найдено таблиц: {0}, столбцов: {1}',
      scanFailed: 'Сканирование не удалось',
      loadFailed: 'Не удалось загрузить источники',
      saveFailed: 'Не удалось сохранить',
      deleteFailed: 'Не удалось удалить',
      deleted: 'Удалено',
      toggleFailed: 'Не удалось изменить состояние',
      requiredFields: 'Название, хост и пользователь обязательны'
    }
  }
}

/** 跳过一个字符串/模板串，返回闭合引号之后的下标。 */
function skipString(src, i) {
  const quote = src[i]
  i++
  while (i < src.length) {
    if (src[i] === '\\') {
      i += 2
      continue
    }
    if (src[i] === quote) return i + 1
    i++
  }
  return i
}

/** 从 src[i] 是 '{' 开始，返回与之配对的 '}' 下标（跳过字符串与注释）。 */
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
    if (ch === "'" || ch === '"' || ch === '`') {
      i = skipString(src, i)
      continue
    }
    if (ch === '{') {
      depth++
    } else if (ch === '}') {
      depth--
      if (depth === 0) return i
    }
    i++
  }
  return -1
}

/** 从 export default { 起做括号深度扫描，返回顶层 } 的下标。 */
function findTopLevelClose(src) {
  const start = src.indexOf('export default')
  if (start < 0) return -1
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
    if (ch === "'" || ch === '"' || ch === '`') {
      i = skipString(src, i)
      continue
    }
    if (ch === '{') {
      depth++
    } else if (ch === '}') {
      if (depth > 0) {
        depth--
        if (depth === 0) return i
      }
    }
    i++
  }
  return -1
}

/**
 * 定位顶层（depth===1）的 `key: { ... }`，返回 { open, close }。
 *
 * 为什么不用正则：`menu`、`operations` 这类键名会重复出现在嵌套对象里
 * （ko-KR 的表格列定义里就有 `operations: '작업'`，且无尾逗号），
 * 正则首次匹配很容易命中嵌套位置，插进去直接语法错误。
 * 这里按括号深度只认 export default 的第一层键。
 */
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
    if (ch === "'" || ch === '"' || ch === '`') {
      i = skipString(src, i)
      continue
    }
    if (ch === '{') {
      depth++
      i++
      continue
    }
    if (ch === '}') {
      depth--
      i++
      continue
    }
    if (
      depth === 1 &&
      src.startsWith(key, i) &&
      !/[A-Za-z0-9_$]/.test(src[i - 1] ?? '')
    ) {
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

/** 在对象字面量的 `}` 前插入一行属性，自动补逗号并按闭合括号缩进对齐。 */
function insertPropertyBeforeClose(src, closeIndex, line) {
  const head = src.slice(0, closeIndex)
  const trimmed = head.replace(/\s+$/, '')
  // 前一个属性末尾可能没有逗号（常见于它刚闭合了一个嵌套对象/对象里最后一项）。
  const needsComma = !trimmed.endsWith('{') && !trimmed.endsWith(',')
  const closeLineStart = head.lastIndexOf('\n') + 1
  const closeIndent = head.slice(closeLineStart).replace(/[^\s].*$/, '')
  return (
    head +
    (needsComma ? ',' : '') +
    `\n${closeIndent}  ${line}\n${closeIndent}` +
    src.slice(closeIndex)
  )
}

const dir = path.join(process.cwd(), 'src', 'i18n', 'locales')
const esc = (v) => String(v).replace(/\\/g, '\\\\').replace(/'/g, "\\'")

for (const [code, spec] of Object.entries(locales)) {
  const file = path.join(dir, `${code}.ts`)
  let src = fs.readFileSync(file, 'utf8')
  if (src.includes('externalDataSources: {')) {
    console.log(`${code}: already present, skipped`)
    continue
  }

  // menu.externalDataSources：必须插在顶层 menu 对象里，
  // 不能靠键名正则（会命中嵌套对象里的同名列）。
  if (!src.includes(`externalDataSources: '`)) {
    const menu = findTopLevelKeyObject(src, 'menu')
    if (menu) {
      src = insertPropertyBeforeClose(
        src,
        menu.close,
        `externalDataSources: '${esc(spec.menu)}',`
      )
    } else {
      console.warn(`${code}: top-level menu object not found (menu key skipped)`)
    }
  }

  // 顶层文案块（menu 插入后重新定位，索引已变化）
  const close = findTopLevelClose(src)
  if (close < 0) {
    console.error(`${code}: cannot locate export default braces, skipped`)
    continue
  }
  const body = Object.entries(spec.block)
    .map(([k, v]) => `    ${k}: '${esc(v)}',`)
    .join('\n')
  src = insertPropertyBeforeClose(src, close, `externalDataSources: {\n${body}\n  },`)
  fs.writeFileSync(file, src, 'utf8')
  console.log(`${code}: added menu + block`)
}
