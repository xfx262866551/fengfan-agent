import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

// 任务187/A98：3D 品牌视觉的纯逻辑部分（颜色规范化与品牌版本）。
//
// 这里不 import three：品牌层本身要靠 WebGL 单测不划算，但「主色是否被
// 规范化」「品牌版本是否会变化」这两条规则可以纯函数断言，而且它们正是
// 最容易出问题的点（非法主色喂给 three 会直接抛错；品牌版本不变则改了品牌
// 场景不刷新）。
//
// 任务186/187 复核返工 P2-1②：这些纯逻辑已从 OfficeBrandRenderer.ts 拆到
// officeBrandModel.ts（零 three），本测试也从后者导入 —— 若哪天有人把
// three 重新塞回来，测试进程会先炸。

import {
  DEFAULT_ACCENT_COLOR,
  brandInputFrom,
  brandVersionOf,
  closeLogoBitmap,
  loadLogoBitmap,
  logoRequestHeaders,
  normalizeAccentColor,
  resolveLogoRequestUrl,
} from '../../components/office3d/officeBrandModel.ts'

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

// ---------------------------------------------------------------------------
// 任务186/187 复核返工 P1-4：Logo 请求必须带 X-Tenant-ID 与 API 前缀。
//
// 缺陷原貌：`loadLogoBitmap` 只发 Bearer，且直接把后端的 `/api/v1/...`
// 塞给 fetch；在子路径部署（getApiBaseUrl 非空）下请求打到站点根 → 404，
// 多租户下又缺 X-Tenant-ID → 403。品牌层因此永远回落帆标（"改了 logo 不生效"）。
// ---------------------------------------------------------------------------

test('Logo 请求地址补 API 前缀：相对路径拼接，绝对 URL 原样保留', () => {
  assert.equal(
    resolveLogoRequestUrl('/api/v1/tenants/1/office/brand/logo/f1', '/app/weknora'),
    '/app/weknora/api/v1/tenants/1/office/brand/logo/f1',
  )
  // 无前缀部署（根路径）时保持原样，不能拼出 `//api/...`。
  assert.equal(
    resolveLogoRequestUrl('/api/v1/tenants/1/office/brand/logo/f1', ''),
    '/api/v1/tenants/1/office/brand/logo/f1',
  )
  // 末尾斜杠要归一，否则会出现 `//api/...`。
  assert.equal(
    resolveLogoRequestUrl('/api/v1/x', '/app/weknora/'),
    '/app/weknora/api/v1/x',
  )
  // 外链/data URL 不再拼接。
  assert.equal(resolveLogoRequestUrl('https://cdn.example.com/logo.png', '/app'), 'https://cdn.example.com/logo.png')
  assert.equal(resolveLogoRequestUrl('data:image/png;base64,AAA', '/app'), 'data:image/png;base64,AAA')
  assert.equal(resolveLogoRequestUrl('', '/app'), '')
})

test('Logo 请求头：优先 weknora_selected_tenant_id，兜底传入 tenantId', () => {
  assert.deepEqual(
    logoRequestHeaders(1, { token: 'tk', selectedTenantId: '11' }),
    { Authorization: 'Bearer tk', 'X-Tenant-ID': '11' },
  )
  // 没有选中租户时用传入的 tenantId 兜底（不能不发这个头）。
  assert.deepEqual(
    logoRequestHeaders(7, { token: 'tk', selectedTenantId: '' }),
    { Authorization: 'Bearer tk', 'X-Tenant-ID': '7' },
  )
  // 两者都没有：不发 X-Tenant-ID（避免发出空串被后端当成非法租户）。
  assert.deepEqual(logoRequestHeaders(undefined, {}), {})
})

