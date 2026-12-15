import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { before, test } from 'node:test'
import { fileURLToPath } from 'node:url'

import { findAuditActionDefaultRegistryMismatches } from './auditActionLocaleDefaults.ts'
import { REGISTERED_AUDIT_ACTION_ENTRIES, KB_ACTIVITY_DETAIL_VALUES, KB_ACTIVITY_I18N_ROOTS, KB_ACTIVITY_OUTCOMES } from './auditActionRegistry.ts'
import { applyBrandOverrides } from './brand.ts'
import { EMBED_MESSAGES } from './embed.ts'
import { applyEnterpriseOverrides } from './enterpriseOverrides.ts'
import {
  CRITICAL_LOCALE_KEYS,
  LOCALE_BUNDLES,
  alignLocaleBundleToReferenceKeys,
  collectI18nUsageFromSources,
  collectLocaleKeys,
  collectReferencedLocaleKeys,
  diffLocaleKeys,
  findAllLocaleMessageCompileErrors,
  findUsedKeysMissingInLocales,
  getLocaleValueAtPath,
  rebuildPrunedLocales,
  type LocaleName,
} from './localeKeyAudit.ts'

const REFERENCE_LOCALE: LocaleName = 'en-US'

let localeKeysByName: Record<LocaleName, Set<string>>
let referencedKeys: Set<string>

before(() => {
  const usage = collectI18nUsageFromSources()
  localeKeysByName = Object.fromEntries(
    Object.entries(LOCALE_BUNDLES).map(([name, bundle]) => [name, collectLocaleKeys(bundle)]),
  ) as Record<LocaleName, Set<string>>
  referencedKeys = collectReferencedLocaleKeys(LOCALE_BUNDLES[REFERENCE_LOCALE], usage)
})

test('locale bundles expose the same translation keys', () => {
  const referenceKeys = localeKeysByName[REFERENCE_LOCALE]
  const mismatches: string[] = []

  for (const [localeName, keys] of Object.entries(localeKeysByName) as Array<[LocaleName, Set<string>]>) {
    if (localeName === REFERENCE_LOCALE) continue
    const { missing, extra } = diffLocaleKeys(referenceKeys, keys)
    for (const key of missing) mismatches.push(`${localeName}: missing ${key}`)
    for (const key of extra) mismatches.push(`${localeName}: extra ${key}`)
  }

  assert.deepEqual(mismatches, [], mismatches.slice(0, 20).join('\n'))
})

test('critical runtime i18n trees are present', () => {
  const en = localeKeysByName['en-US']
  const missing = CRITICAL_LOCALE_KEYS.filter((key) => !en.has(key))
  assert.deepEqual(missing, [], missing.join('\n'))
})

test('operation labels remain referenced when pruning locale bundles', () => {
  const keys = [...localeKeysByName[REFERENCE_LOCALE]].filter((key) => key.startsWith('agentStream.operations.names.'))
  assert.ok(keys.length > 0)
  assert.deepEqual(keys.filter((key) => !referencedKeys.has(key)), [])
})

test('installer command progress messages resolve in the settings namespace', () => {
  for (const [locale, bundle] of Object.entries(LOCALE_BUNDLES)) {
    for (const name of ['installCommandRunning', 'installCommandWaiting']) {
      const key = `settings.sandbox.${name}`
      assert.equal(typeof getLocaleValueAtPath(bundle, key), 'string', `${locale}: missing ${key}`)
    }
  }
})

test('referenced i18n keys used in app code exist in every locale', () => {
  const failures = findUsedKeysMissingInLocales(referencedKeys, localeKeysByName)
  assert.deepEqual(failures, [], failures.slice(0, 20).join('\n'))
})

/**
 * E13: `collectReferencedLocaleKeys` only walks keys that already exist in en-US, so a
 * literal `t('a.b')` whose key is absent from en-US itself (e.g. chat.canvas.viewInCanvas
 * on the embed page) slipped through. This test scans literal, fully static calls only:
 * `t('x.y')` / `$t('x.y', …)` / `i18n.global.t('x.y')`. Concatenated (`t('x.' + id)`),
 * template-literal (`t(`x.${id}`)`) and `te()` probes stay governed by the dynamic rules.
 * Embed-surface files resolve against EMBED_MESSAGES instead of the main-app bundles.
 */
