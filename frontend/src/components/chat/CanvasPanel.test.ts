import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import test from 'node:test'
import { transpileModule, ModuleKind, ScriptTarget } from 'typescript'
import { computed, reactive, ref, watch, effectScope } from 'vue'
import { refreshWorkflowCanvasPayload } from '../../utils/canvasHistoryRestore'
import {
  isWorkflowCanvasPayload,
  isWorkflowDownloadBlocked,
  shouldShowWorkflowGate,
  stripKbTags,
} from '../../utils/canvasGate'
import { extractCanvasPayloadsFromMessages } from '../../utils/canvasHistoryRestore'
import { buildCanvasImageTarget, createCanvasImageLoader } from '../../utils/protectedImageLoader'
import { downloadCanvasImage } from '../../utils/canvasDownload'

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

/**
 * 任务124/125 返工 P1-4：数据中台问数结果也是 kind='text'（带 dataView），
 * 顶部绝不能出现公文「提交审批 / 待审批」状态条。
 */
test('structured OA data view suppresses the submit-for-review header', () => {
  const oaView = {
    kind: 'text' as const,
    data: '| 部门 | 人数 |\n| --- | --- |\n| 研发部 | 12 |',
    dataView: { columns: ['部门', '人数'], rows: [['研发部', '12']] },
  }
  assert.equal(
    shouldShowWorkflowGate(oaView),
    false,
    '透视表顶部不得出现「提交审批」按钮',
  )

  // 公文稿（无 dataView）仍要显示门禁。
  assert.equal(shouldShowWorkflowGate({ kind: 'text', workflowId: 'wf-1', docType: 'gongwen' }), true)
  // 普通文本画布也显示（与返工前行为一致：可一键把任意文本提审批）。
  assert.equal(shouldShowWorkflowGate({ kind: 'text' }), true)
  // 空 dataView（columns 为空数组）不算结构化表格。
  assert.equal(shouldShowWorkflowGate({ kind: 'text', dataView: { columns: [] } }), true)
  // 图片/网页不走公文门禁。
  assert.equal(shouldShowWorkflowGate({ kind: 'image' }), false)
  assert.equal(shouldShowWorkflowGate({ kind: 'webpage' }), false)
  assert.equal(shouldShowWorkflowGate(null), false)
})

test('canvas image loader preserves seq ordering, forwards artifactRef, and terminates loading on error', async () => {
  const states: Array<{ resolvedSrc: string; loading: boolean; error: boolean }> = []
  let resolveFirst!: (val: string) => void
  let callCount = 0
  const receivedRefs: Array<unknown> = []

  const loader = createCanvasImageLoader(
    (rawUrl, options) => {
      callCount += 1
      receivedRefs.push({ rawUrl, options })
      if (callCount === 1) {
        return new Promise<string>((resolve) => {
          resolveFirst = resolve
        })
      }
      if (rawUrl === 'resource://empty-case') {
        return Promise.resolve('')
      }
      return Promise.resolve('blob:https://example.invalid/newer-image')
    },
    (s) => states.push({ ...s }),
  )

  const pendingFirst = loader.load({
    kind: 'image',
    data: 'resource://old-slow-image',
    artifactRef: { sessionId: 'sess-1', messageId: 'msg-1', artifactIndex: 0 },
  })
  assert.equal(loader.getState().loading, true)
  assert.equal(loader.getState().error, false)

  // 切换到第二张图片时，旧图慢响应不能覆盖新图
  const secondState = await loader.load({
    kind: 'image',
    data: 'resource://fast-new-image',
    artifactRef: { sessionId: 'sess-1', messageId: 'msg-2', artifactIndex: 1 },
  })
  assert.equal(secondState.resolvedSrc, 'blob:https://example.invalid/newer-image')
  assert.equal(secondState.loading, true)
  assert.equal(secondState.error, false)

  resolveFirst('blob:https://example.invalid/stale-old-image')
  await pendingFirst
  assert.equal(loader.getState().resolvedSrc, 'blob:https://example.invalid/newer-image')

  // artifactRef 正确透传（含空 rawUrl 仅靠 artifactRef 兜底的路径）
  assert.deepEqual(receivedRefs[0], {
    rawUrl: 'resource://old-slow-image',
    options: { sessionId: 'sess-1', messageId: 'msg-1', artifactIndex: 0 },
  })
  await loader.load({
    kind: 'image',
    data: '',
    artifactRef: { sessionId: 'sess-1', messageId: 'msg-3', artifactIndex: 2 },
  })
  assert.deepEqual(receivedRefs[2], {
    rawUrl: '',
    options: { sessionId: 'sess-1', messageId: 'msg-3', artifactIndex: 2 },
  })

  // 解析返回空串时，立刻停止 loading 并切到失败态
  const emptyState = await loader.load({
    kind: 'image',
    data: 'resource://empty-case',
    artifactRef: { sessionId: 'sess-1', messageId: 'msg-4', artifactIndex: 0 },
  })
  assert.equal(emptyState.resolvedSrc, '')
  assert.equal(emptyState.loading, false)
  assert.equal(emptyState.error, true)

  // <img> @error 时也停止 loading 并进入失败态
  await loader.load({ kind: 'image', data: 'https://example.invalid/broken.png' })
  assert.equal(loader.getState().loading, true)
  const failedAfterImgError = loader.markError()
  assert.equal(failedAfterImgError.resolvedSrc, '')
  assert.equal(failedAfterImgError.loading, false)
  assert.equal(failedAfterImgError.error, true)

  // 解析器抛错且缺乏有效 URL 时同样安全进入失败态
  const missingRefState = await loader.load({ kind: 'image', data: '' })
  assert.equal(missingRefState.loading, false)
  assert.equal(missingRefState.error, true)
  assert.ok(states.length > 0)
})

