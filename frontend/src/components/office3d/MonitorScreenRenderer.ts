/**
 * 任务182/A93（design D7 第 3 条）：工位上的动态 CanvasTexture 显示器看板。
 *
 * 参考图里每台超宽屏都在放不同的东西：有人在跑工作看板（深海蓝底 + 大字状态），
 * 有人空闲在放咖啡/雨声钢琴/拼图这类轻松卡片。我们把这套「屏幕内容」做成
 * 每台显示器一张独立 HTMLCanvasElement -> THREE.CanvasTexture：
 *
 *   - 工作态 / 待验收 / 待确认批示：深海蓝渐变卡片，上方大字状态短标题，
 *     下方脱敏主题摘要（服务端已截断到 48 字），右上角按需挂琥珀角标；
 *   - 空闲态：按管理员配置渲染「趣味休息屏保」（雨声钢琴 / 手冲咖啡 / 拼图）
 *     或「商务简约待机」（深海蓝时钟 + 待命中）。**纯内置矢量绘制，零采集**；
 *
 * **重绘节流是这条设计的核心**：CanvasTexture 每帧上传 GPU 会把核显打满。
 * 因此只在三种时机置 needsUpdate：
 *   ① 员工状态 / 主题摘要 / 批示计数变了；
 *   ② 屏保风格切换了；
 *   ③ 空闲屏保的低频节拍（默认 20s 一次，只为走时钟/轮换画面）。
 * 工作中的人屏幕内容其实是静止的，一秒都不用重画。
 */
import * as THREE from 'three'
import { getOfficeCatalogCopy } from '../../i18n/officeCatalogCopy.ts'

import type { OfficePresenceStatus } from '@/api/officeCollaboration'
import {
  funScreenFor,
  monitorBaseColor,
  statusTone,
  type ScreenSaverStyle,
  type StatusTone,
} from './officeSceneModel'

/** 看板画布尺寸（2:1，贴合参考图里的超宽屏比例）。 */
export const MONITOR_CANVAS_WIDTH = 512
export const MONITOR_CANVAS_HEIGHT = 256

/** 空闲屏保的低频刷新间隔（毫秒）。 */
export const IDLE_SAVER_TICK_MS = 20000

/** 一位员工在屏幕上的全部内容输入。 */
export interface MonitorScreenState {
  userId: string
  userName: string
  status: OfficePresenceStatus
  screenBadge: string
  topicLabel: string
  pendingDirectiveCount: number
  /** 岗位称谓（任务187/A98：铭牌第二行与屏幕副标题使用）。 */
  jobTitle?: string
  /** 职位视觉大类（任务187/A98）。 */
  jobCategory?: string
  /** 在线态：working / idle / offline（任务186/187 离线态区分）。 */
  onlineState?: 'working' | 'idle' | 'offline' | string
  /** 人机类型（任务187：AI 工位用独立造型与铭牌角标）。 */
  seatKind?: 'human' | 'ai_agent' | 'ai_automation' | string
  /** 待确认批示刚送达时置为 true，屏保翻绿反馈也在这一位。 */
  acknowledged?: boolean
}

/** 一台显示器的句柄。 */
export interface MonitorScreen {
  texture: THREE.CanvasTexture
  canvas: HTMLCanvasElement
  /** 该屏幕当前对应的员工 ID（供拾取反查）。 */
  userId: string
  /** 状态变化时调用；内容指纹没变则内部直接返回，不重绘。 */
  refresh: (next: MonitorScreenState) => void
  /** 屏保风格切换（管理员「趣味 / 商务」一键切换时调用）。 */
  setStyle: (style: ScreenSaverStyle) => void
  /**
   * 文案提供器热更新（任务186/187 复核返工 P1-4③）。
   *
   * 品牌名/主色是 i18n 之外的活数据：改了公司名或主色后，商务待机屏保必须
   * 即时重绘出新文案与新光条，而不是等下一次状态帧或重建整场。
   */
  setText: (text: MonitorTextProvider) => void
  /** 低频节拍（只在空闲态真正重绘）。 */
  tick: (now: number) => void
  dispose: () => void
}

