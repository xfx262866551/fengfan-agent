import { defineStore } from 'pinia'
import { ref, computed } from 'vue'

/**
 * 画布（任务79/A69①②⑤）：对话右侧常驻面板的内容状态。
 *
 * 设计取舍：
 * - **UI 状态走前端**：画布内容是 agent 推送给用户的临时产物（出图、文稿），
 *   生命周期跟随会话，不是要长期留档的企业数据——不建后端表（任务80 的
 *   「数据存哪」按此口径：前端内存 + localStorage 记偏好）。
 * - **开关与宽度持久化**（验收④）：刷新后保持上次的开关状态。
 * - 内容本体不持久化：刷新后面板保持开/关，内容显示空态（可从消息重新打开）。
 */

export type CanvasPayloadKind = 'text' | 'webpage' | 'image'

export type CanvasPayload = {
  kind: CanvasPayloadKind
  title: string
  /** text: 正文文本；webpage: 页面 URL（iframe 渲染）；image: 图片 URL / dataURL / blobURL */
  data: string
  createdAt: number
}

export const CANVAS_PANEL_MIN_WIDTH = 360
export const CANVAS_PANEL_MAX_WIDTH = 1200
export const CANVAS_PANEL_DEFAULT_WIDTH = 460

const VISIBLE_KEY = 'chat_canvas_visible'
const WIDTH_KEY = 'chat_canvas_width'

function clampWidth(width: number): number {
  if (typeof window === 'undefined') return CANVAS_PANEL_DEFAULT_WIDTH
  const viewportCap = Math.max(CANVAS_PANEL_MIN_WIDTH, window.innerWidth - 480)
  return Math.min(
    CANVAS_PANEL_MAX_WIDTH,
    viewportCap,
    Math.max(CANVAS_PANEL_MIN_WIDTH, Math.round(width)),
  )
}

function initialWidth(): number {
  const raw = Number(localStorage.getItem(WIDTH_KEY))
  return Number.isFinite(raw) && raw > 0 ? clampWidth(raw) : CANVAS_PANEL_DEFAULT_WIDTH
}

function initialVisible(): boolean {
  // 验收④：记住用户上次的开关状态。只有用户显式操作过才恢复；
  // 从未操作过（无记录）默认关闭，不打扰首次使用。
  return localStorage.getItem(VISIBLE_KEY) === 'true'
}

export const useChatCanvasStore = defineStore('chatCanvas', () => {
  const visible = ref(initialVisible())
  const width = ref(initialWidth())
  const content = ref<CanvasPayload | null>(null)
  /** 面板收到新内容时自增，消息入口用它判断「这条消息的产物已在画布」。 */
  const contentNonce = ref(0)

  const kindLabelReady = computed(() => content.value != null)

  function setVisible(next: boolean) {
    visible.value = next
    localStorage.setItem(VISIBLE_KEY, String(next))
  }

  function open() {
    setVisible(true)
  }

  function close() {
    setVisible(false)
  }

  function toggle() {
    setVisible(!visible.value)
  }

  function setWidth(next: number) {
    width.value = clampWidth(next)
    localStorage.setItem(WIDTH_KEY, String(width.value))
  }

  /**
   * 把一段产物推到画布并打开面板。
   * 相同内容（kind+data 都一致）重复推送不重复计数。
   */
  function openWith(payload: Omit<CanvasPayload, 'createdAt'>) {
    const same =
      content.value &&
      content.value.kind === payload.kind &&
      content.value.data === payload.data &&
      content.value.title === payload.title
    if (!same) {
      content.value = { ...payload, createdAt: Date.now() }
      contentNonce.value++
    }
    open()
  }

  function clear() {
    content.value = null
  }

  return {
    visible,
    width,
    content,
    contentNonce,
    kindLabelReady,
    open,
    close,
    toggle,
    setWidth,
    openWith,
    clear,
  }
})
