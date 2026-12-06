import assert from 'node:assert/strict'
import test from 'node:test'

import * as THREE from 'three'

import {
  computeSignedVolume,
  createClayMaterial,
  loadClayModelAsset,
  loadOfficeTexture,
  normalizeBlenderClayGeometry,
  normalizeTripoGeometry,
  resolveOfficeAssetUrl,
} from './OfficeAssetLoader.ts'
import { CLAY_PET_SLUGS, resolvePetModelSlug } from './AvatarBuilder.ts'
import { JOB_PROP_MODELS, OFFICE_JOB_CATEGORIES } from './OfficeJobProps.ts'

test('normalizeTripoGeometry：置换 TripoSR 坐标轴、扶正负体积绕序并严格接地到 y=0', () => {
  // 构造一个模拟 TripoSR 输出的立方体：X_raw∈[-0.4, +0.6]（高）、Y_raw∈[-0.2, +0.2]（宽）、Z_raw∈[-0.1, +0.3]
  const raw = new THREE.BoxGeometry(1.0, 0.4, 0.4)
  raw.translate(0.1, 0.0, 0.1)
  // 翻转绕序模拟 TripoSR marching cubes 的负有向体积（CW）
  const idx = raw.getIndex()
  assert.ok(idx)
  for (let i = 0; i + 2 < idx.count; i += 3) {
    const a = idx.getX(i + 1)
    const b = idx.getX(i + 2)
    idx.setX(i + 1, b)
    idx.setX(i + 2, a)
  }
  assert.ok(computeSignedVolume(raw) < 0, '前置条件：原始网格应为负有向体积')

  // 附加 4 通道 sRGB 顶点色（模拟 TripoSR COLOR_0 VEC4/Uint8）
  const count = raw.getAttribute('position').count
  const rgba = new Uint8Array(count * 4)
  for (let i = 0; i < count; i += 1) {
    rgba[i * 4] = 200
    rgba[i * 4 + 1] = 120
    rgba[i * 4 + 2] = 64
    rgba[i * 4 + 3] = 255
  }
  raw.setAttribute('color', new THREE.BufferAttribute(rgba, 4, true))

  const normalized = normalizeTripoGeometry(raw)
  try {
    // 1. 绕序必须被扶正为正体积（右手逆时针外法线）
    assert.ok(
      computeSignedVolume(normalized.geometry) > 0,
      '归一化后必须为正有向体积',
    )
    // 2. X_raw(1.0) -> Y_three(height=1.0)，底部 min.y = 0，水平居中
    const box = normalized.geometry.boundingBox
    assert.ok(box)
    assert.ok(Math.abs(box.min.y) < 1e-5, `底部必须接地到 0，实际 ${box.min.y}`)
    assert.ok(Math.abs(box.max.y - 1.0) < 1e-5, `最高点应为 1.0，实际 ${box.max.y}`)
    assert.ok(Math.abs((box.min.x + box.max.x) / 2) < 1e-5, 'X 必须居中')
    assert.ok(Math.abs((box.min.z + box.max.z) / 2) < 1e-5, 'Z 必须居中')
    assert.ok(Math.abs(normalized.size.height - 1.0) < 1e-5)
    assert.ok(Math.abs(normalized.size.width - 0.4) < 1e-5)
    assert.ok(Math.abs(normalized.size.depth - 0.4) < 1e-5)

    // 3. 顶点色必须规整为 3 通道 Linear RGB（sRGB 200/255 经 gamma 转线性后显著低于原始 0.78）
    const colorAttr = normalized.geometry.getAttribute('color')
    assert.equal(colorAttr.itemSize, 3, '顶点色必须规整为 3 通道 RGB')
    assert.ok(colorAttr.getX(0) > 0.2 && colorAttr.getX(0) < 0.85, 'sRGB -> Linear 转换与玩具色彩提振应在合理区间')

    // 4. 必须生成平滑顶点法线
    const normalAttr = normalized.geometry.getAttribute('normal')
    assert.ok(normalAttr && normalAttr.count === count)
  } finally {
    raw.dispose()
    normalized.geometry.dispose()
  }
})

