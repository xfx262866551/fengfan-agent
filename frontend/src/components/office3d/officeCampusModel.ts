// 任务186/A97（design D3 第 1 条）：多部门办公园区的纯逻辑层。
//
// 本文件**不 import three**：布局矩形、稳定排座、楼层分组、徽标文案全部是
// 纯函数，单测可以直接在 Node 里跑，而不会把 three 拖进测试进程。
//
// 三件必须被断言的事：
//   1. 每层最多 6 个独立部门房间（2 行 × 3 列），超出自动分楼层；
//   2. 工位按 seat_index 稳定落槽——新增/离职一个人不能让同事集体挪窝；
//   3. 0 人空部门必须单独标记，前端渲染成「整洁待入驻玻璃房」而不是消失。

import type { OfficePresenceItem, OfficeZoneRef } from '@/api/officeCollaboration'

/** 每层最多 6 个房间（design D3：每层 2×3）。 */
export const CAMPUS_ROOMS_PER_FLOOR = 6

/** 单个部门房间尺寸（米）。要装下 24 工位特写并留出过道。 */
export const CAMPUS_ROOM_WIDTH = 16
export const CAMPUS_ROOM_DEPTH = 14

/** 房间之间的走廊宽度。 */
export const CAMPUS_GAP_X = 2.6
export const CAMPUS_GAP_Z = 3.2

/** 房间内概览小工位点数上限（更多就只显示徽标）。 */
export const CAMPUS_OVERVIEW_SLOTS = 12

/**
 * 单部门工位硬上限。
 *
 * 与 3D 分页一致：每页 24，最多 10 页 = 240 个人类工位。
 *
 * 任务187/A98：后端给 AI 工位分配的是 **1000+** 的序号（`1000 + n`），
 * 用来保证与人类工位永不冲突。因此上限必须覆盖 AI 段，否则 AI 工位会被
 * 判成"越界序号"退回自动分配，反而挤占人类槽位。
 */
export const CAMPUS_MAX_SEATS = 1040

/** AI 工位序号起点（与后端 office_ai_seat_reader 的 1000 + n 对齐）。 */
export const CAMPUS_AI_SEAT_BASE = 1000

/** 工位的稳定槽位（0 起）。 */
export const CAMPUS_SLOTS_PER_PAGE = 24

/** 视图模式：园区总览 vs 单部门特写。 */
export type CampusViewMode = 'overview' | 'department'

export interface OfficeAvatarOption {
  id: string
  kind: 'human' | 'pet'
  label: string
  subtitle: string
  badge: string
  accent: string
  modelFile: string
}

