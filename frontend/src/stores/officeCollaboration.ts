import { computed, ref, shallowRef } from 'vue'
import { defineStore } from 'pinia'
import { fetchEventSource } from '@microsoft/fetch-event-source'

import {
  completeDirective as completeDirectiveRequest,
  confirmAIDirective as confirmAIDirectiveRequest,
  createAIDirective as createAIDirectiveRequest,
  createDirective,
  getDirectiveInbox,
  getOfficePresence,
  getOfficeMemberTimeline,
  listDirectiveEvents,
  listDirectives,
  markDirectiveRead,
  officeStreamPath,
  replyDirective,
  type DirectiveCreateInput,
  type DirectiveEvent,
  type DirectiveListQuery,
  type OfficeDepartmentRef,
  type OfficeMemberTimeline,
  type OfficePresenceFrame,
  type OfficePresenceItem,
  type OfficePresenceSnapshot,
  type OfficeZoneRef,
  type SupervisorDirective,
} from '@/api/officeCollaboration'
import { getApiBaseUrl } from '@/utils/api-base'
import { refreshAccessTokenShared } from '@/utils/authRefresh'
import { generateRandomString } from '@/utils'
import i18n from '@/i18n'

// 任务182/A93：数字员工办公室的共享状态。
//
// 5 个要点：
//   1. **一份数据三个视图**：3D / 2D 平面图 / 列表共用同一份 presence 快照，
//      切视图只换渲染器，不重拉数据（也保证三视图计数与状态完全一致）。
//   2. **SSE 只在页面存活期订阅**：视图卸载必须 stopStream()，否则切页后
//      连接会持续占用（后端单用户 ≤3 路连接上限就是为这种泄漏设计的）。
//   3. **指令事件单独成流**：presence 帧只说明「谁的状态变了」，
//      指令发令/回执由 directive 帧驱动 3D 流光与角标（任务183）。
//   4. **皮肤与屏保是本地偏好**：属于界面风格，落 localStorage，
//      不写后端（避免把纯展示偏好塞进企业配置表）。
//   5. **批量选择限于本部门**：跨部门批量发令在后端会被 403，
//      前端先把范围收在本部门，避免用户点出必失败的组合。

const PREF_SKIN_KEY = 'weknora_office_avatar_skin'
const PREF_SAVER_KEY = 'weknora_office_screen_saver'

/** 3D 场景收到的一条动效指令（用于流光信标与角标）。 */
export interface OfficeDirectiveBeacon {
  /** 本次信标的唯一键（同一指令重复推送时不重复播动画）。 */
  key: string
  directiveId: string
  targetUserId: string
  /** sent = 发令流光；replied/completed = 翻绿。 */
  kind: 'sent' | 'acknowledged'
  directiveType: string
}

