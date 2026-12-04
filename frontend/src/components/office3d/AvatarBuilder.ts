/**
 * 任务182/A93（design D7 第 4 条）：程序化 3D 小人与白色圆角胶囊铭牌。
 *
 * 两种皮肤，同一套骨架：
 *   - **萌宠办公风**（参考图同款）：小熊猫 / 白兔 / 熊猫 / 柴犬 / 狐狸 / 橘猫，
 *     圆脑袋 + 两只耳朵 + 短手短腿 + 一条尾巴，卡通比例（头比身子大）；
 *   - **现代简约 Q 版职场人偶**：圆头 + 西装上衣 + 衬衫领 + 头发，
 *     六种稳定配色，看过去仍是同一批人在不同工位。
 *
 * 零 .glb：全部由 Box/Sphere/Capsule 组合，单个小人 ~12 个 mesh，
 * 24 工位也只有 ~290 个 draw call 量级（并且没有骨骼动画开销）。
 *
 * 微动：只做「呼吸缩放 + 敲键盘的手部小幅上下」，由场景层按帧驱动。
 * **不用 AnimationMixer**——为这点位移引入关键帧轨道，收益不抵复杂度。
 */
import * as THREE from 'three'

import { loadClayModelClone } from './OfficeAssetLoader'
import type { PetVariant } from './officeSceneModel'

/** 全部 8 款陶土动物模型文件前缀（《美术资产清单》§二）。 */
export const CLAY_PET_SLUGS = [
  'red-panda',
  'lop-rabbit',
  'panda',
  'shiba-inu',
  'orange-cat',
  'corgi',
  'husky',
  'raccoon',
] as const

export type ClayPetSlug = (typeof CLAY_PET_SLUGS)[number]

/**
 * 将 6 档标准萌宠造型键（及扩展偏好值）稳定映射到全部 8 款陶土动物 `.glb`。
 * 保持 `officeSceneModel.PET_VARIANTS` 6 档契约不变的同时，通过 `colorIndex`
 * 将 `fox` 稳定分散到 `corgi` / `husky` / `raccoon` 三款模型。
 */
export function resolvePetModelSlug(variant: PetVariant | string, colorIndex = 0): ClayPetSlug {
  switch (variant) {
    case 'red_panda':
    case 'red-panda':
      return 'red-panda'
    case 'rabbit':
    case 'lop-rabbit':
      return 'lop-rabbit'
    case 'panda':
      return 'panda'
    case 'shiba':
    case 'shiba-inu':
      return 'shiba-inu'
    case 'orange_cat':
    case 'orange-cat':
      return 'orange-cat'
    case 'corgi':
      return 'corgi'
    case 'husky':
      return 'husky'
    case 'raccoon':
      return 'raccoon'
    case 'fox': {
      const extras: readonly ClayPetSlug[] = ['corgi', 'husky', 'raccoon']
      return extras[Math.abs(colorIndex) % extras.length] as ClayPetSlug
    }
    default:
      return CLAY_PET_SLUGS[Math.abs(colorIndex) % CLAY_PET_SLUGS.length] as ClayPetSlug
  }
}

export interface BuildAvatarOptions {
  /** 角色 `.glb` 自带转椅加载就位后回调，用于隐藏该工位的独立转椅避免双椅重影。 */
  onIntegratedChairLoaded?: () => void
}

/** 小人句柄。 */
export interface OfficeAvatar {
  group: THREE.Group
  /** 呼吸/敲键盘微动（每帧调用，代价是两次 matrix 更新）。 */
  animate: (elapsedSeconds: number, working: boolean) => void
  /** 皮肤与配色切换（复用同一 group，避免重建整棵子树）。 */
  dispose: () => void
}

/** 萌宠造型的配色与耳型（决定几何差异，不只是换色）。 */
interface PetRecipe {
  body: string
  belly: string
  earInner: string
  /** 耳朵：round = 圆耳（小熊猫/熊猫/柴犬/橘猫），long = 长耳（兔），pointy = 尖耳（狐）。 */
  ear: 'round' | 'long' | 'pointy'
  /** 有没有深色眼罩（小熊猫/熊猫）。 */
  mask: boolean
  /** 尾巴主色。 */
  tail: string
}

