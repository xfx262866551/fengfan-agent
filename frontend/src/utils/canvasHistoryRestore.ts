import { useChatCanvasStore, type CanvasDataView, type CanvasPayload } from '../stores/chatCanvas'
import type { DocumentWorkflowDetail } from '../api/document-workflow'
import { getWorkflowModelCopy, fmtWorkflowModel } from '../i18n/workflowModelCopy.ts'

export interface ExtractedCanvasHistoryItem {
  payload: Omit<CanvasPayload, 'createdAt'> & { createdAt?: number }
  needsWorkflowHydration?: boolean
}

export interface LiveImageArtifact {
  index: number
  record: AnyRecord
}

export interface MarketingImageEnrichOptions {
  sessionId?: string
  messageId?: string
  liveImageArtifacts?: LiveImageArtifact[]
  usedArtifactIndices?: Set<number>
}

export type CanvasPayloadInput = Omit<CanvasPayload, 'createdAt'> & { createdAt?: number }

interface WorkflowRefreshOptions {
  tenantId?: number | string
  fetchWorkflow?: (
    tenantId: number | string,
    id: string,
  ) => Promise<{ success: boolean; data: DocumentWorkflowDetail }>
}

/** Always revalidate workflow metadata, independently of cached/inline content. */
export async function refreshWorkflowCanvasPayload(
  payload: CanvasPayloadInput,
  options: WorkflowRefreshOptions = {},
): Promise<CanvasPayloadInput> {
  if (!payload.workflowId) return payload
  // Unknown is deliberately not an exportable state, even for cached approvals.
  const restricted = { ...payload, workflowStatus: 'unknown' }
  try {
    const fetcher = options.fetchWorkflow || (await import('../api/document-workflow')).getDocumentWorkflow
    const res = await fetcher(options.tenantId || 1, payload.workflowId)
    const detail = res?.data
    if (!res?.success || !detail?.workflow?.status) return restricted
    const latestBody = Array.isArray(detail.versions) ? detail.versions[0]?.content : undefined
    return {
      ...payload,
      workflowStatus: detail.workflow.status,
      title: detail.workflow.title?.trim() ? detail.workflow.title : payload.title,
      data: typeof latestBody === 'string' && latestBody.trim() ? latestBody : payload.data,
    }
  } catch {
    return restricted
  }
}

type AnyRecord = Record<string, unknown>

function asRecord(val: unknown): AnyRecord | null {
  if (!val || typeof val !== 'object' || Array.isArray(val)) return null
  return val as AnyRecord
}

function pickStr(candidates: Array<AnyRecord | null | undefined>, key: string): string {
  for (const src of candidates) {
    const v = src?.[key]
    if (typeof v === 'string' && v.trim()) return v.trim()
  }
  return ''
}

function pickVal(candidates: Array<AnyRecord | null | undefined>, key: string): unknown {
  for (const src of candidates) {
    const v = src?.[key]
    if (v !== undefined && valNotEmpty(v)) return v
  }
  return undefined
}

function valNotEmpty(v: unknown): boolean {
  return v !== null && v !== ''
}

function pickNonNegInt(candidates: Array<AnyRecord | null | undefined>, key: string): number | undefined {
  for (const src of candidates) {
    const v = src?.[key]
    if (typeof v === 'number' && Number.isInteger(v) && v >= 0) {
      return v
    }
  }
  return undefined
}

const IMAGE_ARTIFACT_EXTS = new Set(['.png', '.jpg', '.jpeg', '.webp', '.gif'])

function isImageArtifact(art: AnyRecord): boolean {
  const ext = String(art.file_type || '').toLowerCase()
  if (IMAGE_ARTIFACT_EXTS.has(ext)) return true
  const name = String(art.file_name || '').toLowerCase()
  for (const e of IMAGE_ARTIFACT_EXTS) {
    if (name.endsWith(e)) return true
  }
  return false
}

function parseTimestamp(raw: unknown): number | undefined {
  if (typeof raw === 'number' && Number.isFinite(raw) && raw > 0) return raw
  if (typeof raw === 'string' && raw.trim()) {
    const parsed = Date.parse(raw)
    if (!Number.isNaN(parsed) && parsed > 0) return parsed
  }
  return undefined
}

