import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { markdownDomPurifyConfig } from './markdownDomPurify'
import { normalizeSafeExternalHttpUrl, isSafeExternalHttpUrl } from './canvasSafeUrl'

test('markdownDomPurifyConfig enforces explicit ALLOWED_TAGS/ALLOWED_ATTR without USE_PROFILES override (FE-5)', () => {
  assert.equal('USE_PROFILES' in markdownDomPurifyConfig, false, 'USE_PROFILES must not override ALLOWED_TAGS/ALLOWED_ATTR')
  assert.ok(markdownDomPurifyConfig.ALLOWED_TAGS.includes('think'))
  assert.ok(markdownDomPurifyConfig.ALLOWED_ATTR.includes('target'))
  assert.ok(Array.isArray(markdownDomPurifyConfig.ADD_TAGS) && markdownDomPurifyConfig.ADD_TAGS.includes('think'))
  assert.ok(Array.isArray(markdownDomPurifyConfig.ADD_ATTR) && markdownDomPurifyConfig.ADD_ATTR.includes('target'))
  for (const disallowed of ['iframe', 'video', 'audio', 'dialog', 'textarea', 'select', 'marquee', 'animate', 'feimage', 'use', 'foreignobject']) {
    assert.equal(markdownDomPurifyConfig.ALLOWED_TAGS.includes(disallowed), false, `disallowed tag must stay outside allowlist: ${disallowed}`)
  }
})

test('security.ts DOMPurifyConfig enforces explicit allowlist without USE_PROFILES and keeps ADD_TAGS: [think]', () => {
  const src = readFileSync(new URL('./security.ts', import.meta.url), 'utf8')
  assert.match(src, /ADD_TAGS:\s*\['think'\]/)
  const cfgStart = src.indexOf('const DOMPurifyConfig = {')
  const cfgEnd = src.indexOf('export function sanitizeHTML', cfgStart)
  const cfgBlock = src.slice(cfgStart, cfgEnd)
  assert.equal(/\bUSE_PROFILES\s*:/.test(cfgBlock), false, 'DOMPurifyConfig must not set USE_PROFILES alongside ALLOWED_TAGS/ALLOWED_ATTR')
  assert.equal(/'use'|'foreignobject'/.test(cfgBlock), false, 'DOMPurifyConfig must not allow svgDisallowed tags use/foreignobject')
})

test('normalizeSafeExternalHttpUrl blocks relative, protocol-relative, UNC, and script URLs while normalizing http(s)', () => {
  assert.equal(normalizeSafeExternalHttpUrl('https://example.com/report?a=1'), 'https://example.com/report?a=1')
  assert.equal(normalizeSafeExternalHttpUrl('  http://intra.example.com:8080/p  '), 'http://intra.example.com:8080/p')

  for (const unsafe of [
    '',
    '/api/v1/me',
    'relative/path.html',
    '//evil.example/steal',
    '\\\\evil.example\\share\\file',
    'https:\\\\evil.example\\share',
    'javascript:alert(1)',
    'data:text/html,<script>alert(1)</script>',
    'file:///etc/passwd',
  ]) {
    assert.equal(normalizeSafeExternalHttpUrl(unsafe), null, `must reject unsafe URL: ${unsafe}`)
    assert.equal(isSafeExternalHttpUrl(unsafe), false, `must reject unsafe URL: ${unsafe}`)
  }
})

test('CanvasPanel.vue drops allow-same-origin from webpage iframe sandbox and uses normalizeSafeExternalHttpUrl', () => {
  const src = readFileSync(new URL('../components/chat/CanvasPanel.vue', import.meta.url), 'utf8')
  assert.ok(!src.includes('allow-same-origin'), 'CanvasPanel iframe must NOT include allow-same-origin')
  assert.ok(src.includes('sandbox="allow-scripts allow-forms"'))
  assert.ok(src.includes('normalizeSafeExternalHttpUrl'))
  assert.ok(!src.includes('window.location.origin'), 'must not resolve URLs against window.location.origin')
})

