import assert from 'node:assert/strict'
import test from 'node:test'

import {
  OFFICE_MAX_WORKSTATIONS_PER_VIEW,
  PET_VARIANTS,
  assignPetVariant,
  attentionLabel,
  durationMinutes,
  funScreenFor,
  isWorkingStatus,
  matchMember,
  monitorBaseColor,
  paginateWorkstations,
  resolveAvatarVariant,
  stableHash,
  statusTone,
  toneColorToken,
  workstationSlot,
} from '../../components/office3d/officeSceneModel.ts'

// 任务182/A93 的纯逻辑单测。
//
// 这些规则决定「看板会不会把待批示藏起来」「刷新后小熊猫会不会变成兔子」
// 「1000 人公司会不会把 1000 个工位塞进一个视图」——都是能一眼看出的缺陷，
// 但都很容易在重构里被悄悄改坏，所以钉在单测里。

test('稳定哈希：同一 user_id 恒定，不同 id 分散', () => {
  const a = stableHash('user-001')
  const b = stableHash('user-001')
  assert.equal(a, b, '同一 id 两次哈希必须相同（刷新后造型不能变）')
  assert.ok(a >= 0, '哈希必须是非负整数（>>> 0 后的无符号语义）')
  const hashes = new Set(['u1', 'u2', 'u3', 'u4', 'u5', 'u6', 'u7', 'u8'].map(stableHash))
  assert.ok(hashes.size >= 6, '八个不同 id 至少应散出 6 个不同哈希')
})

test('萌宠造型：按 user_id 稳定分配，且总是 6 种之一', () => {
  const first = assignPetVariant('user-stable-abc')
  for (let i = 0; i < 20; i += 1) {
    assert.equal(assignPetVariant('user-stable-abc'), first, '重复调用必须同造型')
  }
  assert.ok((PET_VARIANTS as readonly string[]).includes(first))

  // 大样本应覆盖到全部 6 种造型（否则映射退化成少数几种）。
  const seen = new Set<string>()
  for (let i = 0; i < 400; i += 1) seen.add(assignPetVariant(`member-${i}`))
  assert.equal(seen.size, PET_VARIANTS.length, `应覆盖全部 6 种造型，实际 ${seen.size}`)
})

test('萌宠造型：合法偏好覆盖默认映射，非法偏好被忽略', () => {
  assert.equal(assignPetVariant('any-id', 'rabbit'), 'rabbit')
  assert.equal(assignPetVariant('any-id', 'panda'), 'panda')
  // 非法值不能被当成造型用，必须回落到稳定映射。
  const fallback = assignPetVariant('any-id', 'not-a-pet')
  assert.ok((PET_VARIANTS as readonly string[]).includes(fallback))
})

test('双皮肤：人偶皮肤返回 humanoid 与稳定配色', () => {
  const a = resolveAvatarVariant('user-42', 'humanoid')
  assert.equal(a.variant, 'humanoid')
  assert.ok(a.colorIndex >= 0 && a.colorIndex < 6)
  assert.equal(resolveAvatarVariant('user-42', 'humanoid').colorIndex, a.colorIndex)

  const pet = resolveAvatarVariant('user-42', 'pets', 'fox')
  assert.equal(pet.variant, 'fox', '萌宠皮肤下偏好应生效')
})

test('状态基调：待确认批示压过工作态（看板必须先提醒有人等回话）', () => {
  // 正在起草公文，但有 2 条未确认批示 → 必须显示 pending_directive
  assert.equal(
    statusTone({ status: 'drafting', pending_directive_count: 2 }),
    'pending_directive',
  )
  // 待验收但无批示 → approval
  assert.equal(statusTone({ status: 'waiting_approval', pending_directive_count: 0 }), 'approval')
  // 出错优先级最高
  assert.equal(statusTone({ status: 'error', pending_directive_count: 5 }), 'blocked')
  assert.equal(statusTone({ status: 'idle', pending_directive_count: 0 }), 'idle')
  assert.equal(statusTone({ status: 'searching_kb', pending_directive_count: 0 }), 'working')
})

test('状态基调：camelCase 与 snake_case 入参等价', () => {
  assert.equal(
    statusTone({ status: 'drafting', pendingDirectiveCount: 1 }),
    statusTone({ status: 'drafting', pending_directive_count: 1 }),
  )
})

test('工作中判定：idle 与 error 不算工作', () => {
  assert.equal(isWorkingStatus('idle'), false)
  assert.equal(isWorkingStatus('error'), false)
  assert.equal(isWorkingStatus('drafting'), true)
  assert.equal(isWorkingStatus('waiting_approval'), true)
})

