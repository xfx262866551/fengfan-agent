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

/** 房间尺寸（米）：宽 11.5 × 深 10 × 高 4.2。
 *
 * 尺寸按「相机视野内刚好填满」倒推：参考图里工位几乎铺满画面，
 * 靠窗矮柜与绿植只在边缘露一点。房间过大则四周出现大块空地，
 * 过小则转动视角就穿墙。
 */
const ROOM_WIDTH = 11.5
const ROOM_DEPTH = 10
const ROOM_HEIGHT = 4.2

/** 参考图的暖灰地毯与浅木色。 */
const CARPET_COLOR = '#cfc8bd'
const WOOD_COLOR = '#c9a274'
const WOOD_DARK = '#a9835a'
const WALL_COLOR = '#eef0f2'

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
  const track = <T extends { dispose: () => void }>(resource: T): T => {
    disposables.push(resource)
    return resource
  }

  // ---- 地面 ----
  const carpetTexture = track(createCarpetTexture())
  const floorMaterial = track(
    new THREE.MeshStandardMaterial({
      map: carpetTexture,
      roughness: 0.95,
      metalness: 0,
    }),
  )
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
  const outsidePlane = new THREE.Mesh(
    track(new THREE.PlaneGeometry(ROOM_WIDTH + 4, 3.4)),
    track(new THREE.MeshBasicMaterial({ map: outsideTexture })),
  )
  outsidePlane.position.set(0, 1.9, -ROOM_DEPTH / 2 - 0.6)
  root.add(outsidePlane)

  // ---- 侧墙 ----
  // 参考图是「高角度俯视看进去」，画面里除了后墙落地窗看不到别的墙体。
  // 保留一面很矮的右墙裙（0.9m）只是为了避免地面右边"凭空截断"，
  // 不建前墙、不建完整侧墙：它们在俯视角下只会变成挡视线的白板。
  const sideWall = new THREE.Mesh(
    track(new THREE.BoxGeometry(0.18, 0.9, ROOM_DEPTH)),
    wallMaterial,
  )
  sideWall.position.set(ROOM_WIDTH / 2, 0.45, 0)
  root.add(sideWall)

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
   * 一组长条矮柜。参考图里是两段：中间一段长、右侧一段短。
   * 柜体本身用 InstancedMesh 意义不大（只有 2 段、每段 1 个 box），
   * 但要保证柜门缝清晰，所以拆成「柜体 + 门板条」两块。
   */
  const cabinetSpecs: Array<{ x: number; width: number }> = [
    { x: -2.9, width: 3.6 },
    { x: 3.1, width: 3.0 },
  ]
  for (const spec of cabinetSpecs) {
    const body = new THREE.Mesh(
      track(new THREE.BoxGeometry(spec.width, 1.0, 0.62)),
      woodMaterial,
    )
    // 柜体贴着后墙内侧摆：参考图里它们就在窗下、工位后方。
    body.position.set(spec.x, 0.5, -ROOM_DEPTH / 2 + 0.75)
    body.castShadow = true
    body.receiveShadow = true
    cabinetGroup.add(body)

    // 门板缝：每 0.7m 一条细缝，用深色薄板压在柜体正面。
    const seams = Math.max(2, Math.round(spec.width / 0.7))
    for (let i = 1; i < seams; i += 1) {
      const seam = new THREE.Mesh(
        track(new THREE.BoxGeometry(0.012, 0.9, 0.02)),
        woodDarkMaterial,
      )
      seam.position.set(
        spec.x - spec.width / 2 + (spec.width / seams) * i,
        0.5,
        -ROOM_DEPTH / 2 + 0.75 + 0.32,
      )
      cabinetGroup.add(seam)
    }

    // 柜面上的黑色档案盒（参考图里一排竖立的黑盒子）。
    const boxCount = Math.max(2, Math.round(spec.width / 1.1))
    for (let i = 0; i < boxCount; i += 1) {
      const boxMaterial = track(
        new THREE.MeshStandardMaterial({ color: '#2b2f36', roughness: 0.55 }),
      )
      const box = new THREE.Mesh(track(new THREE.BoxGeometry(0.26, 0.36, 0.44)), boxMaterial)
      box.position.set(
        spec.x - spec.width / 2 + (spec.width / (boxCount + 1)) * (i + 1),
        1.0 + 0.18,
        -ROOM_DEPTH / 2 + 0.7,
      )
      box.castShadow = true
      cabinetGroup.add(box)
    }
  }
  root.add(cabinetGroup)

  // 绿植：白陶盆 + 深绿色球簇（参考图里两株落地盆栽，其中一株在柜体两侧）。
  const potMaterial = track(new THREE.MeshStandardMaterial({ color: '#f0ece6', roughness: 0.8 }))
  const leafMaterials = [
    track(new THREE.MeshStandardMaterial({ color: '#3f7a4b', roughness: 0.85, flatShading: true })),
    track(new THREE.MeshStandardMaterial({ color: '#4f8f58', roughness: 0.85, flatShading: true })),
    track(new THREE.MeshStandardMaterial({ color: '#356a42', roughness: 0.85, flatShading: true })),
  ]
  const plantPositions: Array<[number, number]> = [
    [-4.6, -ROOM_DEPTH / 2 + 0.9],
    [4.8, -ROOM_DEPTH / 2 + 0.9],
    [-ROOM_WIDTH / 2 + 0.9, -ROOM_DEPTH / 2 + 2.4],
  ]
  for (const [px, pz] of plantPositions) {
    const plant = new THREE.Group()
    const pot = new THREE.Mesh(track(new THREE.CylinderGeometry(0.3, 0.24, 0.5, 14)), potMaterial)
    pot.position.y = 0.25
    pot.castShadow = true
    plant.add(pot)
    // 三团低面球簇，错落叠出树冠形状。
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
    root.add(plant)
  }

  // ---- 光照 ----
  // 三个光源各司其职：
  //   1) hemisphere：整体环境基调（天光偏冷、地面反射偏暖）；
  //   2) directional：窗外斜射主光，负责参考图里那条硬阴影与阳光条纹；
  //   3) ambient：补暗部，避免北墙工位发黑。
  const hemisphereLight = new THREE.HemisphereLight('#eaf3fb', '#c8bda9', 1.55)
  root.add(hemisphereLight)

  const sunLight = new THREE.DirectionalLight('#fff4e2', 2.0)
  // 光源位置决定影子方向与长度：太阳越垂直影子越短。参考图里桌影只是
  // 桌面正下方一小片，所以把光源放到接近正上方、略偏左后。
  sunLight.position.set(-2.0, 16.0, -2.0)
  sunLight.target.position.set(0, 0, 1.5)
  sunLight.castShadow = true
  sunLight.shadow.mapSize.set(2048, 2048)
  // 阴影正交相机贴合房间范围：太大浪费分辨率，太小边缘缺影。
  // near/far 必须覆盖「光源 → 地面」的整段距离——光源在 y=16，
  // 原来 near=1/far=34 虽够，但 left/right 取 ±11 让房间只占中间一小块，
  // 有效分辨率被摊薄，阴影边缘发虚、拖影。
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

  const ambient = new THREE.AmbientLight('#ffffff', 0.42)
  root.add(ambient)

  return {
    root,
    floor,
    size: { width: ROOM_WIDTH, depth: ROOM_DEPTH, height: ROOM_HEIGHT },
    dispose: () => {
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
