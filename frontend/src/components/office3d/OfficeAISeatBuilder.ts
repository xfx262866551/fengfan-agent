/**
 * 任务187/A98（design D4 第 3 条）：AI 数字员工工位造型 + 离线态视觉。
 *
 * AI 工位：
 *   - 冰蓝全息底座环（`#38bdf8`，Torus + 半透明圆盘，缓慢呼吸旋转）；
 *   - 风格化数字助手/机器人（圆润几何拼装，比人类小人更"非人"，一看就知道是 AI）；
 *   - 微浮呼吸动效（由场景层 animate 驱动）。
 *
 * 离线态（人类员工）：
 *   - 显示器熄屏微光（深灰 + 极低亮度）；
 *   - 铭牌圆点浅灰（由 officeCanvasColor 的 offline 分支保证）；
 *   - 转椅微侧 22° 呈空置感（这里提供椅子的旋转量）。
 *
 * 零外部 .glb：全部 Box / Sphere / Capsule / Torus / Cylinder 组合。
 */
import * as THREE from 'three'

import { loadClayModelClone } from './OfficeAssetLoader'

/** AI 工位主色（冰蓝全息）。 */
export const AI_SEAT_ACCENT = '#38bdf8'

/** 离线态转椅的旋转角（弧度，约 22°）。 */
export const OFFLINE_CHAIR_ROTATION = (22 * Math.PI) / 180

/** AI 工位造型句柄。 */
export interface OfficeAISeatFigure {
  group: THREE.Group
  /** 底座环（供 animate 旋转/呼吸）。 */
  halo: THREE.Mesh
  /** 身体（供 animate 微浮）。 */
  body: THREE.Group
  /** 任务195/A106：切换 AI 执行中流光态（点亮外圈脉冲环与上升能量环）。 */
  setExecuting: (executing: boolean) => void
  /** 注册自带底座转椅的陶土 AI 模型加载完成回调，隐藏该槽位重复椅子。 */
  onIntegratedChairLoaded: (cb: () => void) => void
  animate: (elapsedSeconds: number) => void
  dispose: () => void
}

/**
 * 构建一个 AI 数字员工形象。
 *
 * 造型：冰蓝发光底座环 + 圆润胶囊躯干 + 深色面罩 + 两只发光眼点。
 * 与人类萌宠小人的区别是**轮廓与配色**都很明显（圆顶 + 无耳 + 纯冷色）。
 */
