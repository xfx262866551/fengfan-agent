/**
 * 任务182/A93（design D7）：明亮现代办公室的室内建筑与环境光。
 *
 * 目标是**严格对标** assets/office-3d-reference.jpg：
 *   - 高角度斜俯视（约 50°）看进去，后墙是通透落地窗，光从窗外斜射进来；
 *   - 地面是浅暖灰地毯（程序化生成，零外部贴图）；
 *   - 左侧一面半透明磨砂玻璃隔断门；
 *   - 靠窗一排原木矮柜，上面摆黑色档案盒，两侧各一株盆栽。
 *
 * 一切几何都是运行时程序化生成：不下载任何 .glb / 贴图，First Paint 只多
 * 一个 ~150KB 的 three chunk（且仅在 /platform/office 路由命中时才加载）。
 *
 * 性能取舍：墙面/地面/柜体都是「建一次」的静态几何，量级只有十几个 draw call；
 * 唯一贵的是阴影（一张 1024 的平行光 shadow map）。阴影关掉会立刻丢掉参考图里
 * 那种"阳光斜切地毯"的观感，所以保留但把 map 尺寸压到最低可用值。
 */
import * as THREE from 'three'

import {
  getSharedClayMaterial,
  loadClayModelAsset,
  loadOfficeTexture,
} from './OfficeAssetLoader'

/** 房间尺寸（米）：宽 11.5 × 深 10 × 高 4.2。
 *
 * 尺寸按「相机视野内刚好填满」倒推：参考图里工位几乎铺满画面，
 * 靠窗矮柜与绿植只在边缘露一点。房间过大则四周出现大块空地，
 * 过小则转动视角就穿墙。
 */
const ROOM_WIDTH = 11.5
const ROOM_DEPTH = 10
const ROOM_HEIGHT = 4.2

/** 暖调陶土定格动画室内色板：暖灰米地毯、暖橡木色、柔奶油墙面。 */
const CARPET_COLOR = '#d8cec1'
const WOOD_COLOR = '#c9a274'
const WOOD_DARK = '#a9835a'
const WALL_COLOR = '#f4efe8'

/**
 * 确定性伪随机（LCG）。
 *
 * 贴图噪点用固定种子而不是 Math.random()：同一个办公室每次进入都长一样，
 * 用户刷新后不会看到地毯颗粒「换了一张脸」。也避开了静态分析把
 * 纹理抖动的 Math.random 误判成安全随机数的噪音。
 */
function createSeededRandom(seed: number): () => number {
  let state = seed >>> 0
  return () => {
    state = (Math.imul(state, 1664525) + 1013904223) >>> 0
    return state / 0x100000000
  }
}

/** 程序化地毯纹理：细密噪点 + 极浅的经纬纹，避免大面积纯色显假。 */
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
    // 噪点：用低透明度小方点模拟绒毛，比纯随机像素更省且更像织物。
    for (let i = 0; i < 5200; i += 1) {
      const x = random() * size
      const y = random() * size
      const shade = random() > 0.5 ? 255 : 0
      ctx.fillStyle = `rgba(${shade},${shade},${shade},0.045)`
      ctx.fillRect(x, y, 1, 1)
    }
    // 经纬：每 16px 一道极淡的线，提供尺度感。
    ctx.strokeStyle = 'rgba(120,112,102,0.055)'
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

