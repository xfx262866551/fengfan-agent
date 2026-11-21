import {
  buildProtectedFileRequest,
  isProviderFileURL,
  resolveProtectedFileAccess,
  type ProtectedFileAccessContext,
} from './protectedFileAccess'

export interface ResolveCanvasImageOptions {
  sessionId?: string
  messageId?: string
  artifactIndex?: number
}

const blobUrlCache = new Map<string, string>()
const inflightLoads = new Map<string, Promise<string>>()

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
  const resp = await fetch(req.url, {
    method: 'GET',
    headers: req.headers,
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

  const cacheKey = trimmed
    ? `url:${trimmed}|s:${sessionId}|m:${messageId}`
    : hasArtifactIdx && sessionId && messageId
      ? `art:${sessionId}:${messageId}:${options.artifactIndex}`
      : ''

  if (!cacheKey) return ''
  const cached = blobUrlCache.get(cacheKey)
  if (cached) return cached

  const existing = inflightLoads.get(cacheKey)
  if (existing) return existing

  const task = (async (): Promise<string> => {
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
              blobUrlCache.set(cacheKey, msgScoped)
              blobUrlCache.set(`url:${trimmed}|s:|m:`, msgScoped)
              return msgScoped
            }
          } catch {
            // 回退到租户级 /files 代理
          }
        }
        try {
          const tenantScoped = await fetchProtectedBlobUrl(trimmed, { mode: 'tenant' })
          if (tenantScoped) {
            blobUrlCache.set(cacheKey, tenantScoped)
            return tenantScoped
          }
        } catch {
          // 继续尝试 artifact 下载回退
        }
      }

      // 2. 回退通过会话消息 artifact 下载端点拉取 Blob
      if (hasArtifactIdx && sessionId && messageId) {
        const { downloadArtifact } = await import('@/api/chat')
        const blob = await downloadArtifact(sessionId, messageId, options.artifactIndex!)
        if (blob) {
          const objUrl = URL.createObjectURL(blob)
          blobUrlCache.set(cacheKey, objUrl)
          return objUrl
        }
      }
      return ''
    } catch {
      return ''
    } finally {
      inflightLoads.delete(cacheKey)
    }
  })()

  inflightLoads.set(cacheKey, task)
  return task
}