/** 屏幕文案的取词器：由调用方注入 i18n 函数，保持本文件无 vue 依赖。 */
export interface MonitorTextProvider {
  badgeFor: (status: OfficePresenceStatus) => string
  /** 趣味屏保标题：rain_piano / pour_over / jigsaw。 */
  funScreenTitle: (kind: string) => string
  /** 趣味屏保副标题。 */
  funScreenSubtitle: (kind: string) => string
  idleStandby: string
  idleFriendly: string
  pendingDirective: string
  acknowledged: string
  /** 「工作中」的人没主题时用的兜底摘要。 */
  workingFallback: string
  /** 任务187/A98：公司名（屏保徽标下方）。 */
  companyName?: string
  /** 任务187/A98：企业主色（屏保光条与徽标；必须是已校验的 #rrggbb）。 */
  accentColor?: string
  /** 任务187/A98：离线态屏保文案（熄屏微光）。 */
  offlineStandby?: string
}

const COLORS = {
  deepBlueTop: '#13476f',
  deepBlueBottom: '#0b2b46',
  deepViolet: '#2a2b5e',
  text: '#f2f6fa',
  textMuted: '#a8c4d8',
  amber: '#f5a524',
  amberText: '#241703',
  green: '#2bb673',
  idleTop: '#1d3557',
  idleBottom: '#152a44',
  // 商务待机不再是近黑：参考图里的空闲屏偏"深蓝玻璃"而不是纯黑，
  // 纯黑在明亮办公室里像块关机屏幕。
  businessTop: '#1b2b3d',
  businessBottom: '#101c29',
}

/** 圆角矩形路径（Canvas2D 没有内置 roundRect 的兼容写法）。 */
function roundRectPath(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
) {
  const radius = Math.min(r, w / 2, h / 2)
  ctx.beginPath()
  ctx.moveTo(x + radius, y)
  ctx.lineTo(x + w - radius, y)
  ctx.quadraticCurveTo(x + w, y, x + w, y + radius)
  ctx.lineTo(x + w, y + h - radius)
  ctx.quadraticCurveTo(x + w, y + h, x + w - radius, y + h)
  ctx.lineTo(x + radius, y + h)
  ctx.quadraticCurveTo(x, y + h, x, y + h - radius)
  ctx.lineTo(x, y + radius)
  ctx.quadraticCurveTo(x, y, x + radius, y)
  ctx.closePath()
}

/** 文本截断：按可用宽度二分，末尾加省略号。 */
function fitText(ctx: CanvasRenderingContext2D, text: string, maxWidth: number): string {
  if (ctx.measureText(text).width <= maxWidth) return text
  let low = 0
  let high = text.length
  while (low < high) {
    const mid = Math.ceil((low + high) / 2)
    if (ctx.measureText(`${text.slice(0, mid)}…`).width <= maxWidth) low = mid
    else high = mid - 1
  }
  return low > 0 ? `${text.slice(0, low)}…` : ''
}

/**
 * 画趣味休息屏保。三种卡片共用 512×256 的画布：
 *   雨声钢琴 —— 斜向雨丝 + 一排琴键；
 *   手冲咖啡 —— 杯口俯视 + 手冲壶的水流曲线；
 *   拼图       —— 4×2 拼图块，其中一块高亮。
 */