/** 任务209/A115：Blender 5.3 精雕 10 款设计师手办真人形象 + 8 款治愈萌宠目录（纯元数据，零 three 依赖）。 */
export const OFFICE_AVATAR_CATALOG: ReadonlyArray<OfficeAvatarOption> = [
  { id: 'avatar-01-hoodie', kind: 'human', label: '极客卫衣·阿哲', subtitle: '松石绿卫衣 · 颈挂监听耳机', badge: '手办', accent: '#76B5A3', modelFile: 'avatar-01-hoodie.glb' },
  { id: 'avatar-02-beret', kind: 'human', label: '艺廊贝雷·苏苏', subtitle: '复古红贝雷 · 焦糖针织大衣', badge: '手办', accent: '#D65A5A', modelFile: 'avatar-02-beret.glb' },
  { id: 'avatar-03-blazer', kind: 'human', label: '领航西装·林总', subtitle: '金丝圆镜 · 藏青定制西装', badge: '手办', accent: '#2D3E56', modelFile: 'avatar-03-blazer.glb' },
  { id: 'avatar-04-ponytail', kind: 'human', label: '活力马尾·小鹿', subtitle: '高束马尾 · 暖杏学院针织背心', badge: '手办', accent: '#E9B959', modelFile: 'avatar-04-ponytail.glb' },
  { id: 'avatar-05-glasses', kind: 'human', label: '数据极客·陈博', subtitle: '黑框眼镜 · 蓝挂绳工牌青衫', badge: '手办', accent: '#3B7A8C', modelFile: 'avatar-05-glasses.glb' },
  { id: 'avatar-06-twinbuns', kind: 'human', label: '甜酷丸子·桃子', subtitle: '双丸子头 · 香芋紫开衫斜挎包', badge: '手办', accent: '#A68AD9', modelFile: 'avatar-06-twinbuns.glb' },
  { id: 'avatar-07-turtleneck', kind: 'human', label: '极简建筑·陆工', subtitle: '银灰偏分 · 橄榄绿工装高领', badge: '手办', accent: '#6B8068', modelFile: 'avatar-07-turtleneck.glb' },
  { id: 'avatar-08-cardigan', kind: 'human', label: '温柔长发·知夏', subtitle: '珍珠发夹 · 蔷薇粉长发开衫', badge: '手办', accent: '#DDA0A8', modelFile: 'avatar-08-cardigan.glb' },
  { id: 'avatar-09-street', kind: 'human', label: '潮流工装·凯文', subtitle: '砖红针织冷帽 · 琥珀棒球夹克', badge: '手办', accent: '#DF8A4E', modelFile: 'avatar-09-street.glb' },
  { id: 'avatar-10-hanfu', kind: 'human', label: '新中式雅韵·清欢', subtitle: '碧玉发簪 · 青瓷立领马面裙', badge: '手办', accent: '#88BDBC', modelFile: 'avatar-10-hanfu.glb' },
  { id: 'pet:shiba-inu', kind: 'pet', label: '元气柴犬', subtitle: '暖橘卷尾萌宠形象', badge: '萌宠', accent: '#E59B52', modelFile: 'shiba-inu.glb' },
  { id: 'pet:orange-cat', kind: 'pet', label: '暖阳橘猫', subtitle: '圆润大橘猫咪形象', badge: '萌宠', accent: '#EA8C48', modelFile: 'orange-cat.glb' },
  { id: 'pet:corgi', kind: 'pet', label: '短腿柯基', subtitle: '焦糖白胸立耳柯基', badge: '萌宠', accent: '#D99156', modelFile: 'corgi.glb' },
  { id: 'pet:red-panda', kind: 'pet', label: '治愈小熊猫', subtitle: '红棕条纹大尾巴小熊猫', badge: '萌宠', accent: '#C86446', modelFile: 'red-panda.glb' },
  { id: 'pet:panda', kind: 'pet', label: '憨态国宝熊猫', subtitle: '黑白圆滚竹林团子', badge: '萌宠', accent: '#475569', modelFile: 'panda.glb' },
  { id: 'pet:capybara', kind: 'pet', label: '佛系卡皮巴拉', subtitle: '头顶柑橘情绪稳定水豚', badge: '萌宠', accent: '#A8825E', modelFile: 'capybara.glb' },
  { id: 'pet:husky', kind: 'pet', label: '睿智哈士奇', subtitle: '灰白双色蓝眼二哈', badge: '萌宠', accent: '#6E7F91', modelFile: 'husky.glb' },
  { id: 'pet:lop-rabbit', kind: 'pet', label: '垂耳奶油兔', subtitle: '软糯长垂耳小兔', badge: '萌宠', accent: '#E8C5B8', modelFile: 'lop-rabbit.glb' },
  { id: 'pet:raccoon', kind: 'pet', label: '机灵小浣熊', subtitle: '黑眼圈干脆面君', badge: '萌宠', accent: '#7D7874', modelFile: 'raccoon.glb' },
]

const LEGACY_PET_ALIAS: Record<string, string> = {
  fox: 'pet:shiba-inu',
  cat: 'pet:orange-cat',
  corgi: 'pet:corgi',
  panda: 'pet:red-panda',
  capybara: 'pet:capybara',
  husky: 'pet:husky',
  rabbit: 'pet:lop-rabbit',
  raccoon: 'pet:raccoon',
}