const STATIC_CALL_KEY_RE = /(?:\$t|i18n\.global\.t|(?<![.\w$])t)\(\s*(['"])([A-Za-z][\w-]*(?:\.[\w-]+)+)\1\s*[,)]/g
const EMBED_SURFACE_FILE_RE = /^(?:views\/embed\/|components\/Embed[^/]*$|composables\/useEmbed[^/]*$)/

/**
 * Pre-existing gaps (already missing from every main-app locale at HEAD before E13).
 * Frozen so the gate blocks NEW missing keys; remove entries as their translations land.
 * Do not add keys here to silence a new failure — add the translation instead.
 */
const KNOWN_MISSING_STATIC_KEYS = new Set([
  'assistant.context.pages.office_collaboration',
  'chat.editorOpened',
  'chat.emptyContentWarning',
  'datasource.resumeFailed',
  'error.tenant.createApiKeyFailed',
  'error.tenant.createFailed',
  'error.tenant.deleteApiKeyFailed',
  'error.tenant.listApiKeysFailed',
  'file.downloadFailed',
  'knowledge.untitledDocument',
  'knowledgeBase.selectKnowledgeBase',
  // Appears inside a doc comment of auditActionRegistry.ts, not a runtime call.
  'root.kb.created',
  'settings.parser.checking',
])

test('static literal i18n keys exist even when absent from en-US (dead-key guard)', () => {
  const srcRoot = join(dirname(fileURLToPath(import.meta.url)), '..')
  const mainEn = applyBrandOverrides(applyEnterpriseOverrides({ ...LOCALE_BUNDLES } as any))['en-US']
  const embedEn = EMBED_MESSAGES['en-US']
  const failures: string[] = []
  const staleBaseline = new Set(KNOWN_MISSING_STATIC_KEYS)

  for (const entry of readdirSync(srcRoot, { recursive: true })) {
    const rel = String(entry).replace(/\\/g, '/')
    if (!/\.(vue|ts|js|mjs)$/.test(rel)) continue
    if (rel.startsWith('i18n/locales/') || /\.test\.(ts|mjs|js)$/.test(rel)) continue
    const content = readFileSync(join(srcRoot, rel), 'utf8')
    const bundle = EMBED_SURFACE_FILE_RE.test(rel) ? embedEn : mainEn
    for (const m of content.matchAll(STATIC_CALL_KEY_RE)) {
      const key = m[2]
      if (typeof getLocaleValueAtPath(bundle, key) === 'string') continue
      if (KNOWN_MISSING_STATIC_KEYS.has(key)) {
        staleBaseline.delete(key)
        continue
      }
      failures.push(`${rel}: static key ${key} missing in ${bundle === embedEn ? 'embed ' : ''}en-US`)
    }
  }

  assert.deepEqual([...new Set(failures)].sort(), [], [...new Set(failures)].slice(0, 40).join('\n'))
  assert.deepEqual(
    [...staleBaseline],
    [],
    `KNOWN_MISSING_STATIC_KEYS entries are now resolved or unused; remove them: ${[...staleBaseline].join(', ')}`,
  )
})

const PARSER_ENGINE_NAMES = [
  'builtin',
  'simple',
  'mineru',
  'mineru_cloud',
  'paddleocr_vl',
  'paddleocr_vl_cloud',
  'weknoracloud',
  'markitdown',
  'opendataloader',
] as const

/** Worker pools / queues use dynamic te() paths in RuntimeQueues.vue; keep in sync with internal/types/task.go. */
const RUNTIME_WORKER_POOL_NAMES = [
  'core',
  'postprocess',
  'enrichment',
  'maintenance',
  'shared',
  'wiki',
] as const

const RUNTIME_QUEUE_NAMES = [
  'default',
  'chat_attachment',
  'postprocess',
  'summary',
  'sync',
  'low',
  'multimodal',
  'graph',
  'question',
  'wiki',
] as const

const RUNTIME_TASK_TYPE_KEYS = [
  'documentProcess',
  'manualProcess',
  'temporaryDocumentProcess',
  'postProcess',
  'summary',
  'tableSummary',
  'question',
  'multimodal',
  'graph',
  'sync',
  'faqImport',
  'batchReparse',
  'batchDelete',
  'move',
  'indexDelete',
  'kbClone',
  'kbDelete',
  'wikiIngest',
  'wikiFinalize',
] as const

test('registered audit action labels exist as flat keys in every locale', () => {
  const failures: string[] = []

  for (const { root, actions } of REGISTERED_AUDIT_ACTION_ENTRIES) {
    for (const action of actions) {
      const dottedPath = `${root}.${action}`
      for (const [localeName, bundle] of Object.entries(LOCALE_BUNDLES) as Array<[LocaleName, unknown]>) {
        const bag = getLocaleValueAtPath(bundle, root)
        const label =
          bag !== null && typeof bag === 'object'
            ? (bag as Record<string, string>)[action]
            : undefined
        if (typeof label !== 'string' || !label) {
          failures.push(`${localeName}: missing flat ${dottedPath}`)
        }
      }
    }
  }

  assert.deepEqual(failures, [], failures.slice(0, 20).join('\n'))
})

test('locale alignment preserves flat audit action keys (regenerate safety)', () => {
  const referenceKeys = collectLocaleKeys(LOCALE_BUNDLES[REFERENCE_LOCALE])
  const aligned = alignLocaleBundleToReferenceKeys(referenceKeys, LOCALE_BUNDLES['zh-CN'], LOCALE_BUNDLES['en-US'])
  const failures: string[] = []

  for (const { root, actions } of REGISTERED_AUDIT_ACTION_ENTRIES) {
    const bag = getLocaleValueAtPath(aligned, root)
    if (bag == null || typeof bag !== 'object') {
      failures.push(`zh-CN aligned: missing bag ${root}`)
      continue
    }
    for (const action of actions) {
      if (typeof (bag as Record<string, unknown>)[action] !== 'string') {
        failures.push(`zh-CN aligned: missing flat ${root}.${action}`)
      }
      const nestedArea = action.split('.')[0]
      if (
        nestedArea &&
        (bag as Record<string, unknown>)[nestedArea] != null &&
        typeof (bag as Record<string, unknown>)[nestedArea] === 'object'
      ) {
        failures.push(`zh-CN aligned: nested corruption under ${root}.${nestedArea}`)
      }
    }
  }

  assert.deepEqual(failures, [], failures.join('\n'))
})

test('KB activity outcomes and detail values exist in every locale', () => {
  const failures: string[] = []

  for (const outcome of KB_ACTIVITY_OUTCOMES) {
    const path = `${KB_ACTIVITY_I18N_ROOTS.outcomes}.${outcome}`
    for (const [localeName, bundle] of Object.entries(LOCALE_BUNDLES) as Array<[LocaleName, unknown]>) {
      const label = getLocaleValueAtPath(bundle, path)
      if (typeof label !== 'string' || !label) failures.push(`${localeName}: missing ${path}`)
    }
  }

  for (const value of KB_ACTIVITY_DETAIL_VALUES) {
    const path = `${KB_ACTIVITY_I18N_ROOTS.detailValues}.${value}`
    for (const [localeName, bundle] of Object.entries(LOCALE_BUNDLES) as Array<[LocaleName, unknown]>) {
      const label = getLocaleValueAtPath(bundle, path)
      if (typeof label !== 'string' || !label) failures.push(`${localeName}: missing ${path}`)
    }
  }

  assert.deepEqual(failures, [], failures.slice(0, 20).join('\n'))
})

test('audit action locale defaults cover the registry', () => {
  const failures = findAuditActionDefaultRegistryMismatches()
  assert.deepEqual(failures, [], failures.join('\n'))
})

test('prune rebuild restores registered audit keys from baked-in English defaults', () => {
  const usage = collectI18nUsageFromSources()
  const emptyBundles = {
    'en-US': {},
    'zh-CN': {},
    'zh-TW': {},
    'ko-KR': {},
    'ja-JP': {},
    'ru-RU': {},
  } as Record<LocaleName, Record<string, unknown>>
  const rebuilt = rebuildPrunedLocales(emptyBundles, usage)
  const en = rebuilt['en-US'] as Record<string, unknown>
  const failures: string[] = []

  for (const { root, actions } of REGISTERED_AUDIT_ACTION_ENTRIES) {
    const bag = getLocaleValueAtPath(en, root)
    for (const action of actions) {
      if (
        bag == null ||
        typeof bag !== 'object' ||
        typeof (bag as Record<string, string>)[action] !== 'string'
      ) {
        failures.push(`en-US rebuild: missing ${root}.${action}`)
      }
    }
  }

  assert.deepEqual(failures, [], failures.join('\n'))
  assert.equal(
    getLocaleValueAtPath(en, `${KB_ACTIVITY_I18N_ROOTS.outcomes}.success`),
    'Success',
  )
})

test('runtime queue worker pool and queue labels exist in every locale', () => {
  const failures: string[] = []

  for (const pool of RUNTIME_WORKER_POOL_NAMES) {
    for (const [localeName, keys] of Object.entries(localeKeysByName) as Array<[LocaleName, Set<string>]>) {
      if (!keys.has(`system.globalSettings.runtime.pools.${pool}`)) {
        failures.push(`${localeName}: missing system.globalSettings.runtime.pools.${pool}`)
      }
      if (!keys.has(`system.globalSettings.runtime.poolDescriptions.${pool}`)) {
        failures.push(`${localeName}: missing system.globalSettings.runtime.poolDescriptions.${pool}`)
      }
    }
  }

  for (const queue of RUNTIME_QUEUE_NAMES) {
    for (const [localeName, keys] of Object.entries(localeKeysByName) as Array<[LocaleName, Set<string>]>) {
      if (!keys.has(`system.globalSettings.runtime.queueNames.${queue}`)) {
        failures.push(`${localeName}: missing system.globalSettings.runtime.queueNames.${queue}`)
      }
      if (!keys.has(`system.globalSettings.runtime.queueDescriptions.${queue}`)) {
        failures.push(`${localeName}: missing system.globalSettings.runtime.queueDescriptions.${queue}`)
      }
    }
  }

  for (const taskType of RUNTIME_TASK_TYPE_KEYS) {
    for (const [localeName, keys] of Object.entries(localeKeysByName) as Array<[LocaleName, Set<string>]>) {
      if (!keys.has(`system.globalSettings.runtime.tasks.taskTypes.${taskType}`)) {
        failures.push(`${localeName}: missing system.globalSettings.runtime.tasks.taskTypes.${taskType}`)
      }
    }
  }

  assert.deepEqual(failures, [], failures.slice(0, 20).join('\n'))
})

test('parser engine display keys exist in every locale', () => {
  const failures: string[] = []

  for (const engineName of PARSER_ENGINE_NAMES) {
    for (const [localeName, keys] of Object.entries(localeKeysByName) as Array<[LocaleName, Set<string>]>) {
      for (const suffix of ['name', 'desc'] as const) {
        const key = `kbSettings.parser.engines.${engineName}.${suffix}`
        if (!keys.has(key)) failures.push(`${localeName}: missing ${key}`)
      }
    }
  }

  assert.deepEqual(failures, [], failures.join('\n'))
})

test('locale messages compile with vue-i18n syntax rules', () => {
  const failures = findAllLocaleMessageCompileErrors(LOCALE_BUNDLES)
  const summary = failures.map(
    (failure) => `${failure.path}: ${failure.message}\n  ${failure.value}`,
  )
  assert.deepEqual(summary, [], summary.slice(0, 20).join('\n'))
})

test('Seafile picker texts and sync error codes remain localized after pruning', () => {
  const seafileErrors = [
    'permission_denied', 'not_found', 'file_too_large', 'empty_file',
    'source_changed', 'invalid_response', 'ssrf_blocked', 'fetch_failed',
  ]
  const keys = [
    'connector.seafile', 'connectorDesc.seafile',
    'seafile.baseUrl', 'seafile.apiToken', 'seafile.apiTokenHint',
    'seafile.singleLibraryOnly', 'seafile.selectionRequired',
    'resourceType.library', 'noResourcesDesc_seafile',
    ...[1, 2, 3].map(step => `guideStep${step}_seafile`),
    ...seafileErrors.map(code => `syncError.seafile_${code}`),
  ].map(key => `datasource.${key}`)
  keys.push('knowledgeBase.channelSeafile')
  for (const key of keys) {
    assert.ok(referencedKeys.has(key), `pruning would remove ${key}`)
    for (const [locale, bundle] of Object.entries(LOCALE_BUNDLES)) {
      assert.equal(typeof getLocaleValueAtPath(bundle, key), 'string', `${locale}: missing ${key}`)
    }
  }
})

test('Nextcloud configuration, picker and sync errors are localized and survive pruning', () => {
  const keys = [
    'connector.nextcloud', 'connectorDesc.nextcloud', 'nextcloud.baseUrl', 'nextcloud.baseUrlHint',
    'nextcloud.username', 'nextcloud.appPassword', 'nextcloud.appPasswordHint', 'nextcloud.selectionRequired',
    'nextcloud.includeExtensions', 'nextcloud.excludeExtensions', 'nextcloud.extensionsHint',
    'noResourcesDesc_nextcloud', ...[1, 2, 3].map(step => `guideStep${step}_nextcloud`),
    ...['permission_denied', 'not_found', 'file_too_large', 'empty_file', 'source_changed',
      'invalid_response', 'ssrf_blocked', 'fetch_failed'].map(code => `syncError.nextcloud_${code}`),
  ].map(key => `datasource.${key}`)
  keys.push('knowledgeBase.channelNextcloud')
  for (const key of keys) {
    assert.ok(referencedKeys.has(key), `pruning would remove ${key}`)
    for (const [locale, bundle] of Object.entries(LOCALE_BUNDLES)) {
      assert.equal(typeof getLocaleValueAtPath(bundle, key), 'string', `${locale}: missing ${key}`)
    }
  }
})

test('DingTalk configuration and sync failures remain localized after pruning', () => {
  const keys = [
    'connector.dingtalk', 'connectorDesc.dingtalk',
    'field.clientId', 'field.clientSecret', 'field.operatorId', 'field.operatorIdHint',
    'prereqBarText_dingtalk', 'prereqOpenConsole_dingtalk',
    ...[1, 2, 3].flatMap(step => [`prereqStep${step}Brief_dingtalk`, `prereqStep${step}Desc_dingtalk`]),
    'syncError.dingtalk_document_failed', 'syncError.dingtalk_document_too_large',
    'syncError.dingtalk_resource_failed',
  ].map(key => `datasource.${key}`)
  for (const key of keys) {
    assert.ok(referencedKeys.has(key), `pruning would remove ${key}`)
    for (const [locale, bundle] of Object.entries(LOCALE_BUNDLES)) {
      assert.equal(typeof getLocaleValueAtPath(bundle, key), 'string', `${locale}: missing ${key}`)
    }
  }
})

test('AgentStreamDisplay TOOL_NAME_KEYS resolve directly in en-US and all locales', () => {
  const srcRoot = join(dirname(fileURLToPath(import.meta.url)), '..')
  const streamDisplay = readFileSync(join(srcRoot, 'views/chat/components/AgentStreamDisplay.vue'), 'utf8')
  const mapMatch = streamDisplay.match(/const TOOL_NAME_KEYS:\s*Record<string,\s*string>\s*=\s*\{[\s\S]*?\};/)
  assert.ok(mapMatch, 'TOOL_NAME_KEYS block not found in AgentStreamDisplay.vue')

  const strippedBlock = mapMatch[0].replace(/(^|[ \t])\/\/[^\n]*/gm, '')
  const mappedKeys: string[] = []
  for (const m of strippedBlock.matchAll(/:\s*['"]([^'"]+)['"]/g)) {
    mappedKeys.push(m[1])
  }
  assert.ok(mappedKeys.length > 0, 'TOOL_NAME_KEYS must declare mapped i18n keys')
  assert.ok(mappedKeys.includes('agentStream.tools.generateMarketingImage'))
  assert.ok(mappedKeys.includes('agentStream.tools.submitDocumentWorkflow'))
  assert.ok(mappedKeys.includes('agentStream.tools.queryExternalDb'))

  const failures: string[] = []
  for (const key of mappedKeys) {
    for (const [locale, bundle] of Object.entries(LOCALE_BUNDLES) as Array<[LocaleName, unknown]>) {
      const value = getLocaleValueAtPath(bundle, key)
      if (typeof value !== 'string' || !value.trim()) {
        failures.push(`${locale}: missing TOOL_NAME_KEYS target ${key}`)
      }
    }
  }
  assert.deepEqual(failures, [], failures.join('\n'))
})

/** 阶段 6d 的 7 份 Vue 文件；任务185新增办公室管理组件时继续加入此列表。 */
const OFFICE_COLLABORATION_VUE_FILES = [
  'components/office3d/OfficeConfigDrawer.vue',
  'components/office3d/OfficeHudBar.vue',
  'components/office3d/Office2DFloorPlan.vue',
  'components/office3d/OfficeMemberList.vue',
  'components/office3d/EmployeeActivityDrawer.vue',
  'components/office3d/DirectiveAuditLedgerModal.vue',
  'views/platform/OfficeCollaborationView.vue',
  'views/platform/MyCollaborationView.vue',
  // 任务191/A102：办公室首页壳层（底部对话栏 / 个人控制台 / 临时接待工位）。
  // 文案全部走 officeShell.* 命名空间，列入审计以防死键。
  'components/office-shell/OfficeBottomChatBar.vue',
  'components/office-shell/PersonalConsoleOverlay.vue',
  'components/office-shell/UnassignedReceptionCard.vue',
  // 任务193/A104：内嵌业务面板与重型页迷你窗。
  'components/office-shell/OfficeBusinessPanel.vue',
  'components/office-shell/OfficeMiniPiP.vue',
  'components/office-shell/PlatformTopNav.vue',
] as const

test('enterprise components contain no dead literal t() or $t() keys across all locales', () => {
  const srcRoot = join(dirname(fileURLToPath(import.meta.url)), '..')
  const enterpriseComponents = [
    'views/artifacts/ArtifactLibrary.vue',
    'views/chat/components/ChatArtifactsPanel.vue',
    'views/chat/components/ChatArtifactsDrawer.vue',
    'views/platform/DocumentWorkflows.vue',
    'views/platform/ExternalDataSources.vue',
    'views/platform/MarketingTools.vue',
    'views/platform/OperationsStats.vue',
    'views/platform/OperationsDashboard.vue',
    'views/settings/ModelPoolSettings.vue',
    'views/chat/components/tool-results/MarketingImageResult.vue',
    'views/chat/components/tool-results/DocumentWorkflowResult.vue',
    'views/chat/components/tool-results/ExternalDBResult.vue',
    'views/chat/components/tool-results/McpToolResult.vue',
    'views/chat/components/tool-results/OperationsResult.vue',
    'views/chat/components/AgentStreamDisplay.vue',
    'components/chat/CanvasPanel.vue',
    'components/menu.vue',
    'components/UserMenu.vue',
    'components/AgentSelector.vue',
    'components/ModelEditorDialog.vue',
    'views/auth/Login.vue',
    'views/auth/WorkspaceOnboarding.vue',
    'views/creatChat/creatChat.vue',
    'views/settings/Departments.vue',
    'views/settings/TenantMembers.vue',
    'components/settings/MemberLifecycleDialog.vue',
    'views/settings/EvalPanel.vue',
    'views/settings/UserProfile.vue',
    'views/settings/SystemInfo.vue',
    'views/knowledge/DepartmentCatalogPanel.vue',
    'views/knowledge/KnowledgeBaseList.vue',
    'views/knowledge/settings/KBShareSettings.vue',
    'views/automation/AutomationDetail.vue',
    'views/automation/AutomationEditor.vue',
    'views/system/ModelCatalog.vue',
    'views/agent/AgentEditorModal.vue',
    'components/SlashTemplateSelector.vue',
    'components/SlashVariableFillDialog.vue',
    'views/settings/PromptTemplateSettings.vue',
    'views/settings/ScenarioCardSettings.vue',
    'views/platform/BudgetQuotaPanel.vue',
    'components/MyBudgetQuotaBar.vue',
    'views/platform/KnowledgeQuality.vue',
    'views/chat/components/AnswerFeedbackButton.vue',
    'components/WatermarkOverlay.vue',
    'views/system/SystemAuditLog.vue',
    'views/platform/HealthOverview.vue',
    'views/settings/TenantInfo.vue',
    'views/settings/PersonalSkillSettings.vue',
    // 任务176/A87：知识库实体别名词表管理面板。
    'views/knowledge/EntityAliasSettings.vue',
    // 任务179/A90 返工 P1-1：门户管理面板与公开门户页。这两页曾把
    // portalSettings/portal 误嵌进 chat 下，生产产物全量显示原始键名；
    // 列入审计后由本测试永久锁死（key 必须在 6 个语言包顶层真实存在）。
    'views/knowledge/PortalSettings.vue',
    'views/knowledge/PortalView.vue',
    // 阶段10 任务200-202（A107-A109）：AgentOps 门禁弹窗与成果/盲区/跨表轨迹治理面板。
    'components/ReleaseGateBlockedDialog.vue',
    'views/platform/AgentOpsGovernancePanel.vue',
    // 阶段C 任务224（A130）：云文档连接器管理面板、单文档受限 ACL 弹窗与 MCP 安全治理配置。
    'views/knowledge/settings/CloudConnectorPanel.vue',
    'views/knowledge/components/DocumentAclDialog.vue',
    'views/settings/components/McpServiceDialog.vue',
    ...OFFICE_COLLABORATION_VUE_FILES,
  ]
  const literalKeyRe = /(?:\$t|i18n\.global\.t|(?<![.\w])t)\(\s*['"]([a-zA-Z0-9_.-]+)['"]/g
  const failures: string[] = []

  for (const relPath of enterpriseComponents) {
    const content = readFileSync(join(srcRoot, relPath), 'utf8')
    const keys = new Set<string>()
    for (const m of content.matchAll(literalKeyRe)) {
      keys.add(m[1])
    }
    for (const key of keys) {
      // 不先与 en-US 取交集，直接校验在 en-US 与全部 6 个语言包真实存在非空字符串
      for (const [locale, bundle] of Object.entries(LOCALE_BUNDLES) as Array<[LocaleName, unknown]>) {
        const value = getLocaleValueAtPath(bundle, key)
        if (typeof value !== 'string' || !value.trim()) {
          failures.push(`${relPath} -> ${locale}: missing literal i18n key ${key}`)
        }
      }
    }
  }

  assert.deepEqual(failures, [], failures.join('\n'))
})

test('Vue templates never pass literal $t() or t() without v-bind colon', () => {
  const srcRoot = join(dirname(fileURLToPath(import.meta.url)), '..')
  const unboundAttrRe = /(?<![:\w@-])(?!v-)([a-zA-Z][\w-]*)="\s*\$?t\(/
  const failures: string[] = []

  for (const entry of readdirSync(srcRoot, { recursive: true })) {
    const rel = String(entry).replace(/\\/g, '/')
    if (!rel.endsWith('.vue')) continue
    const lines = readFileSync(join(srcRoot, rel), 'utf8').split(/\r?\n/)
    lines.forEach((line, index) => {
      if (unboundAttrRe.test(line)) {
        failures.push(`${rel}:${index + 1}: ${line.trim()}`)
      }
    })
  }

  assert.deepEqual(failures, [], failures.join('\n'))
})
