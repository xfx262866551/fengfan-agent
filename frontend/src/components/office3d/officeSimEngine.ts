/**
 * 数字办公室真实组织与 AI 数字员工态势投影引擎（officeSimEngine）：
 *
 *   1. **零虚拟假数据**：部门与在场成员 100% 以服务端真实快照（`OfficeZoneRef` + `OfficePresenceItem`）为权威源，
 *      真人成员账号（`seatKind === 'human'`）与 AI 数字员工（`seatKind === 'ai_agent' | 'ai_automation'`）严格分流统计；
 *   2. 轻量房间扩展元数据：仅将「房间人数上限（`capacity`）」与「部门职能简介（`description`）」按真实部门 ID
 *      保存在 `localStorage`，刷新后保留且绝不制造本地幽灵房间或假员工；
 *   3. 统一 `render()` 分发：任意后端数据刷新、房间元数据修改或搜索选中变化，统一重算紧凑 `2×2` 等距网格坐标与统计，
 *      实时同步驱动左栏部门列表、顶栏/底栏统计、右栏详情面板与中间 3D 正交等距陶土舞台。
 */
import type { OfficePresenceItem, OfficeZoneRef } from '@/api/officeCollaboration'
import { getOfficeCatalogCopy, fmtOfficeCatalog } from '../../i18n/officeCatalogCopy.ts'

export type SimEmployeeStatus = 'working' | 'break' | 'meeting' | 'offline'

export interface SimDepartment {
  id: string
  name: string
  color: string
  capacity: number
  description: string
  gridCol: number
  gridRow: number
  x: number
  z: number
  backendTenantId?: number
  isHq?: boolean
  floorNo?: number
  sortOrder?: number
  zoneStyle?: string
}

export interface SimEmployee {
  id: string
  name: string
  role: string
  deptId: string
  status: SimEmployeeStatus
  isAI: boolean
  backendUserId?: string
  backendDeptTenantId?: number
  seatKind: 'human' | 'ai_agent' | 'ai_automation'
  aiEntityId?: string
  jobCategory?: string
  seatIndex?: number
  avatarVariant?: string
  pendingDirectiveCount?: number
  screenBadge?: string
  focusMode?: boolean
  progressPct?: number
  latestOutputSummary?: string
}

export interface SimDepartmentView extends SimDepartment {
  /** 该部门真人成员数 */
  humanCount: number
  /** 该部门已派驻 AI 数字员工数 */
  aiCount: number
  /** 总在场席位数（真人 + AI） */
  memberCount: number
  workingCount: number
  onlineCount: number
  loadPercent: number
  loadStatus: 'empty' | 'normal' | 'busy' | 'full'
  loadLabel: string
}

export interface SimGlobalStats {
  totalDepartments: number
  totalEmployees: number
  humanCount: number
  aiCount: number
  workingCount: number
  breakCount: number
  meetingCount: number
  offlineCount: number
  onlineCount: number
  totalCapacity: number
  avgLoadPercent: number
}

export type SimSelection =
  | { kind: 'department'; id: string }
  | { kind: 'employee'; id: string }
  | null

export interface SimRenderSnapshot {
  departments: SimDepartmentView[]
  filteredDepartments: SimDepartmentView[]
  employees: SimEmployee[]
  filteredEmployees: SimEmployee[]
  matchedDeptIds: Set<string>
  matchedEmployeeIds: Set<string>
  searchQuery: string
  selection: SimSelection
  stats: SimGlobalStats
}

export interface StorageLike {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
  removeItem?(key: string): void
}

/** 低饱和度温润陶土马卡龙配色盘 */
export const MACARON_DEPT_COLORS = [
  '#8FC9BE', // 薄荷鼠尾草
  '#95BBE8', // 海盐雾霾蓝
  '#F2B694', // 蜜桃杏仁橘
  '#C3B1E8', // 薰衣草芋泥
  '#EFAEC0', // 烟粉樱花泥
  '#EED08A', // 奶酪黄油金
  '#9AD1A6', // 抹茶牛油果
  '#8ECAE6', // 冰川苏打蓝
] as const

export function getEmployeeStatusMeta(locale?: string): Record<
  SimEmployeeStatus,
  { label: string; badge: string; color: string; bg: string }
> {
  const copy = getOfficeCatalogCopy(locale)
  return {
    working: { label: copy.sim.statusLabels.working, badge: '●', color: '#2f5d62', bg: 'rgba(47, 93, 98, 0.14)' },
    break: { label: copy.sim.statusLabels.break, badge: '●', color: '#a16207', bg: 'rgba(202, 138, 4, 0.16)' },
    meeting: { label: copy.sim.statusLabels.meeting, badge: '●', color: '#4f5d75', bg: 'rgba(79, 93, 117, 0.16)' },
    offline: { label: copy.sim.statusLabels.offline, badge: '○', color: '#786655', bg: 'rgba(120, 102, 85, 0.14)' },
  }
}