export function resolveOfficeAvatarOption(variant?: string | null): OfficeAvatarOption | null {
  const raw = (variant || '').trim()
  if (!raw) return null
  const normalized = LEGACY_PET_ALIAS[raw] || raw
  return OFFICE_AVATAR_CATALOG.find((item) => item.id === normalized) ?? null
}

/** 8 大高辨识度去 AI 味部门建筑空间模板（兼容历史 ops_carpet 枚举）。 */
export type CampusZoneStyle =
  | 'executive_oak'
  | 'tech_lab'
  | 'creative_terrazzo'
  | 'media_studio'
  | 'finance_vault'
  | 'ops_command'
  | 'product_atelier'
  | 'hr_bookcafe'
  | 'ops_carpet'

export const CAMPUS_ZONE_STYLE_OPTIONS: ReadonlyArray<{
  value: CampusZoneStyle
  label: string
  subtitle: string
  setpieceModel: string
  archBadge: string
  previewFloorHex: string
  previewWallHex: string
  previewAccentHex: string
}> = [
  {
    value: 'executive_oak',
    label: '总裁茶席决策厅',
    subtitle: '深焙胡桃木地坪 · 中式木格栅圆月窗与朱砂功夫茶台',
    setpieceModel: 'dept-setpiece-exec.glb',
    archBadge: '胡桃茶阁',
    previewFloorHex: '#7d5236',
    previewWallHex: '#ead7be',
    previewAccentHex: '#b84a39',
  },
  {
    value: 'tech_lab',
    label: '极客双联机柜研发舱',
    subtitle: '深灰防静电网格地坪 · 冰青导光沟槽与双联发光算力机柜',
    setpieceModel: 'dept-setpiece-eng.glb',
    archBadge: '算力机房',
    previewFloorHex: '#39485a',
    previewWallHex: '#b9cad9',
    previewAccentHex: '#38bdf8',
  },
  {
    value: 'creative_terrazzo',
    label: '天窗画架设计工坊',
    subtitle: '彩石水磨石地面 · 双拱形高窗、色卡画廊与双色拼圆毯',
    setpieceModel: 'dept-setpiece-design.glb',
    archBadge: '水磨艺廊',
    previewFloorHex: '#f2e5d5',
    previewWallHex: '#eecab7',
    previewAccentHex: '#e07a5f',
  },
  {
    value: 'media_studio',
    label: '柔光灯摄影新媒体舱',
    subtitle: '深炭声学摄影棚 · L 型纯白无影幕布、黑桁架聚光灯与 ON AIR 灯牌',
    setpieceModel: 'dept-setpiece-media.glb',
    archBadge: '无影影棚',
    previewFloorHex: '#37343d',
    previewWallHex: '#4c4554',
    previewAccentHex: '#ef4444',
  },
  {
    value: 'finance_vault',
    label: '复古银行灯法务财务室',
    subtitle: '桃花心木护墙板 · 英伦墨绿金线格纹毯与黄铜绿罩银行灯',
    setpieceModel: 'dept-setpiece-finance.glb',
    archBadge: '英伦金库',
    previewFloorHex: '#25523f',
    previewWallHex: '#5c3a28',
    previewAccentHex: '#d4a853',
  },
  {
    value: 'ops_command',
    label: '弧形大屏指挥运营中心',
    subtitle: '深海战术雷达甲板 · 跨墙三联弧形巨幕与悬浮环形指挥光环',
    setpieceModel: 'dept-setpiece-ops.glb',
    archBadge: '战术巨幕',
    previewFloorHex: '#24374e',
    previewWallHex: '#314761',
    previewAccentHex: '#22d3ee',
  },
  {
    value: 'product_atelier',
    label: '阶梯路演产品共创室',
    subtitle: '北欧人字拼白桦木 · 巨幅彩色便签看板墙与双层路演阶梯看台',
    setpieceModel: 'dept-setpiece-product.glb',
    archBadge: '路演共创',
    previewFloorHex: '#ebd6b7',
    previewWallHex: '#f5e4c8',
    previewAccentHex: '#e5a93c',
  },
  {
    value: 'hr_bookcafe',
    label: '原木书吧人力文化室',
    subtitle: '鼠尾草棋盘花砖 · 三联拱形满墙书龛、木花架垂藤与意式咖啡岛',
    setpieceModel: 'dept-setpiece-hr.glb',
    archBadge: '绿植书吧',
    previewFloorHex: '#b7cbb0',
    previewWallHex: '#d5e4cb',
    previewAccentHex: '#5e8c6a',
  },
]

