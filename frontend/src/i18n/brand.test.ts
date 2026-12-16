// 任务89/A48 补遗②：品牌覆盖层测试。
// 任务95/A48 补遗③：扩展到「WeKnora」这个旧产品名。
//
// 断言目标（对应 spec §5 + 任务95 §3.3）：
//   ① 上游 6 个语言包里所有含品牌词的路径都被覆盖层接管（新增漏网即失败）；
//   ② 含 `WeKnora` 的路径要么在覆盖清单里（A 类，已改成 {brand}），要么在
//      白名单里（B/C/D 类，故意保留）。两边都不在 → 测试失败；
//   ③ 覆盖后的每个 key 都是非空字符串，且只含本语言的品牌名、无 {brand} 与
//      `WeKnora` 残留；
//   ④ 改名只改 BRAND_NAMES 一处，六个语言的品牌文案全部跟随；
//   ⑤ index.ts 确实把覆盖层接进 messages（防止只写文件不接线）。

import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { join, relative, sep } from 'node:path'
import { test } from 'node:test'

import enUS from './locales/en-US.ts'
import jaJP from './locales/ja-JP.ts'
import koKR from './locales/ko-KR.ts'
import ruRU from './locales/ru-RU.ts'
import zhCN from './locales/zh-CN.ts'
import zhTW from './locales/zh-TW.ts'
import {
  BRAND_LOCALES,
  BRAND_NAMES,
  BRAND_OVERRIDE_PATHS,
  BRAND_OVERRIDES,
  WEKNORA_ALLOWED_PATHS,
  applyBrandOverrides,
  buildBrandOverrides,
  type BrandLocale,
} from './brand.ts'

const BASE_BUNDLES: Record<BrandLocale, Record<string, unknown>> = {
  'zh-CN': zhCN as Record<string, unknown>,
  'zh-TW': zhTW as Record<string, unknown>,
  'en-US': enUS as Record<string, unknown>,
  'ja-JP': jaJP as Record<string, unknown>,
  'ko-KR': koKR as Record<string, unknown>,
  'ru-RU': ruRU as Record<string, unknown>,
}

function getAtPath(bundle: Record<string, unknown>, dottedPath: string): unknown {
  return dottedPath.split('.').reduce<unknown>((cursor, part) => {
    if (cursor == null || typeof cursor !== 'object') return undefined
    return (cursor as Record<string, unknown>)[part]
  }, bundle)
}

function collectBrandPaths(bundle: Record<string, unknown>, pattern: RegExp): string[] {
  const hits: string[] = []
  const walk = (value: unknown, prefix: string): void => {
    if (typeof value === 'string') {
      if (pattern.test(value)) hits.push(prefix)
      return
    }
    if (value == null || typeof value !== 'object') return
    for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
      walk(child, prefix ? `${prefix}.${key}` : key)
    }
  }
  walk(bundle, '')
  return hits
}

const allBrandNames = Object.values(BRAND_NAMES)
const brandPattern = new RegExp(allBrandNames.join('|'))
const overridePathSet = new Set<string>(BRAND_OVERRIDE_PATHS)

/**
 * 旧产品名，**区分大小写**。
 *
 * 大小写在这里是语义界线：`WeKnora` 是产品名（要改成 {brand}），
 * 而全小写的 `weknora` 是技术标识符——CLI 二进制名、profile 名、
 * 镜像名 `wechatopenai/weknora-*`、env 前缀 `WEKNORA_`、
 * 对象存储 key 前缀、webhook URL 里的路径段。后者一律保留。
 * 用 /i 会把这两类混为一谈（实施时踩过：白名单里 13 条因此变成死条目）。
 */
const LEGACY_NAME_PATTERN = /WeKnora/

test('every brand-bearing upstream string is covered by the overlay', () => {
  const uncovered: string[] = []
  for (const locale of BRAND_LOCALES) {
    for (const path of collectBrandPaths(BASE_BUNDLES[locale], brandPattern)) {
      if (!overridePathSet.has(path)) uncovered.push(`${locale}: ${path}`)
    }
  }
  assert.deepEqual(
    uncovered,
    [],
    `upstream locale gained brand text outside brand.ts:\n${uncovered.join('\n')}`,
  )
})