const PET_RECIPES: Record<PetVariant, PetRecipe> = {
  red_panda: {
    body: '#b4571f',
    belly: '#f0d3b8',
    earInner: '#6d3413',
    ear: 'round',
    mask: true,
    tail: '#c26a2a',
  },
  rabbit: {
    body: '#f6f2ec',
    belly: '#ffffff',
    earInner: '#f3c9cf',
    ear: 'long',
    mask: false,
    tail: '#ffffff',
  },
  panda: {
    body: '#f7f7f5',
    belly: '#ffffff',
    earInner: '#2c2c2c',
    ear: 'round',
    mask: true,
    tail: '#2c2c2c',
  },
  shiba: {
    body: '#d99b53',
    belly: '#fbf0dd',
    earInner: '#a9702f',
    ear: 'pointy',
    mask: false,
    tail: '#e6b279',
  },
  fox: {
    body: '#d96a34',
    belly: '#fbe9dc',
    earInner: '#8f3d16',
    ear: 'pointy',
    mask: false,
    tail: '#e08a5c',
  },
  orange_cat: {
    body: '#e4953f',
    belly: '#fdf1de',
    earInner: '#b26a20',
    ear: 'pointy',
    mask: false,
    tail: '#eeac5f',
  },
}

/** Q 版职场人偶的六种西装配色（按 user_id 稳定分配）。 */
const HUMANOID_SUITS = ['#2f4f7a', '#4a5f7a', '#3f6b55', '#6b4a5f', '#5a5f6b', '#7a5b3f'] as const
const HUMANOID_HAIR = ['#2b2118', '#3d2b1f', '#4a3728', '#1f1a16', '#33261c', '#463225'] as const

/** 共享几何：所有小人都复用同一批几何实例，只换材质。 */
const sharedGeometries = {
  head: new THREE.SphereGeometry(0.30, 20, 16),
  body: new THREE.CapsuleGeometry(0.24, 0.26, 6, 16),
  earRound: new THREE.SphereGeometry(0.115, 12, 10),
  earLong: new THREE.CapsuleGeometry(0.055, 0.22, 4, 10),
  earPointy: new THREE.ConeGeometry(0.11, 0.22, 10),
  muzzle: new THREE.SphereGeometry(0.13, 14, 12),
  eye: new THREE.SphereGeometry(0.042, 10, 8),
  eyeMask: new THREE.SphereGeometry(0.095, 12, 10),
  arm: new THREE.CapsuleGeometry(0.07, 0.18, 4, 10),
  leg: new THREE.CapsuleGeometry(0.09, 0.1, 4, 10),
  tail: new THREE.CapsuleGeometry(0.075, 0.3, 4, 10),
  hair: new THREE.SphereGeometry(0.31, 20, 12, 0, Math.PI * 2, 0, Math.PI * 0.55),
  collar: new THREE.CylinderGeometry(0.13, 0.13, 0.07, 12),
} as const

/** 释放共享几何（整个场景销毁时调用一次）。 */
export function disposeAvatarSharedGeometry(): void {
  for (const geometry of Object.values(sharedGeometries)) geometry.dispose()
}

function material(color: string, roughness = 0.72): THREE.MeshStandardMaterial {
  return new THREE.MeshStandardMaterial({ color, roughness, metalness: 0.02 })
}

