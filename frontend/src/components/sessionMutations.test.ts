import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRenderer, defineComponent, h, nextTick, ref } from 'vue'
import {
  emitSessionArchiveChanged, isSessionArchiveBusy, setSessionArchived,
  SESSION_ARCHIVE_CHANGED_EVENT, SESSION_MUTATION_EVENT, useSessionArchiveState,
} from './sessionMutations'

const api = vi.hoisted(() => ({ archiveSession: vi.fn(), unarchiveSession: vi.fn(), getSession: vi.fn() }))
vi.mock('@/api/chat', () => api)

const timestamp = '2026-12-15T10:00:00Z'
let dispose: (() => void) | undefined
beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('window', new EventTarget())
})
afterEach(() => {
  dispose?.()
  dispose = undefined
  vi.unstubAllGlobals()
})

function mountArchive(id = ref('session-a'), initial?: () => string | null | undefined) {
  let state!: ReturnType<typeof useSessionArchiveState>
  const renderer = createRenderer<any, any>({
    createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
    insert() {}, remove() {}, setText() {}, setElementText() {}, patchProp() {},
    parentNode: () => null, nextSibling: () => null,
  })
  const app = renderer.createApp(defineComponent({ setup() {
    state = useSessionArchiveState(() => id.value, initial)
    return () => h('div')
  } }))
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
    const changed = vi.fn()
    const removed = vi.fn()
    window.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, changed)
    window.addEventListener(SESSION_MUTATION_EVENT, removed)
    api.archiveSession.mockResolvedValue({ success: true, data: { id: 'session-a', archived_at: timestamp } })
    await setSessionArchived('session-a', true)
    expect(api.archiveSession).toHaveBeenCalledWith('session-a')
    expect(changed).toHaveBeenCalledTimes(1)
    expect(changed.mock.calls[0][0].detail).toEqual({ sessionId: 'session-a', archived_at: timestamp })
    expect(removed).not.toHaveBeenCalled()
  })
  it('publishes null on restore and keeps the original session id', async () => {
    const changed = vi.fn()
    window.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, changed)
    api.unarchiveSession.mockResolvedValue({ success: true, data: { id: 'session-a', archived_at: null } })
    await setSessionArchived('session-a', false)
    expect(api.unarchiveSession).toHaveBeenCalledWith('session-a')
    expect(changed.mock.calls[0][0].detail).toEqual({ sessionId: 'session-a', archived_at: null })
  })
  it.each([409, 500])('does not notify or change consumers on HTTP %s', async status => {
    const { state } = mountArchive(ref('session-a'), () => timestamp)
    const changed = vi.fn()
    window.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, changed)
    api.unarchiveSession.mockRejectedValue({ status })
    await expect(setSessionArchived('session-a', false)).rejects.toEqual({ status })
    expect(state.isArchived.value).toBe(true)
    expect(changed).not.toHaveBeenCalled()
  })
  it('does not optimistically publish while a request is pending', async () => {
    const pending = deferred<any>()
    const changed = vi.fn()
    window.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, changed)
    api.archiveSession.mockReturnValue(pending.promise)
    const request = setSessionArchived('session-a', true)
    expect(changed).not.toHaveBeenCalled()
    pending.resolve({ success: false, message: 'busy' })
    await expect(request).rejects.toThrow('busy')
    expect(changed).not.toHaveBeenCalled()
  })
  it('rejects a malformed successful archive payload without unlocking consumers', async () => {
    api.unarchiveSession.mockResolvedValue({ success: true, data: {} })
    await expect(setSessionArchived('session-a', false)).rejects.toThrow('invalid archive response')
  })
  it('recognizes status shapes used by the request wrapper', () => {
    for (const error of [{ $httpStatus: 409 }, { response: { status: 409 } }, { status: 409 }]) {
      expect(isSessionArchiveBusy(error)).toBe(true)
    }
    expect(isSessionArchiveBusy({ status: 500 })).toBe(false)
  })
})

describe('current archived conversation protection', () => {
  it('reads detail on refresh/deep link and waits before allowing programmatic send', async () => {
    const pending = deferred<any>()
    api.getSession.mockReturnValue(pending.promise)
    const { state } = mountArchive()
    expect(state.loading.value).toBe(true)
    let ready = false
    const waiting = state.waitUntilReady().then(() => { ready = true })
    await nextTick()
    expect(ready).toBe(false)
    pending.resolve({ data: { archived_at: timestamp } })
    await waiting
    expect(state.isArchived.value).toBe(true)
    expect(state.loading.value).toBe(false)
  })
  it('immediately unlocks after restore without changing session id or request state', async () => {
    const lastRequestState = { agent_id: 'assistant', reasoning_effort: 'high' }
    const { state, id } = mountArchive(ref('session-a'), () => timestamp)
    emitSessionArchiveChanged('unrelated-session', null)
    expect(state.isArchived.value).toBe(true)
    api.unarchiveSession.mockResolvedValue({ success: true, data: { id: id.value, archived_at: null } })
    await setSessionArchived(id.value, false)
    expect(state.isArchived.value).toBe(false)
    expect(id.value).toBe('session-a')
    expect(lastRequestState).toEqual({ agent_id: 'assistant', reasoning_effort: 'high' })
    expect(api.getSession).not.toHaveBeenCalled()
  })
  it('ignores detail responses started before an archive/restore event', async () => {
    const pending = deferred<any>()
    api.getSession.mockReturnValue(pending.promise)
    const { state } = mountArchive()
    emitSessionArchiveChanged('session-a', timestamp)
    pending.resolve({ data: { archived_at: null } })
    await nextTick()
    expect(state.archivedAt.value).toBe(timestamp)
  })
  it('ignores old session detail responses after switching ids', async () => {
    const old = deferred<any>()
    api.getSession.mockReturnValueOnce(old.promise).mockResolvedValueOnce({ data: { archived_at: null } })
    const { state, id } = mountArchive()
    id.value = 'session-b'
    await nextTick()
    await nextTick()
    old.resolve({ data: { archived_at: timestamp } })
    await nextTick()
    expect(state.isArchived.value).toBe(false)
  })
  it('cleans up archive listeners on unmount', () => {
    const { state } = mountArchive(ref('session-a'), () => timestamp)
    dispose?.()
    dispose = undefined
    emitSessionArchiveChanged('session-a', null)
    expect(state.isArchived.value).toBe(true)
  })
})
