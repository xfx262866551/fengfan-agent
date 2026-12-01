/**
 * 任务186/A97（design D3 第 1 条）：L1 园区总览的场景构建。
 *
 * 每个部门是一个独立的玻璃隔断房间：磨砂玻璃隔断墙 + 铝合金立柱 + 门牌灯箱
 * + 部门色地毯 + 房间顶部的悬浮计数徽标。0 人空部门渲染成「整洁待入驻」的
 * 空玻璃房（有门牌、有等待轮廓），而不是干脆不出现——组织上它仍然存在。
 *
 * 全部几何程序化生成（零 .glb / 零外部贴图）。静态家具用 InstancedMesh 合批，
 * 每房间约 6 个 draw call，6 个房间仍在一屏可控范围内。
 *
 * 资源纪律：本文件创建的每个 geometry/material/texture 都进 `track()`，
 * `dispose()` 一次性释放；门牌 Sprite 的 CanvasTexture 也逐房间入账
 * （6d P1-3③ 的同类缺陷不能在园区层重犯）。
 */
import * as THREE from 'three'

import {
  CAMPUS_ROOMS_PER_FLOOR,
  campusOverviewSlotOffsets,
  type CampusRoom,
} from './officeCampusModel'

/** 门牌灯箱的计数徽标尺寸（像素）。 */
const SIGN_CANVAS_WIDTH = 512
const SIGN_CANVAS_HEIGHT = 192

/** 房间内可点击/可悬停的代理面（透明）。 */
export interface CampusRoomHandle {
  tenantId: number
  room: CampusRoom
  /** 房间根节点（整间房的玻璃、地毯、家具）。 */
  group: THREE.Group
  /** 悬停/选中高亮外框。 */
  outline: THREE.LineSegments
  /** 门牌 Sprite（悬在房间上空）。 */
  sign: THREE.Sprite
  /** 门牌画布与贴图（更新计数时重绘，不新建纹理）。 */
  signCanvas: HTMLCanvasElement
  signTexture: THREE.CanvasTexture
  /** 点击代理面（Raycaster 目标，userData.roomTenantId）。 */
  pickPlane: THREE.Mesh
}

export interface CampusBuildOptions {
  rooms: CampusRoom[]
  /** 徽标文案：由组件层注入 i18n 后的纯文本行。 */
  signLinesOf: (room: CampusRoom) => { title: string; subtitle: string; empty: string; overflow?: string }
}

export interface CampusBuildHandle {
  root: THREE.Group
  rooms: CampusRoomHandle[]
  /** 更新某个房间的人数徽标（SSE 变更后只重绘这一张门牌）。 */
  updateRoom: (room: CampusRoom) => void
  /** 设置选中/悬停房间（0 = 无）。 */
  setActiveRoom: (tenantId: number) => void
  /** 房间的世界坐标中心（相机飞入用）。 */
  roomCenter: (tenantId: number) => THREE.Vector3 | null
  dispose: () => void
}