/**
 * 从消息的 `artifacts` 数组提取未软删的图片产物列表（保留原始下标）。
 */
export function collectLiveImageArtifacts(rawArtifacts: unknown): LiveImageArtifact[] {
  if (!Array.isArray(rawArtifacts)) return []
  const live: LiveImageArtifact[] = []
  for (let idx = 0; idx < rawArtifacts.length; idx++) {
    const art = asRecord(rawArtifacts[idx])
    if (!art || art.deleted_at) continue
    const artIndex = typeof art.index === 'number' ? art.index : idx
    if (isImageArtifact(art)) {
      live.push({ index: artIndex, record: art })
    }
  }
  return live
}

/**
 * 任务141/A68④：纯函数补全 `generate_marketing_image` 工具载荷的展示与鉴权引用字段
 * （`display_type`、`image_url`、`session_id`、`message_id`、`artifact_index`），
 * 供 `useChatStreamHandler.handleMsgList` 在 `markRaw` 之前调用，也供画布历史恢复复用。
 * 不原地修改传入对象，确保 Vue 响应式与原始快照纯净。
 */
export function enrichMarketingImageToolData(
  rawToolData: unknown,
  options: MarketingImageEnrichOptions = {},
): AnyRecord {
  const td = asRecord(rawToolData)
  const nested = asRecord(td?.data)
  const candidates = [td, nested]
  const out: AnyRecord = {
    ...(nested || {}),
    ...(td || {}),
  }

  const liveImageArtifacts = options.liveImageArtifacts || []
  const usedIndices = options.usedArtifactIndices
  const fileNameHint = pickStr(candidates, 'artifact_file_name')
  const sourcePathHint = pickStr(candidates, 'artifact_source_path')

  let matchedArtifact: LiveImageArtifact | undefined
  if (fileNameHint || sourcePathHint) {
    matchedArtifact = liveImageArtifacts.find(
      (item) =>
        (!usedIndices || !usedIndices.has(item.index)) &&
        ((fileNameHint && String(item.record.file_name || '') === fileNameHint) ||
          (sourcePathHint && String(item.record.source_path || '') === sourcePathHint)),
    )
    if (!matchedArtifact) {
      matchedArtifact = liveImageArtifacts.find(
        (item) =>
          (fileNameHint && String(item.record.file_name || '') === fileNameHint) ||
          (sourcePathHint && String(item.record.source_path || '') === sourcePathHint),
      )
    }
  }
  if (!matchedArtifact && liveImageArtifacts.length > 0) {
    matchedArtifact = usedIndices
      ? liveImageArtifacts.find((item) => !usedIndices.has(item.index))
      : liveImageArtifacts[0]
  }
  if (matchedArtifact && usedIndices) {
    usedIndices.add(matchedArtifact.index)
  }

  const existingImageUrl = pickStr(candidates, 'image_url')
  if (!existingImageUrl && matchedArtifact) {
    const artUrl = String(matchedArtifact.record.url || matchedArtifact.record.handle || '').trim()
    if (artUrl) {
      out.image_url = artUrl
    }
  } else if (existingImageUrl) {
    out.image_url = existingImageUrl
  }

  const existingIndex = pickNonNegInt(candidates, 'artifact_index')
  if (existingIndex !== undefined) {
    out.artifact_index = existingIndex
  } else if (matchedArtifact) {
    out.artifact_index = matchedArtifact.index
  }

  const resolvedSessionId = pickStr(candidates, 'session_id') || String(options.sessionId || '').trim()
  if (resolvedSessionId) {
    out.session_id = resolvedSessionId
  }
  const resolvedMessageId = pickStr(candidates, 'message_id') || String(options.messageId || '').trim()
  if (resolvedMessageId) {
    out.message_id = resolvedMessageId
  }

  out.display_type = pickStr(candidates, 'display_type') || 'marketing_image'
  return out
}

/**
 * 从 `generate_marketing_image` 载荷构造画布图片入参（支持 `image_data_uri`、`image_url` 及 `artifactRef` 回退）。
 */