export function resolveCampusZoneStyle(zone: {
  zone_style?: string
  is_hq?: boolean
  name?: string
}): CampusZoneStyle {
  const raw = (zone.zone_style || '').trim()
  if (
    raw === 'executive_oak' ||
    raw === 'tech_lab' ||
    raw === 'creative_terrazzo' ||
    raw === 'media_studio' ||
    raw === 'finance_vault' ||
    raw === 'ops_command' ||
    raw === 'product_atelier' ||
    raw === 'hr_bookcafe' ||
    raw === 'ops_carpet'
  ) {
    return raw
  }
  if (raw === 'warm_wood') return 'executive_oak'
  if (raw === 'creative_loft') return 'creative_terrazzo'
  if (zone.is_hq) return 'executive_oak'
  const n = zone.name || ''
  if (/新媒体|摄影|视频|直播|短视频|影视|内容|宣传|公关/i.test(n)) return 'media_studio'
  if (/财务|法务|审计|风控|合规|采购|会计|投融资|证券/i.test(n)) return 'finance_vault'
  if (/产品|策划|项目|PM|共创|创新|战略/i.test(n)) return 'product_atelier'
  if (/人力|人事|HR|行政|文化|培训|招聘|党群|工会/i.test(n)) return 'hr_bookcafe'
  if (/运营|客服|增长|指挥|调度|监控|运维|安全|销售|商务/i.test(n)) return 'ops_command'
  if (/研发|技术|工程|算法|算力|AI|架构|数据|IT/i.test(n)) return 'tech_lab'
  if (/市场|品牌|设计|创意|营销|视觉|美术|UI|UX/i.test(n)) return 'creative_terrazzo'
  if (raw === 'modern_glass') return 'tech_lab'
  return 'product_atelier'
}

/** 一个房间在世界坐标里的平面矩形。 */
export interface CampusRect {
  /** 房间中心 X。 */
  x: number
  /** 房间中心 Z。 */
  z: number
  width: number
  depth: number
}

/** 一个可点击的部门房间。 */
export interface CampusRoom {
  tenantId: number
  name: string
  floorNo: number
  sortOrder: number
  zoneColor: string
  zoneStyle: CampusZoneStyle
  isHq: boolean
  totalMembers: number
  workingMembers: number
  aiSeatCount: number
  /** 房间额定人数上限（用于在 2D 建筑平面图中动态映射微缩工位数量） */
  capacity?: number
  /** 人数超过单页 24 人时，总览徽标展示总人数。 */
  overflow: boolean
  /** 0 人空部门：渲染成整洁待入驻玻璃房。 */
  isEmpty: boolean
  rect: CampusRect
  /** 在本层的排位（0..5）。 */
  slotIndex: number
}

/** 一层楼的平面。 */
export interface CampusFloorPlan {
  floorNo: number
  /** 全部可用楼层（升序），供 1F/2F 切换器使用。 */
  floors: number[]
  rooms: CampusRoom[]
}

/** 部门分区配色兜底（管理面未配置时按排位取色，稳定且互不雷同）。 */
const ZONE_PALETTE = [
  '#8ec5e8',
  '#9fd8c0',
  '#f0c98a',
  '#cbb6e8',
  '#f2b0b0',
  '#a8c6a0',
] as const

