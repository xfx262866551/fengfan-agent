/**
 * 任务182/A93（design D7 第 2 条）：网格工位与静态家具合批。
 *
 * 参考图里每个工位是：浅木色桌面 + 桌腿 + 超宽显示器 + 键盘 + 鼠标
 * + 记事本 + 人体工学转椅。8 个工位看着简单，但如果每个工位 8 个 mesh，
 * 24 工位就是 192 个 draw call，核显上交互会掉帧。
 *
 * 所以：**凡是形状相同的静态家具全部走 InstancedMesh 合批**——
 * 桌面、桌腿、键盘、鼠标、记事本、椅面、椅背、椅轮各一批，
 * 每批一次 draw call。只有两块是逐工位独立的：
 *   1) 显示器屏幕（每台一张 CanvasTexture，必须独立）；
 *   2) 3D 小人（造型/配色逐人不同）。
 *
 * 布局：每排 4 工位（design D7「每排 4–6」取下限——参考图里就是 4 列），
 * 排间距 2.9m、列间距 3.1m，两排之间留出过道。
 */
import * as THREE from 'three'
import { fmtOfficeUi, getOfficeUiCopy } from '../../i18n/officeUiCopy.ts'

import { workstationSlot, type AvatarSkin } from './officeSceneModel'
import { buildOfficeAvatar, type OfficeAvatar } from './AvatarBuilder'
import { getContactShadowTexture, SPRITE_HUD_LAYER } from './OfficeLightingPipeline'
import {
  buildOfficeJobProps,
  JOB_CATEGORY_COLORS,
  normalizeJobCategory,
} from './OfficeJobProps'
import {
  buildOfficeAISeatFigure,
  createOfflinePose,
  OFFLINE_CHAIR_ROTATION,
  type OfficeAISeatFigure,
} from './OfficeAISeatBuilder'
import { createMonitorScreen, type MonitorScreen, type MonitorScreenState, type MonitorTextProvider } from './MonitorScreenRenderer'
import type { ScreenSaverStyle } from './officeSceneModel'

/** 工位间距（米）。紧凑成排模拟经营游戏工作室比例（排距预留前后铭牌与屏幕零遮挡净空）。 */
const SPACING_X = 2.54
const SPACING_Z = 3.04

/** 圆角桌面尺寸。 */
const DESK_WIDTH = 2.12
const DESK_DEPTH = 1.02
const DESK_HEIGHT = 0.74

/** 最少展示的成套工作室桌位数：人数较少时用共享热桌补满 6 张（2×3），告别空旷毛坯房。 */
const MIN_STUDIO_DESKS = 6

/** 马卡龙游戏风转椅配色（对标参考图中薄荷绿/珊瑚粉/奶油蓝/香芋紫小圆椅）。 */
const CHAIR_PASTEL_PALETTE = [
  '#86b893',
  '#f0a089',
  '#8db3e2',
  '#bda3e2',
  '#e5c278',
  '#82c4b8',
] as const

/** 创建圆角长方形桌面 ExtrudeGeometry（还原参考图圆润木边桌板）。 */
function createRoundedDeskGeometry(width: number, depth: number, thickness: number, radius = 0.16): THREE.BufferGeometry {
  const shape = new THREE.Shape()
  const hw = width / 2
  const hd = depth / 2
  const r = Math.min(radius, hw * 0.4, hd * 0.4)
  shape.moveTo(-hw + r, -hd)
  shape.lineTo(hw - r, -hd)
  shape.quadraticCurveTo(hw, -hd, hw, -hd + r)
  shape.lineTo(hw, hd - r)
  shape.quadraticCurveTo(hw, hd, hw - r, hd)
  shape.lineTo(-hw + r, hd)
  shape.quadraticCurveTo(-hw, hd, -hw, hd - r)
  shape.lineTo(-hw, -hd + r)
  shape.quadraticCurveTo(-hw, -hd, -hw + r, -hd)
  shape.closePath()

  const geo = new THREE.ExtrudeGeometry(shape, {
    depth: thickness,
    bevelEnabled: true,
    bevelThickness: 0.014,
    bevelSize: 0.014,
    bevelSegments: 3,
    curveSegments: 10,
  })
  geo.rotateX(-Math.PI / 2)
  geo.center()
  return geo
}

/** 该文件创建的每一批 InstancedMesh 的容量上限 = 单视图工位数上限。 */
const MAX_INSTANCES = 24

/** 工位网格句柄。 */
export interface OfficeWorkstationGrid {
  /** 挂到场景的根节点。 */
  root: THREE.Group
  /** 每台显示器的屏幕渲染器（供状态刷新、屏保切换、拾取）。 */
  screens: MonitorScreen[]
  /** 每台显示器的 mesh（Raycaster 目标）。 */
  monitors: THREE.Mesh[]
  /** 当前在场的小人。 */
  avatars: OfficeAvatar[]
  /** 每个工位的根节点 + 可拾取对象，用于「查找员工」高亮外框。 */
  slots: OfficeSlot[]
  /** 鼠标悬停工位时点亮脚底游戏光圈（传 null 清除）。 */
  setHoveredUser?: (userId: string | null) => void
  /** 逐帧微动（呼吸/敲键盘/头顶气泡浮动）。 */
  animate: (elapsed: number) => void
  /** 释放。 */
  dispose: () => void
}

/** 一个工位的运行时信息。 */
export interface OfficeSlot {
  userId: string
  /** 工位在世界坐标里的中心（相机聚焦用）。 */
  center: THREE.Vector3
  /** 高亮外框（查找员工时点亮）。 */
  highlight: THREE.LineSegments
  /** 模拟经营风脚底悬停光圈。 */
  hoverRing: THREE.Mesh
  /** 头顶浮动游戏状态气泡 Sprite。 */
  statusBubble: THREE.Sprite
  /** 铭牌 Sprite。 */
  nameplate: THREE.Sprite
  /** 小人。 */
  avatar: OfficeAvatar
  /** 显示器屏幕。 */
  screen: MonitorScreen
  /** 该员工当前是否在工作（驱动敲键盘微动）。 */
  working?: boolean
  /**
   * 任务186/187 复核返工 P2-1①：切换离线姿态（半透明离席 + 转椅 22° 微侧）。
   *
   * SSE 实时把 online_state 在 idle ↔ offline 之间翻时，必须能就地切换：
   * 重建整场会闪屏并打断相机飞行，只改屏幕与铭牌又会留下"人还端坐着"的错画面。
   */
  setOffline: (offline: boolean) => void
  /** 任务195/A106：AI 工位实时切换执行中流光态。 */
  setAIExecuting?: (executing: boolean) => void
  /**
   * 已反馈绿色脉冲的截止时间（performance.now() 毫秒）。
   * 画面循环到点后回落常态色——「已反馈」只是瞬时提示，不能长期绿色。
   */
  acknowledgedUntil?: number
}

