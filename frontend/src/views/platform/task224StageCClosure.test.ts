import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import * as pinia from 'pinia'
import * as vue from 'vue'
import ts from 'typescript'
import { OfficeSimEngine } from '../../components/office3d/officeSimEngine.ts'
import { LOCALE_BUNDLES, getLocaleValueAtPath } from '../../i18n/localeKeyAudit.ts'

function transpileTs(source: string): string {
  return ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
}

function loadTsModuleWithRequestRecorder(relPath: string) {
  const calls: Array<{ method: string; url: string; body?: unknown }> = []
  const source = readFileSync(new URL(relPath, import.meta.url), 'utf8')
  const exports: Record<string, any> = {}
  runInNewContext(transpileTs(source), {
    exports,
    encodeURIComponent,
    localStorage: {
      getItem: () => 'tok',
      setItem: () => {},
      removeItem: () => {},
    },
    fetch: async () => new Response(''),
    require(name: string) {
      if (name === '@/utils/request') {
        return {
          get: async (url: string) => {
            calls.push({ method: 'GET', url })
            return { success: true, data: [] }
          },
          post: async (url: string, body?: unknown) => {
            calls.push({ method: 'POST', url, body })
            return {
              success: true,
              data: {
                id: 'conn-1',
                knowledge_base_id: 'kb-100',
                provider: 'feishu_docs',
                name: 'Feishu R&D',
                last_synced_docs: 5,
                last_sync_status: 'succeeded',
                sync_cursor: 'cur-2',
              },
            }
          },
          put: async (url: string, body?: unknown) => {
            calls.push({ method: 'PUT', url, body })
            return { success: true, data: body }
          },
          del: async (url: string) => {
            calls.push({ method: 'DELETE', url })
            return { success: true }
          },
        }
      }
      if (name === '@/utils/api-base') {
        return { getApiBaseUrl: () => '' }
      }
      throw new Error(`Unexpected import in ${relPath}: ${name}`)
    },
  })
  return { api: exports, calls }
}