function drawFunScreen(
  ctx: CanvasRenderingContext2D,
  kind: string,
  width: number,
  height: number,
  tick: number,
) {
  if (kind === 'rain_piano') {
    // 对标参考图：深紫靛黑胶唱片播放器 + 右侧动态音频频谱柱
    const bg = ctx.createLinearGradient(0, 0, width, height)
    bg.addColorStop(0, '#272356')
    bg.addColorStop(1, '#171538')
    ctx.fillStyle = bg
    ctx.fillRect(0, 0, width, height)

    const vcx = width * 0.28
    const vcy = height * 0.56
    // 黑胶外盘与纹理圈
    ctx.fillStyle = '#11131c'
    ctx.beginPath()
    ctx.arc(vcx, vcy, 72, 0, Math.PI * 2)
    ctx.fill()
    ctx.strokeStyle = 'rgba(255,255,255,0.12)'
    ctx.lineWidth = 2
    for (const r of [58, 44, 32]) {
      ctx.beginPath()
      ctx.arc(vcx, vcy, r, 0, Math.PI * 2)
      ctx.stroke()
    }
    // 暖金圆心唱片贴标
    ctx.fillStyle = '#f5b841'
    ctx.beginPath()
    ctx.arc(vcx, vcy, 22, 0, Math.PI * 2)
    ctx.fill()
    ctx.fillStyle = '#171538'
    ctx.beginPath()
    ctx.arc(vcx, vcy, 5, 0, Math.PI * 2)
    ctx.fill()

    // 右侧标题与律动频谱条
    ctx.fillStyle = 'rgba(205,214,244,0.78)'
    ctx.font = '500 20px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.textAlign = 'left'
    ctx.fillText(getOfficeCatalogCopy().monitor.rainPianoNowPlaying, width * 0.52, height * 0.4)
    ctx.fillStyle = '#ffffff'
    ctx.font = '700 34px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(getOfficeCatalogCopy().monitor.rainPianoTitle, width * 0.52, height * 0.56)

    const barColors = ['#f472b6', '#fbbf24', '#38bdf8', '#34d399', '#a78bfa', '#fb7185', '#60a5fa']
    for (let i = 0; i < 7; i += 1) {
      const h = 16 + ((tick * 7 + i * 19) % 34)
      ctx.fillStyle = barColors[i % barColors.length] as string
      roundRectPath(ctx, width * 0.52 + i * 24, height * 0.82 - h, 14, h, 5)
      ctx.fill()
    }
    return
  }

  if (kind === 'pour_over') {
    // 对标参考图：暖木吧台拉花咖啡特写卡片
    const bg = ctx.createLinearGradient(0, 0, width, height)
    bg.addColorStop(0, '#3b281c')
    bg.addColorStop(0.55, '#6e4c34')
    bg.addColorStop(1, '#261a12')
    ctx.fillStyle = bg
    ctx.fillRect(0, 0, width, height)

    // 右侧暖光木桌面与陶瓷拉花杯
    const cx = width * 0.64
    const cy = height * 0.58
    ctx.fillStyle = 'rgba(0,0,0,0.28)'
    ctx.beginPath()
    ctx.ellipse(cx + 6, cy + 10, 74, 62, 0, 0, Math.PI * 2)
    ctx.fill()

    ctx.fillStyle = '#f7efe4'
    ctx.beginPath()
    ctx.arc(cx, cy, 68, 0, Math.PI * 2)
    ctx.fill()

    ctx.fillStyle = '#8c5327'
    ctx.beginPath()
    ctx.arc(cx, cy, 56, 0, Math.PI * 2)
    ctx.fill()

    // 奶泡心形拉花
    ctx.fillStyle = '#faeedc'
    ctx.beginPath()
    ctx.arc(cx - 12, cy - 6, 16, 0, Math.PI * 2)
    ctx.arc(cx + 12, cy - 6, 16, 0, Math.PI * 2)
    ctx.fill()
    ctx.beginPath()
    ctx.moveTo(cx - 27, cy - 1)
    ctx.lineTo(cx, cy + 28)
    ctx.lineTo(cx + 27, cy - 1)
    ctx.closePath()
    ctx.fill()

    // 左侧标签
    ctx.textAlign = 'left'
    ctx.fillStyle = '#fde68a'
    ctx.font = '700 22px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(getOfficeCatalogCopy().monitor.pourOverTag, 28, height * 0.68)
    ctx.fillStyle = '#ffffff'
    ctx.font = '700 34px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(getOfficeCatalogCopy().monitor.pourOverTitle, 28, height * 0.85)
    return
  }

  // 对标参考图：缤纷三连消宝石棋盘画面
  const bg = ctx.createLinearGradient(0, 0, width, height)
  bg.addColorStop(0, '#22215b')
  bg.addColorStop(1, '#141538')
  ctx.fillStyle = bg
  ctx.fillRect(0, 0, width, height)

  ctx.textAlign = 'left'
  ctx.fillStyle = '#ffffff'
  ctx.font = '700 34px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  ctx.fillText(getOfficeCatalogCopy().monitor.jigsawTitle, 28, height * 0.54)
  ctx.fillStyle = '#a5b4fc'
  ctx.font = '600 21px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  ctx.fillText(getOfficeCatalogCopy().monitor.jigsawSubtitle, 28, height * 0.72)

  const gemPalette = ['#f472b6', '#facc15', '#34d399', '#60a5fa', '#c084fc', '#fb923c']
  const cols = 4
  const rows = 3
  const cell = 46
  const startX = width * 0.48
  const startY = height * 0.22
  const activeIdx = tick % (cols * rows)
  for (let r = 0; r < rows; r += 1) {
    for (let c = 0; c < cols; c += 1) {
      const idx = r * cols + c
      const gx = startX + c * (cell + 8)
      const gy = startY + r * (cell + 8)
      ctx.fillStyle = 'rgba(255,255,255,0.08)'
      roundRectPath(ctx, gx, gy, cell, cell, 10)
      ctx.fill()
      ctx.fillStyle = gemPalette[(idx * 5 + r) % gemPalette.length] as string
      ctx.beginPath()
      ctx.arc(gx + cell / 2, gy + cell / 2, idx === activeIdx ? 17 : 14, 0, Math.PI * 2)
      ctx.fill()
    }
  }
}

