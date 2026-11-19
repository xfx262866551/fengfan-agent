// 任务89/A48 补遗②：品牌覆盖层测试。
//
// 断言目标（对应 spec §5）：
//   ① 上游 6 个语言包里所有含品牌词的路径都被覆盖层接管（新增漏网即失败）；
//   ② 覆盖后每个 key 都是非空字符串，且只含本语言的品牌名、无 {brand} 残留；
//   ③ 改名只改 BRAND_NAMES 一处，六个语言的品牌文案全部跟随；
//   ④ index.ts 确实把覆盖层接进 messages（防止只写文件不接线）。

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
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

test('each locale defines all override paths as strings without placeholders', () => {
  const failures: string[] = []
  for (const locale of BRAND_LOCALES) {
    const templates = BRAND_OVERRIDES[locale]
    for (const path of BRAND_OVERRIDE_PATHS) {
      const value = getAtPath(templates, path)
      if (typeof value !== 'string' || value.length === 0) {
        failures.push(`${locale}: missing ${path}`)
        continue
      }
      if (value.includes('{brand}')) failures.push(`${locale}: unexpanded ${path}`)
      if (value.includes('WeKnora')) failures.push(`${locale}: old product name in ${path}`)
    }
  }
  assert.deepEqual(failures, [], failures.join('\n'))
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
    for (const other of BRAND_LOCALES) {
      if (other === locale || BRAND_NAMES[other] === BRAND_NAMES[locale]) continue
      for (const path of BRAND_OVERRIDE_PATHS) {
        const value = String(getAtPath(merged[locale], path))
        assert.ok(
          !value.includes(BRAND_NAMES[other]),
          `${locale}: ${path} leaked ${other} brand ${BRAND_NAMES[other]}`,
        )
      }
    }
  }
})

test('renaming one brand entry updates every language path', () => {
  const renamed = buildBrandOverrides({ ...BRAND_NAMES, 'zh-CN': '测试品牌' })
  for (const path of BRAND_OVERRIDE_PATHS) {
    const value = String(getAtPath(renamed['zh-CN'], path))
    assert.ok(value.includes('测试品牌'), `zh-CN: ${path} did not follow the rename`)
    assert.ok(!value.includes('风帆'), `zh-CN: ${path} still contains the old name`)
  }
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