/**
 * 楼层清单 + 房间到楼层的实际归置（任务186/A97）。
 *
 * 两个约束要同时满足：
 *   1. **配置优先**：部门在管理面配置了 `floor_no` 就尊重它（部门可以单独指定在 2F）；
 *   2. **每层硬上限 6 个**：即使全公司 8 个部门都写 1F，也不能把第 7、8 个房间
 *      丢掉或叠在一起 —— 溢出的部门按顺序顺延到 2F、3F…
 *
 * 返回 `Map<tenantId, floorNo>`，供楼层清单与房间布局共用同一份归置结果，
 * 避免"楼层切换器有 2F 但 2F 是空的"这种前后不一致。
 */
export function campusFloorAssignments(
  zones: readonly OfficeZoneRef[],
): Map<number, number> {
  const ordered = orderedZones(zones)
  const perFloor = new Map<number, number>()
  const assignments = new Map<number, number>()

  for (const zone of ordered) {
    const desired = normalizeFloor(zone.floor_no)
    let floor = desired
    // 配置的楼层已满（或更低楼层还没放满而有部门被挤上来）时顺延。
    while ((perFloor.get(floor) ?? 0) >= CAMPUS_ROOMS_PER_FLOOR) floor += 1
    perFloor.set(floor, (perFloor.get(floor) ?? 0) + 1)
    assignments.set(zone.tenant_id, floor)
  }

  // 多楼层连续性压实：当存在 >=2 个离散楼层且中间出现空层断档（例如 2F 部门封存后残留 1F + 3F）时，
  // 按升序压实为连续的 1F, 2F, 3F…，杜绝建筑出现没有 2F 却悬空冒出 3F 的跳层现象。
  const distinctFloors = [...new Set(assignments.values())].sort((a, b) => a - b)
  if (distinctFloors.length >= 2) {
    const contiguousMap = new Map<number, number>()
    distinctFloors.forEach((rawFloor, idx) => {
      contiguousMap.set(rawFloor, idx + 1)
    })
    for (const [tenantId, rawFloor] of assignments.entries()) {
      assignments.set(tenantId, contiguousMap.get(rawFloor) ?? 1)
    }
  }

  return assignments
}

/**
 * 楼层清单：公司若只有 1 层就返回 `[1]`，绝不出现空楼层。
 *
 * 0 人空部门同样占一个房间位（它们也要展示「待入驻」），
 * 所以楼层数量取决于**部门数量**而不是人数。
 */
export function campusFloors(zones: readonly OfficeZoneRef[]): number[] {
  const assignments = campusFloorAssignments(zones)
  const floors = new Set<number>(assignments.values())
  if (floors.size === 0) floors.add(1)
  return [...floors].sort((a, b) => a - b)
}

/** 房间排位：总部专区永远排第一，其余按 sort_order / tenant_id 稳定排序。 */
function orderedZones(zones: readonly OfficeZoneRef[]): OfficeZoneRef[] {
  return [...zones].sort((a, b) => {
    if (a.is_hq !== b.is_hq) return a.is_hq ? -1 : 1
    if (a.floor_no !== b.floor_no) return normalizeFloor(a.floor_no) - normalizeFloor(b.floor_no)
    if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order
    return a.tenant_id - b.tenant_id
  })
}

function normalizeFloor(value: number | undefined): number {
  return Number.isFinite(value) && (value as number) >= 1 ? Math.floor(value as number) : 1
}

