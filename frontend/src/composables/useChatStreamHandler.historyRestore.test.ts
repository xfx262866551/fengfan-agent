import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'
import * as vue from 'vue'
import * as finalContent from '../utils/finalArtifactContent.ts'
import * as history from '../utils/rag-pipeline-history.ts'
import * as timestamps from '../utils/messageTimestamp.ts'
import * as steering from '../utils/steerStreamFork.ts'
import * as dataChange from '../utils/assistantDataChange.ts'
import * as thinkBlocks from '../utils/thinkBlocks.ts'
import * as hostApproval from '../views/chat/components/hostApproval.ts'
import * as canvasHistoryRestore from '../utils/canvasHistoryRestore.ts'
import type { useChatStreamHandler as StreamHandler } from './useChatStreamHandler.ts'

const source = readFileSync(new URL('./useChatStreamHandler.ts', import.meta.url), 'utf8')
const compiled = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText

function createHarness() {
  const canvasOpenCalls: Array<Record<string, unknown>> = []
  const afterMetaCalls: Array<{ isScrollType?: boolean } | undefined> = []

  const modules: Record<string, unknown> = {
    vue,
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    '@/utils/finalArtifactContent': finalContent,
    '@/utils/rag-pipeline-history': history,
    '@/utils/messageTimestamp': timestamps,
    '@/utils/steerStreamFork': steering,
    '@/utils/assistantDataChange': dataChange,
    '@/utils/thinkBlocks': thinkBlocks,
    '@/views/chat/components/hostApproval': hostApproval,
    '@/utils/canvasHistoryRestore': canvasHistoryRestore,
    '@/stores/chatCanvas': {
      useChatCanvasStore: () => ({
        openWith: (payload: Record<string, unknown>) => canvasOpenCalls.push(payload),
      }),
    },
  }

  const exports: { useChatStreamHandler?: typeof StreamHandler } = {}
  vm.runInNewContext(compiled, {
    exports,
    console,
    require: (id: string) => {
      assert.ok(id in modules, `unexpected import ${id}`)
      return modules[id]
    },
  })
  const useChatStreamHandler = exports.useChatStreamHandler!

  const messagesList = vue.reactive<Record<string, any>[]>([])
  const loading = vue.ref(false)
  const isReplying = vue.ref(false)
  const currentAssistantMessageId = vue.ref('')
  const fullContent = vue.ref('')

  const handler = useChatStreamHandler({
    messagesList,
    loading,
    isReplying,
    currentAssistantMessageId,
    fullContent,
    getSessionId: () => 'sess-hist-1',
    isAgentStreamSession: () => true,
    scrollToBottom() {},
    onAfterMsgList: (meta) => {
      afterMetaCalls.push(meta)
    },
    preserveIncompleteStreamReactive: true,
  })

  return { handler, messagesList, canvasOpenCalls, afterMetaCalls }
}

test('handleMsgList enriches agent_steps + artifacts before markRaw without preset agentEventStream', async () => {
  const { handler, messagesList, afterMetaCalls } = createHarness()

  await handler.handleMsgList([
    {
      id: 'msg-a1',
      session_id: 'sess-hist-1',
      request_id: 'req-1',
      role: 'assistant',
      content: '海报与公文已准备好',
      is_completed: true,
      artifacts: [
        {
          index: 0,
          file_name: 'spring_poster.png',
          file_type: '.png',
          url: 'resource://img-token-0',
        },
      ],
      agent_steps: [
        {
          iteration: 0,
          thought: '生成营销海报并起草公文审批单',
          tool_calls: [
            {
              id: 'call-img-1',
              name: 'generate_marketing_image',
              args: { prompt: '春天促销海报' },
              result: {
                success: true,
                output: '已生成海报',
                data: {
                  artifact_file_name: 'spring_poster.png',
                  model: 'seedream-4',
                  size: '1024x1024',
                },
              },
            },
            {
              id: 'call-img-fail',
              name: 'generate_marketing_image',
              args: { prompt: '失败重试' },
              result: {
                success: false,
                output: '',
                error: 'upstream timeout',
                data: {},
              },
            },
            {
              id: 'call-wf-1',
              name: 'submit_document_workflow',
              args: { title: '通知' },
              result: {
                success: true,
                output: 'ok',
                data: {
                  workflow_id: 'wf-hist-1',
                  title: '春季营销上线通知',
                  doc_type: 'notice',
                  status: 'draft',
                },
              },
            },
            {
              id: 'call-db-1',
              name: 'query_external_db',
              args: { question: '上月销量' },
              result: {
                success: true,
                output: 'ok',
                data: {
                  data_source_name: '销售数仓',
                  tables: ['sales_monthly'],
                  sql_digest: 'sha256:9999',
                  columns: ['region', 'amount'],
                  rows: [['华东', '5000']],
                  row_count: 1,
                },
              },
            },
          ],
        },
      ],
    },
  ])

  assert.equal(afterMetaCalls.length, 1)
  assert.equal(afterMetaCalls[0]?.isScrollType, false)

  assert.equal(messagesList.length, 1)
  const msg = messagesList[0]
  const events = msg.agentEventStream as Array<Record<string, any>>
  assert.ok(Array.isArray(events) && events.length >= 4)

  const okImgEvt = events.find((e) => e.tool_call_id === 'call-img-1')!
  assert.ok(okImgEvt, 'must reconstruct successful marketing image event from agent_steps')
  assert.equal(okImgEvt.display_type, 'marketing_image')
  assert.equal(okImgEvt.tool_data.display_type, 'marketing_image')
  assert.equal(okImgEvt.tool_data.image_url, 'resource://img-token-0')
  assert.equal(okImgEvt.tool_data.session_id, 'sess-hist-1')
  assert.equal(okImgEvt.tool_data.message_id, 'msg-a1')
  assert.equal(okImgEvt.tool_data.artifact_index, 0)

  const failImgEvt = events.find((e) => e.tool_call_id === 'call-img-fail')!
  assert.ok(failImgEvt)
  assert.equal(failImgEvt.success, false)
  assert.equal(failImgEvt.display_type, undefined, 'failed tool call must not carry marketing_image display_type')

  const wfEvt = events.find((e) => e.tool_call_id === 'call-wf-1')!
  assert.equal(wfEvt.display_type, 'document_workflow')

  const dbEvt = events.find((e) => e.tool_call_id === 'call-db-1')!
  assert.equal(dbEvt.display_type, 'external_db_query')

  const extracted = canvasHistoryRestore.extractCanvasPayloadsFromMessages([msg], 'sess-hist-1')
  assert.equal(extracted.length, 3)
  assert.equal(extracted[0].payload.kind, 'image')
  assert.equal(extracted[0].payload.data, 'resource://img-token-0')
  assert.deepEqual(extracted[0].payload.artifactRef, {
    sessionId: 'sess-hist-1',
    messageId: 'msg-a1',
    artifactIndex: 0,
  })
  assert.equal(extracted[1].payload.workflowId, 'wf-hist-1')
  assert.equal(extracted[2].payload.dataView?.dataSourceName, '销售数仓')
})