test('P1-01①: CloudConnector API wraps all endpoints and omits empty credentials on PUT to preserve stored secrets', async () => {
  const { api, calls } = loadTsModuleWithRequestRecorder('../../api/cloud-connector.ts')

  assert.equal(api.sanitizeConnectorCredentials(undefined), undefined)
  assert.equal(
    api.sanitizeConnectorCredentials({
      app_id: '   ',
      app_secret: '',
      api_token: '  ',
      username: '',
    }),
    undefined,
  )
  assert.deepEqual(
    { ...api.sanitizeConnectorCredentials({
      app_id: ' cli_abc ',
      app_secret: ' sec_xyz ',
      api_token: '',
    }) },
    { app_id: 'cli_abc', app_secret: 'sec_xyz' },
  )

  assert.deepEqual(
    JSON.parse(JSON.stringify(api.unwrapCloudResponse({ success: true, data: [{ id: 'c1' }] }, []))),
    [{ id: 'c1' }],
  )
  assert.deepEqual(
    JSON.parse(JSON.stringify(api.unwrapCloudResponse([{ id: 'c2' }], []))),
    [{ id: 'c2' }],
  )

  await api.listCloudConnectors('kb-100')
  await api.createCloudConnector({
    knowledge_base_id: 'kb-100',
    provider: 'feishu_docs',
    name: 'Feishu R&D',
    sync_interval_mins: 30,
    enabled: true,
    credentials: { app_id: 'cli_1', app_secret: 'sec_1' },
  })
  await api.updateCloudConnector('conn-1', {
    knowledge_base_id: 'kb-100',
    provider: 'feishu_docs',
    name: 'Feishu R&D Updated',
    sync_interval_mins: 60,
    enabled: false,
    credentials: { app_id: '', app_secret: '   ' },
  })
  const syncResp = await api.syncCloudConnector('conn-1')
  const unwrappedSync = api.unwrapCloudResponse(syncResp, {})
  assert.equal(api.extractSyncedDocCount(unwrappedSync), 5)
  assert.equal(api.normalizeConnectorSyncStatus(unwrappedSync.last_sync_status), 'succeeded')
  assert.equal(api.normalizeConnectorSyncStatus('pending'), 'idle')
  assert.equal(api.normalizeConnectorSyncStatus('failed'), 'failed')
  assert.equal(api.normalizeConnectorSyncStatus('running'), 'running')
  await api.deleteCloudConnector('conn-1')
  await api.listKBDocumentsACL('kb-100')
  await api.getDocumentACL('kb-100', 'doc-9')
  await api.upsertDocumentACL('kb-100', 'doc-9', {
    acl_mode: 'restricted',
    allowed_user_ids: ['u-1'],
    allowed_dept_ids: [12],
    allowed_external_ids: ['ou_ext1'],
    allowed_roles: ['admin'],
  })

  assert.equal(calls[0]?.method, 'GET')
  assert.equal(calls[0]?.url, '/api/v1/cloud-connectors?knowledge_base_id=kb-100')

  assert.equal(calls[1]?.method, 'POST')
  assert.equal(calls[1]?.url, '/api/v1/cloud-connectors')
  assert.deepEqual({ ...(calls[1]?.body as any)?.credentials }, { app_id: 'cli_1', app_secret: 'sec_1' })

  assert.equal(calls[2]?.method, 'PUT')
  assert.equal(calls[2]?.url, '/api/v1/cloud-connectors/conn-1')
  assert.equal(
    'credentials' in (calls[2]?.body as Record<string, unknown>),
    false,
    'Empty credentials must be omitted on edit',
  )

  assert.equal(calls[3]?.method, 'POST')
  assert.equal(calls[3]?.url, '/api/v1/cloud-connectors/conn-1/sync')

  assert.equal(calls[4]?.method, 'DELETE')
  assert.equal(calls[4]?.url, '/api/v1/cloud-connectors/conn-1')

  assert.equal(calls[5]?.method, 'GET')
  assert.equal(calls[5]?.url, '/api/v1/knowledge-bases/kb-100/documents-acl')

  assert.equal(calls[6]?.method, 'GET')
  assert.equal(calls[6]?.url, '/api/v1/knowledge-bases/kb-100/documents/doc-9/acl')

  assert.equal(calls[7]?.method, 'PUT')
  assert.equal(calls[7]?.url, '/api/v1/knowledge-bases/kb-100/documents/doc-9/acl')

  const panelSource = readFileSync(
    new URL('../knowledge/settings/CloudConnectorPanel.vue', import.meta.url),
    'utf8',
  )
  for (const provider of ['feishu_docs', 'dingtalk_docs', 'wecom_drive', 'confluence']) {
    assert.match(panelSource, new RegExp(provider), `CloudConnectorPanel must support ${provider}`)
  }
  assert.match(panelSource, /extractSyncedDocCount/, 'CloudConnectorPanel must unwrap backend last_synced_docs')
  assert.match(panelSource, /normalizeConnectorSyncStatus/, 'CloudConnectorPanel must map backend last_sync_status=succeeded')
})

test('P1-01②: DocumentAclDialog & KnowledgeBase wire restricted lock badge and per-document ACL action', () => {
  const aclDialogSource = readFileSync(
    new URL('../knowledge/components/DocumentAclDialog.vue', import.meta.url),
    'utf8',
  )
  assert.match(aclDialogSource, /getDocumentACL/)
  assert.match(aclDialogSource, /upsertDocumentACL/)
  assert.match(aclDialogSource, /allowed_user_ids/)
  assert.match(aclDialogSource, /allowed_dept_ids/)
  assert.match(aclDialogSource, /allowed_roles/)
  assert.match(aclDialogSource, /allowed_external_ids/)

  const kbSource = readFileSync(new URL('../knowledge/KnowledgeBase.vue', import.meta.url), 'utf8')
  assert.match(kbSource, /listKBDocumentsACL/)
  assert.match(kbSource, /<DocumentAclDialog/)
  assert.match(kbSource, /:restricted-doc-ids="restrictedDocIds"/)

  const docListSource = readFileSync(
    new URL('../knowledge/components/DocumentListView.vue', import.meta.url),
    'utf8',
  )
  assert.match(docListSource, /item\.acl_mode === 'restricted'/)
  assert.match(docListSource, /row-acl-restricted-badge/)

  const actionMenuSource = readFileSync(
    new URL('../knowledge/components/DocumentActionMenu.vue', import.meta.url),
    'utf8',
  )
  assert.match(actionMenuSource, /emit\('set-acl'\)/)
})

