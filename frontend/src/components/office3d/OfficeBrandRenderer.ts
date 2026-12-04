/**
 * 任务187/A98（design D4 第 1 条）：3D 公司品牌视觉。
 *
 * 三处落点：
 *   1. 园区入口的磨砂玻璃门——中央蚀刻半透明企业 Logo 纹样与公司名；
 *   2. 前台主背景墙——立体品牌灯箱（Logo + 公司名称 + 标语），底色联动企业主色；
 *   3. 商务待机屏保——设备用主色光条与徽标（屏保绘制在 MonitorScreenRenderer 里，
 *      这里提供主色与徽标的解析结果）。
 *
 * 三条硬约束：
 *   - **Logo 必须经鉴权 Blob 同源加载**：`logo_url` 是受控只读端点（要 Bearer 头），
 *     直接塞给 `THREE.TextureLoader` 会 401；用 fetch + createImageBitmap 后
 *     再建 `CanvasTexture`，全程同源，不污染 WebGL canvas（不触发 Tainted canvas）。
 *   - **失败/未配置优雅兜底**：绘制内置矢量「风帆」徽标（两道帆 + 一根桅杆），
 *     绝不白屏、绝不抛异常。
 *   - **全部纹理/材质入 `track()`**：品牌层也会随重建反复创建，不能成为新的泄漏点。
 */
import * as THREE from 'three'

import {
  DEFAULT_ACCENT_COLOR,
  brandVersionOf,
  normalizeAccentColor,
  type OfficeBrandInput,
} from './officeBrandModel'

// 任务186/187 复核返工 P2-1②：纯逻辑（品牌输入/版本/主色/Logo 加载）已拆到
// `officeBrandModel.ts`（零 three）。本文件只保留真正需要 three 的部分：
// 灯箱/蚀刻贴图绘制与材质构建。这样 OfficeCollaborationView 静态 import
// 品牌工具时不会把 three 拖进首屏依赖。
export type { OfficeBrandInput } from './officeBrandModel'
export {
  DEFAULT_ACCENT_COLOR,
  brandInputFrom,
  brandVersionOf,
  normalizeAccentColor,
} from './officeBrandModel'

/** 品牌层句柄。 */
export interface OfficeBrandLayer {
  root: THREE.Group
  /** 品牌「版本」：变化时上层应重建品牌层（参与 layoutSignature）。 */
  version: string
  dispose: () => void
}

/**
 * 画内置「风帆」默认徽标（零外部资源）。
 *
 * 造型：一根桅杆 + 两片受风张开的帆。用路径绘制，任意尺寸都清晰。
 */
export function drawDefaultSailMark(
  ctx: CanvasRenderingContext2D,
  cx: number,
  cy: number,
  size: number,
  color: string,
): void {
  const h = size
  const w = size * 0.82
  ctx.save()
  ctx.translate(cx, cy)
  ctx.fillStyle = color
  ctx.strokeStyle = color
  ctx.lineJoin = 'round'
  ctx.lineCap = 'round'

  // 桅杆
  ctx.lineWidth = Math.max(2, size * 0.035)
  ctx.beginPath()
  ctx.moveTo(0, -h * 0.46)
  ctx.lineTo(0, h * 0.46)
  ctx.stroke()

  // 左帆（迎风张开，内凹的三角面）
  ctx.beginPath()
  ctx.moveTo(-w * 0.04, -h * 0.4)
  ctx.quadraticCurveTo(-w * 0.42, -h * 0.02, -w * 0.06, h * 0.3)
  ctx.quadraticCurveTo(-w * 0.14, -h * 0.05, -w * 0.04, -h * 0.4)
  ctx.closePath()
  ctx.globalAlpha = 0.9
  ctx.fill()

  // 右帆（略大，呼应"风帆"）
  ctx.globalAlpha = 1
  ctx.beginPath()
  ctx.moveTo(w * 0.04, -h * 0.44)
  ctx.quadraticCurveTo(w * 0.46, h * 0.04, w * 0.06, h * 0.34)
  ctx.quadraticCurveTo(w * 0.16, -h * 0.02, w * 0.04, -h * 0.44)
  ctx.closePath()
  ctx.fill()

  // 船身短线
  ctx.beginPath()
  ctx.moveTo(-w * 0.3, h * 0.4)
  ctx.quadraticCurveTo(0, h * 0.52, w * 0.3, h * 0.4)
  ctx.stroke()
  ctx.restore()
}

