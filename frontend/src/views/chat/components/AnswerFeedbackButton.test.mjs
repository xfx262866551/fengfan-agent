import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import ts from 'typescript'

/**
 * 任务156返工 P1-2：点踩原因面板必须能打开。
 *
 * 复核者 bsk 实测：点「这条回答没帮助」后 @layers 始终为 1，5 个原因一个都
 * 看不见。根因是按钮的 @click.stop 挡住了 t-popup 的 trigger="click" 监听，
 * 同时 openPanel() 又把 panelOpen 置真、与 popup 内部状态打架。
 *
 * 这些用例锁住修复后的行为：单一开关来源（togglePanel），以及已反馈态的
 * 三种拒绝路径。组件模板依赖 TDesign，所以这里测的是编译后的 setup 逻辑，
 * 与同目录 OpenPageCard.test.ts 的做法一致。
 */

const source = readFileSync(new URL('./AnswerFeedbackButton.vue', import.meta.url), 'utf8')
const { descriptor } = parse(source)
const script = compileScript(descriptor, { id: 'answer-feedback-test' }).content

function setup(props = {}) {
  const calls = []
  const toasts = []
  const exports = {}
  const auth = { effectiveTenantId: props.__tenantId === undefined ? 11 : props.__tenantId }
  const merged = { question: '报销流程是什么', messageId: 'm-1', sessionId: 's-1', ...props }

  runInNewContext(
    ts.transpileModule(script, {
      compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2020 },
    }).outputText,
    {
      exports,
      require: (name) =>
        ({
          vue,
          'vue-i18n': { useI18n: () => ({ t: (key) => key }) },
          'tdesign-vue-next': {
            MessagePlugin: {
              success: (m) => toasts.push(['success', m]),
              error: (m) => toasts.push(['error', m]),
              warning: (m) => toasts.push(['warning', m]),
            },
          },
          '@/components/ChatActionIcon.vue': { default: {} },
          '@/stores/auth': { useAuthStore: () => auth },
          '@/api/feedback': {
            FEEDBACK_REASONS: ['outdated', 'missing_citation', 'wrong_scope', 'irrelevant', 'other'],
            submitFeedback: (tenantId, payload) => {
              calls.push({ tenantId, payload })
              return auth.__reject ? Promise.reject(new Error('boom')) : Promise.resolve({ success: true })
            },
          },
        })[name],
    },
  )
  const state = exports.default.setup(merged, { expose() {} })
  return { state, calls, toasts, auth }
}

test('clicking the button opens the reason panel', () => {
  const { state } = setup()
  assert.equal(state.panelOpen.value, false, '默认关闭')
  state.togglePanel()
  assert.equal(state.panelOpen.value, true, '点一次必须打开（P1-2 的核心回归点）')
  state.togglePanel()
  assert.equal(state.panelOpen.value, false, '再点一次关闭')
})

test('all five reasons are offered', () => {
  const { state } = setup()
  assert.deepEqual(
    [...state.reasons],
    ['outdated', 'missing_citation', 'wrong_scope', 'irrelevant', 'other'],
  )
})

test('submitting a reason posts rating=down with that reason', async () => {
  const { state, calls } = setup()
  state.togglePanel()
  await state.submit('wrong_scope')

  assert.equal(calls.length, 1)
  assert.equal(calls[0].payload.rating, 'down')
  assert.equal(calls[0].payload.reason, 'wrong_scope')
  assert.equal(calls[0].payload.question, '报销流程是什么')
  assert.equal(calls[0].payload.message_id, 'm-1')
  assert.equal(calls[0].payload.session_id, 's-1')
  assert.equal(state.submitted.value, true, '提交成功应进入已反馈态')
  assert.equal(state.panelOpen.value, false, '提交成功应关闭面板')
})

test('a submitted message cannot be voted again', async () => {
  const { state, calls } = setup()
  await state.submit('outdated')
  state.togglePanel()
  assert.equal(state.panelOpen.value, false, '已反馈态点按钮不得再打开面板')
  await state.submit('irrelevant')
  assert.equal(calls.length, 1, '已反馈态不得重复提交')
})

test('a failed submit keeps the panel open for retry', async () => {
  const { state, calls, toasts, auth } = setup()
  auth.__reject = true
  state.togglePanel()
  await state.submit('outdated')

  assert.equal(calls.length, 1, '提交确实被调用')
  assert.equal(state.submitted.value, false, '失败不得标记为已反馈')
  assert.equal(state.panelOpen.value, true, '失败保持面板打开供重试')
  assert.equal(toasts.at(-1)[0], 'error', '必须提示失败而不是谎报成功')
})

test('missing question or tenant is refused without calling the API', async () => {
  const noQuestion = setup({ question: '   ' })
  noQuestion.state.togglePanel()
  await noQuestion.state.submit('outdated')
  assert.equal(noQuestion.calls.length, 0)
  assert.equal(noQuestion.toasts.at(-1)[0], 'warning')

  const noTenant = setup({ __tenantId: '' })
  noTenant.state.togglePanel()
  await noTenant.state.submit('outdated')
  assert.equal(noTenant.calls.length, 0)
  assert.equal(noTenant.toasts.at(-1)[0], 'warning')
})

test('opening the panel clears the previous highlight', () => {
  const { state } = setup()
  state.togglePanel()
  state.selectedReason.value = 'other'
  state.onPanelVisibleChange(true)
  assert.equal(state.selectedReason.value, '', '重新打开应清掉上次的高亮')
})