/** 画商务简约待机屏保：深海蓝底 + 大时钟 + 待命中。 */
function drawBusinessScreen(
  ctx: CanvasRenderingContext2D,
  width: number,
  height: number,
  now: Date,
  text: MonitorTextProvider,
) {
  const gradient = ctx.createLinearGradient(0, 0, width, height)
  gradient.addColorStop(0, COLORS.businessTop)
  gradient.addColorStop(1, COLORS.businessBottom)
  ctx.fillStyle = gradient
  ctx.fillRect(0, 0, width, height)

  // 任务187/A98：企业主色光条 + 公司名（商务待机联动品牌）。
  const accent = text.accentColor || '#0052d9'
  ctx.fillStyle = accent
  ctx.fillRect(0, 0, width, 4)
  ctx.globalAlpha = 0.6
  ctx.fillRect(0, height - 3, width * 0.6, 3)
  ctx.globalAlpha = 1
  if (text.companyName) {
    ctx.textAlign = 'left'
    ctx.textBaseline = 'alphabetic'
    ctx.fillStyle = 'rgba(226,238,248,0.72)'
    ctx.font = '500 20px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(text.companyName, 24, 34)
  }

  const hh = String(now.getHours()).padStart(2, '0')
  const mm = String(now.getMinutes()).padStart(2, '0')
  ctx.fillStyle = COLORS.text
  ctx.font = '600 84px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillText(`${hh}:${mm}`, width / 2, height / 2 - 8)

  ctx.font = '500 24px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  ctx.fillStyle = COLORS.textMuted
  ctx.fillText(text.idleStandby, width / 2, height / 2 + 62)
}

/**
 * 画工作看板。
 *
 * 版式固定：左上小头像圆点 + 姓名，正中大字状态短标题，下方脱敏摘要，
 * 右上角按需挂琥珀「待确认批示」角标。深海蓝到深蓝紫的渐变对应 design D5
 * 的「工作中/待验收态高亮」。
 */
