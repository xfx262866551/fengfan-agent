// 任务182/A93：办公室渲染的纯逻辑层（无 three / 无 DOM 依赖，便于单测）。
//
// 这里集中三件「需要被断言」的规则：
//   1. 状态 → 视觉基调（工作中深海蓝 / 待批示琥珀 / 空闲灰 / 受阻红）；
//   2. 造型分配（萌宠 6 种或 Q 版职场人偶，按 user_id **稳定**映射）；
//   3. 工位分页（单视图 ≤24 工位，超员按分组页签切分）。
//
// 之所以抽出来而不是写在 .ts 场景文件里：OfficeRoomBuilder/OfficeWorkstationGrid
// 会 import three，一旦被单测 import 到就会把 three 拖进测试进程；纯逻辑留在这里，
// 单测只覆盖规则本身。

import { getOfficeUiCopy } from '../../i18n/officeUiCopy.ts'
import type { OfficePresenceItem, OfficePresenceStatus } from '@/api/officeCollaboration'

/** 单视图工位硬上限（design D7：超过 24 人用分组页签分页）。 */
export const OFFICE_MAX_WORKSTATIONS_PER_VIEW = 24

/** 每排工位数（design D7：每排 4–6 工位）。 */
export const OFFICE_WORKSTATIONS_PER_ROW = 4

/** 3D 小人皮肤。 */
export type AvatarSkin = 'pets' | 'humanoid'

/** 萌宠造型键（6 种，参考图同款风格）。 */
export type PetVariant = 'red_panda' | 'rabbit' | 'panda' | 'shiba' | 'fox' | 'orange_cat'

/** 屏保风格：趣味休息 vs 商务简约待机。 */
export type ScreenSaverStyle = 'fun' | 'business'

/** 趣味休息屏保的三种内置卡片（纯矢量/Canvas 绘制，零采集）。 */
export type FunScreenKind = 'rain_piano' | 'pour_over' | 'jigsaw'

/** 视图模式。 */
export type OfficeViewMode = '3d' | '2d' | 'list'

/** 状态视觉基调。 */
export type StatusTone = 'working' | 'pending_directive' | 'approval' | 'idle' | 'blocked'

/** 全部萌宠造型，顺序即分配顺序。 */
export const PET_VARIANTS: readonly PetVariant[] = [
  'red_panda',
  'rabbit',
  'panda',
  'shiba',
  'fox',
  'orange_cat',
] as const

/**
 * 稳定哈希：把 user_id 映射到 [0, buckets)。
 *
 * 用 FNV-1a 32 位——够短、无依赖、对 uuid 这类字符串分布均匀。
 * **必须稳定**：同一员工刷新页面、换浏览器、换分辨率都要拿到同一造型，
 * 否则「我的小熊猫」会随机变成兔子，用户会认为是 bug。
 */
export function stableHash(seed: string): number {
  let hash = 0x811c9dc5
  for (let i = 0; i < seed.length; i += 1) {
    hash ^= seed.charCodeAt(i)
    // FNV 质数乘法，用 Math.imul 保证 32 位语义（不做浮点扩张）。
    hash = Math.imul(hash, 0x01000193)
  }
  // >>> 0 转无符号，避免负数取模。
  return hash >>> 0
}

/**
 * 按 user_id 稳定分配萌宠造型。
 *
 * 服务端可能透传个人偏好 `avatar_variant`（白名单字段），
 * 只要它落在 6 种造型里就直接采用——「个人自选覆盖默认映射」。
 */
export function assignPetVariant(userId: string, preferred?: string): PetVariant {
  if (preferred && (PET_VARIANTS as readonly string[]).includes(preferred)) {
    return preferred as PetVariant
  }
  const index = stableHash(userId || 'anonymous') % PET_VARIANTS.length
  return PET_VARIANTS[index] as PetVariant
}

/**
 * 解析该员工在当前皮肤下应使用的造型键。
 *
 * Q 版职场人偶只有一种体型，但用同一哈希决定西装主色，
 * 这样即使切成「人偶」皮肤，每个人仍是稳定的不同配色。
 */
export function resolveAvatarVariant(
  userId: string,
  skin: AvatarSkin,
  preferred?: string,
): { variant: string; colorIndex: number } {
  const colorIndex = stableHash(userId || 'anonymous') % 6
  if (skin === 'humanoid') {
    return { variant: 'humanoid', colorIndex }
  }
  return { variant: assignPetVariant(userId, preferred), colorIndex }
}

/**
 * 状态 → 视觉基调。
 *
 * 注意优先级：**待确认批示**压过工作态——一个人正在起草公文但还有
 * 未确认的批示时，看板上必须优先提醒「有人等他回话」，
 * 否则上级会以为指令被无视了。
 *
 * 入参同时接受 API 的 snake_case（`pending_directive_count`）与场景层的
 * camelCase（`pendingDirectiveCount`）：两边的数据都是同一份 presence，
 * 只是前端内部把它规整成了更好读的字段名。
 */
export function statusTone(item: {
  status: OfficePresenceStatus
  pending_directive_count?: number
  pendingDirectiveCount?: number
}): StatusTone {
  const pending = item.pendingDirectiveCount ?? item.pending_directive_count ?? 0
  if (item.status === 'error') return 'blocked'
  if (pending > 0) return 'pending_directive'
  if (item.status === 'waiting_approval') return 'approval'
  if (item.status === 'idle') return 'idle'
  return 'working'
}

