import { computed, ref, shallowRef } from 'vue'
import { defineStore } from 'pinia'
import { fetchEventSource } from '@microsoft/fetch-event-source'

import {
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
  type OfficeMemberTimeline,
  type OfficePresenceItem,
  type OfficePresenceSnapshot,
  type SupervisorDirective,
} from '@/api/officeCollaboration'
import { getApiBaseUrl } from '@/utils/api-base'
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

  let streamAbort: AbortController | null = null
  let streamTenantId = 0
  let restartTimer: number | null = null

  const items = computed<OfficePresenceItem[]>(() => snapshot.value?.items ?? [])
  const totalMembers = computed(() => snapshot.value?.total_members ?? items.value.length)
  const workingMembers = computed(() => snapshot.value?.working_members ?? 0)
  const departments = computed(() => snapshot.value?.departments ?? [])
  const scope = computed(() => snapshot.value?.scope ?? 'self')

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

  /** 拉快照。tenantId 由调用方传入（与路由/当前空间一致）。 */
  async function load(tenantId: number | string) {
    if (!tenantId) return
    loading.value = true
    lastError.value = ''
    try {
      const resp = await getOfficePresence(tenantId, deptTenantId.value || undefined)
      snapshot.value = resp.data
    } catch (err: any) {
      // 403/404 都不该在这里重试：由页面渲染空态提示，交给上层决定文案。
      lastError.value = err?.message || ''
      snapshot.value = null
    } finally {
      loading.value = false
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
   * 合并一帧 presence 增量。
   *
   * 帧里只带变化的员工，因此要按 user_id 做 upsert；
   * 同时重算 working/total，保证 HUD 计数与 3D 铭牌同源。
   */
  function applyPresenceFrame(frame: { items?: OfficePresenceItem[] | null }) {
    const incoming = frame.items ?? []
    if (!incoming.length) return
    const base = snapshot.value
    if (!base) return
    const byId = new Map((base.items ?? []).map((item) => [item.user_id, item]))
    for (const item of incoming) {
      byId.set(item.user_id, item)
    }
    const merged = [...byId.values()]
    const working = merged.filter(
      (item) => item.status !== 'idle' && item.status !== 'error',
    ).length
    snapshot.value = {
      ...base,
      items: merged,
      total_members: merged.length,
      working_members: working,
      generated_at: new Date().toISOString(),
    }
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
   * 订阅 SSE。
   *
   * 连接参数：token 走 query（EventSource 语义下 fetchEventSource 可以带
   * header，这里用 header 更安全——token 不落 URL/日志）。
   * 断线由 fetchEventSource 自身重试；onerror 里抛错会终止重试，
   * 所以我们改成「记录状态 + 延时手动重连」，避免网关 5xx 时疯狂打满。
   */
  function startStream(tenantId: number | string) {
    const numeric = Number(tenantId)
    if (!numeric) return
    if (streamAbort && streamTenantId === numeric) return
    stopStream()

    streamTenantId = numeric
    const token = localStorage.getItem('weknora_token') || ''
    const selected = localStorage.getItem('weknora_selected_tenant_id')
    const controller = new AbortController()
    streamAbort = controller
    streaming.value = true

    const url = `${getApiBaseUrl()}${officeStreamPath(numeric)}`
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
        if (response.ok) {
          streaming.value = true
          return
        }
        // 401/403 是权限问题，重试没有意义：交给页面提示。
        streaming.value = false
        throw new Error(`office stream refused: ${response.status}`)
      },
      onmessage(event) {
        if (!event.data) return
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
        // presence 帧（默认 event: update / presence）
        if (Array.isArray(payload?.items)) {
          applyPresenceFrame(payload)
        }
        if (payload?.type === 'presence' && Array.isArray(payload.items)) {
          applyPresenceFrame(payload)
        }
      },
      onclose() {
        // 服务端主动收尾（最长存活 30 分钟）——按设计重连。
        streaming.value = false
        scheduleReconnect(numeric)
      },
      onerror() {
        // 返回 undefined 让 fetchEventSource 走它自己的指数退避重试；
        // 这里只更新 UI 状态，不吞错。
        streaming.value = false
        return undefined
      },
    }).catch(() => {
      streaming.value = false
      scheduleReconnect(numeric)
    })
  }

  function scheduleReconnect(tenantId: number) {
    if (restartTimer !== null) return
    if (!streamAbort) return
    restartTimer = window.setTimeout(() => {
      restartTimer = null
      streamAbort = null
      startStream(tenantId)
    }, 5000)
  }

  function stopStream() {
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
    // derived
    items,
    totalMembers,
    workingMembers,
    departments,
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
    sendDirective,
    loadInbox,
    searchDirectives,
    loadDirectiveEvents,
    ackDirective,
  }
})
