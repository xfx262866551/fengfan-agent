import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { reactive } from 'vue'
import { fixture, flush } from '../test-utils/vueFixture.ts'

/**
 * 任务175/P1-3：引导独占互斥。
 *
 * 首次进入 /platform/creatChat 时，全局新手引导（`1 / 8 欢迎使用 风帆`）与
 * 对话情境引导（`1 / 4 选择知识范围`）各自延时触发、互不知情，两层遮罩
 * 叠在一起、焦点抢不到。修复分两层：
 *   1. `SpotlightGuide` 激活前先抢模块级独占锁，抢不到就不激活；关闭/卸载释放。
 *   2. 被挡住的一方在锁释放后补开，而不是永久错过。
 */

function setup(t: TestContext, options: { newUser?: boolean; settings?: boolean } = {}) {
  const saved = new Map<string, string>()
  const f = fixture(t, {
    getItem: key => saved.get(key) ?? null,
    setItem: (key, value) => { saved.set(key, value) },
    removeItem: key => { saved.delete(key) },
  })
  const guides = f.evaluate(readFileSync(new URL('../config/contextualGuides.ts', import.meta.url), 'utf8'), {})
  if (!options.newUser) saved.set(guides.GLOBAL_USER_GUIDE_KEY, '1')
  saved.set(guides.ASSISTANT_ENTRY_GUIDE_KEY, '1')
  const assistant = reactive({ visible: false, entry: 'sidebar' as const })
  const ui = reactive({
    showSettingsModal: options.settings ?? false,
    expandSidebar() {},
    openSettings() { this.showSettingsModal = true },
    closeSettings() { this.showSettingsModal = false },
  })
  const dependencies = {
    '@/config/contextualGuides': guides,
    '@/stores/assistant': { useAssistantStore: () => assistant },
    '@/stores/ui': { useUIStore: () => ui },
  }
  const spotlight = () => f.component(new URL('./SpotlightGuide.vue', import.meta.url), {
    ...dependencies,
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
  }, {
    active: false,
    steps: [{ key: 'only' }],
    stepI18nPrefix: 'test.steps',
  })
  return { ...f, guides, assistant, ui, dependencies, spotlight }
}

test('guide lock is exclusive and only the holder can release it', t => {
  const { guides } = setup(t)
  assert.equal(guides.acquireGuideLock('global'), true)
  assert.equal(guides.acquireGuideLock('contextual'), false, 'second guide must not steal the lock')
  assert.equal(guides.currentGuideOwner(), 'global')

  guides.releaseGuideLock('contextual')
  assert.equal(guides.currentGuideOwner(), 'global', 'non-holder release must be ignored')

  assert.equal(guides.acquireGuideLock('global'), true, 'holder re-acquire is idempotent')
  guides.releaseGuideLock('global')
  assert.equal(guides.currentGuideOwner(), null)
  assert.equal(guides.acquireGuideLock('contextual'), true, 'lock is free after release')
})

test('guide lock notifies subscribers so the blocked guide can retry', t => {
  const { guides } = setup(t)
  const seen: Array<string | null> = []
  const unsubscribe = guides.onGuideOwnerChange((owner: string | null) => seen.push(owner))
  guides.acquireGuideLock('a')
  guides.releaseGuideLock('a')
  unsubscribe()
  guides.acquireGuideLock('b')
  assert.deepEqual(seen, ['a', null], 'unsubscribe stops further notifications')
})

test('a spotlight guide refuses to activate while another guide holds the lock', t => {
  const f = setup(t)
  assert.equal(f.guides.acquireGuideLock('global-welcome'), true)

  const guide = f.spotlight()
  guide.vm.open()
  assert.equal(
    f.guides.currentGuideOwner(),
    'global-welcome',
    'the guide must not take over a lock held by another guide',
  )

  // 对方结束后才轮到自己；释放后再次激活成功。
  f.guides.releaseGuideLock('global-welcome')
  assert.equal(f.guides.currentGuideOwner(), null)
  guide.vm.open()
  assert.notEqual(f.guides.currentGuideOwner(), null, 'guide owns the lock after it is free')
})

test('spotlight guide releases the lock on unmount', t => {
  const f = setup(t)
  const first = f.spotlight()
  first.vm.open()
  assert.notEqual(f.guides.currentGuideOwner(), null)
  first.close()
  assert.equal(f.guides.currentGuideOwner(), null, 'unmount must not leak the lock')
})

test('global guide waits for a held lock and opens right after it is released', async t => {
  const f = setup(t, { newUser: true })
  assert.equal(f.guides.acquireGuideLock('contextual-chat'), true)

  const guide = f.component(new URL('./NewUserGuide.vue', import.meta.url), f.dependencies)
  t.mock.timers.tick(2000)
  await flush()
  assert.equal(guide.vm.active, false, 'a held lock blocks the global welcome')

  f.guides.releaseGuideLock('contextual-chat')
  await flush()
  t.mock.timers.tick(700)
  await flush()
  assert.equal(guide.vm.active, true, 'global welcome opens once the lock frees up')
})

test('page tour waits for a held lock and opens right after it is released', async t => {
  const f = setup(t)
  assert.equal(f.guides.acquireGuideLock('global-guide'), true)

  const page = f.component(new URL('./ContextualGuide.vue', import.meta.url), f.dependencies, {
    tour: 'kbList', when: true,
  })
  t.mock.timers.tick(2000)
  await flush()
  assert.equal(page.vm.active, false, 'a held lock blocks the page tour')

  f.guides.releaseGuideLock('global-guide')
  await flush()
  t.mock.timers.tick(600)
  await flush()
  assert.equal(page.vm.active, true, 'page tour opens once the lock frees up')
})

test('agent create guide skips optional model steps and closes when the user switches section', async t => {
  const f = setup(t)
  const guide = f.component(new URL('./AgentCreateContextualGuide.vue', import.meta.url), f.dependencies, {
    when: true,
    isAgentMode: false,
    currentSection: 'basic',
  })
  t.mock.timers.tick(600)
  await flush()
  assert.equal(guide.vm.active, true)

  const keys = Array.from(guide.vm.guideSteps, (step: any) => step.key)
  for (const key of ['navModel', 'model']) {
    const step = guide.vm.guideSteps.find((item: any) => item.key === key)
    assert.equal(step.optional, true, `${key} must be skippable for model-less employees (任务171)`)
  }

  // 用户手动切到别处：气泡必须收起，不能悬在「运行沙箱 / 温度」上。
  guide.vm.$.props.currentSection = 'tools'
  await flush()
  assert.equal(guide.vm.active, false)
  void keys
})

test('agent create guide clears timers and stays closed after unmount', async t => {
  const f = setup(t)
  const guide = f.component(new URL('./AgentCreateContextualGuide.vue', import.meta.url), f.dependencies, {
    when: true,
    isAgentMode: true,
    currentSection: 'basic',
  })
  // 在 450ms 定时器还没触发时就卸载：不能让定时器之后把 active 置回 true。
  guide.close()
  t.mock.timers.tick(2000)
  await flush()
  assert.equal(guide.vm.active, false)
  assert.equal(f.guides.currentGuideOwner(), null, 'unmount must not leak the guide lock')
})
