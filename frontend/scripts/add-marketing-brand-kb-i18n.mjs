// 一次性脚本：给 6 个语言包的 marketing 块补「品牌知识库」文案。
// 用法: node scripts/add-marketing-brand-kb-i18n.mjs
import fs from 'node:fs'
import path from 'node:path'

const locales = {
  'zh-CN': {
    brandKb: '品牌知识库（自动检索）',
    brandKbPlaceholder: '选择部门知识库，自动注入品牌规范',
    brandKbNone: '不指定（只用下方手动文本）',
    brandKbHint: '选择后由服务端按关键词检索品牌规范（最多 5 段、约 4000 字），与手动文本合并。',
  },
  'zh-TW': {
    brandKb: '品牌知識庫（自動檢索）',
    brandKbPlaceholder: '選擇部門知識庫，自動注入品牌規範',
    brandKbNone: '不指定（只用下方手動文字）',
    brandKbHint: '選擇後由伺服器按關鍵詞檢索品牌規範（最多 5 段、約 4000 字），與手動文字合併。',
  },
  'en-US': {
    brandKb: 'Brand knowledge base (auto-retrieval)',
    brandKbPlaceholder: 'Pick a department KB to inject brand guidelines',
    brandKbNone: 'None (use the text below only)',
    brandKbHint: 'The server runs a keyword search on the selected KB (up to 5 chunks, ~4000 chars) and merges it with the text below.',
  },
  'ja-JP': {
    brandKb: 'ブランド知識ベース（自動検索）',
    brandKbPlaceholder: '部門の知識ベースを選ぶとブランドガイドラインを注入します',
    brandKbNone: '指定しない（下のテキストのみ使用）',
    brandKbHint: '選択した知識ベースをキーワード検索し（最大 5 件・約 4000 文字）、下のテキストと結合します。',
  },
  'ko-KR': {
    brandKb: '브랜드 지식 베이스(자동 검색)',
    brandKbPlaceholder: '부서 지식 베이스를 선택하면 브랜드 가이드라인이 주입됩니다',
    brandKbNone: '지정 안 함(아래 텍스트만 사용)',
    brandKbHint: '선택한 지식 베이스를 키워드로 검색해(최대 5개, 약 4000자) 아래 텍스트와 합칩니다.',
  },
  'ru-RU': {
    brandKb: 'База знаний бренда (автопоиск)',
    brandKbPlaceholder: 'Выберите базу знаний отдела — правила бренда добавятся автоматически',
    brandKbNone: 'Не указывать (только текст ниже)',
    brandKbHint: 'Сервер ищет по ключевым словам в выбранной базе (до 5 фрагментов, ~4000 символов) и объединяет с текстом ниже.',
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
          // find matching close at the same nesting level
          let d = 0
          for (let k = j; k < src.length; k++) {
            const c = src[k]
            if (c === "'" || c === '"' || c === '`') { k = skipString(src, k) - 1; continue }
            if (c === '/' && src[k + 1] === '/') { const nl = src.indexOf('\n', k); k = (nl < 0 ? src.length : nl) - 1; continue }
            if (c === '/' && src[k + 1] === '*') { const end = src.indexOf('*/', k + 2); k = (end < 0 ? src.length : end + 1); continue }
            if (c === '{') d++
            else if (c === '}') { d--; if (d === 0) return { close: k } }
          }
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

const dir = path.join(process.cwd(), 'src', 'i18n', 'locales')
for (const [code, spec] of Object.entries(locales)) {
  const file = path.join(dir, `${code}.ts`)
  let src = fs.readFileSync(file, 'utf8')
  if (src.includes('brandKb:')) {
    console.log(`${code}: already present, skipped`)
    continue
  }
  const block = findTopLevelKeyObject(src, 'marketing')
  if (!block) {
    console.error(`${code}: marketing block not found`)
    continue
  }
  const lines = Object.entries(spec).map(([k, v]) => `    ${k}: '${esc(v)}',`).join('\n')
  src = insertBeforeClose(src, block.close, lines)
  fs.writeFileSync(file, src, 'utf8')
  console.log(`${code}: added brandKb keys`)
}
