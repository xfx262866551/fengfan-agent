import assert from 'node:assert/strict'
import test from 'node:test'

import { matchMember, stableHash } from '../../components/office3d/officeSceneModel.ts'

// 任务182/A93④：「查找员工」搜索必须能按姓名/部门/状态定位到唯一工位，
// 并且同一关键词每次返回同一顺序（决定镜头聚焦谁）。
//
// 这是「点搜索框 → 镜头飞过去」这条交互里唯一能在单测里钉的部分：
// 相机飞行本身要 WebGL，这里验的是**选中谁**。

const DIRECTORY = [
  { user_id: 'u-zhang', user_name: '张伟', dept_name: '财务部', screen_badge: '待验收' },
  { user_id: 'u-li', user_name: '李娜', dept_name: '财务部', screen_badge: '起草公文中' },
  { user_id: 'u-wang', user_name: '王强', dept_name: '市场部', screen_badge: '检索知识库' },
  { user_id: 'u-zhao', user_name: '赵敏', dept_name: '市场部', screen_badge: '待验收' },
  { user_id: 'u-chen', user_name: '陈晨', dept_name: '技术部', screen_badge: '空闲待命' },
]

/** 模拟 HUD 的搜索：过滤后取前 N，作为镜头聚焦候选。 */
function search(keyword: string, limit = 6) {
  const trimmed = keyword.trim()
  if (!trimmed) return []
  return DIRECTORY.filter((m) => matchMember(m, trimmed)).slice(0, limit)
}

test('查找员工：按姓名唯一定位', () => {
  const hits = search('王强')
  assert.equal(hits.length, 1)
  assert.equal(hits[0]?.user_id, 'u-wang')
})

test('查找员工：按部门返回该部门全部成员', () => {
  const hits = search('财务部')
  assert.deepEqual(
    hits.map((m) => m.user_id),
    ['u-zhang', 'u-li'],
  )
})

test('查找员工：按状态跨部门聚合', () => {
  const hits = search('待验收')
  assert.deepEqual(
    hits.map((m) => m.user_id),
    ['u-zhang', 'u-zhao'],
  )
})

test('查找员工：空关键词与无匹配都返回空（不能误把全员当命中）', () => {
  assert.deepEqual(search(''), [])
  assert.deepEqual(search('    '), [])
  assert.deepEqual(search('不存在的名字'), [])
})

test('查找员工：结果顺序稳定（同一关键词每次聚焦同一人）', () => {
  const first = search('财务').map((m) => m.user_id)
  const second = search('财务').map((m) => m.user_id)
  assert.deepEqual(first, second)
})

test('查找员工：结果数受上限约束，避免盖住办公室画面', () => {
  const many = Array.from({ length: 20 }, (_, i) => ({
    user_id: `u-${i}`,
    user_name: `员工${i}`,
    dept_name: '研发部',
    screen_badge: '检索知识库',
  }))
  const filtered = many.filter((m) => matchMember(m, '研发部')).slice(0, 6)
  assert.equal(filtered.length, 6)
})

test('稳定哈希：搜索聚焦用的 id 在同一人身上恒定', () => {
  // 造型与聚焦都依赖稳定 id 语义；抖动一次就会"点 A 飞到 B"。
  assert.equal(stableHash('u-zhang'), stableHash('u-zhang'))
})
