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

  // ---- 数字助手形象 ----
  const body = new THREE.Group()
  body.position.y = 0.5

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
  body.add(torso)

  // 头：圆顶 + 深色面罩
  const head = new THREE.Mesh(track(new THREE.SphereGeometry(0.19, 20, 16)), shellMaterial)
  head.position.y = 0.66
  head.castShadow = true
  body.add(head)
  const visor = new THREE.Mesh(track(new THREE.SphereGeometry(0.155, 18, 12, 0, Math.PI * 2, 0, Math.PI * 0.55)), darkMaterial)
  visor.position.set(0, 0.67, 0.05)
  visor.rotation.x = Math.PI / 2.1
  body.add(visor)

  // 两只发光眼点
  const eyeGeometry = track(new THREE.SphereGeometry(0.028, 10, 8))
  for (const dx of [-0.06, 0.06]) {
    const eye = new THREE.Mesh(eyeGeometry, glowMaterial)
    eye.position.set(dx, 0.69, 0.16)
    body.add(eye)
  }

  // 头顶天线 + 发光点
  const antenna = new THREE.Mesh(track(new THREE.CylinderGeometry(0.012, 0.012, 0.16, 8)), darkMaterial)
  antenna.position.y = 0.86
  body.add(antenna)
  const antennaTip = new THREE.Mesh(track(new THREE.SphereGeometry(0.03, 10, 8)), glowMaterial)
  antennaTip.position.y = 0.95
  body.add(antennaTip)

  // 手臂：两段小胶囊，垂在身侧
  const armGeometry = track(new THREE.CapsuleGeometry(0.045, 0.16, 4, 8))
  for (const dx of [-0.24, 0.24]) {
    const arm = new THREE.Mesh(armGeometry, shellMaterial)
    arm.position.set(dx, 0.36, 0)
    arm.rotation.z = dx > 0 ? 0.18 : -0.18
    body.add(arm)
  }

  // 胸前状态灯（三颗，表示运行指示）
  const chestGeometry = track(new THREE.SphereGeometry(0.022, 8, 6))
  for (let i = 0; i < 3; i += 1) {
    const light = new THREE.Mesh(chestGeometry, glowMaterial)
    light.position.set(-0.06 + i * 0.06, 0.3, 0.18)
    body.add(light)
  }

  group.add(body)

  return {
    group,
    halo,
    body,
    animate(elapsed: number) {
      // 底座环缓慢旋转 + 呼吸透明度；身体轻微上下浮动（幅度 2cm，避免"抽搐"）。
      halo.rotation.z = elapsed * 0.5
      const breathe = 0.55 + Math.sin(elapsed * 1.6) * 0.12
      ;(halo.material as THREE.MeshBasicMaterial).opacity = breathe
      body.position.y = 0.5 + Math.sin(elapsed * 1.2) * 0.02
    },
    dispose() {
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
      group.position.y = originalY - 0.06
      group.rotation.z = originalRotation + 0.1
      group.scale.setScalar(originalScale * 0.96)
      group.traverse((child) => {
        const mesh = child as THREE.Mesh
        if (!mesh.isMesh) return
        const material = mesh.material as THREE.MeshStandardMaterial | undefined
        if (!material) return
        if (material.transparent === false) {
          material.transparent = true
          material.userData.__offlineRestore = true
        }
        material.opacity = 0.55
      })
    },
    restore() {
      group.position.y = originalY
      group.rotation.z = originalRotation
      group.scale.setScalar(originalScale)
      group.traverse((child) => {
        const mesh = child as THREE.Mesh
        if (!mesh.isMesh) return
        const material = mesh.material as THREE.MeshStandardMaterial | undefined
        if (!material) return
        if (material.userData.__offlineRestore) {
          material.transparent = false
          delete material.userData.__offlineRestore
        }
        material.opacity = 1
      })
    },
  }
}
