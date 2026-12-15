type ImageFetchResponse = {
  ok: boolean
  status: number
  blob: () => Promise<Blob>
}

type CanvasDownloadDependencies = {
  origin?: string
  fetchImage: (url: string) => Promise<ImageFetchResponse>
  saveUrl: (url: string, filename: string) => void
  saveBlob: (blob: Blob, filename: string) => void
}

/** Local images are allowed by img-src but must not be fetched through connect-src. */
export async function downloadCanvasImage(
  url: string,
  filename: string,
  deps: CanvasDownloadDependencies,
): Promise<void> {
  const resolvedOrigin = deps.origin ?? (typeof globalThis.location?.origin === 'string' ? globalThis.location.origin : '')
  const target = new URL(url, resolvedOrigin)
  if ((target.protocol === 'blob:' && target.origin === resolvedOrigin) || url.startsWith('data:image/')) {
    deps.saveUrl(url, filename)
    return
  }
  if (target.protocol !== 'https:' && !(target.protocol === 'http:' && target.origin === resolvedOrigin)) {
    throw new Error('Unsupported image URL')
  }

  const response = await deps.fetchImage(url)
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  deps.saveBlob(await response.blob(), filename)
}
