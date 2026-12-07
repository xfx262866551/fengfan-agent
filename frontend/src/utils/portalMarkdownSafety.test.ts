import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

import { renderDocumentPreviewMarkdown } from './documentPreviewMarkdown.ts'

// 任务190/A101（8-DEF-3）：只读知识门户正文的 Markdown 安全渲染。
//
// 缺陷原形态：`PortalView.vue:42` 是 `{{ page.content }}` 裸文本插值——
// Markdown 源码原样显示成带 `#` / `**` 的纯文本；改成 `v-html` 若不过净化，
// 等于把 XSS 直接挂到**对外公开**的门户页上（门户支持分享链接，受众含
// 外部访问者）。
//
// 测试策略说明（重要）：DOMPurify 需要真实 DOM，`tsx --test` 跑在 Node 下
// 没有 DOM，此时 `sanitizeDocumentPreviewHTML` 会走 catch 分支退化为
// `escapeHTML`——那会把**所有** HTML 转义掉，"渲染成 h1"这类断言必然失败。
// 因此这里分两层验证：
//   ① **渲染层**：注入 `(html) => html` 透传的净化器，验证 marked 管线确实
//      把 Markdown 变成了正确的 HTML 结构（这是"有没有真的渲染"）；
//   ② **安全层**：直接验证 PortalView 的接线**必须**使用已净化的渲染器，
//      并且不允出现裸 `marked.parse` 或非净化 `v-html`
//      （这是"有没有真的过净化"）。
// 浏览器内的实际净化行为由既有的 `documentPreviewMarkdown` / `security`
// 单测覆盖，这里不重复。

const portalView = readFileSync(
  new URL('../views/knowledge/PortalView.vue', import.meta.url),
  'utf8',
)

const passthrough = (html: string): string => html

// ---------------------------------------------------------------------------
// 1. 渲染层：Markdown 必须真的被渲染（否则等于没修）
// ---------------------------------------------------------------------------

test('Markdown 语法被渲染为 HTML 元素', () => {
  const html = renderDocumentPreviewMarkdown(
    '# 标题\n\n- 甲\n- 乙\n\n**加粗**',
    passthrough,
  )
  assert.match(html, /<h1[^>]*>标题<\/h1>/, '一级标题必须渲染成 h1')
  assert.match(html, /<li[^>]*>甲<\/li>/, '列表项必须渲染成 li')
  assert.match(html, /<strong[^>]*>加粗<\/strong>/, '粗体必须渲染成 strong')
  assert.ok(!html.includes('**加粗**'), '不得残留 Markdown 标记')
})

test('表格与围栏代码块渲染', () => {
  const table = renderDocumentPreviewMarkdown('| a | b |\n| - | - |\n| 1 | 2 |', passthrough)
  assert.match(table, /<table/, 'GFM 表格必须渲染')
  assert.match(table, /<td[^>]*>1<\/td>/)

  const code = renderDocumentPreviewMarkdown('```\nconst a = 1\n```', passthrough)
  assert.match(code, /<pre/, '围栏代码块必须渲染')
})

test('空内容返回空串而不是崩溃', () => {
  assert.equal(renderDocumentPreviewMarkdown('', passthrough), '')
})

// ---------------------------------------------------------------------------
// 1b. 净化层的真实分工（实测得出，不要想当然）
// ---------------------------------------------------------------------------

