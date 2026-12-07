import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { createPinia, setActivePinia } from 'pinia'
import {
  hasMentionTokenInText,
  matchTrailingMentionQuery,
  replaceTrailingMentionQuery,
  resolveActiveLocalFileMentions,
  type MentionCandidate,
} from '../../utils/assistantMentions.ts'
import { useChatCanvasStore } from '../../stores/chatCanvas.ts'
import { LOCALE_BUNDLES, getLocaleValueAtPath } from '../../i18n/localeKeyAudit.ts'

function createMemoryStorage() {
  const map = new Map<string, string>()
  return {
    getItem: (k: string) => (map.has(k) ? map.get(k)! : null),
    setItem: (k: string, v: string) => {
      map.set(k, String(v))
    },
    removeItem: (k: string) => {
      map.delete(k)
    },
    clear: () => {
      map.clear()
    },
  }
}

test('P0-01 & P1-03 & P2-09: OfficeCollaborationView avoids TDZ on isUnassigned, deduplicates empty guide, and dynamically binds chat clearance', () => {
  const source = readFileSync(new URL('./OfficeCollaborationView.vue', import.meta.url), 'utf8')
  const isUnassignedDeclIdx = source.indexOf('const isUnassigned = computed(')
  assert.ok(isUnassignedDeclIdx > 0, 'isUnassigned computed declaration must exist')

  // Every immediate watcher that invokes refreshKnockInbox must come AFTER const isUnassigned!
  const immediateKnockWatchIdx = source.indexOf('if (tid) void refreshKnockInbox()')
  assert.ok(
    immediateKnockWatchIdx > isUnassignedDeclIdx,
    'immediate knock inbox watcher must be declared after isUnassigned to prevent setup() TDZ ReferenceError',
  )

  // P1-03: .office-empty-guide must check !isUnassigned so it never overlaps UnassignedReceptionCard
  assert.match(
    source,
    /v-if="simSnapshot\.departments\.length === 0 && !loading && !isUnassigned"\s+class="office-empty-guide/,
  )

  // P2-09: .office-char-pop.is-above-chat binds --office-chat-bar-clearance via ResizeObserver
  assert.match(source, /--office-chat-bar-clearance/)
  assert.match(source, /new ResizeObserver/)
  assert.match(source, /bottom:\s*var\(--office-chat-bar-clearance,\s*88px\)/)
})

