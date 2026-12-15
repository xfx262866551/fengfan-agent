import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
import { createPinia, setActivePinia } from 'pinia'
import { useChatCanvasStore, isWorkflowDownloadBlocked } from '../stores/chatCanvas'
import {
  buildExternalDBPayload,
  buildMarketingImageCanvasPayload,
  collectPinnedArtifactToolCalls,
  enrichAgentEventsForHistory,
  extractCanvasPayloadsFromMessages,
  resolveArtifactCanvasPayload,
  restoreCanvasFromSessionMessages,
} from './canvasHistoryRestore'

function ensureLocalStorageMock() {
  if (typeof globalThis.localStorage !== 'undefined') return
  const store = new Map<string, string>()
  ;(globalThis as any).localStorage = {
    getItem: (k: string) => (store.has(k) ? store.get(k)! : null),
    setItem: (k: string, v: string) => {
      store.set(k, String(v))
    },
    removeItem: (k: string) => {
      store.delete(k)
    },
    clear: () => {
      store.clear()
    },
  }
}

test('useChatCanvasStore.resetForSession isolates canvas state across session switches', () => {
  ensureLocalStorageMock()
  setActivePinia(createPinia())
  const canvas = useChatCanvasStore()

  canvas.resetForSession('sess-A')
  canvas.openWith({
    kind: 'image',
    title: 'agnes · 2K · 16:9',
    data: 'resource://img-handle-1',
  })
  canvas.openWith({
    kind: 'text',
    title: '关于国庆放假的通知',
    data: '正文内容',
    workflowId: 'wf-1',
    workflowStatus: 'in_review',
    docType: 'gongwen',
  })
  assert.equal(canvas.versions.length, 2)
  assert.equal(canvas.content?.title, '关于国庆放假的通知')

  // 切换到新会话 sess-B 时立即清空上一会话残留的 content 与 versions
  canvas.resetForSession('sess-B')
  assert.equal(canvas.activeSessionId, 'sess-B')
  assert.equal(canvas.content, null)
  assert.equal(canvas.versions.length, 0)
  assert.equal(canvas.currentVersionId, null)
})