/** 造一只萌宠。返回的 group 原点在座椅坐垫面上。 */
function buildPet(variant: PetVariant): { group: THREE.Group; materials: THREE.Material[] } {
  const recipe = PET_RECIPES[variant]
  const group = new THREE.Group()
  group.name = `avatar-pet-${variant}`
  const materials: THREE.Material[] = []

  const bodyMaterial = material(recipe.body)
  const bellyMaterial = material(recipe.belly)
  const earInnerMaterial = material(recipe.earInner)
  materials.push(bodyMaterial, bellyMaterial, earInnerMaterial)

  // 身体（胶囊竖直）
  const body = new THREE.Mesh(sharedGeometries.body, bodyMaterial)
  body.position.y = 0.36
  body.castShadow = true
  group.add(body)

  // 肚皮（略小一圈的浅色胶囊，往前压一点点）
  const belly = new THREE.Mesh(sharedGeometries.body, bellyMaterial)
  belly.scale.set(0.72, 0.78, 0.55)
  belly.position.set(0, 0.32, 0.14)
  group.add(belly)

  // 头（比身体大 —— 卡通比例的关键）
  const head = new THREE.Mesh(sharedGeometries.head, bodyMaterial)
  head.position.y = 0.84
  head.castShadow = true
  group.add(head)

  // 口鼻（浅色小球，往前）
  const muzzle = new THREE.Mesh(sharedGeometries.muzzle, bellyMaterial)
  muzzle.scale.set(1, 0.78, 0.8)
  muzzle.position.set(0, 0.78, 0.22)
  group.add(muzzle)

  // 眼罩（小熊猫/熊猫的深色斑）
  if (recipe.mask) {
    const maskMaterial = material(recipe.earInner)
    materials.push(maskMaterial)
    for (const dx of [-0.15, 0.15]) {
      const mask = new THREE.Mesh(sharedGeometries.eyeMask, maskMaterial)
      mask.scale.set(1, 0.9, 0.5)
      mask.position.set(dx, 0.88, 0.22)
      group.add(mask)
    }
  }

  // 眼睛（深色小球）
  const eyeMaterial = material('#1b1b1b', 0.3)
  materials.push(eyeMaterial)
  for (const dx of [-0.15, 0.15]) {
    const eye = new THREE.Mesh(sharedGeometries.eye, eyeMaterial)
    eye.position.set(dx, 0.88, 0.27)
    group.add(eye)
  }

  // 耳朵：三种耳型决定轮廓辨识度
  for (const dx of [-0.19, 0.19]) {
    if (recipe.ear === 'long') {
      const ear = new THREE.Mesh(sharedGeometries.earLong, bodyMaterial)
      ear.position.set(dx, 1.16, -0.02)
      ear.rotation.z = dx > 0 ? -0.12 : 0.12
      group.add(ear)
      const inner = new THREE.Mesh(sharedGeometries.earLong, earInnerMaterial)
      inner.scale.set(0.55, 0.72, 0.55)
      inner.position.set(dx, 1.16, 0.02)
      inner.rotation.z = ear.rotation.z
      group.add(inner)
    } else if (recipe.ear === 'pointy') {
      const ear = new THREE.Mesh(sharedGeometries.earPointy, bodyMaterial)
      ear.position.set(dx, 1.12, -0.01)
      ear.rotation.z = dx > 0 ? -0.22 : 0.22
      group.add(ear)
      const inner = new THREE.Mesh(sharedGeometries.earPointy, earInnerMaterial)
      inner.scale.set(0.62, 0.62, 0.62)
      inner.position.set(dx, 1.1, 0.03)
      inner.rotation.z = ear.rotation.z
      group.add(inner)
    } else {
      const ear = new THREE.Mesh(sharedGeometries.earRound, bodyMaterial)
      ear.position.set(dx, 1.1, -0.02)
      group.add(ear)
      const inner = new THREE.Mesh(sharedGeometries.earRound, earInnerMaterial)
      inner.scale.set(0.6, 0.6, 0.4)
      inner.position.set(dx, 1.1, 0.06)
      group.add(inner)
    }
  }

  // 手臂：垂在身侧，两组（左右各一）
  const armMaterial = bodyMaterial
  const arms: THREE.Mesh[] = []
  for (const dx of [-0.29, 0.29]) {
    const arm = new THREE.Mesh(sharedGeometries.arm, armMaterial)
    arm.position.set(dx, 0.42, 0.06)
    arm.rotation.z = dx > 0 ? 0.18 : -0.18
    arm.name = dx > 0 ? 'arm-right' : 'arm-left'
    arms.push(arm)
    group.add(arm)
  }

  // 脚：两只小圆脚，颜色取身体色（比深灰"石块"自然得多，
  // 且与身体同色系，远看是完整的萌宠剪影而不是"身体下面挂两块黑"）。
  const footMaterial = material(recipe.earInner, 0.85)
  materials.push(footMaterial)
  for (const dx of [-0.13, 0.13]) {
    const foot = new THREE.Mesh(sharedGeometries.earRound, footMaterial)
    foot.scale.set(0.85, 0.5, 1.05)
    foot.position.set(dx, 0.05, 0.1)
    group.add(foot)
  }

  // 尾巴：熊猫/兔是短圆尾，其他是长尾
  const tailIsShort = variant === 'panda' || variant === 'rabbit'
  const tail = new THREE.Mesh(
    tailIsShort ? sharedGeometries.earRound : sharedGeometries.tail,
    material(recipe.tail),
  )
  if (tailIsShort) {
    tail.position.set(0, 0.3, -0.26)
    tail.scale.setScalar(0.8)
  } else {
    tail.position.set(0, 0.34, -0.28)
    tail.rotation.x = 0.9
    tail.rotation.z = 0.2
  }
  group.add(tail)

  group.userData.arms = arms
  return { group, materials }
}

