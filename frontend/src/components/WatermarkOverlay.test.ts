import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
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