test('restoreCanvasFromSessionMessages reconstructs marketing image, document workflow (with async content hydration), and external DB pivot table in order', async () => {
  ensureLocalStorageMock()
  setActivePinia(createPinia())
  const canvas = useChatCanvasStore()

  const historyMessages = [
    {
      id: 'msg-user-1',
      role: 'user',
      content: '帮我出张海报、写份公文并查一下考勤',
    },
    {
      id: 'msg-assistant-1',
      role: 'assistant',
      created_at: '2026-11-22T01:00:00Z',
      artifacts: [
        {
          index: 0,
          url: 'resource://persisted-poster-handle',
          file_name: 'marketing_image_20261122.png',
          file_type: '.png',
          source_path: 'tool://generate_marketing_image/marketing_image_20261122.png',
        },
        {
          index: 1,
          url: 'resource://persisted-gongwen-md',
          file_name: '关于国庆放假的通知.md',
          file_type: '.md',
          source_path: 'tool://submit_document_workflow/wf-1001.md',
        },
      ],
      // 模拟持久化落库后的 agent_steps（image_data_uri 与 content 已被 persist.go 剥离）
      agent_steps: [
        {
          iteration: 1,
          tool_calls: [
            {
              id: 'tc-1',
              name: 'generate_marketing_image',
              result: {
                success: true,
                data: {
                  display_type: 'marketing_image',
                  model: 'agnes-image-2.5-flash',
                  size: '2K',
                  ratio: '16:9',
                  artifact_file_name: 'marketing_image_20261122.png',
                },
              },
            },
            {
              id: 'tc-2',
              name: 'submit_document_workflow',
              result: {
                success: true,
                data: {
                  display_type: 'document_workflow',
                  workflow_id: 'wf-1001',
                  title: '关于国庆放假的通知',
                  doc_type: 'gongwen',
                  status: 'in_review',
                  summary: '各部门：现将放假安排通知如下...',
                },
              },
            },
            {
              id: 'tc-3',
              name: 'query_external_db',
              result: {
                success: true,
                data: {
                  question: '研发部本月考勤',
                  data_source_name: 'OA 只读演练库',
                  tables: ['oa_attendance_records'],
                  sql_digest: 'sha256:abcdef',
                  columns: ['dept_name', 'emp_name', 'late_count'],
                  rows: [
                    ['研发部', '张三', '0'],
                    ['研发部', '李四', '1'],
                  ],
                  row_count: 2,
                  truncated: false,
                },
              },
            },
          ],
        },
      ],
    },
  ]

  let fetchedWorkflowId = ''
  await restoreCanvasFromSessionMessages({
    sessionId: 'sess-history-1',
    messages: historyMessages,
    tenantId: 42,
    canvasStore: canvas,
    fetchWorkflow: async (_tenantId, wfId) => {
      fetchedWorkflowId = wfId
      return {
        success: true,
        data: {
          workflow: {
            id: wfId,
            tenant_id: 42,
            owner_user_id: 'u1',
            title: '关于国庆放假的通知',
            doc_type: 'gongwen',
            requirements: '',
            model_id: '',
            status: 'approved',
            current_version: 2,
            created_at: '2026-11-22T01:00:00Z',
            updated_at: '2026-11-22T01:05:00Z',
          },
          versions: [
            {
              id: 'ver-2',
              workflow_id: wfId,
              tenant_id: 42,
              version: 2,
              content: '# 关于国庆放假的通知\n\n全体员工：10月1日至10月7日放假调休，共7天。<kb doc="rule" />',
              note: '',
              status: 'approved',
              author_user_id: 'u1',
              reviewer_user_id: 'admin',
              review_comment: '同意',
              reviewed_at: '2026-11-22T01:05:00Z',
              created_at: '2026-11-22T01:05:00Z',
            },
          ],
        },
      }
    },
  })

  assert.equal(fetchedWorkflowId, 'wf-1001', 'must hydrate stripped workflow content by workflow_id')
  assert.equal(canvas.versions.length, 3, 'must restore all 3 canvas versions in chronological order')

  // 版本 1：营销出图（从 artifacts 自动关联出 resource://persisted-poster-handle）
  const v1 = canvas.versions[0]
  assert.equal(v1.kind, 'image')
  assert.equal(v1.data, 'resource://persisted-poster-handle')
  assert.ok(v1.title.includes('agnes-image-2.5-flash'))

  // 版本 2：文档工作流（已通过 fetchWorkflow 补齐完整正文与最新 approved 状态，且剥离了 <kb> 标签）
  const v2 = canvas.versions[1]
  assert.equal(v2.kind, 'text')
  assert.equal(v2.workflowId, 'wf-1001')
  assert.equal(v2.workflowStatus, 'approved')
  assert.ok(v2.data.includes('全体员工：10月1日至10月7日放假调休'))
  assert.ok(!v2.data.includes('<kb'), 'hydrated workflow content must strip <kb> tags')
  assert.equal(isWorkflowDownloadBlocked(v2), false, 'approved workflow must be downloadable')

  // 版本 3（最新激活版本）：数据中台问数透视表
  const v3 = canvas.versions[2]
  assert.equal(v3.kind, 'text')
  assert.deepEqual(v3.dataView?.columns, ['dept_name', 'emp_name', 'late_count'])
  assert.equal(v3.dataView?.rows?.length, 2)
  assert.equal(canvas.content?.dataView?.dataSourceName, 'OA 只读演练库')

  // 切换到版本 1 和版本 2 验证版本切换
  canvas.switchVersion(v1.id)
  assert.equal(canvas.content?.kind, 'image')
  assert.equal(canvas.content?.data, 'resource://persisted-poster-handle')

  canvas.switchVersion(v2.id)
  assert.equal(canvas.content?.workflowId, 'wf-1001')
  assert.equal(canvas.content?.workflowStatus, 'approved')
})

