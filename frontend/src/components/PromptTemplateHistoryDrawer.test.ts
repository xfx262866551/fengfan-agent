import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { afterEach, describe, it } from 'node:test'
import { compileScript, compileTemplate, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'
import type { PromptTemplate, PromptTemplateVersion } from '@/api/prompt-template'

// In-memory Vue renderer exercises the real SFC without adding a DOM/test-utils dependency.
const source = readFileSync(new URL('./PromptTemplateHistoryDrawer.vue', import.meta.url), 'utf8')
const { descriptor } = parse(source)
const script = compileScript(descriptor, { id: 'r18-test' })
const template = compileTemplate({
  source: descriptor.template!.content,
  filename: 'PromptTemplateHistoryDrawer.vue',
  id: 'r18-test',
  compilerOptions: { bindingMetadata: script.bindings },
})
const cleanups: Array<() => void> = []
afterEach(() => { cleanups.splice(0).forEach(cleanup => cleanup()) })
const flush = async () => { await new Promise<void>(resolve => setImmediate(resolve)); await vue.nextTick() }
const deferred = <T,>() => {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}
type SpyFn = ((...args: any[]) => any) & { calls: any[][] }
function spy(impl: (...args: any[]) => any = () => undefined): SpyFn {
  const fn = ((...args: any[]) => {
    fn.calls.push(args)
    return impl(...args)
  }) as SpyFn
  fn.calls = []
  return fn
}
const row = (id = 'template-a'): PromptTemplate => ({
  id, tenant_id: 1, scope: 'personal', title: id,
  body: 'body', variables: [], sort_order: 0, enabled: true, editable: true, current_version: 3,
  created_by_user_id: 'owner', created_at: '', updated_at: '',
})
const snapshot = (version: number, extra: Partial<PromptTemplateVersion> = {}): PromptTemplateVersion => ({
  id: `version-${version}`, template_id: 'template-a', version, title: `Title ${version}`, group_name: 'Group',
  body: `Body ${version} <script>alert(1)</script>`, variables: ['topic'], sort_order: 1, enabled: true,
  actor_user_id: 'owner', actor_name: 'Alice', created_at: '2026-12-01T08:30:00Z', operation: 'update', ...extra,
})
const page = (versions = [snapshot(3), snapshot(2)], extra: Record<string, unknown> = {}) => ({
  success: true,
  data: {
    template_id: 'template-a', current_version: 3, can_rollback: true, has_more: false,
    next_before_version: null, versions, ...extra,
  },
})
type HostNode = { type: string; text: string; props: Record<string, any>; children: HostNode[]; parent?: HostNode }
const node = (type: string, text = ''): HostNode => ({ type, text, props: {}, children: [] })
function setup(options: { list?: (...args: any[]) => any; rollback?: (...args: any[]) => any; visible?: boolean } = {}) {
  const list = spy(options.list ?? (async () => page()))
  const rollback = spy(options.rollback ?? (async () => ({ success: true, data: { ...row(), current_version: 4 } })))
  const messages = { error: spy(), warning: spy(), success: spy() }
  const dependencies: Record<string, unknown> = {
    vue,
    'vue-i18n': {
      useI18n: () => ({ t: (key: string, params?: any) => key + (params ? `:${params.version}` : ''), locale: vue.ref('en-US') }),
    },
    'tdesign-vue-next': { MessagePlugin: messages },
    '@/api/prompt-template': {
      listPromptTemplateVersions: list, rollbackPromptTemplateVersion: rollback,
    },
  }
  function evaluate(code: string) {
    const exports: any = {}
    const transpiled = ts.transpileModule(code, {
      compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
    }).outputText
    const req = (name: string) => { if (!(name in dependencies)) throw new Error(name); return dependencies[name] }
    new Function('exports', 'require', 'console', transpiled)(exports, req, console)
    return exports
  }
  const component = evaluate(script.content.replace('__expose();', '')
    .replace('return __returned__', '__expose(__returned__); return __returned__')).default
  component.render = evaluate(template.code).render
  const renderer = vue.createRenderer<HostNode, HostNode>({
    createElement: type => node(type), createText: text => node('#text', text), createComment: text => node('#comment', text),
    insert(child, parent, anchor) {
      if (child.parent) child.parent.children = child.parent.children.filter(value => value !== child)
      child.parent = parent
      const index = anchor ? parent.children.indexOf(anchor) : -1
      parent.children.splice(index < 0 ? parent.children.length : index, 0, child)
    },
    remove(child) { if (child.parent) child.parent.children = child.parent.children.filter(value => value !== child) },
    setElementText(el, text) { el.text = text; el.children = [] }, setText(el, text) { el.text = text },
    patchProp(el, key, _prev, next) { el.props[key] = next }, parentNode: el => el.parent ?? null,
    nextSibling: el => el.parent?.children[el.parent.children.indexOf(el) + 1] ?? null,
  })
  const props = vue.reactive({ visible: options.visible ?? true, tenantId: 1, template: row() as PromptTemplate | null })
  const rolledBack = spy()
  let vm: any
  const app = renderer.createApp({
    render: () => vue.h(component, {
      ...props, ref: (value: any) => { vm = value },
      'onUpdate:visible': (visible: boolean) => { props.visible = visible }, onRolledBack: rolledBack,
    }),
  })
  const passthrough = vue.defineComponent({ setup: (_, { slots }) => () => vue.h('section', slots.default?.()) })
  app.component('t-loading', passthrough)
  app.component('t-tag', passthrough)
  app.component('t-drawer', vue.defineComponent({
    props: ['visible'], emits: ['update:visible'],
    setup: (props, { slots, emit }) => () => props.visible ? vue.h('aside', [
      vue.h('button', { 'data-close': true, onClick: () => emit('update:visible', false) }, 'close'), slots.default?.(),
    ]) : null,
  }))
  app.component('t-button', vue.defineComponent({
    props: ['disabled', 'loading'], emits: ['click'],
    setup: (props, { slots, emit }) => () => vue.h('button', {
      disabled: props.disabled,
      onClick: () => { if (!props.disabled) emit('click') },
    }, slots.default?.()),
  }))
  app.component('t-popconfirm', vue.defineComponent({
    props: ['content', 'disabled', 'confirmBtn'], emits: ['confirm'],
    setup(props, { slots, emit }) {
      const asking = vue.ref(false)
      return () => vue.h('div', { 'data-confirm': true, onClick: () => { if (!props.disabled) asking.value = true } }, [
        slots.default?.(), asking.value ? vue.h('button', {
          'data-confirm-yes': true,
          disabled: props.disabled, onClick: () => { if (!props.disabled) { asking.value = false; emit('confirm') } },
        }, props.content) : null,
      ])
    },
  }))
  const root = node('root')
  app.mount(root)
  let mounted = true
  const unmount = () => { if (mounted) { mounted = false; app.unmount() } }
  cleanups.push(unmount)
  function nodes(type?: string): HostNode[] {
    const result: HostNode[] = []
    function walk(value: HostNode) { if (!type || value.type === type) result.push(value); value.children.forEach(walk) }
    walk(root)
    return result
  }
  const text = () => nodes().filter(value => value.type !== '#comment').map(value => value.text).join(' ')
  const click = async (target: HostNode) => { target.props.onClick?.(); await vue.nextTick() }
  return { props, list, rollback, messages, rolledBack, nodes, text, click, unmount, vm: () => vm }
}

describe('PromptTemplateHistoryDrawer', () => {
  it('renders descending snapshots, current/operation tags, actor fallback, metadata and escaped preview', async () => {
    const f = setup({
      list: async () => page([
        snapshot(1, { operation: 'baseline', actor_name: '', enabled: false }),
        snapshot(4, { operation: 'rollback', restored_from_version: 1 }),
        snapshot(2, { operation: 'create' }),
        snapshot(3),
      ], { current_version: 4 }),
    })
    await flush()
    assert.deepEqual(f.nodes('article').map(n => n.props['data-version']), [4, 3, 2, 1])
    for (const key of ['currentTag', 'opBaseline', 'opCreate', 'opUpdate', 'opRollback', 'actorUnknown', 'restoredFrom:1']) {
      assert.ok(f.text().includes(`promptTemplateSettings.history.${key}`), `missing ${key}`)
    }
    for (const value of ['Alice', 'Title 4', 'Group', 'topic', 'promptTemplateSettings.disabled', '<script>alert(1)</script>']) {
      assert.ok(f.text().includes(value), `missing ${value}`)
    }
    assert.equal(f.nodes('time')[0]!.props.datetime, '2026-12-01T08:30:00Z')
    assert.equal(f.nodes('script').length, 0)
    assert.equal(f.nodes().filter(n => n.props['data-confirm']).length, 3)
  })

  it('loads more with the server cursor, deduplicates and preserves descending order', async () => {
    const f = setup({
      list: async (_tenant, _id, params) => params.before_version
        ? page([snapshot(2), snapshot(1)]) : page([snapshot(3), snapshot(2)], { has_more: true, next_before_version: 2 }),
    })
    await flush()
    await f.click(f.nodes('button').find(n => n.props.class === 'history-load-more')!)
    await flush()
    assert.deepEqual(f.list.calls[1], [1, 'template-a', { limit: 20, before_version: 2 }])
    assert.deepEqual(f.nodes('article').map(n => n.props['data-version']), [3, 2, 1])
    assert.equal(f.nodes('button').some(n => n.props.class === 'history-load-more'), false)
  })

  it('requires confirmation, sends authoritative expected_version, blocks duplicate submits and emits success', async () => {
    const pending = deferred<{ success: boolean; data: PromptTemplate }>()
    const f = setup({
      list: async () => page([snapshot(3), snapshot(2), snapshot(1)], { current_version: 8 }),
      rollback: () => pending.promise,
    })
    await flush()
    await f.click(f.nodes().find(n => n.props['data-confirm'])!)
    assert.equal(f.rollback.calls.length, 0)
    await f.click(f.nodes('button').find(n => n.props['data-confirm-yes'])!)
    assert.deepEqual(f.rollback.calls[0], [1, 'template-a', 3, 8])
    assert.equal(f.nodes('button').filter(n => !n.props['data-close']).every(n => n.props.disabled), true)
    await f.vm().rollback(snapshot(1))
    assert.equal(f.rollback.calls.length, 1)
    pending.resolve({ success: true, data: { ...row(), current_version: 9 } })
    await flush()
    assert.equal(f.rolledBack.calls.length, 1)
    assert.deepEqual(f.messages.success.calls[0], ['promptTemplateSettings.history.rollbackSuccess:9'])
    assert.equal(f.list.calls.length, 2)
  })

  for (const conflict of [{ status: 409 }, { response: { status: 409 } }, { $httpStatus: 409 }] as const) {
    it(`reloads after conflict ${JSON.stringify(conflict)} without success event`, async () => {
      let calls = 0
      const f = setup({
        list: async () => page(undefined, { current_version: ++calls === 1 ? 3 : 7 }),
        rollback: async () => { throw conflict },
      })
      await flush()
      await f.vm().rollback(snapshot(2))
      assert.deepEqual(f.messages.warning.calls[0], ['promptTemplateSettings.history.rollbackConflict'])
      assert.equal(f.list.calls.length, 2)
      assert.equal(f.vm().currentVersion, 7)
      assert.equal(f.rolledBack.calls.length, 0)
      assert.equal(f.vm().rollingBack, false)
    })
  }

  it('clears on close and drops late history responses, then reloads on reopen', async () => {
    const pending = deferred<ReturnType<typeof page>>()
    const f = setup({ list: () => pending.promise })
    await f.click(f.nodes('button').find(n => n.props['data-close'])!)
    assert.equal(f.props.visible, false)
    assert.equal(f.vm().versions.length, 0)
    assert.equal(f.vm().canRollback, false)
    pending.resolve(page())
    await flush()
    assert.equal(f.vm().versions.length, 0)
    assert.equal(f.vm().loading, false)
    f.props.visible = true
    await flush()
    assert.equal(f.list.calls.length, 2)
    assert.equal(f.vm().versions.length, 2)
  })

  it('drops previous-template and previous-tenant responses and stale rollback completions', async () => {
    const pending = deferred<ReturnType<typeof page>>()
    const action = deferred<{ success: boolean; data: PromptTemplate }>()
    const f = setup({
      list: (_tenant, id) => id === 'template-a' ? pending.promise : Promise.resolve(page([snapshot(6)],
        { template_id: 'template-b', current_version: 6 })),
      rollback: () => action.promise,
    })
    f.props.template = row('template-b')
    await flush()
    pending.resolve(page())
    await flush()
    assert.deepEqual(f.vm().versions.map((s: PromptTemplateVersion) => s.version), [6])
    const rollback = f.vm().rollback(snapshot(1))
    f.props.tenantId = 2
    await flush()
    action.resolve({ success: true, data: row('template-b') })
    await rollback
    assert.equal(f.messages.success.calls.length, 0)
    assert.equal(f.rolledBack.calls.length, 0)
    assert.equal(f.list.calls.at(-1)?.[0], 2)
  })

  it('does not load when closed, hides rollback without permission and rejects current version', async () => {
    const f = setup({ visible: false, list: async () => page(undefined, { can_rollback: false }) })
    assert.equal(f.list.calls.length, 0)
    f.props.visible = true
    await flush()
    assert.equal(f.nodes().filter(n => n.props['data-confirm']).length, 0)
    await f.vm().rollback(snapshot(2))
    assert.equal(f.rollback.calls.length, 0)
    f.vm().canRollback = true
    await f.vm().rollback(snapshot(3))
    assert.equal(f.rollback.calls.length, 0)
  })

  it('reports load and rollback failures, preserves pagination on failure and cleans up on unmount', async () => {
    let calls = 0
    const f = setup({
      list: async () => {
        if (++calls > 1) throw Error('offline')
        return page(undefined, { has_more: true, next_before_version: 2 })
      },
      rollback: async () => { throw Error('offline') },
    })
    await flush()
    await f.vm().loadVersions(true)
    assert.deepEqual(f.messages.error.calls[0], ['promptTemplateSettings.history.loadFailed'])
    assert.equal(f.vm().nextBeforeVersion, 2)
    assert.equal(f.vm().versions.length, 2)
    await f.vm().rollback(snapshot(2))
    assert.deepEqual(f.messages.error.calls[1], ['promptTemplateSettings.history.rollbackFailed'])
    const instance = f.vm()
    f.unmount()
    assert.equal(instance.versions.length, 0)
  })
})

describe('version API frozen contract', () => {
  it('uses the version list query and expected_version rollback request body', async () => {
    const get = spy()
    const post = spy()
    const exports: any = {}
    const apiSource = readFileSync(new URL('../api/prompt-template.ts', import.meta.url), 'utf8')
    const transpiled = ts.transpileModule(apiSource, {
      compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
    }).outputText
    new Function('exports', 'require', transpiled)(exports, () => ({ get, post, put: spy(), del: spy() }))
    exports.listPromptTemplateVersions(12, 'template-a', { before_version: 8, limit: 20 })
    assert.deepEqual(get.calls[0], [
      '/api/v1/tenants/12/prompt-templates/template-a/versions',
      { params: { before_version: 8, limit: 20 } },
    ])
    exports.rollbackPromptTemplateVersion(12, 'template-a', 2, 9)
    assert.deepEqual(post.calls[0], [
      '/api/v1/tenants/12/prompt-templates/template-a/versions/2/rollback',
      { expected_version: 9 },
    ])
  })
})