/** 画门牌灯箱：部门名 + 人数/工作中/AI 计数 + 空部门提示。 */
function drawRoomSign(
  canvas: HTMLCanvasElement,
  room: CampusRoom,
  lines: { title: string; subtitle: string; empty: string; overflow?: string },
  accent: string,
): void {
  const width = canvas.width
  const height = canvas.height
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  ctx.clearRect(0, 0, width, height)

  // 白色圆角灯箱底 + 左缘部门色条
  ctx.fillStyle = 'rgba(255,255,255,0.97)'
  const r = 26
  ctx.beginPath()
  ctx.moveTo(r, 6)
  ctx.lineTo(width - r, 6)
  ctx.quadraticCurveTo(width - 6, 6, width - 6, r)
  ctx.lineTo(width - 6, height - r)
  ctx.quadraticCurveTo(width - 6, height - 6, width - r, height - 6)
  ctx.lineTo(r, height - 6)
  ctx.quadraticCurveTo(6, height - 6, 6, height - r)
  ctx.lineTo(6, r)
  ctx.quadraticCurveTo(6, 6, r, 6)
  ctx.closePath()
  ctx.fill()
  ctx.strokeStyle = 'rgba(0,0,0,0.08)'
  ctx.lineWidth = 2
  ctx.stroke()

  ctx.fillStyle = accent
  ctx.beginPath()
  ctx.moveTo(6, r)
  ctx.quadraticCurveTo(6, 6, r, 6)
  ctx.lineTo(r, height - 6)
  ctx.quadraticCurveTo(6, height - 6, 6, height - r)
  ctx.closePath()
  ctx.fill()

  // 总部专区：右上角加一枚小标签（用部门色底描边）
  if (room.isHq) {
    ctx.strokeStyle = accent
    ctx.lineWidth = 3
    ctx.beginPath()
    ctx.arc(width - 52, 52, 22, 0, Math.PI * 2)
    ctx.stroke()
  }

  ctx.textAlign = 'left'
  ctx.textBaseline = 'middle'
  ctx.fillStyle = '#1f2933'
  ctx.font = '700 54px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  const title = room.name || ''
  const maxTitleWidth = width - 120
  let shown = title
  if (ctx.measureText(shown).width > maxTitleWidth) {
    while (shown.length > 1 && ctx.measureText(`${shown}…`).width > maxTitleWidth) {
      shown = shown.slice(0, -1)
    }
    shown = `${shown}…`
  }
  ctx.fillText(shown, 34, height * 0.36)

  ctx.font = '500 32px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
  if (room.isEmpty) {
    ctx.fillStyle = '#6b7785'
    ctx.fillText(lines.empty, 34, height * 0.72)
  } else {
    ctx.fillStyle = '#3f4d5a'
    ctx.fillText(lines.subtitle, 34, height * 0.72)
    if (lines.overflow) {
      ctx.fillStyle = accent
      ctx.font = '700 30px "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
      ctx.textAlign = 'right'
      ctx.fillText(lines.overflow, width - 28, height * 0.72)
    }
  }
}

/** 创建一张门牌贴图。 */
function createSignTexture(canvas: HTMLCanvasElement): THREE.CanvasTexture {
  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  texture.minFilter = THREE.LinearFilter
  texture.generateMipmaps = false
  return texture
}

/**
 * 构建一整层园区。
 *
 * 地面、走廊、玻璃隔断、立柱、地毯、门牌、概览小工位全部在这里生成。
 * 房间数量上限由 `campusPlanForFloor` 保证（≤6）。
 */
