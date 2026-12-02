import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

// 任务190/A101（8-DEF-1）：办公室壳层 6 档 CSS z-index Token。
//
// 这条缺陷的形态很隐蔽：HUD 原来用全局 `--z-popover`（3000），而 TDesign
// 抽屉是 2500——于是抽屉的标题、关闭钮、页签以及列表视图的批量操作栏都被
// HUD 整块压住，点击落不到控件上。肉眼看着"页面在"，但点不动。
//
// 修法不是把 HUD 数值调小（那只是把冲突挪走），而是给壳层建立自己的层叠
// 上下文（`isolation: isolate`），内部用一套小数值的局部令牌。这套断言锁死
// 三件事：令牌齐全且严格递增、壳层建立了层叠上下文、没有回退到全局大数值。

const view = readFileSync(
  new URL('./OfficeCollaborationView.vue', import.meta.url),
  'utf8',
)
const hud = readFileSync(
  new URL('../../components/office3d/OfficeHudBar.vue', import.meta.url),
  'utf8',
)
const plan2d = readFileSync(
  new URL('../../components/office3d/Office2DFloorPlan.vue', import.meta.url),
  'utf8',
)
const list = readFileSync(
  new URL('../../components/office3d/OfficeMemberList.vue', import.meta.url),
  'utf8',
)

const TIERS = [
  '--office-z-canvas',
  '--office-z-alt-view',
  '--office-z-hud',
  '--office-z-assistant',
  '--office-z-drawer',
  '--office-z-modal',
]

test('6 档 z-index Token 齐全，且数值严格递增', () => {
  const values = TIERS.map((name) => {
    const m = view.match(new RegExp(`${name}:\\s*(\\d+)\\s*;`))
    assert.ok(m, `缺少令牌 ${name}`)
    return Number(m[1])
  })
  // 契约要求 0 / 10 / 20 / 30 / 40 / 50
  assert.deepEqual(values, [0, 10, 20, 30, 40, 50])
  for (let i = 1; i < values.length; i += 1) {
    assert.ok(values[i] > values[i - 1], `${TIERS[i]} 必须大于 ${TIERS[i - 1]}`)
  }
})

test('办公室壳层建立层叠上下文（isolation: isolate）', () => {
  // 没有 isolation/新的 stacking context 时，壳层内部的小数值会与页面上
  // 其它浮层（TDesign 抽屉 2500 / 弹层 3000）在同一层比较，小数值反而
  // 被压到最底——比"被压住"更糟。这条是整套方案成立的前提。
  assert.match(
    view,
    /\.office-view\s*\{[^}]*isolation:\s*isolate/,
    '.office-view 必须建立独立层叠上下文',
  )
})

test('HUD 使用壳层令牌，且不再借用全局 --z-popover', () => {
  assert.match(hud, /z-index:\s*var\(--office-z-hud/, 'HUD 必须用第三档令牌')
  assert.ok(
    !/z-index:\s*var\(--z-popover\)/.test(hud),
    'HUD 不得再用 --z-popover（3000），否则会压过抽屉（2500）',
  )
})

test('2D 视图与列表视图显式落在第二档', () => {
  // 两者都与 HUD 同屏出现；不显式声明就靠 DOM 顺序偶然决定，插入新浮层即回退。
  assert.match(plan2d, /z-index:\s*var\(--office-z-alt-view/, '2D 平面图必须声明第二档')
  assert.match(list, /z-index:\s*var\(--office-z-alt-view/, '列表视图必须声明第二档')
})

test('画布本身位于最底层（第 0 档）', () => {
  assert.match(
    view,
    /\.office-view__stage\s*\{[^}]*z-index:\s*var\(--office-z-canvas/,
    '3D 画布必须是第 0 档，否则会盖住 2D/列表降级视图',
  )
})

test('令牌值全部远低于 TDesign 抽屉/弹层，壳层不会越层', () => {
  // 6 档都在 0..50，最大 50 远小于 2500/3000。这条断言防止后续有人
  // 把某一档"顺手调大到 3000"来解决问题，从而重新引入越层。
  for (const line of view.split('\n')) {
    const m = line.match(/--office-z-[a-z-]+:\s*(\d+)\s*;/)
    if (!m) continue
    assert.ok(Number(m[1]) <= 100, `局部层级令牌不得 >= 100：${line.trim()}`)
  }
})
