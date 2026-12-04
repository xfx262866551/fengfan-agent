/**
 * 企业总部园区 3D 模拟经营沙盘（L1 园区总览）：
 *
 * 核心架构与防滞空几何契约：
 *   1. 严格以 `options.rooms` 全部房间的真实世界包围盒 `[roomsMinX..roomsMaxX] × [roomsMinZ..roomsMaxZ]`
 *      为唯一几何基准，向外对称延展「企业前厅大堂（+9.2m）+ 环形走廊 + 外立面幕墙 + 阶梯花岗岩基座 + 园林广场」，
 *      从数学上根除任何房间数（1–6 间）或 360° 旋转视角下的房间悬空外探；
 *   2. 企业化场景分区：入口纪念碑立牌与迎宾台阶 → 曲面企业前台与访客洽谈大堂 → 茶水吧与企业数智大屏 →
 *      按部门职能差异化精装的玻璃隔断办公套间（HQ 董事会议桌 / 研发部 AI 机柜与敏捷看板 / 市场部创意圆桌）；
 *   3. 游戏化微缩表现：多色坐姿小人、AI 全息蓝环工位、发光双联屏、立体彩色屋檐收口与超宽不截断徽章门牌。
 */
import * as THREE from 'three'

import {
  CAMPUS_ROOMS_PER_FLOOR,
  campusOverviewSlotOffsets,
  type CampusRoom,
} from './officeCampusModel'
import { getSharedClayMaterial, loadClayModelAsset } from './OfficeAssetLoader'

export const SIGN_CANVAS_WIDTH = 880
export const SIGN_CANVAS_HEIGHT = 264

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
  /** 供自适应镜头取景使用的核心建筑包围节点（不含外围大草坪边缘，确保镜头饱满聚焦主楼）。 */
  framingNode: THREE.Object3D
  rooms: CampusRoomHandle[]
  updateRoom: (room: CampusRoom) => void
  setActiveRoom: (tenantId: number) => void
  roomCenter: (tenantId: number) => THREE.Vector3 | null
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

/** 绘制企业级模拟经营立体门牌：820px 超宽画布，确保「风帆科技（总公司）」等长名称完整清晰零截断。 */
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

  // 底部立体阴影唇边（牌匾厚度感）
  ctx.fillStyle = 'rgba(30, 41, 59, 0.24)'
  roundRect(ctx, 12, 16, width - 24, height - 20, 36)
  ctx.fill()

  // 暖象牙白企业牌匾主体 + 部门主题色描边
  ctx.fillStyle = '#fffdf9'
  roundRect(ctx, 12, 8, width - 24, height - 24, 36)
  ctx.fill()
  ctx.strokeStyle = accent
  ctx.lineWidth = 5.5
  ctx.stroke()

  // 顶部细高光装饰线
  ctx.fillStyle = accent
  roundRect(ctx, 42, 8, width - 84, 7, 3.5)
  ctx.fill()

  // 左侧部门彩色立体圆章
  const badgeCx = 74
  const badgeCy = height / 2 - 2
  ctx.fillStyle = accent
  ctx.beginPath()
  ctx.arc(badgeCx, badgeCy, 38, 0, Math.PI * 2)
  ctx.fill()

  ctx.fillStyle = '#ffffff'
  ctx.font = '700 36px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  const initial = (room.name || '部').trim().slice(0, 1)
  ctx.fillText(initial, badgeCx, badgeCy + 2)

  // 总部 HQ 皇冠金章
  const hasHqPill = room.isHq
  if (hasHqPill) {
    ctx.fillStyle = '#d97706'
    roundRect(ctx, width - 118, 26, 86, 38, 19)
    ctx.fill()
    ctx.fillStyle = '#ffffff'
    ctx.font = '700 22px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText('HQ 总部', width - 75, 46)
  }

  // 部门名称（自动字号自适应 + 宽画布，杜绝常见企业部门名被截断）
  ctx.textAlign = 'left'
  ctx.textBaseline = 'middle'
  ctx.fillStyle = '#182230'
  const maxTitleWidth = width - (hasHqPill ? 262 : 162)
  let fontSize = 42
  ctx.font = `700 ${fontSize}px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif`
  if (ctx.measureText(title).width > maxTitleWidth) {
    fontSize = 36
    ctx.font = `700 ${fontSize}px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif`
  }
  let shown = title
  if (ctx.measureText(shown).width > maxTitleWidth) {
    while (shown.length > 1 && ctx.measureText(`${shown}…`).width > maxTitleWidth) {
      shown = shown.slice(0, -1)
    }
    shown = `${shown}…`
  }
  ctx.fillText(shown, 132, height * 0.37)

  // 第二行：实时在岗态势胶囊条
  if (room.isEmpty) {
    ctx.fillStyle = '#64748b'
    ctx.font = '700 29px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(lines.empty, 132, height * 0.72)
  } else {
    ctx.fillStyle = '#f1f5f9'
    roundRect(ctx, 130, height * 0.56, width - 158, 48, 24)
    ctx.fill()

    // 在岗呼吸绿点 / 待命蓝灰点
    ctx.fillStyle = room.workingMembers > 0 ? '#16a34a' : '#3b82f6'
    ctx.beginPath()
    ctx.arc(154, height * 0.56 + 24, 9, 0, Math.PI * 2)
    ctx.fill()

    ctx.fillStyle = '#0f172a'
    ctx.font = '700 33px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    ctx.fillText(lines.subtitle, 174, height * 0.56 + 26)

    if (room.aiSeatCount > 0) {
      const aiText = `AI×${room.aiSeatCount}`
      ctx.fillStyle = '#e0f2fe'
      roundRect(ctx, width - 134, height * 0.56 + 7, 94, 34, 17)
      ctx.fill()
      ctx.fillStyle = '#0284c7'
      ctx.font = '700 23px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
      ctx.textAlign = 'center'
      ctx.fillText(aiText, width - 87, height * 0.56 + 25)
      ctx.textAlign = 'left'
    } else if (lines.overflow) {
      ctx.fillStyle = accent
      ctx.font = '700 26px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
      ctx.textAlign = 'right'
      ctx.fillText(lines.overflow, width - 42, height * 0.56 + 25)
      ctx.textAlign = 'left'
    }
  }
  return shown
}

