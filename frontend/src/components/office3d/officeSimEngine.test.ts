import assert from 'node:assert/strict'
import test from 'node:test'

import {
  OfficeSimEngine,
  resolveRoomLayoutSpec,
  SIM_ROOM_GAP_X,
  SIM_ROOM_GAP_Z,
  type StorageLike,
} from './officeSimEngine.ts'

function createMemoryStorage(): StorageLike {
  const map = new Map<string, string>()
  return {
    getItem: (k) => map.get(k) ?? null,
    setItem: (k, v) => {
      map.set(k, v)
    },
    removeItem: (k) => {
      map.delete(k)
    },
  }
}

test('officeSimEngine：100% 权威同步后端真实部门、真人成员与 AI 数字员工，并持久化房间容量元数据', () => {
  const storage = createMemoryStorage()
  let renderCalls = 0
  const engine = new OfficeSimEngine({
    scopeKey: 'tenant-1',
    storage,
    onRender: () => {
      renderCalls += 1
    },
  })

  engine.setDepartmentRoomMeta(11, { capacity: 12, description: '核心智能体研发部门' })

  engine.syncFromBackend(
    [
      {
        tenant_id: 1,
        name: '风帆科技（总公司）',
        floor_no: 1,
        sort_order: 1,
        zone_color: '#8FC9BE',
        is_hq: true,
        total_members: 1,
        working_members: 0,
        ai_seat_count: 0,
      },
      {
        tenant_id: 11,
        name: '研发部',
        floor_no: 1,
        sort_order: 2,
        zone_color: '#95BBE8',
        is_hq: false,
        total_members: 2,
        working_members: 1,
        ai_seat_count: 1,
      },
    ],
    [
      {
        user_id: 'u-admin',
        user_name: 'admin',
        dept_tenant_id: 1,
        dept_name: '风帆科技（总公司）',
        status: 'idle',
        screen_badge: '待命',
        topic_label: '',
        pending_directive_count: 0,
        seat_kind: 'human',
        online_state: 'idle',
        since: '2026-12-04T00:00:00Z',
        updated_at: '2026-12-04T00:00:00Z',
      },
      {
        user_id: 'u-lisi',
        user_name: '李四',
        dept_tenant_id: 11,
        dept_name: '研发部',
        status: 'drafting',
        screen_badge: '起草中',
        topic_label: '',
        pending_directive_count: 1,
        seat_kind: 'human',
        job_title: '高级后端工程师',
        online_state: 'working',
        since: '2026-12-04T00:00:00Z',
        updated_at: '2026-12-04T00:00:00Z',
      },
      {
        user_id: 'ai:ai_agent:ag-1',
        user_name: '研发代码助手',
        dept_tenant_id: 11,
        dept_name: '研发部',
        status: 'searching_kb',
        screen_badge: 'AI 执行中',
        topic_label: '',
        pending_directive_count: 0,
        seat_kind: 'ai_agent',
        ai_entity_id: 'ag-1',
        job_title: 'AI 数字员工',
        online_state: 'working',
        since: '2026-12-04T00:00:00Z',
        updated_at: '2026-12-04T00:00:00Z',
      },
    ],
  )

  const snap = engine.getSnapshot()
  assert.equal(snap.stats.totalDepartments, 2)
  assert.equal(snap.stats.humanCount, 2, '真人账号数量准确统计')
  assert.equal(snap.stats.aiCount, 1, 'AI 数字员工数量独立统计，不与真人混淆')

  const rd = snap.departments.find((d) => d.backendTenantId === 11)
  assert.ok(rd)
  assert.equal(rd.capacity, 12, '自定义房间容量从 localStorage 恢复')
  assert.equal(rd.humanCount, 1)
  assert.equal(rd.aiCount, 1)

  // 刷新后房间元数据仍保留，且不产生任何重复幽灵房间
  const reloaded = new OfficeSimEngine({ scopeKey: 'tenant-1', storage })
  reloaded.syncFromBackend(
    [
      {
        tenant_id: 11,
        name: '研发部',
        floor_no: 1,
        sort_order: 2,
        zone_color: '#95BBE8',
        is_hq: false,
        total_members: 1,
        working_members: 1,
        ai_seat_count: 0,
      },
    ],
    [],
  )
  assert.equal(reloaded.getSnapshot().departments.length, 1)
  assert.equal(reloaded.getSnapshot().departments[0]?.capacity, 12)
  assert.ok(renderCalls >= 2)
})

