import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { markdownDomPurifyConfig } from './markdownDomPurify'
import { normalizeSafeExternalHttpUrl, isSafeExternalHttpUrl } from './canvasSafeUrl'

test('markdownDomPurifyConfig registers ADD_TAGS: [think] alongside USE_PROFILES so <think> blocks survive DOMPurify', () => {
  assert.deepEqual(markdownDomPurifyConfig.USE_PROFILES, { html: true, svg: true, mathMl: true })
  assert.ok(Array.isArray(markdownDomPurifyConfig.ADD_TAGS))
  assert.ok(markdownDomPurifyConfig.ADD_TAGS.includes('think'))
  assert.ok(Array.isArray(markdownDomPurifyConfig.ADD_ATTR))
  assert.ok(markdownDomPurifyConfig.ADD_ATTR.includes('target'))
})

test('security.ts DOMPurifyConfig also registers ADD_TAGS: [think]', () => {
  const src = readFileSync(new URL('./security.ts', import.meta.url), 'utf8')
  assert.match(src, /ADD_TAGS:\s*\['think'\]/)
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
