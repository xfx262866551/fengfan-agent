import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { describe, expect, it, vi } from 'vitest'
import ts from 'typescript'
import { parse } from '@vue/compiler-sfc'
import { ref } from 'vue'
import * as buckets from './sessionSidebarBuckets'

const menuSource = readFileSync(new URL('./menu.vue', import.meta.url), 'utf8')
function sidebarFixture() {
  const script = parse(menuSource).descriptor.scriptSetup!.content
  const ast = ts.createSourceFile('menu.ts', script, ts.ScriptTarget.Latest, true)
  const names = [
    'sessionListOptions', 'mapSessionRow', 'probeChannelBucketCounts', 'loadBucketPage',
    'initSessionBuckets', 'switchArchiveView', 'ensureSessionInSidebar', 'syncActiveBucketFromChat',
    'handleSessionArchiveChanged',
  ]
  const selected = ast.statements.filter(statement => ts.isVariableStatement(statement)
    && statement.declarationList.declarations.some(declaration => names.includes(declaration.name.getText(ast))))
  const definitions = buckets.buildBucketDefinitions(['feishu'], {}, {
    web: 'Chats', imPlatform: p => p, embedChannel: n => n, api: 'API',
  }, { includeAdminChannelBuckets: true })
  const sessionBuckets = ref(Object.fromEntries(definitions.map(def => [def.key, buckets.createEmptyBucket(def)])))
  const state: any = {
    ...buckets,
    archivedView: ref(false), sessionKeyword: ref('annual plan'), sessionBuckets,
    bucketOrder: ref(definitions.map(def => def.key)), bucketRequestToken: 0,
    activeSessionBucketKey: ref('im:feishu'), sessionListBooting: ref(false),
    rebuildBucketDefinitions: () => definitions,
    syncMenuStoreFromBuckets: vi.fn(), refreshSessionListScrollability: vi.fn(),
    ensureBucketFillsViewport: vi.fn(), exitBatchMode: vi.fn(),
    getSessionsList: vi.fn().mockResolvedValue({ success: true, total: 0, data: [] }),
    getSession: vi.fn(), t: (key: string) => key,
    route: { params: { chatid: 'session-a' } },
    findSessionBucketKey: (_b: unknown, id: string) => Object.keys(sessionBuckets.value)
      .find(key => sessionBuckets.value[key].items.some(item => item.id === id)),
    sessionExistsInBuckets: (id: string) => Object.values(sessionBuckets.value)
      .some(bucket => bucket.items.some(item => item.id === id)),
    resolveSessionOrigin: () => ({ kind: 'web' }), originGroupKey: () => 'web',
  }
  const code = selected.map(statement => statement.getText(ast)).join('\n')
    + `\nObject.assign(exports, { ${names.join(', ')} });`
  const exports: any = {}
  runInNewContext(ts.transpileModule(code, {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
  }).outputText, { ...state, exports })
  return { ...state, ...exports }
}
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}

describe('archive sidebar filtering and pagination', () => {
  it('restarts pagination while preserving source and keyword, with matching count-probe filters', async () => {
    const f = sidebarFixture()
    await f.switchArchiveView(true)
    expect(f.activeSessionBucketKey.value).toBe('im:feishu')
    expect(f.archivedView.value).toBe(true)
    expect(f.getSessionsList.mock.calls.length).toBeGreaterThan(1)
    for (const call of f.getSessionsList.mock.calls) {
      expect(call[0]).toBe(1)
      expect(call[3]).toBe('all')
      expect(call[4]).toEqual({ archived: 'true', keyword: 'annual plan' })
    }
    expect(f.getSessionsList.mock.calls.some((call: any[]) => call[1] === 30 && call[2] === 'feishu')).toBe(true)
    expect(f.getSessionsList.mock.calls.some((call: any[]) => call[1] === 1 && call[2] === 'feishu')).toBe(true)
  })
  it('rejects a stale active-view list response after switching to archived', async () => {
    const f = sidebarFixture()
    const stale = deferred<any>()
    f.getSessionsList.mockReturnValueOnce(stale.promise)
    const oldPage = f.loadBucketPage('web', 1)
    await f.switchArchiveView(true)
    stale.resolve({ total: 1, data: [{ id: 'old-active-session' }] })
    await oldPage
    expect(f.sessionBuckets.value.web.items).toEqual([])
  })
  it('rejects a stale active-view count response after switching to archived', async () => {
    const f = sidebarFixture()
    const stale = deferred<any>()
    f.getSessionsList.mockReturnValueOnce(stale.promise)
    const oldProbe = f.probeChannelBucketCounts(['im:feishu'], 0)
    await f.switchArchiveView(true)
    stale.resolve({ total: 99, data: [] })
    await oldProbe
    expect(f.sessionBuckets.value['im:feishu'].total).toBe(0)
  })
  it('classifies a deep-linked archived session from detail without inserting it into active web', async () => {
    const f = sidebarFixture()
    f.sessionKeyword.value = ''
    f.getSession.mockResolvedValue({ data: { id: 'session-a', archived_at: '2026-12-15T10:00:00Z' } })
    await f.ensureSessionInSidebar('session-a')
    expect(f.sessionBuckets.value.web.items).toEqual([])
    await f.syncActiveBucketFromChat('session-a')
    expect(f.archivedView.value).toBe(true)
    expect(f.getSessionsList.mock.calls.every((call: any[]) => call[4].archived === 'true')).toBe(true)
  })
  it('does not reinsert archived detail into the active source bucket', () => {
    const web = buckets.createEmptyBucket({ key: 'web', apiSource: 'web', label: 'Chats', kind: 'web' })
    const archived = { id: 'session-a', archived_at: '2026-12-15T10:00:00Z' }
    expect(buckets.prependSessionToWebBucket(web, archived)).toBe(web)
    expect(buckets.prependSessionToWebBucket(web, archived, true).items).toEqual([archived])
  })
})

describe('archive UI wiring contract', () => {
  it('keeps history rendered while passing archive state to the composer and header', () => {
    const chat = readFileSync(new URL('../views/chat/index.vue', import.meta.url), 'utf8')
    expect(chat).toContain('<ChatHeader :session="headerSession"')
    expect(chat).toContain(':archived-at="archivedAt"')
    expect(chat).toContain('await waitForArchiveState()')
    expect(chat).toContain('archiveSessionId !== session_id.value || blockArchivedSend()')
    expect(chat).toContain('isArchived.value || archiveLoading.value || isAutomationSession.value')
    const input = readFileSync(new URL('./Input-field.vue', import.meta.url), 'utf8')
    expect(input).toContain("t('menu.archivedBannerTitle')")
    expect(input).toContain("t('menu.archivedBannerDesc')")
    expect(input).toContain('@click="restoreArchivedSession"')
    expect(input).toContain(':disabled="isArchived || archiveLoading"')
    expect(input).toContain("t('menu.archivedSendBlocked')")
  })
  it.each(['menu.vue', 'assistant/AssistantPanel.vue', 'office-shell/PersonalConsoleOverlay.vue'])(
    '%s subscribes and unsubscribes the independent archive event', component => {
      const source = readFileSync(new URL(`./${component}`, import.meta.url), 'utf8')
      expect(source).toContain('addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleSessionArchiveChanged)')
      expect(source).toContain('removeEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleSessionArchiveChanged)')
    },
  )
})
