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
import { getOfficeUiCopy } from '../../i18n/officeUiCopy.ts'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
import { RoundedBoxGeometry } from 'three/examples/jsm/geometries/RoundedBoxGeometry.js'
import { CSS2DObject, CSS2DRenderer } from 'three/examples/jsm/renderers/CSS2DRenderer.js'

import {
  attachClayWalkRig,
  createClayMaterial,
  getSharedClayMaterial,
  loadClayModelAsset,
  loadClayModelClone,
  subscribeClayAssetReady,
  type ClayWalkUniforms,
} from './OfficeAssetLoader'
import {
  CAMPUS_ZONE_STYLE_OPTIONS,
  resolveCampusZoneStyle,
  resolveOfficeAvatarOption,
  type CampusZoneStyle,
} from './officeCampusModel'
import {
  createOfficeLightingPipeline,
  getContactShadowTexture,
  OVERLAY_NO_AO_LAYER,
} from './OfficeLightingPipeline'
import type { OfficeQualityPreference } from './officeQualityGovernor'
import {
  createOfficeTexturePack,
  sculptClayGeometry,
  toEarthClayColor,
  type StudioBoardTheme,
  type StyleFloorKind,
} from './OfficeTextureFactory'
import {
  EMPLOYEE_STATUS_META,
  resolveRoomLayoutSpec,
  SIM_ROOM_DEPTH,
  SIM_ROOM_WIDTH,
  type RoomLayoutSpec,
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
  viewerUserId?: string
  onSelect?: (picked: IsometricPickEvent | null) => void
  onDoubleSelect?: (picked: IsometricPickEvent) => void
  onHoverChange?: (hovered: IsometricPickEvent | null) => void
}

export type IsometricTimePhase = 'morning' | 'day' | 'dusk' | 'night'
export type IsometricWeather = 'clear' | 'breeze' | 'rain' | 'snow'

/** 真实天气物理数据派生的 3D 视觉氛围调节参数（色温 / 雾感 / 粒子速度与密度 / 曝光）。 */
export interface RealWeatherVisualModifiers {
  colorTempShift: number
  fogDensityMultiplier: number
  particleSpeedMultiplier: number
  particleDensityMultiplier: number
  exposureOffset: number
  wmoCode?: number
}

const NEUTRAL_WEATHER_MODIFIERS: RealWeatherVisualModifiers = {
  colorTempShift: 0,
  fogDensityMultiplier: 1,
  particleSpeedMultiplier: 1,
  particleDensityMultiplier: 1,
  exposureOffset: 0,
}

export interface OfficeIsometricStageHandle {
  syncFromSnapshot: (snapshot: SimRenderSnapshot) => void
  resetCamera: () => void
  focusEntity: (target: SimSelection) => void
  zoomBy?: (factor: number) => void
  panByScreenDelta: (dx: number, dy: number) => void
  setNightMode: (night: boolean) => void
  setAtmosphere: (
    phase: IsometricTimePhase,
    weather: IsometricWeather,
    modifiers?: RealWeatherVisualModifiers,
  ) => void
  setBrand?: (brand: { name?: string; slogan?: string; primaryColor?: string }) => void
  setAvatarSkin?: (skin: 'pets' | 'humanoid') => void
  setViewerUserId?: (userId: string) => void
  setQualityPreference?: (pref: OfficeQualityPreference) => void
  setPaused: (paused: boolean) => void
  resize: () => void
  dispose: () => void
}

const ELEVATION_DEG = 50
const AZIMUTH_DEG = 45
const BASE_FRUSTUM_HALF_H = 13.6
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

/** 低饱和高级大地色系手捏毛衣泥色（鼠尾草、暖陶、燕麦、灰蓝、枯玫瑰、姜黄、青苔、亚麻） */
const SWEATER_MACARONS = [
  '#8fa899',
  '#8ca1b5',
  '#cf9679',
  '#a99bb8',
  '#c89ba0',
  '#cfa974',
  '#8da687',
  '#8da8b0',
] as const

const HAIR_CLAY_TONES = ['#5a4538', '#443832', '#7e5a44', '#504e54', '#6b4e3d'] as const

function resolveDepartmentSetpieceModel(style: CampusZoneStyle): string {
  const found = CAMPUS_ZONE_STYLE_OPTIONS.find((item) => item.value === style)
  return found?.setpieceModel || 'dept-setpiece-product.glb'
}

function resolveDepartmentPropModel(dept: SimDepartmentView, zStyle: string): string {
  const resolved = resolveCampusZoneStyle({ zone_style: zStyle, is_hq: dept.isHq, name: dept.name })
  if (resolved === 'executive_oak') return 'prop-executive.glb'
  if (resolved === 'tech_lab') return 'prop-engineering.glb'
  if (resolved === 'creative_terrazzo' || resolved === 'media_studio') return 'prop-design.glb'
  if (resolved === 'product_atelier') return 'prop-product.glb'
  if (resolved === 'finance_vault') return 'prop-finance.glb'
  if (resolved === 'ops_command') return 'prop-ops.glb'
  if (resolved === 'hr_bookcafe') return 'prop-sales.glb'
  const n = dept.name || ''
  if (/财务|审计|风控|采购|会计|投融资/i.test(n)) return 'prop-finance.glb'
  if (/销售|市场|商务|营销|公关|增长|品牌/i.test(n)) return 'prop-sales.glb'
  return 'prop-general.glb'
}

interface RoomActor {
  id: string
  data: SimDepartmentView
  layout: RoomLayoutSpec
  group: THREE.Group
  targetPos: THREE.Vector3
  floorMat: THREE.MeshPhysicalMaterial
  roomWallMat: THREE.MeshPhysicalMaterial
  carpetMat: THREE.MeshPhysicalMaterial
  trimMat: THREE.MeshPhysicalMaterial
  chairMat: THREE.MeshPhysicalMaterial
  windowGlassMat: THREE.MeshPhysicalMaterial
  coveLightMat: THREE.MeshPhysicalMaterial
  highlightRingMat: THREE.MeshBasicMaterial
  roomLight: THREE.PointLight
  labelObj: CSS2DObject
  labelEl: HTMLDivElement
  pickMesh: THREE.Mesh
  disposables: Array<{ dispose: () => void }>
  spawnProgress: number
  removing: boolean
  removeProgress: number
  /** 软泥点击/悬停阻尼回弹弹簧态 */
  squishVal: number
  squishVel: number
}

interface EmployeeActor {
  id: string
  data: SimEmployee
  isAI: boolean
  slotIdx: number
  currentDeptId: string
  group: THREE.Group
  bodyGroup: THREE.Group
  proceduralBodyGroup: THREE.Group
  glbPetGroup: THREE.Group
  glbHumanGroup: THREE.Group
  glbAiGroup: THREE.Group
  petLoaded: boolean
  humanLoaded: boolean
  aiLoaded: boolean
  hashSeed: number
  activeAvatarSignature: string
  glbMat: THREE.MeshStandardMaterial | null
  glbHumanMat: THREE.MeshStandardMaterial | null
  glbWalkUniforms: ClayWalkUniforms | null
  glbHumanWalkUniforms: ClayWalkUniforms | null
  sweaterMat: THREE.MeshPhysicalMaterial
  headMat: THREE.MeshPhysicalMaterial
  leftArmPivot: THREE.Group
  rightArmPivot: THREE.Group
  leftLegPivot: THREE.Group
  rightLegPivot: THREE.Group
  aiHaloMesh: THREE.Mesh | null
  aiOuterRingMesh: THREE.Mesh | null
  selfHaloMesh: THREE.Mesh | null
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
  /** 软泥点击/落地 Q 弹阻尼回弹弹簧态 */
  squishVal: number
  squishVel: number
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
  let currentAvatarSkin: 'pets' | 'humanoid' = 'pets'
  let currentViewerUserId = (options.viewerUserId || '').trim()

  function isSelfEmployee(emp: SimEmployee): boolean {
    return Boolean(!emp.isAI && currentViewerUserId && emp.backendUserId === currentViewerUserId)
  }

  function syncActorSkinVisibility(actor: EmployeeActor): void {
    if (actor.isAI) {
      const useGlbAi = actor.aiLoaded
      actor.glbAiGroup.visible = useGlbAi
      actor.glbPetGroup.visible = false
      actor.glbHumanGroup.visible = false
      actor.proceduralBodyGroup.visible = !useGlbAi
      if (actor.selfHaloMesh) actor.selfHaloMesh.visible = false
      return
    }
    actor.glbAiGroup.visible = false
    const selfFlag = isSelfEmployee(actor.data)
    if (actor.selfHaloMesh) {
      actor.selfHaloMesh.visible = selfFlag
    }
    // 其他真人同事统一展示和谐 Q 版中性人物（avatar-colleague-uniform.glb），仅本人展示自定义模板或萌宠
    if (!selfFlag) {
      actor.glbHumanGroup.visible = actor.humanLoaded
      actor.glbPetGroup.visible = false
      actor.proceduralBodyGroup.visible = !actor.humanLoaded
      return
    }
    const customOpt = resolveOfficeAvatarOption(actor.data.avatarVariant)
    if (customOpt?.kind === 'human') {
      actor.glbHumanGroup.visible = actor.humanLoaded
      actor.glbPetGroup.visible = false
      actor.proceduralBodyGroup.visible = !actor.humanLoaded
      return
    }
    if (customOpt?.kind === 'pet') {
      actor.glbPetGroup.visible = actor.petLoaded
      actor.glbHumanGroup.visible = false
      actor.proceduralBodyGroup.visible = !actor.petLoaded
      return
    }
    if (currentAvatarSkin === 'humanoid') {
      actor.glbHumanGroup.visible = actor.humanLoaded
      actor.glbPetGroup.visible = false
      actor.proceduralBodyGroup.visible = !actor.humanLoaded
      return
    }
    const useGlbPet = actor.petLoaded
    actor.glbPetGroup.visible = useGlbPet
    actor.glbHumanGroup.visible = false
    actor.proceduralBodyGroup.visible = !useGlbPet
  }
  let currentPhase: IsometricTimePhase = 'day'
  let currentWeather: IsometricWeather = 'clear'
  let currentWeatherModifiers: RealWeatherVisualModifiers = { ...NEUTRAL_WEATHER_MODIFIERS }
  let weatherElapsed = 0
  let currentColdFactor = 0
  let currentWarmFactor = 0
  let currentWetness = 0
  let currentMistStrength = 0
  let currentIsCloudyWmo = false
  let currentBaseDirInt = 2.08
  let currentSunBeamPeakOpacity = 0
  let currentWindRibbonPeakOpacity = 0

  const scene = new THREE.Scene()
  const initBgColor = new THREE.Color('#e6ded2')
  scene.background = initBgColor
  // 少量低对比柔和环境雾，自然拉开微缩陶土沙盘远近空气感
  const sceneFog = new THREE.FogExp2(initBgColor.getHex(), 0.0042)
  scene.fog = sceneFog

  const initW = Math.max(320, container.clientWidth || 960)
  const initH = Math.max(240, container.clientHeight || 640)
  const aspect = initW / initH
  const isCompactDevice = initW < 820
  const initPixelRatio = Math.min(window.devicePixelRatio || 1, isCompactDevice ? 1.35 : 1.75)

  // 1. 正交等距相机：严格俯仰 50°、方位 45°（正值 near/far 确保 24-bit 深度缓冲与 GTAO 遮蔽精度；far=280 支持 25+ 部门大园区）
  const camera = new THREE.OrthographicCamera(
    -BASE_FRUSTUM_HALF_H * aspect,
    BASE_FRUSTUM_HALF_H * aspect,
    BASE_FRUSTUM_HALF_H,
    -BASE_FRUSTUM_HALF_H,
    2.0,
    280.0,
  )
  const homeTarget = new THREE.Vector3(0, 0.4, 0)
  camera.position.copy(homeTarget).add(isometricOffset(CAMERA_DIST))
  camera.zoom = 1.0
  camera.lookAt(homeTarget)
  camera.updateProjectionMatrix()

  // 2. WebGL 渲染器（自适应移动/桌面阴影分辨率 + PCFSoftShadowMap + GTAO + ACES 自然色调映射）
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

  // 4. OrbitControls（加重陶土转盘厚重阻尼感，拖拽松手平滑缓冲回弹）
  const controls = new OrbitControls(camera, renderer.domElement)
  controls.target.copy(homeTarget)
  controls.enableDamping = true
  controls.dampingFactor = 0.062
  controls.enablePan = true
  controls.panSpeed = 0.72
  controls.rotateSpeed = 0.5
  controls.zoomSpeed = 0.82
  // 初始 minZoom 设为保守值，首次 autoFrameCamera 执行后会立即更新为全景缩放值。
  controls.minZoom = 0.5
  controls.maxZoom = 7.5
  controls.minPolarAngle = THREE.MathUtils.degToRad(24)
  controls.maxPolarAngle = THREE.MathUtils.degToRad(68)
  controls.update()

  // 5. 柔和泥塑棚拍漫反射布光（宽柔主光 + 大地暖补光 + 柔和边缘背补光，拒绝生硬硬影）
  const hemiLight = new THREE.HemisphereLight('#fdf9f2', '#b39980', 0.64)
  scene.add(hemiLight)

  const mainDirLight = new THREE.DirectionalLight('#fff2dd', 2.08)
  mainDirLight.position.set(-22, 33, 19)
  mainDirLight.castShadow = true
  const shadowRes = isCompactDevice ? 2048 : 4096
  mainDirLight.shadow.mapSize.set(shadowRes, shadowRes)
  mainDirLight.shadow.camera.left = -26
  mainDirLight.shadow.camera.right = 26
  mainDirLight.shadow.camera.top = 26
  mainDirLight.shadow.camera.bottom = -26
  mainDirLight.shadow.camera.near = 4
  mainDirLight.shadow.camera.far = 115
  mainDirLight.shadow.bias = -0.0002
  mainDirLight.shadow.normalBias = 0.01
  mainDirLight.shadow.radius = 3.8
  scene.add(mainDirLight)
  scene.add(mainDirLight.target)

  const bounceDirLight = new THREE.DirectionalLight('#fae2c8', 0.3)
  bounceDirLight.position.set(24, 16, -20)
  scene.add(bounceDirLight)

  // 6. 纯手工黏土 / 陶土摆件材质工厂（严格 metalness=0、高粗糙度、凸起极微弱绒面提亮、零金属零玻璃）
  const sharedDisposables: Array<{ dispose: () => void }> = []
  const trackShared = <T extends { dispose: () => void }>(res: T): T => {
    sharedDisposables.push(res)
    return res
  }

  const maxAniso = renderer.capabilities?.getMaxAnisotropy?.() ?? 4
  const texPack = trackShared(createOfficeTexturePack(maxAniso))

  function createClayMat(
    opts: {
      color: THREE.ColorRepresentation
      map?: THREE.Texture | null
      bumpMap?: THREE.Texture | null
      bumpScale?: number
      roughness?: number
      sheen?: number
      emissive?: THREE.ColorRepresentation
      emissiveMap?: THREE.Texture | null
      emissiveIntensity?: number
    },
    tracker: <T extends { dispose: () => void }>(res: T) => T = trackShared,
  ): THREE.MeshPhysicalMaterial {
    return tracker(
      new THREE.MeshPhysicalMaterial({
        color: opts.color,
        map: opts.map !== undefined ? opts.map : texPack.clayColorShiftMap,
        bumpMap: opts.bumpMap !== undefined ? opts.bumpMap : texPack.clayPinchBumpMap,
        bumpScale: opts.bumpScale ?? 0.015,
        roughness: opts.roughness ?? 1.0,
        roughnessMap: texPack.clayRoughnessMap,
        metalness: 0,
        sheen: opts.sheen ?? 0.16,
        sheenRoughness: 0.78,
        sheenColor: new THREE.Color('#fff5e6'),
        emissive: opts.emissive !== undefined ? new THREE.Color(opts.emissive) : new THREE.Color('#000000'),
        emissiveMap: opts.emissiveMap ?? null,
        emissiveIntensity: opts.emissiveIntensity ?? 0,
      }),
    )
  }

  // 低饱和大地色系陶土底盘（苔绿素泥外盘 + 窑烧砂岩厚边 + 手工陶砖大堂台面）
  const baseMeadowMat = createClayMat({ color: '#c4cab5', bumpScale: 0.02 })
  const basePlinthMat = createClayMat({
    color: '#efe7db',
    map: texPack.clayStoneTileMap,
    bumpMap: texPack.clayStoneTileBump,
    bumpScale: 0.022,
  })
  const baseRimMat = createClayMat({ color: '#c9b39a', bumpScale: 0.018 })
  const darkClayMat = createClayMat({ color: '#6b5e54', bumpScale: 0.016 })
  const warmOchreClayMat = createClayMat({ color: '#cfa97c', bumpScale: 0.016 })
  const rawLinenClayMat = createClayMat({ color: '#e6dccb', bumpScale: 0.015 })
  const terracottaClayMat = createClayMat({ color: '#c78568', bumpScale: 0.018 })
  const woodFloorSharedMat = createClayMat({
    color: '#e8d7c2',
    map: texPack.clayWoodMap,
    bumpMap: texPack.clayWoodBump,
    bumpScale: 0.022,
  })
  const carvedWoodClayMat = createClayMat({
    color: '#b48c6a',
    map: texPack.clayWoodMap,
    bumpMap: texPack.clayWoodBump,
    bumpScale: 0.024,
  })
  // Blender 精雕多层胡桃木展台与岩层草甸沙盘专属顶点色陶土材质（保留 COLOR_0 多彩细节并联动昼夜/雨雪湿光）
  const dioramaVertexClayMat = trackShared(
    new THREE.MeshPhysicalMaterial({
      color: '#ffffff',
      vertexColors: true,
      bumpMap: texPack.clayPinchBumpMap,
      bumpScale: 0.012,
      roughness: 0.85,
      roughnessMap: texPack.clayRoughnessMap,
      metalness: 0,
      sheen: 0.14,
      sheenRoughness: 0.8,
      sheenColor: new THREE.Color('#fff5e6'),
    }),
  )

  const baseGroup = new THREE.Group()
  const proceduralBaseGroup = new THREE.Group()
  baseGroup.add(proceduralBaseGroup)

  const meadowSlab = new THREE.Mesh(
    trackShared(sculptClayGeometry(new RoundedBoxGeometry(1, 0.46, 1, 5, 0.2), { amplitude: 0.008, seed: 1.1 })),
    baseMeadowMat,
  )
  meadowSlab.position.y = -0.53
  meadowSlab.receiveShadow = true
  proceduralBaseGroup.add(meadowSlab)

  const courtyardRim = new THREE.Mesh(
    trackShared(sculptClayGeometry(new RoundedBoxGeometry(1, 0.28, 1, 5, 0.13), { amplitude: 0.006, seed: 2.3 })),
    baseRimMat,
  )
  courtyardRim.position.y = -0.26
  courtyardRim.receiveShadow = true
  courtyardRim.castShadow = true
  proceduralBaseGroup.add(courtyardRim)

  const courtyardTop = new THREE.Mesh(
    trackShared(sculptClayGeometry(new RoundedBoxGeometry(1, 0.18, 1, 5, 0.08), { amplitude: 0.004, seed: 3.1 })),
    basePlinthMat,
  )
  courtyardTop.position.y = -0.09
  courtyardTop.receiveShadow = true
  proceduralBaseGroup.add(courtyardTop)

  // 任务209/A115：Blender 5.3 非对称自然断层层岩沙盘岛 + 蜿蜒青石踏步 + 6 组完全不对称故事化微缩景观（零克隆）
  const blenderDioramaGroup = new THREE.Group()
  baseGroup.add(blenderDioramaGroup)
  const DIORAMA_PEDESTAL_HEIGHT = 2.38
  const DIORAMA_OUTER_PAD = 11.8
  let blenderPedestalMesh: THREE.Mesh | null = null
  let blenderPedestalUnitSize = { width: 1, height: 0.0843, depth: 0.72 }
  let blenderFrontStairsMesh: THREE.Mesh | null = null
  let blenderStairsUnitHeight = 0.389
  interface VignetteSlot {
    file: string
    mesh: THREE.Mesh | null
    unitWidth: number
  }
  const vignetteSlots: Record<
    'koi' | 'cafe' | 'maple' | 'pine' | 'grove' | 'busstop',
    VignetteSlot
  > = {
    koi: { file: 'landscape-koi-bridge.glb', mesh: null, unitWidth: 1 },
    cafe: { file: 'landscape-cafe-bikes.glb', mesh: null, unitWidth: 1 },
    maple: { file: 'landscape-maple-tea.glb', mesh: null, unitWidth: 1 },
    pine: { file: 'landscape-pine-falls.glb', mesh: null, unitWidth: 1 },
    grove: { file: 'landscape-side-grove.glb', mesh: null, unitWidth: 1 },
    busstop: { file: 'landscape-side-busstop.glb', mesh: null, unitWidth: 1 },
  }
  const streetLights: THREE.PointLight[] = []
  const stairLanternLights: THREE.PointLight[] = []
  for (const sx of [-1, 1]) {
    const sl = new THREE.PointLight('#ffbf73', 0, 11, 1.5)
    sl.position.set(sx * 2.9, -0.45, 16)
    blenderDioramaGroup.add(sl)
    streetLights.push(sl)
    stairLanternLights.push(sl)
  }

  function syncDioramaPedestalLayout(plinthX: number, plinthZ: number): void {
    meadowSlab.scale.set(plinthX + 5.2, 1, plinthZ + 5.2)
    courtyardRim.scale.set(plinthX + 1.4, 1, plinthZ + 1.4)
    courtyardTop.scale.set(plinthX, 1, plinthZ)
    corridorRunnerX.scale.set(Math.max(4, plinthX - 2.6), 1, 1)
    corridorRunnerX.position.set(0, 0.012, plinthZ * 0.22)

    const outerW = plinthX + DIORAMA_OUTER_PAD
    const outerD = plinthZ + DIORAMA_OUTER_PAD
    if (blenderPedestalMesh) {
      blenderPedestalMesh.scale.set(
        outerW / Math.max(1e-4, blenderPedestalUnitSize.width),
        DIORAMA_PEDESTAL_HEIGHT / Math.max(1e-4, blenderPedestalUnitSize.height),
        outerD / Math.max(1e-4, blenderPedestalUnitSize.depth),
      )
      blenderPedestalMesh.position.set(0, -DIORAMA_PEDESTAL_HEIGHT, 0)
    }
    if (blenderFrontStairsMesh) {
      const stairScaleY = (DIORAMA_PEDESTAL_HEIGHT * 0.99) / Math.max(1e-4, blenderStairsUnitHeight)
      const stairScaleXZ = stairScaleY * THREE.MathUtils.clamp(outerW / 34, 0.96, 1.24)
      blenderFrontStairsMesh.scale.set(stairScaleXZ, stairScaleY, stairScaleY)
      const stairZ = outerD * 0.462
      blenderFrontStairsMesh.position.set(-0.45, -DIORAMA_PEDESTAL_HEIGHT, stairZ)
      stairLanternLights[0]?.position.set(-2.25 * (stairScaleXZ / stairScaleY), -0.32, stairZ + 1.25)
      stairLanternLights[1]?.position.set(+2.15 * (stairScaleXZ / stairScaleY), -0.32, stairZ + 1.25)
    }

    const cornerSpan = THREE.MathUtils.clamp(Math.min(outerW, outerD) * 0.145, 4.0, 5.8)
    const sideSpan = THREE.MathUtils.clamp(Math.min(outerW, outerD) * 0.125, 3.5, 4.9)

    // 超椭圆沙盘岛两侧与前缘宽阔草坡排布，避开后排 2.68m 高墙遮挡，让全部 6 组自然故事造景在 50°/45° 俯视下一览无余
    const placements: ReadonlyArray<{
      key: keyof typeof vignetteSlots
      x: number
      y: number
      z: number
      ry: number
      span: number
    }> = [
      { key: 'koi', x: -outerW * 0.33, y: -0.05, z: +outerD * 0.335, ry: 0.12, span: cornerSpan * 1.04 },
      { key: 'cafe', x: +outerW * 0.33, y: -0.04, z: +outerD * 0.325, ry: -0.22, span: cornerSpan * 0.94 },
      { key: 'maple', x: -outerW * 0.435, y: -0.05, z: -outerD * 0.14, ry: 0.32, span: cornerSpan * 1.02 },
      { key: 'pine', x: +outerW * 0.435, y: -0.05, z: -outerD * 0.14, ry: -0.28, span: cornerSpan },
      { key: 'grove', x: -outerW * 0.425, y: -0.04, z: +outerD * 0.14, ry: 0.08, span: sideSpan },
      { key: 'busstop', x: +outerW * 0.42, y: -0.03, z: +outerD * 0.14, ry: -Math.PI * 0.5, span: sideSpan * 0.76 },
    ]

    for (const p of placements) {
      const slot = vignetteSlots[p.key]
      if (!slot.mesh) continue
      const sc = p.span / Math.max(1e-4, slot.unitWidth)
      slot.mesh.scale.setScalar(sc)
      slot.mesh.position.set(p.x, p.y, p.z)
      slot.mesh.rotation.y = p.ry
    }
  }

  void loadClayModelAsset('diorama-pedestal.glb').then((asset) => {
    if (disposed || !asset) return
    blenderPedestalUnitSize = asset.size
    const mesh = new THREE.Mesh(asset.geometry, dioramaVertexClayMat)
    mesh.castShadow = true
    mesh.receiveShadow = true
    blenderPedestalMesh = mesh
    blenderDioramaGroup.add(mesh)
    proceduralBaseGroup.visible = false
    syncDioramaPedestalLayout(currentPlinthSize.x, currentPlinthSize.y)
    lightingPipeline.render()
  })

  void loadClayModelAsset('diorama-front-stairs.glb').then((asset) => {
    if (disposed || !asset) return
    blenderStairsUnitHeight = asset.size.height
    const mesh = new THREE.Mesh(asset.geometry, dioramaVertexClayMat)
    mesh.castShadow = true
    mesh.receiveShadow = true
    blenderFrontStairsMesh = mesh
    blenderDioramaGroup.add(mesh)
    syncDioramaPedestalLayout(currentPlinthSize.x, currentPlinthSize.y)
    lightingPipeline.render()
  })

  ;(Object.keys(vignetteSlots) as Array<keyof typeof vignetteSlots>).forEach((vKey) => {
    const slot = vignetteSlots[vKey]
    void loadClayModelAsset(slot.file).then((asset) => {
      if (disposed || !asset) return
      slot.unitWidth = Math.max(asset.size.width, asset.size.depth)
      const mesh = new THREE.Mesh(asset.geometry, dioramaVertexClayMat)
      mesh.castShadow = true
      mesh.receiveShadow = true
      slot.mesh = mesh
      blenderDioramaGroup.add(mesh)
      syncDioramaPedestalLayout(currentPlinthSize.x, currentPlinthSize.y)
      lightingPipeline.render()
    })
  })

  // 中央走廊手工嵌泥步石步道（暖砂岩软泥条带，串联前庭与各房间）
  const corridorRunnerMat = createClayMat({
    color: '#d8c5ae',
    map: texPack.clayStoneTileMap,
    bumpMap: texPack.clayStoneTileBump,
    bumpScale: 0.018,
  })
  const corridorRunnerX = new THREE.Mesh(
    trackShared(new RoundedBoxGeometry(1, 0.022, 1.48, 3, 0.01)),
    corridorRunnerMat,
  )
  corridorRunnerX.position.set(0, 0.01, 0)
  corridorRunnerX.receiveShadow = true
  baseGroup.add(corridorRunnerX)
  scene.add(baseGroup)

  const contactTex = getContactShadowTexture()
  const treeLeafMats = [
    createClayMat({ color: '#7d987e', bumpScale: 0.02 }),
    createClayMat({ color: '#91ab8b', bumpScale: 0.02 }),
    createClayMat({ color: '#6d8872', bumpScale: 0.02 }),
  ]

  // 6b. 园区前庭手工陶土微缩庭院：手捏素烧钟塔 + 哑光陶彩水景钵 + 手捏原木泥长椅 + 陶土迎宾台 + 纸灯笼地灯
  const plazaGroup = new THREE.Group()
  const clockTowerMat = createClayMat({ color: '#f1e7d8', bumpScale: 0.018 })
  const clockRoofMat = createClayMat({ color: '#86a296', bumpScale: 0.02 })
  const clockFaceMat = createClayMat({
    color: '#faf4e8',
    emissive: '#ffdca8',
    emissiveIntensity: 0.1,
    bumpScale: 0.008,
  })
  const lampBulbMat = createClayMat({
    color: '#fff3d6',
    emissive: '#ffbc6b',
    emissiveIntensity: 0.34,
    bumpScale: 0.006,
  })
  const waterMat = createClayMat({
    color: '#d8e6e8',
    map: texPack.clayPondMap,
    bumpScale: 0.012,
  })

  // 手工捏塑陶土复古钟楼（加载 Blender 精雕拱窗双面报时钟塔后自动替换程序化几何，保留双面实时走针）
  const clockTower = new THREE.Group()
  clockTower.position.set(-4.35, 0, 0)
  const proceduralClockTower = new THREE.Group()
  clockTower.add(proceduralClockTower)

  const towerPlinth = new THREE.Mesh(
    trackShared(
      sculptClayGeometry(new RoundedBoxGeometry(1.66, 0.38, 1.66, 4, 0.14), { amplitude: 0.018, seed: 7.1 }),
    ),
    baseRimMat,
  )
  towerPlinth.position.y = 0.19
  towerPlinth.castShadow = true
  towerPlinth.receiveShadow = true
  proceduralClockTower.add(towerPlinth)

  const towerShaft = new THREE.Mesh(
    trackShared(
      sculptClayGeometry(new RoundedBoxGeometry(1.18, 2.42, 1.18, 5, 0.18), {
        amplitude: 0.022,
        taperY: 0.08,
        seed: 7.8,
      }),
    ),
    clockTowerMat,
  )
  towerShaft.position.y = 1.52
  towerShaft.castShadow = true
  towerShaft.receiveShadow = true
  proceduralClockTower.add(towerShaft)

  const towerRoof = new THREE.Mesh(
    trackShared(
      sculptClayGeometry(new THREE.ConeGeometry(0.96, 1.02, 16, 4), {
        amplitude: 0.028,
        pinchY: 0.06,
        seed: 8.4,
      }),
    ),
    clockRoofMat,
  )
  towerRoof.position.y = 3.16
  towerRoof.castShadow = true
  proceduralClockTower.add(towerRoof)

  const towerFinial = new THREE.Mesh(
    trackShared(sculptClayGeometry(new THREE.SphereGeometry(0.16, 14, 12), { amplitude: 0.01, seed: 8.9 })),
    warmOchreClayMat,
  )
  towerFinial.position.y = 3.7
  towerFinial.castShadow = true
  proceduralClockTower.add(towerFinial)