function drawWorkingScreen(
  ctx: CanvasRenderingContext2D,
  width: number,
  height: number,
  state: MonitorScreenState,
  tone: StatusTone,
  text: MonitorTextProvider,
) {
  const gradient = ctx.createLinearGradient(0, 0, width, height)
  if (tone === 'blocked') {
    gradient.addColorStop(0, '#4a1a26')
    gradient.addColorStop(1, '#2a0f18')
  } else if (tone === 'pending_directive') {
    // 待确认批示：底色略偏紫，与琥珀角标形成对比同时保持深海蓝家族。
    gradient.addColorStop(0, COLORS.deepBlueTop)
    gradient.addColorStop(1, COLORS.deepViolet)
  } else {
    gradient.addColorStop(0, COLORS.deepBlueTop)
    gradient.addColorStop(1, COLORS.deepBlueBottom)
  }
  ctx.fillStyle = gradient
  ctx.fillRect(0, 0, width, height)

  // 顶部细亮线：给屏幕一点"发光边缘"的层次。
  ctx.fillStyle = 'rgba(255,255,255,0.09)'
  ctx.fillRect(0, 0, width, 3)

  // 姓名（左上）
  ctx.textAlign = 'left'
  ctx.textBaseline = 'alphabetic'
  ctx.fillStyle = COLORS.textMuted
  ctx.font = '500 22px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  const name = fitText(ctx, state.userName || state.userId, width * 0.55)
  ctx.fillText(name, 26, 44)

  // 状态大字（参考图里那行「正在起草」/「待验收」）
  const badge = state.screenBadge || text.badgeFor(state.status)
  ctx.fillStyle = COLORS.text
  ctx.font = '700 52px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  ctx.fillText(fitText(ctx, badge, width - 60), 26, height * 0.55)

  // 脱敏摘要（服务端已截断，前端再按像素宽度兜一层）
  ctx.fillStyle = COLORS.textMuted
  ctx.font = '400 22px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  const topic = state.topicLabel || text.workingFallback
  ctx.fillText(fitText(ctx, topic, width - 60), 26, height * 0.78)

  // 左下进度条：纯装饰但能给"在推进"的感觉，长度按状态固定不跳动。
  ctx.fillStyle = 'rgba(255,255,255,0.14)'
  roundRectPath(ctx, 26, height - 26, width - 52, 6, 3)
  ctx.fill()
  ctx.fillStyle = tone === 'blocked' ? '#e5484d' : '#4fc3f7'
  roundRectPath(ctx, 26, height - 26, (width - 52) * 0.62, 6, 3)
  ctx.fill()

  // 右上角琥珀角标：待确认批示 / 已反馈
  const showBadge = state.pendingDirectiveCount > 0
  if (showBadge) {
    const label = state.acknowledged ? text.acknowledged : text.pendingDirective
    ctx.font = '600 20px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    const textWidth = ctx.measureText(label).width
    const badgeW = textWidth + 34
    const badgeH = 38
    ctx.fillStyle = state.acknowledged ? COLORS.green : COLORS.amber
    roundRectPath(ctx, width - badgeW - 20, 18, badgeW, badgeH, badgeH / 2)
    ctx.fill()
    ctx.fillStyle = state.acknowledged ? '#05230f' : COLORS.amberText
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    ctx.fillText(label, width - badgeW / 2 - 20, 18 + badgeH / 2 + 1)
  }
}

/**
 * 画离线熄屏屏保（任务187/A98）。
 *
 * 与在线 idle 的区别必须一眼可辨：
 *   - 底色近黑（#12161a → #0b0e11），而不是深蓝玻璃；
 *   - 只有极低亮度的微光横线（模拟断电后的余辉）；
 *   - 中央一行浅灰「离线」文案；**不画时钟、不画屏保插画**。
 */
