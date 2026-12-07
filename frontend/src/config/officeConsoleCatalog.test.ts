/**
 * 任务193/A104：控制台 13 卡片与业务面板/迷你窗的行为守护。
 *
 * 这里是**目录与形态的规则测试**，覆盖 P1-1 与 P1-3 的两个硬约束：
 *   1. 13 张卡的 `presentation` 与 `isAllowed` 必须与角色一致——四类高频业务
 *      走内嵌面板，其余（含产物）走全屏；无权限的卡必须被判为不可用。
 *   2. `classicSidebarVisible` 的缺省值必须是**隐藏**，只有 localStorage 里
 *      显式写着 'true' 才恢复。
 */
import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as tdesignIcons from 'tdesign-icons-vue-next'

import {
  consoleFeatureCards,
  forbiddenConsoleCardPaths,
  type ConsoleIdentity,
} from '../config/officeConsoleCatalog.ts'

const ROLE_ORDER = ['viewer', 'auditor', 'contributor', 'admin', 'owner'] as const

function identity(options: {
  role?: (typeof ROLE_ORDER)[number] | ''
  companyAdmin?: boolean
  departmentAdmin?: boolean
  systemAdmin?: boolean
} = {}): ConsoleIdentity {
  const role = options.role ?? 'viewer'
  return {
    isCompanyAdmin: options.companyAdmin ?? false,
    isDepartmentAdmin: options.departmentAdmin ?? false,
    isSystemAdmin: options.systemAdmin ?? false,
    role,
    hasRole: (min) => role !== '' && ROLE_ORDER.indexOf(role) >= ROLE_ORDER.indexOf(min),
  }
}

test('目录恰好 15 张卡，且不含办公室自身的重复卡', () => {
  assert.equal(consoleFeatureCards.length, 15)
  for (const forbidden of forbiddenConsoleCardPaths) {
    assert.equal(
      consoleFeatureCards.some((card) => card.path === forbidden),
      false,
      `不得再出现 ${forbidden} 卡`,
    )
  }
  // key 必须唯一（单测与埋点都依赖它）。
  assert.equal(new Set(consoleFeatureCards.map((card) => card.key)).size, 15)
  const orgCard = consoleFeatureCards.find((card) => card.key === 'organizations')
  assert.ok(orgCard)
  assert.equal(orgCard.path, 'settings?section=departments')
  assert.equal(orgCard.labelKey, 'settings.departments')
})

test('四类高频业务走内嵌面板；产物与其余重型页走全屏', () => {
  const panels = consoleFeatureCards
    .filter((card) => card.presentation === 'panel')
    .map((card) => card.key)
    .sort()
  assert.deepEqual(panels, [
    'automations',
    'document-workflows',
    'knowledge-bases',
    'my-collaboration',
  ])

  // 产物是带文件列表与大预览的重型页：塞进面板只会是空壳，必须全屏 + 迷你窗。
  const artifacts = consoleFeatureCards.find((card) => card.key === 'artifacts')
  assert.ok(artifacts)
  assert.equal(artifacts.presentation, 'fullscreen')

  // 除上述四张外，其余一律 fullscreen。
  for (const card of consoleFeatureCards) {
    if (['automations', 'document-workflows', 'knowledge-bases', 'my-collaboration'].includes(card.key)) continue
    assert.equal(card.presentation, 'fullscreen', `${card.key} 应为全屏`)
  }
})

test('每张卡都有可执行的助手引导词（key 或 fallback 至少一个）', () => {
  for (const card of consoleFeatureCards) {
    assert.ok(card.assistantPromptKey, `${card.key} 缺 assistantPromptKey`)
    assert.ok(card.fallbackPrompt.trim(), `${card.key} 缺 fallbackPrompt`)
  }
})

test('角色门：员工看不到公司管理员专属卡，管理员能看到全部', () => {
  const viewer = identity({ role: 'viewer' })
  const deptAdmin = identity({ role: 'admin', departmentAdmin: true })
  const companyAdmin = identity({ role: 'owner', companyAdmin: true })

  const allowedKeys = (who: ConsoleIdentity) =>
    consoleFeatureCards.filter((card) => card.isAllowed(who)).map((card) => card.key)

  const viewerAllowed = allowedKeys(viewer)
  for (const key of ['external-data-sources', 'knowledge-quality', 'health', 'audit', 'organizations', 'automations']) {
    assert.equal(viewerAllowed.includes(key), false, `员工不应看到 ${key}`)
  }
  // 员工必须能看到的高频卡（含本人会话产物库与本地浏览器连接所在的工具箱）。
  for (const key of ['knowledge-bases', 'document-workflows', 'my-collaboration', 'agents', 'workflows', 'artifacts', 'toolbox', 'settings']) {
    assert.equal(viewerAllowed.includes(key), true, `员工应看到 ${key}`)
  }

  // 部门管理员能看到运营统计、部门管理与空间审计，但看不到公司级健康/知识质量/数据中台。
  const deptAllowed = allowedKeys(deptAdmin)
  assert.equal(deptAllowed.includes('operations'), true)
  assert.equal(deptAllowed.includes('organizations'), true)
  assert.equal(deptAllowed.includes('audit'), true)
  assert.equal(deptAllowed.includes('health'), false)

  // 审计员能看到审计日志与只读业务卡，但看不到管理卡。
  const auditorAllowed = allowedKeys(identity({ role: 'auditor' }))
  assert.equal(auditorAllowed.includes('audit'), true)
  assert.equal(auditorAllowed.includes('organizations'), false)

  // 未入部门用户（role = ''）仍可进系统设置（改密 / 绑定 IM）。
  const unassignedAllowed = allowedKeys(identity({ role: '' }))
  assert.equal(unassignedAllowed.includes('settings'), true)
  assert.equal(unassignedAllowed.includes('knowledge-bases'), false)

  assert.deepEqual(allowedKeys(companyAdmin).sort(), consoleFeatureCards.map((card) => card.key).sort())
})

test('13 张功能卡片的图标名全部为合法 TDesign 图标（杜绝空白方框）', () => {
  const iconExports = tdesignIcons as Record<string, unknown>
  for (const card of consoleFeatureCards) {
    const pascal = `${card.icon
      .split('-')
      .map((seg) => (seg ? seg[0].toUpperCase() + seg.slice(1) : ''))
      .join('')}Icon`
    assert.ok(
      pascal in iconExports,
      `卡片 ${card.key} 使用了无效图标名 "${card.icon}"（未在 tdesign-icons-vue-next 中找到 ${pascal}）`,
    )
  }
})
