import assert from 'node:assert/strict'
import test from 'node:test'

import { OfficeSimEngine, type StorageLike } from './officeSimEngine.ts'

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
