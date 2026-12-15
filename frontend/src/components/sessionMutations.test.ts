import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { afterEach, beforeEach, describe, it } from 'node:test'
import ts from 'typescript'
import * as vue from 'vue'
import type { useSessionArchiveState as UseSessionArchiveState } from './sessionMutations'

type MockFn = ((...args: any[]) => any) & {
  calls: any[][]
  queue: Array<(...args: any[]) => any>
  defaultImpl: (...args: any[]) => any
  reset: () => void
  mockReturnValue: (value: any) => MockFn
  mockReturnValueOnce: (value: any) => MockFn
  mockResolvedValue: (value: any) => MockFn
  mockResolvedValueOnce: (value: any) => MockFn
  mockRejectedValue: (value: any) => MockFn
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
  fn.reset = () => {
    fn.calls.length = 0
    fn.queue.length = 0
    fn.defaultImpl = () => undefined
  }
  fn.mockReturnValue = (value: any) => { fn.defaultImpl = () => value; return fn }
  fn.mockReturnValueOnce = (value: any) => { fn.queue.push(() => value); return fn }
  fn.mockResolvedValue = (value: any) => { fn.defaultImpl = async () => value; return fn }
  fn.mockResolvedValueOnce = (value: any) => { fn.queue.push(async () => value); return fn }
  fn.mockRejectedValue = (value: any) => { fn.defaultImpl = async () => { throw value }; return fn }
  return fn
}

const api = {
  archiveSession: createMockFn(),
  unarchiveSession: createMockFn(),
  getSession: createMockFn(),
  clearSessionMessages: createMockFn(),
  delSession: createMockFn(),
  pinSession: createMockFn(),
  unpinSession: createMockFn(),
  updateSession: createMockFn(),
}

const sandboxWindowHolder: { current: EventTarget } = { current: new EventTarget() }
const windowProxy = new Proxy({} as EventTarget, {
  get(_target, prop) {
    const val = (sandboxWindowHolder.current as any)[prop]
    return typeof val === 'function' ? val.bind(sandboxWindowHolder.current) : val
  },
})
const mutationsSource = readFileSync(new URL('./sessionMutations.ts', import.meta.url), 'utf8')
const mutationsExports: any = {}
const mutationsTranspiled = ts.transpileModule(mutationsSource, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText
new Function('exports', 'require', 'window', mutationsTranspiled)(
  mutationsExports,
  (name: string) => {
    if (name === 'vue') return vue
    if (name === '@/api/chat') return api
    throw new Error(`Unexpected module: ${name}`)
  },
  windowProxy,
)

const {
  emitSessionArchiveChanged,
  isSessionArchiveBusy,
  setSessionArchived,
  SESSION_ARCHIVE_CHANGED_EVENT,
  SESSION_MUTATION_EVENT,
  useSessionArchiveState,
} = mutationsExports as {
  emitSessionArchiveChanged: (sessionId: string, archived_at: string | null) => void
  isSessionArchiveBusy: (error: any) => boolean
  setSessionArchived: (sessionId: string, archived: boolean) => Promise<string | null>
  SESSION_ARCHIVE_CHANGED_EVENT: string
  SESSION_MUTATION_EVENT: string
  useSessionArchiveState: typeof UseSessionArchiveState
}

const timestamp = '2026-12-15T10:00:00Z'
let dispose: (() => void) | undefined

beforeEach(() => {
  api.archiveSession.reset()
  api.unarchiveSession.reset()
  api.getSession.reset()
  sandboxWindowHolder.current = new EventTarget()
})
afterEach(() => {
  dispose?.()
  dispose = undefined
})

function mountArchive(id = vue.ref('session-a'), initial?: () => string | null | undefined) {
  let state!: ReturnType<typeof UseSessionArchiveState>
  const renderer = vue.createRenderer<any, any>({
    createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
    insert() {}, remove() {}, setText() {}, setElementText() {}, patchProp() {},
    parentNode: () => null, nextSibling: () => null,
  })
  const app = renderer.createApp(vue.defineComponent({
    setup() {
      state = useSessionArchiveState(() => id.value, initial)
      return () => vue.h('div')
    },
  }))
  app.mount({})
  dispose = () => app.unmount()
  return { state, id }
}
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}