export function buildMarketingImageCanvasPayload(
  rawToolData: unknown,
  fallback?: { sessionId?: string; messageId?: string; createdAt?: number },
): CanvasPayloadInput | null {
  const td = asRecord(rawToolData)
  const nested = asRecord(td?.data)
  const candidates = [td, nested]

  let dataURI = ''
  for (const src of candidates) {
    const v = src?.image_data_uri
    if (typeof v === 'string' && v.startsWith('data:image/')) {
      dataURI = v
      break
    }
  }
  const imageUrl = pickStr(candidates, 'image_url')
  const imgSrc = dataURI || imageUrl

  const sessionId = pickStr(candidates, 'session_id') || String(fallback?.sessionId || '').trim()
  const messageId = pickStr(candidates, 'message_id') || String(fallback?.messageId || '').trim()
  const artifactIndex = pickNonNegInt(candidates, 'artifact_index')
  const hasArtifactRef = Boolean(sessionId && messageId && artifactIndex !== undefined)

  if (!imgSrc && !hasArtifactRef) {
    return null
  }

  const title =
    [
      pickStr(candidates, 'model'),
      pickStr(candidates, 'size'),
      pickStr(candidates, 'ratio'),
    ]
      .filter(Boolean)
      .join(' · ') || 'marketing image'

  const artifactRef =
    sessionId || messageId || artifactIndex !== undefined
      ? {
          ...(sessionId ? { sessionId } : {}),
          ...(messageId ? { messageId } : {}),
          ...(artifactIndex !== undefined ? { artifactIndex } : {}),
        }
      : undefined

  return {
    kind: 'image',
    title,
    data: imgSrc,
    ...(fallback?.createdAt !== undefined ? { createdAt: fallback.createdAt } : {}),
    ...(artifactRef ? { artifactRef } : {}),
  }
}

const ARTIFACT_TOOL_DISPLAY_TYPES: Record<string, string> = {
  generate_marketing_image: 'marketing_image',
  submit_document_workflow: 'document_workflow',
  query_external_db: 'external_db_query',
}

/**
 * 判断一条事件是否为已完成且成功的企业产物工具调用（营销出图 / 公文工作流 / 数据中台问数）。
 * 失败（`success === false`）或执行中（`pending === true`）绝不作为成功产物钉出。
 */
export function isPinnedArtifactToolEvent(rawEvt: unknown): boolean {
  const evt = asRecord(rawEvt)
  if (!evt || evt.type !== 'tool_call') return false
  const toolName = String(evt.tool_name || '').trim()
  if (!(toolName in ARTIFACT_TOOL_DISPLAY_TYPES)) return false
  if (evt.pending) return false
  if (evt.success === false) return false
  return true
}

/**
 * 提取回答下方应当直接钉出的成功产物工具调用列表。
 */
export function collectPinnedArtifactToolCalls<T>(stream: T[] | null | undefined, isDone: boolean): T[] {
  if (!isDone || !Array.isArray(stream) || stream.length === 0) return []
  return stream.filter((evt) => isPinnedArtifactToolEvent(evt))
}

/**
 * 为 `AgentStreamDisplay.vue` 的「在画布中查看」构建最新产物画布载荷：
 * 优先打开图片（含 `artifactRef`）、公文工作流（支持按 `workflow_id` 异步补齐正文）或数据透视表。
 */
