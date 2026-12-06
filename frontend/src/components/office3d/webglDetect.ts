/**
 * 轻量零依赖 WebGL 可用性探测（任务203/R5-#25）：
 * 独立于重型 3D 场景文件导出，避免等距陶土舞台动态加载时把未使用的旧版 OfficeScene 树打入生产分包。
 * 探测完成后立即调用 loseContext() 归还浏览器上下文名额。
 */
export function isWebGLAvailable(): boolean {
  try {
    const canvas = document.createElement('canvas')
    const context =
      canvas.getContext('webgl2') ||
      canvas.getContext('webgl') ||
      canvas.getContext('experimental-webgl')
    if (!context) return false
    const lose = (context as WebGLRenderingContext).getExtension('WEBGL_lose_context')
    lose?.loseContext()
    return true
  } catch {
    return false
  }
}
