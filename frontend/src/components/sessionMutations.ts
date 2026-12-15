import { computed, onMounted, onUnmounted, ref, watch, type Ref } from 'vue'
import {
  archiveSession,
  unarchiveSession,
  getSession,
  clearSessionMessages,
  delSession,
  pinSession,
  unpinSession,
  updateSession,
} from '@/api/chat'

export const SESSION_MUTATION_EVENT = 'weknora:session-mutation'
// Archive is not removal: never dismiss the open conversation or its request state.
export const SESSION_ARCHIVE_CHANGED_EVENT = 'weknora:session-archive-changed'

export interface SessionArchiveChangedDetail {
  sessionId: string
  archived_at: string | null
}

export function emitSessionArchiveChanged(sessionId: string, archived_at: string | null): void {
  if (typeof window === 'undefined') return
  window.dispatchEvent(new CustomEvent<SessionArchiveChangedDetail>(SESSION_ARCHIVE_CHANGED_EVENT, {
    detail: { sessionId, archived_at },
  }))
}

export function isSessionArchiveBusy(error: any): boolean {
  return (error?.$httpStatus ?? error?.response?.status ?? error?.status) === 409
}

export async function setSessionArchived(sessionId: string, archived: boolean): Promise<void> {
  const response = ensureSuccess(archived ? await archiveSession(sessionId) : await unarchiveSession(sessionId))
  if (archived ? typeof response.data?.archived_at !== 'string' || !response.data.archived_at
    : response.data?.archived_at !== null) {
    throw new Error('invalid archive response')
  }
  // Only publish the server-confirmed state; failures leave every consumer unchanged.
  emitSessionArchiveChanged(sessionId, response.data.archived_at)
}

/** Shared read-only protection without touching LastRequestState or remounting ChatView. */
export function useSessionArchiveState(
  sessionId: () => string | undefined,
  initial?: () => string | null | undefined,
): { archivedAt: Ref<string | null>; loading: Ref<boolean>; isArchived: Ref<boolean>; waitUntilReady: () => Promise<void> } {
  const archivedAt = ref<string | null>(null)
  const loading = ref(false)
  let generation = 0
  watch(() => [sessionId(), initial?.()] as const, async ([id, known]) => {
    const token = ++generation
    archivedAt.value = known ?? null
    loading.value = false
    if (!id || known !== undefined) return
    loading.value = true
    try {
      const response: any = await getSession(id)
      if (token === generation) archivedAt.value = response?.data?.archived_at ?? null
    } catch {
      // Detail failures must not reset a previously confirmed archive state.
    } finally {
      if (token === generation) loading.value = false
    }
  }, { immediate: true, flush: 'sync' })
  const handleArchiveChanged = (event: Event) => {
    const detail = (event as CustomEvent<SessionArchiveChangedDetail>).detail
    if (detail?.sessionId !== sessionId()) return
    ++generation // A pre-mutation detail response must not overwrite this state.
    archivedAt.value = detail.archived_at
    loading.value = false
  }
  onMounted(() => {
    if (typeof window !== 'undefined') window.addEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleArchiveChanged)
  })
  onUnmounted(() => {
    ++generation
    if (typeof window !== 'undefined') window.removeEventListener(SESSION_ARCHIVE_CHANGED_EVENT, handleArchiveChanged)
  })
  const waitUntilReady = (): Promise<void> => {
    if (!loading.value) return Promise.resolve()
    return new Promise(resolve => {
      const stop = watch(loading, value => {
        if (!value) { stop(); resolve() }
      }, { flush: 'sync' })
    })
  }
  return { archivedAt, loading, isArchived: computed(() => Boolean(archivedAt.value)), waitUntilReady }
}

export interface SessionMutationPatch {
  title?: string
  is_pinned?: boolean
  pinned_at?: string | null
}

export interface SessionMutationDetail {
  sessionId: string
  patch?: SessionMutationPatch
  messagesCleared?: boolean
  removed?: boolean
}

export function notifySessionMutation(detail: SessionMutationDetail): void {
  if (typeof window === 'undefined') return
  window.dispatchEvent(new CustomEvent<SessionMutationDetail>(SESSION_MUTATION_EVENT, { detail }))
}

function ensureSuccess(response: any): any {
  if (!response?.success) {
    throw new Error(response?.message || 'session mutation failed')
  }
  return response
}

export async function renameSession(
  sessionId: string,
  title: string,
  description = '',
): Promise<any> {
  const response = ensureSuccess(await updateSession(sessionId, { title, description }))
  const nextTitle = response.data?.title || title
  notifySessionMutation({ sessionId, patch: { title: nextTitle } })
  return response.data
}

export async function setSessionPinned(sessionId: string, pinned: boolean): Promise<void> {
  const response = ensureSuccess(pinned ? await pinSession(sessionId) : await unpinSession(sessionId))
  notifySessionMutation({
    sessionId,
    patch: {
      is_pinned: pinned,
      pinned_at: pinned ? new Date().toISOString() : null,
    },
  })
}

export async function clearSession(sessionId: string): Promise<void> {
  ensureSuccess(await clearSessionMessages(sessionId))
  notifySessionMutation({ sessionId, messagesCleared: true })
}

export async function removeSession(sessionId: string): Promise<void> {
  ensureSuccess(await delSession(sessionId))
  notifySessionMutation({ sessionId, removed: true })
}