/**
 * 在给定 canvas 上画胶囊铭牌：「白色圆角胶囊 + 状态小圆点 + 姓名 / 岗位」，
 * 参考图里每个椅子下方都有一块。
 *
 * 任务187/A98（design D4 第 2 条）：升级为**双层信息 + 岗位色条**：
 *   第 1 行：姓名（粗体深色）
 *   第 2 行：岗位称谓（次级灰蓝；未配置时回退部门名/角色标签）
 *   左侧：状态圆点；底部：岗位大类细色条；
 *   右上：AI 工位额外的蓝底 `AI` 胶囊角标。
 *
 * 用 Sprite 而不是 CSS2DRenderer：Sprite 参与深度排序、随相机缩放，
 * 而且不需要往 DOM 里塞 24 个绝对定位的 div（那样滚动/缩放会抖）。
 */
export interface NameplateContent {
  name: string
  /** 第二行：岗位称谓优先，空则部门名。 */
  subtitle: string
  /** 状态点颜色（**必须是已解析的具体色值**，不能是 var(--...)）。 */
  dotColor: string
  /** 岗位大类色（底部细色条；空则不画）。 */
  categoryColor?: string
  /** 是否 AI 工位（画 `AI` 角标）。 */
  aiSeat?: boolean
  /** 是否离线（圆点已由 dotColor 表达，这里只用于第二行灰度）。 */
  offline?: boolean
  /** 临时绿色「已反馈」角标。 */
  acknowledged?: boolean
}

function drawNameplate(
  canvas: HTMLCanvasElement,
  content: NameplateContent,
): void {
  const width = canvas.width
  const height = canvas.height
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  ctx.clearRect(0, 0, width, height)

  const { name, subtitle, dotColor, categoryColor, aiSeat, offline, acknowledged } = content

  // 胶囊底：白底 + 极轻的描边（AI 工位用极淡的冰蓝底区分）
  ctx.fillStyle = aiSeat ? 'rgba(240,250,255,0.97)' : 'rgba(255,255,255,0.97)'
  ctx.beginPath()
  const r = height / 2
  ctx.moveTo(r, 8)
  ctx.lineTo(width - r, 8)
  ctx.quadraticCurveTo(width - 8, 8, width - 8, height / 2)
  ctx.quadraticCurveTo(width - 8, height - 8, width - r, height - 8)
  ctx.lineTo(r, height - 8)
  ctx.quadraticCurveTo(8, height - 8, 8, height / 2)
  ctx.quadraticCurveTo(8, 8, r, 8)
  ctx.closePath()
  ctx.fill()
  ctx.strokeStyle = aiSeat ? 'rgba(56,189,248,0.55)' : 'rgba(0,0,0,0.09)'
  ctx.lineWidth = 2
  ctx.stroke()

  // 状态点
  ctx.fillStyle = dotColor
  ctx.beginPath()
  ctx.arc(38, height / 2, 13, 0, Math.PI * 2)
  ctx.fill()

  // 底部岗位色条（从状态点右侧到最后，高 6px）
  if (categoryColor) {
    ctx.fillStyle = categoryColor
    ctx.fillRect(68, height - 12, width - 92, 5)
  }

  // 第 1 行：姓名（紧凑 2.8:1 画布比例，确保 1280×720 下主副两行清晰锐利无大块空白）
  ctx.textAlign = 'left'
  ctx.textBaseline = 'middle'
  ctx.fillStyle = offline ? '#6b7785' : '#1f2933'
  ctx.font = '700 38px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  const nameText = name || ''
  const nameLimit = width - (aiSeat ? 148 : 88)
  const nameWidth = Math.min(ctx.measureText(nameText).width, nameLimit)
  const twoLine = !!subtitle
  ctx.save()
  ctx.beginPath()
  ctx.rect(68, 0, nameWidth + 4, height)
  ctx.clip()
  ctx.fillText(nameText, 68, height / 2 - (twoLine ? 14 : 0))
  ctx.restore()

  // 第 2 行：岗位（次级，保留清晰行距避免 1280×720 下双行贴叠）
  if (subtitle) {
    ctx.font = '600 28px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillStyle = offline ? '#7c8996' : '#334155'
    ctx.save()
    ctx.beginPath()
    ctx.rect(68, 0, width - 88, height)
    ctx.clip()
    ctx.fillText(subtitle, 68, height / 2 + 20)
    ctx.restore()
  }

  // AI 工位角标：蓝底白字 `AI`
  if (aiSeat) {
    const label = 'AI'
    ctx.font = '700 26px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    const badgeW = 52
    const badgeH = 34
    ctx.fillStyle = '#38bdf8'
    roundRect(ctx, width - badgeW - 18, height / 2 - badgeH / 2, badgeW, badgeH, badgeH / 2)
    ctx.fill()
    ctx.fillStyle = '#04202e'
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    ctx.fillText(label, width - badgeW / 2 - 18, height / 2 + 1)
    ctx.textAlign = 'left'
  }

  // 已反馈：右上角绿色小角标（瞬时，由 acknowledgedUntil 到期清除）
  if (acknowledged) {
    ctx.fillStyle = '#2bb673'
    roundRect(ctx, width - (aiSeat ? 82 : 156), 12, 138, 30, 15)
    ctx.fill()
    ctx.fillStyle = '#05230f'
    ctx.font = '600 20px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    ctx.fillText('✓', width - (aiSeat ? 13 : 87), 28)
    ctx.textAlign = 'left'
  }
}

