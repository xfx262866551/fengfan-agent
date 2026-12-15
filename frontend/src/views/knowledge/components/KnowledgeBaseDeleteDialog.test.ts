import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { test, afterEach } from 'node:test'
import ts from 'typescript'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'

const source = readFileSync(new URL('./KnowledgeBaseDeleteDialog.vue', import.meta.url), 'utf8')
const { descriptor } = parse(source)
const compiled = ts.transpileModule(compileScript(descriptor, { id: 'tag-popover-test', inlineTemplate: true }).content, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText
const translate = (key: string) => key
type Host = { type: string; props: Record<string, any>; children: Host[]; text: string; parent?: Host }
const node = (type: string): Host => ({ type, props: {}, children: [], text: '' })
const renderer = vue.createRenderer<Host, Host>({
  createElement: node,
  createText: text => ({ ...node('#text'), text }),
  createComment: text => ({ ...node('#comment'), text }),
  patchProp: (el, key, _old, value) => { el.props[key] = value },
  setText: (el, text) => { el.text = text },
  setElementText: (el, text) => { el.children = []; el.text = text },
  parentNode: el => el.parent || null,
  nextSibling: el => el.parent?.children[el.parent.children.indexOf(el) + 1] || null,
  insert(el, parent, anchor) {
    if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1)
    el.parent = parent
    const index = anchor ? parent.children.indexOf(anchor) : -1
    parent.children.splice(index < 0 ? parent.children.length : index, 0, el)
  },
  remove(el) {
    el.parent?.children.splice(el.parent.children.indexOf(el), 1)
    el.parent = undefined
  },
})
const textOf = (el: Host): string => el.type === '#comment' ? '' : el.text + el.children.map(textOf).join('')
const all = (el: Host, predicate: (node: Host) => boolean): Host[] => [
  ...(predicate(el) ? [el] : []), ...el.children.flatMap(child => all(child, predicate)),
]


function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
function preview(id = 'a') {
  return { knowledge_base_id: id, name: `Server ${id}`, type: 'document', knowledge_count: 12,
    document_count: 10, faq_container_count: 2, chunk_count: 120, faq_entry_count: 20,
    wiki_page_count: 3, wiki_folder_count: 4, data_source_count: 5, share_count: 6,
    storage_bytes: 1536, vector_index_cleanup: true, irreversible: true }
}
type Result = { success: boolean; data?: ReturnType<typeof preview>; message?: string }
const cleanups: Array<() => void> = []
afterEach(() => cleanups.splice(0).forEach(close => close()))
async function fixture(visible = true) {
  const state = vue.reactive({ visible, kb: { id: 'a', name: 'Client a' } })
  const requests: Array<ReturnType<typeof deferred<Result>> & { id: string }> = []
  const deletions: Array<ReturnType<typeof deferred<Result>> & { id: string }> = []
  const deleted: string[] = [], messages: string[] = [], errors: string[] = []
  const exports: { default?: vue.Component } = {}
  runInNewContext(compiled, { exports, Intl, require(name: string) {
    if (name === 'vue') return vue
    if (name === 'vue-i18n') return { useI18n: () => ({ t: translate, locale: vue.ref('en-US') }) }
    if (name === 'tdesign-vue-next') return { MessagePlugin: {
      success: (message: string) => messages.push(message), error: (message: string) => errors.push(message),
    } }
    if (name === '@/api/knowledge-base') return {
      getKnowledgeBaseDeletePreview: (id: string) => {
        const request = { ...deferred<Result>(), id }; requests.push(request); return request.promise
      },
      deleteKnowledgeBase: (id: string) => {
        const request = { ...deferred<Result>(), id }; deletions.push(request); return request.promise
      },
    }
    throw new Error(name)
  } })
  const root = node('root')
  const app = renderer.createApp({ setup: () => () => vue.h(exports.default!, {
    ...state, 'onUpdate:visible': (value: boolean) => { state.visible = value },
    onDeleted: (id: string) => deleted.push(id),
  }) })
  app.component('t-dialog', vue.defineComponent({ props: ['visible'], setup: (props, { slots }) => () =>
    vue.h('dialog', {}, props.visible ? slots.default?.() : []) }))
  for (const [name, type] of [['t-button', 'button'], ['t-loading', 'loading']]) {
    app.component(name!, vue.defineComponent({ setup: (_props, { slots }) => () => vue.h(type!, {}, slots.default?.()) }))
  }
  app.mount(root)
  let mounted = true
  const close = () => { if (mounted) { mounted = false; app.unmount() } }
  cleanups.push(close)
  const settle = async () => { for (let i = 0; i < 6; i++) { await Promise.resolve(); await vue.nextTick() } }
  const find = (testId: string) => {
    const el = all(root, el => el.props['data-testid'] === testId)[0]; assert.ok(el, testId); return el
  }
  // Dispatch disabled controls too: handlers themselves must fail closed.
  const fire = (testId: string) => find(testId).props.onClick() as Promise<void> | void
  const ready = async (data = preview()) => { requests.at(-1)!.resolve({ success: true, data }); await settle() }
  await settle()
  return { state, root, requests, deletions, deleted, messages, errors, settle, find, fire, ready, close }
}