/** 房间在楼层平面里的矩形（2 行 × 3 列，居中对齐）。 */
function rectForSlot(slotIndex: number): CampusRect {
  const cols = 3
  const col = slotIndex % cols
  const row = Math.floor(slotIndex / cols)
  const stepX = CAMPUS_ROOM_WIDTH + CAMPUS_GAP_X
  const stepZ = CAMPUS_ROOM_DEPTH + CAMPUS_GAP_Z
  return {
    x: (col - (cols - 1) / 2) * stepX,
    z: (row - 0.5) * stepZ,
    width: CAMPUS_ROOM_WIDTH,
    depth: CAMPUS_ROOM_DEPTH,
  }
}

/** 把某层的分区裁成房间清单（每层最多 6 个，溢出部门顺延到下一层）。 */
export function campusPlanForFloor(
  zones: readonly OfficeZoneRef[],
  floorNo: number,
): CampusFloorPlan {
  const floors = campusFloors(zones)
  const requested = normalizeFloor(floorNo)
  const activeFloor = floors.includes(requested) ? requested : (floors[0] as number)
  const assignments = campusFloorAssignments(zones)
  const rooms: CampusRoom[] = orderedZones(zones)
    .filter((zone) => assignments.get(zone.tenant_id) === activeFloor)
    .slice(0, CAMPUS_ROOMS_PER_FLOOR)
    .map((zone, index) => {
      const rect = rectForSlot(index)
      const total = Math.max(0, zone.total_members || 0)
      return {
        tenantId: zone.tenant_id,
        name: zone.name,
        floorNo: activeFloor,
        sortOrder: zone.sort_order,
        zoneColor: zone.zone_color || (ZONE_PALETTE[index % ZONE_PALETTE.length] as string),
        zoneStyle: resolveCampusZoneStyle(zone),
        isHq: !!zone.is_hq,
        totalMembers: total,
        workingMembers: Math.max(0, zone.working_members || 0),
        aiSeatCount: Math.max(0, zone.ai_seat_count || 0),
        capacity:
          typeof (zone as OfficeZoneRef & { capacity?: number }).capacity === 'number'
            ? (zone as OfficeZoneRef & { capacity?: number }).capacity
            : undefined,
        overflow: total > CAMPUS_SLOTS_PER_PAGE,
        isEmpty: total === 0,
        rect,
        slotIndex: index,
      }
    })
  return { floorNo: activeFloor, floors, rooms }
}

/** 楼层切换器文案用的短标签：1 → `1F`。 */
export function campusFloorLabel(floorNo: number): string {
  return `${normalizeFloor(floorNo)}F`
}

/**
 * 按 `seat_index` 稳定落槽。
 *
 * 规则（design D3）：
 *   1. `seat_index > 0` 的成员先落「槽 = seat_index - 1」；撞车时后来者转为自动；
 *   2. 其余成员按 user_id 字典序依次补最低空闲槽；
 *   3. 槽位上限 `CAMPUS_MAX_SEATS - 1`（含 AI 工位的 1000+ 段），越界值不予采信。
 *
 * 这条规则的意义：管理员给关键人物钉了固定工位后，新人入职只会占用空槽，
 * 不会把整排同事往旁边顶一格——「我的座位每天都在变」是最伤信任的缺陷。
 */
export function assignCampusSeats(
  members: ReadonlyArray<{ userId: string; seatIndex?: number }>,
): Map<string, number> {
  const explicit: Array<{ userId: string; slot: number }> = []
  const auto: string[] = []
  const used = new Set<number>()

  const sorted = [...members].sort((a, b) => a.userId.localeCompare(b.userId))
  for (const member of sorted) {
    const raw = Math.floor(member.seatIndex ?? 0)
    const slot = raw > 0 && raw <= CAMPUS_MAX_SEATS ? raw - 1 : -1
    if (slot >= 0 && !used.has(slot)) {
      used.add(slot)
      explicit.push({ userId: member.userId, slot })
      continue
    }
    auto.push(member.userId)
  }

  const result = new Map<string, number>()
  for (const entry of explicit) result.set(entry.userId, entry.slot)

  let cursor = 0
  for (const userId of auto) {
    while (used.has(cursor)) cursor += 1
    used.add(cursor)
    result.set(userId, cursor)
  }
  return result
}

