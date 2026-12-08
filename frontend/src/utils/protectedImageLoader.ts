import {
  buildProtectedFileRequest,
  fetchProtectedFile,
  isProviderFileURL,
  resolveCurrentCacheIdentity,
  resolveProtectedFileAccess,
  type ProtectedFileAccessContext,
} from './protectedFileAccess'

export interface ResolveCanvasImageOptions {
  sessionId?: string
  messageId?: string
  artifactIndex?: number
}

export interface CanvasImageTarget {
  kind?: string
  data?: string
  artifactRef?: ResolveCanvasImageOptions
}

export interface CanvasImageState {
  resolvedSrc: string
  loading: boolean
  error: boolean
}

export type CanvasImageResolver = (
  rawUrl: string | undefined | null,
  options?: ResolveCanvasImageOptions,
) => Promise<string>

const blobUrlCache = new Map<string, string>()
const inflightLoads = new Map<string, Promise<string>>()
let cacheGeneration = 0

function safeRevokeObjectUrl(url: string): void {
  if (!url || !url.startsWith('blob:')) return
  if (typeof URL !== 'undefined' && typeof URL.revokeObjectURL === 'function') {
    try {
      URL.revokeObjectURL(url)
    } catch {
      // ignore revoke errors
    }
  }
}

export function clearProtectedImageCache(): void {
  cacheGeneration++
  const urls = new Set<string>()
  for (const url of blobUrlCache.values()) {
    if (typeof url === 'string' && url.startsWith('blob:')) {
      urls.add(url)
    }
  }
  for (const u of urls) {
    safeRevokeObjectUrl(u)
  }
  blobUrlCache.clear()
  inflightLoads.clear()
}

/**
 * 判断一个字符串是否已经是浏览器 <img> 可直接加载的图片地址（无需再换取受保护 Blob）。
 */
export function isDirectDisplayImageUrl(url: string | undefined | null): boolean {
  const trimmed = String(url || '').trim()
  if (!trimmed) return false
  return (
    trimmed.startsWith('data:image/') ||
    trimmed.startsWith('blob:') ||
    trimmed.startsWith('http://') ||
    trimmed.startsWith('https://')
  )
}

async function fetchProtectedBlobUrl(
  sourceUrl: string,
  access?: ProtectedFileAccessContext,
): Promise<string> {
  const req = buildProtectedFileRequest(sourceUrl, resolveProtectedFileAccess(access))
  if (!req) return ''
  const resp = await fetchProtectedFile(req, {
    credentials: 'include',
  })
  if (!resp.ok) {
    throw new Error(`HTTP ${resp.status}`)
  }
  const blob = await resp.blob()
  return URL.createObjectURL(blob)
}

/**
 * 任务136/A68④：把营销出图的持久化引用（resource:// / local:// 或会话消息 artifact 下标）
 * 解析为浏览器 <img> 和右侧画布可直接渲染与下载的 URL（data: / blob: / http(s):）。
 */
export async function resolveCanvasImageUrl(
  rawUrl: string | undefined | null,
  options: ResolveCanvasImageOptions = {},
): Promise<string> {
  const trimmed = String(rawUrl || '').trim()
  if (isDirectDisplayImageUrl(trimmed)) {
    return trimmed
  }

  const sessionId = String(options.sessionId || '').trim()
  const messageId = String(options.messageId || '').trim()
  const hasArtifactIdx =
    typeof options.artifactIndex === 'number' &&
    Number.isInteger(options.artifactIndex) &&
    options.artifactIndex >= 0

  const { cacheScope } = resolveCurrentCacheIdentity()
  const rawKey = trimmed
    ? `url:${trimmed}|s:${sessionId}|m:${messageId}`
    : hasArtifactIdx && sessionId && messageId
      ? `art:${sessionId}:${messageId}:${options.artifactIndex}`
      : ''

  if (!rawKey) return ''
  const cacheKey = `${cacheScope}:${rawKey}`
  const cached = blobUrlCache.get(cacheKey)
  if (cached) return cached

  const existing = inflightLoads.get(cacheKey)
  if (existing) return existing

  const startGen = cacheGeneration
  const commitBlobUrl = (objUrl: string, extraKeys: string[] = []): string => {
    if (!objUrl) return ''
    if (cacheGeneration !== startGen) {
      safeRevokeObjectUrl(objUrl)
      return ''
    }
    blobUrlCache.set(cacheKey, objUrl)
    for (const k of extraKeys) {
      blobUrlCache.set(k, objUrl)
    }
    return objUrl
  }

  let task!: Promise<string>
  task = (async (): Promise<string> => {
    try {
      // 1. 若有 provider:// 或 resource:// 存储引用，优先通过受保护文件代理拉取
      if (trimmed && isProviderFileURL(trimmed)) {
        if (sessionId && messageId) {
          try {
            const msgScoped = await fetchProtectedBlobUrl(trimmed, {
              mode: 'message',
              sessionId,
              messageId,
            })
            if (msgScoped) {
              return commitBlobUrl(msgScoped, [`${cacheScope}:url:${trimmed}|s:|m:`])
            }
          } catch {
            // 回退到租户级 /files 代理
          }
          if (cacheGeneration !== startGen) return ''
        }
        try {
          const tenantScoped = await fetchProtectedBlobUrl(trimmed, { mode: 'tenant' })
          if (tenantScoped) {
            return commitBlobUrl(tenantScoped)
          }
        } catch {
          // 继续尝试 artifact 下载回退
        }
        if (cacheGeneration !== startGen) return ''
      }

      // 2. 回退通过会话消息 artifact 下载端点拉取 Blob
      if (hasArtifactIdx && sessionId && messageId) {
        const { downloadArtifact } = await import('@/api/chat')
        const blob = await downloadArtifact(sessionId, messageId, options.artifactIndex!)
        if (blob) {
          if (cacheGeneration !== startGen) return ''
          const objUrl = URL.createObjectURL(blob)
          return commitBlobUrl(objUrl)
        }
      }
      return ''
    } catch {
      return ''
    } finally {
      if (inflightLoads.get(cacheKey) === task) {
        inflightLoads.delete(cacheKey)
      }
    }
  })()

  inflightLoads.set(cacheKey, task)
  return task
}

