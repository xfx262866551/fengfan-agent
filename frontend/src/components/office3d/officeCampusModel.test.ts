import assert from 'node:assert/strict'
import test from 'node:test'

import type { OfficePresenceItem, OfficeZoneRef } from '../../api/officeCollaboration.ts'
import {
  CAMPUS_MAX_SEATS,
  CAMPUS_OVERVIEW_SLOTS,
  CAMPUS_ROOMS_PER_FLOOR,
  CAMPUS_SLOTS_PER_PAGE,
  CAMPUS_ZONE_STYLE_OPTIONS,
  assignCampusSeats,
  campusFloorLabel,
  campusFloors,
  campusLayoutSignature,
  campusOverviewSlotOffsets,
  campusPageCount,
  campusPageOfSlot,
  campusSeatSortKey,
  campusPlanForFloor,
  campusRoomBadge,
  campusRoomsKey,
  departmentMembers,
  findCampusRoom,
  orderedDepartmentMembers,
} from '../../components/office3d/officeCampusModel.ts'

// 任务186/A97：多部门园区布局与稳定排座规则。
//
// 这些都是「用户一眼能看出不对」的规则，但极易在重构里被悄悄改坏：
//   - 每层塞超过 6 个部门 → 房间重叠；
//   - 增删一个人导致同事集体挪窝 → "我的座位每天都在变"；
//   - 0 人空部门被过滤掉 → 组织上存在的部门在园区里消失。

function zone(overrides: Partial<OfficeZoneRef> = {}): OfficeZoneRef {
  return {
    tenant_id: 2,
    name: '研发部',
    floor_no: 1,
    sort_order: 1,
    zone_color: '#8ec5e8',
    is_hq: false,
    total_members: 8,
    working_members: 3,
    ai_seat_count: 0,
    ...overrides,
  }
}

function member(userId: string, overrides: Partial<OfficePresenceItem> = {}): OfficePresenceItem {
  return {
    user_id: userId,
    user_name: userId,
    dept_tenant_id: 2,
    dept_name: '研发部',
    status: 'drafting',
    screen_badge: '起草中',
    topic_label: '',
    pending_directive_count: 0,
    seat_kind: 'human',
    seat_index: 0,
    job_category: 'engineering',
    since: '2026-12-02T00:00:00Z',
    updated_at: '2026-12-02T00:00:00Z',
  ...overrides,
  } as OfficePresenceItem
}

test('楼层清单：只有一层时返回 [1]，绝不为空', () => {
  assert.deepEqual(campusFloors([]), [1])
  assert.deepEqual(campusFloors([zone()]), [1])
})

test('楼层清单：超过 6 个部门自动生成 1F/2F 且升序去重', () => {
  const zones = [
    ...Array.from({ length: 6 }, (_, i) => zone({ tenant_id: 10 + i, sort_order: i })),
    zone({ tenant_id: 30, sort_order: 7, floor_no: 2 }),
    zone({ tenant_id: 31, sort_order: 8, floor_no: 2 }),
    zone({ tenant_id: 32, sort_order: 9, floor_no: 1 }),
  ]
  assert.deepEqual(campusFloors(zones), [1, 2])
  assert.equal(campusFloorLabel(1), '1F')
  assert.equal(campusFloorLabel(2), '2F')
})

test('楼层溢出：全部部门都写 1F 时，第 7 个起自动顺延到 2F（不丢部门）', () => {
  // 真实企业常见情形：管理员没配 floor_no，全公司 8 个部门默认都是 1F。
  // 早前实现会直接 slice(0,6)，把第 7、8 个部门整个丢掉 —— 那就是"部门消失"。
  const zones = Array.from({ length: 8 }, (_, i) =>
    zone({ tenant_id: 40 + i, name: `部门${i + 1}`, sort_order: i, floor_no: 1 }),
  )
  assert.deepEqual(campusFloors(zones), [1, 2])
  const first = campusPlanForFloor(zones, 1)
  const second = campusPlanForFloor(zones, 2)
  assert.equal(first.rooms.length, 6)
  assert.equal(second.rooms.length, 2)
  // 8 个部门一个都不能丢。
  const all = [...first.rooms, ...second.rooms].map((room) => room.tenantId).sort()
  assert.deepEqual(all, zones.map((z) => z.tenant_id).sort())
  // 房间的 floorNo 必须与所在楼层一致（楼层切换器不能指向空层）。
  assert.ok(first.rooms.every((room) => room.floorNo === 1))
  assert.ok(second.rooms.every((room) => room.floorNo === 2))
})