/**
 * 落在某页的成员（按槽位升序），槽位决定页码与页内位置。
 *
 * AI 工位（序号 1000+）**不参与人类分页**：它们固定挂在第 1 页末尾，
 * 否则 1001 号会被算成第 42 页，把分页器撑成几十页空页签。
 */
export function campusPageOfSlot(slot: number): number {
  if (isAISeatSlot(slot)) return 0
  return Math.floor(slot / CAMPUS_SLOTS_PER_PAGE)
}

/** 某页的最大页码（至少 1 页；AI 工位不增加页数）。 */
export function campusPageCount(slots: ReadonlyArray<number>): number {
  const humanSlots = slots.filter((slot) => !isAISeatSlot(slot))
  if (!humanSlots.length) return 1
  const maxSlot = Math.max(...humanSlots)
  return Math.max(1, campusPageOfSlot(maxSlot) + 1)
}

/** 槽位是否属于 AI 工位段（后端分配 1000 + n）。 */
export function isAISeatSlot(slot: number): boolean {
  return slot >= CAMPUS_AI_SEAT_BASE
}

/**
 * 页内排序键：人类按槽位，AI 一律排在人类之后。
 *
 * 场景里 AI 工位要"紧邻人类工位排尾"（design D4），因此排序必须稳定地把
 * 它们放在后面，而不是让 1001 号把整个人类阵列挤到一边。
 */
export function campusSeatSortKey(slot: number): number {
  return isAISeatSlot(slot) ? CAMPUS_MAX_SEATS + (slot - CAMPUS_AI_SEAT_BASE) : slot
}

/** 概览房间里的小工位点位（居中网格，最多 `CAMPUS_OVERVIEW_SLOTS` 个）。 */
export function campusOverviewSlotOffsets(
  count: number,
  rect: CampusRect = { x: 0, z: 0, width: CAMPUS_ROOM_WIDTH, depth: CAMPUS_ROOM_DEPTH },
): Array<{ x: number; z: number }> {
  const shown = Math.max(0, Math.min(Math.floor(count), CAMPUS_OVERVIEW_SLOTS))
  if (!shown) return []
  const cols = 4
  const rows = Math.ceil(shown / cols)
  const stepX = (rect.width * 0.58) / Math.max(1, cols - 1)
  const stepZ = (rect.depth * 0.5) / Math.max(1, rows)
  const out: Array<{ x: number; z: number }> = []
  for (let index = 0; index < shown; index += 1) {
    const row = Math.floor(index / cols)
    const inRow = index % cols
    const colsInRow = row === rows - 1 ? shown - row * cols : cols
    const col = inRow - (colsInRow - 1) / 2
    out.push({
      x: rect.x + col * stepX,
      z: rect.z + (row - (rows - 1) / 2) * stepZ + rect.depth * 0.06,
    })
  }
  return out
}

/**
 * 布局签名：结构变化才允许整场重建，状态变化一律走增量。
 *
 * 参与签名的都是「会改变场景里有哪些对象」的输入：组织版本、模式、楼层、
 * 当前部门、成员名单与工位槽位、岗位大类、皮肤。**状态/主题摘要/批示数
 * 刻意不进来**——它们只改屏幕与铭牌贴图，属于 `updateMember()` 的职责。
 */
export interface CampusLayoutInput {
  orgVersion: number
  viewMode: CampusViewMode
  floorNo: number
  activeDeptTenantId: number
  members: ReadonlyArray<{ user_id: string; seat_index?: number; job_category?: string; seat_kind?: string }>
  skin: string
  brandVersion: string
  roomsKey?: string
}

