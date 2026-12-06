import assert from 'node:assert/strict'
import test from 'node:test'

import {
  CAMPUS_ZONE_STYLE_OPTIONS,
  OFFICE_AVATAR_CATALOG,
  resolveCampusZoneStyle,
  resolveOfficeAvatarOption,
} from './officeCampusModel.ts'
import { resolveRoomLayoutSpec } from './officeSimEngine.ts'

test('阶段9B：12 / 24 / 36 / 48 席大部门动态扩房布局规格齐全且工位数准确', () => {
  assert.equal(resolveRoomLayoutSpec(4, 2).deskCount, 4)
  assert.equal(resolveRoomLayoutSpec(8, 5).deskCount, 8)
  assert.equal(resolveRoomLayoutSpec(12, 10).deskCount, 12)
  assert.equal(resolveRoomLayoutSpec(24, 18).deskCount, 24)
  assert.equal(resolveRoomLayoutSpec(36, 28).deskCount, 36)
  assert.equal(resolveRoomLayoutSpec(48, 42).deskCount, 48)
  // 超编保护：额定 8 人但实际在场 24 人时自动扩至 24 席翼厅，零拥挤穿模
  assert.equal(resolveRoomLayoutSpec(8, 24).deskCount, 24)
})

test('阶段9B：8 套去 AI 味建筑空间模板与专属 Blender 主景一一映射', () => {
  assert.equal(CAMPUS_ZONE_STYLE_OPTIONS.length, 8)
  const setpieces = new Set(CAMPUS_ZONE_STYLE_OPTIONS.map((o) => o.setpieceModel))
  assert.equal(setpieces.size, 8, '8 套空间模板必须各自拥有互不重复的 Blender 主景 .glb')
  assert.equal(resolveCampusZoneStyle({ is_hq: true, name: '总部' }), 'executive_oak')
  assert.equal(resolveCampusZoneStyle({ name: '品牌短视频新媒体组' }), 'media_studio')
  assert.equal(resolveCampusZoneStyle({ name: '法务风控与财务审计部' }), 'finance_vault')
  assert.equal(resolveCampusZoneStyle({ name: '产品共创与战略部' }), 'product_atelier')
  assert.equal(resolveCampusZoneStyle({ name: '人力资源与企业文化部' }), 'hr_bookcafe')
  assert.equal(resolveCampusZoneStyle({ name: '客户运营指挥中心' }), 'ops_command')
})

test('阶段9C：10 款 Blender 设计师手办真人形象 + 8 款萌宠目录完整且白名单解析准确', () => {
  const humans = OFFICE_AVATAR_CATALOG.filter((a) => a.kind === 'human')
  const pets = OFFICE_AVATAR_CATALOG.filter((a) => a.kind === 'pet')
  assert.equal(humans.length, 10)
  assert.equal(pets.length, 9)
  assert.equal(resolveOfficeAvatarOption('avatar-02-beret')?.modelFile, 'avatar-02-beret.glb')
  assert.equal(resolveOfficeAvatarOption('avatar-10-hanfu')?.modelFile, 'avatar-10-hanfu.glb')
  assert.equal(resolveOfficeAvatarOption('pet:shiba-inu')?.modelFile, 'shiba-inu.glb')
  assert.equal(resolveOfficeAvatarOption('pet:panda')?.modelFile, 'panda.glb')
  assert.equal(resolveOfficeAvatarOption('pet:capybara')?.modelFile, 'capybara.glb')
  assert.equal(resolveOfficeAvatarOption('fox')?.modelFile, 'shiba-inu.glb')
  assert.equal(resolveOfficeAvatarOption('../evil.glb'), null)
})