/** Canvas2D 的圆角矩形（兼容写法）。 */
function roundRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  radius: number,
): void {
  const r = Math.min(radius, w / 2, h / 2)
  ctx.beginPath()
  ctx.moveTo(x + r, y)
  ctx.lineTo(x + w - r, y)
  ctx.quadraticCurveTo(x + w, y, x + w, y + r)
  ctx.lineTo(x + w, y + h - r)
  ctx.quadraticCurveTo(x + w, y + h, x + w - r, y + h)
  ctx.lineTo(x + r, y + h)
  ctx.quadraticCurveTo(x, y + h, x, y + h - r)
  ctx.lineTo(x, y + r)
  ctx.quadraticCurveTo(x, y, x + r, y)
  ctx.closePath()
}

/** 创建一张铭牌贴图。 */
function createNameplateTexture(
  content: NameplateContent,
): { texture: THREE.CanvasTexture; aspect: number } {
  const width = 360
  const height = 128
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  drawNameplate(canvas, content)
  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  texture.minFilter = THREE.LinearFilter
  texture.generateMipmaps = false
  return { texture, aspect: width / height }
}

/**
 * 更新铭牌贴图（状态点变色）。
 *
 * 直接在同一张 canvas 上重画，不再新建纹理——每次新建都会多占一张
 * GPU 贴图，状态频繁变化时显存会一路涨上去。
 */
/** 头顶游戏状态气泡绘制（RPG/模拟经营风圆角对话框 + 小三角尖角）。 */
interface BubbleVisual {
  badge: string
  accent: string
  bg: string
  textColor: string
}

function bubbleVisualOf(member: MonitorScreenState): BubbleVisual {
  const isAI = (member.seatKind ?? 'human') !== 'human'
  const ws = getOfficeUiCopy().workstation
  if (member.onlineState === 'offline') {
    return { badge: ws.sleeping, accent: '#94a3b8', bg: 'rgba(248,250,252,0.94)', textColor: '#475569' }
  }
  if (member.pendingDirectiveCount > 0) {
    return {
      badge: fmtOfficeUi(ws.pendingDirective, { count: member.pendingDirectiveCount }),
      accent: '#f59e0b',
      bg: '#fffbeb',
      textColor: '#92400e',
    }
  }
  if (member.status === 'error') {
    return { badge: ws.needHelp, accent: '#ef4444', bg: '#fef2f2', textColor: '#991b1b' }
  }
  if (member.status === 'waiting_approval') {
    return { badge: ws.waitingApproval, accent: '#f59e0b', bg: '#fffbeb', textColor: '#92400e' }
  }
  if (member.status !== 'idle') {
    return isAI
      ? { badge: ws.aiRunning, accent: '#0ea5e9', bg: '#f0f9ff', textColor: '#0369a1' }
      : { badge: `💡 ${member.screenBadge || ws.workingFallback}`, accent: '#10b981', bg: '#ecfdf5', textColor: '#065f46' }
  }
  return isAI
    ? { badge: ws.aiStandby, accent: '#38bdf8', bg: '#f0f9ff', textColor: '#0369a1' }
    : { badge: ws.idleRest, accent: '#8b96a5', bg: 'rgba(255,252,246,0.95)', textColor: '#334155' }
}

function drawStatusBubble(canvas: HTMLCanvasElement, member: MonitorScreenState): void {
  const w = canvas.width
  const h = canvas.height
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  ctx.clearRect(0, 0, w, h)

  const v = bubbleVisualOf(member)
  const boxH = h - 22
  // 气泡阴影唇边
  ctx.fillStyle = 'rgba(45, 32, 20, 0.16)'
  roundRect(ctx, 10, 10, w - 20, boxH, boxH / 2)
  ctx.fill()

  // 气泡主体
  ctx.fillStyle = v.bg
  roundRect(ctx, 10, 6, w - 20, boxH, boxH / 2)
  ctx.fill()
  ctx.strokeStyle = v.accent
  ctx.lineWidth = 4
  ctx.stroke()

  // 底部指向小人的三角尖角
  ctx.fillStyle = v.bg
  ctx.beginPath()
  ctx.moveTo(w / 2 - 11, 6 + boxH - 2)
  ctx.lineTo(w / 2, h - 4)
  ctx.lineTo(w / 2 + 11, 6 + boxH - 2)
  ctx.closePath()
  ctx.fill()
  ctx.strokeStyle = v.accent
  ctx.lineWidth = 3.5
  ctx.beginPath()
  ctx.moveTo(w / 2 - 11, 6 + boxH - 1)
  ctx.lineTo(w / 2, h - 4)
  ctx.lineTo(w / 2 + 11, 6 + boxH - 1)
  ctx.stroke()

  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillStyle = v.textColor
  ctx.font = '700 28px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  ctx.fillText(v.badge.slice(0, 10), w / 2, 6 + boxH / 2 + 1)
}

function createStatusBubbleTexture(member: MonitorScreenState): { texture: THREE.CanvasTexture; aspect: number } {
  const width = 288
  const height = 96
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  drawStatusBubble(canvas, member)
  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  texture.minFilter = THREE.LinearFilter
  texture.generateMipmaps = false
  return { texture, aspect: width / height }
}

function redrawStatusBubble(sprite: THREE.Sprite, member: MonitorScreenState): void {
  const canvas = sprite.userData.canvas as HTMLCanvasElement | undefined
  const texture = sprite.userData.texture as THREE.CanvasTexture | undefined
  if (!canvas || !texture) return
  drawStatusBubble(canvas, member)
  texture.needsUpdate = true
}

function redrawNameplate(
  sprite: THREE.Sprite,
  content: NameplateContent,
): void {
  const canvas = sprite.userData.canvas as HTMLCanvasElement | undefined
  const texture = sprite.userData.texture as THREE.CanvasTexture | undefined
  if (!canvas || !texture) return
  drawNameplate(canvas, content)
  texture.needsUpdate = true
}

export interface BuildWorkstationOptions {
  /** 在场的员工（已按分页裁剪到 ≤24）。 */
  members: MonitorScreenState[]
  /** 每人的部门名（铭牌副标题用）。 */
  deptNameOf: (userId: string) => string
  /** 状态点颜色（由调用方按 tone 算好）。 */
  dotColorOf: (userId: string) => string
  skin: AvatarSkin
  screenSaver: ScreenSaverStyle
  monitorText: MonitorTextProvider
  /** 造型解析：返回 variant + colorIndex。 */
  variantOf: (userId: string) => { variant: string; colorIndex: number }
  /** 点击回调（Raycaster 命中时触发，任务183 用）。 */
  onPick: (userId: string) => void
}

