import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import * as pinia from 'pinia'
import * as vue from 'vue'

import { buildListKnowledgeFilesQuery } from '../../api/knowledge-base/knowledgeFileListQuery.ts'
import { consoleFeatureCards } from '../../config/officeConsoleCatalog.ts'
import { fixture } from '../../test-utils/vueFixture.ts'
import { renderDocumentPreviewMarkdown } from '../../utils/documentPreviewMarkdown.ts'
import { protectProviderImageSrcInHTML } from '../../utils/security.ts'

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

test('X-P1-01 + X-P1-02 + X-P1-06: authStore resolves active currentTenantId, companyRootTenantId, preferredAdminTenantId, auditor ROLE_LEVEL, and localProject scope key', (t: TestContext) => {
  const storage = createMemoryStorage()
  const f = fixture(t, storage)
  const sequenced = f.evaluate(
    readFileSync(new URL('../../stores/sequencedRefresh.ts', import.meta.url), 'utf8'),
    {},
  )
  const authMod = f.evaluate(
    readFileSync(new URL('../../stores/auth.ts', import.meta.url), 'utf8'),
    {
      pinia,
      vue,
      '@/api/auth': { userInfoFromApi: (u: any) => u },
      '@/i18n': { default: { global: { t: (k: string) => k } } },
      '@/composables/useFont': { reloadFontFromStorage: () => {} },
      '@/composables/useTheme': { reloadThemeFromStorage: () => {} },
      '@/composables/preferenceStorage': {
        safeRemoveItem: (k: string) => storage.removeItem(k),
        userKey: (k: string) => k,
        resetMigrationLatch: () => {},
      },
      '@/api/agent': { BUILTIN_QUICK_ANSWER_ID: 'builtin-quick-answer' },
      '@/stores/chatResources': { useChatResourcesStore: () => ({ invalidate: () => {} }) },
      '@/stores/editorResources': { useEditorResourcesStore: () => ({ invalidate: () => {} }) },
      '@/stores/organization': { useOrganizationStore: () => ({ clearState: () => {} }) },
      '@/stores/officeCollaboration': { useOfficeCollaborationStore: () => ({ resetState: () => {} }) },
      '@/stores/chatCanvas': { useChatCanvasStore: () => ({ clear: () => {} }) },
      '@/stores/sequencedRefresh': sequenced,
      '@/utils/authRefresh': { invalidateAuthRefresh: () => {} },
      '@/utils/security': { clearProtectedFileCaches: () => {} },
      '@/utils/protectedImageLoader': { clearProtectedImageCache: () => {} },
      '@/utils/sandboxArtifactRefs': { clearSandboxArtifactBlobCache: () => {} },
      '@/composables/useWatermark': { resetWatermarkState: () => {} },
    },
  )

  pinia.setActivePinia(pinia.createPinia())
  const auth = authMod.useAuthStore()

  auth.setUser({
    id: 'u-root',
    username: 'Alice',
    email: 'alice@example.com',
    tenant_id: '1',
    is_system_admin: false,
    can_access_all_tenants: false,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  })
  auth.setTenant({
    id: '1',
    name: 'Company Root',
    owner_id: 'u-root',
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  })
  auth.setMemberships([
    { tenant_id: 1, tenant_name: 'Company Root', role: 'owner', is_company_root: true },
    { tenant_id: 11, tenant_name: 'R&D Dept', role: 'viewer', is_company_root: false },
  ])

  assert.equal(auth.currentTenantId, '1')
  assert.equal(auth.companyRootTenantId, 1)
  assert.equal(auth.preferredAdminTenantId, 1)

  // Switch CompanyAdmin into Dept 11 where role is viewer:
  // currentTenantId MUST reflect active workspace 11, while companyRootTenantId & preferredAdminTenantId pin to 1.
  auth.setSelectedTenant(11, 'R&D Dept')
  assert.equal(auth.effectiveTenantId, 11)
  assert.equal(auth.currentTenantId, '11')
  assert.equal(auth.currentTenantRole, 'viewer')
  assert.equal(auth.companyRootTenantId, 1)
  assert.equal(auth.preferredAdminTenantId, 1)

  // DepartmentAdmin switched into company root as viewer resolves preferredAdminTenantId to managed dept 22.
  auth.setMemberships([
    { tenant_id: 1, tenant_name: 'Company Root', role: 'viewer', is_company_root: true },
    { tenant_id: 22, tenant_name: 'Finance Dept', role: 'admin', is_company_root: false },
    { tenant_id: 23, tenant_name: 'Legal Dept', role: 'auditor', is_company_root: false },
  ])
  auth.setSelectedTenant(1, 'Company Root')
  assert.equal(auth.isCompanyAdmin, false)
  assert.equal(auth.isDepartmentAdmin, true)
  assert.equal(auth.preferredAdminTenantId, 22)

  // Auditor role level (15): viewer=true, auditor=true, contributor=false, admin=false, canViewTenantAudit=true.
  auth.setSelectedTenant(23, 'Legal Dept')
  assert.equal(auth.currentTenantRole, 'auditor')
  assert.equal(auth.hasRole('viewer'), true)
  assert.equal(auth.hasRole('auditor'), true)
  assert.equal(auth.hasRole('contributor'), false)
  assert.equal(auth.hasRole('admin'), false)
  assert.equal(auth.canViewTenantAudit, true)

  const localProjectSource = readFileSync(new URL('../../stores/localProject.ts', import.meta.url), 'utf8')
  assert.match(localProjectSource, /const tid = authStore\.effectiveTenantId \|\| authStore\.currentTenantId \|\| 0/)
  assert.match(
    localProjectSource,
    /\$\{authStore\.currentUserId \|\| authStore\.user\?\.id \|\| ''\}:\$\{authStore\.effectiveTenantId \|\| authStore\.currentTenantId \|\| ''\}/,
  )
})