  // 双面手工陶泥表盘（+Z 与 +X 朝向，零金属反光；时针分针独立挂载于 clockTower 以兼容 Blender 钟塔表盘）
  const hourHandPivots: THREE.Group[] = []
  const minuteHandPivots: THREE.Group[] = []
  const dialConfigs: Array<{ pos: [number, number, number]; rotY: number }> = [
    { pos: [0, 2.08, 0.595], rotY: 0 },
    { pos: [0.595, 2.08, 0], rotY: Math.PI / 2 },
  ]
  for (const dc of dialConfigs) {
    const procDial = new THREE.Group()
    procDial.position.set(dc.pos[0], dc.pos[1], dc.pos[2])
    procDial.rotation.y = dc.rotY

    const bezel = new THREE.Mesh(
      trackShared(new THREE.TorusGeometry(0.36, 0.052, 12, 28)),
      terracottaClayMat,
    )
    procDial.add(bezel)

    const face = new THREE.Mesh(
      trackShared(new THREE.CylinderGeometry(0.34, 0.34, 0.05, 24)),
      clockFaceMat,
    )
    face.rotation.x = Math.PI / 2
    procDial.add(face)
    proceduralClockTower.add(procDial)

    const handsHolder = new THREE.Group()
    handsHolder.position.set(dc.pos[0], dc.pos[1], dc.pos[2])
    handsHolder.rotation.y = dc.rotY

    const hPivot = new THREE.Group()
    hPivot.position.z = 0.042
    const hBar = new THREE.Mesh(
      trackShared(new RoundedBoxGeometry(0.048, 0.19, 0.028, 2, 0.012)),
      darkClayMat,
    )
    hBar.position.y = 0.075
    hPivot.add(hBar)
    handsHolder.add(hPivot)
    hourHandPivots.push(hPivot)

    const mPivot = new THREE.Group()
    mPivot.position.z = 0.056
    const mBar = new THREE.Mesh(
      trackShared(new RoundedBoxGeometry(0.034, 0.25, 0.024, 2, 0.01)),
      terracottaClayMat,
    )
    mBar.position.y = 0.105
    mPivot.add(mBar)
    handsHolder.add(mPivot)
    minuteHandPivots.push(mPivot)

    clockTower.add(handsHolder)
  }
  void loadClayModelAsset('clock-tower.glb').then((asset) => {
    if (disposed || !asset) return
    const mesh = new THREE.Mesh(asset.geometry, dioramaVertexClayMat)
    mesh.castShadow = true
    mesh.receiveShadow = true
    mesh.scale.setScalar(3.97 / Math.max(1e-4, asset.size.height))
    clockTower.add(mesh)
    proceduralClockTower.visible = false
  })
  plazaGroup.add(clockTower)

  // 手工捏塑椭圆陶土水景钵 + 哑光陶彩水波 + 素烧卵石小雕塑（加载 Blender 庭院喷泉后无缝切换）
  const fountainGroup = new THREE.Group()
  fountainGroup.position.set(0, 0, 0.12)
  const proceduralFountain = new THREE.Group()
  fountainGroup.add(proceduralFountain)

  const fountainBasin = new THREE.Mesh(
    trackShared(
      sculptClayGeometry(new THREE.CylinderGeometry(1.52, 1.62, 0.36, 26, 4), {
        amplitude: 0.026,
        seed: 9.2,
      }),
    ),
    clockTowerMat,
  )
  fountainBasin.scale.set(1.16, 1, 0.86)
  fountainBasin.position.y = 0.18
  fountainBasin.castShadow = true
  fountainBasin.receiveShadow = true
  proceduralFountain.add(fountainBasin)

  const fountainWater = new THREE.Mesh(
    trackShared(new THREE.CylinderGeometry(1.36, 1.36, 0.08, 26)),
    waterMat,
  )
  fountainWater.scale.set(1.14, 1, 0.84)
  fountainWater.position.y = 0.33
  fountainWater.receiveShadow = true
  proceduralFountain.add(fountainWater)

  const fountainPillar = new THREE.Mesh(
    trackShared(
      sculptClayGeometry(new THREE.CylinderGeometry(0.24, 0.36, 0.56, 18, 4), {
        amplitude: 0.018,
        pinchY: 0.08,
        seed: 9.7,
      }),
    ),
    terracottaClayMat,
  )
  fountainPillar.position.y = 0.52
  fountainPillar.castShadow = true
  proceduralFountain.add(fountainPillar)

  // 手捏圆润软陶圆环雕塑（缓慢呼吸浮动）
  const fountainCrest = new THREE.Mesh(
    trackShared(sculptClayGeometry(new THREE.TorusGeometry(0.34, 0.1, 14, 28), { amplitude: 0.015, seed: 10.1 })),
    warmOchreClayMat,
  )
  fountainCrest.position.y = 1.06
  fountainCrest.rotation.y = Math.PI * 0.25
  fountainCrest.castShadow = true
  proceduralFountain.add(fountainCrest)

  void loadClayModelClone('courtyard-fountain.glb', { targetWidth: 3.15 }).then((clone) => {
    if (disposed || !clone) return
    fountainGroup.add(clone.mesh)
    proceduralFountain.visible = false
  })
  plazaGroup.add(fountainGroup)

  // 手工木泥休闲长椅（胖墩圆角木板 + 软泥靠垫）
  const benchWoodMat = createClayMat({
    color: '#cfa880',
    map: texPack.clayWoodMap,
    bumpMap: texPack.clayWoodBump,
    bumpScale: 0.02,
  })
  const plazaBench = new THREE.Group()
  plazaBench.position.set(4.15, 0, 0.14)
  const benchBase = new THREE.Mesh(
    trackShared(sculptClayGeometry(new RoundedBoxGeometry(1.88, 0.26, 0.62, 4, 0.09), { amplitude: 0.014, seed: 11.2 })),
    darkClayMat,
  )
  benchBase.position.y = 0.14
  benchBase.castShadow = true
  plazaBench.add(benchBase)
  const benchSeat = new THREE.Mesh(
    trackShared(sculptClayGeometry(new RoundedBoxGeometry(2.04, 0.14, 0.68, 4, 0.06), { amplitude: 0.012, seed: 11.6 })),
    benchWoodMat,
  )
  benchSeat.position.y = 0.35
  benchSeat.castShadow = true
  benchSeat.receiveShadow = true
  plazaBench.add(benchSeat)
  const benchCushion = new THREE.Mesh(
    trackShared(sculptClayGeometry(new RoundedBoxGeometry(1.24, 0.11, 0.52, 4, 0.05), { amplitude: 0.016, seed: 12.0 })),
    createClayMat({ color: '#ece3d5', map: texPack.clayRugMap, bumpMap: texPack.clayRugBump, bumpScale: 0.018 }),
  )
  benchCushion.position.set(-0.2, 0.46, 0.02)
  benchCushion.castShadow = true
  plazaBench.add(benchCushion)
  plazaGroup.add(plazaBench)

  // 前庭手工陶泥迎宾服务台（圆润倒角素陶体 + 陶泥手刻牌匾 + 小盆栽）
  const receptionDesk = new THREE.Group()
  receptionDesk.position.set(2.85, 0, -1.05)
  const receptionBody = new THREE.Mesh(
    trackShared(
      sculptClayGeometry(new RoundedBoxGeometry(2.12, 0.88, 0.72, 4, 0.14), { amplitude: 0.018, seed: 12.7 }),
    ),
    createClayMat({ color: '#f3ebdf', map: texPack.clayPlaqueMap, bumpScale: 0.016 }),
  )
  receptionBody.position.y = 0.44
  receptionBody.castShadow = true
  receptionBody.receiveShadow = true
  receptionDesk.add(receptionBody)

  const receptionCounter = new THREE.Mesh(
    trackShared(sculptClayGeometry(new RoundedBoxGeometry(2.24, 0.1, 0.82, 4, 0.05), { amplitude: 0.012, seed: 13.1 })),
    rawLinenClayMat,
  )
  receptionCounter.position.y = 0.91
  receptionCounter.castShadow = true
  receptionDesk.add(receptionCounter)

  const receptionVase = new THREE.Mesh(
    trackShared(sculptClayGeometry(new THREE.CylinderGeometry(0.12, 0.1, 0.24, 14, 3), { amplitude: 0.01, seed: 13.5 })),
    terracottaClayMat,
  )
  receptionVase.position.set(0.74, 1.07, 0.05)
  receptionDesk.add(receptionVase)
  const receptionBloom = new THREE.Mesh(
    trackShared(sculptClayGeometry(new THREE.SphereGeometry(0.17, 12, 10), { amplitude: 0.016, seed: 13.9 })),
    treeLeafMats[1]!,
  )
  receptionBloom.position.set(0.74, 1.26, 0.05)
  receptionDesk.add(receptionBloom)
  plazaGroup.add(receptionDesk)

  // 前庭暖陶纸灯笼庭院柱（已在上方初始化 streetLights 以便纳管前庭八字石阶双石灯）
  const clayLampPoleGeo = trackShared(
    sculptClayGeometry(new THREE.CylinderGeometry(0.085, 0.125, 1.65, 12, 4), { amplitude: 0.012, seed: 14.3 }),
  )
  const clayLanternGeo = trackShared(
    sculptClayGeometry(new THREE.SphereGeometry(0.22, 14, 12), { amplitude: 0.014, pinchY: 0.08, seed: 14.8 }),
  )
  const clayLampCapGeo = trackShared(
    sculptClayGeometry(new THREE.ConeGeometry(0.27, 0.16, 14, 2), { amplitude: 0.01, seed: 15.1 }),
  )
  for (const lx of [-2.45, 2.45]) {
    const lamp = new THREE.Group()
    lamp.position.set(lx, 0, 0.42)
    const pole = new THREE.Mesh(clayLampPoleGeo, darkClayMat)
    pole.position.y = 0.82
    pole.castShadow = true
    lamp.add(pole)
    const globe = new THREE.Mesh(clayLanternGeo, lampBulbMat)
    globe.position.y = 1.72
    lamp.add(globe)
    const cap = new THREE.Mesh(clayLampCapGeo, terracottaClayMat)
    cap.position.y = 1.94
    cap.castShadow = true
    lamp.add(cap)
    const pt = new THREE.PointLight('#ffbd72', 0, 12, 1.55)
    pt.position.set(0, 1.75, 0)
    lamp.add(pt)
    streetLights.push(pt)
    plazaGroup.add(lamp)
  }
  scene.add(plazaGroup)

  const unsubClayAssetReady = subscribeClayAssetReady(() => {
    if (!disposed && paused) {
      lightingPipeline.render()
      labelRenderer.render(scene, camera)
    }
  })

  // 6c. 程序化高精软边天气与大气贴图工厂（零硬边多边形/零噪点圆球，全部由 trackShared 统一回收）
  interface WeatherTextureSet {
    rainStreakTex: THREE.CanvasTexture | null
    snowCrystalTex: THREE.CanvasTexture | null
    blossomPetalTex: THREE.CanvasTexture | null
    sunBokehTex: THREE.CanvasTexture | null
    rainRippleTex: THREE.CanvasTexture | null
    mistCloudTex: THREE.CanvasTexture | null
    sunBeamTex: THREE.CanvasTexture | null
    windRibbonTex: THREE.CanvasTexture | null
  }

  function makeCanvasTex(
    w: number,
    h: number,
    draw: (ctx: CanvasRenderingContext2D, width: number, height: number) => void,
  ): THREE.CanvasTexture | null {
    if (typeof document === 'undefined') return null
    const canvas = document.createElement('canvas')
    canvas.width = w
    canvas.height = h
    const ctx = canvas.getContext('2d')
    if (!ctx) return null
    draw(ctx, w, h)
    const tex = new THREE.CanvasTexture(canvas)
    tex.colorSpace = THREE.SRGBColorSpace
    tex.generateMipmaps = true
    tex.minFilter = THREE.LinearMipmapLinearFilter
    tex.magFilter = THREE.LinearFilter
    tex.needsUpdate = true
    return trackShared(tex)
  }

  function createWeatherTextureSet(): WeatherTextureSet {
    // 1) 细雨渐隐银丝：下端珠光凝滴 + 向上轻柔拖尾 + 左右高斯软边
    const rainStreakTex = makeCanvasTex(64, 256, (ctx, w, h) => {
      const cx = w / 2
      const outer = ctx.createLinearGradient(0, h * 0.04, 0, h * 0.96)
      outer.addColorStop(0, 'rgba(220,238,255,0)')
      outer.addColorStop(0.55, 'rgba(225,242,255,0.28)')
      outer.addColorStop(0.86, 'rgba(248,252,255,0.88)')
      outer.addColorStop(0.95, 'rgba(255,255,255,0.96)')
      outer.addColorStop(1, 'rgba(255,255,255,0)')
      ctx.fillStyle = outer
      ctx.beginPath()
      ctx.moveTo(cx, h * 0.04)
      ctx.quadraticCurveTo(cx + 5.5, h * 0.72, cx + 4.5, h * 0.92)
      ctx.arc(cx, h * 0.92, 4.5, 0, Math.PI)
      ctx.quadraticCurveTo(cx - 5.5, h * 0.72, cx, h * 0.04)
      ctx.closePath()
      ctx.fill()

      const core = ctx.createLinearGradient(0, h * 0.2, 0, h * 0.94)
      core.addColorStop(0, 'rgba(255,255,255,0)')
      core.addColorStop(0.75, 'rgba(255,255,255,0.75)')
      core.addColorStop(0.95, 'rgba(255,255,255,1)')
      core.addColorStop(1, 'rgba(255,255,255,0)')
      ctx.fillStyle = core
      ctx.fillRect(cx - 1.4, h * 0.2, 2.8, h * 0.74)

      ctx.globalCompositeOperation = 'destination-in'
      const hMask = ctx.createLinearGradient(cx - 14, 0, cx + 14, 0)
      hMask.addColorStop(0, 'rgba(0,0,0,0)')
      hMask.addColorStop(0.32, 'rgba(0,0,0,0.85)')
      hMask.addColorStop(0.5, 'rgba(0,0,0,1)')
      hMask.addColorStop(0.68, 'rgba(0,0,0,0.85)')
      hMask.addColorStop(1, 'rgba(0,0,0,0)')
      ctx.fillStyle = hMask
      ctx.fillRect(0, 0, w, h)
    })

    // 2) 六瓣柔焦雪晶：柔光景深散景晕 + 六向精致霜晶枝杈
    const snowCrystalTex = makeCanvasTex(128, 128, (ctx, w, h) => {
      const cx = w / 2
      const cy = h / 2
      const halo = ctx.createRadialGradient(cx, cy, 0, cx, cy, 58)
      halo.addColorStop(0, 'rgba(255,255,255,0.96)')
      halo.addColorStop(0.24, 'rgba(250,253,255,0.68)')
      halo.addColorStop(0.54, 'rgba(235,246,255,0.22)')
      halo.addColorStop(0.84, 'rgba(225,242,255,0.05)')
      halo.addColorStop(1, 'rgba(255,255,255,0)')
      ctx.fillStyle = halo
      ctx.fillRect(0, 0, w, h)

      ctx.save()
      ctx.translate(cx, cy)
      ctx.strokeStyle = 'rgba(255,255,255,0.86)'
      ctx.lineCap = 'round'
      ctx.shadowBlur = 5
      ctx.shadowColor = 'rgba(255,255,255,0.9)'
      for (let i = 0; i < 6; i += 1) {
        ctx.save()
        ctx.rotate((i * Math.PI) / 3)
        ctx.lineWidth = 2.6
        ctx.beginPath()
        ctx.moveTo(0, 0)
        ctx.lineTo(0, -40)
        ctx.stroke()

        ctx.lineWidth = 1.8
        for (const [ry, len] of [
          [-18, 10],
          [-29, 7.5],
        ] as const) {
          ctx.beginPath()
          ctx.moveTo(0, ry)
          ctx.lineTo(-len * 0.72, ry - len * 0.65)
          ctx.moveTo(0, ry)
          ctx.lineTo(len * 0.72, ry - len * 0.65)
          ctx.stroke()
        }
        ctx.restore()
      }
      ctx.restore()
    })

    // 3) 手绘微风落樱花瓣：柔弧缺口轮廓 + 象牙粉晕染
    const blossomPetalTex = makeCanvasTex(128, 128, (ctx, w, h) => {
      const grad = ctx.createLinearGradient(w * 0.5, h * 0.16, w * 0.5, h * 0.88)
      grad.addColorStop(0, 'rgba(255,205,216,0.96)')
      grad.addColorStop(0.55, 'rgba(255,232,238,0.94)')
      grad.addColorStop(1, 'rgba(255,252,250,0.86)')
      ctx.save()
      ctx.shadowBlur = 4
      ctx.shadowColor = 'rgba(255,220,228,0.45)'
      ctx.fillStyle = grad
      ctx.beginPath()
      ctx.moveTo(64, 106)
      ctx.bezierCurveTo(28, 92, 18, 46, 42, 22)
      ctx.quadraticCurveTo(56, 14, 64, 30)
      ctx.quadraticCurveTo(72, 14, 86, 22)
      ctx.bezierCurveTo(110, 46, 100, 92, 64, 106)
      ctx.closePath()
      ctx.fill()

      ctx.strokeStyle = 'rgba(255,255,255,0.42)'
      ctx.lineWidth = 1.6
      ctx.beginPath()
      ctx.moveTo(64, 100)
      ctx.quadraticCurveTo(64, 64, 64, 36)
      ctx.stroke()
      ctx.restore()
    })

    // 4) 柔和暖阳散景浮尘光斑
    const sunBokehTex = makeCanvasTex(128, 128, (ctx, w, h) => {
      const cx = w / 2
      const cy = h / 2
      const g = ctx.createRadialGradient(cx, cy, 0, cx, cy, 58)
      g.addColorStop(0, 'rgba(255,255,255,0.94)')
      g.addColorStop(0.24, 'rgba(255,255,255,0.52)')
      g.addColorStop(0.52, 'rgba(255,255,255,0.16)')
      g.addColorStop(0.8, 'rgba(255,255,255,0.03)')
      g.addColorStop(1, 'rgba(255,255,255,0)')
      ctx.fillStyle = g
      ctx.fillRect(0, 0, w, h)
    })

    // 5) 雨落石砖双层柔羽水波涟漪（零锯齿硬蓝圆环）
    const rainRippleTex = makeCanvasTex(128, 128, (ctx, w, h) => {
      const cx = w / 2
      const cy = h / 2
      ctx.save()
      ctx.shadowBlur = 5
      ctx.shadowColor = 'rgba(255,255,255,0.62)'
      ctx.strokeStyle = 'rgba(255,255,255,0.34)'
      ctx.lineWidth = 2.2
      ctx.beginPath()
      ctx.arc(cx, cy, 48, 0, Math.PI * 2)
      ctx.stroke()

      ctx.strokeStyle = 'rgba(255,255,255,0.8)'
      ctx.lineWidth = 3.0
      ctx.beginPath()
      ctx.arc(cx, cy, 31, 0, Math.PI * 2)
      ctx.stroke()
      ctx.restore()

      const drop = ctx.createRadialGradient(cx, cy, 0, cx, cy, 9)
      drop.addColorStop(0, 'rgba(255,255,255,0.62)')
      drop.addColorStop(0.55, 'rgba(255,255,255,0.18)')
      drop.addColorStop(1, 'rgba(255,255,255,0)')
      ctx.fillStyle = drop
      ctx.fillRect(cx - 10, cy - 10, 20, 20)
    })

    // 6) 多层丝质贴地薄雾纹理（20 组柔和流云高斯团 + 圆形柔和边界遮罩，100% 隐去贴图边缘）
    const mistCloudTex = makeCanvasTex(256, 256, (ctx, w, h) => {
      const cx = w / 2
      const cy = h / 2
      for (let i = 0; i < 20; i += 1) {
        const ang = (i * 2.39996) % (Math.PI * 2)
        const dist = (i % 4 === 0 ? 0.12 : 0.22 + (i % 5) * 0.08) * (w * 0.43)
        const px = cx + Math.cos(ang) * dist * 1.18
        const py = cy + Math.sin(ang) * dist * 0.82
        const rad = 46 + ((i * 19) % 34)
        const alpha = 0.24 + ((i * 7) % 10) * 0.015
        const pg = ctx.createRadialGradient(px, py, 0, px, py, rad)
        pg.addColorStop(0, `rgba(255,255,255,${alpha.toFixed(3)})`)
        pg.addColorStop(0.5, `rgba(255,255,255,${(alpha * 0.52).toFixed(3)})`)
        pg.addColorStop(1, 'rgba(255,255,255,0)')
        ctx.fillStyle = pg
        ctx.fillRect(px - rad, py - rad, rad * 2, rad * 2)
      }
      ctx.globalCompositeOperation = 'destination-in'
      const edgeMask = ctx.createRadialGradient(cx, cy, w * 0.08, cx, cy, w * 0.48)
      edgeMask.addColorStop(0, 'rgba(0,0,0,1)')
      edgeMask.addColorStop(0.58, 'rgba(0,0,0,0.88)')
      edgeMask.addColorStop(0.86, 'rgba(0,0,0,0.24)')
      edgeMask.addColorStop(1, 'rgba(0,0,0,0)')
      ctx.fillStyle = edgeMask
      ctx.fillRect(0, 0, w, h)
    })

    // 7) 晴暖丁达尔斜射体积光束纹理（三缕柔和细光束叠加 + 上下左右羽化）
    const sunBeamTex = makeCanvasTex(128, 256, (ctx, w, h) => {
      const rays: ReadonlyArray<[number, number, number]> = [
        [0.5, 0.34, 0.86],
        [0.32, 0.18, 0.46],
        [0.68, 0.2, 0.52],
      ]
      for (const [ux, uw, strength] of rays) {
        const rx = w * ux
        const rw = w * uw
        const rg = ctx.createLinearGradient(rx - rw, 0, rx + rw, 0)
        rg.addColorStop(0, 'rgba(255,255,255,0)')
        rg.addColorStop(0.5, `rgba(255,252,240,${strength})`)
        rg.addColorStop(1, 'rgba(255,255,255,0)')
        ctx.fillStyle = rg
        ctx.fillRect(rx - rw, 0, rw * 2, h)
      }
      ctx.globalCompositeOperation = 'destination-in'
      const vMask = ctx.createLinearGradient(0, 0, 0, h)
      vMask.addColorStop(0, 'rgba(0,0,0,0)')
      vMask.addColorStop(0.16, 'rgba(0,0,0,0.92)')
      vMask.addColorStop(0.52, 'rgba(0,0,0,0.58)')
      vMask.addColorStop(0.86, 'rgba(0,0,0,0.14)')
      vMask.addColorStop(1, 'rgba(0,0,0,0)')
      ctx.fillStyle = vMask
      ctx.fillRect(0, 0, w, h)
    })

    // 8) 微风丝带气流线（柔弧 S 曲线主丝带 + 伴生轻缕 + 两端羽化消失）
    const windRibbonTex = makeCanvasTex(256, 64, (ctx, w, h) => {
      ctx.save()
      ctx.lineCap = 'round'
      ctx.shadowBlur = 7
      ctx.shadowColor = 'rgba(255,255,255,0.75)'
      ctx.strokeStyle = 'rgba(255,255,255,0.88)'
      ctx.lineWidth = 3.2
      ctx.beginPath()
      ctx.moveTo(10, h * 0.54)
      ctx.bezierCurveTo(w * 0.32, h * 0.22, w * 0.66, h * 0.82, w - 10, h * 0.44)
      ctx.stroke()

      ctx.strokeStyle = 'rgba(255,255,255,0.44)'
      ctx.lineWidth = 1.7
      ctx.beginPath()
      ctx.moveTo(28, h * 0.68)
      ctx.bezierCurveTo(w * 0.38, h * 0.4, w * 0.64, h * 0.9, w - 26, h * 0.58)
      ctx.stroke()
      ctx.restore()

      ctx.globalCompositeOperation = 'destination-in'
      const hTaper = ctx.createLinearGradient(0, 0, w, 0)
      hTaper.addColorStop(0, 'rgba(0,0,0,0)')
      hTaper.addColorStop(0.24, 'rgba(0,0,0,0.95)')
      hTaper.addColorStop(0.76, 'rgba(0,0,0,0.95)')
      hTaper.addColorStop(1, 'rgba(0,0,0,0)')
      ctx.fillStyle = hTaper
      ctx.fillRect(0, 0, w, h)
    })

    return {
      rainStreakTex,
      snowCrystalTex,
      blossomPetalTex,
      sunBokehTex,
      rainRippleTex,
      mistCloudTex,
      sunBeamTex,
      windRibbonTex,
    }
  }

  const weatherTex = createWeatherTextureSet()

  // 6c-1. 面向镜头的软贴图 3D 天气粒子系统（雨丝 / 六瓣雪晶 / 落樱花瓣 / 暖阳或寒霜微芒）
  const WEATHER_COUNT = 760
  const weatherParticleGeo = trackShared(new THREE.PlaneGeometry(1, 1))
  const weatherParticleMat = trackShared(
    new THREE.MeshBasicMaterial({
      map: weatherTex.sunBokehTex,
      color: '#ffdf75',
      transparent: true,
      opacity: 0.72,
      side: THREE.DoubleSide,
      depthWrite: false,
    }),
  )
  const weatherInst = trackShared(
    new THREE.InstancedMesh(weatherParticleGeo, weatherParticleMat, WEATHER_COUNT),
  )
  weatherInst.layers.set(OVERLAY_NO_AO_LAYER)
  weatherInst.frustumCulled = false
  weatherInst.renderOrder = 12
  const weatherSeeds = Array.from({ length: WEATHER_COUNT }, (_, i) => ({
    ux: (hashString(`wx-${i}`) % 10000) / 10000 - 0.5,
    uy: (hashString(`wy-${i}`) % 10000) / 10000,
    uz: (hashString(`wz-${i}`) % 10000) / 10000 - 0.5,
    phase: (hashString(`wp-${i}`) % 628) / 100,
    speed: 0.72 + (hashString(`ws-${i}`) % 56) / 100,
    jitter: 0.78 + (hashString(`wj-${i}`) % 48) / 100,
  }))
  const weatherDummy = new THREE.Object3D()
  const weatherRollQuat = new THREE.Quaternion()
  const weatherZAxis = new THREE.Vector3(0, 0, 1)
  const weatherEuler = new THREE.Euler()
  scene.add(weatherInst)

  // 6c-2. 雨天庭院双环柔羽水波涟漪（56 组柔和扩散水纹，替代硬边圆环）
  const RAIN_RIPPLE_COUNT = 56
  const rainRippleGeo = trackShared(new THREE.PlaneGeometry(2.1, 2.1))
  const rainRippleMat = trackShared(
    new THREE.MeshBasicMaterial({
      map: weatherTex.rainRippleTex,
      color: '#d8ecfa',
      transparent: true,
      opacity: 0.68,
      side: THREE.DoubleSide,
      depthWrite: false,
    }),
  )
  const rainRippleInst = trackShared(
    new THREE.InstancedMesh(rainRippleGeo, rainRippleMat, RAIN_RIPPLE_COUNT),
  )
  rainRippleInst.layers.set(OVERLAY_NO_AO_LAYER)
  rainRippleInst.frustumCulled = false
  rainRippleInst.visible = false
  rainRippleInst.renderOrder = 6
  const rainRippleSeeds = Array.from({ length: RAIN_RIPPLE_COUNT }, (_, i) => ({
    ux: (hashString(`rrx-${i}`) % 10000) / 10000 - 0.5,
    uz: (hashString(`rrz-${i}`) % 10000) / 10000 - 0.5,
    offset: (hashString(`rro-${i}`) % 1000) / 1000,
    rate: 0.8 + (hashString(`rrs-${i}`) % 45) / 100,
  }))
  const rainRippleDummy = new THREE.Object3D()
  scene.add(rainRippleInst)

  // 6c-3. 湿度视觉层：三层 14 片贴地流动丝雾纱（高湿/阴雨/冷雾下可见流动薄雾，干燥晴空自动隐退）
  const MIST_VEIL_COUNT = 14
  const mistPlaneGeo = trackShared(new THREE.PlaneGeometry(1, 1))
  const mistTierMats = [
    trackShared(
      new THREE.MeshBasicMaterial({
        map: weatherTex.mistCloudTex,
        color: '#e6eff7',
        transparent: true,
        opacity: 0,
        side: THREE.DoubleSide,
        depthWrite: false,
      }),
    ),
    trackShared(
      new THREE.MeshBasicMaterial({
        map: weatherTex.mistCloudTex,
        color: '#dde9f5',
        transparent: true,
        opacity: 0,
        side: THREE.DoubleSide,
        depthWrite: false,
      }),
    ),
    trackShared(
      new THREE.MeshBasicMaterial({
        map: weatherTex.mistCloudTex,
        color: '#d6e4f2',
        transparent: true,
        opacity: 0,
        side: THREE.DoubleSide,
        depthWrite: false,
      }),
    ),
  ] as const
  const mistVeilGroup = new THREE.Group()
  mistVeilGroup.visible = false
  const mistVeils = Array.from({ length: MIST_VEIL_COUNT }, (_, i) => {
    const tier: 0 | 1 | 2 = i < 6 ? 0 : i < 11 ? 1 : 2
    const mesh = new THREE.Mesh(mistPlaneGeo, mistTierMats[tier])
    mesh.rotation.x = -Math.PI / 2
    mesh.layers.set(OVERLAY_NO_AO_LAYER)
    mesh.renderOrder = 8 + tier
    mistVeilGroup.add(mesh)
    const yBase = tier === 0 ? 0.24 + (i % 3) * 0.11 : tier === 1 ? 1.18 + (i % 3) * 0.26 : 2.5 + (i % 3) * 0.38
    const scaleX = tier === 0 ? 15 + (i % 4) * 3.4 : tier === 1 ? 20 + (i % 3) * 4.2 : 25 + (i % 3) * 4.5
    const scaleZ = scaleX * (0.68 + ((i * 13) % 24) / 100)
    return {
      mesh,
      tier,
      ux: (hashString(`mvx-${i}`) % 10000) / 10000 - 0.5,
      uz: (hashString(`mvz-${i}`) % 10000) / 10000 - 0.5,
      yBase,
      scaleX,
      scaleZ,
      speed: (tier === 0 ? 0.55 : tier === 1 ? 0.85 : 1.15) * (0.8 + (hashString(`mvs-${i}`) % 42) / 100),
      phase: (hashString(`mvp-${i}`) % 628) / 100,
    }
  })
  scene.add(mistVeilGroup)

  // 6c-4. 气温/晴暖视觉层：7 缕丁达尔斜射体积光束（严格沿真实太阳方位角投射）
  const SUN_BEAM_COUNT = 7
  const sunBeamGeo = trackShared(new THREE.PlaneGeometry(6.4, 30))
  const sunBeamGroup = new THREE.Group()
  sunBeamGroup.visible = false
  const sunBeams = Array.from({ length: SUN_BEAM_COUNT }, (_, i) => {
    const mat = trackShared(
      new THREE.MeshBasicMaterial({
        map: weatherTex.sunBeamTex,
        color: '#ffe2a8',
        transparent: true,
        opacity: 0,
        blending: THREE.AdditiveBlending,
        side: THREE.DoubleSide,
        depthWrite: false,
      }),
    )
    const mesh = new THREE.Mesh(sunBeamGeo, mat)
    mesh.layers.set(OVERLAY_NO_AO_LAYER)
    mesh.renderOrder = 10
    sunBeamGroup.add(mesh)
    return {
      mesh,
      mat,
      ux: -0.42 + (i / (SUN_BEAM_COUNT - 1)) * 0.84,
      uz: ((i % 3) - 1) * 0.28,
      widthScale: 0.78 + ((i * 17) % 45) / 100,
      phase: i * 1.18,
    }
  })
  const sunDirScratch = new THREE.Vector3()
  const camViewScratch = new THREE.Vector3()
  const beamRightScratch = new THREE.Vector3()
  const beamNormalScratch = new THREE.Vector3()
  const beamBasisScratch = new THREE.Matrix4()
  scene.add(sunBeamGroup)

  // 6c-5. 风速/微风视觉层：10 条丝带气流线（微风模式或实况大风下掠过园区）
  const WIND_RIBBON_COUNT = 10
  const windRibbonGeo = trackShared(new THREE.PlaneGeometry(11.8, 1.5))
  const windRibbonMat = trackShared(
    new THREE.MeshBasicMaterial({
      map: weatherTex.windRibbonTex,
      color: '#fff1f2',
      transparent: true,
      opacity: 0,
      side: THREE.DoubleSide,
      depthWrite: false,
    }),
  )
  const windRibbonGroup = new THREE.Group()
  windRibbonGroup.visible = false
  const windRibbons = Array.from({ length: WIND_RIBBON_COUNT }, (_, i) => {
    const mesh = new THREE.Mesh(windRibbonGeo, windRibbonMat)
    mesh.layers.set(OVERLAY_NO_AO_LAYER)
    mesh.renderOrder = 11
    windRibbonGroup.add(mesh)
    return {
      mesh,
      ux: (hashString(`wrx-${i}`) % 10000) / 10000,
      uz: (hashString(`wrz-${i}`) % 10000) / 10000 - 0.5,
      yBase: 1.5 + (i % 5) * 0.92,
      speed: 0.82 + (hashString(`wrs-${i}`) % 52) / 100,
      scaleLen: 0.78 + (hashString(`wrl-${i}`) % 48) / 100,
      phase: (hashString(`wrp-${i}`) % 628) / 100,
    }
  })
  scene.add(windRibbonGroup)

