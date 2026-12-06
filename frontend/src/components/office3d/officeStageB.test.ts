import assert from 'node:assert/strict'
import test from 'node:test'
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import { AdaptiveQualityGovernor, QUALITY_TIER_SPECS } from './officeQualityGovernor'
import hljs from '../../utils/hljsCore'
import i18n, { ensureLocaleLoaded } from '../../i18n'

const __dirname = dirname(fileURLToPath(import.meta.url))

test('AdaptiveQualityGovernor steps down high -> balanced -> saver when FPS stays below 35', () => {
  const gov = new AdaptiveQualityGovernor({
    windowSize: 6,
    lowFpsThreshold: 35,
    cooldownMs: 100,
  })
  assert.equal(gov.getTier(), 'high')
  assert.equal(gov.getSpec().gtaoEnabled, true)

  // Feed 60 FPS frames (~16.6ms): stays on 'high'
  let t = 0
  for (let i = 0; i < 20; i++) {
    t += 16
    assert.equal(gov.recordFrame(t), false)
  }
  assert.equal(gov.getTier(), 'high')

  // Feed 25 FPS frames (40ms): 2 consecutive 6-frame windows -> steps down to 'balanced'
  let steppedToBalanced = false
  for (let i = 0; i < 14; i++) {
    t += 40
    if (gov.recordFrame(t)) steppedToBalanced = true
  }
  assert.equal(steppedToBalanced, true)
  assert.equal(gov.getTier(), 'balanced')
  assert.deepEqual(gov.getSpec(), QUALITY_TIER_SPECS.balanced)

  // Advance past cooldown and feed another 2 low-FPS windows -> steps down to 'saver' (GTAO off, DPR <= 1.0)
  t += 200
  gov.recordFrame(t) // >250ms gap guard avoided since 200ms <= 250ms
  let steppedToSaver = false
  for (let i = 0; i < 14; i++) {
    t += 45
    if (gov.recordFrame(t)) steppedToSaver = true
  }
  assert.equal(steppedToSaver, true)
  assert.equal(gov.getTier(), 'saver')
  assert.equal(gov.getSpec().gtaoEnabled, false)
  assert.equal(gov.getSpec().maxPixelRatio, 1.0)

  // Manual preference override works immediately, and auto recovery steps saver -> balanced -> high
  assert.equal(gov.setPreference('auto'), false)
  t += 500
  gov.recordFrame(t)
  for (let i = 0; i < 40; i++) {
    t += 15 // ~66 FPS
    gov.recordFrame(t)
  }
  assert.equal(gov.getTier(), 'balanced')
  t += 500
  gov.recordFrame(t)
  for (let i = 0; i < 40; i++) {
    t += 15
    gov.recordFrame(t)
  }
  assert.equal(gov.getTier(), 'high')
  assert.equal(gov.setPreference('saver'), true)
  assert.equal(gov.getTier(), 'saver')
})

test('tdesignEmbed registers all TDesign components required by embed widget views (Audit P0-1)', () => {
  const embedPlugin = readFileSync(resolve(__dirname, '../../plugins/tdesignEmbed.ts'), 'utf8')
  for (const requiredComp of [
    'Alert',
    'Button',
    'Checkbox',
    'Drawer',
    'Icon',
    'ImageViewer',
    'Input',
    'InputNumber',
    'Link',
    'Loading',
    'LoadingPlugin',
    'MessagePlugin',
    'Option',
    'Popconfirm',
    'Popup',
    'Radio',
    'RadioButton',
    'RadioGroup',
    'Select',
    'Tag',
    'Textarea',
    'Tooltip',
  ]) {
    assert.ok(embedPlugin.includes(requiredComp), `tdesignEmbed.ts must register ${requiredComp}`)
  }
})

test('hljsCore highlights core enterprise languages and aliases cleanly', () => {
  for (const lang of ['go', 'golang', 'python', 'py', 'typescript', 'ts', 'sql', 'bash', 'sh', 'json', 'yaml', 'yml', 'dockerfile']) {
    assert.ok(hljs.getLanguage(lang), `hljsCore must register language/alias: ${lang}`)
  }
  const out = hljs.highlight('SELECT id FROM tenants WHERE status = \'active\';', { language: 'sql' })
  assert.ok(out.value.includes('hljs-keyword'))
})

test('i18n lazy-loads non-default locales on demand with brand & enterprise overrides applied', async () => {
  assert.equal(i18n.global.t('app.title'), '风帆')
  await ensureLocaleLoaded('en-US')
  i18n.global.locale.value = 'en-US'
  assert.equal(i18n.global.t('app.title'), 'Fengfan')
  i18n.global.locale.value = 'zh-CN'
})

test('unreferenced multi-megabyte textures are removed from public/office-assets/textures', () => {
  const texDir = resolve(__dirname, '../../../public/office-assets/textures')
  assert.equal(existsSync(resolve(texDir, 'carpet-texture.png')), false)
  assert.equal(existsSync(resolve(texDir, 'outdoor-greenery.png')), false)
})

test('built dist/ enforces Stage B A120 bundle budgets and single lazy vendor-mermaid', () => {
  const distIndex = resolve(__dirname, '../../../dist/index.html')
  const distAssets = resolve(__dirname, '../../../dist/assets')
  if (!existsSync(distIndex) || !existsSync(distAssets)) {
    return
  }
  const html = readFileSync(distIndex, 'utf8')
  assert.equal(html.includes('vendor-mermaid'), false, 'index.html must not preload vendor-mermaid')

  const preloadedJs = new Set<string>()
  for (const m of html.matchAll(/(?:href|src)="\/assets\/([^"]+\.js)"/g)) {
    preloadedJs.add(m[1])
  }
  let totalPreloadBytes = 0
  for (const file of preloadedJs) {
    totalPreloadBytes += statSync(resolve(distAssets, file)).size
  }
  // Baseline was ~10.6 MB; A120 requires >= 65% drop (< 3.6 MB)
  assert.ok(
    totalPreloadBytes < 3.6 * 1024 * 1024,
    `expected preloaded JS < 3.6 MB, got ${(totalPreloadBytes / 1024 / 1024).toFixed(2)} MB`,
  )

  const assetFiles = readdirSync(distAssets)
  const mermaidChunks = assetFiles.filter((f) => f.endsWith('.js') && f.toLowerCase().includes('mermaid'))
  assert.equal(
    mermaidChunks.filter((f) => f.startsWith('mermaid.min')).length,
    0,
    'duplicate UMD mermaid.min-*.js must not exist in dist/assets',
  )
  assert.equal(
    mermaidChunks.filter((f) => f.startsWith('vendor-mermaid')).length,
    1,
    'must emit exactly one shared async vendor-mermaid chunk',
  )

  const hljsChunk = assetFiles.find((f) => f.startsWith('vendor-highlight-') && f.endsWith('.js'))
  assert.ok(hljsChunk, 'vendor-highlight chunk must exist')
  const hljsSize = statSync(resolve(distAssets, hljsChunk!)).size
  assert.ok(hljsSize < 220 * 1024, `expected vendor-highlight < 220 KB, got ${(hljsSize / 1024).toFixed(1)} KB`)
})