export async function resolveArtifactCanvasPayload(
  rawArtifactEvent: unknown,
  options: {
    sessionId?: string
    messageId?: string
    tenantId?: number | string
    fetchWorkflow?: (
      tenantId: number | string,
      id: string,
    ) => Promise<{ success: boolean; data: DocumentWorkflowDetail }>
  } = {},
): Promise<CanvasPayloadInput | null> {
  if (!isPinnedArtifactToolEvent(rawArtifactEvent)) return null
  const evt = asRecord(rawArtifactEvent)!
  const toolName = String(evt.tool_name || '').trim()
  const td = asRecord(evt.tool_data) || {}
  const nested = asRecord(td.data)
  const candidates = [td, nested]

  if (toolName === 'generate_marketing_image') {
    return buildMarketingImageCanvasPayload(td, {
      sessionId: options.sessionId,
      messageId: options.messageId,
    })
  }

  if (toolName === 'submit_document_workflow') {
    const workflowId = pickStr(candidates, 'workflow_id')
    const title = pickStr(candidates, 'title') || 'document workflow'
    const workflowStatus = pickStr(candidates, 'status') || 'draft'
    const docType = pickStr(candidates, 'doc_type') || 'general'
    const body = pickStr(candidates, 'content')
    const summary = pickStr(candidates, 'summary')

    const finalBody = body || summary || title
    if (!finalBody) return null
    return refreshWorkflowCanvasPayload({
      kind: 'text',
      title,
      data: finalBody,
      workflowId: workflowId || undefined,
      workflowStatus,
      docType,
    }, options)
  }

  if (toolName === 'query_external_db') {
    return buildExternalDBPayload(candidates)
  }

  return null
}

/**
 * 任务141：在 `handleMsgList` 对消息事件执行 `markRaw` 之前，统一补全历史工具调用事件的
 * `display_type` 与营销图片 `tool_data`（无论来源是 `agent_steps` 重建还是已持久化的 `agentEventStream`）。
 * 失败的工具调用（`success === false`）绝不作为成功产物补全，避免渲染破图或虚假成功卡片。
 */
export function enrichAgentEventsForHistory<T extends AnyRecord>(
  events: T[],
  context: { sessionId?: string; messageId?: string; artifacts?: unknown } = {},
): T[] {
  if (!Array.isArray(events) || events.length === 0) return events
  const liveImageArtifacts = collectLiveImageArtifacts(context.artifacts)
  const usedArtifactIndices = new Set<number>()

  return events.map((rawEvt) => {
    const evt = asRecord(rawEvt)
    if (!evt || evt.type !== 'tool_call') return rawEvt
    const toolName = String(evt.tool_name || '').trim()
    const succeeded = evt.success !== false

    if (!succeeded) {
      if (toolName in ARTIFACT_TOOL_DISPLAY_TYPES) {
        return {
          ...evt,
          display_type: undefined,
        } as unknown as T
      }
      return rawEvt
    }

    if (toolName === 'generate_marketing_image') {
      const enrichedData = enrichMarketingImageToolData(evt.tool_data, {
        sessionId: context.sessionId,
        messageId: context.messageId,
        liveImageArtifacts,
        usedArtifactIndices,
      })
      return {
        ...evt,
        display_type: String(enrichedData.display_type || 'marketing_image'),
        tool_data: enrichedData,
      } as unknown as T
    }

    if (toolName === 'submit_document_workflow') {
      const td = asRecord(evt.tool_data)
      const displayType = String(evt.display_type || td?.display_type || 'document_workflow')
      return {
        ...evt,
        display_type: displayType,
      } as unknown as T
    }

    if (toolName === 'query_external_db') {
      const td = asRecord(evt.tool_data)
      const displayType = String(evt.display_type || td?.display_type || 'external_db_query')
      return {
        ...evt,
        display_type: displayType,
      } as unknown as T
    }

    return rawEvt
  })
}

/**
 * 任务125/141/A69：数据中台问数结果（query_external_db）转换为右侧画布透视表载荷。
 * 与实时推画布（useChatStreamHandler）及卡片按钮（ExternalDBResult）共享同一数据视图契约。
 */
