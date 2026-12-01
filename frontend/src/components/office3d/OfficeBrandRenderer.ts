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

import type { OfficeCompanyBrand } from '@/api/officeCollaboration'

/** 品牌渲染所需的最小输入（与后端白名单 DTO 对齐）。 */
export interface OfficeBrandInput {
  name?: string
  slogan?: string
  accentColor?: string
  logoUrl?: string
}

/** 品牌层句柄。 */
export interface OfficeBrandLayer {
  root: THREE.Group
  /** 品牌「版本」：变化时上层应重建品牌层（参与 layoutSignature）。 */
  version: string
  dispose: () => void
}

/** 企业主色兜底：未配置时用产品主色（与 TDesign 品牌色一致）。 */
export const DEFAULT_ACCENT_COLOR = '#0052d9'

/** 校验并规范化 Hex 主色（不合法时回落默认色，绝不把非法值喂给 three）。 */
export function normalizeAccentColor(raw?: string): string {
  if (!raw) return DEFAULT_ACCENT_COLOR
  const value = raw.trim()
  return /^#[0-9a-fA-F]{6}$/.test(value) ? value.toLowerCase() : DEFAULT_ACCENT_COLOR
}

/** 品牌版本串：参与 layoutSignature，变化即重建品牌层。 */
export function brandVersionOf(brand?: OfficeBrandInput | null): string {
  if (!brand) return 'none'
  return [
    brand.name || '',
    brand.slogan || '',
    normalizeAccentColor(brand.accentColor),
    brand.logoUrl || '',
  ].join('|')
}

/** 从白名单 DTO 取品牌输入。 */
export function brandInputFrom(brand?: OfficeCompanyBrand | null): OfficeBrandInput {
  if (!brand) return {}
  return {
    name: brand.name,
    slogan: brand.slogan,
    accentColor: brand.accent_color,
    logoUrl: brand.logo_url,
  }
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

  // 主色横向光条（顶部与底部）
  ctx.fillStyle = accent
  ctx.fillRect(width * 0.18, height * 0.1, width * 0.64, 3)
  ctx.globalAlpha = 0.5
  ctx.fillRect(width * 0.28, height * 0.86, width * 0.44, 2)
  ctx.globalAlpha = 1

  // Logo：有图用图，无图/加载失败画内置帆标
  const logoSize = height * 0.34
  const logoCx = width / 2
  const logoCy = height * 0.34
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
  ctx.font = '700 58px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  const name = brand.name || ''
  if (name) {
    let shown = name
    const maxWidth = width * 0.8
    if (ctx.measureText(shown).width > maxWidth) {
      while (shown.length > 1 && ctx.measureText(`${shown}…`).width > maxWidth) {
        shown = shown.slice(0, -1)
      }
      shown = `${shown}…`
    }
    ctx.fillText(shown, width / 2, height * 0.62)
  }

  // 标语
  const slogan = brand.slogan || ''
  if (slogan) {
    ctx.fillStyle = '#a9bbcb'
    ctx.font = '400 32px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(slogan, width / 2, height * 0.75)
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

/**
 * 异步加载受鉴权保护的 Logo 为位图。
 *
 * 用 `fetch` + `createImageBitmap` 而不是 `THREE.TextureLoader`：
 * Logo 端点要求 `Authorization: Bearer`，且必须同源（避免污染 canvas）。
 * 任何失败都返回 null，由调用方走兜底徽标。
 */
export async function loadLogoBitmap(logoUrl?: string): Promise<ImageBitmap | null> {
  if (!logoUrl || typeof fetch !== 'function' || typeof createImageBitmap !== 'function') return null
  try {
    const token = (typeof localStorage !== 'undefined' && localStorage.getItem('weknora_token')) || ''
    const response = await fetch(logoUrl, {
      method: 'GET',
      credentials: 'same-origin',
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    })
    if (!response.ok) return null
    const blob = await response.blob()
    // 只接受位图：显式拒绝 SVG（服务端已挡，这里再兜一层）。
    if (!/^image\/(png|jpeg|webp)$/.test(blob.type)) return null
    return await createImageBitmap(blob)
  } catch {
    return null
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
  // 贴在后墙（房间后侧），朝 +Z 面对相机。
  // 高度取 0.55×墙高：正好压在「窗户上方的墙 + 窗玻璃上缘」，不会被窗下柜体挡住。
  backdrop.position.set(0, wallHeight * 0.55, wallZ)
  backdrop.name = 'brand-backdrop'
  root.add(backdrop)

  // 主色灯带：背景墙上下各一条，给「发光字」的观感。
  const stripMaterial = track(
    new THREE.MeshBasicMaterial({ color: accent, transparent: true, opacity: 0.85 }),
  )
  const stripGeometry = track(new THREE.BoxGeometry(wallWidth * 0.82, 0.05, 0.05))
  for (const offset of [0.32, -0.32]) {
    const strip = new THREE.Mesh(stripGeometry, stripMaterial)
    strip.position.set(0, wallHeight * 0.55 + offset, wallZ + 0.04)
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