test('P0-02 & P2-13: Departments.vue gates join-requests and company-admin buttons, and wires assignDepartmentGrant', () => {
  const source = readFileSync(new URL('../settings/Departments.vue', import.meta.url), 'utf8')
  assert.match(
    source,
    /isCompanyAdmin\.value\s*\?\s*listPendingJoinRequests\(\)\.catch\(\(\)\s*=>\s*null\)\s*:\s*Promise\.resolve\(null\)/,
  )
  assert.match(source, /<t-space v-if="isCompanyAdmin"/)
  assert.match(source, /<section v-if="isCompanyAdmin" class="org-card">/)
  assert.match(source, /assignDepartmentGrant\(/)
})

test('P0-03: BudgetQuotaPanel.vue unwraps departments and company-members whether wrapped in .data or direct', () => {
  const source = readFileSync(new URL('./BudgetQuotaPanel.vue', import.meta.url), 'utf8')
  assert.match(
    source,
    /deptResp\?\.data\?\.departments\s*\?\?\s*deptResp\?\.departments\s*\?\?\s*\(Array\.isArray\(deptResp\)\s*\?\s*deptResp\s*:\s*\[\]\)/,
  )
  assert.match(
    source,
    /mResp\?\.data\?\.members\s*\?\?\s*mResp\?\.members\s*\?\?\s*\(Array\.isArray\(mResp\)\s*\?\s*mResp\s*:\s*\[\]\)/,
  )
})

test('P1-02: chatCanvas persists manual revisions across session restore and CanvasPanel preserves workflowId on draft revision', () => {
  const prevStorage = (globalThis as any).localStorage
  ;(globalThis as any).localStorage = createMemoryStorage()
  try {
    setActivePinia(createPinia())
    const canvas = useChatCanvasStore()
    canvas.restoreSessionVersions('sess-223', [
      {
        kind: 'text',
        title: '关于园区安全生产的通知',
        data: '第一版初稿正文',
        workflowId: 'wf-keep-1',
        workflowStatus: 'draft',
        docType: 'gongwen',
      },
    ])
    assert.equal(canvas.content?.workflowId, 'wf-keep-1')

    canvas.saveManualRevision({
      kind: 'text',
      title: '关于园区安全生产的通知',
      data: '第二版在线修订正文',
      workflowId: 'wf-keep-1',
      workflowStatus: 'draft',
      docType: 'gongwen',
    })

    // Simulate page reload / fresh Pinia instance restoring the session
    setActivePinia(createPinia())
    const restoredCanvas = useChatCanvasStore()
    restoredCanvas.restoreSessionVersions('sess-223', [
      {
        kind: 'text',
        title: '关于园区安全生产的通知',
        data: '第一版初稿正文',
        workflowId: 'wf-keep-1',
        workflowStatus: 'draft',
        docType: 'gongwen',
      },
    ])
    assert.equal(restoredCanvas.content?.data, '第二版在线修订正文')
    assert.equal(restoredCanvas.content?.workflowId, 'wf-keep-1')
    assert.equal(restoredCanvas.versions.length, 2)
  } finally {
    ;(globalThis as any).localStorage = prevStorage
  }

  const panelSource = readFileSync(new URL('../../components/chat/CanvasPanel.vue', import.meta.url), 'utf8')
  assert.match(panelSource, /saveDocumentDraft\(tenantId,\s*cur\.workflowId/)
  assert.match(panelSource, /canvas\.saveManualRevision\(/)
})

test('P1-03: deploymentCapabilities store only sets loaded=true on success (no negative caching on failure)', () => {
  const source = readFileSync(new URL('../../stores/deploymentCapabilities.ts', import.meta.url), 'utf8')
  assert.match(source, /loadError\.value = ''\s+loaded\.value = true/)
  assert.match(source, /loaded\.value = false/)
  assert.doesNotMatch(source, /finally\s*\{\s*loaded\.value\s*=\s*true/)
})

test('P1-05..P1-09 & P2-10..P2-16: active tenant, Settings unknown section fallback, workflow guards, highlight, and role gates', () => {
  const kbModal = readFileSync(new URL('../knowledge/KnowledgeBaseEditorModal.vue', import.meta.url), 'utf8')
  assert.match(kbModal, /const tenantId = authStore\.effectiveTenantId \?\? authStore\.currentTenantId/)

  const autoEditor = readFileSync(new URL('../automation/AutomationEditor.vue', import.meta.url), 'utf8')
  assert.match(autoEditor, /const tenantId = authStore\.effectiveTenantId \|\| authStore\.currentTenantId/)

  const settings = readFileSync(new URL('../settings/Settings.vue', import.meta.url), 'utf8')
  assert.match(settings, /!navItems\.value\.some\(\(item\) => item\.key === normalizedSection\)/)
  assert.match(settings, /t\('settings\.departments'\)/)

  const modelSettings = readFileSync(new URL('../settings/ModelSettings.vue', import.meta.url), 'utf8')
  const modelListEnd = modelSettings.indexOf('<t-dialog')
  const poolPos = modelSettings.indexOf('<ModelPoolSettings')
  assert.ok(poolPos > 0 && poolPos < modelListEnd, 'ModelPoolSettings must live inside scrollable .model-list')

  const deptCatalog = readFileSync(new URL('../knowledge/DepartmentCatalogPanel.vue', import.meta.url), 'utf8')
  assert.match(deptCatalog, /Boolean\(props\.personalKbs\?\.length\)/)
  assert.match(deptCatalog, /authStore\.memberships/)

  const wfRunDrawer = readFileSync(new URL('../../components/workflow/WorkflowRunDrawer.vue', import.meta.url), 'utf8')
  assert.match(wfRunDrawer, /const savedId = await props\.beforeRun\(\)\s+if \(!savedId\)\s*\{\s*return\s*\}/)

  const wfOrch = readFileSync(new URL('../workflow/WorkflowOrchestratorView.vue', import.meta.url), 'utf8')
  assert.match(wfOrch, /if \(isDirty\.value \|\| !wfId\)\s*\{\s*const savedId = await handleSave\(\)\s+if \(!savedId\)/)

  const wfInspector = readFileSync(new URL('../../components/workflow/WorkflowNodeInspector.vue', import.meta.url), 'utf8')
  assert.match(wfInspector, /!\(props\.isPublished && props\.canAdminWorkflow === false\)/)
  assert.match(wfInspector, /if \(props\.beforeDebugRun\)\s*\{\s*const savedId = await props\.beforeDebugRun\(\)\s+if \(!savedId\)/)

  const docWf = readFileSync(new URL('./DocumentWorkflows.vue', import.meta.url), 'utf8')
  assert.match(docWf, /route\.query\.highlight/)
  assert.match(docWf, /authStore\.hasRole\('contributor'\)/)

  const autoList = readFileSync(new URL('../automation/AutomationList.vue', import.meta.url), 'utf8')
  assert.match(autoList, /route\.query\.highlight/)

  const onboarding = readFileSync(new URL('../auth/WorkspaceOnboarding.vue', import.meta.url), 'utf8')
  assert.match(onboarding, /try\s*\{\s*await logoutApi\(\)\s*\}\s*catch/)

  const aliasSettings = readFileSync(new URL('../knowledge/EntityAliasSettings.vue', import.meta.url), 'utf8')
  assert.match(aliasSettings, /\(row\.alias_name \|\| ''\)\.toLowerCase\(\)\.includes\(q\)/)
  assert.match(aliasSettings, /\(row\.canonical_name \|\| ''\)\.toLowerCase\(\)\.includes\(q\)/)

  const login = readFileSync(new URL('../auth/Login.vue', import.meta.url), 'utf8')
  const inviteSlice = login.slice(login.indexOf('if (tokenFromQuery)'), login.indexOf('const dtCode ='))
  assert.match(inviteSlice, /loadDingTalkConfig\(\)/)
  assert.match(inviteSlice, /loadIMSSOConfigs\(\)/)

  const orgApi = readFileSync(new URL('../../api/organization/index.ts', import.meta.url), 'utf8')
  assert.doesNotMatch(orgApi, /export async function updateAgentSharePermission/)

  const chromeLanding = readFileSync(new URL('../integrations/ChromeExtensionLanding.vue', import.meta.url), 'utf8')
  assert.match(chromeLanding, /step === 'api' && canOpenApiSettings/)

  const imPanel = readFileSync(new URL('../../components/IMChannelPanel.vue', import.meta.url), 'utf8')
  assert.match(imPanel, /:disabled="!canEdit"/)

  const portalSettings = readFileSync(new URL('../knowledge/PortalSettings.vue', import.meta.url), 'utf8')
  assert.match(portalSettings, /window\.location\.origin/)
  assert.match(portalSettings, /copyIssuedShareUrl/)

  const extDs = readFileSync(new URL('./ExternalDataSources.vue', import.meta.url), 'utf8')
  assert.equal((extDs.match(/await refreshStats\(\)/g) || []).length >= 3, true)
})

test('P1-10: @ local file mention supports `/` subdirectories, multiple files, and removes backspaced tokens', () => {
  assert.equal(matchTrailingMentionQuery('请检查 @src/components/chat/'), 'src/components/chat/')
  assert.equal(matchTrailingMentionQuery('@frontend/src/App.vue'), 'frontend/src/App.vue')
  assert.equal(matchTrailingMentionQuery('普通文本没有提及'), null)

  const afterFirst = replaceTrailingMentionQuery('看看 @src/comp', 'src/components/A.vue')
  assert.equal(afterFirst, '看看 @src/components/A.vue ')
  const afterSecond = replaceTrailingMentionQuery(`${afterFirst}和 @src/utils/`, 'src/utils/b.ts')
  assert.equal(afterSecond, '看看 @src/components/A.vue 和 @src/utils/b.ts ')

  const fileA: MentionCandidate = { id: 'src/components/A.vue', name: 'src/components/A.vue', kind: 'local_file', allowed: true }
  const fileB: MentionCandidate = { id: 'src/utils/b.ts', name: 'src/utils/b.ts', kind: 'local_file', allowed: true }
  const picked = [fileA, fileB]

  // Both present -> both injected
  assert.deepEqual(
    resolveActiveLocalFileMentions('看看 @src/components/A.vue 和 @src/utils/b.ts 的逻辑', picked).map((m) => m.id),
    ['src/components/A.vue', 'src/utils/b.ts'],
  )

  // User backspaces @src/components/A.vue -> only fileB remains injected!
  assert.equal(hasMentionTokenInText('看看 @src/components/A.vu 和 @src/utils/b.ts', 'src/components/A.vue'), false)
  assert.deepEqual(
    resolveActiveLocalFileMentions('看看 和 @src/utils/b.ts 的逻辑', picked).map((m) => m.id),
    ['src/utils/b.ts'],
  )
})

test('P2-17: all 6 locales expose refined console prompts, settings.departments, and createChat template keys', () => {
  const promptKeys = [
    'knowledgeBase',
    'agents',
    'documentWorkflows',
    'myCollaboration',
    'automations',
    'workflows',
    'artifacts',
    'toolbox',
    'operations',
    'externalDataSources',
    'knowledgeQuality',
    'health',
    'audit',
    'organizations',
    'settings',
  ]
  for (const [localeName, bundle] of Object.entries(LOCALE_BUNDLES)) {
    assert.equal(typeof getLocaleValueAtPath(bundle, 'settings.departments'), 'string', `${localeName} settings.departments`)
    assert.equal(typeof getLocaleValueAtPath(bundle, 'createChat.quickTemplates'), 'string', `${localeName} createChat.quickTemplates`)
    for (const pk of promptKeys) {
      const val = getLocaleValueAtPath(bundle, `officeShell.console.prompts.${pk}`)
      assert.equal(typeof val, 'string', `${localeName} missing prompt ${pk}`)
      assert.ok((val as string).length > 15, `${localeName} prompt ${pk} should be refined descriptive prompt`)
    }
  }
})
