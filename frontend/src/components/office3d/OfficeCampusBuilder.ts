/**
 * 陶土定格动画风（Claymation 3D）企业总部园区沙盘（L1 园区总览）：
 *
 * 核心视觉与几何契约：
 *   1. 严格按 `options.rooms` 真实包围盒动态构建多层圆角黏土台基（草坪岛 → 暖陶鹅卵石广场 →
 *      胡桃木圆角基座 → y=0 主楼实心地板），数学锁死 1–6 间任意布局与 360° 视角下零滞空；
 *   2. 全面摒弃尖锐硬边薄盒与深灰细铁条：墙体、桌台、沙发、雨棚与基座统一采用 `RoundedBoxGeometry`
 *      圆润倒角黏土块 + 暖奶油/赤陶/鼠尾草/琥珀马卡龙陶土釉色；
 *   3. 深度接入本地全套 TripoSR `.glb` 雕塑资产（8 款萌宠员工 `red-panda`/`corgi`/`shiba-inu`/
 *      `panda`/`lop-rabbit`/`orange-cat`/`husky`/`raccoon`、`ai-digital-employee`、`bookshelf-cabinet`、
 *      `potted-plant` 及部门专属 `prop-executive`/`prop-engineering`/`prop-sales`/`prop-ops`），
 *      以微缩玩具英雄比例（Hero Scale）饱满陈设于各部门套间与前厅大堂，告别空旷简陋感。
 */
import * as THREE from 'three'
import { RoundedBoxGeometry } from 'three/examples/jsm/geometries/RoundedBoxGeometry.js'

import {
  CAMPUS_ROOMS_PER_FLOOR,
  type CampusRoom,
  type CampusZoneStyle,
} from './officeCampusModel'
import { getOfficeCatalogCopy } from '../../i18n/officeCatalogCopy.ts'
import {
  getContactShadowTexture,
  OVERLAY_NO_AO_LAYER,
  SPRITE_HUD_LAYER,
} from './OfficeLightingPipeline'
import type { AtmosphereLightPalette } from './officeAtmosphere'
import {
  createClayMaterial,
  getSharedClayMaterial,
  loadClayModelAsset,
  loadClayModelClone,
  loadOfficeTexture,
} from './OfficeAssetLoader'

export const SIGN_CANVAS_WIDTH = 1024
export const SIGN_CANVAS_HEIGHT = 256

const L1_PET_SLUGS = [
  'red-panda.glb',
  'corgi.glb',
  'shiba-inu.glb',
  'panda.glb',
  'lop-rabbit.glb',
  'orange-cat.glb',
  'husky.glb',
  'raccoon.glb',
] as const

export interface CampusRoomHandle {
  tenantId: number
  room: CampusRoom
  group: THREE.Group
  outline: THREE.LineSegments
  sign: THREE.Sprite
  signCanvas: HTMLCanvasElement
  signTexture: THREE.CanvasTexture
  pickPlane: THREE.Mesh
}

export interface CampusBuildOptions {
  rooms: CampusRoom[]
  signLinesOf: (room: CampusRoom) => {
    title: string
    subtitle: string
    empty: string
    overflow?: string
  }
}

export interface CampusBuildHandle {
  root: THREE.Group
  /** 供自适应镜头取景使用的核心建筑包围节点（聚焦主楼与前广场）。 */
  framingNode: THREE.Object3D
  rooms: CampusRoomHandle[]
  updateRoom: (room: CampusRoom) => void
  setActiveRoom: (tenantId: number) => void
  roomCenter: (tenantId: number) => THREE.Vector3 | null
  setClockAngles: (hourRad: number, minuteRad: number) => void
  applyAtmosphere: (palette: AtmosphereLightPalette) => void
  animate: (elapsedSec: number) => void
  dispose: () => void
}