/** Backward-compatible default (zh-CN in Node). */
export const EMPLOYEE_STATUS_META: Record<
  SimEmployeeStatus,
  { label: string; badge: string; color: string; bg: string }
> = getEmployeeStatusMeta()

/** 单个标准等距陶土房间参考尺寸与走廊间距（米） */
export const SIM_ROOM_WIDTH = 12.6
export const SIM_ROOM_DEPTH = 10.6
export const SIM_ROOM_GAP_X = 3.0
export const SIM_ROOM_GAP_Z = 3.4

export type RoomCapacityTier = 'compact' | 'standard' | 'expanded' | 'hall'

export interface RoomLayoutSpec {
  tier: RoomCapacityTier
  tierLabel: string
  layoutKey: string
  deskCount: number
  cols: number
  rows: number
  width: number
  depth: number
  deskSlots: ReadonlyArray<[number, number]>
  aisleSpots: ReadonlyArray<[number, number, number]>
  pendantZRows: ReadonlyArray<number>
  pendantWidth: number
  rugWidth: number
  rugDepth: number
  rugCenterZ: number
}

function buildDeskGrid(xs: readonly number[], zs: readonly number[]): Array<[number, number]> {
  const out: Array<[number, number]> = []
  for (const z of zs) {
    for (const x of xs) {
      out.push([x, z])
    }
  }
  return out
}

function buildAisleSpots(width: number, depth: number, zs: readonly number[]): Array<[number, number, number]> {
  const midZ = zs.length >= 2 ? (zs[0]! + zs[1]!) * 0.5 : 0
  const frontZ = Math.min(depth / 2 - 1.85, (zs[zs.length - 1] ?? 0.72) + 1.55)
  const aisleX = Math.min(width * 0.22, 2.2)
  return [
    [-aisleX, midZ, 0],
    [aisleX, midZ, 0],
    [-aisleX * 1.05, frontZ, Math.PI * 0.15],
    [0, Math.min(depth / 2 - 1.55, frontZ + 0.2), Math.PI],
    [aisleX * 0.95, frontZ, -Math.PI * 0.25],
  ]
}

