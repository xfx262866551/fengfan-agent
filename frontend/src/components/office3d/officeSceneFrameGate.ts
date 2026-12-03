/**
 * 任务193/A104 返工 P1-2：办公室 3D 渲染的**帧门控**。
 *
 * 为什么单独一个模块：暂停语义（"暂停期间一帧都不画"与"恢复后不跳帧"）是
 * 纯逻辑，不需要 WebGL 就能断言。`OfficeScene` 只负责把 three 的 renderer
 * 与 clock 接上来，判断交给这里，于是单测能在 Node 里跑。
 *
 * 两条不变量：
 *   1. 暂停期间 `shouldRender()` 恒为 false —— 调用方据此**跳过** renderer.render；
 *      RAF 链仍继续（不重建、不释放），所以恢复时不用重新初始化上下文。
 *   2. 恢复后的**第一帧**只重置时钟基准、不推进动画（`beginFrame` 返回
 *      resetOnly=true），动画不会因为暂停时长而瞬间跳几十秒。
 */

export interface FrameGate {
  /** 进入/退出暂停。传相同值无副作用。 */
  setPaused(paused: boolean): void
  /** 当前是否暂停。 */
  isPaused(): boolean
  /**
   * 每帧开头调用。返回 false 表示本帧什么都不该做（暂停中）；
   * 返回 { render: true, resetOnly: true } 表示这是恢复后的第一帧——
   * 调用方应当只重置时钟基准、不推进动画也不绘制，下一帧才正常。
   */
  beginFrame(): { render: boolean; resetOnly: boolean }
}

/**
 * @param now 取当前时间戳（毫秒）。测试可注入假时钟。
 */
export function createFrameGate(now: () => number = () => performance.now()): FrameGate {
  let paused = false
  /** 恢复后是否还需要吃掉一帧作为时钟基准。 */
  let pendingReset = false

  return {
    setPaused(next: boolean) {
      if (paused === next) return
      paused = next
      if (!paused) pendingReset = true
    },
    isPaused() {
      return paused
    },
    beginFrame() {
      if (paused) return { render: false, resetOnly: false }
      if (pendingReset) {
        pendingReset = false
        // 记一次时间但不下发渲染：下一帧的 delta 才是真实间隔。
        void now()
        return { render: false, resetOnly: true }
      }
      return { render: true, resetOnly: false }
    },
  }
}
