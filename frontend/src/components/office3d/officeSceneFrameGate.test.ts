/**
 * 任务193/A104 返工 P1-2：暂停 3D 渲染的帧门控。
 *
 * 断言的是两条不变量（也是"暂停真的生效"的唯一可观测证据）：
 *   1. 暂停期间**一帧都不画**（render=false）；
 *   2. 恢复后**不跳帧**——第一帧只重置时钟基准，动画从头接着走。
 */
import assert from 'node:assert/strict'
import test from 'node:test'

import { createFrameGate } from './officeSceneFrameGate.ts'

test('暂停期间不渲染任何一帧', () => {
  const gate = createFrameGate(() => 0)
  // 未暂停时正常渲染。
  assert.deepEqual(gate.beginFrame(), { render: true, resetOnly: false })

  gate.setPaused(true)
  assert.equal(gate.isPaused(), true)
  // 连续 5 帧都必须跳过 renderer.render。
  for (let i = 0; i < 5; i += 1) {
    assert.deepEqual(gate.beginFrame(), { render: false, resetOnly: false })
  }
})

test('恢复后首帧只重置基准、不推进动画，第二帧才正常渲染', () => {
  const gate = createFrameGate(() => 0)
  gate.setPaused(true)
  gate.beginFrame()
  gate.setPaused(false)
  assert.equal(gate.isPaused(), false)

  // 恢复后的第一帧：不下发渲染，只吃掉这段时间作基准（防动画瞬移）。
  assert.deepEqual(gate.beginFrame(), { render: false, resetOnly: true })
  // 第二帧起正常。
  assert.deepEqual(gate.beginFrame(), { render: true, resetOnly: false })
  assert.deepEqual(gate.beginFrame(), { render: true, resetOnly: false })
})

test('重复设置同一状态不产生多余的重置帧', () => {
  const gate = createFrameGate(() => 0)
  gate.setPaused(false) // 本来就没暂停
  assert.deepEqual(gate.beginFrame(), { render: true, resetOnly: false })

  gate.setPaused(true)
  gate.setPaused(true) // 重复
  assert.deepEqual(gate.beginFrame(), { render: false, resetOnly: false })

  gate.setPaused(false)
  gate.setPaused(false) // 重复不应该叠加两次重置
  assert.deepEqual(gate.beginFrame(), { render: false, resetOnly: true })
  assert.deepEqual(gate.beginFrame(), { render: true, resetOnly: false })
})