const LAYOUT_SPECS: Record<string, RoomLayoutSpec> = {
  'compact-4': {
    tier: 'compact',
    tierLabel: getOfficeCatalogCopy().sim.tierLabels['compact-4'],
    layoutKey: 'compact-4',
    deskCount: 4,
    cols: 2,
    rows: 2,
    width: 10.6,
    depth: 9.4,
    deskSlots: buildDeskGrid([-1.75, 1.75], [-2.0, 0.65]),
    aisleSpots: buildAisleSpots(10.6, 9.4, [-2.0, 0.65]),
    pendantZRows: [-2.0, 0.65],
    pendantWidth: 4.6,
    rugWidth: 6.4,
    rugDepth: 4.8,
    rugCenterZ: -0.65,
  },
  'standard-6': {
    tier: 'standard',
    tierLabel: getOfficeCatalogCopy().sim.tierLabels['standard-6'],
    layoutKey: 'standard-6',
    deskCount: 6,
    cols: 3,
    rows: 2,
    width: 12.6,
    depth: 10.6,
    deskSlots: buildDeskGrid([-3.25, 0.0, 3.25], [-2.35, 0.72]),
    aisleSpots: buildAisleSpots(12.6, 10.6, [-2.35, 0.72]),
    pendantZRows: [-2.35, 0.72],
    pendantWidth: 6.8,
    rugWidth: 9.0,
    rugDepth: 5.7,
    rugCenterZ: -0.78,
  },
  'standard-8': {
    tier: 'standard',
    tierLabel: getOfficeCatalogCopy().sim.tierLabels['standard-8'],
    layoutKey: 'standard-8',
    deskCount: 8,
    cols: 4,
    rows: 2,
    width: 15.2,
    depth: 10.8,
    deskSlots: buildDeskGrid([-4.5, -1.5, 1.5, 4.5], [-2.35, 0.72]),
    aisleSpots: buildAisleSpots(15.2, 10.8, [-2.35, 0.72]),
    pendantZRows: [-2.35, 0.72],
    pendantWidth: 9.2,
    rugWidth: 11.4,
    rugDepth: 5.8,
    rugCenterZ: -0.78,
  },
  'expanded-12': {
    tier: 'expanded',
    tierLabel: getOfficeCatalogCopy().sim.tierLabels['expanded-12'],
    layoutKey: 'expanded-12',
    deskCount: 12,
    cols: 4,
    rows: 3,
    width: 15.8,
    depth: 13.8,
    deskSlots: buildDeskGrid([-4.65, -1.55, 1.55, 4.65], [-3.7, -0.9, 1.9]),
    aisleSpots: buildAisleSpots(15.8, 13.8, [-3.7, -0.9, 1.9]),
    pendantZRows: [-3.7, -0.9, 1.9],
    pendantWidth: 9.6,
    rugWidth: 11.8,
    rugDepth: 8.2,
    rugCenterZ: -0.85,
  },
  'hall-16': {
    tier: 'hall',
    tierLabel: getOfficeCatalogCopy().sim.tierLabels['hall-16'],
    layoutKey: 'hall-16',
    deskCount: 16,
    cols: 4,
    rows: 4,
    width: 16.6,
    depth: 16.6,
    deskSlots: buildDeskGrid([-4.8, -1.6, 1.6, 4.8], [-5.1, -2.35, 0.4, 3.15]),
    aisleSpots: buildAisleSpots(16.6, 16.6, [-5.1, -2.35, 0.4, 3.15]),
    pendantZRows: [-5.1, -2.35, 0.4, 3.15],
    pendantWidth: 10.2,
    rugWidth: 12.4,
    rugDepth: 10.8,
    rugCenterZ: -0.95,
  },
  'hall-20': {
    tier: 'hall',
    tierLabel: getOfficeCatalogCopy().sim.tierLabels['hall-20'],
    layoutKey: 'hall-20',
    deskCount: 20,
    cols: 5,
    rows: 4,
    width: 19.6,
    depth: 16.8,
    deskSlots: buildDeskGrid([-6.2, -3.1, 0.0, 3.1, 6.2], [-5.15, -2.4, 0.35, 3.1]),
    aisleSpots: buildAisleSpots(19.6, 16.8, [-5.15, -2.4, 0.35, 3.1]),
    pendantZRows: [-5.15, -2.4, 0.35, 3.1],
    pendantWidth: 12.8,
    rugWidth: 15.2,
    rugDepth: 10.9,
    rugCenterZ: -0.98,
  },
  'wing-24': {
    tier: 'hall',
    tierLabel: getOfficeCatalogCopy().sim.tierLabels['wing-24'],
    layoutKey: 'wing-24',
    deskCount: 24,
    cols: 6,
    rows: 4,
    width: 22.8,
    depth: 17.2,
    deskSlots: buildDeskGrid([-7.5, -4.5, -1.5, 1.5, 4.5, 7.5], [-5.25, -2.45, 0.35, 3.15]),
    aisleSpots: buildAisleSpots(22.8, 17.2, [-5.25, -2.45, 0.35, 3.15]),
    pendantZRows: [-5.25, -2.45, 0.35, 3.15],
    pendantWidth: 15.6,
    rugWidth: 18.2,
    rugDepth: 11.2,
    rugCenterZ: -0.95,
  },
  'plaza-36': {
    tier: 'hall',
    tierLabel: getOfficeCatalogCopy().sim.tierLabels['plaza-36'],
    layoutKey: 'plaza-36',
    deskCount: 36,
    cols: 6,
    rows: 6,
    width: 23.4,
    depth: 22.8,
    deskSlots: buildDeskGrid([-7.65, -4.59, -1.53, 1.53, 4.59, 7.65], [-7.8, -5.0, -2.2, 0.6, 3.4, 6.2]),
    aisleSpots: buildAisleSpots(23.4, 22.8, [-7.8, -5.0, -2.2, 0.6, 3.4, 6.2]),
    pendantZRows: [-6.4, -2.2, 2.0, 6.2],
    pendantWidth: 16.0,
    rugWidth: 18.8,
    rugDepth: 16.6,
    rugCenterZ: -0.8,
  },
  'grand-48': {
    tier: 'hall',
    tierLabel: getOfficeCatalogCopy().sim.tierLabels['grand-48'],
    layoutKey: 'grand-48',
    deskCount: 48,
    cols: 8,
    rows: 6,
    width: 29.2,
    depth: 23.2,
    deskSlots: buildDeskGrid(
      [-10.5, -7.5, -4.5, -1.5, 1.5, 4.5, 7.5, 10.5],
      [-7.9, -5.1, -2.3, 0.5, 3.3, 6.1],
    ),
    aisleSpots: buildAisleSpots(29.2, 23.2, [-7.9, -5.1, -2.3, 0.5, 3.3, 6.1]),
    pendantZRows: [-6.5, -2.3, 1.9, 6.1],
    pendantWidth: 21.4,
    rugWidth: 24.4,
    rugDepth: 16.8,
    rugCenterZ: -0.9,
  },
}

/**
 * 按房间配置容量与实际在场成员数，解析出差异化的 3D 房间物理尺寸、工位阵列与灯光地毯规格（最高 48 席大平层）。
 *
 * `locale` 参数可选：传入时 `tierLabel` 返回对应语言；不传时默认取运行时活动语言。
 */
