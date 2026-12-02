import assert from 'node:assert/strict'
import test from 'node:test'

// 任务191/A102 定点返工（P1-C）：`/` 的扁平可选序列。
//
// 复核要求在 :18080 真机"敲 / 能看到按角色过滤的业务动作分组并点击预填成功"，
// 实测还暴露出一个更隐蔽的问题：业务动作渲染进了菜单，却不在键盘导航用的
// 扁平序列里 —— ↑↓ 只在模板间跳、回车永远选不到动作。
//
// 这个测试锁住"菜单渲染顺序 == 键盘序列顺序"，两者由同一份实现产出。

import {
  actionToSlashTemplate,
  buildSlashSelectables,
  filterBusinessActions,
  type BusinessActionLabels,
} from './slashBusinessActions.ts'
import { BUSINESS_ACTIONS, visibleBusinessActions } from './assistantMentions.ts'

const labels: BusinessActionLabels = {
  label: (action) => action.fallbackLabel,
  description: (action) => action.fallbackPrompt,
}

const identity = {
  isCompanyAdmin: false,
  isDepartmentAdmin: false,
  hasRole: (role: string) => role === 'viewer',
}

test('扁平序列里业务动作排在模板之前（与菜单渲染一致）', () => {
  const actions = visibleBusinessActions(identity as any)
  const templates = [
    { id: 'tpl-1', title: '周报', body: '写周报', scope: 'personal', variables: ['周期'] },
  ]
  const flat = buildSlashSelectables(actions, labels, templates)

  assert.equal(flat.length, actions.length + templates.length)
  // 前 N 条全是动作，且 id 带 action: 前缀。
  for (let i = 0; i < actions.length; i++) {
    assert.equal(flat[i].id, `action:${actions[i].key}`, `第 ${i} 条应是动作 ${actions[i].key}`)
  }
  assert.equal(flat[actions.length].id, 'tpl-1', '动作之后才是模板')
})

test('动作转换保留引导词与零变量（不会被当成填空模板）', () => {
  const action = BUSINESS_ACTIONS.find((a) => a.key === 'office.presence')!
  const tpl = actionToSlashTemplate(action, labels)
  assert.equal(tpl.id, 'action:office.presence')
  assert.equal(tpl.title, action.fallbackLabel)
  assert.equal(tpl.body, action.fallbackPrompt)
  assert.deepEqual(Array.from(tpl.variables), [], '动作没有 {{变量}}，应直接预填')
  assert.equal(tpl.scope, 'personal')
})

test('0 模板时扁平序列仍非空（业务动作可用键盘选中）', () => {
  const actions = visibleBusinessActions(identity as any)
  assert.ok(actions.length > 0, '前置：viewer 至少能看到一条动作')
  const flat = buildSlashSelectables(actions, labels, [])
  assert.equal(flat.length, actions.length)
  assert.ok(flat.every((item) => item.id.startsWith('action:')), '0 模板时全是动作')
})

test('关键词过滤对动作名字与描述都生效', () => {
  const actions = visibleBusinessActions({
    isCompanyAdmin: true, isDepartmentAdmin: false, hasRole: () => true,
  } as any)
  const byLabel = filterBusinessActions(actions, '批示', labels)
  assert.ok(byLabel.some((a) => a.key === 'office.directive'), '按名字应能搜到')

  const byDesc = filterBusinessActions(actions, '运营', labels)
  assert.ok(byDesc.every((a) => {
    const hay = `${labels.label(a)} ${labels.description(a)}`.toLowerCase()
    return hay.includes('运营')
  }), '过滤结果必须真的命中关键词')

  const none = filterBusinessActions(actions, '绝对不存在的词', labels)
  assert.equal(none.length, 0)
})

test('空关键词不过滤（数量与可见动作一致）', () => {
  const actions = visibleBusinessActions(identity as any)
  for (const query of ['', '   ']) {
    assert.equal(filterBusinessActions(actions, query, labels).length, actions.length)
  }
})

test('扁平序列的 id 唯一（hover 用 id 反查索引，重复会跳错行）', () => {
  const actions = visibleBusinessActions({
    isCompanyAdmin: true, isDepartmentAdmin: false, hasRole: () => true,
  } as any)
  const templates = [
    { id: 'tpl-a', title: 'A', body: 'a', scope: 'company', variables: [] },
    { id: 'tpl-b', title: 'B', body: 'b', scope: 'personal', variables: [] },
  ]
  const ids = buildSlashSelectables(actions, labels, templates).map((i) => i.id)
  assert.equal(new Set(ids).size, ids.length, 'id 必须唯一')
  // 动作 id 与模板 id 不会撞车（前缀隔离）。
  assert.ok(ids.filter((id) => id.startsWith('action:')).length === actions.length)
})