function hasUsableArtifactRef(ref?: ResolveCanvasImageOptions): boolean {
  if (!ref) return false
  return Boolean(
    String(ref.sessionId || '').trim() &&
      String(ref.messageId || '').trim() &&
      typeof ref.artifactIndex === 'number' &&
      Number.isInteger(ref.artifactIndex) &&
      ref.artifactIndex >= 0,
  )
}

/**
 * 任务141：根据画布当前是否可见，构造传给 `createCanvasImageLoader` 的目标。
 * 当 `!visible`（或当前不是图片产物）时返回 `null`，避免隐藏态 `<CanvasPanel>` 后台白拉受保护图片。
 */
export function buildCanvasImageTarget(
  visible: boolean,
  content:
    | {
        kind?: string
        data?: string
        artifactRef?: ResolveCanvasImageOptions
      }
    | null
    | undefined,
  activeSessionId?: string,
): CanvasImageTarget | null {
  if (!visible || !content || content.kind !== 'image') {
    return null
  }
  const sessionId =
    (typeof content.artifactRef?.sessionId === 'string' && content.artifactRef.sessionId) ||
    (typeof activeSessionId === 'string' && activeSessionId) ||
    undefined
  const messageId =
    typeof content.artifactRef?.messageId === 'string' && content.artifactRef.messageId
      ? content.artifactRef.messageId
      : undefined
  const artifactIndex =
    typeof content.artifactRef?.artifactIndex === 'number' &&
    Number.isInteger(content.artifactRef.artifactIndex) &&
    content.artifactRef.artifactIndex >= 0
      ? content.artifactRef.artifactIndex
      : undefined

  return {
    kind: 'image',
    data: content.data ? String(content.data) : '',
    ...(sessionId || messageId || artifactIndex !== undefined
      ? {
          artifactRef: {
            ...(sessionId ? { sessionId } : {}),
            ...(messageId ? { messageId } : {}),
            ...(artifactIndex !== undefined ? { artifactIndex } : {}),
          },
        }
      : {}),
  }
}

/**
 * 画布图片加载控制器：提供递增 seq 竞态保护、artifactRef 透传、以及解析失败 / <img> 报错时的
 * loading 终止与错误态切换，抽离为纯 TS 便于节点单测直接验证。
 */
export function createCanvasImageLoader(
  resolver: CanvasImageResolver = resolveCanvasImageUrl,
  onStateChange?: (state: CanvasImageState) => void,
) {
  let requestSeq = 0
  let state: CanvasImageState = {
    resolvedSrc: '',
    loading: false,
    error: false,
  }

  const updateState = (next: CanvasImageState): CanvasImageState => {
    state = next
    onStateChange?.(state)
    return state
  }

  async function load(target: CanvasImageTarget | null | undefined): Promise<CanvasImageState> {
    const seq = ++requestSeq
    if (!target || target.kind !== 'image') {
      return updateState({ resolvedSrc: '', loading: false, error: false })
    }

    const raw = String(target.data || '').trim()
    const artifactRef = target.artifactRef
    if (!raw && !hasUsableArtifactRef(artifactRef)) {
      return updateState({ resolvedSrc: '', loading: false, error: true })
    }

    if (isDirectDisplayImageUrl(raw)) {
      if (state.resolvedSrc === raw && !state.error) {
        return state
      }
      return updateState({ resolvedSrc: raw, loading: true, error: false })
    }

    updateState({ resolvedSrc: '', loading: true, error: false })
    let resolved = ''
    try {
      resolved = String((await resolver(raw, artifactRef)) || '').trim()
    } catch {
      resolved = ''
    }

    if (seq !== requestSeq) {
      return state
    }
    if (!resolved) {
      return updateState({ resolvedSrc: '', loading: false, error: true })
    }
    return updateState({ resolvedSrc: resolved, loading: true, error: false })
  }

  function markLoaded(seq = requestSeq): CanvasImageState {
    if (seq !== requestSeq || !state.resolvedSrc) {
      return state
    }
    return updateState({ ...state, loading: false, error: false })
  }

  function markError(seq = requestSeq): CanvasImageState {
    if (seq !== requestSeq) {
      return state
    }
    return updateState({ resolvedSrc: '', loading: false, error: true })
  }

  return {
    load,
    markLoaded,
    markError,
    getState: (): CanvasImageState => state,
    currentSeq: (): number => requestSeq,
  }
}
