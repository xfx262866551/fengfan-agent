/**
 * Safely highlight query keywords inside a plain-text string by wrapping
 * matches in <mark> tags. The input text is HTML-escaped first so the output
 * is safe to bind with v-html.
 *
 * Extracted from the legacy KnowledgeSearch.vue so it can be reused by the
 * global command palette and KB-scoped search bar.
 */
export function escapeHtml(str: string): string {
  return (str || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#039;')
}

export function highlightRegex(text: string, pattern: string): string {
  const src = text || ''
  const p = (pattern || '').trim()
  const escaped = escapeHtml(src)
  if (!p || p.length > 256) return escaped
  try {
    const re = new RegExp(p, 'gi')
    let result = ''
    let lastIndex = 0
    let matches = 0
    for (const match of src.matchAll(re)) {
      if (!match[0] || ++matches > 200) break
      const idx = match.index ?? 0
      result += escapeHtml(src.slice(lastIndex, idx))
      result += `<mark class="search-highlight">${escapeHtml(match[0])}</mark>`
      lastIndex = idx + match[0].length
    }
    result += escapeHtml(src.slice(lastIndex))
    return result
  } catch {
    return escaped
  }
}

export function highlightText(text: string, query: string): string {
  const src = text || ''
  const q = (query || '').trim()
  if (!q) return escapeHtml(src)
  const keywords = Array.from(new Set(q.split(/\s+/).filter(Boolean)))
    .sort((a, b) => b.length - a.length)
  if (!keywords.length) return escapeHtml(src)
  // Match all keywords in a single pass against plain text so keywords like
  // "mark" or "class" never corrupt previously inserted <mark> tags.
  const combined = new RegExp(
    keywords.map((kw) => kw.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|'),
    'gi',
  )
  let result = ''
  let lastIndex = 0
  for (const match of src.matchAll(combined)) {
    if (!match[0]) continue
    const idx = match.index ?? 0
    result += escapeHtml(src.slice(lastIndex, idx))
    result += `<mark class="search-highlight">${escapeHtml(match[0])}</mark>`
    lastIndex = idx + match[0].length
  }
  result += escapeHtml(src.slice(lastIndex))
  return result
}
