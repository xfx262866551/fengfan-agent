import assert from 'node:assert/strict'
import test from 'node:test'

// 任务191/A102 复核返工（P1-6）：`@` 按权提及 与 `/` 业务动作的权限过滤。
//
// 重点不是"能不能列出来"，而是**无权项必须消失**：
//  - 跨部门同事不可见（与后端「对真人发令 403」一致）；
//  - `unassigned` 谁都不见；
//  - 低角色看不到高角色动作；
//  - 候选里不含任何正文（白名单字段只有 id/name/kind/detail）。

import {
  BUSINESS_ACTIONS,
  canSeeAISeat,
  canSeeColleague,
  filterMentionsByQuery,
  isActionVisible,
  selectAllowedMentions,
  visibleBusinessActions,
  type MentionCandidate,
  type MentionIdentity,
} from './assistantMentions.ts'

// ---------- @ 提及 ----------

test('无权候选与空 id 候选被过滤，允许项保留', () => {
  const raw: MentionCandidate[] = [
    { id: 'kb-1', name: '公司制度库', kind: 'knowledgeBase', allowed: true },
    { id: 'kb-2', name: '别人的私人库', kind: 'knowledgeBase', allowed: false },
    { id: '', name: '空 id', kind: 'file', allowed: true },
    { id: 'kb-1', name: '重复', kind: 'knowledgeBase', allowed: true },
    null as any,
  ]
  const got = selectAllowedMentions(raw)
  assert.deepEqual(got.map((m) => m.id), ['kb-1'])
  assert.equal(got[0].allowed, true)
})

test('同 id 不同 kind 视为不同候选（不互相吞掉）', () => {
  const got = selectAllowedMentions([
    { id: 'x', name: 'X', kind: 'knowledgeBase', allowed: true },
    { id: 'x', name: 'X', kind: 'file', allowed: true },
  ])
  assert.equal(got.length, 2)
})

test('关键词过滤匹配名字与 detail，大小写不敏感', () => {
  const items: MentionCandidate[] = [
    { id: '1', name: '研发部', kind: 'colleague', allowed: true, detail: '后端工程师' },
    { id: '2', name: '市场部', kind: 'colleague', allowed: true, detail: 'Brand Manager' },
  ]
  assert.deepEqual(filterMentionsByQuery(items, '研发').map((m) => m.id), ['1'])
  assert.deepEqual(filterMentionsByQuery(items, 'brand').map((m) => m.id), ['2'])
  assert.equal(filterMentionsByQuery(items, '').length, 2)
})

test('同事可见性：公司管理员全公司、部门管理员/员工仅本部门、跨部门一律不可见', () => {
  const companyAdmin: MentionIdentity = {
    isCompanyAdmin: true, isDepartmentAdmin: false, callerTenantId: 1, officeScope: 'company',
  }
  const deptAdmin: MentionIdentity = {
    isCompanyAdmin: false, isDepartmentAdmin: true, callerTenantId: 11, officeScope: 'department',
  }
  const employee: MentionIdentity = {
    isCompanyAdmin: false, isDepartmentAdmin: false, callerTenantId: 11, officeScope: 'department_peer',
  }
  const unassigned: MentionIdentity = {
    isCompanyAdmin: false, isDepartmentAdmin: false, callerTenantId: 11, officeScope: 'unassigned',
  }

  assert.equal(canSeeColleague(companyAdmin, 11), true)
  assert.equal(canSeeColleague(companyAdmin, 12), true, '公司管理员可见任意部门')

  assert.equal(canSeeColleague(deptAdmin, 11), true)
  assert.equal(canSeeColleague(deptAdmin, 12), false, '部门管理员不得跨部门')

  // 决策 1 方案 A：员工能看本部门同僚（不是只能看自己）。
  assert.equal(canSeeColleague(employee, 11), true, '员工可见本部门同僚')
  assert.equal(canSeeColleague(employee, 12), false, '员工不得跨部门')

  // 无部门：谁都看不到。
  assert.equal(canSeeColleague(unassigned, 11), false, 'unassigned 不得看到任何同事')

  // 0 租户无效。
  assert.equal(canSeeColleague(companyAdmin, 0), false)
})

test('共享 AI 工位与同事同口径', () => {
  const employee: MentionIdentity = {
    isCompanyAdmin: false, isDepartmentAdmin: false, callerTenantId: 11, officeScope: 'department_peer',
  }
  assert.equal(canSeeAISeat(employee, 11), true, '员工可见本部门共享 AI 工位')
  assert.equal(canSeeAISeat(employee, 12), false)
})

// ---------- / 业务动作 ----------