test('officeSimEngine：不同人数上限映射到可分辨的 3D 房间物理尺寸与工位数，24 个混编部门零重叠', () => {
  const s4 = resolveRoomLayoutSpec(4)
  const s6 = resolveRoomLayoutSpec(6)
  const s8 = resolveRoomLayoutSpec(8)
  const s12 = resolveRoomLayoutSpec(12)
  const s16 = resolveRoomLayoutSpec(16)
  const s24 = resolveRoomLayoutSpec(24)
  const s48 = resolveRoomLayoutSpec(48)

  assert.equal(s4.deskCount, 4)
  assert.equal(s6.deskCount, 6)
  assert.equal(s8.deskCount, 8)
  assert.equal(s12.deskCount, 12)
  assert.equal(s16.deskCount, 16)
  assert.equal(s24.deskCount, 24)
  assert.equal(s48.deskCount, 48)
  assert.ok(s4.width < s6.width && s6.width < s8.width && s8.width < s16.width && s16.width < s24.width && s24.width < s48.width)
  assert.ok(s4.depth < s6.depth && s8.depth < s12.depth && s12.depth < s16.depth)

  // 24 个混编容量部门（4 / 8 / 12 / 16 / 24 席交替）
  const storage = createMemoryStorage()
  const engine = new OfficeSimEngine({ scopeKey: 'campus-24', storage })
  const caps = [4, 8, 12, 16, 24]
  const zones = Array.from({ length: 24 }, (_, idx) => {
    const tid = idx + 101
    engine.setDepartmentRoomMeta(tid, { capacity: caps[idx % caps.length]! })
    return {
      tenant_id: tid,
      name: `业务部门 ${idx + 1}`,
      floor_no: Math.floor(idx / 8) + 1,
      sort_order: idx + 1,
      zone_color: '#8FC9BE',
      is_hq: idx === 0,
      total_members: 2,
      working_members: 1,
      ai_seat_count: 1,
    }
  })

  engine.syncFromBackend(zones, [])
  const depts = engine.getSnapshot().departments
  assert.equal(depts.length, 24)

  // 断言任意两间房的物理包围盒严格不重叠（含走廊净间距）
  for (let i = 0; i < depts.length; i += 1) {
    const a = depts[i]!
    const sa = resolveRoomLayoutSpec(a.capacity, a.memberCount)
    for (let j = i + 1; j < depts.length; j += 1) {
      const b = depts[j]!
      const sb = resolveRoomLayoutSpec(b.capacity, b.memberCount)
      const sepX = Math.abs(a.x - b.x) >= (sa.width + sb.width) / 2 + SIM_ROOM_GAP_X - 0.05
      const sepZ = Math.abs(a.z - b.z) >= (sa.depth + sb.depth) / 2 + SIM_ROOM_GAP_Z - 0.05
      assert.ok(sepX || sepZ, `房间 ${a.id} 与 ${b.id} 发生碰撞或走廊不足`)
    }
  }

  // 动态调整第一个部门容量 4 -> 20，相邻房间坐标应向右动态避让且全园区仍保持零碰撞
  const beforeNeighborX = depts[1]!.x
  engine.setDepartmentRoomMeta(101, { capacity: 20 })
  const afterDepts = engine.getSnapshot().departments
  assert.equal(afterDepts[0]!.capacity, 20)
  assert.ok(afterDepts[1]!.x > beforeNeighborX + 3, '容量扩容后相邻房间应动态向右重算避让')
  const a0 = afterDepts[0]!
  const a1 = afterDepts[1]!
  const s0 = resolveRoomLayoutSpec(a0.capacity, a0.memberCount)
  const s1 = resolveRoomLayoutSpec(a1.capacity, a1.memberCount)
  assert.ok(
    Math.abs(a1.x - a0.x) >= (s0.width + s1.width) / 2 + SIM_ROOM_GAP_X - 0.05,
    '扩容后与相邻房间仍保持走廊净间距',
  )
})

test('officeSimEngine：已有 8 名真实成员时将空间人数上限下调至小于 8，保留全部成员与 8 个物理工位并标记超编运行', () => {
  const storage = createMemoryStorage()
  const engine = new OfficeSimEngine({ scopeKey: 'overcap-8', storage })

  const humans = Array.from({ length: 8 }, (_, idx) => ({
    user_id: `u-real-${idx + 1}`,
    user_name: `成员${idx + 1}`,
    dept_tenant_id: 21,
    dept_name: '核心研发部',
    status: 'drafting' as const,
    screen_badge: '起草中',
    topic_label: '',
    pending_directive_count: 0,
    seat_kind: 'human' as const,
    online_state: 'working' as const,
    since: '2026-12-05T00:00:00Z',
    updated_at: '2026-12-05T00:00:00Z',
  }))

  engine.syncFromBackend(
    [
      {
        tenant_id: 21,
        name: '核心研发部',
        floor_no: 1,
        sort_order: 1,
        zone_color: '#95BBE8',
        is_hq: false,
        total_members: 8,
        working_members: 8,
        ai_seat_count: 0,
      },
    ],
    humans,
  )

  engine.updateDepartment('dept-21', { capacity: 4 })
  const snap = engine.getSnapshot()
  const dept = snap.departments.find((d) => d.id === 'dept-21')

  assert.ok(dept)
  assert.equal(snap.employees.length, 8, '调低空间人数上限不得移除任何真实成员')
  assert.equal(dept.humanCount, 8)
  assert.equal(dept.capacity, 4)
  assert.equal(dept.loadPercent, 100)
  assert.equal(dept.loadStatus, 'full')
  assert.equal(dept.loadLabel, '超编运行')
  assert.equal(
    resolveRoomLayoutSpec(dept.capacity, dept.memberCount).deskCount,
    8,
    '3D 物理房间工位数以实际在编人数兜底，确保 8 名成员均有独立工位',
  )
})