test('handleMsgList forwards isScrollType flag cleanly and enriches persisted agentEventStream', async () => {
  const { handler, messagesList, afterMetaCalls } = createHarness()

  await handler.handleMsgList(
    [
      {
        id: 'msg-persisted-1',
        session_id: 'sess-hist-1',
        role: 'assistant',
        content: 'done',
        is_completed: true,
        artifacts: [{ index: 1, file_name: 'a.jpg', file_type: '.jpg', url: 'resource://persisted-1' }],
        agentEventStream: [
          {
            type: 'tool_call',
            tool_call_id: 'c-p-1',
            tool_name: 'generate_marketing_image',
            pending: false,
            success: true,
            tool_data: { artifact_file_name: 'a.jpg' },
          },
        ],
      },
    ],
    true,
  )

  assert.equal(afterMetaCalls[0]?.isScrollType, true)
  const evt = messagesList[0].agentEventStream[0]
  assert.equal(evt.display_type, 'marketing_image')
  assert.equal(evt.tool_data.image_url, 'resource://persisted-1')
  assert.equal(evt.tool_data.artifact_index, 1)
  assert.equal(evt.tool_data.session_id, 'sess-hist-1')
  assert.equal(evt.tool_data.message_id, 'msg-persisted-1')
})

test('pushMarketingImageToCanvas opens canvas via image_url + artifactRef even without image_data_uri', () => {
  const { handler, canvasOpenCalls } = createHarness()

  handler.processStreamChunk({ response_type: 'agent_query', id: 'r-img', assistant_message_id: 'a-live-1' })
  handler.processStreamChunk({
    response_type: 'tool_call',
    id: 'r-img',
    data: { tool_call_id: 'tc-live-1', tool_name: 'generate_marketing_image', arguments: { prompt: 'banner' } },
  })
  handler.processStreamChunk({
    response_type: 'tool_result',
    id: 'r-img',
    data: {
      tool_call_id: 'tc-live-1',
      tool_name: 'generate_marketing_image',
      success: true,
      output: 'ok',
      display_type: 'marketing_image',
      data: {
        image_url: 'resource://streamed-token-9',
        artifact_index: 1,
        model: 'flux-pro',
        size: '1024x1024',
      },
    },
  })

  assert.equal(canvasOpenCalls.length, 1)
  assert.equal(canvasOpenCalls[0].kind, 'image')
  assert.equal(canvasOpenCalls[0].data, 'resource://streamed-token-9')
  assert.deepEqual(
    { ...(canvasOpenCalls[0].artifactRef as Record<string, unknown>) },
    {
      sessionId: 'sess-hist-1',
      messageId: 'a-live-1',
      artifactIndex: 1,
    },
  )

  // Failed tool_result must never open canvas
  handler.processStreamChunk({
    response_type: 'tool_call',
    id: 'r-img',
    data: { tool_call_id: 'tc-live-fail', tool_name: 'generate_marketing_image', arguments: {} },
  })
  handler.processStreamChunk({
    response_type: 'tool_result',
    id: 'r-img',
    data: {
      tool_call_id: 'tc-live-fail',
      tool_name: 'generate_marketing_image',
      success: false,
      error: 'failed',
      data: { image_url: 'resource://should-not-open' },
    },
  })
  assert.equal(canvasOpenCalls.length, 1, 'failed tool_result must not push canvas')
})
