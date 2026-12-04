/**
 * 任务187/A98（design D4 第 2 条）：8 类岗位大类的程序化桌面/角色道具。
 *
 * 约束：**零外部 .glb**。每类道具都是基本几何体组合（Box / Cylinder / Sphere /
 * Torus / Cone），按工位独立创建但使用**共享几何与共享材质**：
 *   - 几何在模块内缓存一次（同类工位复用同一份 BufferGeometry）；
 *   - 材质按类缓存（同类道具同色）；
 *   - 因此 24 工位最多只多 8~10 个 draw call，而不是每工位十几个。
 *
 * 释放纪律：几何与材质由本模块的 `disposeOfficeJobProps` 释放，
 * 但**共享资源在场景存活期内只释放一次**，由 WorkstationGrid 的 track() 兜底。
 */
import * as THREE from 'three'

import { loadClayModelClone } from './OfficeAssetLoader'

/** 8 类岗位大类对应的陶土 `.glb` 桌面道具（《美术资产清单》§三b，精致摆件比例避开中央屏幕）。 */
export const JOB_PROP_MODELS: Record<
  OfficeJobCategory,
  { file: string; x: number; z: number; height: number; ry?: number }
> = {
  engineering: { file: 'prop-engineering.glb', x: 0.84, z: 0.14, height: 0.22, ry: -0.22 },
  design: { file: 'prop-design.glb', x: 0.84, z: 0.18, height: 0.19, ry: -0.15 },
  product: { file: 'prop-product.glb', x: -0.84, z: 0.12, height: 0.24, ry: 0.24 },
  ops: { file: 'prop-ops.glb', x: 0.84, z: 0.12, height: 0.22, ry: -0.24 },
  sales: { file: 'prop-sales.glb', x: 0.84, z: 0.16, height: 0.22, ry: -0.18 },
  finance_hr: { file: 'prop-finance.glb', x: -0.84, z: 0.18, height: 0.19, ry: 0.16 },
  executive: { file: 'prop-executive.glb', x: -0.84, z: 0.14, height: 0.24, ry: 0.12 },
  general: { file: 'prop-general.glb', x: 0.84, z: 0.18, height: 0.18, ry: -0.12 },
}

/** 岗位大类（与后端 JobCategory 8 值白名单一致）。 */
export type OfficeJobCategory =
  | 'engineering'
  | 'product'
  | 'design'
  | 'ops'
  | 'sales'
  | 'finance_hr'
  | 'executive'
  | 'general'

/** 全部岗位大类（顺序即 UI 展示顺序）。 */
export const OFFICE_JOB_CATEGORIES: readonly OfficeJobCategory[] = [
  'engineering',
  'product',
  'design',
  'ops',
  'sales',
  'finance_hr',
  'executive',
  'general',
] as const

/** 未知/空值统一归到 general，保证任何后端值都有道具而不是空白。 */
export function normalizeJobCategory(raw?: string): OfficeJobCategory {
  const value = (raw || '').trim().toLowerCase()
  return (OFFICE_JOB_CATEGORIES as readonly string[]).includes(value)
    ? (value as OfficeJobCategory)
    : 'general'
}

/** 岗位大类的色条颜色（铭牌底部细色条 + 2D 卡片共用）。 */
export const JOB_CATEGORY_COLORS: Record<OfficeJobCategory, string> = {
  engineering: '#4c8dff',
  product: '#f5a524',
  design: '#e0529c',
  ops: '#2bb673',
  sales: '#f06a3c',
  finance_hr: '#7c6cf0',
  executive: '#c9a227',
  general: '#8b96a0',
}

/** 岗位大类的 i18n key（抽屉/铭牌/列表共用）。 */
export function jobCategoryLabelKey(category: string): string {
  return `officeCollaboration.config.members.categories.${normalizeJobCategory(category)}`
}

/** 道具构建结果。 */
export interface OfficeJobProps {
  group: THREE.Group
  /** 该道具额外占用的资源（挂在工位网格 track 上）。 */
  resources: Array<{ dispose: () => void }>
}

/**
 * 模块级共享资源池：几何与材质按类只建一次。
 *
 * 用 Map 缓存而不是每工位新建——24 个工程师工位不该有 24 份同形状的双屏。
 * `sharedResources()` 返回全部池内资源，供场景 dispose 时统一释放。
 */
const geometryPool = new Map<string, THREE.BufferGeometry>()
const materialPool = new Map<string, THREE.Material>()

function sharedGeometry<T extends THREE.BufferGeometry>(key: string, factory: () => T): T {
  const cached = geometryPool.get(key)
  if (cached) return cached as T
  const geometry = factory()
  geometryPool.set(key, geometry)
  return geometry
}

