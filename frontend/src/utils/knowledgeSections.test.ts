import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import {
  firstVisibleSection,
  isInfrastructureSection,
  visibleSections,
  INFRASTRUCTURE_SECTIONS,
} from './knowledgeSections'

// 任务147/A73③（设计 §3.2 / 风险 R3）：解析引擎 / 向量库 / 存储 / 模型页签
// 收归公司管理员后的可见性与默认页签回退。

test('infrastructure sections are exactly the company-level ones', () => {
  assert.deepEqual([...INFRASTRUCTURE_SECTIONS].sort(), ['models', 'parser', 'storage', 'vectorStore'])
  for (const key of ['parser', 'vectorStore', 'storage', 'models']) {
    assert.equal(isInfrastructureSection(key), true, `${key} must be infrastructure`)
  }
  for (const key of ['basic', 'chunking', 'multimodal', 'asr', 'graph', 'advanced', 'tags']) {
    assert.equal(isInfrastructureSection(key), false, `${key} must stay a business section`)
  }
})

test('company admins see every section; everyone else loses only infrastructure', () => {
  const all = ['basic', 'models', 'vectorStore', 'parser', 'chunking', 'storage', 'share']
  assert.deepEqual(visibleSections(all, true), all)
  assert.deepEqual(visibleSections(all, false), ['basic', 'chunking', 'share'])
})

test('reparse never lands on an invisible parser tab', () => {
  const nonAdmin = ['chunking', 'multimodal', 'asr', 'summary', 'question']
  // 任务清单 §4 踩坑 #2：隐藏 parser 后重解析右侧空屏。
  const picked = firstVisibleSection('parser', nonAdmin, ['chunking', 'multimodal'])
  assert.equal(picked, 'chunking', 'must fall back to the first visible business tab')
  assert.notEqual(picked, 'parser')

  // 公司管理员保留原习惯：parser 可见时仍然落在 parser。
  const admin = ['parser', 'chunking', 'multimodal']
  assert.equal(firstVisibleSection('parser', admin, ['chunking']), 'parser')
})

test('a desired section outside the visible set always yields something visible', () => {
  const visible = ['chunking', 'tags']
  for (const desired of ['parser', 'storage', 'models', 'vectorStore', 'nope']) {
    const picked = firstVisibleSection(desired, visible, ['multimodal', 'asr'])
    assert.ok(visible.includes(picked), `${desired} -> ${picked} must be visible`)
  }
})

test('an empty visible set reports no usable section instead of inventing one', () => {
  assert.equal(firstVisibleSection('parser', [], ['chunking']), '')
})

test('first visible wins when the fallback order is exhausted', () => {
  assert.equal(firstVisibleSection('parser', ['advanced', 'graph'], ['chunking', 'multimodal']), 'advanced')
})

test('issue sections are preferred over plain fallbacks', () => {
  // 有图像模型的配置问题时，应先落到 multimodal 而不是 chunking。
  const visible = ['chunking', 'multimodal']
  assert.equal(firstVisibleSection('parser', visible, ['multimodal', 'chunking']), 'multimodal')
})

// ---------------------------------------------------------------------------
// 源码契约：改坏了就会被这里拦下（防止将来有人把 parser 页签无条件渲染回去）。
// ---------------------------------------------------------------------------

const uploadSource = readFileSync(
  new URL('../views/knowledge/components/UploadConfirmDialog.vue', import.meta.url), 'utf8')
const editorSource = readFileSync(
  new URL('../views/knowledge/KnowledgeBaseEditorModal.vue', import.meta.url), 'utf8')

test('UploadConfirmDialog gates the parser tab on company admin', () => {
  assert.match(uploadSource, /if \(canConfigureParser\.value\) \{\s*\n\s*push\('parser'/,
    'the parser tab must be pushed only when the caller may configure it')
  assert.match(uploadSource, /const canConfigureParser = computed\(\(\) => authStore\.isCompanyAdmin\)/)
  // 重解析默认页签不得写死 parser。
  assert.doesNotMatch(uploadSource, /if \(props\.mode === 'reparse'\) return 'parser'/,
    'the reparse default must not hard-code the parser tab')
})

test('KnowledgeBaseEditorModal hides infrastructure tabs for non-admins', () => {
  assert.match(editorSource, /const canConfigureInfrastructure = computed\(\(\) => authStore\.isCompanyAdmin\)/)
  for (const key of ['parser', 'vectorStore', 'storage', 'models']) {
    assert.match(editorSource, new RegExp(`canConfigureInfrastructure\\.value`),
      `${key} visibility must depend on the company-admin gate`)
  }
  assert.match(editorSource, /firstVisibleSection\(/,
    'the editor must fall back to a visible section when a deep link points at a hidden one')
})

// ---------------------------------------------------------------------------
// 源码契约：对话使用端不得再渲染模型选择器或上送模型。
// ---------------------------------------------------------------------------

const inputSource = readFileSync(
  new URL('../components/Input-field.vue', import.meta.url), 'utf8')

test('the composer renders no model picker and no add-model entry', () => {
  assert.doesNotMatch(inputSource, /class="model-display"/, 'the model display must be gone')
  assert.doesNotMatch(inputSource, /showModelSelector/, 'the model dropdown state must be gone')
  assert.doesNotMatch(inputSource, /__add_model__/, 'the add-model entry must be gone')
  assert.doesNotMatch(inputSource, /toggleModelSelector/, 'the dropdown toggle must be gone')
})

test('the composer exposes a self-describing deep-thinking control', () => {
  assert.match(inputSource, /t\('input\.reasoningState'/, 'the trigger must name itself and its state')
  assert.match(inputSource, /reasoning-effort-trigger/, 'the reasoning control must remain the anchor')
  assert.match(inputSource, /modelCannotDisableThinking/, 'always-on models must not offer an Off option')
})

test('the reasoning control is no longer suppressed in embedded mode', () => {
  // 原实现是 v-if="!embeddedMode && reasoningLevels.length > 0"。
  assert.doesNotMatch(inputSource, /v-if="!embeddedMode && reasoningLevels\.length > 0"/,
    'embedded mode must be able to send a thinking level')
  assert.match(inputSource, /v-if="reasoningLevels\.length > 0"/)
})

test('the composer never sends a model id', () => {
  assert.doesNotMatch(inputSource, /emit\('send-msg', val, selectedModelId\.value/,
    'the send payload must not carry a model choice')
  assert.match(inputSource, /emit\('send-msg', val, '', mentionedItems/,
    'the send payload must carry an empty model id')
})

test('legacy personal model picks are cleared, not restored', () => {
  assert.match(inputSource, /clearLegacyChatModelPreference/,
    'the legacy per-user model key must be cleared on mount')
  assert.doesNotMatch(inputSource, /readLastChatModelID/, 'reading the last pick must be gone')
  assert.doesNotMatch(inputSource, /writeLastChatModelID/, 'writing the last pick must be gone')
})

test('the reasoning slice anchor used by Input-field.reasoning.test.ts survives', () => {
  const start = inputSource.indexOf('const selectedModel = computed(')
  const end = inputSource.indexOf('// 模型展示名', start)
  assert.ok(start > 0 && end > start, 'the slice markers must both exist and stay ordered')
  const slice = inputSource.slice(start, end)
  for (const symbol of ['const reasoningLevels = computed(', 'displayedReasoningLevel', 'selectReasoningLevel']) {
    assert.ok(slice.includes(symbol), `the slice must still define ${symbol}`)
  }
})
