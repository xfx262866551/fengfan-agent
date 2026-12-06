/**
 * Strict external HTTP(S) URL validator & normalizer for Canvas webpage preview/export.
 * Rejects relative paths, protocol-relative URLs (//host), backslashes / Windows UNC paths,
 * and non-http(s) schemes (javascript:, data:, file:, etc.).
 */
export function normalizeSafeExternalHttpUrl(raw: string | undefined | null): string | null {
  if (!raw || typeof raw !== 'string') return null
  const trimmed = raw.trim()
  if (!/^https?:\/\//i.test(trimmed)) return null
  if (trimmed.includes('\\')) return null
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return null
    if (!parsed.hostname) return null
    return parsed.href
  } catch {
    return null
  }
}

export function isSafeExternalHttpUrl(raw: string | undefined | null): boolean {
  return normalizeSafeExternalHttpUrl(raw) !== null
}