test('状态色令牌：工绿 / 待批琥珀 / 受阻红 / 空闲灰', () => {
  assert.match(toneColorToken('working'), /success/)
  assert.match(toneColorToken('pending_directive'), /warning/)
  assert.match(toneColorToken('approval'), /warning/)
  assert.match(toneColorToken('blocked'), /error/)
  assert.match(toneColorToken('idle'), /placeholder/)
})

test('显示器底色：工作态深海蓝，空闲态随屏保风格', () => {
  assert.equal(monitorBaseColor('working', 'fun'), '#0f2a4a')
  assert.equal(monitorBaseColor('approval', 'business'), '#0f2a4a')
  assert.notEqual(monitorBaseColor('idle', 'fun'), monitorBaseColor('idle', 'business'))
})

test('工位分页：单视图硬上限 24 工位', () => {
  assert.equal(OFFICE_MAX_WORKSTATIONS_PER_VIEW, 24)
  assert.deepEqual(paginateWorkstations([]), [])
  const twenty = Array.from({ length: 20 }, (_, i) => i)
  assert.equal(paginateWorkstations(twenty).length, 1)
  const twentyFive = Array.from({ length: 25 }, (_, i) => i)
  const pages = paginateWorkstations(twentyFive)
  assert.equal(pages.length, 2)
  assert.equal((pages[0] as number[]).length, 24)
  assert.equal((pages[1] as number[]).length, 1)

  // 1000 人规模：每页都不超过 24。
  const thousand = Array.from({ length: 1000 }, (_, i) => i)
  const thousandPages = paginateWorkstations(thousand)
  assert.equal(thousandPages.length, Math.ceil(1000 / 24))
  for (const page of thousandPages) assert.ok(page.length <= 24)
})

test('工位排布：每排最多 4 个，人少时不硬凑多排', () => {
  // 8 人 → 2 排 × 4
  assert.deepEqual(workstationSlot(0, 8), { row: 0, col: 0, rowCount: 2, colCount: 4 })
  assert.deepEqual(workstationSlot(7, 8), { row: 1, col: 3, rowCount: 2, colCount: 4 })
  // 4 人 → 单排 4 个（2×2 会让办公室中间空一大块）
  assert.deepEqual(workstationSlot(0, 4), { row: 0, col: 0, rowCount: 1, colCount: 4 })
  // 6 人 → 2 排 × 3（不是 4+2：末排只剩 2 个观感最差）
  const last = workstationSlot(5, 6)
  assert.equal(last.row, 1)
  assert.equal(last.rowCount, 2)
  assert.equal(last.col, 2)
  // 24 人 → 仍按每排 4 排 6 行
  const dense = workstationSlot(23, 24)
  assert.equal(dense.row, 5)
  assert.equal(dense.col, 3)
})

test('趣味屏保：按用户与分钟级节拍轮换三种卡片', () => {
  const kinds = new Set<string>()
  for (let tick = 0; tick < 400; tick += 60) kinds.add(funScreenFor('u-x', tick))
  assert.ok(kinds.size >= 2, '分钟级节拍应能轮换到不同卡片')
  // tick 是秒；同一分钟内（100..119 秒）不应变，避免屏幕每秒闪。
  assert.equal(funScreenFor('u-x', 100), funScreenFor('u-x', 119))
})

test('查找员工：姓名/部门/状态宽松匹配，空关键词不命中', () => {
  const member = { user_name: '张伟', dept_name: '财务部', screen_badge: '待验收' }
  assert.equal(matchMember(member, '张'), true)
  assert.equal(matchMember(member, '财务'), true)
  assert.equal(matchMember(member, '待验收'), true)
  assert.equal(matchMember(member, '市场部'), false)
  assert.equal(matchMember(member, '   '), false, '空白关键词不应命中全部')
  // 大小写不敏感
  assert.equal(matchMember({ user_name: 'Alice', dept_name: 'HR', screen_badge: 'idle' }, 'alice'), true)
})

test('持续时长：非法时间返回 0，正常时间按分钟取整', () => {
  assert.equal(durationMinutes('not-a-date'), 0)
  const now = Date.parse('2026-12-01T12:00:00Z')
  assert.equal(durationMinutes('2026-12-01T11:30:00Z', now), 30)
  // 未来时间不应出现负时长
  assert.equal(durationMinutes('2026-12-01T13:00:00Z', now), 0)
})

test('attentionLabel：头像角标只在受阻/待批示/待审批时出现，工作中与空闲不显示', () => {
  assert.equal(attentionLabel({ status: 'error' }), '受阻')
  assert.equal(attentionLabel({ status: 'drafting', pending_directive_count: 2 }), '有待处理批示')
  assert.equal(attentionLabel({ status: 'waiting_approval' }), '待审批')
  assert.equal(attentionLabel({ status: 'idle' }), '')
  assert.equal(attentionLabel({ status: 'drafting' }), '')
})
