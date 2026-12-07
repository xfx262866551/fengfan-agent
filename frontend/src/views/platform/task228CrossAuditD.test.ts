import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

import {
  BUSINESS_ACTIONS,
  isActionVisible,
  visibleBusinessActions,
} from '../../utils/assistantMentions'
import {
  buildContextualQuickActions,
  hasContributorGuidanceAccess,
  matchLiveDraftIntent,
  resolveEnterpriseWelcome,
  visiblePromptTemplates,
} from '../../utils/assistantSmartGuidance'
import {
  clearWeatherCache,
  fetchRealWeather,
  mapWeatherKindToIsometric,
  normalizeBackendSceneWeather,
} from '../../components/office3d/officeRealWeather'

const here = dirname(fileURLToPath(import.meta.url))
const srcRoot = join(here, '../..')

function readSrc(relPath: string): string {
  return readFileSync(join(srcRoot, relPath), 'utf8')
}

test('X-P0-01: IMChannelPanel preserves stored bot secrets in edit mode when credentials are untouched', () => {
  const src = readSrc('components/IMChannelPanel.vue')

  assert.match(src, /credentials_configured/, 'must inspect credentials_configured from summarized channel')
  assert.match(src, /initialEditCredentials/, 'must snapshot initial edit credentials baseline')
  assert.match(src, /function extractEditedCredentials\(/, 'must compute edited non-empty credentials')
  assert.match(
    src,
    /!formData\.value\.credentials\.bot_token\s*&&\s*!canKeepExistingSecrets/,
    'WeChat edit mode must not block save when credentials_configured is true and no new bot_token was scanned',
  )
  assert.match(
    src,
    /!String\(formData\.value\.credentials\.send_msg_url \|\| ''\)\.trim\(\)\s*&&\s*!canKeepExistingSecrets/,
    'Yunzhijia edit mode must not block save when credentials_configured is true and send_msg_url was untouched',
  )
  assert.match(
    src,
    /\.\.\.\(Object\.keys\(nonEmptyCreds\)\.length > 0 \? \{ credentials: nonEmptyCreds \} : \{\}\)/,
    'updateIMChannel must omit credentials completely when no new secret fields were entered',
  )
})

test('X-P1-05: AgentEditorModal, AgentShareSettings and AgentPromptVersionPanel emit zero 403s on read-only inspection', () => {
  const modal = readSrc('views/agent/AgentEditorModal.vue')
  const share = readSrc('components/AgentShareSettings.vue')
  const promptPanel = readSrc('views/agent/components/AgentPromptVersionPanel.vue')

  assert.match(
    modal,
    /if \(!props\.readOnly && editorMode\.value === 'edit' && editorAgent\.value\?\.id/,
    'share nav item must be hidden in read-only inspection mode',
  )
  assert.match(
    modal,
    /<AgentShareSettings[\s\S]*?v-if="!props\.readOnly && currentSection === 'share'/,
    'AgentShareSettings must not mount eagerly or in read-only mode',
  )
  assert.doesNotMatch(
    modal,
    /v-show="currentSection === 'share'"/,
    'share section must not use v-show eager mounting',
  )

  assert.doesNotMatch(
    share,
    /onMounted\s*\(/,
    'AgentShareSettings must not duplicate immediate watch fetch inside onMounted',
  )

  assert.match(
    promptPanel,
    /async function refreshGateBadges\(\)\s*\{\s*if \(isReadOnly\.value\) return/,
    'AgentPromptVersionPanel.refreshGateBadges must return early when isReadOnly is true',
  )
})

test('X-P1-06 + X-P2-04: Slash actions, Smart Guidance and CanvasPanel align roles for viewer, auditor, contributor and admin', () => {
  // Simulate authStore.hasRole with ROLE_LEVEL = { viewer: 10, auditor: 15, contributor: 20, admin: 30, owner: 40 }
  const ROLE_LEVEL: Record<string, number> = {
    viewer: 10,
    auditor: 15,
    contributor: 20,
    admin: 30,
    owner: 40,
  }
  const makeIdentity = (role: string, isCompanyAdmin = false, isDepartmentAdmin = false) => ({
    isCompanyAdmin,
    isDepartmentAdmin,
    hasRole: (min: 'viewer' | 'contributor' | 'admin' | 'owner') =>
      (ROLE_LEVEL[role] ?? 0) >= (ROLE_LEVEL[min] ?? 999),
  })

  const viewerActions = visibleBusinessActions(makeIdentity('viewer')).map((a) => a.key)
  const auditorActions = visibleBusinessActions(makeIdentity('auditor')).map((a) => a.key)
  const contributorActions = visibleBusinessActions(makeIdentity('contributor')).map((a) => a.key)
  const adminActions = visibleBusinessActions(makeIdentity('admin')).map((a) => a.key)
  const ownerActions = visibleBusinessActions(makeIdentity('owner')).map((a) => a.key)

  const docsSubmitAction = BUSINESS_ACTIONS.find((a) => a.key === 'docs.submit')!
  const auditTrailAction = BUSINESS_ACTIONS.find((a) => a.key === 'audit.trail')!
  assert.equal(docsSubmitAction.minRole, 'contributor')
  assert.equal(auditTrailAction.minRole, 'auditor')

  // audit.trail: auditor, admin, owner allowed; viewer & contributor excluded
  assert.equal(viewerActions.includes('audit.trail'), false)
  assert.equal(contributorActions.includes('audit.trail'), false)
  assert.equal(auditorActions.includes('audit.trail'), true)
  assert.equal(adminActions.includes('audit.trail'), true)
  assert.equal(ownerActions.includes('audit.trail'), true)

  // Explicit role property also works when mock hasRole only knows 4 legacy roles
  assert.equal(
    isActionVisible(auditTrailAction, {
      isCompanyAdmin: false,
      isDepartmentAdmin: false,
      role: 'auditor',
      hasRole: (r) => r === 'viewer',
    }),
    true,
  )

  // docs.submit: contributor, admin, owner allowed; viewer & auditor excluded
  assert.equal(viewerActions.includes('docs.submit'), false)
  assert.equal(auditorActions.includes('docs.submit'), false)
  assert.equal(contributorActions.includes('docs.submit'), true)
  assert.equal(adminActions.includes('docs.submit'), true)

  // Smart guidance templates & chips
  const viewerGuidance = { isCompanyAdmin: false, isDepartmentAdmin: false, isAdmin: false, isContributor: false }
  const contributorGuidance = { isCompanyAdmin: false, isDepartmentAdmin: false, isAdmin: false, isContributor: true }

  assert.equal(hasContributorGuidanceAccess(viewerGuidance), false)
  assert.equal(hasContributorGuidanceAccess(contributorGuidance), true)

  assert.equal(
    visiblePromptTemplates(viewerGuidance).some((t) => t.key === 'docs.submit'),
    false,
    'viewer must not see docs.submit template',
  )
  assert.equal(
    visiblePromptTemplates(contributorGuidance).some((t) => t.key === 'docs.submit'),
    true,
    'contributor must see docs.submit template',
  )

  const viewerChips = buildContextualQuickActions({
    identity: viewerGuidance,
    isUnassigned: false,
    campusView: 'overview',
    totalMembers: 5,
    workingMembers: 2,
    pendingMembers: [],
    aiSeatCount: 1,
  })
  assert.equal(viewerChips.some((c) => c.templateKey === 'docs.submit'), false)
  assert.equal(matchLiveDraftIntent('起草一份通知公文', viewerGuidance)?.templateKey, 'kb.ask')
  assert.equal(matchLiveDraftIntent('起草一份通知公文', contributorGuidance)?.templateKey, 'docs.submit')

  const viewerDocWelcome = resolveEnterpriseWelcome({
    routeName: 'documentWorkflows',
    identity: viewerGuidance,
  })
  assert.ok(viewerDocWelcome)
  assert.ok(!viewerDocWelcome.starters.some((s) => s.includes('进入审批') || s.includes('提交审批')))

  // CanvasPanel gates submit-for-review and draft revision edit/save controls on contributor role
  const canvasSrc = readSrc('components/chat/CanvasPanel.vue')
  assert.match(canvasSrc, /const canWriteWorkflow = computed\(\(\) => authStore\.hasRole\('contributor'\)\)/)
  assert.match(canvasSrc, /v-else-if="canWriteWorkflow"[\s\S]*?@click="handleSubmitForReview"/)
  assert.match(canvasSrc, /v-if="canWriteWorkflow"[\s\S]*?@click="toggleDocEdit"/)
  assert.match(canvasSrc, /v-if="isEditingDoc && canWriteWorkflow"/)
})

test('X-P1-12: Sandbox skill install SSE streams refresh token on 401 and retry once cleanly', () => {
  const progressSrc = readSrc('composables/useConfigSkillInstallProgress.ts')
  const timelineSrc = readSrc('components/SkillInstallTimeline.vue')

  for (const [label, src] of [
    ['useConfigSkillInstallProgress.ts', progressSrc],
    ['SkillInstallTimeline.vue', timelineSrc],
  ] as const) {
    assert.match(
      src,
      /import\s*\{\s*refreshAccessTokenShared\s*\}\s*from\s*'@\/utils\/request'/,
      `${label} must import refreshAccessTokenShared from @/utils/request`,
    )
    assert.match(
      src,
      /response\.status === 401 && !authRefreshed/,
      `${label} must guard 401 token refresh to a single retry`,
    )
    assert.match(src, /await refreshAccessTokenShared\(\)/, `${label} must await refreshAccessTokenShared()`)
  }
})

test('X-P0-02 + X-P1-13 + X-P1-15 + X-P2-08: Workflow IDE scrubs header_rows, renders loop while/step_type inputs, deep-links run_id, and guards non-admin data sources', () => {
  const inspector = readSrc('components/workflow/WorkflowNodeInspector.vue')
  const orchestrator = readSrc('views/workflow/WorkflowOrchestratorView.vue')
  const runDrawer = readSrc('components/workflow/WorkflowRunDrawer.vue')
  const automationEditor = readSrc('views/automation/AutomationEditor.vue')

  // X-P0-02: never read or persist header_rows in node.config
  assert.match(inspector, /const localHttpHeaderRows = ref<Array<\{\s*key:\s*string;\s*value:\s*string\s*\}>>\(\[\]\)/)
  assert.match(inspector, /delete nextConfig\.header_rows/)
  assert.doesNotMatch(inspector, /cfg\.value\.header_rows/, 'must never read cfg.value.header_rows')
  assert.doesNotMatch(inspector, /header_rows:\s*rows/, 'must never persist header_rows into node.config')

  // X-P1-15: loop mode === 'while' & step_type forms
  assert.match(inspector, /v-else-if="cfg\.mode === 'while'"/)
  assert.match(inspector, /patchConfig\('left_expr'/)
  assert.match(inspector, /patchConfig\('operator'/)
  assert.match(inspector, /patchConfig\('right_expr'/)
  assert.match(inspector, /effectiveLoopStepType === 'llm'/)
  assert.match(inspector, /effectiveLoopStepType === 'sub_agent'/)
  assert.match(inspector, /effectiveLoopStepType === 'code'/)
  assert.match(inspector, /patchLoopStepField\('prompt'/)
  assert.match(inspector, /patchLoopStepField\('agent_id'/)
  assert.match(inspector, /patchLoopStepField\('code'/)

  // X-P1-13: WorkflowOrchestratorView deep-link handling (params.workflowId || query.id, preserve run_id, open drawer & load run)
  assert.match(orchestrator, /route\.params\.workflowId/)
  assert.match(orchestrator, /route\.query\.id/)
  assert.match(orchestrator, /route\.query\.run_id/)
  assert.match(
    orchestrator,
    /\(\) => \[route\.params\.workflowId,\s*route\.query\.id,\s*route\.query\.run_id\]/,
    'must watch workflowId, query.id, and query.run_id for in-page approval todo navigation',
  )
  assert.match(orchestrator, /:selected-run-id="deepLinkedRunId"/)
  assert.match(runDrawer, /selectedRunId\?:\s*string/)
  assert.match(runDrawer, /selectHistoryRun\(targetRunId\)/)

  // X-P2-08: non-admin guard on listExternalDataSources
  assert.match(
    orchestrator,
    /if \(!authStore\.hasRole\('admin'\) && !authStore\.isCompanyAdmin\)\s*\{\s*dataSources\.value = \[\]\s*return\s*\}/,
  )
  assert.match(
    automationEditor,
    /if \(!authStore\.hasRole\('admin'\) && !authStore\.isCompanyAdmin\)\s*\{\s*enabledDataSources\.value = \[\]\s*return\s*\}/,
  )
})

test('X-P1-16: EvalPanel hides target selectors on NL2SQL tab, consumes cross-department target-catalog, and ReleaseGateBlockedDialog hides goEval for non-company-admins', async () => {
  const evalPanel = readSrc('views/settings/EvalPanel.vue')
  const evalApiSrc = readSrc('api/eval/index.ts')
  const gateDialog = readSrc('components/ReleaseGateBlockedDialog.vue')

  // Tab 3 (nl2sql) template slice must NOT render target agent/version/workflow selectors
  const nl2sqlSection = evalPanel.split("activeTab === 'nl2sql'")[1]?.split('<!-- ==================== Tab 4')[0] || ''
  assert.ok(nl2sqlSection.length > 0, 'NL2SQL tab section must exist')
  assert.doesNotMatch(nl2sqlSection, /selectedEvalAgentId/, 'NL2SQL tab must hide target Agent selector')
  assert.doesNotMatch(nl2sqlSection, /selectedEvalPromptVersion/, 'NL2SQL tab must hide target PromptVersion selector')
  assert.doesNotMatch(nl2sqlSection, /selectedEvalWorkflowId/, 'NL2SQL tab must hide target Workflow selector')

  // triggerDeepSuite('nl2sql') forces empty target IDs
  assert.match(
    evalPanel,
    /isNl2sql\s*\?\s*\{\s*agentId:\s*'',\s*promptVersion:\s*0,\s*workflowId:\s*'',\s*sync:\s*false\s*\}/,
  )

  // Cross-department target catalog & [tenant_name] label formatting
  assert.match(evalPanel, /getEvalTargetCatalog\(\)/)
  assert.match(evalPanel, /`\[\$\{a\.tenant_name\}\]\s*\$\{a\.name\}`/)
  assert.match(evalPanel, /`\[\$\{w\.tenant_name\}\]\s*\$\{w\.name\}\s*\(v\$\{w\.version\}\)`/)

  // Verify getEvalTargetCatalog runtime behavior in api/eval/index.ts
  const calls: string[] = []
  const compiled = ts.transpileModule(evalApiSrc, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const exportsObj: Record<string, any> = {}
  runInNewContext(compiled, {
    exports: exportsObj,
    URLSearchParams,
    require(name: string) {
      if (name === '@/utils/request') {
        return {
          get: async (url: string) => {
            calls.push(url)
            return {
              success: true,
              data: {
                agents: [
                  {
                    id: 'ag-child-1',
                    name: '财务审核助手',
                    tenant_id: 2,
                    tenant_name: '财务部',
                    prompt_versions: [{ version: 2, label: 'v2 · 合规版', status: 'active' }],
                  },
                ],
                workflows: [
                  {
                    id: 'wf-child-1',
                    name: '报销审批流',
                    version: 3,
                    status: 'published',
                    tenant_id: 2,
                    tenant_name: '财务部',
                  },
                ],
              },
            }
          },
          post: async () => ({}),
          put: async () => ({}),
        }
      }
      throw new Error(`Unexpected import: ${name}`)
    },
  })
  const catalog = await exportsObj.getEvalTargetCatalog()
  assert.deepEqual(calls, ['/api/v1/eval/target-catalog'])
  assert.equal(catalog.agents[0].tenant_name, '财务部')
  assert.equal(catalog.workflows[0].name, '报销审批流')

  // ReleaseGateBlockedDialog hides goEval button when !authStore.isCompanyAdmin
  assert.match(gateDialog, /v-if="authStore\.isCompanyAdmin"[\s\S]*?@click="goEval"/)
})

test('X-P1-17 + X-P2-09: OfficeCollaborationView gates human colleague ledger button and officeRealWeather reuses getOfficeWeather + scene_weather', async () => {
  const officeView = readSrc('views/platform/OfficeCollaborationView.vue')
  const weatherSrc = readSrc('components/office3d/officeRealWeather.ts')

  // Human colleague drawer ledger button gated on canAudit || self
  assert.match(
    officeView,
    /v-if="selectedEmployee\.backendUserId && \(canAudit \|\| selectedEmployee\.backendUserId === authStore\.user\?\.id\)"[\s\S]*?openLedger\(selectedEmployee\.backendUserId\)/,
  )
  // Quick-bar ledger button gated for human peers while allowing AI seats / self / canAudit
  assert.match(
    officeView,
    /v-if="selectedEmployee\.backendUserId && \(selectedEmployee\.isAI \|\| canAudit \|\| selectedEmployee\.backendUserId === authStore\.user\?\.id\)"[\s\S]*?openLedger\(selectedEmployee\.backendUserId\)/,
  )

  // officeRealWeather uses getOfficeWeather from @/api/officeConfig and has zero raw /api/v1/office/weather fetch
  assert.match(weatherSrc, /@\/api\/officeConfig/)
  assert.match(weatherSrc, /getOfficeWeather\(/)
  assert.doesNotMatch(weatherSrc, /fetch\(`\/api\/v1\/office\/weather/)

  // Verify scene_weather normalization across all 5 valid backend scene values
  assert.equal(normalizeBackendSceneWeather('clear'), 'clear')
  assert.equal(normalizeBackendSceneWeather('breeze'), 'blossom')
  assert.equal(mapWeatherKindToIsometric(normalizeBackendSceneWeather('breeze')!), 'breeze')
  assert.equal(normalizeBackendSceneWeather('blossom'), 'blossom')
  assert.equal(normalizeBackendSceneWeather('rain'), 'rain')
  assert.equal(normalizeBackendSceneWeather('snow'), 'snow')
  assert.equal(normalizeBackendSceneWeather('invalid_mode'), null)

  // Verify fetchRealWeather rounds lat/lon to 2 decimals and applies d.scene_weather
  clearWeatherCache()
  let capturedCoords: [number, number] | null = null
  const snap = await fetchRealWeather(31.23456, 121.4789, async (lat, lon) => {
    capturedCoords = [lat, lon]
    return {
      data: {
        temperature_c: 19.5,
        humidity_pct: 68,
        weather_code: 1,
        wind_speed_kmh: 14,
        scene_weather: 'rain',
        condition_label: '阵雨转阴',
        degraded: false,
      },
    }
  })
  assert.deepEqual(capturedCoords, [31.23, 121.48])
  assert.ok(snap)
  assert.equal(snap.weatherKind, 'rain')
  assert.equal(snap.conditionLabel, '阵雨转阴')
  assert.equal(snap.degraded, false)
  clearWeatherCache()
})
