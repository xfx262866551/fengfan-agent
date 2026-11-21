import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
import { createPinia, setActivePinia } from 'pinia'
import { useChatCanvasStore, isWorkflowDownloadBlocked } from '../stores/chatCanvas'
import {
  extractCanvasPayloadsFromMessages,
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