export function resolveRoomLayoutSpec(capacity: number, memberCount = 0, locale?: string): RoomLayoutSpec {
  const target = Math.max(1, Math.round(Number(capacity) || 8), Math.round(Number(memberCount) || 0))
  let base: RoomLayoutSpec
  if (target <= 4) base = LAYOUT_SPECS['compact-4']!
  else if (target <= 6) base = LAYOUT_SPECS['standard-6']!
  else if (target <= 8) base = LAYOUT_SPECS['standard-8']!
  else if (target <= 12) base = LAYOUT_SPECS['expanded-12']!
  else if (target <= 16) base = LAYOUT_SPECS['hall-16']!
  else if (target <= 20) base = LAYOUT_SPECS['hall-20']!
  else if (target <= 28) base = LAYOUT_SPECS['wing-24']!
  else if (target <= 38) base = LAYOUT_SPECS['plaza-36']!
  else base = LAYOUT_SPECS['grand-48']!
  // Dynamically resolve tierLabel so runtime language switching works.
  const tierLabels = getOfficeCatalogCopy(locale).sim.tierLabels
  const dynamicLabel = tierLabels[base.layoutKey as keyof typeof tierLabels]
  return dynamicLabel ? { ...base, tierLabel: dynamicLabel } : base
}

const ROOM_META_KEY_PREFIX = 'weknora:office-room-meta:v1:'

interface RoomCustomMeta {
  capacity?: number
  description?: string
}

export interface CreateDepartmentInput {
  name: string
  color?: string
  capacity?: number
  description?: string
  backendTenantId?: number
  isHq?: boolean
  floorNo?: number
  sortOrder?: number
  zoneStyle?: string
}

export interface UpdateDepartmentInput {
  name?: string
  color?: string
  capacity?: number
  description?: string
}

export interface CreateEmployeeInput {
  name: string
  role: string
  deptId: string
  status?: SimEmployeeStatus
  seatKind?: 'human' | 'ai_agent' | 'ai_automation'
  backendUserId?: string
}

export interface UpdateEmployeeInput {
  name?: string
  role?: string
  deptId?: string
  status?: SimEmployeeStatus
}

function clampCapacity(val: number | undefined, fallback = 8): number {
  const n = Math.round(Number(val))
  if (!Number.isFinite(n)) return fallback
  return Math.max(1, Math.min(99, n))
}

