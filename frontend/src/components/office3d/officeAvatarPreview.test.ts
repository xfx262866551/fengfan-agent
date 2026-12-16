import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

import {
  OFFICE_AVATAR_CATALOG,
  OFFICE_DEFAULT_SELF_HUMAN_ID,
  OFFICE_DEFAULT_SELF_PET_ID,
  resolveAvatarPreviewTarget,
  resolveDefaultSelfAvatarOption,
  resolveOfficeAvatarThumbUrl,
} from './officeCampusModel.ts'

const HERE = path.dirname(fileURLToPath(import.meta.url))
const PUBLIC_OFFICE_ASSETS = path.resolve(HERE, '../../../public/office-assets')

test('19 款 Q 版形象均具备对应 WebP 静态缩略图且磁盘资产齐全', () => {
  assert.equal(OFFICE_AVATAR_CATALOG.length, 19)
  for (const item of OFFICE_AVATAR_CATALOG) {
    const expectedThumb = `thumbs/${item.modelFile.replace(/\.glb$/i, '')}.webp`
    assert.equal(item.thumbFile, expectedThumb, `${item.id} thumbFile 应与 modelFile 对称`)
    const fullPath = path.join(PUBLIC_OFFICE_ASSETS, item.thumbFile)
    assert.equal(fs.existsSync(fullPath), true, `缺少静态缩略图: ${item.thumbFile}`)
    assert.ok(fs.statSync(fullPath).size > 500, `静态缩略图体积异常过小: ${item.thumbFile}`)
  }
})

test('resolveOfficeAvatarThumbUrl 正确处理不同 BASE_URL 前缀', () => {
  const sample = OFFICE_AVATAR_CATALOG[0]!
  assert.equal(
    resolveOfficeAvatarThumbUrl(sample, '/'),
    `/office-assets/${sample.thumbFile}`,
  )
  assert.equal(
    resolveOfficeAvatarThumbUrl(sample, '/app/'),
    `/app/office-assets/${sample.thumbFile}`,
  )
  assert.equal(
    resolveOfficeAvatarThumbUrl('/thumbs/shiba-inu.webp', ''),
    '/office-assets/thumbs/shiba-inu.webp',
  )
})

test('resolveDefaultSelfAvatarOption 按全局皮肤返回真实默认分配形象', () => {
  assert.equal(resolveDefaultSelfAvatarOption('human').id, OFFICE_DEFAULT_SELF_HUMAN_ID)
  assert.equal(resolveDefaultSelfAvatarOption('humanoid').id, OFFICE_DEFAULT_SELF_HUMAN_ID)
  assert.equal(resolveDefaultSelfAvatarOption('pet').id, OFFICE_DEFAULT_SELF_PET_ID)
  assert.equal(resolveDefaultSelfAvatarOption('pets').id, OFFICE_DEFAULT_SELF_PET_ID)
  assert.equal(resolveDefaultSelfAvatarOption().id, 'avatar-01-hoodie')
})

test('resolveAvatarPreviewTarget 正确处理悬停优先、移出回退与跟随系统分配', () => {
  // 1. 悬停指定形象优先于当前已选
  const hovered = resolveAvatarPreviewTarget({
    hoveredVariant: 'pet:corgi',
    selectedVariant: 'avatar-02-beret',
    skinMode: 'human',
  })
  assert.equal(hovered.source, 'hover')
  assert.equal(hovered.isSystemDefault, false)
  assert.equal(hovered.option.id, 'pet:corgi')

  // 2. 移出悬停后回到当前已选
  const selected = resolveAvatarPreviewTarget({
    hoveredVariant: null,
    selectedVariant: 'avatar-02-beret',
    skinMode: 'human',
  })
  assert.equal(selected.source, 'selected')
  assert.equal(selected.isSystemDefault, false)
  assert.equal(selected.option.id, 'avatar-02-beret')

  // 3. 选中跟随系统分配（空字符串）按皮肤模式展示真实默认模型并标记 isSystemDefault
  const defaultPet = resolveAvatarPreviewTarget({
    hoveredVariant: null,
    selectedVariant: '',
    skinMode: 'pet',
  })
  assert.equal(defaultPet.source, 'selected')
  assert.equal(defaultPet.isSystemDefault, true)
  assert.equal(defaultPet.option.id, 'pet:shiba-inu')

  // 4. 悬停在“跟随全局自动分配”按钮（hoveredVariant === ''）时同样展示真实默认分配
  const hoverDefaultHuman = resolveAvatarPreviewTarget({
    hoveredVariant: '',
    selectedVariant: 'pet:panda',
    skinMode: 'human',
  })
  assert.equal(hoverDefaultHuman.source, 'hover')
  assert.equal(hoverDefaultHuman.isSystemDefault, true)
  assert.equal(hoverDefaultHuman.option.id, 'avatar-01-hoodie')

  // 5. 兼容历史 pet alias
  const legacy = resolveAvatarPreviewTarget({
    hoveredVariant: 'fox',
    selectedVariant: '',
    skinMode: 'human',
  })
  assert.equal(legacy.option.id, 'pet:shiba-inu')
  assert.equal(legacy.isSystemDefault, false)
})

test('3D 预览组件遵守 three 懒加载、资源释放与防抖交互契约', () => {
  const stageSrc = fs.readFileSync(path.join(HERE, 'OfficeAvatarPreviewStage.vue'), 'utf8')
  const modalSrc = fs.readFileSync(path.join(HERE, 'OfficeCrudModals.vue'), 'utf8')

  assert.equal(/from\s+['"]three['"]/.test(stageSrc), false, 'OfficeAvatarPreviewStage 不得静态导入 three')
  assert.equal(stageSrc.includes("import('three')"), true, 'OfficeAvatarPreviewStage 须动态 import("three")')
  assert.equal(stageSrc.includes('renderer.dispose()'), true, '卸载时须释放 WebGLRenderer')
  assert.equal(stageSrc.includes('prefers-reduced-motion'), true, '须尊重减弱动态偏好')

  assert.equal(/from\s+['"]three['"]/.test(modalSrc), false, 'OfficeCrudModals 不得静态导入 three')
  assert.equal(modalSrc.includes('OfficeAvatarPreviewStage'), true, 'OfficeCrudModals 须集成 3D 预览台')
  assert.equal(modalSrc.includes('AVATAR_HOVER_DEBOUNCE_MS = 120'), true, '悬停预览须配置 120ms 防抖')
  assert.equal(modalSrc.includes('@mouseleave="clearHoverPreview"'), true, '移出网格须回退当前已选')
})
