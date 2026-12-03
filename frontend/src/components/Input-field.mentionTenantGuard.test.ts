/**
 * 任务193/A104 返工 P1-4：@ 菜单在**无有效租户**时必须一条业务请求都不发。
 *
 * 缺陷原貌：无部门用户敲 @ 时前端照样打 `/tenants/0/document-workflows` 与
 * `/automations`，后端分别回 409 TENANT_REQUIRED / 400，控制台一路红字。
 *
 * 组件在 Node 里挂不起来，所以这里锁的是**守卫表达式本身**：必须是
 * `tenantId > 0 && hasValidTenant && scope !== 'unassigned'` 三者同时成立的
 * 短路合取，且两个业务拉取都必须在这个守卫之内。
 */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const inputField = readFileSync(join(here, 'Input-field.vue'), 'utf8')

test('@ 业务候选的三重守卫：有效租户 + 非 unassigned', () => {
  const guardIndex = inputField.indexOf('canLoadBusinessMentions')
  assert.ok(guardIndex > 0, '必须声明 canLoadBusinessMentions 守卫')

  const guard = inputField.slice(guardIndex, guardIndex + 400)
  assert.match(guard, /mentionTenantId > 0/)
  assert.match(guard, /hasValidTenant/)
  assert.match(guard, /officeStore\.scope !== 'unassigned'/)

  // 两个业务接口都必须在守卫分支里，而不是无条件调用。
  const autoCall = inputField.indexOf('listAutomations()')
  // 任务193 二轮返工 P1-3：改用 ForScope（公司管理员传 0 → ?scope=all）。
  const docCall = inputField.indexOf('listDocumentWorkflowsForScope(mentionAuth.isCompanyAdmin ? 0 : mentionTenantId)')
  assert.ok(autoCall > 0, '自动化列表要被调用')
  assert.ok(docCall > 0, '文档工作流列表要按 scope 调用')
  assert.ok(autoCall > guardIndex, 'listAutomations 必须在守卫之后')
  assert.ok(docCall > guardIndex, 'listDocumentWorkflowsForScope 必须在守卫之后')
  assert.match(inputField, /if \(!append && canLoadBusinessMentions\)/)

  // 不得回退成"用 0 拼 URL 硬打"。
  assert.doesNotMatch(
    inputField,
    /listDocumentWorkflows\(Number\(mentionAuth\.effectiveTenantId\) \|\| 0\)/,
    '旧的「0 也发请求」写法不得残留',
  )
})

test('自动化 / 文档工作流可选、可移除、可发送', () => {
  // 选中：业务实体统一走 addPeopleMention（含 automation / doc_workflow）。
  assert.match(inputField, /} else if \(isPeopleMention\(item\.type\)\) \{/)
  assert.match(inputField, /addPeopleMention\(item\)/)
  // 图标区分。
  assert.match(inputField, /case 'automation': return 'time'/)
  assert.match(inputField, /case 'doc_workflow': return 'file'/)
  // 移除走同一个分支。
  assert.match(inputField, /removePeopleMention\(item\.id\)/)
})
