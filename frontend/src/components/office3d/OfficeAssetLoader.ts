/**
 * 任务195/A106：陶土（Claymation）3D 资产与环境纹理集中加载、归一化与缓存中心。
 *
 * 懒加载铁律：本文件只允许被 `office3d/` 内的懒加载 3D 场景模块导入，
 * 严禁被 `OfficeCollaborationView.vue` 或纯逻辑模型文件静态引用，
 * 以保证主入口/登录/对话首屏 0 处 `three` 与 `GLTFLoader` 静态依赖。
 *
 * TripoSR `.glb` 二进制特征（经全量 22 模型核验）：
 *   1. 原始网格只含 `POSITION` + `COLOR_0`（4 通道 Uint8 sRGB），无 `NORMAL`；
 *   2. 原始坐标轴为 `x_raw = Up(+Y)`、`y_raw = Right(+X)`、`z_raw = Front(+Z)`，
 *      且 marching cubes 绕序导致原始有向体积为负（约 -0.09）；
 *   3. 原地置换 `(X = +y_raw, Y = +x_raw, Z = +z_raw)` 的行列式为 `-1`，
 *      可一步同时把模型扶正为 Three.js Y-up 并将绕序翻为右手逆时针外法线；
 *   4. `COLOR_0` 按 sRGB → Linear 转为 3 通道浮点属性，避免 WebGL 输出发灰泛白；
 *   5. 水平居中（X/Z 居中）且最低点严格接地（min.y = 0），最大维度归一到 1.0。
 */
import * as THREE from 'three'
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js'

export interface NormalizedClayGeometry {
  geometry: THREE.BufferGeometry
  /** 等比缩放至 maxDim = 1 且底部接地（min.y = 0）后的自然包围盒尺寸。 */
  size: {
    width: number
    height: number
    depth: number
  }
}

export interface ClayWalkUniforms {
  uWalkPhase: { value: number }
  uWalkAmount: { value: number }
  uWorkTyping: { value: number }
}

/**
 * 为归一化 [0, 1] 陶土/手办角色材质挂载 GPU 顶点骨骼自然步态着色器：
 *   1. 左右双腿绕髋关节（y=0.35）交替前后迈步 + 前迈脚自然微抬膝，根绝整尊模型硬跳的“僵尸跳”；
 *   2. 左右双臂绕肩关节（y=0.61）与双腿反相自然摆臂，并在工位办公时切换为轻柔敲键盘微动；
 *   3. 腰肩轻微反向协调扭转（Contrapposto），按 mode 共享编译缓存，零额外 DrawCall。
 */
export function attachClayWalkRig(
  material: THREE.MeshStandardMaterial,
  mode: 'human' | 'ai' | 'pet' = 'human',
): ClayWalkUniforms {
  const existing = material.userData?.walkUniforms as ClayWalkUniforms | undefined
  if (existing) return existing

  const uniforms: ClayWalkUniforms = {
    uWalkPhase: { value: 0 },
    uWalkAmount: { value: 0 },
    uWorkTyping: { value: 0 },
  }
  material.userData.walkUniforms = uniforms

  const legAmp = mode === 'ai' ? '0.24' : mode === 'pet' ? '0.46' : '0.56'
  const armAmp = mode === 'ai' ? '0.38' : mode === 'pet' ? '0.28' : '0.48'
  material.customProgramCacheKey = () => `clay-walk-rig-v1-${mode}`
  material.onBeforeCompile = (shader) => {
    shader.uniforms.uWalkPhase = uniforms.uWalkPhase
    shader.uniforms.uWalkAmount = uniforms.uWalkAmount
    shader.uniforms.uWorkTyping = uniforms.uWorkTyping

    shader.vertexShader = shader.vertexShader
      .replace(
        '#include <common>',
        `#include <common>
uniform float uWalkPhase;
uniform float uWalkAmount;
uniform float uWorkTyping;`,
      )
      .replace(
        '#include <begin_vertex>',
        `#include <begin_vertex>
if (uWalkAmount > 0.001 || uWorkTyping > 0.001) {
  float side = clamp(transformed.x / 0.048, -1.0, 1.0);
  float stride = sin(uWalkPhase);
  float legWeight = (1.0 - smoothstep(0.26, 0.37, transformed.y)) * abs(side) * uWalkAmount;
  if (legWeight > 0.001) {
    float hipY = 0.35;
    float legAng = side * stride * ${legAmp} * legWeight;
    float cL = cos(legAng);
    float sL = sin(legAng);
    float dy = transformed.y - hipY;
    float dz = transformed.z;
    transformed.y = hipY + dy * cL - dz * sL;
    transformed.z = dy * sL + dz * cL;
    transformed.y += max(0.0, side * cos(uWalkPhase)) * 0.032 * legWeight;
  }
  float armMask = smoothstep(0.33, 0.42, transformed.y)
    * (1.0 - smoothstep(0.58, 0.66, transformed.y))
    * smoothstep(0.12, 0.19, abs(transformed.x));
  if (armMask > 0.001) {
    float shY = 0.61;
    float walkArmAng = -side * stride * ${armAmp} * uWalkAmount;
    float typeArmAng = (-0.25 + sin(uWalkPhase * 2.1 + side * 1.57) * 0.11) * uWorkTyping;
    float armAng = (walkArmAng + typeArmAng) * armMask;
    float cA = cos(armAng);
    float sA = sin(armAng);
    float dyA = transformed.y - shY;
    float dzA = transformed.z;
    transformed.y = shY + dyA * cA - dzA * sA;
    transformed.z = dyA * sA + dzA * cA;
  }
  float torsoTwist = stride * 0.065 * uWalkAmount
    * smoothstep(0.30, 0.58, transformed.y)
    * (1.0 - smoothstep(0.62, 0.72, transformed.y));
  if (abs(torsoTwist) > 0.0005) {
    float cT = cos(torsoTwist);
    float sT = sin(torsoTwist);
    float tx = transformed.x;
    float tz = transformed.z;
    transformed.x = tx * cT - tz * sT;
    transformed.z = tx * sT + tz * cT;
  }
}`,
      )
  }
  material.needsUpdate = true
  return uniforms
}

