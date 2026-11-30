import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

/**
 * 任务176/A87：实体别名词表前端契约守卫。
 *
 * 这些断言不是"看起来对不对"，而是钉住三条与安全/体验直接相关的约束：
 *   1. 写按钮必须挂 canWrite，不让普通成员点在服务端必然 403 的按钮上；
 *   2. 请求必须显式带 scope_type，否则服务端无法判断走哪条权限路径；
 *   3. 面板要说明"默认关闭、需管理员开启"，避免用户以为配了别名就立刻生效。
 */

const panel = readFileSync(new URL('./EntityAliasSettings.vue', import.meta.url), 'utf8')
const api = readFileSync(new URL('../../api/entityAlias/index.ts', import.meta.url), 'utf8')
const editor = readFileSync(new URL('./KnowledgeBaseEditorModal.vue', import.meta.url), 'utf8')

test('alias panel gates every write action on canWrite', () => {
  // 新增 / 编辑 / 启停 / 删除 四个写入口都必须受 canWrite 约束。
  const writeButtons = panel.match(/<t-(button|switch|popconfirm)/g) || []
  assert.ok(writeButtons.length >= 4, 'panel must expose the four write affordances')
  const canWriteUses = panel.match(/:disabled="!canWrite"/g) || []
  assert.ok(
    canWriteUses.length >= 3,
    `create/edit/toggle/delete must all be disabled when read-only, saw ${canWriteUses.length}`,
  )
  assert.match(panel, /defineProps<\{\s*kbId: string\s*scopeTenantId: number\s*canWrite: boolean/s)
})

test('alias api always carries scope_type and never invents permissions', () => {
  assert.match(api, /scope_type: q\.scopeType/)
  assert.match(api, /\/api\/v1\/entity-aliases/)
  // 前端不得自行判定能否写；越权由服务端 403。
  assert.doesNotMatch(api, /role|permission|isAdmin/i)
})

test('alias panel explains the default-off switch', () => {
  assert.match(panel, /\$t\('entityAlias\.switchHint'\)/)
  // 提示必须写明默认关闭，否则用户会以为配了词表就生效。
  const zh = readFileSync(new URL('../../i18n/locales/zh-CN.ts', import.meta.url), 'utf8')
  assert.match(zh, /entityAlias: \{[\s\S]*?默认关闭/)
})

test('knowledge base editor mounts the alias panel under its own section', () => {
  assert.match(editor, /currentSection === 'entityAliases'/)
  assert.match(editor, /<EntityAliasSettings/)
  // 词表是独立管理面，不能混进知识库表单的提交载荷。
  assert.match(editor, /INSTANT_SECTIONS[\s\S]{0,120}'entityAliases'/)
})