describe('independent archive mutations', () => {
  it('publishes only the archive event after success, never removal/messagesCleared', async () => {
    const changed = createMockFn()
    const removed = createMockFn()
    sandboxWindowHolder.current.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, changed)
    sandboxWindowHolder.current.addEventListener(SESSION_MUTATION_EVENT, removed)
    api.archiveSession.mockResolvedValue({ success: true, data: { id: 'session-a', archived_at: timestamp } })
    await setSessionArchived('session-a', true)
    assert.deepEqual(api.archiveSession.calls[0], ['session-a'])
    assert.equal(changed.calls.length, 1)
    assert.deepEqual(changed.calls[0]![0].detail, { sessionId: 'session-a', archived_at: timestamp })
    assert.equal(removed.calls.length, 0)
  })
  it('publishes null on restore and keeps the original session id', async () => {
    const changed = createMockFn()
    sandboxWindowHolder.current.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, changed)
    api.unarchiveSession.mockResolvedValue({ success: true, data: { id: 'session-a', archived_at: null } })
    await setSessionArchived('session-a', false)
    assert.deepEqual(api.unarchiveSession.calls[0], ['session-a'])
    assert.deepEqual(changed.calls[0]![0].detail, { sessionId: 'session-a', archived_at: null })
  })
  for (const status of [409, 500] as const) {
    it(`does not notify or change consumers on HTTP ${status}`, async () => {
      const { state } = mountArchive(vue.ref('session-a'), () => timestamp)
      const changed = createMockFn()
      sandboxWindowHolder.current.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, changed)
      api.unarchiveSession.mockRejectedValue({ status })
      await assert.rejects(() => setSessionArchived('session-a', false), (err: any) => {
        assert.deepEqual(err, { status })
        return true
      })
      assert.equal(state.isArchived.value, true)
      assert.equal(changed.calls.length, 0)
    })
  }
  it('does not optimistically publish while a request is pending', async () => {
    const pending = deferred<any>()
    const changed = createMockFn()
    sandboxWindowHolder.current.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, changed)
    api.archiveSession.mockReturnValue(pending.promise)
    const request = setSessionArchived('session-a', true)
    assert.equal(changed.calls.length, 0)
    pending.resolve({ success: false, message: 'busy' })
    await assert.rejects(() => request, /busy/)
    assert.equal(changed.calls.length, 0)
  })
  it('rejects a malformed successful archive payload without unlocking consumers', async () => {
    api.unarchiveSession.mockResolvedValue({ success: true, data: {} })
    await assert.rejects(() => setSessionArchived('session-a', false), /invalid archive response/)
  })
  it('recognizes status shapes used by the request wrapper', () => {
    for (const error of [{ $httpStatus: 409 }, { response: { status: 409 } }, { status: 409 }]) {
      assert.equal(isSessionArchiveBusy(error), true)
    }
    assert.equal(isSessionArchiveBusy({ status: 500 }), false)
  })
})

describe('current archived conversation protection', () => {
  it('reads detail on refresh/deep link and waits before allowing programmatic send', async () => {
    const pending = deferred<any>()
    api.getSession.mockReturnValue(pending.promise)
    const { state } = mountArchive()
    assert.equal(state.loading.value, true)
    let ready = false
    const waiting = state.waitUntilReady().then(() => { ready = true })
    await vue.nextTick()
    assert.equal(ready, false)
    pending.resolve({ data: { archived_at: timestamp } })
    await waiting
    assert.equal(state.isArchived.value, true)
    assert.equal(state.loading.value, false)
  })
  it('immediately unlocks after restore without changing session id or request state', async () => {
    const lastRequestState = { agent_id: 'assistant', reasoning_effort: 'high' }
    const { state, id } = mountArchive(vue.ref('session-a'), () => timestamp)
    emitSessionArchiveChanged('unrelated-session', null)
    assert.equal(state.isArchived.value, true)
    api.unarchiveSession.mockResolvedValue({ success: true, data: { id: id.value, archived_at: null } })
    await setSessionArchived(id.value, false)
    assert.equal(state.isArchived.value, false)
    assert.equal(id.value, 'session-a')
    assert.deepEqual(lastRequestState, { agent_id: 'assistant', reasoning_effort: 'high' })
    assert.equal(api.getSession.calls.length, 0)
  })
  it('ignores detail responses started before an archive/restore event', async () => {
    const pending = deferred<any>()
    api.getSession.mockReturnValue(pending.promise)
    const { state } = mountArchive()
    emitSessionArchiveChanged('session-a', timestamp)
    pending.resolve({ data: { archived_at: null } })
    await vue.nextTick()
    assert.equal(state.archivedAt.value, timestamp)
  })
  it('ignores old session detail responses after switching ids', async () => {
    const old = deferred<any>()
    api.getSession.mockReturnValueOnce(old.promise).mockResolvedValueOnce({ data: { archived_at: null } })
    const { state, id } = mountArchive()
    id.value = 'session-b'
    await vue.nextTick()
    await vue.nextTick()
    old.resolve({ data: { archived_at: timestamp } })
    await vue.nextTick()
    assert.equal(state.isArchived.value, false)
  })
  it('cleans up archive listeners on unmount', () => {
    const { state } = mountArchive(vue.ref('session-a'), () => timestamp)
    dispose?.()
    dispose = undefined
    emitSessionArchiveChanged('session-a', null)
    assert.equal(state.isArchived.value, true)
  })
})