/** 画品牌灯箱（前台背景墙）：Logo + 公司名 + 标语，底色由主色推导。 */
function drawBrandBackdrop(
  canvas: HTMLCanvasElement,
  brand: OfficeBrandInput,
  logo: HTMLImageElement | null,
): void {
  const width = canvas.width
  const height = canvas.height
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const accent = normalizeAccentColor(brand.accentColor)

  // 底：深色玻璃墙 + 主色渐变光晕
  const gradient = ctx.createLinearGradient(0, 0, width, height)
  gradient.addColorStop(0, '#16202b')
  gradient.addColorStop(1, '#0d141b')
  ctx.fillStyle = gradient
  ctx.fillRect(0, 0, width, height)

  const glow = ctx.createRadialGradient(width / 2, height * 0.46, 8, width / 2, height * 0.46, width * 0.55)
  glow.addColorStop(0, `${accent}55`)
  glow.addColorStop(1, `${accent}00`)
  ctx.fillStyle = glow
  ctx.fillRect(0, 0, width, height)

  // 主色横向光条（顶部与底部边缘留白，不遮文字）
  ctx.fillStyle = accent
  ctx.fillRect(width * 0.16, height * 0.08, width * 0.68, 4)
  ctx.globalAlpha = 0.55
  ctx.fillRect(width * 0.26, height * 0.9, width * 0.48, 3)
  ctx.globalAlpha = 1

  // Logo：有图用图，无图/加载失败画内置帆标
  const logoSize = height * 0.3
  const logoCx = width / 2
  const logoCy = height * 0.29
  if (logo) {
    const ratio = logo.width && logo.height ? logo.width / logo.height : 1
    const drawW = logoSize * Math.min(1.6, Math.max(0.7, ratio))
    const drawH = drawW / Math.max(0.2, ratio)
    ctx.drawImage(logo, logoCx - drawW / 2, logoCy - drawH / 2, drawW, drawH)
  } else {
    drawDefaultSailMark(ctx, logoCx, logoCy, logoSize, '#f4f8fc')
  }

  // 公司名
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillStyle = '#f7fafc'
  ctx.font = '700 56px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  const name = brand.name || ''
  if (name) {
    let shown = name
    const maxWidth = width * 0.82
    if (ctx.measureText(shown).width > maxWidth) {
      while (shown.length > 1 && ctx.measureText(`${shown}…`).width > maxWidth) {
        shown = shown.slice(0, -1)
      }
      shown = `${shown}…`
    }
    ctx.fillText(shown, width / 2, height * 0.57)
  }

  // 标语（自动截断保护，确保完整落于灯箱可视区内）
  const slogan = brand.slogan || ''
  if (slogan) {
    ctx.fillStyle = '#c4d4e2'
    ctx.font = '500 32px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    let shownSlogan = slogan
    const maxSloganWidth = width * 0.84
    if (ctx.measureText(shownSlogan).width > maxSloganWidth) {
      while (shownSlogan.length > 1 && ctx.measureText(`${shownSlogan}…`).width > maxSloganWidth) {
        shownSlogan = shownSlogan.slice(0, -1)
      }
      shownSlogan = `${shownSlogan}…`
    }
    ctx.fillText(shownSlogan, width / 2, height * 0.77)
  }
}

/** 画入口玻璃门上的蚀刻 Logo（半透明、无底色，贴到玻璃上像磨砂蚀刻）。 */
function drawDoorEtching(
  canvas: HTMLCanvasElement,
  brand: OfficeBrandInput,
  logo: HTMLImageElement | null,
): void {
  const width = canvas.width
  const height = canvas.height
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  ctx.clearRect(0, 0, width, height)

  const cx = width / 2
  const cy = height * 0.42
  const size = height * 0.32
  ctx.globalAlpha = 0.72
  if (logo) {
    const ratio = logo.width && logo.height ? logo.width / logo.height : 1
    const drawW = size * Math.min(1.6, Math.max(0.7, ratio))
    const drawH = drawW / Math.max(0.2, ratio)
    ctx.drawImage(logo, cx - drawW / 2, cy - drawH / 2, drawW, drawH)
  } else {
    drawDefaultSailMark(ctx, cx, cy, size, '#eef4f9')
  }
  ctx.globalAlpha = 1

  // 公司名（蚀刻感：浅色 + 细描边）
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.font = '600 44px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  const name = brand.name || ''
  if (name) {
    let shown = name
    const maxWidth = width * 0.78
    if (ctx.measureText(shown).width > maxWidth) {
      while (shown.length > 1 && ctx.measureText(`${shown}…`).width > maxWidth) {
        shown = shown.slice(0, -1)
      }
      shown = `${shown}…`
    }
    ctx.fillStyle = 'rgba(240,246,251,0.9)'
    ctx.fillText(shown, cx, height * 0.72)
  }
}

/** 把位图转成 Canvas 可绘制的源（ImageBitmap 与 HTMLImageElement 都支持 drawImage）。 */
type DrawSource = CanvasImageSource & { width: number; height: number }