test('业务动作按角色过滤：低角色看不到高角色动作', () => {
  const viewer = {
    isCompanyAdmin: false,
    isDepartmentAdmin: false,
    hasRole: (r: string) => r === 'viewer',
  }
  const contributor = {
    isCompanyAdmin: false,
    isDepartmentAdmin: false,
    hasRole: (r: string) => r === 'viewer' || r === 'contributor',
  }
  const auditor = {
    isCompanyAdmin: false,
    isDepartmentAdmin: false,
    role: 'auditor',
    hasRole: (r: string) => r === 'viewer' || r === 'auditor',
  }
  const admin = {
    isCompanyAdmin: false,
    isDepartmentAdmin: false,
    hasRole: (r: string) => r === 'viewer' || r === 'contributor' || r === 'admin',
  }
  const deptAdmin = {
    isCompanyAdmin: false,
    isDepartmentAdmin: true,
    hasRole: (r: string) => r === 'viewer' || r === 'contributor' || r === 'admin',
  }
  const companyAdmin = {
    isCompanyAdmin: true,
    isDepartmentAdmin: false,
    hasRole: (r: string) => true,
  }

  const viewerKeys = visibleBusinessActions(viewer as any).map((a) => a.key)
  assert.ok(!viewerKeys.includes('docs.submit'), '只读 viewer 不得看到起草提交公文')
  assert.ok(!viewerKeys.includes('audit.trail'), 'viewer 不得看到审计日志')
  assert.ok(!viewerKeys.includes('office.directive'), 'viewer 不得看到发令动作')
  assert.ok(!viewerKeys.includes('ops.overview'), 'viewer 不得看到运营统计')

  const contributorKeys = visibleBusinessActions(contributor as any).map((a) => a.key)
  assert.ok(contributorKeys.includes('docs.submit'), 'contributor 员工可起草公文')
  assert.ok(!contributorKeys.includes('audit.trail'), 'contributor 不得看到审计日志')

  const auditorKeys = visibleBusinessActions(auditor as any).map((a) => a.key)
  assert.ok(auditorKeys.includes('audit.trail'), 'auditor 审计员可查审计日志')
  assert.ok(!auditorKeys.includes('docs.submit'), 'auditor 不得起草公文')

  const adminKeys = visibleBusinessActions(admin as any).map((a) => a.key)
  assert.ok(adminKeys.includes('office.directive'), '管理员可发令')
  assert.ok(!adminKeys.includes('ops.overview'), '普通 admin 不是部门管理员')

  const deptKeys = visibleBusinessActions(deptAdmin as any).map((a) => a.key)
  assert.ok(deptKeys.includes('ops.overview'), '部门管理员可看运营统计')

  const companyKeys = visibleBusinessActions(companyAdmin as any).map((a) => a.key)
  assert.equal(companyKeys.length, BUSINESS_ACTIONS.length, '公司管理员可见全部动作')
})

test('动作目录不为空且 key 唯一', () => {
  assert.ok(BUSINESS_ACTIONS.length > 0)
  const keys = new Set(BUSINESS_ACTIONS.map((a) => a.key))
  assert.equal(keys.size, BUSINESS_ACTIONS.length, '动作 key 必须唯一')
})

test('每个动作都提供 i18n 键与兜底文案（灰度期可见）', () => {
  for (const action of BUSINESS_ACTIONS) {
    assert.ok(action.labelKey.includes('.'), `${action.key} 需要 i18n labelKey`)
    assert.ok(action.promptKey.includes('.'), `${action.key} 需要 i18n promptKey`)
    assert.ok(action.fallbackLabel.length > 0)
    assert.ok(action.fallbackPrompt.length > 0)
  }
})

test('isActionVisible 的角色阶梯：viewer < admin < deptAdmin < companyAdmin', () => {
  const action = (minRole: string) => ({ ...BUSINESS_ACTIONS[0], minRole: minRole as any })
  const viewer = { isCompanyAdmin: false, isDepartmentAdmin: false, hasRole: (r: string) => r === 'viewer' }
  const none = { isCompanyAdmin: false, isDepartmentAdmin: false, hasRole: () => false }

  assert.equal(isActionVisible(action('viewer') as any, viewer as any), true)
  assert.equal(isActionVisible(action('admin') as any, viewer as any), false)
  assert.equal(isActionVisible(action('deptAdmin') as any, viewer as any), false)
  assert.equal(isActionVisible(action('companyAdmin') as any, viewer as any), false)
  // 完全无角色者连 viewer 级都看不到。
  assert.equal(isActionVisible(action('viewer') as any, none as any), false)
})

test('候选与动作的文案中不含任何正文类字段', () => {
  // 白名单纪律：候选结构只有 id/name/kind/detail/allowed；
  // 动作只有标签与引导词。这里以"字段名黑名单"做结构断言。
  const forbidden = ['prompt_text', 'content', 'answer', 'body', 'path', 'file_path', 'kb_name']
  const sampleMention: MentionCandidate = {
    id: 'a', name: 'b', kind: 'colleague', allowed: true,
  }
  for (const key of Object.keys(sampleMention)) {
    assert.ok(!forbidden.includes(key), `提及候选不得含 ${key}`)
  }
  for (const action of BUSINESS_ACTIONS) {
    for (const key of Object.keys(action)) {
      assert.ok(!forbidden.includes(key), `业务动作不得含 ${key}`)
    }
  }
})

// 任务192/A103：每个业务动作都必须指向一个真实存在的后端操作 ID。
// 前后端目录错位会造成「菜单看得见、点下去助手说不知道这个操作」，
// 这是本轮把后端 11 组 @x-agent 补齐后必须锁住的接线。
test('每个业务动作都有 operationId 且形如 domain.verb', () => {
  const pattern = /^[a-z][a-z_]*\.[a-z][a-z_]*$/
  for (const action of BUSINESS_ACTIONS) {
    assert.ok(action.operationId, `${action.key} 缺少 operationId`)
    assert.match(action.operationId, pattern, `${action.key} 的 operationId 形状不对`)
  }
})

test('operationId 不重复（一个动作对应一个操作）', () => {
  const ids = BUSINESS_ACTIONS.map((a) => a.operationId)
  assert.equal(new Set(ids).size, ids.length, 'operationId 必须唯一')
})