export function buildOfficeAISeatFigure(): OfficeAISeatFigure {
  const group = new THREE.Group()
  group.name = 'ai-seat-figure'
  const disposables: Array<{ dispose: () => void }> = []
  const track = <T extends { dispose: () => void }>(resource: T): T => {
    disposables.push(resource)
    return resource
  }

  // ---- 全息底座环 ----
  const haloMaterial = track(
    new THREE.MeshBasicMaterial({
      color: AI_SEAT_ACCENT,
      transparent: true,
      opacity: 0.62,
      depthWrite: false,
    }),
  )
  const haloRing = track(new THREE.TorusGeometry(0.46, 0.035, 8, 40))
  const halo = new THREE.Mesh(haloRing, haloMaterial)
  halo.rotation.x = Math.PI / 2
  halo.position.y = 0.03
  group.add(halo)

  // 底座圆盘（半透明冰蓝，营造"全息投影面"）
  const discMaterial = track(
    new THREE.MeshBasicMaterial({
      color: AI_SEAT_ACCENT,
      transparent: true,
      opacity: 0.16,
      depthWrite: false,
      side: THREE.DoubleSide,
    }),
  )
  const disc = new THREE.Mesh(track(new THREE.CircleGeometry(0.42, 32)), discMaterial)
  disc.rotation.x = -Math.PI / 2
  disc.position.y = 0.022
  group.add(disc)

  // 任务195/A106：AI 执行流光（外圈冰蓝光环 + 上升扫描能量环），默认静默，执行态亮起。
  const execRingMaterial = track(
    new THREE.MeshBasicMaterial({
      color: '#7dd3fc',
      transparent: true,
      opacity: 0,
      depthWrite: false,
      toneMapped: false,
    }),
  )
  const execRing = new THREE.Mesh(track(new THREE.TorusGeometry(0.58, 0.024, 8, 48)), execRingMaterial)
  execRing.rotation.x = Math.PI / 2
  execRing.position.y = 0.055
  execRing.visible = false
  group.add(execRing)

  const pulseRingMaterial = track(
    new THREE.MeshBasicMaterial({
      color: AI_SEAT_ACCENT,
      transparent: true,
      opacity: 0,
      depthWrite: false,
      toneMapped: false,
    }),
  )
  const pulseRing = new THREE.Mesh(track(new THREE.TorusGeometry(0.48, 0.016, 8, 40)), pulseRingMaterial)
  pulseRing.rotation.x = Math.PI / 2
  pulseRing.position.y = 0.12
  pulseRing.visible = false
  group.add(pulseRing)

  // ---- 数字助手形象 ----
  const body = new THREE.Group()
  body.position.y = 0.5
  const proceduralBody = new THREE.Group()
  proceduralBody.name = 'ai-seat-procedural'
  body.add(proceduralBody)

  const shellMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#dff3fb', roughness: 0.35, metalness: 0.35 }),
  )
  const darkMaterial = track(
    new THREE.MeshStandardMaterial({ color: '#122b3a', roughness: 0.4, metalness: 0.5 }),
  )
  const glowMaterial = track(
    new THREE.MeshBasicMaterial({ color: AI_SEAT_ACCENT, toneMapped: false }),
  )

  // 躯干：圆润胶囊
  const torso = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.2, 0.26, 6, 14)), shellMaterial)
  torso.position.y = 0.3
  torso.castShadow = true
  proceduralBody.add(torso)

  // 头：圆顶 + 深色面罩
  const head = new THREE.Mesh(track(new THREE.SphereGeometry(0.19, 20, 16)), shellMaterial)
  head.position.y = 0.66
  head.castShadow = true
  proceduralBody.add(head)
  const visor = new THREE.Mesh(track(new THREE.SphereGeometry(0.155, 18, 12, 0, Math.PI * 2, 0, Math.PI * 0.55)), darkMaterial)
  visor.position.set(0, 0.67, 0.05)
  visor.rotation.x = Math.PI / 2.1
  proceduralBody.add(visor)

  // 两只发光眼点
  const eyeGeometry = track(new THREE.SphereGeometry(0.028, 10, 8))
  for (const dx of [-0.06, 0.06]) {
    const eye = new THREE.Mesh(eyeGeometry, glowMaterial)
    eye.position.set(dx, 0.69, 0.16)
    proceduralBody.add(eye)
  }

  // 头顶天线 + 发光点
  const antenna = new THREE.Mesh(track(new THREE.CylinderGeometry(0.012, 0.012, 0.16, 8)), darkMaterial)
  antenna.position.y = 0.86
  proceduralBody.add(antenna)
  const antennaTip = new THREE.Mesh(track(new THREE.SphereGeometry(0.03, 10, 8)), glowMaterial)
  antennaTip.position.y = 0.95
  proceduralBody.add(antennaTip)

  // 手臂：两段小胶囊，垂在身侧
  const armGeometry = track(new THREE.CapsuleGeometry(0.045, 0.16, 4, 8))
  for (const dx of [-0.24, 0.24]) {
    const arm = new THREE.Mesh(armGeometry, shellMaterial)
    arm.position.set(dx, 0.36, 0)
    arm.rotation.z = dx > 0 ? 0.18 : -0.18
    proceduralBody.add(arm)
  }

  // 胸前状态灯（三颗，表示运行指示）
  const chestGeometry = track(new THREE.SphereGeometry(0.022, 8, 6))
  for (let i = 0; i < 3; i += 1) {
    const light = new THREE.Mesh(chestGeometry, glowMaterial)
    light.position.set(-0.06 + i * 0.06, 0.3, 0.18)
    proceduralBody.add(light)
  }

  group.add(body)

  let executing = false
  let disposed = false
  let clayLoaded = false
  let clayMesh: THREE.Mesh | null = null
  let clayBaseScale = 1
  const integratedChairCallbacks: Array<() => void> = []

  // 异步升级为陶土 AI 数字员工 .glb（自带转椅，加载后贴地置于全息圆环内并隐藏程序化胶囊）。
  void loadClayModelClone('ai-digital-employee.glb', {
    targetHeight: 1.32,
    ownMaterial: false,
    castShadow: true,
    receiveShadow: true,
  }).then((loaded) => {
    if (!loaded || disposed) return
    loaded.mesh.name = 'clay-ai-digital-employee'
    // body 在 y=0.5、group 在 y=0.02，故下移 -0.5 使模型底座紧贴全息底座环平面。
    loaded.mesh.position.set(0, -0.5, 0)
    if (group.userData.userId) loaded.mesh.userData.userId = group.userData.userId
    if (group.userData.pickable) loaded.mesh.userData.pickable = group.userData.pickable
    proceduralBody.visible = false
    body.add(loaded.mesh)
    clayMesh = loaded.mesh
    clayBaseScale = loaded.mesh.scale.x
    clayLoaded = true
    for (const cb of integratedChairCallbacks) cb()
  })

  return {
    group,
    halo,
    body,
    setExecuting(next: boolean) {
      executing = next
      execRing.visible = next
      pulseRing.visible = next
      if (!next) {
        execRingMaterial.opacity = 0
        pulseRingMaterial.opacity = 0
        discMaterial.opacity = 0.16
      }
    },
    onIntegratedChairLoaded(cb: () => void) {
      if (clayLoaded) cb()
      else integratedChairCallbacks.push(cb)
    },
    animate(elapsed: number) {
      // 底座环缓慢旋转 + 呼吸透明度；执行态加速并点亮双环流光扫描。
      halo.rotation.z = elapsed * (executing ? 1.45 : 0.5)
      const breathe = executing
        ? 0.76 + Math.sin(elapsed * 3.4) * 0.16
        : 0.55 + Math.sin(elapsed * 1.6) * 0.12
      ;(halo.material as THREE.MeshBasicMaterial).opacity = breathe

      if (executing) {
        execRing.rotation.z = -elapsed * 1.1
        execRingMaterial.opacity = 0.56 + Math.sin(elapsed * 4.2) * 0.24
        discMaterial.opacity = 0.28 + Math.sin(elapsed * 3.0) * 0.08
        const cycle = (elapsed * 0.65) % 1
        pulseRing.position.y = 0.08 + cycle * 1.12
        pulseRing.scale.setScalar(1 - cycle * 0.14)
        pulseRingMaterial.opacity = Math.sin(cycle * Math.PI) * 0.78
      }

      if (clayMesh) {
        // 陶土 AI 模型自带底座脚轮：做轻量呼吸伸缩而非离地悬空。
        const stretch = 1 + Math.sin(elapsed * (executing ? 2.6 : 1.2)) * 0.012
        clayMesh.scale.set(clayBaseScale, clayBaseScale * stretch, clayBaseScale)
      } else {
        body.position.y = 0.5 + Math.sin(elapsed * (executing ? 2.2 : 1.2)) * 0.02
      }
    },
    dispose() {
      disposed = true
      for (const resource of disposables) resource.dispose()
    },
  }
}

