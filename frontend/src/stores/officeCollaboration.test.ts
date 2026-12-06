import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { runInNewContext } from 'node:vm'
import * as pinia from 'pinia'
import * as vue from 'vue'
import ts from 'typescript'

import type {
  OfficePresenceItem,
  OfficePresenceSnapshot,
} from '@/api/officeCollaboration'

type OfficeStore = typeof import('./officeCollaboration').useOfficeCollaborationStore

const storage = new Map<string, string>()
const timers = new Map<number, () => void>()
const transport: {
  requests: Array<{
    url: string
    options: any
    reject: (reason?: unknown) => void
  }>
} = { requests: [] }
let nextTimerId = 1
let useOfficeCollaborationStore: OfficeStore

const localStorageMock = {
  getItem: (key: string) => storage.get(key) ?? null,
  setItem: (key: string, value: string) => storage.set(key, value),
  removeItem: (key: string) => storage.delete(key),
}
const windowMock = {
  setTimeout(callback: () => void) {
    const id = nextTimerId++
    timers.set(id, callback)
    return id
  },
  clearTimeout(id: number) {
    timers.delete(id)
  },
}

function compile(source: string) {
  return ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
}

function loadApi() {
  const source = readFileSync(new URL('../api/officeCollaboration.ts', import.meta.url), 'utf8')
  const exports: Record<string, unknown> = {}
  runInNewContext(compile(source), {
    exports,
    localStorage: localStorageMock,
    fetch: async () => new Response(''),
    require(name: string) {
      if (name === '@/utils/request') {
        return {
          get: () => { throw new Error('Unexpected GET') },
          post: () => { throw new Error('Unexpected POST') },
        }
      }
      if (name === '@/utils/api-base') return { getApiBaseUrl: () => '/prefix' }
      throw new Error(`Unexpected import: ${name}`)
    },
  })
  return exports
}

function loadStore(api: Record<string, unknown>) {
  const source = readFileSync(new URL('./officeCollaboration.ts', import.meta.url), 'utf8')
  const exports: { useOfficeCollaborationStore?: OfficeStore } = {}
  runInNewContext(compile(source), {
    exports,
    localStorage: localStorageMock,
    window: windowMock,
    AbortController,
    require(name: string) {
      if (name === 'vue') return vue
      if (name === 'pinia') return pinia
      if (name === '@/api/officeCollaboration') return api
      if (name === '@/utils/api-base') return { getApiBaseUrl: () => '/prefix' }
      if (name === '@/utils/authRefresh') {
        return {
          refreshAccessTokenShared: async () => {
            const rt = localStorageMock.getItem('weknora_refresh_token')
            if (!rt) throw new Error('no refresh token')
            localStorageMock.setItem('weknora_token', 'refreshed-token')
            return 'refreshed-token'
          },
        }
      }
      if (name === '@/utils') return { generateRandomString: () => 'request-id' }
      if (name === '@/i18n') {
        return { __esModule: true, default: { global: { locale: { value: 'en-US' }, t: (key: string) => key } } }
      }
      if (name === '@microsoft/fetch-event-source') {
        return {
          fetchEventSource(url: string, options: any) {
            const request = { url, options, reject: undefined as ((reason?: unknown) => void) | undefined }
            const promise = new Promise<void>((resolve, reject) => {
              request.reject = reject
              options.signal.addEventListener('abort', () => resolve())
            })
            transport.requests.push(request as typeof transport.requests[number])
            return promise
          },
        }
      }
      throw new Error(`Unexpected import: ${name}`)
    },
  })
  assert.ok(exports.useOfficeCollaborationStore, 'store export missing')
  return exports.useOfficeCollaborationStore
}

before(() => {
  useOfficeCollaborationStore = loadStore(loadApi())
})

after(() => {
  storage.clear()
  timers.clear()
  transport.requests.length = 0
})

function item(userId: string, pending = 0, status: OfficePresenceItem['status'] = 'idle'): OfficePresenceItem {
  return {
    user_id: userId,
    user_name: userId,
    dept_tenant_id: 12,
    dept_name: 'Engineering',
    status,
    screen_badge: status,
    topic_label: '',
    pending_directive_count: pending,
    since: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z',
  }
}

function snapshot(items: OfficePresenceItem[]): OfficePresenceSnapshot {
  return {
    company_tenant_id: 1,
    scope_tenant_id: 12,
    scope: 'department',
    generated_at: '2026-12-01T00:00:00Z',
    total_members: items.length,
    working_members: items.filter((entry) => entry.status !== 'idle' && entry.status !== 'error').length,
    items,
    departments: [],
    zones: [],
    org_version: 1,
  }
}

