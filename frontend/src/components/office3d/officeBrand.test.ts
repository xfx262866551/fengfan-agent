import assert from 'node:assert/strict'
import test from 'node:test'

// 任务187/A98：3D 品牌视觉的纯逻辑部分（颜色规范化与品牌版本）。
//
// 这里不 import three：品牌层本身要靠 WebGL 单测不划算，但「主色是否被
// 规范化」「品牌版本是否会变化」这两条规则可以纯函数断言，而且它们正是
// 最容易出问题的点（非法主色喂给 three 会直接抛错；品牌版本不变则改了品牌
// 场景不刷新）。

import {
  DEFAULT_ACCENT_COLOR,
  brandInputFrom,
  brandVersionOf,
  normalizeAccentColor,
} from '../../components/office3d/OfficeBrandRenderer.ts'

test('主色规范化：合法 6 位 Hex 原样（小写），非法值回落默认色', () => {
  assert.equal(normalizeAccentColor('#0052D9'), '#0052d9')
  assert.equal(normalizeAccentColor('#12abef'), '#12abef')
  // 各种非法输入都必须回落，绝不能把非法值传给 three。
  for (const bad of ['', 'red', '#12345', '#1234567', 'rgb(1,2,3)', 'javascript:alert(1)']) {
    assert.equal(normalizeAccentColor(bad), DEFAULT_ACCENT_COLOR, `非法主色 ${bad} 必须回落`)
  }
  assert.equal(normalizeAccentColor(undefined), DEFAULT_ACCENT_COLOR)
})

test('品牌版本：名称/标语/主色/Logo 任一变化都会改变版本', () => {
  const base = { name: '风帆科技', slogan: '让知识流动', accentColor: '#0052d9', logoUrl: '' }
  const first = brandVersionOf(base)
  assert.equal(brandVersionOf({ ...base }), first, '同内容版本必须一致')
  assert.notEqual(brandVersionOf({ ...base, name: '风帆集团' }), first, '改名必须改版本')
  assert.notEqual(brandVersionOf({ ...base, slogan: '新标语' }), first, '改标语必须改版本')
  assert.notEqual(brandVersionOf({ ...base, accentColor: '#ff0000' }), first, '改主色必须改版本')
  assert.notEqual(brandVersionOf({ ...base, logoUrl: '/logo/x' }), first, '换 Logo 必须改版本')
})

test('品牌版本：空品牌是稳定常量（不会每次渲染都变）', () => {
  assert.equal(brandVersionOf(null), brandVersionOf(undefined))
  // 空品牌仍带默认主色（渲染需要它），但必须是稳定常量而非随机值。
  assert.equal(brandVersionOf({}), brandVersionOf({}))
  assert.equal(brandVersionOf({}), `||${DEFAULT_ACCENT_COLOR}|`)
})

test('白名单 DTO → 渲染输入：字段名映射正确，缺字段不报错', () => {
  assert.deepEqual(
    brandInputFrom({
      name: '风帆科技',
      slogan: '让知识流动',
      accent_color: '#0052d9',
      logo_url: '/api/v1/tenants/1/office/brand/logo/f1',
      theme_preset: 'modern_blue',
    }),
    {
      name: '风帆科技',
      slogan: '让知识流动',
      accentColor: '#0052d9',
      logoUrl: '/api/v1/tenants/1/office/brand/logo/f1',
    },
  )
  assert.deepEqual(brandInputFrom(null), {})
  assert.deepEqual(brandInputFrom(undefined), {})
})
