import assert from 'node:assert/strict'
import test from 'node:test'

import {
  COMPANY_ADMIN_SETTINGS_SECTIONS,
  SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE,
  SETTINGS_SECTION_MIN_ROLE,
  SYSTEM_ADMIN_SETTINGS_SECTIONS,
} from './settingsAccess'

test('management shortcuts are stricter than read-only settings pages', () => {
  assert.equal(SETTINGS_SECTION_MIN_ROLE.members, 'viewer')
  assert.equal(SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE.members, 'owner')
  assert.equal(SETTINGS_SECTION_MIN_ROLE.models, 'viewer')
  assert.equal(SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE.models, 'admin')
})

test('the skill catalog is admin-only like the sandbox it installs into', () => {
  assert.equal(SETTINGS_SECTION_MIN_ROLE.skills, 'admin')
  assert.equal(SETTINGS_SECTION_MIN_ROLE.skills, SETTINGS_SECTION_MIN_ROLE.sandbox)
  // Skills live in the sidebar toolbox, so the avatar menu has no shortcut.
  assert.equal(Object.prototype.hasOwnProperty.call(SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE, 'skills'), false)
})

test('personal skill environment variables are visible to every member', () => {
  assert.equal(SETTINGS_SECTION_MIN_ROLE.envvars, 'viewer')
  // Workspace-wide skill env values live on the Admin+ skills page; a
  // management shortcut on the avatar menu would only duplicate that entrance.
  assert.equal(
    Object.prototype.hasOwnProperty.call(SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE, 'envvars'),
    false,
  )
})

test('system administration settings stay explicitly system-admin-only', () => {
  assert.deepEqual(
    [...SYSTEM_ADMIN_SETTINGS_SECTIONS],
    ['system-global', 'model-catalog', 'runtime-queues', 'platform-api-keys', 'system-audit-log'],
  )
})

// 任务147/A73③（设计 §3.2① / §3.4）：解析引擎、向量库、存储引擎是基础设施
// 配置，与模型一样收归公司管理员。部门管理员原先能进 parser/vectorstore/storage
// 改自己租户的引擎地址与凭据，收口后一律不可见（后端另有 403/过滤兜底）。
test('knowledge-base infrastructure settings are company-admin-only', () => {
  for (const section of ['parser', 'vectorstore', 'storage']) {
    assert.equal(
      COMPANY_ADMIN_SETTINGS_SECTIONS.has(section),
      true,
      `${section} must be gated to company admins`,
    )
    // 仍保留在 SETTINGS_SECTION_MIN_ROLE 里作为兜底门槛（公司管理员必然满足）。
    assert.equal(SETTINGS_SECTION_MIN_ROLE[section], 'admin')
  }
})

test('model settings keep their company-admin gate', () => {
  for (const section of ['models', 'ollama', 'weknoracloud', 'defaults', 'eval']) {
    assert.equal(COMPANY_ADMIN_SETTINGS_SECTIONS.has(section), true, `${section} must stay company-admin-only`)
  }
})

test('business settings are not dragged into the company-admin gate', () => {
  // 这些是员工/部门管理者的正当业务配置，收口不应波及。
  const businessSections = ['general', 'chathistory', 'websearch', 'departments', 'members', 'mymemory', 'prompt-templates', 'scenario-cards']
  for (const section of businessSections) {
    assert.equal(
      COMPANY_ADMIN_SETTINGS_SECTIONS.has(section),
      false,
      `${section} must remain available outside the company-admin gate`,
    )
  }
})

test('prompt-templates is viewer-accessible and scenario-cards is admin-gated', () => {
  assert.equal(SETTINGS_SECTION_MIN_ROLE['prompt-templates'], 'viewer')
  assert.equal(SETTINGS_SECTION_MIN_ROLE['scenario-cards'], 'admin')
  assert.equal(SETTINGS_SECTION_MIN_ROLE.credentialvault, 'viewer')
  assert.equal(COMPANY_ADMIN_SETTINGS_SECTIONS.has('prompt-templates'), false)
  assert.equal(COMPANY_ADMIN_SETTINGS_SECTIONS.has('scenario-cards'), false)
})
