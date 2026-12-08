import assert from 'node:assert/strict'
import test from 'node:test'
import { clearProtectedImageCache, resolveCanvasImageUrl } from './protectedImageLoader.ts'

test('FE-7: clearProtectedImageCache invalidates in-flight fetches and revokes late blob URLs without polluting cache', async () => {
  const origFetch = globalThis.fetch
  const origCreate = URL.createObjectURL
  const origRevoke = URL.revokeObjectURL
  const origLocalStorage = (globalThis as any).localStorage

  let resolveFetch!: (resp: Response) => void
  const revoked: string[] = []
  let createdSeq = 0

  ;(globalThis as any).localStorage = {
    getItem: (k: string) => {
      if (k === 'weknora_token') return 'tok-user-a'
      if (k === 'weknora_user') return JSON.stringify({ id: 'user-a' })
      if (k === 'weknora_tenant') return JSON.stringify({ id: 10 })
      return null
    },
  }
  globalThis.fetch = (() =>
    new Promise<Response>((resolve) => {
      resolveFetch = resolve
    })) as typeof fetch
  URL.createObjectURL = () => `blob:http://localhost/img-${++createdSeq}`
  URL.revokeObjectURL = (u: string) => {
    revoked.push(u)
  }

  try {
    clearProtectedImageCache()
    const inflight = resolveCanvasImageUrl('local://10/exports/secret.png', {
      sessionId: 's1',
      messageId: 'm1',
    })

    // User logs out while fetch is still in flight.
    clearProtectedImageCache()

    // Old fetch resolves after logout with a valid image response.
    resolveFetch(new Response(new Blob(['png-bytes'], { type: 'image/png' }), { status: 200 }))
    const resolved = await inflight

    assert.equal(resolved, '', 'late pre-logout blob URL must not be returned')
    assert.deepEqual(revoked, ['blob:http://localhost/img-1'], 'late pre-logout blob URL must be revoked immediately')

    // Subsequent fetch after re-login must not receive the stale cached blob URL.
    let secondCalled = false
    globalThis.fetch = (async () => {
      secondCalled = true
      return new Response(new Blob(['png-2'], { type: 'image/png' }), { status: 200 })
    }) as typeof fetch
    const fresh = await resolveCanvasImageUrl('local://10/exports/secret.png', {
      sessionId: 's1',
      messageId: 'm1',
    })
    assert.equal(secondCalled, true, 'stale pre-logout blob must not pollute cache')
    assert.equal(fresh, 'blob:http://localhost/img-2')
  } finally {
    clearProtectedImageCache()
    globalThis.fetch = origFetch
    URL.createObjectURL = origCreate
    URL.revokeObjectURL = origRevoke
    ;(globalThis as any).localStorage = origLocalStorage
  }
})