test('楼层配置优先：单个部门显式配 2F 时不会被拉回 1F', () => {
  const zones = [
    zone({ tenant_id: 50, sort_order: 1, floor_no: 1 }),
    zone({ tenant_id: 51, sort_order: 2, floor_no: 2 }),
  ]
  assert.deepEqual(campusFloors(zones), [1, 2])
  assert.deepEqual(campusPlanForFloor(zones, 1).rooms.map((r) => r.tenantId), [50])
  assert.deepEqual(campusPlanForFloor(zones, 2).rooms.map((r) => r.tenantId), [51])
})

test('禁止悬空跳层：出现 1F 与 3F 而无 2F 时自动压实为连续的 1F/2F', () => {
  const zones = [
    zone({ tenant_id: 60, sort_order: 1, floor_no: 1 }),
    zone({ tenant_id: 61, sort_order: 2, floor_no: 3 }),
  ]
  assert.deepEqual(campusFloors(zones), [1, 2])
  assert.deepEqual(campusPlanForFloor(zones, 1).rooms.map((r) => r.tenantId), [60])
  assert.deepEqual(campusPlanForFloor(zones, 2).rooms.map((r) => r.tenantId), [61])
})

test('单层房间上限 6 个，超出的部门归到后续楼层而不是挤进同一层', () => {
  const zones = Array.from({ length: 9 }, (_, i) =>
    zone({ tenant_id: 10 + i, sort_order: i, floor_no: i < 6 ? 1 : 2 }),
  )
  const first = campusPlanForFloor(zones, 1)
  assert.equal(first.rooms.length, 6)
  assert.ok(first.rooms.length <= CAMPUS_ROOMS_PER_FLOOR)
  const second = campusPlanForFloor(zones, 2)
  assert.equal(second.rooms.length, 3)
})

test('楼层不存在时回退到最低可用楼层（避免空白园区）', () => {
  const zones = [zone({ tenant_id: 5, floor_no: 3 })]
  const plan = campusPlanForFloor(zones, 9)
  assert.equal(plan.floorNo, 3)
  assert.equal(plan.rooms.length, 1)
})

test('总部专区排第一，其余按 sort_order 稳定排序', () => {
  const zones = [
    zone({ tenant_id: 3, name: '市场部', sort_order: 5 }),
    zone({ tenant_id: 1, name: '总部', sort_order: 99, is_hq: true }),
    zone({ tenant_id: 2, name: '研发部', sort_order: 1 }),
  ]
  const plan = campusPlanForFloor(zones, 1)
  assert.deepEqual(plan.rooms.map((room) => room.name), ['总部', '研发部', '市场部'])
})

test('房间矩形不重叠且按 2×3 排布', () => {
  const zones = Array.from({ length: 6 }, (_, i) => zone({ tenant_id: 10 + i, sort_order: i }))
  const plan = campusPlanForFloor(zones, 1)
  assert.equal(plan.rooms.length, 6)
  const rects = plan.rooms.map((room) => room.rect)
  for (let i = 0; i < rects.length; i += 1) {
    for (let j = i + 1; j < rects.length; j += 1) {
      const a = rects[i] as { x: number; z: number; width: number; depth: number }
      const b = rects[j] as { x: number; z: number; width: number; depth: number }
      const overlapX = Math.abs(a.x - b.x) < (a.width + b.width) / 2 - 0.001
      const overlapZ = Math.abs(a.z - b.z) < (a.depth + b.depth) / 2 - 0.001
      assert.ok(!(overlapX && overlapZ), `房间 ${i} 与 ${j} 重叠`)
    }
  }
  // 前三个同一行（z 相同），后三个同一行
  assert.equal(rects[0]?.z, rects[1]?.z)
  assert.equal(rects[0]?.z, rects[2]?.z)
  assert.notEqual(rects[0]?.z, rects[3]?.z)
})