test('图片伪协议在渲染层就被拦（渲染器自带 isSafePreviewImageHref）', () => {
  for (const payload of [
    '![x](javascript:alert(1))',
    '![y](data:text/html,<b>x</b>)',
  ]) {
    const html = renderDocumentPreviewMarkdown(payload, passthrough)
    assert.doesNotMatch(
      html,
      /src\s*=\s*["']?\s*(?:javascript|vbscript|data:text)/i,
      `图片伪协议必须在渲染层被拦：${payload}`,
    )
  }
})

test('链接伪协议只能由 DOMPurify 拦——所以净化层不可绕过（关键契约）', () => {
  // 实测事实：marked 渲染 `[x](javascript:alert(1))` 会产出
  // `<a href="javascript:alert(1)">`，**渲染层不拦链接**。
  // 也就是说这类载荷完全依赖 DOMPurify 的 ALLOWED_URI_REGEXP。
  // 这条测试记录该事实并锁死"净化器必须在链路上"，防止有人误以为
  // 渲染层已经安全而把 sanitize 去掉。
  const unsanitized = renderDocumentPreviewMarkdown('[x](javascript:alert(1))', passthrough)
  assert.match(
    unsanitized,
    /href="javascript:/,
    '前提校验：渲染层确实不拦链接伪协议（因此净化不能省）',
  )
  // 而 PortalView 的实际调用**没有**传透传净化器，即使用库内默认的安全净化。
  const pageHtmlBlock = portalView.slice(
    portalView.indexOf('const pageHtml'),
    portalView.indexOf('const pageHtml') + 400,
  )
  assert.match(
    pageHtmlBlock,
    /renderDocumentPreviewMarkdown\((?:raw|preprocessed)\)/,
    '必须用默认（安全）净化器，不得传透传函数',
  )
  assert.ok(
    !/renderDocumentPreviewMarkdown\([^,]+,\s*\(/.test(pageHtmlBlock),
    '不得给 PortalView 传自定义净化器（那会绕过 DOMPurify）',
  )
})

test('DOMPurify 不可用时净化器退化为「全部转义」而不是放行', () => {
  // Node 下没有 DOM，DOMPurify 会抛错，`sanitizeDocumentPreviewHTML` 的 catch
  // 分支退化为 `escapeHTML(html)`。这是**安全方向的失败**：内容变成纯文本，
  // 不会执行。这条断言锁住这个失败方向，防止有人把 catch 改成 `return html`。
  const html = renderDocumentPreviewMarkdown('[x](javascript:alert(1))')
  assert.ok(
    !/href="javascript:/i.test(html),
    '净化失败时必须转义而不是原样放行',
  )
})

// ---------------------------------------------------------------------------
// 2. 安全层：PortalView 的接线契约
// ---------------------------------------------------------------------------

test('PortalView 使用已净化的渲染器，不用裸 marked.parse', () => {
  assert.match(
    portalView,
    /renderDocumentPreviewMarkdown/,
    '门户正文必须走 documentPreviewMarkdown（内部串好 DOMPurify）',
  )
  assert.ok(
    !/\bmarked\.parse\b/.test(portalView),
    '不得直接调用 marked.parse —— 那会绕过净化',
  )
})

test('PortalView 的 pageHtml 走渲染器且不外露后端原文', () => {
  const block = portalView.slice(
    portalView.indexOf('const pageHtml'),
    portalView.indexOf('const pageHtml') + 600,
  )
  assert.ok(block.length > 0, '必须存在 pageHtml 计算属性')
  assert.match(block, /renderDocumentPreviewMarkdown\((?:raw|preprocessed)\)/, '必须经渲染器')
  // 空内容短路：避免 marked 对空串产出 `<p></p>`。
  assert.match(block, /if \(!raw\) return ''/, '空内容必须短路为空串')
})

test('模板用 v-html 绑定 pageHtml（不再裸文本插值）', () => {
  assert.match(
    portalView,
    /<div\b[^>]*\bclass="portal-page__content markdown-body"[^>]*\bv-html="pageHtml"[^>]*><\/div>/,
    '正文必须 v-html 绑定净化后的 HTML',
  )
  assert.ok(
    !/\{\{\s*page\.content\s*\}\}/.test(portalView),
    '不得再保留 {{ page.content }} 裸文本插值',
  )
})

test('渲染容器带 markdown-body 样式类，且不再继承 pre-wrap', () => {
  // 裸文本时代靠 white-space: pre-wrap 保留换行；渲染成 HTML 后必须覆盖，
  // 否则源码换行会与块级元素叠加成大片空行。
  assert.match(portalView, /markdown-body/, '容器必须带 markdown-body')
  const styleBlock = portalView.slice(portalView.indexOf('&__content.markdown-body'))
  assert.match(
    styleBlock.slice(0, 200),
    /white-space:\s*normal/,
    'markdown 容器必须把 pre-wrap 覆盖为 normal',
  )
})