test('streame.ts removes unread buffer.push, auth.ts resets stores, and SSE clients return capped exponential backoff', () => {
  const streamSrc = readFileSync(new URL('../api/chat/streame.ts', import.meta.url), 'utf8')
  assert.ok(!streamSrc.includes('buffer.push('), 'streame.ts must not retain unread buffer.push')

  const authSrc = readFileSync(new URL('../stores/auth.ts', import.meta.url), 'utf8')
  assert.ok(authSrc.includes('useOfficeCollaborationStore().resetState()'))
  assert.ok(authSrc.includes('useChatCanvasStore().clear()'))

  const wfSrc = readFileSync(new URL('../api/agentWorkflow.ts', import.meta.url), 'utf8')
  assert.ok(wfSrc.includes('refreshAccessTokenShared'))
  assert.ok(wfSrc.includes('attemptController.abort()'))
  assert.ok(wfSrc.includes('Math.min(1000 * 2 ** Math.min(retryAttempt++, 5), 30000)'))

  const officeSrc = readFileSync(new URL('../stores/officeCollaboration.ts', import.meta.url), 'utf8')
  assert.ok(officeSrc.includes('Math.min(5000 * 2 ** Math.min(reconnectAttempt++, 3), 30000)'))
})

test('FE-4: ChatReferencesDrawer, WebFetchResults, and WebSearchResults enforce normalizeSafeExternalHttpUrl on all external hrefs', () => {
  const refDrawer = readFileSync(new URL('../components/ChatReferencesDrawer.vue', import.meta.url), 'utf8')
  assert.ok(refDrawer.includes('normalizeSafeExternalHttpUrl'))
  assert.equal(/:href="item\.kind === 'web' \? item\.url/.test(refDrawer), false)
  assert.equal(/:src="item\.faviconUrl"/.test(refDrawer), false)

  const webFetch = readFileSync(new URL('../views/chat/components/tool-results/WebFetchResults.vue', import.meta.url), 'utf8')
  assert.ok(webFetch.includes('normalizeSafeExternalHttpUrl'))
  assert.equal(/:href="item\.url"/.test(webFetch), false)

  const webSearch = readFileSync(new URL('../views/chat/components/tool-results/WebSearchResults.vue', import.meta.url), 'utf8')
  assert.ok(webSearch.includes('normalizeSafeExternalHttpUrl'))
  assert.equal(/:href="result\.url"/.test(webSearch), false)
})

test('FE-8: SkillFilesPanel caps hljs size + guards switch race, DocumentWorkflows blocks double-click, chat clears timers on unmount', () => {
  const skillPanel = readFileSync(new URL('../components/SkillFilesPanel.vue', import.meta.url), 'utf8')
  assert.ok(skillPanel.includes('MAX_HLJS_TEXT_CHARS'))
  assert.ok(skillPanel.includes('fileReqSeq'))
  assert.ok(skillPanel.includes('listReqSeq'))

  const docWf = readFileSync(new URL('../views/platform/DocumentWorkflows.vue', import.meta.url), 'utf8')
  for (const fn of ['saveDraft', 'generate', 'submit', 'review', 'publish', 'exportDoc']) {
    const start = docWf.indexOf(`async function ${fn}(`)
    assert.ok(start > 0, `missing ${fn}`)
    const snippet = docWf.slice(start, start + 140)
    assert.ok(snippet.includes('busy.value'), `${fn} must guard against concurrent busy re-entrancy`)
  }

  const chatView = readFileSync(new URL('../views/chat/index.vue', import.meta.url), 'utf8')
  assert.ok(chatView.includes('isViewUnmounted'))
  const unmountBlock = chatView.slice(chatView.indexOf('onUnmounted(() => {'))
  assert.ok(unmountBlock.includes('suggestedDebounceTimer'), 'onUnmounted must clear suggestedDebounceTimer')
  assert.ok(unmountBlock.includes('isViewUnmounted = true'), 'onUnmounted must flag isViewUnmounted')
})