/** 造一个 Q 版职场人偶。 */
function buildHumanoid(colorIndex: number): { group: THREE.Group; materials: THREE.Material[] } {
  const group = new THREE.Group()
  group.name = 'avatar-humanoid'
  const materials: THREE.Material[] = []

  const suit = material(HUMANOID_SUITS[colorIndex % HUMANOID_SUITS.length] as string)
  const shirt = material('#f4f6f8')
  const skin = material('#f2ccb0')
  const hairMaterial = material(HUMANOID_HAIR[colorIndex % HUMANOID_HAIR.length] as string, 0.6)
  const dark = material('#23303f', 0.5)
  materials.push(suit, shirt, skin, hairMaterial, dark)

  // 腿（西装裤）
  for (const dx of [-0.1, 0.1]) {
    const leg = new THREE.Mesh(sharedGeometries.leg, dark)
    leg.position.set(dx, 0.1, 0.02)
    group.add(leg)
  }

  // 躯干：西装上衣
  const torso = new THREE.Mesh(sharedGeometries.body, suit)
  torso.position.y = 0.4
  torso.castShadow = true
  group.add(torso)

  // 衬衫 V 领：竖着的一片浅色，制造"西装里是衬衫"的层次
  const shirtPanel = new THREE.Mesh(sharedGeometries.body, shirt)
  shirtPanel.scale.set(0.34, 0.72, 0.3)
  shirtPanel.position.set(0, 0.42, 0.18)
  group.add(shirtPanel)

  // 领子
  const collar = new THREE.Mesh(sharedGeometries.collar, shirt)
  collar.position.set(0, 0.62, 0.14)
  group.add(collar)

  // 头
  const head = new THREE.Mesh(sharedGeometries.head, skin)
  head.position.y = 0.86
  head.castShadow = true
  group.add(head)

  // 头发（半球扣在头顶）。
  // 相机在角色**背后**俯视，所以背面看到的主要是后脑——头发球必须
  // 覆盖到头后侧，并且比头部略大一点，否则从背后看会变成一颗光秃的肤色球。
  const hair = new THREE.Mesh(sharedGeometries.hair, hairMaterial)
  hair.position.y = 0.885
  hair.scale.set(1.06, 1.0, 1.06)
  hair.rotation.x = -0.16
  group.add(hair)

  // 后颈发际线：一小片深色贴在中线偏后，让背影有「后脑勺」的轮廓感。
  const nape = new THREE.Mesh(sharedGeometries.earRound, hairMaterial)
  nape.scale.set(1.05, 0.55, 0.6)
  nape.position.set(0, 0.74, -0.24)
  group.add(nape)

  // 眼睛
  const eyeMaterial = material('#1b1b1b', 0.3)
  materials.push(eyeMaterial)
  for (const dx of [-0.11, 0.11]) {
    const eye = new THREE.Mesh(sharedGeometries.eye, eyeMaterial)
    eye.position.set(dx, 0.88, 0.27)
    group.add(eye)
  }

  // 手臂
  const arms: THREE.Mesh[] = []
  for (const dx of [-0.29, 0.29]) {
    const arm = new THREE.Mesh(sharedGeometries.arm, suit)
    arm.position.set(dx, 0.44, 0.04)
    arm.rotation.z = dx > 0 ? 0.16 : -0.16
    arm.name = dx > 0 ? 'arm-right' : 'arm-left'
    arms.push(arm)
    group.add(arm)
  }

  group.userData.arms = arms
  return { group, materials }
}