export interface BrandLayerOptions {
  brand?: OfficeBrandInput | null
  /** Logo 位图（由调用方异步加载后传入；null 走默认帆标）。 */
  logoBitmap?: DrawSource | null
  /** 背景墙尺寸（米）。 */
  wallWidth?: number
  wallHeight?: number
  /** 任务195/A106（8-DEF-4）：背景墙灯箱中心高度（米），显式高于后墙柜体与档案盒。 */
  wallCenterY?: number
  /**
   * 背景墙贴在哪一面（米）。
   *
   * 默认 -4.86 对应「房间后墙内侧」；调用方应传 `-(room.depth/2) + 0.14`，
   * 这样换房间尺寸也不会浮在墙外或被墙挡住。
   */
  wallZ?: number
  /** 入口门蚀刻的位置（米），默认 (-4.6, 1.6, 2.4)。 */
  doorPosition?: { x: number; y: number; z: number }
}

/**
 * 构建品牌层：前台背景墙 + 入口磨砂玻璃门蚀刻。
 *
 * 返回的 root 由场景挂到 L2 单部门视图（总览下缩放后读不出品牌细节，
 * 品牌视觉属于"进入公司后的第一印象"，放在 L2 才对）。
 */
export function buildOfficeBrandLayer(options: BrandLayerOptions = {}): OfficeBrandLayer {
  const brand = options.brand ?? {}
  const accent = normalizeAccentColor(brand.accentColor)
  const wallWidth = options.wallWidth ?? 11.5
  const wallHeight = options.wallHeight ?? 3.1
  const wallCenterY = options.wallCenterY ?? wallHeight * 0.55
  const wallZ = options.wallZ ?? -4.86
  const doorPosition = options.doorPosition ?? { x: -4.6, y: 1.6, z: 2.4 }

  const root = new THREE.Group()
  root.name = 'office-brand-layer'
  const disposables: Array<{ dispose: () => void }> = []
  const track = <T extends { dispose: () => void }>(resource: T): T => {
    disposables.push(resource)
    return resource
  }

  // ---- 前台主背景墙灯箱 ----
  const backdropCanvas = document.createElement('canvas')
  backdropCanvas.width = 1024
  backdropCanvas.height = 384
  drawBrandBackdrop(
    backdropCanvas,
    brand,
    (options.logoBitmap as unknown as HTMLImageElement) ?? null,
  )
  const backdropTexture = track(new THREE.CanvasTexture(backdropCanvas))
  backdropTexture.colorSpace = THREE.SRGBColorSpace
  backdropTexture.minFilter = THREE.LinearFilter
  backdropTexture.generateMipmaps = false
  const backdropMaterial = track(
    new THREE.MeshBasicMaterial({ map: backdropTexture, toneMapped: false }),
  )
  const backdrop = new THREE.Mesh(track(new THREE.PlaneGeometry(wallWidth, wallHeight)), backdropMaterial)
  // 任务195/A106（8-DEF-4）：贴在后墙中上部（wallCenterY = 2.52m），高于两侧矮柜（≤1.1m），
  // 从 52° 俯视机位看公司名与标语 100% 无遮挡。
  backdrop.position.set(0, wallCenterY, wallZ)
  backdrop.name = 'brand-backdrop'
  root.add(backdrop)

  // 主色灯带：沿灯箱上下外框边缘排布（不压过中间 Logo 与标语文字）。
  const stripMaterial = track(
    new THREE.MeshBasicMaterial({ color: accent, transparent: true, opacity: 0.85 }),
  )
  const stripGeometry = track(new THREE.BoxGeometry(wallWidth * 0.94, 0.045, 0.045))
  const edgeOffset = Math.max(0.28, wallHeight / 2 - 0.04)
  for (const offset of [edgeOffset, -edgeOffset]) {
    const strip = new THREE.Mesh(stripGeometry, stripMaterial)
    strip.position.set(0, wallCenterY + offset, wallZ + 0.03)
    root.add(strip)
  }

  // ---- 入口磨砂玻璃门蚀刻 ----
  const doorCanvas = document.createElement('canvas')
  doorCanvas.width = 512
  doorCanvas.height = 768
  drawDoorEtching(
    doorCanvas,
    brand,
    (options.logoBitmap as unknown as HTMLImageElement) ?? null,
  )
  const doorTexture = track(new THREE.CanvasTexture(doorCanvas))
  doorTexture.colorSpace = THREE.SRGBColorSpace
  doorTexture.minFilter = THREE.LinearFilter
  doorTexture.generateMipmaps = false
  const doorMaterial = track(
    new THREE.MeshBasicMaterial({
      map: doorTexture,
      transparent: true,
      opacity: 0.9,
      depthWrite: false,
    }),
  )
  const door = new THREE.Mesh(track(new THREE.PlaneGeometry(2.0, 3.0)), doorMaterial)
  // 房间左侧的磨砂玻璃门片（与 OfficeRoomBuilder 的门片同位置，略微前移避免 z-fighting）。
  door.rotation.y = Math.PI / 2
  door.position.set(doorPosition.x, doorPosition.y, doorPosition.z)
  door.name = 'brand-door-etching'
  root.add(door)

  return {
    root,
    version: brandVersionOf(brand),
    dispose() {
      for (const resource of disposables) resource.dispose()
    },
  }
}