export function campusLayoutSignature(input: CampusLayoutInput): string {
  const slots = assignCampusSeats(
    input.members.map((member) => ({ userId: member.user_id, seatIndex: member.seat_index })),
  )
  const roster = input.members
    .map((member) => {
      const slot = slots.get(member.user_id) ?? 0
      return `${member.user_id}:${slot}:${member.seat_kind || 'human'}:${member.job_category || 'general'}`
    })
    .sort()
    .join(',')
  const parts = [
    `org:${input.orgVersion}`,
    `view:${input.viewMode}`,
    `floor:${input.floorNo}`,
    `dept:${input.activeDeptTenantId}`,
    `skin:${input.skin}`,
    `brand:${input.brandVersion}`,
    `roster:${roster}`,
  ]
  if (input.roomsKey !== undefined) {
    parts.push(`rooms:${input.roomsKey}`)
  }
  return parts.join('|')
}

/** 部门房间的 HUD 徽标文案数据（组件层负责套 i18n）。 */
export interface CampusRoomBadge {
  total: number
  working: number
  ai: number
  overflow: boolean
}

/**
 * 园区重建签名（任务186/187 复核返工 P1-5①）。
 *
 * 缺陷原貌：OfficeScene 只用 `rooms.map(r => r.tenantId).join(',')` 比较，
 * 于是「同一批房间、内容变了」永远被判成无变化：
 *   - 改部门配色 → 3D 地毯仍是旧色；
 *   - 0 人空房 ↔ 有人 → 待位轮廓与桌位不互换；
 *   - 总部专区标记变化 → 门牌总部角标不出现/不消失；
 *   - 人数变化（跨过 12 个概览点位档）→ 桌位数量不跟着变。
 *
 * 这里把「会改变 L1 园区几何」的字段全部纳入，纯函数便于单测。
 */
export function campusRoomsKey(rooms: readonly CampusRoom[]): string {
  return rooms
    .map((room) =>
      [
        room.tenantId,
        room.name,
        room.zoneColor,
        room.zoneStyle,
        room.isEmpty ? '1' : '0',
        room.isHq ? '1' : '0',
        // 概览最多摆 CAMPUS_OVERVIEW_SLOTS 个桌位，有效档位按它截断：
        // 13 人与 20 人视觉一致，不必为此重建整层。
        Math.min(room.totalMembers, CAMPUS_OVERVIEW_SLOTS),
      ].join(':'),
    )
    .join(',')
}

export function campusRoomBadge(zone: OfficeZoneRef): CampusRoomBadge {
  return {
    total: Math.max(0, zone.total_members || 0),
    working: Math.max(0, zone.working_members || 0),
    ai: Math.max(0, zone.ai_seat_count || 0),
    overflow: (zone.total_members || 0) > CAMPUS_SLOTS_PER_PAGE,
  }
}

/** 某部门在某层的房间（找不到返回 null，调用方回退总览）。 */
export function findCampusRoom(
  rooms: readonly CampusRoom[],
  tenantId: number,
): CampusRoom | null {
  if (!tenantId) return null
  return rooms.find((room) => room.tenantId === tenantId) || null
}

/** 当前部门成员（只保留该部门的人类工位，AI 工位由任务 187 单独排布）。 */
export function departmentMembers(
  items: readonly OfficePresenceItem[],
  tenantId: number,
): OfficePresenceItem[] {
  if (!tenantId) return []
  return items.filter(
    (item) => item.dept_tenant_id === tenantId && (item.seat_kind ?? 'human') === 'human',
  )
}

/** 按稳定槽位排好序的部门成员（渲染顺序 = 席位顺序）。 */
export function orderedDepartmentMembers(
  items: readonly OfficePresenceItem[],
  tenantId: number,
): OfficePresenceItem[] {
  const members = departmentMembers(items, tenantId)
  const slots = assignCampusSeats(
    members.map((item) => ({ userId: item.user_id, seatIndex: item.seat_index })),
  )
  return [...members].sort(
    (a, b) =>
      (slots.get(a.user_id) ?? 0) - (slots.get(b.user_id) ?? 0) ||
      a.user_id.localeCompare(b.user_id),
  )
}