/**
 * 头像角标只在需要关注时出现（受阻 / 有待处理批示 / 待审批），
 * 正常工作与空闲不显示，避免无意义的小圆点干扰。返回空串表示不显示。
 */
export function attentionLabel(item: Parameters<typeof statusTone>[0]): string {
  const tone = statusTone(item)
  const att = getOfficeUiCopy().sceneAttention
  if (tone === 'blocked') return att.blocked
  if (tone === 'pending_directive') return att.pendingDirective
  if (tone === 'approval') return att.approval
  return ''
}

/** 是否算「工作中」（左上角 HUD 的 N 位员工 · M 位工作中 的 M）。 */
export function isWorkingStatus(status: OfficePresenceStatus): boolean {
  return status !== 'idle' && status !== 'error'
}

/**
 * 铭牌/显示器状态点的颜色令牌名（前端映射到主题变量）。
 *
 * 任务186/A97（6d P1-3①）：实现已移到 `officeCanvasColor.ts`，那里同时提供
 * `resolveCssVarColor` —— **令牌不能直接进 Canvas2D `fillStyle`**，必须是解析后的
 * 具体色值，否则铭牌圆点会变成白底白点。此处保留导出仅为兼容既有调用点。
 */
export { toneColorToken } from './officeCanvasColor'

/** 显示器看板底色：工作/待验收深海蓝，其余按屏保风格。 */
export function monitorBaseColor(tone: StatusTone, style: ScreenSaverStyle): string {
  if (tone === 'working' || tone === 'approval' || tone === 'pending_directive') {
    return '#0f2a4a'
  }
  if (tone === 'blocked') return '#3a1620'
  return style === 'fun' ? '#1d3557' : '#101a26'
}

/**
 * 按每视图上限切分组。
 *
 * 超员时按「每 24 人一组」顺序切块，页签标题由调用方按部门名补，
 * 保证 10–1000 人企业都能落进单视图 24 工位而不卡顿。
 */
export function paginateWorkstations<T>(
  items: T[],
  pageSize = OFFICE_MAX_WORKSTATIONS_PER_VIEW,
): T[][] {
  const size = Math.max(1, Math.floor(pageSize))
  if (items.length <= size) return items.length ? [items] : []
  const pages: T[][] = []
  for (let i = 0; i < items.length; i += size) {
    pages.push(items.slice(i, i + size))
  }
  return pages
}

/**
 * 工位在网格里的行列。
 *
 * 每排目标 4 个（参考图就是 4 列），但**人数少时不硬凑多排**：
 * 4 个人摆成 2×2 会让办公室中间空一大块，不如排成一行。
 * 因此排数按 ceil(total / per) 计算，但不超过「每排至少 3 人」——
 * 例如 5 人 → 2 排（3+2），4 人 → 1 排（4）。
 *
 * 末排不满时 colCount 返回该排实际人数，调用方据此居中。
 */
export function workstationSlot(
  index: number,
  total: number,
  perRow = OFFICE_WORKSTATIONS_PER_ROW,
): { row: number; col: number; rowCount: number; colCount: number } {
  const per = Math.max(1, Math.floor(perRow))
  const safeTotal = Math.max(total, 1)
  // 每排不少于 3 个：人数被拆成「2 人一排」时观感最差。
  const rowCount = Math.max(1, Math.min(Math.ceil(safeTotal / per), Math.ceil(safeTotal / 3)))
  const perRowActual = Math.ceil(safeTotal / rowCount)
  const row = Math.min(rowCount - 1, Math.floor(index / perRowActual))
  const col = index - row * perRowActual
  // 末排实际人数（前面的排都是 perRowActual 个）
  const inThisRow =
    row === rowCount - 1 ? safeTotal - row * perRowActual : perRowActual
  return { row, col, rowCount, colCount: Math.max(inThisRow, 1) }
}

/** 趣味休息屏保的三种卡片轮换（按用户 + 分钟级节拍，低频变化）。 */
export function funScreenFor(userId: string, tick: number): FunScreenKind {
  const kinds: FunScreenKind[] = ['rain_piano', 'pour_over', 'jigsaw']
  return kinds[(stableHash(userId) + Math.floor(tick / 60)) % kinds.length] as FunScreenKind
}

/** 查找员工：姓名/岗位/部门的宽松匹配（大小写与空白不敏感）。 */
export function matchMember(
  item: Pick<OfficePresenceItem, 'user_name' | 'dept_name' | 'screen_badge'>,
  keyword: string,
): boolean {
  const needle = keyword.trim().toLowerCase()
  if (!needle) return false
  const haystack = [item.user_name, item.dept_name, item.screen_badge]
    .filter(Boolean)
    .join(' ')
    .toLowerCase()
  return haystack.includes(needle)
}

/** 持续时长（分 → 人类可读；调用方负责 i18n 拼接）。 */
export function durationMinutes(sinceIso: string, now = Date.now()): number {
  const started = Date.parse(sinceIso)
  if (!Number.isFinite(started)) return 0
  return Math.max(0, Math.floor((now - started) / 60000))
}