function drawOfflineScreen(
  ctx: CanvasRenderingContext2D,
  width: number,
  height: number,
  text: MonitorTextProvider,
) {
  // 静谧星空休眠熄屏微光（比纯黑更有治愈游戏感，同时与在线亮屏一眼区分）
  const gradient = ctx.createLinearGradient(0, 0, width, height)
  gradient.addColorStop(0, '#192338')
  gradient.addColorStop(1, '#0f1624')
  ctx.fillStyle = gradient
  ctx.fillRect(0, 0, width, height)

  // 微弱星点与弯月休眠图标
  const stars: Array<[number, number, number]> = [
    [76, 56, 2.2],
    [142, 92, 1.6],
    [396, 62, 2.4],
    [442, 118, 1.8],
    [108, 188, 1.8],
    [418, 194, 2.0],
  ]
  ctx.fillStyle = 'rgba(226, 232, 240, 0.45)'
  for (const [sx, sy, sr] of stars) {
    ctx.beginPath()
    ctx.arc(sx, sy, sr, 0, Math.PI * 2)
    ctx.fill()
  }

  // 弯月剪影
  ctx.fillStyle = 'rgba(253, 224, 71, 0.68)'
  ctx.beginPath()
  ctx.arc(width / 2, height * 0.38, 22, 0, Math.PI * 2)
  ctx.fill()
  ctx.fillStyle = '#151e30'
  ctx.beginPath()
  ctx.arc(width / 2 + 9, height * 0.38 - 6, 19, 0, Math.PI * 2)
  ctx.fill()

  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillStyle = 'rgba(203, 213, 225, 0.78)'
  ctx.font = '600 25px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  ctx.fillText(text.offlineStandby || text.idleStandby, width / 2, height * 0.68)
}

/**
 * 创建一台显示器的屏幕渲染器。
 *
 * 注意 canvas 用 **offscreen 语义**：它从不插进 DOM，只作为 CanvasTexture 的源。
 * 这样即使 24 台同屏也没有 24 个 DOM 节点参与布局。
 */
