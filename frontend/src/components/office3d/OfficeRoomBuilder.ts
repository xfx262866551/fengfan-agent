/**
 * 模拟经营游戏风（动森 / 双点校园微缩沙盘）：L2 单部门室内场景构建。
 *
 * 视觉构成：
 *   1. 双层厚重微缩模型底座（胡桃木底托 + 暖橡木包边 + 柔和外围草坪广场底盘，消除浮空毛坯感）；
 *   2. 剖面厚墙体（带橡木压顶收口条与室内踢脚线）+ 后墙通透落地窗与树冠外景 + 左侧金属框推拉玻璃门；
 *   3. 靠窗双段原木矮柜（多彩活页夹 + 金色风帆奖杯）；
 *   4. 右侧「茶水能量吧」（意式咖啡机 + 马克杯托盘 + 桶装饮水机）；
 *   5. 左前「灵感讨论角」（双色编织圆地毯 + 鼠尾草绿双人圆润沙发 + 抱枕 + 原木小圆桌 + 暖光钓鱼落地灯）；
 *   6. 右前「项目冲刺白板」（实木画架白板 + 多彩便利贴）；
 *   7. 斜向暖阳地面光带 + 缓慢漂浮的金色阳光微尘粒子。
 */
import * as THREE from 'three'

import {
  getSharedClayMaterial,
  loadClayModelAsset,
  loadClayModelClone,
  loadOfficeTexture,
} from './OfficeAssetLoader'
import type { AtmosphereLightPalette } from './officeAtmosphere'
import type { CampusZoneStyle } from './officeCampusModel'

const ROOM_WIDTH = 13.0
const ROOM_DEPTH = 10.6
const ROOM_HEIGHT = 4.1
const WALL_THICK = 0.28

const CARPET_COLOR = '#d8cec1'
const WOOD_COLOR = '#cfa472'
const WOOD_DARK = '#8b623f'
const WALL_COLOR = '#f6f0e6'
const TRIM_COLOR = '#c29564'

function createSeededRandom(seed: number): () => number {
  let state = seed >>> 0
  return () => {
    state = (Math.imul(state, 1664525) + 1013904223) >>> 0
    return state / 0x100000000
  }
}

function createCarpetTexture(): THREE.CanvasTexture {
  const size = 256
  const random = createSeededRandom(0x9e3779b9)
  const canvas = document.createElement('canvas')
  canvas.width = size
  canvas.height = size
  const ctx = canvas.getContext('2d')
  if (ctx) {
    ctx.fillStyle = CARPET_COLOR
    ctx.fillRect(0, 0, size, size)
    for (let i = 0; i < 5200; i += 1) {
      const x = random() * size
      const y = random() * size
      const shade = random() > 0.5 ? 255 : 40
      ctx.fillStyle = `rgba(${shade},${shade - 10},${shade - 20},0.05)`
      ctx.fillRect(x, y, 1.5, 1.5)
    }
    ctx.strokeStyle = 'rgba(116,98,78,0.06)'
    ctx.lineWidth = 1
    for (let i = 0; i < size; i += 16) {
      ctx.beginPath()
      ctx.moveTo(i, 0)
      ctx.lineTo(i, size)
      ctx.stroke()
      ctx.beginPath()
      ctx.moveTo(0, i)
      ctx.lineTo(size, i)
      ctx.stroke()
    }
  }
  const texture = new THREE.CanvasTexture(canvas)
  texture.wrapS = THREE.RepeatWrapping
  texture.wrapT = THREE.RepeatWrapping
  texture.repeat.set(5, 4)
  texture.colorSpace = THREE.SRGBColorSpace
  return texture
}

function createWoodTexture(base: string): THREE.CanvasTexture {
  const w = 256
  const h = 64
  const random = createSeededRandom(0x85ebca6b)
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  if (ctx) {
    ctx.fillStyle = base
    ctx.fillRect(0, 0, w, h)
    for (let i = 0; i < 28; i += 1) {
      const y = random() * h
      ctx.strokeStyle = `rgba(88,60,34,${0.06 + random() * 0.08})`
      ctx.lineWidth = 0.8 + random() * 1.6
      ctx.beginPath()
      ctx.moveTo(0, y)
      ctx.bezierCurveTo(w * 0.3, y + 2, w * 0.6, y - 2, w, y + 1)
      ctx.stroke()
    }
  }
  const texture = new THREE.CanvasTexture(canvas)
  texture.wrapS = THREE.RepeatWrapping
  texture.wrapT = THREE.RepeatWrapping
  texture.colorSpace = THREE.SRGBColorSpace
  return texture
}

/** 外围柔和阳光庭院底盘贴图，使沙盘置于温暖世界而非单调纯色虚空。 */
function createBackdropGroundTexture(): THREE.CanvasTexture {
  const size = 256
  const canvas = document.createElement('canvas')
  canvas.width = size
  canvas.height = size
  const ctx = canvas.getContext('2d')
  if (ctx) {
    const grad = ctx.createRadialGradient(size / 2, size / 2, 16, size / 2, size / 2, size / 2)
    grad.addColorStop(0, '#dfd4c3')
    grad.addColorStop(0.55, '#e8dfd1')
    grad.addColorStop(1, '#efe8dc')
    ctx.fillStyle = grad
    ctx.fillRect(0, 0, size, size)
  }
  const tex = new THREE.CanvasTexture(canvas)
  tex.colorSpace = THREE.SRGBColorSpace
  return tex
}

