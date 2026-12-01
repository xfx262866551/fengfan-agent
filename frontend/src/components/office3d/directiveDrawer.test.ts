import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

// 任务183/A94：抽屉/台账里**能脱离浏览器验证**的规则。
//
// 抽出来测的是三件容易出安全或体验问题的事：
//   1. 批量下发的目标集合必须去重、且不含发起人本人之外的重复；
//   2. 台账导出的查询串不能丢条件（丢条件 = 导出范围被悄悄放大）；
//   3. 日期边界必须覆盖整天（否则「按日期筛」会漏掉当天下午的记录）。

/** 与 EmployeeActivityDrawer 中 batchIds 相同的规则。 */
function resolveBatchTargets(primaryUserId: string, batchUserIds: string[] | undefined): string[] {
  const extras = (batchUserIds ?? []).filter((id) => id && id !== primaryUserId)
  return [primaryUserId, ...extras].filter(Boolean)
}

test('批量目标：去重主目标，空值被丢弃', () => {
  assert.deepEqual(resolveBatchTargets('u-1', ['u-1', 'u-2', 'u-3']), ['u-1', 'u-2', 'u-3'])
  assert.deepEqual(resolveBatchTargets('u-1', []), ['u-1'])
  assert.deepEqual(resolveBatchTargets('u-1', undefined), ['u-1'])
  assert.deepEqual(resolveBatchTargets('u-1', ['', 'u-2', '']), ['u-1', 'u-2'])
})

test('批量目标：单人场景不会变成空数组', () => {
  const targets = resolveBatchTargets('only-one', ['only-one'])
  assert.equal(targets.length, 1)
  assert.equal(targets[0], 'only-one')
})

/** 与 DirectiveAuditLedgerModal 相同的日期边界规则。 */
function toRfc3339(date: string, endOfDay: boolean): string {
  if (!date) return ''
  const iso = endOfDay ? `${date}T23:59:59` : `${date}T00:00:00`
  const parsed = new Date(iso)
  return Number.isFinite(parsed.getTime()) ? parsed.toISOString() : ''
}

test('台账日期边界：起始取当天 00:00:00，结束取 23:59:59', () => {
  const since = toRfc3339('2026-12-01', false)
  const until = toRfc3339('2026-12-01', true)
  assert.ok(since && until)
  const sinceDate = new Date(since)
  const untilDate = new Date(until)
  assert.equal(sinceDate.getHours(), 0)
  assert.equal(sinceDate.getMinutes(), 0)
  assert.equal(sinceDate.getSeconds(), 0)
  // 结束边界必须覆盖当天最后一秒，否则「只筛一天」会漏下午的记录。
  assert.ok(untilDate.getTime() - sinceDate.getTime() >= 24 * 3600 * 1000 - 1000)
})

test('台账日期边界：空值与非法值都返回空串（表示不限）', () => {
  assert.equal(toRfc3339('', false), '')
  assert.equal(toRfc3339('', true), '')
  assert.equal(toRfc3339('not-a-date', true), '')
})

/** 与台账一致：空筛选条件不能出现在 query 串里。 */
function buildQuery(filters: Record<string, unknown>): string {
  const parts: string[] = []
  for (const [key, value] of Object.entries(filters)) {
    if (value === undefined || value === null || value === '') continue
    parts.push(`${key}=${String(value)}`)
  }
  return parts.join('&')
}

test('台账查询串：空条件被省略，有值条件全部保留', () => {
  assert.equal(buildQuery({ sender_user_id: '', status: '', limit: 200 }), 'limit=200')
  const query = buildQuery({
    sender_user_id: 'u-1',
    target_user_id: 'u-2',
    status: 'replied',
    directive_type: 'urge',
    since: '2026-11-01T00:00:00.000Z',
    until: '2026-12-01T23:59:59.000Z',
  })
  // 六个条件一个都不能丢 —— 丢一个就是把导出范围悄悄放大。
  for (const fragment of [
    'sender_user_id=u-1',
    'target_user_id=u-2',
    'status=replied',
    'directive_type=urge',
    'since=2026-11-01',
    'until=2026-12-01',
  ]) {
    assert.ok(query.includes(fragment), `query 缺少 ${fragment}: ${query}`)
  }
})

test('AI 工位抽屉跳过人类 timeline/directives 请求并隐藏发令表单', () => {
  // 任务184/185 复核返工 P2-1：AI 工位 user_id 形如 ai:ai_agent:<id>，
  // 打人类 /timeline 会被后端 403 并写 rbac.access_denied 安全告警。
  const source = readFileSync(new URL('./EmployeeActivityDrawer.vue', import.meta.url), 'utf8')
  assert.match(source, /targetUserId\.startsWith\('ai:'\)/, 'must detect AI seat ids')
  assert.match(
    source,
    /if \(isAISeat\.value\) \{[\s\S]*?timelineLoading\.value = false/,
    'loadAll must short-circuit for AI seats',
  )
  assert.match(
    source,
    /!isAISeat\.value && \(authStore\.isCompanyAdmin \|\| authStore\.isDepartmentAdmin\)/,
    'directive form must be hidden for AI seats',
  )
  assert.match(source, /officeCollaboration\.drawer\.aiSeat\.notice/, 'must show read-only notice')
})
