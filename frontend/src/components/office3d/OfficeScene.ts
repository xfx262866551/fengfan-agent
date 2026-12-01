/**
 * 任务182/183：3D 办公室场景编排（相机、控制器、拾取、聚焦、流光信标）。
 *
 * 这一层把三块东西缝在一起：
 *   OfficeRoomBuilder（房间与光） + OfficeWorkstationGrid（工位与屏幕）
 *   + 相机/交互。
 *
 * 相机按参考图定：约 50° 俯角、略微偏右的斜俯视，看向房间中心。
 * OrbitControls 限制俯仰角在 25°–72°（防止钻到地板下面或变成纯正俯视），
 * 并关掉平移以保持构图 —— 但「查找员工」会临时 lerp 相机做平滑飞行。
 *
 * 生命周期硬约束：dispose() 必须把 renderer / 控件 / 几何 / 纹理 / RAF 全停掉。
 * 反复进出 /platform/office 而不释放，会稳定泄漏 WebGL context
 * （浏览器上限约 16 个，之后新 canvas 直接创建失败）。
 */
import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'

import { buildOfficeRoom, createSunBeam } from './OfficeRoomBuilder'
import {
  buildWorkstationGrid,
  setSlotNameplateColor,
  type OfficeSlot,
  type OfficeWorkstationGrid,
} from './OfficeWorkstationGrid'
import type { MonitorScreenState, MonitorTextProvider } from './MonitorScreenRenderer'
import { applyScreenSaverStyle } from './MonitorScreenRenderer'
import {
  resolveAvatarVariant,
  statusTone,
  toneColorToken,
  type AvatarSkin,
  type OfficeViewMode,
  type ScreenSaverStyle,
} from './officeSceneModel'
import type { OfficeDirectiveBeacon } from '@/stores/officeCollaboration'

/**
 * 相机初始机位。
 *
 * 对标参考图的关键参数是**俯角约 52°** 且**距离足够近**——工位要铺满画面，
 * 而不是缩在中间一小条。fov 收到 40° 让透视更"紧"，接近参考图的紧凑构图。
 */