export interface OfficeRoomHandles {
  root: THREE.Group
  floor: THREE.Mesh
  size: { width: number; depth: number; height: number }
  applyAtmosphere: (palette: AtmosphereLightPalette) => void
  setDepartmentTheme: (zoneColor: string, zoneStyle: CampusZoneStyle) => void
  dispose: () => void
}

export function buildOfficeRoom(): OfficeRoomHandles {
  const root = new THREE.Group()
  root.name = 'office-room'

  const disposables: Array<{ dispose: () => void }> = []
  let disposed = false
  const track = <T extends { dispose: () => void }>(resource: T): T => {
    disposables.push(resource)
    return resource
  }

  // ---- 0. 微缩沙盘底座（双层木石台座 + 庭院背景盘） ----
  const worldGround = new THREE.Mesh(
    track(new THREE.CircleGeometry(34, 48)),
    track(
      new THREE.MeshBasicMaterial({
        map: track(createBackdropGroundTexture()),
        depthWrite: false,
      }),
    ),
  )
  worldGround.rotation.x = -Math.PI / 2
  worldGround.position.y = -0.38
  root.add(worldGround)

  const plinthUpperMat = track(
    new THREE.MeshStandardMaterial({ color: '#c8a278', roughness: 0.78, metalness: 0.02 }),
  )
  const plinthLowerMat = track(
    new THREE.MeshStandardMaterial({ color: '#6b4f38', roughness: 0.85, metalness: 0.02 }),
  )
  const plinthUpper = new THREE.Mesh(
    track(new THREE.BoxGeometry(ROOM_WIDTH + 0.56, 0.16, ROOM_DEPTH + 0.56)),
    plinthUpperMat,
  )
  plinthUpper.position.y = -0.085
  plinthUpper.receiveShadow = true
  plinthUpper.castShadow = true
  root.add(plinthUpper)

  const plinthLower = new THREE.Mesh(
    track(new THREE.BoxGeometry(ROOM_WIDTH + 0.84, 0.22, ROOM_DEPTH + 0.84)),
    plinthLowerMat,
  )
  plinthLower.position.y = -0.27
  plinthLower.receiveShadow = true
  root.add(plinthLower)

  // ---- 1. 室内地毯地面 ----
  const carpetTexture = track(createCarpetTexture())
  const floorMaterial = track(
    new THREE.MeshStandardMaterial({
      map: carpetTexture,
      roughness: 0.9,
      metalness: 0,
    }),
  )
  void loadOfficeTexture('carpet-texture.png', { repeat: [3, 3] }).then((tex) => {
    if (!tex || disposed) return
    floorMaterial.map = tex
    floorMaterial.needsUpdate = true
  })

  const floorGeometry = track(new THREE.PlaneGeometry(ROOM_WIDTH, ROOM_DEPTH))
  const floor = new THREE.Mesh(floorGeometry, floorMaterial)
  floor.rotation.x = -Math.PI / 2
  floor.receiveShadow = true
  floor.name = 'office-floor'
  root.add(floor)

  // ---- 2. 剖面厚墙体、落地窗与木质压顶收口条 ----
  const wallMaterial = track(
    new THREE.MeshStandardMaterial({ color: WALL_COLOR, roughness: 0.86 }),
  )
  const trimMaterial = track(
    new THREE.MeshStandardMaterial({ color: TRIM_COLOR, roughness: 0.72 }),
  )
  const frameMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#7b848e', roughness: 0.52, metalness: 0.25 }),
  )
  const glassMaterial = track(
    new THREE.MeshPhysicalMaterial({
      color: '#d4ebf7',
      transparent: true,
      opacity: 0.2,
      roughness: 0.08,
      metalness: 0,
      transmission: 0.55,
      thickness: 0.1,
    }),
  )

  const upperWallHeight = ROOM_HEIGHT - 3.15
  const upperWall = new THREE.Mesh(
    track(new THREE.BoxGeometry(ROOM_WIDTH + WALL_THICK * 2, upperWallHeight, WALL_THICK)),
    wallMaterial,
  )
  upperWall.position.set(0, ROOM_HEIGHT - upperWallHeight / 2, -ROOM_DEPTH / 2)
  upperWall.receiveShadow = true
  upperWall.castShadow = true
  root.add(upperWall)

  // 后墙顶部橡木剖面收口盖板（模拟经营游戏经典剖面墙特征）
  const backCap = new THREE.Mesh(
    track(new THREE.BoxGeometry(ROOM_WIDTH + WALL_THICK * 2 + 0.06, 0.07, WALL_THICK + 0.06)),
    trimMaterial,
  )
  backCap.position.set(0, ROOM_HEIGHT + 0.035, -ROOM_DEPTH / 2)
  root.add(backCap)

  // 后墙窗台低墙 + 原木窗台板
  const sillWall = new THREE.Mesh(
    track(new THREE.BoxGeometry(ROOM_WIDTH + WALL_THICK * 2, 0.34, WALL_THICK)),
    wallMaterial,
  )
  sillWall.position.set(0, 0.17, -ROOM_DEPTH / 2)
  root.add(sillWall)

  const sillLedge = new THREE.Mesh(
    track(new THREE.BoxGeometry(ROOM_WIDTH, 0.05, 0.36)),
    trimMaterial,
  )
  sillLedge.position.set(0, 0.35, -ROOM_DEPTH / 2 + 0.04)
  root.add(sillLedge)

  // 后墙左右转角立柱（增加建筑厚重感）
  const pillarGeo = track(new THREE.BoxGeometry(0.42, ROOM_HEIGHT, 0.42))
  for (const sx of [-1, 1]) {
    const pillar = new THREE.Mesh(pillarGeo, wallMaterial)
    pillar.position.set(sx * (ROOM_WIDTH / 2 - 0.05), ROOM_HEIGHT / 2, -ROOM_DEPTH / 2 + 0.05)
    pillar.castShadow = true
    pillar.receiveShadow = true
    root.add(pillar)
  }

  // 落地玻璃与窗棂
  const windowH = 2.82
  const windowCenterY = 0.35 + windowH / 2
  const glass = new THREE.Mesh(
    track(new THREE.PlaneGeometry(ROOM_WIDTH - 0.6, windowH)),
    glassMaterial,
  )
  glass.position.set(0, windowCenterY, -ROOM_DEPTH / 2 + 0.02)
  root.add(glass)

  const mullionCount = 6
  const mullionGeo = track(new THREE.BoxGeometry(0.065, windowH, 0.12))
  for (let i = 1; i < mullionCount; i += 1) {
    const mullion = new THREE.Mesh(mullionGeo, frameMaterial)
    mullion.position.set(
      -ROOM_WIDTH / 2 + (ROOM_WIDTH / mullionCount) * i,
      windowCenterY,
      -ROOM_DEPTH / 2 + 0.04,
    )
    root.add(mullion)
  }

  // 窗外翠绿树冠背景板（严格收口在房间宽内）
  const outsideCanvas = document.createElement('canvas')
  outsideCanvas.width = 16
  outsideCanvas.height = 128
  const outsideCtx = outsideCanvas.getContext('2d')
  if (outsideCtx) {
    const gradient = outsideCtx.createLinearGradient(0, 0, 0, 128)
    gradient.addColorStop(0, '#d6eefb')
    gradient.addColorStop(0.35, '#b8dfb9')
    gradient.addColorStop(0.7, '#7fb485')
    gradient.addColorStop(1, '#add09d')
    outsideCtx.fillStyle = gradient
    outsideCtx.fillRect(0, 0, 16, 128)
  }
  const outsideTexture = track(new THREE.CanvasTexture(outsideCanvas))
  outsideTexture.colorSpace = THREE.SRGBColorSpace
  const outsideMaterial = track(new THREE.MeshBasicMaterial({ map: outsideTexture }))
  const outsidePlane = new THREE.Mesh(
    track(new THREE.PlaneGeometry(ROOM_WIDTH - 0.2, 3.25)),
    outsideMaterial,
  )
  outsidePlane.position.set(0, 1.78, -ROOM_DEPTH / 2 - 0.15)
  root.add(outsidePlane)

  void loadOfficeTexture('outdoor-greenery.png').then((tex) => {
    if (!tex || disposed) return
    outsideMaterial.map = tex
    outsideMaterial.needsUpdate = true
  })

  // 左右剖面矮墙裙（带橡木扶手压条 + 室内木踢脚线）
  const sideWallH = 1.18
  for (const sx of [-1, 1]) {
    const sw = new THREE.Mesh(
      track(new THREE.BoxGeometry(WALL_THICK, sideWallH, ROOM_DEPTH + WALL_THICK)),
      wallMaterial,
    )
    sw.position.set(sx * (ROOM_WIDTH / 2 + WALL_THICK / 2 - 0.04), sideWallH / 2, 0)
    sw.receiveShadow = true
    sw.castShadow = true
    root.add(sw)

    const cap = new THREE.Mesh(
      track(new THREE.BoxGeometry(WALL_THICK + 0.06, 0.06, ROOM_DEPTH + WALL_THICK + 0.04)),
      trimMaterial,
    )
    cap.position.set(sx * (ROOM_WIDTH / 2 + WALL_THICK / 2 - 0.04), sideWallH + 0.03, 0)
    root.add(cap)

    const skirt = new THREE.Mesh(
      track(new THREE.BoxGeometry(0.05, 0.1, ROOM_DEPTH - 0.2)),
      trimMaterial,
    )
    skirt.position.set(sx * (ROOM_WIDTH / 2 - 0.08), 0.05, 0)
    root.add(skirt)
  }

  // ---- 3. 左侧金属边框推拉磨砂玻璃门（对标参考图左侧细节） ----
  const frostedMaterial = track(
    new THREE.MeshPhysicalMaterial({
      color: '#f4f7f9',
      transparent: true,
      opacity: 0.48,
      roughness: 0.72,
      metalness: 0,
      transmission: 0.16,
    }),
  )
  const doorGroup = new THREE.Group()
  doorGroup.name = 'frosted-door'
  const doorX = -ROOM_WIDTH / 2 + 0.22
  const doorZ = -1.25
  const doorPanel = new THREE.Mesh(track(new THREE.PlaneGeometry(2.5, 3.1)), frostedMaterial)
  doorPanel.rotation.y = Math.PI / 2
  doorPanel.position.set(doorX, 1.55, doorZ)
  doorGroup.add(doorPanel)

  // 门框铝合金立柱 + 竖向拉手
  const doorPostGeo = track(new THREE.BoxGeometry(0.07, 3.15, 0.08))
  for (const dz of [-1.25, 1.25]) {
    const post = new THREE.Mesh(doorPostGeo, frameMaterial)
    post.position.set(doorX, 1.57, doorZ + dz)
    doorGroup.add(post)
  }
  const doorTopBar = new THREE.Mesh(track(new THREE.BoxGeometry(0.08, 0.08, 2.58)), frameMaterial)
  doorTopBar.position.set(doorX, 3.14, doorZ)
  doorGroup.add(doorTopBar)

  const handleBar = new THREE.Mesh(
    track(new THREE.CylinderGeometry(0.018, 0.018, 0.52, 10)),
    frameMaterial,
  )
  handleBar.position.set(doorX + 0.06, 1.42, doorZ + 0.88)
  doorGroup.add(handleBar)
  root.add(doorGroup)

  // ---- 4. 靠窗原木矮柜 + 多彩活页档案夹 + 金色风帆奖杯 ----
  const woodTexture = track(createWoodTexture(WOOD_COLOR))
  const woodMaterial = track(
    new THREE.MeshStandardMaterial({ map: woodTexture, roughness: 0.68, metalness: 0.02 }),
  )
  const woodDarkMaterial = track(
    new THREE.MeshStandardMaterial({ color: WOOD_DARK, roughness: 0.74 }),
  )
  const cabinetGroup = new THREE.Group()
  cabinetGroup.name = 'window-cabinet'

  const cabinetSpecs: Array<{ x: number; width: number }> = [
    { x: -4.45, width: 2.4 },
    { x: 4.45, width: 2.4 },
  ]
  const binderPalette = ['#2c333d', '#2c333d', '#d96b43', '#3d7ea6', '#4f8f66']
  const spineTagMat = track(new THREE.MeshBasicMaterial({ color: '#f6f3ec' }))
  const binderGeo = track(new THREE.BoxGeometry(0.11, 0.34, 0.32))
  const spineTagGeo = track(new THREE.BoxGeometry(0.07, 0.14, 0.01))

  cabinetSpecs.forEach((spec, cabIdx) => {
    const body = new THREE.Mesh(
      track(new THREE.BoxGeometry(spec.width, 0.82, 0.58)),
      woodMaterial,
    )
    body.position.set(spec.x, 0.44, -ROOM_DEPTH / 2 + 0.62)
    body.castShadow = true
    body.receiveShadow = true
    cabinetGroup.add(body)

    const topPlate = new THREE.Mesh(
      track(new THREE.BoxGeometry(spec.width + 0.06, 0.045, 0.62)),
      trimMaterial,
    )
    topPlate.position.set(spec.x, 0.86, -ROOM_DEPTH / 2 + 0.62)
    cabinetGroup.add(topPlate)

    for (let i = 1; i < 3; i += 1) {
      const seam = new THREE.Mesh(
        track(new THREE.BoxGeometry(0.014, 0.72, 0.02)),
        woodDarkMaterial,
      )
      seam.position.set(
        spec.x - spec.width / 2 + (spec.width / 3) * i,
        0.44,
        -ROOM_DEPTH / 2 + 0.62 + 0.295,
      )
      cabinetGroup.add(seam)
    }

    // 成簇摆放的活页夹（对标参考图柜面黑/彩脊活页夹）
    const clusterBaseX = cabIdx === 0 ? spec.x + 0.55 : spec.x - 0.55
    for (let b = 0; b < 4; b += 1) {
      const bMat = track(
        new THREE.MeshStandardMaterial({
          color: binderPalette[(b + cabIdx * 2) % binderPalette.length] as string,
          roughness: 0.65,
        }),
      )
      const binder = new THREE.Mesh(binderGeo, bMat)
      const bx = clusterBaseX + (b - 1.5) * 0.125
      binder.position.set(bx, 0.88 + 0.17, -ROOM_DEPTH / 2 + 0.58)
      binder.castShadow = true
      cabinetGroup.add(binder)

      const tag = new THREE.Mesh(spineTagGeo, spineTagMat)
      tag.position.set(bx, 0.88 + 0.2, -ROOM_DEPTH / 2 + 0.58 + 0.162)
      cabinetGroup.add(tag)
    }
  })

  // 左柜摆一枚金色小奖杯 + 叠放画册，增加经营成就感
  const goldMat = track(
    new THREE.MeshStandardMaterial({ color: '#e6b44c', roughness: 0.35, metalness: 0.65 }),
  )
  const trophyBase = new THREE.Mesh(track(new THREE.CylinderGeometry(0.09, 0.11, 0.06, 12)), woodDarkMaterial)
  trophyBase.position.set(-5.05, 0.91, -ROOM_DEPTH / 2 + 0.62)
  cabinetGroup.add(trophyBase)
  const trophyCup = new THREE.Mesh(track(new THREE.ConeGeometry(0.11, 0.24, 12)), goldMat)
  trophyCup.rotation.x = Math.PI
  trophyCup.position.set(-5.05, 1.08, -ROOM_DEPTH / 2 + 0.62)
  cabinetGroup.add(trophyCup)

  root.add(cabinetGroup)

  // ---- 5. 右侧「茶水能量吧」（咖啡机 + 马克杯托盘 + 饮水机） ----
  const coffeeZone = new THREE.Group()
  coffeeZone.name = 'coffee-break-zone'
  const barX = ROOM_WIDTH / 2 - 0.58
  const barZ = -1.65

  const barCounter = new THREE.Mesh(track(new THREE.BoxGeometry(0.76, 0.88, 1.85)), woodMaterial)
  barCounter.position.set(barX, 0.44, barZ)
  barCounter.castShadow = true
  barCounter.receiveShadow = true
  coffeeZone.add(barCounter)

  const barTop = new THREE.Mesh(
    track(new THREE.BoxGeometry(0.82, 0.05, 1.92)),
    track(new THREE.MeshStandardMaterial({ color: '#f5efe6', roughness: 0.6 })),
  )
  barTop.position.set(barX, 0.905, barZ)
  coffeeZone.add(barTop)

  // 复古红意式咖啡机
  const espressoMat = track(
    new THREE.MeshStandardMaterial({ color: '#c94c35', roughness: 0.48, metalness: 0.12 }),
  )
  const espressoBody = new THREE.Mesh(track(new THREE.BoxGeometry(0.42, 0.42, 0.46)), espressoMat)
  espressoBody.position.set(barX, 1.14, barZ - 0.42)
  espressoBody.castShadow = true
  coffeeZone.add(espressoBody)

  const espressoLed = new THREE.Mesh(
    track(new THREE.SphereGeometry(0.022, 8, 6)),
    track(new THREE.MeshBasicMaterial({ color: '#2bb673' })),
  )
  espressoLed.position.set(barX - 0.215, 1.24, barZ - 0.3)
  coffeeZone.add(espressoLed)

  // 托盘与三只马卡龙色马克杯
  const tray = new THREE.Mesh(track(new THREE.BoxGeometry(0.38, 0.025, 0.52)), woodDarkMaterial)
  tray.position.set(barX - 0.04, 0.94, barZ + 0.34)
  coffeeZone.add(tray)

  const mugGeo = track(new THREE.CylinderGeometry(0.055, 0.048, 0.11, 12))
  const mugColors = ['#f6d58e', '#88c4b8', '#f29f8d']
  mugColors.forEach((mc, idx) => {
    const mug = new THREE.Mesh(
      mugGeo,
      track(new THREE.MeshStandardMaterial({ color: mc, roughness: 0.55 })),
    )
    mug.position.set(barX - 0.04 + (idx % 2 - 0.5) * 0.14, 1.0, barZ + 0.22 + idx * 0.12)
    mug.castShadow = true
    coffeeZone.add(mug)
  })

  // 立式饮水机 + 冰蓝透明水桶
  const dispenserBody = new THREE.Mesh(
    track(new THREE.BoxGeometry(0.46, 0.96, 0.46)),
    track(new THREE.MeshStandardMaterial({ color: '#f2ece3', roughness: 0.72 })),
  )
  dispenserBody.position.set(barX, 0.48, barZ - 1.32)
  dispenserBody.castShadow = true
  coffeeZone.add(dispenserBody)

  const waterJug = new THREE.Mesh(
    track(new THREE.CylinderGeometry(0.18, 0.18, 0.42, 16)),
    track(
      new THREE.MeshPhysicalMaterial({
        color: '#6ec6f5',
        transparent: true,
        opacity: 0.65,
        roughness: 0.12,
        transmission: 0.45,
      }),
    ),
  )
  waterJug.position.set(barX, 1.18, barZ - 1.32)
  coffeeZone.add(waterJug)
  root.add(coffeeZone)

  // ---- 6. 左前「灵感讨论角」（双色圆地毯 + 圆润双人沙发 + 茶几 + 暖光落地灯） ----
  const loungeZone = new THREE.Group()
  loungeZone.name = 'lounge-nook-zone'
  const lx = -ROOM_WIDTH / 2 + 1.55
  const lz = 2.65

  const rugOuter = new THREE.Mesh(
    track(new THREE.CylinderGeometry(1.55, 1.55, 0.018, 32)),
    track(new THREE.MeshStandardMaterial({ color: '#e8dac7', roughness: 0.95 })),
  )
  rugOuter.position.set(lx + 0.25, 0.01, lz)
  rugOuter.receiveShadow = true
  loungeZone.add(rugOuter)

  const rugInnerMat = track(new THREE.MeshStandardMaterial({ color: '#d58b68', roughness: 0.92 }))
  const rugInner = new THREE.Mesh(
    track(new THREE.CylinderGeometry(1.08, 1.08, 0.022, 32)),
    rugInnerMat,
  )
  rugInner.position.set(lx + 0.25, 0.012, lz)
  rugInner.receiveShadow = true
  loungeZone.add(rugInner)

  // 鼠尾草绿圆润双人沙发（贴左矮墙朝向室内）
  const sofaMat = track(
    new THREE.MeshStandardMaterial({ color: '#7fa88e', roughness: 0.85 }),
  )
  const sofaSeat = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.32, 1.18, 8, 16)), sofaMat)
  sofaSeat.rotation.x = Math.PI / 2
  sofaSeat.position.set(lx - 0.55, 0.34, lz)
  sofaSeat.castShadow = true
  sofaSeat.receiveShadow = true
  loungeZone.add(sofaSeat)

  const sofaBack = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.24, 1.22, 8, 16)), sofaMat)
  sofaBack.rotation.x = Math.PI / 2
  sofaBack.position.set(lx - 0.86, 0.68, lz)
  sofaBack.castShadow = true
  loungeZone.add(sofaBack)

  for (const dz of [-0.72, 0.72]) {
    const armrest = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.18, 0.44, 6, 12)), sofaMat)
    armrest.rotation.z = Math.PI / 2
    armrest.position.set(lx - 0.56, 0.52, lz + dz)
    armrest.castShadow = true
    loungeZone.add(armrest)
  }

  // 两只暖黄/珊瑚抱枕
  const pillowGeo = track(new THREE.SphereGeometry(0.18, 12, 10))
  for (const [pz, pColor] of [[-0.36, '#f4c26b'], [0.36, '#eb8a73']] as Array<[number, string]>) {
    const pillow = new THREE.Mesh(
      pillowGeo,
      track(new THREE.MeshStandardMaterial({ color: pColor, roughness: 0.85 })),
    )
    pillow.scale.set(0.55, 0.95, 0.95)
    pillow.position.set(lx - 0.66, 0.58, lz + pz)
    pillow.rotation.z = -0.25
    loungeZone.add(pillow)
  }

  // 原木圆茶几 + 茶杯与笔记本
  const coffeeTableTop = new THREE.Mesh(
    track(new THREE.CylinderGeometry(0.52, 0.5, 0.05, 24)),
    woodMaterial,
  )
  coffeeTableTop.position.set(lx + 0.48, 0.44, lz)
  coffeeTableTop.castShadow = true
  coffeeTableTop.receiveShadow = true
  loungeZone.add(coffeeTableTop)

  const coffeeTableStem = new THREE.Mesh(
    track(new THREE.CylinderGeometry(0.07, 0.22, 0.42, 14)),
    woodDarkMaterial,
  )
  coffeeTableStem.position.set(lx + 0.48, 0.21, lz)
  loungeZone.add(coffeeTableStem)

  const loungeBook = new THREE.Mesh(
    track(new THREE.BoxGeometry(0.28, 0.03, 0.22)),
    track(new THREE.MeshStandardMaterial({ color: '#f7f3eb', roughness: 0.75 })),
  )
  loungeBook.position.set(lx + 0.42, 0.48, lz - 0.1)
  loungeBook.rotation.y = 0.35
  loungeZone.add(loungeBook)

  // 暖光黄铜落地灯 + 点光源（营造温馨游戏氛围光晕）
  const brassMat = track(
    new THREE.MeshStandardMaterial({ color: '#cfa355', roughness: 0.4, metalness: 0.6 }),
  )
  const lampBase = new THREE.Mesh(track(new THREE.CylinderGeometry(0.2, 0.22, 0.04, 16)), brassMat)
  lampBase.position.set(lx - 0.72, 0.02, lz - 1.15)
  loungeZone.add(lampBase)
  const lampPole = new THREE.Mesh(track(new THREE.CylinderGeometry(0.025, 0.025, 1.65, 10)), brassMat)
  lampPole.position.set(lx - 0.72, 0.84, lz - 1.15)
  loungeZone.add(lampPole)
  const lampShade = new THREE.Mesh(
    track(new THREE.ConeGeometry(0.26, 0.28, 18, 1, true)),
    track(
      new THREE.MeshStandardMaterial({
        color: '#fff2d6',
        emissive: '#ffbe6b',
        emissiveIntensity: 0.65,
        roughness: 0.7,
        side: THREE.DoubleSide,
      }),
    ),
  )
  lampShade.position.set(lx - 0.72, 1.62, lz - 1.15)
  loungeZone.add(lampShade)

  const loungeWarmLight = new THREE.PointLight('#ffb866', 1.35, 5.2, 1.6)
  loungeWarmLight.position.set(lx - 0.55, 1.48, lz - 1.05)
  loungeZone.add(loungeWarmLight)

  root.add(loungeZone)

  // ---- 7. 右前「项目冲刺白板」（实木立式看板 + 彩色便利贴） ----
  const kanbanGroup = new THREE.Group()
  kanbanGroup.name = 'kanban-board'
  const kx = ROOM_WIDTH / 2 - 0.62
  const kz = 1.65
  const easelBoard = new THREE.Mesh(
    track(new THREE.BoxGeometry(0.07, 1.05, 1.46)),
    track(new THREE.MeshStandardMaterial({ color: '#fcfbf9', roughness: 0.55 })),
  )
  easelBoard.position.set(kx, 1.36, kz)
  easelBoard.rotation.z = 0.08
  easelBoard.castShadow = true
  kanbanGroup.add(easelBoard)

  const easelFrame = new THREE.Mesh(track(new THREE.BoxGeometry(0.05, 1.13, 1.54)), trimMaterial)
  easelFrame.position.set(kx + 0.02, 1.36, kz)
  easelFrame.rotation.z = 0.08
  kanbanGroup.add(easelFrame)

  for (const dz of [-0.55, 0.55]) {
    const leg = new THREE.Mesh(track(new THREE.BoxGeometry(0.06, 1.45, 0.06)), woodDarkMaterial)
    leg.position.set(kx + 0.04, 0.72, kz + dz)
    kanbanGroup.add(leg)
  }

  const stickyGeo = track(new THREE.BoxGeometry(0.015, 0.16, 0.18))
  const stickyPalette = ['#ffd166', '#ff8fab', '#7bdff2', '#95d5b2', '#ffc6ff', '#f9c74f']
  for (let row = 0; row < 2; row += 1) {
    for (let col = 0; col < 4; col += 1) {
      const sticky = new THREE.Mesh(
        stickyGeo,
        track(
          new THREE.MeshStandardMaterial({
            color: stickyPalette[(row * 4 + col) % stickyPalette.length] as string,
            roughness: 0.85,
          }),
        ),
      )
      sticky.position.set(kx - 0.04, 1.54 - row * 0.28, kz - 0.44 + col * 0.29)
      sticky.rotation.x = (col % 2 === 0 ? 1 : -1) * 0.05
      kanbanGroup.add(sticky)
    }
  }
  root.add(kanbanGroup)

  // ---- 7b. 左后「企业知识中枢与算力机柜」（强化科技企业数字化质感） ----
  const serverGroup = new THREE.Group()
  serverGroup.name = 'enterprise-server-cabinet'
  const sx = -ROOM_WIDTH / 2 + 0.62
  const sz = -3.15
  const cabinetBody = new THREE.Mesh(
    track(new THREE.BoxGeometry(0.68, 1.82, 1.08)),
    track(new THREE.MeshStandardMaterial({ color: '#1e293b', roughness: 0.46, metalness: 0.35 })),
  )
  cabinetBody.position.set(sx, 0.91, sz)
  cabinetBody.castShadow = true
  cabinetBody.receiveShadow = true
  serverGroup.add(cabinetBody)

  const cabinetTopWood = new THREE.Mesh(
    track(new THREE.BoxGeometry(0.72, 0.05, 1.12)),
    woodMaterial,
  )
  cabinetTopWood.position.set(sx, 1.845, sz)
  serverGroup.add(cabinetTopWood)

  const ledCyanMat = track(new THREE.MeshBasicMaterial({ color: '#38bdf8' }))
  const ledEmeraldMat = track(new THREE.MeshBasicMaterial({ color: '#34d399' }))
  const ledBarGeo = track(new THREE.PlaneGeometry(0.64, 0.045))
  for (let row = 0; row < 5; row += 1) {
    const bar = new THREE.Mesh(ledBarGeo, row % 2 === 0 ? ledCyanMat : ledEmeraldMat)
    bar.position.set(sx + 0.345, 1.56 - row * 0.24, sz)
    bar.rotation.y = Math.PI / 2
    serverGroup.add(bar)
  }
  root.add(serverGroup)

  // ---- 8. 室内绿植（4 株对称点缀：四角绿意环抱，异步升级陶土 potted-plant.glb） ----
  const potMaterial = track(new THREE.MeshStandardMaterial({ color: '#f3ede3', roughness: 0.78 }))
  const leafMaterials = [
    track(new THREE.MeshStandardMaterial({ color: '#468753', roughness: 0.82, flatShading: true })),
    track(new THREE.MeshStandardMaterial({ color: '#589e63', roughness: 0.82, flatShading: true })),
    track(new THREE.MeshStandardMaterial({ color: '#387245', roughness: 0.82, flatShading: true })),
  ]
  const plantPositions: Array<[number, number]> = [
    [-5.85, -ROOM_DEPTH / 2 + 0.95],
    [5.85, -ROOM_DEPTH / 2 + 0.95],
    [5.75, 3.65],
    [-5.85, 0.65],
  ]
  const proceduralPlants = new THREE.Group()
  proceduralPlants.name = 'procedural-plants'
  for (const [px, pz] of plantPositions) {
    const plant = new THREE.Group()
    const pot = new THREE.Mesh(track(new THREE.CylinderGeometry(0.28, 0.22, 0.46, 14)), potMaterial)
    pot.position.y = 0.23
    pot.castShadow = true
    plant.add(pot)
    const blobs: Array<[number, number, number, number]> = [
      [0, 0.88, 0, 0.46],
      [0.24, 1.14, 0.1, 0.32],
      [-0.22, 1.1, -0.1, 0.3],
      [0.04, 1.34, 0.02, 0.24],
    ]
    blobs.forEach(([bx, by, bz, r], index) => {
      const blob = new THREE.Mesh(
        track(new THREE.IcosahedronGeometry(r, 1)),
        leafMaterials[index % leafMaterials.length] as THREE.MeshStandardMaterial,
      )
      blob.position.set(bx, by, bz)
      blob.castShadow = true
      plant.add(blob)
    })
    plant.position.set(px, 0, pz)
    proceduralPlants.add(plant)
  }
  root.add(proceduralPlants)

  void loadClayModelAsset('potted-plant.glb').then((asset) => {
    if (!asset || disposed) return
    const mesh = new THREE.InstancedMesh(
      asset.geometry,
      getSharedClayMaterial(),
      plantPositions.length,
    )
    mesh.name = 'clay-potted-plants'
    const dummy = new THREE.Object3D()
    const scale = 1.36 / Math.max(asset.size.height, 0.1)
    plantPositions.forEach(([px, pz], idx) => {
      dummy.position.set(px, 0, pz)
      dummy.rotation.set(0, idx * 1.1, 0)
      dummy.scale.setScalar(scale)
      dummy.updateMatrix()
      mesh.setMatrixAt(idx, dummy.matrix)
    })
    mesh.instanceMatrix.needsUpdate = true
    mesh.castShadow = true
    mesh.receiveShadow = true
    proceduralPlants.visible = false
    root.add(mesh)
  })

  // ---- 9. 模拟经营游戏级暖调光影 ----
  const hemisphereLight = new THREE.HemisphereLight('#f2f7ff', '#d8c2a8', 1.48)
  root.add(hemisphereLight)

  const sunLight = new THREE.DirectionalLight('#fff1d6', 2.15)
  sunLight.position.set(-3.4, 15.5, -2.6)
  sunLight.target.position.set(0.4, 0, 1.2)
  sunLight.castShadow = true
  sunLight.shadow.mapSize.set(2048, 2048)
  sunLight.shadow.camera.left = -9.2
  sunLight.shadow.camera.right = 9.2
  sunLight.shadow.camera.top = 9.2
  sunLight.shadow.camera.bottom = -9.2
  sunLight.shadow.camera.near = 2
  sunLight.shadow.camera.far = 32
  sunLight.shadow.bias = -0.001
  sunLight.shadow.normalBias = 0.02
  root.add(sunLight)
  root.add(sunLight.target)

  const ambient = new THREE.AmbientLight('#fff9f0', 0.38)
  root.add(ambient)

  // 反向室内地面漫反射柔光补光（提升陶土玩偶与家具暗部立体层次）
  const fillLight = new THREE.DirectionalLight('#ffe4c4', 0.42)
  fillLight.position.set(5.5, 7.5, 6.2)
  root.add(fillLight)

  // L2 室内茶水能量吧夜景暖灯（与左侧钓鱼落地灯 `loungeWarmLight` 协同响应昼夜切换）
  const pantryWarmLight = new THREE.PointLight('#ffbe76', 0, 12, 1.4)
  pantryWarmLight.position.set(5.2, 2.35, -0.5)
  root.add(pantryWarmLight)

  // 挂载新建的双点风零食饮料贩卖机 `.glb`（置于右侧茶水能量吧旁）
  void loadClayModelClone('vending-machine.glb', { targetHeight: 1.95 }).then((clone) => {
    if (!clone || disposed) return
    clone.mesh.position.set(5.55, 0, 1.95)
    clone.mesh.rotation.y = -Math.PI / 2
    root.add(clone.mesh)
  })

  const l2FloorMap: Record<CampusZoneStyle, string> = {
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
  let activeThemeToken = 0

  return {
    root,
    floor,
    size: { width: ROOM_WIDTH, depth: ROOM_DEPTH, height: ROOM_HEIGHT },
    applyAtmosphere(palette: AtmosphereLightPalette) {
      hemisphereLight.color.set(palette.hemiSkyHex)
      hemisphereLight.groundColor.set(palette.hemiGroundHex)
      hemisphereLight.intensity = palette.hemiIntensity
      sunLight.color.set(palette.sunHex)
      sunLight.intensity = palette.sunIntensity * 1.05
      fillLight.intensity = palette.phase === 'night' ? 0.05 : palette.isNightLike ? 0.14 : 0.3
      ambient.color.set(palette.ambientHex)
      ambient.intensity = palette.ambientIntensity
      loungeWarmLight.intensity = 0.85 + palette.warmLampIntensity * 0.95
      pantryWarmLight.intensity = palette.warmLampIntensity * 0.9
    },
    setDepartmentTheme(zoneColor: string, zoneStyle: CampusZoneStyle) {
      const hex = /^#[0-9a-fA-F]{6}$/.test(zoneColor) ? zoneColor : '#c29564'
      const trimTint = new THREE.Color(hex).lerp(new THREE.Color('#c89c6c'), 0.22)
      trimMaterial.color.copy(trimTint)
      rugInnerMat.color.set(hex)
      sofaMat.color.copy(new THREE.Color(hex).lerp(new THREE.Color('#7fa88e'), 0.35))

      const token = ++activeThemeToken
      const texFile = l2FloorMap[zoneStyle] || 'carpet-texture.png'
      const repeat: [number, number] = zoneStyle === 'creative_terrazzo' ? [7, 5] : [5, 4]
      floorMaterial.color.set(zoneStyle === 'creative_terrazzo' ? '#f0e8dc' : '#f7f1e7')
      void loadOfficeTexture(texFile, { repeat }).then((tex) => {
        if (!tex || disposed || token !== activeThemeToken) return
        floorMaterial.map = tex
        floorMaterial.needsUpdate = true
      })
    },
    dispose: () => {
      disposed = true
      for (const resource of disposables) resource.dispose()
    },
  }
}

