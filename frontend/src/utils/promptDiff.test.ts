import assert from 'node:assert/strict'
import { test } from 'node:test'
import { computePromptLineDiff } from './promptDiff.ts'

test('computePromptLineDiff highlights added, deleted, and unchanged lines', () => {
  const base = '你是企业助手。\n请简洁作答。\n严禁编造。'
  const next = '你是企业级智能知识助手。\n请简洁作答。\n附上制度出处。\n严禁编造。'
  const diff = computePromptLineDiff(base, next)

  assert.deepEqual(diff, [
    { type: 'del', text: '你是企业助手。' },
    { type: 'add', text: '你是企业级智能知识助手。' },
    { type: 'same', text: '请简洁作答。' },
    { type: 'add', text: '附上制度出处。' },
    { type: 'same', text: '严禁编造。' },
  ])
})

test('computePromptLineDiff handles identical prompts cleanly', () => {
  const diff = computePromptLineDiff('line1\nline2', 'line1\nline2')
  assert.equal(diff.every((d) => d.type === 'same'), true)
  assert.equal(diff.length, 2)
})
