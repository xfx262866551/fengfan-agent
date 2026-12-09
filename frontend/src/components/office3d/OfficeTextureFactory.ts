/**
 * 手工黏土 / 陶土摆件风格程序化纹理与有机形变工厂（OfficeTextureFactory）：
 *
 * 严格遵循高级干净泥塑质感准则：
 *   1. 全材质零金属度（metalness = 0）、无玻璃与强镜面反光；
 *   2. 凹凸位置手工上色微偏移（clayColorShiftMap）：模拟矿物泥釉手工晕染的不均匀层次；
 *   3. 细微捏痕与极克制的淡淡指纹凹凸贴图（clayPinchBumpMap）：少量干净，绝不显脏；
 *   4. 高粗糙度 + 凸起边缘微弱提亮粗糙度贴图（clayRoughnessMap）：哑光绒面中带温柔边缘光；
 *   5. 几何体手捏有机微形变工具（sculptClayGeometry）：打破工业 CAD 完美对称，保留圆润体积剪影。
 */
import * as THREE from 'three'
import { getOfficeCatalogCopy } from '../../i18n/officeCatalogCopy.ts'

export type StudioBoardTheme = 'hq' | 'tech' | 'design' | 'marketing'

export type StyleFloorKind =
  | 'walnut'
  | 'antistatic'
  | 'terrazzo'
  | 'soundstage'
  | 'mahogany_plaid'
  | 'tactical_radar'
  | 'birch_studio'
  | 'cafe_checker'

export type StyleMuralKind =
  | 'oriental_scroll'
  | 'server_telemetry'
  | 'color_swatches'
  | 'ops_panoramic'
  | 'kanban_sprint'

export interface OfficeTexturePack {
  /** 手工上色不均的微色偏漫反射底图（中性高明度，与大地色相乘显色） */
  clayColorShiftMap: THREE.CanvasTexture | null
  /** 细微捏痕 + 稀疏淡淡指纹的通用泥塑凹凸贴图 */
  clayPinchBumpMap: THREE.CanvasTexture | null
  /** 高粗糙度底面 + 凸起微弱光滑提亮的粗糙度贴图 */
  clayRoughnessMap: THREE.CanvasTexture | null
  /** 手工雕刻木纹陶土板贴图（地板/桌面，哑光泥塑版） */
  clayWoodMap: THREE.CanvasTexture | null
  clayWoodBump: THREE.CanvasTexture | null
  /** 手捏窑变石板 / 陶砖庭院铺装（低饱和大地色，柔软圆润勾缝） */
  clayStoneTileMap: THREE.CanvasTexture | null
  clayStoneTileBump: THREE.CanvasTexture | null
  /** 手工捏制粗陶地毯编织凹凸贴图（哑光毛毡/针织泥感） */
  clayRugMap: THREE.CanvasTexture | null
  clayRugBump: THREE.CanvasTexture | null
  /** 细微针织/软泥衣物凹凸贴图（小人毛衣与裤装） */
  clayFabricBump: THREE.CanvasTexture | null
  /** 手工绘制哑光陶彩水波纹（庭院浅水钵，零镜面反光） */
  clayPondMap: THREE.CanvasTexture | null
  /** 手工陶泥牌匾 / 迎宾台立面贴图 */
  clayPlaqueMap: THREE.CanvasTexture | null
  /** 部门手绘哑光水粉/陶彩小屏贴图（柔和低饱和插画风，无刺眼屏幕反光） */
  screenTextures: Record<StudioBoardTheme, THREE.CanvasTexture | null>
  /** 部门手捏软木/陶土墙面展板贴图 */
  boardTextures: Record<StudioBoardTheme, THREE.CanvasTexture | null>
  /** 8 大部门空间专属高辨识度地面材质贴图 */
  styleFloorMaps: Record<StyleFloorKind, THREE.CanvasTexture | null>
  /** 部门空间专属主题背景巨幕/壁画贴图 */
  styleMuralMaps: Record<StyleMuralKind, THREE.CanvasTexture | null>
  dispose: () => void
}