function createSignTexture(canvas: HTMLCanvasElement): THREE.CanvasTexture {
  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  texture.minFilter = THREE.LinearFilter
  texture.magFilter = THREE.LinearFilter
  texture.anisotropy = 4
  texture.generateMipmaps = false
  return texture
}

/** 计算当前楼层所有房间的精确平面包围盒（空列表时回退标准 3 列首排范围）。 */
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
    // 单房间时保证主楼至少具备端庄的总部横向面宽（>= 30m）
    const spanX = roomsMaxX - roomsMinX
    if (spanX < 28) {
      const pad = (28 - spanX) / 2
      roomsMinX -= pad
      roomsMaxX += pad
    }
  }

  const sideMargin = 2.8
  const backMargin = 2.4
  const lobbyDepth = 9.2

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

export function buildCampus(options: CampusBuildOptions): CampusBuildHandle {
  const root = new THREE.Group()
  root.name = 'office-campus'

  // 核心建筑与房间挂在 framingNode 下，外围园林草坪挂在 root 下：
  // 既保证任意旋转视角草坪饱满托底，又让默认镜头聚焦在核心主楼上。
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

  // ---- 共享企业建筑与沙盘材质 ----
  const lawnMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#bfd0a8', roughness: 0.94 }),
  )
  const plazaStoneMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#dfd7ca', roughness: 0.86 }),
  )
  const podiumGraniteMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#5c4d42', roughness: 0.84 }),
  )
  const podiumTrimMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#8c6d53', roughness: 0.78 }),
  )
  const hqFloorMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#ede3d4', roughness: 0.82 }),
  )
  const facadeStoneMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#f3ece1', roughness: 0.8 }),
  )
  const roofBronzeMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#3b4252', roughness: 0.55, metalness: 0.3 }),
  )
  const wallBodyMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#faf6ef', roughness: 0.82 }),
  )
  const woodOakMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#d8b48a', roughness: 0.72 }),
  )
  const woodWalnutMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#6f4e37', roughness: 0.74 }),
  )
  const corridorRugMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#c87352', roughness: 0.92 }),
  )
  const vipNavyMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#1e3a8a', roughness: 0.62, metalness: 0.15 }),
  )
  const sofaSageMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#6b9b8a', roughness: 0.84 }),
  )
  const serverSlateMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#1e293b', roughness: 0.5, metalness: 0.35 }),
  )
  const glassMaterial = track(
    new THREE.MeshPhysicalMaterial({
      color: '#cbe5f6',
      transparent: true,
      opacity: 0.38,
      roughness: 0.08,
      metalness: 0.08,
      transmission: 0.36,
      side: THREE.DoubleSide,
      depthWrite: false,
    }),
  )
  const frostedBandMaterial = track(
    new THREE.MeshBasicMaterial({
      color: '#f8fafc',
      transparent: true,
      opacity: 0.52,
      side: THREE.DoubleSide,
      depthWrite: false,
    }),
  )
  const deskMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#e8d3b0', roughness: 0.74 }),
  )
  const monitorBezelMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#1f2937', roughness: 0.58 }),
  )
  const screenCyanMaterial = track(new THREE.MeshBasicMaterial({ color: '#38bdf8' }))
  const screenEmeraldMaterial = track(new THREE.MeshBasicMaterial({ color: '#34d399' }))
  const screenAmberMaterial = track(new THREE.MeshBasicMaterial({ color: '#fbbf24' }))
  const aiHaloMaterial = track(
    new THREE.MeshBasicMaterial({
      color: '#38bdf8',
      transparent: true,
      opacity: 0.65,
      side: THREE.DoubleSide,
      depthWrite: false,
    }),
  )
  const emptyOutlineMaterial = track(
    new THREE.LineBasicMaterial({ color: '#94a3b8', transparent: true, opacity: 0.6 }),
  )
  const outlineMaterial = track(
    new THREE.LineBasicMaterial({ color: '#f59e0b', transparent: true, opacity: 0.98 }),
  )

  // =========================================================================
  // 1. 多层级实心园区地基（彻底消灭房间悬空：所有房间严格落在 hqFloor 内部）
  // =========================================================================
  const parkWidth = bldgWidth + 12.0
  const parkDepth = bldgDepth + 13.0
  const parkLawn = new THREE.Mesh(
    track(new THREE.BoxGeometry(parkWidth, 0.24, parkDepth)),
    lawnMaterial,
  )
  parkLawn.name = 'campus-park-lawn'
  parkLawn.position.set(centerX, -0.64, centerZ + 1.0)
  parkLawn.receiveShadow = true
  root.add(parkLawn)

  // 园林环道与入口前广场石材铺装
  const perimeterWalk = new THREE.Mesh(
    track(new THREE.BoxGeometry(bldgWidth + 5.2, 0.06, bldgDepth + 6.4)),
    plazaStoneMaterial,
  )
  perimeterWalk.position.set(centerX, -0.5, centerZ + 0.8)
  perimeterWalk.receiveShadow = true
  root.add(perimeterWalk)

  // 下层花岗岩建筑台基（顶面 y = -0.24，底面 y = -0.52 嵌入石材广场）
  const podiumLower = new THREE.Mesh(
    track(new THREE.BoxGeometry(bldgWidth + 1.5, 0.28, bldgDepth + 1.5)),
    podiumGraniteMaterial,
  )
  podiumLower.name = 'campus-podium-lower'
  podiumLower.position.set(centerX, -0.38, centerZ)
  podiumLower.receiveShadow = true
  podiumLower.castShadow = true
  framingNode.add(podiumLower)

  // 中层暖木腰线台基（顶面 y = -0.10）
  const podiumMid = new THREE.Mesh(
    track(new THREE.BoxGeometry(bldgWidth + 0.6, 0.16, bldgDepth + 0.6)),
    podiumTrimMaterial,
  )
  podiumMid.position.set(centerX, -0.18, centerZ)
  podiumMid.receiveShadow = true
  framingNode.add(podiumMid)

  // 主楼室内总地板（顶面严格对齐 y = 0.00！）
  const hqSlab = new THREE.Mesh(
    track(new THREE.BoxGeometry(bldgWidth, 0.22, bldgDepth)),
    hqFloorMaterial,
  )
  hqSlab.name = 'campus-hq-slab'
  hqSlab.position.set(centerX, -0.11, centerZ)
  hqSlab.receiveShadow = true
  hqSlab.castShadow = true
  framingNode.add(hqSlab)

  // 正门三层迎宾石阶（衔接 y=-0.50 前广场与 y=0.00 大堂正门）
  for (let s = 0; s < 3; s += 1) {
    const stepW = 9.2 + s * 0.9
    const stepD = 0.85 + s * 0.55
    const stepMesh = new THREE.Mesh(
      track(new THREE.BoxGeometry(stepW, 0.14, stepD)),
      s === 0 ? hqFloorMaterial : plazaStoneMaterial,
    )
    stepMesh.position.set(centerX, -0.12 - s * 0.14, bldgMaxZ + 0.55 + s * 0.45)
    stepMesh.receiveShadow = true
    stepMesh.castShadow = true
    framingNode.add(stepMesh)
  }

  // 前广场右侧：企业精神堡垒（Monument Sign）与景观灌木篱
  const monumentGroup = new THREE.Group()
  monumentGroup.position.set(centerX + 8.4, -0.48, bldgMaxZ + 2.5)
  const monumentBase = new THREE.Mesh(
    track(new THREE.BoxGeometry(2.8, 0.26, 0.9)),
    podiumGraniteMaterial,
  )
  monumentBase.position.y = 0.13
  monumentGroup.add(monumentBase)
  const monumentPillar = new THREE.Mesh(
    track(new THREE.BoxGeometry(2.3, 1.85, 0.42)),
    vipNavyMaterial,
  )
  monumentPillar.position.y = 1.15
  monumentPillar.castShadow = true
  monumentGroup.add(monumentPillar)
  const monumentGlow = new THREE.Mesh(
    track(new THREE.BoxGeometry(1.75, 0.14, 0.46)),
    screenCyanMaterial,
  )
  monumentGlow.position.y = 1.65
  monumentGroup.add(monumentGlow)
  framingNode.add(monumentGroup)

  // 外围景观树与修剪绿篱（四角与前广场对称点缀）
  const hedgeMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#4d8755', roughness: 0.86, flatShading: true }),
  )
  const treeCrownMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#3f7a49', roughness: 0.84, flatShading: true }),
  )
  const hedgeGeo = track(new THREE.BoxGeometry(5.2, 0.55, 0.95))
  for (const sx of [-1, 1]) {
    const hedge = new THREE.Mesh(hedgeGeo, hedgeMaterial)
    hedge.position.set(centerX + sx * 10.6, -0.2, bldgMaxZ + 1.55)
    hedge.castShadow = true
    hedge.receiveShadow = true
    framingNode.add(hedge)
  }

  const treeTrunkGeo = track(new THREE.CylinderGeometry(0.18, 0.24, 1.3, 8))
  const treeCrownGeo = track(new THREE.DodecahedronGeometry(1.05, 1))
  const outdoorTreeSpots: Array<[number, number]> = [
    [bldgMinX - 2.6, bldgMaxZ + 1.2],
    [bldgMaxX + 2.6, bldgMaxZ + 1.2],
    [bldgMinX - 2.6, bldgMinZ + 2.2],
    [bldgMaxX + 2.6, bldgMinZ + 2.2],
  ]
  for (const [tx, tz] of outdoorTreeSpots) {
    const trunk = new THREE.Mesh(treeTrunkGeo, woodWalnutMaterial)
    trunk.position.set(tx, 0.15, tz)
    trunk.castShadow = true
    root.add(trunk)
    const crown = new THREE.Mesh(treeCrownGeo, treeCrownMaterial)
    crown.position.set(tx, 1.45, tz)
    crown.castShadow = true
    root.add(crown)
  }

  // =========================================================================
  // 2. 企业总部大楼剖面外立面（后幕墙 + 两侧石材立柱窗墙 + 前入口雨棚门厅）
  // =========================================================================
  const extWallH = 3.18
  // 后侧玻璃幕墙裙房与屋檐横梁
  const rearSkirt = new THREE.Mesh(
    track(new THREE.BoxGeometry(bldgWidth, 0.62, 0.34)),
    facadeStoneMaterial,
  )
  rearSkirt.position.set(centerX, 0.31, bldgMinZ + 0.17)
  rearSkirt.castShadow = true
  rearSkirt.receiveShadow = true
  framingNode.add(rearSkirt)

  const rearGlass = new THREE.Mesh(
    track(new THREE.BoxGeometry(bldgWidth - 0.6, extWallH - 0.82, 0.1)),
    glassMaterial,
  )
  rearGlass.position.set(centerX, 0.62 + (extWallH - 0.82) / 2, bldgMinZ + 0.17)
  framingNode.add(rearGlass)

  const rearBeam = new THREE.Mesh(
    track(new THREE.BoxGeometry(bldgWidth + 0.3, 0.24, 0.44)),
    roofBronzeMaterial,
  )
  rearBeam.position.set(centerX, extWallH - 0.08, bldgMinZ + 0.17)
  rearBeam.castShadow = true
  framingNode.add(rearBeam)

  // 后幕墙石材结构立柱
  const colGeo = track(new THREE.BoxGeometry(0.42, extWallH, 0.42))
  const colSteps = Math.max(4, Math.round(bldgWidth / 8))
  for (let i = 0; i <= colSteps; i += 1) {
    const cx = bldgMinX + (bldgWidth / colSteps) * i
    const col = new THREE.Mesh(colGeo, facadeStoneMaterial)
    col.position.set(cx, extWallH / 2, bldgMinZ + 0.18)
    col.castShadow = true
    framingNode.add(col)
  }

  // 左右两侧剖面山墙（后高前低阶梯剖面，既具大楼体量又不遮挡斜侧观察视野）
  const sideWallGeo = track(new THREE.BoxGeometry(0.34, 1.55, bldgDepth))
  const sideCapGeo = track(new THREE.BoxGeometry(0.42, 0.14, bldgDepth + 0.1))
  for (const sx of [bldgMinX + 0.17, bldgMaxX - 0.17]) {
    const sw = new THREE.Mesh(sideWallGeo, facadeStoneMaterial)
    sw.position.set(sx, 0.775, centerZ)
    sw.castShadow = true
    sw.receiveShadow = true
    framingNode.add(sw)
    const sc = new THREE.Mesh(sideCapGeo, roofBronzeMaterial)
    sc.position.set(sx, 1.58, centerZ)
    framingNode.add(sc)
  }

  // 前立面低矮通透玻璃栏板 + 中央企业大门悬挑雨棚
  const portalW = 8.4
  const frontWingW = Math.max(2, (bldgWidth - portalW) / 2)
  const frontCurbGeo = track(new THREE.BoxGeometry(frontWingW, 0.38, 0.3))
  const frontBalustradeGeo = track(new THREE.BoxGeometry(frontWingW, 0.72, 0.08))
  for (const dir of [-1, 1]) {
    const fx = centerX + dir * (portalW / 2 + frontWingW / 2)
    const curb = new THREE.Mesh(frontCurbGeo, facadeStoneMaterial)
    curb.position.set(fx, 0.19, bldgMaxZ - 0.15)
    curb.castShadow = true
    framingNode.add(curb)
    const bal = new THREE.Mesh(frontBalustradeGeo, glassMaterial)
    bal.position.set(fx, 0.74, bldgMaxZ - 0.15)
    framingNode.add(bal)
  }

  // 中央迎宾门廊立柱与雨棚
  const canopyPillarGeo = track(new THREE.BoxGeometry(0.42, 2.35, 0.42))
  for (const dir of [-1, 1]) {
    const p = new THREE.Mesh(canopyPillarGeo, roofBronzeMaterial)
    p.position.set(centerX + dir * (portalW / 2 - 0.2), 1.175, bldgMaxZ - 0.15)
    p.castShadow = true
    framingNode.add(p)
  }
  const canopyRoof = new THREE.Mesh(
    track(new THREE.BoxGeometry(portalW + 0.8, 0.2, 2.2)),
    roofBronzeMaterial,
  )
  canopyRoof.position.set(centerX, 2.4, bldgMaxZ + 0.45)
  canopyRoof.castShadow = true
  framingNode.add(canopyRoof)

  // =========================================================================
  // 3. 企业前厅大堂（接待总台 + 访客沙发岛 + 企业茶水吧与 KPI 数智屏）
  // =========================================================================
  const lobbyCenterZ = roomsMaxZ + (bldgMaxZ - roomsMaxZ) / 2
  // 东西向主走廊迎宾长毯 + 正门至总台中轴红毯
  const ewCorridorRug = new THREE.Mesh(
    track(new THREE.BoxGeometry(bldgWidth - 4.4, 0.025, 1.7)),
    corridorRugMaterial,
  )
  ewCorridorRug.position.set(centerX, 0.02, roomsMaxZ + 1.55)
  ewCorridorRug.receiveShadow = true
  framingNode.add(ewCorridorRug)

  const entryAxisRug = new THREE.Mesh(
    track(new THREE.BoxGeometry(3.8, 0.028, bldgMaxZ - roomsMaxZ - 2.4)),
    corridorRugMaterial,
  )
  entryAxisRug.position.set(centerX, 0.022, lobbyCenterZ + 0.6)
  entryAxisRug.receiveShadow = true
  framingNode.add(entryAxisRug)

  // 中央弧形企业接待总台（Reception Desk）
  const receptionGroup = new THREE.Group()
  receptionGroup.position.set(centerX, 0, lobbyCenterZ + 0.45)
  const recMain = new THREE.Mesh(
    track(new THREE.CylinderGeometry(2.3, 2.3, 0.92, 24, 1, false, -Math.PI * 0.38, Math.PI * 0.76)),
    woodWalnutMaterial,
  )
  recMain.position.set(0, 0.46, -0.8)
  recMain.castShadow = true
  receptionGroup.add(recMain)
  const recCounterTop = new THREE.Mesh(
    track(new THREE.BoxGeometry(3.8, 0.12, 0.95)),
    wallBodyMaterial,
  )
  recCounterTop.position.set(0, 0.94, 0.95)
  recCounterTop.castShadow = true
  receptionGroup.add(recCounterTop)
  const recFrontSign = new THREE.Mesh(
    track(new THREE.BoxGeometry(2.2, 0.22, 0.08)),
    screenCyanMaterial,
  )
  recFrontSign.position.set(0, 0.56, 1.44)
  receptionGroup.add(recFrontSign)
  // 前台值班专员迷你小人
  const recStaffBody = new THREE.Mesh(
    track(new THREE.CapsuleGeometry(0.22, 0.28, 4, 10)),
    vipNavyMaterial,
  )
  recStaffBody.position.set(0, 0.84, 0.25)
  receptionGroup.add(recStaffBody)
  const recStaffHead = new THREE.Mesh(
    track(new THREE.SphereGeometry(0.26, 12, 10)),
    track(new THREE.MeshStandardMaterial({ color: '#f3cfa4', roughness: 0.75 })),
  )
  recStaffHead.position.set(0, 1.32, 0.25)
  receptionGroup.add(recStaffHead)
  framingNode.add(receptionGroup)

  // 大堂西翼：高管与访客洽谈沙发区（仅当楼宽充足时铺开）
  if (bldgWidth >= 26) {
    const westX = centerX - Math.min(14.5, bldgWidth * 0.28)
    const loungeRug = new THREE.Mesh(
      track(new THREE.CylinderGeometry(2.6, 2.6, 0.022, 28)),
      track(new THREE.MeshStandardMaterial({ color: '#dfd3c0', roughness: 0.94 })),
    )
    loungeRug.position.set(westX, 0.018, lobbyCenterZ + 0.8)
    loungeRug.receiveShadow = true
    framingNode.add(loungeRug)

    const lSofaA = new THREE.Mesh(track(new THREE.BoxGeometry(2.8, 0.58, 0.92)), sofaSageMaterial)
    lSofaA.position.set(westX, 0.29, lobbyCenterZ + 2.05)
    lSofaA.castShadow = true
    framingNode.add(lSofaA)

    const lSofaB = new THREE.Mesh(track(new THREE.BoxGeometry(0.92, 0.58, 2.2)), sofaSageMaterial)
    lSofaB.position.set(westX - 1.45, 0.29, lobbyCenterZ + 0.85)
    lSofaB.castShadow = true
    framingNode.add(lSofaB)

    const lTable = new THREE.Mesh(
      track(new THREE.CylinderGeometry(0.85, 0.82, 0.42, 20)),
      woodOakMaterial,
    )
    lTable.position.set(westX + 0.2, 0.21, lobbyCenterZ + 0.75)
    lTable.castShadow = true
    framingNode.add(lTable)

    // 大堂东翼：企业咖啡水吧岛 + 数智运营立式大屏
    const eastX = centerX + Math.min(14.5, bldgWidth * 0.28)
    const cafeBar = new THREE.Mesh(
      track(new THREE.BoxGeometry(3.4, 0.92, 1.05)),
      woodOakMaterial,
    )
    cafeBar.position.set(eastX, 0.46, lobbyCenterZ + 1.45)
    cafeBar.castShadow = true
    framingNode.add(cafeBar)
    const cafeTop = new THREE.Mesh(
      track(new THREE.BoxGeometry(3.52, 0.08, 1.16)),
      wallBodyMaterial,
    )
    cafeTop.position.set(eastX, 0.94, lobbyCenterZ + 1.45)
    framingNode.add(cafeTop)
    const espressoMini = new THREE.Mesh(
      track(new THREE.BoxGeometry(0.55, 0.48, 0.44)),
      track(new THREE.MeshStandardMaterial({ color: '#c84b31', roughness: 0.45 })),
    )
    espressoMini.position.set(eastX - 0.9, 1.2, lobbyCenterZ + 1.45)
    framingNode.add(espressoMini)

    // 数智看板立柱
    const kpiStand = new THREE.Mesh(
      track(new THREE.BoxGeometry(2.1, 1.95, 0.22)),
      serverSlateMaterial,
    )
    kpiStand.position.set(eastX + 2.4, 0.98, lobbyCenterZ + 0.4)
    kpiStand.rotation.y = -0.35
    kpiStand.castShadow = true
    framingNode.add(kpiStand)
    const kpiScreen = new THREE.Mesh(
      track(new THREE.PlaneGeometry(1.82, 1.12)),
      screenEmeraldMaterial,
    )
    kpiScreen.position.set(eastX + 2.35, 1.25, lobbyCenterZ + 0.52)
    kpiScreen.rotation.y = -0.35
    framingNode.add(kpiScreen)
  }

  // 大堂盆栽阵列（异步升级为陶土 potted-plant.glb）
  const planterMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#f5efe6', roughness: 0.78 }),
  )
  const potGeometry = track(new THREE.CylinderGeometry(0.42, 0.34, 0.62, 14))
  const leafGeometry = track(new THREE.IcosahedronGeometry(0.62, 1))
  const planterCoords: Array<[number, number]> = [
    [centerX - portalW / 2 - 1.1, bldgMaxZ - 1.15],
    [centerX + portalW / 2 + 1.1, bldgMaxZ - 1.15],
    [bldgMinX + 1.45, roomsMaxZ + 1.6],
    [bldgMaxX - 1.45, roomsMaxZ + 1.6],
  ]
  const fallbackPlanters = new THREE.Group()
  for (const [px, pz] of planterCoords) {
    const pot = new THREE.Mesh(potGeometry, planterMaterial)
    pot.position.set(px, 0.31, pz)
    pot.castShadow = true
    fallbackPlanters.add(pot)
    const crown = new THREE.Mesh(leafGeometry, hedgeMaterial)
    crown.position.set(px, 1.12, pz)
    crown.castShadow = true
    fallbackPlanters.add(crown)
  }
  framingNode.add(fallbackPlanters)

  void loadClayModelAsset('potted-plant.glb').then((asset) => {
    if (!asset || disposed) return
    const mesh = new THREE.InstancedMesh(
      asset.geometry,
      getSharedClayMaterial(),
      planterCoords.length,
    )
    const dummy = new THREE.Object3D()
    const scale = 1.85 / Math.max(asset.size.height, 0.1)
    planterCoords.forEach(([px, pz], idx) => {
      dummy.position.set(px, 0.01, pz)
      dummy.rotation.set(0, idx * 0.9, 0)
      dummy.scale.setScalar(scale)
      dummy.updateMatrix()
      mesh.setMatrixAt(idx, dummy.matrix)
    })
    mesh.instanceMatrix.needsUpdate = true
    mesh.castShadow = true
    fallbackPlanters.visible = false
    framingNode.add(mesh)
  })

  // =========================================================================
  // 4. 各部门精装办公套间（工位集群 + 会议/机柜/创意专区 + 玻璃走廊隔断 + 门牌）
  // =========================================================================
  const deskGeometry = track(new THREE.BoxGeometry(1.62, 0.14, 0.88))
  const deskLegGeometry = track(new THREE.BoxGeometry(1.42, 0.56, 0.68))
  const miniMonitorGeo = track(new THREE.BoxGeometry(0.82, 0.44, 0.08))
  const miniScreenGeo = track(new THREE.PlaneGeometry(0.74, 0.36))
  const miniChairGeo = track(new THREE.CylinderGeometry(0.28, 0.25, 0.48, 12))
  const miniPawnBodyGeo = track(new THREE.CapsuleGeometry(0.22, 0.25, 4, 10))
  const miniPawnHeadGeo = track(new THREE.SphereGeometry(0.28, 12, 10))
  const pickGeometry = track(new THREE.PlaneGeometry(1, 1))

  const pawnBodyColors = ['#2563eb', '#0d9488', '#d97706', '#7c3aed', '#db2777', '#475569']
  const pawnHeadColors = ['#d97745', '#f3ece2', '#e5a952', '#c06c47', '#f5d0a9', '#8d5524']
  const chairColors = ['#7fa88e', '#8db3e2', '#e89f85', '#b8a2df', '#dfbe73', '#7ec0b6']

  const rooms: CampusRoomHandle[] = []
  const roomByTenant = new Map<number, CampusRoomHandle>()

  for (const room of options.rooms) {
    const group = new THREE.Group()
    group.name = `campus-room-${room.tenantId}`
    group.position.set(room.rect.x, 0, room.rect.z)

    const halfW = room.rect.width / 2
    const halfD = room.rect.depth / 2
    const wallHeight = 2.68
    const wallThick = 0.28

    // 房间主木纹底板（实心接地 y = 0.03）+ 工位区编织地毯
    const suiteFloorColor = new THREE.Color('#efe6d8')
    const suiteFloor = new THREE.Mesh(
      track(new THREE.BoxGeometry(room.rect.width - 0.32, 0.05, room.rect.depth - 0.32)),
      track(new THREE.MeshStandardMaterial({ color: suiteFloorColor, roughness: 0.88 })),
    )
    suiteFloor.position.y = 0.025
    suiteFloor.receiveShadow = true
    group.add(suiteFloor)

    const rugTint = new THREE.Color(room.isEmpty ? '#dce2e8' : room.zoneColor)
    rugTint.lerp(new THREE.Color('#f3ede2'), room.isEmpty ? 0.55 : 0.45)
    const zoneRug = new THREE.Mesh(
      track(new THREE.BoxGeometry(room.rect.width * 0.58, 0.025, room.rect.depth * 0.68)),
      track(new THREE.MeshStandardMaterial({ color: rugTint, roughness: 0.94 })),
    )
    zoneRug.position.set(-room.rect.width * 0.13, 0.055, 0.2)
    zoneRug.receiveShadow = true
    group.add(zoneRug)

    const capMaterial = track(
      new THREE.MeshStandardMaterial({
        color: room.isEmpty ? '#94a3b8' : room.zoneColor,
        roughness: 0.58,
      }),
    )

    // 后墙 + 左右剖面隔墙 + 部门主题色压顶线
    const backWall = new THREE.Mesh(
      track(new THREE.BoxGeometry(room.rect.width, wallHeight, wallThick)),
      wallBodyMaterial,
    )
    backWall.position.set(0, wallHeight / 2, -halfD)
    backWall.castShadow = true
    backWall.receiveShadow = true
    group.add(backWall)

    const backCap = new THREE.Mesh(
      track(new THREE.BoxGeometry(room.rect.width + 0.08, 0.11, wallThick + 0.08)),
      capMaterial,
    )
    backCap.position.set(0, wallHeight + 0.055, -halfD)
    group.add(backCap)

    // 后墙企业文化大屏 + 两侧文件书柜
    const wallBoard = new THREE.Mesh(
      track(new THREE.BoxGeometry(3.6, 1.15, 0.1)),
      serverSlateMaterial,
    )
    wallBoard.position.set(-1.6, 1.62, -halfD + 0.2)
    group.add(wallBoard)
    const wallBoardGlow = new THREE.Mesh(
      track(new THREE.PlaneGeometry(3.32, 0.92)),
      room.isHq ? screenAmberMaterial : screenCyanMaterial,
    )
    wallBoardGlow.position.set(-1.6, 1.62, -halfD + 0.26)
    group.add(wallBoardGlow)

    for (const cabX of [-halfW + 1.8, halfW - 1.8]) {
      const credenza = new THREE.Mesh(
        track(new THREE.BoxGeometry(2.2, 0.92, 0.62)),
        woodOakMaterial,
      )
      credenza.position.set(cabX, 0.46, -halfD + 0.48)
      credenza.castShadow = true
      group.add(credenza)
    }

    const sideGeo = track(new THREE.BoxGeometry(wallThick, wallHeight, room.rect.depth))
    const sideCapGeo = track(new THREE.BoxGeometry(wallThick + 0.08, 0.11, room.rect.depth + 0.08))
    for (const sx of [-1, 1]) {
      const sw = new THREE.Mesh(sideGeo, wallBodyMaterial)
      sw.position.set(sx * halfW, wallHeight / 2, 0)
      sw.castShadow = true
      sw.receiveShadow = true
      group.add(sw)

      const sc = new THREE.Mesh(sideCapGeo, capMaterial)
      sc.position.set(sx * halfW, wallHeight + 0.055, 0)
      group.add(sc)
    }

    // 前排企业级铝框玻璃隔断 + 磨砂腰线 + 双开门洞
    const doorWidth = 4.2
    const wingW = (room.rect.width - doorWidth) / 2
    const frontLowGeo = track(new THREE.BoxGeometry(wingW, 0.76, wallThick))
    const frontGlassGeo = track(new THREE.BoxGeometry(wingW, wallHeight - 0.76, 0.08))
    const frostGeo = track(new THREE.PlaneGeometry(wingW - 0.2, 0.36))
    const frontCapGeo = track(new THREE.BoxGeometry(wingW + 0.06, 0.11, wallThick + 0.06))
    for (const sx of [-1, 1]) {
      const wx = sx * (halfW - wingW / 2)
      const low = new THREE.Mesh(frontLowGeo, wallBodyMaterial)
      low.position.set(wx, 0.38, halfD)
      low.castShadow = true
      group.add(low)

      const gl = new THREE.Mesh(frontGlassGeo, glassMaterial)
      gl.position.set(wx, 0.76 + (wallHeight - 0.76) / 2, halfD)
      group.add(gl)

      const frost = new THREE.Mesh(frostGeo, frostedBandMaterial)
      frost.position.set(wx, 1.42, halfD + 0.05)
      group.add(frost)

      const fc = new THREE.Mesh(frontCapGeo, capMaterial)
      fc.position.set(wx, wallHeight + 0.055, halfD)
      group.add(fc)
    }

    // 门洞上方横梁 + 地面部门迎宾垫
    const lintel = new THREE.Mesh(
      track(new THREE.BoxGeometry(doorWidth + 0.2, 0.14, wallThick + 0.06)),
      capMaterial,
    )
    lintel.position.set(0, wallHeight + 0.04, halfD)
    group.add(lintel)

    const doormat = new THREE.Mesh(
      track(new THREE.BoxGeometry(3.2, 0.04, 1.15)),
      capMaterial,
    )
    doormat.position.set(0, 0.045, halfD + 0.18)
    group.add(doormat)

    // ---- 房间左侧/中部：核心工位矩阵 ----
    const workAreaRect = {
      x: -1.85,
      z: 0.15,
      width: room.rect.width * 0.66,
      depth: room.rect.depth * 0.78,
    }

    if (room.isEmpty) {
      const outlineGeo = track(new THREE.EdgesGeometry(new THREE.BoxGeometry(1.55, 0.12, 0.86)))
      const offsets = campusOverviewSlotOffsets(6, workAreaRect)
      for (const offset of offsets) {
        const ghost = new THREE.LineSegments(outlineGeo, emptyOutlineMaterial)
        ghost.position.set(offset.x, 0.68, offset.z)
        group.add(ghost)
      }
    } else {
      const deskSlots = Math.min(Math.max(room.totalMembers + 2, 6), 8)
      const offsets = campusOverviewSlotOffsets(deskSlots, workAreaRect)
      if (offsets.length) {
        const desks = new THREE.InstancedMesh(deskGeometry, deskMaterial, offsets.length)
        const bases = new THREE.InstancedMesh(deskLegGeometry, wallBodyMaterial, offsets.length)
        const monitors = new THREE.InstancedMesh(miniMonitorGeo, monitorBezelMaterial, offsets.length)
        const screens = new THREE.InstancedMesh(
          miniScreenGeo,
          room.workingMembers > 0 ? screenEmeraldMaterial : screenCyanMaterial,
          offsets.length,
        )
        const chairInstMat = track(
          new THREE.MeshStandardMaterial({ color: '#ffffff', roughness: 0.8 }),
        )
        const chairs = new THREE.InstancedMesh(miniChairGeo, chairInstMat, offsets.length)

        const dummy = new THREE.Object3D()
        const tmpColor = new THREE.Color()
        offsets.forEach((offset, index) => {
          dummy.position.set(offset.x, 0.68, offset.z)
          dummy.rotation.set(0, 0, 0)
          dummy.scale.setScalar(1)
          dummy.updateMatrix()
          desks.setMatrixAt(index, dummy.matrix)

          dummy.position.set(offset.x, 0.34, offset.z)
          dummy.updateMatrix()
          bases.setMatrixAt(index, dummy.matrix)

          dummy.position.set(offset.x, 1.0, offset.z - 0.18)
          dummy.updateMatrix()
          monitors.setMatrixAt(index, dummy.matrix)

          dummy.position.set(offset.x, 1.0, offset.z - 0.13)
          dummy.updateMatrix()
          screens.setMatrixAt(index, dummy.matrix)

          dummy.position.set(offset.x, 0.3, offset.z + 0.72)
          dummy.updateMatrix()
          chairs.setMatrixAt(index, dummy.matrix)
          chairs.setColorAt(
            index,
            tmpColor.set(chairColors[(index + room.slotIndex) % chairColors.length] as string),
          )
        })
        desks.instanceMatrix.needsUpdate = true
        bases.instanceMatrix.needsUpdate = true
        monitors.instanceMatrix.needsUpdate = true
        screens.instanceMatrix.needsUpdate = true
        chairs.instanceMatrix.needsUpdate = true
        if (chairs.instanceColor) chairs.instanceColor.needsUpdate = true
        desks.castShadow = true
        desks.receiveShadow = true
        group.add(bases, desks, monitors, screens, chairs)

        // 真实在册员工 + 部门代表坐姿小人（多色服装与萌宠头色）
        const occupied = Math.min(Math.max(room.totalMembers, 2), offsets.length)
        const bodyMat = track(new THREE.MeshStandardMaterial({ color: '#ffffff', roughness: 0.78 }))
        const headMat = track(new THREE.MeshStandardMaterial({ color: '#ffffff', roughness: 0.76 }))
        const bodies = new THREE.InstancedMesh(miniPawnBodyGeo, bodyMat, occupied)
        const heads = new THREE.InstancedMesh(miniPawnHeadGeo, headMat, occupied)
        for (let i = 0; i < occupied; i += 1) {
          const off = offsets[i]
          if (!off) continue
          dummy.position.set(off.x, 0.8, off.z + 0.7)
          dummy.rotation.set(0, 0, 0)
          dummy.updateMatrix()
          bodies.setMatrixAt(i, dummy.matrix)
          bodies.setColorAt(
            i,
            tmpColor.set(pawnBodyColors[(i + room.slotIndex * 2) % pawnBodyColors.length] as string),
          )

          dummy.position.set(off.x, 1.24, off.z + 0.7)
          dummy.updateMatrix()
          heads.setMatrixAt(i, dummy.matrix)
          heads.setColorAt(
            i,
            tmpColor.set(pawnHeadColors[(i + room.slotIndex) % pawnHeadColors.length] as string),
          )
        }
        bodies.instanceMatrix.needsUpdate = true
        heads.instanceMatrix.needsUpdate = true
        if (bodies.instanceColor) bodies.instanceColor.needsUpdate = true
        if (heads.instanceColor) heads.instanceColor.needsUpdate = true
        bodies.castShadow = true
        heads.castShadow = true
        group.add(bodies, heads)

        // 若该部门配有 AI 数字员工工位，在排尾工位叠加冰蓝全息光环！
        if (room.aiSeatCount > 0) {
          const aiSlot = offsets[Math.min(occupied, offsets.length - 1)]
          if (aiSlot) {
            const aiRing = new THREE.Mesh(
              track(new THREE.RingGeometry(0.45, 0.62, 24)),
              aiHaloMaterial,
            )
            aiRing.rotation.x = -Math.PI / 2
            aiRing.position.set(aiSlot.x, 0.08, aiSlot.z + 0.7)
            group.add(aiRing)
          }
        }
      }
    }

    // ---- 房间右侧专区：按部门职能定制企业设施（告别千篇一律空盒） ----
    const zoneX = halfW - 2.65
    if (room.isHq) {
      // 总部专区：胡桃木长条董事会议桌 + 6 把高管椅
      const boardTable = new THREE.Mesh(
        track(new THREE.BoxGeometry(2.1, 0.74, 4.8)),
        woodWalnutMaterial,
      )
      boardTable.position.set(zoneX, 0.37, 0.4)
      boardTable.castShadow = true
      group.add(boardTable)
      for (const dz of [-1.5, 0, 1.5]) {
        for (const dx of [-1.35, 1.35]) {
          const execChair = new THREE.Mesh(miniChairGeo, vipNavyMaterial)
          execChair.position.set(zoneX + dx, 0.28, 0.4 + dz)
          group.add(execChair)
        }
      }
    } else if (room.slotIndex % 2 === 1) {
      // 研发 / 技术套间：双联 AI 算力服务器机柜 + 敏捷冲刺白板
      for (const dz of [-1.6, -0.35]) {
        const rack = new THREE.Mesh(
          track(new THREE.BoxGeometry(1.15, 2.05, 0.95)),
          serverSlateMaterial,
        )
        rack.position.set(zoneX + 0.6, 1.025, dz)
        rack.castShadow = true
        group.add(rack)
        const led = new THREE.Mesh(
          track(new THREE.PlaneGeometry(0.14, 1.5)),
          screenEmeraldMaterial,
        )
        led.position.set(zoneX, 1.05, dz)
        led.rotation.y = -Math.PI / 2
        group.add(led)
      }
      const sprintBoard = new THREE.Mesh(
        track(new THREE.BoxGeometry(0.12, 1.35, 2.2)),
        wallBodyMaterial,
      )
      sprintBoard.position.set(zoneX + 1.0, 1.25, 2.1)
      group.add(sprintBoard)
    } else {
      // 市场 / 综合套间：圆桌头脑风暴区 + 休闲洽谈沙发
      const roundTable = new THREE.Mesh(
        track(new THREE.CylinderGeometry(1.22, 1.18, 0.72, 22)),
        woodOakMaterial,
      )
      roundTable.position.set(zoneX, 0.36, -0.4)
      roundTable.castShadow = true
      group.add(roundTable)
      for (const [cx, cz] of [
        [-1.45, -0.4],
        [1.45, -0.4],
        [0, -1.85],
        [0, 1.05],
      ] as Array<[number, number]>) {
        const c = new THREE.Mesh(miniChairGeo, sofaSageMaterial)
        c.position.set(zoneX + cx, 0.28, cz)
        group.add(c)
      }
      const miniSofa = new THREE.Mesh(
        track(new THREE.BoxGeometry(2.2, 0.56, 0.9)),
        sofaSageMaterial,
      )
      miniSofa.position.set(zoneX, 0.28, 3.1)
      miniSofa.castShadow = true
      group.add(miniSofa)
    }

    // 悬浮立体企业徽章门牌（宽幅不截断）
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
      }),
    )
    const sign = new THREE.Sprite(signMaterial)
    const signWidth = 10.6
    sign.scale.set(signWidth, signWidth / (SIGN_CANVAS_WIDTH / SIGN_CANVAS_HEIGHT), 1)
    sign.position.set(0, wallHeight + 1.28, halfD - 0.4)
    sign.renderOrder = 20
    group.add(sign)

    // 悬停金色高亮外框
    const outlineGeometry = track(
      new THREE.EdgesGeometry(
        new THREE.BoxGeometry(room.rect.width + 0.5, wallHeight + 0.36, room.rect.depth + 0.5),
      ),
    )
    const outline = new THREE.LineSegments(outlineGeometry, outlineMaterial)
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

  // ---- 5. 园区暖阳沙盘光影（覆盖完整建筑与前厅阴影包围盒） ----
  const hemisphere = new THREE.HemisphereLight('#f6f9ff', '#d6c1a6', 1.55)
  root.add(hemisphere)
  const dirLight = new THREE.DirectionalLight('#fff2da', 1.72)
  dirLight.position.set(centerX - 18, 38, centerZ + 22)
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
  dirLight.shadow.camera.far = 110
  dirLight.shadow.bias = -0.0012
  root.add(dirLight)
  root.add(dirLight.target)
  const ambient = new THREE.AmbientLight('#fffaf2', 0.46)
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
        handle.sign.position.y = 2.68 + (active ? 1.52 : 1.28)
      }
    },
    roomCenter(tenantId: number) {
      const handle = roomByTenant.get(tenantId)
      if (!handle) return null
      return new THREE.Vector3(handle.room.rect.x, 0, handle.room.rect.z)
    },
    dispose() {
      disposed = true
      for (const resource of disposables) resource.dispose()
    },
  }
}

export const CAMPUS_FLOOR_ROOM_LIMIT = CAMPUS_ROOMS_PER_FLOOR