test('extractCanvasPayloadsFromMessages attaches artifactRef for historical image restore', () => {
  const restored = extractCanvasPayloadsFromMessages([
    {
      id: 'msg-img-hist-1',
      session_id: 'sess-hist-1',
      role: 'assistant',
      created_at: '2026-11-22T01:00:00Z',
      artifacts: [
        {
          url: 'resource://abcdefghijklmnopqrstuv',
          file_name: 'poster.png',
          file_type: '.png',
        },
      ],
      agent_steps: [
        {
          tool_calls: [
            {
              name: 'generate_marketing_image',
              result: {
                success: true,
                data: {
                  display_type: 'marketing_image',
                  model: 'agnes-image-2.5-flash',
                  size: '2K',
                  ratio: '16:9',
                },
              },
            },
          ],
        },
      ],
    },
  ], 'sess-hist-1')
  assert.equal(restored.length, 1)
  assert.equal(restored[0].payload.kind, 'image')
  assert.equal(restored[0].payload.data, 'resource://abcdefghijklmnopqrstuv')
  assert.deepEqual(restored[0].payload.artifactRef, {
    sessionId: 'sess-hist-1',
    messageId: 'msg-img-hist-1',
    artifactIndex: 0,
  })
})

test('CanvasPanel template wires createCanvasImageLoader, error fallback, and @error termination', () => {
  const vueSrc = readFileSync(join(import.meta.dirname, 'CanvasPanel.vue'), 'utf8')
  assert.ok(vueSrc.includes('createCanvasImageLoader'), 'must use createCanvasImageLoader')
  assert.ok(vueSrc.includes('artifactRef'), 'must forward artifactRef')
  assert.ok(vueSrc.includes('@error="handleImageError"'), '<img> must handle @error')
  assert.ok(
    vueSrc.includes('v-if="!imageReady && !imageLoadFailed"'),
    'loading spinner must stop when imageLoadFailed is true',
  )
  assert.ok(vueSrc.includes('canvas-image-error'), 'must render explicit error placeholder')
})