export function normalizeMacaronColor(raw: string | undefined, index = 0): string {
  const trimmed = (raw || '').trim()
  if (/^#[0-9a-fA-F]{6}$/.test(trimmed)) return trimmed.toUpperCase()
  return MACARON_DEPT_COLORS[Math.abs(index) % MACARON_DEPT_COLORS.length]!
}

function defaultDeptDescription(name: string, isHq?: boolean): string {
  const d = getOfficeCatalogCopy().sim.deptDescriptions
  if (isHq) return d.hq
  if (/研发|技术|工程|AI|算法|数据/i.test(name)) return d.tech
  if (/市场|品牌|营销|增长|销售/i.test(name)) return d.marketing
  if (/设计|创意|体验|UI|美术/i.test(name)) return d.design
  return d.general
}

function mapBackendStatus(item: OfficePresenceItem): SimEmployeeStatus {
  if (item.online_state === 'offline') return 'offline'
  if (item.status === 'waiting_approval') return 'meeting'
  if (item.status === 'idle') return 'break'
  return 'working'
}

/**
 * 紧凑对称网格排布（支持各房间按容量动态变尺寸：按每列最大宽与每行最大深累加走廊间距，彻底杜绝大房间与相邻部门穿模碰撞）。
 */
export function computeCompactRoomGrid(
  departments: SimDepartment[],
  memberCounts?: ReadonlyMap<string, number>,
): SimDepartment[] {
  const count = departments.length
  if (count === 0) return []
  const cols = count <= 1 ? 1 : count <= 4 ? 2 : Math.ceil(Math.sqrt(count))
  const rows = Math.ceil(count / cols)

  const specs = departments.map((dept) =>
    resolveRoomLayoutSpec(dept.capacity, memberCounts?.get(dept.id) ?? 0),
  )

  const rowHeights = Array.from({ length: rows }, () => 0)
  for (let i = 0; i < count; i += 1) {
    const r = Math.floor(i / cols)
    rowHeights[r] = Math.max(rowHeights[r]!, specs[i]!.depth)
  }

  const totalDepth =
    rowHeights.reduce((sum, h) => sum + h, 0) + Math.max(0, rows - 1) * SIM_ROOM_GAP_Z
  const rowCentersZ: number[] = []
  let zCursor = -totalDepth / 2
  for (let r = 0; r < rows; r += 1) {
    const h = rowHeights[r]!
    rowCentersZ.push(zCursor + h / 2)
    zCursor += h + SIM_ROOM_GAP_Z
  }

  // 每行按该行实际房间宽度紧凑居中排布（含固定走廊间距），避免末行宽窄不一时偏心或重叠
  const centersX = new Array<number>(count).fill(0)
  for (let r = 0; r < rows; r += 1) {
    const startIdx = r * cols
    const endIdx = Math.min(count, startIdx + cols)
    const inRowCount = endIdx - startIdx
    let rowTotalW = Math.max(0, inRowCount - 1) * SIM_ROOM_GAP_X
    for (let idx = startIdx; idx < endIdx; idx += 1) {
      rowTotalW += specs[idx]!.width
    }
    let xCursor = -rowTotalW / 2
    for (let idx = startIdx; idx < endIdx; idx += 1) {
      const w = specs[idx]!.width
      centersX[idx] = xCursor + w / 2
      xCursor += w + SIM_ROOM_GAP_X
    }
  }

  return departments.map((dept, index) => {
    const gridRow = Math.floor(index / cols)
    const inRow = index % cols
    return {
      ...dept,
      gridCol: inRow,
      gridRow,
      x: Number(centersX[index]!.toFixed(3)),
      z: Number(rowCentersZ[gridRow]!.toFixed(3)),
    }
  })
}

export interface OfficeSimEngineOptions {
  scopeKey?: string
  storage?: StorageLike | null
  onRender?: (snapshot: SimRenderSnapshot) => void
}

export class OfficeSimEngine {
  private scopeKey: string
  private storage: StorageLike | null
  private listeners = new Set<(snapshot: SimRenderSnapshot) => void>()

  private departments: SimDepartment[] = []
  private employees: SimEmployee[] = []
  private roomMeta: Record<string, RoomCustomMeta> = {}

  private searchQuery = ''
  private selection: SimSelection = null
  private seq = 1

  constructor(options: OfficeSimEngineOptions = {}) {
    this.scopeKey = options.scopeKey || 'default'
    this.storage =
      options.storage !== undefined
        ? options.storage
        : typeof window !== 'undefined' && window.localStorage
          ? window.localStorage
          : null
    if (options.onRender) {
      this.listeners.add(options.onRender)
    }
    this.hydrateRoomMeta()
  }

  private metaStorageKey(): string {
    return `${ROOM_META_KEY_PREFIX}${this.scopeKey}`
  }

  setScopeKey(nextScopeKey: string): void {
    const normalized = nextScopeKey || 'default'
    if (normalized === this.scopeKey) return
    this.scopeKey = normalized
    this.departments = []
    this.employees = []
    this.roomMeta = {}
    this.selection = null
    this.hydrateRoomMeta()
    this.render()
  }

  subscribe(listener: (snapshot: SimRenderSnapshot) => void): () => void {
    this.listeners.add(listener)
    listener(this.getSnapshot())
    return () => {
      this.listeners.delete(listener)
    }
  }

  private hydrateRoomMeta(): void {
    if (!this.storage) return
    try {
      const raw = this.storage.getItem(this.metaStorageKey())
      if (!raw) return
      const parsed = JSON.parse(raw) as Record<string, RoomCustomMeta>
      if (parsed && typeof parsed === 'object') {
        this.roomMeta = parsed
      }
    } catch {
      this.roomMeta = {}
    }
  }

  private persistRoomMeta(): void {
    if (!this.storage) return
    try {
      this.storage.setItem(this.metaStorageKey(), JSON.stringify(this.roomMeta))
    } catch {
      // ignore storage quota errors
    }
  }

  private recomputeLayout(): void {
    const counts = new Map<string, number>()
    for (const emp of this.employees) {
      counts.set(emp.deptId, (counts.get(emp.deptId) ?? 0) + 1)
    }
    this.departments = computeCompactRoomGrid(this.departments, counts)
  }

  /** 保存某个真实部门的扩展容量与描述元数据 */
  setDepartmentRoomMeta(deptIdOrTenantId: string | number, meta: RoomCustomMeta): void {
    const key =
      typeof deptIdOrTenantId === 'number' ? `dept-${deptIdOrTenantId}` : deptIdOrTenantId
    this.roomMeta[key] = {
      ...this.roomMeta[key],
      ...(meta.capacity !== undefined ? { capacity: clampCapacity(meta.capacity, 8) } : {}),
      ...(meta.description !== undefined ? { description: meta.description.trim() } : {}),
    }
    const existing = this.departments.find((d) => d.id === key)
    if (existing) {
      if (meta.capacity !== undefined) existing.capacity = clampCapacity(meta.capacity, existing.capacity)
      if (meta.description !== undefined) {
        existing.description = meta.description.trim()
      }
      this.recomputeLayout()
    }
    this.persistRoomMeta()
    this.render()
  }

  private ensureValidSelection(): void {
    if (this.selection?.kind === 'department') {
      if (this.departments.some((d) => d.id === this.selection?.id)) return
    } else if (this.selection?.kind === 'employee') {
      if (this.employees.some((e) => e.id === this.selection?.id)) return
    }
    const firstDept = this.departments[0]
    this.selection = firstDept ? { kind: 'department', id: firstDept.id } : null
  }

  /**
   * 100% 权威同步后端真实分区与成员（含真人账号与已启用共享 AI 数字员工），绝不残留本地幽灵副本。
   */
  syncFromBackend(
    zones: readonly OfficeZoneRef[],
    items: readonly OfficePresenceItem[],
    fallbackScopeName?: string,
  ): void {
    const effectiveZones: OfficeZoneRef[] =
      zones.length > 0
        ? [...zones]
        : items.length > 0
          ? [
              {
                tenant_id: items[0]!.dept_tenant_id || 1,
                name: items[0]!.dept_name || fallbackScopeName || getOfficeCatalogCopy().sim.defaultDeptFallback,
                floor_no: 1,
                sort_order: 1,
                zone_color: MACARON_DEPT_COLORS[0],
                is_hq: false,
                total_members: items.length,
                working_members: items.filter((m) => m.status !== 'idle').length,
                ai_seat_count: items.filter((m) => (m.seat_kind ?? 'human') !== 'human').length,
              },
            ]
          : []

    const nextDepts: SimDepartment[] = effectiveZones.map((z, idx) => {
      const id = `dept-${z.tenant_id}`
      const savedMeta = this.roomMeta[id]
      const defaultCap = Math.max(8, (z.total_members || 0) + 4)
      const backendCap = typeof z.capacity === 'number' && z.capacity > 0 ? z.capacity : undefined
      const backendDesc = typeof z.description === 'string' ? z.description.trim() : undefined
      const resolvedDesc =
        backendDesc !== undefined
          ? backendDesc
          : savedMeta?.description !== undefined
            ? savedMeta.description.trim()
            : defaultDeptDescription(z.name || '', z.is_hq)
      return {
        id,
        name: z.name || fmtOfficeCatalog(getOfficeCatalogCopy().sim.deptIndexFallback, { idx: idx + 1 }),
        color: normalizeMacaronColor(z.zone_color, idx),
        capacity: clampCapacity(backendCap ?? savedMeta?.capacity, defaultCap),
        description: resolvedDesc,
        gridCol: 0,
        gridRow: 0,
        x: 0,
        z: 0,
        backendTenantId: z.tenant_id,
        isHq: Boolean(z.is_hq),
        floorNo: z.floor_no && z.floor_no >= 1 ? z.floor_no : 1,
        sortOrder: typeof z.sort_order === 'number' ? z.sort_order : idx * 10,
        zoneStyle: z.zone_style || 'modern_glass',
      }
    })

    this.departments = computeCompactRoomGrid(nextDepts)
    const validDeptIds = new Set(this.departments.map((d) => d.id))

    const nextEmployees: SimEmployee[] = []
    for (const item of items) {
      const targetDeptId = `dept-${item.dept_tenant_id}`
      const deptId = validDeptIds.has(targetDeptId)
        ? targetDeptId
        : (this.departments[0]?.id ?? '')
      if (!deptId) continue

      const kind = item.seat_kind ?? 'human'
      const isAI = kind !== 'human'
      const simCopy = getOfficeCatalogCopy().sim
      const defaultRole =
        kind === 'ai_automation'
          ? simCopy.roleAIAutomation
          : kind === 'ai_agent'
            ? simCopy.roleAIAgent
            : simCopy.roleMember

      nextEmployees.push({
        id: `emp-${item.user_id}`,
        name: item.user_name || (isAI ? simCopy.nameAIFallback : simCopy.nameMemberFallback),
        role: item.job_title?.trim() || defaultRole,
        deptId,
        status: mapBackendStatus(item),
        isAI,
        backendUserId: item.user_id,
        backendDeptTenantId: item.dept_tenant_id,
        seatKind: kind,
        aiEntityId: item.ai_entity_id,
        jobCategory: item.job_category || 'general',
        seatIndex: item.seat_index ?? 0,
        avatarVariant: item.avatar_variant || undefined,
        pendingDirectiveCount: item.pending_directive_count ?? 0,
        screenBadge: item.screen_badge,
        focusMode: Boolean(item.focus_mode),
        progressPct: typeof item.progress_pct === 'number' ? item.progress_pct : undefined,
        latestOutputSummary: item.latest_output_summary || undefined,
      })
    }

    this.employees = nextEmployees
    this.departments = nextDepts
    this.recomputeLayout()
    this.ensureValidSelection()
    this.render()
  }

  private nextId(prefix: string): string {
    this.seq += 1
    return `${prefix}-${Date.now().toString(36)}-${this.seq}`
  }

  /** 单测与纯内存辅助接口 */
  addDepartment(input: CreateDepartmentInput): SimDepartment {
    const name = input.name.trim()
    if (!name) throw new Error(getOfficeCatalogCopy().sim.errorDeptNameEmpty)
    const id = input.backendTenantId ? `dept-${input.backendTenantId}` : this.nextId('dept')
    const cap = clampCapacity(input.capacity, 8)
    const desc = (input.description || '').trim() || defaultDeptDescription(name, input.isHq)
    this.roomMeta[id] = { capacity: cap, description: desc }
    this.persistRoomMeta()
    const dept: SimDepartment = {
      id,
      name,
      color: normalizeMacaronColor(input.color, this.departments.length),
      capacity: cap,
      description: desc,
      gridCol: 0,
      gridRow: 0,
      x: 0,
      z: 0,
      backendTenantId: input.backendTenantId,
      isHq: input.isHq,
    }
    this.departments = [...this.departments.filter((d) => d.id !== id), dept]
    this.recomputeLayout()
    const laidOut = this.departments.find((d) => d.id === id)!
    this.selection = { kind: 'department', id }
    this.render()
    return laidOut
  }

  updateDepartment(deptId: string, patch: UpdateDepartmentInput): SimDepartment | null {
    const target = this.departments.find((d) => d.id === deptId)
    if (!target) return null
    if (patch.name !== undefined && patch.name.trim()) target.name = patch.name.trim()
    if (patch.color !== undefined) target.color = normalizeMacaronColor(patch.color)
    if (patch.capacity !== undefined) target.capacity = clampCapacity(patch.capacity, target.capacity)
    if (patch.description !== undefined) {
      target.description = patch.description.trim() || defaultDeptDescription(target.name, target.isHq)
    }
    this.roomMeta[deptId] = { capacity: target.capacity, description: target.description }
    this.persistRoomMeta()
    this.recomputeLayout()
    const updated = this.departments.find((d) => d.id === deptId) ?? target
    this.render()
    return { ...updated }
  }

  deleteDepartment(deptId: string): boolean {
    const idx = this.departments.findIndex((d) => d.id === deptId)
    if (idx < 0) return false
    this.employees = this.employees.filter((e) => e.deptId !== deptId)
    this.departments.splice(idx, 1)
    this.recomputeLayout()
    this.ensureValidSelection()
    this.render()
    return true
  }

  addEmployee(input: CreateEmployeeInput): SimEmployee {
    const name = input.name.trim()
    if (!name) throw new Error(getOfficeCatalogCopy().sim.errorEmpNameEmpty)
    const dept = this.departments.find((d) => d.id === input.deptId) ?? this.departments[0]
    if (!dept) throw new Error(getOfficeCatalogCopy().sim.errorNoDept)
    const kind = input.seatKind ?? 'human'
    const id = input.backendUserId ? `emp-${input.backendUserId}` : this.nextId('emp')
    const empCopy = getOfficeCatalogCopy().sim
    const emp: SimEmployee = {
      id,
      name,
      role: input.role.trim() || (kind === 'human' ? empCopy.roleMember : empCopy.nameAIFallback),
      deptId: dept.id,
      status: input.status ?? 'working',
      isAI: kind !== 'human',
      backendUserId: input.backendUserId,
      backendDeptTenantId: dept.backendTenantId,
      seatKind: kind,
    }
    this.employees.push(emp)
    this.selection = { kind: 'employee', id }
    this.render()
    return { ...emp }
  }

  updateEmployee(empId: string, patch: UpdateEmployeeInput): SimEmployee | null {
    const target = this.employees.find((e) => e.id === empId)
    if (!target) return null
    if (patch.name !== undefined && patch.name.trim()) target.name = patch.name.trim()
    if (patch.role !== undefined && patch.role.trim()) target.role = patch.role.trim()
    if (patch.status !== undefined) target.status = patch.status
    if (patch.deptId !== undefined && this.departments.some((d) => d.id === patch.deptId)) {
      target.deptId = patch.deptId
    }
    this.render()
    return { ...target }
  }

  deleteEmployee(empId: string): boolean {
    const idx = this.employees.findIndex((e) => e.id === empId)
    if (idx < 0) return false
    const removed = this.employees[idx]!
    this.employees.splice(idx, 1)
    if (this.selection?.kind === 'employee' && this.selection.id === empId) {
      this.selection = { kind: 'department', id: removed.deptId }
      this.ensureValidSelection()
    }
    this.render()
    return true
  }

  setSearchQuery(query: string): void {
    const normalized = query ?? ''
    if (normalized === this.searchQuery) return
    this.searchQuery = normalized
    this.render()
  }

  select(selection: SimSelection): void {
    this.selection = selection
    if (selection === null) {
      this.ensureValidSelection()
    }
    this.render()
  }

  getSnapshot(): SimRenderSnapshot {
    const q = this.searchQuery.trim().toLowerCase()
    const matchedDeptIds = new Set<string>()
    const matchedEmployeeIds = new Set<string>()

    const deptViews: SimDepartmentView[] = this.departments.map((dept) => {
      const deptMembers = this.employees.filter((e) => e.deptId === dept.id)
      const humanCount = deptMembers.filter((e) => !e.isAI).length
      const aiCount = deptMembers.filter((e) => e.isAI).length
      const memberCount = deptMembers.length
      const workingCount = deptMembers.filter((e) => e.status === 'working' || e.status === 'meeting').length
      const onlineCount = deptMembers.filter((e) => e.status !== 'offline').length
      const loadPercent = Math.min(
        100,
        Math.round((memberCount / Math.max(1, dept.capacity)) * 100),
      )
      const ll = getOfficeCatalogCopy().sim.loadLabels
      let loadStatus: SimDepartmentView['loadStatus'] = 'normal'
      let loadLabel = ll.normal
      if (memberCount === 0) {
        loadStatus = 'empty'
        loadLabel = ll.empty
      } else if (memberCount > dept.capacity || humanCount > dept.capacity) {
        loadStatus = 'full'
        loadLabel = ll.overCapacity
      } else if (memberCount >= dept.capacity) {
        loadStatus = 'full'
        loadLabel = ll.full
      } else if (loadPercent >= 75) {
        loadStatus = 'busy'
        loadLabel = ll.busy
      }

      if (q) {
        const deptHit =
          dept.name.toLowerCase().includes(q) || dept.description.toLowerCase().includes(q)
        if (deptHit) matchedDeptIds.add(dept.id)
      }

      return {
        ...dept,
        humanCount,
        aiCount,
        memberCount,
        workingCount,
        onlineCount,
        loadPercent,
        loadStatus,
        loadLabel,
      }
    })

    for (const emp of this.employees) {
      if (!q) continue
      const statusLabel = EMPLOYEE_STATUS_META[emp.status].label.toLowerCase()
      const aiTag = emp.isAI ? getOfficeCatalogCopy().sim.searchAITag : ''
      if (
        emp.name.toLowerCase().includes(q) ||
        emp.role.toLowerCase().includes(q) ||
        statusLabel.includes(q) ||
        aiTag.includes(q)
      ) {
        matchedEmployeeIds.add(emp.id)
        matchedDeptIds.add(emp.deptId)
      }
    }

    const filteredDepartments = q
      ? deptViews.filter((d) => matchedDeptIds.has(d.id))
      : deptViews
    const filteredEmployees = q
      ? this.employees.filter((e) => matchedEmployeeIds.has(e.id) || matchedDeptIds.has(e.deptId))
      : [...this.employees]

    const totalEmployees = this.employees.length
    const humanCount = this.employees.filter((e) => !e.isAI).length
    const aiCount = this.employees.filter((e) => e.isAI).length
    const workingCount = this.employees.filter((e) => e.status === 'working').length
    const breakCount = this.employees.filter((e) => e.status === 'break').length
    const meetingCount = this.employees.filter((e) => e.status === 'meeting').length
    const offlineCount = this.employees.filter((e) => e.status === 'offline').length
    const onlineCount = totalEmployees - offlineCount
    const totalCapacity = deptViews.reduce((sum, d) => sum + d.capacity, 0)
    const avgLoadPercent =
      deptViews.length > 0 && totalCapacity > 0
        ? Math.min(100, Math.round((totalEmployees / totalCapacity) * 100))
        : 0

    return {
      departments: deptViews,
      filteredDepartments,
      employees: this.employees.map((e) => ({ ...e })),
      filteredEmployees: filteredEmployees.map((e) => ({ ...e })),
      matchedDeptIds,
      matchedEmployeeIds,
      searchQuery: this.searchQuery,
      selection: this.selection ? { ...this.selection } : null,
      stats: {
        totalDepartments: deptViews.length,
        totalEmployees,
        humanCount,
        aiCount,
        workingCount,
        breakCount,
        meetingCount,
        offlineCount,
        onlineCount,
        totalCapacity,
        avgLoadPercent,
      },
    }
  }

  render(): SimRenderSnapshot {
    const snap = this.getSnapshot()
    for (const listener of this.listeners) {
      listener(snap)
    }
    return snap
  }
}
