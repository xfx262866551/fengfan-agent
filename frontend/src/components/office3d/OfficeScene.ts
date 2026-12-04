/**
 * 任务182/183/186：3D 办公室场景编排（相机、控制器、拾取、聚焦、流光信标）。
 *
 * 这一层把三块东西缝在一起：
 *   OfficeRoomBuilder / OfficeCampusBuilder（建筑与光）
 *   + OfficeWorkstationGrid（工位与屏幕）+ 相机/交互。
 *
 * 任务186/A97 新增**双视图模式**：
 *   - `overview`：L1 园区总览俯视，一层多房间（玻璃隔断 + 门牌 + 计数徽标），
 *     点击房间触发相机平滑飞入；
 *   - `department`：L2 单部门室内特写，完整工位网格（≤24/页）。
 *
 * 生命周期硬约束：dispose() 必须把 renderer / 控件 / 几何 / 纹理 / RAF 全停掉。
 * 反复进出 /platform/office 而不释放，会稳定泄漏 WebGL context
 * （浏览器上限约 16 个，之后新 canvas 直接创建失败）。
 */
import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'

import { buildOfficeRoom, createSunBeam } from './OfficeRoomBuilder'
import { buildCampus, type CampusBuildHandle } from './OfficeCampusBuilder'
import { createOfficeLightingPipeline } from './OfficeLightingPipeline'
import {
  atmospherePaletteFor,
  type AtmosphereLightPalette,
} from './officeAtmosphere'
import { createOfficeWeatherLayer } from './OfficeWeatherLayer'
import { subscribeClayAssetReady } from './OfficeAssetLoader'
import {
  buildWorkstationGrid,
  setSlotNameplateColor,
  type NameplateContent,
  type OfficeSlot,
  type OfficeWorkstationGrid,
} from './OfficeWorkstationGrid'
import {
  disposeOfficeJobProps,
  JOB_CATEGORY_COLORS,
  normalizeJobCategory,
} from './OfficeJobProps'
import type { MonitorScreenState, MonitorTextProvider } from './MonitorScreenRenderer'
import { applyScreenSaverStyle, applyMonitorText } from './MonitorScreenRenderer'
import {
  resolveAvatarVariant,
  statusTone,
  type AvatarSkin,
  type OfficeViewMode,
  type ScreenSaverStyle,
} from './officeSceneModel'
import { resolveCssVarColor, toneColorToken } from './officeCanvasColor'
import { createFrameGate } from './officeSceneFrameGate'
import { disposeBeaconObjects } from './officeBeaconDisposal'
import type { CampusRoom, CampusViewMode, CampusZoneStyle } from './officeCampusModel'
import { campusRoomsKey } from './officeCampusModel'
import {
  buildOfficeBrandLayer,
  type OfficeBrandInput,
  type OfficeBrandLayer,
} from './OfficeBrandRenderer'
import type { OfficeDirectiveBeacon } from '@/stores/officeCollaboration'

export { resolveCssVarColor } from './officeCanvasColor'

/**
 * 相机初始机位（L2 单部门）。
 *
 * 对标参考图的关键参数是**俯角约 52°** 且**距离足够近**——工位要铺满画面，
 * 而不是缩在中间一小条。fov 收到 40° 让透视更"紧"，接近参考图的紧凑构图。
 */
// 模拟经营游戏 3/4 微缩等距主镜头：拉近并略带左前偏角，让工位、大屏、茶水吧与讨论角饱满铺开。
const CAMERA_HOME = new THREE.Vector3(-0.85, 10.8, 9.9)
const CAMERA_TARGET = new THREE.Vector3(0.0, 1.22, -0.32)
/** 俯仰角限制（度）。上限压到 66°：再高就变成俯视平面图，失去参考图的室内感。 */
const MIN_POLAR_DEG = 26
const MAX_POLAR_DEG = 66

/** 任务195/A106（8-DEF-4）：L2 品牌墙尺寸与避让高度常量（位于两侧矮柜 x=±4.1 之间，顶边避开顶部 HUD）。 */
const BRAND_WALL_WIDTH = 3.8
const BRAND_WALL_HEIGHT = 1.06
const BRAND_WALL_CENTER_Y = 1.72

/**
 * L1 园区总览机位：高角度俯瞰整层。
 *
 * 房间阵列宽约 53m（3×16 + 2×2.6 走廊）、深 14m。相机放在 (0, 42, 31)
 * （距目标 ≈ 53m），fov 40° 时垂直可见约 39m、水平约 69m ——
 * 阵列占画面约八成分宽，四周留出一点呼吸空间与前景走廊。
 *
 * 位置不能太远：早期版本用距离 ≈57m 且雾 far=46，整层被雾涂成背景色，
 * 看起来像"没渲染"（雾已按视图分别设置，见 applyFogFor）。
 */
/**
 * L1 园区总览机位（俯角约 55°，与参考图同一「斜俯视」语汇）。
 *
 * 关键取舍：
 *   - 相机高度 42m、前伸 34m，看向 (0, 0, -3) —— 房间阵列（z ∈ [-17, -3]）
 *     落在画面中上部，走廊与绿植（z ∈ [-3, +8]）占据下半部前景，
 *     构图与参考图"工位在中间、前景留过道"一致；
 *   - 目标 z 取负值把画面整体上推，避开左上 HUD 与右上工具栏；
 *   - 距离既不近到穿墙，也不远到房间缩成一条（早期 57m 版本就是那样）。
 */
const OVERVIEW_CAMERA_POS = new THREE.Vector3(0, 42, 34)
const OVERVIEW_CAMERA_TARGET = new THREE.Vector3(0, 0, -3)
const OVERVIEW_MIN_POLAR_DEG = 12
const OVERVIEW_MAX_POLAR_DEG = 82