function roundRect(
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

/** 绘制陶土玩具立体胶囊门牌：880×264 超宽画布 + 高光内缘 + 厚底唇阴影，长名称完整不截断。 */
export function drawRoomSign(
  canvas: HTMLCanvasElement,
  room: CampusRoom,
  lines: { title: string; subtitle: string; empty: string; overflow?: string },
  accent: string,
): string {
  const width = canvas.width
  const height = canvas.height
  const ctx = canvas.getContext('2d')
  const title = (lines.title || room.name || '').trim()
  if (!ctx) return title

  ctx.clearRect(0, 0, width, height)

  // 厚实陶土底唇阴影
  ctx.fillStyle = 'rgba(92, 62, 36, 0.28)'
  roundRect(ctx, 12, 20, width - 24, height - 24, 44)
  ctx.fill()

  // 暖杏仁奶油陶土牌匾主体
  ctx.fillStyle = '#fffaf2'
  roundRect(ctx, 12, 8, width - 24, height - 28, 44)
  ctx.fill()
  ctx.strokeStyle = accent
  ctx.lineWidth = 6.5
  ctx.stroke()

  // 顶部奶油高光弧线（还原手作黏土釉面圆润反光）
  ctx.strokeStyle = 'rgba(255, 255, 255, 0.88)'
  ctx.lineWidth = 4
  roundRect(ctx, 20, 15, width - 40, height - 42, 38)
  ctx.stroke()

  // 左侧彩色火漆印章风立体圆徽
  const badgeCx = 78
  const badgeCy = height / 2 - 4
  ctx.fillStyle = 'rgba(60, 40, 20, 0.18)'
  ctx.beginPath()
  ctx.arc(badgeCx, badgeCy + 5, 40, 0, Math.PI * 2)
  ctx.fill()

  ctx.fillStyle = accent
  ctx.beginPath()
  ctx.arc(badgeCx, badgeCy, 40, 0, Math.PI * 2)
  ctx.fill()

  ctx.fillStyle = '#ffffff'
  ctx.font = '700 38px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  const builderCopy = getOfficeCatalogCopy().builder
  const initial = (room.name || builderCopy.deptInitialFallback).trim().slice(0, 1)
  ctx.fillText(initial, badgeCx, badgeCy + 2)

  // 总部 HQ 琥珀金泥章
  const hasHqPill = room.isHq
  if (hasHqPill) {
    ctx.fillStyle = '#e07a3c'
    roundRect(ctx, width - 130, 26, 98, 40, 20)
    ctx.fill()
    ctx.fillStyle = '#ffffff'
    ctx.font = '700 23px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(builderCopy.hqBadge, width - 81, 47)
  }

  // 部门名称
  ctx.textAlign = 'left'
  ctx.textBaseline = 'middle'
  ctx.fillStyle = '#2d2219'
  const maxTitleWidth = width - (hasHqPill ? 278 : 170)
  let fontSize = 44
  ctx.font = `700 ${fontSize}px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif`
  if (ctx.measureText(title).width > maxTitleWidth) {
    fontSize = 38
    ctx.font = `700 ${fontSize}px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif`
  }
  let shown = title
  if (ctx.measureText(shown).width > maxTitleWidth) {
    while (shown.length > 1 && ctx.measureText(`${shown}…`).width > maxTitleWidth) {
      shown = shown.slice(0, -1)
    }
    shown = `${shown}…`
  }
  ctx.fillText(shown, 138, height * 0.36)

  // 在岗态势圆润凹槽条
  if (room.isEmpty) {
    ctx.fillStyle = '#7c6f62'
    ctx.font = '700 31px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(lines.empty, 138, height * 0.71)
  } else {
    ctx.fillStyle = '#f3eadc'
    roundRect(ctx, 136, height * 0.55, width - 168, 52, 26)
    ctx.fill()

    ctx.fillStyle = room.workingMembers > 0 ? '#22a06b' : '#4a86e8'
    ctx.beginPath()
    ctx.arc(162, height * 0.55 + 26, 10, 0, Math.PI * 2)
    ctx.fill()

    ctx.fillStyle = '#3b2e22'
    ctx.font = '700 33px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(lines.subtitle, 184, height * 0.55 + 27)

    if (room.aiSeatCount > 0) {
      const aiText = `AI×${room.aiSeatCount}`
      ctx.fillStyle = '#dff2fe'
      roundRect(ctx, width - 142, height * 0.55 + 8, 98, 36, 18)
      ctx.fill()
      ctx.fillStyle = '#0284c7'
      ctx.font = '700 24px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
      ctx.textAlign = 'center'
      ctx.fillText(aiText, width - 93, height * 0.55 + 27)
      ctx.textAlign = 'left'
    } else if (lines.overflow) {
      ctx.fillStyle = accent
      ctx.font = '700 27px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
      ctx.textAlign = 'right'
      ctx.fillText(lines.overflow, width - 46, height * 0.55 + 27)
      ctx.textAlign = 'left'
    }
  }
  return shown
}

function createSignTexture(canvas: HTMLCanvasElement): THREE.CanvasTexture {
  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  // 使用 2 的幂次（1024×256）画布配合三线性 Mipmap 过滤，彻底消除中远景缩放下的汉字笔画锯齿与像素块
  texture.generateMipmaps = true
  texture.minFilter = THREE.LinearMipmapLinearFilter
  texture.magFilter = THREE.LinearFilter
  texture.anisotropy = 8
  return texture
}

/** 生成暖陶鹅卵石庭院程序化贴图（Node 测试环境无 2D context 时安全降级纯色）。 */
function createClayCobbleTexture(): THREE.Texture | null {
  if (typeof document === 'undefined') return null
  const canvas = document.createElement('canvas')
  canvas.width = 256
  canvas.height = 256
  const ctx = canvas.getContext('2d')
  if (!ctx) return null

  ctx.fillStyle = '#eadcc9'
  ctx.fillRect(0, 0, 256, 256)
  const palette = ['#e2cfb6', '#eddcc8', '#dfc5a8', '#f2e6d6', '#d8bea2']
  let seed = 1337
  const rand = () => {
    seed = (seed * 16807) % 2147483647
    return (seed - 1) / 2147483646
  }
  for (let row = 0; row < 8; row += 1) {
    for (let col = 0; col < 8; col += 1) {
      const x = col * 32 + (row % 2 ? 12 : 4)
      const y = row * 32 + 4
      ctx.fillStyle = palette[Math.floor(rand() * palette.length)] as string
      roundRect(ctx, x % 232, y, 26, 22, 9)
      ctx.fill()
    }
  }
  const tex = new THREE.CanvasTexture(canvas)
  tex.colorSpace = THREE.SRGBColorSpace
  tex.wrapS = THREE.RepeatWrapping
  tex.wrapT = THREE.RepeatWrapping
  tex.repeat.set(8, 5)
  return tex
}

/** 计算当前楼层所有房间的精确平面包围盒。 */
export function computeCampusBuildingBounds(rooms: readonly CampusRoom[]): {
  roomsMinX: number
  roomsMaxX: number
  roomsMinZ: number
  roomsMaxZ: number
  bldgMinX: number
  bldgMaxX: number
  bldgMinZ: number
  bldgMaxZ: number
  bldgWidth: number
  bldgDepth: number
  centerX: number
  centerZ: number
} {
  let roomsMinX = -26.6
  let roomsMaxX = 26.6
  let roomsMinZ = -15.6
  let roomsMaxZ = -1.6
  if (rooms.length > 0) {
    roomsMinX = Infinity
    roomsMaxX = -Infinity
    roomsMinZ = Infinity
    roomsMaxZ = -Infinity
    for (const r of rooms) {
      roomsMinX = Math.min(roomsMinX, r.rect.x - r.rect.width / 2)
      roomsMaxX = Math.max(roomsMaxX, r.rect.x + r.rect.width / 2)
      roomsMinZ = Math.min(roomsMinZ, r.rect.z - r.rect.depth / 2)
      roomsMaxZ = Math.max(roomsMaxZ, r.rect.z + r.rect.depth / 2)
    }
    const spanX = roomsMaxX - roomsMinX
    if (spanX < 28) {
      const pad = (28 - spanX) / 2
      roomsMinX -= pad
      roomsMaxX += pad
    }
  }

  const sideMargin = 2.9
  const backMargin = 2.5
  const lobbyDepth = 9.4

  const bldgMinX = roomsMinX - sideMargin
  const bldgMaxX = roomsMaxX + sideMargin
  const bldgMinZ = roomsMinZ - backMargin
  const bldgMaxZ = roomsMaxZ + lobbyDepth
  return {
    roomsMinX,
    roomsMaxX,
    roomsMinZ,
    roomsMaxZ,
    bldgMinX,
    bldgMaxX,
    bldgMinZ,
    bldgMaxZ,
    bldgWidth: bldgMaxX - bldgMinX,
    bldgDepth: bldgMaxZ - bldgMinZ,
    centerX: (bldgMinX + bldgMaxX) / 2,
    centerZ: (bldgMinZ + bldgMaxZ) / 2,
  }
}

/** 构造英雄比例（Hero Scale）两排或单排工位坐标，让套间内部饱满充实不空旷。 */
function heroRoomDeskOffsets(count: number): Array<{ x: number; z: number }> {
  const n = Math.max(1, Math.min(count, 6))
  const cols = Math.min(3, Math.ceil(n / 2))
  const rows = Math.ceil(n / cols)
  const stepX = 3.25
  const stepZ = 3.65
  const out: Array<{ x: number; z: number }> = []
  for (let i = 0; i < n; i += 1) {
    const r = Math.floor(i / cols)
    const c = i % cols
    const colsInRow = r === rows - 1 ? n - r * cols : cols
    out.push({
      x: -2.0 + (c - (colsInRow - 1) / 2) * stepX,
      z: (r - (rows - 1) / 2) * stepZ + 0.15,
    })
  }
  return out
}

export function buildCampus(options: CampusBuildOptions): CampusBuildHandle {
  const root = new THREE.Group()
  root.name = 'office-campus'

  const framingNode = new THREE.Group()
  framingNode.name = 'campus-core-bounds'
  root.add(framingNode)

  const disposables: Array<{ dispose: () => void }> = []
  let disposed = false
  const track = <T extends { dispose: () => void }>(resource: T): T => {
    disposables.push(resource)
    return resource
  }

  const bounds = computeCampusBuildingBounds(options.rooms)
  const {
    roomsMaxZ,
    bldgMinX,
    bldgMaxX,
    bldgMinZ,
    bldgMaxZ,
    bldgWidth,
    bldgDepth,
    centerX,
    centerZ,
  } = bounds

  // ---- 陶土哑光玩具材质体系（温润高饱和奶油/赤陶/鼠尾草/蜂蜜橡木） ----
  const clayMat = (color: string | THREE.Color, roughness = 0.8) =>
    track(
      createClayMaterial({
        vertexColors: false,
        color,
        roughness,
        metalness: 0.01,
      }),
    )

  const lawnMat = clayMat('#9ec47c', 0.9)
  const cobbleTex = createClayCobbleTexture()
  if (cobbleTex) track(cobbleTex)
  const plazaMat = track(
    new THREE.MeshStandardMaterial({
      color: '#f2e6d6',
      map: cobbleTex ?? null,
      roughness: 0.88,
      metalness: 0.01,
    }),
  )
  const podiumWalnutMat = clayMat('#7c563c', 0.82)
  const podiumBiscuitMat = clayMat('#c59b73', 0.78)
  const hqFloorMat = track(
    new THREE.MeshStandardMaterial({
      color: '#f5ecde',
      roughness: 0.82,
      metalness: 0.01,
    }),
  )
  void loadOfficeTexture('plaza-cobblestone.jpg', { repeat: [10, 6] }).then((tex) => {
    if (!tex || disposed) return
    plazaMat.map = tex
    plazaMat.needsUpdate = true
  })
  void loadOfficeTexture('herringbone-oak.jpg', { repeat: [9, 6] }).then((tex) => {
    if (!tex || disposed) return
    hqFloorMat.map = tex
    hqFloorMat.needsUpdate = true
  })

  const zoneFloorTextureMap: Record<CampusZoneStyle, string> = {
    executive_oak: 'herringbone-oak.jpg',
    tech_lab: 'tech-grid-tile.jpg',
    creative_terrazzo: 'terrazzo-cream.jpg',
    media_studio: 'terrazzo-cream.jpg',
    finance_vault: 'herringbone-oak.jpg',
    ops_command: 'tech-grid-tile.jpg',
    product_atelier: 'carpet-texture.png',
    hr_bookcafe: 'herringbone-oak.jpg',
    ops_carpet: 'carpet-texture.png',
  }

  const nightPointLights: THREE.PointLight[] = []
  const animatedTrees: THREE.Group[] = []
  const animatedKoi: Array<{ mesh: THREE.Object3D; baseAngle: number; radius: number }> = []
  let clockHourPivot: THREE.Object3D | null = null
  let clockMinutePivot: THREE.Object3D | null = null

  const creamWallMat = clayMat('#fbf3e4', 0.78)
  const terracottaTrimMat = clayMat('#de7a56', 0.74)
  const awningCreamMat = clayMat('#fff9ef', 0.76)
  const honeyOakMat = clayMat('#dfb788', 0.74)
  const cocoaWoodMat = clayMat('#8a5d3e', 0.76)
  const runnerTerracottaMat = clayMat('#d47553', 0.88)
  const sageSofaMat = clayMat('#73ab8e', 0.82)
  const peachPillowMat = clayMat('#f29e79', 0.8)
  const butterPillowMat = clayMat('#f4ca6c', 0.8)
  const berryClayMat = clayMat('#c85a48', 0.72)
  const slateCabinetMat = clayMat('#35475e', 0.65)
  const cobaltTotemMat = clayMat('#3563b8', 0.68)

  const glassMaterial = track(
    new THREE.MeshPhysicalMaterial({
      color: '#cde8f8',
      transparent: true,
      opacity: 0.36,
      roughness: 0.1,
      metalness: 0.04,
      transmission: 0.34,
      side: THREE.DoubleSide,
      depthWrite: false,
    }),
  )
  const pondWaterMat = track(
    new THREE.MeshStandardMaterial({
      color: '#6ec6d8',
      roughness: 0.22,
      metalness: 0.08,
    }),
  )
  const screenSkyMat = track(new THREE.MeshBasicMaterial({ color: '#4cc9f0' }))
  const screenMintMat = track(new THREE.MeshBasicMaterial({ color: '#38d399' }))
  const screenGoldMat = track(new THREE.MeshBasicMaterial({ color: '#fbbf24' }))
  const lanternGlowMat = track(
    new THREE.MeshStandardMaterial({
      color: '#fff3c4',
      emissive: '#ffb703',
      emissiveIntensity: 0.22,
      roughness: 0.3,
    }),
  )
  const aiHaloMat = track(
    new THREE.MeshBasicMaterial({
      color: '#38bdf8',
      transparent: true,
      opacity: 0.7,
      side: THREE.DoubleSide,
      depthWrite: false,
    }),
  )
  const emptyOutlineMaterial = track(
    new THREE.LineBasicMaterial({ color: '#b5a898', transparent: true, opacity: 0.65 }),
  )
  const outlineMaterial = track(
    new THREE.LineBasicMaterial({ color: '#f59e0b', transparent: true, opacity: 0.98 }),
  )

  // =========================================================================
  // 1. 圆润厚实陶土沙盘岛屿台基（100% 包络所有房间，彻底杜绝滞空）
  // =========================================================================
  const parkWidth = bldgWidth + 13.5
  const parkDepth = bldgDepth + 14.5
  const parkLawn = new THREE.Mesh(
    track(new RoundedBoxGeometry(parkWidth, 0.44, parkDepth, 4, 0.2)),
    lawnMat,
  )
  parkLawn.name = 'campus-park-lawn'
  parkLawn.position.set(centerX, -0.72, centerZ + 1.1)
  parkLawn.receiveShadow = true
  root.add(parkLawn)

  // 暖陶鹅卵石庭院前广场与环道
  const perimeterWalk = new THREE.Mesh(
    track(new RoundedBoxGeometry(bldgWidth + 5.8, 0.16, bldgDepth + 7.2, 4, 0.08)),
    plazaMat,
  )
  perimeterWalk.position.set(centerX, -0.48, centerZ + 0.95)
  perimeterWalk.receiveShadow = true
  root.add(perimeterWalk)

  // 下层深胡桃圆角陶土基座
  const podiumLower = new THREE.Mesh(
    track(new RoundedBoxGeometry(bldgWidth + 1.8, 0.34, bldgDepth + 1.8, 4, 0.15)),
    podiumWalnutMat,
  )
  podiumLower.name = 'campus-podium-lower'
  podiumLower.position.set(centerX, -0.37, centerZ)
  podiumLower.receiveShadow = true
  podiumLower.castShadow = true
  framingNode.add(podiumLower)

  // 中层饼干色圆角腰线基座
  const podiumMid = new THREE.Mesh(
    track(new RoundedBoxGeometry(bldgWidth + 0.8, 0.2, bldgDepth + 0.8, 4, 0.1)),
    podiumBiscuitMat,
  )
  podiumMid.position.set(centerX, -0.18, centerZ)
  podiumMid.receiveShadow = true
  framingNode.add(podiumMid)

  // 主楼室内实心总地板（顶面严格对齐 y = 0.00！）
  const hqSlab = new THREE.Mesh(
    track(BoxGeometryTopAligned(bldgWidth, 0.22, bldgDepth)),
    hqFloorMat,
  )
  hqSlab.name = 'campus-hq-slab'
  hqSlab.position.set(centerX, -0.11, centerZ)
  hqSlab.receiveShadow = true
  hqSlab.castShadow = true
  framingNode.add(hqSlab)

  // 正门三层圆润迎宾陶土台阶
  for (let s = 0; s < 3; s += 1) {
    const stepMesh = new THREE.Mesh(
      track(new RoundedBoxGeometry(9.6 + s * 1.1, 0.16, 1.0 + s * 0.65, 3, 0.07)),
      s === 0 ? podiumBiscuitMat : plazaMat,
    )
    stepMesh.position.set(centerX, -0.11 - s * 0.14, bldgMaxZ + 0.6 + s * 0.52)
    stepMesh.receiveShadow = true
    stepMesh.castShadow = true
    framingNode.add(stepMesh)
  }

  // 前广场左侧：治愈系迷你陶土锦鲤水景池 + 双层雕塑喷泉（`courtyard-fountain.glb`）
  if (bldgWidth >= 26) {
    const pondGroup = new THREE.Group()
    pondGroup.position.set(centerX - 12.2, -0.4, bldgMaxZ + 2.55)
    const pondRim = new THREE.Mesh(
      track(new THREE.CylinderGeometry(2.15, 2.3, 0.28, 24)),
      creamWallMat,
    )
    pondRim.position.y = 0.1
    pondRim.castShadow = true
    pondRim.receiveShadow = true
    pondGroup.add(pondRim)
    const pondWater = new THREE.Mesh(
      track(new THREE.CylinderGeometry(1.82, 1.82, 0.3, 24)),
      pondWaterMat,
    )
    pondWater.position.y = 0.11
    pondGroup.add(pondWater)

    // 2 尾游动的小锦鲤
    const koiGeo = track(new THREE.CapsuleGeometry(0.09, 0.24, 4, 8))
    const koiColors = ['#f97316', '#fb7185']
    koiColors.forEach((kc, kIdx) => {
      const koi = new THREE.Mesh(koiGeo, clayMat(kc, 0.55))
      koi.rotation.x = Math.PI / 2
      koi.position.set(0.85, 0.28, 0)
      pondGroup.add(koi)
      animatedKoi.push({ mesh: koi, baseAngle: kIdx * Math.PI, radius: 0.85 + kIdx * 0.32 })
    })
    framingNode.add(pondGroup)

    // 挂载新建的双层庭院雕塑喷泉 `.glb`
    void loadClayModelClone('courtyard-fountain.glb', { targetHeight: 2.15 }).then((clone) => {
      if (!clone || disposed) return
      clone.mesh.position.set(centerX - 7.8, -0.38, bldgMaxZ + 2.55)
      framingNode.add(clone.mesh)
    })

    // 前广场右侧：实时走时的 3D 陶土广场钟楼（`campus-clock-tower`，真实旋转时针/分针！）
    const clockTower = new THREE.Group()
    clockTower.name = 'campus-clock-tower'
    clockTower.position.set(centerX + 10.6, -0.4, bldgMaxZ + 2.45)

    const ctPlinth = new THREE.Mesh(
      track(new RoundedBoxGeometry(2.3, 0.38, 2.3, 3, 0.12)),
      podiumBiscuitMat,
    )
    ctPlinth.position.y = 0.19
    ctPlinth.castShadow = true
    clockTower.add(ctPlinth)

    const ctBody = new THREE.Mesh(
      track(new RoundedBoxGeometry(1.56, 3.05, 1.56, 4, 0.22)),
      creamWallMat,
    )
    ctBody.position.y = 1.85
    ctBody.castShadow = true
    ctBody.receiveShadow = true
    clockTower.add(ctBody)

    const ctRoof = new THREE.Mesh(
      track(new THREE.ConeGeometry(1.38, 1.05, 4)),
      terracottaTrimMat,
    )
    ctRoof.position.y = 3.85
    ctRoof.rotation.y = Math.PI / 4
    ctRoof.castShadow = true
    clockTower.add(ctRoof)

    const ctFinial = new THREE.Mesh(
      track(new THREE.SphereGeometry(0.2, 12, 10)),
      butterPillowMat,
    )
    ctFinial.position.y = 4.42
    clockTower.add(ctFinial)

    // 金色圆表圈 + 白瓷钟面 + 12 刻度点 + 真实旋转时针/分针
    const bezel = new THREE.Mesh(
      track(new THREE.CylinderGeometry(0.58, 0.58, 0.14, 24)),
      butterPillowMat,
    )
    bezel.rotation.x = Math.PI / 2
    bezel.position.set(0, 2.55, 0.78)
    clockTower.add(bezel)

    const dial = new THREE.Mesh(
      track(new THREE.CircleGeometry(0.48, 24)),
      awningCreamMat,
    )
    dial.position.set(0, 2.55, 0.86)
    clockTower.add(dial)

    const tickGeo = track(new THREE.SphereGeometry(0.035, 6, 6))
    for (let tIdx = 0; tIdx < 12; tIdx += 1) {
      const ang = (tIdx / 12) * Math.PI * 2
      const tickDot = new THREE.Mesh(tickGeo, cocoaWoodMat)
      tickDot.position.set(Math.sin(ang) * 0.38, 2.55 + Math.cos(ang) * 0.38, 0.875)
      clockTower.add(tickDot)
    }

    const hourPivot = new THREE.Group()
    hourPivot.position.set(0, 2.55, 0.89)
    const hourBar = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.065, 0.24, 0.03, 2, 0.02)),
      slateCabinetMat,
    )
    hourBar.position.y = 0.1
    hourPivot.add(hourBar)
    clockTower.add(hourPivot)
    clockHourPivot = hourPivot

    const minPivot = new THREE.Group()
    minPivot.position.set(0, 2.55, 0.905)
    const minBar = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.048, 0.34, 0.03, 2, 0.015)),
      berryClayMat,
    )
    minBar.position.y = 0.15
    minPivot.add(minBar)
    clockTower.add(minPivot)
    clockMinutePivot = minPivot

    framingNode.add(clockTower)
  }

  // 园区四周：8 棵饱满团簇陶土树 + 花球灌木 + 暖光庭院小灯柱
  const foliageMats = [
    clayMat('#69a35b', 0.85),
    clayMat('#84b96c', 0.85),
    clayMat('#518749', 0.85),
    clayMat('#9bc675', 0.85),
  ]
  const flowerMats = [clayMat('#f28482', 0.82), clayMat('#f6bd60', 0.82)]
  const trunkGeo = track(new THREE.CylinderGeometry(0.24, 0.38, 1.45, 10))
  const puffBigGeo = track(new THREE.SphereGeometry(1.02, 14, 12))
  const puffMidGeo = track(new THREE.SphereGeometry(0.76, 12, 10))
  const flowerGeo = track(new THREE.SphereGeometry(0.26, 10, 8))

  const treeSpots: Array<[number, number, number]> = [
    [bldgMinX - 3.0, bldgMaxZ + 2.0, 1.08],
    [bldgMaxX + 3.0, bldgMaxZ + 2.0, 1.05],
    [bldgMinX - 3.2, centerZ, 0.96],
    [bldgMaxX + 3.2, centerZ, 1.02],
    [bldgMinX - 2.9, bldgMinZ - 1.2, 1.12],
    [bldgMaxX + 2.9, bldgMinZ - 1.2, 1.06],
  ]
  treeSpots.forEach(([tx, tz, sc], idx) => {
    const tree = new THREE.Group()
    tree.position.set(tx, -0.48, tz)
    tree.scale.setScalar(sc)
    const trunk = new THREE.Mesh(trunkGeo, cocoaWoodMat)
    trunk.position.y = 0.72
    trunk.castShadow = true
    tree.add(trunk)

    const puffs: Array<[number, number, number, THREE.BufferGeometry]> = [
      [0, 1.85, 0, puffBigGeo],
      [-0.55, 1.55, 0.35, puffMidGeo],
      [0.58, 1.6, -0.28, puffMidGeo],
      [0.12, 2.38, 0.15, puffMidGeo],
    ]
    puffs.forEach(([px, py, pz, geo], pIdx) => {
      const puff = new THREE.Mesh(
        geo,
        foliageMats[(idx + pIdx) % foliageMats.length]!,
      )
      puff.position.set(px, py, pz)
      puff.castShadow = true
      tree.add(puff)
    })

    // 树根小花球
    for (const [fx, fz] of [
      [-0.55, 0.45],
      [0.52, 0.4],
    ] as Array<[number, number]>) {
      const fl = new THREE.Mesh(flowerGeo, flowerMats[(idx + (fx > 0 ? 1 : 0)) % 2]!)
      fl.position.set(fx, 0.22, fz)
      tree.add(fl)
    }
    root.add(tree)
    animatedTrees.push(tree)
  })

  // 正门两侧圆润修剪绿篱与暖黄陶土庭院灯
  const hedgeGeo = track(new RoundedBoxGeometry(4.6, 0.68, 1.15, 4, 0.3))
  const bollardPoleGeo = track(new THREE.CylinderGeometry(0.1, 0.14, 0.85, 10))
  const bollardOrbGeo = track(new THREE.SphereGeometry(0.24, 12, 10))
  for (const dir of [-1, 1]) {
    const hedge = new THREE.Mesh(hedgeGeo, foliageMats[0]!)
    hedge.position.set(centerX + dir * 7.8, -0.14, bldgMaxZ + 1.45)
    hedge.castShadow = true
    hedge.receiveShadow = true
    framingNode.add(hedge)

    const pole = new THREE.Mesh(bollardPoleGeo, cocoaWoodMat)
    pole.position.set(centerX + dir * 5.2, -0.05, bldgMaxZ + 1.65)
    framingNode.add(pole)
    const orb = new THREE.Mesh(bollardOrbGeo, lanternGlowMat)
    orb.position.set(centerX + dir * 5.2, 0.48, bldgMaxZ + 1.65)
    framingNode.add(orb)

    const porchLamp = new THREE.PointLight('#ffb86c', 0, 14, 1.5)
    porchLamp.position.set(centerX + dir * 5.2, 1.2, bldgMaxZ + 1.65)
    framingNode.add(porchLamp)
    nightPointLights.push(porchLamp)
  }

  // =========================================================================
  // 2. 圆润厚边奶油陶土大楼外墙 + 赤陶白条纹迎宾雨棚（彻底告别黑铁框）
  // =========================================================================
  const extWallH = 3.05
  // 后侧厚实奶油矮墙 + 全景圆拱柱廊窗 + 赤陶圆润屋檐
  const rearSkirt = new THREE.Mesh(
    track(new RoundedBoxGeometry(bldgWidth, 0.78, 0.62, 4, 0.18)),
    creamWallMat,
  )
  rearSkirt.position.set(centerX, 0.39, bldgMinZ + 0.31)
  rearSkirt.castShadow = true
  rearSkirt.receiveShadow = true
  framingNode.add(rearSkirt)

  const rearGlass = new THREE.Mesh(
    track(new THREE.BoxGeometry(bldgWidth - 1.2, extWallH - 1.05, 0.12)),
    glassMaterial,
  )
  rearGlass.position.set(centerX, 0.78 + (extWallH - 1.05) / 2, bldgMinZ + 0.31)
  framingNode.add(rearGlass)

  const rearCoping = new THREE.Mesh(
    track(new RoundedBoxGeometry(bldgWidth + 0.5, 0.36, 0.78, 4, 0.16)),
    terracottaTrimMat,
  )
  rearCoping.position.set(centerX, extWallH - 0.1, bldgMinZ + 0.31)
  rearCoping.castShadow = true
  framingNode.add(rearCoping)

  const mullionPillarGeo = track(new RoundedBoxGeometry(0.66, extWallH, 0.68, 4, 0.18))
  const colSteps = Math.max(4, Math.round(bldgWidth / 9))
  for (let i = 0; i <= colSteps; i += 1) {
    const cx = bldgMinX + (bldgWidth / colSteps) * i
    const col = new THREE.Mesh(mullionPillarGeo, creamWallMat)
    col.position.set(cx, extWallH / 2, bldgMinZ + 0.32)
    col.castShadow = true
    framingNode.add(col)
  }

  // 左右两侧圆润厚陶土护墙 + 暖木圆顶压条
  const sideWallGeo = track(new RoundedBoxGeometry(0.62, 1.62, bldgDepth, 4, 0.18))
  const sideTrimGeo = track(new RoundedBoxGeometry(0.74, 0.24, bldgDepth + 0.2, 4, 0.11))
  for (const sx of [bldgMinX + 0.31, bldgMaxX - 0.31]) {
    const sw = new THREE.Mesh(sideWallGeo, creamWallMat)
    sw.position.set(sx, 0.81, centerZ)
    sw.castShadow = true
    sw.receiveShadow = true
    framingNode.add(sw)
    const st = new THREE.Mesh(sideTrimGeo, honeyOakMat)
    st.position.set(sx, 1.68, centerZ)
    framingNode.add(st)
  }

  // 前立面低矮奶油陶土花池围栏 + 中央红白条纹陶土屋檐门廊
  const portalW = 9.0
  const frontWingW = Math.max(2.2, (bldgWidth - portalW) / 2)
  const frontCurbGeo = track(new RoundedBoxGeometry(frontWingW, 0.58, 0.56, 4, 0.18))
  const frontTrimGeo = track(new RoundedBoxGeometry(frontWingW + 0.1, 0.18, 0.64, 3, 0.08))
  for (const dir of [-1, 1]) {
    const fx = centerX + dir * (portalW / 2 + frontWingW / 2)
    const curb = new THREE.Mesh(frontCurbGeo, creamWallMat)
    curb.position.set(fx, 0.29, bldgMaxZ - 0.28)
    curb.castShadow = true
    framingNode.add(curb)
    const trim = new THREE.Mesh(frontTrimGeo, honeyOakMat)
    trim.position.set(fx, 0.62, bldgMaxZ - 0.28)
    framingNode.add(trim)
  }

  // 门廊圆木立柱 + 动森风红白相间圆角陶土瓦雨棚
  const porchPostGeo = track(new THREE.CylinderGeometry(0.24, 0.28, 2.45, 12))
  for (const dir of [-1, 1]) {
    const post = new THREE.Mesh(porchPostGeo, cocoaWoodMat)
    post.position.set(centerX + dir * (portalW / 2 - 0.35), 1.22, bldgMaxZ - 0.22)
    post.castShadow = true
    framingNode.add(post)
  }
  const stripeCount = 7
  const stripeW = (portalW + 1.1) / stripeCount
  const stripeGeo = track(new RoundedBoxGeometry(stripeW + 0.06, 0.34, 2.45, 4, 0.14))
  for (let s = 0; s < stripeCount; s += 1) {
    const stripe = new THREE.Mesh(
      stripeGeo,
      s % 2 === 0 ? terracottaTrimMat : awningCreamMat,
    )
    stripe.position.set(
      centerX - ((stripeCount - 1) / 2) * stripeW + s * stripeW,
      2.52,
      bldgMaxZ + 0.35,
    )
    stripe.rotation.x = 0.12
    stripe.castShadow = true
    framingNode.add(stripe)
  }

  // =========================================================================
  // 3. 饱满温馨企业前厅大堂（圆角接待岛台 + 陶土萌宠前台 + 沙发岛 + 咖啡吧）
  // =========================================================================
  const lobbyCenterZ = roomsMaxZ + (bldgMaxZ - roomsMaxZ) / 2
  const ewCorridorRug = new THREE.Mesh(
    track(new RoundedBoxGeometry(bldgWidth - 4.8, 0.05, 1.95, 3, 0.02)),
    runnerTerracottaMat,
  )
  ewCorridorRug.position.set(centerX, 0.025, roomsMaxZ + 1.65)
  ewCorridorRug.receiveShadow = true
  framingNode.add(ewCorridorRug)

  const entryAxisRug = new THREE.Mesh(
    track(new RoundedBoxGeometry(4.2, 0.055, bldgMaxZ - roomsMaxZ - 2.2, 3, 0.02)),
    runnerTerracottaMat,
  )
  entryAxisRug.position.set(centerX, 0.028, lobbyCenterZ + 0.55)
  entryAxisRug.receiveShadow = true
  framingNode.add(entryAxisRug)

  // 圆润双层陶土企业接待岛台
  const receptionGroup = new THREE.Group()
  receptionGroup.position.set(centerX, 0, lobbyCenterZ + 0.35)
  const recBase = new THREE.Mesh(
    track(new RoundedBoxGeometry(4.8, 0.96, 1.65, 4, 0.32)),
    honeyOakMat,
  )
  recBase.position.set(0, 0.48, 0.45)
  recBase.castShadow = true
  recBase.receiveShadow = true
  receptionGroup.add(recBase)

  const recTop = new THREE.Mesh(
    track(new RoundedBoxGeometry(5.05, 0.18, 1.85, 4, 0.08)),
    creamWallMat,
  )
  recTop.position.set(0, 1.0, 0.45)
  recTop.castShadow = true
  receptionGroup.add(recTop)

  // 前台异步挂载真实 TripoSR 橘猫专员 + 运营道具
  const recFallbackPawn = new THREE.Mesh(
    track(new THREE.SphereGeometry(0.52, 12, 10)),
    peachPillowMat,
  )
  recFallbackPawn.position.set(0, 1.15, -0.55)
  receptionGroup.add(recFallbackPawn)

  void loadClayModelClone('orange-cat.glb', { targetHeight: 2.15 }).then((clone) => {
    if (!clone || disposed) return
    clone.mesh.position.set(0, 0.02, -0.65)
    recFallbackPawn.visible = false
    receptionGroup.add(clone.mesh)
  })
  void loadClayModelClone('prop-ops.glb', { targetHeight: 0.95 }).then((clone) => {
    if (!clone || disposed) return
    clone.mesh.position.set(1.35, 1.08, 0.45)
    receptionGroup.add(clone.mesh)
  })
  framingNode.add(receptionGroup)

  if (bldgWidth >= 26) {
    // 大堂西翼：胖墩墩圆角鼠尾草双人沙发组 + 抱枕 + 圆木茶几
    const westX = centerX - Math.min(14.6, bldgWidth * 0.28)
    const loungeRug = new THREE.Mesh(
      track(new THREE.CylinderGeometry(3.05, 3.05, 0.04, 28)),
      clayMat('#ebdcc7', 0.92),
    )
    loungeRug.position.set(westX, 0.02, lobbyCenterZ + 0.75)
    loungeRug.receiveShadow = true
    framingNode.add(loungeRug)

    const sofaMain = new THREE.Mesh(
      track(new RoundedBoxGeometry(3.4, 0.68, 1.25, 4, 0.26)),
      sageSofaMat,
    )
    sofaMain.position.set(westX, 0.34, lobbyCenterZ + 2.1)
    sofaMain.castShadow = true
    framingNode.add(sofaMain)

    const sofaBack = new THREE.Mesh(
      track(new RoundedBoxGeometry(3.4, 0.62, 0.48, 4, 0.22)),
      sageSofaMat,
    )
    sofaBack.position.set(westX, 0.78, lobbyCenterZ + 2.48)
    sofaBack.castShadow = true
    framingNode.add(sofaBack)

    const sofaSide = new THREE.Mesh(
      track(new RoundedBoxGeometry(1.25, 0.68, 2.4, 4, 0.26)),
      sageSofaMat,
    )
    sofaSide.position.set(westX - 1.75, 0.34, lobbyCenterZ + 0.65)
    sofaSide.castShadow = true
    framingNode.add(sofaSide)

    const coffeeTable = new THREE.Mesh(
      track(new THREE.CylinderGeometry(1.05, 0.98, 0.48, 20)),
      honeyOakMat,
    )
    coffeeTable.position.set(westX + 0.35, 0.24, lobbyCenterZ + 0.65)
    coffeeTable.castShadow = true
    framingNode.add(coffeeTable)

    void loadClayModelClone('cozy-sofa.glb', { targetHeight: 1.55 }).then((clone) => {
      if (!clone || disposed) return
      clone.mesh.position.set(westX, 0.03, lobbyCenterZ + 2.05)
      clone.mesh.rotation.y = Math.PI
      sofaMain.visible = false
      sofaBack.visible = false
      framingNode.add(clone.mesh)
    })

    // 大堂东翼：圆润陶土意式咖啡水吧岛 + 双点医院风自动贩卖机 (`vending-machine.glb`) + 桶装饮水机 (`water-cooler.glb`)
    const eastX = centerX + Math.min(14.6, bldgWidth * 0.28)
    const cafeIsland = new THREE.Mesh(
      track(new RoundedBoxGeometry(4.0, 1.02, 1.35, 4, 0.26)),
      honeyOakMat,
    )
    cafeIsland.position.set(eastX, 0.51, lobbyCenterZ + 1.55)
    cafeIsland.castShadow = true
    framingNode.add(cafeIsland)

    const cafeTop = new THREE.Mesh(
      track(new RoundedBoxGeometry(4.2, 0.16, 1.52, 4, 0.07)),
      creamWallMat,
    )
    cafeTop.position.set(eastX, 1.06, lobbyCenterZ + 1.55)
    framingNode.add(cafeTop)

    const espressoClay = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.85, 0.72, 0.66, 4, 0.16)),
      berryClayMat,
    )
    espressoClay.position.set(eastX - 1.05, 1.46, lobbyCenterZ + 1.55)
    espressoClay.castShadow = true
    framingNode.add(espressoClay)

    void loadClayModelClone('vending-machine.glb', { targetHeight: 2.35 }).then((clone) => {
      if (!clone || disposed) return
      clone.mesh.position.set(eastX - 3.35, 0.03, lobbyCenterZ + 1.35)
      framingNode.add(clone.mesh)
    })
    void loadClayModelClone('water-cooler.glb', { targetHeight: 1.85 }).then((clone) => {
      if (!clone || disposed) return
      clone.mesh.position.set(eastX - 4.85, 0.03, lobbyCenterZ + 1.35)
      framingNode.add(clone.mesh)
    })

    const lobbyLamp = new THREE.PointLight('#ffbe76', 0, 18, 1.4)
    lobbyLamp.position.set(centerX, 2.8, lobbyCenterZ + 0.8)
    framingNode.add(lobbyLamp)
    nightPointLights.push(lobbyLamp)

    const stoolGeo = track(new THREE.CylinderGeometry(0.34, 0.28, 0.64, 14))
    for (const dx of [-1.1, 0, 1.1]) {
      const stool = new THREE.Mesh(stoolGeo, butterPillowMat)
      stool.position.set(eastX + dx, 0.32, lobbyCenterZ + 0.38)
      stool.castShadow = true
      framingNode.add(stool)
    }

    const kpiTotem = new THREE.Mesh(
      track(new RoundedBoxGeometry(2.4, 2.25, 0.44, 4, 0.16)),
      slateCabinetMat,
    )
    kpiTotem.position.set(eastX + 2.8, 1.12, lobbyCenterZ + 0.35)
    kpiTotem.rotation.y = -0.35
    kpiTotem.castShadow = true
    framingNode.add(kpiTotem)
    const kpiGlow = new THREE.Mesh(
      track(new THREE.PlaneGeometry(1.95, 1.25)),
      screenMintMat,
    )
    kpiGlow.position.set(eastX + 2.71, 1.38, lobbyCenterZ + 0.56)
    kpiGlow.rotation.y = -0.35
    framingNode.add(kpiGlow)
  }

  // =========================================================================
  // 4. 各部门圆润陶土办公套间（英雄比例工位 + TripoSR 陶土动物/书柜/绿植/道具）
  // =========================================================================
  const heroDeskTopGeo = track(new RoundedBoxGeometry(2.38, 0.22, 1.26, 4, 0.1))
  const heroDeskBaseGeo = track(new RoundedBoxGeometry(2.05, 0.72, 0.92, 4, 0.14))
  const heroMonitorGeo = track(new RoundedBoxGeometry(1.22, 0.68, 0.14, 3, 0.06))
  const heroScreenGeo = track(new THREE.PlaneGeometry(1.08, 0.52))
  const heroChairGeo = track(new THREE.CylinderGeometry(0.46, 0.42, 0.62, 14))
  const fallbackBodyGeo = track(new THREE.CapsuleGeometry(0.36, 0.38, 6, 12))
  const fallbackHeadGeo = track(new THREE.SphereGeometry(0.46, 14, 12))
  const pickGeometry = track(new THREE.PlaneGeometry(1, 1))

  const chairPalette = ['#84b895', '#8ab4e6', '#f0a288', '#bfa4e4', '#ebc676', '#7fc4b8']
  const fallbackFurPalette = ['#d66f3e', '#e5a952', '#f3ede4', '#c57b57', '#6c8ebf', '#de8f4e']

  // 收集全园区 potted-plant 与 bookshelf-cabinet 点位，统一走 InstancedMesh 零额外负担
  const allPlantPositions: Array<[number, number]> = [
    [centerX - portalW / 2 - 1.25, bldgMaxZ - 1.25],
    [centerX + portalW / 2 + 1.25, bldgMaxZ - 1.25],
    [bldgMinX + 1.65, roomsMaxZ + 1.65],
    [bldgMaxX - 1.65, roomsMaxZ + 1.65],
  ]
  const allShelfTransforms: Array<{ x: number; z: number; rotY: number }> = []

  const rooms: CampusRoomHandle[] = []
  const roomByTenant = new Map<number, CampusRoomHandle>()

  for (const room of options.rooms) {
    const group = new THREE.Group()
    group.name = `campus-room-${room.tenantId}`
    group.position.set(room.rect.x, 0, room.rect.z)

    const halfW = room.rect.width / 2
    const halfD = room.rect.depth / 2
    const wallHeight = 2.68
    const wallThick = 0.56

    // 套间专属主题地砖（按 `room.zoneStyle` 差异化加载人字木拼/极客方砖/水磨石/静音织毯，告别千篇一律方盒）
    const suiteFloorMat = track(
      new THREE.MeshStandardMaterial({
        color: '#f7efe3',
        roughness: 0.84,
        metalness: 0.01,
      }),
    )
    const floorTexFile = zoneFloorTextureMap[room.zoneStyle] || 'carpet-texture.png'
    void loadOfficeTexture(floorTexFile, { repeat: [4, 3] }).then((tex) => {
      if (!tex || disposed) return
      suiteFloorMat.map = tex
      suiteFloorMat.needsUpdate = true
    })

    const suiteFloor = new THREE.Mesh(
      track(new THREE.BoxGeometry(room.rect.width - 0.36, 0.06, room.rect.depth - 0.36)),
      suiteFloorMat,
    )
    suiteFloor.position.y = 0.03
    suiteFloor.receiveShadow = true
    group.add(suiteFloor)

    // 夜晚/黄昏室内温馨暖光顶灯（白天自动熄灭，黄昏渐亮，夜景温暖通透）
    const roomWarmLight = new THREE.PointLight('#ffb35c', 0, 17, 1.45)
    roomWarmLight.position.set(0, 2.55, 0)
    group.add(roomWarmLight)
    nightPointLights.push(roomWarmLight)

    const rugTint = new THREE.Color(room.isEmpty ? '#dfd9cf' : room.zoneColor)
    rugTint.lerp(new THREE.Color('#fffaf2'), room.isEmpty ? 0.52 : 0.16)
    const zoneRugBorder = new THREE.Mesh(
      track(new RoundedBoxGeometry(room.rect.width * 0.68, 0.045, room.rect.depth * 0.78, 4, 0.02)),
      awningCreamMat,
    )
    zoneRugBorder.position.set(-1.55, 0.055, 0.25)
    zoneRugBorder.receiveShadow = true
    group.add(zoneRugBorder)

    const zoneRug = new THREE.Mesh(
      track(new RoundedBoxGeometry(room.rect.width * 0.63, 0.055, room.rect.depth * 0.72, 4, 0.02)),
      clayMat(rugTint, 0.86),
    )
    zoneRug.position.set(-1.55, 0.068, 0.25)
    zoneRug.receiveShadow = true
    group.add(zoneRug)

    const capMat = clayMat(room.isEmpty ? '#b8aea0' : room.zoneColor, 0.58)
    const wallAccentTint = new THREE.Color(room.isEmpty ? '#e5ded4' : room.zoneColor).lerp(
      new THREE.Color('#fff9f0'),
      0.26,
    )
    const wallAccentMat = clayMat(wallAccentTint, 0.72)

    // 圆润厚实奶油陶土隔墙 + 室内高辨识度主题护墙裙板 + 胖墩墩彩色压顶收口条
    const backWall = new THREE.Mesh(
      track(new RoundedBoxGeometry(room.rect.width, wallHeight, wallThick, 4, 0.16)),
      creamWallMat,
    )
    backWall.position.set(0, wallHeight / 2, -halfD)
    backWall.castShadow = true
    backWall.receiveShadow = true
    group.add(backWall)

    const backWainscot = new THREE.Mesh(
      track(new RoundedBoxGeometry(room.rect.width - 0.8, 1.38, 0.14, 3, 0.06)),
      wallAccentMat,
    )
    backWainscot.position.set(0, 0.72, -halfD + wallThick / 2 + 0.05)
    backWainscot.receiveShadow = true
    group.add(backWainscot)

    const backCap = new THREE.Mesh(
      track(new RoundedBoxGeometry(room.rect.width + 0.18, 0.26, wallThick + 0.16, 4, 0.12)),
      capMat,
    )
    backCap.position.set(0, wallHeight + 0.1, -halfD)
    backCap.castShadow = true
    group.add(backCap)

    // 后墙圆角企业数智看板
    const wallBoard = new THREE.Mesh(
      track(new RoundedBoxGeometry(4.2, 1.32, 0.22, 3, 0.08)),
      slateCabinetMat,
    )
    wallBoard.position.set(-1.8, 1.62, -halfD + 0.36)
    group.add(wallBoard)
    const wallBoardGlow = new THREE.Mesh(
      track(new THREE.PlaneGeometry(3.8, 0.98)),
      room.isHq ? screenGoldMat : screenSkyMat,
    )
    wallBoardGlow.position.set(-1.8, 1.62, -halfD + 0.48)
    group.add(wallBoardGlow)

    // 登记后墙两侧 TripoSR 陶土书柜与套间角落绿植点位
    allShelfTransforms.push(
      { x: room.rect.x - halfW + 2.35, z: room.rect.z - halfD + 0.95, rotY: 0 },
      { x: room.rect.x + halfW - 2.35, z: room.rect.z - halfD + 0.95, rotY: 0 },
    )
    allPlantPositions.push([room.rect.x - halfW + 1.25, room.rect.z + halfD - 1.35])

    // 双点医院式开放连通翼楼：相邻部门之间开启 4.8m 暖木门廊拱洞 + 连廊地垫，外侧山墙挂圆角陶土窗花箱！
    const archSpan = 4.8
    const segDepth = (room.rect.depth - archSpan) / 2
    const solidSideGeo = track(new RoundedBoxGeometry(wallThick, wallHeight, room.rect.depth, 4, 0.16))
    const solidSideCapGeo = track(
      new RoundedBoxGeometry(wallThick + 0.16, 0.26, room.rect.depth + 0.16, 4, 0.12),
    )
    const splitSideGeo = track(new RoundedBoxGeometry(wallThick, wallHeight, segDepth, 4, 0.16))
    const archLintelGeo = track(new RoundedBoxGeometry(wallThick + 0.12, 0.56, archSpan + 0.4, 4, 0.16))

    for (const sx of [-1, 1] as const) {
      const neighbor = options.rooms.find(
        (other) =>
          other.tenantId !== room.tenantId &&
          Math.abs(other.rect.z - room.rect.z) < 1.0 &&
          Math.abs(other.rect.x - (room.rect.x + sx * (room.rect.width + 2.6))) < 2.2,
      )

      if (neighbor) {
        // 相邻房间侧：前后两段矮实墙 + 顶部连通横梁门楣，形成宽敞跨部门拱门通道
        for (const zSign of [-1, 1]) {
          const seg = new THREE.Mesh(splitSideGeo, creamWallMat)
          seg.position.set(sx * halfW, wallHeight / 2, zSign * (halfD - segDepth / 2))
          seg.castShadow = true
          seg.receiveShadow = true
          group.add(seg)
        }
        const lintel = new THREE.Mesh(archLintelGeo, honeyOakMat)
        lintel.position.set(sx * halfW, wallHeight - 0.22, 0)
        lintel.castShadow = true
        group.add(lintel)

        const sc = new THREE.Mesh(solidSideCapGeo, capMat)
        sc.position.set(sx * halfW, wallHeight + 0.1, 0)
        sc.castShadow = true
        group.add(sc)

        // 仅在右侧接缝绘一次跨部门连廊木踏板 + 共享水吧点缀，避免成对重复创建
        if (sx === 1) {
          const gapBridge = new THREE.Mesh(
            track(new RoundedBoxGeometry(2.7, 0.065, 4.2, 3, 0.025)),
            honeyOakMat,
          )
          gapBridge.position.set(halfW + 1.3, 0.035, 0)
          gapBridge.receiveShadow = true
          group.add(gapBridge)
        }
      } else {
        // 建筑外侧端墙：完整圆角墙 + 动森风外挂陶土窗台花箱
        const sw = new THREE.Mesh(solidSideGeo, creamWallMat)
        sw.position.set(sx * halfW, wallHeight / 2, 0)
        sw.castShadow = true
        sw.receiveShadow = true
        group.add(sw)

        const sc = new THREE.Mesh(solidSideCapGeo, capMat)
        sc.position.set(sx * halfW, wallHeight + 0.1, 0)
        sc.castShadow = true
        group.add(sc)

        const planter = new THREE.Mesh(
          track(new RoundedBoxGeometry(0.68, 0.46, 3.8, 3, 0.14)),
          terracottaTrimMat,
        )
        planter.position.set(sx * (halfW + 0.36), 0.72, 0)
        planter.castShadow = true
        group.add(planter)
        for (const fz of [-1.2, 0, 1.2]) {
          const bush = new THREE.Mesh(flowerGeo, fz === 0 ? flowerMats[0]! : foliageMats[1]!)
          bush.scale.setScalar(1.35)
          bush.position.set(sx * (halfW + 0.38), 1.06, fz)
          group.add(bush)
        }
      }
    }

    // 前侧圆角矮墙 + 通透玻璃窗 + 宽敞拱门感迎宾门洞
    const doorWidth = 4.4
    const wingW = (room.rect.width - doorWidth) / 2
    const frontLowGeo = track(new RoundedBoxGeometry(wingW, 0.88, wallThick, 4, 0.16))
    const frontGlassGeo = track(new THREE.BoxGeometry(wingW - 0.2, wallHeight - 0.96, 0.1))
    const frontCapGeo = track(
      new RoundedBoxGeometry(wingW + 0.14, 0.26, wallThick + 0.14, 4, 0.12),
    )
    for (const sx of [-1, 1]) {
      const wx = sx * (halfW - wingW / 2)
      const low = new THREE.Mesh(frontLowGeo, creamWallMat)
      low.position.set(wx, 0.44, halfD)
      low.castShadow = true
      group.add(low)

      const gl = new THREE.Mesh(frontGlassGeo, glassMaterial)
      gl.position.set(wx, 0.88 + (wallHeight - 0.96) / 2, halfD)
      group.add(gl)

      const fc = new THREE.Mesh(frontCapGeo, capMat)
      fc.position.set(wx, wallHeight + 0.1, halfD)
      group.add(fc)
    }

    const doormat = new THREE.Mesh(
      track(new RoundedBoxGeometry(3.5, 0.07, 1.3, 3, 0.03)),
      capMat,
    )
    doormat.position.set(0, 0.055, halfD + 0.18)
    group.add(doormat)

    // ---- 套间主工作区：英雄比例圆角木桌 + 真实 TripoSR 陶土动物员工 ----
    if (room.isEmpty) {
      const ghostGeo = track(EdgesGeometryFromBox(2.2, 0.18, 1.15))
      for (const off of heroRoomDeskOffsets(4)) {
        const ghost = new THREE.LineSegments(ghostGeo, emptyOutlineMaterial)
        ghost.position.set(off.x, 0.82, off.z)
        group.add(ghost)
      }
    } else {
      const deskCount = Math.min(Math.max(room.totalMembers + 2, 4), 6)
      const offsets = heroRoomDeskOffsets(deskCount)
      const desks = new THREE.InstancedMesh(heroDeskTopGeo, honeyOakMat, offsets.length)
      const bases = new THREE.InstancedMesh(heroDeskBaseGeo, creamWallMat, offsets.length)
      const monitors = new THREE.InstancedMesh(heroMonitorGeo, slateCabinetMat, offsets.length)
      const screens = new THREE.InstancedMesh(
        heroScreenGeo,
        room.workingMembers > 0 ? screenMintMat : screenSkyMat,
        offsets.length,
      )
      const chairInstMat = track(
        createClayMaterial({ vertexColors: false, color: '#ffffff', roughness: 0.8 }),
      )
      const chairs = new THREE.InstancedMesh(heroChairGeo, chairInstMat, offsets.length)

      const dummy = new THREE.Object3D()
      const tmpColor = new THREE.Color()
      offsets.forEach((off, index) => {
        dummy.position.set(off.x, 0.84, off.z)
        dummy.rotation.set(0, 0, 0)
        dummy.scale.setScalar(1)
        dummy.updateMatrix()
        desks.setMatrixAt(index, dummy.matrix)

        dummy.position.set(off.x, 0.42, off.z)
        dummy.updateMatrix()
        bases.setMatrixAt(index, dummy.matrix)

        dummy.position.set(off.x, 1.32, off.z - 0.25)
        dummy.updateMatrix()
        monitors.setMatrixAt(index, dummy.matrix)

        dummy.position.set(off.x, 1.32, off.z - 0.17)
        dummy.updateMatrix()
        screens.setMatrixAt(index, dummy.matrix)

        dummy.position.set(off.x, 0.36, off.z + 1.05)
        dummy.updateMatrix()
        chairs.setMatrixAt(index, dummy.matrix)
        chairs.setColorAt(
          index,
          tmpColor.set(room.zoneColor || chairPalette[(index + room.slotIndex) % chairPalette.length]!),
        )
      })
      const contactShadowTex = getContactShadowTexture()
      if (contactShadowTex) {
        const aoPlane = new THREE.Mesh(
          track(new THREE.PlaneGeometry(room.rect.width * 0.62, room.rect.depth * 0.68)),
          track(
            new THREE.MeshBasicMaterial({
              map: contactShadowTex,
              transparent: true,
              opacity: 0.55,
              depthWrite: false,
            }),
          ),
        )
        aoPlane.rotation.x = -Math.PI / 2
        aoPlane.position.set(-1.55, 0.098, 0.35)
        group.add(aoPlane)
      }
      desks.instanceMatrix.needsUpdate = true
      bases.instanceMatrix.needsUpdate = true
      monitors.instanceMatrix.needsUpdate = true
      screens.instanceMatrix.needsUpdate = true
      chairs.instanceMatrix.needsUpdate = true
      if (chairs.instanceColor) chairs.instanceColor.needsUpdate = true
      desks.castShadow = true
      desks.receiveShadow = true
      bases.castShadow = true
      group.add(bases, desks, monitors, screens, chairs)

      // 坐姿陶土角色：先放饱满黏土兜底偶，异步替换为真实 TripoSR 8 款陶土动物 `.glb`！
      const charCount = Math.min(Math.max(room.totalMembers, 2), offsets.length)
      for (let i = 0; i < charCount; i += 1) {
        const off = offsets[i]
        if (!off) continue
        const isLastAI = room.aiSeatCount > 0 && i === charCount - 1
        const fallbackGroup = new THREE.Group()
        fallbackGroup.position.set(off.x, 0, off.z + 1.05)
        const fMat = clayMat(
          isLastAI
            ? '#5bc0eb'
            : fallbackFurPalette[(i + room.slotIndex * 2) % fallbackFurPalette.length]!,
          0.78,
        )
        const fb = new THREE.Mesh(fallbackBodyGeo, fMat)
        fb.position.y = 0.92
        fb.castShadow = true
        const fh = new THREE.Mesh(fallbackHeadGeo, fMat)
        fh.position.y = 1.56
        fh.castShadow = true
        fallbackGroup.add(fb, fh)
        group.add(fallbackGroup)

        if (isLastAI) {
          const halo = new THREE.Mesh(
            track(new THREE.RingGeometry(0.68, 0.92, 28)),
            aiHaloMat,
          )
          halo.rotation.x = -Math.PI / 2
          halo.position.set(off.x, 0.08, off.z + 1.05)
          group.add(halo)
        }

        const modelSlug = isLastAI
          ? 'ai-digital-employee.glb'
          : L1_PET_SLUGS[(i + room.slotIndex * 3) % L1_PET_SLUGS.length]!

        void loadClayModelClone(modelSlug, { targetHeight: 2.15 }).then((clone) => {
          if (!clone || disposed) return
          clone.mesh.position.set(off.x, 0.04, off.z + 1.05)
          clone.mesh.rotation.y = Math.PI
          if (room.tenantId) clone.mesh.userData.roomTenantId = room.tenantId
          fallbackGroup.visible = false
          group.add(clone.mesh)
        })
      }
    }

    // ---- 套间右侧职能特色陶土专区（严格随 `room.zoneStyle` 切换建筑陈设，改风格即换全套特色家具！） ----
    const zoneX = halfW - 2.75
    if (room.zoneStyle === 'executive_oak') {
      // 胡桃木行政厅：圆角胡桃木董事会议长桌 + 6 把主题色陶土圆椅 + `prop-executive.glb` 领航奖杯雕塑
      const boardTable = new THREE.Mesh(
        track(new RoundedBoxGeometry(2.35, 0.82, 5.2, 4, 0.22)),
        cocoaWoodMat,
      )
      boardTable.position.set(zoneX, 0.41, 0.45)
      boardTable.castShadow = true
      group.add(boardTable)
      for (const dz of [-1.65, 0, 1.65]) {
        for (const dx of [-1.45, 1.45]) {
          const ch = new THREE.Mesh(heroChairGeo, capMat)
          ch.scale.setScalar(0.82)
          ch.position.set(zoneX + dx, 0.3, 0.45 + dz)
          ch.castShadow = true
          group.add(ch)
        }
      }
      void loadClayModelClone('prop-executive.glb', { targetHeight: 1.18 }).then((clone) => {
        if (!clone || disposed) return
        clone.mesh.position.set(zoneX, 0.84, 0.45)
        group.add(clone.mesh)
      })
    } else if (room.zoneStyle === 'tech_lab') {
      // 极客算力工坊：双联石板蓝 AI 服务器机柜（带冰蓝/翠绿发光灯带）+ 冲刺白板 + `prop-engineering.glb`
      for (const [dz, glowMat] of [
        [-1.75, screenMintMat],
        [-0.25, screenSkyMat],
      ] as const) {
        const rack = new THREE.Mesh(
          track(new RoundedBoxGeometry(1.38, 2.18, 1.15, 4, 0.18)),
          slateCabinetMat,
        )
        rack.position.set(zoneX + 0.45, 1.09, dz)
        rack.castShadow = true
        group.add(rack)
        const led = new THREE.Mesh(
          track(new THREE.PlaneGeometry(0.2, 1.5)),
          glowMat,
        )
        led.position.set(zoneX - 0.25, 1.12, dz)
        led.rotation.y = -Math.PI / 2
        group.add(led)
      }
      const kanban = new THREE.Mesh(
        track(new RoundedBoxGeometry(1.85, 0.84, 1.45, 4, 0.16)),
        honeyOakMat,
      )
      kanban.position.set(zoneX, 0.42, 2.55)
      kanban.castShadow = true
      group.add(kanban)
      void loadClayModelClone('prop-engineering.glb', { targetHeight: 1.2 }).then((clone) => {
        if (!clone || disposed) return
        clone.mesh.position.set(zoneX, 0.85, 2.55)
        group.add(clone.mesh)
      })
    } else if (room.zoneStyle === 'creative_terrazzo') {
      // 灵感水磨石室：创意脑暴大圆桌 + 4 把撞色圆凳 + 棉花糖休闲沙发 (`cozy-sofa.glb`) + `prop-design.glb`
      const roundTable = new THREE.Mesh(
        track(new THREE.CylinderGeometry(1.42, 1.32, 0.8, 24)),
        honeyOakMat,
      )
      roundTable.position.set(zoneX, 0.4, -0.55)
      roundTable.castShadow = true
      group.add(roundTable)
      for (const [cx, cz] of [
        [-1.68, -0.55],
        [1.68, -0.55],
        [0, -2.18],
        [0, 1.1],
      ] as Array<[number, number]>) {
        const c = new THREE.Mesh(heroChairGeo, capMat)
        c.scale.setScalar(0.82)
        c.position.set(zoneX + cx, 0.3, cz)
        c.castShadow = true
        group.add(c)
      }
      const fallbackSofa = new THREE.Mesh(
        track(new RoundedBoxGeometry(2.5, 0.66, 1.15, 4, 0.24)),
        sageSofaMat,
      )
      fallbackSofa.position.set(zoneX, 0.33, 3.1)
      fallbackSofa.castShadow = true
      group.add(fallbackSofa)
      void loadClayModelClone('cozy-sofa.glb', { targetHeight: 1.35 }).then((clone) => {
        if (!clone || disposed) return
        clone.mesh.position.set(zoneX, 0.04, 3.1)
        clone.mesh.rotation.y = Math.PI
        fallbackSofa.visible = false
        group.add(clone.mesh)
      })
      void loadClayModelClone('prop-design.glb', { targetHeight: 1.15 }).then((clone) => {
        if (!clone || disposed) return
        clone.mesh.position.set(zoneX, 0.82, -0.55)
        group.add(clone.mesh)
      })
    } else {
      // 敏捷协同大厅（`ops_carpet`）：套间专属能量补给站（自动贩卖机 + 饮水机）+ 实时效能立屏 + `prop-ops.glb`
      const opsBar = new THREE.Mesh(
        track(new RoundedBoxGeometry(2.15, 0.92, 1.25, 4, 0.2)),
        honeyOakMat,
      )
      opsBar.position.set(zoneX, 0.46, 2.35)
      opsBar.castShadow = true
      group.add(opsBar)
      void loadClayModelClone('vending-machine.glb', { targetHeight: 2.15 }).then((clone) => {
        if (!clone || disposed) return
        clone.mesh.position.set(zoneX + 0.35, 0.04, -1.55)
        clone.mesh.rotation.y = -Math.PI / 2
        group.add(clone.mesh)
      })
      void loadClayModelClone('water-cooler.glb', { targetHeight: 1.72 }).then((clone) => {
        if (!clone || disposed) return
        clone.mesh.position.set(zoneX + 0.35, 0.04, 0.15)
        clone.mesh.rotation.y = -Math.PI / 2
        group.add(clone.mesh)
      })
      void loadClayModelClone('prop-ops.glb', { targetHeight: 1.1 }).then((clone) => {
        if (!clone || disposed) return
        clone.mesh.position.set(zoneX, 0.94, 2.35)
        group.add(clone.mesh)
      })
    }

    // 悬浮陶土徽章门牌（归入 OVERLAY_NO_AO_LAYER 避免 GTAO 深度黑框）
    const signCanvas = document.createElement('canvas')
    signCanvas.width = SIGN_CANVAS_WIDTH
    signCanvas.height = SIGN_CANVAS_HEIGHT
    const signTexture = track(createSignTexture(signCanvas))
    drawRoomSign(signCanvas, room, options.signLinesOf(room), room.zoneColor)
    signTexture.needsUpdate = true
    const signMaterial = track(
      new THREE.SpriteMaterial({
        map: signTexture,
        transparent: true,
        depthWrite: false,
        depthTest: false,
        fog: false,
        toneMapped: false,
      }),
    )
    const sign = new THREE.Sprite(signMaterial)
    sign.layers.set(SPRITE_HUD_LAYER)
    const signWidth = 12.8
    sign.scale.set(signWidth, signWidth / (SIGN_CANVAS_WIDTH / SIGN_CANVAS_HEIGHT), 1)
    sign.position.set(0, wallHeight + 1.42, halfD - 0.35)
    sign.renderOrder = 20
    group.add(sign)

    // 悬停金色高亮外框（严格底面对齐 y = 0.0）
    const outlineGeometry = track(
      new THREE.EdgesGeometry(
        new THREE.BoxGeometry(room.rect.width + 0.6, wallHeight + 0.36, room.rect.depth + 0.6),
      ),
    )
    const outline = new THREE.LineSegments(outlineGeometry, outlineMaterial)
    outline.layers.set(OVERLAY_NO_AO_LAYER)
    outline.position.set(0, (wallHeight + 0.36) / 2, 0)
    outline.visible = false
    outline.renderOrder = 6
    group.add(outline)

    const pickPlane = new THREE.Mesh(
      pickGeometry,
      track(new THREE.MeshBasicMaterial({ transparent: true, opacity: 0, depthWrite: false })),
    )
    pickPlane.scale.set(room.rect.width, room.rect.depth, 1)
    pickPlane.rotation.x = -Math.PI / 2
    pickPlane.position.y = 0.08
    pickPlane.userData.roomTenantId = room.tenantId
    pickPlane.name = `campus-pick-${room.tenantId}`
    group.add(pickPlane)

    framingNode.add(group)
    const handle: CampusRoomHandle = {
      tenantId: room.tenantId,
      room,
      group,
      outline,
      sign,
      signCanvas,
      signTexture,
      pickPlane,
    }
    rooms.push(handle)
    roomByTenant.set(room.tenantId, handle)
  }

  // 合批挂载全园区 TripoSR `potted-plant.glb` 与 `bookshelf-cabinet.glb`
  const fallbackPlants = new THREE.Group()
  const potGeo = track(new THREE.CylinderGeometry(0.46, 0.36, 0.68, 12))
  for (const [px, pz] of allPlantPositions) {
    const pot = new THREE.Mesh(potGeo, creamWallMat)
    pot.position.set(px, 0.34, pz)
    const bush = new THREE.Mesh(puffMidGeo, foliageMats[1]!)
    bush.position.set(px, 1.15, pz)
    fallbackPlants.add(pot, bush)
  }
  framingNode.add(fallbackPlants)

  void loadClayModelAsset('potted-plant.glb').then((asset) => {
    if (!asset || disposed || !allPlantPositions.length) return
    const mesh = new THREE.InstancedMesh(
      asset.geometry,
      getSharedClayMaterial(),
      allPlantPositions.length,
    )
    const dummy = new THREE.Object3D()
    const scale = 2.05 / Math.max(asset.size.height, 0.1)
    allPlantPositions.forEach(([px, pz], idx) => {
      dummy.position.set(px, 0.04, pz)
      dummy.rotation.set(0, idx * 1.05, 0)
      dummy.scale.setScalar(scale)
      dummy.updateMatrix()
      mesh.setMatrixAt(idx, dummy.matrix)
    })
    mesh.instanceMatrix.needsUpdate = true
    mesh.castShadow = true
    fallbackPlants.visible = false
    framingNode.add(mesh)
  })

  const fallbackShelves = new THREE.Group()
  const shelfBoxGeo = track(new RoundedBoxGeometry(2.3, 1.45, 0.72, 3, 0.12))
  for (const s of allShelfTransforms) {
    const m = new THREE.Mesh(shelfBoxGeo, honeyOakMat)
    m.position.set(s.x, 0.75, s.z)
    m.castShadow = true
    fallbackShelves.add(m)
  }
  framingNode.add(fallbackShelves)

  void loadClayModelAsset('bookshelf-cabinet.glb').then((asset) => {
    if (!asset || disposed || !allShelfTransforms.length) return
    const mesh = new THREE.InstancedMesh(
      asset.geometry,
      getSharedClayMaterial(),
      allShelfTransforms.length,
    )
    const dummy = new THREE.Object3D()
    const scale = 2.15 / Math.max(asset.size.height, 0.1)
    allShelfTransforms.forEach((s, idx) => {
      dummy.position.set(s.x, 0.04, s.z)
      dummy.rotation.set(0, s.rotY, 0)
      dummy.scale.setScalar(scale)
      dummy.updateMatrix()
      mesh.setMatrixAt(idx, dummy.matrix)
    })
    mesh.instanceMatrix.needsUpdate = true
    mesh.castShadow = true
    fallbackShelves.visible = false
    framingNode.add(mesh)
  })

  // ---- 5. 黄金午后暖调陶土光影 ----
  const hemisphere = new THREE.HemisphereLight('#fff8ee', '#d8be9e', 1.6)
  root.add(hemisphere)
  const dirLight = new THREE.DirectionalLight('#fff0d2', 1.78)
  dirLight.position.set(centerX - 18, 38, centerZ + 24)
  dirLight.target.position.set(centerX, 0, centerZ)
  dirLight.castShadow = true
  dirLight.shadow.mapSize.set(2048, 2048)
  const shadowHalfX = Math.max(38, bldgWidth * 0.65)
  const shadowHalfZ = Math.max(32, bldgDepth * 0.65)
  dirLight.shadow.camera.left = -shadowHalfX
  dirLight.shadow.camera.right = shadowHalfX
  dirLight.shadow.camera.top = shadowHalfZ
  dirLight.shadow.camera.bottom = -shadowHalfZ
  dirLight.shadow.camera.near = 4
  dirLight.shadow.camera.far = 115
  dirLight.shadow.bias = -0.0008
  dirLight.shadow.normalBias = 0.022
  root.add(dirLight)
  root.add(dirLight.target)

  // 反向暖调天光漫反射补光（模拟地面与邻墙二次弹射柔光，消除死黑背光面）
  const bounceLight = new THREE.DirectionalLight('#ffdfba', 0.46)
  bounceLight.position.set(centerX + 22, 18, centerZ - 20)
  bounceLight.target.position.set(centerX, 0, centerZ)
  root.add(bounceLight)
  root.add(bounceLight.target)

  const ambient = new THREE.AmbientLight('#fff9f0', 0.42)
  root.add(ambient)

  return {
    root,
    framingNode,
    rooms,
    updateRoom(room: CampusRoom) {
      const handle = roomByTenant.get(room.tenantId)
      if (!handle) return
      handle.room = room
      drawRoomSign(handle.signCanvas, room, options.signLinesOf(room), room.zoneColor)
      handle.signTexture.needsUpdate = true
    },
    setActiveRoom(tenantId: number) {
      for (const handle of rooms) {
        const active = handle.tenantId === tenantId
        handle.outline.visible = active
        handle.sign.position.y = 2.68 + (active ? 1.58 : 1.36)
      }
    },
    roomCenter(tenantId: number) {
      const handle = roomByTenant.get(tenantId)
      if (!handle) return null
      return new THREE.Vector3(handle.room.rect.x, 0, handle.room.rect.z)
    },
    setClockAngles(hourRad: number, minuteRad: number) {
      if (clockHourPivot) clockHourPivot.rotation.z = hourRad
      if (clockMinutePivot) clockMinutePivot.rotation.z = minuteRad
    },
    applyAtmosphere(palette: AtmosphereLightPalette) {
      hemisphere.color.set(palette.hemiSkyHex)
      hemisphere.groundColor.set(palette.hemiGroundHex)
      hemisphere.intensity = palette.hemiIntensity
      dirLight.color.set(palette.sunHex)
      dirLight.intensity = palette.sunIntensity
      dirLight.position.set(
        centerX + palette.sunPosition[0],
        palette.sunPosition[1] + 4,
        centerZ + palette.sunPosition[2],
      )
      ambient.color.set(palette.ambientHex)
      ambient.intensity = palette.ambientIntensity
      bounceLight.color.set(palette.phase === 'night' ? '#4a629e' : '#ffdfba')
      bounceLight.intensity =
        palette.phase === 'night' ? 0.05 : palette.phase === 'dusk' ? 0.18 : 0.3
      lanternGlowMat.emissiveIntensity = palette.phase === 'night' ? 2.6 : palette.isNightLike ? 1.5 : 0.22
      for (const pl of nightPointLights) {
        pl.intensity = palette.warmLampIntensity
      }
    },
    animate(elapsedSec: number) {
      animatedTrees.forEach((tr, idx) => {
        tr.rotation.z = Math.sin(elapsedSec * 1.15 + idx * 0.9) * 0.022
      })
      animatedKoi.forEach((k, idx) => {
        const a = k.baseAngle + elapsedSec * (0.55 + idx * 0.12)
        k.mesh.position.x = Math.cos(a) * k.radius
        k.mesh.position.z = Math.sin(a) * k.radius
        k.mesh.rotation.z = -a
      })
    },
    dispose() {
      disposed = true
      for (const resource of disposables) resource.dispose()
    },
  }
}

function BoxGeometryTopAligned(w: number, h: number, d: number): THREE.BoxGeometry {
  return new THREE.BoxGeometry(w, h, d)
}

function EdgesGeometryFromBox(w: number, h: number, d: number): THREE.EdgesGeometry {
  const box = new THREE.BoxGeometry(w, h, d)
  const edges = new THREE.EdgesGeometry(box)
  box.dispose()
  return edges
}

export const CAMPUS_FLOOR_ROOM_LIMIT = CAMPUS_ROOMS_PER_FLOOR
