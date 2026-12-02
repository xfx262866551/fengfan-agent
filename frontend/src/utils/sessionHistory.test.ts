import assert from 'node:assert/strict'
import test from 'node:test'

// 任务191/A102（决策 3）：会话历史纯逻辑。
//
// 覆盖四件事：
//  1. 置顶优先（内部按 pinned_at 倒序）；
//  2. 日期分组固定顺序、空组不出现；
//  3. 导出只含 role/content，**不含内部标识**，且文件名防目录穿越；
//  4. 标题规整拒绝空值并把换行压平（防注入到列表渲染）。

import {
  bucketOf,
  filterSessionHistory,
  groupSessionHistory,
  normalizeSessionTitle,
  sessionExportFileName,
  sessionToJSON,
  sessionToMarkdown,
  sortSessionHistory,
  toHistoryItems,
  topSessionHistory,
} from './sessionHistory.ts'

const NOW = new Date('2026-12-02T12:00:00+09:00')
const iso = (daysAgo: number) =>
  new Date(NOW.getTime() - daysAgo * 24 * 60 * 60 * 1000).toISOString()

test('置顶优先，且置顶内部按 pinned_at 倒序', () => {
  const items = [
    { id: 'a', updated_at: iso(0) },
    { id: 'p-old', is_pinned: true, pinned_at: iso(10), updated_at: iso(10) },
    { id: 'b', updated_at: iso(1) },
    { id: 'p-new', is_pinned: true, pinned_at: iso(1), updated_at: iso(20) },
  ]
  const sorted = sortSessionHistory(items)
  assert.deepEqual(
    sorted.map((i) => i.id),
    ['p-new', 'p-old', 'a', 'b'],
    '置顶在前且新的置顶更靠前，其余按更新时间倒序',
  )
})

test('日期分组：固定顺序且空组不出现', () => {
  const items = [
    { id: 'today', updated_at: iso(0) },
    { id: 'yesterday', updated_at: iso(1) },
    { id: 'week', updated_at: iso(3) },
    { id: 'month', updated_at: iso(20) },
    { id: 'old', updated_at: iso(90) },
  ]
  const groups = groupSessionHistory(items, NOW)
  assert.deepEqual(
    groups.map((g) => g.bucket),
    ['today', 'yesterday', 'last7Days', 'last30Days', 'earlier'],
    '空组（如 pinned）不应出现',
  )
  assert.deepEqual(groups[0].items.map((i) => i.id), ['today'])
})

test('日期分组：置顶单独成组且排在最前', () => {
  const items = [
    { id: 'today', updated_at: iso(0) },
    { id: 'pinned', is_pinned: true, pinned_at: iso(5), updated_at: iso(5) },
  ]
  const groups = groupSessionHistory(items, NOW)
  assert.equal(groups[0].bucket, 'pinned')
  assert.deepEqual(groups[0].items.map((i) => i.id), ['pinned'])
})

test('bucketOf 边界：今天/昨天/7 天/30 天/更早', () => {
  assert.equal(bucketOf({ id: 'x', updated_at: iso(0) }, NOW), 'today')
  assert.equal(bucketOf({ id: 'x', updated_at: iso(1) }, NOW), 'yesterday')
  assert.equal(bucketOf({ id: 'x', updated_at: iso(6) }, NOW), 'last7Days')
  assert.equal(bucketOf({ id: 'x', updated_at: iso(29) }, NOW), 'last30Days')
  assert.equal(bucketOf({ id: 'x', updated_at: iso(60) }, NOW), 'earlier')
  // 无时间戳按"更早"（不崩）。
  assert.equal(bucketOf({ id: 'x' }, NOW), 'earlier')
})

test('个人控制台取置顶优先前 4 条', () => {
  const items = [
    { id: 'r1', updated_at: iso(0) },
    { id: 'r2', updated_at: iso(1) },
    { id: 'r3', updated_at: iso(2) },
    { id: 'r4', updated_at: iso(3) },
    { id: 'r5', updated_at: iso(4) },
    { id: 'pin', is_pinned: true, pinned_at: iso(9), updated_at: iso(9) },
  ]
  const top = topSessionHistory(items, 4)
  assert.equal(top.length, 4)
  assert.equal(top[0].id, 'pin', '置顶必须占第一席')
  assert.deepEqual(top.slice(1).map((i) => i.id), ['r1', 'r2', 'r3'])
})