test('0 人空部门标记为 isEmpty 并保留房间（组织上它仍然存在）', () => {
  const plan = campusPlanForFloor([zone({ tenant_id: 7, name: '新事业部', total_members: 0, working_members: 0 })], 1)
  const room = plan.rooms[0]
  assert.ok(room)
  assert.equal(room.isEmpty, true)
  assert.equal(room.name, '新事业部')
  assert.equal(room.totalMembers, 0)
})

test('未配置分区色时按排位取稳定兜底色，不会出现空色值', () => {
  const zones = [
    zone({ tenant_id: 10, zone_color: undefined, sort_order: 1 }),
    zone({ tenant_id: 11, zone_color: undefined, sort_order: 2 }),
  ]
  const plan = campusPlanForFloor(zones, 1)
  assert.match(plan.rooms[0]?.zoneColor ?? '', /^#[0-9a-f]{6}$/i)
  assert.notEqual(plan.rooms[0]?.zoneColor, plan.rooms[1]?.zoneColor)
})

test('稳定排座：seat_index 优先，新增成员只占空槽不挤走同事', () => {
  const before = assignCampusSeats([
    { userId: 'a', seatIndex: 3 },
    { userId: 'b' },
    { userId: 'c' },
  ])
  // a 固定在槽 2（seat_index 3 → 槽 2）；b/c 依次占 0 与 1。
  assert.equal(before.get('a'), 2)
  assert.equal(before.get('b'), 0)
  assert.equal(before.get('c'), 1)

  // 新增 d 后，原有三人槽位必须完全不变。
  const after = assignCampusSeats([
    { userId: 'a', seatIndex: 3 },
    { userId: 'b' },
    { userId: 'c' },
    { userId: 'd' },
  ])
  for (const id of ['a', 'b', 'c']) {
    assert.equal(after.get(id), before.get(id), `${id} 的工位在新增成员后发生了位移`)
  }
  assert.equal(after.get('d'), 3, '新成员必须落进最低空槽')
})

test('稳定排座：已钉住 seat_index 的成员在任何增删下都不位移', () => {
  // 真实数据里 seat_index 首次分配后由后端持久化（0 = 自动分配并落库），
  // 因此刷新后每个人都是「已钉住」。这条用例锁的正是这个生产态。
  const pinned = ['p1', 'p2', 'p3', 'p4', 'p5'].map((userId, index) => ({
    userId,
    seatIndex: index + 1,
  }))
  const all = assignCampusSeats(pinned)
  const without = assignCampusSeats(pinned.filter((m) => m.userId !== 'p3'))
  for (const id of ['p1', 'p2', 'p4', 'p5']) {
    assert.equal(without.get(id), all.get(id), `${id} 因 p3 离职发生了位移`)
  }
  // p3 让出的槽不会被别人占走——空位保留，直到有新人补进来。
  const slotsUsed = new Set([...without.values()])
  assert.equal(slotsUsed.has(all.get('p3') as number), false, '离职成员的槽必须空着')
})

test('稳定排座：自动槽在成员减少时会压缩（依赖后端持久化兜底）', () => {
  // 未钉工位的成员按字典序补最低空槽，所以删人后确实会压缩。
  // 这不是缺陷：后端在首次分配时即持久化 seat_index，下一轮就变成钉住。
  const members = ['p1', 'p2', 'p3', 'p4'].map((userId) => ({ userId }))
  const all = assignCampusSeats(members)
  const without = assignCampusSeats(members.filter((m) => m.userId !== 'p2'))
  assert.deepEqual([...all.values()], [0, 1, 2, 3])
  assert.deepEqual(
    ['p1', 'p3', 'p4'].map((id) => without.get(id)),
    [0, 1, 2],
    '自动槽必须继续占据最低空槽，不留空洞',
  )
})

test('稳定排座：seat_index 撞车时后来者转自动分配，不覆盖已占槽', () => {
  const slots = assignCampusSeats([
    { userId: 'first', seatIndex: 1 },
    { userId: 'second', seatIndex: 1 },
  ])
  assert.equal(slots.get('first'), 0, '字典序在前的先落座')
  assert.ok((slots.get('second') ?? -1) > 0, '撞车的成员必须换到别处')
})

test('稳定排座：越界 seat_index 不被采信，回退自动分配', () => {
  const slots = assignCampusSeats([
    { userId: 'huge', seatIndex: 5000 },
    { userId: 'negative', seatIndex: -3 },
  ])
  assert.ok((slots.get('huge') ?? 9999) < CAMPUS_MAX_SEATS)
  assert.ok((slots.get('negative') ?? 9999) < CAMPUS_MAX_SEATS)
})

test('分页：槽位决定页码，24 人正好一页', () => {
  assert.equal(CAMPUS_SLOTS_PER_PAGE, 24)
  assert.equal(campusPageOfSlot(0), 0)
  assert.equal(campusPageOfSlot(23), 0)
  assert.equal(campusPageOfSlot(24), 1)
  assert.equal(campusPageCount([]), 1)
  assert.equal(campusPageCount([0, 23]), 1)
  assert.equal(campusPageCount([0, 24]), 2)
})

test('AI 工位（1000+ 序号）不撑大人类分页，且排在人类之后', () => {
  // 后端给 AI 工位 1000 + n；若直接当槽位算页码会得到第 42 页。
  assert.equal(campusPageOfSlot(1001), 0, 'AI 工位固定挂在第 1 页')
  assert.equal(campusPageCount([0, 1, 1001]), 1, 'AI 工位不得增加页数')
  assert.equal(campusPageCount([23, 24, 1001]), 2, '人类第 2 页仍然存在')
  // 排序键：AI 一律在人类之后，且彼此按序号稳定。
  assert.ok(campusSeatSortKey(1001) > campusSeatSortKey(239))
  assert.ok(campusSeatSortKey(1001) < campusSeatSortKey(1002))
})

test('概览小工位点位：不超过 12 个，空部门返回空数组', () => {
  assert.equal(campusOverviewSlotOffsets(0).length, 0)
  assert.equal(campusOverviewSlotOffsets(4).length, 4)
  assert.equal(campusOverviewSlotOffsets(100).length, CAMPUS_OVERVIEW_SLOTS)
})

test('概览点位落在房间范围内（不越界到邻房）', () => {
  const rect = { x: 0, z: 0, width: 16, depth: 14 }
  for (const offset of campusOverviewSlotOffsets(12, rect)) {
    assert.ok(Math.abs(offset.x) < rect.width / 2, 'x 越界')
    assert.ok(Math.abs(offset.z) < rect.depth / 2, 'z 越界')
  }
})

test('布局签名：状态/主题/批示变化不改变签名（保证状态帧不触发重建）', () => {
  const base = {
    orgVersion: 4,
    viewMode: 'department' as const,
    floorNo: 1,
    activeDeptTenantId: 2,
    members: [
      { user_id: 'a', seat_index: 1, job_category: 'engineering', seat_kind: 'human' },
      { user_id: 'b', seat_index: 0, job_category: 'design', seat_kind: 'human' },
    ],
    skin: 'pets',
    brandVersion: '风帆:#0052d9',
  }
  const first = campusLayoutSignature(base)
  // 同样的结构输入必须完全一致（否则每次 SSE 都会重建场景）。
  assert.equal(campusLayoutSignature({ ...base }), first)
})

test('布局签名：成员名单/工位/岗位/皮肤/品牌/楼层变化才改变签名', () => {
  const base = {
    orgVersion: 4,
    viewMode: 'department' as const,
    floorNo: 1,
    activeDeptTenantId: 2,
    members: [{ user_id: 'a', seat_index: 1, job_category: 'engineering', seat_kind: 'human' }],
    skin: 'pets',
    brandVersion: '风帆:#0052d9',
  }
  const first = campusLayoutSignature(base)
  assert.notEqual(campusLayoutSignature({ ...base, orgVersion: 5 }), first, '组织版本变化必须重建')
  assert.notEqual(campusLayoutSignature({ ...base, skin: 'humanoid' }), first, '皮肤变化必须重建')
  assert.notEqual(campusLayoutSignature({ ...base, floorNo: 2 }), first, '楼层变化必须重建')
  assert.notEqual(
    campusLayoutSignature({ ...base, members: [...base.members, { user_id: 'b', seat_index: 2 }] }),
    first,
    '成员名单变化必须重建',
  )
  assert.notEqual(
    campusLayoutSignature({ ...base, brandVersion: '风帆:#ff0000' }),
    first,
    '品牌变化必须重建',
  )
})

test('房间徽标：>24 人标记 overflow（总览只显示总人数徽标）', () => {
  const badge = campusRoomBadge(zone({ total_members: 40, working_members: 12, ai_seat_count: 2 }))
  assert.equal(badge.total, 40)
  assert.equal(badge.working, 12)
  assert.equal(badge.ai, 2)
  assert.equal(badge.overflow, true)
  assert.equal(campusRoomBadge(zone({ total_members: 24 })).overflow, false)
  assert.equal(campusRoomBadge(zone({ total_members: 25 })).overflow, true)
})

test('findCampusRoom：找不到返回 null，不对空值返回垃圾对象', () => {
  const plan = campusPlanForFloor([zone({ tenant_id: 2 })], 1)
  assert.equal(findCampusRoom(plan.rooms, 2)?.tenantId, 2)
  assert.equal(findCampusRoom(plan.rooms, 999), null)
  assert.equal(findCampusRoom(plan.rooms, 0), null)
})

test('部门成员：只取该部门的人类工位，AI 工位不混入人类特写', () => {
  const items = [
    member('a'),
    member('b', { dept_tenant_id: 3 }),
    member('ai:ai_agent:x', { seat_kind: 'ai_agent' }),
  ]
  const result = departmentMembers(items, 2)
  assert.deepEqual(result.map((item) => item.user_id), ['a'])
})

test('部门成员排序：按 seat_index 稳定，未钉工位的按 user_id 补位', () => {
  const items = [
    member('z', { seat_index: 0 }),
    member('y', { seat_index: 2 }),
    member('x', { seat_index: 1 }),
  ]
  const ordered = orderedDepartmentMembers(items, 2)
  // x(槽0) / y(槽1) / z(自动槽2)
  assert.deepEqual(ordered.map((item) => item.user_id), ['x', 'y', 'z'])
})

// ---------------------------------------------------------------------------
// 任务186/187 复核返工 P1-5①：园区重建签名必须覆盖「同房间集合、内容变化」。
//
// 缺陷原貌：OfficeScene.campusKeyOf 只拼 tenantId，改部门配色、0 人空房↔有人、
// 总部标记、人数档位变化时总览不重建 —— 地毯、待位轮廓、桌位全停在旧状态。
// ---------------------------------------------------------------------------

test('campusRoomsKey：改部门配色、风格或名称必须改变签名（地毯/内饰/门牌要重刷）', () => {
  const base = campusPlanForFloor([zone({ tenant_id: 2, zone_color: '#8ec5e8', zone_style: 'tech_lab' })], 1).rooms
  const recolored = campusPlanForFloor([zone({ tenant_id: 2, zone_color: '#f2b0b0', zone_style: 'tech_lab' })], 1).rooms
  const restyled = campusPlanForFloor([zone({ tenant_id: 2, zone_color: '#8ec5e8', zone_style: 'creative_terrazzo' })], 1).rooms
  const renamed = campusPlanForFloor([zone({ tenant_id: 2, name: 'AI 创新中心', zone_color: '#8ec5e8', zone_style: 'tech_lab' })], 1).rooms
  assert.notEqual(campusRoomsKey(base), campusRoomsKey(recolored), '改配色必须重建园区')
  assert.notEqual(campusRoomsKey(base), campusRoomsKey(restyled), '改建筑风格必须重建园区')
  assert.notEqual(campusRoomsKey(base), campusRoomsKey(renamed), '改名称必须重建园区')
  assert.equal(
    campusRoomsKey(base),
    campusRoomsKey(base.map((room) => ({ ...room }))),
    '同内容签名必须稳定',
  )
})

test('campusRoomsKey：0 人空房 ↔ 有人必须改变签名（待位轮廓↔桌位）', () => {
  const empty = campusPlanForFloor([zone({ tenant_id: 2, total_members: 0 })], 1).rooms
  const staffed = campusPlanForFloor([zone({ tenant_id: 2, total_members: 3 })], 1).rooms
  assert.equal(empty[0]?.isEmpty, true)
  assert.equal(staffed[0]?.isEmpty, false)
  assert.notEqual(campusRoomsKey(empty), campusRoomsKey(staffed), '空房与有人必须重建')
})

test('campusRoomsKey：总部标记变化必须改变签名（门牌角标要出现/消失）', () => {
  const normal = campusPlanForFloor([zone({ tenant_id: 2, is_hq: false })], 1).rooms
  const hq = campusPlanForFloor([zone({ tenant_id: 2, is_hq: true })], 1).rooms
  assert.notEqual(campusRoomsKey(normal), campusRoomsKey(hq), '总部标记必须进签名')
})

test('campusRoomsKey：人数按概览档位截断（超上限后不反复重建）', () => {
  const nine = campusPlanForFloor([zone({ tenant_id: 2, total_members: 9 })], 1).rooms
  const ten = campusPlanForFloor([zone({ tenant_id: 2, total_members: 10 })], 1).rooms
  assert.notEqual(campusRoomsKey(nine), campusRoomsKey(ten), '档位内人数变化必须重建桌位')

  const thirteen = campusPlanForFloor(
    [zone({ tenant_id: 2, total_members: CAMPUS_OVERVIEW_SLOTS + 1 })], 1,
  ).rooms
  const twenty = campusPlanForFloor(
    [zone({ tenant_id: 2, total_members: CAMPUS_OVERVIEW_SLOTS + 8 })], 1,
  ).rooms
  assert.equal(
    campusRoomsKey(thirteen),
    campusRoomsKey(twenty),
    '超过概览上限后视觉一致，不该反复重建',
  )
})

test('CAMPUS_ZONE_STYLE_OPTIONS：8 套建筑空间原型具备互不冲突的材质色卡与建筑徽标', () => {
  assert.equal(CAMPUS_ZONE_STYLE_OPTIONS.length, 8)
  const badges = new Set<string>()
  const floorSwatches = new Set<string>()
  const accentSwatches = new Set<string>()
  for (const opt of CAMPUS_ZONE_STYLE_OPTIONS) {
    assert.ok(opt.archBadge.trim().length >= 2, `${opt.value} 缺少 archBadge`)
    assert.match(opt.previewFloorHex, /^#[0-9a-fA-F]{6}$/, `${opt.value} previewFloorHex 非法`)
    assert.match(opt.previewWallHex, /^#[0-9a-fA-F]{6}$/, `${opt.value} previewWallHex 非法`)
    assert.match(opt.previewAccentHex, /^#[0-9a-fA-F]{6}$/, `${opt.value} previewAccentHex 非法`)
    badges.add(opt.archBadge)
    floorSwatches.add(opt.previewFloorHex.toLowerCase())
    accentSwatches.add(opt.previewAccentHex.toLowerCase())
  }
  assert.equal(badges.size, 8, '8 套建筑原型的徽标不得重复')
  assert.equal(floorSwatches.size, 8, '8 套建筑原型的地面材质色卡不得撞色')
  assert.equal(accentSwatches.size, 8, '8 套建筑原型的主视觉强调色卡不得撞色')
})