/**
 * 建网格工位。
 *
 * 注意 all InstancedMesh 的 count 在构建时就是实际工位数，
 * 而不是 MAX_INSTANCES——多余的实例会被 three 渲染成原点处的一堆垃圾。
 */
export function buildWorkstationGrid(options: BuildWorkstationOptions): OfficeWorkstationGrid {
  const { members, skin, screenSaver, monitorText, onPick } = options
  const root = new THREE.Group()
  root.name = 'workstation-grid'

  const total = members.length
  const disposables: Array<{ dispose: () => void }> = []
  const track = <T extends { dispose: () => void }>(resource: T): T => {
    disposables.push(resource)
    return resource
  }

  // ---- 共享材质（参考图同款：鼠尾草奶白圆角桌面 + 暖橡木包边 + 马卡龙小圆椅） ----
  const deskMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#d7ddd4', roughness: 0.78, metalness: 0.02 }),
  )
  const deskRimMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#cfa36e', roughness: 0.7, metalness: 0.02 }),
  )
  const legMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#c89b66', roughness: 0.72, metalness: 0.04 }),
  )
  const keyboardMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#f7f5f0', roughness: 0.72 }),
  )
  const darkPlasticMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#2b313a', roughness: 0.55 }),
  )
  const chairMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#ffffff', roughness: 0.78 }),
  )
  const chairBaseMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#8a8279', roughness: 0.6, metalness: 0.2 }),
  )
  const bezelMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#232a34', roughness: 0.52 }),
  )
  const screenBackMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#e6dfd3', roughness: 0.76 }),
  )
  const contactShadowMaterial = track(
    new THREE.MeshBasicMaterial({
      color: '#4a3828',
      transparent: true,
      opacity: 0.14,
      depthWrite: false,
    }),
  )

  // ---- 共享几何（圆角桌面 + 圆润木桌腿 + 胶囊马卡龙座椅） ----
  const deskGeometry = track(createRoundedDeskGeometry(DESK_WIDTH, DESK_DEPTH, 0.042, 0.16))
  const deskRimGeometry = track(createRoundedDeskGeometry(DESK_WIDTH + 0.04, DESK_DEPTH + 0.04, 0.036, 0.17))
  const legGeometry = track(new THREE.CylinderGeometry(0.046, 0.036, DESK_HEIGHT - 0.02, 10))
  const keyboardGeometry = track(new THREE.BoxGeometry(0.68, 0.022, 0.24))
  const mouseGeometry = track(new THREE.SphereGeometry(0.046, 10, 8))
  const padGeometry = track(new THREE.BoxGeometry(0.38, 0.016, 0.28))
  const monitorHousingGeometry = track(new THREE.BoxGeometry(1.38, 0.66, 0.05))
  const monitorScreenGeometry = track(new THREE.PlaneGeometry(1.3, 0.58))
  const monitorStandGeometry = track(new THREE.CylinderGeometry(0.042, 0.06, 0.34, 12))
  const monitorFootGeometry = track(new THREE.BoxGeometry(0.38, 0.024, 0.22))
  const seatGeometry = track(new THREE.CylinderGeometry(0.32, 0.3, 0.11, 18))
  const backGeometry = track(new THREE.CapsuleGeometry(0.11, 0.34, 6, 12))
  const wheelGeometry = track(new THREE.SphereGeometry(0.048, 8, 6))
  const shadowOvalGeometry = track(new THREE.CircleGeometry(1.12, 24))

  /**
   * 一次性把一批静态家具塞进 InstancedMesh。
   *
   * transforms 是每个实例的 [x, y, z, rotationY?]，构建完成后
   * instanceMatrix 设为静态（three 默认 StaticDrawUsage，无需额外处理）。
   */
  function makeInstanced(
    geometry: THREE.BufferGeometry,
    material: THREE.Material,
    transforms: Array<{ x: number; y: number; z: number; ry?: number }>,
    options?: { castShadow?: boolean; receiveShadow?: boolean },
  ): THREE.InstancedMesh | null {
    if (!transforms.length) return null
    const mesh = new THREE.InstancedMesh(geometry, material, transforms.length)
    const dummy = new THREE.Object3D()
    transforms.forEach((t, index) => {
      dummy.position.set(t.x, t.y, t.z)
      dummy.rotation.set(0, t.ry ?? 0, 0)
      dummy.updateMatrix()
      mesh.setMatrixAt(index, dummy.matrix)
    })
    mesh.instanceMatrix.needsUpdate = true
    mesh.castShadow = options?.castShadow ?? true
    mesh.receiveShadow = options?.receiveShadow ?? true
    return mesh
  }

  // ---- 计算工作室工位坐标：人数不足 6 人时自动用共享热桌补齐 6 张（2×3 饱满游戏排布） ----
  const studioDeskCount = total > 0 ? Math.min(MAX_INSTANCES, Math.max(total, MIN_STUDIO_DESKS)) : 0
  const slotPositions: Array<{ x: number; z: number }> = []
  for (let index = 0; index < studioDeskCount; index += 1) {
    const slot = workstationSlot(index, studioDeskCount)
    const rowOffset = (slot.row - (slot.rowCount - 1) / 2) * SPACING_Z
    const colOffset = (slot.col - (slot.colCount - 1) / 2) * SPACING_X
    slotPositions.push({
      x: colOffset,
      z: rowOffset + 1.05,
    })
  }

  // 地面柔和接触阴影椭圆（让每张桌椅稳稳"长"在地毯上，绝不发飘）
  if (slotPositions.length) {
    const shadowMesh = new THREE.InstancedMesh(
      shadowOvalGeometry,
      contactShadowMaterial,
      slotPositions.length,
    )
    const dummy = new THREE.Object3D()
    slotPositions.forEach((p, idx) => {
      dummy.position.set(p.x, 0.012, p.z + 0.32)
      dummy.rotation.set(-Math.PI / 2, 0, 0)
      dummy.scale.set(1.18, 1.05, 1)
      dummy.updateMatrix()
      shadowMesh.setMatrixAt(idx, dummy.matrix)
    })
    shadowMesh.instanceMatrix.needsUpdate = true
    root.add(shadowMesh)
  }

  // 双层圆角桌面：下层暖橡木包边 + 上层鼠尾草奶白哑光台面（还原参考图桌板层次）
  const deskRimTransforms = slotPositions.map((p) => ({ x: p.x, y: DESK_HEIGHT - 0.018, z: p.z }))
  const deskRimMesh = makeInstanced(deskRimGeometry, deskRimMaterial, deskRimTransforms)
  if (deskRimMesh) root.add(deskRimMesh)

  const deskTransforms = slotPositions.map((p) => ({ x: p.x, y: DESK_HEIGHT + 0.008, z: p.z }))
  const deskMesh = makeInstanced(deskGeometry, deskMaterial, deskTransforms)
  if (deskMesh) root.add(deskMesh)

  // 桌腿：每个工位 4 条
  const legTransforms: Array<{ x: number; y: number; z: number }> = []
  for (const p of slotPositions) {
    for (const dx of [-DESK_WIDTH / 2 + 0.12, DESK_WIDTH / 2 - 0.12]) {
      for (const dz of [-DESK_DEPTH / 2 + 0.1, DESK_DEPTH / 2 - 0.1]) {
        legTransforms.push({ x: p.x + dx, y: DESK_HEIGHT / 2, z: p.z + dz })
      }
    }
  }
  const legMesh = makeInstanced(legGeometry, legMaterial, legTransforms, { castShadow: false })
  if (legMesh) root.add(legMesh)

  // 键盘 / 鼠标 / 记事本
  const keyboardTransforms = slotPositions.map((p) => ({
    x: p.x - 0.12,
    y: DESK_HEIGHT + 0.04,
    z: p.z + 0.3,
  }))
  const keyboardMesh = makeInstanced(keyboardGeometry, keyboardMaterial, keyboardTransforms, {
    castShadow: false,
  })
  if (keyboardMesh) root.add(keyboardMesh)

  const mouseTransforms = slotPositions.map((p) => ({
    x: p.x + 0.42,
    y: DESK_HEIGHT + 0.06,
    z: p.z + 0.3,
  }))
  const mouseMesh = makeInstanced(mouseGeometry, darkPlasticMaterial, mouseTransforms, {
    castShadow: false,
  })
  if (mouseMesh) root.add(mouseMesh)

  const padTransforms = slotPositions.map((p) => ({
    x: p.x + 0.72,
    y: DESK_HEIGHT + 0.035,
    z: p.z + 0.16,
    ry: 0.14,
  }))
  const padMesh = makeInstanced(padGeometry, keyboardMaterial, padTransforms, { castShadow: false })
  if (padMesh) root.add(padMesh)

  // 显示器支架与底座
  const standTransforms = slotPositions.map((p) => ({
    x: p.x,
    y: DESK_HEIGHT + 0.17,
    z: p.z - 0.18,
  }))
  const standMesh = makeInstanced(monitorStandGeometry, bezelMaterial, standTransforms, {
    castShadow: false,
  })
  if (standMesh) root.add(standMesh)

  const footTransforms = slotPositions.map((p) => ({
    x: p.x,
    y: DESK_HEIGHT + 0.04,
    z: p.z - 0.18,
  }))
  const footMesh = makeInstanced(monitorFootGeometry, bezelMaterial, footTransforms, {
    castShadow: false,
  })
  if (footMesh) root.add(footMesh)

  // 显示器外壳（逐工位但相同形状 → 合批）
  const housingTransforms = slotPositions.map((p) => ({
    x: p.x,
    y: DESK_HEIGHT + 0.62,
    z: p.z - 0.2,
  }))
  const housingMesh = makeInstanced(monitorHousingGeometry, bezelMaterial, housingTransforms)
  if (housingMesh) root.add(housingMesh)

  // 显示器背面（从背后看不是一片黑）
  const backTransforms = slotPositions.map((p) => ({
    x: p.x,
    y: DESK_HEIGHT + 0.62,
    z: p.z - 0.23,
  }))
  const backMesh = makeInstanced(
    track(new THREE.BoxGeometry(1.24, 0.54, 0.02)),
    screenBackMaterial,
    backTransforms,
    { castShadow: false },
  )
  if (backMesh) root.add(backMesh)

  // 椅子：椅面 + 椅背 + 五爪轮
  // 离线工位的转椅微侧（任务187/A98）：先建静态椅子，随后按 applyChairRotation
  // 覆写这些实例的 instanceMatrix —— 成员顺序与 slotPositions 一一对应，
  // 所以索引就是槽位索引。
  //
  // 任务186/187 复核返工 P2-1①：从「建场时一次性写入」改成**可反复调用**的
  // 闭包，SSE 实时把 online_state 翻成 idle 时必须能把椅子转回来。
  const seatTransforms = slotPositions.map((p, index) => ({
    x: p.x,
    y: 0.46,
    z: p.z + 1.08,
    ry: 0,
    index,
  }))
  const seatMesh = makeInstanced(seatGeometry, chairMaterial, seatTransforms)
  if (seatMesh) {
    const tint = new THREE.Color()
    slotPositions.forEach((_, idx) => {
      tint.set(CHAIR_PASTEL_PALETTE[idx % CHAIR_PASTEL_PALETTE.length] as string)
      seatMesh.setColorAt(idx, tint)
    })
    if (seatMesh.instanceColor) seatMesh.instanceColor.needsUpdate = true
    root.add(seatMesh)
  }

  const chairBackTransforms = slotPositions.map((p, index) => ({
    x: p.x,
    y: 0.72,
    z: p.z + 1.32,
    ry: 0,
    index,
  }))
  const chairBackMesh = new THREE.InstancedMesh(
    backGeometry,
    chairMaterial,
    chairBackTransforms.length,
  )
  if (chairBackTransforms.length) {
    const dummy = new THREE.Object3D()
    const tint = new THREE.Color()
    chairBackTransforms.forEach((t, idx) => {
      dummy.position.set(t.x, t.y, t.z)
      dummy.rotation.set(0, 0, Math.PI / 2)
      dummy.updateMatrix()
      chairBackMesh.setMatrixAt(idx, dummy.matrix)
      tint.set(CHAIR_PASTEL_PALETTE[idx % CHAIR_PASTEL_PALETTE.length] as string)
      chairBackMesh.setColorAt(idx, tint)
    })
    chairBackMesh.instanceMatrix.needsUpdate = true
    if (chairBackMesh.instanceColor) chairBackMesh.instanceColor.needsUpdate = true
    chairBackMesh.castShadow = true
    chairBackMesh.receiveShadow = true
    root.add(chairBackMesh)
  }

  const chairCount = slotPositions.length
  const slotChairOffline = Array.from({ length: chairCount }, () => false)
  const slotChairHidden = Array.from({ length: chairCount }, () => false)

  /**
   * 把第 index 个工位的椅面/椅背写成「离线微侧」或「归位直立」；
   * 若该槽位的陶土角色/AI 数字员工模型已自带转椅（slotChairHidden[index]），
   * 则将该槽位的独立椅子实例缩放到 0 隐藏，杜绝双椅叠穿。
   */
  function applyChairRotation(index: number, offline: boolean) {
    const position = slotPositions[index]
    if (!position) return
    slotChairOffline[index] = offline
    const hidden = slotChairHidden[index] === true
    const angle = offline ? OFFLINE_CHAIR_ROTATION : 0
    const dummy = new THREE.Object3D()

    if (seatMesh) {
      dummy.position.set(position.x, 0.46, position.z + 1.08)
      dummy.rotation.set(0, angle, 0)
      dummy.scale.setScalar(hidden ? 0 : 1)
      dummy.updateMatrix()
      seatMesh.setMatrixAt(index, dummy.matrix)
      seatMesh.instanceMatrix.needsUpdate = true
    }
    if (chairBackTransforms.length) {
      const offsetZ = 0.24
      dummy.position.set(
        position.x + Math.sin(angle) * offsetZ,
        0.72,
        position.z + 1.08 + Math.cos(angle) * offsetZ,
      )
      dummy.rotation.set(0, angle, Math.PI / 2)
      dummy.scale.setScalar(hidden ? 0 : 1)
      dummy.updateMatrix()
      chairBackMesh.setMatrixAt(index, dummy.matrix)
      chairBackMesh.instanceMatrix.needsUpdate = true
    }
    if (poleMesh) {
      dummy.position.set(position.x, 0.25, position.z + 1.08)
      dummy.rotation.set(0, 0, 0)
      dummy.scale.setScalar(hidden ? 0 : 1)
      dummy.updateMatrix()
      poleMesh.setMatrixAt(index, dummy.matrix)
      poleMesh.instanceMatrix.needsUpdate = true
    }
    if (wheelMesh) {
      for (let i = 0; i < 5; i += 1) {
        const wAngle = (i / 5) * Math.PI * 2
        dummy.position.set(
          position.x + Math.cos(wAngle) * 0.24,
          0.055,
          position.z + 1.08 + Math.sin(wAngle) * 0.24,
        )
        dummy.rotation.set(0, 0, 0)
        dummy.scale.setScalar(hidden ? 0 : 1)
        dummy.updateMatrix()
        wheelMesh.setMatrixAt(index * 5 + i, dummy.matrix)
      }
      wheelMesh.instanceMatrix.needsUpdate = true
    }
  }

  function setChairHidden(index: number, hidden: boolean) {
    if (index < 0 || index >= chairCount || slotChairHidden[index] === hidden) return
    slotChairHidden[index] = hidden
    applyChairRotation(index, slotChairOffline[index] === true)
  }

  const wheelTransforms: Array<{ x: number; y: number; z: number }> = []
  for (const p of slotPositions) {
    for (let i = 0; i < 5; i += 1) {
      const angle = (i / 5) * Math.PI * 2
      wheelTransforms.push({
        x: p.x + Math.cos(angle) * 0.26,
        y: 0.055,
        z: p.z + 1.08 + Math.sin(angle) * 0.26,
      })
    }
  }
  const wheelMesh = makeInstanced(wheelGeometry, chairBaseMaterial, wheelTransforms, {
    castShadow: false,
  })
  if (wheelMesh) root.add(wheelMesh)

  // 椅子的气压杆
  const poleTransforms = slotPositions.map((p) => ({ x: p.x, y: 0.25, z: p.z + 1.08 }))
  const poleMesh = makeInstanced(
    track(new THREE.CylinderGeometry(0.04, 0.04, 0.42, 8)),
    chairBaseMaterial,
    poleTransforms,
    { castShadow: false },
  )
  if (poleMesh) root.add(poleMesh)

  // ---- 逐工位独立对象：屏幕 + 小人 + 铭牌 + 高亮框 ----
  const screens: MonitorScreen[] = []
  const monitors: THREE.Mesh[] = []
  const avatars: OfficeAvatar[] = []
  const slots: OfficeSlot[] = []
  /** 任务187/A98：AI 工位造型（逐帧驱动全息底座呼吸）。 */
  const aiFigures: OfficeAISeatFigure[] = []

  members.forEach((member, index) => {
    const position = slotPositions[index]
    if (!position) return

    // 屏幕：正面朝 +Z（朝向相机，参考图里我们能看到屏幕内容）
    const screenRenderer = createMonitorScreen(member, screenSaver, monitorText)
    screens.push(screenRenderer)
    const screenMesh = new THREE.Mesh(
      monitorScreenGeometry,
      track(
        new THREE.MeshBasicMaterial({
          map: screenRenderer.texture,
          toneMapped: false,
        }),
      ),
    )
    screenMesh.position.set(position.x, DESK_HEIGHT + 0.62, position.z - 0.16)
    screenMesh.userData.userId = member.userId
    screenMesh.userData.pickable = 'monitor'
    // 屏幕材质是 Basic + 自带贴图：不受光照影响，看板颜色才准。
    screenMesh.name = `monitor-screen-${member.userId}`
    root.add(screenMesh)
    monitors.push(screenMesh)

    const isAISeat = (member.seatKind ?? 'human') !== 'human'

    // 小人：坐在椅子上，背对相机面向窗户。
    // 略微放大（1.15×）以匹配参考图里"角色占桌面高度一半"的比例。
    const resolved = options.variantOf(member.userId)
    const seatIndex = index
    const avatar = buildOfficeAvatar(
      skin,
      resolved.variant as any,
      resolved.colorIndex,
      isAISeat ? {} : { onIntegratedChairLoaded: () => setChairHidden(seatIndex, true) },
    )
    avatar.group.position.set(position.x, 0.5, position.z + 1.04)
    avatar.group.scale.setScalar(1.15)
    // 面向 -Z（窗户方向）：three 里默认朝 +Z，绕 Y 转 π。
    avatar.group.rotation.y = Math.PI
    avatar.group.userData.userId = member.userId
    avatar.group.userData.pickable = 'avatar'
    // 让整棵子树的射线拾取都能反查到员工：给每个子 mesh 打标。
    avatar.group.traverse((child) => {
      if ((child as THREE.Mesh).isMesh) {
        child.userData.userId = member.userId
        child.userData.pickable = 'avatar'
      }
    })
    root.add(avatar.group)
    avatars.push(avatar)

    // 任务186/187 复核返工 P2-1①：离线姿态做成可切换的闭包。
    // 初值按当前 online_state 应用；之后 SSE 翻态时由 updateMember 调用。
    const offlinePose = isAISeat ? null : createOfflinePose(avatar.group)
    let offlineApplied = false
    const applyOffline = (offline: boolean) => {
      if (!offlinePose || offline === offlineApplied) return
      offlineApplied = offline
      if (offline) offlinePose.apply()
      else offlinePose.restore()
      applyChairRotation(index, offline)
    }

    // 任务187/A98 + 任务195/A106：AI 工位叠加陶土数字员工 + 冰蓝全息底座与执行流光。
    let aiFigure: OfficeAISeatFigure | null = null
    if (isAISeat) {
      aiFigure = buildOfficeAISeatFigure()
      aiFigure.group.position.set(position.x, 0.02, position.z + 1.04)
      aiFigure.group.userData.userId = member.userId
      aiFigure.group.userData.pickable = 'ai-seat'
      aiFigure.group.traverse((child) => {
        if ((child as THREE.Mesh).isMesh) {
          child.userData.userId = member.userId
          child.userData.pickable = 'ai-seat'
        }
      })
      aiFigure.onIntegratedChairLoaded(() => setChairHidden(seatIndex, true))
      aiFigure.setExecuting(member.status !== 'idle' && member.status !== 'error')
      // 人类小人让位：AI 工位不显示萌宠造型，避免"两个人抢一个座位"。
      avatar.group.visible = false
      root.add(aiFigure.group)
      aiFigures.push(aiFigure)
    } else if (member.onlineState === 'offline') {
      // 任务187/A98：离线态 —— 小人半透明离席姿态 + 转椅微侧空置感。
      applyOffline(true)
    }

    // 岗位道具（任务187/A98 + 任务195/A106）：同步程序化兜底 + 异步陶土 .glb 道具。
    if (!isAISeat) {
      const props = buildOfficeJobProps(member.jobCategory || 'general')
      for (const resource of props.resources) track(resource)
      props.group.position.set(position.x, 0, position.z)
      props.group.userData.userId = member.userId
      props.group.userData.pickable = 'props'
      props.group.traverse((child) => {
        if ((child as THREE.Mesh).isMesh) {
          child.userData.userId = member.userId
          child.userData.pickable = 'props'
        }
      })
      root.add(props.group)
    }

    // 铭牌：椅子下方，面向相机（Sprite 永远朝相机）
    const nameplateTexture = createNameplateTexture({
      name: member.userName,
      subtitle: member.jobTitle || options.deptNameOf(member.userId),
      dotColor: options.dotColorOf(member.userId),
      categoryColor: JOB_CATEGORY_COLORS[normalizeJobCategory(member.jobCategory)],
      aiSeat: isAISeat,
      offline: member.onlineState === 'offline',
    })
    // 任务186/A97（6d P1-3③）：纹理必须入 track()。
    // 原实现只 track 了 SpriteMaterial，纹理本体漏账——每次重建（切部门/翻页/
    // 换肤）都会留下 24 张 CanvasTexture 常驻显存，反复切几次就是几十 MB 泄漏。
    track(nameplateTexture.texture)
    const nameplateMaterial = track(
      new THREE.SpriteMaterial({
        map: nameplateTexture.texture,
        transparent: true,
        depthWrite: false,
        depthTest: false,
        toneMapped: false,
      }),
    )
    const nameplate = new THREE.Sprite(nameplateMaterial)
    nameplate.layers.set(SPRITE_HUD_LAYER)
    nameplate.scale.set(1.18, 1.18 / nameplateTexture.aspect, 1)
    nameplate.position.set(position.x, 0.68, position.z + 1.12)
    nameplate.renderOrder = 10
    nameplate.userData.userId = member.userId
    nameplate.userData.pickable = 'nameplate'
    nameplate.userData.canvas = nameplateTexture.texture.image as HTMLCanvasElement
    nameplate.userData.texture = nameplateTexture.texture
    root.add(nameplate)

    // 工位底部柔和接触环境光遮蔽（Contact AO Decal）
    const aoTex = getContactShadowTexture()
    if (aoTex) {
      const deskAo = new THREE.Mesh(
        track(new THREE.PlaneGeometry(2.55, 2.35)),
        track(
          new THREE.MeshBasicMaterial({
            map: aoTex,
            transparent: true,
            opacity: 0.72,
            depthWrite: false,
          }),
        ),
      )
      deskAo.rotation.x = -Math.PI / 2
      deskAo.position.set(position.x, 0.008, position.z + 0.35)
      root.add(deskAo)
    }

    // 头顶右肩侧浮动游戏状态气泡（避开正前方显示器看板画面）
    const bubbleTex = createStatusBubbleTexture(member)
    track(bubbleTex.texture)
    const bubbleMat = track(
      new THREE.SpriteMaterial({
        map: bubbleTex.texture,
        transparent: true,
        depthWrite: false,
        depthTest: false,
        toneMapped: false,
      }),
    )
    const statusBubble = new THREE.Sprite(bubbleMat)
    statusBubble.layers.set(SPRITE_HUD_LAYER)
    statusBubble.scale.set(0.86, 0.86 / bubbleTex.aspect, 1)
    statusBubble.position.set(position.x + 0.42, 1.64, position.z + 1.06)
    statusBubble.renderOrder = 12
    statusBubble.userData.userId = member.userId
    statusBubble.userData.pickable = 'bubble'
    statusBubble.userData.canvas = bubbleTex.texture.image as HTMLCanvasElement
    statusBubble.userData.texture = bubbleTex.texture
    statusBubble.userData.baseY = 1.64
    statusBubble.userData.phase = index * 1.1
    root.add(statusBubble)

    // 脚底模拟人生风悬停光圈（鼠标移到工位时点亮）
    const hoverRing = new THREE.Mesh(
      track(new THREE.RingGeometry(0.98, 1.14, 36)),
      track(
        new THREE.MeshBasicMaterial({
          color: isAISeat ? '#38bdf8' : '#f59e0b',
          transparent: true,
          opacity: 0.72,
          side: THREE.DoubleSide,
          depthWrite: false,
        }),
      ),
    )
    hoverRing.rotation.x = -Math.PI / 2
    hoverRing.position.set(position.x, 0.02, position.z + 0.45)
    hoverRing.visible = false
    root.add(hoverRing)

    // 高亮外框：查找员工时点亮（默认不可见）
    const boxGeometry = track(new THREE.EdgesGeometry(new THREE.BoxGeometry(DESK_WIDTH + 0.5, 1.5, 1.9)))
    const boxMaterial = track(
      new THREE.LineBasicMaterial({ color: '#2d8cf0', transparent: true, opacity: 0.95 }),
    )
    const highlight = new THREE.LineSegments(boxGeometry, boxMaterial)
    highlight.position.set(position.x, 0.78, position.z + 0.55)
    highlight.visible = false
    highlight.renderOrder = 5
    root.add(highlight)

    // 拾取的桌面代理：桌面本身在 InstancedMesh 里，无法逐实例回 userId，
    // 所以每工位放一块透明点击面（不参与渲染但可被 Raycaster 命中）。
    const pickPlane = new THREE.Mesh(
      track(new THREE.PlaneGeometry(DESK_WIDTH + 0.4, 1.8)),
      track(new THREE.MeshBasicMaterial({ transparent: true, opacity: 0, depthWrite: false })),
    )
    pickPlane.rotation.x = -Math.PI / 2
    pickPlane.position.set(position.x, DESK_HEIGHT + 0.05, position.z + 0.45)
    pickPlane.userData.userId = member.userId
    pickPlane.userData.pickable = 'desk'
    pickPlane.name = `pick-desk-${member.userId}`
    root.add(pickPlane)

    slots.push({
      userId: member.userId,
      center: new THREE.Vector3(position.x, DESK_HEIGHT + 0.4, position.z + 0.8),
      highlight,
      hoverRing,
      statusBubble,
      nameplate,
      avatar,
      screen: screenRenderer,
      working: member.status !== 'idle' && member.status !== 'error',
      setOffline(offline: boolean) {
        applyOffline(offline)
      },
      setAIExecuting: aiFigure
        ? (executing: boolean) => {
            aiFigure?.setExecuting(executing)
          }
        : undefined,
    })
  })

  // ---- 空置共享热桌屏幕填充（不可拾取、不进业务成员列表，只为让工作室画面丰满鲜活） ----
  const ambientScreens: MonitorScreen[] = []
  for (let idx = total; idx < studioDeskCount; idx += 1) {
    const position = slotPositions[idx]
    if (!position) continue
    applyChairRotation(idx, true)
    const ambientRenderer = createMonitorScreen(
      {
        userId: `__hotdesk_${idx}`,
        userName: fmtOfficeUi(getOfficeUiCopy().workstation.sharedSeatName, { index: idx + 1 }),
        status: 'idle',
        screenBadge: '',
        topicLabel: '',
        pendingDirectiveCount: 0,
        onlineState: 'idle',
      },
      'fun',
      monitorText,
    )
    ambientScreens.push(ambientRenderer)
    const ambientScreenMesh = new THREE.Mesh(
      monitorScreenGeometry,
      track(
        new THREE.MeshBasicMaterial({
          map: ambientRenderer.texture,
          toneMapped: false,
        }),
      ),
    )
    ambientScreenMesh.position.set(position.x, DESK_HEIGHT + 0.62, position.z - 0.16)
    root.add(ambientScreenMesh)
  }

  // 拾取统一在这里挂一次：任何带 userData.pickable 的对象命中都回调。
  root.userData.onPick = onPick

  return {
    root,
    screens,
    monitors,
    avatars,
    slots,
    setHoveredUser(userId: string | null) {
      for (const slot of slots) {
        slot.hoverRing.visible = !!userId && slot.userId === userId
      }
    },
    animate(elapsed: number) {
      for (const slot of slots) {
        if (slot.avatar.group.visible) slot.avatar.animate(elapsed, slot.working !== false)
        const baseY = (slot.statusBubble.userData.baseY as number) || 1.9
        const phase = (slot.statusBubble.userData.phase as number) || 0
        slot.statusBubble.position.y = baseY + Math.sin(elapsed * 2.2 + phase) * 0.032
      }
      for (const figure of aiFigures) figure.animate(elapsed)
    },
    dispose() {
      for (const screen of screens) screen.dispose()
      for (const ambient of ambientScreens) ambient.dispose()
      for (const avatar of avatars) avatar.dispose()
      for (const figure of aiFigures) figure.dispose()
      if (chairBackTransforms.length) chairBackMesh.dispose()
      for (const resource of disposables) resource.dispose()
      // 岗位道具用模块级共享几何/材质，**不随单个部门网格释放**
      // （同一页面里切部门会重建网格，若在这里释放，另一部门仍在用）。
      // 它们的生命周期与整个场景一致，由 disposeOfficeJobProps() 在场景
      // destroy 时统一释放。
    },
  }
}

/** 更新铭牌与头顶气泡内容（状态点变色 / 岗位或离线态变化时）。 */
export function setSlotNameplateColor(
  slot: OfficeSlot,
  content: NameplateContent,
  memberState?: MonitorScreenState,
): void {
  redrawNameplate(slot.nameplate, content)
  if (memberState) redrawStatusBubble(slot.statusBubble, memberState)
}