test('loadLogoBitmap 实际发出的请求带前缀、Bearer 与 X-Tenant-ID', async () => {
  const calls: Array<{ url: string; init?: RequestInit }> = []
  const fetchImpl = (async (url: string, init?: RequestInit) => {
    calls.push({ url, init })
    return new Response('png-bytes', { headers: { 'Content-Type': 'image/png' } })
  }) as unknown as typeof fetch
  const bitmap = { width: 32, height: 16 } as unknown as ImageBitmap
  let bitmapCalls = 0

  const result = await loadLogoBitmap('/api/v1/tenants/1/office/brand/logo/f1', {
    tenantId: 1,
    baseUrl: '/app/weknora',
    context: { token: 'tk', selectedTenantId: '11' },
    fetchImpl,
    createBitmapImpl: async () => {
      bitmapCalls += 1
      return bitmap
    },
  })

  assert.equal(result, bitmap)
  assert.equal(bitmapCalls, 1)
  assert.equal(calls.length, 1)
  assert.equal(calls[0]?.url, '/app/weknora/api/v1/tenants/1/office/brand/logo/f1')
  const headers = calls[0]?.init?.headers as Record<string, string>
  assert.equal(headers.Authorization, 'Bearer tk')
  assert.equal(headers['X-Tenant-ID'], '11')
  assert.equal(calls[0]?.init?.credentials, 'same-origin')
})

test('loadLogoBitmap 失败一律返回 null（非 2xx / 非位图 / 网络异常）', async () => {
  const bitmap = { width: 1, height: 1 } as unknown as ImageBitmap
  const makeImpl = (response: Response): typeof fetch =>
    (async () => response) as unknown as typeof fetch

  assert.equal(
    await loadLogoBitmap('/api/v1/x', {
      fetchImpl: makeImpl(new Response('no', { status: 403 })),
      createBitmapImpl: async () => bitmap,
    }),
    null,
    '非 2xx 必须回落帆标',
  )
  assert.equal(
    await loadLogoBitmap('/api/v1/x', {
      fetchImpl: makeImpl(new Response('<svg/>', { headers: { 'Content-Type': 'image/svg+xml' } })),
      createBitmapImpl: async () => bitmap,
    }),
    null,
    'SVG 必须被拒绝（防脚本注入 canvas）',
  )
  assert.equal(
    await loadLogoBitmap('/api/v1/x', {
      fetchImpl: (async () => {
        throw new Error('network down')
      }) as unknown as typeof fetch,
      createBitmapImpl: async () => bitmap,
    }),
    null,
    '网络异常不得冒泡',
  )
})

test('closeLogoBitmap 释放 ImageBitmap 且对 null / 无 close 的实现安全', () => {
  let closed = 0
  const fake = {
    width: 4,
    height: 4,
    close: () => {
      closed += 1
    },
  } as unknown as Parameters<typeof closeLogoBitmap>[0]
  closeLogoBitmap(fake)
  assert.equal(closed, 1, '替换/卸载时必须 close 旧位图')
  // null / 普通 CanvasImageSource 不抛错（HTMLImageElement 没有 close）。
  assert.doesNotThrow(() => closeLogoBitmap(null))
  assert.doesNotThrow(() => closeLogoBitmap({ width: 1, height: 1 } as never))
})

test('officeBrandModel 不依赖 three：视图可按需静态引入品牌工具', () => {
  const source = readFileSync(
    new URL('./officeBrandModel.ts', import.meta.url),
    'utf8',
  )
  const imports = [...source.matchAll(/from\s+['"]([^'"]+)['"]/g)].map((m) => m[1])
  assert.ok(!imports.includes('three'), 'officeBrandModel 不得 import three（会破坏懒加载）')
  for (const spec of imports) {
    assert.ok(
      !/(^|\/)Office(Scene|RoomBuilder|BrandRenderer|WorkstationGrid|CampusBuilder)$/.test(spec),
      `不得静态依赖 three 场景模块：${spec}`,
    )
  }
  // 视图组件必须从零 three 的模型层取品牌工具。
  const view = readFileSync(
    new URL('../../views/platform/OfficeCollaborationView.vue', import.meta.url),
    'utf8',
  )
  assert.match(
    view,
    /from '@\/components\/office3d\/officeBrandModel'/,
    '视图必须从 officeBrandModel 引入品牌工具（而非 OfficeBrandRenderer）',
  )
})