test('hidden dialog does not request; loading blocks deletion; ready displays every impact count', async () => {
  const f = await fixture(false)
  assert.equal(f.requests.length, 0)
  f.state.visible = true; await f.settle()
  assert.equal(f.requests[0]!.id, 'a')
  assert.equal(f.find('confirm').props.disabled, true)
  await f.fire('confirm'); assert.equal(f.deletions.length, 0)
  await f.ready()
  assert.equal(f.find('confirm').props.disabled, false)
  assert.match(textOf(f.root), /Server a/)
  assert.match(textOf(f.root), /knowledgeList.deletePreview.irreversible/)
  assert.match(textOf(f.root), /knowledgeList.deletePreview.faqEntries/)
  assert.deepEqual(all(f.root, el => el.type === 'dd').map(textOf), ['10', '20', '120', '3', '4', '5', '6', '1.5 KiB'])
  f.find('vector-cleanup')
})

test('server and network preview failures block blind deletion and allow retry', async () => {
  const f = await fixture()
  f.requests[0]!.resolve({ success: false, message: 'Permission denied' }); await f.settle()
  assert.match(textOf(f.find('preview-error')), /Permission denied/)
  assert.equal(f.find('confirm').props.disabled, true)
  await f.fire('confirm'); assert.equal(f.deletions.length, 0)
  void f.fire('retry'); await f.settle(); f.requests[1]!.reject({ message: 'Network unavailable' }); await f.settle()
  assert.match(textOf(f.root), /Network unavailable/)
  await f.fire('confirm'); assert.equal(f.deletions.length, 0)
  void f.fire('retry'); await f.settle(); await f.ready()
  assert.equal(f.find('confirm').props.disabled, false)
})

test('incomplete, mismatched and invalid preview data all fail closed', async () => {
  const f = await fixture()
  for (const data of [undefined, preview('wrong'), { ...preview(), chunk_count: -1 }, { ...preview(), storage_bytes: NaN }]) {
    f.requests.at(-1)!.resolve({ success: true, data }); await f.settle()
    f.find('preview-error'); assert.equal(f.find('confirm').props.disabled, true)
    await f.fire('confirm'); assert.equal(f.deletions.length, 0)
    void f.fire('retry'); await f.settle()
  }
  await f.ready()
})

test('switching KB discards late successes and failures from previous generations', async () => {
  const f = await fixture()
  f.state.kb = { id: 'b', name: 'Client b' }; await f.settle(); await f.ready(preview('b'))
  f.requests[0]!.resolve({ success: true, data: preview('a') }); await f.settle()
  assert.match(textOf(f.root), /Server b/); assert.doesNotMatch(textOf(f.root), /Server a/)
  f.state.kb = { id: 'c', name: 'Client c' }; await f.settle()
  f.state.kb = { id: 'd', name: 'Client d' }; await f.settle()
  f.requests[2]!.reject(new Error('Stale failure')); await f.settle()
  f.find('preview-loading'); assert.doesNotMatch(textOf(f.root), /Stale failure/)
  await f.ready(preview('d'))
})

test('closing and reopening the same KB invalidates the previous request', async () => {
  const f = await fixture()
  await f.fire('cancel'); await f.settle(); assert.equal(f.state.visible, false)
  f.state.visible = true; await f.settle()
  f.requests[0]!.resolve({ success: true, data: preview() }); await f.settle()
  f.find('preview-loading'); assert.equal(f.find('confirm').props.disabled, true)
  await f.ready(); assert.equal(f.find('confirm').props.disabled, false)
})

test('accepted deletion disables duplicate submissions and closing, notifies, and emits once', async () => {
  const f = await fixture(); await f.ready()
  const pending = f.fire('confirm'); await f.settle()
  assert.equal(f.deletions.length, 1); assert.equal(f.deletions[0]!.id, 'a')
  assert.equal(f.find('confirm').props.disabled, true); assert.equal(f.find('cancel').props.disabled, true)
  await f.fire('confirm'); await f.fire('cancel'); await f.settle()
  assert.equal(f.deletions.length, 1); assert.equal(f.state.visible, true)
  f.deletions[0]!.resolve({ success: true }); await pending; await f.settle()
  assert.deepEqual(f.deleted, ['a']); assert.deepEqual(f.messages, ['knowledgeList.deletePreview.accepted'])
  assert.equal(f.state.visible, false)
})