/**
 * 阳光斜切地毯光带 + 缓慢漂浮的金色阳光微尘粒子（营造治愈游戏空气感）。
 */
export function createSunBeam(): THREE.Group {
  const group = new THREE.Group()
  group.name = 'sun-beam'
  const beamMaterial = new THREE.MeshBasicMaterial({
    color: '#fff6dc',
    transparent: true,
    opacity: 0.12,
    depthWrite: false,
  })
  const beamGeometry = new THREE.PlaneGeometry(0.56, 8.8)
  for (let i = 0; i < 6; i += 1) {
    const beam = new THREE.Mesh(beamGeometry, beamMaterial)
    beam.rotation.x = -Math.PI / 2
    beam.rotation.z = -0.36
    beam.position.set(-0.6 + i * 1.15, 0.015, 0.35)
    group.add(beam)
  }

  // 36 颗柔和漂浮光尘粒子（1 次 Draw Call）
  const moteCount = 36
  const basePositions = new Float32Array(moteCount * 3)
  const livePositions = new Float32Array(moteCount * 3)
  const rand = createSeededRandom(0x51ed270b)
  for (let i = 0; i < moteCount; i += 1) {
    const x = (rand() - 0.5) * 9.5
    const y = 0.6 + rand() * 2.6
    const z = -3.4 + rand() * 7.2
    basePositions[i * 3] = x
    basePositions[i * 3 + 1] = y
    basePositions[i * 3 + 2] = z
    livePositions[i * 3] = x
    livePositions[i * 3 + 1] = y
    livePositions[i * 3 + 2] = z
  }
  const moteGeo = new THREE.BufferGeometry()
  const posAttr = new THREE.BufferAttribute(livePositions, 3)
  moteGeo.setAttribute('position', posAttr)
  const moteMat = new THREE.PointsMaterial({
    color: '#ffe9b3',
    size: 0.075,
    transparent: true,
    opacity: 0.68,
    depthWrite: false,
  })
  const motes = new THREE.Points(moteGeo, moteMat)
  group.add(motes)

  group.userData.animate = (elapsed: number) => {
    for (let i = 0; i < moteCount; i += 1) {
      const phase = i * 1.37
      livePositions[i * 3] = (basePositions[i * 3] as number) + Math.sin(elapsed * 0.45 + phase) * 0.14
      livePositions[i * 3 + 1] = (basePositions[i * 3 + 1] as number) + Math.cos(elapsed * 0.6 + phase) * 0.12
    }
    posAttr.needsUpdate = true
  }

  group.userData.dispose = () => {
    beamGeometry.dispose()
    beamMaterial.dispose()
    moteGeo.dispose()
    moteMat.dispose()
  }
  return group
}
