import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

// 任务189/A100：IM 组织同步管理面的前端契约。
//
// 这里守三件最容易"看起来做了其实没接线"的事：
//   1. 状态条只在**公司管理员**下出现（否则部门管理员会看到 403 空表）；
//   2. 触发按钮按渠道 configured 置灰，且 409/400 有区分提示（不是笼统"失败"）；
//   3. API 层把 HTTP 状态带出来（前端才能区分"进行中"与"未配置"）。

const departments = readFileSync(
  new URL('./views/settings/Departments.vue', import.meta.url),
  'utf8',
)
const api = readFileSync(new URL('./api/imDirectorySync.ts', import.meta.url), 'utf8')

test('状态条仅公司管理员可见，且挂载时拉取', () => {
  assert.match(
    departments,
    /<section v-if="isCompanyAdmin" class="org-card im-sync-card">/,
    'IM 同步状态条必须只对公司管理员展示',
  )
  assert.match(departments, /refreshIMSyncStatus\(\)/, '必须有状态拉取入口')
  assert.match(
    departments,
    /if \(isCompanyAdmin\.value\) await refreshIMSyncStatus\(\)/,
    '挂载时应按角色拉取状态',
  )
})

test('触发按钮：按 configured 置灰，并按渠道显示 loading', () => {
  assert.match(departments, /:disabled="!item\.configured \|\| !!imSyncTriggering"/)
  assert.match(departments, /:loading="imSyncTriggering === item\.provider"/)
  assert.match(departments, /@click="triggerIMSync\(item\.provider\)"/)
})

test('触发结果与失败分支：409 进行中 / 400 未配置 分开提示', () => {
  assert.match(departments, /resp\.status === 409/, '必须识别 409（并发进行中）')
  assert.match(departments, /t\('imDirectorySync\.alreadyRunning'\)/)
  assert.match(departments, /resp\.status === 400/, '必须识别 400（渠道未配置）')
  assert.match(departments, /t\('imDirectorySync\.notConfigured'\)/)
  // 成功后要刷新状态与部门列表（同步会新增部门）。
  assert.match(departments, /await refreshIMSyncStatus\(\)[\s\S]{0,120}await refreshAll\(\)/)
})

test('API 层带出 HTTP 状态，且触发时对 provider 做 URL 编码', () => {
  assert.match(api, /error\?\.response\?\.status/, '必须把 HTTP 状态透出给调用方')
  assert.match(api, /encodeURIComponent\(provider\)/, 'provider 必须编码（防路径注入）')
  assert.match(api, /`\/api\/v1\/tenants\/\$\{tenantId\}\/im-sync\/status`/)
  assert.match(api, /`\/api\/v1\/tenants\/\$\{tenantId\}\/im-sync\/\$\{encodeURIComponent\(provider\)\}\/trigger`/)
})

test('API 层不声明任何凭据字段（只允许 configured 布尔）', () => {
  const statusBlock = api.slice(
    api.indexOf('export interface IMDirectorySyncProviderStatus'),
    api.indexOf('export interface IMDirectorySyncStatusResponse'),
  )
  assert.ok(statusBlock.length > 0, '必须存在状态类型')
  for (const forbidden of ['secret', 'token', 'password', 'credential', 'app_key', 'corp_id']) {
    assert.ok(
      !statusBlock.toLowerCase().includes(forbidden),
      `状态类型不得出现 ${forbidden} 字段`,
    )
  }
  assert.match(statusBlock, /configured: boolean/, '只报 configured 布尔')
})

test('i18n：6 语言都登记了 imDirectorySync 命名空间', () => {
  const locales = ['zh-CN', 'zh-TW', 'en-US', 'ja-JP', 'ko-KR', 'ru-RU']
  for (const locale of locales) {
    const source = readFileSync(
      new URL(`./i18n/locales/${locale}.ts`, import.meta.url),
      'utf8',
    )
    assert.ok(source.includes('imDirectorySync: {'), `${locale} 缺 imDirectorySync 命名空间`)
    for (const key of [
      'title', 'hint', 'refresh', 'configured', 'notConfigured',
      'neverSynced', 'lastSync', 'lastError', 'trigger', 'triggered',
      'triggeredPlain', 'triggerFailed', 'alreadyRunning', 'empty', 'providers',
    ]) {
      assert.ok(
        new RegExp(`\\b${key}:`).test(source),
        `${locale} 缺 imDirectorySync.${key}`,
      )
    }
  }
})