function createStore() {
  transport.requests.length = 0
  timers.clear()
  storage.set('weknora_token', 'test-token')
  storage.set('weknora_selected_tenant_id', '1')
  return useOfficeCollaborationStore(pinia.createPinia())
}

const flush = () => new Promise<void>((resolve) => setImmediate(resolve))

test('presence frames replace scoped items, zones, and org_version instead of merging', () => {
  const store = createStore()
  store.snapshot = snapshot([item('departed', 1), item('remaining', 0)])
  store.applyPresenceFrame({
    type: 'presence',
    items: [item('remaining', 0)],
    zones: [{
      tenant_id: 12,
      name: 'Engineering',
      floor_no: 2,
      sort_order: 1,
      is_hq: false,
      total_members: 1,
      working_members: 0,
      ai_seat_count: 0,
    }],
    org_version: 9,
    generated_at: '2026-12-01T00:01:00Z',
  })

  assert.deepEqual(Array.from(store.items, (entry) => entry.user_id), ['remaining'])
  assert.equal(store.snapshot?.zones?.[0]?.name, 'Engineering')
  assert.equal(store.snapshot?.org_version, 9)
  assert.equal(store.lastUpdatedAt, '2026-12-01T00:01:00Z')

  store.applyPresenceFrame({ org_version: 10, generated_at: '2026-12-01T00:01:30Z' })
  assert.deepEqual(Array.from(store.items, (entry) => entry.user_id), ['remaining'])
  assert.equal(store.snapshot?.org_version, 10)

  store.applyPresenceFrame({ items: [], generated_at: '2026-12-01T00:02:00Z' })
  assert.equal(store.items.length, 0)
  assert.equal(store.totalMembers, 0)
})

test('a pending directive drop emits one acknowledged beacon and increments the revision', () => {
  const store = createStore()
  store.snapshot = snapshot([item('employee', 2)])
  const revision = store.directiveRevision

  store.applyPresenceFrame({
    items: [item('employee', 0)],
    generated_at: '2026-12-01T00:03:00Z',
  })

  assert.equal(store.directiveRevision, revision + 1)
  assert.equal(store.beacons.length, 1)
  assert.equal(store.beacons[0]?.kind, 'acknowledged')
  assert.equal(store.beacons[0]?.targetUserId, 'employee')

  store.applyPresenceFrame({
    items: [item('employee', 0)],
    generated_at: '2026-12-01T00:03:00Z',
  })
  assert.equal(store.directiveRevision, revision + 1)
  assert.equal(store.beacons.length, 1)
})

test('a null snapshot is initialized from the first SSE frame, then updated in place', () => {
  // 任务184/185 复核返工 P1-1：员工「我的协同与批示」页不调用 load()，
  // snapshot 恒为 null；SSE 帧必须能就地初始化并持续推进 lastUpdatedAt。
  const store = createStore()
  assert.equal(store.snapshot, null)
  assert.equal(store.lastUpdatedAt, '')

  store.applyPresenceFrame({
    type: 'presence',
    scene: 'self',
    scope: 'self',
    scope_tenant_id: 11,
    items: [item('employee', 2)],
    org_version: 3,
    generated_at: '2026-12-02T00:00:00Z',
  } as any)

  assert.notEqual(store.snapshot, null)
  const initialized = store.snapshot as { org_version?: number; scope?: string } | null
  assert.equal(initialized?.org_version, 3)
  assert.equal(initialized?.scope, 'self')
  assert.equal(store.items.length, 1)
  assert.equal(store.lastUpdatedAt, '2026-12-02T00:00:00Z')

  const revision = store.directiveRevision

  // 后续 update 帧：pending 由 2 降到 0，必须推进 lastUpdatedAt 并触发 acknowledged。
  store.applyPresenceFrame({
    type: 'presence',
    items: [item('employee', 0)],
    generated_at: '2026-12-02T00:01:00Z',
  })

  assert.equal(store.lastUpdatedAt, '2026-12-02T00:01:00Z')
  assert.equal((store.snapshot as { org_version?: number } | null)?.org_version, 3)
  assert.equal(store.directiveRevision, revision + 1)
  assert.equal(store.beacons.length, 1)
  assert.equal(store.beacons[0]?.kind, 'acknowledged')
  assert.equal(store.beacons[0]?.targetUserId, 'employee')
})