/**
 * 离线员工的小人姿态：整体降低透明度 + 轻微前倾，表现"离席"。
 *
 * 返回可恢复的原始状态（避免在线后无法复原）。
 */
export interface OfflinePoseHandle {
  apply: () => void
  restore: () => void
}

export function createOfflinePose(group: THREE.Group): OfflinePoseHandle {
  const originalY = group.position.y
  const originalRotation = group.rotation.z
  const originalScale = group.scale.x
  return {
    apply() {
      group.userData.__offlineActive = true
      group.position.y = originalY - 0.06
      group.rotation.z = originalRotation + 0.1
      group.scale.setScalar(originalScale * 0.96)
      group.traverse((child) => {
        const mesh = child as THREE.Mesh
        if (!mesh.isMesh) return
        const material = mesh.material as THREE.MeshStandardMaterial | undefined
        if (!material) return
        // 高面数顶点色陶土模型用柔和降亮色罩表达离席态，避免 transparent 自排序鬼影；
        // 轻量程序化几何保持原有半透明离席语义。
        if (material.vertexColors) {
          material.color.set('#ddd6ce')
          material.userData.__offlineTintRestore = true
          return
        }
        if (material.transparent === false) {
          material.transparent = true
          material.userData.__offlineRestore = true
        }
        material.opacity = 0.55
      })
    },
    restore() {
      group.userData.__offlineActive = false
      group.position.y = originalY
      group.rotation.z = originalRotation
      group.scale.setScalar(originalScale)
      group.traverse((child) => {
        const mesh = child as THREE.Mesh
        if (!mesh.isMesh) return
        const material = mesh.material as THREE.MeshStandardMaterial | undefined
        if (!material) return
        if (material.userData.__offlineTintRestore) {
          material.color.set('#ffffff')
          delete material.userData.__offlineTintRestore
          return
        }
        if (material.userData.__offlineRestore) {
          material.transparent = false
          delete material.userData.__offlineRestore
        }
        material.opacity = 1
      })
    },
  }
}
