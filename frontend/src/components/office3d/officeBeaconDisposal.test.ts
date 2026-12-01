import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

import { disposeBeaconObjects } from '../../components/office3d/officeBeaconDisposal.ts'

// 任务186/A97（6d P1-3②）：流光信标「第二次开始消失」的回归。
//
// 缺陷原貌：playBeacon() 结束时把 group 里每个子对象的 geometry 都 dispose。
// 但拖尾几何是模块级共享的——第一条信标播完就释放了它，之后每一条流光都
// 用着已释放的几何。这里用「连续播 3 次」直接把这条规则钉死。

function fakeGeometry() {
  let disposed = 0
  return {
    disposed: () => disposed,
    dispose() {
      disposed += 1
    },
  }
}

function fakeMaterial() {
  let disposed = 0
  return {
    disposed: () => disposed,
    dispose() {
      disposed += 1
    },
  }
}

test('连续 3 次流光：共享拖尾几何始终不被释放，独享材质每次都释放', () => {
  const beaconGeometry = fakeGeometry()
  const trailGeometry = fakeGeometry()
  const shared = new Set<{ dispose: () => void }>([beaconGeometry, trailGeometry])

  for (let round = 1; round <= 3; round += 1) {
    const coreMaterial = fakeMaterial()
    const trailMaterial = fakeMaterial()
    // 每条信标的结构：核心球（共享几何 + 独享材质）+ 拖尾（共享几何 + 独享材质）。
    disposeBeaconObjects(
      [
        { geometry: beaconGeometry, material: coreMaterial },
        { geometry: trailGeometry, material: trailMaterial },
      ],
      shared,
    )
    assert.equal(coreMaterial.disposed(), 1, `第 ${round} 次：核心材质必须释放`)
    assert.equal(trailMaterial.disposed(), 1, `第 ${round} 次：拖尾材质必须释放`)
    // 关键断言：共享几何一次都不能被释放。
    assert.equal(beaconGeometry.disposed(), 0, `第 ${round} 次：共享核心几何被误释放`)
    assert.equal(trailGeometry.disposed(), 0, `第 ${round} 次：共享拖尾几何被误释放`)
  }

  // 三次播完，共享几何仍可用（模拟 attributes.position 存在）。
  assert.equal(trailGeometry.disposed(), 0)
})

test('信标独享几何（若将来改成 clone）会正常释放', () => {
  const sharedTrail = fakeGeometry()
  const shared = new Set<{ dispose: () => void }>([sharedTrail])
  const clonedGeometry = fakeGeometry() // 不在共享集合里
  const material = fakeMaterial()

  disposeBeaconObjects([{ geometry: clonedGeometry, material }], shared)
  assert.equal(clonedGeometry.disposed(), 1, '不在共享集合里的几何必须释放')
  assert.equal(sharedTrail.disposed(), 0, '共享几何不受影响')
})

test('缺失几何/材质不抛错（防御性）', () => {
  const shared = new Set<{ dispose: () => void }>()
  assert.doesNotThrow(() =>
    disposeBeaconObjects([{ geometry: null, material: null }, {}], shared),
  )
})

test('OfficeScene 源码：流光清理不再对子对象裸调 geometry.dispose()', () => {
  // 结构守卫：这条缺陷的根因是「结束清理时遍历 group.children 全量 dispose」。
  // 现在必须统一走 disposeBeaconObjects 并声明共享几何集合。
  const source = readFileSync(new URL('./OfficeScene.ts', import.meta.url), 'utf8')
  assert.match(source, /disposeBeaconObjects\(/, '必须复用统一的信标释放函数')
  assert.match(source, /sharedGeometries/, '必须显式声明共享几何集合')
  assert.doesNotMatch(
    source,
    /group\.children\.forEach/,
    '不得再对信标 group 子对象做无条件 dispose',
  )
  // 共享几何必须在场景 dispose 时才释放。
  assert.match(source, /trailGeometry\.dispose\(\)/, '整场景 dispose 仍要释放共享几何')
})