test('business and network deletion failures retain the dialog and restore controls', async () => {
  const f = await fixture(); await f.ready()
  let pending = f.fire('confirm'); await f.settle()
  f.deletions[0]!.resolve({ success: false, message: 'Delete denied' }); await pending; await f.settle()
  assert.match(textOf(f.root), /Delete denied/); assert.equal(f.state.visible, true)
  pending = f.fire('confirm'); await f.settle()
  f.deletions[1]!.reject({ message: 'Offline' }); await pending; await f.settle()
  assert.match(textOf(f.root), /Offline/); assert.equal(f.find('confirm').props.disabled, false)
  assert.deepEqual(f.deleted, []); assert.deepEqual(f.errors, ['Delete denied', 'Offline'])
})

test('previous target deletion refreshes without closing the new target', async () => {
  const f = await fixture(); await f.ready()
  const pending = f.fire('confirm'); await f.settle()
  f.state.kb = { id: 'b', name: 'Client b' }; await f.settle(); await f.ready(preview('b'))
  f.deletions[0]!.resolve({ success: true }); await pending; await f.settle()
  assert.deepEqual(f.deleted, ['a']); assert.equal(f.state.visible, true)
  assert.match(textOf(f.root), /Server b/)
})

test('zero values remain visible and vector cleanup follows the response flag', async () => {
  const f = await fixture()
  await f.ready({ ...preview(), document_count: 0, faq_entry_count: 0, chunk_count: 0, wiki_page_count: 0,
    wiki_folder_count: 0, data_source_count: 0, share_count: 0, storage_bytes: 0, vector_index_cleanup: false })
  assert.deepEqual(all(f.root, el => el.type === 'dd').map(textOf), ['0', '0', '0', '0', '0', '0', '0', '0 B'])
  assert.equal(all(f.root, el => el.props['data-testid'] === 'vector-cleanup').length, 0)
})

test('unmount discards in-flight requests', async () => {
  const f = await fixture(); f.close()
  f.requests[0]!.reject(new Error('Late error')); await f.settle()
  assert.deepEqual(f.errors, []); assert.deepEqual(f.deleted, [])
})

test('both whole-base deletion entry points use the dedicated dialog', () => {
  const list = readFileSync(new URL('../KnowledgeBaseList.vue', import.meta.url), 'utf8')
  assert.match(list, /const handleDeleteById[\s\S]*?if \(kb\) requestDelete\(kb\)/)
  assert.match(list, /const handleDelete = \(kb: KB\) => \{[\s\S]*?requestDelete\(kb\)/)
  assert.match(list, /<KnowledgeBaseDeleteDialog v-model:visible="deleteDialogVisible" :kb="deleteTarget"[\s\S]*?@deleted="fetchList\(true\)"/)
  assert.doesNotMatch(list, /useConfirmDelete|deleteKnowledgeBase\(/)
})

test('six locale namespaces have identical nonempty keys, placeholders and no duplicate object keys', async () => {
  const locales = ['zh-CN', 'en-US', 'zh-TW', 'ja-JP', 'ko-KR', 'ru-RU']
  let reference: Record<string, string> | undefined
  for (const locale of locales) {
    const text = readFileSync(new URL(`../../../i18n/locales/${locale}.ts`, import.meta.url), 'utf8')
    const file = ts.createSourceFile(locale, text, ts.ScriptTarget.Latest, true)
    const inspect = (node: ts.Node) => {
      if (ts.isObjectLiteralExpression(node)) {
        const names = node.properties.flatMap(prop => prop.name && (ts.isIdentifier(prop.name) || ts.isStringLiteral(prop.name)) ? [prop.name.text] : [])
        assert.equal(new Set(names).size, names.length, `${locale}: duplicate object key`)
      }
      ts.forEachChild(node, inspect)
    }
    inspect(file)
    const output = ts.transpileModule(text, { compilerOptions: { module: ts.ModuleKind.CommonJS } }).outputText
    const exports: { default?: { knowledgeList: { deletePreview: Record<string, string> } } } = {}
    runInNewContext(output, { exports })
    const messages = exports.default!.knowledgeList.deletePreview
    reference ??= messages
    assert.equal(Object.keys(messages).length, 18)
    assert.deepEqual(Object.keys(messages).sort(), Object.keys(reference).sort())
    for (const key of Object.keys(reference)) {
      assert.ok(messages[key]!.trim(), `${locale}.${key}`)
      assert.deepEqual(messages[key]!.match(/\{[^}]+\}/g) || [], reference[key]!.match(/\{[^}]+\}/g) || [])
    }
  }
})