test('P1-01③: AgentEditorModal exposes enable_agentic_rag with mode defaults and chat renders sub_queries + corrective_hop', () => {
  const agentEditorSource = readFileSync(
    new URL('../agent/AgentEditorModal.vue', import.meta.url),
    'utf8',
  )
  assert.match(agentEditorSource, /formData\.config\.enable_agentic_rag/)
  assert.match(agentEditorSource, /newFormData\.config\.enable_agentic_rag = isAgent/)
  assert.match(
    agentEditorSource,
    /formData\.value\.config\.enable_agentic_rag = val === 'smart-reasoning'/,
  )

  const searchResultsSource = readFileSync(
    new URL('../chat/components/tool-results/SearchResults.vue', import.meta.url),
    'utf8',
  )
  assert.match(searchResultsSource, /agentic_rag\?\.sub_queries/)
  assert.match(searchResultsSource, /agentic_rag\?\.corrective_hop/)
  assert.match(searchResultsSource, /agentic_rag\.corrective_query/)

  const streamDisplaySource = readFileSync(
    new URL('../chat/components/AgentStreamDisplay.vue', import.meta.url),
    'utf8',
  )
  assert.match(streamDisplaySource, /getAgenticRagMeta/)
  assert.match(streamDisplaySource, /agentic-rag-trace/)
})

test('P1-01④: MCP governance API & McpServiceDialog wire min_role, allowed_dept_ids, max_rpm, and pin-schemas', async () => {
  const { api: mcpApi, calls } = loadTsModuleWithRequestRecorder('../../api/mcp-service.ts')

  await mcpApi.updateMCPGovernance('mcp-42', {
    min_role: 'contributor',
    allowed_dept_ids: [10, 20],
    max_rpm: 120,
    pin_tool_schemas: true,
  })
  await mcpApi.pinMCPServiceSchemas('mcp-42')

  assert.equal(calls[0]?.method, 'PUT')
  assert.equal(calls[0]?.url, '/api/v1/mcp-services/mcp-42/governance')
  assert.deepEqual(JSON.parse(JSON.stringify(calls[0]?.body)), {
    min_role: 'contributor',
    allowed_dept_ids: [10, 20],
    max_rpm: 120,
    pin_tool_schemas: true,
  })

  assert.equal(calls[1]?.method, 'POST')
  assert.equal(calls[1]?.url, '/api/v1/mcp-services/mcp-42/pin-schemas')

  const mcpDialogSource = readFileSync(
    new URL('../settings/components/McpServiceDialog.vue', import.meta.url),
    'utf8',
  )
  assert.match(mcpDialogSource, /governanceForm\.min_role/)
  assert.match(mcpDialogSource, /governanceForm\.allowed_dept_ids/)
  assert.match(mcpDialogSource, /governanceForm\.max_rpm/)
  assert.match(mcpDialogSource, /governanceForm\.pin_tool_schemas/)
  assert.match(mcpDialogSource, /pinMCPServiceSchemas/)
  assert.match(mcpDialogSource, /updateMCPGovernance/)
  assert.match(mcpDialogSource, /pinnedSchemaHashShort/)
})

