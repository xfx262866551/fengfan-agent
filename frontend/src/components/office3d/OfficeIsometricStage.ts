/**
 * 等距微缩陶土数字办公室 3D 舞台（OfficeIsometricStage）：
 *
 *   1. 正交等距相机（`THREE.OrthographicCamera`）：严格俯仰 50°、方位 45°，搭配阻尼 `OrbitControls`；
 *   2. 圆润陶土（Claymorphism）与低饱和马卡龙材质：全部采用 `RoundedBoxGeometry` / `CapsuleGeometry` /
 *      `SphereGeometry` / `CylinderGeometry` 圆角几何，`MeshStandardMaterial`（roughness 0.78–0.88,
 *      metalness 0–0.06），2048 `PCFSoftShadowMap` 软阴影，`ACESFilmicToneMapping`，左上主光 + 天光补光 + 接触软阴影；
 *   3. `InstancedMesh` 合批渲染重复办公桌、转椅、显示器与陶土绿植；
 *   4. `CSS2DRenderer` 渲染房间上方浮动信息卡（部门名 + 人数/上限 + 状态）与小人头顶实时状态气泡；
 *   5. `requestAnimationFrame` 弹性缓动实现房间生成/删除缩放与剩余房间平滑收缩聚拢，小人具备摆臂踢腿与上下微跳动画，
 *      换部门时自动沿门廊过道寻路走进新房间；动态移除时完整 `dispose` 几何体、材质与 DOM 节点，零内存泄漏。
 */
import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
import { RoundedBoxGeometry } from 'three/examples/jsm/geometries/RoundedBoxGeometry.js'
import { CSS2DObject, CSS2DRenderer } from 'three/examples/jsm/renderers/CSS2DRenderer.js'

import {
  createOfficeLightingPipeline,
  getContactShadowTexture,
  OVERLAY_NO_AO_LAYER,
} from './OfficeLightingPipeline'
import {
  EMPLOYEE_STATUS_META,
  SIM_ROOM_DEPTH,
  SIM_ROOM_WIDTH,
  type SimDepartmentView,
  type SimEmployee,
  type SimRenderSnapshot,
  type SimSelection,
} from './officeSimEngine'

export interface IsometricPickEvent {
  kind: 'department' | 'employee'
  id: string
}

export interface OfficeIsometricStageOptions {
  container: HTMLElement
  onSelect?: (picked: IsometricPickEvent | null) => void
  onDoubleSelect?: (picked: IsometricPickEvent) => void
  onHoverChange?: (hovered: IsometricPickEvent | null) => void
}

export type IsometricTimePhase = 'morning' | 'day' | 'dusk' | 'night'
export type IsometricWeather = 'clear' | 'breeze' | 'rain' | 'snow'

export interface OfficeIsometricStageHandle {
  syncFromSnapshot: (snapshot: SimRenderSnapshot) => void
  resetCamera: () => void
  focusEntity: (target: SimSelection) => void
  setNightMode: (night: boolean) => void
  setAtmosphere: (phase: IsometricTimePhase, weather: IsometricWeather) => void
  setPaused: (paused: boolean) => void
  resize: () => void
  dispose: () => void
}

const ELEVATION_DEG = 50
const AZIMUTH_DEG = 45
const BASE_FRUSTUM_HALF_H = 15.5
const CAMERA_DIST = 64

function easeOutBack(t: number): number {
  const c1 = 1.70158
  const c3 = c1 + 1
  return 1 + c3 * Math.pow(t - 1, 3) + c1 * Math.pow(t - 1, 2)
}

function easeInCubic(t: number): number {
  return t * t * t
}

function isometricOffset(distance: number): THREE.Vector3 {
  const elev = THREE.MathUtils.degToRad(ELEVATION_DEG)
  const azim = THREE.MathUtils.degToRad(AZIMUTH_DEG)
  const dy = distance * Math.sin(elev)
  const horiz = distance * Math.cos(elev)
  return new THREE.Vector3(horiz * Math.sin(azim), dy, horiz * Math.cos(azim))
}

