import assert from 'node:assert/strict'
import test from 'node:test'

// 任务191/A102 定点返工（P1-B）：办公室白名单字段必须真的被序列化发出。
//
// 上一轮 `office*` 只存在于本地 store，`toPageContextPayload` 从未映射它们，
// 后端 `types.PageContext` 也不认这些键——"页面上下文"在办公室页面上是
// 一句空话。这里正面锁住序列化结果，并反向锁住"零原文"。

import {
  buildPageContextPayload,
  pageContextKey,
  type AssistablePageContext,
} from './assistantPageContextPayload.ts'

test('办公室白名单字段全部被序列化发出', () => {
  const payload = buildPageContextPayload({
    page: 'office_collaboration',
    section: '3d',
    officeViewMode: '3d',
    officeCampusView: 'department',
    officeDeptTenantId: 11,
    officeDeptName: '研发部',
    officeSeatUserId: 'u-lisi',
    officeSeatName: '李四',
    officeSeatKind: 'human',
  })
  assert.equal(payload.page, 'office_collaboration')
  assert.equal(payload.section, '3d', '数字开头的段名必须原样发出')
  assert.equal(payload.office_view_mode, '3d')
  assert.equal(payload.office_campus_view, 'department')
  assert.equal(payload.office_dept_tenant_id, 11)
  assert.equal(payload.office_dept_name, '研发部')
  assert.equal(payload.office_seat_user_id, 'u-lisi')
  assert.equal(payload.office_seat_name, '李四')
  assert.equal(payload.office_seat_kind, 'human')
})

test('未发布 section 时不发 section（page 必填才带）', () => {
  const payload = buildPageContextPayload({ section: 'tools' })
  assert.equal(payload.page, undefined)
  assert.equal(payload.section, undefined, '没有 page 的 section 无意义，不应发出')
})

test('office_dept_tenant_id 只在有限数字时发出', () => {
  assert.equal(buildPageContextPayload({ officeDeptTenantId: Number.NaN }).office_dept_tenant_id, undefined)
  assert.equal(buildPageContextPayload({ officeDeptTenantId: Infinity }).office_dept_tenant_id, undefined)
  assert.equal(buildPageContextPayload({ officeDeptTenantId: 0 }).office_dept_tenant_id, 0,
    '0 是合法的"公司总览"，不能被当成缺省丢掉')
  assert.equal(
    buildPageContextPayload({ officeDeptTenantId: '11' as unknown as number }).office_dept_tenant_id,
    undefined,
    '字符串不得冒充数字',
  )
})

test('空字符串字段不发出（避免空属性）', () => {
  const payload = buildPageContextPayload({
    page: 'office_collaboration',
    officeViewMode: '' as any,
    officeDeptName: '',
    officeSeatName: '',
  })
  assert.equal(payload.office_view_mode, undefined)
  assert.equal(payload.office_dept_name, undefined)
  assert.equal(payload.office_seat_name, undefined)
})

test('会话与消息必须成对：只有 message_id 时不发 session_id', () => {
  assert.equal(buildPageContextPayload({ messageId: 'm-1' }).session_id, undefined)
  assert.equal(buildPageContextPayload({ chatSessionId: 's-1' }).message_id, undefined)
  const both = buildPageContextPayload({ chatSessionId: 's-1', messageId: 'm-1' })
  assert.equal(both.session_id, 's-1')
  assert.equal(both.message_id, 'm-1')
})

test('零原文：序列化结果只含白名单键', () => {
  const payload = buildPageContextPayload({
    page: 'office_collaboration',
    officeViewMode: '2d',
    officeDeptName: '市场部',
    officeSeatName: '王五',
    officeSeatKind: 'ai_agent',
  })
  const forbidden = [
    'prompt', 'prompt_text', 'answer', 'content', 'body', 'text',
    'file_name', 'file_path', 'path', 'kb_name', 'knowledge_base_name',
    'folder', 'folder_path',
  ]
  for (const key of Object.keys(payload)) {
    assert.ok(!forbidden.includes(key), `序列化结果不得含 ${key}`)
  }
})

test('wikiIssueIds 复制而非引用（调用方后续改动不影响已构造载荷）', () => {
  const ids = ['i-1', 'i-2']
  const payload = buildPageContextPayload({ page: 'wiki', wikiSlug: 'home', wikiIssueIds: ids })
  assert.deepEqual(payload.wiki_issue_ids, ['i-1', 'i-2'])
  ids.push('i-3')
  assert.deepEqual(payload.wiki_issue_ids, ['i-1', 'i-2'], '必须拷贝')
})

test('pageContextKey 把办公室字段纳入（换工位使「已忽略」失效）', () => {
  const base: AssistablePageContext = {
    page: 'office_collaboration',
    officeViewMode: '3d',
    officeCampusView: 'department',
    officeDeptTenantId: 11,
    officeSeatUserId: 'u-lisi',
    officeSeatKind: 'human',
  }
  const key = pageContextKey(base)
  assert.notEqual(key, pageContextKey({ ...base, officeSeatUserId: 'u-wangwu' }), '换工位必须换 key')
  assert.notEqual(key, pageContextKey({ ...base, officeDeptTenantId: 12 }), '换部门必须换 key')
  assert.notEqual(key, pageContextKey({ ...base, officeViewMode: 'list' }), '换视图必须换 key')
  assert.equal(key, pageContextKey({ ...base }), '相同上下文必须得到相同 key')
  assert.equal(pageContextKey(null), '')
})