function sharedMaterial<T extends THREE.Material>(key: string, factory: () => T): T {
  const cached = materialPool.get(key)
  if (cached) return cached as T
  const material = factory()
  materialPool.set(key, material)
  return material
}

/** 释放全部模块级共享资源（整场景 dispose 时调用一次）。 */
export function disposeOfficeJobProps(): void {
  for (const geometry of geometryPool.values()) geometry.dispose()
  for (const material of materialPool.values()) material.dispose()
  geometryPool.clear()
  materialPool.clear()
}

/** 当前池内资源数量（单测断言"共享复用"用）。 */
export function officeJobPropPoolSize(): number {
  return geometryPool.size + materialPool.size
}

const standardMaterial = (color: string, options: Partial<THREE.MeshStandardMaterialParameters> = {}) =>
  new THREE.MeshStandardMaterial({ color, roughness: 0.62, ...options })

/**
 * 构建某岗位大类的桌面道具。
 *
 * 所有道具都摆在桌面「显示器右侧/前方」的空位（工位局部坐标）：
 * 桌面高度 0.74，桌面深度 1.05，道具基座 y 从 0.77 起。
 */
export function buildOfficeJobProps(category: string): OfficeJobProps {
  const normalized = normalizeJobCategory(category)
  const group = new THREE.Group()
  group.name = `job-props-${normalized}`
  const fallbackGroup = new THREE.Group()
  fallbackGroup.name = `job-props-fallback-${normalized}`
  group.add(fallbackGroup)
  const resources: Array<{ dispose: () => void }> = []
  let disposed = false
  resources.push({
    dispose() {
      disposed = true
    },
  })

  const flatDark = () => sharedMaterial('prop-dark', () => standardMaterial('#2c3238', { roughness: 0.5 }))
  const flatLight = () => sharedMaterial('prop-light', () => standardMaterial('#e9ecef', { roughness: 0.55 }))
  const accent = () =>
    sharedMaterial(`prop-accent-${normalized}`, () =>
      standardMaterial(JOB_CATEGORY_COLORS[normalized], { roughness: 0.45 }))
  const wood = () =>
    sharedMaterial('prop-wood', () => standardMaterial('#8b5e34', { roughness: 0.7 }))
  const glassPane = () =>
    sharedMaterial('prop-pane', () =>
      new THREE.MeshPhysicalMaterial({
        color: '#bfe3f5',
        transparent: true,
        opacity: 0.55,
        roughness: 0.1,
        transmission: 0.3,
      }))

  switch (normalized) {
    case 'engineering': {
      // 双联屏支架 + 头戴耳机
      const screenGeo = sharedGeometry('eng-screen', () => new THREE.BoxGeometry(0.3, 0.2, 0.02))
      const armGeo = sharedGeometry('eng-arm', () => new THREE.BoxGeometry(0.03, 0.22, 0.03))
      const baseGeo = sharedGeometry('eng-base', () => new THREE.CylinderGeometry(0.08, 0.1, 0.02, 12))
      for (const dx of [-0.18, 0.18]) {
        const screen = new THREE.Mesh(screenGeo, flatDark())
        screen.position.set(0.78 + dx, 0.98, -0.3)
        screen.rotation.y = -0.32
        group.add(screen)
      }
      const arm = new THREE.Mesh(armGeo, flatDark())
      arm.position.set(0.78, 0.86, -0.32)
      group.add(arm)
      const base = new THREE.Mesh(baseGeo, flatDark())
      base.position.set(0.78, 0.76, -0.32)
      group.add(base)
      // 耳机：一个半环 + 两个耳罩
      const bandGeo = sharedGeometry('eng-band', () => new THREE.TorusGeometry(0.075, 0.012, 6, 14, Math.PI))
      const band = new THREE.Mesh(bandGeo, accent())
      band.position.set(0.3, 0.85, 0.2)
      band.rotation.y = Math.PI / 2
      group.add(band)
      const cupGeo = sharedGeometry('eng-cup', () => new THREE.CylinderGeometry(0.032, 0.032, 0.02, 10))
      for (const dz of [-0.06, 0.06]) {
        const cup = new THREE.Mesh(cupGeo, flatDark())
        cup.position.set(0.3, 0.82, 0.2 + dz)
        cup.rotation.z = Math.PI / 2
        group.add(cup)
      }
      break
    }
    case 'design': {
      // 数位板 + 调色盘（彩色小圆点）
      const padGeo = sharedGeometry('design-pad', () => new THREE.BoxGeometry(0.42, 0.015, 0.3))
      const pad = new THREE.Mesh(padGeo, flatDark())
      pad.position.set(0.52, 0.765, 0.28)
      pad.rotation.y = 0.16
      group.add(pad)
      const penGeo = sharedGeometry('design-pen', () => new THREE.CylinderGeometry(0.008, 0.006, 0.16, 8))
      const pen = new THREE.Mesh(penGeo, accent())
      pen.position.set(0.62, 0.78, 0.24)
      pen.rotation.set(0, 0.16, Math.PI / 2.2)
      group.add(pen)
      const paletteGeo = sharedGeometry('design-palette', () => new THREE.CylinderGeometry(0.12, 0.12, 0.014, 16))
      const palette = new THREE.Mesh(paletteGeo, flatLight())
      palette.position.set(-0.5, 0.765, 0.28)
      group.add(palette)
      const dotGeo = sharedGeometry('design-dot', () => new THREE.CylinderGeometry(0.022, 0.022, 0.006, 8))
      const paletteColors = ['#4c8dff', '#f5a524', '#e0529c', '#2bb673']
      paletteColors.forEach((color, index) => {
        const dotMaterial = sharedMaterial(`design-dot-${index}`, () => standardMaterial(color, { roughness: 0.4 }))
        const dot = new THREE.Mesh(dotGeo, dotMaterial)
        const angle = (index / paletteColors.length) * Math.PI * 2
        dot.position.set(-0.5 + Math.cos(angle) * 0.06, 0.774, 0.28 + Math.sin(angle) * 0.06)
        group.add(dot)
      })
      break
    }
    case 'product': {
      // 需求白板（立起来的白板 + 三张便利贴）
      const boardGeo = sharedGeometry('product-board', () => new THREE.BoxGeometry(0.52, 0.36, 0.02))
      const board = new THREE.Mesh(boardGeo, flatLight())
      board.position.set(-0.62, 0.96, -0.2)
      board.rotation.y = 0.2
      group.add(board)
      const frameGeo = sharedGeometry('product-frame', () => new THREE.BoxGeometry(0.56, 0.4, 0.012))
      const frame = new THREE.Mesh(frameGeo, flatDark())
      frame.position.set(-0.62, 0.96, -0.215)
      frame.rotation.y = 0.2
      group.add(frame)
      const noteGeo = sharedGeometry('product-note', () => new THREE.BoxGeometry(0.1, 0.1, 0.004))
      const noteColors = ['#f5a524', '#e0529c', '#2bb673']
      noteColors.forEach((color, index) => {
        const noteMaterial = sharedMaterial(`product-note-${index}`, () => standardMaterial(color, { roughness: 0.85 }))
        const note = new THREE.Mesh(noteGeo, noteMaterial)
        note.position.set(-0.72 + index * 0.12, 1.0, -0.19)
        note.rotation.y = 0.2
        group.add(note)
      })
      break
    }
    case 'ops': {
      // 监控仪表：三块小竖屏 + 两颗状态灯
      const monitorGeo = sharedGeometry('ops-monitor', () => new THREE.BoxGeometry(0.16, 0.24, 0.015))
      for (const [index, dx] of [-0.2, 0, 0.2].entries()) {
        const monitor = new THREE.Mesh(monitorGeo, flatDark())
        monitor.position.set(0.66 + dx, 0.92, -0.24)
        monitor.rotation.y = -0.24
        group.add(monitor)
        const ledGeo = sharedGeometry('ops-led', () => new THREE.SphereGeometry(0.016, 8, 6))
        const led = new THREE.Mesh(ledGeo, index === 1 ? accent() : sharedMaterial('ops-led-green', () => standardMaterial('#2bb673')))
        led.position.set(0.66 + dx, 1.06, -0.23)
        group.add(led)
      }
      break
    }
    case 'sales': {
      // 柱状趋势牌（四根递增柱 + 一条上扬折线）
      const barGeo = sharedGeometry('sales-bar', () => new THREE.BoxGeometry(0.06, 1, 0.04))
      const heights = [0.08, 0.14, 0.2, 0.3]
      heights.forEach((height, index) => {
        const bar = new THREE.Mesh(barGeo, index === heights.length - 1 ? accent() : flatLight())
        bar.scale.y = height
        bar.position.set(0.5 + index * 0.09, 0.765 + height / 2, 0.26)
        group.add(bar)
      })
      const plateGeo = sharedGeometry('sales-plate', () => new THREE.BoxGeometry(0.42, 0.012, 0.24))
      const plate = new THREE.Mesh(plateGeo, flatDark())
      plate.position.set(0.64, 0.76, 0.26)
      group.add(plate)
      break
    }
    case 'finance_hr': {
      // 文件夹 + 计算器板
      const folderGeo = sharedGeometry('fin-folder', () => new THREE.BoxGeometry(0.26, 0.03, 0.34))
      for (const [index, dx] of [-0.5, -0.42].entries()) {
        const folder = new THREE.Mesh(folderGeo, index === 0 ? accent() : flatLight())
        folder.position.set(dx, 0.772 + index * 0.03, 0.24)
        folder.rotation.y = 0.1
        group.add(folder)
      }
      const calcGeo = sharedGeometry('fin-calc', () => new THREE.BoxGeometry(0.2, 0.026, 0.3))
      const calc = new THREE.Mesh(calcGeo, flatDark())
      calc.position.set(0.62, 0.768, 0.26)
      calc.rotation.y = -0.12
      group.add(calc)
      const keyGeo = sharedGeometry('fin-key', () => new THREE.BoxGeometry(0.03, 0.004, 0.03))
      for (let row = 0; row < 3; row += 1) {
        for (let col = 0; col < 3; col += 1) {
          const key = new THREE.Mesh(keyGeo, flatLight())
          key.position.set(0.58 + col * 0.045, 0.784, 0.17 + row * 0.055)
          group.add(key)
        }
      }
      break
    }
    case 'executive': {
      // 大班台（深胡桃木托板）+ 高盆景
      const trayGeo = sharedGeometry('exec-tray', () => new THREE.BoxGeometry(0.5, 0.02, 0.36))
      const tray = new THREE.Mesh(trayGeo, wood())
      tray.position.set(0.5, 0.762, 0.2)
      group.add(tray)
      const potGeo = sharedGeometry('exec-pot', () => new THREE.CylinderGeometry(0.07, 0.055, 0.12, 12))
      const pot = new THREE.Mesh(potGeo, sharedMaterial('exec-pot-mat', () => standardMaterial('#efe9e2', { roughness: 0.8 })))
      pot.position.set(-0.62, 0.81, -0.1)
      group.add(pot)
      const leafGeo = sharedGeometry('exec-leaf', () => new THREE.IcosahedronGeometry(0.09, 1))
      const leafMaterial = sharedMaterial('exec-leaf-mat', () =>
        standardMaterial('#3f7a4b', { roughness: 0.85, flatShading: true }))
      for (const [dy, scale] of [[0.14, 1], [0.22, 0.7]] as Array<[number, number]>) {
        const leaf = new THREE.Mesh(leafGeo, leafMaterial)
        leaf.position.set(-0.62, 0.81 + dy, -0.1)
        leaf.scale.setScalar(scale)
        group.add(leaf)
      }
      break
    }
    default: {
      // general：极简记事本 + 笔
      const bookGeo = sharedGeometry('gen-book', () => new THREE.BoxGeometry(0.24, 0.018, 0.32))
      const book = new THREE.Mesh(bookGeo, flatLight())
      book.position.set(0.6, 0.765, 0.26)
      book.rotation.y = 0.1
      group.add(book)
      const penGeo = sharedGeometry('gen-pen', () => new THREE.CylinderGeometry(0.007, 0.005, 0.14, 8))
      const pen = new THREE.Mesh(penGeo, accent())
      pen.position.set(0.6, 0.782, 0.2)
      pen.rotation.set(0, 0.1, Math.PI / 2.1)
      group.add(pen)
      break
    }
  }

  // 道具用到的玻璃片（product 白板可换成玻璃质感的变体时复用）。
  if (normalized === 'product') {
    const paneGeo = sharedGeometry('product-pane', () => new THREE.PlaneGeometry(0.48, 0.32))
    const pane = new THREE.Mesh(paneGeo, glassPane())
    pane.position.set(-0.62, 0.96, -0.196)
    pane.rotation.y = 0.2
    group.add(pane)
  }

  // 将程序化子网格统一移入 fallbackGroup，以便异步加载陶土道具 .glb 后零残留切换，
  // 同时保持同步构建出的 Box3 严格位于桌面高度（Node 单测 100% 兼容）。
  const proceduralChildren = group.children.filter((child) => child !== fallbackGroup)
  for (const child of proceduralChildren) {
    fallbackGroup.add(child)
  }

  const claySpec = JOB_PROP_MODELS[normalized]
  void loadClayModelClone(claySpec.file, {
    targetHeight: claySpec.height,
    ownMaterial: false,
    castShadow: true,
    receiveShadow: true,
  }).then((loaded) => {
    if (!loaded || disposed) return
    loaded.mesh.name = `clay-prop-${normalized}`
    loaded.mesh.position.set(claySpec.x, 0.755, claySpec.z)
    if (claySpec.ry) loaded.mesh.rotation.y = claySpec.ry
    if (group.userData.userId) loaded.mesh.userData.userId = group.userData.userId
    if (group.userData.pickable) loaded.mesh.userData.pickable = group.userData.pickable
    fallbackGroup.visible = false
    group.add(loaded.mesh)
  })

  return { group, resources }
}

/** 岗位大类是否影响场景结构（决定是否进入 layoutSignature）。 */
export function jobCategoryAffectsLayout(category: string): boolean {
  return normalizeJobCategory(category) !== 'general'
}