/** 场景渲染器构造参数。 */
export interface OfficeSceneOptions {
  /** 挂载容器。 */
  container: HTMLElement
  /** 本次在视图内的员工（≤24）。 */
  members: MonitorScreenState[]
  /** 部门名（铭牌副标题）。 */
  deptNameOf: (userId: string) => string
  skin: AvatarSkin
  screenSaver: ScreenSaverStyle
  monitorText: MonitorTextProvider
  /** 点击拾取回调（L2 工位）。 */
  onPick: (userId: string) => void
  /** 造型解析（含偏好覆盖）。 */
  preferredVariantOf: (userId: string) => string | undefined
  /** 初始视图模式（任务186）。 */
  viewMode?: CampusViewMode
  /** L1 楼层房间（仅 overview 用）。 */
  campusRooms?: CampusRoom[]
  /** 点击房间回调（L1 飞入）。 */
  onPickRoom?: (tenantId: number) => void
  /** 门牌文案（i18n 注入）。 */
  campusSignLines?: (room: CampusRoom) => {
    title: string
    subtitle: string
    empty: string
    overflow?: string
  }
  /** L1 当前楼层（仅用于门牌文案显示的楼层感）。 */
  floorNo?: number
  /** 任务187/A98：公司品牌（名称/标语/主色/Logo URL）。 */
  brand?: OfficeBrandInput | null
  /** 任务187/A98：已加载的 Logo 位图（null/未传则用内置帆标）。 */
  logoBitmap?: CanvasImageSource & { width: number; height: number } | null
}

/** 场景句柄。 */
export interface OfficeSceneHandle {
  /** 用新的成员列表重建工位（切部门/分页/皮肤切换时）。 */
  rebuild: (options: RebuildOptions) => void
  /** 增量更新某员工的状态（不重建几何，只刷屏幕与铭牌）。 */
  updateMember: (member: MonitorScreenState) => void
  /** 切换屏保风格。 */
  setScreenSaver: (style: ScreenSaverStyle) => void
  /** 相机平滑飞向某员工工位；传 null 归位。 */
  focusMember: (userId: string | null) => void
  /** 一键重置当前视图镜头（L1 归位总览沙盘，L2 归位室内主镜头）。 */
  resetCamera: () => void
  /** 播一条流光信标。 */
  playBeacon: (beacon: OfficeDirectiveBeacon) => void
  /** 渲染尺寸变化（窗口/容器 resize）。 */
  resize: () => void
  /** 切到 L1 园区总览（任务186）。 */
  showOverview: (rooms: CampusRoom[], floorNo: number) => void
  /** 切到 L2 单部门特写（任务186）。 */
  showDepartment: (members: MonitorScreenState[], skin: AvatarSkin) => void
  /** 更新 L1 房间徽标（人数变化时只重绘门牌）。 */
  updateCampusRoom: (room: CampusRoom) => void
  /** 任务193/A104：暂停/恢复渲染帧循环（全屏管理页打开时暂停）。 */
  setPaused: (paused: boolean) => void
  /** 实时切换昼夜与天气光影调色板 + 粒子系统。 */
  setAtmosphere: (palette: AtmosphereLightPalette) => void
  /** 驱动园区 3D 广场钟楼时针与分针旋转。 */
  setClockAngles: (hourRad: number, minuteRad: number) => void
  /** 开启/关闭双点医院式区域编排蓝图测绘网格。 */
  setBlueprintMode: (enabled: boolean) => void
  /** 同步 L2 单部门房间的主题地砖与墙线/地毯釉色。 */
  setDepartmentTheme: (zoneColor: string, zoneStyle: CampusZoneStyle) => void
  /** 任务187/A98：刷新品牌层（品牌变更后重建背景墙与门蚀刻）。 */
  setBrand: (
    brand: OfficeBrandInput | null,
    logoBitmap?: (CanvasImageSource & { width: number; height: number }) | null,
  ) => void
  /**
   * 任务186/187 复核返工 P1-4③：品牌文案（公司名/主色）热更新。
   *
   * 品牌名与主色会画进商务待机屏保；改完不需要重建整场，只需让每台屏幕
   * 用新取词器重绘一次。
   */
  setMonitorText: (text: MonitorTextProvider) => void
  /** 当前视图模式。 */
  readonly viewMode: CampusViewMode
  /** 释放。 */
  dispose: () => void
}

export interface RebuildOptions {
  members: MonitorScreenState[]
  skin: AvatarSkin
  deptNameOf?: (userId: string) => string
}

/**
 * 尝试创建 WebGL 上下文。
 *
 * 这是降级链路的探测点：返回 false 时调用方切 2D 平面图 / 列表。
 * 探测完立刻释放（不保留 context），避免占掉浏览器 16 个名额中的一个。
 */
export function isWebGLAvailable(): boolean {
  try {
    const canvas = document.createElement('canvas')
    const context =
      canvas.getContext('webgl2') ||
      canvas.getContext('webgl') ||
      canvas.getContext('experimental-webgl')
    if (!context) return false
    // 主动释放：WEBGL_lose_context 不是所有实现都有，缺了也不影响判定。
    const lose = (context as WebGLRenderingContext).getExtension('WEBGL_lose_context')
    lose?.loseContext()
    return true
  } catch {
    return false
  }
}

/**
 * 创建 3D 场景。
 *
 * 抛出的任何异常都由调用方捕获并降级——这里不吞错。
 */
