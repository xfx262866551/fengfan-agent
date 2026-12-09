// 国际化审计补齐拷贝包（localProjectCopy / uiPolishCopy / officeUiCopy / officeWorkspaceCopy）6 语言完整性与防中文泄漏测试。
import assert from 'node:assert/strict'
import { test } from 'node:test'

import { BRAND_LOCALES, type BrandLocale } from './brand.ts'
import {
  DOCUMENT_META_BY_LOCALE,
  fmtLocalProject,
  getLocalProjectCopy,
  normalizeBrandLocale,
  syncDocumentMetaForLocale,
} from './localProjectCopy.ts'
import { fmtOfficeUi, getOfficeUiCopy } from './officeUiCopy.ts'
import { fmtOfficeWorkspace, getOfficeWorkspaceCopy } from './officeWorkspaceCopy.ts'
import { fmtUiPolish, getUiPolishCopy } from './uiPolishCopy.ts'
import { fmtOfficeCatalog, getOfficeCatalogCopy } from './officeCatalogCopy.ts'
import { fmtWorkflowModel, getWorkflowModelCopy } from './workflowModelCopy.ts'
import { fmtAssistantSmall, getAssistantSmallCopy } from './assistantSmallCopy.ts'
import { fmtAssistantGuidance, getAssistantGuidanceCopy } from './assistantGuidanceCopy.ts'

const NON_HAN_LOCALES: readonly BrandLocale[] = ['en-US', 'ko-KR', 'ru-RU']
const HAN_RE = /[\u4e00-\u9fff]/
const PLACEHOLDER_RE = /\{(\w+)\}/g

function flattenStrings(value: unknown, prefix = ''): Map<string, string> {
  const out = new Map<string, string>()
  const walk = (node: unknown, path: string) => {
    if (typeof node === 'string') {
      out.set(path, node)
      return
    }
    if (Array.isArray(node)) {
      node.forEach((item, idx) => walk(item, `${path}[${idx}]`))
      return
    }
    if (node && typeof node === 'object') {
      for (const [k, v] of Object.entries(node as Record<string, unknown>)) {
        walk(v, path ? `${path}.${k}` : k)
      }
    }
  }
  walk(value, prefix)
  return out
}

function extractPlaceholders(text: string): string[] {
  const set = new Set<string>()
  for (const match of text.matchAll(PLACEHOLDER_RE)) {
    if (match[1]) set.add(match[1])
  }
  return [...set].sort()
}

const BUNDLE_GETTERS: Array<{ name: string; get: (locale: BrandLocale) => unknown }> = [
  { name: 'DOCUMENT_META_BY_LOCALE', get: (loc) => DOCUMENT_META_BY_LOCALE[loc] },
  { name: 'localProjectCopy', get: (loc) => getLocalProjectCopy(loc) },
  { name: 'uiPolishCopy', get: (loc) => getUiPolishCopy(loc) },
  { name: 'officeUiCopy', get: (loc) => getOfficeUiCopy(loc) },
  { name: 'officeWorkspaceCopy', get: (loc) => getOfficeWorkspaceCopy(loc) },
  { name: 'officeCatalogCopy', get: (loc) => getOfficeCatalogCopy(loc) },
  { name: 'workflowModelCopy', get: (loc) => getWorkflowModelCopy(loc) },
  { name: 'assistantSmallCopy', get: (loc) => getAssistantSmallCopy(loc) },
  { name: 'assistantGuidanceCopy', get: (loc) => getAssistantGuidanceCopy(loc) },
]

test('all 6 locales have identical leaf keys, non-empty strings, and matching placeholders', () => {
  for (const bundle of BUNDLE_GETTERS) {
    const baseMap = flattenStrings(bundle.get('zh-CN'))
    assert.ok(baseMap.size > 0, `${bundle.name} zh-CN should not be empty`)
    const baseKeys = [...baseMap.keys()].sort()

    for (const locale of BRAND_LOCALES) {
      const map = flattenStrings(bundle.get(locale))
      const keys = [...map.keys()].sort()
      assert.deepEqual(
        keys,
        baseKeys,
        `${bundle.name} (${locale}) key mismatch vs zh-CN`,
      )
      for (const [k, v] of map.entries()) {
        assert.ok(v.trim().length > 0, `${bundle.name} (${locale}) has empty string at ${k}`)
        const expectedVars = extractPlaceholders(baseMap.get(k) ?? '')
        const actualVars = extractPlaceholders(v)
        assert.deepEqual(
          actualVars,
          expectedVars,
          `${bundle.name} (${locale}) placeholder mismatch at ${k}: expected ${expectedVars.join(',')}, got ${actualVars.join(',')}`,
        )
      }
    }
  }
})