test('DocumentWorkflowResult card is registered in ToolResultRenderer and AgentStreamDisplay', () => {
  const cardSource = readFileSync(
    new URL('../views/chat/components/tool-results/DocumentWorkflowResult.vue', import.meta.url),
    'utf8',
  )
  assert.ok(cardSource.includes('getDocumentWorkflow'), 'card must fetch latest workflow detail on demand')
  assert.ok(cardSource.includes('/platform/document-workflows'), 'card must navigate to approval page')
  assert.ok(cardSource.includes('canvas.openWith'), 'card must push workflow content to right canvas')

  const rendererSource = readFileSync(
    new URL('../views/chat/components/ToolResultRenderer.vue', import.meta.url),
    'utf8',
  )
  assert.ok(rendererSource.includes("displayType === 'document_workflow'"))
  assert.ok(rendererSource.includes('DocumentWorkflowResult'))

  const streamDisplaySource = readFileSync(
    new URL('../views/chat/components/AgentStreamDisplay.vue', import.meta.url),
    'utf8',
  )
  assert.ok(streamDisplaySource.includes("event?.tool_name === 'submit_document_workflow'"))

  const extracted = extractCanvasPayloadsFromMessages([
    {
      id: 'm1',
      role: 'assistant',
      agentEventStream: [
        {
          type: 'tool_call',
          tool_name: 'submit_document_workflow',
          success: true,
          tool_data: {
            workflow_id: 'wf-draft-1',
            title: '研发周报',
            doc_type: 'weekly',
            status: 'draft',
            summary: '本周完成模块 A 改造',
          },
        },
      ],
    },
  ])
  assert.equal(extracted.length, 1)
  assert.equal(extracted[0].needsWorkflowHydration, true)
  assert.equal(isWorkflowDownloadBlocked(extracted[0].payload as any), true, 'draft workflow must remain gated by task 126 review gate')
})

test('external DB count 3 survives result, canvas payload, and table display contract', () => {
  const payload = buildExternalDBPayload({
    display_type: 'external_db_query', data_source_name: 'OA test', tables: ['claims'],
    sql_digest: 'sha256:count3', columns: ['claim_count'], rows: [['3']], row_count: 1,
  })
  assert.ok(payload)
  assert.deepEqual(payload.dataView?.columns, ['claim_count'])
  assert.deepEqual(payload.dataView?.rows, [['3']])
  assert.equal(payload.dataView?.rowCount, 1)
  assert.match(payload.data, /\| 3 \|/)
})

test('failed artifact tool calls (success: false) never restore into canvas or pin as cards', () => {
  const failedMsg = {
    id: 'msg-fail-1',
    session_id: 'sess-fail-1',
    role: 'assistant',
    artifacts: [
      { index: 0, file_name: 'bad.png', file_type: '.png', url: 'resource://should-not-pin' },
    ],
    agentEventStream: [
      {
        type: 'tool_call',
        tool_name: 'generate_marketing_image',
        pending: false,
        success: false,
        display_type: 'marketing_image',
        tool_data: { image_url: 'resource://should-not-pin', artifact_index: 0 },
      },
      {
        type: 'tool_call',
        tool_name: 'submit_document_workflow',
        pending: false,
        success: false,
        display_type: 'document_workflow',
        tool_data: { workflow_id: 'wf-fail-1', title: '失败公文' },
      },
      {
        type: 'tool_call',
        tool_name: 'query_external_db',
        pending: false,
        success: false,
        display_type: 'external_db_query',
        tool_data: { data_source_name: 'ERP', columns: ['id'], rows: [['1']] },
      },
    ],
  }

  assert.deepEqual(extractCanvasPayloadsFromMessages([failedMsg], 'sess-fail-1'), [])
  assert.deepEqual(collectPinnedArtifactToolCalls(failedMsg.agentEventStream, true), [])

  const enriched = enrichAgentEventsForHistory(failedMsg.agentEventStream, {
    sessionId: 'sess-fail-1',
    messageId: 'msg-fail-1',
    artifacts: failedMsg.artifacts,
  })
  for (const evt of enriched) {
    assert.equal(evt.display_type, undefined, 'failed artifact event must not carry artifact display_type')
  }
})