test('X-P1-07: request.ts includes IM/DingTalk SSO callbacks in PUBLIC_AUTH_PATHS and preserves account_inactive reason through dingTalkCallback & imSSOCallback', async (t: TestContext) => {
  const requestSource = readFileSync(new URL('../../utils/request.ts', import.meta.url), 'utf8')
  for (const callbackPath of ['/auth/dingtalk/callback', '/auth/feishu/callback', '/auth/wecom/callback']) {
    assert.ok(requestSource.includes(`'${callbackPath}'`), `PUBLIC_AUTH_PATHS must contain ${callbackPath}`)
  }
  assert.match(requestSource, /\.\.\.\(typeof data === 'object' && data !== null \? data : \{\}\)/)
  assert.match(requestSource, /const explicitTenantId = config\.headers\?\.\['X-Tenant-ID'\] \?\? config\.headers\?\.\['x-tenant-id'\]/)

  const f = fixture(t)
  const rejectedInactive = () =>
    Promise.reject({
      status: 403,
      message: 'account disabled',
      reason: 'account_inactive',
    })

  const authApiMod = f.evaluate(
    readFileSync(new URL('../../api/auth/index.ts', import.meta.url), 'utf8'),
    {
      '@/utils/request': { post: rejectedInactive, get: rejectedInactive, put: rejectedInactive },
      '@/i18n': { default: { global: { t: (k: string) => k } } },
    },
  )
  const dtRes = await authApiMod.dingTalkCallback({ auth_code: 'c1', state: 's1' })
  assert.equal(dtRes.success, false)
  assert.equal(dtRes.reason, 'account_inactive')

  const imSsoMod = f.evaluate(
    readFileSync(new URL('../../api/imSSO.ts', import.meta.url), 'utf8'),
    {
      '@/utils/request': { post: rejectedInactive, get: rejectedInactive },
      '@/utils/safeInternalRedirect': { sanitizeInternalRedirect: (p?: string) => p || '' },
    },
  )
  const fsRes = await imSsoMod.imSSOCallback('feishu', { auth_code: 'c2', state: 's2' })
  assert.equal(fsRes.success, false)
  assert.equal(fsRes.reason, 'account_inactive')
})