/** 陶土材质推荐参数（《美术资产清单》§四，适度提亮玩具釉面感）。 */
export function createClayMaterial(
  overrides: Partial<THREE.MeshStandardMaterialParameters> = {},
): THREE.MeshStandardMaterial {
  return new THREE.MeshStandardMaterial({
    vertexColors: true,
    roughness: 0.78,
    metalness: 0.02,
    envMapIntensity: 0.42,
    ...overrides,
  })
}

let sharedClayMaterial: THREE.MeshStandardMaterial | null = null

/** 供静态 InstancedMesh（桌/椅/显示器/盆栽/书柜/道具）复用的共享陶土材质。 */
export function getSharedClayMaterial(): THREE.MeshStandardMaterial {
  if (!sharedClayMaterial) {
    sharedClayMaterial = createClayMaterial()
  }
  return sharedClayMaterial
}

/** 计算网格有向体积（正值 = 右手逆时针外法线，负值 = 绕序反转）。 */
export function computeSignedVolume(geometry: THREE.BufferGeometry): number {
  const pos = geometry.getAttribute('position')
  if (!pos || pos.count < 3) return 0
  const index = geometry.getIndex()
  const vA = new THREE.Vector3()
  const vB = new THREE.Vector3()
  const vC = new THREE.Vector3()
  const cross = new THREE.Vector3()
  let vol = 0

  if (index) {
    for (let i = 0; i + 2 < index.count; i += 3) {
      vA.fromBufferAttribute(pos, index.getX(i))
      vB.fromBufferAttribute(pos, index.getX(i + 1))
      vC.fromBufferAttribute(pos, index.getX(i + 2))
      cross.crossVectors(vA, vB)
      vol += cross.dot(vC)
    }
  } else {
    for (let i = 0; i + 2 < pos.count; i += 3) {
      vA.fromBufferAttribute(pos, i)
      vB.fromBufferAttribute(pos, i + 1)
      vC.fromBufferAttribute(pos, i + 2)
      cross.crossVectors(vA, vB)
      vol += cross.dot(vC)
    }
  }
  return vol / 6
}

/** 翻转三角面绕序（用于兜底任何经坐标置换后仍为负体积的网格）。 */
function flipTriangleWinding(geometry: THREE.BufferGeometry): void {
  const index = geometry.getIndex()
  if (index) {
    for (let i = 0; i + 2 < index.count; i += 3) {
      const i1 = index.getX(i + 1)
      const i2 = index.getX(i + 2)
      index.setX(i + 1, i2)
      index.setX(i + 2, i1)
    }
    index.needsUpdate = true
    return
  }
  for (const attr of Object.values(geometry.attributes)) {
    const itemSize = attr.itemSize
    const arr = attr.array as Float32Array | Uint8Array | Uint16Array
    for (let i = 0; i + 2 < attr.count; i += 3) {
      const off1 = (i + 1) * itemSize
      const off2 = (i + 2) * itemSize
      for (let k = 0; k < itemSize; k += 1) {
        const tmp = arr[off1 + k] as number
        arr[off1 + k] = arr[off2 + k] as number
        arr[off2 + k] = tmp
      }
    }
    attr.needsUpdate = true
  }
}

