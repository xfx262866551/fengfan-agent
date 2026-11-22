import { useChatCanvasStore, type CanvasDataView, type CanvasPayload } from '../stores/chatCanvas'
import type { DocumentWorkflowDetail } from '../api/document-workflow'

export interface ExtractedCanvasHistoryItem {
  payload: Omit<CanvasPayload, 'createdAt'> & { createdAt?: number }
  needsWorkflowHydration?: boolean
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
    if (v !== undefined && v !== null && v !== '') return v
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

function buildExternalDBPayload(
  candidates: Array<AnyRecord | null | undefined>,
  createdAt?: number,
): (Omit<CanvasPayload, 'createdAt'> & { createdAt?: number }) | null {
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
  const title =
    pickStr(candidates, 'title') ||
    (question ? `数据中台查询：${question.slice(0, 28)}` : '数据中台查询')

  let md = ''
  if (dataView.columns?.length) {
    md += `| ${dataView.columns.join(' | ')} |\n`
    md += `| ${dataView.columns.map(() => '---').join(' | ')} |\n`
    for (const row of dataView.rows || []) {
      md += `| ${row.join(' | ')} |\n`
    }
  }
  const dataSource = dataView.dataSourceName ? `\n\n数据源：${dataView.dataSourceName}` : ''
  const tables = dataView.tables?.length ? `\n\n命中白名单表：${dataView.tables.join(', ')}` : ''
  const digest = dataView.sqlDigest ? `\n\nSQL 审计指纹：\`${dataView.sqlDigest}\`` : ''
  const provenance = `${dataSource}${tables}${digest}`

  return {
    kind: 'text',
    title,
    data: (md || pickStr(candidates, 'summary') || '（空结果）') + provenance,
    dataView,
    createdAt,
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
    if (!evt.tool_data || typeof evt.tool_data !== 'object') {
      evt.tool_data = {}
    }
    fromStream.push({
      toolName,
      success: evt.success !== false,
      toolData: evt.tool_data as AnyRecord,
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
 * 任务136/A69⑦：遍历会话历史消息中的工具调用结果（generate_marketing_image、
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
    const msgId = String(msg.id || msg.request_id || '').trim()
    const effectiveSessionId = String(sessionId || msg.session_id || '').trim()
    const msgCreatedAt = parseTimestamp(msg.created_at)
    const rawArtifacts = Array.isArray(msg.artifacts) ? msg.artifacts : []
    const liveImageArtifacts: Array<{ index: number; record: AnyRecord }> = []

    for (let idx = 0; idx < rawArtifacts.length; idx++) {
      const art = asRecord(rawArtifacts[idx])
      if (!art || art.deleted_at) continue
      const artIndex = typeof art.index === 'number' ? art.index : idx
      if (isImageArtifact(art)) {
        liveImageArtifacts.push({ index: artIndex, record: art })
      }
    }

    let consumedImageArtCursor = 0
    const toolCalls = collectMessageToolCalls(msg)

    for (const call of toolCalls) {
      if (!call.success) continue
      const td = call.toolData
      const nested = asRecord(td.data)
      const candidates = [td, nested]
      const ts = call.timestamp || msgCreatedAt

      if (call.toolName === 'generate_marketing_image') {
        let imgSrc = pickStr(candidates, 'image_data_uri') || pickStr(candidates, 'image_url')
        let matchedArtifact: { index: number; record: AnyRecord } | undefined
        const fileNameHint = pickStr(candidates, 'artifact_file_name')
        const sourcePathHint = pickStr(candidates, 'artifact_source_path')

        if (fileNameHint || sourcePathHint) {
          matchedArtifact = liveImageArtifacts.find(
            (item) =>
              (fileNameHint && String(item.record.file_name || '') === fileNameHint) ||
              (sourcePathHint && String(item.record.source_path || '') === sourcePathHint),
          )
        }
        if (!matchedArtifact && consumedImageArtCursor < liveImageArtifacts.length) {
          matchedArtifact = liveImageArtifacts[consumedImageArtCursor]
          consumedImageArtCursor++
        } else if (matchedArtifact) {
          consumedImageArtCursor++
        }

        if (matchedArtifact) {
          const artUrl = String(
            matchedArtifact.record.url || matchedArtifact.record.handle || '',
          ).trim()
          if (!imgSrc && artUrl) {
            imgSrc = artUrl
          }
          if (!td.image_url && artUrl) td.image_url = artUrl
          if (td.artifact_index === undefined) td.artifact_index = matchedArtifact.index
        }
        if (effectiveSessionId && !td.session_id) td.session_id = effectiveSessionId
        if (msgId && !td.message_id) td.message_id = msgId

        const artifactIndex =
          typeof td.artifact_index === 'number' &&
          Number.isInteger(td.artifact_index) &&
          td.artifact_index >= 0
            ? td.artifact_index
            : matchedArtifact?.index
        const refSessionId = pickStr([td], 'session_id') || effectiveSessionId
        const refMsgId = pickStr([td], 'message_id') || msgId
        const hasArtifactRef = Boolean(refSessionId && refMsgId && artifactIndex !== undefined)

        if (!imgSrc && !hasArtifactRef) continue
        const title =
          [
            pickStr(candidates, 'model'),
            pickStr(candidates, 'size'),
            pickStr(candidates, 'ratio'),
          ]
            .filter(Boolean)
            .join(' · ') || 'marketing image'
        const artifactRef =
          refSessionId || refMsgId || artifactIndex !== undefined
            ? {
                ...(refSessionId ? { sessionId: refSessionId } : {}),
                ...(refMsgId ? { messageId: refMsgId } : {}),
                ...(artifactIndex !== undefined ? { artifactIndex } : {}),
              }
            : undefined
        out.push({
          payload: {
            kind: 'image',
            title,
            data: imgSrc,
            createdAt: ts,
            ...(artifactRef ? { artifactRef } : {}),
          },
        })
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
          needsWorkflowHydration: !content && Boolean(workflowId),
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
    const fetcher =
      options.fetchWorkflow ||
      (await import('../api/document-workflow')).getDocumentWorkflow
    const tenantId = options.tenantId || 1
    await Promise.all(
      pendingWorkflowIds.map(async (wfId) => {
        try {
          const res = await fetcher(tenantId, wfId)
          if (canvas.activeSessionId && canvas.activeSessionId !== sid) return
          const detail = res?.data
          const versions = Array.isArray(detail?.versions) ? detail.versions : []
          const latestBody =
            versions.length > 0 && typeof versions[0]?.content === 'string'
              ? versions[0].content
              : ''
          const latestStatus = detail?.workflow?.status
          const latestTitle = detail?.workflow?.title
          if (latestBody || latestStatus) {
            canvas.hydrateWorkflowContent(wfId, {
              data: latestBody || undefined,
              workflowStatus: latestStatus || undefined,
              title: latestTitle || undefined,
            })
          }
        } catch {
          // 单个工作流拉取失败不阻塞画布其余历史版本
        }
      }),
    )
  }

  return items
}