test('X-P1-08 + X-P2-06 + X-P2-07: unassigned userprofile route/nav access, Settings eval probe race guard, console catalog roles, and OrganizationList leave gate', () => {
  const routerSource = readFileSync(new URL('../../router/index.ts', import.meta.url), 'utf8')
  assert.match(
    routerSource,
    /const isUnassignedAllowedSettingsRoute =\s*to\.path === '\/platform\/settings' &&\s*\(to\.query\.section === 'userprofile' \|\| to\.query\.section === 'general'\)/,
  )
  assert.equal((routerSource.match(/!isUnassignedAllowedSettingsRoute/g) || []).length, 2)

  const settingsSource = readFileSync(new URL('../settings/Settings.vue', import.meta.url), 'utf8')
  assert.match(settingsSource, /if \(key === 'userprofile' \|\| key === 'general'\) \{\s*return true\s*\}/)
  assert.match(
    settingsSource,
    /if \(key === 'system-audit-log'\) \{\s*return authStore\.isSystemAdmin \|\| authStore\.canViewTenantAudit \|\| authStore\.isCompanyAdmin\s*\}/,
  )
  assert.match(
    settingsSource,
    /const isPendingEvalProbe = \(sectionKey: string\): boolean =>\s*sectionKey === 'eval' && authStore\.isCompanyAdmin && !evalCapability\.probed/,
  )
  assert.ok(
    (settingsSource.match(/isPendingEvalProbe\(/g) || []).length >= 4,
    'Settings.vue must guard all 4 section watchers/handlers while eval probe is in flight',
  )

  // Verify consoleFeatureCards runtime permissions for unassigned, auditor (including PersonalConsoleOverlay shape), and deptAdmin
  const cardByKey = new Map(consoleFeatureCards.map((c) => [c.key, c]))
  const settingsCard = cardByKey.get('settings')!
  const auditCard = cardByKey.get('audit')!
  const orgCard = cardByKey.get('organizations')!

  assert.equal(
    settingsCard.isAllowed({
      isCompanyAdmin: false,
      isDepartmentAdmin: false,
      role: '',
      hasRole: () => false,
    }),
    true,
  )

  // PersonalConsoleOverlay passes { isCompanyAdmin, isDepartmentAdmin, hasRole } without role property
  const ROLE_LEVEL: Record<string, number> = { viewer: 10, auditor: 15, contributor: 20, admin: 30, owner: 40 }
  assert.equal(
    auditCard.isAllowed({
      isCompanyAdmin: false,
      isDepartmentAdmin: false,
      hasRole: (min) => ROLE_LEVEL.auditor >= ROLE_LEVEL[min],
    }),
    true,
  )
  assert.equal(
    auditCard.isAllowed({
      isCompanyAdmin: false,
      isDepartmentAdmin: false,
      hasRole: (min) => ROLE_LEVEL.viewer >= ROLE_LEVEL[min],
    }),
    false,
  )
  assert.equal(
    orgCard.isAllowed({
      isCompanyAdmin: false,
      isDepartmentAdmin: true,
      hasRole: (min) => ROLE_LEVEL.viewer >= ROLE_LEVEL[min],
    }),
    true,
  )

  const orgListSource = readFileSync(new URL('../organization/OrganizationList.vue', import.meta.url), 'utf8')
  assert.match(orgListSource, /v-if="!org\.is_owner && canManageOrg"/)
})

test('X-P1-01 + X-P1-02 + X-P1-03 + X-P1-06 + X-P2-05: cross-workspace X-Tenant-ID pinning, ExternalDS admin guards, multi-dept budget user picker, and audit views', () => {
  const extDsSource = readFileSync(new URL('./ExternalDataSources.vue', import.meta.url), 'utf8')
  assert.match(extDsSource, /authStore\.companyRootTenantId \|\| authStore\.effectiveTenantId/)
  assert.match(extDsSource, /'X-Tenant-ID': String\(targetTenantId\.value\)/)
  assert.match(extDsSource, /watch\(targetTenantId,/)
  assert.match(extDsSource, /v-if="isCompanyAdmin && demoSeedEnabled"/)
  assert.match(extDsSource, /v-if="isCompanyAdmin" theme="primary" @click="openCreate"/)
  assert.match(extDsSource, /:disabled="!isCompanyAdmin"/)

  const kqSource = readFileSync(new URL('./KnowledgeQuality.vue', import.meta.url), 'utf8')
  assert.match(kqSource, /authStore\.companyRootTenantId \|\| authStore\.effectiveTenantId/)
  assert.match(kqSource, /'X-Tenant-ID': String\(targetTenantId\.value\)/)
  assert.match(kqSource, /watch\(targetTenantId,/)

  const deptSource = readFileSync(new URL('../settings/Departments.vue', import.meta.url), 'utf8')
  assert.match(deptSource, /'X-Tenant-ID': String\(companyRootTenantId\.value\)/)
  assert.match(deptSource, /\/im-sync\/status/)
  assert.match(deptSource, /\/api\/v1\/tenants\/join-requests/)

  const modelSettingsSource = readFileSync(new URL('../settings/ModelSettings.vue', import.meta.url), 'utf8')
  assert.match(modelSettingsSource, /'X-Tenant-ID': String\(authStore\.companyRootTenantId\)/)

  const modelPoolSource = readFileSync(new URL('../settings/ModelPoolSettings.vue', import.meta.url), 'utf8')
  assert.match(modelPoolSource, /'X-Tenant-ID': String\(authStore\.companyRootTenantId\)/)

  for (const relPath of [
    './OperationsStats.vue',
    './OperationsDashboard.vue',
    './AgentOpsGovernancePanel.vue',
    './BudgetQuotaPanel.vue',
  ]) {
    const src = readFileSync(new URL(relPath, import.meta.url), 'utf8')
    assert.match(src, /authStore\.preferredAdminTenantId \|\| authStore\.effectiveTenantId/, `${relPath} must use preferredAdminTenantId`)
    assert.match(src, /'X-Tenant-ID': String\(adminScopeTenantId\.value\)/, `${relPath} must attach X-Tenant-ID override`)
  }

  const budgetSource = readFileSync(new URL('./BudgetQuotaPanel.vue', import.meta.url), 'utf8')
  assert.doesNotMatch(budgetSource, /perms\.managed_department_ids\[0\]/)
  assert.match(budgetSource, /new Set\(\(perms\.managed_department_ids \|\| \[\]\)\.map\(Number\)\)/)

  const tenantMembersSource = readFileSync(new URL('../settings/TenantMembers.vue', import.meta.url), 'utf8')
  assert.match(tenantMembersSource, /value: 'auditor'/)
  assert.match(tenantMembersSource, /currentRole\.value === 'auditor'/)

  const auditSource = readFileSync(new URL('../system/SystemAuditLog.vue', import.meta.url), 'utf8')
  assert.match(auditSource, /authStore\.isSystemAdmin && !hasTenantAuditInCurrentScope\.value/)
  assert.match(auditSource, /authStore\.companyRootTenantId/)
  assert.match(auditSource, /'X-Tenant-ID': String\(activeTenantId\.value\)/)
})

test('X-P0-03 + X-P1-09 + X-P1-11 + X-P2-01 + X-P2-02 + X-P2-03: KB expiry query, hierarchy/read-only guards, Wiki canEdit gates, and Portal links & protected images', (t: TestContext) => {
  // X-P1-09: buildListKnowledgeFilesQuery forwards expiry filter
  const qs = buildListKnowledgeFilesQuery({
    page: 1,
    page_size: 20,
    expiry: 'expired',
  })
  assert.match(qs, /(?:^|&)expiry=expired(?:&|$)/)

  // X-P0-03 & X-P2-01: KnowledgeBaseList.vue duplicate & manage gates
  const kbListSource = readFileSync(new URL('../knowledge/KnowledgeBaseList.vue', import.meta.url), 'utf8')
  assert.match(kbListSource, /if \(myPermission === 'viewer'\) return false/)
  assert.match(kbListSource, /if \(kb\.access_source === 'company' && !authStore\.isCompanyAdmin\) return false/)
  assert.match(kbListSource, /if \(tier === 'enterprise'\) \{\s*return Boolean\(authStore\.isCompanyAdmin\)\s*\}/)
  assert.match(
    kbListSource,
    /if \(tier === 'department'\) \{\s*return Boolean\(authStore\.isCompanyAdmin \|\| isSameDepartmentAdminForKB\(kb\)\)\s*\}/,
  )

  // X-P2-01: KnowledgeBase.vue, DocumentActionMenu.vue, FAQEntryManager.vue
  const kbDetailSource = readFileSync(new URL('../knowledge/KnowledgeBase.vue', import.meta.url), 'utf8')
  assert.match(kbDetailSource, /if \(kbInfo\.value\?\.my_permission === 'viewer'\) return false;/)
  assert.match(kbDetailSource, /if \(!authStore\.hasRole\('contributor'\) && !isViaShareEditor\.value\) return false;/)

  const docMenuSource = readFileSync(new URL('../knowledge/components/DocumentActionMenu.vue', import.meta.url), 'utf8')
  assert.match(docMenuSource, /v-if="canMoveToOtherKB"/)
  assert.match(docMenuSource, /String\(kbTid\) === String\(activeTid\)/)

  const faqSource = readFileSync(new URL('../knowledge/components/FAQEntryManager.vue', import.meta.url), 'utf8')
  assert.match(faqSource, /if \(\(kbInfo\.value as any\)\?\.my_permission === 'viewer'\) return false/)

  // X-P2-02: KnowledgeBaseEditorModal.vue
  const kbEditorSource = readFileSync(new URL('../knowledge/KnowledgeBaseEditorModal.vue', import.meta.url), 'utf8')
  assert.match(kbEditorSource, /!isSameActiveTenant\.value \|\| kbHierarchy\.value === 'personal' \|\| isViaShare\.value/)
  assert.match(
    kbEditorSource,
    /if \(canManageAliases\.value\) \{\s*\/\/[^\n]*\s*items\.push\(\{ key: 'expiryPolicy'/,
  )
  assert.match(
    kbEditorSource,
    /v-if="editorMode === 'edit' && activeKbId && canManageAliases && currentSection === 'expiryPolicy'"/,
  )
  assert.match(
    kbEditorSource,
    /v-if="editorMode === 'edit' && activeKbId && canManageAliases && currentSection === 'portal'"/,
  )

  // X-P2-03: WikiBrowser.vue read-only guards
  const wikiSource = readFileSync(new URL('../knowledge/wiki/WikiBrowser.vue', import.meta.url), 'utf8')
  assert.match(wikiSource, /<WikiFolderActions v-if="props\.canEdit && item\.folderId"/)
  assert.match(wikiSource, /:draggable="props\.canEdit && editingFolderId !== item\.folderId"/)
  assert.match(wikiSource, /:draggable="props\.canEdit"/)
  assert.match(wikiSource, /if \(!props\.canEdit \|\| !item\) return/)
  assert.match(wikiSource, /async function handleGlobalIssueIgnore\(issueId: string\) \{\s*if \(!props\.canEdit\) return/)

  // X-P1-11: Portal wiki cross-links, chunk handle stripping, and protected image URL/headers
  const f = fixture(t)
  const portalMod = f.evaluate(
    readFileSync(new URL('../../api/knowledge-base/portal.ts', import.meta.url), 'utf8'),
    {
      '../../utils/api-base': { getApiBaseUrl: () => 'http://127.0.0.1:18080' },
      '../../utils/request': { get: () => {}, post: () => {}, put: () => {}, del: () => {} },
    },
  )

  const titleMap = new Map<string, string>([['guides/reimbursement', '费用报销细则']])
  const rawMd = [
    '请查阅 [[guides/travel-policy|差旅标准]] 与 [[guides/reimbursement]] [c001, c002]。',
    '',
    '示例代码：`[[not-a-link]] [c001]`',
    '',
    '![流程图](local://kb-1/flow.png)',
  ].join('\n')
  const preprocessed = portalMod.preprocessPortalMarkdown(rawMd, titleMap)
  const html = portalMod.ensurePortalWikiSlugAttrs(
    renderDocumentPreviewMarkdown(preprocessed, (rawHtml) => protectProviderImageSrcInHTML(rawHtml)),
  )

  assert.ok(!html.includes('[c001, c002]'), 'prose chunk handles must be stripped')
  assert.ok(html.includes('<code>[[not-a-link]] [c001]</code>'), 'inline code spans must remain untouched')
  assert.match(
    html,
    /<a[^>]*href="#wiki-slug:guides%2Ftravel-policy"[^>]*data-portal-wiki-slug="guides\/travel-policy"[^>]*>差旅标准<\/a>/,
  )
  assert.match(
    html,
    /<a[^>]*href="#wiki-slug:guides%2Freimbursement"[^>]*data-portal-wiki-slug="guides\/reimbursement"[^>]*>费用报销细则<\/a>/,
  )
  assert.match(html, /data-protected-src="local:\/\/kb-1\/flow\.png"/)

  assert.equal(
    portalMod.buildPortalProtectedFileUrl('handbook', 'local://kb-1/flow.png', 'http://127.0.0.1:18080/'),
    'http://127.0.0.1:18080/api/v1/portal/handbook/files?path=local%3A%2F%2Fkb-1%2Fflow.png',
  )
  assert.deepEqual({ ...portalMod.buildPortalProtectedFileHeaders('ptok-123', 'jwt-456') }, {
    'X-Portal-Token': 'ptok-123',
    Authorization: 'Bearer jwt-456',
  })

  const portalViewSource = readFileSync(new URL('../knowledge/PortalView.vue', import.meta.url), 'utf8')
  assert.match(portalViewSource, /@click="handlePortalContentClick"/)
  assert.match(portalViewSource, /querySelectorAll\('img\[data-protected-src\]'\)/)
  assert.match(portalViewSource, /URL\.createObjectURL\(blob\)/)
  assert.match(portalViewSource, /URL\.revokeObjectURL\(/)
})
