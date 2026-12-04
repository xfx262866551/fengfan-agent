import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

import { createOfficeTexturePack, toEarthClayColor } from './OfficeTextureFactory'

const here = dirname(fileURLToPath(import.meta.url))
const read = (rel: string) => readFileSync(join(here, rel), 'utf8')

test('OfficeTextureFactory 在无 DOM 的 Node 环境中安全降级且大地色柔化输出低饱和泥色', () => {
  const pack = createOfficeTexturePack(4)
  assert.equal(pack.clayColorShiftMap, null)
  assert.equal(pack.clayPinchBumpMap, null)
  assert.equal(pack.clayRoughnessMap, null)
  assert.equal(pack.clayWoodMap, null)
  assert.equal(pack.clayStoneTileMap, null)
  assert.equal(pack.screenTextures.hq, null)
  assert.equal(pack.boardTextures.design, null)
  assert.doesNotThrow(() => pack.dispose())

  const muted = toEarthClayColor('#ff00ff')
  const hsl = { h: 0, s: 0, l: 0 }
  muted.getHSL(hsl)
  assert.ok(hsl.s <= 0.42, `大地陶土色饱和度应受控，当前=${hsl.s}`)
})

test('OfficeIsometricStage 严格遵守手工黏土/陶土材质约束（零金属零玻璃、有机形变、软泥回弹与方向键运镜）', () => {
  const src = read('./OfficeIsometricStage.ts')
  // 约束 6：全场景严禁出现金属度 > 0
  assert.doesNotMatch(src, /metalness:\s*0\.[1-9]|metalness:\s*[1-9]/, '泥塑舞台不得出现非零金属度')
  assert.match(src, /metalness:\s*0/)
  // 模型形体与材质纹理
  assert.match(src, /sculptClayGeometry/)
  assert.match(src, /clayPinchBumpMap/)
  assert.match(src, /clayRoughnessMap/)
  assert.match(src, /FogExp2/)
  // 软泥阻尼回弹与方向键运镜
  assert.match(src, /squishVel/)
  assert.match(src, /ArrowUp/)
  assert.match(src, /ArrowDown/)
  assert.match(src, /ArrowLeft/)
  assert.match(src, /ArrowRight/)
  assert.match(src, /panByScreenDelta/)
  assert.match(src, /resetCamera\(\)\s*\{\s*clearPressedArrowKeys\(\)/)
  assert.match(src, /window\.addEventListener\('keydown', onStageKeyDown\)/)
  assert.match(src, /window\.removeEventListener\('keydown', onStageKeyDown\)/)
})

test('OfficeLightingPipeline 具备 GTAO、克制边缘 Bloom 与轻微暗角/柔和景深后处理', () => {
  const pipe = read('./OfficeLightingPipeline.ts')
  assert.match(pipe, /GTAOPass/)
  assert.match(pipe, /UnrealBloomPass/)
  assert.match(pipe, /ClayFinishShader/)
  assert.match(pipe, /uVignetteStrength/)
  assert.match(pipe, /uDofAmount/)
})

test('OfficeCollaborationView 不再自动发送裸 @姓名，同步日夜主题到风帆助手，并强化立体图标按钮', () => {
  const view = read('../../views/platform/OfficeCollaborationView.vue')
  const iconBtn = read('./OfficeIconButton.vue')
  assert.doesNotMatch(view, /assistantStore\.open\(\{\s*query:\s*`@\$\{emp\.name\}\s*`\s*\}\)/)
  assert.match(view, /assistantStore\.showActionSuggestions\(/)
  assert.match(view, /document\.documentElement\.dataset\.officeTheme/)
  assert.match(view, /office-cam-hint/)
  assert.match(iconBtn, /width:\s*38px/)
  assert.match(iconBtn, /::before/)
})

test('AssistantPanel 与 2D 平面图/列表均具备完整日夜双态统一风格', () => {
  const panel = read('../assistant/AssistantPanel.vue')
  const plan2d = read('./Office2DFloorPlan.vue')
  const listView = read('./OfficeMemberList.vue')
  assert.match(panel, /html\[data-office-theme="day"\] \.assistant-panel/)
  assert.match(panel, /html\[data-office-theme="night"\] \.assistant-panel/)
  assert.match(panel, /\.rich-input-container/)
  assert.match(plan2d, /is-style-ops_carpet/)
  assert.match(plan2d, /office-campus__doorway::after/)
  assert.match(plan2d, /\.office-plan\.is-night/)
  assert.match(listView, /\.office-list\.is-night/)
})