test('SSE includes dept_tenant_id, deduplicates identical streams, and restarts on range changes', () => {
  const store = createStore()
  store.startStream(1, 12)
  assert.equal(
    transport.requests[0]?.url,
    '/prefix/api/v1/tenants/1/office/stream?dept_tenant_id=12',
  )
  assert.equal(transport.requests[0]?.options.headers.Authorization, 'Bearer test-token')
  assert.equal(transport.requests[0]?.options.headers['X-Tenant-ID'], '1')

  store.startStream(1, 12)
  assert.equal(transport.requests.length, 1)

  store.startStream(1, 13)
  assert.equal(transport.requests.length, 2)
  assert.equal(transport.requests[0]?.options.signal.aborted, true)
  assert.equal(
    transport.requests[1]?.url,
    '/prefix/api/v1/tenants/1/office/stream?dept_tenant_id=13',
  )
  store.stopStream()
  assert.equal(transport.requests[1]?.options.signal.aborted, true)
})

// 任务191/A102 定点返工（P1-2 残留）：无有效租户时后端回 409，旧实现只把
// 401/403 当终态，于是每 2 秒重连一次，服务端日志被 409 刷满（实测 580+ 条）。
// 409 以及其他非 408/429 的 4xx 同样是终态：参数或身份问题重试不会自愈。
for (const status of [400, 401, 403, 409, 422]) {
  test(`SSE ${status} is terminal and never schedules a reconnect`, async () => {
    const store = createStore()
    store.startStream(1, 12)
    const request = transport.requests[0]!

    await assert.rejects(
      request.options.onopen(new Response('', { status })),
      new RegExp(`office stream refused: ${status}`),
    )
    assert.throws(() => request.options.onerror(new Error('refused')), /terminated/)
    request.reject(new Error('refused'))
    await flush()

    for (const callback of [...timers.values()]) callback()
    await flush()
    assert.equal(transport.requests.length, 1, `${status} 不得触发重连`)
    assert.equal(store.streaming, false)
    store.stopStream()
  })
}

// 408 / 429 是"暂时性"的，仍应重连——否则一次抖动就永久停掉实时态势。
for (const status of [408, 429]) {
  test(`SSE ${status} is retryable`, async () => {
    const store = createStore()
    store.startStream(1, 12)
    const request = transport.requests[0]!
    await assert.rejects(request.options.onopen(new Response('', { status })))
    request.reject(new Error('retry'))
    await flush()

    for (const callback of [...timers.values()]) callback()
    await flush()
    assert.equal(transport.requests.length, 2, `${status} 应安排重连`)
    store.stopStream()
  })
}

test('event:update replaces presence once and directive events still emit beacons', () => {
  const store = createStore()
  store.snapshot = snapshot([item('old', 0)])
  store.startStream(1, 12)
  const request = transport.requests[0]!

  request.options.onmessage({
    event: 'update',
    data: JSON.stringify({
      type: 'presence',
      items: [item('new', 0)],
      generated_at: '2026-12-01T00:04:00Z',
    }),
  })
  assert.deepEqual(Array.from(store.items, (entry) => entry.user_id), ['new'])

  const revision = store.directiveRevision
  request.options.onmessage({
    event: 'directive',
    data: JSON.stringify({
      type: 'directive',
      directive: {
        id: 'directive-1',
        target_user_id: 'new',
        status: 'sent',
        directive_type: 'assign',
      },
    }),
  })
  assert.equal(store.directiveRevision, revision + 1)
  assert.equal(store.beacons[0]?.directiveId, 'directive-1')
  assert.equal(store.beacons[0]?.kind, 'sent')
  store.stopStream()
})

test('a normal server close reconnects with the same department range', async () => {
  const store = createStore()
  store.startStream(1, 12)
  transport.requests[0]!.options.onclose()
  assert.equal(timers.size, 1)

  for (const callback of [...timers.values()]) callback()
  await flush()
  assert.equal(transport.requests.length, 2)
  assert.equal(
    transport.requests[1]?.url,
    '/prefix/api/v1/tenants/1/office/stream?dept_tenant_id=12',
  )
  store.stopStream()
})

test('SSE 401 with refresh_token refreshes once and reconnects, and resetState clears snapshot', async () => {
  const store = createStore()
  storage.set('weknora_refresh_token', 'rt-valid')
  store.snapshot = snapshot([item('alice', 0)])
  store.startStream(1, 12)

  await transport.requests[0]!.options.onopen(new Response('', { status: 401 }))
  await flush()
  assert.equal(transport.requests.length, 2)
  assert.equal(transport.requests[1]?.options.headers.Authorization, 'Bearer refreshed-token')

  store.resetState()
  assert.equal(store.snapshot, null)
  assert.equal(store.streaming, false)
  storage.delete('weknora_refresh_token')
})