/**
 * 创建一个小人。
 *
 * @param skin  皮肤 ('pets' | 'humanoid')
 * @param variant 造型键（萌宠时是 6 种之一；人偶时忽略）
 * @param colorIndex 人偶配色 / 萌宠无意义
 */
export function buildOfficeAvatar(
  skin: 'pets' | 'humanoid',
  variant: PetVariant | 'humanoid',
  colorIndex = 0,
  options: BuildAvatarOptions = {},
): OfficeAvatar {
  const built =
    skin === 'humanoid'
      ? buildHumanoid(colorIndex)
      : buildPet((variant === 'humanoid' ? 'orange_cat' : variant) as PetVariant)

  const group = new THREE.Group()
  group.name = built.group.name
  const visualRoot = new THREE.Group()
  visualRoot.name = 'avatar-visual-root'
  visualRoot.add(built.group)
  group.add(visualRoot)

  const materials = [...built.materials]
  const arms = (built.group.userData.arms ?? []) as THREE.Mesh[]
  let clayMesh: THREE.Mesh | null = null
  let clayBaseScale = 1
  let disposed = false
  let lastWorking = true

  if (skin === 'pets') {
    const slug = resolvePetModelSlug(variant === 'humanoid' ? 'orange_cat' : variant, colorIndex)
    // 8 款陶土动物模型已含坐姿角色与脚轮转椅：父级 group 位于 y=0.5 且 scale=1.15、rotation.y=PI，
    // 因此子网格下移 -0.5/1.15 使脚轮贴地（世界 y=0）、旋转 PI 抵消父级翻转使角色面向显示器。
    const targetLocalHeight = 1.36 / 1.15
    void loadClayModelClone(`${slug}.glb`, {
      targetHeight: targetLocalHeight,
      ownMaterial: true,
      castShadow: true,
      receiveShadow: true,
    }).then((loaded) => {
      if (!loaded) return
      if (disposed) {
        if (loaded.ownMaterial) loaded.material.dispose()
        return
      }
      loaded.mesh.name = `clay-avatar-${slug}`
      loaded.mesh.position.set(0, -0.5 / 1.15, 0)
      loaded.mesh.rotation.y = Math.PI
      if (group.userData.userId) loaded.mesh.userData.userId = group.userData.userId
      if (group.userData.pickable) loaded.mesh.userData.pickable = group.userData.pickable
      // 若角色在异步加载前已应用离线姿态，立即可继承离线降亮色罩（无透明自排序伪影）。
      if (group.userData.__offlineActive) {
        loaded.material.color.set('#a8a098')
        loaded.material.userData.__offlineTintRestore = true
      }
      built.group.visible = false
      visualRoot.add(loaded.mesh)
      clayMesh = loaded.mesh
      clayBaseScale = loaded.mesh.scale.x
      if (loaded.ownMaterial) materials.push(loaded.material)
      options.onIntegratedChairLoaded?.()
    })
  }

  return {
    group,
    animate(elapsed: number, working: boolean) {
      // 呼吸：陶土模型做轻量 Y 轴呼吸缩放保持脚轮贴地；程序化模型做微幅位移 + 手部敲键盘。
      const breath = Math.sin(elapsed * (working ? 2.4 : 1.1)) * 0.008
      if (clayMesh) {
        const stretch = 1 + breath * 1.6 + (working ? 0.015 : 0)
        clayMesh.scale.set(clayBaseScale, clayBaseScale * stretch, clayBaseScale)
      } else {
        visualRoot.position.y = breath
        if (working !== lastWorking) {
          lastWorking = working
          visualRoot.scale.setScalar(working ? 1.03 : 1)
        }
        const typing = working ? Math.sin(elapsed * 9) * 0.026 : 0
        arms.forEach((arm, index) => {
          const sign = index === 0 ? 1 : -1
          arm.rotation.x = typing * sign
        })
      }
    },
    dispose() {
      disposed = true
      for (const m of materials) m.dispose()
      // 几何是共享的，由 disposeAvatarSharedGeometry() 与 OfficeAssetLoader 缓存统一管理。
    },
  }
}
