import assert from 'node:assert/strict'
import test from 'node:test'

import {
  isUnresolvedCssVar,
  resolveCssVarColor,
  resolveStatusDotHex,
  resolveStatusDotToken,
  toneColorToken,
} from '../../components/office3d/officeCanvasColor.ts'

// 任务186/A97（6d P1-3①）：铭牌状态点的「白底白点」回归。
//
// 根因：Canvas2D 的 fillStyle 不认 CSS 变量。传 `var(--td-success-color)` 会被
// 静默忽略，画布保留上一个颜色（通常就是铭牌的白底），于是「工作中」的圆点
// 在白胶囊上完全不可见。这里钉死两个不变量：
//   1. 任何进入 Canvas2D 的状态色都必须是解析后的具体色值；
//   2. 解析环境缺失（Node / 无 getComputedStyle）时回落到中性灰，绝不回落到白。

test('CSS 变量色：非 var() 输入原样返回', () => {
  assert.equal(resolveCssVarColor('#123456'), '#123456')
  assert.equal(resolveCssVarColor('rgba(1,2,3,0.5)'), 'rgba(1,2,3,0.5)')
})

test('CSS 变量色：无 DOM 环境时回落中性灰而不是白', () => {
  const resolved = resolveCssVarColor('var(--td-success-color)')
  assert.equal(resolved, '#8b96a0')
  assert.notEqual(resolved.toLowerCase(), '#ffffff')
  assert.notEqual(resolved.toLowerCase(), '#fff')
})

test('CSS 变量色：空输入与畸形 var() 都回落中性灰', () => {
  assert.equal(resolveCssVarColor(''), '#8b96a0')
  assert.equal(resolveCssVarColor('var()'), '#8b96a0')
  assert.equal(resolveCssVarColor('var(noname)'), '#8b96a0')
})

test('气质令牌映射：四类状态各对应正确的 TDesign 令牌', () => {
  assert.equal(toneColorToken('working'), 'var(--td-success-color)')
  assert.equal(toneColorToken('pending_directive'), 'var(--td-warning-color)')
  assert.equal(toneColorToken('approval'), 'var(--td-warning-color)')
  assert.equal(toneColorToken('blocked'), 'var(--td-error-color)')
  assert.equal(toneColorToken('idle'), 'var(--td-text-color-placeholder)')
})

test('铭牌圆点：任何输入都不得返回未解析的 var()', () => {
  const cases = [
    { status: 'drafting' as const, pendingCount: 0 },
    { status: 'drafting' as const, pendingCount: 3 },
    { status: 'waiting_approval' as const, pendingCount: 0 },
    { status: 'idle' as const, pendingCount: 0 },
    { status: 'error' as const, pendingCount: 0 },
    { status: 'drafting' as const, pendingCount: 2, onlineState: 'offline' },
    { status: 'idle' as const, pendingCount: 0, onlineState: 'idle' },
  ]
  for (const input of cases) {
    const color = resolveStatusDotHex(input)
    assert.equal(isUnresolvedCssVar(color), false, `返回值仍是 CSS 变量: ${color}`)
    assert.ok(color.length > 0, '返回值不能为空串')
  }
})

test('铭牌圆点：同一种状态两次解析结果一致（不随调用顺序漂移）', () => {
  const input = { status: 'drafting' as const, pendingCount: 0 }
  assert.equal(resolveStatusDotHex(input), resolveStatusDotHex(input))
})

test('离线优先：offline 压过待批示，圆点回落浅灰而不是警示色', () => {
  // 无 DOM 环境下所有令牌都解析成同一个兜底灰，所以这条断言走令牌层
  // （resolveStatusDotToken），否则断言会「因为都一样而假通过」。
  const offlineToken = resolveStatusDotToken({
    status: 'drafting',
    pendingCount: 5,
    onlineState: 'offline',
  })
  const pendingToken = resolveStatusDotToken({ status: 'drafting', pendingCount: 5 })
  assert.equal(offlineToken, 'var(--td-text-color-placeholder)')
  assert.equal(pendingToken, 'var(--td-warning-color)')
  assert.notEqual(offlineToken, pendingToken, '离线必须有独立视觉，不能与在线待批示混同')
  // 解析层仍必须给出可用的具体色值。
  assert.equal(isUnresolvedCssVar(resolveStatusDotHex({ status: 'drafting', onlineState: 'offline' })), false)
})

test('待批示压过工作态：pending > 0 时令牌变成警示色而非成功绿', () => {
  const workingToken = resolveStatusDotToken({ status: 'drafting', pendingCount: 0 })
  const pendingToken = resolveStatusDotToken({ status: 'drafting', pendingCount: 1 })
  assert.equal(workingToken, 'var(--td-success-color)')
  assert.equal(pendingToken, 'var(--td-warning-color)')
  assert.notEqual(workingToken, pendingToken)
})

test('isUnresolvedCssVar：能识别裸 var() 与普通色值', () => {
  assert.equal(isUnresolvedCssVar('var(--td-brand-color)'), true)
  assert.equal(isUnresolvedCssVar('  var(--x)'), true)
  assert.equal(isUnresolvedCssVar('#abcdef'), false)
  assert.equal(isUnresolvedCssVar('rgb(1,2,3)'), false)
})
