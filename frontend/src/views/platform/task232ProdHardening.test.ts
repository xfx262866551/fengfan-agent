import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { runInNewContext } from 'node:vm'
import * as vue from 'vue'
import { effectScope, nextTick, reactive } from 'vue'
import ts from 'typescript'

import {
  buildProtectedFileRequest,
  fetchProtectedFile,
  isProtectedFileProxyPath,
  prependApiBaseUrl,
  resolveCurrentCacheIdentity,
  setDefaultProtectedFileAccess,
} from '../../utils/protectedFileAccess'
import {
  clearProtectedImageCache,
  resolveCanvasImageUrl,
} from '../../utils/protectedImageLoader'
import { OfficeSimEngine } from '../../components/office3d/officeSimEngine'

const here = dirname(fileURLToPath(import.meta.url))
const srcRoot = join(here, '../..')

function readSrc(relPath: string): string {
  return readFileSync(join(srcRoot, relPath), 'utf8')
}

function makeMemoryStorage() {
  const map = new Map<string, string>()
  return {
    map,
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

test('PROD-P0-06①: protectedFileAccess subpath prefixing, 401 single-flight refresh, and logout blob cache wipe', async () => {
  const storage = makeMemoryStorage()
  const prevStorage = (globalThis as any).localStorage
  const prevFetch = globalThis.fetch
  const prevCreateObj = URL.createObjectURL
  const prevRevokeObj = URL.revokeObjectURL
  const revoked: string[] = []
  let blobSeq = 0

  ;(globalThis as any).localStorage = storage
  URL.createObjectURL = () => `blob:test-protected-${++blobSeq}`
  URL.revokeObjectURL = (u: string) => {
    revoked.push(u)
  }

  try {
    setDefaultProtectedFileAccess(null)
    storage.setItem('weknora_token', 'expired-tok')
    storage.setItem('weknora_selected_tenant_id', '42')
    storage.setItem('weknora_user', JSON.stringify({ id: 'user-a' }))

    assert.equal(prependApiBaseUrl('/files?file_path=x', '/weknora/'), '/weknora/files?file_path=x')
    assert.equal(prependApiBaseUrl('/weknora/files?file_path=x', '/weknora'), '/weknora/files?file_path=x')
    assert.equal(isProtectedFileProxyPath('/weknora/files', '/weknora'), true)
    assert.equal(isProtectedFileProxyPath('/weknora/api/v1/knowledge-bases/kb1/files', '/weknora'), true)

    const req = buildProtectedFileRequest('resource://doc/1.png', { mode: 'tenant' }, '/weknora')
    assert.ok(req)
    assert.ok(req.url.startsWith('/weknora/files?file_path='))
    assert.equal(req.headers.Authorization, 'Bearer expired-tok')
    assert.equal(req.headers['X-Tenant-ID'], '42')

    const seenAuthHeaders: string[] = []
    globalThis.fetch = (async (_input: any, init?: RequestInit) => {
      const h = (init?.headers || {}) as Record<string, string>
      seenAuthHeaders.push(h.Authorization || '')
      if (seenAuthHeaders.length === 1) {
        return new Response('unauthorized', { status: 401 })
      }
      return new Response('png-bytes', { status: 200, headers: { 'Content-Type': 'image/png' } })
    }) as any

    let refreshCount = 0
    const resp = await fetchProtectedFile(req, {
      refreshAccessToken: async () => {
        refreshCount++
        return 'fresh-tok'
      },
    })
    assert.equal(resp.status, 200)
    assert.equal(refreshCount, 1)
    assert.deepEqual(seenAuthHeaders, ['Bearer expired-tok', 'Bearer fresh-tok'])

    // Embed mode must never attempt JWT refresh on 401
    const embedReq = buildProtectedFileRequest(
      'resource://doc/2.png',
      { mode: 'embed', channelId: 'ch-1', token: 'emb-tok' },
      '/weknora',
    )
    assert.ok(embedReq)
    assert.ok(embedReq.url.startsWith('/weknora/api/v1/embed/ch-1/files?'))
    let embedRefreshCalled = false
    globalThis.fetch = (async () => new Response('unauthorized', { status: 401 })) as any
    const embedResp = await fetchProtectedFile(embedReq, {
      refreshAccessToken: async () => {
        embedRefreshCalled = true
        return 'should-not-happen'
      },
    })
    assert.equal(embedResp.status, 401)
    assert.equal(embedRefreshCalled, false)

    // Cache identity scopes by user + tenant and clearProtectedImageCache revokes blob URLs
    const idA = resolveCurrentCacheIdentity()
    storage.setItem('weknora_user', JSON.stringify({ id: 'user-b' }))
    const idB = resolveCurrentCacheIdentity()
    assert.notEqual(idA.cacheScope, idB.cacheScope)

    globalThis.fetch = (async () => new Response('img', { status: 200 })) as any
    const blobUrl = await resolveCanvasImageUrl('resource://poster/hero.png')
    assert.equal(blobUrl, 'blob:test-protected-1')
    clearProtectedImageCache()
    assert.ok(revoked.includes('blob:test-protected-1'))

    const authStoreSrc = readSrc('stores/auth.ts')
    assert.match(authStoreSrc, /clearProtectedImageCache\(\)/, 'auth store must wipe protected blob URLs on logout/switch')
  } finally {
    clearProtectedImageCache()
    ;(globalThis as any).localStorage = prevStorage
    globalThis.fetch = prevFetch
    URL.createObjectURL = prevCreateObj
    URL.revokeObjectURL = prevRevokeObj
  }
})

test('PROD-P0-06② & ③: DocumentWorkflows handles null versions and Departments saveSpace uses PATCH', () => {
  const docWfSrc = readSrc('views/platform/DocumentWorkflows.vue')
  assert.match(docWfSrc, /v-for="v in \(detail\.versions \|\| \[\]\)"/)
  assert.match(docWfSrc, /const versions = detail\.value\?\.versions \|\| \[\]/)
  assert.match(docWfSrc, /resp\.data\?\.versions\?\.\[0\]\?\.id \|\| ''/)

  const deptsSrc = readSrc('views/settings/Departments.vue')
  assert.match(deptsSrc, /import \{ updateOfficeDepartment \} from '@\/api\/officeConfig'/)
  assert.match(deptsSrc, /async function saveSpace\(\)[\s\S]*?await updateOfficeDepartment\(/)
})

test('PROD-P0-09①: AgentEditorModal locks system_prompt read-only when active_prompt_version > 0 or ab_test_config.control > 0', () => {
  const src = readSrc('views/agent/AgentEditorModal.vue')
  assert.match(src, /const hasActiveABTest =/)
  assert.match(src, /\(ab\.control \?\? 0\) > 0/)
  assert.match(src, /const isPromptVersionManaged = computed\(\(\) => \{/)
  assert.match(src, /\(editingAgent\.active_prompt_version \?\? 0\) > 0 \|\| hasActiveABTest\(editingAgent\.ab_test_config\)/)
  assert.match(src, /data-testid="system-prompt-version-lock-alert"/)
  assert.match(src, /:readonly="isPromptVersionManaged"/)
  assert.match(src, /if \(isPromptVersionManaged\.value\) return;/)
})

test('PROD-P1-02①: IMChannelPanel exposes approval_webhook_url for dingtalk, feishu, and wecom with diff/clear support', () => {
  const src = readSrc('components/IMChannelPanel.vue')
  const matches = src.match(/formData\.credentials\.approval_webhook_url/g) || []
  assert.equal(matches.length, 3, 'approval_webhook_url input must be present for wecom, feishu, and dingtalk')
  assert.match(src, /CLEARABLE_OPTIONAL_CREDENTIAL_KEYS\s*=\s*new Set\(\['approval_webhook_url'\]\)/)

  const fnMatch = src.match(/const CLEARABLE_OPTIONAL_CREDENTIAL_KEYS[\s\S]*?function extractEditedCredentials\([\s\S]*?^\}/m)?.[0]
  assert.ok(fnMatch, 'expected extractEditedCredentials definition')
  const compiled = ts.transpileModule(`${fnMatch}\nglobalThis.__fn = extractEditedCredentials;`, {
    compilerOptions: { target: ts.ScriptTarget.ES2022 },
  }).outputText
  const ctx: Record<string, any> = {}
  runInNewContext(compiled, { globalThis: ctx })
  const extractEditedCredentials = (cur: any, base: any) => ({ ...ctx.__fn(cur, base) })

  assert.deepEqual(extractEditedCredentials({ approval_webhook_url: '' }, {}), {})
  assert.deepEqual(
    extractEditedCredentials({ approval_webhook_url: '  https://hooks.example.com/1  ' }, {}),
    { approval_webhook_url: 'https://hooks.example.com/1' },
  )
  assert.deepEqual(
    extractEditedCredentials({ approval_webhook_url: '' }, { approval_webhook_url: 'https://hooks.example.com/1' }),
    { approval_webhook_url: '' },
  )
  assert.deepEqual(
    extractEditedCredentials({ app_secret: '', approval_webhook_url: 'https://hooks.example.com/1' }, { approval_webhook_url: 'https://hooks.example.com/1' }),
    {},
  )
})

test('PROD-P1-03: Workflow orchestrator removes event trigger, validates JSON, resumes approve/reject async with SSE, and filters approver roles', () => {
  const inspectorSrc = readSrc('components/workflow/WorkflowNodeInspector.vue')
  const triggerBlock = inspectorSrc.match(/const triggerTypeOptions = computed\(\(\) => \[[\s\S]*?\]\)/)?.[0]
  assert.ok(triggerBlock)
  assert.doesNotMatch(triggerBlock, /value:\s*'event'/, 'unwired event trigger must be removed')
  assert.match(triggerBlock, /value:\s*'manual'/)
  assert.match(triggerBlock, /value:\s*'scheduled'/)
  assert.match(triggerBlock, /value:\s*'webhook'/)

  const drawerSrc = readSrc('components/workflow/WorkflowRunDrawer.vue')
  assert.match(drawerSrc, /function parseInputPayload\(\): Record<string, any> \| null/)
  assert.match(drawerSrc, /if \(!parsed \|\| typeof parsed !== 'object' \|\| Array\.isArray\(parsed\)\)/)
  assert.match(drawerSrc, /MessagePlugin\.warning\(copy\.value\.toasts\.invalidInputJson\)/)
  assert.match(drawerSrc, /async function handleStartRun\(\) \{\s*const payload = parseInputPayload\(\)\s*if \(!payload\) return/)
  assert.match(
    drawerSrc,
    /async function handleApprove[\s\S]*?approveWorkflowNode\([\s\S]*?false,\s*\)[\s\S]*?currentRun\.value = updated[\s\S]*?if \(updated\.status === 'running'\)\s*\{\s*attachStream\(updated\.id\)/,
  )
  assert.match(
    drawerSrc,
    /async function handleReject[\s\S]*?rejectWorkflowNode\([\s\S]*?false,\s*\)[\s\S]*?currentRun\.value = updated[\s\S]*?if \(updated\.status === 'running'\)\s*\{\s*attachStream\(updated\.id\)/,
  )

  const orchSrc = readSrc('views/workflow/WorkflowOrchestratorView.vue')
  assert.match(orchSrc, /import \{ fetchAllTenantMembers \} from '@\/api\/tenant\/members'/)
  assert.match(orchSrc, /await fetchAllTenantMembers\(Number\(tid\)\)/)
  assert.match(orchSrc, /new Set\(\['owner', 'admin', 'contributor'\]\)/)
})

test('PROD-P1-07: Office description hydrates from backend and clears to empty string; chat page context uses session_id ref', () => {
  const viewSrc = readSrc('views/platform/OfficeCollaborationView.vue')
  const descPayloadMatches = viewSrc.match(/description:\s*payload\.description\.trim\(\)/g) || []
  assert.equal(descPayloadMatches.length, 2, 'dept-create and dept-edit must both persist description in office_config')

  const memStorage = makeMemoryStorage()
  const engine = new OfficeSimEngine({
    storage: {
      getItem: memStorage.getItem,
      setItem: memStorage.setItem,
    },
  })
  engine.syncFromBackend(
    [
      {
        tenant_id: 10,
        name: '研发部',
        floor_no: 1,
        sort_order: 10,
        is_hq: false,
        total_members: 3,
        working_members: 1,
        ai_seat_count: 1,
        description: '后端持久化描述',
      },
    ],
    [],
  )
  assert.equal(engine.getSnapshot().departments[0]?.description, '后端持久化描述')

  // Clearing description to empty string must take effect immediately and survive sync
  engine.setDepartmentRoomMeta(10, { description: '' })
  assert.equal(engine.getSnapshot().departments[0]?.description, '')
  engine.syncFromBackend(
    [
      {
        tenant_id: 10,
        name: '研发部',
        floor_no: 1,
        sort_order: 10,
        is_hq: false,
        total_members: 3,
        working_members: 1,
        ai_seat_count: 1,
      },
    ],
    [],
  )
  assert.equal(engine.getSnapshot().departments[0]?.description, '')

  const chatSrc = readSrc('views/chat/index.vue')
  assert.match(chatSrc, /const currentSessionId = String\(session_id\.value \|\| ''\)/)
  assert.match(chatSrc, /askedMessage\.value = \{ sessionId: String\(session_id\.value \|\| ''\), messageId \}/)
  assert.doesNotMatch(chatSrc, /asked\.sessionId !== props\.session_id/)
})

test('PROD-P1-13: localProject sensitive write guard, TenantMembers audit reset & subpath invite URL, PortalSettings reset, raw fetch 401/HTML guards, and BudgetQuotaPanel guards', async () => {
  const localProjSrc = readSrc('stores/localProject.ts')
  assert.match(
    localProjSrc,
    /case 'local_write':[\s\S]*?isSensitiveCredentialProjectPath\(targetPath\)[\s\S]*?if \(accessMode\.value === 'confirm' \|\| sensitiveTarget\)/,
  )
  assert.match(
    localProjSrc,
    /case 'local_edit':[\s\S]*?isSensitiveCredentialProjectPath\(targetPath\)[\s\S]*?if \(accessMode\.value === 'confirm' \|\| sensitiveTarget\)/,
  )

  const membersSrc = readSrc('views/settings/TenantMembers.vue')
  assert.match(membersSrc, /getApiBaseUrl\(\)/)
  assert.match(
    membersSrc,
    /auditEntries\.value = \[\]\s*auditCursor\.value = 0\s*auditHasMore\.value = true\s*auditLoadedOnce\.value = false\s*auditError\.value = ''/,
  )
  assert.match(membersSrc, /if \(auditDrawerVisible\.value\)\s*\{\s*void loadAuditLog\(true\)/)

  const portalSrc = readSrc('views/knowledge/PortalSettings.vue')
  const resetCount = (portalSrc.match(/accessMode\.value = 'department_auth'/g) || []).length
  assert.ok(resetCount >= 4, 'PortalSettings must reset form fields on kbId switch, unpublished KB, and unpublish')

  // Verify exportDirectivesBlob retries on 401 with refreshAccessTokenShared
  const collabSource = readSrc('api/officeCollaboration.ts')
  const compiled = ts.transpileModule(collabSource, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const storage = makeMemoryStorage()
  storage.setItem('weknora_token', 'old-jwt')
  const auths: string[] = []
  let refreshedTimes = 0
  const exportsObj: Record<string, any> = {}
  runInNewContext(compiled, {
    exports: exportsObj,
    localStorage: storage,
    fetch: async (_url: string, init?: RequestInit) => {
      auths.push((init?.headers as Record<string, string>).Authorization)
      if (auths.length === 1) return new Response('expired', { status: 401 })
      return new Response('id\n1', { status: 200, headers: { 'Content-Type': 'text/csv' } })
    },
    require(name: string) {
      if (name === '@/utils/request') {
        return {
          get: () => {},
          post: () => {},
          put: () => {},
          refreshAccessTokenShared: async () => {
            refreshedTimes++
            return 'new-jwt'
          },
        }
      }
      if (name === '@/utils/api-base') return { getApiBaseUrl: () => '/app' }
      throw new Error(`Unexpected import: ${name}`)
    },
  })
  const exported = await exportsObj.exportDirectivesBlob(5, 'csv')
  assert.equal(await exported.text(), 'id\n1')
  assert.equal(refreshedTimes, 1)
  assert.deepEqual(auths, ['Bearer old-jwt', 'Bearer new-jwt'])

  const initSrc = readSrc('api/initialization/index.ts')
  assert.match(initSrc, /refreshAccessTokenShared/)
  assert.match(initSrc, /response\.status === 401/)
  assert.match(initSrc, /await response\.text\(\)/)
  assert.match(initSrc, /if \(!response\.ok\)/)

  const budgetSrc = readSrc('views/platform/BudgetQuotaPanel.vue')
  assert.match(budgetSrc, /function canManageRow\(row: BudgetQuotaView\): boolean/)
  assert.match(budgetSrc, /<t-space v-if="canManageRow\(row\)"/)
  assert.match(budgetSrc, /form\.scope_type === 'department' && !form\.department_tenant_id/)
  assert.match(budgetSrc, /form\.scope_type === 'user' && !String\(form\.scope_id \|\| ''\)\.trim\(\)/)
})

test('PROD-P2-03 (FE) & PROD-P2-08: SystemSettings enterprise sections, resource cleanups, ModelPoolSettings fields, usePromptDock expiry clock, and WorkspaceOnboarding redirect', async () => {
  const sysSrc = readSrc('views/system/SystemSettings.vue')
  const expectedEnterpriseKeys = [
    'enterprise.org_structure',
    'enterprise.tier_write_gate',
    'enterprise.agent_scope_by_permission',
    'enterprise.im_zero_trust',
    'enterprise.security_watermark_enabled',
    'enterprise.graph_hybrid_retrieval',
    'enterprise.agent_input_filter',
    'enterprise.agent_input_filter_mode',
    'enterprise.agent_input_filter_extra_rules',
    'enterprise.agent_output_guard',
    'enterprise.agent_output_guard_mode',
    'enterprise.agent_tool_whitelist',
    'enterprise.agent_tool_whitelist_mode',
    'enterprise.agent_confirm_risky',
    'enterprise.eval_console',
    'enterprise.eval_release_gate',
    'enterprise.eval_release_gate_mode',
  ]
  for (const key of expectedEnterpriseKeys) {
    assert.ok(sysSrc.includes(`'${key}'`), `SystemSettings must categorize ${key}`)
  }
  const highRiskBlock = sysSrc.match(/const HIGH_RISK_KEYS = new Set<string>\(\[[\s\S]*?\]\)/)?.[0]
  assert.ok(highRiskBlock)
  assert.ok(highRiskBlock.includes("'enterprise.org_structure'"))
  assert.ok(highRiskBlock.includes("'enterprise.im_zero_trust'"))
  assert.ok(highRiskBlock.includes("'enterprise.eval_release_gate'"))

  const inputFieldSrc = readSrc('components/Input-field.vue')
  assert.match(inputFieldSrc, /onUnmounted\(\(\) => \{[\s\S]*?uploadedImages\.value\.forEach[\s\S]*?URL\.revokeObjectURL\(img\.preview\)/)

  const canvasSrc = readSrc('components/chat/CanvasPanel.vue')
  assert.match(canvasSrc, /onBeforeUnmount\(\(\) => \{\s*stopResize\(\)\s*\}\)/)
  assert.match(canvasSrc, /saveBlob\(blob,\s*safeFileName\(canvas\.content\?\.title \|\| 'datacenter',\s*'csv'\)\)/)
  assert.doesNotMatch(canvasSrc, /\$\{safeFileName\([^)]*\)\}\.csv/)

  const modelPoolSrc = readSrc('views/settings/ModelPoolSettings.vue')
  // 成员行必须用 v-model 双向绑定。早期这里是 :model-value 单向绑定，配合
  // 异步 @change 保存，快速连点 +/- 时组件内部值与 member 上的值会短暂分离，
  // 导致后到的响应把数字覆盖回旧值（表现为点了没反应），而且每点一次都会
  // 发一次请求并弹一次「成员配置已更新」。
  assert.match(modelPoolSrc, /v-model="member\.priority"\s*:min="1"/)
  assert.match(modelPoolSrc, /v-model="member\.weight"\s*:min="1"/)
  // 防重复仍然要在：没真正偏离「已保存值」时直接返回，不发请求也不提示。
  assert.match(modelPoolSrc, /savedMemberFields/)
  assert.match(modelPoolSrc, /pendingMemberSaves/)
  assert.match(modelPoolSrc, /v-model="createForm\.strategy"/)
  assert.match(modelPoolSrc, /v-model="createForm\.defaultFor"/)
  assert.match(modelPoolSrc, /v-model="editForm\.strategy"/)
  assert.match(modelPoolSrc, /v-model="editForm\.defaultFor"/)

  const onboardingSrc = readSrc('views/auth/WorkspaceOnboarding.vue')
  assert.doesNotMatch(onboardingSrc, /\/platform\/creatChat/)
  assert.match(onboardingSrc, /router\.replace\('\/platform\/office'\)/)

  // Reactive expiry timer test for usePromptDock
  const dockSource = readSrc('composables/usePromptDock.ts')
  const compiledDock = ts.transpileModule(dockSource, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const dockExports: Record<string, any> = {}
  runInNewContext(compiledDock, {
    exports: dockExports,
    Date,
    setTimeout,
    clearTimeout,
    require(name: string) {
      if (name === 'vue') return vue
      if (name === '@/composables/useChatStreamHandler') return { isAwaitingInput: () => false }
      if (name === '@/utils/steerStreamFork') return { persistedAssistantId: (m: any) => String(m?.id || '') }
      if (name === '@/views/chat/components/hostApproval') return { isHostApprovalEvent: () => false }
      throw new Error(`Unexpected import: ${name}`)
    },
  })
  const { pendingPrompts, providePromptDock } = dockExports as {
    pendingPrompts: (msgs: Record<string, unknown>[], nowMs?: number) => any[]
    providePromptDock: (msgs: Record<string, unknown>[]) => {
      prompts: { value: any[] }
      isDocked: (id: string) => boolean
    }
  }

  const soonIso = new Date(Date.now() + 60).toISOString()
  const messages = reactive<Record<string, unknown>[]>([
    {
      id: 'assistant-1',
      role: 'assistant',
      is_completed: false,
      agentEventStream: [
        {
          type: 'tool_approval_required',
          pending_id: 'pend-expire-1',
          suspended: true,
          expires_at: soonIso,
        },
      ],
    },
  ])
  assert.equal(pendingPrompts(messages).length, 1)

  const scope = effectScope()
  let dock: { prompts: { value: any[] }; isDocked: (id: string) => boolean } | undefined
  scope.run(() => {
    dock = providePromptDock(messages)
  })
  try {
    assert.equal(dock!.prompts.value.length, 1)
    assert.equal(dock!.isDocked('pend-expire-1'), true)
    await new Promise((r) => setTimeout(r, 150))
    await nextTick()
    assert.equal(dock!.prompts.value.length, 0, 'expired suspended prompt must automatically disappear at 0:00')
    assert.equal(dock!.isDocked('pend-expire-1'), false)
  } finally {
    scope.stop()
  }
})