/** 木纹纹理：只做横向深浅条带，够远看就行（近看有工位挡着）。 */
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
    for (let i = 0; i < 26; i += 1) {
      const y = random() * h
      ctx.strokeStyle = `rgba(90,66,40,${0.05 + random() * 0.08})`
      ctx.lineWidth = 0.6 + random() * 1.6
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

export interface OfficeRoomHandles {
  /** 场景根节点，工位网格挂到它下面。 */
  root: THREE.Group
  /** 地板（用于拾取落点与相机聚焦高度参考）。 */
  floor: THREE.Mesh
  /** 房间尺寸，供相机与工位网格换算。 */
  size: { width: number; depth: number; height: number }
  /** 运行时释放几何与材质。 */
  dispose: () => void
}

/**
 * 构建房间：地面、后墙落地窗、侧墙、左侧磨砂玻璃门、靠窗矮柜与绿植。
 *
 * 返回的 dispose() 会被场景卸载调用；three 的 GPU 资源不随 JS 对象回收，
 * 漏掉这一步在反复进出页面时会稳定涨显存。
 */
export function buildOfficeRoom(): OfficeRoomHandles {
  const root = new THREE.Group()
  root.name = 'office-room'

  const disposables: Array<{ dispose: () => void }> = []
  let disposed = false
  const track = <T extends { dispose: () => void }>(resource: T): T => {
    disposables.push(resource)
    return resource
  }

  // ---- 地面 ----
  const carpetTexture = track(createCarpetTexture())
  const floorMaterial = track(
    new THREE.MeshStandardMaterial({
      map: carpetTexture,
      roughness: 0.92,
      metalness: 0,
    }),
  )
  // 任务195/A106：异步升级为陶土地毯纹理（2048×2048，模块级缓存，不随房间销毁释放）。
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

  // ---- 后墙（落地窗）----
  // 墙只做窗框上下沿，中间留给玻璃，让背景色（天空/绿意渐变）透出来。
  const wallMaterial = track(
    new THREE.MeshStandardMaterial({ color: WALL_COLOR, roughness: 0.9 }),
  )
  const glassMaterial = track(
    new THREE.MeshPhysicalMaterial({
      color: '#cfe6f2',
      transparent: true,
      opacity: 0.22,
      roughness: 0.08,
      metalness: 0,
      transmission: 0.6,
      thickness: 0.1,
    }),
  )
  const frameMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#8d949c', roughness: 0.6, metalness: 0.2 }),
  )

  // 后侧墙体：上沿（窗上方）与下沿（踢脚），中间是 2.9m 高的窗。
  const upperWallHeight = ROOM_HEIGHT - 3.1
  const upperWall = new THREE.Mesh(
    track(new THREE.BoxGeometry(ROOM_WIDTH, upperWallHeight, 0.22)),
    wallMaterial,
  )
  upperWall.position.set(0, ROOM_HEIGHT - upperWallHeight / 2, -ROOM_DEPTH / 2)
  upperWall.receiveShadow = true
  root.add(upperWall)

  const sillWall = new THREE.Mesh(
    track(new THREE.BoxGeometry(ROOM_WIDTH, 0.18, 0.22)),
    wallMaterial,
  )
  sillWall.position.set(0, 0.09, -ROOM_DEPTH / 2)
  root.add(sillWall)

  // 玻璃面（单块，省 draw call）
  const glass = new THREE.Mesh(
    track(new THREE.PlaneGeometry(ROOM_WIDTH - 0.4, 2.9)),
    glassMaterial,
  )
  glass.position.set(0, 0.18 + 2.9 / 2, -ROOM_DEPTH / 2 + 0.02)
  root.add(glass)

  // 竖向窗棂（参考图里是细密边框）：每 2 米一根。
  const mullionCount = Math.floor(ROOM_WIDTH / 2)
  for (let i = 1; i < mullionCount; i += 1) {
    const mullion = new THREE.Mesh(
      track(new THREE.BoxGeometry(0.06, 2.9, 0.1)),
      frameMaterial,
    )
    mullion.position.set(-ROOM_WIDTH / 2 + (ROOM_WIDTH / mullionCount) * i, 0.18 + 2.9 / 2, -ROOM_DEPTH / 2 + 0.04)
    root.add(mullion)
  }

  // 窗外绿意：贴在玻璃外侧的一张渐变板，提供「窗外有树」的色感（零贴图下载）。
  const outsideCanvas = document.createElement('canvas')
  outsideCanvas.width = 8
  outsideCanvas.height = 128
  const outsideCtx = outsideCanvas.getContext('2d')
  if (outsideCtx) {
    const gradient = outsideCtx.createLinearGradient(0, 0, 0, 128)
    // 上：天光；中：树冠绿；下：草地
    gradient.addColorStop(0, '#dcecf6')
    gradient.addColorStop(0.42, '#c8ddc9')
    gradient.addColorStop(0.62, '#9dc0a0')
    gradient.addColorStop(1, '#c9d9bd')
    outsideCtx.fillStyle = gradient
    outsideCtx.fillRect(0, 0, 8, 128)
  }
  const outsideTexture = track(new THREE.CanvasTexture(outsideCanvas))
  outsideTexture.colorSpace = THREE.SRGBColorSpace
  const outsideMaterial = track(new THREE.MeshBasicMaterial({ map: outsideTexture }))
  // 任务195/A106：窗外绿植板严格收口在房间宽内（ROOM_WIDTH - 0.1），消除左右上角戳出墙体的穿帮。
  const outsidePlane = new THREE.Mesh(
    track(new THREE.PlaneGeometry(ROOM_WIDTH - 0.1, 3.2)),
    outsideMaterial,
  )
  outsidePlane.position.set(0, 1.68, -ROOM_DEPTH / 2 - 0.08)
  root.add(outsidePlane)

  // 任务195/A106：异步升级为陶土窗外绿植全景贴图。
  void loadOfficeTexture('outdoor-greenery.png').then((tex) => {
    if (!tex || disposed) return
    outsideMaterial.map = tex
    outsideMaterial.needsUpdate = true
  })

  // ---- 左右对称低墙裙 ----
  const sideWall = new THREE.Mesh(
    track(new THREE.BoxGeometry(0.18, 0.9, ROOM_DEPTH)),
    wallMaterial,
  )
  sideWall.position.set(ROOM_WIDTH / 2, 0.45, 0)
  root.add(sideWall)

  const leftSideWall = new THREE.Mesh(
    track(new THREE.BoxGeometry(0.18, 0.9, ROOM_DEPTH)),
    wallMaterial,
  )
  leftSideWall.position.set(-ROOM_WIDTH / 2, 0.45, 0)
  root.add(leftSideWall)

  // ---- 左侧磨砂玻璃隔断门（参考图左下角那片半透明白）----
  const frostedMaterial = track(
    new THREE.MeshPhysicalMaterial({
      color: '#f2f4f6',
      transparent: true,
      opacity: 0.5,
      roughness: 0.8,
      metalness: 0,
      transmission: 0.12,
    }),
  )
  const doorGroup = new THREE.Group()
  doorGroup.name = 'frosted-door'
  // 画在左侧靠后位置：参考图左下角那片磨砂玻璃。只留一块薄片 + 顶部横梁，
  // 不做完整门框——俯视下门框会变成几根突兀的灰条。
  const doorPanel = new THREE.Mesh(
    track(new THREE.PlaneGeometry(2.4, 3.2)),
    frostedMaterial,
  )
  doorPanel.rotation.y = Math.PI / 2
  doorPanel.position.set(-ROOM_WIDTH / 2 + 1.4, 1.6, 2.4)
  doorGroup.add(doorPanel)
  root.add(doorGroup)

  // ---- 靠窗矮柜 + 档案盒 + 绿植 ----
  const woodTexture = track(createWoodTexture(WOOD_COLOR))
  const woodMaterial = track(
    new THREE.MeshStandardMaterial({ map: woodTexture, roughness: 0.62, metalness: 0.02 }),
  )
  const woodDarkMaterial = track(
    new THREE.MeshStandardMaterial({ color: WOOD_DARK, roughness: 0.66 }),
  )
  const cabinetGroup = new THREE.Group()
  cabinetGroup.name = 'window-cabinet'

  /**
   * 任务195/A106（8-DEF-4）：两组靠窗矮柜向左右两侧外移并压低高度（≤1.08m），
   * 完整让出后墙中央迎宾品牌灯箱（x ∈ [-3.4, +3.4], y ≥ 1.56m），
   * 杜绝 52° 俯视机位下柜体/档案盒遮挡公司名与品牌标语。
   */
  const cabinetSpecs: Array<{ x: number; width: number }> = [
    { x: -4.1, width: 2.1 },
    { x: 4.1, width: 2.1 },
  ]
  for (const spec of cabinetSpecs) {
    const body = new THREE.Mesh(
      track(new THREE.BoxGeometry(spec.width, 0.84, 0.56)),
      woodMaterial,
    )
    body.position.set(spec.x, 0.42, -ROOM_DEPTH / 2 + 0.62)
    body.castShadow = true
    body.receiveShadow = true
    cabinetGroup.add(body)

    const seams = Math.max(2, Math.round(spec.width / 0.7))
    for (let i = 1; i < seams; i += 1) {
      const seam = new THREE.Mesh(
        track(new THREE.BoxGeometry(0.012, 0.76, 0.02)),
        woodDarkMaterial,
      )
      seam.position.set(
        spec.x - spec.width / 2 + (spec.width / seams) * i,
        0.42,
        -ROOM_DEPTH / 2 + 0.62 + 0.29,
      )
      cabinetGroup.add(seam)
    }

    const boxCount = Math.max(2, Math.round(spec.width / 1.0))
    for (let i = 0; i < boxCount; i += 1) {
      const boxMaterial = track(
        new THREE.MeshStandardMaterial({ color: '#2b2f36', roughness: 0.55 }),
      )
      const box = new THREE.Mesh(track(new THREE.BoxGeometry(0.22, 0.24, 0.36)), boxMaterial)
      box.position.set(
        spec.x - spec.width / 2 + (spec.width / (boxCount + 1)) * (i + 1),
        0.84 + 0.12,
        -ROOM_DEPTH / 2 + 0.58,
      )
      box.castShadow = true
      cabinetGroup.add(box)
    }
  }
  root.add(cabinetGroup)

  // 绿植：白陶盆 + 深绿色球簇（同步兜底，异步升级为 potted-plant.glb），对称不拥挤分布。
  const potMaterial = track(new THREE.MeshStandardMaterial({ color: '#f0ece6', roughness: 0.8 }))
  const leafMaterials = [
    track(new THREE.MeshStandardMaterial({ color: '#3f7a4b', roughness: 0.85, flatShading: true })),
    track(new THREE.MeshStandardMaterial({ color: '#4f8f58', roughness: 0.85, flatShading: true })),
    track(new THREE.MeshStandardMaterial({ color: '#356a42', roughness: 0.85, flatShading: true })),
  ]
  const plantPositions: Array<[number, number]> = [
    [-5.05, -ROOM_DEPTH / 2 + 1.1],
    [5.05, -ROOM_DEPTH / 2 + 1.1],
    [5.0, 2.8],
  ]
  const proceduralPlants = new THREE.Group()
  proceduralPlants.name = 'procedural-plants'
  for (const [px, pz] of plantPositions) {
    const plant = new THREE.Group()
    const pot = new THREE.Mesh(track(new THREE.CylinderGeometry(0.3, 0.24, 0.5, 14)), potMaterial)
    pot.position.y = 0.25
    pot.castShadow = true
    plant.add(pot)
    const blobs: Array<[number, number, number, number]> = [
      [0, 0.95, 0, 0.52],
      [0.26, 1.22, 0.1, 0.36],
      [-0.24, 1.18, -0.12, 0.32],
      [0.04, 1.44, 0.02, 0.26],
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
    const scale = 1.44 / Math.max(asset.size.height, 0.1)
    plantPositions.forEach(([px, pz], idx) => {
      dummy.position.set(px, 0, pz)
      dummy.rotation.set(0, idx * 0.9, 0)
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

  // ---- 光照：暖调陶土定格动画日光 ----
  const hemisphereLight = new THREE.HemisphereLight('#f2f6fb', '#d8c5ae', 1.55)
  root.add(hemisphereLight)

  const sunLight = new THREE.DirectionalLight('#fff3df', 2.05)
  sunLight.position.set(-2.0, 16.0, -2.0)
  sunLight.target.position.set(0, 0, 1.5)
  sunLight.castShadow = true
  sunLight.shadow.mapSize.set(2048, 2048)
  sunLight.shadow.camera.left = -8.5
  sunLight.shadow.camera.right = 8.5
  sunLight.shadow.camera.top = 8.5
  sunLight.shadow.camera.bottom = -8.5
  sunLight.shadow.camera.near = 2
  sunLight.shadow.camera.far = 32
  sunLight.shadow.bias = -0.0012
  sunLight.shadow.normalBias = 0.02
  root.add(sunLight)
  root.add(sunLight.target)

  const ambient = new THREE.AmbientLight('#fffaf2', 0.44)
  root.add(ambient)

  return {
    root,
    floor,
    size: { width: ROOM_WIDTH, depth: ROOM_DEPTH, height: ROOM_HEIGHT },
    dispose: () => {
      disposed = true
      for (const resource of disposables) resource.dispose()
    },
  }
}

/** 阳光在地毯上投下的条纹（参考图地面那片斜向亮带）。
 *
 * 用很低的透明度 + 正常混合：加性混合在浅灰地毯上会直接烧成纯白，
 * 参考图里的光带只是「比周围亮一点点」。
 */
export function createSunBeam(): THREE.Group {
  const group = new THREE.Group()
  group.name = 'sun-beam'
  const material = new THREE.MeshBasicMaterial({
    color: '#fff8e6',
    transparent: true,
    opacity: 0.11,
    depthWrite: false,
  })
  const geometry = new THREE.PlaneGeometry(0.52, 8.4)
  for (let i = 0; i < 6; i += 1) {
    const beam = new THREE.Mesh(geometry, material)
    beam.rotation.x = -Math.PI / 2
    beam.rotation.z = -0.38
    beam.position.set(0.6 + i * 1.05, 0.014, 0.4)
    group.add(beam)
  }
  group.userData.dispose = () => {
    geometry.dispose()
    material.dispose()
  }
  return group
}