export function buildExternalDBPayload(
  input: unknown,
  createdAt?: number,
): CanvasPayloadInput | null {
  const candidates: Array<AnyRecord | null | undefined> = Array.isArray(input)
    ? (input as Array<AnyRecord | null | undefined>)
    : (() => {
        const rec = asRecord(input)
        return [rec, asRecord(rec?.data)]
      })()

  const columns = pickVal(candidates, 'columns')
  const rows = pickVal(candidates, 'rows')
  if (!Array.isArray(columns) || columns.length === 0) return null

  const dataView: CanvasDataView = {
    dataSourceName: pickStr(candidates, 'data_source_name') || undefined,
    tables: Array.isArray(pickVal(candidates, 'tables'))
      ? (pickVal(candidates, 'tables') as unknown[]).map(String)
      : undefined,
    sqlDigest: pickStr(candidates, 'sql_digest') || undefined,
    columns: columns.map(String),
    rows: Array.isArray(rows)
      ? (rows as unknown[]).map((r) =>
          Array.isArray(r) ? r.map((c) => (c == null ? '' : String(c))) : [],
        )
      : undefined,
    rowCount: Number(pickVal(candidates, 'row_count')) || 0,
    truncated: Boolean(pickVal(candidates, 'truncated')),
  }
  const question = pickStr(candidates, 'question')
  const cc = getWorkflowModelCopy().canvas
  const title =
    pickStr(candidates, 'title') ||
    (question ? fmtWorkflowModel(cc.dataPivotQueryWithQuestion, { question: question.slice(0, 28) }) : cc.dataPivotQueryDefault)

  let md = ''
  if (dataView.columns?.length) {
    md += `| ${dataView.columns.join(' | ')} |\n`
    md += `| ${dataView.columns.map(() => '---').join(' | ')} |\n`
    for (const row of dataView.rows || []) {
      md += `| ${row.join(' | ')} |\n`
    }
  }
  const dataSource = dataView.dataSourceName ? '\n\n' + fmtWorkflowModel(cc.dataSourcePrefix, { name: dataView.dataSourceName }) : ''
  const tables = dataView.tables?.length ? '\n\n' + fmtWorkflowModel(cc.whitelistTablesPrefix, { tables: dataView.tables.join(', ') }) : ''
  const digest = dataView.sqlDigest ? '\n\n' + fmtWorkflowModel(cc.sqlDigestPrefix, { digest: dataView.sqlDigest }) : ''
  const provenance = `${dataSource}${tables}${digest}`

  return {
    kind: 'text',
    title,
    data: (md || pickStr(candidates, 'summary') || cc.emptyResult) + provenance,
    dataView,
    ...(createdAt !== undefined ? { createdAt } : {}),
  }
}

interface NormalizedToolCall {
  toolName: string
  success: boolean
  toolData: AnyRecord
  timestamp?: number
}

function collectMessageToolCalls(msg: AnyRecord): NormalizedToolCall[] {
  const stream = Array.isArray(msg.agentEventStream) ? msg.agentEventStream : []
  const fromStream: NormalizedToolCall[] = []
  for (const rawEvt of stream) {
    const evt = asRecord(rawEvt)
    if (!evt || evt.type !== 'tool_call') continue
    const toolName = String(evt.tool_name || '').trim()
    if (!toolName) continue
    fromStream.push({
      toolName,
      success: evt.success !== false,
      toolData: asRecord(evt.tool_data) || {},
      timestamp: parseTimestamp(evt.timestamp),
    })
  }
  if (fromStream.length > 0) return fromStream

  const steps = Array.isArray(msg.agent_steps) ? msg.agent_steps : []
  const fromSteps: NormalizedToolCall[] = []
  for (const rawStep of steps) {
    const step = asRecord(rawStep)
    if (!step) continue
    const calls = Array.isArray(step.tool_calls) ? step.tool_calls : []
    for (const rawCall of calls) {
      const call = asRecord(rawCall)
      if (!call) continue
      const target = asRecord(call.target)
      const toolName = String(target?.name || call.name || '').trim()
      if (!toolName || toolName === 'final_answer') continue
      const result = asRecord(call.result)
      const data = asRecord(result?.data) || {}
      fromSteps.push({
        toolName,
        success: result?.success !== false,
        toolData: data,
      })
    }
  }
  return fromSteps
}

/**
 * 任务136/141/A69⑦：遍历会话历史消息中的工具调用结果（generate_marketing_image、
 * submit_document_workflow、query_external_db）与 artifacts，按时间顺序提取画布产物。
 */
