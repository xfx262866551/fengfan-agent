import { defineStore } from 'pinia'
import { ref, computed } from 'vue'

/**
 * 画布（任务79/A69①②⑤）：对话右侧常驻面板的内容状态。
 *
 * 设计取舍：
 * - **UI 状态走前端**：画布内容是 agent 推送给用户的临时产物（出图、文稿），
 *   生命周期跟随会话，不是要长期留档的企业数据——不建后端表（任务80 的
 *   「数据存哪」按此口径：前端内存 + localStorage 记偏好）。
 * - **开关与宽度持久化**（验收④）：刷新后保持上次的开关状态。
 * - 内容本体不持久化：刷新后面板保持开/关，内容显示空态（可从消息重新打开）。
 */

export type CanvasPayloadKind = 'text' | 'webpage' | 'image'

/** 任务125/A69：数据中台问数结果（query_external_db）的画布透视表载荷。 */
export type CanvasDataView = {
  dataSourceName?: string
  tables?: string[]
  sqlDigest?: string
  columns?: string[]
  rows?: string[][]
  rowCount?: number
  truncated?: boolean
}

export type CanvasArtifactRef = {
  sessionId?: string
  messageId?: string
  artifactIndex?: number
}

export type CanvasPayload = {
  kind: CanvasPayloadKind
  title: string
  /** text: 正文文本；webpage: 页面 URL（iframe 渲染）；image: 图片 URL / dataURL / blobURL */
  data: string
  createdAt: number
  /** 任务122：关联文档工作流元数据，用于画布内一键提交领导审批与状态显示。 */
  workflowId?: string
  workflowStatus?: string
  docType?: string
  /** 任务125：数据中台问数透视表（kind='text' 时可与 data=Markdown 共存）。 */
  dataView?: CanvasDataView
  /** 受保护图片 / 会话产物解析所需的消息上下文索引。 */
  artifactRef?: CanvasArtifactRef
}

/**
 * 画布版本（任务80/A69③④⑥）。每次推送新内容追加一个版本。
 * 超过 maxVersions 时**清理最旧版本的内容**（data 置空），元数据永久保留——
 * 用户问「我之前那个版本呢」时能给出明确回答，而不是凭空消失。
 */
export type CanvasVersion = {
  id: string
  kind: CanvasPayloadKind
  title: string
  /** 清理后为空串；contentCleared=true 表示内容已被回收，只剩元数据。 */
  data: string
  createdAt: number
  contentCleared: boolean
  workflowId?: string
  workflowStatus?: string
  docType?: string
  dataView?: CanvasDataView
  artifactRef?: CanvasArtifactRef
}

export const CANVAS_MAX_VERSIONS = 10

// 任务126/A69：画布清洗与门禁判定在 utils/canvasGate（纯函数），
// 这里重新导出以保持既有调用面（组件只从 store 取）。
import {
  isWorkflowCanvasPayload,
  isWorkflowDownloadBlocked,
  stripKbTags,
} from '../utils/canvasGate'
export { isWorkflowCanvasPayload, isWorkflowDownloadBlocked, stripKbTags }

export const CANVAS_PANEL_MIN_WIDTH = 360
export const CANVAS_PANEL_MAX_WIDTH = 1200
export const CANVAS_PANEL_DEFAULT_WIDTH = 460

const VISIBLE_KEY = 'chat_canvas_visible'
const WIDTH_KEY = 'chat_canvas_width'
const REVISIONS_KEY_PREFIX = 'weknora_canvas_revisions:'
const REVISIONS_INDEX_KEY = 'weknora_canvas_revisions_idx'
const MAX_REVISION_SESSIONS = 20

type PersistedCanvasRevision = {
  kind: CanvasPayloadKind
  title: string
  data: string
  createdAt: number
  workflowId?: string
  workflowStatus?: string
  docType?: string
}