test('P1-12: 3D Office supports /office/focus, sub-second event_seq SSE updates, searchable Knock KB/Doc picker, and AI progress_pct + latest_output_summary', async () => {
  const { api: officeApi, calls } = loadTsModuleWithRequestRecorder(
    '../../api/officeCollaboration.ts',
  )

  await officeApi.setOfficeFocusMode(true)
  assert.equal(calls[0]?.method, 'PUT')
  assert.equal(calls[0]?.url, '/api/v1/office/focus')
  assert.deepEqual({ ...(calls[0]?.body as Record<string, unknown>) }, { focus_mode: true })

  // Load store in VM context to verify sub-second event_seq preservation
  const storeSource = readFileSync(
    new URL('../../stores/officeCollaboration.ts', import.meta.url),
    'utf8',
  )
  const storeExports: Record<string, any> = {}
  runInNewContext(transpileTs(storeSource), {
    exports: storeExports,
    localStorage: { getItem: () => null, setItem: () => {}, removeItem: () => {} },
    window: { setTimeout: () => 1, clearTimeout: () => {} },
    AbortController,
    require(name: string) {
      if (name === 'vue') return vue
      if (name === 'pinia') return pinia
      if (name === '@microsoft/fetch-event-source') return { fetchEventSource: async () => {} }
      if (name === '@/api/officeCollaboration') return officeApi
      if (name === '@/utils/api-base') return { getApiBaseUrl: () => '' }
      if (name === '@/utils/authRefresh') return { refreshAccessTokenShared: async () => '' }
      if (name === '@/utils') return { generateRandomString: () => 'req-id' }
      if (name === '@/i18n') return { default: { global: { locale: { value: 'zh-CN' } } } }
      throw new Error(`Unexpected store import: ${name}`)
    },
  })

  pinia.setActivePinia(pinia.createPinia())
  const store = storeExports.useOfficeCollaborationStore()
  store.applyPresenceFrame({
    scope: 'department_peer',
    scope_tenant_id: 10,
    generated_at: '2026-12-07T04:00:00Z',
    event_seq: 101,
    items: [
      {
        user_id: 'u-1',
        user_name: 'Alice',
        dept_tenant_id: 10,
        dept_name: 'R&D',
        status: 'drafting',
        screen_badge: 'Drafting',
        topic_label: 'Spec',
        pending_directive_count: 0,
        focus_mode: true,
        since: '2026-12-07T03:50:00Z',
        updated_at: '2026-12-07T04:00:00Z',
      },
      {
        user_id: 'ai:ai_agent:bot-1',
        user_name: 'Contract Bot',
        dept_tenant_id: 10,
        dept_name: 'R&D',
        seat_kind: 'ai_agent',
        status: 'searching_kb',
        screen_badge: 'Searching',
        topic_label: 'Clause check',
        pending_directive_count: 0,
        progress_pct: 68,
        latest_output_summary: 'Reviewed 12 clauses',
        since: '2026-12-07T03:58:00Z',
        updated_at: '2026-12-07T04:00:00Z',
      },
    ],
  })
  assert.equal(store.snapshot?.event_seq, 101)
  store.applyPresenceFrame({
    generated_at: '2026-12-07T04:00:00Z', // identical second!
    event_seq: 102,
    items: store.snapshot?.items ?? [],
  })
  assert.equal(store.snapshot?.event_seq, 102)

  const sim = new OfficeSimEngine({ storage: null })
  sim.syncFromBackend([], store.items, 'R&D')
  const snap = sim.getSnapshot()
  const human = snap.employees.find((e) => e.backendUserId === 'u-1')
  const ai = snap.employees.find((e) => e.backendUserId === 'ai:ai_agent:bot-1')
  assert.equal(human?.focusMode, true)
  assert.equal(ai?.progressPct, 68)
  assert.equal(ai?.latestOutputSummary, 'Reviewed 12 clauses')

  const officeViewSource = readFileSync(
    new URL('./OfficeCollaborationView.vue', import.meta.url),
    'utf8',
  )
  assert.match(
    officeViewSource,
    /\[tenantId\.value,\s*store\.snapshot\?\.event_seq\s*\?\?\s*store\.snapshot\?\.generated_at\]/,
  )
  assert.match(officeViewSource, /toggleOfficeFocusMode/)
  assert.match(officeViewSource, /v-model="knockForm\.knowledgeBaseId"/)
  assert.match(officeViewSource, /v-model="knockForm\.knowledgeId"/)
  assert.doesNotMatch(officeViewSource, /<t-input\s+v-model="knockForm\.knowledgeId"/)

  const stageSource = readFileSync(
    new URL('../../components/office3d/OfficeIsometricStage.ts', import.meta.url),
    'utf8',
  )
  assert.match(stageSource, /emp\.progressPct/)
  assert.match(stageSource, /is-determinate/)
  assert.match(stageSource, /is-indeterminate/)

  const drawerSource = readFileSync(
    new URL('../../components/office3d/EmployeeActivityDrawer.vue', import.meta.url),
    'utf8',
  )
  assert.match(drawerSource, /current\?\.progress_pct/)
  assert.match(drawerSource, /current\?\.latest_output_summary/)

  for (const [localeName, bundle] of Object.entries(LOCALE_BUNDLES)) {
    for (const key of [
      'cloudConnector.title',
      'documentAcl.menuAction',
      'agenticRag.enableLabel',
      'mcpGovernance.sectionTitle',
      'officeCollaboration.hud.focusToggle',
      'officeCollaboration.drawer.knock.kbPickerLabel',
    ]) {
      assert.equal(
        typeof getLocaleValueAtPath(bundle, key),
        'string',
        `${localeName} missing ${key}`,
      )
    }
  }
})