const CAMERA_HOME = new THREE.Vector3(0.3, 13.2, 9.4)
const CAMERA_TARGET = new THREE.Vector3(0, 0.2, 1.6)
/** 俯仰角限制（度）。上限压到 66°：再高就变成俯视平面图，失去参考图的室内感。 */
const MIN_POLAR_DEG = 30
const MAX_POLAR_DEG = 66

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
  /** 点击拾取回调。 */
  onPick: (userId: string) => void
  /** 造型解析（含偏好覆盖）。 */
  preferredVariantOf: (userId: string) => string | undefined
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
  /** 播一条流光信标。 */
  playBeacon: (beacon: OfficeDirectiveBeacon) => void
  /** 渲染尺寸变化（窗口/容器 resize）。 */
  resize: () => void
  /** 当前是否已就绪。 */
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
  // 背景用极浅的冷白：参考图窗外透进来的天光，不是暗色科幻。
  scene.background = new THREE.Color('#eef2f5')
  // 轻雾：让远处（窗与墙）柔和一点，制造参考图那种日照泛白感。
  scene.fog = new THREE.Fog('#eef2f5', 26, 46)

  // 40° 竖直视野：比默认 50° 更"长焦"，工位在画面里更大、透视变形更小，
  // 与参考图那种略带压缩感的俯视构图一致。
  const camera = new THREE.PerspectiveCamera(40, 1, 0.1, 200)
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
  // 参考图是高调（high-key）明亮室内，ACES 会把浅灰地毯压暗，所以用默认色调映射。
  renderer.toneMapping = THREE.NoToneMapping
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

  // ---- 房间 ----
  const room = buildOfficeRoom()
  scene.add(room.root)
  const sunBeam = createSunBeam()
  scene.add(sunBeam)

  // ---- 工位（可重建）----
  let grid: OfficeWorkstationGrid = buildWorkstationGrid({
    members: options.members,
    deptNameOf: options.deptNameOf,
    dotColorOf: (userId) => {
      const member = options.members.find((m) => m.userId === userId)
      return member ? toneColorToken(statusTone(member)) : 'var(--td-text-color-placeholder)'
    },
    skin: options.skin,
    screenSaver: options.screenSaver,
    monitorText: options.monitorText,
    variantOf: (userId) =>
      resolveAvatarVariant(userId, options.skin, options.preferredVariantOf(userId)),
    onPick: options.onPick,
  })
  scene.add(grid.root)

  // ---- 拾取 ----
  const raycaster = new THREE.Raycaster()
  const pointer = new THREE.Vector2()
  let pointerDownAt: { x: number; y: number; time: number } | null = null

  function pickAt(clientX: number, clientY: number): string | null {
    const rect = renderer.domElement.getBoundingClientRect()
    if (!rect.width || !rect.height) return null
    pointer.x = ((clientX - rect.left) / rect.width) * 2 - 1
    pointer.y = -((clientY - rect.top) / rect.height) * 2 + 1
    raycaster.setFromCamera(pointer, camera)
    const hits = raycaster.intersectObjects(scene.children, true)
    for (const hit of hits) {
      const userId = hit.object.userData?.userId
      if (typeof userId === 'string' && userId) return userId
    }
    return null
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
    const userId = pickAt(event.clientX, event.clientY)
    if (userId) options.onPick(userId)
  }

  renderer.domElement.addEventListener('pointerdown', onPointerDown)
  renderer.domElement.addEventListener('pointerup', onPointerUp)

  // ---- 流光信标 ----
  interface ActiveBeacon {
    mesh: THREE.Mesh
    from: THREE.Vector3
    to: THREE.Vector3
    startedAt: number
    duration: number
  }
  const activeBeacons: ActiveBeacon[] = []
  const beaconGeometry = new THREE.SphereGeometry(0.12, 10, 8)
  const beaconMaterial = new THREE.MeshBasicMaterial({
    color: '#2d8cf0',
    transparent: true,
    opacity: 0.95,
  })
  // 拖尾：一条细长的胶囊挂在信标后面，看过去像"流光"。
  const trailGeometry = new THREE.CapsuleGeometry(0.05, 0.9, 3, 6)
  const trailMaterial = new THREE.MeshBasicMaterial({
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
    const core = new THREE.Mesh(beaconGeometry, beaconMaterial.clone())
    group.add(core)
    const trail = new THREE.Mesh(trailGeometry, trailMaterial.clone())
    trail.position.set(0, 0.42, 0)
    group.add(trail)
    // 翻绿的回执用绿色信标，避免用户以为"又来一条新指令"。
    if (beacon.kind === 'acknowledged') {
      ;(core.material as THREE.MeshBasicMaterial).color.set('#2bb673')
      ;(trail.material as THREE.MeshBasicMaterial).color.set('#8ff0bb')
    }
    group.position.copy(from)
    scene.add(group)
    activeBeacons.push({
      mesh: core,
      from,
      to,
      startedAt: performance.now(),
      duration: beacon.kind === 'acknowledged' ? 900 : 1200,
    })
    // 用 userData 挂 group 与 trail，方便 dispose 时一起摘掉。
    core.userData.group = group
  }

  function stepBeacons(now: number) {
    for (let i = activeBeacons.length - 1; i >= 0; i -= 1) {
      const beacon = activeBeacons[i] as ActiveBeacon
      const t = Math.min(1, (now - beacon.startedAt) / beacon.duration)
      // 二次缓入缓出：起飞慢、中段快、落地轻。
      const eased = t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2
      const group = beacon.mesh.userData.group as THREE.Group
      group.position.lerpVectors(beacon.from, beacon.to, eased)
      // 抛物线弧顶：中段抬高，像"飞行轨迹"而不是直线平移。
      group.position.y += Math.sin(Math.PI * t) * 1.6
      const opacity = t < 0.85 ? 1 : 1 - (t - 0.85) / 0.15
      ;(beacon.mesh.material as THREE.MeshBasicMaterial).opacity = opacity
      if (t >= 1) {
        scene.remove(group)
        ;(beacon.mesh.material as THREE.MeshBasicMaterial).dispose()
        group.children.forEach((child) => {
          if (child !== beacon.mesh) {
            ;(child as THREE.Mesh).geometry?.dispose?.()
            ;((child as THREE.Mesh).material as THREE.Material)?.dispose?.()
          }
        })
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
  }
  let flight: CameraFlight | null = null

  function focusMember(userId: string | null) {
    if (!userId) {
      flight = {
        fromPos: camera.position.clone(),
        toPos: CAMERA_HOME.clone(),
        fromTarget: controls.target.clone(),
        toTarget: CAMERA_TARGET.clone(),
        startedAt: performance.now(),
        duration: 750,
      }
      return
    }
    const slot = grid.slots.find((s) => s.userId === userId)
    if (!slot) return
    // 目标机位：站在该工位前上方，保持俯视角度，让屏幕与铭牌都在画面里。
    const toPos = slot.center.clone().add(new THREE.Vector3(0, 3.4, 4.6))
    flight = {
      fromPos: camera.position.clone(),
      toPos,
      fromTarget: controls.target.clone(),
      toTarget: slot.center.clone(),
      startedAt: performance.now(),
      duration: 820,
    }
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
    if (t >= 1) flight = null
  }

  // ---- 尺寸 ----
  function resize() {
    const width = container.clientWidth || 1
    const height = container.clientHeight || 1
    camera.aspect = width / height
    camera.updateProjectionMatrix()
    renderer.setSize(width, height, false)
  }
  resize()
  const resizeObserver = new ResizeObserver(() => resize())
  resizeObserver.observe(container)

  // ---- 渲染循环 ----
  let rafId = 0
  let disposed = false
  let lastSaverTick = performance.now()
  const clock = new THREE.Clock()

  function frame() {
    if (disposed) return
    rafId = requestAnimationFrame(frame)
    const elapsed = clock.getElapsedTime()
    const now = performance.now()

    stepFlight(now)
    controls.update()
    grid.animate(elapsed)
    stepBeacons(now)

    // 空闲屏保的低频节拍：每 1s 调一次各屏幕的 tick()，
    // 内部再按 IDLE_SAVER_TICK_MS 自己决定是否重绘（工作中的屏幕永远不重绘）。
    if (now - lastSaverTick > 1000) {
      lastSaverTick = now
      for (const screen of grid.screens) screen.tick(now)
    }

    renderer.render(scene, camera)
  }
  rafId = requestAnimationFrame(frame)

  // ---- 对外句柄 ----
  return {
    rebuild(next: RebuildOptions) {
      scene.remove(grid.root)
      grid.dispose()
      grid = buildWorkstationGrid({
        members: next.members,
        deptNameOf: next.deptNameOf ?? options.deptNameOf,
        dotColorOf: (userId) => {
          const member = next.members.find((m) => m.userId === userId)
          return member ? toneColorToken(statusTone(member)) : '#9aa4ae'
        },
        skin: next.skin,
        screenSaver: options.screenSaver,
        monitorText: options.monitorText,
        variantOf: (userId) =>
          resolveAvatarVariant(userId, next.skin, options.preferredVariantOf(userId)),
        onPick: options.onPick,
      })
      scene.add(grid.root)
      // 重建后清掉高亮与飞行，避免指向已销毁对象。
      flight = null
    },
    updateMember(member: MonitorScreenState) {
      const slot: OfficeSlot | undefined = grid.slots.find((s) => s.userId === member.userId)
      if (!slot) return
      slot.screen.refresh(member)
      slot.working = member.status !== 'idle' && member.status !== 'error'
      const tone = statusTone(member)
      setSlotNameplateColor(
        slot,
        member.userName,
        options.deptNameOf(member.userId),
        resolveCssVarColor(toneColorToken(tone)),
      )
    },
    setScreenSaver(style: ScreenSaverStyle) {
      options.screenSaver = style
      applyScreenSaverStyle(grid.screens, style)
    },
    focusMember,
    playBeacon,
    resize,
    dispose() {
      disposed = true
      cancelAnimationFrame(rafId)
      resizeObserver.disconnect()
      renderer.domElement.removeEventListener('pointerdown', onPointerDown)
      renderer.domElement.removeEventListener('pointerup', onPointerUp)
      controls.dispose()
      grid.dispose()
      room.dispose()
      // 阳光条纹的几何/材质由 userData.dispose 单独持有。
      ;(sunBeam.userData.dispose as (() => void) | undefined)?.()
      for (const beacon of activeBeacons) {
        const group = beacon.mesh.userData.group as THREE.Group | undefined
        if (group) scene.remove(group)
        ;(beacon.mesh.material as THREE.Material)?.dispose?.()
      }
      activeBeacons.length = 0
      beaconGeometry.dispose()
      beaconMaterial.dispose()
      trailGeometry.dispose()
      trailMaterial.dispose()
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

/**
 * 把 CSS 变量色值解析成 canvas 可用的具体色。
 *
 * 铭牌是画在 canvas 上的，`var(--td-success-color)` 在 canvas fillStyle 里
 * 会被静默忽略（保留上一次颜色或变黑）。所以这里读真实计算值。
 */
export function resolveCssVarColor(token: string): string {
  if (!token.startsWith('var(')) return token
  if (typeof window === 'undefined' || typeof document === 'undefined') return '#8b96a0'
  const match = token.match(/var\((--[\w-]+)\)/)
  if (!match) return '#8b96a0'
  const name = match[1] as string
  const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  return value || '#8b96a0'
}