export function extractCanvasPayloadsFromMessages(
  messages: unknown[],
  sessionId = '',
): ExtractedCanvasHistoryItem[] {
  if (!Array.isArray(messages) || messages.length === 0) return []
  const out: ExtractedCanvasHistoryItem[] = []

  for (const rawMsg of messages) {
    const msg = asRecord(rawMsg)
    if (!msg || msg.role !== 'assistant') continue
    const msgId = String(msg.id || msg.assistant_message_id || msg.request_id || '').trim()
    const effectiveSessionId = String(sessionId || msg.session_id || '').trim()
    const msgCreatedAt = parseTimestamp(msg.created_at)
    const liveImageArtifacts = collectLiveImageArtifacts(msg.artifacts)
    const usedArtifactIndices = new Set<number>()
    const toolCalls = collectMessageToolCalls(msg)

    for (const call of toolCalls) {
      if (!call.success) continue
      const td = call.toolData
      const nested = asRecord(td.data)
      const candidates = [td, nested]
      const ts = call.timestamp || msgCreatedAt

      if (call.toolName === 'generate_marketing_image') {
        const enriched = enrichMarketingImageToolData(td, {
          sessionId: effectiveSessionId,
          messageId: msgId,
          liveImageArtifacts,
          usedArtifactIndices,
        })
        const imgPayload = buildMarketingImageCanvasPayload(enriched, {
          sessionId: effectiveSessionId,
          messageId: msgId,
          createdAt: ts,
        })
        if (!imgPayload) continue
        out.push({ payload: imgPayload })
      } else if (call.toolName === 'submit_document_workflow') {
        const workflowId = pickStr(candidates, 'workflow_id')
        const title = pickStr(candidates, 'title') || 'document workflow'
        const docType = pickStr(candidates, 'doc_type') || 'general'
        const workflowStatus = pickStr(candidates, 'status') || 'draft'
        const content = pickStr(candidates, 'content')
        const summary = pickStr(candidates, 'summary')
        const body = content || summary || title

        out.push({
          payload: {
            kind: 'text',
            title,
            data: body,
            workflowId: workflowId || undefined,
            workflowStatus,
            docType,
            createdAt: ts,
          },
          needsWorkflowHydration: Boolean(workflowId),
        })
      } else if (call.toolName === 'query_external_db') {
        const dbPayload = buildExternalDBPayload(candidates, ts)
        if (dbPayload) {
          out.push({ payload: dbPayload })
        }
      }
    }
  }

  return out
}

export interface RestoreCanvasSessionOptions {
  sessionId: string
  messages: unknown[]
  tenantId?: number | string
  canvasStore?: ReturnType<typeof useChatCanvasStore>
  fetchWorkflow?: (
    tenantId: number | string,
    id: string,
  ) => Promise<{ success: boolean; data: DocumentWorkflowDetail }>
}

/**
 * 任务136/A69⑦：根据会话历史消息重构回填当前会话的画布版本栈，
 * 并对历史中被剥离正文的文档工作流按 workflow_id 自动异步拉取最新正文与审批状态。
 */
export async function restoreCanvasFromSessionMessages(
  options: RestoreCanvasSessionOptions,
): Promise<ExtractedCanvasHistoryItem[]> {
  const sid = String(options.sessionId || '').trim()
  const canvas = options.canvasStore || useChatCanvasStore()
  const items = extractCanvasPayloadsFromMessages(options.messages, sid)
  canvas.restoreSessionVersions(
    sid,
    items.map((item) => item.payload),
  )

  const pendingWorkflowIds = Array.from(
    new Set(
      items
        .filter((item) => item.needsWorkflowHydration && item.payload.workflowId)
        .map((item) => String(item.payload.workflowId)),
    ),
  )

  if (pendingWorkflowIds.length > 0) {
    // Revoke cached approvals before asynchronous history hydration completes.
    for (const wfId of pendingWorkflowIds) {
      canvas.hydrateWorkflowContent(wfId, { workflowStatus: 'unknown' })
    }
    await Promise.all(
      pendingWorkflowIds.map(async (wfId) => {
        const item = items.find((entry) => entry.payload.workflowId === wfId)!
        const latest = await refreshWorkflowCanvasPayload(item.payload, options)
        if (canvas.activeSessionId && canvas.activeSessionId !== sid) return
        canvas.hydrateWorkflowContent(wfId, {
          data: latest.data,
          workflowStatus: latest.workflowStatus,
          title: latest.title,
        })
      }),
    )
  }

  return items
}