test('Stage 15 re-audit closure: lazy cloud drawer, tier-aligned connector/ACL gates, dept borrow grants, MCP governance emit, and Portal BASE_URL', async () => {
  const kbSource = readFileSync(new URL('../knowledge/KnowledgeBase.vue', import.meta.url), 'utf8')
  assert.match(kbSource, /const canManageConnectorAndAcl = computed\(/)
  assert.match(kbSource, /v-if="cloudDrawerVisible && kbId && canManageConnectorAndAcl"/)
  assert.match(kbSource, /!kbIdValue \|\| isFAQ\.value \|\| !canManageConnectorAndAcl\.value/)
  assert.match(kbSource, /:can-manage-acl="canManageConnectorAndAcl"/)

  const actionMenuSource = readFileSync(
    new URL('../knowledge/components/DocumentActionMenu.vue', import.meta.url),
    'utf8',
  )
  assert.match(actionMenuSource, /v-if="canManageAcl"[^>]*@click\.stop="emit\('set-acl'\)"/)

  const connectorPanelSource = readFileSync(
    new URL('../knowledge/settings/CloudConnectorPanel.vue', import.meta.url),
    'utf8',
  )
  assert.match(connectorPanelSource, /if \(!props\.kbId \|\| !canManage\.value\)/)

  const dsSettingsSource = readFileSync(
    new URL('../knowledge/settings/DataSourceSettings.vue', import.meta.url),
    'utf8',
  )
  assert.match(dsSettingsSource, /<CloudConnectorPanel\s+v-if="canManageCloudConnectors"/)

  const kbEditorModalSource = readFileSync(
    new URL('../knowledge/KnowledgeBaseEditorModal.vue', import.meta.url),
    'utf8',
  )
  assert.match(kbEditorModalSource, /const canManageCloudConnectors = computed\(/)
  assert.match(kbEditorModalSource, /:can-write="canManageCloudConnectors"/)

  const { api: deptApi, calls } = loadTsModuleWithRequestRecorder('../../api/organization/departments.ts')
  await deptApi.listDepartmentBorrowGrants()
  assert.equal(calls[0]?.method, 'GET')
  assert.equal(calls[0]?.url, '/api/v1/tenants/kb-grants/department-active')

  const departmentsViewSource = readFileSync(
    new URL('../settings/Departments.vue', import.meta.url),
    'utf8',
  )
  assert.match(departmentsViewSource, /listDepartmentBorrowGrants\(\)/)
  assert.match(departmentsViewSource, /for \(const g of deptBorrowGrants\.value\)/)

  const mcpDialogSource = readFileSync(
    new URL('../settings/components/McpServiceDialog.vue', import.meta.url),
    'utf8',
  )
  const governanceEmits = mcpDialogSource.match(/syncGovernanceFromService\(updated\)\s+emit\('created',\s*updated\)/g) || []
  assert.equal(governanceEmits.length, 2, 'Both handleSaveGovernance and handlePinSchemas must emit created')

  const portalSource = readFileSync(
    new URL('../knowledge/PortalSettings.vue', import.meta.url),
    'utf8',
  )
  assert.match(portalSource, /function resolveSpaBasePrefix\(\): string/)
  assert.match(portalSource, /\$\{resolveSpaBasePrefix\(\)\}\/portal\//)
})