test('canvas image download uses blob URLs directly and fetches network URLs as blobs', async () => {
  const fetched: string[] = []
  const savedUrls: Array<[string, string]> = []
  const savedBlobs: Array<[Blob, string]> = []
  const deps = {
    origin: 'http://127.0.0.1:8081',
    fetchImage: async (url: string) => {
      fetched.push(url)
      return { ok: true, status: 200, blob: async () => new Blob(['image-bytes']) }
    },
    saveUrl: (url: string, filename: string) => savedUrls.push([url, filename]),
    saveBlob: (blob: Blob, filename: string) => savedBlobs.push([blob, filename]),
  }

  await downloadCanvasImage('blob:http://127.0.0.1:8081/image-token', 'poster.png', deps)
  assert.deepEqual(savedUrls, [['blob:http://127.0.0.1:8081/image-token', 'poster.png']])
  await downloadCanvasImage('data:image/png;base64,AA==', 'inline.png', deps)
  assert.deepEqual(savedUrls[1], ['data:image/png;base64,AA==', 'inline.png'])
  for (const bad of ['data:text/html,foo', 'javascript:void(0)', 'http://other.test/a', 'blob:https://other.test/id']) {
    await assert.rejects(downloadCanvasImage(bad, 'bad.png', deps))
  }
  assert.equal(savedUrls.length, 2)
  assert.deepEqual(fetched, [], 'local and disallowed URLs must never reach fetch')

  await downloadCanvasImage('/api/v1/artifacts/image', 'poster-2.png', deps)
  assert.deepEqual(fetched, ['/api/v1/artifacts/image'])
  assert.equal(savedBlobs.length, 1)
  assert.equal(await savedBlobs[0][0].text(), 'image-bytes')
  assert.equal(savedBlobs[0][1], 'poster-2.png')
  await downloadCanvasImage('https://cdn.test/image', 'external.png', deps)
  assert.equal(fetched[1], 'https://cdn.test/image')
})

