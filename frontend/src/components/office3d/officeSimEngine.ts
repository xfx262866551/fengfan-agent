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
  pendingDirectiveCount?: number
  screenBadge?: string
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

export const EMPLOYEE_STATUS_META: Record<
  SimEmployeeStatus,
  { label: string; badge: string; color: string; bg: string }
> = {
  working: {
    label: '工作中',
    badge: '💻',
    color: '#0f766e',
    bg: 'rgba(143, 201, 190, 0.28)',
  },
  break: {
    label: '待命休息',
    badge: '☕',
    color: '#b45309',
    bg: 'rgba(238, 208, 138, 0.32)',
  },
  meeting: {
    label: '协作审批',
    badge: '💬',
    color: '#4338ca',
    bg: 'rgba(195, 177, 232, 0.32)',
  },
  offline: {
    label: '离线',
    badge: '💤',
    color: '#64748b',
    bg: 'rgba(148, 163, 184, 0.24)',
  },
}

/** 单个等距陶土房间世界尺寸与走廊间距（米） */
export const SIM_ROOM_WIDTH = 12.6
export const SIM_ROOM_DEPTH = 10.6
export const SIM_ROOM_GAP_X = 3.0
export const SIM_ROOM_GAP_Z = 3.4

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
  if (isHq) return '统筹企业战略决策、跨部门资源协同与核心经营管理'
  if (/研发|技术|工程|AI|算法|数据/i.test(name)) return '负责核心产品架构研发、智能体工程化与技术攻坚'
  if (/市场|品牌|营销|增长|销售/i.test(name)) return '负责品牌视觉传播、市场增长策略与客户渠道拓展'
  if (/设计|创意|体验|UI|美术/i.test(name)) return '负责产品交互体验设计、3D 视觉资产与品牌美学规范'
  return '负责日常业务流转、跨团队高效协作与专项任务推进'
}

function mapBackendStatus(item: OfficePresenceItem): SimEmployeeStatus {
  if (item.online_state === 'offline') return 'offline'
  if (item.status === 'waiting_approval') return 'meeting'
  if (item.status === 'idle') return 'break'
  return 'working'
}

/**
 * 紧凑对称网格排布（3–4 间采用 2 列聚落而非细长单排，配合正交相机自动取景杜绝边角裁切）。
 */
export function computeCompactRoomGrid(departments: SimDepartment[]): SimDepartment[] {
  const count = departments.length
  if (count === 0) return []
  const cols = count <= 1 ? 1 : count <= 4 ? 2 : Math.ceil(Math.sqrt(count))
  const rows = Math.ceil(count / cols)
  const stepX = SIM_ROOM_WIDTH + SIM_ROOM_GAP_X
  const stepZ = SIM_ROOM_DEPTH + SIM_ROOM_GAP_Z

  return departments.map((dept, index) => {
    const gridRow = Math.floor(index / cols)
    const inRow = index % cols
    const colsInThisRow = gridRow === rows - 1 ? count - gridRow * cols : cols
    const centeredColOffset = inRow - (colsInThisRow - 1) / 2
    const centeredRowOffset = gridRow - (rows - 1) / 2
    return {
      ...dept,
      gridCol: inRow,
      gridRow,
      x: Number((centeredColOffset * stepX).toFixed(3)),
      z: Number((centeredRowOffset * stepZ).toFixed(3)),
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
      if (meta.description !== undefined && meta.description.trim()) {
        existing.description = meta.description.trim()
      }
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
                name: items[0]!.dept_name || fallbackScopeName || '本部门办公区',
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
      return {
        id,
        name: z.name || `部门 ${idx + 1}`,
        color: normalizeMacaronColor(z.zone_color, idx),
        capacity: clampCapacity(savedMeta?.capacity, defaultCap),
        description:
          savedMeta?.description?.trim() || defaultDeptDescription(z.name || '', z.is_hq),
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
      const defaultRole =
        kind === 'ai_automation'
          ? 'AI 流程自动化员工'
          : kind === 'ai_agent'
            ? 'AI 智能体数字员工'
            : '部门成员'

      nextEmployees.push({
        id: `emp-${item.user_id}`,
        name: item.user_name || (isAI ? 'AI 数字员工' : '成员'),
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
        pendingDirectiveCount: item.pending_directive_count ?? 0,
        screenBadge: item.screen_badge,
      })
    }

    this.employees = nextEmployees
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
    if (!name) throw new Error('部门名称不能为空')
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
    this.departments = computeCompactRoomGrid([...this.departments.filter((d) => d.id !== id), dept])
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
    this.render()
    return { ...target }
  }

  deleteDepartment(deptId: string): boolean {
    const idx = this.departments.findIndex((d) => d.id === deptId)
    if (idx < 0) return false
    this.employees = this.employees.filter((e) => e.deptId !== deptId)
    this.departments.splice(idx, 1)
    this.departments = computeCompactRoomGrid(this.departments)
    this.ensureValidSelection()
    this.render()
    return true
  }

  addEmployee(input: CreateEmployeeInput): SimEmployee {
    const name = input.name.trim()
    if (!name) throw new Error('员工姓名不能为空')
    const dept = this.departments.find((d) => d.id === input.deptId) ?? this.departments[0]
    if (!dept) throw new Error('请先选择有效部门')
    const kind = input.seatKind ?? 'human'
    const id = input.backendUserId ? `emp-${input.backendUserId}` : this.nextId('emp')
    const emp: SimEmployee = {
      id,
      name,
      role: input.role.trim() || (kind === 'human' ? '部门成员' : 'AI 数字员工'),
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
      let loadStatus: SimDepartmentView['loadStatus'] = 'normal'
      let loadLabel = '运转正常'
      if (memberCount === 0) {
        loadStatus = 'empty'
        loadLabel = '待入驻'
      } else if (memberCount >= dept.capacity) {
        loadStatus = 'full'
        loadLabel = '满编运行'
      } else if (loadPercent >= 75) {
        loadStatus = 'busy'
        loadLabel = '高负荷'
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
      const aiTag = emp.isAI ? 'ai 数字员工 智能体 自动化' : ''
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
