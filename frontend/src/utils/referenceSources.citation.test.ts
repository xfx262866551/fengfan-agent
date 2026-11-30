import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import {
  mergeDocumentReferences,
  buildReferenceList,
  buildReferenceSections,
  documentSourceSequence,
  resolveReferenceSource,
  stepDocumentSource,
  type KnowledgeReferenceLike,
} from './referenceSources'

/**
 * 任务178/A89：Citations 原位对照的引用导航与过期标注。
 *
 * 这些断言锁的是**数据流**（引用 → 卡片 → 源视图 target），而非渲染快照：
 * 上下条切换的序号、过期标注的冒泡、同文档合并后的步进序列，三者在渲染层
 * 之前就必须正确，否则按钮点了会跳错文档、角标会漏标。
 */

const refs: KnowledgeReferenceLike[] = [
  {
    id: 'chunk-a1',
    knowledge_id: 'k-a',
    knowledge_base_id: 'kb-1',
    knowledge_title: '第一份制度.pdf',
    chunk_type: 'text',
    content: '第一份制度的正文片段',
    source_locators: [{ type: 'pdf', page: 3 }],
  },
  {
    id: 'chunk-b1',
    knowledge_id: 'k-b',
    knowledge_base_id: 'kb-1',
    knowledge_title: '第二份制度.pdf',
    chunk_type: 'text',
    content: '第二份制度的正文片段',
    source_locators: [{ type: 'pdf', page: 7 }],
    // 任务177 demote 透传：该文档已过期。
    is_expired: true,
    expires_at: '2026-11-26T10:54:33+09:00',
  },
  {
    id: 'chunk-a2',
    knowledge_id: 'k-a',
    knowledge_base_id: 'kb-1',
    knowledge_title: '第一份制度.pdf',
    chunk_type: 'text',
    content: '第一份制度的另一段',
  },
  {
    id: 'chunk-web',
    knowledge_id: '',
    knowledge_title: '网页结果',
    chunk_type: 'web_search',
    content: '网页摘要',
    metadata: { url: 'https://example.com/a' },
  },
]

test('document source sequence skips web results and merges same-document chunks', () => {
  const sequence = documentSourceSequence(refs)
  // 两份文档（k-a 的两个分块合并成一张卡片），网页结果不入序列。
  assert.equal(sequence.length, 2, `expected 2 document cards, got ${sequence.length}`)
  assert.deepEqual(
    sequence.map((item) => item.knowledgeId),
    ['k-a', 'k-b'],
  )
  assert.ok(
    sequence.every((item) => item.kind === 'document'),
    'sequence must contain documents only',
  )
})

test('stepDocumentSource walks forward, backward and wraps around', () => {
  // 从第一份文档的第二个分块进入：识别为序号 1。
  const forward = stepDocumentSource(refs, 'chunk-a2', 1)
  assert.ok(forward)
  assert.equal(forward.target.knowledgeId, 'k-b')
  assert.equal(forward.position, 2)
  assert.equal(forward.total, 2)

  const back = stepDocumentSource(refs, 'chunk-a2', -1)
  assert.ok(back)
  assert.equal(back.target.knowledgeId, 'k-b', 'wrapping backwards from the first lands on the last')
  assert.equal(back.position, 2)

  // 在最后一条按「下一条」回到第一条（环绕，不留死键）。
  const wrap = stepDocumentSource(refs, 'chunk-b1', 1)
  assert.ok(wrap)
  assert.equal(wrap.target.knowledgeId, 'k-a')
  assert.equal(wrap.position, 1)

  // 未知 chunkId：退回序列首位而不是失败。
  const unknown = stepDocumentSource(refs, 'chunk-does-not-exist', 1)
  assert.ok(unknown)
  assert.equal(unknown.position, 2, 'unknown current falls back to index 0, then steps forward')
})

test('stepDocumentSource returns null for a list with no document references', () => {
  assert.equal(stepDocumentSource([], 'chunk-a1', 1), null)
  assert.equal(
    stepDocumentSource(
      [{ id: 'w1', knowledge_title: 'web', chunk_type: 'web_search', metadata: { url: 'https://x.test' } }],
      'w1',
      1,
    ),
    null,
    'a web-only reference list has nothing to step through',
  )
})

test('expired flag bubbles across merged chunks of the same document', () => {
  // 过期标记只挂在 k-b 的一个分块上，合并后整张卡片都必须标过期。
  const merged = buildReferenceList(refs)
  const cardA = merged.find((item) => item.knowledgeId === 'k-a')
  const cardB = merged.find((item) => item.knowledgeId === 'k-b')
  assert.ok(cardA && cardB)
  assert.equal(cardA.isExpired, undefined, 'a live document must not be flagged')
  assert.equal(cardB.isExpired, true, 'the expired document must be flagged')
  assert.equal(cardB.expiresAt, '2026-11-26T10:54:33+09:00')
})