/**
 * 归一化 TripoSR 导出的几何体：
 *   1. 坐标置换 `(x, y, z) -> (y, x, z)` 扶正为 Y-up 并翻转负体积；
 *   2. 兜底校验有向体积，确保外法线朝外；
 *   3. `COLOR_0` 顶点色 sRGB -> Linear 规整为 3 通道；
 *   4. 重新计算平滑顶点法线；
 *   5. 水平居中（X/Z=0）、底部严格接地（min.y=0）、最大维度等比归一至 1.0。
 */
export function normalizeTripoGeometry(rawGeometry: THREE.BufferGeometry): NormalizedClayGeometry {
  const geometry = rawGeometry.clone()
  const pos = geometry.getAttribute('position')
  if (pos) {
    for (let i = 0; i < pos.count; i += 1) {
      const rx = pos.getX(i)
      const ry = pos.getY(i)
      const rz = pos.getZ(i)
      pos.setXYZ(i, ry, rx, rz)
    }
    pos.needsUpdate = true
  }

  if (computeSignedVolume(geometry) < 0) {
    flipTriangleWinding(geometry)
  }

  const rawColor = geometry.getAttribute('color')
  if (rawColor && rawColor.count > 0) {
    const out = new Float32Array(rawColor.count * 3)
    const tmpColor = new THREE.Color()
    const hsl = { h: 0, s: 0, l: 0 }
    for (let i = 0; i < rawColor.count; i += 1) {
      let r = rawColor.getX(i)
      let g = rawColor.getY(i)
      let b = rawColor.getZ(i)
      if (r > 1 || g > 1 || b > 1) {
        r /= 255
        g /= 255
        b /= 255
      }
      tmpColor.setRGB(
        THREE.MathUtils.clamp(r, 0, 1),
        THREE.MathUtils.clamp(g, 0, 1),
        THREE.MathUtils.clamp(b, 0, 1),
        THREE.SRGBColorSpace,
      )
      // 适度提振 TripoSR 顶点色饱和度与明度，消除俯视泥灰感，贴近手办/陶土玩具色泽。
      tmpColor.getHSL(hsl)
      tmpColor.setHSL(
        hsl.h,
        Math.min(1, hsl.s * 1.28),
        Math.min(0.95, hsl.l * 1.06 + 0.015),
      )
      out[i * 3] = tmpColor.r
      out[i * 3 + 1] = tmpColor.g
      out[i * 3 + 2] = tmpColor.b
    }
    geometry.setAttribute('color', new THREE.BufferAttribute(out, 3))
  }

  geometry.computeVertexNormals()
  geometry.computeBoundingBox()
  const box = geometry.boundingBox
  let width = 1
  let height = 1
  let depth = 1
  if (box && !box.isEmpty()) {
    const cx = (box.min.x + box.max.x) / 2
    const cz = (box.min.z + box.max.z) / 2
    const minY = box.min.y
    const sx = Math.max(box.max.x - box.min.x, 1e-5)
    const sy = Math.max(box.max.y - box.min.y, 1e-5)
    const sz = Math.max(box.max.z - box.min.z, 1e-5)
    const maxDim = Math.max(sx, sy, sz)

    geometry.translate(-cx, -minY, -cz)
    geometry.scale(1 / maxDim, 1 / maxDim, 1 / maxDim)
    geometry.computeBoundingBox()
    geometry.computeBoundingSphere()

    width = sx / maxDim
    height = sy / maxDim
    depth = sz / maxDim
  }

  return { geometry, size: { width, height, depth } }
}

/**
 * 归一化 Blender 标准 glTF 导出的陶土几何体（Y-up + 法线 + Linear RGB 顶点色）：
 *   1. 保持标准右手 Y-up 坐标轴不变（不做 TripoSR 的 X↔Y 置换与二次 Gamma 变换）；
 *   2. 若 COLOR_0 为 4 通道 RGBA 则裁剪为 3 通道 RGB Float32Array，3 通道则直接复用；
 *   3. 缺失法线时自动补算平滑法线；
 *   4. 水平居中（X/Z=0）、底部严格接地（min.y=0）、最大维度等比归一至 1.0。
 */