export function createMonitorScreen(
  state: MonitorScreenState,
  style: ScreenSaverStyle,
  textProvider: MonitorTextProvider,
): MonitorScreen {
  const canvas = document.createElement('canvas')
  canvas.width = MONITOR_CANVAS_WIDTH
  canvas.height = MONITOR_CANVAS_HEIGHT
  const ctx = canvas.getContext('2d')

  let text = textProvider

  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  // 屏幕是斜看的，开各向异性会让摘要文字在斜角下糊掉，反而更省心直接关掉。
  texture.anisotropy = 1
  texture.minFilter = THREE.LinearFilter
  texture.magFilter = THREE.LinearFilter
  texture.generateMipmaps = false

  let current = state
  let currentStyle = style
  let lastDrawAt = 0
  /** 上一帧的「内容指纹」：只有它变了才需要真正重绘。 */
  let lastFingerprint = ''

  function fingerprintOf(next: MonitorScreenState): string {
    return [
      next.userId,
      next.userName,
      next.status,
      next.screenBadge,
      next.topicLabel,
      next.pendingDirectiveCount,
      next.jobTitle || '',
      next.jobCategory || '',
      next.onlineState || '',
      next.acknowledged ? '1' : '0',
      currentStyle,
      // 品牌文案参与指纹：改了公司名/主色后，下一次 refresh 必须真的重绘
      // （任务186/187 复核返工 P1-4③：否则商务屏保停在旧品牌上）。
      text.companyName || '',
      text.accentColor || '',
    ].join('|')
  }

  function draw(nowMs: number) {
    if (!ctx) return
    lastDrawAt = nowMs
    const tone = statusTone(current)
    const idle = tone === 'idle'
    ctx.clearRect(0, 0, canvas.width, canvas.height)

    // 任务187/A98：离线员工 = 熄屏微光待机（与在线 idle 的亮屏屏保明确区分）。
    if (current.onlineState === 'offline') {
      drawOfflineScreen(ctx, canvas.width, canvas.height, text)
      texture.needsUpdate = true
      lastFingerprint = fingerprintOf(current)
      return
    }

    if (idle) {
      if (currentStyle === 'business') {
        drawBusinessScreen(ctx, canvas.width, canvas.height, new Date(nowMs), text)
      } else {
        const kind = funScreenFor(current.userId, Math.floor(nowMs / 1000))
        drawFunScreen(ctx, kind, canvas.width, canvas.height, Math.floor(nowMs / 1000))
      }
      // 空闲态的姓名与提示压在最上层：即使屏保是插画也要看清是谁的工位。
      ctx.textAlign = 'left'
      ctx.textBaseline = 'alphabetic'
      ctx.fillStyle = 'rgba(240,247,252,0.92)'
      ctx.font = '600 22px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
      ctx.fillText(fitText(ctx, current.userName || current.userId, canvas.width * 0.7), 26, 42)
      if (current.pendingDirectiveCount > 0) {
        // 人在空闲但有待确认批示：角标照样要挂（这是最容易漏看的组合）。
        drawWorkingScreen(ctx, canvas.width, canvas.height, current, tone, text)
      }
    } else {
      drawWorkingScreen(ctx, canvas.width, canvas.height, current, tone, text)
    }

    texture.needsUpdate = true
    lastFingerprint = fingerprintOf(current)
  }

  // 首帧立刻画出来（不等到第一个 tick）。
  draw(performance.now())

  return {
    texture,
    canvas,
    get userId() {
      return current.userId
    },
    refresh(next: MonitorScreenState) {
      const fingerprint = fingerprintOf(next)
      current = next
      // 指纹没变就是纯浪费：直接返回，不触发 GPU 上传。
      if (fingerprint === lastFingerprint) return
      draw(performance.now())
    },
    setStyle(next: ScreenSaverStyle) {
      if (next === currentStyle) return
      currentStyle = next
      // 风格是渲染器级配置：无条件重画一次，让空闲屏保立刻换成新风格。
      draw(performance.now())
    },
    setText(next: MonitorTextProvider) {
      // 品牌名/主色/文案变了：无条件重画一次（指纹里的品牌字段会跟着更新，
      // 后续的状态帧也能正确比对）。
      text = next
      draw(performance.now())
    },
    tick(now: number) {
      // 低频节拍：
      //   - 空闲态：屏保有动效（雨丝相位/拼图高亮/时钟分钟），按 IDLE_SAVER_TICK_MS 重画；
      //   - 非空闲：屏幕是静态看板，永远不重画。
      const tone = statusTone(current)
      const idle = tone === 'idle' || current.status === 'idle'
      // 离线熄屏是静态画面：不参与屏保节拍重绘（省一次 GPU 上传）。
      if (!idle || current.onlineState === 'offline') return
      if (now - lastDrawAt < IDLE_SAVER_TICK_MS) return
      draw(now)
    },
    dispose() {
      texture.dispose()
      // 主动断开 canvas 引用，帮助 GC 在长会话里回收内存。
      canvas.width = 1
      canvas.height = 1
    },
  }
}

/** 屏保风格变化时批量切换（避免每台屏幕各自判断）。 */
export function applyScreenSaverStyle(screens: MonitorScreen[], style: ScreenSaverStyle): void {
  for (const screen of screens) screen.setStyle(style)
}

/**
 * 品牌/文案变更时批量热更新每台屏幕的取词器（任务186/187 复核返工 P1-4③）。
 *
 * 走 `setText()` 而不是重建工位网格：改公司名或主色不该让相机飞行中断、
 * 也不该闪一下整场。
 */
export function applyMonitorText(screens: MonitorScreen[], text: MonitorTextProvider): void {
  for (const screen of screens) screen.setText(text)
}