test('关键词过滤只匹配标题，大小写不敏感', () => {
  const items = [
    { id: '1', title: '年度预算 Q4' },
    { id: '2', title: 'Annual Budget' },
    { id: '3', title: '无关会话' },
  ]
  assert.deepEqual(filterSessionHistory(items, '预算').map((i) => i.id), ['1'])
  assert.deepEqual(filterSessionHistory(items, 'budget').map((i) => i.id), ['2'])
  assert.equal(filterSessionHistory(items, '').length, 3, '空关键词不过滤')
})

test('导出的 Markdown 只含角色与正文，不含内部标识', () => {
  const md = sessionToMarkdown('季度复盘', [
    { role: 'user', content: '帮我总结一下', created_at: iso(0) },
    { role: 'assistant', content: '好的，总体结论是…' },
  ])
  assert.match(md, /^# 季度复盘/m)
  assert.match(md, /## user/)
  assert.match(md, /帮我总结一下/)
  assert.match(md, /## assistant/)
  // 负对照：不得出现内部标识字段名。
  for (const forbidden of ['tenant_id', 'session_id', 'model_id', 'agent_id']) {
    assert.ok(!md.includes(forbidden), `导出不得含 ${forbidden}`)
  }
})

test('导出的 JSON 与 Markdown 同源同字段', () => {
  const messages = [
    { role: 'user', content: '你好', created_at: iso(1) },
    { role: 'assistant', content: '您好' },
  ]
  const parsed = JSON.parse(sessionToJSON('测试会话', messages))
  assert.equal(parsed.title, '测试会话')
  assert.equal(parsed.messages.length, 2)
  assert.deepEqual(Object.keys(parsed.messages[0]).sort(), ['content', 'created_at', 'role'])
  assert.deepEqual(Object.keys(parsed.messages[1]).sort(), ['content', 'role'])
})

test('导出文件名去掉路径分隔符与 Windows 非法字符（防目录穿越）', () => {
  assert.equal(sessionExportFileName('../../etc/passwd', 'md'), '.._.._etc_passwd.md')
  assert.ok(!sessionExportFileName('a/b\\c:d*e?f"g<h>i|j', 'json').includes('/'))
  assert.ok(!sessionExportFileName('a/b\\c', 'md').includes('\\'))
  // 全是分隔符时会被替换成下划线——这是安全的（落在当前下载目录），
  // 断言的重点是"没有路径分隔符残留"，而不是名字好看。
  const allSlashes = sessionExportFileName('///', 'md')
  assert.ok(!allSlashes.includes('/'), '不得残留路径分隔符')
  assert.ok(allSlashes.endsWith('.md'))
  // 空标题回落到 session。
  assert.equal(sessionExportFileName('', 'md'), 'session.md')
  // 结尾的点要去掉（Windows 会静默丢弃）。
  assert.equal(sessionExportFileName('abc...', 'md'), 'abc.md')
})

test('标题规整：压平换行、去空白、限长、空值返回空串', () => {
  assert.equal(normalizeSessionTitle('  季度  复盘  '), '季度  复盘')
  assert.equal(normalizeSessionTitle('a\nb\tc'), 'a b c', '换行/制表必须压成空格')
  assert.equal(normalizeSessionTitle(''), '')
  assert.equal(normalizeSessionTitle(null), '')
  assert.equal(normalizeSessionTitle('x'.repeat(300)).length, 255)
})

test('toHistoryItems 容错：空/非法输入返回空数组', () => {
  assert.deepEqual(toHistoryItems(null), [])
  assert.deepEqual(toHistoryItems(undefined), [])
  const mapped = toHistoryItems([
    { id: 's1', kind: '', title: 't', created_at: iso(1), updated_at: iso(0), is_pinned: true },
  ] as any)
  assert.equal(mapped[0].is_pinned, true)
  assert.equal(mapped[0].id, 's1')
})