export function normalizeBlenderClayGeometry(
  rawGeometry: THREE.BufferGeometry,
): NormalizedClayGeometry {
  const geometry = rawGeometry.clone()

  const rawColor = geometry.getAttribute('color')
  if (rawColor && rawColor.count > 0 && rawColor.itemSize !== 3) {
    const out = new Float32Array(rawColor.count * 3)
    for (let i = 0; i < rawColor.count; i += 1) {
      let r = rawColor.getX(i)
      let g = rawColor.getY(i)
      let b = rawColor.getZ(i)
      if (r > 1 || g > 1 || b > 1) {
        r /= 255
        g /= 255
        b /= 255
      }
      out[i * 3] = THREE.MathUtils.clamp(r, 0, 1)
      out[i * 3 + 1] = THREE.MathUtils.clamp(g, 0, 1)
      out[i * 3 + 2] = THREE.MathUtils.clamp(b, 0, 1)
    }
    geometry.setAttribute('color', new THREE.BufferAttribute(out, 3))
  }

  if (!geometry.getAttribute('normal')) {
    geometry.computeVertexNormals()
  }
  geometry.computeBoundingBox()
  const box = geometry.boundingBox
  let width = 1
  let height = 1
  let depth = 1
  if (box && !box.isEmpty()) {
    const cx = (box.min.x + box.max.x) / 2
    const cz = (box.min.z + box.max.z) / 2
    const minY = box.min.y
    const sx = Math.max(box.max.x - box.min.x, 1e-5)
    const sy = Math.max(box.max.y - box.min.y, 1e-5)
    const sz = Math.max(box.max.z - box.min.z, 1e-5)
    const maxDim = Math.max(sx, sy, sz)

    geometry.translate(-cx, -minY, -cz)
    geometry.scale(1 / maxDim, 1 / maxDim, 1 / maxDim)
    geometry.computeBoundingBox()
    geometry.computeBoundingSphere()

    width = sx / maxDim
    height = sy / maxDim
    depth = sz / maxDim
  }

  return { geometry, size: { width, height, depth } }
}

/** 根据运行时 Vite BASE_URL 解析 `/office-assets/...` 静态路径。 */
export function resolveOfficeAssetUrl(relativePath: string): string {
  const env = (import.meta as unknown as { env?: { BASE_URL?: string } }).env
  const base = (env?.BASE_URL || '/').replace(/\/+$/, '')
  const clean = relativePath.replace(/^\/+/, '')
  return `${base}/office-assets/${clean}`
}

function isBrowserRuntime(): boolean {
  return typeof window !== 'undefined' && typeof document !== 'undefined'
}

let gltfLoaderInstance: GLTFLoader | null = null
let textureLoaderInstance: THREE.TextureLoader | null = null

const modelCache = new Map<string, Promise<NormalizedClayGeometry | null>>()
const textureCache = new Map<string, Promise<THREE.Texture | null>>()
const assetReadyListeners = new Set<() => void>()

/** 订阅任意陶土模型或纹理异步落盘事件（微任务延后通知，确保调用方 .then 挂载 Mesh 已完成）。 */
export function subscribeClayAssetReady(listener: () => void): () => void {
  assetReadyListeners.add(listener)
  return () => {
    assetReadyListeners.delete(listener)
  }
}

function notifyClayAssetReady(): void {
  if (!assetReadyListeners.size) return
  queueMicrotask(() => {
    for (const listener of assetReadyListeners) {
      listener()
    }
  })
}

/**
 * 异步加载并缓存归一化后的陶土模型几何（模块级单飞缓存）。
 * Node 单测环境立即返回 null，不发起网络请求。
 */
