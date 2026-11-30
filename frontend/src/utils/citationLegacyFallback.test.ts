import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { parseSourceLocators, selectQuoteForSentence, sourceQuoteText } from './sourceLocator'
import { resolvePdfSource } from './pdfSourceLocate'

/**
 * 任务178/A89④：历史分块没有 `SourceLocators` 时的降级路径。
 *
 * 老对话/Agent 工具结果里的分块可能完全没有位置元数据。此时不能「什么都不高亮」，
 * 而要退回到**文本匹配**（`quotes`）把引用定位到原文件里的那一页。这里把这条
 * 降级链的每一环都钉住，避免以后某次重构把它变成静默失败。
 */

test('legacy chunk without locators still builds a text quote to match', () => {
  // 老分块：只有正文，没有 source_locators。
  const legacyChunk = '年假为 15 天，需提前三个工作日提交申请。'
  assert.deepEqual(parseSourceLocators(undefined), [], 'no locators must parse to an empty list')

  const anchor = '员工每年享有年假 15 天。'
  // selectQuoteForSentence 用引用正文（scope）兜底，选出可在原文里检索的文本。
  const quotes = selectQuoteForSentence(legacyChunk, anchor)
  assert.ok(quotes.length > 0, 'a legacy chunk must still yield a quote to search for')
  assert.ok(
    quotes.some((quote) => legacyChunk.includes(quote) || sourceQuoteText(legacyChunk).includes(quote)),
    'the quote must come from the cited chunk text',
  )
})

test('legacy chunk locates its page by quote text alone', async () => {
  const pages = [
    '第一页：公司简介与组织架构说明。',
    '第二页：年假为 15 天，需提前三个工作日提交申请。',
    '第三页：报销流程与审批权限说明。',
  ]
  const legacyChunk = '年假为 15 天，需提前三个工作日提交申请。'
  const result = await resolvePdfSource(
    {
      locators: [],
      quotes: selectQuoteForSentence(legacyChunk, '年假有几天？'),
      scope: sourceQuoteText(legacyChunk),
      token: 1,
    },
    pages.length,
    async (page) => pages[page - 1]!,
  )
  assert.ok(result.targets.length > 0, 'quote-only fallback must locate the passage')
  assert.equal(result.targets[0]!.page, 2, 'the fallback must land on the page that actually contains the text')
})

test('legacy chunk whose text is absent does not fabricate a highlight', async () => {
  const pages = ['第一页：组织结构。', '第二页：报销流程。']
  const result = await resolvePdfSource(
    {
      locators: [],
      quotes: selectQuoteForSentence('这段文字已经不在原文里了', '引用旧内容'),
      scope: '',
      token: 2,
    },
    pages.length,
    async (page) => pages[page - 1]!,
  )
  assert.equal(result.targets.length, 0, 'a stale legacy chunk must report no target, not a wrong page')
})

test('document preview keeps the dynamic watermark overlay in the source-view path', () => {
  // 任务158 水印必须仍然生效：A89 是「在原预览器上补高亮」，不能绕过水印。
  const preview = readFileSync(new URL('../components/document-preview.vue', import.meta.url), 'utf8')
  assert.match(preview, /import WatermarkOverlay from '@\/components\/WatermarkOverlay\.vue'/)
  assert.match(preview, /<WatermarkOverlay\s*\/>/, 'the watermark overlay must stay mounted')

  const sourceView = readFileSync(new URL('../components/ChatReferenceSourceView.vue', import.meta.url), 'utf8')
  assert.match(sourceView, /import DocumentPreview from '@\/components\/document-preview\.vue'/,
    'the source view must render the watermarked preview rather than its own viewer')
  assert.match(sourceView, /source-mode/, 'it must use the existing source mode for locate/highlight')
})

test('the source view passes locators and quotes through the upstream locate path', () => {
  const sourceView = readFileSync(new URL('../components/ChatReferenceSourceView.vue', import.meta.url), 'utf8')
  // A89 的前提：不新增平行位置字段，而是复用既有的 SourceLocator + quotes。
  assert.doesNotMatch(sourceView, /page_no|char_start|char_end/,
    'task 178 must not introduce parallel position fields')
  assert.match(sourceView, /selectLocatorsForSentence\(locators\.value, anchor\)/,
    'locators are narrowed through the upstream helper')
  assert.match(sourceView, /selectQuoteForSentence\(chunkContent\.value, anchor\)/,
    'quotes are produced through the upstream helper')
})
