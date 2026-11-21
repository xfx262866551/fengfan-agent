import assert from 'node:assert/strict'
import test from 'node:test'
import {
  isWorkflowCanvasPayload,
  isWorkflowDownloadBlocked,
  stripKbTags,
} from '../../utils/canvasGate'

/**
 * 任务126/A69：右侧画布的人审门禁与 <kb> 标签剥离（纯函数级断言）。
 *
 * 这两条判定的运行时效果在 CanvasPanel.vue 里落地：
 *  - download 按钮 :disabled="isDownloadBlockedByGate"，download() 首行拦截；
 *  - 推入 store 的文本在 openWith 里经 stripKbTags 清洗。
 * 把它们抽成 store 的纯函数后，这里的断言就是画布行为的直接证据。
 */

test('stripKbTags removes reference placeholders but keeps body text', () => {
  const body = '年假 15 天<kb doc="annual-leave.txt" chunk_id="c1" kb_id="kb1" />，可顺延至次年 3 月底。'
  const cleaned = stripKbTags(body)
  assert.ok(!cleaned.includes('<kb'), `canvas text must not carry <kb> tags: ${cleaned}`)
  assert.ok(cleaned.includes('年假 15 天'), 'body text must survive the strip')
  assert.ok(cleaned.includes('次年 3 月底'), 'tail text must survive the strip')

  // 自闭合与成对写法都剥掉；多个标签连续出现也要清干净
  const many = 'A<kb doc="x" />B<kb doc="y"></kb>C'
  const cleanedMany = stripKbTags(many)
  assert.ok(!cleanedMany.includes('<kb'), `unexpected tag remains: ${cleanedMany}`)
  assert.equal(cleanedMany.replace(/\s+/g, ''), 'ABC')

  // 相似但不该动的字符串：<kbd> 不是引用标签（\b 边界保护）
  assert.equal(stripKbTags('按 <kbd>Ctrl</kbd> 保存'), '按 <kbd>Ctrl</kbd> 保存')
  // 普通文本原样返回
  assert.equal(stripKbTags('没有引用的一段话'), '没有引用的一段话')
})

test('workflow payloads awaiting approval are blocked from download', () => {
  for (const status of ['draft', 'in_review', 'rejected', undefined]) {
    const payload = {
      kind: 'text' as const,
      workflowId: 'wf-1',
      workflowStatus: status,
    }
    assert.equal(isWorkflowCanvasPayload(payload), true, `status=${status} must be workflow content`)
    assert.equal(
      isWorkflowDownloadBlocked(payload),
      true,
      `status=${status} must block download (backend 409 parity)`,
    )
  }
  // 只带 docType 也算公文产物
  assert.equal(
    isWorkflowDownloadBlocked({ kind: 'text', docType: 'gongwen' }),
    true,
    'docType alone marks a workflow document',
  )
})

test('approved or published workflows are downloadable', () => {
  for (const status of ['approved', 'published']) {
    const payload = { kind: 'text' as const, workflowId: 'wf-2', workflowStatus: status }
    assert.equal(isWorkflowCanvasPayload(payload), true)
    assert.equal(isWorkflowDownloadBlocked(payload), false, `status=${status} must allow download`)
  }
})

test('plain canvas content is never gated', () => {
  assert.equal(isWorkflowCanvasPayload({ kind: 'text' }), false)
  assert.equal(isWorkflowDownloadBlocked({ kind: 'text' }), false)
  assert.equal(isWorkflowDownloadBlocked(null), false)
  // 图片产物即便带 workflow 字段也不受公文门禁约束（它是图片不是文稿）
  assert.equal(
    isWorkflowDownloadBlocked({ kind: 'image', workflowId: 'wf-3', workflowStatus: 'draft' } as any),
    false,
  )
})
