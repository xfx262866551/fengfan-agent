import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { describe, it } from 'node:test'
import ts from 'typescript'
import { parse } from '@vue/compiler-sfc'
import { ref } from 'vue'
import * as buckets from './sessionSidebarBuckets'

type MockFn = ((...args: any[]) => any) & {
  calls: any[][]
  queue: Array<(...args: any[]) => any>
  defaultImpl: (...args: any[]) => any
  mockReturnValueOnce: (value: any) => MockFn
  mockResolvedValue: (value: any) => MockFn
}

function createMockFn(defaultImpl: (...args: any[]) => any = () => undefined): MockFn {
  const fn = ((...args: any[]) => {
    fn.calls.push(args)
    const next = fn.queue.shift()
    return next ? next(...args) : fn.defaultImpl(...args)
  }) as MockFn
  fn.calls = []
  fn.queue = []
  fn.defaultImpl = defaultImpl
  fn.mockReturnValueOnce = (value: any) => {
    fn.queue.push(() => value)
    return fn
  }
  fn.mockResolvedValue = (value: any) => {
    fn.defaultImpl = async () => value
    return fn
  }
  return fn
}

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
    syncMenuStoreFromBuckets: createMockFn(), refreshSessionListScrollability: createMockFn(),
    ensureBucketFillsViewport: createMockFn(), exitBatchMode: createMockFn(),
    getSessionsList: createMockFn().mockResolvedValue({ success: true, total: 0, data: [] }),
    getSession: createMockFn(), t: (key: string) => key,
    route: { params: { chatid: 'session-a' } },
    findSessionBucketKey: (_b: unknown, id: string) => Object.keys(sessionBuckets.value)
      .find(key => sessionBuckets.value[key]!.items.some(item => item.id === id)),
    sessionExistsInBuckets: (id: string) => Object.values(sessionBuckets.value)
      .some(bucket => bucket.items.some(item => item.id === id)),
    resolveSessionOrigin: () => ({ kind: 'web' }), originGroupKey: () => 'web',
  }
  const code = selected.map(statement => statement.getText(ast)).join('\n')
    + `\nObject.assign(exports, { ${names.join(', ')} });`
  const exports: any = {}
  const transpiled = ts.transpileModule(code, {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
  }).outputText
  const keys = Object.keys(state)
  new Function(...keys, 'exports', transpiled)(...keys.map(k => state[k]), exports)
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
    assert.equal(f.activeSessionBucketKey.value, 'im:feishu')
    assert.equal(f.archivedView.value, true)
    assert.ok(f.getSessionsList.calls.length > 1)
    for (const call of f.getSessionsList.calls) {
      assert.equal(call[0], 1)
      assert.equal(call[3], 'all')
      assert.deepEqual(call[4], { archived: 'true', keyword: 'annual plan' })
    }
    assert.equal(f.getSessionsList.calls.some((call: any[]) => call[1] === 30 && call[2] === 'feishu'), true)
    assert.equal(f.getSessionsList.calls.some((call: any[]) => call[1] === 1 && call[2] === 'feishu'), true)
  })
  it('rejects a stale active-view list response after switching to archived', async () => {
    const f = sidebarFixture()
    const stale = deferred<any>()
    f.getSessionsList.mockReturnValueOnce(stale.promise)
    const oldPage = f.loadBucketPage('web', 1)
    await f.switchArchiveView(true)
    stale.resolve({ total: 1, data: [{ id: 'old-active-session' }] })
    await oldPage
    assert.deepEqual(f.sessionBuckets.value.web.items, [])
  })
  it('rejects a stale active-view count response after switching to archived', async () => {
    const f = sidebarFixture()
    const stale = deferred<any>()
    f.getSessionsList.mockReturnValueOnce(stale.promise)
    const oldProbe = f.probeChannelBucketCounts(['im:feishu'], 0)
    await f.switchArchiveView(true)
    stale.resolve({ total: 99, data: [] })
    await oldProbe
    assert.equal(f.sessionBuckets.value['im:feishu'].total, 0)
  })
  it('classifies a deep-linked archived session from detail without inserting it into active web', async () => {
    const f = sidebarFixture()
    f.sessionKeyword.value = ''
    f.getSession.mockResolvedValue({ data: { id: 'session-a', archived_at: '2026-12-15T10:00:00Z' } })
    await f.ensureSessionInSidebar('session-a')
    assert.deepEqual(f.sessionBuckets.value.web.items, [])
    await f.syncActiveBucketFromChat('session-a')
    assert.equal(f.archivedView.value, true)
    assert.equal(f.getSessionsList.calls.every((call: any[]) => call[4].archived === 'true'), true)
  })
  it('does not reinsert archived detail into the active source bucket', () => {
    const web = buckets.createEmptyBucket({ key: 'web', apiSource: 'web', label: 'Chats', kind: 'web' })
    const archived = { id: 'session-a', archived_at: '2026-12-15T10:00:00Z' }
    assert.equal(buckets.prependSessionToWebBucket(web, archived), web)
    assert.deepEqual(buckets.prependSessionToWebBucket(web, archived, true).items, [archived])
  })
})

describe('archive UI wiring contract', () => {
  it('keeps history rendered while passing archive state to the composer and header', () => {
    const chat = readFileSync(new URL('../views/chat/index.vue', import.meta.url), 'utf8')
    assert.ok(chat.includes('<ChatHeader :session="headerSession"'))
    assert.ok(chat.includes(':archived-at="archivedAt"'))
    assert.ok(chat.includes('await waitForArchiveState()'))
    assert.ok(chat.includes('archiveSessionId !== session_id.value || blockArchivedSend()'))
    assert.ok(chat.includes('isArchived.value || archiveLoading.value || isAutomationSession.value'))
    const input = readFileSync(new URL('./Input-field.vue', import.meta.url), 'utf8')
    assert.ok(input.includes("t('menu.archivedBannerTitle')"))
    assert.ok(input.includes("t('menu.archivedBannerDesc')"))
    assert.ok(input.includes('@click="restoreArchivedSession"'))
    assert.ok(input.includes(':disabled="isArchived || archiveLoading"'))
    assert.ok(input.includes("t('menu.archivedSendBlocked')"))
  })
  for (const component of ['menu.vue', 'assistant/AssistantPanel.vue', 'office-shell/PersonalConsoleOverlay.vue'] as const) {
    it(`${component} subscribes and unsubscribes the independent archive event`, () => {
      const source = readFileSync(new URL(`./${component}`, import.meta.url), 'utf8')
      assert.ok(source.includes('addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleSessionArchiveChanged)'))
      assert.ok(source.includes('removeEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleSessionArchiveChanged)'))
    })
  }
})
