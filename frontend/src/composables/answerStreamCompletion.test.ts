import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

import { createRenderer, nextTick, reactive } from 'vue'

import { useTypewriter } from './useTypewriter.ts'

/**
 * 任务175/P2 收尾排查：流结束后多行正文必须完整渲染。
 *
 * 历史症状：回答是多行 Markdown 时，流结束的瞬间底部操作按钮先出现、正文
 * 还停在打字机的中途；用户以为「少了几行」。`AgentStreamDisplay` /
 * `botmsg` 都用 `answerFullyRendered`（typedAnswer 长度追平源文）来门控工具
 * 栏，这里把该门控依赖的 typewriter 行为锁死：一旦 `done` 翻真，多行内容
 * 必须立刻整体到位（包含换行），而不是继续逐帧推进。
 */
test('multi-line answers snap to the full text once the stream is done', async () => {
  const originalRequest = globalThis.requestAnimationFrame
  const originalCancel = globalThis.cancelAnimationFrame
  const frames = new Map<number, FrameRequestCallback>()
  let id = 0
  globalThis.requestAnimationFrame = (callback) => {
    frames.set(++id, callback)
    return id
  }
  globalThis.cancelAnimationFrame = (frame) => {
    frames.delete(frame)
  }

  const answer = reactive({ content: '', done: false })
  let displayed!: ReturnType<typeof useTypewriter>['displayed']
  const renderer = createRenderer<any, any>({
    patchProp() {},
    insert() {},
    remove() {},
    setText() {},
    setElementText() {},
    createElement: () => ({}),
    createText: () => ({}),
    createComment: () => ({}),
    parentNode: () => null,
    nextSibling: () => null,
  })
  const app = renderer.createApp({
    setup() {
      displayed = useTypewriter(() => answer.content, () => answer.done).displayed
      return () => null
    },
  })

  const multiLine = [
    '第一行：本周完成情况',
    '',
    '1. 知识库权限改造已上线',
    '2. 个人技能面板完成交互收口',
    '',
    '下一步：补齐真机双分辨率复验。',
  ].join('\n')

  try {
    app.mount({})
    // 流式进行中：内容到达但未结束 → 允许打字机慢慢推进。
    answer.content = multiLine
    await nextTick()
    assert.notEqual(displayed.value, multiLine, 'live content must still animate')

    // 流结束：打字机以最快速度收尾，结束后必须完整含换行。
    answer.done = true
    await nextTick()
    let time = 0
    for (let guard = 0; frames.size > 0 && guard < 2000; guard += 1) {
      time += 16
      const pending = [...frames.values()]
      frames.clear()
      pending.forEach((callback) => callback(time))
      await nextTick()
    }
    assert.equal(frames.size, 0, 'animations must eventually finish')
    assert.equal(displayed.value, multiLine, 'completed answer must render in full')
    assert.equal(
      displayed.value.split('\n').length,
      multiLine.split('\n').length,
      'multi-line structure must survive completion',
    )
  } finally {
    app.unmount()
    globalThis.requestAnimationFrame = originalRequest
    globalThis.cancelAnimationFrame = originalCancel
  }
})

test('answer toolbars are gated on the fully-rendered answer in both chat renderers', () => {
  // 结构性守卫：真正的门控在两处模板里，改坏了本用例会红。
  const agentStream = readFileSync(
    new URL('../views/chat/components/AgentStreamDisplay.vue', import.meta.url),
    'utf8',
  )
  const botMessage = readFileSync(
    new URL('../views/chat/components/botmsg.vue', import.meta.url),
    'utf8',
  )
  for (const [name, source] of [
    ['AgentStreamDisplay', agentStream],
    ['botmsg', botMessage],
  ]) {
    assert.match(
      source,
      /v-if="answerFullyRendered && [^"]*"/,
      `${name}: toolbar must wait for the full answer`,
    )
  }
  assert.match(agentStream, /typedAnswer\.value\.length >= activeAnswerMarkdown\.value\.length/)
})