// 任务95 的核心断言：扫描上游语言包里所有含 WeKnora 的路径。
// 既不在覆盖清单（A 类，已改成 {brand}）、也不在白名单（B/C/D 类，故意保留）
// 的，一律失败。以后任何人新增一句带 WeKnora 的文案，测试立刻拦下。
test('every WeKnora-bearing upstream string is either overridden or allow-listed', () => {
  const stray: string[] = []
  for (const locale of BRAND_LOCALES) {
    for (const path of collectBrandPaths(BASE_BUNDLES[locale], LEGACY_NAME_PATTERN)) {
      if (overridePathSet.has(path)) continue
      if (WEKNORA_ALLOWED_PATHS.has(path)) continue
      stray.push(`${locale}: ${path}`)
    }
  }
  assert.deepEqual(
    stray,
    [],
    'upstream locale has WeKnora text that is neither overridden nor allow-listed ' +
      '(add the path to BRAND_OVERRIDE_PATHS if it is our product name, ' +
      'or to WEKNORA_ALLOWED_PATHS if it is an upstream service / attribution / identifier):\n' +
      stray.join('\n'),
  )
})

// 反向：白名单里的路径必须真的存在且真的含 WeKnora。否则白名单会变成
// 「永不生效的死名单」——上游删了文案，我们还以为在守着它。
test('every allow-listed path still exists upstream and still contains WeKnora', () => {
  const stale: string[] = []
  for (const path of WEKNORA_ALLOWED_PATHS) {
    const hits = BRAND_LOCALES.filter((locale) => {
      const value = getAtPath(BASE_BUNDLES[locale], path)
      return typeof value === 'string' && LEGACY_NAME_PATTERN.test(value)
    })
    if (hits.length === 0) stale.push(path)
  }
  assert.deepEqual(
    stale,
    [],
    'allow-list entries no longer present upstream (remove them so the guard stays meaningful):\n' +
      stale.join('\n'),
  )
})

test('override paths and allow-list never overlap', () => {
  const overlap = BRAND_OVERRIDE_PATHS.filter((path) => WEKNORA_ALLOWED_PATHS.has(path))
  assert.deepEqual(
    overlap,
    [],
    `a path cannot be both overridden and allow-listed:\n${overlap.join('\n')}`,
  )
})

// 覆盖层产出的值必须是「展开好的」：非空、无 {brand} 残留、无旧产品名。
// 任务95 起允许按语言缺省（上游某些语言本就没有这句话），所以只检查
// **实际存在**的条目，不要求每个语言都覆盖全部路径。
test('every override value is a real string with no placeholders left', () => {
  const failures: string[] = []
  for (const locale of BRAND_LOCALES) {
    const overrides = BRAND_OVERRIDES[locale]
    for (const path of BRAND_OVERRIDE_PATHS) {
      const value = getAtPath(overrides, path)
      if (value === undefined) continue
      if (typeof value !== 'string' || value.length === 0) {
        failures.push(`${locale}: ${path} is not a non-empty string`)
        continue
      }
      if (value.includes('{brand}')) failures.push(`${locale}: unexpanded ${path}`)
      if (LEGACY_NAME_PATTERN.test(value)) failures.push(`${locale}: old product name in ${path}`)
    }
  }
  assert.deepEqual(failures, [], failures.join('\n'))
})

// 覆盖清单里的每条路径至少要被一个语言覆盖。一条都不覆盖说明清单里混进了
// 拼错的 key——那会让「已覆盖」的假象一直存在。
test('every override path is covered by at least one locale', () => {
  const dropped = BRAND_OVERRIDE_PATHS.filter((path) =>
    !BRAND_LOCALES.some((locale) => getAtPath(BRAND_OVERRIDES[locale], path) !== undefined),
  )
  assert.deepEqual(dropped, [], `override paths no locale defines:\n${dropped.join('\n')}`)
})