function hashString(str: string): number {
  let h = 2166136261
  for (let i = 0; i < str.length; i += 1) {
    h ^= str.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return Math.abs(h)
}

const SWEATER_MACARONS = [
  '#7ec4b6',
  '#8bb3e8',
  '#f0a884',
  '#b8a3e6',
  '#ec9db3',
  '#e8c472',
  '#8bc99a',
  '#7dbde0',
] as const

const HAIR_CLAY_TONES = ['#5c4033', '#3b302a', '#8c583a', '#474954', '#704936'] as const

interface RoomActor {
  id: string
  data: SimDepartmentView
  group: THREE.Group
  targetPos: THREE.Vector3
  carpetMat: THREE.MeshStandardMaterial
  trimMat: THREE.MeshStandardMaterial
  chairMat: THREE.MeshStandardMaterial
  windowGlassMat: THREE.MeshStandardMaterial
  highlightRingMat: THREE.MeshBasicMaterial
  roomLight: THREE.PointLight
  labelObj: CSS2DObject
  labelEl: HTMLDivElement
  pickMesh: THREE.Mesh
  disposables: Array<{ dispose: () => void }>
  spawnProgress: number
  removing: boolean
  removeProgress: number
}

interface EmployeeActor {
  id: string
  data: SimEmployee
  isAI: boolean
  slotIdx: number
  currentDeptId: string
  group: THREE.Group
  bodyGroup: THREE.Group
  sweaterMat: THREE.MeshStandardMaterial
  headMat: THREE.MeshStandardMaterial
  leftArmPivot: THREE.Group
  rightArmPivot: THREE.Group
  leftLegPivot: THREE.Group
  rightLegPivot: THREE.Group
  aiHaloMesh: THREE.Mesh | null
  aiOuterRingMesh: THREE.Mesh | null
  ringMat: THREE.MeshBasicMaterial
  bubbleObj: CSS2DObject
  bubbleEl: HTMLDivElement
  pickMesh: THREE.Mesh
  disposables: Array<{ dispose: () => void }>
  waypoints: THREE.Vector3[]
  atDesk: boolean
  pauseTimer: number
  walkPhase: number
  nudgeX: number
  nudgeY: number
  spawnProgress: number
  removing: boolean
  removeProgress: number
}

/** 房间内 6 个标准工位坐标（所有成员按槽位稳定入座，彻底杜绝穿模） */
const ROOM_DESK_SLOTS: ReadonlyArray<[number, number]> = [
  [-3.25, -2.35],
  [0.0, -2.35],
  [3.25, -2.35],
  [-3.25, 0.72],
  [0.0, 0.72],
  [3.25, 0.72],
]

/** 房间内严格避开所有桌椅/书架/沙发/圆桌的安全走廊与茶歇驻留点 */
const ROOM_SAFE_AISLE_SPOTS: ReadonlyArray<[number, number, number]> = [
  [-1.65, -0.82, 0],
  [1.65, -0.82, 0],
  [-1.75, 2.35, Math.PI * 0.15],
  [0.0, 2.55, Math.PI],
  [1.55, 2.35, -Math.PI * 0.25],
]

const BOOK_SPINE_PALETTE = [
  '#f28482',
  '#84a59d',
  '#f6bd60',
  '#74b0ff',
  '#b8a3e6',
  '#95d5b2',
] as const

export function createOfficeIsometricStage(
  options: OfficeIsometricStageOptions,
): OfficeIsometricStageHandle {
  const { container } = options
  let disposed = false
  let paused = false
  let nightMode = false
  let currentPhase: IsometricTimePhase = 'day'
  let currentWeather: IsometricWeather = 'clear'

  const scene = new THREE.Scene()
  scene.background = new THREE.Color('#eadfce')

  const initW = Math.max(320, container.clientWidth || 960)
  const initH = Math.max(240, container.clientHeight || 640)
  const aspect = initW / initH
  const initPixelRatio = Math.min(window.devicePixelRatio || 1, 2)

  // 1. 正交等距相机：严格俯仰 50°、方位 45°（正值 near/far 确保 24-bit 深度缓冲与 GTAO 遮蔽精度）
  const camera = new THREE.OrthographicCamera(
    -BASE_FRUSTUM_HALF_H * aspect,
    BASE_FRUSTUM_HALF_H * aspect,
    BASE_FRUSTUM_HALF_H,
    -BASE_FRUSTUM_HALF_H,
    2.0,
    165.0,
  )
  const homeTarget = new THREE.Vector3(0, 0.4, 0)
  camera.position.copy(homeTarget).add(isometricOffset(CAMERA_DIST))
  camera.zoom = 1.0
  camera.lookAt(homeTarget)
  camera.updateProjectionMatrix()

  // 2. WebGL 渲染器（4096 PCFSoftShadowMap 真实投射阴影 + GTAO 环境光遮蔽 + ACES 色调映射）
  const renderer = new THREE.WebGLRenderer({
    antialias: true,
    alpha: false,
    powerPreference: 'high-performance',
  })
  renderer.setPixelRatio(initPixelRatio)
  renderer.setSize(initW, initH)
  renderer.shadowMap.enabled = true
  renderer.shadowMap.type = THREE.PCFSoftShadowMap
  renderer.toneMapping = THREE.ACESFilmicToneMapping
  renderer.toneMappingExposure = 0.96
  renderer.outputColorSpace = THREE.SRGBColorSpace
  renderer.domElement.style.display = 'block'
  renderer.domElement.style.width = '100%'
  renderer.domElement.style.height = '100%'
  container.appendChild(renderer.domElement)

  const lightingPipeline = createOfficeLightingPipeline(renderer, scene, camera)
  lightingPipeline.setSize(initW, initH, initPixelRatio)
  lightingPipeline.syncCamera()

  // 3. CSS2DRenderer 浮动房间信息卡与小人头顶状态气泡层
  const labelRenderer = new CSS2DRenderer()
  labelRenderer.setSize(initW, initH)
  labelRenderer.domElement.style.position = 'absolute'
  labelRenderer.domElement.style.inset = '0'
  labelRenderer.domElement.style.pointerEvents = 'none'
  labelRenderer.domElement.style.overflow = 'hidden'
  labelRenderer.domElement.style.zIndex = '2'
  container.appendChild(labelRenderer.domElement)

  // 4. OrbitControls
  const controls = new OrbitControls(camera, renderer.domElement)
  controls.target.copy(homeTarget)
  controls.enableDamping = true
  controls.dampingFactor = 0.08
  controls.enablePan = true
  controls.panSpeed = 0.75
  controls.rotateSpeed = 0.55
  controls.zoomSpeed = 0.85
  controls.minZoom = 0.42
  controls.maxZoom = 2.65
  controls.minPolarAngle = THREE.MathUtils.degToRad(24)
  controls.maxPolarAngle = THREE.MathUtils.degToRad(68)
  controls.update()

  // 5. 影棚级微缩模型真实 3D 光影（3.6:1 主补光比 + 4096 高清紧包软阴影，彻底根治环境光泛白无阴影）
  const hemiLight = new THREE.HemisphereLight('#fffdf8', '#b89a7c', 0.54)
  scene.add(hemiLight)

  const mainDirLight = new THREE.DirectionalLight('#fff1d6', 2.38)
  mainDirLight.position.set(-24, 34, 18)
  mainDirLight.castShadow = true
  mainDirLight.shadow.mapSize.set(4096, 4096)
  mainDirLight.shadow.camera.left = -26
  mainDirLight.shadow.camera.right = 26
  mainDirLight.shadow.camera.top = 26
  mainDirLight.shadow.camera.bottom = -26
  mainDirLight.shadow.camera.near = 4
  mainDirLight.shadow.camera.far = 115
  mainDirLight.shadow.bias = -0.00018
  mainDirLight.shadow.normalBias = 0.008
  mainDirLight.shadow.radius = 2.4
  scene.add(mainDirLight)
  scene.add(mainDirLight.target)

  const bounceDirLight = new THREE.DirectionalLight('#ffdcb8', 0.18)
  bounceDirLight.position.set(24, 18, -22)
  scene.add(bounceDirLight)

  // 6. 圆润微缩沙盘底座（随房间数量平滑伸缩）
  const sharedDisposables: Array<{ dispose: () => void }> = []
  const trackShared = <T extends { dispose: () => void }>(res: T): T => {
    sharedDisposables.push(res)
    return res
  }

  const baseMeadowMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#d4e2cd', roughness: 0.88, metalness: 0.01 }),
  )
  const basePlinthMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#f5ede1', roughness: 0.84, metalness: 0.02 }),
  )
  const baseRimMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#dfcbb2', roughness: 0.82, metalness: 0.03 }),
  )

  const baseGroup = new THREE.Group()
  const meadowSlab = new THREE.Mesh(
    trackShared(new RoundedBoxGeometry(1, 0.42, 1, 4, 0.18)),
    baseMeadowMat,
  )
  meadowSlab.position.y = -0.52
  meadowSlab.receiveShadow = true
  baseGroup.add(meadowSlab)

  const courtyardRim = new THREE.Mesh(
    trackShared(new RoundedBoxGeometry(1, 0.28, 1, 4, 0.12)),
    baseRimMat,
  )
  courtyardRim.position.y = -0.26
  courtyardRim.receiveShadow = true
  courtyardRim.castShadow = true
  baseGroup.add(courtyardRim)

  const courtyardTop = new THREE.Mesh(
    trackShared(new RoundedBoxGeometry(1, 0.18, 1, 4, 0.08)),
    basePlinthMat,
  )
  courtyardTop.position.y = -0.09
  courtyardTop.receiveShadow = true
  baseGroup.add(courtyardTop)
  scene.add(baseGroup)

  const contactTex = getContactShadowTexture()

  // 四角点缀多层簇绒圆润陶土树（带陶土花坛圈）
  const cornerTreeGroup = new THREE.Group()
  const treeTrunkGeo = trackShared(new THREE.CylinderGeometry(0.16, 0.26, 1.15, 12))
  const treePuffGeo = trackShared(new THREE.SphereGeometry(0.74, 16, 14))
  const treePlanterGeo = trackShared(new THREE.CylinderGeometry(0.58, 0.48, 0.24, 16))
  const treeTrunkMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#9c7354', roughness: 0.84, metalness: 0.02 }),
  )
  const treePlanterMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#e6cfc2', roughness: 0.82, metalness: 0.02 }),
  )
  const treeLeafMats = [
    trackShared(new THREE.MeshStandardMaterial({ color: '#84be8e', roughness: 0.82, metalness: 0.01 })),
    trackShared(new THREE.MeshStandardMaterial({ color: '#9fd096', roughness: 0.82, metalness: 0.01 })),
    trackShared(new THREE.MeshStandardMaterial({ color: '#74af85', roughness: 0.82, metalness: 0.01 })),
  ]
  const cornerTrees: THREE.Group[] = []
  for (let i = 0; i < 4; i += 1) {
    const t = new THREE.Group()
    const planter = new THREE.Mesh(treePlanterGeo, treePlanterMat)
    planter.position.y = 0.12
    planter.castShadow = true
    planter.receiveShadow = true
    t.add(planter)

    const trunk = new THREE.Mesh(treeTrunkGeo, treeTrunkMat)
    trunk.position.y = 0.58
    trunk.castShadow = true
    trunk.receiveShadow = true
    t.add(trunk)
    const p1 = new THREE.Mesh(treePuffGeo, treeLeafMats[i % 3]!)
    p1.position.set(0, 1.46, 0)
    p1.castShadow = true
    p1.receiveShadow = true
    t.add(p1)
    const p2 = new THREE.Mesh(treePuffGeo, treeLeafMats[(i + 1) % 3]!)
    p2.scale.setScalar(0.76)
    p2.position.set(0.42, 1.18, 0.28)
    p2.castShadow = true
    p2.receiveShadow = true
    t.add(p2)
    const p3 = new THREE.Mesh(treePuffGeo, treeLeafMats[(i + 2) % 3]!)
    p3.scale.setScalar(0.66)
    p3.position.set(-0.36, 1.14, -0.24)
    p3.castShadow = true
    p3.receiveShadow = true
    t.add(p3)
    if (contactTex) {
      const treeAo = new THREE.Mesh(
        trackShared(new THREE.PlaneGeometry(2.3, 2.3)),
        trackShared(
          new THREE.MeshBasicMaterial({
            map: contactTex,
            transparent: true,
            opacity: 0.74,
            depthWrite: false,
          }),
        ),
      )
      treeAo.rotation.x = -Math.PI / 2
      treeAo.position.y = 0.02
      treeAo.layers.set(OVERLAY_NO_AO_LAYER)
      t.add(treeAo)
    }
    cornerTrees.push(t)
    cornerTreeGroup.add(t)
  }
  scene.add(cornerTreeGroup)

  // 6b. 园区前庭微缩景观广场：实时走针复古陶土钟楼 + 涌泉水景池 + 暖光街灯 + 休闲木长椅
  const plazaGroup = new THREE.Group()
  const clockTowerMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#fbf3e6', roughness: 0.8, metalness: 0.02 }),
  )
  const clockRoofMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#7ab8ad', roughness: 0.76, metalness: 0.04 }),
  )
  const brassGoldMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#e9b95b', roughness: 0.45, metalness: 0.35 }),
  )
  const clockFaceMat = trackShared(
    new THREE.MeshStandardMaterial({
      color: '#ffffff',
      emissive: '#fff3d1',
      emissiveIntensity: 0.15,
      roughness: 0.5,
    }),
  )
  const lampBulbMat = trackShared(
    new THREE.MeshStandardMaterial({
      color: '#fff4d2',
      emissive: '#ffb84d',
      emissiveIntensity: 0.25,
      roughness: 0.3,
    }),
  )
  const lampPostMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#4a5568', roughness: 0.72, metalness: 0.18 }),
  )
  const waterMat = trackShared(
    new THREE.MeshStandardMaterial({
      color: '#67d4e0',
      roughness: 0.22,
      metalness: 0.08,
      transparent: true,
      opacity: 0.88,
    }),
  )

  // 复古陶土钟楼（位于前庭左侧步道旁，指针随真实系统时间转动）
  const clockTower = new THREE.Group()
  clockTower.position.set(-4.2, 0, 0)
  const towerPlinth = new THREE.Mesh(
    trackShared(new RoundedBoxGeometry(1.55, 0.36, 1.55, 4, 0.1)),
    baseRimMat,
  )
  towerPlinth.position.y = 0.18
  towerPlinth.castShadow = true
  towerPlinth.receiveShadow = true
  clockTower.add(towerPlinth)

  const towerShaft = new THREE.Mesh(
    trackShared(new RoundedBoxGeometry(1.16, 2.35, 1.16, 4, 0.14)),
    clockTowerMat,
  )
  towerShaft.position.y = 1.48
  towerShaft.castShadow = true
  towerShaft.receiveShadow = true
  clockTower.add(towerShaft)

  const towerRoof = new THREE.Mesh(
    trackShared(new THREE.ConeGeometry(0.98, 1.05, 4)),
    clockRoofMat,
  )
  towerRoof.position.y = 3.12
  towerRoof.rotation.y = Math.PI / 4
  towerRoof.castShadow = true
  clockTower.add(towerRoof)

  const towerFinial = new THREE.Mesh(
    trackShared(new THREE.SphereGeometry(0.14, 12, 12)),
    brassGoldMat,
  )
  towerFinial.position.y = 3.68
  clockTower.add(towerFinial)

  // 双面表盘（+Z 与 +X 朝向正交相机，任何角度清晰可见）
  const hourHandPivots: THREE.Group[] = []
  const minuteHandPivots: THREE.Group[] = []
  const dialConfigs: Array<{ pos: [number, number, number]; rotY: number }> = [
    { pos: [0, 2.02, 0.59], rotY: 0 },
    { pos: [0.59, 2.02, 0], rotY: Math.PI / 2 },
  ]
  const handDarkMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#2b2d42', roughness: 0.5 }),
  )
  for (const dc of dialConfigs) {
    const dialHolder = new THREE.Group()
    dialHolder.position.set(dc.pos[0], dc.pos[1], dc.pos[2])
    dialHolder.rotation.y = dc.rotY

    const bezel = new THREE.Mesh(
      trackShared(new THREE.TorusGeometry(0.36, 0.045, 10, 24)),
      brassGoldMat,
    )
    dialHolder.add(bezel)

    const face = new THREE.Mesh(
      trackShared(new THREE.CylinderGeometry(0.34, 0.34, 0.04, 24)),
      clockFaceMat,
    )
    face.rotation.x = Math.PI / 2
    dialHolder.add(face)

    const hPivot = new THREE.Group()
    hPivot.position.z = 0.035
    const hBar = new THREE.Mesh(
      trackShared(new RoundedBoxGeometry(0.045, 0.19, 0.025, 2, 0.01)),
      handDarkMat,
    )
    hBar.position.y = 0.075
    hPivot.add(hBar)
    dialHolder.add(hPivot)
    hourHandPivots.push(hPivot)

    const mPivot = new THREE.Group()
    mPivot.position.z = 0.048
    const mBar = new THREE.Mesh(
      trackShared(new RoundedBoxGeometry(0.032, 0.26, 0.02, 2, 0.01)),
      brassGoldMat,
    )
    mBar.position.y = 0.11
    mPivot.add(mBar)
    dialHolder.add(mPivot)
    minuteHandPivots.push(mPivot)

    clockTower.add(dialHolder)
  }
  plazaGroup.add(clockTower)

  // 庭院涌泉水景池（位于前庭中央）
  const fountainGroup = new THREE.Group()
  fountainGroup.position.set(0, 0, 0.15)
  const fountainBasin = new THREE.Mesh(
    trackShared(new THREE.CylinderGeometry(1.38, 1.48, 0.34, 24)),
    clockTowerMat,
  )
  fountainBasin.position.y = 0.17
  fountainBasin.castShadow = true
  fountainBasin.receiveShadow = true
  fountainGroup.add(fountainBasin)

  const fountainWater = new THREE.Mesh(
    trackShared(new THREE.CylinderGeometry(1.22, 1.22, 0.08, 24)),
    waterMat,
  )
  fountainWater.position.y = 0.31
  fountainGroup.add(fountainWater)

  const fountainPillar = new THREE.Mesh(
    trackShared(new THREE.CylinderGeometry(0.22, 0.32, 0.68, 16)),
    clockTowerMat,
  )
  fountainPillar.position.y = 0.44
  fountainPillar.castShadow = true
  fountainGroup.add(fountainPillar)

  const fountainCrest = new THREE.Mesh(
    trackShared(new THREE.SphereGeometry(0.24, 14, 12)),
    waterMat,
  )
  fountainCrest.position.y = 0.88
  fountainGroup.add(fountainCrest)
  plazaGroup.add(fountainGroup)

  // 前庭休闲原木长椅 + 双侧复古暖黄街灯
  const benchWoodMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#d9a97c', roughness: 0.78, metalness: 0.03 }),
  )
  const plazaBench = new THREE.Group()
  plazaBench.position.set(3.8, 0, 0.1)
  const benchSeat = new THREE.Mesh(
    trackShared(new RoundedBoxGeometry(1.75, 0.12, 0.56, 3, 0.04)),
    benchWoodMat,
  )
  benchSeat.position.y = 0.36
  benchSeat.castShadow = true
  plazaBench.add(benchSeat)
  const benchBack = new THREE.Mesh(
    trackShared(new RoundedBoxGeometry(1.75, 0.34, 0.1, 3, 0.04)),
    benchWoodMat,
  )
  benchBack.position.set(0, 0.58, -0.22)
  benchBack.castShadow = true
  plazaBench.add(benchBack)
  plazaGroup.add(plazaBench)

  const streetLights: THREE.PointLight[] = []
  for (const lx of [-2.2, 2.2]) {
    const lamp = new THREE.Group()
    lamp.position.set(lx, 0, 0.45)
    const pole = new THREE.Mesh(
      trackShared(new THREE.CylinderGeometry(0.055, 0.085, 2.15, 10)),
      lampPostMat,
    )
    pole.position.y = 1.07
    pole.castShadow = true
    lamp.add(pole)
    const globe = new THREE.Mesh(
      trackShared(new THREE.SphereGeometry(0.2, 14, 12)),
      lampBulbMat,
    )
    globe.position.y = 2.22
    lamp.add(globe)
    const pt = new THREE.PointLight('#ffb74d', 0, 11, 1.6)
    pt.position.set(0, 2.2, 0)
    lamp.add(pt)
    streetLights.push(pt)
    plazaGroup.add(lamp)
  }
  scene.add(plazaGroup)

  // 6c. 实时 3D 天气粒子系统（晴空浮尘 / 微风花瓣 / 细雨雨丝 / 瑞雪雪绒，运行于 OVERLAY_NO_AO_LAYER）
  const WEATHER_COUNT = 220
  const weatherParticleGeo = trackShared(new THREE.SphereGeometry(1, 8, 8))
  const weatherParticleMat = trackShared(
    new THREE.MeshBasicMaterial({
      color: '#fff8dc',
      transparent: true,
      opacity: 0.55,
      depthWrite: false,
    }),
  )
  const weatherInst = trackShared(
    new THREE.InstancedMesh(weatherParticleGeo, weatherParticleMat, WEATHER_COUNT),
  )
  weatherInst.layers.set(OVERLAY_NO_AO_LAYER)
  weatherInst.frustumCulled = false
  const weatherSeeds = Array.from({ length: WEATHER_COUNT }, (_, i) => ({
    ox: ((hashString(`wx-${i}`) % 1000) / 1000 - 0.5) * 38,
    oy: ((hashString(`wy-${i}`) % 1000) / 1000) * 16 + 0.5,
    oz: ((hashString(`wz-${i}`) % 1000) / 1000 - 0.5) * 34,
    phase: ((hashString(`wp-${i}`) % 628) / 100),
    speed: 0.75 + ((hashString(`ws-${i}`) % 50) / 100),
  }))
  scene.add(weatherInst)

  let targetPlinthSize = new THREE.Vector2(22, 19)
  const currentPlinthSize = new THREE.Vector2(22, 19)
  const targetPlinthCenter = new THREE.Vector2(0, 0)
  const currentPlinthCenter = new THREE.Vector2(0, 0)
  let hasInitialFramed = false

  // 圆角共享精细微缩家具几何（四腿原木桌、支架亮屏显示器、键鼠、马克杯、五星转椅、多簇绿植）
  const sharedDeskTopGeo = trackShared(new RoundedBoxGeometry(1.76, 0.1, 0.9, 4, 0.045))
  const sharedDeskLegGeo = trackShared(new THREE.CylinderGeometry(0.048, 0.036, 0.68, 10))
  const sharedMonitorGeo = trackShared(new RoundedBoxGeometry(0.86, 0.5, 0.065, 3, 0.03))
  const sharedScreenFaceGeo = trackShared(new THREE.PlaneGeometry(0.76, 0.4))
  const sharedMonitorNeckGeo = trackShared(new RoundedBoxGeometry(0.09, 0.2, 0.07, 2, 0.02))
  const sharedKeyboardGeo = trackShared(new RoundedBoxGeometry(0.46, 0.026, 0.17, 2, 0.01))
  const sharedMugGeo = trackShared(new THREE.CylinderGeometry(0.062, 0.054, 0.13, 12))
  const sharedChairSeatGeo = trackShared(new THREE.CylinderGeometry(0.33, 0.3, 0.11, 16))
  const sharedChairStemGeo = trackShared(new THREE.CylinderGeometry(0.045, 0.045, 0.34, 10))
  const sharedChairBaseGeo = trackShared(new THREE.CylinderGeometry(0.26, 0.28, 0.04, 14))
  const sharedChairBackGeo = trackShared(new RoundedBoxGeometry(0.52, 0.36, 0.1, 3, 0.045))
  const sharedPotGeo = trackShared(new THREE.CylinderGeometry(0.29, 0.21, 0.38, 14))
  const sharedPlantBushGeo = trackShared(new THREE.SphereGeometry(0.34, 14, 12))

  const sharedDeskWoodMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#e3bf93', roughness: 0.76, metalness: 0.03 }),
  )
  const sharedDarkOakMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#b58456', roughness: 0.78, metalness: 0.04 }),
  )
  const sharedCreamLegMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#f6efe4', roughness: 0.82, metalness: 0.03 }),
  )
  const sharedMonitorMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#334155', roughness: 0.68, metalness: 0.12 }),
  )
  const sharedKeyboardMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#f8fafc', roughness: 0.65, metalness: 0.04 }),
  )
  const sharedMugMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#fde68a', roughness: 0.55, metalness: 0.05 }),
  )
  const sharedTerracottaPotMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#df8a6b', roughness: 0.8, metalness: 0.02 }),
  )
  const sharedPlantLeafMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#6cb482', roughness: 0.8, metalness: 0.01 }),
  )
  const sharedWallCreamMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#fcf7ee', roughness: 0.82, metalness: 0.02 }),
  )

  // 盲盒级精致圆润小人共享几何（领口、工牌、耳朵、手掌、双色圆头鞋、配饰）
  const charTorsoGeo = trackShared(new THREE.CapsuleGeometry(0.22, 0.27, 10, 16))
  const charCollarGeo = trackShared(new THREE.TorusGeometry(0.155, 0.038, 8, 20))
  const charBadgeGeo = trackShared(new RoundedBoxGeometry(0.09, 0.12, 0.025, 2, 0.01))
  const charHeadGeo = trackShared(new THREE.SphereGeometry(0.255, 18, 16))
  const charEarGeo = trackShared(new THREE.SphereGeometry(0.058, 10, 10))
  const charHairGeo = trackShared(new THREE.SphereGeometry(0.268, 16, 14, 0, Math.PI * 2, 0, Math.PI * 0.58))
  const charBangsGeo = trackShared(new THREE.CapsuleGeometry(0.068, 0.22, 6, 12))
  const charEyeGeo = trackShared(new THREE.SphereGeometry(0.034, 10, 10))
  const charBlushGeo = trackShared(new THREE.SphereGeometry(0.044, 8, 8))
  const charArmGeo = trackShared(new THREE.CapsuleGeometry(0.068, 0.19, 8, 12))
  const charHandGeo = trackShared(new THREE.SphereGeometry(0.064, 10, 10))
  const charLegGeo = trackShared(new THREE.CapsuleGeometry(0.078, 0.17, 8, 12))
  const charShoeGeo = trackShared(new RoundedBoxGeometry(0.15, 0.09, 0.22, 3, 0.04))
  const charShadowGeo = trackShared(new THREE.PlaneGeometry(1.22, 1.22))
  const charRingGeo = trackShared(new THREE.RingGeometry(0.48, 0.64, 32))
  const aiHaloRingGeo = trackShared(new THREE.TorusGeometry(0.48, 0.032, 8, 36))
  const aiOuterHaloGeo = trackShared(new THREE.TorusGeometry(0.62, 0.018, 8, 36))
  const aiVisorGeo = trackShared(new RoundedBoxGeometry(0.38, 0.17, 0.15, 3, 0.055))
  const aiCoreGeo = trackShared(new THREE.CylinderGeometry(0.075, 0.075, 0.04, 16))
  const aiAntennaStemGeo = trackShared(new THREE.CylinderGeometry(0.022, 0.028, 0.18, 8))
  const aiAntennaOrbGeo = trackShared(new THREE.SphereGeometry(0.062, 12, 12))

  const charWhiteMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#ffffff', roughness: 0.65, metalness: 0.02 }),
  )
  const charShoeMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#475569', roughness: 0.72, metalness: 0.04 }),
  )

  const charEyeMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#2b2523', roughness: 0.4, metalness: 0.05 }),
  )
  const charBlushMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#f4979c', roughness: 0.85, metalness: 0 }),
  )
  const charPantsMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#64748b', roughness: 0.86, metalness: 0.02 }),
  )
  const charShadowMat = trackShared(
    new THREE.MeshBasicMaterial({
      map: contactTex ?? null,
      color: contactTex ? '#ffffff' : '#3b2b1d',
      transparent: true,
      opacity: contactTex ? 0.65 : 0.18,
      depthWrite: false,
    }),
  )

  const roomActors = new Map<string, RoomActor>()
  const employeeActors = new Map<string, EmployeeActor>()

  let currentSelection: SimSelection = null
  let hoveredPick: IsometricPickEvent | null = null
  let matchedDeptIds = new Set<string>()
  let matchedEmployeeIds = new Set<string>()
  let searchActive = false

  // 相机平滑推拉动画状态
  let desiredZoom = 1.0
  let desiredTarget = homeTarget.clone()
  let cameraAutoFraming = true

  function updateRoomCardDOM(el: HTMLDivElement, dept: SimDepartmentView, highlighted: boolean): void {
    el.className = `iso-room-card${highlighted ? ' is-highlighted' : ''}`
    const dotColor = dept.color
    const statusClass = `is-${dept.loadStatus}`
    const aiPill =
      dept.aiCount > 0 ? `<span class="iso-room-card__ai">🤖 ${dept.aiCount}</span>` : ''
    el.innerHTML = `
      <span class="iso-room-card__dot" style="background:${dotColor}"></span>
      <span class="iso-room-card__name"></span>
      <span class="iso-room-card__ratio">${dept.humanCount}/${dept.capacity}</span>
      ${aiPill}
      <span class="iso-room-card__badge ${statusClass}">${dept.loadLabel}</span>
    `
    const nameNode = el.querySelector('.iso-room-card__name')
    if (nameNode) nameNode.textContent = dept.name
  }

  function updateEmployeeBubbleDOM(
    el: HTMLDivElement,
    emp: SimEmployee,
    highlighted: boolean,
    compact = false,
  ): void {
    const meta = EMPLOYEE_STATUS_META[emp.status]
    const aiClass = emp.isAI ? ' is-ai-emp' : ''
    const compactClass = compact && !highlighted ? ' is-compact' : ''
    el.className = `iso-emp-bubble is-${emp.status}${aiClass}${highlighted ? ' is-highlighted' : ''}${compactClass}`
    const icon = emp.isAI ? '🤖' : meta.badge
    const stateText = emp.isAI ? (emp.screenBadge || 'AI 待命') : meta.label
    el.innerHTML = `
      <span class="iso-emp-bubble__icon">${icon}</span>
      <span class="iso-emp-bubble__name"></span>
      <span class="iso-emp-bubble__state">${stateText}</span>
    `
    const nameNode = el.querySelector('.iso-emp-bubble__name')
    if (nameNode) nameNode.textContent = emp.name
  }

  function createRoomActor(dept: SimDepartmentView): RoomActor {
    const disposables: Array<{ dispose: () => void }> = []
    const track = <T extends { dispose: () => void }>(res: T): T => {
      disposables.push(res)
      return res
    }

    const group = new THREE.Group()
    group.position.set(dept.x, 0, dept.z)
    group.scale.setScalar(0.02)

    const w = SIM_ROOM_WIDTH
    const d = SIM_ROOM_DEPTH
    const wallH = 2.65
    const wallT = 0.36

    // 房间底部接触阴影（放入 OVERLAY_NO_AO_LAYER 跳过深度法线通道）
    if (contactTex) {
      const roomAo = new THREE.Mesh(
        track(new THREE.PlaneGeometry(w + 2.2, d + 2.2)),
        track(
          new THREE.MeshBasicMaterial({
            map: contactTex,
            transparent: true,
            opacity: 0.78,
            depthWrite: false,
          }),
        ),
      )
      roomAo.rotation.x = -Math.PI / 2
      roomAo.position.y = 0.008
      roomAo.layers.set(OVERLAY_NO_AO_LAYER)
      group.add(roomAo)
    }

    // 圆角奶油陶土地台 + 彩色马卡龙软绒地毯
    const slab = new THREE.Mesh(
      track(new RoundedBoxGeometry(w, 0.16, d, 4, 0.08)),
      sharedWallCreamMat,
    )
    slab.position.y = 0.08
    slab.receiveShadow = true
    slab.castShadow = true
    group.add(slab)

    const carpetMat = track(
      new THREE.MeshStandardMaterial({
        color: dept.color,
        roughness: 0.86,
        metalness: 0.01,
      }),
    )
    const carpet = new THREE.Mesh(
      track(new RoundedBoxGeometry(w - 0.9, 0.06, d - 0.9, 4, 0.05)),
      carpetMat,
    )
    carpet.position.y = 0.17
    carpet.receiveShadow = true
    group.add(carpet)

    // 等距剖切墙体：高圆角奶油墙 + 室内原木踢脚线 + 彩色顶冠压条 + 通透格窗
    const trimMat = track(
      new THREE.MeshStandardMaterial({
        color: new THREE.Color(dept.color).lerp(new THREE.Color('#ffffff'), 0.1),
        roughness: 0.74,
        metalness: 0.04,
      }),
    )
    const windowGlassMat = track(
      new THREE.MeshStandardMaterial({
        color: '#cfe9f7',
        emissive: '#ffd89c',
        emissiveIntensity: nightMode ? 0.45 : 0.06,
        roughness: 0.22,
        metalness: 0.1,
      }),
    )

    const backWallZ = new THREE.Mesh(
      track(new RoundedBoxGeometry(w, wallH, wallT, 4, 0.12)),
      sharedWallCreamMat,
    )
    backWallZ.position.set(0, wallH / 2 + 0.08, -d / 2 + wallT / 2)
    backWallZ.castShadow = true
    backWallZ.receiveShadow = true
    group.add(backWallZ)

    const backTrimZ = new THREE.Mesh(
      track(new RoundedBoxGeometry(w + 0.08, 0.15, wallT + 0.08, 3, 0.06)),
      trimMat,
    )
    backTrimZ.position.set(0, wallH + 0.12, -d / 2 + wallT / 2)
    backTrimZ.castShadow = true
    backTrimZ.receiveShadow = true
    group.add(backTrimZ)

    // 室内原木踢脚线 + 中央织物分区地毯
    const baseboardZ = new THREE.Mesh(
      track(new RoundedBoxGeometry(w - 0.5, 0.14, 0.08, 2, 0.02)),
      sharedDarkOakMat,
    )
    baseboardZ.position.set(0, 0.26, -d / 2 + wallT + 0.03)
    group.add(baseboardZ)

    const backWallX = new THREE.Mesh(
      track(new RoundedBoxGeometry(wallT, wallH, d, 4, 0.12)),
      sharedWallCreamMat,
    )
    backWallX.position.set(-w / 2 + wallT / 2, wallH / 2 + 0.08, 0)
    backWallX.castShadow = true
    backWallX.receiveShadow = true
    group.add(backWallX)

    const backTrimX = new THREE.Mesh(
      track(new RoundedBoxGeometry(wallT + 0.08, 0.15, d + 0.08, 3, 0.06)),
      trimMat,
    )
    backTrimX.position.set(-w / 2 + wallT / 2, wallH + 0.12, 0)
    backTrimX.castShadow = true
    backTrimX.receiveShadow = true
    group.add(backTrimX)

    const baseboardX = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.08, 0.14, d - 0.5, 2, 0.02)),
      sharedDarkOakMat,
    )
    baseboardX.position.set(-w / 2 + wallT + 0.03, 0.26, 0)
    group.add(baseboardX)

    // 左墙原木格窗（带十字窗棂与窗台，夜晚透出柔暖灯光）
    const winFrame = new THREE.Group()
    winFrame.position.set(-w / 2 + wallT + 0.03, 1.56, -1.55)
    const winBorder = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.08, 1.18, 2.35, 3, 0.03)),
      sharedDarkOakMat,
    )
    winBorder.castShadow = true
    winFrame.add(winBorder)
    const winPane = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.095, 0.96, 2.1, 2, 0.02)),
      windowGlassMat,
    )
    winFrame.add(winPane)
    const winMullion = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.11, 1.02, 0.07, 2, 0.01)),
      sharedWallCreamMat,
    )
    winFrame.add(winMullion)
    group.add(winFrame)

    // 后墙原木边框项目看板 + 6 张彩色便利贴磁贴
    const boardGroup = new THREE.Group()
    boardGroup.position.set(1.35, 1.56, -d / 2 + wallT + 0.05)
    const boardFrame = new THREE.Mesh(
      track(new RoundedBoxGeometry(2.86, 1.26, 0.07, 3, 0.03)),
      sharedDeskWoodMat,
    )
    boardFrame.castShadow = true
    boardGroup.add(boardFrame)
    const board = new THREE.Mesh(
      track(new RoundedBoxGeometry(2.66, 1.08, 0.085, 3, 0.03)),
      track(new THREE.MeshStandardMaterial({ color: '#ffffff', roughness: 0.55, metalness: 0.02 })),
    )
    boardGroup.add(board)
    const stickyColors = ['#fde047', '#fda4af', '#93c5fd', '#86efac', '#c4b5fd', '#fdba74']
    stickyColors.forEach((sc, si) => {
      const note = new THREE.Mesh(
        track(new RoundedBoxGeometry(0.32, 0.28, 0.02, 2, 0.01)),
        track(new THREE.MeshStandardMaterial({ color: sc, roughness: 0.7 })),
      )
      const col = si % 3
      const row = Math.floor(si / 3)
      note.position.set(-0.68 + col * 0.68, 0.18 - row * 0.38, 0.05)
      note.rotation.z = ((si % 2 === 0 ? 1 : -1) * 0.06)
      boardGroup.add(note)
    })
    group.add(boardGroup)

    // 前侧(+Z)开门低护栏与原木迎宾踏垫
    const doorGap = 3.1
    const wingW = (w - doorGap) / 2
    const frontWingGeo = track(new RoundedBoxGeometry(wingW, 0.44, 0.3, 3, 0.1))
    for (const dir of [-1, 1]) {
      const wing = new THREE.Mesh(frontWingGeo, sharedWallCreamMat)
      wing.position.set(dir * (doorGap / 2 + wingW / 2), 0.3, d / 2 - 0.15)
      wing.castShadow = true
      wing.receiveShadow = true
      group.add(wing)
    }
    const welcomeMat = new THREE.Mesh(
      track(new RoundedBoxGeometry(2.4, 0.045, 0.86, 3, 0.02)),
      sharedDarkOakMat,
    )
    welcomeMat.position.set(0, 0.195, d / 2 - 0.55)
    welcomeMat.receiveShadow = true
    group.add(welcomeMat)

    const rightCurb = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.3, 0.44, d - 0.6, 3, 0.1)),
      sharedWallCreamMat,
    )
    rightCurb.position.set(w / 2 - 0.15, 0.3, 0)
    rightCurb.castShadow = true
    rightCurb.receiveShadow = true
    group.add(rightCurb)

    // 工位织物内毯（衬托 6 套微缩工位层次感）
    const innerRug = new THREE.Mesh(
      track(new RoundedBoxGeometry(8.8, 0.03, 5.6, 4, 0.04)),
      track(
        new THREE.MeshStandardMaterial({
          color: new THREE.Color(dept.color).lerp(new THREE.Color('#fffdf9'), 0.42),
          roughness: 0.9,
          metalness: 0,
        }),
      ),
    )
    innerRug.position.set(0, 0.2, -0.78)
    innerRug.receiveShadow = true
    group.add(innerRug)

    // InstancedMesh 精细工位组（四腿圆角桌 + 亮屏显示器 + 支架 + 迷你键盘 + 马克杯 + 五星转椅）
    const deskOffsets = ROOM_DESK_SLOTS
    const deskCount = deskOffsets.length
    const deskTopInst = track(new THREE.InstancedMesh(sharedDeskTopGeo, sharedDeskWoodMat, deskCount))
    const deskLegInst = track(new THREE.InstancedMesh(sharedDeskLegGeo, sharedCreamLegMat, deskCount * 4))
    const monitorInst = track(new THREE.InstancedMesh(sharedMonitorGeo, sharedMonitorMat, deskCount))
    const neckInst = track(new THREE.InstancedMesh(sharedMonitorNeckGeo, sharedCreamLegMat, deskCount))
    const screenGlowMat = track(
      new THREE.MeshStandardMaterial({
        color: new THREE.Color(dept.color).lerp(new THREE.Color('#e0f2fe'), 0.55),
        emissive: new THREE.Color(dept.color).lerp(new THREE.Color('#38bdf8'), 0.45),
        emissiveIntensity: 0.32,
        roughness: 0.35,
      }),
    )
    const screenInst = track(new THREE.InstancedMesh(sharedScreenFaceGeo, screenGlowMat, deskCount))
    const kbdInst = track(new THREE.InstancedMesh(sharedKeyboardGeo, sharedKeyboardMat, deskCount))
    const mugInst = track(new THREE.InstancedMesh(sharedMugGeo, sharedMugMat, deskCount))

    const chairMat = track(
      new THREE.MeshStandardMaterial({
        color: new THREE.Color(dept.color).lerp(new THREE.Color('#ffffff'), 0.18),
        roughness: 0.78,
        metalness: 0.02,
      }),
    )
    const chairSeatInst = track(new THREE.InstancedMesh(sharedChairSeatGeo, chairMat, deskCount))
    const chairStemInst = track(new THREE.InstancedMesh(sharedChairStemGeo, sharedMonitorMat, deskCount))
    const chairBaseInst = track(new THREE.InstancedMesh(sharedChairBaseGeo, sharedMonitorMat, deskCount))
    const chairBackInst = track(new THREE.InstancedMesh(sharedChairBackGeo, chairMat, deskCount))

    const dummy = new THREE.Object3D()
    const legLocalOffsets: ReadonlyArray<[number, number]> = [
      [-0.72, -0.32],
      [0.72, -0.32],
      [-0.72, 0.32],
      [0.72, 0.32],
    ]
    deskOffsets.forEach(([dx, dz], i) => {
      dummy.position.set(dx, 0.76, dz)
      dummy.rotation.set(0, 0, 0)
      dummy.scale.setScalar(1)
      dummy.updateMatrix()
      deskTopInst.setMatrixAt(i, dummy.matrix)

      legLocalOffsets.forEach(([lx, lz], li) => {
        dummy.position.set(dx + lx, 0.42, dz + lz)
        dummy.rotation.set(0, 0, 0)
        dummy.updateMatrix()
        deskLegInst.setMatrixAt(i * 4 + li, dummy.matrix)
      })

      dummy.position.set(dx, 1.12, dz - 0.24)
      dummy.rotation.set(0, 0, 0)
      dummy.updateMatrix()
      monitorInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 1.12, dz - 0.204)
      dummy.rotation.set(0, 0, 0)
      dummy.updateMatrix()
      screenInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 0.88, dz - 0.25)
      dummy.updateMatrix()
      neckInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx - 0.05, 0.825, dz + 0.14)
      dummy.updateMatrix()
      kbdInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx + 0.56, 0.87, dz + 0.12)
      dummy.updateMatrix()
      mugInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 0.5, dz + 0.82)
      dummy.rotation.set(0, 0, 0)
      dummy.updateMatrix()
      chairSeatInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 0.34, dz + 0.82)
      dummy.updateMatrix()
      chairStemInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 0.19, dz + 0.82)
      dummy.updateMatrix()
      chairBaseInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 0.72, dz + 1.05)
      dummy.updateMatrix()
      chairBackInst.setMatrixAt(i, dummy.matrix)
    })

    for (const inst of [
      deskTopInst,
      deskLegInst,
      monitorInst,
      screenInst,
      neckInst,
      kbdInst,
      mugInst,
      chairSeatInst,
      chairStemInst,
      chairBaseInst,
      chairBackInst,
    ]) {
      inst.instanceMatrix.needsUpdate = true
      inst.castShadow = true
      inst.receiveShadow = true
      group.add(inst)
    }

    // InstancedMesh 多簇圆润陶土盆栽（3 株角落点缀，每盆双层错落叶片）
    const plantOffsets: Array<[number, number]> = [
      [-w / 2 + 0.95, -d / 2 + 0.95],
      [w / 2 - 0.95, -d / 2 + 0.95],
      [-w / 2 + 0.95, d / 2 - 1.05],
    ]
    const potInst = track(new THREE.InstancedMesh(sharedPotGeo, sharedTerracottaPotMat, plantOffsets.length))
    const bushInst = track(new THREE.InstancedMesh(sharedPlantBushGeo, sharedPlantLeafMat, plantOffsets.length * 2))
    plantOffsets.forEach(([px, pz], idx) => {
      dummy.rotation.set(0, 0, 0)
      dummy.scale.setScalar(1)
      dummy.position.set(px, 0.36, pz)
      dummy.updateMatrix()
      potInst.setMatrixAt(idx, dummy.matrix)

      dummy.position.set(px - 0.08, 0.78, pz)
      dummy.scale.set(1.05, 1.2, 1.05)
      dummy.updateMatrix()
      bushInst.setMatrixAt(idx * 2, dummy.matrix)

      dummy.position.set(px + 0.18, 0.68, pz + 0.12)
      dummy.scale.set(0.78, 0.92, 0.78)
      dummy.updateMatrix()
      bushInst.setMatrixAt(idx * 2 + 1, dummy.matrix)
    })
    potInst.instanceMatrix.needsUpdate = true
    bushInst.instanceMatrix.needsUpdate = true
    potInst.castShadow = true
    potInst.receiveShadow = true
    bushInst.castShadow = true
    bushInst.receiveShadow = true
    group.add(potInst)
    group.add(bushInst)

    // 家具底部真实接地接触阴影垫（InstancedMesh 合批）
    if (contactTex) {
      const furnAoGeo = track(new THREE.PlaneGeometry(1, 1))
      const furnAoMat = track(
        new THREE.MeshBasicMaterial({
          map: contactTex,
          transparent: true,
          opacity: 0.7,
          depthWrite: false,
        }),
      )
      const furnAoSpots: Array<[number, number, number, number]> = [
        ...deskOffsets.map(([dx, dz]): [number, number, number, number] => [dx, dz + 0.2, 2.35, 2.0]),
        ...plantOffsets.map(([px, pz]): [number, number, number, number] => [px, pz, 1.1, 1.1]),
        [w / 2 - 1.65, d / 2 - 1.65, 2.1, 2.1],
        [-2.75, -d / 2 + 0.72, 2.55, 1.0],
        [-w / 2 + 0.92, 1.15, 1.35, 2.65],
      ]
      const furnAoInst = track(new THREE.InstancedMesh(furnAoGeo, furnAoMat, furnAoSpots.length))
      furnAoInst.layers.set(OVERLAY_NO_AO_LAYER)
      furnAoSpots.forEach(([ax, az, sx, sz], idx) => {
        dummy.position.set(ax, 0.205, az)
        dummy.rotation.set(-Math.PI / 2, 0, 0)
        dummy.scale.set(sx, sz, 1)
        dummy.updateMatrix()
        furnAoInst.setMatrixAt(idx, dummy.matrix)
      })
      furnAoInst.instanceMatrix.needsUpdate = true
      group.add(furnAoInst)
    }

    // 分层缕空彩色陶土书柜（告别光秃秃木块：含背板、三层隔板、10 本彩色书脊与顶部奖杯）
    const shelfGroup = new THREE.Group()
    shelfGroup.position.set(-2.75, 0.18, -d / 2 + 0.66)
    const shelfBack = new THREE.Mesh(
      track(new RoundedBoxGeometry(2.15, 1.62, 0.1, 3, 0.03)),
      sharedDarkOakMat,
    )
    shelfBack.position.set(0, 0.81, -0.18)
    shelfBack.castShadow = true
    shelfGroup.add(shelfBack)
    for (const side of [-1.0, 1.0]) {
      const stile = new THREE.Mesh(
        track(new RoundedBoxGeometry(0.12, 1.62, 0.44, 3, 0.03)),
        sharedDeskWoodMat,
      )
      stile.position.set(side, 0.81, 0)
      stile.castShadow = true
      shelfGroup.add(stile)
    }
    for (const sy of [0.08, 0.58, 1.08, 1.58]) {
      const plank = new THREE.Mesh(
        track(new RoundedBoxGeometry(2.15, 0.08, 0.44, 3, 0.02)),
        sharedDeskWoodMat,
      )
      plank.position.set(0, sy, 0)
      plank.castShadow = true
      shelfGroup.add(plank)
    }
    const bookGeo = track(new RoundedBoxGeometry(0.11, 0.34, 0.28, 2, 0.02))
    for (let bi = 0; bi < 10; bi += 1) {
      const book = new THREE.Mesh(
        bookGeo,
        track(
          new THREE.MeshStandardMaterial({
            color: BOOK_SPINE_PALETTE[bi % BOOK_SPINE_PALETTE.length]!,
            roughness: 0.72,
          }),
        ),
      )
      const tier = bi < 5 ? 0.31 : 0.81
      const col = bi % 5
      book.position.set(-0.72 + col * 0.34, tier, 0.02)
      if (bi === 4 || bi === 9) book.rotation.z = 0.22
      book.castShadow = true
      shelfGroup.add(book)
    }
    const trophyCup = new THREE.Mesh(
      track(new THREE.CylinderGeometry(0.12, 0.07, 0.24, 12)),
      brassGoldMat,
    )
    trophyCup.position.set(0.35, 1.74, 0)
    trophyCup.castShadow = true
    shelfGroup.add(trophyCup)
    group.add(shelfGroup)

    // 靠左墙圆润双人沙发（含扶手、靠背与双色抱枕）+ 水吧饮水机
    const couchGroup = new THREE.Group()
    couchGroup.position.set(-w / 2 + 0.92, 0.18, 1.15)
    const couchSeat = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.84, 0.34, 2.25, 4, 0.12)),
      chairMat,
    )
    couchSeat.position.y = 0.17
    couchSeat.castShadow = true
    couchSeat.receiveShadow = true
    couchGroup.add(couchSeat)
    const couchBack = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.24, 0.66, 2.25, 4, 0.1)),
      chairMat,
    )
    couchBack.position.set(-0.3, 0.42, 0)
    couchBack.castShadow = true
    couchGroup.add(couchBack)
    for (const pz of [-0.62, 0.62]) {
      const pillow = new THREE.Mesh(
        track(new RoundedBoxGeometry(0.18, 0.28, 0.42, 3, 0.06)),
        sharedMugMat,
      )
      pillow.position.set(-0.1, 0.44, pz)
      pillow.rotation.z = -0.2
      couchGroup.add(pillow)
    }
    group.add(couchGroup)

    // 角落能量水吧机（奶油机身 + 冰蓝纯净水桶）
    const coolerGroup = new THREE.Group()
    coolerGroup.position.set(w / 2 - 0.82, 0.18, -2.55)
    const coolerBody = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.52, 0.88, 0.52, 3, 0.06)),
      sharedCreamLegMat,
    )
    coolerBody.position.y = 0.44
    coolerBody.castShadow = true
    coolerGroup.add(coolerBody)
    const coolerJug = new THREE.Mesh(
      track(new THREE.CylinderGeometry(0.19, 0.19, 0.42, 14)),
      waterMat,
    )
    coolerJug.position.y = 1.08
    coolerGroup.add(coolerJug)
    group.add(coolerGroup)

    // 部门差异化专属右下主题角（杜绝 4 个房间千篇一律！）
    const cornerZone = new THREE.Group()
    cornerZone.position.set(w / 2 - 1.72, 0.18, d / 2 - 1.72)
    const isTechRoom = /研发|技术|工程|AI|算法|数据/i.test(dept.name)
    const isDesignRoom = /设计|创意|产品|体验|美术/i.test(dept.name)

    if (dept.isHq) {
      // 总公司：高管椭圆会议桌 + 桌面金饰 + 两侧高管椅
      const execTop = new THREE.Mesh(
        track(new RoundedBoxGeometry(2.1, 0.1, 1.15, 4, 0.18)),
        sharedDarkOakMat,
      )
      execTop.position.y = 0.58
      execTop.castShadow = true
      execTop.receiveShadow = true
      cornerZone.add(execTop)
      const execPed = new THREE.Mesh(
        track(new THREE.CylinderGeometry(0.18, 0.28, 0.54, 14)),
        sharedCreamLegMat,
      )
      execPed.position.y = 0.28
      cornerZone.add(execPed)
      for (const sx of [-0.62, 0.62]) {
        const c = new THREE.Mesh(sharedChairSeatGeo, chairMat)
        c.position.set(sx, 0.36, -0.72)
        c.castShadow = true
        cornerZone.add(c)
      }
    } else if (isTechRoom) {
      // 研发部：双联深灰算力服务器机柜 + 翠绿/冰蓝呼吸灯带
      for (const sx of [-0.46, 0.46]) {
        const rack = new THREE.Mesh(
          track(new RoundedBoxGeometry(0.76, 1.56, 0.72, 3, 0.07)),
          sharedMonitorMat,
        )
        rack.position.set(sx, 0.78, -0.15)
        rack.castShadow = true
        rack.receiveShadow = true
        cornerZone.add(rack)
        for (let li = 0; li < 3; li += 1) {
          const led = new THREE.Mesh(
            track(new RoundedBoxGeometry(0.46, 0.055, 0.03, 2, 0.01)),
            track(
              new THREE.MeshBasicMaterial({
                color: li % 2 === 0 ? '#34d399' : '#38bdf8',
              }),
            ),
          )
          led.position.set(sx, 1.24 - li * 0.28, 0.22)
          cornerZone.add(led)
        }
      }
    } else if (isDesignRoom) {
      // 设计部：原木创意画架 + 彩色油画画布 + 灵感圆茶几
      const easel = new THREE.Group()
      easel.rotation.y = -0.35
      const canvasBoard = new THREE.Mesh(
        track(new RoundedBoxGeometry(0.95, 0.78, 0.07, 3, 0.03)),
        sharedWallCreamMat,
      )
      canvasBoard.position.set(0, 1.05, 0)
      canvasBoard.rotation.x = -0.14
      canvasBoard.castShadow = true
      easel.add(canvasBoard)
      const artPatch = new THREE.Mesh(
        track(new RoundedBoxGeometry(0.68, 0.5, 0.08, 2, 0.02)),
        trimMat,
      )
      artPatch.position.set(0, 1.06, 0.01)
      artPatch.rotation.x = -0.14
      easel.add(artPatch)
      const easelStem = new THREE.Mesh(
        track(new RoundedBoxGeometry(0.1, 1.48, 0.1, 2, 0.02)),
        sharedDarkOakMat,
      )
      easelStem.position.set(0, 0.74, -0.12)
      easelStem.castShadow = true
      easel.add(easelStem)
      cornerZone.add(easel)
    } else {
      // 市场/综合部门：高脚洽谈圆桌（桌面+细立柱+底座，绝非木桩！）+ 对坐圆凳 + 咖啡杯
      const cafeTop = new THREE.Mesh(
        track(new THREE.CylinderGeometry(0.76, 0.74, 0.09, 24)),
        sharedDeskWoodMat,
      )
      cafeTop.position.y = 0.58
      cafeTop.castShadow = true
      cafeTop.receiveShadow = true
      cornerZone.add(cafeTop)
      const cafeStem = new THREE.Mesh(
        track(new THREE.CylinderGeometry(0.08, 0.1, 0.54, 12)),
        sharedCreamLegMat,
      )
      cafeStem.position.y = 0.29
      cafeStem.castShadow = true
      cornerZone.add(cafeStem)
      const cafeFoot = new THREE.Mesh(
        track(new THREE.CylinderGeometry(0.36, 0.38, 0.05, 16)),
        sharedCreamLegMat,
      )
      cafeFoot.position.y = 0.03
      cornerZone.add(cafeFoot)
      for (const sx of [-0.92, 0.92]) {
        const stool = new THREE.Mesh(sharedChairSeatGeo, chairMat)
        stool.position.set(sx, 0.34, 0)
        stool.scale.setScalar(0.82)
        stool.castShadow = true
        cornerZone.add(stool)
      }
      const cup = new THREE.Mesh(sharedMugGeo, sharedMugMat)
      cup.position.set(0.18, 0.69, 0.12)
      cornerZone.add(cup)
    }
    group.add(cornerZone)

    // 悬停/选中高亮圆角光框
    const highlightRingMat = track(
      new THREE.MeshBasicMaterial({
        color: '#f59e0b',
        transparent: true,
        opacity: 0,
        depthWrite: false,
      }),
    )
    const highlightPlane = new THREE.Mesh(
      track(new RoundedBoxGeometry(w + 0.45, 0.08, d + 0.45, 4, 0.14)),
      highlightRingMat,
    )
    highlightPlane.position.y = 0.05
    highlightPlane.layers.set(OVERLAY_NO_AO_LAYER)
    group.add(highlightPlane)

    // 夜景室内暖光灯
    const roomLight = new THREE.PointLight('#ffbe76', nightMode ? 2.4 : 0, 16, 1.45)
    roomLight.position.set(0, 2.6, 0)
    group.add(roomLight)

    // 射线拾取透明顶面
    const pickMesh = new THREE.Mesh(
      track(new THREE.PlaneGeometry(w, d)),
      track(new THREE.MeshBasicMaterial({ transparent: true, opacity: 0, depthWrite: false })),
    )
    pickMesh.rotation.x = -Math.PI / 2
    pickMesh.position.y = 0.22
    pickMesh.layers.set(OVERLAY_NO_AO_LAYER)
    pickMesh.userData.pickKind = 'department'
    pickMesh.userData.pickId = dept.id
    group.add(pickMesh)

    // CSS2DObject 房间上方浮动信息卡：支持直接鼠标点击与悬停选中！
    const labelEl = document.createElement('div')
    labelEl.style.pointerEvents = 'auto'
    labelEl.style.cursor = 'pointer'
    labelEl.addEventListener('pointerdown', (ev) => ev.stopPropagation())
    labelEl.addEventListener('click', (ev) => {
      ev.stopPropagation()
      options.onSelect?.({ kind: 'department', id: dept.id })
    })
    labelEl.addEventListener('pointerenter', () => {
      hoveredPick = { kind: 'department', id: dept.id }
      refreshHighlights()
      options.onHoverChange?.(hoveredPick)
    })
    labelEl.addEventListener('pointerleave', () => {
      if (hoveredPick?.kind === 'department' && hoveredPick.id === dept.id) {
        hoveredPick = null
        refreshHighlights()
        options.onHoverChange?.(null)
      }
    })
    updateRoomCardDOM(labelEl, dept, false)
    const labelObj = new CSS2DObject(labelEl)
    labelObj.position.set(-w * 0.31, wallH + 1.62, -d * 0.44)
    group.add(labelObj)

    scene.add(group)

    return {
      id: dept.id,
      data: dept,
      group,
      targetPos: new THREE.Vector3(dept.x, 0, dept.z),
      carpetMat,
      trimMat,
      chairMat,
      windowGlassMat,
      highlightRingMat,
      roomLight,
      labelObj,
      labelEl,
      pickMesh,
      disposables,
      spawnProgress: 0,
      removing: false,
      removeProgress: 0,
    }
  }

  function disposeRoomActor(actor: RoomActor): void {
    actor.group.remove(actor.labelObj)
    actor.labelEl.remove()
    scene.remove(actor.group)
    for (const d of actor.disposables) {
      d.dispose()
    }
  }

  /** 计算成员在所属房间内的稳定无碰撞工位坐标（面向显示器 yaw = Math.PI） */
  function deskSeatPosInRoom(roomPos: THREE.Vector3, slotIdx: number): THREE.Vector3 {
    const [dx, dz] = ROOM_DESK_SLOTS[Math.abs(slotIdx) % ROOM_DESK_SLOTS.length]!
    return new THREE.Vector3(roomPos.x + dx, 0.2, roomPos.z + dz + 0.56)
  }

  /** 在房间安全走廊/茶歇区内挑选无碰撞目标点（绝不进入桌子、圆桌、沙发或服务器包围盒） */
  function safeSpotInRoom(
    roomPos: THREE.Vector3,
    status: SimEmployee['status'],
    slotIdx: number,
    seed: number,
  ): THREE.Vector3 {
    if (status === 'offline') {
      return deskSeatPosInRoom(roomPos, slotIdx)
    }
    if (status === 'working' && seed % 3 !== 0) {
      return deskSeatPosInRoom(roomPos, slotIdx)
    }
    const [ax, az] = ROOM_SAFE_AISLE_SPOTS[Math.abs(seed + slotIdx) % ROOM_SAFE_AISLE_SPOTS.length]!
    return new THREE.Vector3(roomPos.x + ax, 0.2, roomPos.z + az)
  }

  function resolveSlotIndexForEmp(emp: SimEmployee): number {
    if (emp.seatIndex && emp.seatIndex > 0 && emp.seatIndex < 900) {
      return (emp.seatIndex - 1) % ROOM_DESK_SLOTS.length
    }
    const used = new Set<number>()
    for (const other of employeeActors.values()) {
      if (!other.removing && other.currentDeptId === emp.deptId && other.id !== emp.id) {
        used.add(other.slotIdx)
      }
    }
    for (let s = 0; s < ROOM_DESK_SLOTS.length; s += 1) {
      if (!used.has(s)) return s
    }
    return hashString(emp.id) % ROOM_DESK_SLOTS.length
  }

  function createEmployeeActor(emp: SimEmployee, room: RoomActor | undefined): EmployeeActor {
    const disposables: Array<{ dispose: () => void }> = []
    const track = <T extends { dispose: () => void }>(res: T): T => {
      disposables.push(res)
      return res
    }

    const h = hashString(emp.id)
    const slotIdx = resolveSlotIndexForEmp(emp)
    const sweaterHex = SWEATER_MACARONS[(h + slotIdx) % SWEATER_MACARONS.length]!
    const hairHex = HAIR_CLAY_TONES[h % HAIR_CLAY_TONES.length]!

    const group = new THREE.Group()
    const startCenter = room ? room.targetPos : new THREE.Vector3(0, 0, 0)
    const initPos =
      emp.isAI
        ? new THREE.Vector3(
            startCenter.x + ROOM_SAFE_AISLE_SPOTS[slotIdx % ROOM_SAFE_AISLE_SPOTS.length]![0],
            0.2,
            startCenter.z + ROOM_SAFE_AISLE_SPOTS[slotIdx % ROOM_SAFE_AISLE_SPOTS.length]![1],
          )
        : deskSeatPosInRoom(startCenter, slotIdx)
    group.position.copy(initPos)
    group.scale.setScalar(0.02)

    // 脚底接触阴影 + 悬停/选中高亮光环
    const shadow = new THREE.Mesh(charShadowGeo, charShadowMat)
    shadow.rotation.x = -Math.PI / 2
    shadow.position.y = 0.018
    shadow.layers.set(OVERLAY_NO_AO_LAYER)
    group.add(shadow)

    const ringMat = track(
      new THREE.MeshBasicMaterial({
        color: '#f59e0b',
        transparent: true,
        opacity: 0,
        side: THREE.DoubleSide,
        depthWrite: false,
      }),
    )
    const ring = new THREE.Mesh(charRingGeo, ringMat)
    ring.rotation.x = -Math.PI / 2
    ring.position.y = 0.028
    ring.layers.set(OVERLAY_NO_AO_LAYER)
    group.add(ring)

    const bodyGroup = new THREE.Group()
    bodyGroup.scale.setScalar(1.34)
    bodyGroup.rotation.y = emp.isAI ? 0.35 : Math.PI
    group.add(bodyGroup)

    const isAI = emp.isAI
    let aiHaloMesh: THREE.Mesh | null = null
    let aiOuterRingMesh: THREE.Mesh | null = null

    if (isAI) {
      // AI 数字员工专属双层全息冰蓝星环
      const aiHaloMat = track(
        new THREE.MeshBasicMaterial({
          color: '#38bdf8',
          transparent: true,
          opacity: 0.85,
          depthWrite: false,
        }),
      )
      aiHaloMesh = new THREE.Mesh(aiHaloRingGeo, aiHaloMat)
      aiHaloMesh.rotation.x = Math.PI / 2
      aiHaloMesh.position.y = 0.045
      aiHaloMesh.layers.set(OVERLAY_NO_AO_LAYER)
      group.add(aiHaloMesh)

      const aiOuterMat = track(
        new THREE.MeshBasicMaterial({
          color: '#7dd3fc',
          transparent: true,
          opacity: 0.45,
          depthWrite: false,
        }),
      )
      aiOuterRingMesh = new THREE.Mesh(aiOuterHaloGeo, aiOuterMat)
      aiOuterRingMesh.rotation.x = Math.PI / 2
      aiOuterRingMesh.position.y = 0.035
      aiOuterRingMesh.layers.set(OVERLAY_NO_AO_LAYER)
      group.add(aiOuterRingMesh)
    }

    const sweaterMat = track(
      new THREE.MeshStandardMaterial({
        color: isAI ? '#e0f2fe' : sweaterHex,
        roughness: isAI ? 0.36 : 0.78,
        metalness: isAI ? 0.16 : 0.02,
      }),
    )
    const headMat = track(
      new THREE.MeshStandardMaterial({
        color: isAI ? '#f8fafc' : '#fde2ce',
        roughness: isAI ? 0.34 : 0.76,
        metalness: isAI ? 0.14 : 0.01,
      }),
    )
    const hairMat = track(
      new THREE.MeshStandardMaterial({
        color: isAI ? '#0f172a' : hairHex,
        roughness: isAI ? 0.3 : 0.82,
        metalness: isAI ? 0.25 : 0.02,
      }),
    )

    const torso = new THREE.Mesh(charTorsoGeo, sweaterMat)
    torso.position.y = 0.56
    torso.castShadow = true
    torso.receiveShadow = true
    bodyGroup.add(torso)

    // 精致衬衫白领圈 + 胸前工牌/AI 能量核
    const collar = new THREE.Mesh(charCollarGeo, charWhiteMat)
    collar.rotation.x = Math.PI / 2
    collar.position.y = 0.76
    bodyGroup.add(collar)

    if (isAI) {
      const core = new THREE.Mesh(
        aiCoreGeo,
        track(new THREE.MeshBasicMaterial({ color: '#38bdf8' })),
      )
      core.rotation.x = Math.PI / 2
      core.position.set(0, 0.58, 0.22)
      bodyGroup.add(core)
    } else {
      const badge = new THREE.Mesh(charBadgeGeo, charWhiteMat)
      badge.position.set(0.08, 0.58, 0.215)
      badge.rotation.z = -0.08
      bodyGroup.add(badge)
    }

    const headGroup = new THREE.Group()
    headGroup.position.y = 1.05
    const head = new THREE.Mesh(charHeadGeo, headMat)
    head.castShadow = true
    head.receiveShadow = true
    headGroup.add(head)

    if (isAI) {
      // AI 数字员工：太空瓷圆头 + 弧面护目镜 + 发光双眼 + 双耳传感器 + 头顶信号光球
      const visor = new THREE.Mesh(aiVisorGeo, hairMat)
      visor.position.set(0, 0.01, 0.19)
      headGroup.add(visor)

      const aiEyeGlowMat = track(new THREE.MeshBasicMaterial({ color: '#38bdf8' }))
      for (const side of [-1, 1]) {
        const aiEye = new THREE.Mesh(charEyeGeo, aiEyeGlowMat)
        aiEye.scale.set(1.3, 1.3, 0.6)
        aiEye.position.set(side * 0.085, 0.015, 0.27)
        headGroup.add(aiEye)

        const earPod = new THREE.Mesh(charEarGeo, sweaterMat)
        earPod.scale.set(0.8, 1.2, 1.2)
        earPod.position.set(side * 0.255, 0.01, 0)
        headGroup.add(earPod)
      }

      const stem = new THREE.Mesh(aiAntennaStemGeo, sweaterMat)
      stem.position.y = 0.31
      headGroup.add(stem)
      const orb = new THREE.Mesh(aiAntennaOrbGeo, aiEyeGlowMat)
      orb.position.y = 0.43
      headGroup.add(orb)
    } else {
      // 真人盲盒小人：圆润发套 + 斜刘海 + 圆耳朵 + 灵动眼睛 + 腮红
      const hair = new THREE.Mesh(charHairGeo, hairMat)
      hair.position.y = 0.025
      hair.rotation.x = -0.18
      hair.castShadow = true
      headGroup.add(hair)

      const bangs = new THREE.Mesh(charBangsGeo, hairMat)
      bangs.rotation.z = Math.PI / 2
      bangs.position.set(0, 0.14, 0.2)
      bangs.castShadow = true
      headGroup.add(bangs)

      for (const side of [-1, 1]) {
        const ear = new THREE.Mesh(charEarGeo, headMat)
        ear.position.set(side * 0.245, -0.01, 0)
        headGroup.add(ear)

        const eye = new THREE.Mesh(charEyeGeo, charEyeMat)
        eye.position.set(side * 0.086, 0.02, 0.23)
        headGroup.add(eye)

        const blush = new THREE.Mesh(charBlushGeo, charBlushMat)
        blush.scale.set(1.25, 0.78, 0.5)
        blush.position.set(side * 0.14, -0.04, 0.215)
        headGroup.add(blush)
      }
    }
    bodyGroup.add(headGroup)

    // 左右手臂关节 + 圆润肤色手掌
    const leftArmPivot = new THREE.Group()
    leftArmPivot.position.set(-0.29, 0.72, 0)
    const leftArm = new THREE.Mesh(charArmGeo, sweaterMat)
    leftArm.position.y = -0.13
    leftArm.castShadow = true
    leftArmPivot.add(leftArm)
    const leftHand = new THREE.Mesh(charHandGeo, headMat)
    leftHand.position.y = -0.27
    leftArmPivot.add(leftHand)
    bodyGroup.add(leftArmPivot)

    const rightArmPivot = new THREE.Group()
    rightArmPivot.position.set(0.29, 0.72, 0)
    const rightArm = new THREE.Mesh(charArmGeo, sweaterMat)
    rightArm.position.y = -0.13
    rightArm.castShadow = true
    rightArmPivot.add(rightArm)
    const rightHand = new THREE.Mesh(charHandGeo, headMat)
    rightHand.position.y = -0.27
    rightArmPivot.add(rightHand)
    bodyGroup.add(rightArmPivot)

    // 左右腿关节 + 圆头陶土鞋
    const leftLegPivot = new THREE.Group()
    leftLegPivot.position.set(-0.1, 0.34, 0)
    const leftLeg = new THREE.Mesh(charLegGeo, charPantsMat)
    leftLeg.position.y = -0.14
    leftLeg.castShadow = true
    leftLegPivot.add(leftLeg)
    const leftShoe = new THREE.Mesh(charShoeGeo, charShoeMat)
    leftShoe.position.set(0, -0.26, 0.03)
    leftShoe.castShadow = true
    leftLegPivot.add(leftShoe)
    bodyGroup.add(leftLegPivot)

    const rightLegPivot = new THREE.Group()
    rightLegPivot.position.set(0.1, 0.34, 0)
    const rightLeg = new THREE.Mesh(charLegGeo, charPantsMat)
    rightLeg.position.y = -0.14
    rightLeg.castShadow = true
    rightLegPivot.add(rightLeg)
    const rightShoe = new THREE.Mesh(charShoeGeo, charShoeMat)
    rightShoe.position.set(0, -0.26, 0.03)
    rightShoe.castShadow = true
    rightLegPivot.add(rightShoe)
    bodyGroup.add(rightLegPivot)

    // 宽裕射线拾取包围盒（半径扩大至 0.68，点击小人百发百中！）
    const pickMesh = new THREE.Mesh(
      track(new THREE.CylinderGeometry(0.68, 0.68, 1.9, 12)),
      track(new THREE.MeshBasicMaterial({ transparent: true, opacity: 0, depthWrite: false })),
    )
    pickMesh.position.y = 0.92
    pickMesh.layers.set(OVERLAY_NO_AO_LAYER)
    pickMesh.userData.pickKind = 'employee'
    pickMesh.userData.pickId = emp.id
    group.add(pickMesh)

    // CSS2DObject 头顶状态气泡：错层高度防遮挡 + 直接开启鼠标点击/双击/悬停事件！
    const bubbleEl = document.createElement('div')
    bubbleEl.style.pointerEvents = 'auto'
    bubbleEl.style.cursor = 'pointer'
    bubbleEl.addEventListener('pointerdown', (ev) => ev.stopPropagation())
    bubbleEl.addEventListener('click', (ev) => {
      ev.stopPropagation()
      options.onSelect?.({ kind: 'employee', id: emp.id })
    })
    bubbleEl.addEventListener('dblclick', (ev) => {
      ev.stopPropagation()
      options.onDoubleSelect?.({ kind: 'employee', id: emp.id })
    })
    bubbleEl.addEventListener('pointerenter', () => {
      hoveredPick = { kind: 'employee', id: emp.id }
      refreshHighlights()
      options.onHoverChange?.(hoveredPick)
    })
    bubbleEl.addEventListener('pointerleave', () => {
      if (hoveredPick?.kind === 'employee' && hoveredPick.id === emp.id) {
        hoveredPick = null
        refreshHighlights()
        options.onHoverChange?.(null)
      }
    })
    updateEmployeeBubbleDOM(bubbleEl, emp, false, camera.zoom < 1.18)
    const bubbleObj = new CSS2DObject(bubbleEl)
    bubbleObj.position.set(0, isAI ? 1.56 : 1.42, 0)
    group.add(bubbleObj)

    scene.add(group)

    const shouldWalkInitially = emp.status === 'break' || emp.status === 'meeting' || isAI
    const nextTarget = safeSpotInRoom(startCenter, emp.status, slotIdx, h + 5)
    return {
      id: emp.id,
      data: emp,
      isAI,
      slotIdx,
      currentDeptId: emp.deptId,
      group,
      bodyGroup,
      sweaterMat,
      headMat,
      leftArmPivot,
      rightArmPivot,
      leftLegPivot,
      rightLegPivot,
      aiHaloMesh,
      aiOuterRingMesh,
      ringMat,
      bubbleObj,
      bubbleEl,
      pickMesh,
      disposables,
      waypoints: shouldWalkInitially ? [nextTarget] : [],
      atDesk: !shouldWalkInitially,
      pauseTimer: 2.2 + (h % 12) * 0.25,
      walkPhase: (h % 20) * 0.3,
      nudgeX: 0,
      nudgeY: 0,
      spawnProgress: 0,
      removing: false,
      removeProgress: 0,
    }
  }

  function disposeEmployeeActor(actor: EmployeeActor): void {
    actor.group.remove(actor.bubbleObj)
    actor.bubbleEl.remove()
    scene.remove(actor.group)
    for (const d of actor.disposables) {
      d.dispose()
    }
  }

  function refreshHighlights(): void {
    for (const room of roomActors.values()) {
      const isSelected =
        currentSelection?.kind === 'department' && currentSelection.id === room.id
      const isHovered = hoveredPick?.kind === 'department' && hoveredPick.id === room.id
      const isMatched = searchActive && matchedDeptIds.has(room.id)

      if (isSelected || isMatched) {
        room.highlightRingMat.color.set(isMatched ? '#10b981' : '#3b82f6')
        room.highlightRingMat.opacity = 0.85
      } else if (isHovered) {
        room.highlightRingMat.color.set('#f59e0b')
        room.highlightRingMat.opacity = 0.55
      } else {
        room.highlightRingMat.opacity = 0
      }
      updateRoomCardDOM(room.labelEl, room.data, isSelected || isMatched || isHovered)
    }

    for (const emp of employeeActors.values()) {
      const isSelected = currentSelection?.kind === 'employee' && currentSelection.id === emp.id
      const isHovered = hoveredPick?.kind === 'employee' && hoveredPick.id === emp.id
      const isMatched = searchActive && matchedEmployeeIds.has(emp.id)

      if (isSelected || isMatched) {
        emp.ringMat.color.set(isMatched ? '#10b981' : '#3b82f6')
        emp.ringMat.opacity = 0.92
        emp.bubbleEl.style.zIndex = '28'
      } else if (isHovered) {
        emp.ringMat.color.set('#f59e0b')
        emp.ringMat.opacity = 0.72
        emp.bubbleEl.style.zIndex = '26'
      } else {
        emp.ringMat.opacity = 0
        emp.bubbleEl.style.zIndex = '10'
      }
      updateEmployeeBubbleDOM(
        emp.bubbleEl,
        emp.data,
        isSelected || isMatched || isHovered,
        camera.zoom < 1.18,
      )
    }
  }

  /**
   * 按当前活跃房间+底座+顶部浮动门牌的真实等距相机平面投影包围盒，精确反算正交相机中心与缩放比（水平/垂直均严格 0px 偏移居中）。
   */
  function updatePlinthTargetFromRooms(depts: SimDepartmentView[]): void {
    if (depts.length === 0) {
      targetPlinthSize.set(18, 15)
      targetPlinthCenter.set(0, 0)
      desiredTarget.copy(homeTarget)
      desiredZoom = 1.05
      return
    }
    let minX = Infinity
    let maxX = -Infinity
    let minZ = Infinity
    let maxZ = -Infinity
    for (const d of depts) {
      minX = Math.min(minX, d.x - SIM_ROOM_WIDTH / 2)
      maxX = Math.max(maxX, d.x + SIM_ROOM_WIDTH / 2)
      minZ = Math.min(minZ, d.z - SIM_ROOM_DEPTH / 2)
      maxZ = Math.max(maxZ, d.z + SIM_ROOM_DEPTH / 2)
    }
    const cx = (minX + maxX) / 2
    // 为前庭钟楼+涌泉广场在 +Z 侧预留优雅前院空间
    const frontPlazaMaxZ = maxZ + 4.4
    const cz = (minZ + frontPlazaMaxZ) / 2
    const spanX = Math.max(16, maxX - minX + 6.2)
    const spanZ = Math.max(16, frontPlazaMaxZ - minZ + 5.8)
    targetPlinthSize.set(spanX, spanZ)
    targetPlinthCenter.set(cx, cz)
    plazaGroup.position.set(cx, 0, maxZ + 2.35)
    plazaGroup.visible = true

    // 动态紧包主光源正交阴影相机范围（提高约 8 倍阴影贴图纹素密度，墙体/桌椅/绿植/小人投射出清晰柔和真实 3D 阴影）
    const shadowHalf = Math.max(16, Math.hypot(spanX, spanZ) * 0.58)
    mainDirLight.target.position.set(cx, 0, cz)
    mainDirLight.target.updateMatrixWorld()
    mainDirLight.position.set(cx - 24, 34, cz + 18)
    mainDirLight.shadow.camera.left = -shadowHalf
    mainDirLight.shadow.camera.right = shadowHalf
    mainDirLight.shadow.camera.top = shadowHalf
    mainDirLight.shadow.camera.bottom = -shadowHalf
    mainDirLight.shadow.camera.updateProjectionMatrix()

    // 计算正交等距相机（方位 45°、俯仰 50°）的正交屏幕基向量 camRight / camUp
    const viewDir = isometricOffset(1).normalize()
    const worldUp = new THREE.Vector3(0, 1, 0)
    const camRight = new THREE.Vector3().crossVectors(worldUp, viewDir).normalize()
    const camUp = new THREE.Vector3().crossVectors(viewDir, camRight).normalize()

    const origin = new THREE.Vector3(cx, 0, cz)
    const samplePt = new THREE.Vector3()
    let uMin = Infinity
    let uMax = -Infinity
    let vMin = Infinity
    let vMax = -Infinity

    const pushPoint = (wx: number, wy: number, wz: number) => {
      samplePt.set(wx, wy, wz).sub(origin)
      const u = samplePt.dot(camRight)
      const v = samplePt.dot(camUp)
      if (u < uMin) uMin = u
      if (u > uMax) uMax = u
      if (v < vMin) vMin = v
      if (v > vMax) vMax = v
    }

    // 纳入全部活跃房间本体与上方浮动信息卡高度区间
    for (const d of depts) {
      for (const sx of [-1, 1]) {
        for (const sz of [-1, 1]) {
          pushPoint(d.x + (sx * SIM_ROOM_WIDTH) / 2, -0.3, d.z + (sz * SIM_ROOM_DEPTH) / 2)
          pushPoint(d.x + (sx * SIM_ROOM_WIDTH) / 2, 3.85, d.z + (sz * SIM_ROOM_DEPTH) / 2)
        }
      }
    }
    // 纳入草坪沙盘外缘四角，确保底座左右上下完全对称留白
    const meadowHalfX = (spanX + 5.2) / 2
    const meadowHalfZ = (spanZ + 5.2) / 2
    for (const sx of [-1, 1]) {
      for (const sz of [-1, 1]) {
        pushPoint(cx + sx * meadowHalfX, -0.72, cz + sz * meadowHalfZ)
        pushPoint(cx + sx * (spanX / 2 + 1.8), 1.9, cz + sz * (spanZ / 2 + 1.8))
      }
    }

    const uMid = (uMin + uMax) / 2
    const vMid = (vMin + vMax) / 2
    desiredTarget
      .copy(origin)
      .addScaledVector(camRight, uMid)
      .addScaledVector(camUp, vMid)

    const w = Math.max(320, container.clientWidth || 960)
    const h = Math.max(240, container.clientHeight || 640)
    const asp = w / h
    // 为 CSS2D 房间卡片左右宽度留出安全余量，同时让微缩家具、书籍与庭院钟楼饱满清晰呈现
    const projHalfW = Math.max(1, (uMax - uMin) / 2 + 1.65)
    const projHalfH = Math.max(1, (vMax - vMin) / 2 + 1.05)

    const zoomX = (BASE_FRUSTUM_HALF_H * asp * 0.9) / projHalfW
    const zoomY = (BASE_FRUSTUM_HALF_H * 0.9) / projHalfH
    desiredZoom = Math.min(1.32, Math.max(0.45, Math.min(zoomX, zoomY)))
  }

  function syncFromSnapshot(snapshot: SimRenderSnapshot): void {
    currentSelection = snapshot.selection
    matchedDeptIds = snapshot.matchedDeptIds
    matchedEmployeeIds = snapshot.matchedEmployeeIds
    searchActive = snapshot.searchQuery.trim().length > 0

    const activeDeptIds = new Set(snapshot.departments.map((d) => d.id))

    // 标记已删除房间进入平滑收缩移除动画（立即隐藏 CSS2D 卡片，并挂墙钟保底销毁防止后台节流残留）
    for (const [id, actor] of roomActors.entries()) {
      if (!activeDeptIds.has(id) && !actor.removing) {
        actor.removing = true
        actor.removeProgress = 0
        actor.labelObj.visible = false
        actor.labelEl.style.display = 'none'
        window.setTimeout(() => {
          if (disposed) return
          const cur = roomActors.get(id)
          if (cur && cur.removing) {
            disposeRoomActor(cur)
            roomActors.delete(id)
            lightingPipeline.render()
            labelRenderer.render(scene, camera)
          }
        }, 360)
      }
    }

    // 新增或实时更新房间
    for (const dept of snapshot.departments) {
      const existing = roomActors.get(dept.id)
      if (!existing || existing.removing) {
        if (existing) {
          disposeRoomActor(existing)
          roomActors.delete(dept.id)
        }
        const created = createRoomActor(dept)
        roomActors.set(dept.id, created)
      } else {
        existing.data = dept
        existing.targetPos.set(dept.x, 0, dept.z)
        existing.carpetMat.color.set(dept.color)
        existing.trimMat.color.copy(
          new THREE.Color(dept.color).lerp(new THREE.Color('#ffffff'), 0.12),
        )
        existing.chairMat.color.copy(
          new THREE.Color(dept.color).lerp(new THREE.Color('#ffffff'), 0.22),
        )
      }
    }

    updatePlinthTargetFromRooms(snapshot.departments)
    if (!hasInitialFramed && snapshot.departments.length > 0) {
      hasInitialFramed = true
      currentPlinthSize.copy(targetPlinthSize)
      currentPlinthCenter.copy(targetPlinthCenter)
      baseGroup.position.set(currentPlinthCenter.x, 0, currentPlinthCenter.y)
      meadowSlab.scale.set(currentPlinthSize.x + 5.2, 1, currentPlinthSize.y + 5.2)
      courtyardRim.scale.set(currentPlinthSize.x + 1.4, 1, currentPlinthSize.y + 1.4)
      courtyardTop.scale.set(currentPlinthSize.x, 1, currentPlinthSize.y)
      const hx0 = currentPlinthSize.x / 2 + 1.4
      const hz0 = currentPlinthSize.y / 2 + 1.4
      const initTreeCoords: Array<[number, number]> = [
        [currentPlinthCenter.x - hx0, currentPlinthCenter.y - hz0],
        [currentPlinthCenter.x + hx0, currentPlinthCenter.y - hz0],
        [currentPlinthCenter.x - hx0, currentPlinthCenter.y + hz0],
        [currentPlinthCenter.x + hx0, currentPlinthCenter.y + hz0],
      ]
      cornerTrees.forEach((tr, idx) => {
        const [tx, tz] = initTreeCoords[idx]!
        tr.position.set(tx, -0.3, tz)
      })
      controls.target.copy(desiredTarget)
      camera.position.copy(desiredTarget).add(isometricOffset(CAMERA_DIST))
      camera.zoom = desiredZoom
      camera.updateProjectionMatrix()
      lightingPipeline.syncCamera()
      controls.update()
    }

    // 标记已删除员工进入淡出动画（立即隐藏头顶气泡，并挂墙钟保底销毁）
    const activeEmpIds = new Set(snapshot.employees.map((e) => e.id))
    for (const [id, actor] of employeeActors.entries()) {
      if (!activeEmpIds.has(id) && !actor.removing) {
        actor.removing = true
        actor.removeProgress = 0
        actor.bubbleObj.visible = false
        actor.bubbleEl.style.display = 'none'
        window.setTimeout(() => {
          if (disposed) return
          const cur = employeeActors.get(id)
          if (cur && cur.removing) {
            disposeEmployeeActor(cur)
            employeeActors.delete(id)
            lightingPipeline.render()
            labelRenderer.render(scene, camera)
          }
        }, 320)
      }
    }

    // 新增或更新员工（含跨部门调动寻路）
    for (const emp of snapshot.employees) {
      const existing = employeeActors.get(emp.id)
      const targetRoom = roomActors.get(emp.deptId)
      if (!existing || existing.removing) {
        if (existing) {
          disposeEmployeeActor(existing)
          employeeActors.delete(emp.id)
        }
        const created = createEmployeeActor(emp, targetRoom)
        employeeActors.set(emp.id, created)
      } else {
        const prevStatus = existing.data.status
        existing.data = emp
        existing.sweaterMat.opacity = emp.status === 'offline' ? 0.58 : 1
        existing.sweaterMat.transparent = emp.status === 'offline'

        if (emp.deptId !== existing.currentDeptId && targetRoom) {
          // 换部门：规划从旧房间门口 -> 走廊 -> 新房间门口 -> 新房间内部的真实行走路径
          const oldRoom = roomActors.get(existing.currentDeptId)
          const path: THREE.Vector3[] = []
          if (oldRoom) {
            path.push(
              new THREE.Vector3(
                oldRoom.targetPos.x,
                0.2,
                oldRoom.targetPos.z + SIM_ROOM_DEPTH / 2 + 1.15,
              ),
            )
          }
          path.push(
            new THREE.Vector3(
              targetRoom.targetPos.x,
              0.2,
              targetRoom.targetPos.z + SIM_ROOM_DEPTH / 2 + 1.15,
            ),
          )
          path.push(
            safeSpotInRoom(
              targetRoom.targetPos,
              emp.status,
              existing.slotIdx,
              hashString(emp.id) + (Date.now() % 97),
            ),
          )
          existing.waypoints = path
          existing.atDesk = false
          existing.pauseTimer = 0
          existing.currentDeptId = emp.deptId
        } else if (prevStatus !== emp.status && targetRoom) {
          if (emp.status === 'offline' && !existing.isAI) {
            existing.waypoints = [deskSeatPosInRoom(targetRoom.targetPos, existing.slotIdx)]
          } else {
            existing.waypoints = [
              safeSpotInRoom(targetRoom.targetPos, emp.status, existing.slotIdx, hashString(emp.id) + 19),
            ]
          }
          existing.pauseTimer = 0
        }
      }
    }

    refreshHighlights()
    // 无论当前动画帧是否受后台节流，立即同步渲染一帧确保增删改零延迟可见
    lightingPipeline.render()
    labelRenderer.render(scene, camera)
    deoverlapLabels(1)
  }

  // Raycaster 拾取房间与小人（hover 高亮 + click 选中）
  const raycaster = new THREE.Raycaster()
  const pointerNdc = new THREE.Vector2()
  let pointerDownPos: { x: number; y: number; time: number } | null = null

  function pickAtClient(clientX: number, clientY: number): IsometricPickEvent | null {
    const rect = renderer.domElement.getBoundingClientRect()
    if (rect.width <= 0 || rect.height <= 0) return null
    pointerNdc.x = ((clientX - rect.left) / rect.width) * 2 - 1
    pointerNdc.y = -((clientY - rect.top) / rect.height) * 2 + 1
    raycaster.setFromCamera(pointerNdc, camera)

    // 优先拾取小人，其次拾取房间
    const empMeshes: THREE.Object3D[] = []
    for (const actor of employeeActors.values()) {
      if (!actor.removing) empMeshes.push(actor.pickMesh)
    }
    const empHits = raycaster.intersectObjects(empMeshes, false)
    if (empHits.length > 0) {
      const id = empHits[0]!.object.userData.pickId as string
      if (id) return { kind: 'employee', id }
    }

    const roomMeshes: THREE.Object3D[] = []
    for (const actor of roomActors.values()) {
      if (!actor.removing) roomMeshes.push(actor.pickMesh)
    }
    const roomHits = raycaster.intersectObjects(roomMeshes, false)
    if (roomHits.length > 0) {
      const id = roomHits[0]!.object.userData.pickId as string
      if (id) return { kind: 'department', id }
    }
    return null
  }

  function onPointerMove(ev: PointerEvent): void {
    if (pointerDownPos && Math.hypot(ev.clientX - pointerDownPos.x, ev.clientY - pointerDownPos.y) > 6) {
      cameraAutoFraming = false
    }
    const hit = pickAtClient(ev.clientX, ev.clientY)
    const changed = hit?.kind !== hoveredPick?.kind || hit?.id !== hoveredPick?.id
    if (changed) {
      hoveredPick = hit
      renderer.domElement.style.cursor = hit ? 'pointer' : 'grab'
      refreshHighlights()
      options.onHoverChange?.(hit)
    }
  }

  function onPointerDown(ev: PointerEvent): void {
    pointerDownPos = { x: ev.clientX, y: ev.clientY, time: performance.now() }
  }

  function onWheel(): void {
    cameraAutoFraming = false
  }

  function onPointerUp(ev: PointerEvent): void {
    const down = pointerDownPos
    pointerDownPos = null
    if (!down) return
    if (Math.hypot(ev.clientX - down.x, ev.clientY - down.y) > 14) return
    if (performance.now() - down.time > 1200) return
    const hit = pickAtClient(ev.clientX, ev.clientY)
    options.onSelect?.(hit)
  }

  function onDoubleClick(ev: MouseEvent): void {
    const hit = pickAtClient(ev.clientX, ev.clientY)
    if (hit) {
      options.onDoubleSelect?.(hit)
    }
  }

  renderer.domElement.addEventListener('pointermove', onPointerMove)
  renderer.domElement.addEventListener('pointerdown', onPointerDown)
  renderer.domElement.addEventListener('pointerup', onPointerUp)
  renderer.domElement.addEventListener('dblclick', onDoubleClick)
  renderer.domElement.addEventListener('wheel', onWheel, { passive: true })

  function resize(): void {
    if (disposed) return
    const w = Math.max(320, container.clientWidth || 960)
    const h = Math.max(240, container.clientHeight || 640)
    const asp = w / h
    const pr = Math.min(window.devicePixelRatio || 1, 2)
    camera.left = -BASE_FRUSTUM_HALF_H * asp
    camera.right = BASE_FRUSTUM_HALF_H * asp
    camera.top = BASE_FRUSTUM_HALF_H
    camera.bottom = -BASE_FRUSTUM_HALF_H
    camera.updateProjectionMatrix()
    renderer.setPixelRatio(pr)
    renderer.setSize(w, h)
    lightingPipeline.setSize(w, h, pr)
    lightingPipeline.syncCamera()
    labelRenderer.setSize(w, h)
    const activeRooms = [...roomActors.values()].filter((r) => !r.removing).map((r) => r.data)
    if (activeRooms.length > 0 && cameraAutoFraming) {
      updatePlinthTargetFromRooms(activeRooms)
    }
  }

  const resizeObserver = new ResizeObserver(() => resize())
  resizeObserver.observe(container)

  // 主动画帧循环（缓动缩放、房间平滑聚拢、小人走路摆臂踢腿动画）
  const clock = new THREE.Clock()
  let rafId = 0

  function animate(): void {
    if (disposed) return
    rafId = requestAnimationFrame(animate)
    if (paused) return

    const dt = Math.min(0.05, clock.getDelta())
    const elapsed = clock.elapsedTime
    const smoothLerp = 1 - Math.pow(0.0012, dt)

    // 1. 沙盘底座平滑伸缩与四角陶土树跟随摆动（始终与房间包围盒几何中心严格对齐）
    currentPlinthSize.lerp(targetPlinthSize, smoothLerp)
    currentPlinthCenter.lerp(targetPlinthCenter, smoothLerp)
    baseGroup.position.set(currentPlinthCenter.x, 0, currentPlinthCenter.y)
    meadowSlab.scale.set(currentPlinthSize.x + 5.2, 1, currentPlinthSize.y + 5.2)
    courtyardRim.scale.set(currentPlinthSize.x + 1.4, 1, currentPlinthSize.y + 1.4)
    courtyardTop.scale.set(currentPlinthSize.x, 1, currentPlinthSize.y)

    const hx = currentPlinthSize.x / 2 + 1.4
    const hz = currentPlinthSize.y / 2 + 1.4
    const treeCoords: Array<[number, number]> = [
      [currentPlinthCenter.x - hx, currentPlinthCenter.y - hz],
      [currentPlinthCenter.x + hx, currentPlinthCenter.y - hz],
      [currentPlinthCenter.x - hx, currentPlinthCenter.y + hz],
      [currentPlinthCenter.x + hx, currentPlinthCenter.y + hz],
    ]
    cornerTrees.forEach((tr, idx) => {
      const [tx, tz] = treeCoords[idx]!
      tr.position.set(tx, -0.3, tz)
      tr.rotation.z = Math.sin(elapsed * 1.3 + idx) * 0.025
    })

    // 1b. 复古钟楼实时走针（读取系统真实时/分/秒）与庭院涌泉水花律动
    const now = new Date()
    const secFrac = now.getSeconds() + now.getMilliseconds() / 1000
    const minFrac = now.getMinutes() + secFrac / 60
    const hourFrac = (now.getHours() % 12) + minFrac / 60
    const minAngle = -(minFrac / 60) * Math.PI * 2
    const hourAngle = -(hourFrac / 12) * Math.PI * 2
    for (const hp of hourHandPivots) hp.rotation.z = hourAngle
    for (const mp of minuteHandPivots) mp.rotation.z = minAngle
    fountainCrest.position.y = 0.86 + Math.sin(elapsed * 4.5) * 0.06
    fountainCrest.scale.setScalar(0.95 + Math.sin(elapsed * 6.2) * 0.09)

    // 1c. 实时 3D 天气粒子动画（晴空金尘 / 微风花瓣 / 细雨银丝 / 瑞雪绒球）
    const pDummy = new THREE.Object3D()
    for (let i = 0; i < WEATHER_COUNT; i += 1) {
      const s = weatherSeeds[i]!
      if (currentWeather === 'rain') {
        const y = 15.5 - (((elapsed * 14.5 * s.speed + s.oy) % 16.2 + 16.2) % 16.2)
        const x = currentPlinthCenter.x + s.ox - (15.5 - y) * 0.22
        const z = currentPlinthCenter.y + s.oz
        pDummy.position.set(x, y, z)
        pDummy.rotation.set(0, 0, -0.22)
        pDummy.scale.set(0.038, 0.84, 0.038)
      } else if (currentWeather === 'snow') {
        const y = 15.0 - (((elapsed * 2.4 * s.speed + s.oy) % 15.6 + 15.6) % 15.6)
        const x = currentPlinthCenter.x + s.ox + Math.sin(elapsed * 1.4 + s.phase) * 0.85
        const z = currentPlinthCenter.y + s.oz + Math.cos(elapsed * 1.1 + s.phase) * 0.65
        pDummy.position.set(x, y, z)
        pDummy.rotation.set(0, 0, 0)
        pDummy.scale.setScalar(0.095)
      } else if (currentWeather === 'breeze') {
        const x =
          currentPlinthCenter.x -
          19 +
          (((elapsed * 3.2 * s.speed + s.ox + 19) % 38 + 38) % 38)
        const y = 1.2 + ((s.oy + Math.sin(elapsed * 1.8 + s.phase) * 1.1) % 9.5)
        const z = currentPlinthCenter.y + s.oz * 0.85 + Math.cos(elapsed * 1.5 + s.phase) * 0.9
        pDummy.position.set(x, y, z)
        pDummy.rotation.set(elapsed * 2 + s.phase, elapsed * 1.4, 0.4)
        pDummy.scale.set(0.11, 0.03, 0.075)
      } else {
        // 晴朗暖阳浮尘 / 星夜萤火微光
        const activeCount = currentPhase === 'night' ? 75 : 55
        if (i >= activeCount) {
          pDummy.scale.setScalar(0.0001)
          pDummy.position.set(0, -20, 0)
        } else {
          const y = 0.8 + ((s.oy * 0.55 + elapsed * 0.35 * s.speed) % 7.5)
          const x = currentPlinthCenter.x + s.ox * 0.72 + Math.sin(elapsed * 0.7 + s.phase) * 0.5
          const z = currentPlinthCenter.y + s.oz * 0.72 + Math.cos(elapsed * 0.6 + s.phase) * 0.5
          pDummy.position.set(x, y, z)
          pDummy.rotation.set(0, 0, 0)
          const pulse = 0.045 + Math.abs(Math.sin(elapsed * 2.1 + s.phase)) * 0.032
          pDummy.scale.setScalar(pulse)
        }
      }
      pDummy.updateMatrix()
      weatherInst.setMatrixAt(i, pDummy.matrix)
    }
    weatherInst.instanceMatrix.needsUpdate = true

    // 2. 房间弹性生成、删除收缩与平滑位移聚拢
    for (const [id, actor] of [...roomActors.entries()]) {
      if (actor.removing) {
        actor.removeProgress = Math.min(1, actor.removeProgress + dt / 0.32)
        const s = Math.max(0.01, 1 - easeInCubic(actor.removeProgress))
        actor.group.scale.setScalar(s)
        actor.labelEl.style.opacity = String(Math.max(0, 1 - actor.removeProgress * 1.4))
        if (actor.removeProgress >= 1) {
          disposeRoomActor(actor)
          roomActors.delete(id)
        }
        continue
      }
      if (actor.spawnProgress < 1) {
        actor.spawnProgress = Math.min(1, actor.spawnProgress + dt / 0.44)
        actor.group.scale.setScalar(Math.max(0.02, easeOutBack(actor.spawnProgress)))
      }
      actor.group.position.lerp(actor.targetPos, smoothLerp)
    }

    // 3. 陶土小人走路寻路、摆臂踢腿与上下微跳动画
    for (const [id, actor] of [...employeeActors.entries()]) {
      if (actor.removing) {
        actor.removeProgress = Math.min(1, actor.removeProgress + dt / 0.28)
        const s = Math.max(0.01, 1 - easeInCubic(actor.removeProgress))
        actor.group.scale.setScalar(s)
        actor.bubbleEl.style.opacity = String(Math.max(0, 1 - actor.removeProgress * 1.5))
        if (actor.removeProgress >= 1) {
          disposeEmployeeActor(actor)
          employeeActors.delete(id)
        }
        continue
      }

      if (actor.spawnProgress < 1) {
        actor.spawnProgress = Math.min(1, actor.spawnProgress + dt / 0.36)
        actor.group.scale.setScalar(Math.max(0.02, easeOutBack(actor.spawnProgress)))
      }

      if (actor.aiHaloMesh) {
        actor.aiHaloMesh.rotation.z += dt * 1.4
      }
      if (actor.aiOuterRingMesh) {
        actor.aiOuterRingMesh.rotation.z -= dt * 0.85
      }

      const room = roomActors.get(actor.currentDeptId)
      const targetWp = actor.waypoints[0]
      if (targetWp) {
        const dx = targetWp.x - actor.group.position.x
        const dz = targetWp.z - actor.group.position.z
        const dist = Math.hypot(dx, dz)
        const isTransferring = actor.waypoints.length > 1
        const speed = isTransferring ? 3.8 : actor.data.status === 'break' ? 1.35 : 1.85

        if (dist > 0.08) {
          const step = Math.min(dist, speed * dt)
          actor.group.position.x += (dx / dist) * step
          actor.group.position.z += (dz / dist) * step

          // 朝向平滑转向前进方向
          const desiredYaw = Math.atan2(dx, dz)
          let deltaYaw = desiredYaw - actor.bodyGroup.rotation.y
          while (deltaYaw > Math.PI) deltaYaw -= Math.PI * 2
          while (deltaYaw < -Math.PI) deltaYaw += Math.PI * 2
          actor.bodyGroup.rotation.y += deltaYaw * Math.min(1, dt * 10)

          // 腿臂交替摆动 + 身体轻快上下微跳
          actor.walkPhase += dt * (isTransferring ? 13 : 9.2)
          const swing = Math.sin(actor.walkPhase)
          actor.leftLegPivot.rotation.x = swing * 0.56
          actor.rightLegPivot.rotation.x = -swing * 0.56
          actor.leftArmPivot.rotation.x = -swing * 0.46
          actor.rightArmPivot.rotation.x = swing * 0.46
          actor.bodyGroup.position.y = Math.abs(swing) * 0.075
        } else {
          actor.waypoints.shift()
          if (actor.waypoints.length === 0) {
            if (room && !actor.isAI) {
              const deskPt = deskSeatPosInRoom(room.targetPos, actor.slotIdx)
              actor.atDesk = Math.hypot(actor.group.position.x - deskPt.x, actor.group.position.z - deskPt.z) < 0.35
            }
            actor.pauseTimer = 2.6 + (hashString(actor.id + String(Math.floor(elapsed))) % 18) * 0.22
          }
        }
      } else {
        if (actor.atDesk && !actor.isAI) {
          // 在专属工位前朝向电脑屏幕（yaw = Math.PI），零穿模端正办公/待命
          let deltaYaw = Math.PI - actor.bodyGroup.rotation.y
          while (deltaYaw > Math.PI) deltaYaw -= Math.PI * 2
          while (deltaYaw < -Math.PI) deltaYaw += Math.PI * 2
          actor.bodyGroup.rotation.y += deltaYaw * Math.min(1, dt * 8)
        }

        if (actor.data.status === 'offline') {
          actor.bodyGroup.position.y = 0
          actor.leftLegPivot.rotation.x *= 0.82
          actor.rightLegPivot.rotation.x *= 0.82
          actor.leftArmPivot.rotation.x *= 0.82
          actor.rightArmPivot.rotation.x *= 0.82
          continue
        }

        // 驻足工作敲键盘 / 交流微动，倒计时结束后前往下一个无碰撞安全点
        actor.bodyGroup.position.y = Math.sin(elapsed * 2.6 + actor.walkPhase) * 0.018
        actor.leftLegPivot.rotation.x *= 0.82
        actor.rightLegPivot.rotation.x *= 0.82
        actor.leftArmPivot.rotation.x =
          actor.data.status === 'working' && actor.atDesk
            ? -0.48 + Math.sin(elapsed * 9 + actor.walkPhase) * 0.09
            : actor.leftArmPivot.rotation.x * 0.85
        actor.rightArmPivot.rotation.x =
          actor.data.status === 'working' && actor.atDesk
            ? -0.48 - Math.sin(elapsed * 9 + actor.walkPhase) * 0.09
            : actor.rightArmPivot.rotation.x * 0.85

        actor.pauseTimer -= dt
        if (actor.pauseTimer <= 0 && room) {
          const nextSeed = hashString(actor.id) + Math.floor(elapsed * 13.7)
          actor.waypoints.push(safeSpotInRoom(room.group.position, actor.data.status, actor.slotIdx, nextSeed))
          actor.atDesk = false
        }
      }
    }

    // 4. 相机平滑取景
    if (cameraAutoFraming) {
      if (Math.abs(camera.zoom - desiredZoom) > 0.002) {
        camera.zoom = THREE.MathUtils.lerp(camera.zoom, desiredZoom, smoothLerp)
        camera.updateProjectionMatrix()
        lightingPipeline.syncCamera()
      }
      const prevTarget = controls.target.clone()
      controls.target.lerp(desiredTarget, smoothLerp)
      const deltaTarget = controls.target.clone().sub(prevTarget)
      camera.position.add(deltaTarget)
    }

    controls.update()
    lightingPipeline.render()
    labelRenderer.render(scene, camera)
    deoverlapLabels(0.28)
  }

  const projScratch = new THREE.Vector3()
  function deoverlapLabels(alpha: number): void {
    const viewW = Math.max(320, container.clientWidth || 960)
    const viewH = Math.max(240, container.clientHeight || 640)
    const compactZoom = camera.zoom < 1.18

    const roomRects: Array<{ x: number; y: number; hw: number; hh: number }> = []
    for (const r of roomActors.values()) {
      if (r.removing) continue
      r.labelObj.getWorldPosition(projScratch)
      projScratch.project(camera)
      roomRects.push({
        x: (projScratch.x * 0.5 + 0.5) * viewW,
        y: (-projScratch.y * 0.5 + 0.5) * viewH,
        hw: 96,
        hh: 18,
      })
    }

    const empNodes: Array<{
      actor: EmployeeActor
      baseX: number
      baseY: number
      x: number
      y: number
      hw: number
      hh: number
      pinned: boolean
    }> = []

    for (const emp of employeeActors.values()) {
      if (emp.removing) continue
      const isSel = currentSelection?.kind === 'employee' && currentSelection.id === emp.id
      const isHov = hoveredPick?.kind === 'employee' && hoveredPick.id === emp.id
      const isMatch = searchActive && matchedEmployeeIds.has(emp.id)
      const highlighted = isSel || isHov || isMatch
      const wantCompact = compactZoom && !highlighted
      if (emp.bubbleEl.classList.contains('is-compact') !== wantCompact) {
        emp.bubbleEl.classList.toggle('is-compact', wantCompact)
      }
      emp.bubbleObj.getWorldPosition(projScratch)
      projScratch.project(camera)
      const bx = (projScratch.x * 0.5 + 0.5) * viewW
      const by = (-projScratch.y * 0.5 + 0.5) * viewH
      empNodes.push({
        actor: emp,
        baseX: bx,
        baseY: by,
        x: bx,
        y: by,
        hw: wantCompact ? 42 : 76,
        hh: 14,
        pinned: highlighted,
      })
    }

    for (let iter = 0; iter < 3; iter += 1) {
      for (const n of empNodes) {
        for (const rr of roomRects) {
          const ox = n.hw + rr.hw + 6 - Math.abs(n.x - rr.x)
          const oy = n.hh + rr.hh + 5 - Math.abs(n.y - rr.y)
          if (ox > 0 && oy > 0) {
            if (oy <= ox * 0.85) {
              n.y += (n.y >= rr.y ? 1 : -1) * oy
            } else {
              n.x += (n.x >= rr.x ? 1 : -1) * ox
            }
          }
        }
      }
      for (let i = 0; i < empNodes.length; i += 1) {
        const a = empNodes[i]!
        for (let j = i + 1; j < empNodes.length; j += 1) {
          const b = empNodes[j]!
          const ox = a.hw + b.hw + 6 - Math.abs(a.x - b.x)
          const oy = a.hh + b.hh + 4 - Math.abs(a.y - b.y)
          if (ox > 0 && oy > 0) {
            const dirY = a.y === b.y ? (i % 2 === 0 ? -1 : 1) : a.y < b.y ? -1 : 1
            const dirX = a.x === b.x ? (i % 2 === 0 ? -1 : 1) : a.x < b.x ? -1 : 1
            if (oy <= ox) {
              const pushY = oy * 0.54
              if (!a.pinned) a.y += dirY * pushY
              if (!b.pinned) b.y -= dirY * pushY
            } else {
              const pushX = ox * 0.54
              if (!a.pinned) a.x += dirX * pushX
              if (!b.pinned) b.x -= dirX * pushX
            }
          }
        }
      }
    }

    for (const n of empNodes) {
      const targetNx = THREE.MathUtils.clamp(n.x - n.baseX, -58, 58)
      const targetNy = THREE.MathUtils.clamp(n.y - n.baseY, -34, 34)
      n.actor.nudgeX = alpha >= 1 ? targetNx : THREE.MathUtils.lerp(n.actor.nudgeX, targetNx, alpha)
      n.actor.nudgeY = alpha >= 1 ? targetNy : THREE.MathUtils.lerp(n.actor.nudgeY, targetNy, alpha)
      n.actor.bubbleEl.style.marginLeft = `${n.actor.nudgeX.toFixed(1)}px`
      n.actor.bubbleEl.style.marginTop = `${n.actor.nudgeY.toFixed(1)}px`
    }
  }

  rafId = requestAnimationFrame(animate)

  return {
    syncFromSnapshot,
    resetCamera() {
      desiredTarget.copy(homeTarget)
      const activeRooms = [...roomActors.values()].filter((r) => !r.removing).map((r) => r.data)
      updatePlinthTargetFromRooms(activeRooms)
      camera.position.copy(desiredTarget).add(isometricOffset(CAMERA_DIST))
      cameraAutoFraming = true
    },
    focusEntity(target: SimSelection) {
      if (!target) return
      const w = Math.max(320, container.clientWidth || 960)
      const h = Math.max(240, container.clientHeight || 640)
      const asp = w / h
      if (target.kind === 'department') {
        const r = roomActors.get(target.id)
        if (!r) return
        desiredTarget.set(r.targetPos.x, 1.15, r.targetPos.z)
        desiredZoom = Math.min(1.28, Math.max(0.75, asp * 1.05))
        camera.position.copy(desiredTarget).add(isometricOffset(CAMERA_DIST))
        cameraAutoFraming = true
      } else {
        const e = employeeActors.get(target.id)
        if (!e) return
        desiredTarget.set(e.group.position.x, 0.85, e.group.position.z)
        desiredZoom = Math.min(1.5, Math.max(0.95, asp * 1.25))
        camera.position.copy(desiredTarget).add(isometricOffset(CAMERA_DIST))
        cameraAutoFraming = true
      }
    },
    setNightMode(night: boolean) {
      this.setAtmosphere(night ? 'night' : 'day', currentWeather)
    },
    setAtmosphere(phase: IsometricTimePhase, weather: IsometricWeather) {
      currentPhase = phase
      currentWeather = weather
      nightMode = phase === 'night'

      const palettes: Record<
        IsometricTimePhase,
        {
          bg: string
          hemiSky: string
          hemiGround: string
          hemiInt: number
          dirColor: string
          dirInt: number
          bounceInt: number
          roomLamp: number
          streetLamp: number
          exposure: number
        }
      > = {
        morning: {
          bg: '#f2e4d8',
          hemiSky: '#fff7f0',
          hemiGround: '#c4a68a',
          hemiInt: 0.58,
          dirColor: '#ffdfb8',
          dirInt: 2.15,
          bounceInt: 0.2,
          roomLamp: 0.3,
          streetLamp: 0.2,
          exposure: 0.97,
        },
        day: {
          bg: '#eadfce',
          hemiSky: '#fffdf8',
          hemiGround: '#b89a7c',
          hemiInt: 0.54,
          dirColor: '#fff1d6',
          dirInt: 2.38,
          bounceInt: 0.18,
          roomLamp: 0,
          streetLamp: 0,
          exposure: 0.96,
        },
        dusk: {
          bg: '#dec3b0',
          hemiSky: '#ffd7ba',
          hemiGround: '#8c6954',
          hemiInt: 0.46,
          dirColor: '#ff9e5e',
          dirInt: 1.95,
          bounceInt: 0.14,
          roomLamp: 1.45,
          streetLamp: 1.65,
          exposure: 0.95,
        },
        night: {
          bg: '#182236',
          hemiSky: '#476099',
          hemiGround: '#141622',
          hemiInt: 0.32,
          dirColor: '#7ea0f0',
          dirInt: 0.55,
          bounceInt: 0.08,
          roomLamp: 2.85,
          streetLamp: 2.35,
          exposure: 0.94,
        },
      }

      const p = palettes[phase]
      const bgCol = new THREE.Color(p.bg)
      if (weather === 'rain') {
        bgCol.lerp(
          new THREE.Color(phase === 'night' ? '#0f172a' : phase === 'dusk' ? '#6d7f96' : '#8fa5bd'),
          0.36,
        )
      } else if (weather === 'snow') {
        bgCol.lerp(new THREE.Color(phase === 'night' ? '#1e293b' : '#eef2f6'), 0.26)
      }
      scene.background = bgCol
      hemiLight.color.set(p.hemiSky)
      hemiLight.groundColor.set(p.hemiGround)
      hemiLight.intensity = weather === 'rain' ? p.hemiInt * 1.08 : p.hemiInt
      mainDirLight.color.set(p.dirColor)
      mainDirLight.intensity = weather === 'rain' ? p.dirInt * 0.72 : p.dirInt
      bounceDirLight.intensity = p.bounceInt
      renderer.toneMappingExposure = p.exposure
      lightingPipeline.setNightEnvironment(phase === 'night')

      // 更新天气粒子颜色与透明度
      if (weather === 'rain') {
        weatherParticleMat.color.set('#e0f2fe')
        weatherParticleMat.opacity = phase === 'dusk' ? 0.86 : 0.78
      } else if (weather === 'snow') {
        weatherParticleMat.color.set('#ffffff')
        weatherParticleMat.opacity = 0.88
      } else if (weather === 'breeze') {
        weatherParticleMat.color.set('#fbcfe8')
        weatherParticleMat.opacity = 0.82
      } else {
        weatherParticleMat.color.set(phase === 'night' ? '#fde047' : '#fff7d6')
        weatherParticleMat.opacity = phase === 'night' ? 0.78 : 0.52
      }

      const warmOn = phase === 'dusk' || phase === 'night' || weather === 'rain'
      lampBulbMat.emissiveIntensity = warmOn ? 0.95 : 0.15
      clockFaceMat.emissiveIntensity = warmOn ? 0.65 : 0.12
      for (const sl of streetLights) {
        sl.intensity = p.streetLamp
      }
      for (const room of roomActors.values()) {
        room.roomLight.intensity = p.roomLamp
        room.windowGlassMat.emissiveIntensity = warmOn ? 0.52 : 0.06
      }
    },
    setPaused(next: boolean) {
      paused = next
      if (!next) {
        clock.getDelta()
      }
    },
    resize,
    dispose() {
      disposed = true
      cancelAnimationFrame(rafId)
      resizeObserver.disconnect()
      renderer.domElement.removeEventListener('pointermove', onPointerMove)
      renderer.domElement.removeEventListener('pointerdown', onPointerDown)
      renderer.domElement.removeEventListener('pointerup', onPointerUp)
      renderer.domElement.removeEventListener('dblclick', onDoubleClick)
      renderer.domElement.removeEventListener('wheel', onWheel)
      controls.dispose()
      for (const r of roomActors.values()) disposeRoomActor(r)
      roomActors.clear()
      for (const e of employeeActors.values()) disposeEmployeeActor(e)
      employeeActors.clear()
      for (const res of sharedDisposables) res.dispose()
      lightingPipeline.dispose()
      renderer.dispose()
      renderer.domElement.remove()
      labelRenderer.domElement.remove()
    },
  }
}
