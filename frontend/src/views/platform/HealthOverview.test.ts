import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { ref } from 'vue'
import { createI18n } from 'vue-i18n'
import zhCN from '../../i18n/locales/zh-CN.ts'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

test('HealthOverview loads 7 subsystems for company admin and supports re-probe', async (t: TestContext) => {
  const f = fixture(t)
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': zhCN },
  })

  let probeCount = 0
  const sampleOverview = {
    overall_status: 'degraded',
    checked_at: '2026-11-26T12:00:00Z',
    components: [
      { key: 'database', name: 'Relational DB', status: 'healthy', latency_ms: 4, checked_at: '2026-11-26T12:00:00Z' },
      { key: 'redis', name: 'Redis Cache', status: 'healthy', latency_ms: 2, checked_at: '2026-11-26T12:00:00Z' },
      { key: 'vector_store', name: 'Vector Engine', status: 'healthy', latency_ms: 3, checked_at: '2026-11-26T12:00:00Z', details: { driver: 'postgres' } },
      { key: 'doc_parser', name: 'Document Parser', status: 'healthy', latency_ms: 5, checked_at: '2026-11-26T12:00:00Z' },
      { key: 'model_pool', name: 'Model Failover Pools', status: 'degraded', latency_ms: 1, checked_at: '2026-11-26T12:00:00Z', details: { pool_count: 1, healthy_members: 1, cooling_members: 1 } },
      { key: 'im_channels', name: 'IM Channels', status: 'unconfigured', latency_ms: 0, checked_at: '2026-11-26T12:00:00Z', details: { platforms: [{ platform: 'dingtalk', configured: false }] } },
      { key: 'external_datasources', name: 'External Data Sources', status: 'healthy', latency_ms: 8, checked_at: '2026-11-26T12:00:00Z', details: { enabled_count: 1, healthy_count: 1, sources: [] } },
    ],
  }

  const { vm, close } = f.component(new URL('./HealthOverview.vue', import.meta.url), {
    'vue-i18n': {
      useI18n: () => ({
        t: i18n.global.t,
        te: i18n.global.te,
        locale: ref('zh-CN'),
      }),
    },
    'tdesign-vue-next': {
      MessagePlugin: {
        success: () => {},
        error: () => {},
      },
    },
    '@/api/system/health': {
      getHealthOverview: async () => ({ success: true, data: sampleOverview }),
      probeHealthOverview: async () => {
        probeCount++
        return {
          success: true,
          data: { ...sampleOverview, overall_status: 'healthy' },
        }
      },
    },
  })

  await flush()
  assert.equal((vm as any).forbidden, false)
  assert.equal((vm as any).loadError, null)
  assert.equal((vm as any).components.length, 7)

  await (vm as any).runProbe()
  await flush()
  assert.equal(probeCount, 1)
  assert.equal((vm as any).overview.overall_status, 'healthy')
  close()
})

test('HealthOverview renders explicit 403 forbidden state without action button flicker', async (t: TestContext) => {
  const f = fixture(t)
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': zhCN },
  })

  let rejectLoad!: (err: any) => void
  const pendingPromise = new Promise((_, reject) => {
    rejectLoad = reject
  })

  const { vm, close } = f.component(new URL('./HealthOverview.vue', import.meta.url), {
    'vue-i18n': {
      useI18n: () => ({
        t: i18n.global.t,
        te: i18n.global.te,
        locale: ref('zh-CN'),
      }),
    },
    'tdesign-vue-next': {
      MessagePlugin: {
        success: () => {},
        error: () => {},
      },
    },
    '@/api/system/health': {
      getHealthOverview: () => pendingPromise,
      probeHealthOverview: async () => ({ success: false, data: null }),
    },
  })

  // Before response arrives: overview is null so v-if="!forbidden && overview" hides action buttons
  assert.equal((vm as any).overview, null)
  assert.equal((vm as any).forbidden, false)

  const err: any = new Error('Request failed with status code 403')
  err.status = 403
  rejectLoad(err)
  await flush()
  assert.equal((vm as any).forbidden, true)
  assert.equal((vm as any).components.length, 0)
  close()
})

test('HealthOverview renders readable error state on 500 and recovers on retry', async (t: TestContext) => {
  const f = fixture(t)
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': zhCN },
  })

  let attempt = 0
  const { vm, close } = f.component(new URL('./HealthOverview.vue', import.meta.url), {
    'vue-i18n': {
      useI18n: () => ({
        t: i18n.global.t,
        te: i18n.global.te,
        locale: ref('zh-CN'),
      }),
    },
    'tdesign-vue-next': {
      MessagePlugin: {
        success: () => {},
        error: () => {},
      },
    },
    '@/api/system/health': {
      getHealthOverview: async () => {
        attempt++
        if (attempt === 1) {
          const err: any = new Error('Internal Server Error')
          err.status = 500
          throw err
        }
        return {
          success: true,
          data: { overall_status: 'healthy', checked_at: '2026-11-26T12:00:00Z', components: [] },
        }
      },
      probeHealthOverview: async () => ({ success: true, data: { overall_status: 'healthy', checked_at: '2026-11-26T12:00:00Z', components: [] } }),
    },
  })

  await flush()
  assert.equal((vm as any).forbidden, false)
  assert.equal((vm as any).loadError, zhCN.healthOverview.loadFailed)

  await (vm as any).loadOverview()
  await flush()
  assert.equal((vm as any).loadError, null)
  close()
})

test('HealthOverview template enforces unconfigured copy, non-flicker actions, error block, and min-width: 0', () => {
  const sfc = readFileSync(new URL('./HealthOverview.vue', import.meta.url), 'utf8')
  assert.match(sfc, /v-if="!forbidden && overview"/)
  assert.match(sfc, /v-else-if="item\.status === 'unconfigured'"/)
  assert.match(sfc, /healthOverview\.notConfigured/)
  assert.match(sfc, /v-else-if="item\.status === 'healthy'"/)
  assert.match(sfc, /v-else-if="loadError"/)
  assert.match(sfc, /min-width:\s*0;/)
})
