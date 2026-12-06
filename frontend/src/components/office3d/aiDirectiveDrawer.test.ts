/**
 * 任务194/A105：AI 工位抽屉与台账的行为守护单测。
 *
 * 锁定 4 条关键回归防线：
 *   1. 实体 ID 必须优先读 `member.value?.ai_entity_id`，回退剥离 `^ai:(?:ai_agent|ai_automation):`，
 *      绝不得残留 `member.value?.entity_id`（会 TS2551 并把 `ai_agent:` 前缀发给后端必 403）；
 *   2. 确认执行与查看会话按钮必须带 `d.sender_user_id === authStore.currentUserId` 双保险；
 *   3. 普通登录员工（非 unassigned）可向本部门共享 AI 发令，不得锁死管理员；
 *   4. 台账 `DirectiveAuditLedgerModal.vue` 正确渲染 AI 目标与 pending_confirmation / executing / failed 配色。
 */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const drawer = readFileSync(join(here, 'EmployeeActivityDrawer.vue'), 'utf8')
const ledger = readFileSync(join(here, 'DirectiveAuditLedgerModal.vue'), 'utf8')

test('AI 实体 ID 读取 ai_entity_id 且完整剥离 ai:ai_agent:/ai:ai_automation: 前缀', () => {
  assert.match(drawer, /member\.value\?\.ai_entity_id/)
  assert.match(drawer, /replace\(\/\^ai:\(\?:ai_agent\|ai_automation\):\/,\s*''\)/)
  assert.doesNotMatch(
    drawer,
    /member\.value\?\.entity_id/,
    '不得引用不存在的 entity_id 字段',
  )
})

test('确认执行与查看执行会话按钮均校验发起人本人', () => {
  assert.match(
    drawer,
    /d\.status === 'pending_confirmation' && d\.sender_user_id === authStore\.currentUserId/,
  )
  assert.match(
    drawer,
    /d\.execution_session_id && d\.sender_user_id === authStore\.currentUserId/,
  )
})

test('普通部门成员可发 AI 指令且无部门隔离态禁止', () => {
  const block = drawer.slice(drawer.indexOf('const canSendAIDirective'), drawer.indexOf('const aiForm'))
  assert.match(block, /isAISeat\.value/)
  assert.match(block, /authStore\.currentUserId/)
  assert.match(block, /store\.scope !== 'unassigned'/)
  assert.doesNotMatch(block, /isCompanyAdmin\s*\|\|\s*isDepartmentAdmin/)
})

test('台账弹窗兼容 AI 目标列展示与 AI 指令状态配色', () => {
  assert.match(ledger, /<template #target_user_id="\{ row \}">/)
  assert.match(ledger, /row\.target_kind && row\.target_kind !== 'human'/)
  const themeFn = ledger.slice(ledger.indexOf('function statusTheme'), ledger.indexOf('function formatTime'))
  assert.match(themeFn, /pending_confirmation/)
  assert.match(themeFn, /executing/)
  assert.match(themeFn, /failed/)
})

test('普通员工打开 AI 工位抽屉时先走 isAISeat 加载本人 AI 指令并跳过管理员摘要', () => {
  const loadAllBlock = drawer.slice(drawer.indexOf('async function loadAll('), drawer.indexOf('async function loadAIActivity('))
  const aiIdx = loadAllBlock.indexOf('if (isAISeat.value)')
  const peerIdx = loadAllBlock.indexOf('if (props.peerMode)')
  assert.ok(aiIdx > 0 && peerIdx > 0, 'loadAll 必须同时包含 isAISeat 与 peerMode 分支')
  assert.ok(aiIdx < peerIdx, 'isAISeat 分支必须在 peerMode 早退之前，否则普通员工加载不到本人 AI 指令')
  const aiBranch = loadAllBlock.slice(aiIdx, peerIdx)
  assert.match(aiBranch, /if \(!props\.peerMode\)\s*\{\s*await loadAIActivity\([^)]*\)/)
  assert.match(aiBranch, /await loadAIDirectives\([^)]*\)/)
})