export function buildCampus(options: CampusBuildOptions): CampusBuildHandle {
  const root = new THREE.Group()
  root.name = 'office-campus'

  const disposables: Array<{ dispose: () => void }> = []
  const track = <T extends { dispose: () => void }>(resource: T): T => {
    disposables.push(resource)
    return resource
  }

  // ---- 共享材质（全部房间复用，draw call 才压得住）----
  const slabMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#e9ecef', roughness: 0.92 }),
  )
  const corridorMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#d7dbe0', roughness: 0.88 }),
  )
  // 玻璃：总览是 40m 外的俯视，opacity 0.24 在远景几乎看不见。
  // 提到 0.34 并给一点环境反射感（metalness 0.1），隔断才"读得出来"。
  const glassMaterial = track(
    new THREE.MeshPhysicalMaterial({
      color: '#cfe4f2',
      transparent: true,
      opacity: 0.34,
      roughness: 0.05,
      metalness: 0.1,
      transmission: 0.4,
      thickness: 0.1,
      side: THREE.DoubleSide,
      depthWrite: false,
    }),
  )
  const frameMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#7f8892', roughness: 0.45, metalness: 0.5 }),
  )
  const deskMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#f2efe9', roughness: 0.62 }),
  )
  const emptyOutlineMaterial = track(
    new THREE.LineBasicMaterial({ color: '#b7c0c8', transparent: true, opacity: 0.75 }),
  )
  const outlineMaterial = track(
    new THREE.LineBasicMaterial({ color: '#2d8cf0', transparent: true, opacity: 0.95 }),
  )

  // ---- 共享几何 ----
  const deskGeometry = track(new THREE.BoxGeometry(0.9, 0.06, 0.62))
  const postGeometry = track(new THREE.BoxGeometry(0.09, 3.0, 0.09))
  const pickGeometry = track(new THREE.PlaneGeometry(1, 1))

  // 楼层底板：尺寸由房间排布推导（3 列 × 2 行）。
  // 底板只比房间阵列大一点（走廊 + 0.4m 压边），避免俯视时房间浮在一大片灰地上。
  const maxCols = Math.min(options.rooms.length, 3) || 1
  const rows = Math.max(1, Math.ceil(options.rooms.length / 3))
  const roomW = options.rooms[0]?.rect.width ?? 16
  const roomD = options.rooms[0]?.rect.depth ?? 14
  const slabWidth = maxCols * roomW + (maxCols - 1) * 2.6 + 2.4
  const slabDepth = rows * roomD + (rows - 1) * 3.2 + 2.4
  const slab = new THREE.Mesh(track(new THREE.BoxGeometry(slabWidth, 0.24, slabDepth)), slabMaterial)
  slab.position.y = -0.12
  slab.receiveShadow = true
  root.add(slab)

  // 走廊色带：只在多行时出现（单行时阵列之间没有走廊）。
  if (rows > 1) {
    const corridor = new THREE.Mesh(
      track(new THREE.BoxGeometry(slabWidth - 1.2, 0.02, 1.8)),
      corridorMaterial,
    )
    corridor.position.set(0, 0.005, 0)
    corridor.receiveShadow = true
    root.add(corridor)
  }

  // 前区走廊装饰：总览画面下半部原本是一大片空底板，
  // 加一排绿植盆栽 + 一条导向线，把「园区公共区域」讲清楚。
  const planterMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#f0ece6', roughness: 0.8 }),
  )
  const leafMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#4f8f58', roughness: 0.85, flatShading: true }),
  )
  const potGeometry = track(new THREE.CylinderGeometry(0.34, 0.26, 0.56, 12))
  const leafGeometry = track(new THREE.IcosahedronGeometry(0.52, 1))
  const frontZ = slabDepth / 2 - 1.5
  const planterCount = Math.max(2, maxCols + 1)
  for (let i = 0; i < planterCount; i += 1) {
    const x = -slabWidth / 2 + (slabWidth / (planterCount + 1)) * (i + 1)
    const pot = new THREE.Mesh(potGeometry, planterMaterial)
    pot.position.set(x, 0.28, frontZ)
    pot.castShadow = true
    root.add(pot)
    const crown = new THREE.Mesh(leafGeometry, leafMaterial)
    crown.position.set(x, 1.05, frontZ)
    crown.castShadow = true
    root.add(crown)
  }

  // 导向地线：一条浅色细带，从走廊指向房间排，弱化空底板的"毛坯感"。
  const guideMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#f4f6f8', roughness: 0.9 }),
  )
  const guide = new THREE.Mesh(
    track(new THREE.BoxGeometry(slabWidth - 1.6, 0.012, 0.34)),
    guideMaterial,
  )
  guide.position.set(0, 0.015, frontZ + 1.6)
  root.add(guide)

  const rooms: CampusRoomHandle[] = []
  const roomByTenant = new Map<number, CampusRoomHandle>()

  for (const room of options.rooms) {
    const group = new THREE.Group()
    group.name = `campus-room-${room.tenantId}`
    group.position.set(room.rect.x, 0, room.rect.z)

    const halfW = room.rect.width / 2
    const halfD = room.rect.depth / 2
    const wallHeight = 3.0

    // 地毯：部门色低饱和薄片（空部门用更浅的灰，强化「待入驻」）。
    const carpetColor = room.isEmpty ? '#e8ebee' : room.zoneColor
    const carpetMaterial = track(
      new THREE.MeshStandardMaterial({ color: carpetColor, roughness: 0.95 }),
    )
    const carpet = new THREE.Mesh(
      track(new THREE.BoxGeometry(room.rect.width - 0.6, 0.04, room.rect.depth - 0.6)),
      carpetMaterial,
    )
    carpet.position.y = 0.02
    carpet.receiveShadow = true
    group.add(carpet)

    // 玻璃隔断：前后左右四片。前片（+Z，靠相机）留一个门洞宽度，
    // 俯视时能看出"这是可以从走廊走进去的房间"，而不是密闭盒子。
    const frontGlassWidth = room.rect.width - 4.2
    const glassGeometries = [
      track(new THREE.BoxGeometry(room.rect.width, wallHeight, 0.06)), // 后片
      track(new THREE.BoxGeometry(frontGlassWidth, wallHeight, 0.06)), // 前片（带门洞）
      track(new THREE.BoxGeometry(0.06, wallHeight, room.rect.depth)), // 左右
    ]
    const walls: Array<[THREE.BufferGeometry, number, number, number]> = [
      [glassGeometries[0] as THREE.BufferGeometry, 0, wallHeight / 2, -halfD],
      [glassGeometries[1] as THREE.BufferGeometry, 0, wallHeight / 2, halfD],
      [glassGeometries[2] as THREE.BufferGeometry, -halfW, wallHeight / 2, 0],
      [glassGeometries[2] as THREE.BufferGeometry, halfW, wallHeight / 2, 0],
    ]
    for (const [geometry, x, y, z] of walls) {
      const wall = new THREE.Mesh(geometry, glassMaterial)
      wall.position.set(x, y, z)
      group.add(wall)
    }

    // 顶部横梁：玻璃房"有天花板框架"的关键视觉线索（俯视时很吃重）。
    const beamMaterial = frameMaterial
    const beamGeometry = track(new THREE.BoxGeometry(room.rect.width, 0.1, 0.1))
    const crossBeamGeometry = track(new THREE.BoxGeometry(0.1, 0.1, room.rect.depth))
    for (const z of [-halfD, halfD]) {
      const beam = new THREE.Mesh(beamGeometry, beamMaterial)
      beam.position.set(0, wallHeight, z)
      beam.castShadow = true
      group.add(beam)
    }
    for (const x of [-halfW, 0, halfW]) {
      const beam = new THREE.Mesh(crossBeamGeometry, beamMaterial)
      beam.position.set(x, wallHeight, 0)
      beam.castShadow = true
      group.add(beam)
    }

    // 铝合金立柱：四角 + 前片门洞两侧（门框），强调入口位置。
    const doorHalf = frontGlassWidth / 2
    const postPositions: Array<[number, number]> = [
      [-halfW, -halfD],
      [halfW, -halfD],
      [-halfW, halfD],
      [halfW, halfD],
      [0, -halfD],
      [-doorHalf, halfD],
      [doorHalf, halfD],
    ]
    for (const [px, pz] of postPositions) {
      const post = new THREE.Mesh(postGeometry, frameMaterial)
      post.position.set(px, wallHeight / 2, pz)
      post.castShadow = true
      group.add(post)
    }

    // 概览小工位：空部门不摆桌，改摆「待位轮廓」。
    if (room.isEmpty) {
      const outlineGeometry = track(
        new THREE.EdgesGeometry(new THREE.BoxGeometry(0.9, 0.06, 0.62)),
      )
      const offsets = campusOverviewSlotOffsets(6, {
        x: 0,
        z: 0,
        width: room.rect.width,
        depth: room.rect.depth,
      })
      for (const offset of offsets) {
        const ghost = new THREE.LineSegments(outlineGeometry, emptyOutlineMaterial)
        ghost.position.set(offset.x, 0.74, offset.z)
        group.add(ghost)
      }
    } else {
      const shown = Math.min(room.totalMembers, 12)
      const offsets = campusOverviewSlotOffsets(shown, {
        x: 0,
        z: 0,
        width: room.rect.width,
        depth: room.rect.depth,
      })
      if (offsets.length) {
        const desks = new THREE.InstancedMesh(deskGeometry, deskMaterial, offsets.length)
        const dummy = new THREE.Object3D()
        offsets.forEach((offset, index) => {
          dummy.position.set(offset.x, 0.74, offset.z)
          dummy.rotation.set(0, 0, 0)
          dummy.updateMatrix()
          desks.setMatrixAt(index, dummy.matrix)
        })
        desks.instanceMatrix.needsUpdate = true
        desks.castShadow = true
        desks.receiveShadow = true
        group.add(desks)
      }
    }

    // 门牌：悬在房间上空，始终朝相机。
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
      }),
    )
    // 门牌挂在房间正前方上空边缘（z = +halfD），从俯视相机看是"房间的前沿招牌"，
    // 不会被房间自身墙体或后排房间遮挡；也不会飘到画面顶外被裁掉。
    const sign = new THREE.Sprite(signMaterial)
    const signWidth = 8.6
    sign.scale.set(signWidth, signWidth / (SIGN_CANVAS_WIDTH / SIGN_CANVAS_HEIGHT), 1)
    sign.position.set(0, wallHeight + 0.9, halfD - 0.6)
    sign.renderOrder = 20
    group.add(sign)

    // 高亮外框（悬停/选中时点亮）
    const outlineGeometry = track(
      new THREE.EdgesGeometry(
        new THREE.BoxGeometry(room.rect.width + 0.4, wallHeight + 0.3, room.rect.depth + 0.4),
      ),
    )
    const outline = new THREE.LineSegments(outlineGeometry, outlineMaterial)
    outline.position.set(0, wallHeight / 2, 0)
    outline.visible = false
    outline.renderOrder = 6
    group.add(outline)

    // 点击代理面：整间房的地面都可点（俯视时最自然）。
    const pickPlane = new THREE.Mesh(
      pickGeometry,
      track(new THREE.MeshBasicMaterial({ transparent: true, opacity: 0, depthWrite: false })),
    )
    pickPlane.scale.set(room.rect.width, room.rect.depth, 1)
    pickPlane.rotation.x = -Math.PI / 2
    pickPlane.position.y = 0.06
    pickPlane.userData.roomTenantId = room.tenantId
    pickPlane.name = `campus-pick-${room.tenantId}`
    group.add(pickPlane)

    root.add(group)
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

  // ---- 光照：园区用「均匀天光」，总览俯视时不要硬阴影免得地砖花 ----
  const hemisphere = new THREE.HemisphereLight('#f2f7fb', '#cfd6dc', 1.75)
  root.add(hemisphere)
  const ambient = new THREE.AmbientLight('#ffffff', 0.5)
  root.add(ambient)

  return {
    root,
    rooms,
    updateRoom(room: CampusRoom) {
      const handle = roomByTenant.get(room.tenantId)
      if (!handle) return
      handle.room = room
      drawRoomSign(handle.signCanvas, room, options.signLinesOf(room), room.zoneColor)
      handle.signTexture.needsUpdate = true
    },
    setActiveRoom(tenantId: number) {
      for (const handle of rooms) handle.outline.visible = handle.tenantId === tenantId
    },
    roomCenter(tenantId: number) {
      const handle = roomByTenant.get(tenantId)
      if (!handle) return null
      return new THREE.Vector3(handle.room.rect.x, 0, handle.room.rect.z)
    },
    dispose() {
      for (const resource of disposables) resource.dispose()
    },
  }
}

/** 每层房间上限（供 UI 楼层切换器判断是否需要多楼层）。 */
export const CAMPUS_FLOOR_ROOM_LIMIT = CAMPUS_ROOMS_PER_FLOOR
