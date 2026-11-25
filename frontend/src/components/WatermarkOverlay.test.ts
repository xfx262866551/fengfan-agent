import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { reactive, ref } from 'vue'
import { fixture, flush } from '../test-utils/vueFixture.ts'

test('WatermarkOverlay renders tiled SVG identity and timestamp when enabled', async (t: TestContext) => {
  const f = fixture(t)
  const { vm, close } = f.component(
    new URL('./WatermarkOverlay.vue', import.meta.url),
    {
      '@/stores/auth': {
        useAuthStore: () => ({
          user: { id: 'u1', username: '张小风', email: 'zxf@fengfan.local' },
          currentUserId: 'u1',
        }),
      },
      '@/composables/useWatermark': {
        useWatermark: () => ({
          state: { enabled: false, displayName: '张小风', email: 'zxf@fengfan.local', loaded: true },
          loadWatermarkSetting: async () => ({ enabled: false }),
        }),
      },
    },
    {
      enabledOverride: true,
      timestampOverride: '2026-11-26 01:00',
    },
  )

  await flush()
  assert.equal((vm as any).isVisible, true)
  const label = String((vm as any).watermarkText || '')
  assert.ok(label.includes('张小风'), `label should include display name, got: ${label}`)
  assert.ok(label.includes('2026-11-26 01:00'), `label should include timestamp, got: ${label}`)
  const bg = String((vm as any).overlayStyle?.backgroundImage || '')
  assert.ok(bg.includes('data:image/svg+xml'), `backgroundImage should contain SVG Data URI, got: ${bg}`)
  assert.ok(decodeURIComponent(bg).includes('张小风'), 'decoded SVG should include user display name')
  close()

  const sfc = readFileSync(new URL('./WatermarkOverlay.vue', import.meta.url), 'utf8')
  assert.ok(sfc.includes('pointer-events: none;'), 'WatermarkOverlay must set pointer-events: none')
})

test('WatermarkOverlay hides when disabled', async (t: TestContext) => {
  const f = fixture(t)
  const { vm, close } = f.component(
    new URL('./WatermarkOverlay.vue', import.meta.url),
    {
      '@/stores/auth': {
        useAuthStore: () => ({
          user: { id: 'u1', username: '张小风', email: 'zxf@fengfan.local' },
          currentUserId: 'u1',
        }),
      },
      '@/composables/useWatermark': {
        useWatermark: () => ({
          state: { enabled: false, displayName: '张小风', email: 'zxf@fengfan.local', loaded: true },
          loadWatermarkSetting: async () => ({ enabled: false }),
        }),
      },
    },
    {
      enabledOverride: false,
    },
  )

  await flush()
  assert.equal((vm as any).isVisible, false)
  close()
})

test('WatermarkOverlay resets cached identity on user switch / logout', async (t: TestContext) => {
  const f = fixture(t)
  const activeUser = ref<{ id: string; username: string; email: string } | null>({
    id: 'user-a',
    username: '员工甲',
    email: 'a@fengfan.local',
  })
  const wmState = reactive({
    enabled: true,
    displayName: '员工甲',
    email: 'a@fengfan.local',
    ownerUserId: 'user-a',
    loaded: true,
  })
  let resetCount = 0
  const resetWatermarkState = () => {
    resetCount++
    wmState.enabled = false
    wmState.displayName = ''
    wmState.email = ''
    wmState.ownerUserId = ''
    wmState.loaded = false
  }

  const { vm, close } = f.component(
    new URL('./WatermarkOverlay.vue', import.meta.url),
    {
      '@/stores/auth': {
        useAuthStore: () => ({
          get user() {
            return activeUser.value
          },
          get currentUserId() {
            return activeUser.value?.id || ''
          },
        }),
      },
      '@/composables/useWatermark': {
        useWatermark: () => ({
          state: wmState,
          loadWatermarkSetting: async (_force?: boolean, uid?: string) => {
            wmState.ownerUserId = uid || ''
            wmState.displayName = activeUser.value?.username || ''
            wmState.email = activeUser.value?.email || ''
            wmState.loaded = true
            return wmState
          },
          resetWatermarkState,
        }),
      },
    },
    {
      timestampOverride: '2026-11-26 03:10',
    },
  )

  await flush()
  assert.ok(String((vm as any).watermarkText).includes('员工甲'))

  // Simulate reactive SPA user switch: watch triggers resetWatermarkState and switches display identity cleanly.
  activeUser.value = { id: 'user-b', username: '员工乙', email: 'b@fengfan.local' }
  await flush()
  assert.ok(resetCount >= 1, 'watcher should invoke resetWatermarkState on currentUserId change')
  assert.equal(String((vm as any).watermarkText).includes('员工甲'), false)
  assert.ok(String((vm as any).watermarkText).includes('员工乙'))
  close()

  const authStoreSrc = readFileSync(new URL('../stores/auth.ts', import.meta.url), 'utf8')
  assert.ok(authStoreSrc.includes('resetWatermarkState()'), 'authStore.logout must call resetWatermarkState()')
})
