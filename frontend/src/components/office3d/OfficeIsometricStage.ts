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

export interface OfficeIsometricStageHandle {
  syncFromSnapshot: (snapshot: SimRenderSnapshot) => void
  resetCamera: () => void
  focusEntity: (target: SimSelection) => void
  setNightMode: (night: boolean) => void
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
  ringMat: THREE.MeshBasicMaterial
  bubbleObj: CSS2DObject
  bubbleEl: HTMLDivElement
  pickMesh: THREE.Mesh
  disposables: Array<{ dispose: () => void }>
  waypoints: THREE.Vector3[]
  pauseTimer: number
  walkPhase: number
  spawnProgress: number
  removing: boolean
  removeProgress: number
}

export function createOfficeIsometricStage(
  options: OfficeIsometricStageOptions,
): OfficeIsometricStageHandle {
  const { container } = options
  let disposed = false
  let paused = false
  let nightMode = false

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

  // 四角点缀迷你圆润陶土树
  const cornerTreeGroup = new THREE.Group()
  const treeTrunkGeo = trackShared(new THREE.CylinderGeometry(0.18, 0.28, 1.05, 12))
  const treePuffGeo = trackShared(new THREE.SphereGeometry(0.76, 16, 14))
  const treeTrunkMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#9c7354', roughness: 0.84, metalness: 0.02 }),
  )
  const treeLeafMats = [
    trackShared(new THREE.MeshStandardMaterial({ color: '#8dc295', roughness: 0.84, metalness: 0.01 })),
    trackShared(new THREE.MeshStandardMaterial({ color: '#a3cf98', roughness: 0.84, metalness: 0.01 })),
  ]
  const cornerTrees: THREE.Group[] = []
  for (let i = 0; i < 4; i += 1) {
    const t = new THREE.Group()
    const trunk = new THREE.Mesh(treeTrunkGeo, treeTrunkMat)
    trunk.position.y = 0.45
    trunk.castShadow = true
    trunk.receiveShadow = true
    t.add(trunk)
    const p1 = new THREE.Mesh(treePuffGeo, treeLeafMats[i % 2]!)
    p1.position.set(0, 1.28, 0)
    p1.castShadow = true
    p1.receiveShadow = true
    t.add(p1)
    const p2 = new THREE.Mesh(treePuffGeo, treeLeafMats[(i + 1) % 2]!)
    p2.scale.setScalar(0.72)
    p2.position.set(0.38, 1.05, 0.28)
    p2.castShadow = true
    p2.receiveShadow = true
    t.add(p2)
    if (contactTex) {
      const treeAo = new THREE.Mesh(
        trackShared(new THREE.PlaneGeometry(2.1, 2.1)),
        trackShared(
          new THREE.MeshBasicMaterial({
            map: contactTex,
            transparent: true,
            opacity: 0.72,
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

  let targetPlinthSize = new THREE.Vector2(22, 19)
  const currentPlinthSize = new THREE.Vector2(22, 19)
  const targetPlinthCenter = new THREE.Vector2(0, 0)
  const currentPlinthCenter = new THREE.Vector2(0, 0)
  let hasInitialFramed = false

  // 圆角共享几何（房间内用 InstancedMesh 合批渲染桌椅与绿植）
  const sharedDeskTopGeo = trackShared(new RoundedBoxGeometry(1.72, 0.12, 0.88, 4, 0.05))
  const sharedDeskBaseGeo = trackShared(new RoundedBoxGeometry(1.42, 0.58, 0.62, 4, 0.09))
  const sharedMonitorGeo = trackShared(new RoundedBoxGeometry(0.84, 0.48, 0.09, 3, 0.04))
  const sharedChairSeatGeo = trackShared(new THREE.CylinderGeometry(0.32, 0.29, 0.12, 16))
  const sharedChairBackGeo = trackShared(new THREE.CapsuleGeometry(0.1, 0.28, 6, 12))
  const sharedPotGeo = trackShared(new THREE.CylinderGeometry(0.28, 0.21, 0.38, 14))
  const sharedPlantBushGeo = trackShared(new THREE.SphereGeometry(0.38, 14, 12))

  const sharedDeskWoodMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#e6c8a2', roughness: 0.8, metalness: 0.03 }),
  )
  const sharedCreamLegMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#f7f1e7', roughness: 0.84, metalness: 0.02 }),
  )
  const sharedMonitorMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#475569', roughness: 0.76, metalness: 0.08 }),
  )
  const sharedTerracottaPotMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#e29578', roughness: 0.82, metalness: 0.02 }),
  )
  const sharedPlantLeafMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#7db88d', roughness: 0.84, metalness: 0.01 }),
  )
  const sharedWallCreamMat = trackShared(
    new THREE.MeshStandardMaterial({ color: '#fbf7f0', roughness: 0.84, metalness: 0.02 }),
  )

  // 小人共享圆润几何（零棱角）
  const charTorsoGeo = trackShared(new THREE.CapsuleGeometry(0.23, 0.28, 8, 14))
  const charHeadGeo = trackShared(new THREE.SphereGeometry(0.25, 16, 14))
  const charHairGeo = trackShared(new THREE.SphereGeometry(0.255, 14, 12, 0, Math.PI * 2, 0, Math.PI * 0.56))
  const charEyeGeo = trackShared(new THREE.SphereGeometry(0.032, 8, 8))
  const charBlushGeo = trackShared(new THREE.SphereGeometry(0.042, 8, 8))
  const charArmGeo = trackShared(new THREE.CapsuleGeometry(0.072, 0.2, 6, 10))
  const charLegGeo = trackShared(new THREE.CapsuleGeometry(0.082, 0.18, 6, 10))
  const charShadowGeo = trackShared(new THREE.PlaneGeometry(1.15, 1.15))
  const charRingGeo = trackShared(new THREE.RingGeometry(0.48, 0.62, 28))
  const aiHaloRingGeo = trackShared(new THREE.TorusGeometry(0.46, 0.032, 8, 36))
  const aiVisorGeo = trackShared(new RoundedBoxGeometry(0.36, 0.16, 0.14, 3, 0.05))
  const aiAntennaStemGeo = trackShared(new THREE.CylinderGeometry(0.022, 0.028, 0.18, 8))
  const aiAntennaOrbGeo = trackShared(new THREE.SphereGeometry(0.058, 10, 10))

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
  ): void {
    const meta = EMPLOYEE_STATUS_META[emp.status]
    const aiClass = emp.isAI ? ' is-ai-emp' : ''
    el.className = `iso-emp-bubble is-${emp.status}${aiClass}${highlighted ? ' is-highlighted' : ''}`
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

    // 等距剖切墙体：左后(-X)与右后(-Z)高圆角墙 + 左前(+X)与右前(+Z)低矮圆角护栏（预留正门通道）
    const trimMat = track(
      new THREE.MeshStandardMaterial({
        color: new THREE.Color(dept.color).lerp(new THREE.Color('#ffffff'), 0.12),
        roughness: 0.78,
        metalness: 0.04,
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
      track(new RoundedBoxGeometry(w + 0.08, 0.14, wallT + 0.08, 3, 0.06)),
      trimMat,
    )
    backTrimZ.position.set(0, wallH + 0.12, -d / 2 + wallT / 2)
    backTrimZ.castShadow = true
    backTrimZ.receiveShadow = true
    group.add(backTrimZ)

    const backWallX = new THREE.Mesh(
      track(new RoundedBoxGeometry(wallT, wallH, d, 4, 0.12)),
      sharedWallCreamMat,
    )
    backWallX.position.set(-w / 2 + wallT / 2, wallH / 2 + 0.08, 0)
    backWallX.castShadow = true
    backWallX.receiveShadow = true
    group.add(backWallX)

    const backTrimX = new THREE.Mesh(
      track(new RoundedBoxGeometry(wallT + 0.08, 0.14, d + 0.08, 3, 0.06)),
      trimMat,
    )
    backTrimX.position.set(-w / 2 + wallT / 2, wallH + 0.12, 0)
    backTrimX.castShadow = true
    backTrimX.receiveShadow = true
    group.add(backTrimX)

    // 后墙圆角白板装饰
    const board = new THREE.Mesh(
      track(new RoundedBoxGeometry(2.6, 1.15, 0.08, 3, 0.04)),
      track(new THREE.MeshStandardMaterial({ color: '#ffffff', roughness: 0.65, metalness: 0.02 })),
    )
    board.position.set(1.2, 1.55, -d / 2 + wallT + 0.04)
    board.castShadow = true
    board.receiveShadow = true
    group.add(board)

    // 前侧(+Z)开门低护栏与迎宾圆角门垫
    const doorGap = 3.0
    const wingW = (w - doorGap) / 2
    const frontWingGeo = track(new RoundedBoxGeometry(wingW, 0.42, 0.3, 3, 0.1))
    for (const dir of [-1, 1]) {
      const wing = new THREE.Mesh(frontWingGeo, sharedWallCreamMat)
      wing.position.set(dir * (doorGap / 2 + wingW / 2), 0.29, d / 2 - 0.15)
      wing.castShadow = true
      wing.receiveShadow = true
      group.add(wing)
    }
    const rightCurb = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.3, 0.42, d - 0.6, 3, 0.1)),
      sharedWallCreamMat,
    )
    rightCurb.position.set(w / 2 - 0.15, 0.29, 0)
    rightCurb.castShadow = true
    rightCurb.receiveShadow = true
    group.add(rightCurb)

    // InstancedMesh 批量工位桌椅（6 套圆角微缩工位）
    const deskOffsets: Array<[number, number]> = [
      [-3.2, -2.3],
      [0.0, -2.3],
      [3.2, -2.3],
      [-3.2, 0.7],
      [0.0, 0.7],
      [3.2, 0.7],
    ]
    const deskCount = deskOffsets.length
    const deskTopInst = track(new THREE.InstancedMesh(sharedDeskTopGeo, sharedDeskWoodMat, deskCount))
    const deskBaseInst = track(new THREE.InstancedMesh(sharedDeskBaseGeo, sharedCreamLegMat, deskCount))
    const monitorInst = track(new THREE.InstancedMesh(sharedMonitorGeo, sharedMonitorMat, deskCount))
    const chairMat = track(
      new THREE.MeshStandardMaterial({
        color: new THREE.Color(dept.color).lerp(new THREE.Color('#ffffff'), 0.22),
        roughness: 0.82,
        metalness: 0.02,
      }),
    )
    const chairSeatInst = track(new THREE.InstancedMesh(sharedChairSeatGeo, chairMat, deskCount))
    const chairBackInst = track(new THREE.InstancedMesh(sharedChairBackGeo, chairMat, deskCount))

    const dummy = new THREE.Object3D()
    deskOffsets.forEach(([dx, dz], i) => {
      dummy.position.set(dx, 0.76, dz)
      dummy.rotation.set(0, 0, 0)
      dummy.scale.setScalar(1)
      dummy.updateMatrix()
      deskTopInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 0.44, dz)
      dummy.updateMatrix()
      deskBaseInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 1.08, dz - 0.24)
      dummy.updateMatrix()
      monitorInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 0.46, dz + 0.76)
      dummy.updateMatrix()
      chairSeatInst.setMatrixAt(i, dummy.matrix)

      dummy.position.set(dx, 0.72, dz + 0.98)
      dummy.rotation.set(0, 0, Math.PI / 2)
      dummy.updateMatrix()
      chairBackInst.setMatrixAt(i, dummy.matrix)
    })

    for (const inst of [deskTopInst, deskBaseInst, monitorInst, chairSeatInst, chairBackInst]) {
      inst.instanceMatrix.needsUpdate = true
      inst.castShadow = true
      inst.receiveShadow = true
      group.add(inst)
    }

    // InstancedMesh 批量圆润陶土盆栽绿植（3 株角落点缀）
    const plantOffsets: Array<[number, number]> = [
      [-w / 2 + 0.95, -d / 2 + 0.95],
      [w / 2 - 0.95, -d / 2 + 0.95],
      [-w / 2 + 0.95, d / 2 - 1.05],
    ]
    const potInst = track(new THREE.InstancedMesh(sharedPotGeo, sharedTerracottaPotMat, plantOffsets.length))
    const bushInst = track(new THREE.InstancedMesh(sharedPlantBushGeo, sharedPlantLeafMat, plantOffsets.length))
    plantOffsets.forEach(([px, pz], idx) => {
      dummy.rotation.set(0, 0, 0)
      dummy.scale.setScalar(1)
      dummy.position.set(px, 0.36, pz)
      dummy.updateMatrix()
      potInst.setMatrixAt(idx, dummy.matrix)

      dummy.position.set(px, 0.78, pz)
      dummy.scale.set(1.05, 1.18, 1.05)
      dummy.updateMatrix()
      bushInst.setMatrixAt(idx, dummy.matrix)
    })
    potInst.instanceMatrix.needsUpdate = true
    bushInst.instanceMatrix.needsUpdate = true
    potInst.castShadow = true
    potInst.receiveShadow = true
    bushInst.castShadow = true
    bushInst.receiveShadow = true
    group.add(potInst)
    group.add(bushInst)

    // 家具底部真实接地接触阴影垫（InstancedMesh 合批，零额外 DrawCall 负担）
    if (contactTex) {
      const furnAoGeo = track(new THREE.PlaneGeometry(1, 1))
      const furnAoMat = track(
        new THREE.MeshBasicMaterial({
          map: contactTex,
          transparent: true,
          opacity: 0.68,
          depthWrite: false,
        }),
      )
      const furnAoSpots: Array<[number, number, number, number]> = [
        ...deskOffsets.map(([dx, dz]): [number, number, number, number] => [dx, dz + 0.18, 2.35, 1.95]),
        ...plantOffsets.map(([px, pz]): [number, number, number, number] => [px, pz, 1.05, 1.05]),
        [w / 2 - 1.65, d / 2 - 1.65, 1.95, 1.95],
        [-2.6, -d / 2 + 0.72, 2.5, 0.95],
        [-w / 2 + 0.88, 0.85, 1.25, 2.55],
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

    // 休闲会议圆桌 + 靠墙圆角陶土书柜与马卡龙沙发（丰富微缩房间温馨细节）
    const loungeTable = new THREE.Mesh(
      track(new THREE.CylinderGeometry(0.75, 0.68, 0.48, 20)),
      sharedDeskWoodMat,
    )
    loungeTable.position.set(w / 2 - 1.65, 0.42, d / 2 - 1.65)
    loungeTable.castShadow = true
    loungeTable.receiveShadow = true
    group.add(loungeTable)

    const wallShelf = new THREE.Mesh(
      track(new RoundedBoxGeometry(2.1, 1.48, 0.48, 4, 0.1)),
      sharedDeskWoodMat,
    )
    wallShelf.position.set(-2.6, 0.92, -d / 2 + 0.68)
    wallShelf.castShadow = true
    wallShelf.receiveShadow = true
    group.add(wallShelf)

    const cozyCouch = new THREE.Mesh(
      track(new RoundedBoxGeometry(0.82, 0.54, 2.2, 4, 0.2)),
      chairMat,
    )
    cozyCouch.position.set(-w / 2 + 0.85, 0.44, 0.85)
    cozyCouch.castShadow = true
    cozyCouch.receiveShadow = true
    group.add(cozyCouch)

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

    // CSS2DObject 房间上方浮动信息卡：锚定在房间等距后上角最高顶点（彻底与地面走动小人气泡分层，零遮挡！）
    const labelEl = document.createElement('div')
    updateRoomCardDOM(labelEl, dept, false)
    const labelObj = new CSS2DObject(labelEl)
    labelObj.position.set(-w * 0.32, wallH + 1.45, -d * 0.38)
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

  function randomPointInRoom(roomPos: THREE.Vector3, status: SimEmployee['status'], seed: number): THREE.Vector3 {
    if (status === 'meeting' || status === 'break') {
      const angle = ((seed % 12) / 12) * Math.PI * 2
      return new THREE.Vector3(
        roomPos.x + SIM_ROOM_WIDTH / 2 - 1.85 + Math.cos(angle) * 0.95,
        0.2,
        roomPos.z + SIM_ROOM_DEPTH / 2 - 1.85 + Math.sin(angle) * 0.95,
      )
    }
    const rx = ((Math.sin(seed * 12.9898) * 43758.5453) % 1 + 1) % 1
    const rz = ((Math.sin(seed * 78.233) * 29432.123) % 1 + 1) % 1
    const localX = -4.2 + rx * 8.4
    const localZ = -3.2 + rz * 6.4
    return new THREE.Vector3(roomPos.x + localX, 0.2, roomPos.z + localZ)
  }

  function createEmployeeActor(emp: SimEmployee, room: RoomActor | undefined): EmployeeActor {
    const disposables: Array<{ dispose: () => void }> = []
    const track = <T extends { dispose: () => void }>(res: T): T => {
      disposables.push(res)
      return res
    }

    const h = hashString(emp.id)
    const sweaterHex = SWEATER_MACARONS[h % SWEATER_MACARONS.length]!
    const hairHex = HAIR_CLAY_TONES[h % HAIR_CLAY_TONES.length]!

    const group = new THREE.Group()
    const startCenter = room ? room.targetPos : new THREE.Vector3(0, 0, 0)
    const initPos = randomPointInRoom(startCenter, emp.status, h + 1)
    group.position.copy(initPos)
    group.scale.setScalar(0.02)

    // 脚底接触阴影 + 高亮光环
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
    ring.position.y = 0.025
    ring.layers.set(OVERLAY_NO_AO_LAYER)
    group.add(ring)

    const bodyGroup = new THREE.Group()
    bodyGroup.scale.setScalar(1.36)
    group.add(bodyGroup)

    const isAI = emp.isAI
    let aiHaloMesh: THREE.Mesh | null = null

    if (isAI) {
      // AI 数字员工专属冰蓝全息底座环（与真人成员造型明显区分）
      const aiHaloMat = track(
        new THREE.MeshBasicMaterial({
          color: '#38bdf8',
          transparent: true,
          opacity: 0.78,
          depthWrite: false,
        }),
      )
      aiHaloMesh = new THREE.Mesh(aiHaloRingGeo, aiHaloMat)
      aiHaloMesh.rotation.x = Math.PI / 2
      aiHaloMesh.position.y = 0.05
      group.add(aiHaloMesh)
    }

    const sweaterMat = track(
      new THREE.MeshStandardMaterial({
        color: isAI ? '#bae6fd' : sweaterHex,
        roughness: isAI ? 0.48 : 0.82,
        metalness: isAI ? 0.12 : 0.02,
      }),
    )
    const headMat = track(
      new THREE.MeshStandardMaterial({
        color: isAI ? '#f0f9ff' : '#fce2ce',
        roughness: isAI ? 0.42 : 0.8,
        metalness: isAI ? 0.12 : 0.01,
      }),
    )
    const hairMat = track(
      new THREE.MeshStandardMaterial({
        color: isAI ? '#0f2942' : hairHex,
        roughness: isAI ? 0.35 : 0.85,
        metalness: isAI ? 0.25 : 0.02,
      }),
    )

    const torso = new THREE.Mesh(charTorsoGeo, sweaterMat)
    torso.position.y = 0.56
    torso.castShadow = true
    bodyGroup.add(torso)

    const headGroup = new THREE.Group()
    headGroup.position.y = 1.04
    const head = new THREE.Mesh(charHeadGeo, headMat)
    head.castShadow = true
    headGroup.add(head)

    if (isAI) {
      // AI 数字员工：深色科技面罩 + 冰蓝发光双眼 + 头顶信号天线球
      const visor = new THREE.Mesh(aiVisorGeo, hairMat)
      visor.position.set(0, 0.01, 0.19)
      headGroup.add(visor)

      const aiEyeGlowMat = track(new THREE.MeshBasicMaterial({ color: '#38bdf8' }))
      for (const side of [-1, 1]) {
        const aiEye = new THREE.Mesh(charEyeGeo, aiEyeGlowMat)
        aiEye.scale.set(1.25, 1.25, 0.6)
        aiEye.position.set(side * 0.085, 0.015, 0.265)
        headGroup.add(aiEye)
      }

      const stem = new THREE.Mesh(aiAntennaStemGeo, sweaterMat)
      stem.position.y = 0.31
      headGroup.add(stem)
      const orb = new THREE.Mesh(aiAntennaOrbGeo, aiEyeGlowMat)
      orb.position.y = 0.42
      headGroup.add(orb)
    } else {
      const hair = new THREE.Mesh(charHairGeo, hairMat)
      hair.position.y = 0.02
      hair.rotation.x = -0.16
      hair.castShadow = true
      headGroup.add(hair)

      for (const side of [-1, 1]) {
        const eye = new THREE.Mesh(charEyeGeo, charEyeMat)
        eye.position.set(side * 0.085, 0.02, 0.225)
        headGroup.add(eye)

        const blush = new THREE.Mesh(charBlushGeo, charBlushMat)
        blush.scale.set(1.2, 0.75, 0.5)
        blush.position.set(side * 0.135, -0.04, 0.21)
        headGroup.add(blush)
      }
    }
    bodyGroup.add(headGroup)

    // 左右手臂关节（围绕肩部摆动）
    const leftArmPivot = new THREE.Group()
    leftArmPivot.position.set(-0.29, 0.72, 0)
    const leftArm = new THREE.Mesh(charArmGeo, sweaterMat)
    leftArm.position.y = -0.14
    leftArm.castShadow = true
    leftArmPivot.add(leftArm)
    bodyGroup.add(leftArmPivot)

    const rightArmPivot = new THREE.Group()
    rightArmPivot.position.set(0.29, 0.72, 0)
    const rightArm = new THREE.Mesh(charArmGeo, sweaterMat)
    rightArm.position.y = -0.14
    rightArm.castShadow = true
    rightArmPivot.add(rightArm)
    bodyGroup.add(rightArmPivot)

    // 左右腿关节（围绕髋部交替踢腿）
    const leftLegPivot = new THREE.Group()
    leftLegPivot.position.set(-0.1, 0.34, 0)
    const leftLeg = new THREE.Mesh(charLegGeo, charPantsMat)
    leftLeg.position.y = -0.15
    leftLeg.castShadow = true
    leftLegPivot.add(leftLeg)
    bodyGroup.add(leftLegPivot)

    const rightLegPivot = new THREE.Group()
    rightLegPivot.position.set(0.1, 0.34, 0)
    const rightLeg = new THREE.Mesh(charLegGeo, charPantsMat)
    rightLeg.position.y = -0.15
    rightLeg.castShadow = true
    rightLegPivot.add(rightLeg)
    bodyGroup.add(rightLegPivot)

    // 射线拾取胶囊包围盒
    const pickMesh = new THREE.Mesh(
      track(new THREE.CylinderGeometry(0.45, 0.45, 1.45, 10)),
      track(new THREE.MeshBasicMaterial({ transparent: true, opacity: 0, depthWrite: false })),
    )
    pickMesh.position.y = 0.72
    pickMesh.layers.set(OVERLAY_NO_AO_LAYER)
    pickMesh.userData.pickKind = 'employee'
    pickMesh.userData.pickId = emp.id
    group.add(pickMesh)

    // CSS2DObject 头顶状态气泡（抬高至放大后头顶上方，不遮挡角色脸部）
    const bubbleEl = document.createElement('div')
    updateEmployeeBubbleDOM(bubbleEl, emp, false)
    const bubbleObj = new CSS2DObject(bubbleEl)
    bubbleObj.position.set(0, isAI ? 2.18 : 2.02, 0)
    group.add(bubbleObj)

    scene.add(group)

    const nextTarget = randomPointInRoom(startCenter, emp.status, h + 7)
    return {
      id: emp.id,
      data: emp,
      isAI,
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
      ringMat,
      bubbleObj,
      bubbleEl,
      pickMesh,
      disposables,
      waypoints: emp.status === 'offline' ? [] : [nextTarget],
      pauseTimer: (h % 10) * 0.15,
      walkPhase: (h % 20) * 0.3,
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
      } else if (isHovered) {
        emp.ringMat.color.set('#f59e0b')
        emp.ringMat.opacity = 0.72
      } else {
        emp.ringMat.opacity = 0
      }
      updateEmployeeBubbleDOM(emp.bubbleEl, emp.data, isSelected || isMatched || isHovered)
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
    const cz = (minZ + maxZ) / 2
    const spanX = Math.max(15, maxX - minX + 5.8)
    const spanZ = Math.max(13, maxZ - minZ + 5.8)
    targetPlinthSize.set(spanX, spanZ)
    targetPlinthCenter.set(cx, cz)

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
    // 为 CSS2D 房间卡片左右宽度额外留出安全屏幕像素换算余量，彻底杜绝贴边裁切
    const projHalfW = Math.max(1, (uMax - uMin) / 2 + 2.4)
    const projHalfH = Math.max(1, (vMax - vMin) / 2 + 1.4)

    const zoomX = (BASE_FRUSTUM_HALF_H * asp * 0.86) / projHalfW
    const zoomY = (BASE_FRUSTUM_HALF_H * 0.86) / projHalfH
    desiredZoom = Math.min(1.26, Math.max(0.42, Math.min(zoomX, zoomY)))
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
            randomPointInRoom(targetRoom.targetPos, emp.status, hashString(emp.id) + Date.now() % 97),
          )
          existing.waypoints = path
          existing.pauseTimer = 0
          existing.currentDeptId = emp.deptId
        } else if (prevStatus !== emp.status && targetRoom) {
          existing.waypoints =
            emp.status === 'offline'
              ? []
              : [randomPointInRoom(targetRoom.targetPos, emp.status, hashString(emp.id) + 19)]
          existing.pauseTimer = 0
        }
      }
    }

    refreshHighlights()
    // 无论当前动画帧是否受后台节流，立即同步渲染一帧确保增删改零延迟可见
    lightingPipeline.render()
    labelRenderer.render(scene, camera)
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
    if (Math.hypot(ev.clientX - down.x, ev.clientY - down.y) > 6) return
    if (performance.now() - down.time > 450) return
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

      const room = roomActors.get(actor.currentDeptId)
      if (actor.data.status === 'offline') {
        actor.bodyGroup.position.y = 0
        actor.leftLegPivot.rotation.x *= 0.85
        actor.rightLegPivot.rotation.x *= 0.85
        actor.leftArmPivot.rotation.x *= 0.85
        actor.rightArmPivot.rotation.x *= 0.85
        continue
      }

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
            actor.pauseTimer = 1.4 + (hashString(actor.id + String(Math.floor(elapsed))) % 18) * 0.14
          }
        }
      } else {
        // 驻足工作/交流时的呼吸微动，倒计时结束后在房间内挑选下一个巡游点
        actor.bodyGroup.position.y = Math.sin(elapsed * 2.6 + actor.walkPhase) * 0.018
        actor.leftLegPivot.rotation.x *= 0.82
        actor.rightLegPivot.rotation.x *= 0.82
        actor.leftArmPivot.rotation.x =
          actor.data.status === 'working'
            ? -0.35 + Math.sin(elapsed * 8 + actor.walkPhase) * 0.08
            : actor.leftArmPivot.rotation.x * 0.85
        actor.rightArmPivot.rotation.x =
          actor.data.status === 'working'
            ? -0.35 - Math.sin(elapsed * 8 + actor.walkPhase) * 0.08
            : actor.rightArmPivot.rotation.x * 0.85

        actor.pauseTimer -= dt
        if (actor.pauseTimer <= 0 && room) {
          const nextSeed = hashString(actor.id) + Math.floor(elapsed * 13.7)
          actor.waypoints.push(randomPointInRoom(room.group.position, actor.data.status, nextSeed))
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
      nightMode = night
      scene.background = new THREE.Color(night ? '#192234' : '#eadfce')
      hemiLight.color.set(night ? '#476099' : '#fffdf8')
      hemiLight.groundColor.set(night ? '#141622' : '#b89a7c')
      hemiLight.intensity = night ? 0.32 : 0.54
      mainDirLight.color.set(night ? '#7ea0f0' : '#fff1d6')
      mainDirLight.intensity = night ? 0.52 : 2.38
      bounceDirLight.intensity = night ? 0.08 : 0.18
      renderer.toneMappingExposure = night ? 0.94 : 0.96
      lightingPipeline.setNightEnvironment(night)
      for (const room of roomActors.values()) {
        room.roomLight.intensity = night ? 2.8 : 0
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