test('enrichAgentEventsForHistory enriches marketing_image without mutating source objects', () => {
  const rawToolData = { artifact_file_name: 'hero.png', model: 'seedream', size: '1024x1024' }
  const rawEvt: Record<string, unknown> = {
    type: 'tool_call',
    tool_name: 'generate_marketing_image',
    pending: false,
    success: true,
    tool_data: rawToolData,
  }
  const enriched = enrichAgentEventsForHistory([rawEvt], {
    sessionId: 'sess-e1',
    messageId: 'msg-e1',
    artifacts: [
      { index: 0, file_name: 'readme.txt', file_type: '.txt', url: 'resource://txt0' },
      { index: 2, file_name: 'hero.png', file_type: '.png', url: 'resource://img2' },
    ],
  })

  assert.equal(enriched.length, 1)
  assert.equal(enriched[0].display_type, 'marketing_image')
  assert.deepEqual(enriched[0].tool_data, {
    artifact_file_name: 'hero.png',
    model: 'seedream',
    size: '1024x1024',
    image_url: 'resource://img2',
    artifact_index: 2,
    session_id: 'sess-e1',
    message_id: 'msg-e1',
    display_type: 'marketing_image',
  })
  assert.equal((rawToolData as Record<string, unknown>).display_type, undefined, 'must not mutate source tool_data')
})

test('collectPinnedArtifactToolCalls and resolveArtifactCanvasPayload support all 3 enterprise artifacts', async () => {
  const stream = [
    { type: 'tool_call', tool_name: 'search', pending: false, success: true, tool_data: {} },
    {
      type: 'tool_call',
      tool_name: 'generate_marketing_image',
      pending: true,
      success: true,
      tool_data: { image_url: 'resource://pending-img' },
    },
    {
      type: 'tool_call',
      tool_name: 'generate_marketing_image',
      pending: false,
      success: true,
      tool_data: { image_url: 'resource://img-ok', artifact_index: 1, model: 'flux' },
    },
    {
      type: 'tool_call',
      tool_name: 'submit_document_workflow',
      pending: false,
      success: true,
      tool_data: { workflow_id: 'wf-99', title: '通知', doc_type: 'notice', status: 'draft', summary: '摘要' },
    },
    {
      type: 'tool_call',
      tool_name: 'query_external_db',
      pending: false,
      success: true,
      tool_data: {
        data_source_name: 'MES生产库',
        tables: ['orders'],
        sql_digest: 'sha256:abcd',
        question: '各产线产量',
        columns: ['line', 'qty'],
        rows: [['L1', '120']],
        row_count: 1,
        truncated: false,
      },
    },
  ]

  assert.deepEqual(collectPinnedArtifactToolCalls(stream, false), [])
  const pinned = collectPinnedArtifactToolCalls(stream, true)
  assert.equal(pinned.length, 3)
  assert.deepEqual(
    pinned.map((e) => e.tool_name),
    ['generate_marketing_image', 'submit_document_workflow', 'query_external_db'],
  )

  const imgPayload = await resolveArtifactCanvasPayload(pinned[0], {
    sessionId: 'sess-pin',
    messageId: 'msg-pin',
  })
  assert.equal(imgPayload?.kind, 'image')
  assert.equal(imgPayload?.data, 'resource://img-ok')
  assert.deepEqual(imgPayload?.artifactRef, {
    sessionId: 'sess-pin',
    messageId: 'msg-pin',
    artifactIndex: 1,
  })

  const wfPayload = await resolveArtifactCanvasPayload(pinned[1], {
    tenantId: 1,
    fetchWorkflow: async (_tid, wfId) => ({
      success: true,
      data: {
        workflow: { id: wfId, title: '最新通知', status: 'in_review' } as any,
        versions: [{ content: '# 最新通知\n正文内容' } as any],
      } as any,
    }),
  })
  assert.equal(wfPayload?.kind, 'text')
  assert.equal(wfPayload?.title, '最新通知')
  assert.equal(wfPayload?.data, '# 最新通知\n正文内容')
  assert.equal(wfPayload?.workflowId, 'wf-99')
  assert.equal(wfPayload?.workflowStatus, 'in_review')

  const dbPayload = await resolveArtifactCanvasPayload(pinned[2])
  assert.deepEqual(dbPayload, buildExternalDBPayload(pinned[2].tool_data))
  assert.equal(dbPayload?.kind, 'text')
  assert.equal(dbPayload?.dataView?.dataSourceName, 'MES生产库')
  assert.deepEqual(dbPayload?.dataView?.columns, ['line', 'qty'])
  assert.deepEqual(dbPayload?.dataView?.rows, [['L1', '120']])
})

