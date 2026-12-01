// 任务186/A97（design D3 第 2 条 / 6d P1-3①）：Canvas2D 色值解析。
//
// **这是白底白点缺陷的根因修复点**：Canvas2D 的 `fillStyle` 不认 CSS 变量，
// 传 `var(--td-success-color)` 会被静默忽略（保留上一次颜色，通常变成白色/透明），
// 于是铭牌上的「工作中」圆点在白底胶囊上变成白底白点，肉眼完全看不到。
//
// 因此所有进入 `fillStyle` 的颜色必须先经过这里转成 `#rrggbb` / `rgba(...)`。
// 本文件不 import three，方便单测直接断言「不存在裸 var(-- 传给 Canvas2D」。

import type { OfficePresenceStatus } from '@/api/officeCollaboration'

/** 解析失败时的中性灰：宁可灰，不可白。 */
const FALLBACK_COLOR = '#8b96a0'

/**
 * 把 CSS 变量色值解析成 canvas 可用的具体色。
 *
 * 非 `var(...)` 输入原样返回（`#123456`、`rgba(...)`、`red` 都是合法 fillStyle）。
 */
export function resolveCssVarColor(token: string): string {
  if (!token || !token.startsWith('var(')) return token || FALLBACK_COLOR
  if (typeof window === 'undefined' || typeof document === 'undefined') return FALLBACK_COLOR
  const match = token.match(/var\((--[\w-]+)\)/)
  if (!match) return FALLBACK_COLOR
  const name = match[1] as string
  try {
    const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim()
    return value || FALLBACK_COLOR
  } catch {
    return FALLBACK_COLOR
  }
}

/** 气质 → 令牌的纯映射（不读 DOM，单测可直接断言）。 */
export function toneColorToken(tone: string): string {
  switch (tone) {
    case 'working':
      return 'var(--td-success-color)'
    case 'pending_directive':
    case 'approval':
      return 'var(--td-warning-color)'
    case 'blocked':
      return 'var(--td-error-color)'
    default:
      return 'var(--td-text-color-placeholder)'
  }
}

/**
 * 铭牌状态点该用哪个令牌（**未解析**）。
 *
 * 单独抽出来有两个原因：
 *   1. 优先级规则（离线 > 待批示 > 待验收 > 空闲 > 工作）要能被单测直接断言，
 *      而在无 DOM 的测试环境里所有令牌都会解析成同一个兜底灰，无法区分；
 *   2. 组件层偶尔需要令牌本身做 CSS 类名/主题适配，不必先解析再反查。
 *
 * 离线（`offline`）优先压过一切：人不在工位时，哪怕屏幕还留着上一个工作态，
 * 圆点也必须回落浅灰——这是任务 187 离线视觉的前置约定。
 */
export function resolveStatusDotToken(input: {
  status: OfficePresenceStatus
  pendingCount?: number
  onlineState?: 'working' | 'idle' | 'offline' | string
  tone?: string
}): string {
  if (input.onlineState === 'offline') return 'var(--td-text-color-placeholder)'
  const tone =
    input.tone ??
    (input.status === 'error'
      ? 'blocked'
      : (input.pendingCount ?? 0) > 0
        ? 'pending_directive'
        : input.status === 'idle'
          ? 'idle'
          : input.status === 'waiting_approval'
            ? 'approval'
            : 'working')
  return toneColorToken(tone)
}

/**
 * 铭牌状态点的最终色值（已解析，可直接进 fillStyle）。
 *
 * 离线（`offline`）优先压过一切：人不在工位时，哪怕屏幕还留着上一个工作态，
 * 圆点也必须回落浅灰——这是任务 187 离线视觉的前置约定。
 */
export function resolveStatusDotHex(input: {
  status: OfficePresenceStatus
  pendingCount?: number
  onlineState?: 'working' | 'idle' | 'offline' | string
  tone?: string
}): string {
  return resolveCssVarColor(resolveStatusDotToken(input))
}

/** 断言辅助：判断一个值是否仍是未解析的 CSS 变量（供单测与运行时自检用）。 */
export function isUnresolvedCssVar(value: string): boolean {
  return /^var\(/.test(value.trim())
}