test('en-US, ko-KR, and ru-RU copy bundles contain zero leaked Han/CJK ideographs', () => {
  const leaks: string[] = []
  for (const bundle of BUNDLE_GETTERS) {
    for (const locale of NON_HAN_LOCALES) {
      const map = flattenStrings(bundle.get(locale))
      for (const [k, v] of map.entries()) {
        if (HAN_RE.test(v)) {
          leaks.push(`${bundle.name} [${locale}] ${k}: ${v}`)
        }
      }
    }
  }
  assert.deepEqual(leaks, [], `Leaked CJK characters in non-Han locales:\n${leaks.join('\n')}`)
})

test('normalizeBrandLocale maps aliases cleanly and falls back to en-US', () => {
  assert.equal(normalizeBrandLocale('zh-CN'), 'zh-CN')
  assert.equal(normalizeBrandLocale('zh-HK'), 'zh-TW')
  assert.equal(normalizeBrandLocale('zh-Hant'), 'zh-TW')
  assert.equal(normalizeBrandLocale('zh'), 'zh-CN')
  assert.equal(normalizeBrandLocale('ja'), 'ja-JP')
  assert.equal(normalizeBrandLocale('ko'), 'ko-KR')
  assert.equal(normalizeBrandLocale('ru'), 'ru-RU')
  assert.equal(normalizeBrandLocale('en'), 'en-US')
  assert.equal(normalizeBrandLocale('fr-FR'), 'en-US')
})

test('syncDocumentMetaForLocale updates html lang, title, and meta tags safely', () => {
  const metaMap = new Map<string, string>()
  const fakeDoc = {
    documentElement: { lang: 'zh-CN' },
    title: '风帆',
    querySelector(selector: string) {
      const m = /meta\[name="([^"]+)"\]/.exec(selector)
      if (!m) return null
      const name = m[1]!
      return {
        setAttribute(attr: string, val: string) {
          if (attr === 'content') metaMap.set(name, val)
        },
      }
    },
  }
  const origDoc = (globalThis as { document?: unknown }).document
  ;(globalThis as { document?: unknown }).document = fakeDoc
  try {
    syncDocumentMetaForLocale('en-US')
    assert.equal(fakeDoc.documentElement.lang, 'en-US')
    assert.equal(fakeDoc.title, DOCUMENT_META_BY_LOCALE['en-US'].title)
    assert.equal(metaMap.get('keywords'), DOCUMENT_META_BY_LOCALE['en-US'].keywords)
    assert.equal(metaMap.get('description'), DOCUMENT_META_BY_LOCALE['en-US'].description)

    syncDocumentMetaForLocale('ja-JP')
    assert.equal(fakeDoc.documentElement.lang, 'ja-JP')
    assert.equal(metaMap.get('description'), DOCUMENT_META_BY_LOCALE['ja-JP'].description)
  } finally {
    if (origDoc === undefined) {
      delete (globalThis as { document?: unknown }).document
    } else {
      ;(globalThis as { document?: unknown }).document = origDoc
    }
  }
})

test('copy formatters interpolate variables across all 6 modules', () => {
  assert.equal(fmtLocalProject('Hello {name} ({count})', { name: 'A', count: 3 }), 'Hello A (3)')
  assert.equal(fmtUiPolish('Dept {name}', { name: 'R&D' }), 'Dept R&D')
  assert.equal(fmtOfficeUi('Seat #{index}', { index: 5 }), 'Seat #5')
  assert.equal(fmtOfficeWorkspace('{floor}F Floor', { floor: 2 }), '2F Floor')
  assert.equal(fmtOfficeCatalog('Department {idx}', { idx: 3 }), 'Department 3')
  assert.equal(fmtWorkflowModel('Query: {question}', { question: 'test' }), 'Query: test')
  assert.equal(fmtAssistantSmall('Hello {name}', { name: 'World' }), 'Hello World')
})
