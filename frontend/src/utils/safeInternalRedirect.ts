/**
 * 任务188/A99：站内回跳白名单（前端侧，**零依赖纯函数**）。
 *
 * 为什么单独一个文件：登录页与 API 层都要用它，而 API 层还依赖
 * `@/utils/request` 等带别名的模块——单测（tsx）解析不了 `@/`。
 * 把它抽成零依赖模块后，负对照单测可以直接 import，不必为了一个字符串
 * 校验去搭一整套模块替身。
 *
 * 规则与服务端 `secutils.ValidateSafeInternalRedirect` **完全一致**：
 * 双端都校验，任何一端被绕过时另一端仍能挡住。这里刻意不做"修正"——
 * 非法输入返回空串，调用方回落到默认页。
 */
export function sanitizeInternalRedirect(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  const value = raw.trim()
  if (!value) return ''
  // 必须是绝对站内路径（单斜杠开头）。
  if (!value.startsWith('/')) return ''
  // 协议相对 URL：`//evil.com`、`///evil.com`。
  if (value.startsWith('//')) return ''
  // 反斜杠：浏览器会把 `\` 当 `/`，`/\evil.com` 等价于 `//evil.com`。
  if (value.includes('\\')) return ''
  // 控制字符 / 换行：可截断 URL 或注入响应头。
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(value)) return ''
  // 首段出现冒号视为协议混淆（`/javascript:alert(1)`）；查询串里的冒号不受影响。
  const firstSegment = value.split(/[?#]/, 1)[0] || ''
  if (firstSegment.includes(':')) return ''
  const lowered = value.toLowerCase()
  for (const scheme of ['javascript:', 'data:', 'vbscript:', 'file:']) {
    if (lowered.includes(scheme)) return ''
  }
  return value
}