test('createClayMaterial 符合陶土玩具材质参数', () => {
  const mat = createClayMaterial()
  try {
    assert.equal(mat.vertexColors, true)
    assert.ok(mat.roughness >= 0.7 && mat.roughness <= 0.9)
    assert.ok(mat.metalness <= 0.05)
    assert.ok(mat.envMapIntensity >= 0.3)
  } finally {
    mat.dispose()
  }
})

test('Node 无浏览器环境下异步加载器安全降级为 null 且路径拼接正确', async () => {
  assert.equal(resolveOfficeAssetUrl('models/red-panda.glb'), '/office-assets/models/red-panda.glb')
  assert.equal(resolveOfficeAssetUrl('/textures/carpet-texture.png'), '/office-assets/textures/carpet-texture.png')
  assert.equal(await loadClayModelAsset('red-panda.glb'), null)
  assert.equal(await loadOfficeTexture('carpet-texture.png'), null)
})

test('8 款陶土动物模型与 8 类岗位道具 .glb 映射完整无遗漏', () => {
  const reached = new Set<string>()
  for (const variant of ['red_panda', 'rabbit', 'panda', 'shiba', 'orange_cat']) {
    reached.add(resolvePetModelSlug(variant, 0))
  }
  for (let colorIndex = 0; colorIndex < 6; colorIndex += 1) {
    reached.add(resolvePetModelSlug('fox', colorIndex))
  }
  assert.equal(reached.size, CLAY_PET_SLUGS.length, '必须覆盖全部 8 款动物 .glb')
  for (const slug of CLAY_PET_SLUGS) {
    assert.ok(reached.has(slug), `缺少动物模型映射: ${slug}`)
  }

  for (const cat of OFFICE_JOB_CATEGORIES) {
    const spec = JOB_PROP_MODELS[cat]
    assert.ok(spec && spec.file.endsWith('.glb'), `岗位 ${cat} 必须映射 .glb 道具`)
    assert.ok(spec.height > 0.1 && spec.height < 0.6, `岗位 ${cat} 道具高度异常: ${spec.height}`)
  }
})

test('normalizeBlenderClayGeometry：保持 Blender 标准 Y-up 坐标轴不翻转且保留线性顶点色', () => {
  const raw = new THREE.BoxGeometry(0.8, 1.6, 0.4)
  raw.translate(0.2, 0.5, -0.3)
  const count = raw.getAttribute('position').count
  const rgb = new Float32Array(count * 3)
  for (let i = 0; i < count; i += 1) {
    rgb[i * 3] = 0.83
    rgb[i * 3 + 1] = 0.58
    rgb[i * 3 + 2] = 0.28
  }
  raw.setAttribute('color', new THREE.BufferAttribute(rgb, 3))

  const normalized = normalizeBlenderClayGeometry(raw)
  try {
    const box = normalized.geometry.boundingBox
    assert.ok(box)
    assert.ok(Math.abs(box.min.y) < 1e-5, '底部必须接地到 y=0')
    assert.ok(Math.abs(normalized.size.height - 1.0) < 1e-5, 'Y 轴最大维度归一为 1.0（未与 X 轴互换）')
    assert.ok(Math.abs(normalized.size.width - 0.5) < 1e-5, 'X 轴宽度比例保持 0.8/1.6 = 0.5')
    assert.ok(Math.abs(normalized.size.depth - 0.25) < 1e-5, 'Z 轴深度比例保持 0.4/1.6 = 0.25')
    const colorAttr = normalized.geometry.getAttribute('color')
    assert.equal(colorAttr.itemSize, 3)
    assert.ok(Math.abs(colorAttr.getX(0) - 0.83) < 1e-4, '线性 RGB 顶点色不得被重复 Gamma 压暗')
  } finally {
    raw.dispose()
    normalized.geometry.dispose()
  }
})