test('all locales follow the brand name after the overlay is applied', () => {
  const merged = applyBrandOverrides(BASE_BUNDLES)
  for (const locale of BRAND_LOCALES) {
    assert.equal(getAtPath(merged[locale], 'app.title'), BRAND_NAMES[locale], locale)
    assert.equal(getAtPath(merged[locale], 'auth.productName'), BRAND_NAMES[locale], locale)
    assert.ok(
      String(getAtPath(merged[locale], 'assistant.title')).includes(BRAND_NAMES[locale]),
      `${locale}: assistant.title must contain the brand`,
    )
    // 其他语言的品牌名不得出现在本语言文案里（避免语言串台）。
    // 只查覆盖层实际产出的条目（部分语言可能缺省）。
    for (const other of BRAND_LOCALES) {
      if (other === locale || BRAND_NAMES[other] === BRAND_NAMES[locale]) continue
      for (const path of BRAND_OVERRIDE_PATHS) {
        const raw = getAtPath(BRAND_OVERRIDES[locale], path)
        if (raw === undefined) continue
        assert.ok(
          !String(raw).includes(BRAND_NAMES[other]),
          `${locale}: ${path} leaked ${other} brand ${BRAND_NAMES[other]}`,
        )
      }
    }
  }
})

test('renaming one brand entry updates every language path that is overridden', () => {
  const renamed = buildBrandOverrides({ ...BRAND_NAMES, 'zh-CN': '测试品牌' })
  let checked = 0
  for (const path of BRAND_OVERRIDE_PATHS) {
    const value = getAtPath(renamed['zh-CN'], path)
    if (value === undefined) continue
    checked += 1
    assert.ok(String(value).includes('测试品牌'), `zh-CN: ${path} did not follow the rename`)
    assert.ok(!String(value).includes('风帆'), `zh-CN: ${path} still contains the old name`)
  }
  assert.ok(checked > 0, 'no zh-CN override was checked — BRAND_TEMPLATES is empty?')
  // 其他语言不受影响。
  assert.equal(getAtPath(renamed['en-US'], 'app.title'), 'Fengfan')
})

test('overlay does not mutate the upstream locale modules', () => {
  const before = getAtPath(BASE_BUNDLES['zh-CN'], 'app.title')
  applyBrandOverrides(BASE_BUNDLES)
  assert.equal(getAtPath(BASE_BUNDLES['zh-CN'], 'app.title'), before)
})

test('index.ts wires applyBrandOverrides into the i18n messages', () => {
  const source = readFileSync(new URL('./index.ts', import.meta.url), 'utf8')
  assert.match(source, /import \{ applyBrandOverrides \} from '\.\/brand\.ts'/)
  assert.match(source, /const messages = applyBrandOverrides\(/)
})

// ---- Track B：自定义源码（非上游语言包）的 A 类回流守卫 ----
//
// 上游语言包由上面几条断言守着；这里扫的是我们自己写的文案文件、组件、
// 样例数据与两个 HTML 入口。注释不算用户可见，先剥掉；剩下的代码里，
// 下面这些 B/C/D 类形态会被放行，其余任何独立的 `WeKnora` 一律失败。
const FRONTEND_ROOT = fileURLToPath(new URL('../../', import.meta.url))
const SRC_ROOT = join(FRONTEND_ROOT, 'src')

const SOURCE_EXTENSIONS = /\.(ts|vue|js|mjs)$/
// 测试文件里的 WeKnora 是被测数据（协议值、历史 key），不会进产物。
const SKIPPED_SOURCE = /(\.test\.(ts|mjs|js)$)|(^i18n\/locales\/)|(^test-utils\/)|(^i18n\/brand\.ts$)/

const ALLOWED_LEGACY_FORMS: RegExp[] = [
  /WeKnora ?Cloud/g, // B：腾讯托管服务名
  /Tencent\/WeKnora/g, // C：开源致谢 / 上游仓库地址
  /X-WeKnora-[\w-]+/g, // D：HTTP 头
  /WeKnora_/g, // D：localStorage key 前缀
  /WeKnora:\/\//gi, // D：内部链接协议
  /[\w$]WeKnora|WeKnora[\w$]/g, // D：TS 标识符 / 组件名 / i18n key 的一部分
  /=== ?['"]WeKnora['"]/g, // D：与后端 operationApprovalService 配对的协议值
  /\[WeKnora\]/g, // D：开发者控制台日志前缀
]

// 逐条登记的例外：必须写清理由，且内容必须仍在源码里（防止死条目）。
const SOURCE_EXCEPTIONS: { file: string; snippet: string; reason: string }[] = [
  {
    file: 'views/settings/SystemInfo.vue',
    snippet: '- WeKnora version:',
    reason: 'C：预填到 Tencent/WeKnora 上游 issue 模板的环境信息，面向上游维护者',
  },
]

function stripComments(source: string): string {
  return source
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^\s*\/\/.*$/gm, '')
}

function listSourceFiles(dir: string): string[] {
  const out: string[] = []
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name)
    if (entry.isDirectory()) out.push(...listSourceFiles(full))
    else if (SOURCE_EXTENSIONS.test(entry.name)) out.push(full)
  }
  return out
}