export function loadClayModelAsset(modelFile: string): Promise<NormalizedClayGeometry | null> {
  if (!isBrowserRuntime()) return Promise.resolve(null)
  const key = modelFile.endsWith('.glb') ? modelFile : `${modelFile}.glb`
  const cached = modelCache.get(key)
  if (cached) return cached

  if (!gltfLoaderInstance) gltfLoaderInstance = new GLTFLoader()
  const url = resolveOfficeAssetUrl(`models/${key}`)
  const promise = gltfLoaderInstance
    .loadAsync(url)
    .then((gltf) => {
      let picked: THREE.BufferGeometry | null = null
      gltf.scene.traverse((child) => {
        if (picked) return
        const mesh = child as THREE.Mesh
        if (mesh.isMesh && mesh.geometry) {
          picked = mesh.geometry
        }
      })
      if (!picked) return null
      const pickedGeo = picked as THREE.BufferGeometry
      const isBlenderStandard = Boolean(
        pickedGeo.getAttribute('normal') || pickedGeo.getAttribute('uv'),
      )
      const normalized = isBlenderStandard
        ? normalizeBlenderClayGeometry(pickedGeo)
        : normalizeTripoGeometry(pickedGeo)
      // 释放 gltf.scene 临时持有的原始几何与材质，只保留归一化后的共享几何。
      gltf.scene.traverse((child) => {
        const mesh = child as THREE.Mesh
        if (!mesh.isMesh) return
        mesh.geometry?.dispose()
        if (Array.isArray(mesh.material)) {
          mesh.material.forEach((m) => m.dispose())
        } else {
          mesh.material?.dispose()
        }
      })
      return normalized
    })
    .catch((err) => {
      console.warn(`[office3d] 陶土模型加载失败（已回退程序化几何）: ${key}`, err)
      return null
    })
    .finally(() => {
      notifyClayAssetReady()
    })

  modelCache.set(key, promise)
  return promise
}

export interface ClayMeshCloneOptions {
  /** 目标高度（米）；与 targetWidth 二选一，优先按 targetHeight 等比缩放。 */
  targetHeight?: number
  /** 目标宽度（米）。 */
  targetWidth?: number
  /** 独立材质（需要单独调透明度的角色传 true；静态道具/家具传 false 复用共享材质）。 */
  ownMaterial?: boolean
  castShadow?: boolean
  receiveShadow?: boolean
}

export interface ClayMeshClone {
  mesh: THREE.Mesh
  /** 当 ownMaterial 为 true 时返回独立材质，供调用方随组件 dispose。 */
  material: THREE.MeshStandardMaterial
  ownMaterial: boolean
  /** 缩放后的实际包围盒尺寸（米）。 */
  worldSize: { width: number; height: number; depth: number }
}

/** 基于缓存的归一化几何创建可独立定位/缩放的陶土 Mesh。 */
export async function loadClayModelClone(
  modelFile: string,
  options: ClayMeshCloneOptions = {},
): Promise<ClayMeshClone | null> {
  const asset = await loadClayModelAsset(modelFile)
  if (!asset) return null
  const ownMaterial = options.ownMaterial === true
  const material = ownMaterial ? createClayMaterial() : getSharedClayMaterial()
  const mesh = new THREE.Mesh(asset.geometry, material)
  mesh.castShadow = options.castShadow ?? true
  mesh.receiveShadow = options.receiveShadow ?? true

  let scale = 1
  if (options.targetHeight && asset.size.height > 1e-5) {
    scale = options.targetHeight / asset.size.height
  } else if (options.targetWidth && asset.size.width > 1e-5) {
    scale = options.targetWidth / asset.size.width
  }
  mesh.scale.setScalar(scale)

  return {
    mesh,
    material,
    ownMaterial,
    worldSize: {
      width: asset.size.width * scale,
      height: asset.size.height * scale,
      depth: asset.size.depth * scale,
    },
  }
}

/** 异步加载并缓存环境 PNG 纹理（地毯 / 窗外绿化）。 */
export function loadOfficeTexture(
  textureFile: string,
  options: { repeat?: [number, number] } = {},
): Promise<THREE.Texture | null> {
  if (!isBrowserRuntime()) return Promise.resolve(null)
  const cacheKey = options.repeat
    ? `${textureFile}@${options.repeat[0]}x${options.repeat[1]}`
    : textureFile
  const cached = textureCache.get(cacheKey)
  if (cached) return cached

  if (!textureLoaderInstance) textureLoaderInstance = new THREE.TextureLoader()
  const url = resolveOfficeAssetUrl(`textures/${textureFile}`)
  const promise = textureLoaderInstance
    .loadAsync(url)
    .then((tex) => {
      tex.colorSpace = THREE.SRGBColorSpace
      if (options.repeat) {
        tex.wrapS = THREE.RepeatWrapping
        tex.wrapT = THREE.RepeatWrapping
        tex.repeat.set(options.repeat[0], options.repeat[1])
      }
      tex.needsUpdate = true
      return tex
    })
    .catch((err) => {
      console.warn(`[office3d] 环境纹理加载失败（已回退程序化贴图）: ${textureFile}`, err)
      return null
    })
    .finally(() => {
      notifyClayAssetReady()
    })

  textureCache.set(cacheKey, promise)
  return promise
}