function readPersistedRevisions(sessionId: string): PersistedCanvasRevision[] {
  if (!sessionId || typeof localStorage === 'undefined') return []
  try {
    const raw = localStorage.getItem(`${REVISIONS_KEY_PREFIX}${sessionId}`)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

function writePersistedRevisions(sessionId: string, items: PersistedCanvasRevision[]) {
  if (!sessionId || typeof localStorage === 'undefined') return
  try {
    const trimmed = items.slice(-CANVAS_MAX_VERSIONS)
    localStorage.setItem(`${REVISIONS_KEY_PREFIX}${sessionId}`, JSON.stringify(trimmed))
    const idxRaw = localStorage.getItem(REVISIONS_INDEX_KEY)
    const idx: string[] = idxRaw ? JSON.parse(idxRaw) : []
    const nextIdx = [...idx.filter((id) => id !== sessionId), sessionId]
    while (nextIdx.length > MAX_REVISION_SESSIONS) {
      const evicted = nextIdx.shift()
      if (evicted) localStorage.removeItem(`${REVISIONS_KEY_PREFIX}${evicted}`)
    }
    localStorage.setItem(REVISIONS_INDEX_KEY, JSON.stringify(nextIdx))
  } catch {
    // ignore storage quota errors
  }
}

function clampWidth(width: number): number {
  if (typeof window === 'undefined') return CANVAS_PANEL_DEFAULT_WIDTH
  const viewportCap = Math.max(CANVAS_PANEL_MIN_WIDTH, window.innerWidth - 480)
  return Math.min(
    CANVAS_PANEL_MAX_WIDTH,
    viewportCap,
    Math.max(CANVAS_PANEL_MIN_WIDTH, Math.round(width)),
  )
}

function initialWidth(): number {
  const raw = Number(localStorage.getItem(WIDTH_KEY))
  return Number.isFinite(raw) && raw > 0 ? clampWidth(raw) : CANVAS_PANEL_DEFAULT_WIDTH
}

function initialVisible(): boolean {
  // 验收④：记住用户上次的开关状态。只有用户显式操作过才恢复；
  // 从未操作过（无记录）默认关闭，不打扰首次使用。
  return localStorage.getItem(VISIBLE_KEY) === 'true'
}

export const useChatCanvasStore = defineStore('chatCanvas', () => {
  const visible = ref(initialVisible())
  const width = ref(initialWidth())
  const content = ref<CanvasPayload | null>(null)
  /** 当前画布绑定的会话 ID（任务136/A69⑦：按会话隔离与回放）。 */
  const activeSessionId = ref<string>('')
  /** 面板收到新内容时自增，消息入口用它判断「这条消息的产物已在画布」。 */
  const contentNonce = ref(0)
  /** 版本历史（任务80）：最新在末尾。超过 CANVAS_MAX_VERSIONS 清最旧内容。 */
  const versions = ref<CanvasVersion[]>([])
  /** 当前展示的版本 id；null = 最新内容（未在回看历史）。 */
  const currentVersionId = ref<string | null>(null)
  /**
   * 「继续改」请求计数（任务81/A70）：画布按钮点击后自增，
   * 对话页 watch 到就在输入框预填改图提示（图生图由 agent 用
   * reference_image="last" 接住）。
   */
  const editRequest = ref(0)
  let versionSeq = 0

  const kindLabelReady = computed(() => content.value != null)
  /** 供 UI 判定是否显示版本栏。 */
  const hasVersions = computed(() => versions.value.length > 0)

  function setVisible(next: boolean) {
    visible.value = next
    localStorage.setItem(VISIBLE_KEY, String(next))
  }

  function open() {
    setVisible(true)
  }

  function close() {
    setVisible(false)
  }

  function toggle() {
    setVisible(!visible.value)
  }

  function setWidth(next: number) {
    width.value = clampWidth(next)
    localStorage.setItem(WIDTH_KEY, String(width.value))
  }

  /**
   * 把一段产物推到画布并打开面板。
   * 相同内容（kind+data 都一致）重复推送不重复计数、不产生新版本。
   */
  function openWith(payload: Omit<CanvasPayload, 'createdAt'>) {
    if (payload.kind === 'text' && payload.data.includes('<kb')) {
      payload = { ...payload, data: stripKbTags(payload.data) }
    }
    const incomingSid = String(payload.artifactRef?.sessionId || '').trim()
    if (incomingSid) {
      activeSessionId.value = incomingSid
    }
    const sameArtifactRef =
      content.value?.artifactRef?.sessionId === payload.artifactRef?.sessionId &&
      content.value?.artifactRef?.messageId === payload.artifactRef?.messageId &&
      content.value?.artifactRef?.artifactIndex === payload.artifactRef?.artifactIndex
    const same =
      content.value &&
      content.value.kind === payload.kind &&
      content.value.data === payload.data &&
      content.value.title === payload.title &&
      content.value.workflowId === payload.workflowId &&
      content.value.workflowStatus === payload.workflowStatus &&
      content.value.dataView === payload.dataView &&
      sameArtifactRef
    if (!same) {
      content.value = { ...payload, createdAt: Date.now() }
      contentNonce.value++
      pushVersion(payload)
    }
    open()
  }

  /**
   * 任务80/A69③④⑥：追加版本并在超限时回收最旧版本的内容。
   * 回收只清 data（blob），元数据（id/kind/title/时间）永久保留——
   * 「这里有第 11 个版本，内容已清理」必须可解释，不能凭空消失。
   */
  function pushVersion(payload: Omit<CanvasPayload, 'createdAt'>) {
    versionSeq += 1
    versions.value.push({
      id: `v${versionSeq}`,
      kind: payload.kind,
      title: payload.title,
      data: payload.data,
      createdAt: Date.now(),
      contentCleared: false,
      workflowId: payload.workflowId,
      workflowStatus: payload.workflowStatus,
      docType: payload.docType,
      dataView: payload.dataView,
      artifactRef: payload.artifactRef,
    })
    currentVersionId.value = `v${versionSeq}`
    let active = versions.value.filter((v) => !v.contentCleared).length
    for (const v of versions.value) {
      if (active <= CANVAS_MAX_VERSIONS) break
      if (v.contentCleared) continue
      v.data = ''
      v.dataView = undefined
      v.contentCleared = true
      active -= 1
    }
  }

  /**
   * 切换到历史版本：画布立即展示该版本内容（验收④ 不刷新即更新）。
   * 切换本身不产生新版本——回看不是改写。已清理内容的版本不可切换。
   */
  function switchVersion(id: string) {
    const v = versions.value.find((item) => item.id === id)
    if (!v || v.contentCleared) return
    content.value = {
      kind: v.kind,
      title: v.title,
      data: v.data,
      createdAt: v.createdAt,
      workflowId: v.workflowId,
      workflowStatus: v.workflowStatus,
      docType: v.docType,
      dataView: v.dataView,
      artifactRef: v.artifactRef,
    }
    currentVersionId.value = id
    contentNonce.value++
  }

  /** 回到最新版本（退出历史回看）。 */
  function switchToLatest() {
    const active = versions.value.filter((v) => !v.contentCleared)
    const latest = active[active.length - 1]
    if (latest) switchVersion(latest.id)
  }

  function clear() {
    content.value = null
    versions.value = []
    currentVersionId.value = ''
    activeSessionId.value = ''
    visible.value = false
    try {
      const toRemove: string[] = []
      for (let i = 0; i < localStorage.length; i += 1) {
        const k = localStorage.key(i)
        if (k && k.startsWith('weknora_canvas_revisions:')) {
          toRemove.push(k)
        }
      }
      for (const k of toRemove) {
        localStorage.removeItem(k)
      }
    } catch {
      // Ignore storage access failures in restricted environments.
    }
  }

  /**
   * 任务136/A69⑦：切换会话或进入新对话时，立即清空上一会话残留的画布内容与版本栈，
   * 严禁跨会话串画面。
   */
  function resetForSession(sessionId = '') {
    activeSessionId.value = String(sessionId || '')
    // 切换会话或进入空会话时先收起画布，避免残留「画布还是空的」占位栏；
    // 若历史消息含产物，随后由 restoreSessionVersions 自动展开。
    visible.value = false
    content.value = null
    versions.value = []
    currentVersionId.value = null
    versionSeq = 0
    contentNonce.value++
  }

  /**
   * 任务136/141/A69⑦：当历史会话消息加载完成时，按时间顺序把本会话的历史产物
   * （营销图片、公文/周报草稿、数据中台问数透视表）重构回填到画布版本栈。
   * 有产物自动展开右侧画布，无产物自动收起空白画布——且不篡改 localStorage 中用户手动开关记录。
   */
  function restoreSessionVersions(
    sessionId: string,
    payloads: Array<Omit<CanvasPayload, 'createdAt'> & { createdAt?: number }>,
  ) {
    resetForSession(sessionId)
    const persistedRevisions = readPersistedRevisions(sessionId)
    const mergedPayloads: Array<Omit<CanvasPayload, 'createdAt'> & { createdAt?: number }> = [
      ...(Array.isArray(payloads) ? payloads : []),
      ...persistedRevisions,
    ]
    if (mergedPayloads.length === 0) {
      visible.value = false
      return
    }
    const baseNow = Date.now()
    for (let i = 0; i < mergedPayloads.length; i++) {
      let item = mergedPayloads[i]
      if (item.kind === 'text' && item.data.includes('<kb')) {
        item = { ...item, data: stripKbTags(item.data) }
      }
      const ts = typeof item.createdAt === 'number' && item.createdAt > 0
        ? item.createdAt
        : baseNow - (mergedPayloads.length - i) * 1000
      versionSeq += 1
      versions.value.push({
        id: `v${versionSeq}`,
        kind: item.kind,
        title: item.title,
        data: item.data,
        createdAt: ts,
        contentCleared: false,
        workflowId: item.workflowId,
        workflowStatus: item.workflowStatus,
        docType: item.docType,
        dataView: item.dataView,
        artifactRef: item.artifactRef,
      })
    }
    let active = versions.value.filter((v) => !v.contentCleared).length
    for (const v of versions.value) {
      if (active <= CANVAS_MAX_VERSIONS) break
      if (v.contentCleared) continue
      v.data = ''
      v.dataView = undefined
      v.contentCleared = true
      active -= 1
    }
    const activeVersions = versions.value.filter((v) => !v.contentCleared)
    const latest = activeVersions[activeVersions.length - 1]
    if (latest) {
      currentVersionId.value = latest.id
      content.value = {
        kind: latest.kind,
        title: latest.title,
        data: latest.data,
        createdAt: latest.createdAt,
        workflowId: latest.workflowId,
        workflowStatus: latest.workflowStatus,
        docType: latest.docType,
        dataView: latest.dataView,
        artifactRef: latest.artifactRef,
      }
      visible.value = true
      contentNonce.value++
    } else {
      visible.value = false
    }
  }

  /**
   * 任务136/A69⑦：历史会话中 submit_document_workflow 的 content 在落库时被剥离，
   * 按 workflow_id 异步拉取最新完整正文与审批状态后，原地回填对应版本与当前画布。
   */
  function hydrateWorkflowContent(
    workflowId: string,
    patch: { data?: string; workflowStatus?: string; title?: string },
  ) {
    if (!workflowId) return
    const cleanData =
      typeof patch.data === 'string' && patch.data.includes('<kb')
        ? stripKbTags(patch.data)
        : patch.data
    for (const v of versions.value) {
      if (v.contentCleared || v.workflowId !== workflowId) continue
      if (typeof cleanData === 'string' && cleanData.trim()) {
        v.data = cleanData
      }
      if (typeof patch.workflowStatus === 'string' && patch.workflowStatus.trim()) {
        v.workflowStatus = patch.workflowStatus
      }
      if (typeof patch.title === 'string' && patch.title.trim()) {
        v.title = patch.title
      }
    }
    if (content.value && content.value.workflowId === workflowId) {
      content.value = {
        ...content.value,
        data: typeof cleanData === 'string' && cleanData.trim() ? cleanData : content.value.data,
        workflowStatus:
          typeof patch.workflowStatus === 'string' && patch.workflowStatus.trim()
            ? patch.workflowStatus
            : content.value.workflowStatus,
        title:
          typeof patch.title === 'string' && patch.title.trim()
            ? patch.title
            : content.value.title,
      }
      contentNonce.value++
    }
  }

  /**
   * 任务223/P1-02：保存画布在线修订的新版本，并写入会话级本地持久化，
   * 确保未走消息流的在线修订在页面刷新或切回会话后不丢失。
   */
  function saveManualRevision(payload: Omit<CanvasPayload, 'createdAt'>) {
    openWith(payload)
    const sid = activeSessionId.value
    if (sid && payload.kind === 'text') {
      const existing = readPersistedRevisions(sid)
      existing.push({
        kind: payload.kind,
        title: payload.title,
        data: payload.data,
        createdAt: Date.now(),
        workflowId: payload.workflowId,
        workflowStatus: payload.workflowStatus,
        docType: payload.docType,
      })
      writePersistedRevisions(sid, existing)
    }
  }

  /** 任务122/A69：同步当前画布文本产物的工作流 ID 与审批状态。 */
  function updateWorkflowMeta(workflowId: string, workflowStatus: string) {
    if (content.value) {
      content.value = {
        ...content.value,
        workflowId,
        workflowStatus,
      }
    }
    const target = versions.value.find(
      (item) => !item.contentCleared && (item.id === currentVersionId.value || (workflowId && item.workflowId === workflowId)),
    )
    if (target) {
      target.workflowId = workflowId
      target.workflowStatus = workflowStatus
    }
    const sid = activeSessionId.value
    if (sid) {
      const existing = readPersistedRevisions(sid)
      if (existing.length > 0) {
        const last = existing[existing.length - 1]
        if (last && (!last.workflowId || last.workflowId === workflowId)) {
          last.workflowId = workflowId
          last.workflowStatus = workflowStatus
          writePersistedRevisions(sid, existing)
        }
      }
    }
  }

  /** 任务81/A70：画布「继续改」→ 请求对话页把改图提示填进输入框。 */
  function requestEdit() {
    editRequest.value++
  }

  return {
    visible,
    width,
    content,
    activeSessionId,
    contentNonce,
    kindLabelReady,
    versions,
    currentVersionId,
    hasVersions,
    editRequest,
    open,
    close,
    toggle,
    setWidth,
    openWith,
    switchVersion,
    switchToLatest,
    clear,
    resetForSession,
    restoreSessionVersions,
    hydrateWorkflowContent,
    saveManualRevision,
    updateWorkflowMeta,
    requestEdit,
  }
})