  // 当前太阳方位偏移与室内暖光强度（由 setAtmosphere 统一驱动，updatePlinthTargetFromRooms 始终尊重当前时段方位）
  let currentSunOffset: [number, number, number] = [-20, 36, 20]
  let currentRoomLampIntensity = 0
  const MAX_ACTIVE_ROOM_LIGHTS = 16
  let animFrameCounter = 0

  let targetPlinthSize = new THREE.Vector2(22, 19)
  const currentPlinthSize = new THREE.Vector2(22, 19)
  const targetPlinthCenter = new THREE.Vector2(0, 0)
  const currentPlinthCenter = new THREE.Vector2(0, 0)
  let hasInitialFramed = false

  // 手工捏塑圆润办公家具共享几何（宽厚柔和倒角 + 轻微手捏形变，拒绝工业硬直角）
  const sharedDeskTopGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(1.86, 0.11, 0.94, 4, 0.055), { amplitude: 0.01, seed: 21.1 }),
  )
  const sharedDeskMatGeo = trackShared(new RoundedBoxGeometry(0.92, 0.022, 0.44, 3, 0.01))
  const sharedDeskLegGeo = trackShared(
    sculptClayGeometry(new THREE.CylinderGeometry(0.052, 0.042, 0.68, 12, 3), { amplitude: 0.006, seed: 21.6 }),
  )
  const sharedMonitorGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(1.02, 0.56, 0.095, 4, 0.045), { amplitude: 0.008, seed: 22.1 }),
  )
  const sharedScreenFaceGeo = trackShared(new THREE.PlaneGeometry(0.9, 0.44))
  const sharedMonitorNeckGeo = trackShared(new RoundedBoxGeometry(0.11, 0.22, 0.09, 3, 0.03))
  const sharedKeyboardGeo = trackShared(new RoundedBoxGeometry(0.46, 0.032, 0.17, 3, 0.014))
  const sharedMugGeo = trackShared(
    sculptClayGeometry(new THREE.CylinderGeometry(0.062, 0.054, 0.13, 14, 3), { amplitude: 0.006, seed: 22.8 }),
  )
  const sharedLampStemGeo = trackShared(new THREE.CylinderGeometry(0.024, 0.032, 0.34, 10))
  const sharedLampDomeGeo = trackShared(
    sculptClayGeometry(new THREE.SphereGeometry(0.125, 14, 10, 0, Math.PI * 2, 0, Math.PI * 0.65), {
      amplitude: 0.008,
      seed: 23.2,
    }),
  )
  const sharedLaptopGeo = trackShared(new RoundedBoxGeometry(0.34, 0.034, 0.25, 3, 0.014))
  const sharedChairSeatGeo = trackShared(
    sculptClayGeometry(new THREE.CylinderGeometry(0.34, 0.31, 0.12, 18, 3), { amplitude: 0.01, seed: 23.7 }),
  )
  const sharedChairStemGeo = trackShared(new THREE.CylinderGeometry(0.048, 0.052, 0.34, 10))
  const sharedChairBaseGeo = trackShared(new THREE.CylinderGeometry(0.28, 0.3, 0.05, 16))
  const sharedChairBackGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(0.54, 0.42, 0.11, 4, 0.05), { amplitude: 0.01, seed: 24.1 }),
  )
  const sharedPotGeo = trackShared(
    sculptClayGeometry(new THREE.CylinderGeometry(0.3, 0.22, 0.42, 16, 4), {
      amplitude: 0.014,
      pinchY: 0.07,
      seed: 24.6,
    }),
  )
  const sharedPlantBushGeo = trackShared(
    sculptClayGeometry(new THREE.SphereGeometry(0.35, 14, 12), { amplitude: 0.028, seed: 25.2 }),
  )

  const sharedDeskWoodMat = createClayMat({
    color: '#d9b997',
    map: texPack.clayWoodMap,
    bumpMap: texPack.clayWoodBump,
    bumpScale: 0.018,
  })
  const sharedDarkOakMat = carvedWoodClayMat
  const sharedCreamLegMat = rawLinenClayMat
  const sharedMonitorMat = darkClayMat
  const sharedKeyboardMat = createClayMat({ color: '#ece5da', bumpScale: 0.008 })
  const sharedMugMat = createClayMat({ color: '#e5c89e', bumpScale: 0.012 })
  const sharedTerracottaPotMat = terracottaClayMat
  const sharedPlantLeafMat = createClayMat({ color: '#78967c', bumpScale: 0.018 })
  const sharedWallCreamMat = createClayMat({ color: '#f3ebe0', bumpScale: 0.018 })

  // 手工盲盒泥塑圆润小人共享几何（温和有机微形变 + 体积感剪影）
  const charTorsoGeo = trackShared(
    sculptClayGeometry(new THREE.CapsuleGeometry(0.225, 0.27, 10, 18), { amplitude: 0.009, seed: 31.1 }),
  )
  const charCollarGeo = trackShared(new THREE.TorusGeometry(0.158, 0.042, 8, 20))
  const charBadgeGeo = trackShared(new RoundedBoxGeometry(0.092, 0.12, 0.028, 2, 0.012))
  const charHeadGeo = trackShared(
    sculptClayGeometry(new THREE.SphereGeometry(0.258, 20, 18), { amplitude: 0.009, seed: 31.7 }),
  )
  const charEarGeo = trackShared(new THREE.SphereGeometry(0.06, 10, 10))
  const charHairGeo = trackShared(
    sculptClayGeometry(new THREE.SphereGeometry(0.272, 18, 14, 0, Math.PI * 2, 0, Math.PI * 0.58), {
      amplitude: 0.014,
      seed: 32.3,
    }),
  )
  const charBangsGeo = trackShared(new THREE.CapsuleGeometry(0.072, 0.22, 6, 12))
  const charEyeGeo = trackShared(new THREE.SphereGeometry(0.035, 10, 10))
  const charBlushGeo = trackShared(new THREE.SphereGeometry(0.046, 8, 8))
  const charArmGeo = trackShared(new THREE.CapsuleGeometry(0.072, 0.19, 8, 12))
  const charHandGeo = trackShared(new THREE.SphereGeometry(0.068, 10, 10))
  const charLegGeo = trackShared(new THREE.CapsuleGeometry(0.082, 0.17, 8, 12))
  const charShoeGeo = trackShared(new RoundedBoxGeometry(0.155, 0.095, 0.225, 3, 0.045))
  const charShadowGeo = trackShared(new THREE.PlaneGeometry(1.26, 1.26))
  const charRingGeo = trackShared(new THREE.RingGeometry(0.48, 0.64, 32))
  const selfHaloRingGeo = trackShared(new THREE.RingGeometry(0.4, 0.53, 32))
  const aiHaloRingGeo = trackShared(new THREE.TorusGeometry(0.48, 0.036, 10, 32))
  const aiOuterHaloGeo = trackShared(new THREE.TorusGeometry(0.62, 0.022, 10, 32))
  const aiVisorGeo = trackShared(new RoundedBoxGeometry(0.38, 0.17, 0.15, 4, 0.065))
  const aiCoreGeo = trackShared(new THREE.CylinderGeometry(0.078, 0.078, 0.045, 16))
  const aiAntennaStemGeo = trackShared(new THREE.CylinderGeometry(0.026, 0.032, 0.18, 10))
  const aiAntennaOrbGeo = trackShared(new THREE.SphereGeometry(0.068, 12, 12))

  const charWhiteMat = createClayMat({ color: '#f5efe6', bumpScale: 0.008 })
  const charShoeMat = createClayMat({ color: '#6b5c50', bumpScale: 0.012 })
  const charEyeMat = createClayMat({ color: '#382f2a', roughness: 0.72, bumpScale: 0.004 })
  const charBlushMat = createClayMat({ color: '#de9a96', bumpScale: 0.006 })
  const charPantsMat = createClayMat({
    color: '#6b727a',
    bumpMap: texPack.clayFabricBump,
    bumpScale: 0.016,
  })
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
  let hoveredBubbleId: string | null = null
  let lastBubblePointerDownId = ''
  let lastBubblePointerDownAt = 0
  let matchedDeptIds = new Set<string>()
  let matchedEmployeeIds = new Set<string>()
  let searchActive = false

  // 相机平滑推拉动画状态（区分全景自动构图与角色微距特写，防止 SSE 快照刷新把特写拉回全景）
  let desiredZoom = 1.0
  let desiredTarget = homeTarget.clone()
  let cameraAutoFraming = true
  let autoFrameMode: 'overview' | 'entity' | 'manual' = 'overview'

  function updateRoomCardDOM(el: HTMLDivElement, dept: SimDepartmentView, highlighted: boolean): void {
    el.className = `iso-room-card${highlighted ? ' is-highlighted' : ''}`
    const dotColor = dept.color
    const statusClass =
      dept.loadStatus === 'busy' || dept.loadStatus === 'full' ? `is-${dept.loadStatus}` : ''
    const layout = resolveRoomLayoutSpec(dept.capacity, dept.memberCount)
    const aiPill = dept.aiCount > 0 ? '<span class="iso-room-card__ai"></span>' : ''
    const statusBadge = statusClass
      ? `<span class="iso-room-card__badge ${statusClass}"></span>`
      : ''
    el.innerHTML = `
      <span class="iso-room-card__dot"></span>
      <span class="iso-room-card__name"></span>
      <span class="iso-room-card__ratio"></span>
      ${aiPill}
      ${statusBadge}
    `
    const dotNode = el.querySelector<HTMLElement>('.iso-room-card__dot')
    if (dotNode) dotNode.style.background = dotColor
    const nameNode = el.querySelector('.iso-room-card__name')
    if (nameNode) nameNode.textContent = dept.name
    const ratioNode = el.querySelector<HTMLElement>('.iso-room-card__ratio')
    if (ratioNode) {
      ratioNode.title = layout.tierLabel
      ratioNode.textContent = `${dept.humanCount}/${dept.capacity}`
    }
    const aiNode = el.querySelector('.iso-room-card__ai')
    if (aiNode) aiNode.textContent = `AI ${dept.aiCount}`
    const badgeNode = el.querySelector('.iso-room-card__badge')
    if (badgeNode) badgeNode.textContent = dept.loadLabel
  }

  function updateEmployeeBubbleDOM(
    el: HTMLDivElement,
    emp: SimEmployee,
    highlighted: boolean,
    compact = false,
    isSelf = false,
    pinnedOpen = false,
  ): void {
    const meta = EMPLOYEE_STATUS_META[emp.status]
    const aiClass = emp.isAI ? ' is-ai-emp' : ''
    const selfClass = isSelf ? ' is-self-emp' : ''
    // 悬停（highlighted && !pinnedOpen）严禁展开紧凑模式，防止悬停瞬间宽度翻倍触发避让跳变
    const compactClass = compact && !pinnedOpen && !isSelf ? ' is-compact' : ''
    el.className = `iso-emp-bubble is-${emp.status}${aiClass}${selfClass}${highlighted ? ' is-highlighted' : ''}${compactClass}`
    const rawProgress =
      typeof emp.progressPct === 'number' && Number.isFinite(emp.progressPct)
        ? Math.max(0, Math.min(100, Math.round(emp.progressPct)))
        : 0
    const ws = getOfficeUiCopy().workstation
    const stateText = emp.isAI
      ? rawProgress > 0 && emp.status !== 'offline' && emp.status !== 'break'
        ? `${emp.screenBadge || ws.isoAIRunningFallback} ${rawProgress}%`
        : emp.screenBadge || ws.isoAIStandbyFallback
      : meta.label
    const selfPill = isSelf ? `<span class="iso-emp-bubble__me">${ws.isoMePill}</span>` : ''
    const focusPill =
      !emp.isAI && emp.focusMode
        ? `<span class="iso-emp-bubble__focus">${ws.isoFocusPill}</span>`
        : ''
    const isAIRunning = Boolean(emp.isAI && emp.status !== 'offline' && emp.status !== 'break')
    const ringCircumference = 34.56
    const arcDash =
      rawProgress > 0
        ? ` style="stroke-dasharray: ${((rawProgress / 100) * ringCircumference).toFixed(2)} ${ringCircumference}"`
        : ''
    const ringModeClass = rawProgress > 0 ? ' is-determinate' : ' is-indeterminate'
    const statusIndicator = isAIRunning
      ? `<span class="office-ai-progress-ring${ringModeClass}" aria-hidden="true"><svg viewBox="0 0 16 16" width="12" height="12"><circle class="ring-track" cx="8" cy="8" r="5.5" /><circle class="ring-arc" cx="8" cy="8" r="5.5"${arcDash} /></svg></span>`
      : '<span class="iso-emp-bubble__dot"></span>'
    el.innerHTML = `
      ${selfPill}
      ${focusPill}
      ${statusIndicator}
      <span class="iso-emp-bubble__name"></span>
      <span class="iso-emp-bubble__state"></span>
    `
    const nameNode = el.querySelector('.iso-emp-bubble__name')
    if (nameNode) nameNode.textContent = emp.name
    const stateNode = el.querySelector('.iso-emp-bubble__state')
    if (stateNode) stateNode.textContent = stateText
  }

  // 6d. 按房间容量档位（layoutKey）缓存手工捏塑建筑壳体几何，20+ 部门同屏加载零重复雕刻卡顿
  interface RoomShellGeoBundle {
    roomAoGeo: THREE.PlaneGeometry
    slabGeo: THREE.BufferGeometry
    parquetGeo: THREE.BufferGeometry
    backWallZGeo: THREE.BufferGeometry
    backTrimZGeo: THREE.BufferGeometry
    coveStripZGeo: THREE.BufferGeometry
    baseboardZGeo: THREE.BufferGeometry
    backWallXGeo: THREE.BufferGeometry
    backTrimXGeo: THREE.BufferGeometry
    baseboardXGeo: THREE.BufferGeometry
    frontWingGeo: THREE.BufferGeometry
    wingCapGeo: THREE.BufferGeometry
    rightCurbGeo: THREE.BufferGeometry
    pendantBarGeo: THREE.BufferGeometry
    pendantDiffuserGeo: THREE.BufferGeometry
    innerRugGeo: THREE.BufferGeometry
    highlightPlaneGeo: THREE.BufferGeometry
    pickPlaneGeo: THREE.PlaneGeometry
  }
  const roomShellGeoCache = new Map<string, RoomShellGeoBundle>()

  // 房间内固定尺寸手捏道具几何全局共享（避免每个房间重复 sculptClayGeometry）
  const sharedWinBorderGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(0.11, 1.52, 2.75, 4, 0.05), { amplitude: 0.01, seed: 41.1 }),
  )
  const sharedWinPaneGeo = trackShared(new RoundedBoxGeometry(0.12, 1.3, 2.52, 3, 0.04))
  const sharedWinVMullionGeo = trackShared(new RoundedBoxGeometry(0.145, 1.36, 0.085, 3, 0.03))
  const sharedWinHMullionGeo = trackShared(new RoundedBoxGeometry(0.145, 0.085, 2.58, 3, 0.03))
  const sharedBoardFrameGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(3.1, 1.4, 0.1, 4, 0.048), { amplitude: 0.01, seed: 41.2 }),
  )
  const sharedBoardFaceGeo = trackShared(new THREE.PlaneGeometry(2.86, 1.18))
  const sharedSconceGeo = trackShared(
    sculptClayGeometry(new THREE.SphereGeometry(0.12, 14, 10, 0, Math.PI * 2, 0, Math.PI * 0.68), {
      amplitude: 0.008,
      seed: 41.3,
    }),
  )
  const sharedSconceBulbGeo = trackShared(new THREE.SphereGeometry(0.072, 10, 10))
  const sharedWelcomeMatGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(2.55, 0.06, 0.82, 4, 0.03), { amplitude: 0.008, seed: 41.4 }),
  )
  const sharedPendantRodGeo = trackShared(new THREE.CylinderGeometry(0.022, 0.022, 0.42, 8))
  const sharedFurnAoGeo = trackShared(new THREE.PlaneGeometry(1, 1))
  const sharedShelfBackGeo = trackShared(new RoundedBoxGeometry(2.18, 1.66, 0.1, 3, 0.04))
  const sharedShelfStileGeo = trackShared(new RoundedBoxGeometry(0.13, 1.66, 0.44, 3, 0.045))
  const sharedShelfPlankGeo = trackShared(new RoundedBoxGeometry(2.16, 0.09, 0.44, 3, 0.035))
  const sharedBookGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(0.12, 0.35, 0.28, 3, 0.032), { amplitude: 0.007, seed: 41.5 }),
  )
  const sharedTrophyGeo = trackShared(
    sculptClayGeometry(new THREE.CylinderGeometry(0.12, 0.08, 0.27, 14, 3), { amplitude: 0.008, seed: 41.6 }),
  )
  const sharedBookMats = BOOK_SPINE_PALETTE.map((hex) =>
    createClayMat({ color: toEarthClayColor(hex, 0.25), bumpScale: 0.012 }),
  )
  const sharedCouchSeatGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(0.88, 0.36, 2.26, 4, 0.14), { amplitude: 0.018, seed: 41.7 }),
  )
  const sharedCouchBackGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(0.28, 0.68, 2.26, 4, 0.12), { amplitude: 0.016, seed: 41.8 }),
  )
  const sharedPillowGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(0.19, 0.28, 0.44, 4, 0.08), { amplitude: 0.015, seed: 41.9 }),
  )
  const sharedSideTableTopGeo = trackShared(
    sculptClayGeometry(new THREE.CylinderGeometry(0.34, 0.34, 0.07, 20, 2), { amplitude: 0.008, seed: 42.1 }),
  )
  const sharedSideTableLegGeo = trackShared(new THREE.CylinderGeometry(0.06, 0.09, 0.44, 12))
  const sharedCoolerBodyGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(0.7, 0.78, 0.94, 4, 0.1), { amplitude: 0.014, seed: 42.2 }),
  )
  const sharedBarCounterTopGeo = trackShared(new RoundedBoxGeometry(0.76, 0.08, 1.0, 3, 0.035))
  const sharedEspressoBodyGeo = trackShared(
    sculptClayGeometry(new RoundedBoxGeometry(0.38, 0.36, 0.42, 4, 0.08), { amplitude: 0.01, seed: 42.3 }),
  )
  const sharedEspressoTrimGeo = trackShared(new RoundedBoxGeometry(0.4, 0.08, 0.28, 3, 0.03))
  const sharedPillowMat = createClayMat({
    color: '#ece1cf',
    map: texPack.clayRugMap,
    bumpMap: texPack.clayFabricBump,
    bumpScale: 0.016,
  })

  function getOrCreateRoomShellGeos(layout: RoomLayoutSpec): RoomShellGeoBundle {
    const cached = roomShellGeoCache.get(layout.layoutKey)
    if (cached) return cached
    const w = layout.width
    const d = layout.depth
    const wallH = 2.68
    const wallT = 0.42
    const doorGap = Math.min(3.6, Math.max(2.8, w * 0.24))
    const wingW = (w - doorGap) / 2
    const seed = (hashString(layout.layoutKey) % 53) * 0.41

    const bundle: RoomShellGeoBundle = {
      roomAoGeo: trackShared(new THREE.PlaneGeometry(w + 2.4, d + 2.4)),
      slabGeo: trackShared(
        sculptClayGeometry(new RoundedBoxGeometry(w, 0.18, d, 4, 0.09), { amplitude: 0.01, seed: seed + 1 }),
      ),
      parquetGeo: trackShared(new RoundedBoxGeometry(w - 0.32, 0.06, d - 0.32, 4, 0.03)),
      backWallZGeo: trackShared(
        sculptClayGeometry(new RoundedBoxGeometry(w, wallH, wallT, 4, 0.14), { amplitude: 0.016, seed: seed + 2 }),
      ),
      backTrimZGeo: trackShared(
        sculptClayGeometry(new RoundedBoxGeometry(w + 0.08, 0.16, wallT + 0.08, 4, 0.075), {
          amplitude: 0.01,
          seed: seed + 3,
        }),
      ),
      coveStripZGeo: trackShared(new RoundedBoxGeometry(w - 1.1, 0.06, 0.08, 3, 0.025)),
      baseboardZGeo: trackShared(new RoundedBoxGeometry(w - 0.55, 0.15, 0.09, 3, 0.035)),
      backWallXGeo: trackShared(
        sculptClayGeometry(new RoundedBoxGeometry(wallT, wallH, d, 4, 0.14), { amplitude: 0.016, seed: seed + 4 }),
      ),
      backTrimXGeo: trackShared(
        sculptClayGeometry(new RoundedBoxGeometry(wallT + 0.08, 0.16, d + 0.08, 4, 0.075), {
          amplitude: 0.01,
          seed: seed + 5,
        }),
      ),
      baseboardXGeo: trackShared(new RoundedBoxGeometry(0.09, 0.15, d - 0.55, 3, 0.035)),
      frontWingGeo: trackShared(
        sculptClayGeometry(new RoundedBoxGeometry(wingW, 0.56, 0.36, 4, 0.14), { amplitude: 0.014, seed: seed + 6 }),
      ),
      wingCapGeo: trackShared(new RoundedBoxGeometry(wingW + 0.06, 0.1, 0.4, 3, 0.045)),
      rightCurbGeo: trackShared(
        sculptClayGeometry(new RoundedBoxGeometry(0.32, 0.48, d - 0.65, 4, 0.13), { amplitude: 0.012, seed: seed + 7 }),
      ),
      pendantBarGeo: trackShared(new RoundedBoxGeometry(layout.pendantWidth, 0.11, 0.18, 4, 0.055)),
      pendantDiffuserGeo: trackShared(new RoundedBoxGeometry(Math.max(2.4, layout.pendantWidth - 0.3), 0.05, 0.13, 3, 0.02)),
      innerRugGeo: trackShared(new RoundedBoxGeometry(layout.rugWidth, 0.045, layout.rugDepth, 4, 0.03)),
      highlightPlaneGeo: trackShared(new RoundedBoxGeometry(w + 0.45, 0.08, d + 0.45, 4, 0.14)),
      pickPlaneGeo: trackShared(new THREE.PlaneGeometry(w, d)),
    }
    roomShellGeoCache.set(layout.layoutKey, bundle)
    return bundle
  }

  function createRoomActor(dept: SimDepartmentView): RoomActor {
    let isRoomDisposed = false
    const disposables: Array<{ dispose: () => void }> = [
      {
        dispose() {
          isRoomDisposed = true
        },
      },
    ]
    const track = <T extends { dispose: () => void }>(res: T): T => {
      disposables.push(res)
      return res
    }

    const layout = resolveRoomLayoutSpec(dept.capacity, dept.memberCount)
    const shell = getOrCreateRoomShellGeos(layout)

    const group = new THREE.Group()
    group.position.set(dept.x, 0, dept.z)
    group.scale.setScalar(0.02)

    const w = layout.width
    const d = layout.depth
    const wallH = 2.68
    const wallT = 0.42
    const roomSeed = (hashString(dept.id) % 97) * 0.37
    const zStyle = (dept.zoneStyle || '').trim()
    const resolvedStyle = resolveCampusZoneStyle({
      zone_style: zStyle,
      is_hq: dept.isHq,
      name: dept.name,
    })
    const isTechRoom = resolvedStyle === 'tech_lab' || resolvedStyle === 'ops_command'
    const isDesignRoom =
      resolvedStyle === 'creative_terrazzo' ||
      resolvedStyle === 'media_studio' ||
      resolvedStyle === 'product_atelier'
    const isOakRoom = resolvedStyle === 'executive_oak' || resolvedStyle === 'finance_vault'
    const studioTheme: StudioBoardTheme = isOakRoom
      ? 'hq'
      : isTechRoom
        ? 'tech'
        : isDesignRoom
          ? 'design'
          : 'marketing'

    // 房间底部接触阴影（杜绝悬浮感，放入 OVERLAY_NO_AO_LAYER 跳过深度法线通道）
    if (contactTex) {
      const roomAo = new THREE.Mesh(
        shell.roomAoGeo,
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

    // 手工圆角陶土地台 + 8 套建筑空间专属高辨识度地面与立面配色体系
    const STYLE_ARCH_PALETTE: Record<
      CampusZoneStyle,
      {
        floorKind: StyleFloorKind
        floorTintHex: string
        slabHex: string
        wallHex: string
        rugHex: string
        trimHex: string
        deskGlbHex: string
        chairGlbHex: string
        deskPadHex: string
        lightGlowHex: string
      }
    > = {
      executive_oak: {
        floorKind: 'walnut',
        floorTintHex: '#d8b79a',
        slabHex: '#6c4932',
        wallHex: '#eee0cb',
        rugHex: '#a54b3c',
        trimHex: '#6e4328',
        deskGlbHex: '#a4714e',
        chairGlbHex: '#d8bf9f',
        deskPadHex: '#5a3928',
        lightGlowHex: '#ffbe6b',
      },
      tech_lab: {
        floorKind: 'antistatic',
        floorTintHex: '#c6d6e6',
        slabHex: '#2c3948',
        wallHex: '#b8c8d8',
        rugHex: '#2f4358',
        trimHex: '#2d6a8e',
        deskGlbHex: '#7d8fa1',
        chairGlbHex: '#94acc2',
        deskPadHex: '#1e3a52',
        lightGlowHex: '#7dd3fc',
      },
      creative_terrazzo: {
        floorKind: 'terrazzo',
        floorTintHex: '#ffffff',
        slabHex: '#d9b89c',
        wallHex: '#f3d8c7',
        rugHex: '#df8368',
        trimHex: '#c96b4f',
        deskGlbHex: '#f4dfc4',
        chairGlbHex: '#f2b8a0',
        deskPadHex: '#d97757',
        lightGlowHex: '#ffd199',
      },
      media_studio: {
        floorKind: 'soundstage',
        floorTintHex: '#d4cfd9',
        slabHex: '#2a2730',
        wallHex: '#4b4453',
        rugHex: '#f6f3ec',
        trimHex: '#d94848',
        deskGlbHex: '#6e6878',
        chairGlbHex: '#9e95a8',
        deskPadHex: '#332f3a',
        lightGlowHex: '#fff3db',
      },
      finance_vault: {
        floorKind: 'walnut',
        floorTintHex: '#a87556',
        slabHex: '#4f3122',
        wallHex: '#cde0d4',
        rugHex: '#275743',
        trimHex: '#c59b45',
        deskGlbHex: '#875138',
        chairGlbHex: '#4c7a64',
        deskPadHex: '#21543f',
        lightGlowHex: '#ffd27d',
      },
      ops_command: {
        floorKind: 'tactical_radar',
        floorTintHex: '#cfe2f5',
        slabHex: '#1f3044',
        wallHex: '#334963',
        rugHex: '#1d334a',
        trimHex: '#22b8cf',
        deskGlbHex: '#6e849c',
        chairGlbHex: '#849eb8',
        deskPadHex: '#16324f',
        lightGlowHex: '#67e8f9',
      },
      product_atelier: {
        floorKind: 'birch_studio',
        floorTintHex: '#fff7eb',
        slabHex: '#d8be98',
        wallHex: '#f6e7ce',
        rugHex: '#e0ae52',
        trimHex: '#c9883a',
        deskGlbHex: '#f0d7b5',
        chairGlbHex: '#ebd09e',
        deskPadHex: '#5d9884',
        lightGlowHex: '#ffd78e',
      },
      hr_bookcafe: {
        floorKind: 'cafe_checker',
        floorTintHex: '#fffaf0',
        slabHex: '#9eb395',
        wallHex: '#d3e3c8',
        rugHex: '#dcc5a4',
        trimHex: '#5e8a66',
        deskGlbHex: '#dfb98f',
        chairGlbHex: '#b4cfb0',
        deskPadHex: '#6a9674',
        lightGlowHex: '#ffcf87',
      },
      ops_carpet: {
        floorKind: 'birch_studio',
        floorTintHex: '#f7ecdc',
        slabHex: '#ccb89f',
        wallHex: '#f2eadf',
        rugHex: '#e3d3be',
        trimHex: '#bfa88e',
        deskGlbHex: '#dfc6a8',
        chairGlbHex: '#e8dccb',
        deskPadHex: '#8f7f6d',
        lightGlowHex: '#ffc87a',
      },
    }
    const archPal = STYLE_ARCH_PALETTE[resolvedStyle] || STYLE_ARCH_PALETTE.product_atelier
    const initIndoorBounce = currentPhase === 'night' ? 0.15 : currentPhase === 'dusk' ? 0.05 : 0

    const slabMat = createClayMat({ color: archPal.slabHex, bumpScale: 0.016 }, track)
    const slab = new THREE.Mesh(shell.slabGeo, slabMat)
    slab.position.y = 0.09
    slab.receiveShadow = true
    slab.castShadow = true
    group.add(slab)

    const floorTex = texPack.styleFloorMaps[archPal.floorKind] || texPack.clayWoodMap
    const floorMat = createClayMat(
      {
        color: archPal.floorTintHex,
        map: floorTex,
        bumpMap:
          archPal.floorKind === 'walnut' || archPal.floorKind === 'birch_studio'
            ? texPack.clayWoodBump
            : texPack.clayStoneTileBump,
        bumpScale: 0.018,
        emissive: '#ffdcb0',
        emissiveIntensity: initIndoorBounce * 0.9,
      },
      track,
    )
    const parquetFloor = new THREE.Mesh(shell.parquetGeo, floorMat)
    parquetFloor.position.y = 0.18
    parquetFloor.receiveShadow = true
    group.add(parquetFloor)

    const roomWallMat = createClayMat(
      {
        color: archPal.wallHex,
        bumpScale: 0.015,
        emissive: '#ffdfba',
        emissiveIntensity: initIndoorBounce,
      },
      track,
    )
    const earthAccent = toEarthClayColor(dept.color, 0.16)
    const carpetMat = createClayMat(
      {
        color: new THREE.Color(archPal.rugHex).lerp(earthAccent, 0.18),
        map:
          resolvedStyle === 'finance_vault'
            ? texPack.styleFloorMaps.mahogany_plaid
            : texPack.clayRugMap,
        bumpMap: texPack.clayRugBump,
        bumpScale: 0.02,
        emissive: '#ffd8ac',
        emissiveIntensity: initIndoorBounce * 0.85,
      },
      track,
    )

    const trimMat = createClayMat(
      {
        color: new THREE.Color(archPal.trimHex).lerp(earthAccent, 0.16),
        bumpScale: 0.018,
      },
      track,
    )
    const windowGlassMat = createClayMat(
      {
        color: isTechRoom ? '#d5eefc' : '#dde6ea',
        emissive: archPal.lightGlowHex,
        emissiveIntensity: nightMode ? 0.52 : currentPhase === 'morning' ? 0.26 : 0.12,
        bumpScale: 0.006,
      },
      track,
    )
    const coveLightMat = createClayMat(
      {
        color: '#fff8ec',
        emissive: archPal.lightGlowHex,
        emissiveIntensity: nightMode ? 1.18 : currentPhase === 'morning' ? 0.56 : 0.28,
        bumpScale: 0.005,
      },
      track,
    )

    const backWallZ = new THREE.Mesh(shell.backWallZGeo, roomWallMat)
    backWallZ.position.set(0, wallH / 2 + 0.08, -d / 2 + wallT / 2)
    backWallZ.castShadow = true
    backWallZ.receiveShadow = true
    group.add(backWallZ)

    const backTrimZ = new THREE.Mesh(shell.backTrimZGeo, trimMat)
    backTrimZ.position.set(0, wallH + 0.12, -d / 2 + wallT / 2)
    backTrimZ.castShadow = true
    backTrimZ.receiveShadow = true
    group.add(backTrimZ)

    const coveStripZ = new THREE.Mesh(shell.coveStripZGeo, coveLightMat)
    coveStripZ.position.set(0, wallH - 0.09, -d / 2 + wallT + 0.03)
    group.add(coveStripZ)

    const baseboardMat =
      resolvedStyle === 'tech_lab' || resolvedStyle === 'ops_command' || resolvedStyle === 'media_studio'
        ? darkClayMat
        : resolvedStyle === 'finance_vault'
          ? trimMat
          : sharedDarkOakMat
    const baseboardZ = new THREE.Mesh(shell.baseboardZGeo, baseboardMat)
    baseboardZ.position.set(0, 0.27, -d / 2 + wallT + 0.025)
    group.add(baseboardZ)

    const backWallX = new THREE.Mesh(shell.backWallXGeo, roomWallMat)
    backWallX.position.set(-w / 2 + wallT / 2, wallH / 2 + 0.08, 0)
    backWallX.castShadow = true
    backWallX.receiveShadow = true
    group.add(backWallX)

    const backTrimX = new THREE.Mesh(shell.backTrimXGeo, trimMat)
    backTrimX.position.set(-w / 2 + wallT / 2, wallH + 0.12, 0)
    backTrimX.castShadow = true
    backTrimX.receiveShadow = true
    group.add(backTrimX)

    const baseboardX = new THREE.Mesh(shell.baseboardXGeo, baseboardMat)
    baseboardX.position.set(-w / 2 + wallT + 0.025, 0.27, 0)
    group.add(baseboardX)

    // ==================== 8 套空间专属侧墙窗型 + 后墙巨幕/壁龛建筑立面 ====================
    const wallXFace = -w / 2 + wallT + 0.035
    const wallZFace = -d / 2 + wallT + 0.055

    if (resolvedStyle === 'executive_oak') {
      // 1) 总裁茶席厅：左墙中式圆月花格窗 + 后墙胡桃木竖向格栅屏风与水墨山水三联轴
      const moonWin = new THREE.Group()
      moonWin.position.set(wallXFace, 1.56, -d * 0.12)
      const moonRing = new THREE.Mesh(
        track(new THREE.TorusGeometry(0.86, 0.085, 12, 32)),
        sharedDarkOakMat,
      )
      moonRing.rotation.y = Math.PI / 2
      moonWin.add(moonRing)
      const moonGlass = new THREE.Mesh(
        track(new THREE.CylinderGeometry(0.82, 0.82, 0.05, 28)),
        windowGlassMat,
      )
      moonGlass.rotation.z = Math.PI / 2
      moonWin.add(moonGlass)
      for (const off of [-0.28, 0.28]) {
        const vBar = new THREE.Mesh(track(new RoundedBoxGeometry(0.08, 1.54, 0.055, 2, 0.02)), sharedDarkOakMat)
        vBar.position.z = off
        moonWin.add(vBar)
        const hBar = new THREE.Mesh(track(new RoundedBoxGeometry(0.08, 0.055, 1.54, 2, 0.02)), sharedDarkOakMat)
        hBar.position.y = off
        moonWin.add(hBar)
      }
      group.add(moonWin)

      // 后墙两侧中式胡桃木竖格栅 + 中央水墨云山画屏
      const slatGeo = track(new RoundedBoxGeometry(0.08, wallH - 0.36, 0.1, 2, 0.025))
      for (let si = -6; si <= 6; si += 1) {
        if (Math.abs(si) <= 2) continue
        const slat = new THREE.Mesh(slatGeo, sharedDarkOakMat)
        slat.position.set(si * (w * 0.062), wallH * 0.52, wallZFace)
        slat.castShadow = true
        group.add(slat)
      }
      const scrollTex = texPack.styleMuralMaps.oriental_scroll || texPack.boardTextures.hq
      const scrollMat = createClayMat({ color: '#ffffff', map: scrollTex, bumpScale: 0.008 }, track)
      const scrollFrame = new THREE.Mesh(
        track(new RoundedBoxGeometry(3.6, 1.56, 0.09, 3, 0.04)),
        sharedDarkOakMat,
      )
      scrollFrame.position.set(0.35, 1.58, wallZFace)
      group.add(scrollFrame)
      const scrollFace = new THREE.Mesh(track(new THREE.PlaneGeometry(3.36, 1.34)), scrollMat)
      scrollFace.position.set(0.35, 1.58, wallZFace + 0.052)
      group.add(scrollFace)
    } else if (resolvedStyle === 'tech_lab') {
      // 2) 极客研发舱：深空机房吸音墙裙 + 左墙长条冰青全景观察窗 + 后墙发光算力遥测矩阵屏与机柜状态柱
      const dadoMat = createClayMat({ color: '#2b394a', bumpScale: 0.012 }, track)
      const dadoZ = new THREE.Mesh(track(new RoundedBoxGeometry(w - 0.5, 1.12, 0.08, 3, 0.03)), dadoMat)
      dadoZ.position.set(0, 0.72, wallZFace - 0.01)
      group.add(dadoZ)
      const dadoX = new THREE.Mesh(track(new RoundedBoxGeometry(0.08, 1.12, d - 0.5, 3, 0.03)), dadoMat)
      dadoX.position.set(wallXFace - 0.01, 0.72, 0)
      group.add(dadoX)

      const stripBorder = new THREE.Mesh(
        track(new RoundedBoxGeometry(0.11, 0.88, Math.min(5.2, d * 0.52), 3, 0.04)),
        dadoMat,
      )
      stripBorder.position.set(wallXFace, 1.72, -0.2)
      group.add(stripBorder)
      const stripPane = new THREE.Mesh(
        track(new RoundedBoxGeometry(0.12, 0.68, Math.min(4.9, d * 0.48), 3, 0.03)),
        windowGlassMat,
      )
      stripPane.position.set(wallXFace, 1.72, -0.2)
      group.add(stripPane)

      const teleTex = texPack.styleMuralMaps.server_telemetry || texPack.boardTextures.tech
      const teleMat = createClayMat(
        {
          color: '#ffffff',
          map: teleTex,
          emissive: '#38bdf8',
          emissiveMap: teleTex,
          emissiveIntensity: 0.42,
          bumpScale: 0.004,
        },
        track,
      )
      const teleBezel = new THREE.Mesh(track(new RoundedBoxGeometry(4.2, 1.44, 0.1, 3, 0.04)), dadoMat)
      teleBezel.position.set(0.95, 1.66, wallZFace)
      group.add(teleBezel)
      const teleFace = new THREE.Mesh(track(new THREE.PlaneGeometry(3.96, 1.24)), teleMat)
      teleFace.position.set(0.95, 1.66, wallZFace + 0.056)
      group.add(teleFace)

      const ledBarGeo = track(new RoundedBoxGeometry(0.07, 1.85, 0.07, 2, 0.02))
      for (const lx of [-w * 0.36, w * 0.36]) {
        const ledBar = new THREE.Mesh(ledBarGeo, coveLightMat)
        ledBar.position.set(lx, 1.45, wallZFace + 0.02)
        group.add(ledBar)
      }
    } else if (resolvedStyle === 'creative_terrazzo') {
      // 3) 设计工坊：左墙双联地中海圆拱高窗 + 后墙 Pantone 色卡画廊与立体几何陶艺浮雕圆盘
      const archGlassGeo = track(new RoundedBoxGeometry(0.11, 1.56, 1.26, 4, 0.42))
      const archFrameGeo = track(new RoundedBoxGeometry(0.09, 1.74, 1.44, 4, 0.48))
      for (const wz of [-1.45, 0.55]) {
        const af = new THREE.Mesh(archFrameGeo, terracottaClayMat)
        af.position.set(wallXFace, 1.52, wz)
        group.add(af)
        const ag = new THREE.Mesh(archGlassGeo, windowGlassMat)
        ag.position.set(wallXFace + 0.01, 1.52, wz)
        group.add(ag)
      }

      const swTex = texPack.styleMuralMaps.color_swatches || texPack.boardTextures.design
      const swMat = createClayMat({ color: '#ffffff', map: swTex, bumpScale: 0.008 }, track)
      const swFrame = new THREE.Mesh(track(new RoundedBoxGeometry(3.7, 1.52, 0.09, 4, 0.08)), rawLinenClayMat)
      swFrame.position.set(0.85, 1.58, wallZFace)
      group.add(swFrame)
      const swFace = new THREE.Mesh(track(new THREE.PlaneGeometry(3.46, 1.3)), swMat)
      swFace.position.set(0.85, 1.58, wallZFace + 0.052)
      group.add(swFace)

      // 立体彩色陶泥艺术圆盘挂饰
      const reliefSpecs: ReadonlyArray<[number, number, number, string]> = [
        [-2.35, 1.76, 0.42, '#e07a5f'],
        [-1.65, 1.34, 0.3, '#e9c46a'],
        [3.35, 1.66, 0.38, '#81b29a'],
      ]
      for (const [rx, ry, rad, col] of reliefSpecs) {
        if (Math.abs(rx) > w * 0.42) continue
        const disc = new THREE.Mesh(
          track(new THREE.CylinderGeometry(rad, rad, 0.08, 24)),
          createClayMat({ color: col, bumpScale: 0.015 }, track),
        )
        disc.rotation.x = Math.PI / 2
        disc.position.set(rx, ry, wallZFace + 0.04)
        group.add(disc)
      }
    } else if (resolvedStyle === 'media_studio') {
      // 4) 柔光灯摄影新媒体舱：无外窗深炭声学吸音矩阵墙 + 红色发光 ON AIR 录影灯箱 + 右后 L 型纯白无影弧幕墙
      const foamMat = createClayMat({ color: '#35303c', bumpScale: 0.022 }, track)
      const foamGeo = track(new RoundedBoxGeometry(0.09, 0.62, 0.62, 3, 0.06))
      for (let r = 0; r < 2; r += 1) {
        for (let c = 0; c < 4; c += 1) {
          const panel = new THREE.Mesh(foamGeo, foamMat)
          panel.position.set(wallXFace, 1.15 + r * 0.76, -2.1 + c * 0.84)
          group.add(panel)
        }
      }
      // 发光红底 ON AIR 录影指示灯箱
      const onAirMat = createClayMat(
        { color: '#ff5a5a', emissive: '#ef4444', emissiveIntensity: 1.05, bumpScale: 0.004 },
        track,
      )
      const onAirBox = new THREE.Mesh(track(new RoundedBoxGeometry(1.42, 0.42, 0.14, 3, 0.06)), onAirMat)
      onAirBox.position.set(-1.6, 2.12, wallZFace + 0.04)
      group.add(onAirBox)

      // 右后角纯白无影摄影背景高幕墙（与地面无影白台无缝衔接）
      const cycWallMat = createClayMat(
        {
          color: '#faf7f0',
          emissive: '#fff4e2',
          emissiveIntensity: 0.16 + initIndoorBounce,
          bumpScale: 0.006,
        },
        track,
      )
      const cycBackW = Math.min(4.6, w * 0.36)
      const cycBack = new THREE.Mesh(
        track(new RoundedBoxGeometry(cycBackW, wallH - 0.24, 0.12, 3, 0.05)),
        cycWallMat,
      )
      cycBack.position.set(w / 2 - cycBackW / 2 - 0.35, wallH * 0.5, wallZFace + 0.03)
      group.add(cycBack)
    } else if (resolvedStyle === 'finance_vault') {
      // 5) 复古银行灯法务财务室：半高桃花心木护墙板 + 黄铜压线 + 拱顶古典格窗 + 翡翠绿罩黄铜银行壁灯
      const wainscotMat = createClayMat(
        { color: '#563424', map: texPack.clayWoodMap, bumpMap: texPack.clayWoodBump, bumpScale: 0.02 },
        track,
      )
      const brassMat = createClayMat(
        { color: '#d4a853', emissive: '#b7791f', emissiveIntensity: 0.12, bumpScale: 0.01 },
        track,
      )
      const emeraldShadeMat = createClayMat(
        { color: '#1f6f50', emissive: '#34d399', emissiveIntensity: 0.32, bumpScale: 0.008 },
        track,
      )
      const wzPanel = new THREE.Mesh(track(new RoundedBoxGeometry(w - 0.5, 1.15, 0.09, 3, 0.03)), wainscotMat)
      wzPanel.position.set(0, 0.74, wallZFace - 0.01)
      group.add(wzPanel)
      const wzRail = new THREE.Mesh(track(new RoundedBoxGeometry(w - 0.46, 0.08, 0.12, 3, 0.03)), brassMat)
      wzRail.position.set(0, 1.33, wallZFace)
      group.add(wzRail)

      const wxPanel = new THREE.Mesh(track(new RoundedBoxGeometry(0.09, 1.15, d - 0.5, 3, 0.03)), wainscotMat)
      wxPanel.position.set(wallXFace - 0.01, 0.74, 0)
      group.add(wxPanel)
      const wxRail = new THREE.Mesh(track(new RoundedBoxGeometry(0.12, 0.08, d - 0.46, 3, 0.03)), brassMat)
      wxRail.position.set(wallXFace, 1.33, 0)
      group.add(wxRail)

      // 古典金框格窗
      const winFrame = new THREE.Group()
      winFrame.position.set(wallXFace + 0.02, 1.72, -d * 0.14)
      winFrame.add(new THREE.Mesh(sharedWinBorderGeo, wainscotMat))
      winFrame.add(new THREE.Mesh(sharedWinPaneGeo, windowGlassMat))
      const brassCross = new THREE.Mesh(sharedWinHMullionGeo, brassMat)
      winFrame.add(brassCross)
      group.add(winFrame)

      // 后墙绿罩黄铜银行壁灯 + 烫金法务牌匾画框
      const plaqueFrame = new THREE.Mesh(track(new RoundedBoxGeometry(2.9, 1.06, 0.1, 3, 0.04)), brassMat)
      plaqueFrame.position.set(1.1, 1.88, wallZFace)
      group.add(plaqueFrame)
      const plaqueInner = new THREE.Mesh(track(new RoundedBoxGeometry(2.68, 0.86, 0.11, 3, 0.03)), wainscotMat)
      plaqueInner.position.set(1.1, 1.88, wallZFace + 0.01)
      group.add(plaqueInner)
      for (const sx of [-1.85, 1.85]) {
        const shade = new THREE.Mesh(
          track(new THREE.SphereGeometry(0.16, 14, 10, 0, Math.PI * 2, 0, Math.PI * 0.58)),
          emeraldShadeMat,
        )
        shade.position.set(1.1 + sx, 2.02, wallZFace + 0.22)
        group.add(shade)
        const bulb = new THREE.Mesh(sharedSconceBulbGeo, coveLightMat)
        bulb.position.set(1.1 + sx, 1.95, wallZFace + 0.22)
        group.add(bulb)
      }
    } else if (resolvedStyle === 'ops_command') {
      // 6) 弧形大屏指挥运营中心：跨后墙 72% 宽度的三联折角弧形全息指挥巨幕 + 侧墙战术装甲观察窗
      const consoleBezelMat = createClayMat({ color: '#172638', bumpScale: 0.01 }, track)
      const opsTex = texPack.styleMuralMaps.ops_panoramic || texPack.boardTextures.tech
      const opsScreenMat = createClayMat(
        {
          color: '#ffffff',
          map: opsTex,
          emissive: '#38bdf8',
          emissiveMap: opsTex,
          emissiveIntensity: 0.52,
          bumpScale: 0.003,
        },
        track,
      )
      const totalScreenW = Math.min(w - 2.2, 8.6)
      const centerW = totalScreenW * 0.44
      const wingW = totalScreenW * 0.27
      const screenH = 1.62

      const centerGroup = new THREE.Group()
      centerGroup.position.set(0, 1.62, wallZFace + 0.08)
      centerGroup.add(new THREE.Mesh(track(new RoundedBoxGeometry(centerW + 0.14, screenH + 0.14, 0.1, 3, 0.04)), consoleBezelMat))
      const cFace = new THREE.Mesh(track(new THREE.PlaneGeometry(centerW, screenH)), opsScreenMat)
      cFace.position.z = 0.058
      centerGroup.add(cFace)
      group.add(centerGroup)

      for (const dir of [-1, 1] as const) {
        const wingGrp = new THREE.Group()
        const angle = -dir * 0.26
        wingGrp.position.set(
          dir * (centerW / 2 + Math.cos(0.26) * (wingW / 2) + 0.06),
          1.62,
          wallZFace + 0.08 + Math.sin(0.26) * (wingW / 2),
        )
        wingGrp.rotation.y = angle
        wingGrp.add(new THREE.Mesh(track(new RoundedBoxGeometry(wingW + 0.12, screenH + 0.14, 0.1, 3, 0.04)), consoleBezelMat))
        const wFace = new THREE.Mesh(track(new THREE.PlaneGeometry(wingW, screenH)), opsScreenMat)
        wFace.position.z = 0.058
        wingGrp.add(wFace)
        group.add(wingGrp)
      }

      // 侧墙战术窄条观察窗
      const slitFrame = new THREE.Mesh(track(new RoundedBoxGeometry(0.11, 0.62, 3.4, 3, 0.04)), consoleBezelMat)
      slitFrame.position.set(wallXFace, 1.82, -0.3)
      group.add(slitFrame)
      const slitGlass = new THREE.Mesh(track(new RoundedBoxGeometry(0.12, 0.42, 3.16, 3, 0.03)), windowGlassMat)
      slitGlass.position.set(wallXFace, 1.82, -0.3)
      group.add(slitGlass)
    } else if (resolvedStyle === 'product_atelier') {
      // 7) 阶梯路演产品共创室：黑框工业风六格大窗 + 后墙超宽巨幅彩色便签敏捷冲刺白板墙
      const loftFrameMat = createClayMat({ color: '#3b4048', bumpScale: 0.012 }, track)
      const loftWin = new THREE.Group()
      loftWin.position.set(wallXFace, 1.54, -d * 0.12)
      loftWin.add(new THREE.Mesh(sharedWinBorderGeo, loftFrameMat))
      loftWin.add(new THREE.Mesh(sharedWinPaneGeo, windowGlassMat))
      for (const mz of [-0.62, 0.62]) {
        const vm = new THREE.Mesh(sharedWinVMullionGeo, loftFrameMat)
        vm.position.z = mz
        loftWin.add(vm)
      }
      loftWin.add(new THREE.Mesh(sharedWinHMullionGeo, loftFrameMat))
      group.add(loftWin)

      const kbW = Math.min(w - 3.2, 5.6)
      const kbTex = texPack.styleMuralMaps.kanban_sprint || texPack.boardTextures.marketing
      const kbMat = createClayMat({ color: '#ffffff', map: kbTex, bumpScale: 0.006 }, track)
      const kbFrame = new THREE.Mesh(track(new RoundedBoxGeometry(kbW + 0.2, 1.54, 0.09, 3, 0.04)), loftFrameMat)
      kbFrame.position.set(0.65, 1.58, wallZFace)
      group.add(kbFrame)
      const kbFace = new THREE.Mesh(track(new THREE.PlaneGeometry(kbW, 1.36)), kbMat)
      kbFace.position.set(0.65, 1.58, wallZFace + 0.052)
      group.add(kbFace)
    } else {
      // 8) 原木书吧人力文化室（及兜底）：后墙三联北欧圆拱嵌入式满墙书龛 + 左墙圆拱温室花箱窗
      const archWin = new THREE.Group()
      archWin.position.set(wallXFace, 1.56, -d * 0.15)
      archWin.add(new THREE.Mesh(track(new RoundedBoxGeometry(0.11, 1.62, 2.3, 4, 0.45)), sharedDeskWoodMat))
      archWin.add(new THREE.Mesh(track(new RoundedBoxGeometry(0.12, 1.42, 2.08, 4, 0.38)), windowGlassMat))
      const flowerBox = new THREE.Mesh(track(new RoundedBoxGeometry(0.28, 0.24, 2.2, 3, 0.06)), terracottaClayMat)
      flowerBox.position.set(0.1, -0.82, 0)
      archWin.add(flowerBox)
      for (const fz of [-0.68, 0, 0.68]) {
        const bush = new THREE.Mesh(
          track(new THREE.SphereGeometry(0.18, 10, 8)),
          sharedPlantLeafMat,
        )
        bush.position.set(0.12, -0.64, fz)
        archWin.add(bush)
      }
      group.add(archWin)

      // 后墙三联圆拱嵌入式书龛
      const nicheBackMat = createClayMat({ color: '#b7906c', bumpScale: 0.015 }, track)
      const nicheArchW = 1.68
      for (const nx of [-2.05, 0, 2.05]) {
        if (Math.abs(nx) + nicheArchW * 0.5 > w * 0.44) continue
        const niche = new THREE.Group()
        niche.position.set(nx, 1.34, wallZFace + 0.04)
        niche.add(new THREE.Mesh(track(new RoundedBoxGeometry(nicheArchW, 2.06, 0.18, 4, 0.42)), sharedDeskWoodMat))
        const innerNiche = new THREE.Mesh(
          track(new RoundedBoxGeometry(nicheArchW - 0.2, 1.88, 0.16, 4, 0.36)),
          nicheBackMat,
        )
        innerNiche.position.z = 0.03
        niche.add(innerNiche)
        for (const sy of [-0.45, 0.05, 0.52]) {
          const plank = new THREE.Mesh(track(new RoundedBoxGeometry(nicheArchW - 0.24, 0.07, 0.26, 2, 0.02)), sharedDarkOakMat)
          plank.position.set(0, sy, 0.08)
          niche.add(plank)
          for (let bi = 0; bi < 4; bi += 1) {
            const bk = new THREE.Mesh(sharedBookGeo, sharedBookMats[(bi + Math.abs(Math.round(nx))) % sharedBookMats.length]!)
            bk.position.set(-0.48 + bi * 0.31, sy + 0.21, 0.09)
            niche.add(bk)
          }
        }
        group.add(niche)
      }
    }

    // 前侧(+Z)矮护墙与门廊特征 + 右侧矮边栏
    const doorGap = Math.min(3.6, Math.max(2.8, w * 0.24))
    const wingW = (w - doorGap) / 2
    for (const dir of [-1, 1]) {
      const wx = dir * (doorGap / 2 + wingW / 2)
      const wing = new THREE.Mesh(shell.frontWingGeo, roomWallMat)
      wing.position.set(wx, 0.35, d / 2 - 0.18)
      wing.castShadow = true
      wing.receiveShadow = true
      group.add(wing)

      const cap = new THREE.Mesh(shell.wingCapGeo, trimMat)
      cap.position.set(wx, 0.66, d / 2 - 0.18)
      cap.castShadow = true
      group.add(cap)

      if (resolvedStyle === 'executive_oak' || resolvedStyle === 'finance_vault') {
        // 门廊胡桃木/黄铜门柱头
        const post = new THREE.Mesh(
          track(new RoundedBoxGeometry(0.36, 0.96, 0.42, 3, 0.08)),
          resolvedStyle === 'finance_vault' ? trimMat : sharedDarkOakMat,
        )
        post.position.set(dir * (doorGap / 2 + 0.18), 0.56, d / 2 - 0.18)
        post.castShadow = true
        group.add(post)
      }
    }
    const welcomeMat = new THREE.Mesh(
      sharedWelcomeMatGeo,
      resolvedStyle === 'tech_lab' || resolvedStyle === 'ops_command' ? trimMat : terracottaClayMat,
    )
    welcomeMat.position.set(0, 0.21, d / 2 - 0.52)
    welcomeMat.receiveShadow = true
    group.add(welcomeMat)

    const rightCurb = new THREE.Mesh(
      shell.rightCurbGeo,
      resolvedStyle === 'media_studio' || resolvedStyle === 'ops_command' ? darkClayMat : roomWallMat,
    )
    rightCurb.position.set(w / 2 - 0.16, 0.32, 0)
    rightCurb.castShadow = true
    rightCurb.receiveShadow = true
    group.add(rightCurb)

    // ==================== 8 套空间专属顶部吊灯 / 天花桁架 / 花架系统 ====================
    const rodHalfX = Math.max(1.5, layout.pendantWidth * 0.38)
    if (resolvedStyle === 'executive_oak') {
      // 中式红木箍暖纸圆筒宫灯阵列
      const lanternBodyGeo = track(new THREE.CylinderGeometry(0.32, 0.28, 0.48, 18))
      const lanternRimGeo = track(new THREE.CylinderGeometry(0.36, 0.36, 0.07, 18))
      for (const pz of layout.pendantZRows) {
        for (const lx of [-rodHalfX * 0.72, 0, rodHalfX * 0.72]) {
          const lGrp = new THREE.Group()
          lGrp.position.set(lx, 2.58, pz)
          lGrp.add(new THREE.Mesh(lanternBodyGeo, coveLightMat))
          const topRim = new THREE.Mesh(lanternRimGeo, sharedDarkOakMat)
          topRim.position.y = 0.25
          lGrp.add(topRim)
          const botRim = new THREE.Mesh(lanternRimGeo, terracottaClayMat)
          botRim.position.y = -0.25
          lGrp.add(botRim)
          const rod = new THREE.Mesh(sharedPendantRodGeo, sharedDarkOakMat)
          rod.position.y = 0.46
          lGrp.add(rod)
          group.add(lGrp)
        }
      }
    } else if (resolvedStyle === 'ops_command') {
      // 指挥中心巨型悬浮双环全息指挥光环灯
      const outerHalo = new THREE.Mesh(
        track(new THREE.TorusGeometry(Math.min(2.6, w * 0.21), 0.085, 12, 40)),
        coveLightMat,
      )
      outerHalo.rotation.x = Math.PI / 2
      outerHalo.position.set(0, 2.68, layout.rugCenterZ)
      group.add(outerHalo)
      const innerHalo = new THREE.Mesh(
        track(new THREE.TorusGeometry(Math.min(1.45, w * 0.12), 0.06, 10, 32)),
        coveLightMat,
      )
      innerHalo.rotation.x = Math.PI / 2
      innerHalo.position.set(0, 2.62, layout.rugCenterZ)
      group.add(innerHalo)
    } else if (resolvedStyle === 'media_studio') {
      // 摄影棚黑色金属灯架横梁 + 4 盏斜射聚光射灯筒
      const trussMat = createClayMat({ color: '#232129', bumpScale: 0.01 }, track)
      for (const pz of layout.pendantZRows) {
        const beam = new THREE.Mesh(track(new RoundedBoxGeometry(layout.pendantWidth + 0.8, 0.14, 0.16, 2, 0.03)), trussMat)
        beam.position.set(0, 2.72, pz)
        group.add(beam)
        for (const sx of [-rodHalfX * 0.8, -rodHalfX * 0.25, rodHalfX * 0.3, rodHalfX * 0.85]) {
          const can = new THREE.Mesh(track(new THREE.CylinderGeometry(0.11, 0.16, 0.3, 12)), trussMat)
          can.position.set(sx, 2.52, pz)
          can.rotation.z = sx > 0 ? -0.28 : 0.22
          group.add(can)
          const lens = new THREE.Mesh(track(new THREE.SphereGeometry(0.1, 10, 8)), coveLightMat)
          lens.position.set(sx, 2.39, pz)
          group.add(lens)
        }
      }
    } else if (resolvedStyle === 'hr_bookcafe') {
      // 原木咖啡花架格栅梁 + 藤编圆罩吊灯 + 垂吊绿萝球
      const pergolaBeamGeo = track(new RoundedBoxGeometry(w - 1.8, 0.11, 0.16, 3, 0.04))
      const rattanDomeGeo = track(new THREE.SphereGeometry(0.32, 16, 10, 0, Math.PI * 2, 0, Math.PI * 0.56))
      for (const pz of layout.pendantZRows) {
        const beam = new THREE.Mesh(pergolaBeamGeo, sharedDeskWoodMat)
        beam.position.set(0, 2.74, pz)
        group.add(beam)
        for (const lx of [-rodHalfX * 0.6, rodHalfX * 0.6]) {
          const dome = new THREE.Mesh(rattanDomeGeo, warmOchreClayMat)
          dome.position.set(lx, 2.56, pz)
          group.add(dome)
          const bulb = new THREE.Mesh(track(new THREE.SphereGeometry(0.13, 10, 10)), coveLightMat)
          bulb.position.set(lx, 2.46, pz)
          group.add(bulb)
        }
        const vine = new THREE.Mesh(track(new THREE.SphereGeometry(0.24, 10, 8)), sharedPlantLeafMat)
        vine.position.set(0, 2.54, pz)
        group.add(vine)
      }
    } else if (resolvedStyle === 'finance_vault') {
      // 英伦黄铜横杆 + 翡翠绿灯罩双头银行家吊灯
      const emeraldMat = createClayMat({ color: '#1e6b4c', emissive: '#34d399', emissiveIntensity: 0.28 }, track)
      const shadeGeo = track(new RoundedBoxGeometry(0.58, 0.18, 0.34, 3, 0.08))
      for (const pz of layout.pendantZRows) {
        const brassBar = new THREE.Mesh(shell.pendantBarGeo, trimMat)
        brassBar.position.set(0, 2.68, pz)
        group.add(brassBar)
        for (const lx of [-rodHalfX * 0.62, 0, rodHalfX * 0.62]) {
          const sh = new THREE.Mesh(shadeGeo, emeraldMat)
          sh.position.set(lx, 2.53, pz)
          group.add(sh)
          const glow = new THREE.Mesh(track(new RoundedBoxGeometry(0.5, 0.06, 0.26, 2, 0.02)), coveLightMat)
          glow.position.set(lx, 2.45, pz)
          group.add(glow)
        }
      }
    } else if (resolvedStyle === 'product_atelier' || resolvedStyle === 'creative_terrazzo') {
      // 创意天窗木梁 + 奶白圆球泡泡吊灯簇
      const globeGeo = track(new THREE.SphereGeometry(0.21, 14, 12))
      for (const pz of layout.pendantZRows) {
        const rafter = new THREE.Mesh(shell.pendantBarGeo, sharedDeskWoodMat)
        rafter.position.set(0, 2.72, pz)
        group.add(rafter)
        for (const lx of [-rodHalfX * 0.68, 0, rodHalfX * 0.68]) {
          const globe = new THREE.Mesh(globeGeo, coveLightMat)
          globe.position.set(lx, 2.48, pz)
          group.add(globe)
        }
      }
    } else {
      // tech_lab：洁净室冰青发光矩形悬浮灯环
      for (const pz of layout.pendantZRows) {
        const pHousing = new THREE.Mesh(shell.pendantBarGeo, darkClayMat)
        pHousing.position.set(0, 2.66, pz)
        pHousing.castShadow = true
        group.add(pHousing)
        const pDiffuser = new THREE.Mesh(shell.pendantDiffuserGeo, coveLightMat)
        pDiffuser.position.set(0, 2.6, pz)
        group.add(pDiffuser)
        for (const rx of [-rodHalfX, rodHalfX]) {
          const rod = new THREE.Mesh(sharedPendantRodGeo, darkClayMat)
          rod.position.set(rx, 2.88, pz)
          group.add(rod)
        }
      }
    }

    // ==================== 8 套空间专属地毯/导光地台造型（彻底打破同款方地毯！） ====================
    if (resolvedStyle === 'creative_terrazzo') {
      // 双色不对称艺术拼圆毯（珊瑚橘大圆毯 + 芥末黄叠层圆毯）
      const rMain = Math.min(layout.rugWidth, layout.rugDepth) * 0.48
      const mainCircle = new THREE.Mesh(
        track(new THREE.CylinderGeometry(rMain, rMain, 0.045, 36)),
        carpetMat,
      )
      mainCircle.position.set(-0.55, 0.215, layout.rugCenterZ - 0.15)
      mainCircle.receiveShadow = true
      group.add(mainCircle)
      const subCircleMat = createClayMat(
        { color: '#e9c46a', map: texPack.clayRugMap, bumpMap: texPack.clayRugBump, bumpScale: 0.02 },
        track,
      )
      const subCircle = new THREE.Mesh(
        track(new THREE.CylinderGeometry(rMain * 0.66, rMain * 0.66, 0.05, 32)),
        subCircleMat,
      )
      subCircle.position.set(1.65, 0.22, layout.rugCenterZ + 0.55)
      subCircle.receiveShadow = true
      group.add(subCircle)
    } else if (resolvedStyle === 'hr_bookcafe') {
      // 治愈系超大圆形粗纺黄麻圆毯
      const rCafe = Math.min(layout.rugWidth, layout.rugDepth) * 0.52
      const cafeRound = new THREE.Mesh(
        track(new THREE.CylinderGeometry(rCafe, rCafe, 0.048, 36)),
        carpetMat,
      )
      cafeRound.position.set(0, 0.216, layout.rugCenterZ)
      cafeRound.receiveShadow = true
      group.add(cafeRound)
    } else if (resolvedStyle === 'media_studio') {
      // 右侧至右后 L 型纯白无影摄影弧形地台（覆盖右半摄影区，对比深炭地面一目了然）
      const cycW = Math.min(5.2, w * 0.4)
      const cycD = d - 1.5
      const cycFloor = new THREE.Mesh(
        track(new RoundedBoxGeometry(cycW, 0.055, cycD, 4, 0.16)),
        carpetMat,
      )
      cycFloor.position.set(w / 2 - cycW / 2 - 0.38, 0.218, 0.15)
      cycFloor.receiveShadow = true
      group.add(cycFloor)
      const markRing = new THREE.Mesh(
        track(new THREE.TorusGeometry(0.75, 0.045, 8, 28)),
        trimMat,
      )
      markRing.rotation.x = Math.PI / 2
      markRing.position.set(w / 2 - 1.85, 0.252, d / 2 - 1.85)
      group.add(markRing)
    } else if (resolvedStyle === 'tech_lab') {
      // 极客机房深蓝防静电垫 + 两条纵贯南北的发光冰青算力冷通道导光槽
      const esdPad = new THREE.Mesh(shell.innerRugGeo, carpetMat)
      esdPad.position.set(0, 0.212, layout.rugCenterZ)
      esdPad.receiveShadow = true
      group.add(esdPad)
      const trenchGeo = track(new RoundedBoxGeometry(0.14, 0.052, d - 1.8, 2, 0.02))
      for (const tx of [-layout.rugWidth * 0.52, layout.rugWidth * 0.52]) {
        const trench = new THREE.Mesh(trenchGeo, coveLightMat)
        trench.position.set(tx, 0.218, 0)
        group.add(trench)
      }
    } else if (resolvedStyle === 'ops_command') {
      // 指挥大厅地面发光战术光环圆台（保留底层雷达地板完整可见！）
      const rRing = Math.min(layout.rugWidth, layout.rugDepth) * 0.46
      const opsRing = new THREE.Mesh(
        track(new THREE.TorusGeometry(rRing, 0.075, 10, 40)),
        coveLightMat,
      )
      opsRing.rotation.x = Math.PI / 2
      opsRing.position.set(0, 0.22, layout.rugCenterZ)
      group.add(opsRing)
    } else if (resolvedStyle === 'executive_oak' || resolvedStyle === 'finance_vault') {
      // 双层镶金边礼宾地毯（外圈暗金镶边 + 内圈朱砂/英伦墨绿主毯）
      const goldBorderMat = createClayMat(
        {
          color: resolvedStyle === 'finance_vault' ? '#cfa352' : '#c99b5e',
          map: texPack.clayRugMap,
          bumpScale: 0.016,
        },
        track,
      )
      const outerBorder = new THREE.Mesh(
        track(new RoundedBoxGeometry(layout.rugWidth + 0.44, 0.04, layout.rugDepth + 0.44, 4, 0.06)),
        goldBorderMat,
      )
      outerBorder.position.set(0, 0.212, layout.rugCenterZ)
      outerBorder.receiveShadow = true
      group.add(outerBorder)
      const innerRug = new THREE.Mesh(shell.innerRugGeo, carpetMat)
      innerRug.position.set(0, 0.222, layout.rugCenterZ)
      innerRug.receiveShadow = true
      group.add(innerRug)
    } else if (resolvedStyle === 'product_atelier') {
      // 产品共创双色分区拼毯（左暖琥珀敏捷区 + 右薄荷青头脑风暴区）
      const halfW = layout.rugWidth * 0.47
      const leftZone = new THREE.Mesh(
        track(new RoundedBoxGeometry(halfW, 0.046, layout.rugDepth, 4, 0.08)),
        carpetMat,
      )
      leftZone.position.set(-halfW * 0.54, 0.215, layout.rugCenterZ)
      leftZone.receiveShadow = true
      group.add(leftZone)
      const rightZoneMat = createClayMat(
        { color: '#83b29b', map: texPack.clayRugMap, bumpMap: texPack.clayRugBump, bumpScale: 0.02 },
        track,
      )
      const rightZone = new THREE.Mesh(
        track(new RoundedBoxGeometry(halfW, 0.046, layout.rugDepth, 4, 0.08)),
        rightZoneMat,
      )
      rightZone.position.set(halfW * 0.54, 0.215, layout.rugCenterZ)
      rightZone.receiveShadow = true
      group.add(rightZone)
    } else {
      const innerRug = new THREE.Mesh(shell.innerRugGeo, carpetMat)
      innerRug.position.set(0, 0.215, layout.rugCenterZ)
      innerRug.receiveShadow = true
      group.add(innerRug)
    }

    // InstancedMesh 纯手工陶土圆润工位组（严格按容量档位动态生成 4 / 6 / 8 / 12 / 16 / 20 套工位！）
    const deskOffsets = layout.deskSlots
    const deskCount = deskOffsets.length
    const lampCount = Math.max(1, Math.ceil(deskCount / 2))
    const laptopCount = Math.max(1, Math.floor(deskCount / 2))
    const roomDeskWoodMat = createClayMat(
      {
        color: archPal.deskGlbHex,
        map: texPack.clayWoodMap,
        bumpMap: texPack.clayWoodBump,
        bumpScale: 0.018,
      },
      track,
    )
    const deskTopInst = track(new THREE.InstancedMesh(sharedDeskTopGeo, roomDeskWoodMat, deskCount))
    const deskPadMat = createClayMat({ color: archPal.deskPadHex, bumpScale: 0.012 }, track)
    const deskMatInst = track(new THREE.InstancedMesh(sharedDeskMatGeo, deskPadMat, deskCount))
    const deskLegInst = track(new THREE.InstancedMesh(sharedDeskLegGeo, sharedCreamLegMat, deskCount * 4))
    const monitorInst = track(new THREE.InstancedMesh(sharedMonitorGeo, sharedMonitorMat, deskCount))
    const neckInst = track(new THREE.InstancedMesh(sharedMonitorNeckGeo, sharedCreamLegMat, deskCount))
    const screenTex = texPack.screenTextures[studioTheme]
    const screenGlowMat = createClayMat(
      {
        color: '#ffffff',
        map: screenTex,
        emissive: '#fff4e0',
        emissiveMap: screenTex,
        emissiveIntensity: 0.22,
        bumpScale: 0.005,
        sheen: 0.06,
      },
      track,
    )
    const screenInst = track(new THREE.InstancedMesh(sharedScreenFaceGeo, screenGlowMat, deskCount))
    const kbdInst = track(new THREE.InstancedMesh(sharedKeyboardGeo, sharedKeyboardMat, deskCount))
    const mugInst = track(new THREE.InstancedMesh(sharedMugGeo, sharedMugMat, deskCount))
    const lampStemInst = track(new THREE.InstancedMesh(sharedLampStemGeo, terracottaClayMat, lampCount))
    const lampDomeInst = track(new THREE.InstancedMesh(sharedLampDomeGeo, coveLightMat, lampCount))
    const laptopInst = track(new THREE.InstancedMesh(sharedLaptopGeo, rawLinenClayMat, laptopCount))

    const chairMat = createClayMat(
      {
        color: new THREE.Color(archPal.chairGlbHex).lerp(earthAccent, 0.16),
        map: texPack.clayRugMap,
        bumpMap: texPack.clayFabricBump,
        bumpScale: 0.018,
      },
      track,
    )
    const chairSeatInst = track(new THREE.InstancedMesh(sharedChairSeatGeo, chairMat, deskCount))
    const chairStemInst = track(new THREE.InstancedMesh(sharedChairStemGeo, sharedMonitorMat, deskCount))
    const chairBaseInst = track(new THREE.InstancedMesh(sharedChairBaseGeo, sharedMonitorMat, deskCount))
    const chairBackInst = track(new THREE.InstancedMesh(sharedChairBackGeo, chairMat, deskCount))

    const dummy = new THREE.Object3D()
    const legLocalOffsets: ReadonlyArray<[number, number]> = [
      [-0.82, -0.36],
      [0.82, -0.36],
      [-0.82, 0.36],
      [0.82, 0.36],
    ]
    deskOffsets.forEach(([dx, dz], i) => {
      dummy.position.set(dx, 0.76, dz)
      dummy.rotation.set(0, 0, 0)
      dummy.scale.setScalar(1)
      dummy.updateMatrix()
      deskTopInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx - 0.04, 0.808, dz + 0.13)
      dummy.updateMatrix()
      deskMatInst.setMatrixAt(i, dummy.matrix)

      legLocalOffsets.forEach(([lx, lz], li) => {
        dummy.position.set(dx + lx, 0.42, dz + lz)
        dummy.rotation.set(0, 0, 0)
        dummy.updateMatrix()
        deskLegInst.setMatrixAt(i * 4 + li, dummy.matrix)
      })

      dummy.position.set(dx, 1.13, dz - 0.26)
      dummy.rotation.set(0, 0, 0)
      dummy.updateMatrix()
      monitorInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 1.13, dz - 0.228)
      dummy.rotation.set(0, 0, 0)
      dummy.updateMatrix()
      screenInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 0.88, dz - 0.27)
      dummy.updateMatrix()
      neckInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx - 0.05, 0.826, dz + 0.14)
      dummy.updateMatrix()
      kbdInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx + 0.64, 0.865, dz + 0.14)
      dummy.updateMatrix()
      mugInst.setMatrixAt(i, dummy.matrix)

      // 交替配饰：偶工位配香槟金设计师台灯，奇工位配铝合金笔记本支架，打破工位千篇一律
      if (i % 2 === 0) {
        const li = i / 2
        dummy.position.set(dx - 0.68, 0.96, dz - 0.18)
        dummy.rotation.set(0, 0, 0)
        dummy.updateMatrix()
        lampStemInst.setMatrixAt(li, dummy.matrix)
        dummy.position.set(dx - 0.68, 1.15, dz - 0.18)
        dummy.updateMatrix()
        lampDomeInst.setMatrixAt(li, dummy.matrix)
      } else {
        const bi = (i - 1) / 2
        dummy.position.set(dx - 0.66, 0.835, dz + 0.04)
        dummy.rotation.set(0.18, 0.24, 0)
        dummy.updateMatrix()
        laptopInst.setMatrixAt(bi, dummy.matrix)
        dummy.rotation.set(0, 0, 0)
      }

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

      dummy.position.set(dx, 0.74, dz + 1.05)
      dummy.updateMatrix()
      chairBackInst.setMatrixAt(i, dummy.matrix)
    })

    const proceduralDesksGroup = new THREE.Group()
    for (const inst of [
      deskTopInst,
      deskMatInst,
      deskLegInst,
      monitorInst,
      screenInst,
      neckInst,
      kbdInst,
      mugInst,
      lampStemInst,
      lampDomeInst,
      laptopInst,
      chairSeatInst,
      chairStemInst,
      chairBaseInst,
      chairBackInst,
    ]) {
      inst.instanceMatrix.needsUpdate = true
      inst.castShadow = true
      inst.receiveShadow = true
      proceduralDesksGroup.add(inst)
    }
    group.add(proceduralDesksGroup)

    const deptPropFile = resolveDepartmentPropModel(dept, zStyle)
    void Promise.all([
      loadClayModelAsset('office-desk.glb'),
      loadClayModelAsset('monitor-keyboard.glb'),
      loadClayModelAsset('office-chair.glb'),
      loadClayModelAsset(deptPropFile),
      loadClayModelAsset('prop-general.glb'),
    ]).then(([deskAsset, monAsset, chairAsset, deptPropAsset, genPropAsset]) => {
      if (disposed || isRoomDisposed || !deskAsset || !monAsset || !chairAsset) return
      const glbDesksGroup = new THREE.Group()
      const glbMat = getSharedClayMaterial()
      const deskTintMat = track(createClayMaterial({ color: archPal.deskGlbHex }))
      const chairTintMat = track(createClayMaterial({ color: archPal.chairGlbHex }))
      const glbDeskInst = track(new THREE.InstancedMesh(deskAsset.geometry, deskTintMat, deskCount))
      const glbMonInst = track(new THREE.InstancedMesh(monAsset.geometry, glbMat, deskCount))
      const glbChairInst = track(new THREE.InstancedMesh(chairAsset.geometry, chairTintMat, deskCount))
      const glbPadInst = track(new THREE.InstancedMesh(sharedDeskMatGeo, deskPadMat, deskCount))

      const primaryProp = deptPropAsset || genPropAsset
      const secondaryProp = genPropAsset || deptPropAsset
      const evenPropCount = Math.ceil(deskCount / 2)
      const oddPropCount = Math.floor(deskCount / 2)
      const evenPropInst = primaryProp
        ? track(new THREE.InstancedMesh(primaryProp.geometry, glbMat, evenPropCount))
        : null
      const oddPropInst =
        secondaryProp && oddPropCount > 0
          ? track(new THREE.InstancedMesh(secondaryProp.geometry, glbMat, oddPropCount))
          : null

      const sDesk = 1.94 / Math.max(deskAsset.size.width, 1e-4)
      const deskTopY = 0.205 + deskAsset.size.height * sDesk
      const sMon = 0.56 / Math.max(monAsset.size.height, 1e-4)
      const sChair = 0.94 / Math.max(chairAsset.size.height, 1e-4)
      const sPrimaryProp = primaryProp ? 0.3 / Math.max(primaryProp.size.height, 1e-4) : 1
      const sSecondaryProp = secondaryProp ? 0.3 / Math.max(secondaryProp.size.height, 1e-4) : 1

      const glbDummy = new THREE.Object3D()
      deskOffsets.forEach(([dx, dz], i) => {
        glbDummy.position.set(dx, 0.205, dz)
        glbDummy.rotation.set(0, 0, 0)
        glbDummy.scale.setScalar(sDesk)
        glbDummy.updateMatrix()
        glbDeskInst.setMatrixAt(i, glbDummy.matrix)

        glbDummy.position.set(dx + 0.08, deskTopY - 0.006, dz - 0.02)
        glbDummy.rotation.set(0, 0, 0)
        glbDummy.scale.setScalar(sMon)
        glbDummy.updateMatrix()
        glbMonInst.setMatrixAt(i, glbDummy.matrix)

        glbDummy.position.set(dx + 0.04, deskTopY + 0.008, dz + 0.14)
        glbDummy.rotation.set(0, 0, 0)
        glbDummy.scale.set(0.92, 0.65, 0.88)
        glbDummy.updateMatrix()
        glbPadInst.setMatrixAt(i, glbDummy.matrix)

        glbDummy.position.set(dx, 0.205, dz + 0.88)
        glbDummy.rotation.set(0, Math.PI, 0)
        glbDummy.scale.setScalar(sChair)
        glbDummy.updateMatrix()
        glbChairInst.setMatrixAt(i, glbDummy.matrix)

        if (i % 2 === 0 && evenPropInst) {
          glbDummy.position.set(dx - 0.62, deskTopY - 0.005, dz - 0.08)
          glbDummy.rotation.set(0, 0.22, 0)
          glbDummy.scale.setScalar(sPrimaryProp)
          glbDummy.updateMatrix()
          evenPropInst.setMatrixAt(i / 2, glbDummy.matrix)
        } else if (i % 2 === 1 && oddPropInst) {
          glbDummy.position.set(dx - 0.62, deskTopY - 0.005, dz - 0.08)
          glbDummy.rotation.set(0, -0.26, 0)
          glbDummy.scale.setScalar(sSecondaryProp)
          glbDummy.updateMatrix()
          oddPropInst.setMatrixAt((i - 1) / 2, glbDummy.matrix)
        }
      })

      for (const inst of [glbDeskInst, glbMonInst, glbChairInst, glbPadInst, evenPropInst, oddPropInst]) {
        if (!inst) continue
        inst.instanceMatrix.needsUpdate = true
        inst.castShadow = true
        inst.receiveShadow = true
        glbDesksGroup.add(inst)
      }
      group.add(glbDesksGroup)
      proceduralDesksGroup.visible = false
    })

    // InstancedMesh 多簇圆润陶土盆栽（优先加载 Blender potted-plant.glb）
    const plantOffsets: Array<[number, number]> = [
      [-w / 2 + 0.95, -d / 2 + 0.95],
      [w / 2 - 0.95, -d / 2 + 0.95],
      [-w / 2 + 0.95, d / 2 - 1.05],
    ]
    const proceduralPlantsGroup = new THREE.Group()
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
    proceduralPlantsGroup.add(potInst)
    proceduralPlantsGroup.add(bushInst)
    group.add(proceduralPlantsGroup)

    void loadClayModelAsset('potted-plant.glb').then((plantAsset) => {
      if (disposed || isRoomDisposed || !plantAsset) return
      const plantGlbInst = track(
        new THREE.InstancedMesh(plantAsset.geometry, getSharedClayMaterial(), plantOffsets.length),
      )
      const sPlant = 1.12 / Math.max(plantAsset.size.height, 1e-4)
      const pDummy = new THREE.Object3D()
      plantOffsets.forEach(([px, pz], idx) => {
        pDummy.position.set(px, 0.205, pz)
        pDummy.rotation.set(0, idx * 2.1, 0)
        pDummy.scale.setScalar(sPlant)
        pDummy.updateMatrix()
        plantGlbInst.setMatrixAt(idx, pDummy.matrix)
      })
      plantGlbInst.instanceMatrix.needsUpdate = true
      plantGlbInst.castShadow = true
      plantGlbInst.receiveShadow = true
      group.add(plantGlbInst)
      proceduralPlantsGroup.visible = false
    })

    // 家具底部真实接地接触阴影垫（InstancedMesh 合批）
    const shelfX = -Math.min(3.2, w * 0.24)
    if (contactTex) {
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
        [shelfX, -d / 2 + 0.72, 2.55, 1.0],
        [-w / 2 + 0.92, d * 0.11, 1.35, 2.65],
      ]
      const furnAoInst = track(new THREE.InstancedMesh(sharedFurnAoGeo, furnAoMat, furnAoSpots.length))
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

    // ==================== 8 套空间差异化周边家具组（淘汰千篇一律的书柜+沙发+售货机三件套克隆！） ====================
    const shelfGroup = new THREE.Group()
    shelfGroup.position.set(shelfX, 0.2, -d / 2 + 0.66)
    if (resolvedStyle === 'ops_command' || resolvedStyle === 'hr_bookcafe') {
      // ops_command 后墙为跨墙三联巨幕、hr_bookcafe 后墙为三联嵌入式拱形书龛，保持无遮挡视野
    } else if (resolvedStyle === 'tech_lab') {
      // 极客研发舱：左后方布置深空灰双联副算力机柜 + 冰青状态灯条（拒绝木头书柜）
      const rackMat = createClayMat({ color: '#243242', bumpScale: 0.012 }, track)
      for (const rx of [-0.58, 0.58]) {
        const rack = new THREE.Mesh(track(new RoundedBoxGeometry(0.98, 1.88, 0.68, 3, 0.06)), rackMat)
        rack.position.set(rx, 0.94, 0.05)
        rack.castShadow = true
        rack.receiveShadow = true
        shelfGroup.add(rack)
        for (const ly of [0.55, 0.95, 1.35, 1.65]) {
          const led = new THREE.Mesh(track(new RoundedBoxGeometry(0.68, 0.05, 0.04, 2, 0.015)), coveLightMat)
          led.position.set(rx, ly, 0.4)
          shelfGroup.add(led)
        }
      }
    } else if (resolvedStyle === 'media_studio') {
      // 摄影新媒体舱：左后方布置黑色航空器材箱与导演监视器推车
      const caseMat = createClayMat({ color: '#2b2833', bumpScale: 0.014 }, track)
      const flightCase = new THREE.Mesh(track(new RoundedBoxGeometry(1.45, 0.82, 0.66, 3, 0.06)), caseMat)
      flightCase.position.set(-0.2, 0.41, 0.06)
      flightCase.castShadow = true
      shelfGroup.add(flightCase)
      const dirMon = new THREE.Mesh(track(new RoundedBoxGeometry(0.92, 0.58, 0.08, 3, 0.03)), caseMat)
      dirMon.position.set(-0.2, 1.18, 0.06)
      shelfGroup.add(dirMon)
      const dirFace = new THREE.Mesh(
        track(new THREE.PlaneGeometry(0.8, 0.46)),
        createClayMat({ color: '#38bdf8', emissive: '#38bdf8', emissiveIntensity: 0.35 }, track),
      )
      dirFace.position.set(-0.2, 1.18, 0.11)
      shelfGroup.add(dirFace)
    } else {
      // executive_oak / finance_vault / creative_terrazzo / product_atelier：主题着色档案书柜或画材架
      const shelfTint =
        resolvedStyle === 'finance_vault'
          ? '#6e3f2b'
          : resolvedStyle === 'executive_oak'
            ? '#8c5d3c'
            : '#f0dac0'
      void loadClayModelAsset('bookshelf-cabinet.glb').then((shelfAsset) => {
        if (disposed || isRoomDisposed || !shelfAsset) return
        const sShelf = 1.78 / Math.max(shelfAsset.size.height, 1e-4)
        const cabMat = track(createClayMaterial({ color: shelfTint }))
        for (const sx of [-0.56, 0.56]) {
          const cab = new THREE.Mesh(shelfAsset.geometry, cabMat)
          cab.scale.setScalar(sShelf)
          cab.position.set(sx, 0.005, -0.02)
          cab.castShadow = true
          cab.receiveShadow = true
          shelfGroup.add(cab)
        }
      })
    }
    group.add(shelfGroup)

    // 靠左墙功能区：技术/指挥/影棚使用专业控制台或器材台，文化/高管/设计使用主题色休闲沙发
    const couchGroup = new THREE.Group()
    couchGroup.position.set(-w / 2 + 0.92, 0.2, d * 0.11)
    if (resolvedStyle === 'tech_lab' || resolvedStyle === 'ops_command') {
      // 硬件调试工作台 / 战术边侧值班台（替代居家软沙发）
      const benchMat = createClayMat({ color: '#2d3f54', bumpScale: 0.014 }, track)
      const sideConsole = new THREE.Mesh(track(new RoundedBoxGeometry(0.76, 0.78, 2.2, 3, 0.08)), benchMat)
      sideConsole.position.set(0, 0.39, 0)
      sideConsole.castShadow = true
      couchGroup.add(sideConsole)
      const beacon = new THREE.Mesh(track(new RoundedBoxGeometry(0.14, 0.08, 1.8, 2, 0.03)), coveLightMat)
      beacon.position.set(0.28, 0.81, 0)
      couchGroup.add(beacon)
    } else if (resolvedStyle === 'media_studio') {
      // 影棚收音摇臂与三脚架柔光辅灯组
      const standMat = createClayMat({ color: '#25222c', bumpScale: 0.01 }, track)
      for (const lz of [-0.75, 0.75]) {
        const pole = new THREE.Mesh(track(new THREE.CylinderGeometry(0.04, 0.06, 1.55, 10)), standMat)
        pole.position.set(0, 0.78, lz)
        couchGroup.add(pole)
        const soft = new THREE.Mesh(track(new RoundedBoxGeometry(0.24, 0.52, 0.52, 3, 0.08)), coveLightMat)
        soft.position.set(0.08, 1.48, lz)
        couchGroup.add(soft)
      }
    } else {
      const sofaTintMap: Partial<Record<CampusZoneStyle, string>> = {
        executive_oak: '#b57c52',
        finance_vault: '#2f634d',
        creative_terrazzo: '#e28f73',
        product_atelier: '#e2b254',
        hr_bookcafe: '#8eb897',
      }
      const sofaTint = sofaTintMap[resolvedStyle] || '#dfd3c3'
      void loadClayModelClone('cozy-sofa.glb', { targetWidth: 2.16 }).then((sofaClone) => {
        if (disposed || isRoomDisposed || !sofaClone) return
        const customSofaMat = track(createClayMaterial({ color: sofaTint }))
        sofaClone.mesh.traverse((child) => {
          if ((child as THREE.Mesh).isMesh) {
            ;(child as THREE.Mesh).material = customSofaMat
          }
        })
        sofaClone.mesh.rotation.y = Math.PI / 2
        sofaClone.mesh.position.set(-0.04, 0.005, 0)
        couchGroup.add(sofaClone.mesh)
      })
    }
    group.add(couchGroup)

    // 右墙中部功能区：按部门属性分化（不再所有房间摆同款饮水机+售货机！）
    const coolerGroup = new THREE.Group()
    coolerGroup.position.set(w / 2 - 0.82, 0.2, -d * 0.24)
    if (resolvedStyle === 'hr_bookcafe') {
      // 人力书吧：薄荷绿意式手冲咖啡吧台 + 浓缩咖啡机
      const mintBarMat = createClayMat({ color: '#7eb092', bumpScale: 0.015 }, track)
      const barBody = new THREE.Mesh(track(new RoundedBoxGeometry(0.82, 0.86, 2.05, 4, 0.1)), mintBarMat)
      barBody.position.y = 0.43
      barBody.castShadow = true
      coolerGroup.add(barBody)
      const barTop = new THREE.Mesh(track(new RoundedBoxGeometry(0.9, 0.09, 2.16, 3, 0.04)), sharedDeskWoodMat)
      barTop.position.y = 0.89
      coolerGroup.add(barTop)
      const esp = new THREE.Mesh(sharedEspressoBodyGeo, terracottaClayMat)
      esp.position.set(0.02, 1.09, -0.35)
      coolerGroup.add(esp)
    } else if (resolvedStyle === 'executive_oak' || resolvedStyle === 'finance_vault') {
      // 总裁厅 / 财务室：红木博古边柜 / 机密卷宗矮柜 + 黄铜台灯
      const credMat = createClayMat(
        { color: resolvedStyle === 'finance_vault' ? '#5c3726' : '#7d5136', bumpScale: 0.016 },
        track,
      )
      const cred = new THREE.Mesh(track(new RoundedBoxGeometry(0.76, 0.88, 1.96, 3, 0.08)), credMat)
      cred.position.y = 0.44
      cred.castShadow = true
      coolerGroup.add(cred)
      const lamp = new THREE.Mesh(track(new THREE.SphereGeometry(0.18, 12, 10)), coveLightMat)
      lamp.position.set(0, 1.04, 0.45)
      coolerGroup.add(lamp)
    } else if (resolvedStyle === 'creative_terrazzo') {
      // 设计工坊：高低双联雕塑展台 + 彩色石膏几何体
      for (const [pz, ph, col] of [
        [-0.52, 0.86, '#e07a5f'],
        [0.48, 0.66, '#81b29a'],
      ] as const) {
        const ped = new THREE.Mesh(track(new THREE.CylinderGeometry(0.32, 0.34, ph, 20)), rawLinenClayMat)
        ped.position.set(0, ph / 2, pz)
        ped.castShadow = true
        coolerGroup.add(ped)
        const art = new THREE.Mesh(
          track(new THREE.DodecahedronGeometry(0.22, 0)),
          createClayMat({ color: col, bumpScale: 0.014 }, track),
        )
        art.position.set(0, ph + 0.22, pz)
        art.castShadow = true
        coolerGroup.add(art)
      }
    } else if (resolvedStyle === 'media_studio') {
      // 影棚右侧留白给 L 型纯白无影弧幕延伸区，仅摆一只反光板立架
      const refl = new THREE.Mesh(track(new RoundedBoxGeometry(0.08, 1.48, 0.92, 3, 0.04)), coveLightMat)
      refl.position.set(-0.08, 0.82, -0.3)
      refl.rotation.y = -0.32
      coolerGroup.add(refl)
    } else if (resolvedStyle === 'product_atelier') {
      // 产品共创室：仅保留轻巧茶水机 + 站立式圆桌讨论岛
      const highTop = new THREE.Mesh(track(new THREE.CylinderGeometry(0.48, 0.48, 0.08, 22)), sharedDeskWoodMat)
      highTop.position.set(-0.1, 0.92, 0.35)
      coolerGroup.add(highTop)
      const highPed = new THREE.Mesh(track(new THREE.CylinderGeometry(0.08, 0.22, 0.9, 14)), darkClayMat)
      highPed.position.set(-0.1, 0.45, 0.35)
      coolerGroup.add(highPed)
      void loadClayModelClone('water-cooler.glb', { targetHeight: 1.24 }).then((coolerClone) => {
        if (disposed || isRoomDisposed || !coolerClone) return
        coolerClone.mesh.rotation.y = -Math.PI / 2
        coolerClone.mesh.position.set(0.05, 0.005, -0.56)
        coolerGroup.add(coolerClone.mesh)
      })
    } else {
      // tech_lab / ops_command：仅研发/值班舱保留自助能量补给售货机
      void Promise.all([
        loadClayModelClone('water-cooler.glb', { targetHeight: 1.26 }),
        loadClayModelClone('vending-machine.glb', { targetHeight: 1.58 }),
      ]).then(([coolerClone, vendingClone]) => {
        if (disposed || isRoomDisposed || (!coolerClone && !vendingClone)) return
        if (coolerClone) {
          coolerClone.mesh.rotation.y = -Math.PI / 2
          coolerClone.mesh.position.set(0.05, 0.005, -0.52)
          coolerGroup.add(coolerClone.mesh)
        }
        if (vendingClone) {
          vendingClone.mesh.rotation.y = -Math.PI / 2
          vendingClone.mesh.position.set(0.02, 0.005, 0.34)
          coolerGroup.add(vendingClone.mesh)
        }
      })
    }
    group.add(coolerGroup)

    // ==================== 部门地标级 Blender 5.3 主题主景核心区（放大至 ~2.85m 并配专属建筑地台！） ====================
    const cornerZone = new THREE.Group()
    cornerZone.position.set(w / 2 - 1.92, 0.2, d / 2 - 1.92)

    // 每套空间主景下方的专属定制建筑地台（未加载完 GLB 前亦具备鲜明体量感）
    if (resolvedStyle === 'executive_oak') {
      const teaDeck = new THREE.Mesh(
        track(new RoundedBoxGeometry(2.96, 0.1, 2.56, 4, 0.14)),
        sharedDarkOakMat,
      )
      teaDeck.position.y = 0.05
      teaDeck.receiveShadow = true
      cornerZone.add(teaDeck)
    } else if (resolvedStyle === 'tech_lab' || resolvedStyle === 'ops_command') {
      const techPodium = new THREE.Mesh(
        track(new THREE.CylinderGeometry(1.48, 1.56, 0.09, 32)),
        createClayMat({ color: '#1b2b3c', bumpScale: 0.01 }, track),
      )
      techPodium.position.y = 0.045
      cornerZone.add(techPodium)
      const podHalo = new THREE.Mesh(
        track(new THREE.TorusGeometry(1.5, 0.04, 8, 32)),
        coveLightMat,
      )
      podHalo.rotation.x = Math.PI / 2
      podHalo.position.y = 0.085
      cornerZone.add(podHalo)
    } else if (resolvedStyle === 'finance_vault') {
      const vaultPad = new THREE.Mesh(
        track(new RoundedBoxGeometry(2.76, 0.09, 2.46, 4, 0.1)),
        trimMat,
      )
      vaultPad.position.y = 0.045
      cornerZone.add(vaultPad)
    } else if (resolvedStyle === 'creative_terrazzo' || resolvedStyle === 'hr_bookcafe') {
      const roundPad = new THREE.Mesh(
        track(new THREE.CylinderGeometry(1.46, 1.46, 0.07, 32)),
        createClayMat(
          { color: resolvedStyle === 'hr_bookcafe' ? '#a6c49f' : '#f2cc8f', bumpScale: 0.014 },
          track,
        ),
      )
      roundPad.position.y = 0.035
      cornerZone.add(roundPad)
    }

    const setpieceFile = resolveDepartmentSetpieceModel(resolvedStyle)
    const setpieceSpan = Math.min(2.92, Math.max(2.48, Math.min(w, d) * 0.245))
    void loadClayModelClone(setpieceFile, { targetWidth: setpieceSpan }).then((setpieceClone) => {
      if (disposed || isRoomDisposed || !setpieceClone) return
      setpieceClone.mesh.rotation.y = Math.PI - 0.35
      setpieceClone.mesh.position.set(0, 0.06, 0)
      cornerZone.add(setpieceClone.mesh)
    })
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
    const highlightPlane = new THREE.Mesh(shell.highlightPlaneGeo, highlightRingMat)
    highlightPlane.position.y = 0.05
    highlightPlane.layers.set(OVERLAY_NO_AO_LAYER)
    group.add(highlightPlane)

    // 夜景/晨曦室内宽域柔暖主灯（低衰减柔和覆盖全房桌面与地毯，syncRoomLightBudget 按 16 盏预算动态管理）
    const roomLight = new THREE.PointLight('#ffdca4', 0, Math.max(26, Math.max(w, d) * 1.85), 0.88)
    roomLight.position.set(0, 3.1, 0.2)
    roomLight.visible = false
    group.add(roomLight)

    // 射线拾取透明顶面
    const pickMesh = new THREE.Mesh(
      shell.pickPlaneGeo,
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
      const clickedRoom = roomActors.get(dept.id)
      if (clickedRoom) clickedRoom.squishVel = 1.45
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
      layout,
      group,
      targetPos: new THREE.Vector3(dept.x, 0, dept.z),
      floorMat,
      roomWallMat,
      carpetMat,
      trimMat,
      chairMat,
      windowGlassMat,
      coveLightMat,
      highlightRingMat,
      roomLight,
      labelObj,
      labelEl,
      pickMesh,
      disposables,
      spawnProgress: 0,
      removing: false,
      removeProgress: 0,
      squishVal: 0,
      squishVel: 0,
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

  /** 计算成员在所属房间内的稳定无碰撞工位坐标（按当前房间的动态容量工位阵列落座） */
  function deskSeatPosInRoom(
    roomPos: THREE.Vector3,
    slotIdx: number,
    layout?: RoomLayoutSpec,
  ): THREE.Vector3 {
    const slots = layout?.deskSlots ?? ROOM_DESK_SLOTS
    const [dx, dz] = slots[Math.abs(slotIdx) % slots.length]!
    return new THREE.Vector3(roomPos.x + dx, 0.2, roomPos.z + dz + 0.56)
  }

  /** 在房间安全走廊/茶歇区内挑选无碰撞目标点（绝不进入桌子、圆桌、沙发或服务器包围盒） */
  function safeSpotInRoom(
    roomPos: THREE.Vector3,
    status: SimEmployee['status'],
    slotIdx: number,
    seed: number,
    layout?: RoomLayoutSpec,
  ): THREE.Vector3 {
    if (status === 'offline') {
      return deskSeatPosInRoom(roomPos, slotIdx, layout)
    }
    if (status === 'working' && seed % 3 !== 0) {
      return deskSeatPosInRoom(roomPos, slotIdx, layout)
    }
    const aisles = layout?.aisleSpots ?? ROOM_SAFE_AISLE_SPOTS
    const [ax, az] = aisles[Math.abs(seed + slotIdx) % aisles.length]!
    return new THREE.Vector3(roomPos.x + ax, 0.2, roomPos.z + az)
  }

  function resolveSlotIndexForEmp(emp: SimEmployee, room?: RoomActor): number {
    const slotCount = room?.layout.deskSlots.length ?? ROOM_DESK_SLOTS.length
    if (emp.seatIndex && emp.seatIndex > 0 && emp.seatIndex < 900) {
      return (emp.seatIndex - 1) % slotCount
    }
    const used = new Set<number>()
    for (const other of employeeActors.values()) {
      if (!other.removing && other.currentDeptId === emp.deptId && other.id !== emp.id) {
        used.add(other.slotIdx)
      }
    }
    for (let s = 0; s < slotCount; s += 1) {
      if (!used.has(s)) return s
    }
    return hashString(emp.id) % slotCount
  }

  /** 20+ 部门 WebGL 性能预算：动态只激活离镜头最近/选中的至多 6 盏室内点光源，其余房间由零开销自发光灯槽维持温馨暖光 */
  function syncRoomLightBudget(): void {
    const rooms = [...roomActors.values()].filter((r) => !r.removing)
    if (currentRoomLampIntensity <= 0.01) {
      for (const r of rooms) {
        r.roomLight.intensity = 0
        r.roomLight.visible = false
      }
      return
    }
    const ranked = rooms
      .map((r) => {
        const isSel = currentSelection?.kind === 'department' && currentSelection.id === r.id
        const isHov = hoveredPick?.kind === 'department' && hoveredPick.id === r.id
        const dx = r.group.position.x - controls.target.x
        const dz = r.group.position.z - controls.target.z
        const score = (isSel ? -1e6 : 0) + (isHov ? -5e5 : 0) + (dx * dx + dz * dz)
        return { r, score }
      })
      .sort((a, b) => a.score - b.score)
    ranked.forEach(({ r }, idx) => {
      if (idx < MAX_ACTIVE_ROOM_LIGHTS) {
        r.roomLight.visible = true
        r.roomLight.intensity = currentRoomLampIntensity
      } else {
        r.roomLight.intensity = 0
        r.roomLight.visible = false
      }
    })
  }

  function createEmployeeActor(emp: SimEmployee, room: RoomActor | undefined): EmployeeActor {
    let isEmpDisposed = false
    const disposables: Array<{ dispose: () => void }> = [
      {
        dispose() {
          isEmpDisposed = true
        },
      },
    ]
    const track = <T extends { dispose: () => void }>(res: T): T => {
      disposables.push(res)
      return res
    }

    const h = hashString(emp.id)
    const slotIdx = resolveSlotIndexForEmp(emp, room)
    const sweaterHex = SWEATER_MACARONS[(h + slotIdx) % SWEATER_MACARONS.length]!
    const hairHex = HAIR_CLAY_TONES[h % HAIR_CLAY_TONES.length]!

    const group = new THREE.Group()
    const startCenter = room ? room.targetPos : new THREE.Vector3(0, 0, 0)
    const aisles = room?.layout.aisleSpots ?? ROOM_SAFE_AISLE_SPOTS
    const initPos =
      emp.isAI
        ? new THREE.Vector3(
            startCenter.x + aisles[slotIdx % aisles.length]![0],
            0.2,
            startCenter.z + aisles[slotIdx % aisles.length]![1],
          )
        : deskSeatPosInRoom(startCenter, slotIdx, room?.layout)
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

    const proceduralBodyGroup = new THREE.Group()
    const glbPetGroup = new THREE.Group()
    const glbHumanGroup = new THREE.Group()
    const glbAiGroup = new THREE.Group()
    bodyGroup.add(proceduralBodyGroup)
    bodyGroup.add(glbPetGroup)
    bodyGroup.add(glbHumanGroup)
    bodyGroup.add(glbAiGroup)

    const isAI = emp.isAI
    const isAutoBot = isAI && emp.seatKind === 'ai_automation'
    let aiHaloMesh: THREE.Mesh | null = null
    let aiOuterRingMesh: THREE.Mesh | null = null
    let selfHaloMesh: THREE.Mesh | null = null

    if (isAI) {
      // AI 数字员工专属双层全息星环（智能体冰川青蓝 / 流程自动化翡翠绿）
      const aiHaloMat = track(
        new THREE.MeshBasicMaterial({
          color: isAutoBot ? '#34d399' : '#38bdf8',
          transparent: true,
          opacity: 0.86,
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
          color: isAutoBot ? '#6ee7b7' : '#7dd3fc',
          transparent: true,
          opacity: 0.48,
          depthWrite: false,
        }),
      )
      aiOuterRingMesh = new THREE.Mesh(aiOuterHaloGeo, aiOuterMat)
      aiOuterRingMesh.rotation.x = Math.PI / 2
      aiOuterRingMesh.position.y = 0.035
      aiOuterRingMesh.layers.set(OVERLAY_NO_AO_LAYER)
      group.add(aiOuterRingMesh)
    } else {
      // 本人角色专属香槟暖金脚底定位光环（仅当 isSelfEmployee 为真时可见，一眼识别自己）
      const selfHaloMat = track(
        new THREE.MeshBasicMaterial({
          color: '#f59e0b',
          transparent: true,
          opacity: 0.78,
          side: THREE.DoubleSide,
          depthWrite: false,
        }),
      )
      selfHaloMesh = new THREE.Mesh(selfHaloRingGeo, selfHaloMat)
      selfHaloMesh.rotation.x = -Math.PI / 2
      selfHaloMesh.position.y = 0.034
      selfHaloMesh.layers.set(OVERLAY_NO_AO_LAYER)
      selfHaloMesh.visible = isSelfEmployee(emp)
      group.add(selfHaloMesh)
    }

    const sweaterMat = createClayMat(
      {
        // AI 数字员工改为温润素烧白瓷陶土机身（metalness=0，风格完全统一不跳戏）
        color: isAI ? '#ece6dc' : sweaterHex,
        bumpMap: isAI ? texPack.clayPinchBumpMap : texPack.clayFabricBump,
        bumpScale: isAI ? 0.012 : 0.016,
      },
      track,
    )
    sweaterMat.opacity = emp.status === 'offline' ? 0.58 : 1
    sweaterMat.transparent = emp.status === 'offline'
    const headMat = createClayMat(
      {
        color: isAI ? '#f4efe6' : '#f2d3bc',
        bumpScale: 0.01,
      },
      track,
    )
    const hairMat = createClayMat(
      {
        color: isAI ? '#56606b' : hairHex,
        bumpScale: 0.016,
      },
      track,
    )

    const torso = new THREE.Mesh(charTorsoGeo, sweaterMat)
    torso.position.y = 0.56
    torso.castShadow = true
    torso.receiveShadow = true
    proceduralBodyGroup.add(torso)

    // 精致衬衫白领圈 + 胸前工牌/AI 能量核
    const collar = new THREE.Mesh(charCollarGeo, charWhiteMat)
    collar.rotation.x = Math.PI / 2
    collar.position.y = 0.76
    proceduralBodyGroup.add(collar)

    if (isAI) {
      const core = new THREE.Mesh(
        aiCoreGeo,
        track(new THREE.MeshBasicMaterial({ color: '#38bdf8' })),
      )
      core.rotation.x = Math.PI / 2
      core.position.set(0, 0.58, 0.22)
      proceduralBodyGroup.add(core)
    } else {
      const badge = new THREE.Mesh(charBadgeGeo, charWhiteMat)
      badge.position.set(0.08, 0.58, 0.215)
      badge.rotation.z = -0.08
      proceduralBodyGroup.add(badge)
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
    proceduralBodyGroup.add(headGroup)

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
    proceduralBodyGroup.add(leftArmPivot)

    const rightArmPivot = new THREE.Group()
    rightArmPivot.position.set(0.29, 0.72, 0)
    const rightArm = new THREE.Mesh(charArmGeo, sweaterMat)
    rightArm.position.y = -0.13
    rightArm.castShadow = true
    rightArmPivot.add(rightArm)
    const rightHand = new THREE.Mesh(charHandGeo, headMat)
    rightHand.position.y = -0.27
    rightArmPivot.add(rightHand)
    proceduralBodyGroup.add(rightArmPivot)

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
    proceduralBodyGroup.add(leftLegPivot)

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
    proceduralBodyGroup.add(rightLegPivot)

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

    // CSS2DObject 头顶状态气泡：错层高度防遮挡 + pointerdown 瞬时点选 + 悬停防抖冻结！
    const bubbleEl = document.createElement('div')
    bubbleEl.style.pointerEvents = 'auto'
    bubbleEl.style.cursor = 'pointer'
    bubbleEl.addEventListener('pointerdown', (ev) => {
      ev.stopPropagation()
      if (ev.button === 0) {
        lastBubblePointerDownId = emp.id
        lastBubblePointerDownAt = typeof performance !== 'undefined' ? performance.now() : Date.now()
        const clickedEmp = employeeActors.get(emp.id)
        if (clickedEmp) clickedEmp.squishVel = 2.6
        options.onSelect?.({ kind: 'employee', id: emp.id })
      }
    })
    bubbleEl.addEventListener('click', (ev) => {
      ev.stopPropagation()
      const nowTs = typeof performance !== 'undefined' ? performance.now() : Date.now()
      if (lastBubblePointerDownId === emp.id && nowTs - lastBubblePointerDownAt < 450) {
        return
      }
      const clickedEmp = employeeActors.get(emp.id)
      if (clickedEmp) clickedEmp.squishVel = 2.6
      options.onSelect?.({ kind: 'employee', id: emp.id })
    })
    bubbleEl.addEventListener('dblclick', (ev) => {
      ev.stopPropagation()
      options.onDoubleSelect?.({ kind: 'employee', id: emp.id })
    })
    bubbleEl.addEventListener('pointerenter', () => {
      hoveredBubbleId = emp.id
      hoveredPick = { kind: 'employee', id: emp.id }
      refreshHighlights()
      options.onHoverChange?.(hoveredPick)
    })
    bubbleEl.addEventListener('pointerleave', () => {
      if (hoveredBubbleId === emp.id) {
        hoveredBubbleId = null
      }
      if (hoveredPick?.kind === 'employee' && hoveredPick.id === emp.id) {
        hoveredPick = null
        refreshHighlights()
        options.onHoverChange?.(null)
      }
    })
    updateEmployeeBubbleDOM(
      bubbleEl,
      emp,
      false,
      camera.zoom < 1.18,
      isSelfEmployee(emp),
      false,
    )
    const bubbleObj = new CSS2DObject(bubbleEl)
    bubbleObj.position.set(0, isAI ? 1.62 : 1.48, 0)
    group.add(bubbleObj)

    scene.add(group)

    const shouldWalkInitially = emp.status === 'break' || emp.status === 'meeting' || isAI
    const nextTarget = safeSpotInRoom(startCenter, emp.status, slotIdx, h + 5, room?.layout)
    const actor: EmployeeActor = {
      id: emp.id,
      data: emp,
      isAI,
      slotIdx,
      currentDeptId: emp.deptId,
      group,
      bodyGroup,
      proceduralBodyGroup,
      glbPetGroup,
      glbHumanGroup,
      glbAiGroup,
      petLoaded: false,
      humanLoaded: false,
      aiLoaded: false,
      hashSeed: h,
      activeAvatarSignature: '',
      glbMat: null,
      glbHumanMat: null,
      glbWalkUniforms: null,
      glbHumanWalkUniforms: null,
      sweaterMat,
      headMat,
      leftArmPivot,
      rightArmPivot,
      leftLegPivot,
      rightLegPivot,
      aiHaloMesh,
      aiOuterRingMesh,
      selfHaloMesh,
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
      squishVal: 0,
      squishVel: 0,
    }
    syncActorSkinVisibility(actor)

    if (isAI) {
      const aiModelFile = isAutoBot ? 'ai-automation-bot.glb' : 'ai-digital-employee.glb'
      void loadClayModelClone(aiModelFile, {
        targetHeight: 1.08,
        ownMaterial: true,
      }).then((clone) => {
        if (!clone) return
        if (disposed || isEmpDisposed) {
          clone.material.dispose()
          return
        }
        track(clone.material)
        clone.material.roughness = 0.62
        clone.material.metalness = 0.06
        clone.material.emissive.set(isAutoBot ? '#063b2d' : '#0a2e4a')
        clone.material.emissiveIntensity = 0.15
        const isOffline = actor.data.status === 'offline'
        clone.material.opacity = isOffline ? 0.58 : 1
        clone.material.transparent = isOffline
        actor.glbWalkUniforms = attachClayWalkRig(clone.material, 'ai')
        glbAiGroup.add(clone.mesh)
        actor.glbMat = clone.material
        actor.aiLoaded = true
        syncActorSkinVisibility(actor)
      })
    } else {
      refreshActorHumanAndPetModels(actor, () => isEmpDisposed)
    }

    return actor
  }

  function refreshActorHumanAndPetModels(
    actor: EmployeeActor,
    checkDisposed?: () => boolean,
  ): void {
    const selfFlag = isSelfEmployee(actor.data)
    const customOpt = selfFlag ? resolveOfficeAvatarOption(actor.data.avatarVariant) : null
    const humanFile = selfFlag
      ? customOpt?.kind === 'human'
        ? customOpt.modelFile
        : 'avatar-01-hoodie.glb'
      : 'avatar-colleague-uniform.glb'
    const petFile = selfFlag
      ? customOpt?.kind === 'pet'
        ? customOpt.modelFile
        : 'shiba-inu.glb'
      : ''
    const nextSig = `${selfFlag ? 'self' : 'peer'}:${humanFile}|${petFile}`
    if (actor.activeAvatarSignature === nextSig) {
      syncActorSkinVisibility(actor)
      return
    }
    const releaseTrackedMat = (mat: THREE.MeshStandardMaterial | null) => {
      if (!mat) return
      mat.dispose()
      const idx = actor.disposables.indexOf(mat)
      if (idx >= 0) actor.disposables.splice(idx, 1)
    }
    releaseTrackedMat(actor.glbMat)
    releaseTrackedMat(actor.glbHumanMat)
    actor.glbMat = null
    actor.glbHumanMat = null
    actor.glbWalkUniforms = null
    actor.glbHumanWalkUniforms = null
    actor.activeAvatarSignature = nextSig
    actor.petLoaded = false
    actor.humanLoaded = false
    actor.glbPetGroup.clear()
    actor.glbHumanGroup.clear()
    syncActorSkinVisibility(actor)

    if (petFile) {
      void loadClayModelClone(petFile, {
        targetHeight: 0.98,
        ownMaterial: true,
      }).then((clone) => {
        if (!clone) return
        if (disposed || checkDisposed?.() || actor.activeAvatarSignature !== nextSig) {
          clone.material.dispose()
          return
        }
        actor.disposables.push(clone.material)
        const isOffline = actor.data.status === 'offline'
        clone.material.opacity = isOffline ? 0.58 : 1
        clone.material.transparent = isOffline
        actor.glbWalkUniforms = attachClayWalkRig(clone.material, 'pet')
        actor.glbPetGroup.clear()
        actor.glbPetGroup.add(clone.mesh)
        actor.glbMat = clone.material
        actor.petLoaded = true
        syncActorSkinVisibility(actor)
        lightingPipeline.render()
      })
    }

    void loadClayModelClone(humanFile, {
      targetHeight: selfFlag ? 1.1 : 1.04,
      ownMaterial: true,
    }).then((clone) => {
      if (!clone) return
      if (disposed || checkDisposed?.() || actor.activeAvatarSignature !== nextSig) {
        clone.material.dispose()
        return
      }
      actor.disposables.push(clone.material)
      const isOffline = actor.data.status === 'offline'
      clone.material.opacity = isOffline ? 0.58 : 1
      clone.material.transparent = isOffline
      actor.glbHumanWalkUniforms = attachClayWalkRig(clone.material, 'human')
      actor.glbHumanGroup.clear()
      actor.glbHumanGroup.add(clone.mesh)
      actor.glbHumanMat = clone.material
      actor.humanLoaded = true
      syncActorSkinVisibility(actor)
      lightingPipeline.render()
    })
  }

  function disposeEmployeeActor(actor: EmployeeActor): void {
    if (hoveredBubbleId === actor.id) {
      hoveredBubbleId = null
    }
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
      const isSelf = isSelfEmployee(emp.data)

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
        emp.bubbleEl.style.zIndex = isSelf ? '22' : '10'
      }
      updateEmployeeBubbleDOM(
        emp.bubbleEl,
        emp.data,
        isSelected || isMatched || isHovered,
        camera.zoom < 1.18,
        isSelf,
        isSelected || isMatched,
      )
    }
  }

  /**
   * 按当前活跃房间+底座+顶部浮动门牌的真实等距相机平面投影包围盒，精确反算正交相机中心与缩放比（水平/垂直均严格 0px 偏移居中）。
   */
  function updatePlinthTargetFromRooms(
    depts: SimDepartmentView[],
    applyCameraTarget = true,
  ): void {
    if (depts.length === 0) {
      targetPlinthSize.set(18, 15)
      targetPlinthCenter.set(0, 0)
      if (applyCameraTarget) {
        desiredTarget.copy(homeTarget)
        desiredZoom = 1.05
      }
      return
    }
    let minX = Infinity
    let maxX = -Infinity
    let minZ = Infinity
    let maxZ = -Infinity
    for (const d of depts) {
      const spec = resolveRoomLayoutSpec(d.capacity, d.memberCount)
      minX = Math.min(minX, d.x - spec.width / 2)
      maxX = Math.max(maxX, d.x + spec.width / 2)
      minZ = Math.min(minZ, d.z - spec.depth / 2)
      maxZ = Math.max(maxZ, d.z + spec.depth / 2)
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

    // 动态紧包主光源正交阴影相机范围，并尊重当前时段太阳方位角（晨曦东斜 / 暖阳高悬 / 黄昏西斜）
    const shadowHalf = Math.max(18, Math.hypot(spanX, spanZ) * 0.58)
    mainDirLight.target.position.set(cx, 0, cz)
    mainDirLight.target.updateMatrixWorld()
    mainDirLight.position.set(cx + currentSunOffset[0], currentSunOffset[1], cz + currentSunOffset[2])
    mainDirLight.shadow.camera.left = -shadowHalf
    mainDirLight.shadow.camera.right = shadowHalf
    mainDirLight.shadow.camera.top = shadowHalf
    mainDirLight.shadow.camera.bottom = -shadowHalf
    mainDirLight.shadow.camera.far = Math.max(130, shadowHalf * 3.4)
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

    // 纳入全部活跃房间本体与上方浮动信息卡高度区间（使用各房间动态容量尺寸）
    for (const d of depts) {
      const spec = resolveRoomLayoutSpec(d.capacity, d.memberCount)
      for (const sx of [-1, 1]) {
        for (const sz of [-1, 1]) {
          pushPoint(d.x + (sx * spec.width) / 2, -0.3, d.z + (sz * spec.depth) / 2)
          pushPoint(d.x + (sx * spec.width) / 2, 3.85, d.z + (sz * spec.depth) / 2)
        }
      }
    }
    // 纳入精雕胡桃木沙盘外框四角、四角松柏树顶与前庭八字迎宾石阶，确保底座上下左右完全对称不裁切
    const meadowHalfX = (spanX + DIORAMA_OUTER_PAD) / 2
    const meadowHalfZ = (spanZ + DIORAMA_OUTER_PAD) / 2
    for (const sx of [-1, 1]) {
      for (const sz of [-1, 1]) {
        pushPoint(cx + sx * meadowHalfX, -DIORAMA_PEDESTAL_HEIGHT, cz + sz * meadowHalfZ)
        pushPoint(cx + sx * (meadowHalfX - 1.2), 2.85, cz + sz * (meadowHalfZ - 1.2))
      }
    }
    pushPoint(cx, -DIORAMA_PEDESTAL_HEIGHT, cz + meadowHalfZ + 1.55)

    const uMid = (uMin + uMax) / 2
    const vMid = (vMin + vMax) / 2

    const w = Math.max(320, container.clientWidth || 960)
    const h = Math.max(240, container.clientHeight || 640)
    const asp = w / h
    // 为 CSS2D 房间卡片留出适度余量，同时让 4A 园区饱满铺展在主画布中央
    const projHalfW = Math.max(1, (uMax - uMin) / 2 + 1.05)
    const projHalfH = Math.max(1, (vMax - vMin) / 2 + 0.72)

    const zoomX = (BASE_FRUSTUM_HALF_H * asp * 0.94) / projHalfW
    const zoomY = (BASE_FRUSTUM_HALF_H * 0.94) / projHalfH
    // 恰好装下全部部门的缩放值——这就是全景。
    const fitZoom = Math.min(zoomX, zoomY)
    const overviewZoom = Math.min(1.52, Math.max(0.35, fitZoom))
    // 最小缩放 = 全景缩放，用户缩到最小就是当前全貌，不能再远。
    // 稍微留 5% 余量让全景时边缘不紧贴视口。
    controls.minZoom = Math.max(0.35, overviewZoom * 0.95)
    if (applyCameraTarget) {
      desiredTarget
        .copy(origin)
        .addScaledVector(camRight, uMid)
        .addScaledVector(camUp, vMid)
      desiredZoom = overviewZoom
    }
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

    // 新增或实时更新房间（当容量档位变化时，即时重建 3D 房间物理尺寸与工位阵列，带柔和软泥回弹动画）
    const rebuiltRoomIds = new Set<string>()
    for (const dept of snapshot.departments) {
      const existing = roomActors.get(dept.id)
      const nextLayout = resolveRoomLayoutSpec(dept.capacity, dept.memberCount)
      if (!existing || existing.removing) {
        if (existing) {
          disposeRoomActor(existing)
          roomActors.delete(dept.id)
        }
        const created = createRoomActor(dept)
        if (!hasInitialFramed) {
          created.spawnProgress = 1
          created.group.scale.setScalar(1)
          created.group.position.copy(created.targetPos)
        }
        roomActors.set(dept.id, created)
      } else if (
        existing.layout.layoutKey !== nextLayout.layoutKey ||
        (existing.data.zoneStyle || '') !== (dept.zoneStyle || '')
      ) {
        const prevPos = existing.group.position.clone()
        disposeRoomActor(existing)
        const rebuilt = createRoomActor(dept)
        rebuilt.group.position.copy(prevPos)
        rebuilt.targetPos.set(dept.x, 0, dept.z)
        rebuilt.spawnProgress = 0.65
        rebuilt.squishVel = 1.5
        roomActors.set(dept.id, rebuilt)
        rebuiltRoomIds.add(dept.id)
      } else {
        existing.data = dept
        existing.targetPos.set(dept.x, 0, dept.z)
        const nextStyle = resolveCampusZoneStyle({
          zone_style: dept.zoneStyle,
          is_hq: dept.isHq,
          name: dept.name,
        })
        const nextRugMap: Record<CampusZoneStyle, string> = {
          executive_oak: '#a54b3c',
          tech_lab: '#2f4358',
          creative_terrazzo: '#df8368',
          media_studio: '#f6f3ec',
          finance_vault: '#275743',
          ops_command: '#1d334a',
          product_atelier: '#e0ae52',
          hr_bookcafe: '#dcc5a4',
          ops_carpet: '#e3d3be',
        }
        const nextTrimMap: Record<CampusZoneStyle, string> = {
          executive_oak: '#6e4328',
          tech_lab: '#2d6a8e',
          creative_terrazzo: '#c96b4f',
          media_studio: '#d94848',
          finance_vault: '#c59b45',
          ops_command: '#22b8cf',
          product_atelier: '#c9883a',
          hr_bookcafe: '#5e8a66',
          ops_carpet: '#bfa88e',
        }
        const nextChairMap: Record<CampusZoneStyle, string> = {
          executive_oak: '#d8bf9f',
          tech_lab: '#94acc2',
          creative_terrazzo: '#f2b8a0',
          media_studio: '#9e95a8',
          finance_vault: '#4c7a64',
          ops_command: '#849eb8',
          product_atelier: '#ebd09e',
          hr_bookcafe: '#b4cfb0',
          ops_carpet: '#e8dccb',
        }
        const nextEarth = toEarthClayColor(dept.color, 0.16)
        existing.carpetMat.color.copy(
          new THREE.Color(nextRugMap[nextStyle] || '#e0ae52').lerp(nextEarth, 0.18),
        )
        existing.trimMat.color.copy(
          new THREE.Color(nextTrimMap[nextStyle] || '#c9883a').lerp(nextEarth, 0.16),
        )
        existing.chairMat.color.copy(
          new THREE.Color(nextChairMap[nextStyle] || '#ebd09e').lerp(nextEarth, 0.16),
        )
      }
    }
    syncRoomLightBudget()

    updatePlinthTargetFromRooms(
      snapshot.departments,
      !hasInitialFramed || autoFrameMode === 'overview',
    )
    if (!hasInitialFramed && snapshot.departments.length > 0) {
      hasInitialFramed = true
      currentPlinthSize.copy(targetPlinthSize)
      currentPlinthCenter.copy(targetPlinthCenter)
      baseGroup.position.set(currentPlinthCenter.x, 0, currentPlinthCenter.y)
      syncDioramaPedestalLayout(currentPlinthSize.x, currentPlinthSize.y)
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
        if (created.spawnProgress === 0 && roomActors.get(emp.deptId)?.spawnProgress === 1) {
          created.spawnProgress = 1
          created.group.scale.setScalar(1)
        }
        employeeActors.set(emp.id, created)
      } else {
        const prevStatus = existing.data.status
        const prevVariant = existing.data.avatarVariant || ''
        existing.data = emp
        const isOffline = emp.status === 'offline'
        existing.sweaterMat.opacity = isOffline ? 0.58 : 1
        existing.sweaterMat.transparent = isOffline
        if (existing.glbMat) {
          existing.glbMat.opacity = isOffline ? 0.58 : 1
          existing.glbMat.transparent = isOffline
        }
        if (existing.glbHumanMat) {
          existing.glbHumanMat.opacity = isOffline ? 0.58 : 1
          existing.glbHumanMat.transparent = isOffline
        }
        if (!existing.isAI && (emp.avatarVariant || '') !== prevVariant) {
          existing.squishVel = 2.4
          refreshActorHumanAndPetModels(existing, () => existing.removing)
        }

        if (emp.deptId !== existing.currentDeptId && targetRoom) {
          // 换部门：规划从旧房间门口 -> 走廊 -> 新房间门口 -> 新房间内部的真实行走路径
          const oldRoom = roomActors.get(existing.currentDeptId)
          const path: THREE.Vector3[] = []
          if (oldRoom) {
            path.push(
              new THREE.Vector3(
                oldRoom.targetPos.x,
                0.2,
                oldRoom.targetPos.z + oldRoom.layout.depth / 2 + 1.15,
              ),
            )
          }
          path.push(
            new THREE.Vector3(
              targetRoom.targetPos.x,
              0.2,
              targetRoom.targetPos.z + targetRoom.layout.depth / 2 + 1.15,
            ),
          )
          existing.slotIdx = resolveSlotIndexForEmp(emp, targetRoom)
          path.push(
            safeSpotInRoom(
              targetRoom.targetPos,
              emp.status,
              existing.slotIdx,
              hashString(emp.id) + (Date.now() % 97),
              targetRoom.layout,
            ),
          )
          existing.waypoints = path
          existing.atDesk = false
          existing.pauseTimer = 0
          existing.currentDeptId = emp.deptId
        } else if (rebuiltRoomIds.has(emp.deptId) && targetRoom) {
          existing.slotIdx = resolveSlotIndexForEmp(emp, targetRoom)
          existing.waypoints = [
            safeSpotInRoom(
              targetRoom.targetPos,
              emp.status,
              existing.slotIdx,
              hashString(emp.id) + 11,
              targetRoom.layout,
            ),
          ]
          existing.pauseTimer = 0
        } else if (prevStatus !== emp.status && targetRoom) {
          if (emp.status === 'offline' && !existing.isAI) {
            existing.waypoints = [
              deskSeatPosInRoom(targetRoom.targetPos, existing.slotIdx, targetRoom.layout),
            ]
          } else {
            existing.waypoints = [
              safeSpotInRoom(
                targetRoom.targetPos,
                emp.status,
                existing.slotIdx,
                hashString(emp.id) + 19,
                targetRoom.layout,
              ),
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
    autoFrameMode = 'manual'
  }

  let plazaCheerTimer = 0

  function onPointerUp(ev: PointerEvent): void {
    const down = pointerDownPos
    pointerDownPos = null
    if (!down) return
    const dragDist = Math.hypot(ev.clientX - down.x, ev.clientY - down.y)
    if (dragDist > 14) {
      // 交互拖拽松手后给微缩泥塑房间施加极轻柔的软泥惯性回弹手感
      const settleImpulse = Math.min(0.62, dragDist * 0.0022)
      for (const r of roomActors.values()) {
        if (!r.removing) r.squishVel += settleImpulse
      }
      return
    }
    if (performance.now() - down.time > 1200) return
    const hit = pickAtClient(ev.clientX, ev.clientY)
    if (hit?.kind === 'employee') {
      const empActor = employeeActors.get(hit.id)
      if (empActor) empActor.squishVel = 2.65
    } else if (hit?.kind === 'department') {
      const roomActor = roomActors.get(hit.id)
      if (roomActor) roomActor.squishVel = 1.4
    } else {
      // 任务209/A115：点击前庭钟塔或喷泉触发轻巧 Q 弹报时涟漪微交互
      const rect = renderer.domElement.getBoundingClientRect()
      if (rect.width > 0 && rect.height > 0) {
        pointerNdc.x = ((ev.clientX - rect.left) / rect.width) * 2 - 1
        pointerNdc.y = -((ev.clientY - rect.top) / rect.height) * 2 + 1
        raycaster.setFromCamera(pointerNdc, camera)
        const plazaHits = raycaster.intersectObjects([clockTower, fountainGroup], true)
        if (plazaHits.length > 0) {
          plazaCheerTimer = 1.4
          return
        }
      }
    }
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

  // 键盘方向键（↑↓←→）平滑镜头平移：沿当前相机朝向的水平投影轴移动，旋转视角后仍与屏幕上下左右严格一致
  const pressedArrowKeys = new Set<string>()
  let shiftHeld = false
  const panVelScreen = new THREE.Vector2(0, 0)
  const panForwardScratch = new THREE.Vector3()
  const panRightScratch = new THREE.Vector3()
  const panDeltaScratch = new THREE.Vector3()
  const worldUpAxis = new THREE.Vector3(0, 1, 0)

  function isEditableEventTarget(target: EventTarget | null): boolean {
    const el = target as HTMLElement | null
    if (!el) return false
    const tag = el.tagName
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true
    if (el.isContentEditable) return true
    return Boolean(el.closest?.('[contenteditable="true"], .t-dialog, .t-drawer, .assistant-panel'))
  }

  function applyScreenPlanePan(screenRightUnits: number, screenUpUnits: number): void {
    if (Math.abs(screenRightUnits) < 1e-6 && Math.abs(screenUpUnits) < 1e-6) return
    cameraAutoFraming = false
    autoFrameMode = 'manual'
    camera.getWorldDirection(panForwardScratch)
    panForwardScratch.y = 0
    if (panForwardScratch.lengthSq() < 1e-6) {
      panForwardScratch.set(-1, 0, -1).normalize()
    } else {
      panForwardScratch.normalize()
    }
    panRightScratch.crossVectors(panForwardScratch, worldUpAxis).normalize()

    panDeltaScratch
      .set(0, 0, 0)
      .addScaledVector(panRightScratch, screenRightUnits)
      .addScaledVector(panForwardScratch, screenUpUnits)

    const maxPanX = Math.max(18, currentPlinthSize.x * 0.78 + 8)
    const maxPanZ = Math.max(16, currentPlinthSize.y * 0.78 + 8)
    const nextX = THREE.MathUtils.clamp(
      controls.target.x + panDeltaScratch.x,
      currentPlinthCenter.x - maxPanX,
      currentPlinthCenter.x + maxPanX,
    )
    const nextZ = THREE.MathUtils.clamp(
      controls.target.z + panDeltaScratch.z,
      currentPlinthCenter.y - maxPanZ,
      currentPlinthCenter.y + maxPanZ,
    )
    const appliedDx = nextX - controls.target.x
    const appliedDz = nextZ - controls.target.z
    if (Math.abs(appliedDx) < 1e-6 && Math.abs(appliedDz) < 1e-6) return

    controls.target.x += appliedDx
    controls.target.z += appliedDz
    camera.position.x += appliedDx
    camera.position.z += appliedDz
  }

  function onStageKeyDown(ev: KeyboardEvent): void {
    if (paused || ev.metaKey || ev.ctrlKey || ev.altKey) return
    if (ev.key === 'Shift') {
      shiftHeld = true
      return
    }
    if (
      ev.key !== 'ArrowUp' &&
      ev.key !== 'ArrowDown' &&
      ev.key !== 'ArrowLeft' &&
      ev.key !== 'ArrowRight'
    ) {
      return
    }
    if (isEditableEventTarget(ev.target)) return
    ev.preventDefault()
    pressedArrowKeys.add(ev.key)
    shiftHeld = ev.shiftKey
    cameraAutoFraming = false
  }

  function onStageKeyUp(ev: KeyboardEvent): void {
    if (ev.key === 'Shift') {
      shiftHeld = false
      return
    }
    pressedArrowKeys.delete(ev.key)
  }

  function clearPressedArrowKeys(): void {
    pressedArrowKeys.clear()
    shiftHeld = false
    panVelScreen.set(0, 0)
  }

  window.addEventListener('keydown', onStageKeyDown)
  window.addEventListener('keyup', onStageKeyUp)
  window.addEventListener('blur', clearPressedArrowKeys)

  let lastResizeW = 0
  let lastResizeH = 0
  let resizeRenderRaf = 0

  function resize(): void {
    if (disposed) return
    const w = Math.max(320, container.clientWidth || 960)
    const h = Math.max(240, container.clientHeight || 640)
    if (w === lastResizeW && h === lastResizeH) return
    lastResizeW = w
    lastResizeH = h
    const asp = w / h
    const pr = Math.min(window.devicePixelRatio || 1, w < 820 ? 1.35 : 1.75)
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
      updatePlinthTargetFromRooms(activeRooms, autoFrameMode === 'overview')
    }
    // 合并至单帧 rAF 异步重绘（不在 ResizeObserver 回调内同步触碰 DOM，防递归死循环并消除停靠缩放闪白）
    if (!resizeRenderRaf) {
      resizeRenderRaf = requestAnimationFrame(() => {
        resizeRenderRaf = 0
        if (disposed) return
        controls.update()
        lightingPipeline.render()
        labelRenderer.render(scene, camera)
        deoverlapLabels(0.28)
      })
    }
  }

  const resizeObserver = new ResizeObserver(() => resize())
  resizeObserver.observe(container)

  // 主动画帧循环（缓动缩放、房间平滑聚拢、小人走路摆臂踢腿动画；附低功耗 rAF 挂起兜底确保滚轮与天气切换 0ms 响应）
  const clock = new THREE.Clock()
  let rafId = 0
  let lastStepWallMs = typeof performance !== 'undefined' ? performance.now() : Date.now()

  function stepStage(dtInput: number): void {
    if (disposed || paused) return
    lastStepWallMs = typeof performance !== 'undefined' ? performance.now() : Date.now()
    const dt = Math.min(0.05, Math.max(0.001, dtInput))
    const elapsed = clock.elapsedTime
    const smoothLerp = 1 - Math.pow(0.0012, dt)

    // 1. 沙盘底座平滑伸缩与四角陶土树跟随摆动（始终与房间包围盒几何中心严格对齐）
    currentPlinthSize.lerp(targetPlinthSize, smoothLerp)
    currentPlinthCenter.lerp(targetPlinthCenter, smoothLerp)
    baseGroup.position.set(currentPlinthCenter.x, 0, currentPlinthCenter.y)
    syncDioramaPedestalLayout(currentPlinthSize.x, currentPlinthSize.y)

    // 1b. 复古陶土钟楼实时走针（读取系统真实时/分/秒）与庭院陶环雕塑缓慢呼吸浮动
    const now = new Date()
    const secFrac = now.getSeconds() + now.getMilliseconds() / 1000
    const minFrac = now.getMinutes() + secFrac / 60
    const hourFrac = (now.getHours() % 12) + minFrac / 60
    const minAngle = -(minFrac / 60) * Math.PI * 2
    const hourAngle = -(hourFrac / 12) * Math.PI * 2
    for (const hp of hourHandPivots) hp.rotation.z = hourAngle
    for (const mp of minuteHandPivots) mp.rotation.z = minAngle
    if (plazaCheerTimer > 0) {
      plazaCheerTimer = Math.max(0, plazaCheerTimer - dt)
      const wave = Math.sin(plazaCheerTimer * 14) * (plazaCheerTimer / 1.4)
      clockTower.scale.set(1 - wave * 0.055, 1 + wave * 0.085, 1 - wave * 0.055)
      fountainGroup.scale.set(1 + wave * 0.075, 1 - wave * 0.06, 1 + wave * 0.075)
    } else {
      clockTower.scale.setScalar(1)
      fountainGroup.scale.setScalar(1)
    }
    fountainCrest.rotation.y = Math.PI * 0.25 + elapsed * (plazaCheerTimer > 0 ? 3.2 : 0.28)
    const crestBreath = Math.sin(elapsed * 1.75)
    fountainCrest.position.y = 1.06 + crestBreath * 0.032
    fountainCrest.scale.set(1 + crestBreath * 0.018, 1 - crestBreath * 0.018, 1 + crestBreath * 0.018)

    // 1c. 全视口实时 3D 天气粒子动画（面向正交相机软贴图，随镜头缩放自动补偿）
    const curW = Math.max(320, container.clientWidth || 960)
    const curH = Math.max(240, container.clientHeight || 640)
    const curAsp = curW / curH
    const viewSpan = (BASE_FRUSTUM_HALF_H * 3.1) / Math.max(0.22, camera.zoom)
    const weatherSpanX = Math.max(82, currentPlinthSize.x * 1.5, viewSpan * curAsp)
    const weatherSpanZ = Math.max(76, currentPlinthSize.y * 1.5, viewSpan)
    const anchorX = controls.target.x
    const anchorZ = controls.target.z
    const zoomComp =
      camera.zoom > 2.0
        ? Math.max(0.28, 0.88 / Math.pow(camera.zoom / 2.0, 0.88))
        : THREE.MathUtils.clamp(1 / Math.pow(Math.max(0.24, camera.zoom), 0.76), 0.85, 2.75)
    weatherElapsed += dt * currentWeatherModifiers.particleSpeedMultiplier
    const densityMul = currentWeatherModifiers.particleDensityMultiplier
    const activePrecip = Math.min(WEATHER_COUNT, Math.max(260, Math.round(580 * densityMul)))
    const activePetals = Math.min(WEATHER_COUNT, Math.max(200, Math.round(460 * densityMul)))
    const activeClearCount =
      currentColdFactor > 0.22
        ? Math.min(180, Math.round(140 * densityMul))
        : currentIsCloudyWmo
          ? Math.min(64, Math.round(48 * densityMul))
          : Math.min(260, Math.round((currentPhase === 'night' ? 240 : 200) * densityMul))
    const rainTilt = -0.21 - THREE.MathUtils.clamp((currentWeatherModifiers.particleSpeedMultiplier - 1) * 0.08, -0.04, 0.16)

    for (let i = 0; i < WEATHER_COUNT; i += 1) {
      const s = weatherSeeds[i]!
      const baseX = s.ux * weatherSpanX
      const baseZ = s.uz * weatherSpanZ
      if (currentWeather === 'rain') {
        if (i >= activePrecip) {
          weatherDummy.scale.setScalar(0.0001)
          weatherDummy.position.set(0, -30, 0)
        } else {
          const y = 22.0 - (((weatherElapsed * 17.5 * s.speed + s.uy * 22.5) % 22.8 + 22.8) % 22.8)
          const driftX = (22.0 - y) * 0.28
          const x =
            anchorX +
            ((((baseX - driftX + weatherSpanX * 0.5) % weatherSpanX) + weatherSpanX) % weatherSpanX) -
            weatherSpanX * 0.5
          const z = anchorZ + baseZ
          weatherDummy.position.set(x, y, z)
          weatherDummy.quaternion
            .copy(camera.quaternion)
            .multiply(weatherRollQuat.setFromAxisAngle(weatherZAxis, rainTilt))
          weatherDummy.scale.set(
            0.34 * zoomComp * s.jitter,
            3.15 * zoomComp * s.jitter,
            1,
          )
        }
      } else if (currentWeather === 'snow') {
        if (i >= activePrecip) {
          weatherDummy.scale.setScalar(0.0001)
          weatherDummy.position.set(0, -30, 0)
        } else {
          const y = 21.0 - (((weatherElapsed * 2.55 * s.speed + s.uy * 21.5) % 21.8 + 21.8) % 21.8)
          const x = anchorX + baseX + Math.sin(weatherElapsed * 1.25 + s.phase) * 1.55
          const z = anchorZ + baseZ + Math.cos(weatherElapsed * 0.98 + s.phase) * 1.15
          weatherDummy.position.set(x, y, z)
          weatherDummy.quaternion
            .copy(camera.quaternion)
            .multiply(weatherRollQuat.setFromAxisAngle(weatherZAxis, weatherElapsed * 0.65 * s.speed + s.phase))
          const depthScale = i % 5 === 0 ? 1.52 : i % 3 === 0 ? 1.12 : 0.78
          const flakeSize = 0.44 * depthScale * zoomComp * s.jitter
          weatherDummy.scale.set(flakeSize, flakeSize, 1)
        }
      } else if (currentWeather === 'breeze') {
        if (i >= activePetals) {
          weatherDummy.scale.setScalar(0.0001)
          weatherDummy.position.set(0, -30, 0)
        } else {
          const x =
            anchorX -
            weatherSpanX * 0.5 +
            ((((weatherElapsed * 5.2 * s.speed + (s.ux + 0.5) * weatherSpanX) % weatherSpanX) + weatherSpanX) %
              weatherSpanX)
          const y = 0.9 + ((s.uy * 13.5 + Math.sin(weatherElapsed * 1.7 + s.phase) * 1.35) % 13.5)
          const z = anchorZ + baseZ + Math.cos(weatherElapsed * 1.4 + s.phase) * 1.25
          weatherDummy.position.set(x, y, z)
          weatherEuler.set(
            weatherElapsed * 1.9 + s.phase,
            weatherElapsed * 1.35 + s.phase * 0.6,
            0.42 + Math.sin(weatherElapsed * 2.0 + s.phase) * 0.36,
          )
          weatherDummy.quaternion.setFromEuler(weatherEuler)
          weatherDummy.scale.set(
            0.54 * zoomComp * s.jitter,
            0.42 * zoomComp * s.jitter,
            1,
          )
        }
      } else {
        // 低温清冷霜晶 / 多云极淡轻芒 / 晴空暖金散景光斑（彻底杜绝灰暗杂点）
        if (i >= activeClearCount) {
          weatherDummy.scale.setScalar(0.0001)
          weatherDummy.position.set(0, -30, 0)
        } else {
          const isFrostAir = currentColdFactor > 0.22
          const y = isFrostAir
            ? 17.5 - (((weatherElapsed * 0.75 * s.speed + s.uy * 17.0) % 17.2 + 17.2) % 17.2)
            : 0.7 + ((s.uy * 11.8 + weatherElapsed * 0.42 * s.speed) % 11.8)
          const x = anchorX + baseX + Math.sin(weatherElapsed * 0.65 + s.phase) * 0.95
          const z = anchorZ + baseZ + Math.cos(weatherElapsed * 0.58 + s.phase) * 0.95
          weatherDummy.position.set(x, y, z)
          weatherDummy.quaternion
            .copy(camera.quaternion)
            .multiply(
              weatherRollQuat.setFromAxisAngle(
                weatherZAxis,
                isFrostAir ? weatherElapsed * 0.4 + s.phase : 0,
              ),
            )
          const pulse = Math.abs(Math.sin(elapsed * 1.85 + s.phase))
          const moteSize = (isFrostAir ? 0.24 + pulse * 0.14 : 0.26 + pulse * 0.18) * zoomComp * s.jitter
          weatherDummy.scale.set(moteSize, moteSize, 1)
        }
      }
      weatherDummy.updateMatrix()
      weatherInst.setMatrixAt(i, weatherDummy.matrix)
    }
    weatherInst.instanceMatrix.needsUpdate = true

    // 1d. 雨天庭院地面柔羽双环水波涟漪
    if (currentWeather === 'rain') {
      rainRippleInst.visible = true
      const rippleSpanX = Math.max(currentPlinthSize.x * 0.94, 24)
      const rippleSpanZ = Math.max(currentPlinthSize.y * 0.94, 20)
      for (let r = 0; r < RAIN_RIPPLE_COUNT; r += 1) {
        const rs = rainRippleSeeds[r]!
        const cycle = ((weatherElapsed * 0.92 * rs.rate + rs.offset) % 1 + 1) % 1
        const envelope = Math.sin(cycle * Math.PI)
        const ringScale = (0.28 + cycle * 1.15) * (0.72 + zoomComp * 0.28) * Math.min(1, envelope * 2.4)
        rainRippleDummy.position.set(
          currentPlinthCenter.x + rs.ux * rippleSpanX,
          0.048,
          currentPlinthCenter.y + rs.uz * rippleSpanZ,
        )
        rainRippleDummy.rotation.set(-Math.PI / 2, 0, 0)
        rainRippleDummy.scale.setScalar(ringScale < 0.03 ? 0.0001 : ringScale)
        rainRippleDummy.updateMatrix()
        rainRippleInst.setMatrixAt(r, rainRippleDummy.matrix)
      }
      rainRippleInst.instanceMatrix.needsUpdate = true
    } else if (rainRippleInst.visible) {
      rainRippleInst.visible = false
    }

    // 1e. 湿度流动丝雾纱（高湿 / 阴云 / 雨雪下沿风向缓缓流淌过庭院与墙顶）
    if (mistVeilGroup.visible && currentMistStrength > 0.02) {
      const mistSpanX = Math.max(currentPlinthSize.x * 1.65, 42)
      const mistSpanZ = Math.max(currentPlinthSize.y * 1.55, 34)
      const windPush = 0.55 + currentWeatherModifiers.particleSpeedMultiplier * 0.55
      for (const mv of mistVeils) {
        const rawX = (mv.ux + 0.5) * mistSpanX + elapsed * mv.speed * windPush
        const wx = currentPlinthCenter.x + (((rawX % mistSpanX) + mistSpanX) % mistSpanX) - mistSpanX * 0.5
        const wz = currentPlinthCenter.y + mv.uz * mistSpanZ + Math.sin(elapsed * 0.35 + mv.phase) * 1.4
        const breath = 1 + Math.sin(elapsed * 0.52 + mv.phase) * 0.08
        const spanBoost = THREE.MathUtils.clamp(currentPlinthSize.x / 28, 0.9, 1.8)
        mv.mesh.position.set(wx, mv.yBase + Math.sin(elapsed * 0.4 + mv.phase) * 0.14, wz)
        mv.mesh.scale.set(mv.scaleX * spanBoost * breath, mv.scaleZ * spanBoost * breath, 1)
      }
    }

    // 1f. 晴暖丁达尔斜射体积光束（严格对齐太阳光线方向并面向相机）
    if (sunBeamGroup.visible && currentSunBeamPeakOpacity > 0.005) {
      sunDirScratch.set(currentSunOffset[0], currentSunOffset[1], currentSunOffset[2]).normalize()
      camera.getWorldDirection(camViewScratch).negate()
      beamRightScratch.crossVectors(sunDirScratch, camViewScratch)
      if (beamRightScratch.lengthSq() < 1e-4) {
        beamRightScratch.set(1, 0, 0)
      } else {
        beamRightScratch.normalize()
      }
      beamNormalScratch.crossVectors(beamRightScratch, sunDirScratch).normalize()
      beamBasisScratch.makeBasis(beamRightScratch, sunDirScratch, beamNormalScratch)
      const beamSpanX = Math.max(currentPlinthSize.x * 1.15, 28)
      const beamSpanZ = Math.max(currentPlinthSize.y * 0.95, 22)
      const beamLenScale = THREE.MathUtils.clamp(currentPlinthSize.x / 26, 1.0, 1.85)
      for (const sb of sunBeams) {
        sb.mesh.position.set(
          currentPlinthCenter.x + sb.ux * beamSpanX + sunDirScratch.x * 4.5,
          9.6,
          currentPlinthCenter.y + sb.uz * beamSpanZ + sunDirScratch.z * 4.5,
        )
        sb.mesh.quaternion.setFromRotationMatrix(beamBasisScratch)
        sb.mesh.scale.set(sb.widthScale * beamLenScale, beamLenScale, 1)
        sb.mat.opacity = currentSunBeamPeakOpacity * (0.74 + 0.26 * Math.sin(elapsed * 0.85 + sb.phase))
      }
    }

    // 1g. 微风与大风丝带气流线（横向掠过园区，直观展现风向与风速）
    if (windRibbonGroup.visible && currentWindRibbonPeakOpacity > 0.005) {
      const ribbonSpanX = Math.max(weatherSpanX * 0.95, currentPlinthSize.x * 1.55)
      const ribbonSpanZ = Math.max(currentPlinthSize.y * 1.15, 26)
      windRibbonMat.opacity = currentWindRibbonPeakOpacity * (0.84 + 0.16 * Math.sin(elapsed * 2.1))
      for (const wr of windRibbons) {
        const travel = (((weatherElapsed * 9.8 * wr.speed + wr.ux * ribbonSpanX) % ribbonSpanX) + ribbonSpanX) % ribbonSpanX
        const rx = anchorX - ribbonSpanX * 0.5 + travel
        const rz = anchorZ + wr.uz * ribbonSpanZ + Math.sin(elapsed * 1.65 + wr.phase) * 0.9
        const ry = wr.yBase + Math.cos(elapsed * 1.9 + wr.phase) * 0.35
        wr.mesh.position.set(rx, ry, rz)
        wr.mesh.rotation.set(-Math.PI * 0.32, 0.12, Math.sin(elapsed * 2.2 + wr.phase) * 0.08)
        wr.mesh.scale.set(wr.scaleLen * zoomComp, (0.85 + zoomComp * 0.25), 1)
      }
    }

    // 1h. 多云实况下的轻柔流云光影起伏（自然云翳扫过庭院的呼吸感）
    if (currentIsCloudyWmo && currentWeather === 'clear') {
      mainDirLight.intensity = currentBaseDirInt * (0.88 + 0.12 * Math.sin(elapsed * 0.45))
    }

    // 每 16 帧按镜头位置重排 6 盏动态 PointLight 预算，确保漫游 20+ 部门园区时镜头周边房间始终柔亮
    animFrameCounter += 1
    if (animFrameCounter % 16 === 0 && currentRoomLampIntensity > 0.01) {
      syncRoomLightBudget()
    }

    // 2. 房间弹性生成、删除收缩、软泥点击/拖拽阻尼回弹与平滑位移聚拢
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
      // 软泥阻尼弹簧回弹（有厚重泥塑惯性，绝不僵硬）
      if (Math.abs(actor.squishVal) > 0.0005 || Math.abs(actor.squishVel) > 0.0005) {
        const accel = -145 * actor.squishVal - 11.5 * actor.squishVel
        actor.squishVel += accel * dt
        actor.squishVal = THREE.MathUtils.clamp(actor.squishVal + actor.squishVel * dt, -0.09, 0.09)
      } else {
        actor.squishVal = 0
        actor.squishVel = 0
      }

      const baseScale = actor.spawnProgress < 1
        ? ((actor.spawnProgress = Math.min(1, actor.spawnProgress + dt / 0.44)), Math.max(0.02, easeOutBack(actor.spawnProgress)))
        : 1
      const sq = actor.squishVal * 0.38
      actor.group.scale.set(
        baseScale * (1 + sq * 0.5),
        baseScale * (1 - sq),
        baseScale * (1 + sq * 0.5),
      )
      actor.group.position.lerp(actor.targetPos, smoothLerp)
    }

    // 3. 陶土小人走路寻路、摆臂踢腿、软泥点击 Q 弹回弹与缓慢呼吸微动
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

      if (Math.abs(actor.squishVal) > 0.0005 || Math.abs(actor.squishVel) > 0.0005) {
        const accel = -165 * actor.squishVal - 11.2 * actor.squishVel
        actor.squishVel += accel * dt
        actor.squishVal = THREE.MathUtils.clamp(actor.squishVal + actor.squishVel * dt, -0.22, 0.22)
      } else {
        actor.squishVal = 0
        actor.squishVel = 0
      }

      const empBaseScale = actor.spawnProgress < 1
        ? ((actor.spawnProgress = Math.min(1, actor.spawnProgress + dt / 0.36)), Math.max(0.02, easeOutBack(actor.spawnProgress)))
        : 1
      // 呼吸与点击 Q 弹只作用于 bodyGroup，绝不牵连父节点上的头顶气泡（bubbleObj）上下晃动
      const idleBreath = actor.data.status === 'offline' ? 0 : Math.sin(elapsed * 1.9 + actor.walkPhase) * 0.016
      const bodyBase = 1.34
      const sy = bodyBase * (1 - actor.squishVal + idleBreath)
      const sxz = bodyBase * (1 + actor.squishVal * 0.55 - idleBreath * 0.45)
      actor.group.scale.setScalar(empBaseScale)
      actor.bodyGroup.scale.set(sxz, sy, sxz)

      if (actor.aiHaloMesh) {
        actor.aiHaloMesh.rotation.z += dt * 1.4
      }
      if (actor.aiOuterRingMesh) {
        actor.aiOuterRingMesh.rotation.z -= dt * 0.85
      }

      const room = roomActors.get(actor.currentDeptId)
      const targetWp = actor.waypoints[0]
      const freezeForHover = hoveredBubbleId === actor.id && actor.waypoints.length <= 1
      if (targetWp && !freezeForHover) {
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

          // 自然双足交替迈步 + 反向摆臂（GPU 顶点骨骼驱动，彻底告别整尊硬跳的“僵尸跳”！）
          actor.walkPhase += dt * (isTransferring ? 11.2 : 7.8)
          const swing = Math.sin(actor.walkPhase)
          actor.leftLegPivot.rotation.x = swing * 0.56
          actor.rightLegPivot.rotation.x = -swing * 0.56
          actor.leftArmPivot.rotation.x = -swing * 0.46
          actor.rightArmPivot.rotation.x = swing * 0.46

          const gaitBlend = Math.min(1, dt * 12)
          for (const wu of [actor.glbWalkUniforms, actor.glbHumanWalkUniforms]) {
            if (!wu) continue
            wu.uWalkPhase.value = actor.walkPhase
            wu.uWalkAmount.value = THREE.MathUtils.lerp(
              wu.uWalkAmount.value,
              actor.isAI ? 0.62 : 1.0,
              gaitBlend,
            )
            wu.uWorkTyping.value = THREE.MathUtils.lerp(wu.uWorkTyping.value, 0, gaitBlend)
          }

          if (actor.isAI) {
            // AI 数字员工推进靴微悬浮顺滑滑行 + 轻柔前倾
            actor.bodyGroup.position.y = 0.024 + Math.sin(elapsed * 2.8 + actor.hashSeed) * 0.012
            actor.bodyGroup.rotation.x = THREE.MathUtils.lerp(actor.bodyGroup.rotation.x, 0.06, gaitBlend)
            actor.bodyGroup.rotation.z = swing * 0.018
          } else if (actor.glbPetGroup.visible && actor.petLoaded) {
            // 萌宠小碎步轻快摇摆
            actor.bodyGroup.position.y = (1 - Math.cos(actor.walkPhase * 2)) * 0.008
            actor.bodyGroup.rotation.x = THREE.MathUtils.lerp(actor.bodyGroup.rotation.x, 0.03, gaitBlend)
            actor.bodyGroup.rotation.z = swing * 0.065
          } else {
            // Q 版真人自然步幅微起伏（仅 5mm 脚跟脚尖过渡，零弹跳感）+ 协调微倾
            actor.bodyGroup.position.y = (1 - Math.cos(actor.walkPhase * 2)) * 0.005
            actor.bodyGroup.rotation.x = THREE.MathUtils.lerp(actor.bodyGroup.rotation.x, 0.042, gaitBlend)
            actor.bodyGroup.rotation.z = swing * 0.022
          }
        } else {
          actor.waypoints.shift()
          if (actor.waypoints.length === 0) {
            if (room && !actor.isAI) {
              const deskPt = deskSeatPosInRoom(room.targetPos, actor.slotIdx, room.layout)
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
        actor.bodyGroup.rotation.x *= 0.82
        actor.bodyGroup.rotation.z *= 0.82

        const restBlend = Math.min(1, dt * 10)
        const isTypingAtDesk = !actor.isAI && actor.data.status === 'working' && actor.atDesk
        for (const wu of [actor.glbWalkUniforms, actor.glbHumanWalkUniforms]) {
          if (!wu) continue
          wu.uWalkAmount.value = THREE.MathUtils.lerp(wu.uWalkAmount.value, 0, restBlend)
          wu.uWorkTyping.value = THREE.MathUtils.lerp(
            wu.uWorkTyping.value,
            isTypingAtDesk ? 1.0 : 0,
            restBlend,
          )
          if (isTypingAtDesk) {
            wu.uWalkPhase.value = elapsed * 3.8 + (actor.hashSeed % 17)
          }
        }

        if (actor.data.status === 'offline') {
          actor.bodyGroup.position.y = 0
          actor.leftLegPivot.rotation.x *= 0.82
          actor.rightLegPivot.rotation.x *= 0.82
          actor.leftArmPivot.rotation.x *= 0.82
          actor.rightArmPivot.rotation.x *= 0.82
          continue
        }

        // 驻足呼吸与工位轻敲键盘微动（仅 6mm 极微起伏），倒计时结束后前往下一个安全点
        actor.bodyGroup.position.y = actor.isAI
          ? 0.018 + Math.sin(elapsed * 2.4 + actor.walkPhase) * 0.01
          : Math.sin(elapsed * 2.2 + actor.walkPhase) * 0.006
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
          actor.waypoints.push(
            safeSpotInRoom(room.group.position, actor.data.status, actor.slotIdx, nextSeed, room.layout),
          )
          actor.atDesk = false
        }
      }
    }

    // 4. 键盘方向键（↑↓←→）阻尼平滑镜头移动 + 自动取景缓动
    const inputX =
      (pressedArrowKeys.has('ArrowRight') ? 1 : 0) - (pressedArrowKeys.has('ArrowLeft') ? 1 : 0)
    const inputY =
      (pressedArrowKeys.has('ArrowUp') ? 1 : 0) - (pressedArrowKeys.has('ArrowDown') ? 1 : 0)
    if (inputX !== 0 || inputY !== 0) {
      const len = Math.hypot(inputX, inputY)
      const zoomScale = 1 / Math.max(0.45, camera.zoom)
      const speed = (shiftHeld ? 24 : 14.5) * zoomScale
      const velLerp = 1 - Math.exp(-13 * dt)
      panVelScreen.x = THREE.MathUtils.lerp(panVelScreen.x, (inputX / len) * speed, velLerp)
      panVelScreen.y = THREE.MathUtils.lerp(panVelScreen.y, (inputY / len) * speed, velLerp)
    } else if (panVelScreen.lengthSq() > 0.0004) {
      const decel = Math.exp(-15 * dt)
      panVelScreen.multiplyScalar(decel)
    } else {
      panVelScreen.set(0, 0)
    }
    if (panVelScreen.lengthSq() > 0.0004) {
      applyScreenPlanePan(panVelScreen.x * dt, panVelScreen.y * dt)
    }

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

    const hidePassiveBubbles =
      (roomActors.size >= 10 && camera.zoom < 0.72) ||
      (employeeActors.size >= 24 && camera.zoom < 0.82)

    for (const emp of employeeActors.values()) {
      if (emp.removing) continue
      const isSel = currentSelection?.kind === 'employee' && currentSelection.id === emp.id
      const isHov = hoveredPick?.kind === 'employee' && hoveredPick.id === emp.id
      const isMatch = searchActive && matchedEmployeeIds.has(emp.id)
      const isSelf = isSelfEmployee(emp.data)
      const isInSelectedDept =
        currentSelection?.kind === 'department' && currentSelection.id === emp.currentDeptId
      const highlighted = isSel || isHov || isMatch
      if (hidePassiveBubbles && !highlighted && !isSelf && !isInSelectedDept) {
        if (emp.bubbleEl.style.display !== 'none') emp.bubbleEl.style.display = 'none'
        continue
      }
      if (emp.bubbleEl.style.display === 'none') emp.bubbleEl.style.display = ''
      // 关键防抖：悬停（isHov）绝不改变 is-compact 宽度，也不切换 pinned 权重，彻底根除指针临界点 30Hz 上下抖动！
      const pinnedOpen = isSel || isMatch
      const wantCompact = compactZoom && !pinnedOpen && !isSelf
      if (emp.bubbleEl.classList.contains('is-compact') !== wantCompact) {
        emp.bubbleEl.classList.toggle('is-compact', wantCompact)
      }
      emp.bubbleObj.getWorldPosition(projScratch)
      projScratch.project(camera)
      const bx = (projScratch.x * 0.5 + 0.5) * viewW
      const by = (-projScratch.y * 0.5 + 0.5) * viewH
      const nameLen = (emp.data.name || '').length + (isSelf ? 1.5 : 0)
      const estHalfW = wantCompact
        ? Math.max(46, Math.min(86, nameLen * 8 + 18))
        : Math.max(76, Math.min(114, nameLen * 8.5 + 42))
      const frozenHover = hoveredBubbleId === emp.id
      empNodes.push({
        actor: emp,
        baseX: bx,
        baseY: by,
        x: frozenHover ? bx + emp.nudgeX : bx,
        y: frozenHover ? by + emp.nudgeY : by,
        hw: estHalfW,
        hh: 15,
        pinned: pinnedOpen || frozenHover,
      })
    }

    for (let iter = 0; iter < 10; iter += 1) {
      for (const n of empNodes) {
        if (n.pinned && hoveredBubbleId === n.actor.id) continue
        for (const rr of roomRects) {
          const ox = n.hw + rr.hw + 8 - Math.abs(n.x - rr.x)
          const oy = n.hh + rr.hh + 6 - Math.abs(n.y - rr.y)
          if (ox > 0 && oy > 0) {
            if (oy <= ox * 0.95) {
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
          const ox = a.hw + b.hw + 8 - Math.abs(a.x - b.x)
          const oy = a.hh + b.hh + 7 - Math.abs(a.y - b.y)
          if (ox > 0 && oy > 0) {
            const dirY = a.y === b.y ? (i % 2 === 0 ? -1 : 1) : a.y < b.y ? -1 : 1
            const dirX = a.x === b.x ? (i % 2 === 0 ? -1 : 1) : a.x < b.x ? -1 : 1
            const wA = a.pinned ? 0 : b.pinned ? 1.0 : 0.58
            const wB = b.pinned ? 0 : a.pinned ? 1.0 : 0.58
            if (oy <= ox * 1.15) {
              a.y += dirY * oy * wA
              b.y -= dirY * oy * wB
            } else {
              a.x += dirX * ox * wA
              b.x -= dirX * ox * wB
            }
          }
        }
      }
    }

    for (const n of empNodes) {
      // 鼠标正悬停在该胶囊上时完全冻结位移，点击百发百中零抖动
      if (hoveredBubbleId === n.actor.id) {
        continue
      }
      const targetNx = THREE.MathUtils.clamp(n.x - n.baseX, -118, 118)
      const targetNy = THREE.MathUtils.clamp(n.y - n.baseY, -96, 96)
      const nextNx = alpha >= 1 ? targetNx : THREE.MathUtils.lerp(n.actor.nudgeX, targetNx, alpha)
      const nextNy = alpha >= 1 ? targetNy : THREE.MathUtils.lerp(n.actor.nudgeY, targetNy, alpha)
      if (Math.abs(nextNx - n.actor.nudgeX) >= 0.6 || alpha >= 1) {
        n.actor.nudgeX = nextNx
        n.actor.bubbleEl.style.marginLeft = `${n.actor.nudgeX.toFixed(1)}px`
      }
      if (Math.abs(nextNy - n.actor.nudgeY) >= 0.6 || alpha >= 1) {
        n.actor.nudgeY = nextNy
        n.actor.bubbleEl.style.marginTop = `${n.actor.nudgeY.toFixed(1)}px`
      }
    }
  }

  function animate(): void {
    if (disposed) return
    rafId = requestAnimationFrame(animate)
    if (paused) return
    stepStage(clock.getDelta())
  }

  const onControlsChange = () => {
    if (disposed || paused) return
    const nowWall = typeof performance !== 'undefined' ? performance.now() : Date.now()
    if (nowWall - lastStepWallMs > 48) {
      lightingPipeline.syncCamera()
      lightingPipeline.render()
      labelRenderer.render(scene, camera)
      deoverlapLabels(0.45)
    }
  }
  controls.addEventListener('change', onControlsChange)

  const fallbackTimerId = window.setInterval(() => {
    if (disposed || paused) return
    const nowWall = typeof performance !== 'undefined' ? performance.now() : Date.now()
    if (nowWall - lastStepWallMs > 180) {
      stepStage(Math.min(0.05, Math.max(0.016, clock.getDelta())))
    }
  }, 80)

  rafId = requestAnimationFrame(animate)

  return {
    syncFromSnapshot,
    resetCamera() {
      clearPressedArrowKeys()
      autoFrameMode = 'overview'
      desiredTarget.copy(homeTarget)
      const activeRooms = [...roomActors.values()].filter((r) => !r.removing).map((r) => r.data)
      updatePlinthTargetFromRooms(activeRooms, true)
      camera.position.copy(desiredTarget).add(isometricOffset(CAMERA_DIST))
      cameraAutoFraming = true
    },
    focusEntity(target: SimSelection) {
      if (!target) return
      clearPressedArrowKeys()
      autoFrameMode = 'entity'
      const w = Math.max(320, container.clientWidth || 960)
      const h = Math.max(240, container.clientHeight || 640)
      const asp = w / h
      if (target.kind === 'department') {
        const r = roomActors.get(target.id)
        if (!r) return
        desiredTarget.set(r.targetPos.x, 1.1, r.targetPos.z)
        desiredZoom = Math.min(2.15, Math.max(1.25, asp * 1.45))
        camera.position.copy(desiredTarget).add(isometricOffset(CAMERA_DIST))
        cameraAutoFraming = true
      } else {
        const e = employeeActors.get(target.id)
        if (!e) return
        desiredTarget.set(e.group.position.x, 0.72, e.group.position.z)
        desiredZoom = Math.min(5.2, Math.max(3.8, asp * 3.4))
        camera.position.copy(desiredTarget).add(isometricOffset(CAMERA_DIST))
        cameraAutoFraming = true
      }
      controls.target.lerp(desiredTarget, 0.78)
      camera.position.copy(controls.target).add(isometricOffset(CAMERA_DIST))
      camera.zoom = THREE.MathUtils.lerp(camera.zoom, desiredZoom, 0.78)
      camera.updateProjectionMatrix()
      lightingPipeline.syncCamera()
      controls.update()
      if (!paused) {
        lightingPipeline.render()
        labelRenderer.render(scene, camera)
        deoverlapLabels(0.65)
      }
    },
    zoomBy(factor: number) {
      if (!Number.isFinite(factor) || factor <= 0) return
      clearPressedArrowKeys()
      cameraAutoFraming = false
      autoFrameMode = 'manual'
      const nextZoom = THREE.MathUtils.clamp(
        camera.zoom * factor,
        controls.minZoom,
        controls.maxZoom,
      )
      camera.zoom = nextZoom
      desiredZoom = nextZoom
      camera.updateProjectionMatrix()
      lightingPipeline.syncCamera()
      controls.update()
      if (!paused) {
        lightingPipeline.render()
        labelRenderer.render(scene, camera)
        deoverlapLabels(0.55)
      }
    },
    panByScreenDelta(dx: number, dy: number) {
      const zoomScale = 1 / Math.max(0.45, camera.zoom)
      applyScreenPlanePan(dx * zoomScale, dy * zoomScale)
      controls.update()
      lightingPipeline.render()
      labelRenderer.render(scene, camera)
    },
    setNightMode(night: boolean) {
      this.setAtmosphere(night ? 'night' : 'day', currentWeather, currentWeatherModifiers)
    },
    setAtmosphere(
      phase: IsometricTimePhase,
      weather: IsometricWeather,
      modifiers?: RealWeatherVisualModifiers,
    ) {
      currentPhase = phase
      currentWeather = weather
      nightMode = phase === 'night'
      currentWeatherModifiers = modifiers
        ? {
            colorTempShift: THREE.MathUtils.clamp(modifiers.colorTempShift, -1, 1),
            fogDensityMultiplier: THREE.MathUtils.clamp(modifiers.fogDensityMultiplier, 0.6, 2.0),
            particleSpeedMultiplier: THREE.MathUtils.clamp(modifiers.particleSpeedMultiplier, 0.5, 3.0),
            particleDensityMultiplier: THREE.MathUtils.clamp(modifiers.particleDensityMultiplier, 0.5, 2.0),
            exposureOffset: THREE.MathUtils.clamp(modifiers.exposureOffset, -0.15, 0.1),
            wmoCode: modifiers.wmoCode,
          }
        : { ...NEUTRAL_WEATHER_MODIFIERS }

      const palettes: Record<
        IsometricTimePhase,
        {
          bg: string
          hemiSky: string
          hemiGround: string
          hemiInt: number
          dirColor: string
          dirInt: number
          sunOffset: [number, number, number]
          bounceColor: string
          bounceInt: number
          meadowTint: string
          plinthTint: string
          roomLamp: number
          streetLamp: number
          coveEmissive: number
          windowEmissive: number
          exposure: number
          fogDensity: number
        }
      > = {
        // 晨曦：清冽淡蓝晨雾天光 + 东方低角度玫瑰蜜桃朝霞长影 + 室内微暖早灯（与暖阳肉眼一眼可辨）
        morning: {
          bg: '#d4e1f0',
          hemiSky: '#e2edff',
          hemiGround: '#b79e92',
          hemiInt: 0.78,
          dirColor: '#ffba8f',
          dirInt: 1.72,
          sunOffset: [34, 15.0, 18],
          bounceColor: '#c8ddff',
          bounceInt: 0.42,
          meadowTint: '#b8c6bd',
          plinthTint: '#e8e5e0',
          roomLamp: 0.74,
          streetLamp: 0.58,
          coveEmissive: 0.52,
          windowEmissive: 0.24,
          exposure: 0.94,
          fogDensity: 0.0068,
        },
        // 暖阳：澄澈晴空金杏日光 + 西南高角度饱满艳阳短影 + 通透清澈空气
        day: {
          bg: '#f3e1c2',
          hemiSky: '#fff6de',
          hemiGround: '#c4986a',
          hemiInt: 0.68,
          dirColor: '#ffdf94',
          dirInt: 2.48,
          sunOffset: [-20, 36.0, 20],
          bounceColor: '#ffe4b0',
          bounceInt: 0.36,
          meadowTint: '#c9cba7',
          plinthTint: '#f5ebd8',
          roomLamp: 0,
          streetLamp: 0,
          coveEmissive: 0.14,
          windowEmissive: 0.04,
          exposure: 1.04,
          fogDensity: 0.002,
        },
        // 黄昏：落日熔金琥珀长影 + 室内晚灯渐亮
        dusk: {
          bg: '#d9b196',
          hemiSky: '#ffd6b8',
          hemiGround: '#8b6852',
          hemiInt: 0.54,
          dirColor: '#ff8a47',
          dirInt: 1.84,
          sunOffset: [-36, 13.0, 14],
          bounceColor: '#f5b58a',
          bounceInt: 0.26,
          meadowTint: '#b5aa8e',
          plinthTint: '#e6d3bd',
          roomLamp: 1.45,
          streetLamp: 1.65,
          coveEmissive: 0.76,
          windowEmissive: 0.42,
          exposure: 0.96,
          fogDensity: 0.0052,
        },
        // 星夜：通透靛蓝月光天幕 + 部门办公室内部暖琥珀灯火通明（彻底告别夜间室内发黑看不清）
        night: {
          bg: '#23314c',
          hemiSky: '#8faee6',
          hemiGround: '#5c5046',
          hemiInt: 0.96,
          dirColor: '#a4bef2',
          dirInt: 1.24,
          sunOffset: [-22, 30.0, -18],
          bounceColor: '#ffdba8',
          bounceInt: 0.52,
          meadowTint: '#9aa89b',
          plinthTint: '#dfd8cc',
          roomLamp: 14.5,
          streetLamp: 4.2,
          coveEmissive: 1.32,
          windowEmissive: 0.68,
          exposure: 1.06,
          fogDensity: 0.0036,
        },
      }

      const p = palettes[phase]
      currentSunOffset = p.sunOffset
      currentRoomLampIntensity = p.roomLamp

      const hasRealModifiers = Boolean(modifiers)
      const bgCol = new THREE.Color(p.bg)
      const isCloudyWmo =
        currentWeatherModifiers.wmoCode !== undefined &&
        currentWeatherModifiers.wmoCode >= 1 &&
        currentWeatherModifiers.wmoCode <= 48
      const isFogWmo =
        currentWeatherModifiers.wmoCode === 45 || currentWeatherModifiers.wmoCode === 48
      currentIsCloudyWmo = isCloudyWmo

      // 物理派生视觉因子：寒霜冷度 / 晴暖热度 / 地表湿润度 / 湿度雾纱浓度
      const rawCold = THREE.MathUtils.clamp(-currentWeatherModifiers.colorTempShift, 0, 1)
      const coldFactor = weather === 'snow' ? Math.max(0.88, rawCold) : rawCold
      const rawWarm = THREE.MathUtils.clamp(currentWeatherModifiers.colorTempShift, 0, 1)
      const warmFactor =
        !hasRealModifiers && (weather === 'clear' || weather === 'breeze')
          ? Math.max(rawWarm, phase === 'day' ? 0.28 : phase === 'dusk' ? 0.32 : phase === 'morning' ? 0.16 : 0)
          : rawWarm
      const wetness =
        weather === 'snow'
          ? 0
          : weather === 'rain'
            ? 0.9
            : hasRealModifiers
              ? THREE.MathUtils.clamp((currentWeatherModifiers.fogDensityMultiplier - 1.04) * 0.9, 0, 0.58)
              : 0
      let mistStrength = hasRealModifiers
        ? THREE.MathUtils.clamp((currentWeatherModifiers.fogDensityMultiplier - 0.72) / 1.05, 0, 0.92)
        : 0
      if (weather === 'rain') mistStrength = Math.max(mistStrength, 0.68)
      else if (weather === 'snow') mistStrength = Math.max(mistStrength, 0.44)
      if (isFogWmo) mistStrength = Math.max(mistStrength, 0.88)
      else if (isCloudyWmo) mistStrength = Math.max(mistStrength, 0.36)

      currentColdFactor = coldFactor
      currentWarmFactor = warmFactor
      currentWetness = wetness
      currentMistStrength = mistStrength

      if (weather === 'rain') {
        bgCol.lerp(
          new THREE.Color(phase === 'night' ? '#10192b' : phase === 'dusk' ? '#5e7087' : '#8299b3'),
          0.52,
        )
      } else if (weather === 'snow') {
        // 冬雪采用清冷银蓝底色，让六瓣柔焦雪晶清晰跳出
        bgCol.lerp(new THREE.Color(phase === 'night' ? '#17253d' : '#a8bfd6'), 0.64)
      }

      // 气温色温强感知：使用非线性冷感曲线跨过橙蓝灰区，使 5°C 凛冬冷调与室内暖灯形成鲜明冷暖反差
      const coldCurve = coldFactor > 0 ? Math.pow(coldFactor, 0.72) : 0
      if (coldCurve > 0.05) {
        const coldSky = new THREE.Color(
          phase === 'night' ? '#1b2b46' : phase === 'dusk' ? '#89a7c7' : '#a8c3df',
        )
        bgCol.lerp(coldSky, phase === 'night' ? Math.min(0.24, coldCurve * 0.24) : Math.min(0.86, coldCurve * 0.82))
      } else if (warmFactor > 0.05) {
        const warmSky = new THREE.Color(
          phase === 'night' ? '#242236' : phase === 'dusk' ? '#e8b38c' : '#f7dec0',
        )
        bgCol.lerp(warmSky, warmFactor * 0.36)
      }
      if (mistStrength > 0.15) {
        const mistSky = new THREE.Color(phase === 'night' ? '#1a273d' : '#cfe0ee')
        bgCol.lerp(mistSky, Math.min(0.32, mistStrength * 0.34))
      }

      scene.background = bgCol
      sceneFog.color.copy(bgCol)
      const baseFogDensity =
        weather === 'rain' || weather === 'snow'
          ? Math.max(0.0056, p.fogDensity * 1.35)
          : isCloudyWmo
            ? Math.max(0.0046, p.fogDensity * 1.25)
            : p.fogDensity
      sceneFog.density = THREE.MathUtils.clamp(
        baseFogDensity * currentWeatherModifiers.fogDensityMultiplier,
        0.0012,
        0.014,
      )

      hemiLight.color.set(p.hemiSky)
      hemiLight.groundColor.set(p.hemiGround)
      hemiLight.intensity = weather === 'rain' ? p.hemiInt * 1.06 : p.hemiInt
      mainDirLight.color.set(p.dirColor)
      bounceDirLight.color.set(p.bounceColor)
      bounceDirLight.intensity = p.bounceInt

      if (coldCurve > 0.05) {
        hemiLight.color.lerp(new THREE.Color('#cde6ff'), Math.min(0.84, coldCurve * 0.78))
        hemiLight.groundColor.lerp(new THREE.Color('#6b849e'), Math.min(0.68, coldCurve * 0.62))
        mainDirLight.color.lerp(new THREE.Color('#cce2ff'), Math.min(0.76, coldCurve * 0.72))
        bounceDirLight.color.lerp(new THREE.Color('#95c2f8'), Math.min(0.85, coldCurve * 0.78))
        bounceDirLight.intensity = p.bounceInt + coldCurve * 0.34
      } else if (warmFactor > 0.05) {
        hemiLight.color.lerp(new THREE.Color('#fff1d2'), warmFactor * 0.34)
        mainDirLight.color.lerp(new THREE.Color('#ffcf86'), warmFactor * 0.42)
        bounceDirLight.color.lerp(new THREE.Color('#ffd9a8'), warmFactor * 0.4)
      }

      const baseDirInt =
        (weather === 'rain' ? p.dirInt * 0.68 : isCloudyWmo ? p.dirInt * 0.84 : p.dirInt) *
        (1 + warmFactor * 0.18 - coldFactor * 0.08)
      currentBaseDirInt = baseDirInt
      mainDirLight.intensity = baseDirInt
      mainDirLight.position.set(
        currentPlinthCenter.x + p.sunOffset[0],
        p.sunOffset[1],
        currentPlinthCenter.y + p.sunOffset[2],
      )

      // 重置沙盘实体材质基线（防止反复切换天气造成颜色/粗糙度漂移），再叠加寒霜/温热/湿润物理质感
      dioramaVertexClayMat.color.set(phase === 'night' ? '#cfd9eb' : '#ffffff')
      dioramaVertexClayMat.roughness = 0.85
      dioramaVertexClayMat.clearcoat = 0
      dioramaVertexClayMat.clearcoatRoughness = 0.24
      baseMeadowMat.color.set(p.meadowTint)
      basePlinthMat.color.set(p.plinthTint)
      basePlinthMat.roughness = 1.0
      basePlinthMat.clearcoat = 0
      basePlinthMat.clearcoatRoughness = 0.24
      baseRimMat.color.set('#c9b39a')
      baseRimMat.roughness = 1.0
      baseRimMat.clearcoat = 0
      corridorRunnerMat.color.set('#d8c5ae')
      corridorRunnerMat.roughness = 1.0
      corridorRunnerMat.clearcoat = 0
      corridorRunnerMat.clearcoatRoughness = 0.22
      clockRoofMat.color.set('#86a296')
      const baseLeafHexes = ['#7d987e', '#91ab8b', '#6d8872'] as const
      for (let ti = 0; ti < treeLeafMats.length; ti += 1) {
        treeLeafMats[ti]!.color.set(baseLeafHexes[ti % baseLeafHexes.length]!)
      }
      waterMat.color.set('#d8e6e8')
      waterMat.roughness = 0.78
      waterMat.clearcoat = 0.12

      if (coldCurve > 0.08) {
        // 低温轻霜点缀：保留沙盘草坡与红枫锦鲤池鲜明本色，避免整岛发白蒙灰
        baseMeadowMat.color.lerp(
          new THREE.Color(phase === 'night' ? '#6d8299' : '#ddeaf5'),
          Math.min(0.28, coldCurve * 0.24),
        )
        baseRimMat.color.lerp(
          new THREE.Color(phase === 'night' ? '#5c7086' : '#cfe0ee'),
          Math.min(0.26, coldCurve * 0.22),
        )
        basePlinthMat.color.lerp(
          new THREE.Color(phase === 'night' ? '#8fa2b6' : '#e0ebf5'),
          Math.min(0.22, coldCurve * 0.2),
        )
        clockRoofMat.color.lerp(new THREE.Color('#dcecf7'), Math.min(0.3, coldCurve * 0.25))
        for (const lm of treeLeafMats) {
          lm.color.lerp(new THREE.Color('#c2d9e4'), Math.min(0.25, coldCurve * 0.22))
        }
        dioramaVertexClayMat.color.lerp(
          new THREE.Color(phase === 'night' ? '#9cb2cc' : '#e6f0fa'),
          Math.min(0.18, coldCurve * 0.16),
        )
        waterMat.color.lerp(new THREE.Color('#e2f4ff'), Math.min(0.9, coldCurve * 0.85))
        waterMat.roughness = THREE.MathUtils.lerp(0.78, 0.18, coldCurve)
        waterMat.clearcoat = coldCurve * 0.82
      } else if (warmFactor > 0.08) {
        dioramaVertexClayMat.color.lerp(new THREE.Color('#fff5e4'), warmFactor * 0.24)
        baseMeadowMat.color.lerp(new THREE.Color('#cfc99b'), warmFactor * 0.34)
        basePlinthMat.color.lerp(new THREE.Color('#f7e8cf'), warmFactor * 0.28)
      }

      if (wetness > 0.05) {
        // 高湿/雨天湿润陶砖：表面色泽加深并浮现柔和釉面湿光
        dioramaVertexClayMat.color.lerp(new THREE.Color('#aba095'), wetness * 0.22)
        dioramaVertexClayMat.roughness = THREE.MathUtils.lerp(0.85, 0.36, wetness)
        dioramaVertexClayMat.clearcoat = wetness * 0.58
        basePlinthMat.color.lerp(new THREE.Color('#7f756b'), wetness * 0.28)
        basePlinthMat.roughness = THREE.MathUtils.lerp(1.0, 0.36, wetness)
        basePlinthMat.clearcoat = wetness * 0.62
        baseRimMat.roughness = THREE.MathUtils.lerp(1.0, 0.48, wetness)
        baseRimMat.clearcoat = wetness * 0.42
        corridorRunnerMat.color.lerp(new THREE.Color('#746558'), wetness * 0.34)
        corridorRunnerMat.roughness = THREE.MathUtils.lerp(1.0, 0.32, wetness)
        corridorRunnerMat.clearcoat = wetness * 0.68
        waterMat.roughness = 0.26
        waterMat.clearcoat = 0.68
      }

      renderer.toneMappingExposure = THREE.MathUtils.clamp(
        p.exposure + currentWeatherModifiers.exposureOffset,
        0.78,
        1.14,
      )
      lightingPipeline.setNightEnvironment(phase === 'night')

      // 更新软贴图天气粒子材质与混合模式（彻底淘汰硬质圆球）
      if (weather === 'rain') {
        weatherParticleMat.map = weatherTex.rainStreakTex
        weatherParticleMat.blending = THREE.NormalBlending
        weatherParticleMat.color.set(phase === 'night' || phase === 'dusk' ? '#d4e8ff' : '#e6f3ff')
        weatherParticleMat.opacity = phase === 'night' ? 0.78 : 0.84
        rainRippleMat.color.set(phase === 'night' ? '#a5cdfa' : '#d6eaf8')
        rainRippleMat.opacity = phase === 'night' ? 0.62 : 0.72
      } else if (weather === 'snow') {
        weatherParticleMat.map = weatherTex.snowCrystalTex
        weatherParticleMat.blending = THREE.NormalBlending
        weatherParticleMat.color.set('#ffffff')
        weatherParticleMat.opacity = 0.94
      } else if (weather === 'breeze') {
        weatherParticleMat.map = weatherTex.blossomPetalTex
        weatherParticleMat.blending = THREE.NormalBlending
        weatherParticleMat.color.set(phase === 'night' ? '#fecdd3' : '#ffdbe2')
        weatherParticleMat.opacity = 0.92
      } else if (coldFactor > 0.22) {
        // 低温无降水实况：微光寒霜冰晶轻浮，杜绝灰暗杂点
        weatherParticleMat.map = weatherTex.snowCrystalTex
        weatherParticleMat.blending = THREE.AdditiveBlending
        weatherParticleMat.color.set(phase === 'night' ? '#bae6fd' : '#e2f3ff')
        weatherParticleMat.opacity = phase === 'night' ? 0.64 : 0.56
      } else if (isCloudyWmo) {
        // 温和多云实况：极稀疏轻柔浅雾芒，由流动丝雾纱与流云光影主导氛围
        weatherParticleMat.map = weatherTex.sunBokehTex
        weatherParticleMat.blending = THREE.NormalBlending
        weatherParticleMat.color.set(phase === 'night' ? '#cbd5e1' : '#f1f5f9')
        weatherParticleMat.opacity = 0.22
      } else {
        // 晴朗暖阳 / 星夜萤火：柔和叠加散景光斑
        weatherParticleMat.map = weatherTex.sunBokehTex
        weatherParticleMat.blending = THREE.AdditiveBlending
        weatherParticleMat.color.set(
          phase === 'night' ? '#fde68a' : phase === 'morning' ? '#ffd08a' : '#ffe49e',
        )
        weatherParticleMat.opacity = phase === 'night' ? 0.76 : 0.68
      }
      weatherParticleMat.needsUpdate = true

      // 更新湿度三层流动丝雾纱可见性与色调（高湿 70%+ 时柔白丝雾清晰漫过庭院与墙缘）
      mistVeilGroup.visible = mistStrength > 0.02
      if (mistVeilGroup.visible) {
        const mistTint =
          phase === 'night'
            ? '#47628c'
            : weather === 'rain'
              ? '#d4e2ef'
              : coldFactor > 0.2
                ? '#e6f2fc'
                : phase === 'dusk'
                  ? '#ece4e6'
                  : '#f2f7fc'
        mistTierMats[0].color.set(mistTint)
        mistTierMats[1].color.set(mistTint)
        mistTierMats[2].color.set(mistTint)
        mistTierMats[0].opacity = Math.min(0.14, mistStrength * 0.16)
        mistTierMats[1].opacity = Math.min(0.1, mistStrength * 0.12)
        mistTierMats[2].opacity = Math.min(0.07, mistStrength * 0.08)
      } else {
        mistTierMats[0].opacity = 0
        mistTierMats[1].opacity = 0
        mistTierMats[2].opacity = 0
      }

      // 更新晴暖丁达尔斜射体积光束
      const showSunBeams =
        phase !== 'night' &&
        (weather === 'clear' || weather === 'breeze') &&
        !isCloudyWmo &&
        coldFactor < 0.35
      sunBeamGroup.visible = showSunBeams
      if (showSunBeams) {
        const beamHex = phase === 'morning' ? '#ffcba0' : phase === 'dusk' ? '#ffa263' : '#ffe2a6'
        currentSunBeamPeakOpacity = Math.min(0.38, 0.22 + warmFactor * 0.16)
        for (const sb of sunBeams) {
          sb.mat.color.set(beamHex)
          sb.mat.opacity = currentSunBeamPeakOpacity
        }
      } else {
        currentSunBeamPeakOpacity = 0
      }

      // 更新微风与大风丝带气流线
      const windSpeedMul = currentWeatherModifiers.particleSpeedMultiplier
      const showWindRibbons = weather === 'breeze' || (hasRealModifiers && windSpeedMul >= 1.05)
      windRibbonGroup.visible = showWindRibbons
      if (showWindRibbons) {
        if (weather === 'breeze') {
          windRibbonMat.color.set(phase === 'night' ? '#e2e8f0' : '#fff0f3')
          currentWindRibbonPeakOpacity = phase === 'night' ? 0.32 : 0.42
        } else {
          windRibbonMat.color.set(coldFactor > 0.25 ? '#dbeeff' : '#e8f1f8')
          currentWindRibbonPeakOpacity = THREE.MathUtils.clamp((windSpeedMul - 1.0) * 0.28, 0.16, 0.36)
        }
        windRibbonMat.opacity = currentWindRibbonPeakOpacity
      } else {
        currentWindRibbonPeakOpacity = 0
      }

      // 低温、雨雪或黄昏星夜点亮温暖室内灯火，形成冷暖视觉反差
      const warmOn = phase === 'dusk' || phase === 'night' || weather === 'rain' || coldFactor > 0.38
      lampBulbMat.emissiveIntensity = warmOn ? 1.18 : phase === 'morning' ? 0.62 : 0.22
      clockFaceMat.emissiveIntensity = warmOn ? 0.44 : phase === 'morning' ? 0.22 : 0.1
      for (const sl of streetLights) {
        sl.intensity = warmOn ? Math.max(0.85, p.streetLamp) : p.streetLamp
      }
      const boostIndoor = weather === 'rain' || coldFactor > 0.38
      const indoorBounceEmissive = phase === 'night' ? 0.15 : phase === 'dusk' ? 0.05 : 0
      woodFloorSharedMat.emissive.set('#ffdcb0')
      woodFloorSharedMat.emissiveIntensity = indoorBounceEmissive
      for (const room of roomActors.values()) {
        room.windowGlassMat.emissiveIntensity = boostIndoor
          ? Math.max(0.36, p.windowEmissive)
          : p.windowEmissive
        room.coveLightMat.emissiveIntensity = boostIndoor
          ? Math.max(0.72, p.coveEmissive)
          : p.coveEmissive
        room.roomWallMat.emissive.set('#ffdfba')
        room.roomWallMat.emissiveIntensity = indoorBounceEmissive
        room.floorMat.emissive.set('#ffdcb0')
        room.floorMat.emissiveIntensity = indoorBounceEmissive * 0.9
        room.carpetMat.emissive.set('#ffd8ac')
        room.carpetMat.emissiveIntensity = indoorBounceEmissive * 0.85
      }
      if (boostIndoor && currentRoomLampIntensity < 1.8) {
        currentRoomLampIntensity = 1.8
      }
      syncRoomLightBudget()
      if (!paused && hasInitialFramed) {
        stepStage(0.016)
      }
    },
    setBrand(brand: { name?: string; slogan?: string; primaryColor?: string }) {
      if (brand?.primaryColor) {
        const accent = toEarthClayColor(brand.primaryColor, 0.32)
        for (const r of roomActors.values()) {
          if (r.data.isHq) {
            r.trimMat.color.copy(accent.clone().lerp(new THREE.Color('#e6d7c3'), 0.16))
            r.carpetMat.color.copy(accent.clone().lerp(new THREE.Color('#e4d3be'), 0.38))
          }
        }
      }
      if (!paused) {
        lightingPipeline.render()
      }
    },
    setAvatarSkin(skin: 'pets' | 'humanoid') {
      currentAvatarSkin = skin === 'humanoid' ? 'humanoid' : 'pets'
      for (const emp of employeeActors.values()) {
        syncActorSkinVisibility(emp)
      }
      if (paused) {
        lightingPipeline.render()
        labelRenderer.render(scene, camera)
      }
    },
    setViewerUserId(userId: string) {
      const nextId = (userId || '').trim()
      if (nextId === currentViewerUserId) return
      currentViewerUserId = nextId
      for (const emp of employeeActors.values()) {
        if (!emp.isAI) {
          refreshActorHumanAndPetModels(emp, () => emp.removing)
        }
      }
      refreshHighlights()
      if (paused) {
        lightingPipeline.render()
        labelRenderer.render(scene, camera)
      }
    },
    setPaused(next: boolean) {
      paused = next
      if (next) {
        clearPressedArrowKeys()
      } else {
        clock.getDelta()
      }
    },
    setQualityPreference(pref: OfficeQualityPreference) {
      lightingPipeline.setQualityPreference(pref)
    },
    resize,
    dispose() {
      disposed = true
      unsubClayAssetReady()
      cancelAnimationFrame(rafId)
      if (resizeRenderRaf) {
        cancelAnimationFrame(resizeRenderRaf)
        resizeRenderRaf = 0
      }
      window.clearInterval(fallbackTimerId)
      controls.removeEventListener('change', onControlsChange)
      resizeObserver.disconnect()
      window.removeEventListener('keydown', onStageKeyDown)
      window.removeEventListener('keyup', onStageKeyUp)
      window.removeEventListener('blur', clearPressedArrowKeys)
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
      scene.clear()
      renderer.dispose()
      renderer.forceContextLoss()
      renderer.domElement.remove()
      labelRenderer.domElement.remove()
    },
  }
}