test('restoreSessionVersions auto-expands non-empty artifacts, collapses empty sessions, and preserves localStorage', () => {
  ensureLocalStorageMock()
  globalThis.localStorage.setItem('chat_canvas_visible', 'false')
  setActivePinia(createPinia())
  const canvas = useChatCanvasStore()
  assert.equal(canvas.visible, false)

  const img = buildMarketingImageCanvasPayload({
    image_url: 'resource://hist-img',
    session_id: 'sess-with-art',
    message_id: 'msg-1',
    artifact_index: 0,
    model: 'sdxl',
  })!

  canvas.restoreSessionVersions('sess-with-art', [img])
  assert.equal(canvas.visible, true, 'non-empty restored artifacts should auto-open canvas')
  assert.equal(canvas.content?.kind, 'image')
  assert.equal(globalThis.localStorage.getItem('chat_canvas_visible'), 'false', 'must not mutate user localStorage preference')

  canvas.restoreSessionVersions('sess-no-art', [])
  assert.equal(canvas.visible, false, 'empty session must auto-collapse canvas')
  assert.equal(canvas.content, null)
  assert.equal(globalThis.localStorage.getItem('chat_canvas_visible'), 'false')

  // Even when localStorage remembers chat_canvas_visible === 'true', switching sessions must start collapsed
  globalThis.localStorage.setItem('chat_canvas_visible', 'true')
  canvas.open()
  assert.equal(canvas.visible, true)
  canvas.resetForSession('sess-switch-empty')
  assert.equal(canvas.visible, false, 'resetForSession must collapse empty/transient canvas without waiting')
  assert.equal(globalThis.localStorage.getItem('chat_canvas_visible'), 'true', 'resetForSession must not mutate localStorage')
})

test('submit_document_workflow with inline content still marks needsWorkflowHydration=true to refresh live approval status', async () => {
  ensureLocalStorageMock()
  setActivePinia(createPinia())
  const canvas = useChatCanvasStore()

  const messages = [
    {
      id: 'msg-inline-wf',
      role: 'assistant',
      agentEventStream: [
        {
          type: 'tool_call',
          tool_name: 'submit_document_workflow',
          success: true,
          tool_data: {
            workflow_id: 'wf-inline-1',
            title: '安全管理制度',
            doc_type: 'gongwen',
            status: 'in_review',
            content: '初始送审正文',
          },
        },
      ],
    },
  ]

  const extracted = extractCanvasPayloadsFromMessages(messages, 'sess-inline-wf')
  assert.equal(extracted.length, 1)
  assert.equal(extracted[0].needsWorkflowHydration, true, 'any workflowId payload must hydrate fresh status')

  let fetchedId = ''
  await restoreCanvasFromSessionMessages({
    sessionId: 'sess-inline-wf',
    messages,
    tenantId: 9,
    canvasStore: canvas,
    fetchWorkflow: async (_tid, wfId) => {
      fetchedId = wfId
      return {
        success: true,
        data: {
          workflow: { id: wfId, title: '安全管理制度', status: 'approved' } as any,
          versions: [{ content: '已批准定稿正文' } as any],
        } as any,
      }
    },
  })

  assert.equal(fetchedId, 'wf-inline-1')
  assert.equal(canvas.content?.workflowStatus, 'approved')
  assert.equal(canvas.content?.data, '已批准定稿正文')
})