function strayLegacyNames(label: string, source: string): string[] {
  let code = stripComments(source)
  for (const exception of SOURCE_EXCEPTIONS) {
    if (exception.file === label) code = code.split(exception.snippet).join('')
  }
  for (const allowed of ALLOWED_LEGACY_FORMS) code = code.replace(allowed, '')
  const hits: string[] = []
  code.split('\n').forEach((line, index) => {
    if (LEGACY_NAME_PATTERN.test(line)) hits.push(`${label}: ${line.trim().slice(0, 160)} (stripped line ${index + 1})`)
  })
  return hits
}

test('custom frontend sources and HTML entries carry no A-class WeKnora text', () => {
  const stray: string[] = []
  for (const file of listSourceFiles(SRC_ROOT)) {
    const label = relative(SRC_ROOT, file).split(sep).join('/')
    if (SKIPPED_SOURCE.test(label)) continue
    stray.push(...strayLegacyNames(label, readFileSync(file, 'utf8')))
  }
  for (const html of ['index.html', 'embed.html']) {
    stray.push(...strayLegacyNames(html, readFileSync(join(FRONTEND_ROOT, html), 'utf8')))
  }
  assert.deepEqual(
    stray,
    [],
    'user-visible WeKnora found in custom frontend source; use BRAND_NAMES / t(\'app.title\') ' +
      'or, for upstream service / attribution / identifier, extend ALLOWED_LEGACY_FORMS:\n' +
      stray.join('\n'),
  )
})

test('every source exception still matches its file', () => {
  const stale = SOURCE_EXCEPTIONS.filter(
    ({ file, snippet }) => !readFileSync(join(SRC_ROOT, file), 'utf8').includes(snippet),
  ).map(({ file, snippet }) => `${file}: ${snippet}`)
  assert.deepEqual(stale, [], `stale source exceptions:\n${stale.join('\n')}`)
})

// 守卫自检：确认扫描器真的能拦下 A 类、也真的放行 B/C/D 类（防止正则写成永真/永假）。
test('legacy-name scanner flags product self-reference and keeps B/C/D forms', () => {
  assert.equal(strayLegacyNames('probe.ts', "const title = 'WeKnora Embed'").length, 1)
  assert.equal(strayLegacyNames('probe.vue', '<title>WeKnora</title>').length, 1)
  assert.equal(strayLegacyNames('probe.ts', '`# WeKnora 知识框架`').length, 1)
  const kept = [
    "label: 'WeKnora Cloud'",
    "getWeKnoraCloudStatus()",
    "href='https://github.com/Tencent/WeKnora'",
    "headers: { 'X-WeKnora-Desktop-Token': token }",
    "localStorage.getItem('WeKnora_settings')",
    "parse('weknora://kb/1')",
    "type WeKnoraDesktopWindow = Window",
    "props.serviceName === 'WeKnora'",
    "console.error('[WeKnora] boom')",
    '// the WeKnora page beside the assistant',
    '<!-- WeKnora 助手 -->',
  ].join('\n')
  assert.deepEqual(strayLegacyNames('probe.ts', kept), [])
})
