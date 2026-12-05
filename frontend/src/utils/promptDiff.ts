export interface PromptDiffLine {
  type: 'same' | 'add' | 'del'
  text: string
}

/**
 * Computes a line-level diff between `baseText` (old/control) and `nextText` (new/candidate).
 * Uses exact LCS up to 300 lines per side and degrades gracefully for huge prompts.
 */
export function computePromptLineDiff(baseText: string, nextText: string): PromptDiffLine[] {
  const a = (baseText || '').replace(/\r\n/g, '\n').split('\n')
  const b = (nextText || '').replace(/\r\n/g, '\n').split('\n')
  if (baseText === nextText) {
    return a.map((text) => ({ type: 'same', text }))
  }

  const m = a.length
  const n = b.length
  if (m * n > 90_000) {
    let prefix = 0
    while (prefix < m && prefix < n && a[prefix] === b[prefix]) prefix++
    let suffix = 0
    while (suffix < m - prefix && suffix < n - prefix && a[m - 1 - suffix] === b[n - 1 - suffix]) {
      suffix++
    }
    const out: PromptDiffLine[] = []
    for (let i = 0; i < prefix; i++) out.push({ type: 'same', text: a[i] })
    for (let i = prefix; i < m - suffix; i++) out.push({ type: 'del', text: a[i] })
    for (let j = prefix; j < n - suffix; j++) out.push({ type: 'add', text: b[j] })
    for (let i = m - suffix; i < m; i++) out.push({ type: 'same', text: a[i] })
    return out
  }

  const dp: Uint16Array[] = Array.from({ length: m + 1 }, () => new Uint16Array(n + 1))
  for (let i = m - 1; i >= 0; i--) {
    for (let j = n - 1; j >= 0; j--) {
      dp[i][j] = a[i] === b[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1])
    }
  }

  const out: PromptDiffLine[] = []
  let i = 0
  let j = 0
  while (i < m && j < n) {
    if (a[i] === b[j]) {
      out.push({ type: 'same', text: a[i] })
      i++
      j++
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      out.push({ type: 'del', text: a[i] })
      i++
    } else {
      out.push({ type: 'add', text: b[j] })
      j++
    }
  }
  while (i < m) out.push({ type: 'del', text: a[i++] })
  while (j < n) out.push({ type: 'add', text: b[j++] })
  return out
}