function inlineWorkflowEvent(status: string) {
  return {
    type: 'tool_call', tool_name: 'submit_document_workflow', success: true,
    tool_data: { workflow_id: 'wf-refresh', status, title: 'Cached title', content: 'Cached body' },
  }
}

function workflowResponse(status: string) {
  return {
    success: true,
    data: {
      workflow: { id: 'wf-refresh', status, title: 'Latest title' } as any,
      versions: [{ content: 'Latest body' } as any],
    },
  }
}

for (const [cached, latest] of [
  ['in_review', 'approved'], ['in_review', 'published'],
  ['approved', 'draft'], ['approved', 'rejected'],
]) {
  test(`inline workflow reopens with fresh status: ${cached} -> ${latest}`, async () => {
    const event = inlineWorkflowEvent(cached)
    let status = cached
    let requests = 0
    const options = {
      tenantId: 42,
      fetchWorkflow: async (tenantId: number | string, id: string) => {
        assert.equal(tenantId, 42)
        assert.equal(id, 'wf-refresh')
        requests++
        return workflowResponse(status)
      },
    }
    assert.equal((await resolveArtifactCanvasPayload(event, options))?.workflowStatus, cached)
    status = latest
    const payload = await resolveArtifactCanvasPayload(event, options)
    assert.equal(requests, 2, 'inline content must never bypass a refresh')
    assert.equal(payload?.workflowStatus, latest)
    assert.equal(payload?.title, 'Latest title')
    assert.equal(payload?.data, 'Latest body')
    assert.equal(isWorkflowDownloadBlocked(payload as any), !['approved', 'published'].includes(latest))
    assert.equal(event.tool_data.status, cached, 'do not mutate historical snapshots')
  })
}

for (const failure of ['network', 'unsuccessful', 'missing-status']) {
  test(`cached approval fails closed on ${failure}`, async () => {
    const payload = await resolveArtifactCanvasPayload(inlineWorkflowEvent('approved'), {
      fetchWorkflow: async () => {
        if (failure === 'network') throw new Error('offline')
        const res = workflowResponse('approved')
        if (failure === 'unsuccessful') res.success = false
        else res.data.workflow.status = undefined
        return res
      },
    })
    assert.equal(payload?.data, 'Cached body', 'preview remains usable offline')
    assert.equal(payload?.workflowStatus, 'unknown')
    assert.equal(isWorkflowDownloadBlocked(payload as any), true)
  })
}

test('history hydration revokes cached approval while pending and after failure', async () => {
  ensureLocalStorageMock()
  setActivePinia(createPinia())
  const canvas = useChatCanvasStore()
  let reject!: (error: Error) => void
  const pending = restoreCanvasFromSessionMessages({
    sessionId: 'sess-fail-closed', canvasStore: canvas,
    messages: [{ role: 'assistant', agentEventStream: [inlineWorkflowEvent('approved')] }],
    fetchWorkflow: () => new Promise((_resolve, fail) => { reject = fail }),
  })
  assert.equal(isWorkflowDownloadBlocked(canvas.content), true)
  reject(new Error('offline'))
  await pending
  assert.equal(canvas.content?.workflowStatus, 'unknown')
  assert.equal(isWorkflowDownloadBlocked(canvas.content), true)
  assert.equal(isWorkflowDownloadBlocked(canvas.versions[0]), true)
})