test('canvas CSP permits local images without granting blob/data fetch access', () => {
  const frontendNginx = readFileSync(join(import.meta.dirname, '../../../nginx.conf'), 'utf8')
  const deployNginx = readFileSync(join(import.meta.dirname, '../../../../deploy/nginx-ssl.conf.example'), 'utf8')
  const caddy = readFileSync(join(import.meta.dirname, '../../../../deploy/Caddyfile.example'), 'utf8')
  const goRouter = readFileSync(join(import.meta.dirname, '../../../../internal/router/static.go'), 'utf8')
  for (const [name, source] of Object.entries({ frontendNginx, deployNginx, caddy, goRouter })) {
    const policies = [...source.matchAll(/"default-src [^"]+"/g)]
    assert.ok(policies.length > 0, name + ' must define a SPA policy')
    for (const [policy] of policies) {
      assert.match(policy, /; connect-src 'self' ws: wss: https:;/, name)
      assert.match(policy, /; img-src 'self' data: blob: https:;/, name)
    }
  }
})

test('buildCanvasImageTarget suppresses protected image fetch when canvas is hidden and fetches once visible', async () => {
  let resolveCalls = 0
  const loadedUrls: string[] = []
  const loader = createCanvasImageLoader(async () => {
    resolveCalls += 1
    return 'blob:protected-ok'
  })

  const imgContent = {
    kind: 'image',
    data: 'resource://protected-img-token',
    artifactRef: { sessionId: 's-vis', messageId: 'm-vis', artifactIndex: 0 },
  }

  const hiddenTarget = buildCanvasImageTarget(false, imgContent, 's-vis')
  assert.equal(hiddenTarget, null, 'hidden canvas must not schedule protected image fetch')
  const hiddenRes = await loader.load(hiddenTarget)
  assert.equal(hiddenRes.resolvedSrc, '')
  assert.equal(hiddenRes.loading, false)
  assert.equal(hiddenRes.error, false)
  assert.equal(resolveCalls, 0)

  const visibleTarget = buildCanvasImageTarget(true, imgContent, 's-vis')
  assert.ok(visibleTarget)
  const visibleRes = await loader.load(visibleTarget)
  assert.equal(visibleRes.resolvedSrc, 'blob:protected-ok')
  if (visibleRes.resolvedSrc) loadedUrls.push(visibleRes.resolvedSrc)
  assert.equal(resolveCalls, 1)
  assert.deepEqual(loadedUrls, ['blob:protected-ok'])
})

test('CanvasPanel, ExternalDBResult, AgentStreamDisplay and chat view wire task 141 requirements', () => {
  const canvasVue = readFileSync(join(import.meta.dirname, 'CanvasPanel.vue'), 'utf8')
  assert.ok(canvasVue.includes('buildCanvasImageTarget'), 'CanvasPanel must gate loading via buildCanvasImageTarget')
  assert.ok(canvasVue.includes('canvas.visible'), 'CanvasPanel must watch canvas.visible for image & workflow loading')
  assert.ok(canvasVue.includes('.canvas-dataview {'), 'CanvasPanel must define .canvas-dataview styles')
  assert.ok(canvasVue.includes('.canvas-dataview__meta {'), 'CanvasPanel must define .canvas-dataview__meta styles')
  assert.ok(canvasVue.includes('.canvas-dataview__table {'), 'CanvasPanel must define .canvas-dataview__table styles')

  const externalDbVue = readFileSync(
    join(import.meta.dirname, '../../views/chat/components/tool-results/ExternalDBResult.vue'),
    'utf8',
  )
  assert.ok(externalDbVue.includes('buildExternalDBPayload'), 'ExternalDBResult must share buildExternalDBPayload contract')
  assert.ok(externalDbVue.includes('canvas.openWith'), 'ExternalDBResult must open canvas pivot table on click')

  const rendererVue = readFileSync(
    join(import.meta.dirname, '../../views/chat/components/ToolResultRenderer.vue'),
    'utf8',
  )
  assert.ok(rendererVue.includes('ExternalDBResult'), 'ToolResultRenderer must register ExternalDBResult')
  assert.ok(rendererVue.includes("displayType === 'external_db_query'"), 'ToolResultRenderer must render external_db_query')

  const streamVue = readFileSync(
    join(import.meta.dirname, '../../views/chat/components/AgentStreamDisplay.vue'),
    'utf8',
  )
  assert.ok(streamVue.includes('pinnedArtifactToolCalls'), 'AgentStreamDisplay must compute pinnedArtifactToolCalls')
  assert.ok(streamVue.includes('answer-pinned-artifacts'), 'AgentStreamDisplay must render pinned artifact cards')
  assert.ok(streamVue.includes('answer-pinned-artifacts--standalone'), 'AgentStreamDisplay must render standalone cards when no answer event exists')
  assert.ok(streamVue.includes('resolveArtifactCanvasPayload'), 'handleViewInCanvas must resolve latest artifact payload first')
  assert.ok(streamVue.includes("event?.tool_name === 'query_external_db'"), 'resolveToolDisplayType must map query_external_db')

  const chatIndexVue = readFileSync(
    join(import.meta.dirname, '../../views/chat/index.vue'),
    'utf8',
  )
  assert.ok(chatIndexVue.includes('!meta?.isScrollType'), 'chat view must skip canvas reset on scroll pagination')
})

test('embedded mode wires Teleport CanvasPanel and continueEdit flow without violating z-index tiers', () => {
  const canvasVue = readFileSync(join(import.meta.dirname, 'CanvasPanel.vue'), 'utf8')
  assert.ok(
    canvasVue.includes('<Teleport to="body" :disabled="!props.embedded">'),
    'CanvasPanel must Teleport to body in embedded mode',
  )
  assert.ok(canvasVue.includes('is-embedded'), 'CanvasPanel must distinguish embedded layout styling')
  assert.ok(
    canvasVue.includes('z-index: 2450'),
    'floating embedded canvas must sit above floating assistant (2400) and below TDesign modals (2500)',
  )

  const chatView = readFileSync(join(import.meta.dirname, '../../views/chat/index.vue'), 'utf8')
  assert.ok(
    chatView.includes('<CanvasPanel v-else-if="shouldRenderEmbeddedCanvas" embedded />'),
    'embedded ChatView must render CanvasPanel',
  )
  assert.ok(
    chatView.includes("inputFieldRef.value?.prefill?.(t('chat.canvas.continueEditPrompt'))"),
    'continueEdit must prefill active composer',
  )

  const storeSrc = readFileSync(join(import.meta.dirname, '../../stores/chatCanvas.ts'), 'utf8')
  assert.ok(
    storeSrc.includes('activeSessionId.value = incomingSid'),
    'openWith must sync activeSessionId from artifactRef',
  )

  const drawerSrc = readFileSync(
    join(import.meta.dirname, '../../views/chat/components/ChatArtifactsDrawer.vue'),
    'utf8',
  )
  assert.ok(
    drawerSrc.includes(':z-index="2460"'),
    'ChatArtifactsDrawer must sit above floating assistant (2400) and embedded canvas (2450)',
  )

  const librarySrc = readFileSync(
    join(import.meta.dirname, '../../views/artifacts/ArtifactLibrary.vue'),
    'utf8',
  )
  assert.ok(
    librarySrc.includes("item.session_kind === 'assistant'"),
    'ArtifactLibrary must open WindSail assistant sessions directly in AssistantPanel',
  )
  assert.ok(
    librarySrc.includes('artifact-thumb'),
    'ArtifactLibrary must render image thumbnails with fallback icon',
  )
})


// Execute the actual SFC handlers/computeds, not a duplicate download implementation.
function sfcFunction(source: string, dependencies: Record<string, unknown>, result: string) {
  const js = transpileModule(`${source}\nreturn ${result}`, {
    compilerOptions: { target: ScriptTarget.ES2022, module: ModuleKind.None },
  }).outputText
  return new Function(...Object.keys(dependencies), js)(...Object.values(dependencies))
}

function workflowDownloadHarness(exporter: () => Promise<unknown>) {
  const source = readFileSync(join(import.meta.dirname, 'CanvasPanel.vue'), 'utf8')
  const gate = source.slice(source.indexOf('const isWorkflowContent ='), source.indexOf('// Revalidate restored'))
  const download = source.slice(source.indexOf('async function download()'), source.indexOf('const safeWebpageSrc ='))
  const canvas = reactive({
    content: { kind: 'text', workflowId: 'wf-panel', workflowStatus: 'in_review', data: 'LOCAL DRAFT', title: 'Doc' },
    hydrateWorkflowContent(_id: string, patch: { workflowStatus: string }) {
      this.content.workflowStatus = patch.workflowStatus
    },
  })
  const saved: Blob[] = []
  const warnings: string[] = []
  const actual = sfcFunction(gate + download, {
    canvas, computed, ref,
    authStore: { effectiveTenantId: 42 }, exportDocumentWorkflow: exporter,
    MessagePlugin: { warning: (message: string) => warnings.push(message) },
    downloadGateHint: ref('blocked'), t: (key: string) => key,
    saveBlob: (blob: Blob) => saved.push(blob), safeFileName: () => 'doc.txt',
  }, '{ download, isDownloadBlockedByGate, refreshingWorkflow }')
  assert.match(source, /v-if="canvas.content && isDownloadBlockedByGate"/)
  assert.match(source, /<t-button[^>]*:disabled="true"/)
  return { ...actual, canvas, saved, warnings }
}

test('CanvasPanel actual gate disables before review, enables after approval, and blocks revocation', async () => {
  let exports = 0
  const h = workflowDownloadHarness(async () => {
    exports++
    return { success: true, data: { content: 'SERVER APPROVED BODY' } }
  })
  assert.equal(h.isDownloadBlockedByGate.value, true)
  await h.download()
  assert.equal(exports, 0)
  for (const status of ['approved', 'published']) {
    h.canvas.content.workflowStatus = status
    assert.equal(h.isDownloadBlockedByGate.value, false)
    await h.download()
    assert.equal(await h.saved.at(-1)!.text(), 'SERVER APPROVED BODY')
  }
  h.refreshingWorkflow.value = true
  assert.equal(h.isDownloadBlockedByGate.value, true, 'pending refresh must block stale approvals')
  h.refreshingWorkflow.value = false
  for (const status of ['draft', 'rejected', 'unknown']) {
    h.canvas.content.workflowStatus = status
    assert.equal(h.isDownloadBlockedByGate.value, true)
    await h.download()
  }
  assert.equal(exports, 2)
})

for (const failure of ['409', 'network', 'unsuccessful', 'malformed']) {
  test(`CanvasPanel actual export handler never saves local draft after ${failure}`, async () => {
    const h = workflowDownloadHarness(async () => {
      if (failure === '409') throw Object.assign(new Error('approval revoked'), { response: { status: 409 } })
      if (failure === 'network') throw new Error('offline')
      if (failure === 'unsuccessful') return { success: false, data: { content: 'not authorized' } }
      return { success: true, data: {} }
    })
    h.canvas.content.workflowStatus = 'approved'
    await h.download()
    assert.equal(h.saved.length, 0, 'must not fall through to the local text export')
    assert.equal(h.warnings.length, 1)
    assert.equal(h.isDownloadBlockedByGate.value, true, 'failed export revokes cached approval')
  })
}

test('DocumentWorkflowResult actual click handler refreshes even after content is cached', async () => {
  const source = readFileSync(join(import.meta.dirname, '../../views/chat/components/tool-results/DocumentWorkflowResult.vue'), 'utf8')
  const handler = source.slice(source.indexOf('async function handleOpenInCanvas()'), source.indexOf('function handleGoToApprovalPage()'))
  const opened: any[] = []
  const latestStatus = ref('in_review')
  const latestContent = ref('CACHED BODY')
  const latestTitle = ref('Cached title')
  let status = 'approved'
  let fail = false
  let calls = 0
  const click = sfcFunction(handler, {
    loadingCanvas: ref(false), latestStatus, latestContent, latestTitle,
    currentStatus: computed(() => latestStatus.value),
    title: computed(() => latestTitle.value), docType: ref('gongwen'),
    workflowId: ref('wf-card'), record: ref({ content: 'INLINE BODY' }),
    summaryText: ref('Summary'), resolveTenantId: () => 42,
    canvas: { openWith: (payload: unknown) => opened.push(payload) },
    canvasCopy: ref({ loadWorkflowFailed: 'failed' }), MessagePlugin: { warning() {} },
    refreshWorkflowCanvasPayload,
    getDocumentWorkflow: async () => {
      calls++
      if (fail) throw new Error('offline')
      return { success: true, data: { workflow: { status, title: 'Latest title' }, versions: [{ content: 'Latest body' }] } }
    },
  }, 'handleOpenInCanvas')
  for (const next of ['approved', 'published', 'draft', 'rejected']) {
    status = next
    await click()
    assert.equal(opened.at(-1).workflowStatus, next)
    assert.equal(opened.at(-1).data, 'Latest body')
    assert.equal(opened.at(-1).title, 'Latest title')
  }
  latestStatus.value = 'approved'
  fail = true
  await click()
  assert.equal(opened.at(-1).workflowStatus, 'unknown')
  assert.equal(isWorkflowDownloadBlocked(opened.at(-1)), true)
  assert.equal(calls, 5)
})

test('CanvasPanel visible workflow refresh ignores stale responses and cleans up polling', async () => {
  const source = readFileSync(join(import.meta.dirname, 'CanvasPanel.vue'), 'utf8')
  const watcher = source.slice(source.indexOf('// Revalidate restored'), source.indexOf('const downloadGateHint ='))
  const canvas = reactive({
    visible: true, currentVersionId: 'v1', activeSessionId: 's1',
    content: { kind: 'text', workflowId: 'wf-1', workflowStatus: 'in_review', title: 'Doc', data: 'Body' },
    hydrateWorkflowContent(_id: string, patch: object) { this.content = { ...this.content, ...patch } },
  })
  const requests: Array<(payload: unknown) => void> = []
  let poll!: () => void
  let cleanups = 0
  const refreshingWorkflow = ref(false)
  const scope = effectScope()
  scope.run(() => sfcFunction(watcher, {
    canvas, watch, refreshingWorkflow, authStore: reactive({ effectiveTenantId: 42, currentTenantId: 42 }),
    refreshWorkflowCanvasPayload: () => new Promise((resolve) => requests.push(resolve)),
    setInterval: (callback: () => void) => { poll = callback; return 1 },
    clearInterval: () => cleanups++,
  }, 'undefined'))
  const settle = async () => { await Promise.resolve(); await Promise.resolve() }
  try {
    assert.equal(refreshingWorkflow.value, true)
    requests[0]({ ...canvas.content, workflowStatus: 'approved' })
    await settle()
    assert.equal(canvas.content.workflowStatus, 'approved')
    assert.equal(requests.length, 1, 'hydrating content must not recursively trigger another request')
    assert.equal(refreshingWorkflow.value, false)
    poll()
    requests[1]({ ...canvas.content, workflowStatus: 'rejected' })
    await settle()
    assert.equal(isWorkflowDownloadBlocked(canvas.content), true)
    poll()
    canvas.activeSessionId = 's2'
    requests[2]({ ...canvas.content, workflowStatus: 'approved' })
    await settle()
    assert.equal(canvas.content.workflowStatus, 'rejected', 'old session response must not grant export')
    requests[3]({ ...canvas.content, workflowStatus: 'unknown' })
    await settle()
    assert.equal(isWorkflowDownloadBlocked(canvas.content), true)
    canvas.visible = false
    const count = requests.length
    poll()
    assert.equal(requests.length, count, 'hidden workflow must not poll')
  } finally {
    scope.stop()
  }
  assert.ok(cleanups >= 2)
})