export const useOfficeCollaborationStore = defineStore('officeCollaboration', () => {
  const snapshot = ref<OfficePresenceSnapshot | null>(null)
  const loading = ref(false)
  const lastError = ref('')

  /** 当前视图作用部门（0 = 按角色裁剪 / 全公司）。 */
  const deptTenantId = ref(0)

  /** 皮肤与屏保（本地偏好）。 */
  const avatarSkin = ref<'pets' | 'humanoid'>(
    (localStorage.getItem(PREF_SKIN_KEY) as 'pets' | 'humanoid') || 'pets',
  )
  const screenSaver = ref<'fun' | 'business'>(
    (localStorage.getItem(PREF_SAVER_KEY) as 'fun' | 'business') || 'fun',
  )

  /** SSE 连接状态：用于 HUD 显示「实时/离线」。 */
  const streaming = ref(false)

  /**
   * 动效信标队列。
   *
   * shallowRef：放进来的都是普通对象，只要整体替换即可触发场景层消费；
   * 用 ref 会让每个字段都变成响应式代理，对高频 SSE 帧是纯浪费。
   */
  const beacons = shallowRef<OfficeDirectiveBeacon[]>([])

  /** 最近一次指令相关变更（抽屉据此刷新流水）。 */
  const directiveRevision = ref(0)
  /** 最近一次 SSE 快照时间（员工页据此节流刷新待办与时间轴）。 */
  const lastUpdatedAt = ref('')

  let streamAbort: AbortController | null = null
  let streamTenantId = 0
  let streamDeptTenantId = 0
  let streamGeneration = 0
  let terminalStreamFailure = false
  let streamAuthRefreshAttempted = false
  let restartTimer: number | null = null

  const items = computed<OfficePresenceItem[]>(() => snapshot.value?.items ?? [])
  const totalMembers = computed(() => snapshot.value?.total_members ?? items.value.length)
  const workingMembers = computed(() => snapshot.value?.working_members ?? 0)
  const scope = computed(() => snapshot.value?.scope ?? 'self')

  /**
   * 缓存全公司分区与全量可切换部门列表（修复下钻 L2 后单部门快照返回空 departments，
   * 导致左上切换器退化显示数字 ID 且无法直切其他部门的断链问题）。
   */
  const cachedCompanyTenantId = ref(0)
  const cachedCompanyZones = ref<OfficeZoneRef[]>([])
  const cachedCompanyDepartments = ref<OfficeDepartmentRef[]>([])

  function syncCompanyDirectoryCache(snap: OfficePresenceSnapshot | null) {
    if (!snap) return
    if (snap.company_tenant_id && cachedCompanyTenantId.value && snap.company_tenant_id !== cachedCompanyTenantId.value) {
      cachedCompanyZones.value = []
      cachedCompanyDepartments.value = []
    }
    if (snap.company_tenant_id) cachedCompanyTenantId.value = snap.company_tenant_id

    const rawZones = snap.zones ?? []
    const rawDepts = snap.departments ?? []
    const isFullCompanySnapshot =
      deptTenantId.value === 0 && (snap.scope === 'company' || rawZones.length > 1)

    if (isFullCompanySnapshot && rawZones.length > 0) {
      // 全公司总览快照：整份刷新全量分区基准
      cachedCompanyZones.value = [...rawZones]
    } else if (rawZones.length > 0 && cachedCompanyZones.value.length > 0) {
      // 单部门 L2 快照或 SSE 帧（deptTenantId > 0）：仅按 tenant_id 原地更新当前部门人数，保留全部兄弟部门！
      const patchById = new Map(rawZones.map((z) => [z.tenant_id, z]))
      cachedCompanyZones.value = cachedCompanyZones.value.map((z) => patchById.get(z.tenant_id) ?? z)
    }

    if (cachedCompanyZones.value.length > 0 || rawDepts.length > 0) {
      // 合并 zones（含总公司 HQ 房间）与 departments，保证总公司与各子部门均可一键互切
      const merged = new Map<number, OfficeDepartmentRef>()
      for (const z of cachedCompanyZones.value) {
        merged.set(z.tenant_id, {
          tenant_id: z.tenant_id,
          name: z.name,
          total_members: z.total_members,
          working_count: z.working_members,
        })
      }
      for (const d of rawDepts) {
        merged.set(d.tenant_id, d)
      }
      if (merged.size > 0) {
        cachedCompanyDepartments.value = [...merged.values()]
      }
    }
  }

  const zones = computed<OfficeZoneRef[]>(() => {
    const live = snapshot.value?.zones ?? []
    if (live.length > 1) return live
    if (cachedCompanyZones.value.length > 0) return cachedCompanyZones.value
    return live
  })

  const departments = computed<OfficeDepartmentRef[]>(() => {
    if (cachedCompanyDepartments.value.length > 0) return cachedCompanyDepartments.value
    return snapshot.value?.departments ?? []
  })

  /** 当前可见成员的 user_id 集合（3D 只渲染这些工位）。 */
  const memberIds = computed(() => new Set(items.value.map((item) => item.user_id)))

  function setSkin(next: 'pets' | 'humanoid') {
    avatarSkin.value = next
    localStorage.setItem(PREF_SKIN_KEY, next)
  }

  function setScreenSaver(next: 'fun' | 'business') {
    screenSaver.value = next
    localStorage.setItem(PREF_SAVER_KEY, next)
  }

  function setDept(next: number) {
    deptTenantId.value = Number(next) || 0
  }

  let loadSeq = 0

  /** 拉快照。tenantId 由调用方传入（与路由/当前空间一致）。 */
  async function load(tenantId: number | string) {
    if (!tenantId) return
    const seq = ++loadSeq
    loading.value = true
    lastError.value = ''
    try {
      const resp = await getOfficePresence(tenantId, deptTenantId.value || undefined)
      if (seq !== loadSeq) return
      snapshot.value = resp.data
      syncCompanyDirectoryCache(snapshot.value)
    } catch (err: any) {
      if (seq !== loadSeq) return
      // 403/404 都不该在这里重试：由页面渲染空态提示，交给上层决定文案。
      lastError.value = err?.message || ''
      snapshot.value = null
    } finally {
      if (seq === loadSeq) {
        loading.value = false
      }
    }
  }

  /** 拉某员工时间轴（抽屉用；不缓存，保证时长与计数新鲜）。 */
  async function loadTimeline(
    tenantId: number | string,
    userId: string,
  ): Promise<OfficeMemberTimeline | null> {
    try {
      const resp = await getOfficeMemberTimeline(
        tenantId,
        userId,
        deptTenantId.value || undefined,
      )
      return resp.data
    } catch {
      return null
    }
  }

  /**
   * 用服务端当前部门裁剪后的完整 presence 帧原子替换快照。
   *
   * SSE 的 items 已是完整范围，不能按 user_id 合并，否则离职/停用成员会一直
   * 残留。zones / org_version 等快照字段也同样整份替换。
   *
   * 任务184/185 复核返工 P1-1：员工「我的协同与批示」页不调用 `load()`，
   * `snapshot` 初始为 null。原实现在 null 时直接 return，导致该页收到
   * snapshot/update 帧后 lastUpdatedAt 与 directiveRevision 永不更新，
   * 新批示不会自动刷新。现在改为用帧自带字段就地初始化快照。
   */
  function applyPresenceFrame(frame: OfficePresenceFrame) {
    const hasItems = Object.prototype.hasOwnProperty.call(frame, 'items')
    const hasMetadata = ['departments', 'zones', 'org_version', 'company_brand'].some((key) =>
      Object.prototype.hasOwnProperty.call(frame, key),
    )
    if (!hasItems && !hasMetadata) return
    const generatedAt = frame.generated_at || new Date().toISOString()

    // 首帧 / 员工页空快照：用帧内容初始化，不做 pending 对比（无上一帧可比）。
    const base = snapshot.value
    if (!base) {
      const initialItems = hasItems ? frame.items ?? [] : []
      snapshot.value = {
        company_tenant_id: frame.scope_tenant_id ?? 0,
        scope_tenant_id: frame.scope_tenant_id ?? 0,
        scope: frame.scope ?? 'self',
        generated_at: generatedAt,
        ...(typeof frame.event_seq === 'number' ? { event_seq: frame.event_seq } : {}),
        total_members: frame.total_members ?? initialItems.length,
        working_members:
          frame.working_members ??
          initialItems.filter((item) => item.status !== 'idle' && item.status !== 'error').length,
        items: initialItems,
        departments: frame.departments ?? null,
        zones: frame.zones ?? null,
        org_version: frame.org_version ?? 0,
        company_brand: frame.company_brand ?? null,
      }
      syncCompanyDirectoryCache(snapshot.value)
      lastUpdatedAt.value = generatedAt
      return
    }

    const previousById = new Map((base.items ?? []).map((item) => [item.user_id, item]))
    const nextById = new Map((hasItems ? frame.items ?? [] : base.items ?? []).map((item) => [item.user_id, item]))

    if (hasItems) {
      for (const item of nextById.values()) {
        const previous = previousById.get(item.user_id)
        if (!previous || previous.pending_directive_count <= 0) continue
        if (item.pending_directive_count < previous.pending_directive_count) {
          pushBeacon({
            key: `${item.user_id}:ack:${item.pending_directive_count}:${generatedAt}`,
            directiveId: '',
            targetUserId: item.user_id,
            kind: 'acknowledged',
            directiveType: 'instruct',
          })
          directiveRevision.value += 1
        }
      }
    }

    const nextItems = [...nextById.values()]
    const working = nextItems.filter(
      (item) => item.status !== 'idle' && item.status !== 'error',
    ).length
    snapshot.value = {
      ...base,
      ...(frame.scope ? { scope: frame.scope } : {}),
      ...(frame.scope_tenant_id ? { scope_tenant_id: frame.scope_tenant_id } : {}),
      items: nextItems,
      total_members: frame.total_members ?? (hasItems ? nextItems.length : base.total_members),
      working_members: frame.working_members ?? (hasItems ? working : base.working_members),
      generated_at: generatedAt,
      ...(typeof frame.event_seq === 'number' ? { event_seq: frame.event_seq } : {}),
      ...(Object.prototype.hasOwnProperty.call(frame, 'departments')
        ? { departments: frame.departments }
        : {}),
      ...(Object.prototype.hasOwnProperty.call(frame, 'zones') ? { zones: frame.zones } : {}),
      ...(Object.prototype.hasOwnProperty.call(frame, 'org_version')
        ? { org_version: frame.org_version }
        : {}),
      ...(Object.prototype.hasOwnProperty.call(frame, 'company_brand')
        ? { company_brand: frame.company_brand }
        : {}),
    }
    syncCompanyDirectoryCache(snapshot.value)
    lastUpdatedAt.value = generatedAt
  }

  /** 把一条动效信标入队（去重：同一指令同一类事件只播一次）。 */
  function pushBeacon(beacon: OfficeDirectiveBeacon) {
    if (beacons.value.some((existing) => existing.key === beacon.key)) return
    beacons.value = [...beacons.value, beacon]
  }

  /** 场景层消费完一条信标后调用，避免队列无限增长。 */
  function consumeBeacon(key: string) {
    beacons.value = beacons.value.filter((beacon) => beacon.key !== key)
  }

  /**
   * 订阅当前部门范围的 SSE。
   *
   * token 走 Authorization 头；部门 ID 必须进入 query，避免公司视图的流污染
   * 下钻数据。401/403 是认证/权限致命错误，onerror 显式抛错终止库内重连，
   * .catch 也不再安排手动重连。
   */
  function startStream(tenantId: number | string, nextDeptTenantId = deptTenantId.value) {
    const numeric = Number(tenantId)
    const numericDeptTenantId = Number(nextDeptTenantId) || 0
    if (!numeric) return
    if (
      streamAbort &&
      streamTenantId === numeric &&
      streamDeptTenantId === numericDeptTenantId &&
      !terminalStreamFailure
    ) {
      return
    }
    stopStream()

    streamTenantId = numeric
    streamDeptTenantId = numericDeptTenantId
    const token = localStorage.getItem('weknora_token') || ''
    const selected = localStorage.getItem('weknora_selected_tenant_id')
    const controller = new AbortController()
    streamAbort = controller
    streaming.value = true
    terminalStreamFailure = false
    const generation = ++streamGeneration
    let reconnectAttempt = 0
    const isCurrentStream = () =>
      generation === streamGeneration && streamAbort === controller && !controller.signal.aborted

    const url = `${getApiBaseUrl()}${officeStreamPath(numeric, numericDeptTenantId)}`
    void fetchEventSource(url, {
      method: 'GET',
      headers: {
        Authorization: token ? `Bearer ${token}` : '',
        Accept: 'text/event-stream',
        'Accept-Language': i18n.global.locale?.value || 'zh-CN',
        'X-Request-ID': generateRandomString(12),
        ...(selected ? { 'X-Tenant-ID': selected } : {}),
      },
      signal: controller.signal,
      openWhenHidden: true,
      onopen: async (response) => {
        if (!isCurrentStream()) return
        if (response.ok) {
          reconnectAttempt = 0
          streamAuthRefreshAttempted = false
          streaming.value = true
          return
        }
        streaming.value = false
        // 任务213/A119：若持有 refresh_token 且尚未刷新重试，遇到 401 自动尝试单飞刷新后重连；
        // 无 refresh_token 或刷新失败则标为终态，绝不死循环重试。
        if (
          response.status === 401 &&
          !streamAuthRefreshAttempted &&
          Boolean(localStorage.getItem('weknora_refresh_token'))
        ) {
          streamAuthRefreshAttempted = true
          try {
            const refreshed = await refreshAccessTokenShared()
            if (refreshed && isCurrentStream()) {
              controller.abort()
              streamAbort = null
              startStream(numeric, numericDeptTenantId)
              return
            }
          } catch {
            // fall through to terminal failure
          }
        }
        if (response.status >= 400 && response.status < 500 &&
            response.status !== 408 && response.status !== 429) {
          terminalStreamFailure = true
        }
        throw new Error(`office stream refused: ${response.status}`)
      },
      onmessage(event) {
        if (!isCurrentStream() || !event.data) return
        let payload: any
        try {
          payload = JSON.parse(event.data)
        } catch {
          return
        }
        if (event.event === 'directive' || payload?.type === 'directive') {
          const directive = payload?.directive || {}
          const acknowledged =
            directive.status === 'replied' || directive.status === 'completed'
          pushBeacon({
            key: `${directive.id || 'unknown'}:${acknowledged ? 'ack' : 'sent'}`,
            directiveId: String(directive.id || ''),
            targetUserId: String(directive.target_user_id || ''),
            kind: acknowledged ? 'acknowledged' : 'sent',
            directiveType: String(directive.directive_type || 'instruct'),
          })
          directiveRevision.value += 1
        }
        // event:update / presence 都携带当前范围的完整 items；只应用一次。
        if (['items', 'departments', 'zones', 'org_version', 'company_brand'].some((key) =>
          Object.prototype.hasOwnProperty.call(payload || {}, key),
        )) {
          applyPresenceFrame(payload)
        }
      },
      onclose() {
        if (!isCurrentStream()) return
        // 服务端主动收尾（最长存活 30 分钟）——按设计重连。
        streaming.value = false
        scheduleReconnect(numeric, numericDeptTenantId, generation, reconnectAttempt++)
      },
      onerror() {
        if (!isCurrentStream()) return undefined
        streaming.value = false
        if (terminalStreamFailure) {
          throw new Error('office stream terminated after authentication or permission failure')
        }
        // 显式返回带上限指数退避毫秒数（覆盖 fetchEventSource 默认固定 1000ms 重试）。
        return Math.min(5000 * 2 ** Math.min(reconnectAttempt++, 3), 30000)
      },
    }).catch(() => {
      if (!isCurrentStream()) return
      streaming.value = false
      if (!terminalStreamFailure) {
        scheduleReconnect(numeric, numericDeptTenantId, generation, reconnectAttempt++)
      }
    })
  }

  function scheduleReconnect(tenantId: number, deptTenantId: number, generation: number, attempt = 0) {
    if (restartTimer !== null || terminalStreamFailure) return
    if (!streamAbort || generation !== streamGeneration) return
    const delayMs = Math.min(5000 * 2 ** Math.max(0, Math.min(attempt, 3)), 30000)
    restartTimer = window.setTimeout(() => {
      restartTimer = null
      if (terminalStreamFailure || generation !== streamGeneration || !streamAbort) return
      streamAbort = null
      startStream(tenantId, deptTenantId)
    }, delayMs)
  }

  function resetState() {
    loadSeq += 1
    streamAuthRefreshAttempted = false
    stopStream()
    snapshot.value = null
    loading.value = false
    lastError.value = ''
    deptTenantId.value = 0
    beacons.value = []
    lastUpdatedAt.value = ''
    cachedCompanyTenantId.value = 0
    cachedCompanyZones.value = []
    cachedCompanyDepartments.value = []
  }

  function stopStream() {
    streamGeneration += 1
    if (restartTimer !== null) {
      window.clearTimeout(restartTimer)
      restartTimer = null
    }
    if (streamAbort) {
      streamAbort.abort()
      streamAbort = null
    }
    streaming.value = false
    streamTenantId = 0
    streamDeptTenantId = 0
    terminalStreamFailure = false
  }

  /** 发令（单发或本部门群发），成功后推一条本地信标让 3D 立刻有反馈。 */
  async function sendDirective(tenantId: number | string, input: DirectiveCreateInput) {
    const resp = await createDirective(tenantId, input)
    const rows = resp.data ?? []
    for (const row of rows) {
      pushBeacon({
        key: `${row.id}:sent`,
        directiveId: row.id,
        targetUserId: row.target_user_id,
        kind: 'sent',
        directiveType: row.directive_type,
      })
    }
    directiveRevision.value += 1
    return rows
  }

  /** 我的待办（普通员工「我的协同与批示」用）。 */
  async function loadInbox(tenantId: number | string, limit = 50) {
    const resp = await getDirectiveInbox(tenantId, limit)
    return {
      items: resp.data?.items ?? [],
      pendingCount: resp.data?.pending_count ?? 0,
    }
  }

  /** 台账检索（追溯台账弹窗用）。 */
  async function searchDirectives(tenantId: number | string, query: DirectiveListQuery) {
    const resp = await listDirectives(tenantId, query)
    return {
      items: resp.data?.items ?? [],
      total: resp.data?.total ?? 0,
    }
  }

  /** 某条指令的完整流水。 */
  async function loadDirectiveEvents(
    tenantId: number | string,
    directiveId: string,
  ): Promise<DirectiveEvent[]> {
    try {
      const resp = await listDirectiveEvents(tenantId, directiveId)
      return resp.data ?? []
    } catch {
      return []
    }
  }

  /** 员工侧确认已读 / 回复 / 完结（角色由后端校验）。 */
  async function ackDirective(
    tenantId: number | string,
    directiveId: string,
    action: 'read' | 'reply',
    summary = '',
  ): Promise<SupervisorDirective | null> {
    const resp =
      action === 'read'
        ? await markDirectiveRead(tenantId, directiveId)
        : await replyDirective(tenantId, directiveId, summary)
    directiveRevision.value += 1
    return resp.data ?? null
  }

  /** 主管完结自己下发的指令（角色与发件人身份由后端校验）。 */
  async function completeDirective(
    tenantId: number | string,
    directiveId: string,
  ): Promise<SupervisorDirective | null> {
    const resp = await completeDirectiveRequest(tenantId, directiveId)
    directiveRevision.value += 1
    return resp.data ?? null
  }

  /** 任务194/A105：向 AI 工位下发指令。 */
  async function createAIDirective(
    tenantId: number | string,
    input: { target_kind: string; target_entity_id: string; directive_type: string; title: string; content: string },
  ): Promise<SupervisorDirective | null> {
    const resp = await createAIDirectiveRequest(tenantId, input)
    directiveRevision.value += 1
    return resp.data ?? null
  }

  /** 任务194/A105：发起人在线确认执行 AI 指令。 */
  async function confirmAIDirective(
    tenantId: number | string,
    directiveId: string,
  ): Promise<SupervisorDirective | null> {
    const resp = await confirmAIDirectiveRequest(tenantId, directiveId)
    directiveRevision.value += 1
    return resp.data ?? null
  }

  return {
    // state
    snapshot,
    loading,
    lastError,
    deptTenantId,
    avatarSkin,
    screenSaver,
    streaming,
    beacons,
    directiveRevision,
    lastUpdatedAt,
    // derived
    items,
    totalMembers,
    workingMembers,
    departments,
    zones,
    scope,
    memberIds,
    // actions
    setSkin,
    setScreenSaver,
    setDept,
    load,
    loadTimeline,
    applyPresenceFrame,
    pushBeacon,
    consumeBeacon,
    startStream,
    stopStream,
    resetState,
    sendDirective,
    loadInbox,
    searchDirectives,
    loadDirectiveEvents,
    ackDirective,
    completeDirective,
    createAIDirective,
    confirmAIDirective,
  }
})