test('expired flag survives merging when it arrives on a later chunk', () => {
  const spread: KnowledgeReferenceLike[] = [
    { id: 'x1', knowledge_id: 'k-x', knowledge_title: '制度 X', chunk_type: 'text', content: '甲' },
    {
      id: 'x2',
      knowledge_id: 'k-x',
      knowledge_title: '制度 X',
      chunk_type: 'text',
      content: '乙',
      is_expired: true,
      expires_at: '2026-12-01T00:00:00Z',
    },
  ]
  const merged = mergeDocumentReferences(spread)
  assert.equal(merged.length, 1, 'same document must merge into one reference')
  assert.equal(merged[0]!.is_expired, true, 'the flag from the later chunk must bubble up')
  assert.equal(merged[0]!.expires_at, '2026-12-01T00:00:00Z')
})

test('resolveReferenceSource carries the expiry flags into the source view target', () => {
  const target = resolveReferenceSource(refs, { chunkId: 'chunk-b1', openSource: true })
  assert.ok(target)
  assert.equal(target.knowledgeId, 'k-b')
  assert.equal(target.isExpired, true, 'the source view needs the flag to render its badge')
  assert.equal(target.expiresAt, '2026-11-26T10:54:33+09:00')

  // 同文档的另一条引用（未带过期字段）也必须继承文档级过期标记。
  const sameDoc = resolveReferenceSource(refs, { chunkId: 'chunk-a2', openSource: true })
  assert.ok(sameDoc)
  assert.equal(sameDoc.isExpired, undefined, 'k-a is not expired')

  const expiredSibling: KnowledgeReferenceLike[] = [
    ...refs,
    { id: 'chunk-a3', knowledge_id: 'k-a', knowledge_title: '第一份制度.pdf', chunk_type: 'text', is_expired: true },
  ]
  const inherited = resolveReferenceSource(expiredSibling, { chunkId: 'chunk-a2', openSource: true })
  assert.ok(inherited)
  assert.equal(inherited.isExpired, true, 'expiry is document-level and must be inherited')
})

test('sections keep the document grouping used by the drawer', () => {
  const sections = buildReferenceSections(refs)
  const docs = sections.find((section) => section.id === 'documents')
  const web = sections.find((section) => section.id === 'web')
  assert.ok(docs && web)
  assert.equal(docs.items.length, 2, 'two documents after merging')
  assert.equal(web.items.length, 1)
})

/**
 * 组件级守卫：源视图必须在 403 时显式拒绝且**不得**回退到 target.content。
 *
 * 这条断言读源码而不是渲染，因为真正要防的是一次「好心」的回退改动：
 * 借调到期后，历史答案里的分块正文快照属于越权信息，任何兜底展示都是泄露。
 */
test('ChatReferenceSourceView refuses to render after a 403 instead of falling back', () => {
  const source = readFileSync(new URL('../components/ChatReferenceSourceView.vue', import.meta.url), 'utf8')
  assert.match(source, /forbidden\s*=\s*ref\(false\)/, 'the view needs an explicit forbidden state')
  assert.match(source, /if \(isForbiddenError\(error\)\) \{[\s\S]{0,400}?chunkContent\.value = ''/,
    'a 403 must clear the chunk text, not keep the snapshot')
  assert.match(source, /if \(isForbiddenError\(error\)\) \{[\s\S]{0,200}?locators\.value = \[\]/,
    'a 403 must also drop the locators')
  assert.match(source, /reference-source__forbidden/, 'the forbidden state must have its own rendering')
  // 关键负对照：403 分支内部（到该分支的 return 为止）不得出现回退到 props.target.content。
  const branchStart = source.indexOf('if (isForbiddenError(error)) {')
  const branchEnd = source.indexOf('return', branchStart)
  const forbiddenBranch = source.slice(branchStart, branchEnd)
  assert.doesNotMatch(forbiddenBranch, /props\.target\.content/,
    'the 403 branch must never touch the historical content snapshot')
})

test('drawer exposes citation stepping in the source-view header only', () => {
  const source = readFileSync(new URL('../components/ChatReferencesDrawer.vue', import.meta.url), 'utf8')
  assert.match(source, /v-if="sourceTarget && sourceNav\.total > 1"/,
    'stepping appears only in the source view and only with more than one citation')
  assert.match(source, /t\('chat\.referenceCitationPosition', \{ position: sourceNav\.position, total: sourceNav\.total \}\)/,
    'the header shows k / N')
  assert.match(source, /@click="stepSource\(-1\)"/)
  assert.match(source, /@click="stepSource\(1\)"/)
  // 同文档切换必须复用 openSource（同一 target 走 sameFile 分支，不重拉文件）。
  assert.match(source, /drawer\.openSource\(\{[\s\S]{0,300}?chunkId: item\.sourceChunkId \|\| item\.chunkId/,
    'stepping must reuse drawer.openSource so the preview stays mounted')
})