function mulberry32(seed: number): () => number {
  let a = seed >>> 0
  return () => {
    a = (a + 0x6d2b79f5) >>> 0
    let t = Math.imul(a ^ (a >>> 15), 1 | a)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

function makeCanvas(w: number, h: number): [HTMLCanvasElement, CanvasRenderingContext2D] | null {
  if (typeof document === 'undefined') return null
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  return [canvas, ctx]
}

function wrapTexture(
  canvas: HTMLCanvasElement,
  repeatX: number,
  repeatY: number,
  srgb: boolean,
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture {
  const tex = new THREE.CanvasTexture(canvas)
  tex.wrapS = THREE.RepeatWrapping
  tex.wrapT = THREE.RepeatWrapping
  tex.repeat.set(repeatX, repeatY)
  tex.anisotropy = Math.min(4, Math.max(1, maxAniso))
  tex.colorSpace = srgb ? THREE.SRGBColorSpace : THREE.NoColorSpace
  tex.needsUpdate = true
  registry.push(tex)
  return tex
}

/**
 * 手捏有机形变修饰器（拒绝工业 CAD 完美规整造型）：
 * 对网格顶点施加极柔和、低频、连续的自然不对称起伏与微胖轮廓，再重算平滑法线，
 * 既保证干净优雅的剪影与体积感，又带有真实手工捏塑的温度。
 */
export function sculptClayGeometry<T extends THREE.BufferGeometry>(
  geometry: T,
  options: {
    amplitude?: number
    frequency?: number
    seed?: number
    taperY?: number
    pinchY?: number
  } = {},
): T {
  const pos = geometry.getAttribute('position')
  if (!pos) return geometry

  const amp = options.amplitude ?? 0.016
  const freq = options.frequency ?? 2.3
  const seed = options.seed ?? 1.7
  const taperY = options.taperY ?? 0
  const pinchY = options.pinchY ?? 0

  geometry.computeBoundingBox()
  const bb = geometry.boundingBox
  const minY = bb ? bb.min.y : -0.5
  const heightY = bb ? Math.max(0.001, bb.max.y - bb.min.y) : 1

  for (let i = 0; i < pos.count; i += 1) {
    let x = pos.getX(i)
    let y = pos.getY(i)
    let z = pos.getZ(i)

    const normY = (y - minY) / heightY // 0..1

    // 轻微手工捏塑收腰/上窄下宽自然轮廓
    if (taperY !== 0) {
      const s = 1 + (0.5 - normY) * taperY
      x *= s
      z *= s
    }
    if (pinchY !== 0) {
      const belly = Math.sin(normY * Math.PI) * pinchY
      x *= 1 + belly
      z *= 1 + belly
    }

    // 极柔和低频有机波（模拟手指按压与泥坯自然收缩，避免锯齿噪点）
    const w1 = Math.sin(x * freq + seed * 1.3) * Math.cos(y * (freq * 0.9) + seed)
    const w2 = Math.cos(z * freq - seed * 0.7) * Math.sin((x + z) * (freq * 0.65) + seed * 2.1)
    const w3 = Math.sin((x - z) * (freq * 0.8) + y * 1.4 + seed)

    x += (w1 * 0.6 + w3 * 0.4) * amp
    y += (w2 * 0.45) * amp
    z += (w2 * 0.6 - w1 * 0.4) * amp

    pos.setXYZ(i, x, y, z)
  }

  pos.needsUpdate = true
  geometry.computeVertexNormals()
  return geometry
}

/** 将任意部门色柔化为低饱和高级大地陶土釉色，避免出现荧光或生硬纯色 */
export function toEarthClayColor(hex: string, warmth = 0.28): THREE.Color {
  const c = new THREE.Color(hex)
  const hsl = { h: 0, s: 0, l: 0 }
  c.getHSL(hsl)
  // 压低饱和度至高级莫兰迪/大地陶土区间，并将明度收敛到温润干净的泥塑范围
  const mutedS = Math.min(0.36, hsl.s * 0.64)
  const mutedL = THREE.MathUtils.clamp(hsl.l * 0.84 + 0.11, 0.42, 0.74)
  c.setHSL(hsl.h, mutedS, mutedL)
  return c.lerp(new THREE.Color('#e3d4c0'), warmth)
}

/** 1. 手工上色不均微色偏贴图（凹凸位置带极其干净克制的暖赭/淡灰釉色偏移） */
function createClayColorShiftMap(
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const pair = makeCanvas(512, 512)
  if (!pair) return null
  const [canvas, ctx] = pair
  const rng = mulberry32(10139)

  ctx.fillStyle = '#f6f3ee'
  ctx.fillRect(0, 0, 512, 512)

  // 柔和手工涂抹釉泥晕染块（极低对比度，保持干净高级）
  for (let i = 0; i < 64; i += 1) {
    const x = rng() * 512
    const y = rng() * 512
    const r = 46 + rng() * 98
    const g = ctx.createRadialGradient(x, y, 4, x, y, r)
    const warm = i % 3 !== 0
    g.addColorStop(0, warm ? 'rgba(222, 202, 178, 0.14)' : 'rgba(255, 253, 249, 0.16)')
    g.addColorStop(1, 'rgba(246, 243, 238, 0)')
    ctx.fillStyle = g
    ctx.fillRect(x - r, y - r, r * 2, r * 2)
  }

  // 极淡矿物细砂点（自然泥坯质感，密度克制不显脏）
  for (let i = 0; i < 320; i += 1) {
    const x = rng() * 512
    const y = rng() * 512
    ctx.fillStyle = i % 2 === 0 ? 'rgba(138, 114, 92, 0.07)' : 'rgba(255, 255, 255, 0.11)'
    ctx.fillRect(x, y, 1.4, 1.4)
  }

  return wrapTexture(canvas, 1.5, 1.5, true, maxAniso, registry)
}

/** 2. 细微手捏按痕 + 稀疏淡淡指纹凹凸贴图（克制干净，避免显脏） */
function createClayPinchBumpMap(
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const pair = makeCanvas(512, 512)
  if (!pair) return null
  const [canvas, ctx] = pair
  const rng = mulberry32(28411)

  ctx.fillStyle = '#868686'
  ctx.fillRect(0, 0, 512, 512)

  // 少量柔和拇指轻压起伏（模拟手工捏坯微凹凸）
  for (let i = 0; i < 24; i += 1) {
    const x = rng() * 512
    const y = rng() * 512
    const rx = 28 + rng() * 56
    const grad = ctx.createRadialGradient(x, y, 2, x, y, rx)
    const pressed = i % 2 === 0
    grad.addColorStop(0, pressed ? 'rgba(98, 98, 98, 0.24)' : 'rgba(176, 176, 176, 0.22)')
    grad.addColorStop(0.65, pressed ? 'rgba(116, 116, 116, 0.08)' : 'rgba(154, 154, 154, 0.08)')
    grad.addColorStop(1, 'rgba(134, 134, 134, 0)')
    ctx.fillStyle = grad
    ctx.fillRect(x - rx, y - rx, rx * 2, rx * 2)
  }

  // 仅 4 处极稀疏、极淡的手工指纹弧线（克制留白，绝不脏乱）
  const prints: Array<[number, number, number, number]> = [
    [118, 136, 0.35, 36],
    [368, 172, -0.52, 32],
    [194, 384, 0.78, 34],
    [408, 392, -0.25, 30],
  ]
  for (const [cx, cy, angle, radius] of prints) {
    ctx.save()
    ctx.translate(cx, cy)
    ctx.rotate(angle)
    for (let r = 5; r <= radius; r += 4.2) {
      const fade = 1 - r / (radius + 6)
      ctx.strokeStyle = `rgba(182, 182, 182, ${(0.14 * fade).toFixed(3)})`
      ctx.lineWidth = 1.25
      ctx.beginPath()
      ctx.ellipse(0, 0, r * 1.18, r * 0.72, 0, -Math.PI * 0.78, Math.PI * 0.62)
      ctx.stroke()

      ctx.strokeStyle = `rgba(92, 92, 92, ${(0.11 * fade).toFixed(3)})`
      ctx.lineWidth = 1.0
      ctx.beginPath()
      ctx.ellipse(0, 1.4, r * 1.18, r * 0.72, 0, -Math.PI * 0.74, Math.PI * 0.58)
      ctx.stroke()
    }
    ctx.restore()
  }

  return wrapTexture(canvas, 1.5, 1.5, false, maxAniso, registry)
}

/** 3. 高粗糙度泥塑粗糙度贴图（主体 0.86-0.93 柔哑，仅少量手捏微凸处柔和降至 ~0.76） */
function createClayRoughnessMap(
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const pair = makeCanvas(256, 256)
  if (!pair) return null
  const [canvas, ctx] = pair
  const rng = mulberry32(39017)

  // 灰度 228/255 ≈ 0.89 柔和哑光底
  ctx.fillStyle = 'rgb(228, 228, 228)'
  ctx.fillRect(0, 0, 256, 256)

  for (let i = 0; i < 28; i += 1) {
    const x = rng() * 256
    const y = rng() * 256
    const r = 20 + rng() * 44
    const g = ctx.createRadialGradient(x, y, 2, x, y, r)
    // 凸起轻微抛光处略低粗糙度（~0.77），凹处略更哑（~0.95）
    const raised = i % 2 === 0
    g.addColorStop(0, raised ? 'rgba(196, 196, 196, 0.42)' : 'rgba(244, 244, 244, 0.36)')
    g.addColorStop(1, 'rgba(228, 228, 228, 0)')
    ctx.fillStyle = g
    ctx.fillRect(x - r, y - r, r * 2, r * 2)
  }

  return wrapTexture(canvas, 1.5, 1.5, false, maxAniso, registry)
}

/** 4. 手工木纹陶土板（哑光暖木泥，无漆面反光，柔和手工刻槽） */
function createClayWoodPair(
  maxAniso: number,
  registry: THREE.Texture[],
): { map: THREE.CanvasTexture | null; bump: THREE.CanvasTexture | null } {
  const albedo = makeCanvas(512, 512)
  const bump = makeCanvas(512, 512)
  if (!albedo || !bump) return { map: null, bump: null }
  const [aCanvas, actx] = albedo
  const [bCanvas, bctx] = bump
  const rng = mulberry32(60143)

  actx.fillStyle = '#d3b697'
  actx.fillRect(0, 0, 512, 512)
  bctx.fillStyle = '#929292'
  bctx.fillRect(0, 0, 512, 512)

  const rows = 6
  const cols = 3
  const ph = 512 / rows
  const pw = 512 / cols
  const earthWoods = ['#d5b99b', '#ccb091', '#dbc2a6', '#c6a786', '#d1b495']

  for (let r = 0; r < rows; r += 1) {
    const shift = (r % 2) * (pw * 0.5)
    for (let c = -1; c <= cols; c += 1) {
      const x = c * pw + shift
      const y = r * ph
      const tone = earthWoods[Math.floor(rng() * earthWoods.length)]!
      actx.fillStyle = tone
      actx.fillRect(x + 2, y + 2, pw - 4, ph - 4)

      // 柔和泥塑手绘木纹（边缘柔和无锐利硬线）
      for (let f = 0; f < 7; f += 1) {
        const fy = y + 8 + (f / 7) * (ph - 16)
        actx.strokeStyle = f % 2 === 0 ? 'rgba(118, 84, 54, 0.11)' : 'rgba(255, 245, 232, 0.09)'
        actx.lineWidth = 1.6
        actx.beginPath()
        actx.moveTo(x + 4, fy)
        actx.bezierCurveTo(
          x + pw * 0.35,
          fy + (rng() - 0.5) * 4,
          x + pw * 0.7,
          fy + (rng() - 0.5) * 4,
          x + pw - 4,
          fy,
        )
        actx.stroke()
      }

      // 圆润柔和板缝（模拟黏土压痕）
      actx.strokeStyle = 'rgba(110, 82, 56, 0.22)'
      actx.lineWidth = 2.6
      actx.strokeRect(x + 1.5, y + 1.5, pw - 3, ph - 3)

      bctx.fillStyle = '#b4b4b4'
      bctx.fillRect(x + 3, y + 3, pw - 6, ph - 6)
      bctx.strokeStyle = '#5c5c5c'
      bctx.lineWidth = 3.2
      bctx.strokeRect(x + 1.5, y + 1.5, pw - 3, ph - 3)
    }
  }

  return {
    map: wrapTexture(aCanvas, 2.5, 2.2, true, maxAniso, registry),
    bump: wrapTexture(bCanvas, 2.5, 2.2, false, maxAniso, registry),
  }
}

/** 5. 手工陶砖 / 粗砂石庭院铺装（暖砂岩大地色，柔和倒角缝隙） */
function createClayStoneTilePair(
  maxAniso: number,
  registry: THREE.Texture[],
): { map: THREE.CanvasTexture | null; bump: THREE.CanvasTexture | null } {
  const albedo = makeCanvas(512, 512)
  const bump = makeCanvas(512, 512)
  if (!albedo || !bump) return { map: null, bump: null }
  const [aCanvas, actx] = albedo
  const [bCanvas, bctx] = bump
  const rng = mulberry32(77351)

  actx.fillStyle = '#dfd4c4'
  actx.fillRect(0, 0, 512, 512)
  bctx.fillStyle = '#828282'
  bctx.fillRect(0, 0, 512, 512)

  const grid = 4
  const tile = 512 / grid
  const shades = ['#e7ddce', '#e1d6c5', '#ebe2d4', '#dcd0be']
  for (let gx = 0; gx < grid; gx += 1) {
    for (let gy = 0; gy < grid; gy += 1) {
      const x = gx * tile
      const y = gy * tile
      actx.fillStyle = shades[(gx * 3 + gy * 7) % shades.length]!
      actx.beginPath()
      actx.roundRect(x + 3, y + 3, tile - 6, tile - 6, 12)
      actx.fill()

      bctx.fillStyle = '#bcbcbc'
      bctx.beginPath()
      bctx.roundRect(x + 4, y + 4, tile - 8, tile - 8, 12)
      bctx.fill()
    }
  }

  // 极其柔和的手工陶泥晕染与细腻陶土矿点
  for (let i = 0; i < 240; i += 1) {
    const x = rng() * 512
    const y = rng() * 512
    const r = 1.0 + rng() * 2.4
    actx.fillStyle = i % 3 === 0 ? 'rgba(154, 130, 106, 0.14)' : 'rgba(255, 252, 246, 0.22)'
    actx.beginPath()
    actx.arc(x, y, r, 0, Math.PI * 2)
    actx.fill()
  }

  return {
    map: wrapTexture(aCanvas, 4.5, 4.0, true, maxAniso, registry),
    bump: wrapTexture(bCanvas, 4.5, 4.0, false, maxAniso, registry),
  }
}

/** 6. 哑光毛毡 / 陶泥编织地毯（柔和针织纹，支持大地色系染色） */
function createClayRugPair(
  maxAniso: number,
  registry: THREE.Texture[],
): { map: THREE.CanvasTexture | null; bump: THREE.CanvasTexture | null } {
  const albedo = makeCanvas(256, 256)
  const bump = makeCanvas(256, 256)
  if (!albedo || !bump) return { map: null, bump: null }
  const [aCanvas, actx] = albedo
  const [bCanvas, bctx] = bump
  const rng = mulberry32(91127)

  actx.fillStyle = '#f2eee7'
  actx.fillRect(0, 0, 256, 256)
  bctx.fillStyle = '#888888'
  bctx.fillRect(0, 0, 256, 256)

  for (let y = 0; y < 256; y += 6) {
    for (let x = 0; x < 256; x += 6) {
      const alt = ((x / 6 + y / 6) | 0) % 2 === 0
      const shade = alt ? 240 + Math.floor(rng() * 10) : 226 + Math.floor(rng() * 10)
      actx.fillStyle = `rgb(${shade},${shade - 2},${shade - 5})`
      actx.fillRect(x, y, 5, 5)
      const bv = alt ? 172 : 112
      bctx.fillStyle = `rgb(${bv},${bv},${bv})`
      bctx.fillRect(x, y, 5, 5)
    }
  }
  // 温柔圆角手工包边线
  actx.strokeStyle = 'rgba(255, 253, 248, 0.55)'
  actx.lineWidth = 10
  actx.strokeRect(12, 12, 232, 232)

  return {
    map: wrapTexture(aCanvas, 1.5, 1.5, true, maxAniso, registry),
    bump: wrapTexture(bCanvas, 2.5, 2.5, false, maxAniso, registry),
  }
}

/** 7. 细微毛衣针织与手捏衣物凹凸贴图 */
function createClayFabricBump(
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const pair = makeCanvas(128, 128)
  if (!pair) return null
  const [canvas, ctx] = pair

  ctx.fillStyle = '#828282'
  ctx.fillRect(0, 0, 128, 128)
  for (let y = 0; y < 128; y += 4) {
    for (let x = 0; x < 128; x += 4) {
      const alt = ((x / 4 + y / 4) | 0) % 2 === 0
      ctx.fillStyle = alt ? '#a6a6a6' : '#646464'
      ctx.fillRect(x, y, 3, 3)
    }
  }
  return wrapTexture(canvas, 3.5, 3.5, false, maxAniso, registry)
}

/** 8. 手绘哑光陶彩静水池纹理（柔和低饱和鼠尾草蓝陶泥画感，绝非玻璃镜面） */
function createClayPondMap(
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const pair = makeCanvas(256, 256)
  if (!pair) return null
  const [canvas, ctx] = pair

  const grad = ctx.createRadialGradient(128, 128, 12, 128, 128, 128)
  grad.addColorStop(0, '#9fc3c8')
  grad.addColorStop(0.6, '#7ea6ae')
  grad.addColorStop(1, '#648992')
  ctx.fillStyle = grad
  ctx.fillRect(0, 0, 256, 256)

  for (const r of [28, 56, 86, 112]) {
    ctx.strokeStyle = 'rgba(242, 246, 245, 0.28)'
    ctx.lineWidth = 3.2
    ctx.beginPath()
    ctx.arc(128, 128, r, 0, Math.PI * 2)
    ctx.stroke()
  }
  return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
}

/** 9. 手工窑烧陶泥迎宾牌匾贴图（低饱和暖陶 + 浮雕刻字风） */
function createClayPlaqueMap(
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const pair = makeCanvas(512, 160)
  if (!pair) return null
  const [canvas, ctx] = pair

  ctx.fillStyle = '#e5d8c6'
  ctx.fillRect(0, 0, 512, 160)
  for (let x = 0; x < 512; x += 22) {
    ctx.fillStyle = 'rgba(164, 134, 102, 0.14)'
    ctx.fillRect(x, 0, 6, 160)
  }
  ctx.fillStyle = '#6c5a49'
  ctx.beginPath()
  ctx.roundRect(128, 36, 256, 88, 22)
  ctx.fill()
  ctx.strokeStyle = '#efe5d6'
  ctx.lineWidth = 5
  ctx.stroke()

  ctx.fillStyle = '#f5ede0'
  ctx.font = '700 28px "Segoe UI", "PingFang SC", sans-serif'
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillText(getOfficeCatalogCopy().builder.plaqueLabel, 256, 81)

  return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
}

/** 10. 部门手绘哑光水粉小屏画面（柔和温暖不刺眼，拒绝冷冽玻璃反光） */
function createClayScreenTexture(
  theme: StudioBoardTheme,
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const pair = makeCanvas(256, 144)
  if (!pair) return null
  const [canvas, ctx] = pair

  // 柔和低饱和石板陶土底面
  ctx.fillStyle = '#48505a'
  ctx.fillRect(0, 0, 256, 144)
  ctx.fillStyle = '#5a636e'
  ctx.fillRect(0, 0, 256, 20)
  for (const [idx, c] of ['#d68b7a', '#dfb874', '#8fb69c'].entries()) {
    ctx.fillStyle = c
    ctx.beginPath()
    ctx.arc(14 + idx * 12, 10, 3.2, 0, Math.PI * 2)
    ctx.fill()
  }

  if (theme === 'tech') {
    const lines = ['#99c2bd', '#d9b98b', '#b8a9c9', '#9ab8cc', '#c9bdb0']
    for (let i = 0; i < 6; i += 1) {
      ctx.fillStyle = lines[i % lines.length]!
      ctx.beginPath()
      ctx.roundRect(22 + (i % 3) * 16, 32 + i * 16, 76 + ((i * 23) % 86), 8, 4)
      ctx.fill()
    }
  } else if (theme === 'design') {
    ctx.fillStyle = '#ece3d5'
    ctx.beginPath()
    ctx.roundRect(22, 30, 140, 96, 10)
    ctx.fill()
    ctx.fillStyle = '#c88066'
    ctx.beginPath()
    ctx.arc(76, 76, 26, 0, Math.PI * 2)
    ctx.fill()
    ctx.fillStyle = '#87a896'
    ctx.beginPath()
    ctx.roundRect(114, 48, 34, 56, 8)
    ctx.fill()
    const dots = ['#d8b27c', '#c88066', '#87a896', '#8fa8bd']
    dots.forEach((d, idx) => {
      ctx.fillStyle = d
      ctx.beginPath()
      ctx.roundRect(180, 32 + idx * 24, 52, 16, 6)
      ctx.fill()
    })
  } else if (theme === 'marketing') {
    const bars = [28, 46, 38, 62, 52, 72]
    bars.forEach((bh, bi) => {
      ctx.fillStyle = bi % 2 === 0 ? '#d8b27c' : '#8fb69c'
      ctx.beginPath()
      ctx.roundRect(24 + bi * 35, 128 - bh, 22, bh, 6)
      ctx.fill()
    })
  } else {
    const cards = ['#95b5a2', '#d8b482', '#9fb3c4']
    cards.forEach((col, ci) => {
      ctx.fillStyle = '#58626e'
      ctx.beginPath()
      ctx.roundRect(14 + ci * 78, 30, 70, 38, 8)
      ctx.fill()
      ctx.fillStyle = col
      ctx.beginPath()
      ctx.roundRect(22 + ci * 78, 42, 42, 10, 5)
      ctx.fill()
    })
    ctx.strokeStyle = '#e5ccb0'
    ctx.lineWidth = 4
    ctx.lineCap = 'round'
    ctx.beginPath()
    ctx.moveTo(22, 118)
    ctx.quadraticCurveTo(96, 82, 232, 92)
    ctx.stroke()
  }

  return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
}

/** 11. 部门手绘哑光软木/陶土墙面故事板贴图（低饱和泥塑水粉质感） */
function createClayBoardTexture(
  theme: StudioBoardTheme,
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const pair = makeCanvas(512, 256)
  if (!pair) return null
  const [canvas, ctx] = pair

  // 柔和暖亚麻泥板底色
  ctx.fillStyle = '#efe6d8'
  ctx.fillRect(0, 0, 512, 256)

  if (theme === 'design') {
    ctx.fillStyle = '#d2896e'
    ctx.beginPath()
    ctx.arc(110, 126, 56, 0, Math.PI * 2)
    ctx.fill()
    ctx.fillStyle = '#8da89a'
    ctx.beginPath()
    ctx.roundRect(198, 40, 128, 174, 18)
    ctx.fill()
    ctx.fillStyle = '#dec08c'
    ctx.beginPath()
    ctx.arc(262, 112, 34, 0, Math.PI * 2)
    ctx.fill()
    const swatches = ['#c88066', '#8da89a', '#8c9fb0', '#d8b682']
    swatches.forEach((sc, idx) => {
      ctx.fillStyle = sc
      ctx.beginPath()
      ctx.roundRect(356, 36 + idx * 48, 120, 34, 10)
      ctx.fill()
    })
  } else if (theme === 'tech') {
    const nodes: Array<[number, number, string]> = [
      [88, 128, '#8eaeb3'],
      [256, 76, '#b7a6c4'],
      [256, 180, '#8fb29b'],
      [420, 128, '#d9b584'],
    ]
    ctx.strokeStyle = '#9a8c7c'
    ctx.lineWidth = 6
    ctx.lineCap = 'round'
    ctx.beginPath()
    ctx.moveTo(88, 128)
    ctx.lineTo(256, 76)
    ctx.moveTo(88, 128)
    ctx.lineTo(256, 180)
    ctx.moveTo(256, 76)
    ctx.lineTo(420, 128)
    ctx.moveTo(256, 180)
    ctx.lineTo(420, 128)
    ctx.stroke()
    for (const [nx, ny, col] of nodes) {
      ctx.fillStyle = col
      ctx.beginPath()
      ctx.roundRect(nx - 46, ny - 26, 92, 52, 16)
      ctx.fill()
    }
  } else if (theme === 'marketing') {
    const bars = ['#d2896e', '#8eaeb3', '#8fb29b', '#dec08c']
    bars.forEach((col, i) => {
      ctx.fillStyle = '#e0d4c2'
      ctx.beginPath()
      ctx.roundRect(32, 36 + i * 48, 286, 32, 12)
      ctx.fill()
      ctx.fillStyle = col
      ctx.beginPath()
      ctx.roundRect(48 + i * 24, 42 + i * 48, 130 + (i % 2) * 42, 20, 10)
      ctx.fill()
    })
    ctx.lineWidth = 22
    ctx.strokeStyle = '#d8ccb9'
    ctx.beginPath()
    ctx.arc(412, 128, 56, 0, Math.PI * 2)
    ctx.stroke()
    ctx.strokeStyle = '#8fb29b'
    ctx.beginPath()
    ctx.arc(412, 128, 56, -Math.PI / 2, Math.PI * 0.65)
    ctx.stroke()
    ctx.strokeStyle = '#d2896e'
    ctx.beginPath()
    ctx.arc(412, 128, 56, Math.PI * 0.72, Math.PI * 1.25)
    ctx.stroke()
  } else {
    // 总公司极简大地色几何泥塑壁画
    ctx.fillStyle = '#7b6c5c'
    ctx.beginPath()
    ctx.arc(154, 132, 68, 0, Math.PI * 2)
    ctx.fill()
    ctx.fillStyle = '#d4b387'
    ctx.beginPath()
    ctx.roundRect(216, 46, 152, 164, 24)
    ctx.fill()
    ctx.fillStyle = '#c48367'
    ctx.beginPath()
    ctx.arc(366, 148, 50, 0, Math.PI * 2)
    ctx.fill()
  }

  return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
}

/** 12. 8 套部门空间专属地面铺装贴图（远景俯视一眼区分建筑属性） */
function createStyleFloorTexture(
  kind: StyleFloorKind,
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const pair = makeCanvas(512, 512)
  if (!pair) return null
  const [canvas, ctx] = pair
  const rng = mulberry32(48271 + kind.length * 131)

  if (kind === 'walnut') {
    ctx.fillStyle = '#7e5338'
    ctx.fillRect(0, 0, 512, 512)
    const plankH = 64
    for (let row = 0; row < 8; row += 1) {
      const y = row * plankH
      ctx.fillStyle = row % 2 === 0 ? '#895b3e' : '#744b32'
      ctx.fillRect(0, y + 2, 512, plankH - 4)
      ctx.fillStyle = 'rgba(42, 24, 14, 0.45)'
      ctx.fillRect(0, y, 512, 2.5)
      const jointX = ((row * 173 + 90) % 420) + 40
      ctx.fillRect(jointX, y, 3, plankH)
      ctx.strokeStyle = 'rgba(218, 172, 130, 0.16)'
      ctx.lineWidth = 2
      for (let g = 0; g < 5; g += 1) {
        ctx.beginPath()
        const gy = y + 10 + g * 10
        ctx.moveTo(0, gy)
        ctx.bezierCurveTo(160, gy + (rng() - 0.5) * 8, 340, gy + (rng() - 0.5) * 8, 512, gy)
        ctx.stroke()
      }
    }
    return wrapTexture(canvas, 3.2, 2.8, true, maxAniso, registry)
  }

  if (kind === 'antistatic') {
    ctx.fillStyle = '#3d4c5e'
    ctx.fillRect(0, 0, 512, 512)
    const tile = 128
    for (let gx = 0; gx < 4; gx += 1) {
      for (let gy = 0; gy < 4; gy += 1) {
        const x = gx * tile
        const y = gy * tile
        ctx.fillStyle = (gx + gy) % 2 === 0 ? '#445569' : '#3a495b'
        ctx.fillRect(x + 3, y + 3, tile - 6, tile - 6)
        ctx.strokeStyle = 'rgba(125, 211, 252, 0.24)'
        ctx.lineWidth = 2
        ctx.strokeRect(x + 4, y + 4, tile - 8, tile - 8)
        ctx.fillStyle = 'rgba(186, 230, 253, 0.55)'
        for (const [cx, cy] of [
          [x + 11, y + 11],
          [x + tile - 11, y + 11],
          [x + 11, y + tile - 11],
          [x + tile - 11, y + tile - 11],
        ]) {
          ctx.beginPath()
          ctx.arc(cx, cy, 2.4, 0, Math.PI * 2)
          ctx.fill()
        }
      }
    }
    return wrapTexture(canvas, 4.2, 3.6, true, maxAniso, registry)
  }

  if (kind === 'terrazzo') {
    ctx.fillStyle = '#f5ece0'
    ctx.fillRect(0, 0, 512, 512)
    ctx.strokeStyle = 'rgba(212, 185, 156, 0.35)'
    ctx.lineWidth = 2
    ctx.strokeRect(2, 2, 508, 508)
    const chips = ['#e07a5f', '#81b29a', '#e9c46a', '#6d98ba', '#d4a373', '#b5838d']
    for (let i = 0; i < 240; i += 1) {
      const cx = rng() * 512
      const cy = rng() * 512
      const rx = 4 + rng() * 13
      const ry = 3 + rng() * 9
      ctx.save()
      ctx.translate(cx, cy)
      ctx.rotate(rng() * Math.PI)
      ctx.fillStyle = chips[i % chips.length]!
      ctx.globalAlpha = 0.72
      ctx.beginPath()
      ctx.ellipse(0, 0, rx, ry, 0, 0, Math.PI * 2)
      ctx.fill()
      ctx.restore()
    }
    ctx.globalAlpha = 1
    return wrapTexture(canvas, 3.0, 2.6, true, maxAniso, registry)
  }

  if (kind === 'soundstage') {
    ctx.fillStyle = '#38353e'
    ctx.fillRect(0, 0, 512, 512)
    for (let i = 0; i < 420; i += 1) {
      ctx.fillStyle = i % 2 === 0 ? 'rgba(255,255,255,0.035)' : 'rgba(18,16,22,0.08)'
      ctx.fillRect(rng() * 512, rng() * 512, 3, 3)
    }
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.06)'
    ctx.lineWidth = 2
    for (let k = 128; k < 512; k += 128) {
      ctx.beginPath()
      ctx.moveTo(k, 0)
      ctx.lineTo(k, 512)
      ctx.moveTo(0, k)
      ctx.lineTo(512, k)
      ctx.stroke()
    }
    ctx.strokeStyle = 'rgba(245, 194, 66, 0.52)'
    ctx.lineWidth = 4
    for (const [mx, my] of [
      [128, 128],
      [384, 384],
    ]) {
      ctx.beginPath()
      ctx.moveTo(mx - 14, my)
      ctx.lineTo(mx + 14, my)
      ctx.moveTo(mx, my - 14)
      ctx.lineTo(mx, my + 14)
      ctx.stroke()
    }
    return wrapTexture(canvas, 2.6, 2.2, true, maxAniso, registry)
  }

  if (kind === 'mahogany_plaid') {
    ctx.fillStyle = '#275340'
    ctx.fillRect(0, 0, 512, 512)
    const step = 128
    for (let p = 0; p < 512; p += step) {
      ctx.fillStyle = 'rgba(24, 54, 41, 0.55)'
      ctx.fillRect(p + 20, 0, 34, 512)
      ctx.fillRect(0, p + 20, 512, 34)
      ctx.fillStyle = 'rgba(214, 172, 88, 0.36)'
      ctx.fillRect(p + 62, 0, 4, 512)
      ctx.fillRect(0, p + 62, 512, 4)
      ctx.fillStyle = 'rgba(168, 72, 62, 0.24)'
      ctx.fillRect(p + 70, 0, 2.5, 512)
      ctx.fillRect(0, p + 70, 512, 2.5)
    }
    return wrapTexture(canvas, 2.6, 2.2, true, maxAniso, registry)
  }

  if (kind === 'tactical_radar') {
    ctx.fillStyle = '#25384f'
    ctx.fillRect(0, 0, 512, 512)
    ctx.strokeStyle = 'rgba(56, 189, 248, 0.16)'
    ctx.lineWidth = 2
    for (let g = 64; g < 512; g += 64) {
      ctx.beginPath()
      ctx.moveTo(g, 0)
      ctx.lineTo(g, 512)
      ctx.moveTo(0, g)
      ctx.lineTo(512, g)
      ctx.stroke()
    }
    ctx.strokeStyle = 'rgba(56, 189, 248, 0.32)'
    ctx.lineWidth = 3
    for (const rad of [84, 154, 222]) {
      ctx.beginPath()
      ctx.arc(256, 256, rad, 0, Math.PI * 2)
      ctx.stroke()
    }
    ctx.strokeStyle = 'rgba(251, 191, 36, 0.28)'
    ctx.beginPath()
    ctx.moveTo(256, 24)
    ctx.lineTo(256, 488)
    ctx.moveTo(24, 256)
    ctx.lineTo(488, 256)
    ctx.stroke()
    return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
  }

  if (kind === 'birch_studio') {
    ctx.fillStyle = '#eddac0'
    ctx.fillRect(0, 0, 512, 512)
    const cell = 64
    for (let gx = 0; gx < 8; gx += 1) {
      for (let gy = 0; gy < 8; gy += 1) {
        const x = gx * cell
        const y = gy * cell
        ctx.fillStyle = (gx + gy) % 2 === 0 ? '#f3e3cc' : '#e3cca9'
        ctx.beginPath()
        if (gx % 2 === 0) {
          ctx.moveTo(x, y + 14)
          ctx.lineTo(x + cell, y)
          ctx.lineTo(x + cell, y + cell - 14)
          ctx.lineTo(x, y + cell)
        } else {
          ctx.moveTo(x, y)
          ctx.lineTo(x + cell, y + 14)
          ctx.lineTo(x + cell, y + cell)
          ctx.lineTo(x, y + cell - 14)
        }
        ctx.closePath()
        ctx.fill()
        ctx.strokeStyle = 'rgba(162, 128, 88, 0.25)'
        ctx.lineWidth = 1.6
        ctx.stroke()
      }
    }
    return wrapTexture(canvas, 3.2, 2.8, true, maxAniso, registry)
  }

  ctx.fillStyle = '#f2e7d6'
  ctx.fillRect(0, 0, 512, 512)
  const tile = 64
  for (let gx = 0; gx < 8; gx += 1) {
    for (let gy = 0; gy < 8; gy += 1) {
      const x = gx * tile
      const y = gy * tile
      if ((gx + gy) % 2 === 0) {
        ctx.fillStyle = (gx * 3 + gy) % 4 === 0 ? '#dfac92' : '#a8c3a0'
      } else {
        ctx.fillStyle = '#f4eadb'
      }
      ctx.fillRect(x + 2, y + 2, tile - 4, tile - 4)
      ctx.strokeStyle = 'rgba(138, 125, 108, 0.2)'
      ctx.lineWidth = 2
      ctx.strokeRect(x + 2, y + 2, tile - 4, tile - 4)
    }
  }
  return wrapTexture(canvas, 3.0, 2.6, true, maxAniso, registry)
}

/** 13. 部门空间专属主题背景巨幕/壁画贴图 */
function createStyleMuralTexture(
  kind: StyleMuralKind,
  maxAniso: number,
  registry: THREE.Texture[],
): THREE.CanvasTexture | null {
  const isWide = kind === 'ops_panoramic' || kind === 'kanban_sprint'
  const w = isWide ? 1024 : 512
  const h = 256
  const pair = makeCanvas(w, h)
  if (!pair) return null
  const [canvas, ctx] = pair

  if (kind === 'oriental_scroll') {
    ctx.fillStyle = '#f3e8d4'
    ctx.fillRect(0, 0, w, h)
    ctx.fillStyle = 'rgba(136, 118, 98, 0.25)'
    ctx.beginPath()
    ctx.moveTo(0, 196)
    ctx.quadraticCurveTo(130, 74, 260, 168)
    ctx.quadraticCurveTo(390, 62, 512, 182)
    ctx.lineTo(512, 256)
    ctx.lineTo(0, 256)
    ctx.fill()
    ctx.fillStyle = 'rgba(78, 66, 56, 0.52)'
    ctx.beginPath()
    ctx.moveTo(20, 224)
    ctx.quadraticCurveTo(175, 112, 310, 198)
    ctx.quadraticCurveTo(430, 118, 512, 212)
    ctx.lineTo(512, 256)
    ctx.lineTo(20, 256)
    ctx.fill()
    ctx.fillStyle = '#c45140'
    ctx.beginPath()
    ctx.arc(386, 76, 24, 0, Math.PI * 2)
    ctx.fill()
    ctx.fillRect(46, 42, 22, 32)
    return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
  }

  if (kind === 'server_telemetry') {
    ctx.fillStyle = '#142030'
    ctx.fillRect(0, 0, w, h)
    ctx.strokeStyle = 'rgba(56, 189, 248, 0.22)'
    ctx.lineWidth = 2
    for (let x = 32; x < w; x += 48) {
      ctx.beginPath()
      ctx.moveTo(x, 16)
      ctx.lineTo(x, h - 16)
      ctx.stroke()
    }
    const cols = ['#38bdf8', '#34d399', '#818cf8', '#fbbf24']
    for (let r = 0; r < 3; r += 1) {
      for (let c = 0; c < 6; c += 1) {
        ctx.fillStyle = 'rgba(30, 48, 72, 0.9)'
        ctx.beginPath()
        ctx.roundRect(24 + c * 78, 22 + r * 52, 66, 38, 6)
        ctx.fill()
        ctx.fillStyle = cols[(r + c) % cols.length]!
        ctx.beginPath()
        ctx.roundRect(30 + c * 78, 30 + r * 52, 24 + ((c * 13) % 32), 10, 4)
        ctx.fill()
      }
    }
    ctx.strokeStyle = '#38bdf8'
    ctx.lineWidth = 4
    ctx.beginPath()
    ctx.moveTo(24, 216)
    for (let x = 24; x <= 488; x += 28) {
      ctx.lineTo(x, 206 + Math.sin(x * 0.06) * 20)
    }
    ctx.stroke()
    return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
  }

  if (kind === 'color_swatches') {
    ctx.fillStyle = '#fbf5ec'
    ctx.fillRect(0, 0, w, h)
    const palette = [
      '#e07a5f',
      '#f2cc8f',
      '#81b29a',
      '#3d405b',
      '#f4a261',
      '#2a9d8f',
      '#e76f51',
      '#a8dadc',
      '#c98bb9',
      '#e9c46a',
    ]
    for (let i = 0; i < 10; i += 1) {
      const col = i % 5
      const row = Math.floor(i / 5)
      const x = 26 + col * 94
      const y = 20 + row * 112
      ctx.fillStyle = '#ffffff'
      ctx.beginPath()
      ctx.roundRect(x, y, 80, 98, 8)
      ctx.fill()
      ctx.fillStyle = palette[i]!
      ctx.beginPath()
      ctx.roundRect(x + 7, y + 7, 66, 64, 5)
      ctx.fill()
      ctx.fillStyle = '#b0a498'
      ctx.fillRect(x + 10, y + 79, 44, 7)
    }
    return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
  }

  if (kind === 'ops_panoramic') {
    ctx.fillStyle = '#0f1d2e'
    ctx.fillRect(0, 0, w, h)
    ctx.fillStyle = '#172a42'
    ctx.beginPath()
    ctx.roundRect(20, 20, 300, 216, 12)
    ctx.fill()
    for (let b = 0; b < 8; b += 1) {
      const bh = 54 + ((b * 37) % 120)
      ctx.fillStyle = b % 3 === 0 ? '#22d3ee' : b % 3 === 1 ? '#38bdf8' : '#f59e0b'
      ctx.beginPath()
      ctx.roundRect(42 + b * 33, 212 - bh, 20, bh, 5)
      ctx.fill()
    }
    ctx.fillStyle = '#152840'
    ctx.beginPath()
    ctx.roundRect(340, 20, 344, 216, 12)
    ctx.fill()
    for (const r of [36, 66, 92]) {
      ctx.strokeStyle = 'rgba(34, 211, 238, 0.42)'
      ctx.lineWidth = 2.5
      ctx.beginPath()
      ctx.arc(512, 128, r, 0, Math.PI * 2)
      ctx.stroke()
    }
    ctx.strokeStyle = '#fbbf24'
    ctx.lineWidth = 3
    ctx.beginPath()
    ctx.moveTo(380, 172)
    ctx.quadraticCurveTo(512, 48, 646, 152)
    ctx.stroke()
    for (const [nx, ny, col] of [
      [380, 172, '#fbbf24'],
      [512, 102, '#22d3ee'],
      [646, 152, '#34d399'],
      [464, 158, '#f87171'],
    ] as const) {
      ctx.fillStyle = col
      ctx.beginPath()
      ctx.arc(nx, ny, 7, 0, Math.PI * 2)
      ctx.fill()
    }
    ctx.fillStyle = '#172a42'
    ctx.beginPath()
    ctx.roundRect(704, 20, 300, 216, 12)
    ctx.fill()
    ctx.lineWidth = 14
    ctx.strokeStyle = '#34d399'
    ctx.beginPath()
    ctx.arc(792, 128, 52, -Math.PI * 0.5, Math.PI * 1.15)
    ctx.stroke()
    for (let k = 0; k < 4; k += 1) {
      ctx.fillStyle = k === 0 ? '#f59e0b' : '#38bdf8'
      ctx.beginPath()
      ctx.roundRect(872, 46 + k * 42, 108, 22, 6)
      ctx.fill()
    }
    return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
  }

  ctx.fillStyle = '#faf7f0'
  ctx.fillRect(0, 0, w, h)
  const colColors = ['#f4a261', '#e9c46a', '#81b29a', '#72b5e8']
  for (let c = 0; c < 4; c += 1) {
    const cx = 24 + c * 248
    ctx.fillStyle = '#efe9dd'
    ctx.beginPath()
    ctx.roundRect(cx, 18, 232, 220, 12)
    ctx.fill()
    ctx.fillStyle = colColors[c]!
    ctx.beginPath()
    ctx.roundRect(cx + 14, 30, 120, 18, 6)
    ctx.fill()
    for (let r = 0; r < 2; r += 1) {
      for (let k = 0; k < 2; k += 1) {
        ctx.fillStyle = colColors[(c + r + k) % colColors.length]!
        ctx.beginPath()
        ctx.roundRect(cx + 16 + k * 104, 66 + r * 80, 92, 64, 8)
        ctx.fill()
      }
    }
  }
  return wrapTexture(canvas, 1, 1, true, maxAniso, registry)
}

export function createOfficeTexturePack(maxAnisotropy = 4): OfficeTexturePack {
  const registry: THREE.Texture[] = []

  const clayColorShiftMap = createClayColorShiftMap(maxAnisotropy, registry)
  const clayPinchBumpMap = createClayPinchBumpMap(maxAnisotropy, registry)
  const clayRoughnessMap = createClayRoughnessMap(maxAnisotropy, registry)
  const clayWood = createClayWoodPair(maxAnisotropy, registry)
  const clayStone = createClayStoneTilePair(maxAnisotropy, registry)
  const clayRug = createClayRugPair(maxAnisotropy, registry)
  const clayFabricBump = createClayFabricBump(maxAnisotropy, registry)
  const clayPondMap = createClayPondMap(maxAnisotropy, registry)
  const clayPlaqueMap = createClayPlaqueMap(maxAnisotropy, registry)

  const themes: StudioBoardTheme[] = ['hq', 'tech', 'design', 'marketing']
  const screenTextures = {} as Record<StudioBoardTheme, THREE.CanvasTexture | null>
  const boardTextures = {} as Record<StudioBoardTheme, THREE.CanvasTexture | null>
  for (const th of themes) {
    screenTextures[th] = createClayScreenTexture(th, maxAnisotropy, registry)
    boardTextures[th] = createClayBoardTexture(th, maxAnisotropy, registry)
  }

  const floorKinds: StyleFloorKind[] = [
    'walnut',
    'antistatic',
    'terrazzo',
    'soundstage',
    'mahogany_plaid',
    'tactical_radar',
    'birch_studio',
    'cafe_checker',
  ]
  const styleFloorMaps = {} as Record<StyleFloorKind, THREE.CanvasTexture | null>
  for (const fk of floorKinds) {
    styleFloorMaps[fk] = createStyleFloorTexture(fk, maxAnisotropy, registry)
  }

  const muralKinds: StyleMuralKind[] = [
    'oriental_scroll',
    'server_telemetry',
    'color_swatches',
    'ops_panoramic',
    'kanban_sprint',
  ]
  const styleMuralMaps = {} as Record<StyleMuralKind, THREE.CanvasTexture | null>
  for (const mk of muralKinds) {
    styleMuralMaps[mk] = createStyleMuralTexture(mk, maxAnisotropy, registry)
  }

  return {
    clayColorShiftMap,
    clayPinchBumpMap,
    clayRoughnessMap,
    clayWoodMap: clayWood.map,
    clayWoodBump: clayWood.bump,
    clayStoneTileMap: clayStone.map,
    clayStoneTileBump: clayStone.bump,
    clayRugMap: clayRug.map,
    clayRugBump: clayRug.bump,
    clayFabricBump,
    clayPondMap,
    clayPlaqueMap,
    screenTextures,
    boardTextures,
    styleFloorMaps,
    styleMuralMaps,
    dispose() {
      for (const tex of registry) {
        tex.dispose()
      }
      registry.length = 0
    },
  }
}