export function createOfficeScene(options: OfficeSceneOptions): OfficeSceneHandle {
  const { container } = options

  const scene = new THREE.Scene()
  let activePalette: AtmosphereLightPalette = atmospherePaletteFor('day', 'clear')
  let lastOverviewDist = 56
  let lastClockAngles: [number, number] = [0, 0]
  let blueprintMode = false

  // 任务195/A106：暖陶土日光底色，随昼夜天气实时过渡。
  scene.background = new THREE.Color(activePalette.bgHex)
  scene.fog = new THREE.Fog(activePalette.fogHex, 28, 52)

  /** 按视图与实际取景距离切换雾距（L1 园区旋转/拉远时保持远端房间与门牌通透清晰，绝不发灰泛白）。 */
  function applyFogFor(mode: CampusViewMode, overviewDist = lastOverviewDist) {
    lastOverviewDist = overviewDist
    scene.fog =
      mode === 'overview'
        ? new THREE.Fog(activePalette.fogHex, Math.max(210, overviewDist * 3.0), Math.max(460, overviewDist * 6.5))
        : new THREE.Fog(activePalette.fogHex, 32, 64)
  }

  // 40° 竖直视野：比默认 50° 更"长焦"，工位在画面里更大、透视变形更小，
  // 与参考图那种略带压缩感的俯视构图一致。
  const camera = new THREE.PerspectiveCamera(40, 1, 0.1, 650)
  camera.position.copy(CAMERA_HOME)
  camera.lookAt(CAMERA_TARGET)

  const renderer = new THREE.WebGLRenderer({
    antialias: true,
    alpha: false,
    powerPreference: 'high-performance',
  })
  renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2))
  renderer.shadowMap.enabled = true
  renderer.shadowMap.type = THREE.PCFSoftShadowMap
  // ACES 电影级色调映射（单次 OutputPass 曝光 0.98）：增强暖光与阴影冷暖层次，杜绝泛白过曝。
  renderer.toneMapping = THREE.ACESFilmicToneMapping
  renderer.toneMappingExposure = 0.98
  renderer.outputColorSpace = THREE.SRGBColorSpace
  if (renderer.domElement) {
    renderer.domElement.style.display = 'block'
    renderer.domElement.style.width = '100%'
    renderer.domElement.style.height = '100%'
    container.appendChild(renderer.domElement)
  }

  const controls = new OrbitControls(camera, renderer.domElement)
  controls.target.copy(CAMERA_TARGET)
  controls.enableDamping = true
  controls.dampingFactor = 0.08
  controls.rotateSpeed = 0.55
  controls.zoomSpeed = 0.75
  // 禁平移：允许平移会让用户把办公室推出视野，找不到「归位」；
  // 「查找员工」用相机飞行代替平移。
  controls.enablePan = false
  controls.minDistance = 7
  controls.maxDistance = 26
  controls.minPolarAngle = THREE.MathUtils.degToRad(MIN_POLAR_DEG)
  controls.maxPolarAngle = THREE.MathUtils.degToRad(MAX_POLAR_DEG)
  controls.update()

  // ---- 房间（L2 单部门）+ 全场天气粒子与双点蓝图网格层 ----
  const room = buildOfficeRoom()
  scene.add(room.root)
  const sunBeam = createSunBeam()
  scene.add(sunBeam)
  const weatherLayer = createOfficeWeatherLayer()
  scene.add(weatherLayer.root)
  const lighting = createOfficeLightingPipeline(renderer, scene, camera)

  // ---- 品牌层（任务187/A98 + 任务195/A106 8-DEF-4）：抬升至后墙中上部避开两侧矮柜 ----
  let brandLayer: OfficeBrandLayer | null = buildOfficeBrandLayer({
    brand: options.brand ?? {},
    logoBitmap: options.logoBitmap ?? null,
    wallWidth: BRAND_WALL_WIDTH,
    wallHeight: BRAND_WALL_HEIGHT,
    wallCenterY: BRAND_WALL_CENTER_Y,
    wallZ: -(room.size.depth / 2) + 0.18,
    doorPosition: { x: -(room.size.width / 2) + 0.25, y: 1.55, z: -1.25 },
  })
  scene.add(brandLayer.root)

  // ---- 园区（L1 总览，按需构建）----
  let campus: CampusBuildHandle | null = null
  /** 当前园区覆盖的房间集合（换楼层/换部门集合时必须重建）。 */
  let campusRoomKeys = ''

  function campusKeyOf(rooms: CampusRoom[]): string {
    // 任务186/187 复核返工 P1-5①：房间签名必须包含配色/空房/总部/人数档位，
    // 否则 showOverview 会复用旧园区（改色不生效、空房与有人不互换）。
    // 规则与单测都落在 officeCampusModel.campusRoomsKey（纯函数）。
    return campusRoomsKey(rooms)
  }

  function buildCampusFor(rooms: CampusRoom[]): CampusBuildHandle {
    const next = buildCampus({
      rooms,
      signLinesOf:
        options.campusSignLines ??
        ((target) => ({
          title: target.name,
          subtitle: `${target.workingMembers}/${target.totalMembers}`,
          empty: '',
          overflow: target.overflow ? String(target.totalMembers) : undefined,
        })),
    })
    scene.add(next.root)
    return next
  }

  /**
   * 确保园区存在且与当前房间集合一致。
   *
   * 房间集合变化（切楼层、部门被新建/停用）必须整层重建——玻璃隔断的位置
   * 就是由房间数量与排位算出来的，只改门牌会留下"空壳房间"。
   */
  function ensureCampus(rooms: CampusRoom[] = options.campusRooms ?? []): CampusBuildHandle {
    const key = campusKeyOf(rooms)
    if (campus && key === campusRoomKeys) return campus
    if (campus) {
      scene.remove(campus.root)
      campus.dispose()
      campus = null
    }
    campus = buildCampusFor(rooms)
    campusRoomKeys = key
    campus.root.visible = viewMode === 'overview'
    campus.applyAtmosphere(activePalette)
    campus.setClockAngles(lastClockAngles[0], lastClockAngles[1])
    return campus
  }

  // 初始视图：默认 L2；调用方传 overview 时切总览。
  let viewMode: CampusViewMode = options.viewMode ?? 'department'
  applyFogFor(viewMode)
  if (viewMode === 'overview') {
    ensureCampus()
    room.root.visible = false
    sunBeam.visible = false
    brandLayer.root.visible = false
    camera.position.copy(OVERVIEW_CAMERA_POS)
    controls.target.copy(OVERVIEW_CAMERA_TARGET)
    controls.minDistance = 18
    controls.maxDistance = 120
    controls.minPolarAngle = THREE.MathUtils.degToRad(OVERVIEW_MIN_POLAR_DEG)
    controls.maxPolarAngle = THREE.MathUtils.degToRad(OVERVIEW_MAX_POLAR_DEG)
    controls.update()
  }

  // ---- 工位（可重建）----
  // 铭牌圆点颜色必须先解析成具体色：Canvas2D 不认 var(--...)，直接传会变成
  // 白底白点（任务186/A97 / 6d P1-3①）。
  const dotColorOf = (members: MonitorScreenState[], userId: string): string => {
    const member = members.find((m) => m.userId === userId)
    return member
      ? resolveStatusDotColor(member)
      : resolveCssVarColor('var(--td-text-color-placeholder)')
  }

  let currentMembers = options.members
  let grid: OfficeWorkstationGrid = buildWorkstationGrid({
    members: options.members,
    deptNameOf: options.deptNameOf,
    dotColorOf: (userId) => dotColorOf(options.members, userId),
    skin: options.skin,
    screenSaver: options.screenSaver,
    monitorText: options.monitorText,
    variantOf: (userId) =>
      resolveAvatarVariant(userId, options.skin, options.preferredVariantOf(userId)),
    onPick: options.onPick,
  })
  scene.add(grid.root)

  if (viewMode === 'overview') grid.root.visible = false

  // ---- 拾取（开启全图层命中，确保 OVERLAY_NO_AO_LAYER 门牌/气泡可点） ----
  const raycaster = new THREE.Raycaster()
  raycaster.layers.enableAll()
  const pointer = new THREE.Vector2()
  let pointerDownAt: { x: number; y: number; time: number } | null = null

  interface PickResult {
    userId: string | null
    roomTenantId: number | null
  }

  function pickAt(clientX: number, clientY: number): PickResult {
    const rect = renderer.domElement.getBoundingClientRect()
    if (!rect.width || !rect.height) return { userId: null, roomTenantId: null }
    pointer.x = ((clientX - rect.left) / rect.width) * 2 - 1
    pointer.y = -((clientY - rect.top) / rect.height) * 2 + 1
    raycaster.setFromCamera(pointer, camera)
    const targets: THREE.Object3D[] = []
    if (viewMode === 'overview') {
      if (campus) targets.push(campus.root)
    } else {
      targets.push(grid.root)
    }
    const hits = raycaster.intersectObjects(targets, true)
    for (const hit of hits) {
      const userId = hit.object.userData?.userId
      if (typeof userId === 'string' && userId) return { userId, roomTenantId: null }
      const roomTenantId = hit.object.userData?.roomTenantId
      if (typeof roomTenantId === 'number' && roomTenantId) {
        return { userId: null, roomTenantId }
      }
    }
    return { userId: null, roomTenantId: null }
  }

  /** 悬停反馈：L1 点亮房间外框，L2 点亮员工工位脚底模拟人生光圈。 */
  let hoveredRoom = 0
  let hoveredUser = ''
  function updateHover(clientX: number, clientY: number) {
    const picked = pickAt(clientX, clientY)
    if (viewMode === 'overview') {
      if (hoveredUser) {
        hoveredUser = ''
        grid.setHoveredUser?.(null)
      }
      if (!campus) return
      const next = picked.roomTenantId ?? 0
      if (next === hoveredRoom) return
      hoveredRoom = next
      campus.setActiveRoom(next)
      renderer.domElement.style.cursor = next ? 'pointer' : 'default'
      return
    }
    if (hoveredRoom && campus) {
      hoveredRoom = 0
      campus.setActiveRoom(0)
    }
    const nextUser = picked.userId ?? ''
    if (nextUser === hoveredUser) return
    hoveredUser = nextUser
    grid.setHoveredUser?.(nextUser || null)
    renderer.domElement.style.cursor = nextUser ? 'pointer' : 'default'
  }

  function onPointerDown(event: PointerEvent) {
    pointerDownAt = { x: event.clientX, y: event.clientY, time: performance.now() }
  }

  function onPointerUp(event: PointerEvent) {
    const start = pointerDownAt
    pointerDownAt = null
    if (!start) return
    // 拖拽旋转后松手不该被当成点击：位移超过 6px 或按住超过 450ms 都忽略。
    const moved = Math.hypot(event.clientX - start.x, event.clientY - start.y)
    if (moved > 6 || performance.now() - start.time > 450) return
    const picked = pickAt(event.clientX, event.clientY)
    if (picked.userId) options.onPick(picked.userId)
    else if (picked.roomTenantId) options.onPickRoom?.(picked.roomTenantId)
  }

  function onPointerMove(event: PointerEvent) {
    updateHover(event.clientX, event.clientY)
  }

  renderer.domElement.addEventListener('pointerdown', onPointerDown)
  renderer.domElement.addEventListener('pointerup', onPointerUp)
  renderer.domElement.addEventListener('pointermove', onPointerMove)

  // ---- 流光信标 ----
  interface ActiveBeacon {
    group: THREE.Group
    core: THREE.Mesh
    from: THREE.Vector3
    to: THREE.Vector3
    startedAt: number
    duration: number
  }
  const activeBeacons: ActiveBeacon[] = []
  const beaconGeometry = new THREE.SphereGeometry(0.12, 10, 8)
  const trailGeometry = new THREE.CapsuleGeometry(0.05, 0.9, 3, 6)
  // 共享几何集合：disposeBeaconObjects 只释放独享材质，绝不碰这两个。
  const sharedGeometries: ReadonlySet<{ dispose: () => void }> = new Set([
    beaconGeometry,
    trailGeometry,
  ])
  const beaconBaseMaterial = new THREE.MeshBasicMaterial({
    color: '#2d8cf0',
    transparent: true,
    opacity: 0.95,
  })
  const trailBaseMaterial = new THREE.MeshBasicMaterial({
    color: '#8ed6ff',
    transparent: true,
    opacity: 0.5,
  })

  function playBeacon(beacon: OfficeDirectiveBeacon) {
    const slot = grid.slots.find((s) => s.userId === beacon.targetUserId)
    if (!slot) return
    const from = new THREE.Vector3(0, 9.4, 7.4)
    const to = slot.center.clone().add(new THREE.Vector3(0, 0.55, 0))
    const group = new THREE.Group()
    const coreMaterial = beaconBaseMaterial.clone()
    const trailMaterial = trailBaseMaterial.clone()
    // 翻绿的回执用绿色信标，避免用户以为"又来一条新指令"。
    if (beacon.kind === 'acknowledged') {
      coreMaterial.color.set('#2bb673')
      trailMaterial.color.set('#8ff0bb')
    }
    const core = new THREE.Mesh(beaconGeometry, coreMaterial)
    group.add(core)
    const trail = new THREE.Mesh(trailGeometry, trailMaterial)
    trail.position.set(0, 0.42, 0)
    group.add(trail)
    group.position.copy(from)
    scene.add(group)
    activeBeacons.push({
      group,
      core,
      from,
      to,
      startedAt: performance.now(),
      duration: beacon.kind === 'acknowledged' ? 900 : 1200,
    })
    // 绿色回执同时闪一下该工位铭牌，避免远处看不清流光落点。
    if (beacon.kind === 'acknowledged') {
      slot.acknowledgedUntil = performance.now() + 2200
    }
  }

  function stepBeacons(now: number) {
    for (let i = activeBeacons.length - 1; i >= 0; i -= 1) {
      const beacon = activeBeacons[i] as ActiveBeacon
      const t = Math.min(1, (now - beacon.startedAt) / beacon.duration)
      // 二次缓入缓出：起飞慢、中段快、落地轻。
      const eased = t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2
      beacon.group.position.lerpVectors(beacon.from, beacon.to, eased)
      // 抛物线弧顶：中段抬高，像"飞行轨迹"而不是直线平移。
      beacon.group.position.y += Math.sin(Math.PI * t) * 1.6
      const opacity = t < 0.85 ? 1 : 1 - (t - 0.85) / 0.15
      ;(beacon.core.material as THREE.MeshBasicMaterial).opacity = opacity
      if (t >= 1) {
        scene.remove(beacon.group)
        // 任务186/A97（6d P1-3②）：只释放独享材质，共享几何留给场景 dispose()。
        const drawables = beacon.group.children.map((child) => ({
          geometry: (child as THREE.Mesh).geometry,
          material: (child as THREE.Mesh).material as THREE.Material | null,
        }))
        disposeBeaconObjects(drawables, sharedGeometries)
        activeBeacons.splice(i, 1)
      }
    }
  }

  // ---- 相机飞行 ----
  interface CameraFlight {
    fromPos: THREE.Vector3
    toPos: THREE.Vector3
    fromTarget: THREE.Vector3
    toTarget: THREE.Vector3
    startedAt: number
    duration: number
    /** 落地后应用的视图模式与轨道参数。 */
    applyOnArrive?: () => void
  }
  let flight: CameraFlight | null = null

  function flyTo(
    toPos: THREE.Vector3,
    toTarget: THREE.Vector3,
    duration: number,
    applyOnArrive?: () => void,
  ) {
    flight = {
      fromPos: camera.position.clone(),
      toPos,
      fromTarget: controls.target.clone(),
      toTarget,
      startedAt: performance.now(),
      duration,
      applyOnArrive,
    }
  }

  function focusMember(userId: string | null) {
    if (viewMode !== 'department') return
    if (!userId) {
      flyTo(CAMERA_HOME.clone(), CAMERA_TARGET.clone(), 750)
      return
    }
    const slot = grid.slots.find((s) => s.userId === userId)
    if (!slot) return
    // 目标机位：站在该工位前上方，保持俯视角度，让屏幕与铭牌都在画面里。
    const toPos = slot.center.clone().add(new THREE.Vector3(0, 3.4, 4.6))
    flyTo(toPos, slot.center.clone(), 820)
    // 高亮该工位外框（查找员工定位的视觉锚点）。
    for (const s of grid.slots) s.highlight.visible = s.userId === userId
  }

  function stepFlight(now: number) {
    if (!flight) return
    const t = Math.min(1, (now - flight.startedAt) / flight.duration)
    // easeInOutCubic：起步与落地都柔和。
    const eased = t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2
    camera.position.lerpVectors(flight.fromPos, flight.toPos, eased)
    controls.target.lerpVectors(flight.fromTarget, flight.toTarget, eased)
    controls.update()
    if (t >= 1) {
      const arrive = flight.applyOnArrive
      flight = null
      arrive?.()
    }
  }

  /**
   * 任务195/A106（8-DEF-4）：按当前楼层全部房间的真实世界包围盒与实际可视画布尺寸
   * （扣除顶部 HUD 与底部对话栏安全留白、自适应右侧助手栏挤压后的宽高比）计算 L1 总览机位，
   * 确保 1440×900 与 1280×720 下 1F 全部 3 房间与门牌完整入镜、零裁切。
   */
  function computeOverviewCameraPose(campusRoot: THREE.Object3D): {
    pos: THREE.Vector3
    target: THREE.Vector3
    dist: number
  } {
    const width = Math.max(container.clientWidth || 1, 1)
    const height = Math.max(container.clientHeight || 1, 1)
    const aspect = Math.max(width / height, 0.5)

    campusRoot.updateWorldMatrix(true, true)
    const box = new THREE.Box3().setFromObject(campusRoot)
    if (box.isEmpty()) {
      return {
        pos: OVERVIEW_CAMERA_POS.clone(),
        target: OVERVIEW_CAMERA_TARGET.clone(),
        dist: OVERVIEW_CAMERA_POS.distanceTo(OVERVIEW_CAMERA_TARGET),
      }
    }

    // 预留门牌 Sprite 悬浮在房间前沿上方（Sprite 不完全计入 Box3 顶边）及悬停描边余量。
    box.expandByVector(new THREE.Vector3(1.6, 2.2, 1.4))
    const center = new THREE.Vector3()
    box.getCenter(center)

    // 52° 斜俯视视线方向（相机位于 +Y/+Z 朝向中心）
    const elevRad = THREE.MathUtils.degToRad(52)
    const viewDir = new THREE.Vector3(0, Math.sin(elevRad), Math.cos(elevRad)).normalize()
    const camRight = new THREE.Vector3(1, 0, 0)
    const camUp = new THREE.Vector3().crossVectors(viewDir, camRight).normalize()

    let maxRight = 0
    let maxUp = 0
    let maxForward = 0
    const corner = new THREE.Vector3()
    for (const x of [box.min.x, box.max.x]) {
      for (const y of [box.min.y, box.max.y]) {
        for (const z of [box.min.z, box.max.z]) {
          corner.set(x - center.x, y - center.y, z - center.z)
          maxRight = Math.max(maxRight, Math.abs(corner.dot(camRight)))
          maxUp = Math.max(maxUp, Math.abs(corner.dot(camUp)))
          maxForward = Math.max(maxForward, Math.abs(corner.dot(viewDir)))
        }
      }
    }

    // 扣除顶部 HUD（左上计数+芯片/右上工具栏）与底部对话栏所占像素，确保 3 房间落在净可视区中央。
    const topInset = Math.min(height * 0.24, 136)
    const bottomInset = Math.min(height * 0.14, 84)
    const usableVFrac = Math.max(0.46, (height - topInset - bottomInset) / height) * 0.9
    const usableHFrac = 0.86

    const tanHalfV = Math.tan(THREE.MathUtils.degToRad(camera.fov / 2))
    const tanHalfH = tanHalfV * aspect
    const distV = maxUp / (tanHalfV * usableVFrac) + maxForward
    const distH = maxRight / (tanHalfH * usableHFrac) + maxForward
    const dist = Math.max(distV, distH, 36)

    // topInset > bottomInset：将目标点沿 +camUp 微调，使画面投影整体下沉居中于 HUD 与底栏之间。
    const verticalBias = ((topInset - bottomInset) / height) * dist * tanHalfV
    const target = center.clone().addScaledVector(camUp, verticalBias)
    const pos = target.clone().addScaledVector(viewDir, dist)
    return { pos, target, dist }
  }

  // ---- 尺寸 ----
  let sceneReady = false
  let disposed = false
  function resize() {
    const width = container.clientWidth || 1
    const height = container.clientHeight || 1
    camera.aspect = width / height
    camera.updateProjectionMatrix()
    const pixelRatio = Math.min(window.devicePixelRatio || 1, 2)
    renderer.setPixelRatio(pixelRatio)
    renderer.setSize(width, height, false)
    lighting.setSize(width, height, pixelRatio)
    // 总览态视口变化（如 1440×900 ↔ 1280×720 或右侧助手栏展开/收起）实时重算自适应取景。
    if (viewMode === 'overview' && campus && !flight) {
      const pose = computeOverviewCameraPose(campus.framingNode)
      camera.position.copy(pose.pos)
      controls.target.copy(pose.target)
      applyOverviewControls(pose.dist)
      applyFogFor('overview', pose.dist)
      controls.update()
    }
    // setSize 会清空 HTML5 canvas 缓冲区；暂停态或切分辨率后立刻补绘一帧，根除空白灰屏。
    if (sceneReady && !disposed) {
      lighting.render()
    }
  }
  sceneReady = true
  resize()
  const resizeObserver = new ResizeObserver(() => resize())
  resizeObserver.observe(container)

  // ---- 渲染循环 ----
  let rafId = 0
  // 任务193/A104：全屏打开重型管理页时暂停渲染帧循环。
  // RAF 链保持不动（避免重建与状态重活），只跳过动画与绘制开销。
  // 暂停语义抽在 officeSceneFrameGate 里，便于在 Node 中断言。
  const frameGate = createFrameGate()
  let pendingSnapshotRender = false
  function scheduleImmediateRender() {
    if (pendingSnapshotRender || disposed) return
    pendingSnapshotRender = true
    queueMicrotask(() => {
      pendingSnapshotRender = false
      // 单次静态快照补帧（资产落盘或显式切场）：不转动 60fps 帧循环，但保证暂停态/后台窗口画面即时同步。
      if (sceneReady && !disposed) {
        lighting.render()
      }
    })
  }
  const unsubscribeAssets = subscribeClayAssetReady(() => {
    scheduleImmediateRender()
  })
  const onControlsChange = () => {
    if (frameGate.isPaused()) scheduleImmediateRender()
  }
  controls.addEventListener('change', onControlsChange)
  let lastSaverTick = performance.now()
  const clock = new THREE.Clock()

  function frame() {
    if (disposed) return
    rafId = requestAnimationFrame(frame)
    const gate = frameGate.beginFrame()
    if (!gate.render) {
      // 暂停：吃掉这段时间，恢复时 elapsed 不会突然跳到几十秒。
      // 恢复后的第一帧同理，只重置基准。
      clock.getDelta()
      return
    }
    const delta = clock.getDelta()
    const elapsed = clock.elapsedTime
    const now = performance.now()

    stepFlight(now)
    controls.update()
    weatherLayer.animate(elapsed, delta)
    if (viewMode === 'department') {
      grid.animate(elapsed)
      if (!activePalette.isNightLike) {
        ;(sunBeam.userData.animate as ((t: number) => void) | undefined)?.(elapsed)
      }
    } else if (campus) {
      campus.animate(elapsed)
    }
    stepBeacons(now)

    // 空闲屏保的低频节拍：每 1s 调一次各屏幕的 tick()，
    // 内部再按 IDLE_SAVER_TICK_MS 自己决定是否重绘（工作中的屏幕永远不重绘）。
    if (now - lastSaverTick > 1000) {
      lastSaverTick = now
      for (const screen of grid.screens) screen.tick(now)
    }

    // 已反馈的绿色脉冲到点后回落，避免铭牌长期停在绿色。
    let restored = false
    for (const slot of grid.slots) {
      if (slot.acknowledgedUntil && now > slot.acknowledgedUntil) {
        slot.acknowledgedUntil = 0
        restored = true
      }
    }
    if (restored) {
      for (const slot of grid.slots) {
        if (!slot.acknowledgedUntil) {
          const member = currentMembers.find((m) => m.userId === slot.userId)
          if (member) {
            setSlotNameplateColor(slot, nameplateContentOf(member))
          }
        }
      }
    }

    lighting.render()
  }
  rafId = requestAnimationFrame(frame)

  /** 进入/退出总览时的相机与轨道参数切换（飞行落地后执行）。 */
  function applyOverviewControls(overviewDist = 56) {
    controls.minDistance = 18
    controls.maxDistance = Math.max(120, overviewDist * 2.2)
    controls.minPolarAngle = THREE.MathUtils.degToRad(OVERVIEW_MIN_POLAR_DEG)
    controls.maxPolarAngle = THREE.MathUtils.degToRad(OVERVIEW_MAX_POLAR_DEG)
  }

  function applyDepartmentControls() {
    controls.minDistance = 7
    controls.maxDistance = 26
    controls.minPolarAngle = THREE.MathUtils.degToRad(MIN_POLAR_DEG)
    controls.maxPolarAngle = THREE.MathUtils.degToRad(MAX_POLAR_DEG)
  }

  /** 铭牌内容（任务187/A98）：姓名 + 岗位双行、岗位色条、AI 角标、离线态。 */
  function nameplateContentOf(member: MonitorScreenState): NameplateContent {
    const isAI = (member.seatKind ?? 'human') !== 'human'
    return {
      name: member.userName,
      subtitle: member.jobTitle || options.deptNameOf(member.userId),
      dotColor: dotColorOf(currentMembers, member.userId),
      categoryColor: JOB_CATEGORY_COLORS[normalizeJobCategory(member.jobCategory)],
      aiSeat: isAI,
      offline: member.onlineState === 'offline',
    }
  }

  function rebuildGrid(next: RebuildOptions) {
    scene.remove(grid.root)
    grid.dispose()
    currentMembers = next.members
    grid = buildWorkstationGrid({
      members: next.members,
      deptNameOf: next.deptNameOf ?? options.deptNameOf,
      dotColorOf: (userId) => dotColorOf(next.members, userId),
      skin: next.skin,
      screenSaver: options.screenSaver,
      monitorText: options.monitorText,
      variantOf: (userId) =>
        resolveAvatarVariant(userId, next.skin, options.preferredVariantOf(userId)),
      onPick: options.onPick,
    })
    grid.root.visible = viewMode === 'department'
    scene.add(grid.root)
    // 重建后清掉飞行，避免指向已销毁对象。
    flight = null
  }

  // ---- 对外句柄 ----
  return {
    get viewMode() {
      return viewMode
    },
    /**
     * 暂停/恢复渲染帧循环（任务193/A104）。
     *
     * 全屏管理页打开时暂停：办公室被遮住，继续渲染纯属浪费；同时避免
     * 后台 WebGL 在用户看不见时争 GPU。恢复时重置时钟基准，防动画瞬移。
     */
    setPaused(next: boolean) {
      if (frameGate.isPaused() === next) return
      if (next && flight) {
        camera.position.copy(flight.toPos)
        controls.target.copy(flight.toTarget)
        const arrive = flight.applyOnArrive
        flight = null
        arrive?.()
        controls.update()
      }
      frameGate.setPaused(next)
      if (!next) {
        lastSaverTick = performance.now()
        clock.getDelta()
        scheduleImmediateRender()
      }
    },
    setAtmosphere(palette: AtmosphereLightPalette) {
      activePalette = palette
      scene.background = new THREE.Color(palette.bgHex)
      renderer.toneMappingExposure = palette.exposure
      applyFogFor(viewMode, lastOverviewDist)
      room.applyAtmosphere(palette)
      campus?.applyAtmosphere(palette)
      lighting.applyAtmosphere(palette, viewMode)
      sunBeam.visible = viewMode === 'department' && !palette.isNightLike && palette.weather === 'clear'
      weatherLayer.setWeather(palette.weather, viewMode)
      scheduleImmediateRender()
    },
    setClockAngles(hourRad: number, minuteRad: number) {
      lastClockAngles = [hourRad, minuteRad]
      campus?.setClockAngles(hourRad, minuteRad)
      scheduleImmediateRender()
    },
    setBlueprintMode(enabled: boolean) {
      blueprintMode = enabled
      weatherLayer.setBlueprintMode(enabled, viewMode)
      scheduleImmediateRender()
    },
    setDepartmentTheme(zoneColor: string, zoneStyle: CampusZoneStyle) {
      room.setDepartmentTheme(zoneColor, zoneStyle)
      scheduleImmediateRender()
    },
    setBrand(
      brand: OfficeBrandInput | null,
      logoBitmap?: (CanvasImageSource & { width: number; height: number }) | null,
    ) {
      const next = buildOfficeBrandLayer({
        brand: brand ?? {},
        logoBitmap: logoBitmap ?? null,
        wallWidth: BRAND_WALL_WIDTH,
        wallHeight: BRAND_WALL_HEIGHT,
        wallCenterY: BRAND_WALL_CENTER_Y,
        wallZ: -(room.size.depth / 2) + 0.18,
        doorPosition: { x: -(room.size.width / 2) + 0.25, y: 1.55, z: -1.25 },
      })
      const wasVisible = brandLayer?.root.visible ?? true
      if (brandLayer) {
        scene.remove(brandLayer.root)
        brandLayer.dispose()
      }
      brandLayer = next
      brandLayer.root.visible = wasVisible && viewMode === 'department'
      scene.add(brandLayer.root)
    },
    rebuild(next: RebuildOptions) {
      rebuildGrid(next)
    },
    updateMember(member: MonitorScreenState) {
      const slot: OfficeSlot | undefined = grid.slots.find((s) => s.userId === member.userId)
      if (!slot) return
      // 就地替换成员快照，后续绿色脉冲回落要用最新数据。
      currentMembers = currentMembers.map((m) => (m.userId === member.userId ? member : m))
      slot.screen.refresh(member)
      // 任务186/187 复核返工 P2-1①：SSE 把 online_state 在 idle ↔ offline 翻时，
      // 离线姿态（半透明离席 + 转椅 22°）必须跟着切换/复原。旧实现只在建场时
      // 应用一次，人一上线椅子仍歪着、人一离线却还端坐着。
      slot.setOffline(member.onlineState === 'offline')
      const isActive = member.status !== 'idle' && member.status !== 'error'
      slot.working = isActive
      slot.setAIExecuting?.(isActive)
      setSlotNameplateColor(
        slot,
        {
          ...nameplateContentOf(member),
          dotColor: slot.acknowledgedUntil
            ? resolveCssVarColor('var(--td-success-color)')
            : dotColorOf(currentMembers, member.userId),
          acknowledged: !!slot.acknowledgedUntil,
        },
        member,
      )
    },
    setScreenSaver(style: ScreenSaverStyle) {
      options.screenSaver = style
      applyScreenSaverStyle(grid.screens, style)
    },
    setMonitorText(text: MonitorTextProvider) {
      options.monitorText = text
      applyMonitorText(grid.screens, text)
    },
    focusMember,
    resetCamera() {
      for (const s of grid.slots) s.highlight.visible = false
      if (viewMode === 'overview' && campus) {
        const pose = computeOverviewCameraPose(campus.framingNode)
        flyTo(pose.pos, pose.target, 620, () => applyOverviewControls(pose.dist))
        return
      }
      flyTo(CAMERA_HOME.clone(), CAMERA_TARGET.clone(), 620, applyDepartmentControls)
    },
    playBeacon,
    resize,
    showOverview(rooms: CampusRoom[], floorNo: number) {
      const next = ensureCampus(rooms)
      // 房间集合没变时只更新徽标（人数/工作中/AI 计数变化不该重建整层）。
      for (const target of rooms) next.updateRoom(target)
      options.floorNo = floorNo
      grid.root.visible = false
      room.root.visible = false
      sunBeam.visible = false
      if (brandLayer) brandLayer.root.visible = false
      next.root.visible = true
      viewMode = 'overview'
      weatherLayer.setWeather(activePalette.weather, 'overview')
      weatherLayer.setBlueprintMode(blueprintMode, 'overview')
      lighting.applyAtmosphere(activePalette, 'overview')
      const pose = computeOverviewCameraPose(next.framingNode)
      applyFogFor('overview', pose.dist)
      applyOverviewControls(pose.dist)
      flight = null
      if (frameGate.isPaused()) {
        camera.position.copy(pose.pos)
        controls.target.copy(pose.target)
        controls.update()
        lighting.render()
        return
      }
      camera.position.copy(pose.target).lerp(pose.pos, 0.88)
      controls.target.copy(pose.target)
      controls.update()
      flyTo(pose.pos, pose.target, 520, () => applyOverviewControls(pose.dist))
      lighting.render()
    },
    showDepartment(members: MonitorScreenState[], skin: AvatarSkin) {
      const wasOverview = viewMode === 'overview'
      rebuildGrid({ members, skin })
      if (campus) campus.root.visible = false
      room.root.visible = true
      sunBeam.visible = !activePalette.isNightLike && activePalette.weather === 'clear'
      if (brandLayer) brandLayer.root.visible = true
      grid.root.visible = true
      viewMode = 'department'
      weatherLayer.setWeather(activePalette.weather, 'department')
      weatherLayer.setBlueprintMode(blueprintMode, 'department')
      lighting.applyAtmosphere(activePalette, 'department')
      applyFogFor('department')
      applyDepartmentControls()
      flight = null
      if (frameGate.isPaused()) {
        camera.position.copy(CAMERA_HOME)
        controls.target.copy(CAMERA_TARGET)
        controls.update()
        lighting.render()
        return
      }
      // 从 L1 园区（54m 远）下钻时，先落到 L2 雾距以内的近景俯视切入位再柔滑推近，
      // 彻底避免首帧穿过 28–52m 雾墙发白或低帧率环境下停留在远端雾区。
      if (wasOverview || camera.position.distanceTo(CAMERA_TARGET) > 24) {
        const entryPos = CAMERA_TARGET.clone().lerp(CAMERA_HOME, 1.2)
        camera.position.copy(entryPos)
        controls.target.copy(CAMERA_TARGET)
        controls.update()
      }
      flyTo(CAMERA_HOME.clone(), CAMERA_TARGET.clone(), 520, applyDepartmentControls)
      lighting.render()
    },
    updateCampusRoom(target: CampusRoom) {
      campus?.updateRoom(target)
    },
    dispose() {
      disposed = true
      unsubscribeAssets()
      controls.removeEventListener('change', onControlsChange)
      cancelAnimationFrame(rafId)
      resizeObserver.disconnect()
      renderer.domElement.removeEventListener('pointerdown', onPointerDown)
      renderer.domElement.removeEventListener('pointerup', onPointerUp)
      renderer.domElement.removeEventListener('pointermove', onPointerMove)
      controls.dispose()
      grid.dispose()
      room.dispose()
      campus?.dispose()
      weatherLayer.dispose()
      lighting.dispose()
      brandLayer?.dispose()
      brandLayer = null
      // 岗位道具的共享几何/材质与整场景同寿命，在此统一释放。
      disposeOfficeJobProps()
      // 阳光条纹的几何/材质由 userData.dispose 单独持有。
      ;(sunBeam.userData.dispose as (() => void) | undefined)?.()
      for (const beacon of activeBeacons) {
        scene.remove(beacon.group)
        const drawables = beacon.group.children.map((child) => ({
          geometry: (child as THREE.Mesh).geometry,
          material: (child as THREE.Mesh).material as THREE.Material | null,
        }))
        disposeBeaconObjects(drawables, new Set())
      }
      activeBeacons.length = 0
      beaconGeometry.dispose()
      beaconBaseMaterial.dispose()
      trailGeometry.dispose()
      trailBaseMaterial.dispose()
      renderer.dispose()
      // 强制释放 GPU context：不这么做，反复进出页面会撞浏览器的 context 上限。
      renderer.forceContextLoss()
      if (renderer.domElement.parentNode === container) {
        container.removeChild(renderer.domElement)
      }
      scene.clear()
    },
  }
}

/** 铭牌圆点色：先定气质，再解析为具体色值（绝不把 var() 交给 Canvas2D）。 */
function resolveStatusDotColor(member: MonitorScreenState): string {
  if (member.onlineState === 'offline') {
    return resolveCssVarColor('var(--td-text-color-placeholder)')
  }
  return resolveCssVarColor(toneColorToken(statusTone(member)))
}
