<template>
  <div class="office-view" :style="{ background: atmospherePalette.stageGradient }">
    <!-- 3D 画布容器（仅在 3d 模式与 WebGL 可用时渲染） -->
    <div ref="sceneHost" class="office-view__stage" :class="{ 'is-hidden': effectiveMode !== '3d' }"></div>

    <!-- 2D 平面图 / 列表降级（任务186/A97：同步支持 L1 园区总览） -->
    <Office2DFloorPlan
      v-if="effectiveMode === '2d'"
      :members="visibleMembers"
      :screen-saver="screenSaver"
      :selected-ids="selectedIds"
      :selectable="canBatch"
      :campus-view="campusView"
      :active-floor="activeFloor"
      :floors="campusFloors"
      :rooms="campusRooms"
      :rooms-by-floor="campusRoomsByFloor"
      @pick="onPickMember"
      @pick-room="enterDepartment"
    />
    <OfficeMemberList
      v-else-if="effectiveMode === 'list'"
      :members="visibleMembers"
      :selected-ids="selectedIds"
      :selectable="canBatch"
      @pick="onPickMember"
      @toggle-select="toggleSelect"
      @toggle-select-all="setSelection"
      @bulk-directive="openBulkDrawer"
    />

    <!-- HUD：左上计数 / 园区面包屑与楼层切换 + 右上查找员工与视图切换 -->
    <OfficeHudBar
      v-model:dept-tenant-id="deptTenantId"
      v-model:view-mode="viewMode"
      v-model:active-page="activePage"
      v-model:search-keyword="searchKeyword"
      v-model:campus-view="campusView"
      :active-floor="activeFloor"
      v-model:time-mode="timeMode"
      v-model:weather="weatherKind"
      :total-members="totalMembers"
      :working-members="workingMembers"
      :scope-name="scopeName"
      :departments="departments"
      :show-dept-switcher="authStore.isCompanyAdmin"
      :show-view-switcher="showViewSwitcher"
      :show-campus-nav="showCampusNav"
      :floors="campusFloors"
      :rooms="campusRooms"
      :active-dept-name="activeDeptName"
      :clock-text="clockSnapshot.clockText"
      :atmosphere-summary="clockSnapshot.summaryLabel"
      :architect-open="architectVisible"
      :can-audit="canAudit"
      :can-manage="canAudit"
      :avatar-skin="avatarSkin"
      :screen-saver="screenSaver"
      :streaming="streaming"
      :members="items"
      :page-count="pageCount"
      @update:active-floor="onHudFloorSelect"
      @focus-member="onFocusMember"
      @pick-room="enterDepartment"
      @toggle-architect="architectVisible = !architectVisible"
      @toggle-skin="onToggleSkin"
      @toggle-saver="onToggleSaver"
      @open-ledger="ledgerVisible = true"
      @open-config="configVisible = true"
    />

    <!-- WebGL 降级提示条：明确告诉用户"没坏，只是换了个视图" -->
    <div v-if="degraded" class="office-view__degrade">
      <t-icon name="info-circle" />
      <span>{{ t('officeCollaboration.degradedNotice') }}</span>
      <t-button size="small" variant="text" @click="retryWebGL">
        {{ t('officeCollaboration.retryWebGL') }}
      </t-button>
    </div>

    <div v-if="loading && !items.length" class="office-view__loading">
      <t-icon name="loading" size="32px" />
      <p>{{ t('officeCollaboration.loading') }}</p>
    </div>

    <div v-else-if="loadError" class="office-view__error">
      <t-icon name="error-circle" size="32px" />
      <p>{{ loadError }}</p>
      <t-button size="small" theme="primary" @click="reload">
        {{ t('officeCollaboration.retry') }}
      </t-button>
    </div>

    <!-- 任务183/A94：点击工位滑出的员工协同与指令抽屉 -->
    <EmployeeActivityDrawer
      v-model:visible="drawerVisible"
      :tenant-id="tenantId"
      :target-user-id="drawerUserId"
      :batch-user-ids="batchMode ? selectedIds : []"
      :peer-mode="peerMode"
      @directive-sent="onDirectiveSent"
      @open-ledger="openLedger"
    />

    <OfficeConfigDrawer
      v-model:visible="configVisible"
      :tenant-id="tenantId"
      :preset-dept-tenant-id="deptTenantId || undefined"
      :company-admin="authStore.isCompanyAdmin"
      :department-admin="authStore.isDepartmentAdmin"
      @updated="onConfigUpdated"
    />

    <!-- 双点医院式实时区域蓝图与工位编排侧栏（非模态磨砂面板，保持 3D 沙盘实时联动） -->
    <OfficeZoneArchitectDrawer
      v-if="canAudit"
      v-model:visible="architectVisible"
      :tenant-id="tenantId"
      :active-dept-tenant-id="activeDeptTenantId || undefined"
      :company-admin="authStore.isCompanyAdmin"
      :department-admin="authStore.isDepartmentAdmin"
      :zones="zones"
      @updated="onConfigUpdated"
      @focus-room="enterDepartment"
      @focus-member="onFocusMember"
      @switch-floor="onSwitchFloor"
    />

    <!-- 任务183/A94：指令追溯台账（多条件检索 + 安全导出） -->
    <DirectiveAuditLedgerModal
      v-model:visible="ledgerVisible"
      :tenant-id="tenantId"
      :preset-target-user-id="ledgerPresetUser"
    />

    <!-- 任务191/A102（决策 2 方案 A）：无部门 / 部门停用用户的临时接待工位。
         此时 store.scope 为 "unassigned"，页面上没有任何同事，
         这张卡负责解释原因并给出入部申请入口。 -->
    <UnassignedReceptionCard v-if="isUnassigned" />

    <!-- 左下角模拟经营游戏镜头快捷控制条（仅桌面 3D 沙盘态展示） -->
    <div v-if="effectiveMode === '3d' && !isUnassigned" class="office-view__cam-bar">
      <button type="button" class="office-view__cam-btn" @click="onResetCamera">
        <t-icon name="focus" size="14px" />
        <span>镜头归位</span>
      </button>
      <button
        v-if="hasOwnSeat"
        type="button"
        class="office-view__cam-btn"
        @click="onFocusMySeat"
      >
        <t-icon name="location" size="14px" />
        <span>我的工位</span>
      </button>
      <button
        v-if="canOverview && campusView === 'department'"
        type="button"
        class="office-view__cam-btn"
        @click="backToOverview"
      >
        <t-icon name="view-module" size="14px" />
        <span>{{ t('officeCollaboration.campus.overview') }}</span>
      </button>
    </div>

    <!-- 任务191/A102（决策 2&3）：浮层式个人控制台（点本人工位/头像展开）。 -->
    <button
      type="button"
      class="office-view__console-trigger"
      @click="consoleVisible = true"
    >
      <span class="office-view__console-badge">
        <t-icon name="user-circle" size="16px" />
      </span>
      <span>{{ t('officeShell.console.trigger') }}</span>
    </button>
    <PersonalConsoleOverlay v-model:visible="consoleVisible" @open-panel="openBusinessPanel" />

    <!-- 任务193/A104（D4）：高频业务内嵌面板。办公室留在后面，
         面板只暴露「当前要处理什么」+ 打开完整页 / 让助手做两个出口。 -->
    <OfficeBusinessPanel
      :visible="businessPanelVisible"
      :title="businessPanelTitle"
      :description="businessPanelDescription"
      :items="businessPanelItems"
      :loading="businessPanelLoading"
      @close="businessPanelVisible = false"
      @open-full="openBusinessFull"
      @ask-assistant="askBusinessAssistant"
      @open-item="openBusinessItem"
    />

    <!-- 任务191/A102（决策 5）：底部常驻对话栏（与右侧面板共用同一会话 Store）。
         复核返工（P1-2）：**无部门态也保留**——决策 2 方案 A 明确要求
         临时接待工位旁仍有底部助手（助手会按 8-42 拒绝企业业务操作，
         但"怎么加入部门"这类问题要能答）。 -->
    <OfficeBottomChatBar class="office-view__chatbar" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'

import { useAuthStore } from '@/stores/auth'
import { useOfficeCollaborationStore } from '@/stores/officeCollaboration'
import { isWorkingStatus } from '@/components/office3d/officeSceneModel'
import type { MonitorTextProvider } from '@/components/office3d/MonitorScreenRenderer'
import {
  assignCampusSeats,
  campusFloorAssignments,
  campusFloors as buildCampusFloors,
  campusLayoutSignature,
  campusPageCount,
  campusPageOfSlot,
  campusPlanForFloor,
  campusRoomsKey,
  campusSeatSortKey,
  CAMPUS_SLOTS_PER_PAGE,
  resolveCampusZoneStyle,
  type CampusRoom,
  type CampusViewMode,
} from '@/components/office3d/officeCampusModel'
import OfficeHudBar from '@/components/office3d/OfficeHudBar.vue'
import Office2DFloorPlan from '@/components/office3d/Office2DFloorPlan.vue'
import OfficeMemberList from '@/components/office3d/OfficeMemberList.vue'
import EmployeeActivityDrawer from '@/components/office3d/EmployeeActivityDrawer.vue'
import DirectiveAuditLedgerModal from '@/components/office3d/DirectiveAuditLedgerModal.vue'
import OfficeConfigDrawer from '@/components/office3d/OfficeConfigDrawer.vue'
import OfficeZoneArchitectDrawer from '@/components/office3d/OfficeZoneArchitectDrawer.vue'
import {
  atmospherePaletteFor,
  buildClockSnapshot,
  type TimeControlMode,
  type WeatherKind,
} from '@/components/office3d/officeAtmosphere'
// 任务191/A102：办公室首页壳层的功能组件（菜单、控制台、接待工位）。
import OfficeBottomChatBar from '@/components/office-shell/OfficeBottomChatBar.vue'
import PersonalConsoleOverlay from '@/components/office-shell/PersonalConsoleOverlay.vue'
import OfficeBusinessPanel from '@/components/office-shell/OfficeBusinessPanel.vue'
import { useAssistantStore } from '@/stores/assistant'
import { useRoute, useRouter } from 'vue-router'
import UnassignedReceptionCard from '@/components/office-shell/UnassignedReceptionCard.vue'
import type { OfficeSceneHandle } from '@/components/office3d/OfficeScene'
// 任务186/187 复核返工 P2-1②：品牌工具全部从**零 three** 的 officeBrandModel 取。
// 原先从 OfficeBrandRenderer 导入会把 three 拖进本组件的静态依赖图，
// 让 2D/列表降级用户也白下载 vendor-three。
import {
  brandInputFrom,
  brandVersionOf,
  closeLogoBitmap,
  loadLogoBitmap,
  normalizeAccentColor,
  type OfficeLogoBitmap,
} from '@/components/office3d/officeBrandModel'
import type { SupervisorDirective } from '@/api/officeCollaboration'
import { getDirectiveInbox } from '@/api/officeCollaboration'
import { listKnowledgeBases } from '@/api/knowledge-base'
import { listAutomations } from '@/api/automation'
import { listDocumentWorkflowsForScope } from '@/api/document-workflow'
// 任务191/A102 复核返工（P1-5）：把办公室的"当前视图/选中对象"发布给助手。
import { useAssistantPageContext } from '@/composables/useAssistantPageContext'

// 任务182/A93 / 186/A97：数字员工办公室主视图。
//
// **three 在这里才被 import**：本文件本身是 /platform/office 的懒加载路由组件，
// 加上下面这个 await import()，three 及其场景代码全部落在这个异步 chunk 里。
// 主对话/登录页的 bundle 里一个字节的 three 都不会有（构建后用脚本核验）。
//
// 任务186 的核心改动是**更新分层**（6d P1-4 根除）：
//   - `layoutSignature` 变化（组织版本/视图/楼层/部门/成员名单与工位/岗位/皮肤/品牌）
//     → 才会重建房间与工位；
//   - 纯状态帧（status / topic / pending）→ 只 `updateMember()`，**不重建、不打断飞行**。

const store = useOfficeCollaborationStore()
const authStore = useAuthStore()
const { t, te } = useI18n()
const router = useRouter()
const route = useRoute()
const assistantStore = useAssistantStore()

const sceneHost = ref<HTMLElement | null>(null)
const scene = ref<OfficeSceneHandle | null>(null)
const ledgerVisible = ref(false)
const ledgerPresetUser = ref('')
/** 任务191/A102：个人控制台浮层可见性。 */
const consoleVisible = ref(false)

/**
 * 内嵌业务面板（任务193/A104）。
 *
 * 只有四类高频业务走这里（知识库、自动化、文档工作流、我的协同）；其余卡片
 * 是 fullscreen，直接跳旧深链。面板本身只放「当前要处理什么」的**白名单**摘要，
 * 不做列表分页与检索——那些留在完整页。
 */
type PanelKind = 'knowledge-bases' | 'automations' | 'document-workflows' | 'my-collaboration'
const businessPanelVisible = ref(false)
const businessPanelKind = ref<PanelKind>('document-workflows')

const PANEL_PATHS: Record<string, PanelKind> = {
  'knowledge-bases': 'knowledge-bases',
  automations: 'automations',
  'document-workflows': 'document-workflows',
  'my-collaboration': 'my-collaboration',
}

const businessPanelTitle = computed(() => {
  const keys: Record<PanelKind, string> = {
    'knowledge-bases': 'menu.knowledgeBase',
    automations: 'menu.automations',
    'document-workflows': 'menu.documentWorkflows',
    'my-collaboration': 'menu.myCollaboration',
  }
  return t(keys[businessPanelKind.value])
})

const businessPanelDescription = computed(() => {
  const keys: Record<PanelKind, string> = {
    'knowledge-bases': 'officeShell.panel.descKnowledgeBase',
    automations: 'officeShell.panel.descAutomations',
    'document-workflows': 'officeShell.panel.descDocumentWorkflows',
    'my-collaboration': 'officeShell.panel.descMyCollaboration',
  }
  const key = keys[businessPanelKind.value]
  return te(key) ? t(key) : ''
})

/**
 * 面板里的列表行（任务193 返工 P1-1）：**按需拉真实业务列表**。
 *
 * 缺陷原貌：knowledge-bases / automations / document-workflows 三类直接
 * `return []`，my-collaboration 拿办公室同事列表冒充「我的协同」——四个面板
 * 全是空壳或错数据，用户点开看不到任何真业务。
 *
 * 现在的口径：每类调**自己的白名单只读接口**，只保留标题与一行元信息
 * （不取正文/文件名/路径/提问原文）。加载期间面板显示 loading；只有真的
 * 没有数据才显示空态。无有效租户时不发请求（直接空态），避免 409/400。
 */
const businessPanelItems = ref<Array<{ id: string; title: string; meta?: string }>>([])
const businessPanelLoading = ref(false)
/** 每次打开递增，丢弃迟到的旧请求结果（快速切换卡片时不会串数据）。 */
let businessPanelToken = 0

const STATUS_FALLBACK: Record<string, string> = {
  draft: '草稿',
  in_review: '待审批',
  approved: '已批准',
  rejected: '已驳回',
  published: '已下发',
  sent: '已发送',
  delivered: '已送达',
  read: '已读',
  replied: '已回复',
  completed: '已完成',
  paused: '已暂停',
}

function workflowStatusLabel(status: string): string {
  const key = `officeShell.panel.workflowStatus.${status}`
  return te(key) ? t(key) : (STATUS_FALLBACK[status] ?? status)
}

async function loadBusinessPanelItems(kind: PanelKind) {
  const token = ++businessPanelToken
  const tenant = tenantId.value
  // 无有效租户：所有这四类接口都会 409/400，直接给空态。
  if (!tenant) {
    businessPanelItems.value = []
    businessPanelLoading.value = false
    return
  }
  businessPanelLoading.value = true
  businessPanelItems.value = []
  try {
    let rows: Array<{ id: string; title: string; meta?: string }> = []
    if (kind === 'knowledge-bases') {
      const res = (await listKnowledgeBases()) as {
        data?: Array<{ id?: string; name?: string; description?: string; knowledge_count?: number }>
      }
      rows = (res?.data ?? [])
        .filter((kb) => kb.id)
        .slice(0, 8)
        .map((kb) => ({
          id: String(kb.id),
          title: kb.name || '未命名知识库',
          meta: typeof kb.knowledge_count === 'number' ? `${kb.knowledge_count} 篇文档` : undefined,
        }))
    } else if (kind === 'automations') {
      const res = (await listAutomations()) as {
        data?: Array<{ id?: string; name?: string; enabled?: boolean; next_run_at?: string | null }>
      }
      rows = (res?.data ?? [])
        .filter((item) => item.id)
        .slice(0, 8)
        .map((item) => ({
          id: String(item.id),
          title: item.name || '未命名自动化',
          meta: item.enabled ? '运行中' : '已暂停',
        }))
    } else if (kind === 'document-workflows') {
      // 任务193 R2-P1-3：公司管理员必须看到**下属部门**的待审公文。
      // `listDocumentWorkflowsForScope(0)` 会带 `?scope=all` 聚合总公司+全部部门；
      // 传当前 tenant 只能看到自己那个空间，管理员的审批队列会被漏掉。
      const scopeTenant = authStore.isCompanyAdmin ? 0 : tenant
      const res = await listDocumentWorkflowsForScope(scopeTenant, 20)
      rows = (res?.data ?? [])
        .filter((wf) => wf.id)
        .slice(0, 8)
        .map((wf) => ({
          id: String(wf.id),
          title: wf.title || '未命名文档',
          meta: workflowStatusLabel(wf.status),
        }))
    } else {
      // my-collaboration：**我的待回复批示**（真业务），不是办公室同事列表。
      const res = await getDirectiveInbox(tenant, 20)
      rows = (res?.data?.items ?? [])
        .filter((item) => item.id)
        .slice(0, 8)
        .map((item) => ({
          id: String(item.id),
          title: item.title || '上级批示',
          meta: item.status ? workflowStatusLabel(item.status) : undefined,
        }))
    }
    if (token !== businessPanelToken) return
    businessPanelItems.value = rows
  } catch (err) {
    if (token !== businessPanelToken) return
    // 面板是辅助入口，失败就空态，不打断办公室主场景。
    console.warn('[office] 业务面板列表加载失败', kind, err)
    businessPanelItems.value = []
  } finally {
    if (token === businessPanelToken) businessPanelLoading.value = false
  }
}

function openBusinessPanel(path: string) {
  const kind = PANEL_PATHS[path]
  if (!kind) return
  businessPanelKind.value = kind
  businessPanelVisible.value = true
  void loadBusinessPanelItems(kind)
}

function openBusinessFull() {
  const path = businessPanelKind.value
  businessPanelVisible.value = false
  void router.push(`/platform/${path}`)
}

function askBusinessAssistant() {
  businessPanelVisible.value = false
  const prompts: Record<PanelKind, string> = {
    'knowledge-bases': t('officeShell.console.prompts.knowledgeBase'),
    automations: t('officeShell.console.prompts.automations'),
    'document-workflows': t('officeShell.console.prompts.documentWorkflows'),
    'my-collaboration': t('officeShell.console.prompts.myCollaboration'),
  }
  assistantStore.open({ query: prompts[businessPanelKind.value] })
}

function openBusinessItem(item: { id: string }) {
  // 按当前面板类型跳到对应业务详情/操作，面板随后关闭。
  businessPanelVisible.value = false
  const kind = businessPanelKind.value
  if (kind === 'knowledge-bases') {
    void router.push(`/platform/knowledge-bases/${item.id}`)
    return
  }
  if (kind === 'document-workflows') {
    void router.push(`/platform/document-workflows?highlight=${encodeURIComponent(item.id)}`)
    return
  }
  if (kind === 'automations') {
    void router.push(`/platform/automations?highlight=${encodeURIComponent(item.id)}`)
    return
  }
  // my-collaboration（上级批示）：**跳「我的协同」页并带上这一条**。
  //
  // 任务193 R2-P1-2：上一轮在这里打开 `DirectiveAuditLedgerModal`（只读台账），
  // 普通员工进去看不到「已读/回复」按钮——点了等于没地方操作。深链语义与
  // `/api/v1/me/todos` 一致：`MyCollaborationView` 按 `directive_id` 定位到该条，
  // 收件人在那里可以直接标记已读与回复。
  void router.push(`/platform/my-collaboration?directive_id=${encodeURIComponent(item.id)}`)
}

/** 协同抽屉：点工位/小人/显示器/2D/列表都落到这两个 ref 上。 */
const drawerVisible = ref(false)
const drawerUserId = ref('')
/** 批量模式选中的员工（本部门多选）。 */
const batchMode = ref(false)

/** 视图模式：3d 首选，WebGL 失败自动切 2d。 */
const viewMode = ref<'3d' | '2d' | 'list'>('3d')
/** WebGL 是否已降级。 */
const degraded = ref(false)

/** 任务186：L1 园区总览 ↔ L2 单部门。 */
const campusViewState = ref<CampusViewMode>('overview')
const activeFloor = ref(1)

/**
 * 视图模式的双向绑定：**切回总览必须同时还原全公司数据范围**。
 *
 * HUD 的面包屑直接 emit 'update:campusView'，若把它直连到 ref，
 * 就会绕过 backToOverview，导致总览里只剩刚下钻的那个部门
 * （实测：返回总览后部门芯片从 3 个变成 1 个）。
 */
const campusView = computed<CampusViewMode>({
  get: () => campusViewState.value,
  set: (value: CampusViewMode) => {
    if (value === 'overview') {
      backToOverview()
      return
    }
    campusViewState.value = 'department'
  },
})

const deptTenantId = computed({
  get: () => store.deptTenantId,
  set: (value: number) => {
    if (!value && campusViewState.value !== 'overview' && canOverview.value) {
      campusViewState.value = 'overview'
    }
    store.setDept(value)
    store.stopStream()
    activePage.value = 0
    selectedIds.value = []
    void reload()
    // 无有效租户时不重开 SSE（隔离态没有实时态势，见 onMounted 注释）。
    if (tenantId.value) store.startStream(tenantId.value, value)
  },
})

const activePage = ref(0)
const searchKeyword = ref('')
const selectedIds = ref<string[]>([])

const items = computed(() => store.items)
const totalMembers = computed(() => store.totalMembers)
const workingMembers = computed(() => store.workingMembers)
const departments = computed(() => store.departments)
const loading = computed(() => store.loading)
const loadError = computed(() => store.lastError)
const streaming = computed(() => store.streaming)

const tenantId = computed(() => authStore.effectiveTenantId ?? 0)
const configVisible = ref(false)
const architectVisible = ref(false)

// 世界时钟、昼夜光影与天气持久化偏好
const PREF_TIME_MODE = 'weknora:office-time-mode:v1'
const PREF_WEATHER = 'weknora:office-weather:v1'
const timeMode = ref<TimeControlMode>(
  (localStorage.getItem(PREF_TIME_MODE) as TimeControlMode) || 'auto',
)
const weatherKind = ref<WeatherKind>(
  (localStorage.getItem(PREF_WEATHER) as WeatherKind) || 'clear',
)
const clockNow = ref(new Date())
let clockTimer: number | null = null

const clockSnapshot = computed(() =>
  buildClockSnapshot({ timeMode: timeMode.value, weather: weatherKind.value }, clockNow.value),
)
const atmospherePalette = computed(() =>
  atmospherePaletteFor(clockSnapshot.value.phase, weatherKind.value),
)

watch(timeMode, (v) => {
  try {
    localStorage.setItem(PREF_TIME_MODE, v)
  } catch {
    // ignore
  }
})
watch(weatherKind, (v) => {
  try {
    localStorage.setItem(PREF_WEATHER, v)
  } catch {
    // ignore
  }
})

/**
 * 园区是否可用：需要有分区数据。
 *
 * 部门管理员/员工拿到的是单部门快照，`zones` 只有本部门一个；
 * 他们不该看到「全公司总览」（RBAC），所以仅公司管理员进总览，
 * 其余角色直落 L2 本部门。
 */
const zones = computed(() => store.zones)
const showCampusNav = computed(() => zones.value.length > 0)
const canOverview = computed(() => authStore.isCompanyAdmin && showCampusNav.value)

/**
 * 任务191/A102（决策 2 方案 A）：无部门 / 部门停用的隔离态。
 *
 * 后端在任务 190 起返回 `scope: "unassigned"`；此时页面里没有任何同事，
 * 需要渲染「临时接待工位」而不是让人对着一张空场景发呆。
 */
const isUnassigned = computed(
  () =>
    // 任务191/A102 复核返工（P1-2）：两种"无部门"都要算隔离态：
    //  1. `store.scope === 'unassigned'`——有租户但部门被停用/无归属，
    //     后端返回隔离态；
    //  2. **完全没有租户**（新注册未加入任何空间，`effectiveTenantId` 为 0）
    //     ——此时 `store.load()` 直接 early-return，scope 停在默认的 'self'，
    //     若不在这里补一刀，页面就会渲染一个"什么都没有但不是隔离态"的空壳。
    store.scope === 'unassigned' || !tenantId.value,
)

/**
 * 任务191/A102 复核返工（P1-2）：员工视角的同僚白名单模式。
 *
 * `department_peer` 是普通员工的可见范围档位（A101 新增）。该档位下：
 *   - 能看到本部门同僚与共享 AI 工位的白名单态；
 *   - 但**不能**查他人推进时间轴、不能对真人发令（后端 403）。
 * 抽屉据此走 peerMode：只展示摘要 + 「向助手询问」，不发那两条请求。
 */
const peerMode = computed(() => store.scope === 'department_peer')

const campusFloors = computed(() => buildCampusFloors(zones.value))

watch(campusFloors, (fls) => {
  if (fls.length && !fls.includes(activeFloor.value)) {
    activeFloor.value = fls[0]!
  }
})

const campusPlan = computed(() => campusPlanForFloor(zones.value, activeFloor.value))
const campusRooms = computed<CampusRoom[]>(() => campusPlan.value.rooms)

/**
 * 全楼层房间映射（任务186/187 复核返工 P1-5③）。
 *
 * 2D 降级视图要按楼层分组展示，只传单层 rooms 会让其他楼层显示
 * 「0 个房间」。这里为每个可用楼层各算一份平面图（同一份 zones 派生，
 * 与 3D 的楼层归置结果完全一致）。
 */
const campusRoomsByFloor = computed<Record<number, CampusRoom[]>>(() => {
  const out: Record<number, CampusRoom[]> = {}
  for (const floorNo of campusFloors.value) {
    out[floorNo] = campusPlanForFloor(zones.value, floorNo).rooms
  }
  return out
})

/** 公司管理员在总览看全公司；L2 只看当前部门。 */
const activeDeptTenantId = computed(() => {
  if (campusView.value === 'overview') return deptTenantId.value
  return deptTenantId.value || store.snapshot?.scope_tenant_id || 0
})

const activeDeptName = computed(() => {
  const id = activeDeptTenantId.value
  return (
    campusRooms.value.find((room) => room.tenantId === id)?.name ||
    departments.value.find((dept) => dept.tenant_id === id)?.name ||
    scopeName.value
  )
})

/**
 * 单部门工位按稳定 seat_index 落槽后再分页（任务186/A97）。
 *
 * 原实现直接 `items.slice(page*24, ...)`：一旦有人离职，后面所有人的工位整体
 * 前移一格，同事会觉得"我的座位每天都在变"。现在先按 seat_index 定槽，
 * 槽位决定页码与页内位置，增删个人只影响自己的那一个槽。
 */
const deptSlots = computed(() => {
  // 任务187/A98：人类与 AI 工位同场渲染（design D4「人机同场」）。
  // AI 工位由后端赋予 1000+ 的 seat_index（排在人类之后），因此这里**不过滤类型**，
  // 只按部门裁剪；否则 AI 数字员工永远不会出现在 L2 场景里。
  const members = items.value.filter(
    (item) => item.dept_tenant_id === activeDeptTenantId.value,
  )
  const slots = assignCampusSeats(
    members.map((item) => ({ userId: item.user_id, seatIndex: item.seat_index })),
  )
  return { members, slots }
})

const pageCount = computed(() =>
  campusView.value === 'overview'
    ? 1
    : campusPageCount([...deptSlots.value.slots.values()]),
)

/** 当前可见成员：总览看全量（HUD 搜索/计数用），L2 看当前部门当前页。 */
const visibleMembers = computed(() => {
  if (campusView.value === 'overview') return items.value
  const { members, slots } = deptSlots.value
  return members
    .filter((member) => campusPageOfSlot(slots.get(member.user_id) ?? 0) === activePage.value)
    .sort(
      (a, b) =>
        campusSeatSortKey(slots.get(a.user_id) ?? 0) - campusSeatSortKey(slots.get(b.user_id) ?? 0) ||
        a.user_id.localeCompare(b.user_id),
    )
})

/** 生效的渲染模式：3d 但已降级时走 2d。 */
/**
 * 任务191/A102 复核返工（P1-4）：`<768px` 强制列表视图。
 *
 * spec R2.2 明确要求"`<768px` 自动切换列表 + 对话"——移动端不跑 3D/2D。
 * 这不仅是排版问题：3D 场景要下载 three + 建 WebGL 上下文，在手机上
 * 既慢又容易崩；列表 + 底部对话才是可用的形态。
 *
 * 用 matchMedia 而不是 resize 事件：它只在跨越断点时触发一次，且
 * 支持 `.addEventListener('change')`；同时保留 `matches` 的初值，
 * 首帧就是正确的视图（不会先闪一下 3D）。
 */
const MOBILE_QUERY = '(max-width: 767px)'
const isMobileViewport = ref(
  typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia(MOBILE_QUERY).matches
    : false,
)
let mobileQuery: MediaQueryList | null = null
function onMobileViewportChange(event: MediaQueryListEvent) {
  isMobileViewport.value = event.matches
}

/**
 * 实际渲染模式。
 *
 * 移动端**恒为 list**，优先于用户的 viewMode 选择与 degraded 降级判断——
 * 否则用户在桌面上选了 3D、切到手机窗口后仍会尝试初始化 WebGL。
 */
const effectiveMode = computed<'3d' | '2d' | 'list'>(() => {
  if (isMobileViewport.value) return 'list'
  if (viewMode.value !== '3d') return viewMode.value
  return degraded.value ? '2d' : '3d'
})

/** 移动端隐藏 3D/2D 切换胶囊（此时切了也没用）。 */
const showViewSwitcher = computed(() => !isMobileViewport.value)

/**
 * HUD 左上角的范围标签（任务190-P2 返工）。
 *
 * 任务 190 新增了两档 scope，但这里的映射没跟上，导致两种用户看到空白标签：
 *   - `department_peer`（普通员工）：应当显示**本部门名**；
 *   - `unassigned`（无部门/停用部门）：应当明确显示「待分配部门」，
 *     而不是空串——空标签会被误读成"加载失败"。
 *
 * 部门名的取法：`departments` 只在公司视图下有值（员工拿不到下属部门列表），
 * 因此再回退到 `store.snapshot` 里自带的 dept 名，最后才落到 i18n 兜底文案。
 */
const scopeName = computed(() => {
  const scope = store.scope
  if (scope === 'company') return t('officeCollaboration.hud.scopeCompany')
  if (scope === 'department' || scope === 'department_peer') {
    const scopeTenant = store.snapshot?.scope_tenant_id
    const fromList = departments.value.find((d) => d.tenant_id === scopeTenant)?.name
    if (fromList) return fromList
    // 员工视图没有 departments 列表：从自己的成员行里取部门名。
    const own = store.snapshot?.items?.find((m) => m.user_id === authStore.user?.id)
    if (own?.dept_name) return own.dept_name
    return scope === 'department_peer'
      ? t('officeCollaboration.hud.scopeDepartmentPeer')
      : t('officeCollaboration.hud.scopeDepartment')
  }
  if (scope === 'unassigned') return t('officeCollaboration.hud.scopeUnassigned')
  if (scope === 'self') return t('officeCollaboration.hud.scopeSelf')
  return ''
})

/**
 * 任务191/A102 复核返工（P1-5）：向统一助手发布办公室上下文。
 *
 * 只发布**白名单元数据**：视图模式、所在分区、当前聚焦部门与选中工位的
 * 名称/ID/类型。**物理不含**任何 prompt、回答正文、个人库名或文件路径
 * ——助手只需要知道"用户在哪儿、看着谁"，不需要也不允许拿到正文。
 *
 * 选中对象的取法：优先抽屉/控制台正在看的那个员工；否则回退到 3D 场景
 * 当前聚焦的成员（点击工位时两者一致）。
 */
const assistantPageContext = computed(() => {
  const focusedUserId = drawerVisible.value ? drawerUserId.value : ''
  const focusedItem = focusedUserId
    ? store.snapshot?.items?.find((item) => item.user_id === focusedUserId)
    : undefined
  return {
    page: 'office_collaboration' as const,
    section: effectiveMode.value,
    officeViewMode: effectiveMode.value,
    officeCampusView: campusViewState.value === 'overview' ? ('overview' as const) : ('department' as const),
    officeDeptTenantId: store.snapshot?.scope_tenant_id ?? 0,
    officeDeptName: scopeName.value,
    officeSeatUserId: focusedItem?.user_id ?? '',
    officeSeatName: focusedItem?.user_name ?? '',
    officeSeatKind: focusedItem?.seat_kind ?? 'human',
  }
})
useAssistantPageContext(() => assistantPageContext.value)

/** 批量发令只对本部门多选开放（跨部门批量后端 403，前端先收范围）。 */
const canBatch = computed(() => authStore.isCompanyAdmin || authStore.isDepartmentAdmin)
/** 追溯台账仅管理员可导（导出本身也是管理员权限）。 */
const canAudit = computed(() => authStore.isCompanyAdmin || authStore.isDepartmentAdmin)

/** 当前登录人是否在快照中有本人专属工位（供左下镜头快捷定位）。 */
const hasOwnSeat = computed(() => {
  const myId = authStore.user?.id
  return !!myId && items.value.some((m) => m.user_id === myId)
})

function onResetCamera() {
  scene.value?.resetCamera()
}

function onFocusMySeat() {
  const myId = authStore.user?.id
  if (myId) onFocusMember(myId)
}

function onSwitchFloor(floorNo: number) {
  if (floorNo >= 1) {
    activeFloor.value = floorNo
  }
}

function onHudFloorSelect(floorNo: number) {
  if (floorNo < 1) return
  activeFloor.value = floorNo
  if (campusView.value === 'department' && canOverview.value) {
    const floorRooms = campusPlanForFloor(zones.value, floorNo).rooms
    if (!floorRooms.some((r) => r.tenantId === activeDeptTenantId.value)) {
      backToOverview()
    }
  }
}

async function onConfigUpdated() {
  await reload()
  if (tenantId.value) store.startStream(tenantId.value, deptTenantId.value)
}

/** 屏幕文案取词器：把 i18n 注入给纯 Canvas 渲染层。 */
const monitorText = computed<MonitorTextProvider>(() => ({
  badgeFor: (status) => t(`officeCollaboration.status.${status}`),
  funScreenTitle: (kind) => t(`officeCollaboration.screens.${kind}.title`),
  funScreenSubtitle: (kind) => t(`officeCollaboration.screens.${kind}.subtitle`),
  idleStandby: t('officeCollaboration.screens.business.standby'),
  idleFriendly: t('officeCollaboration.screens.funTitle'),
  pendingDirective: t('officeCollaboration.screens.pendingDirective'),
  acknowledged: t('officeCollaboration.screens.acknowledged'),
  workingFallback: t('officeCollaboration.screens.workingFallback'),
  // 任务187/A98：商务待机屏保联动企业主色与公司名。
  companyName: store.snapshot?.company_brand?.name || '',
  accentColor: normalizeAccentColor(store.snapshot?.company_brand?.accent_color),
  offlineStandby: t('officeCollaboration.screens.offlineStandby'),
}))

/** 把 store 的一份 presence 转成屏幕渲染需要的状态。 */
function toScreenState(member: (typeof items.value)[number]) {
  return {
    userId: member.user_id,
    userName: member.user_name,
    status: member.status,
    screenBadge: member.screen_badge,
    topicLabel: member.topic_label,
    pendingDirectiveCount: member.pending_directive_count,
    jobTitle: member.job_title,
    jobCategory: member.job_category,
    onlineState: member.online_state,
    seatKind: member.seat_kind,
  }
}

const avatarSkin = computed(() => store.avatarSkin)
const screenSaver = computed(() => store.screenSaver)

/**
 * Logo 位图（任务187/A98）。
 *
 * `logo_url` 是受控只读端点（要 Bearer 头），直接给 TextureLoader 会 401；
 * 这里异步 fetch 成 ImageBitmap，失败就是 null → 品牌层画内置帆标。
 *
 * 任务186/187 复核返工 P1-4：
 *   - 传入 tenantId，让请求带上 `X-Tenant-ID` 兜底；
 *   - 替换旧位图时 `close()` 释放（ImageBitmap 持有解码后的图像内存）。
 */
const logoBitmap = ref<OfficeLogoBitmap | null>(null)
let logoLoadToken = 0

/** 换掉旧位图并释放（ImageBitmap 不 close 会随品牌刷新累积内存）。 */
function swapLogoBitmap(next: OfficeLogoBitmap | null) {
  if (logoBitmap.value && logoBitmap.value !== next) closeLogoBitmap(logoBitmap.value)
  logoBitmap.value = next
}

async function refreshLogoBitmap() {
  const url = store.snapshot?.company_brand?.logo_url
  const token = ++logoLoadToken
  if (!url) {
    swapLogoBitmap(null)
    return
  }
  const bitmap = await loadLogoBitmap(url, { tenantId: tenantId.value })
  // 期间品牌又变了：丢弃这次结果（并释放刚解码的位图），避免旧 logo 覆盖新品牌。
  if (token !== logoLoadToken) {
    closeLogoBitmap(bitmap)
    return
  }
  swapLogoBitmap(bitmap)
}

/**
 * 品牌版本：名称/标语/主色/Logo 任一变化都要刷新品牌视觉（任务186/187 复核返工 P1-4②）。
 *
 * 缺陷原貌：这里只 watch `logo_url`，改公司名或主色后 3D 灯箱、门蚀刻与
 * 商务待机屏保都停在旧品牌上（实测「改品牌名/主色 3D 不生效」）。
 * 现在 watch 完整版本串：变了就重载 Logo + `scene.setBrand()` + 热更新屏幕文案。
 */
const brandVersion = computed(() =>
  brandVersionOf(brandInputFrom(store.snapshot?.company_brand)),
)

/** 品牌文案（主色/公司名）热更新到已有显示器，让商务屏保即时刷新。 */
function syncBrandToScene() {
  const brand = brandInputFrom(store.snapshot?.company_brand)
  scene.value?.setBrand(brand, logoBitmap.value)
  scene.value?.setMonitorText(monitorText.value)
}

watch(brandVersion, async () => {
  await refreshLogoBitmap()
  syncBrandToScene()
})

function deptNameOf(userId: string): string {
  return items.value.find((m) => m.user_id === userId)?.dept_name || ''
}

function preferredVariantOf(userId: string): string | undefined {
  return items.value.find((m) => m.user_id === userId)?.avatar_variant
}

/** L1 门牌文案（i18n 注入给 Canvas）。 */
function campusSignLines(room: CampusRoom) {
  if (room.isEmpty) {
    return {
      title: room.name,
      subtitle: '',
      empty: t('officeCollaboration.campus.roomEmpty'),
      overflow: undefined,
    }
  }
  return {
    title: room.name,
    subtitle: t('officeCollaboration.campus.signSubtitle', {
      working: room.workingMembers,
      total: room.totalMembers,
    }),
    empty: '',
    overflow: room.overflow
      ? t('officeCollaboration.campus.overflowBadge', { count: room.totalMembers })
      : undefined,
  }
}

/** 进入某部门（L1 点击房间 / 芯片 / 2D 卡片）。部门管理员直落本部门。 */
function enterDepartment(targetTenantId: number) {
  if (!targetTenantId) return
  const assignedFloor = campusFloorAssignments(zones.value).get(targetTenantId)
  if (assignedFloor && assignedFloor !== activeFloor.value) {
    activeFloor.value = assignedFloor
  }
  campusViewState.value = 'department'
  activePage.value = 0
  if (targetTenantId !== deptTenantId.value) {
    // 下钻 = 切换数据范围，走原有 deptTenantId 链路（会重建 SSE 流）。
    deptTenantId.value = targetTenantId
  }
}

/** 返回园区总览（公司管理员专属；部门管理员没有总览）。 */
function backToOverview() {
  if (!canOverview.value) return
  campusViewState.value = 'overview'
  drawerVisible.value = false
  // 总览必须看全公司分区：L2 下钻会把数据范围收窄到单部门（deptTenantId 非 0），
  // 不还原就会得到"总览里只剩一个部门"的错误画面。
  if (deptTenantId.value !== 0) deptTenantId.value = 0
  activePage.value = 0
}

/** 初始化 3D 场景（失败即降级，不抛给用户）。 */
async function mountScene() {
  if (!sceneHost.value || scene.value) return
  try {
    // three 与场景代码全部在这里才进入依赖图。
    const [{ createOfficeScene, isWebGLAvailable }] = await Promise.all([
      import('@/components/office3d/OfficeScene'),
    ])
    if (!isWebGLAvailable()) {
      degraded.value = true
      MessagePlugin.warning(t('officeCollaboration.degradedNotice'))
      return
    }
    scene.value = createOfficeScene({
      container: sceneHost.value,
      members: visibleMembers.value.map(toScreenState),
      deptNameOf,
      skin: avatarSkin.value,
      screenSaver: screenSaver.value,
      monitorText: monitorText.value,
      preferredVariantOf,
      onPick: onPickMember,
      viewMode: campusView.value,
      campusRooms: campusRooms.value,
      onPickRoom: enterDepartment,
      campusSignLines,
      floorNo: activeFloor.value,
      // 任务187/A98：品牌层（Logo 位图经鉴权同源加载，失败回落帆标）。
      brand: brandInputFrom(store.snapshot?.company_brand),
      logoBitmap: logoBitmap.value,
    })
    // 任务193 R2-P2-4：场景是**异步**创建的——挂载期间若面板/抽屉已打开或
    // 标签页已隐藏，创建出来的场景会从"未暂停"开始跑帧。这里立刻补一次，
    // 否则第一次 occluded 变化前会白跑若干帧。
    scene.value.setPaused(sceneOccluded.value || pageHidden.value)
    scene.value.setAtmosphere(atmospherePalette.value)
    scene.value.setClockAngles(clockSnapshot.value.hourHandRad, clockSnapshot.value.minuteHandRad)
    scene.value.setBlueprintMode(architectVisible.value)
  } catch (err) {
    // 任何初始化异常（驱动不支持、context 创建失败、着色器编译失败）都降级。
    degraded.value = true
    console.warn('[office] 3D 场景初始化失败，已降级为 2D 平面图', err)
  }
}

function unmountScene() {
  scene.value?.dispose()
  scene.value = null
}

/** WebGL 不可用后重新尝试（用户可能要开硬件加速再回来）。 */
async function retryWebGL() {
  degraded.value = false
  await nextTick()
  await mountScene()
  if (degraded.value) {
    MessagePlugin.warning(t('officeCollaboration.degradedNotice'))
  }
}

/**
 * 结构签名：只有它变化才允许重建。
 *
 * 刻意**不包含** status / topic_label / pending_directive_count ——
 * 那些帧只该走 `updateMember()`（6d P1-4：每帧全量 rebuild 会闪屏并打断镜头飞行）。
 */
const layoutSignature = computed(() =>
  campusLayoutSignature({
    orgVersion: store.snapshot?.org_version ?? 0,
    viewMode: campusView.value,
    floorNo: activeFloor.value,
    activeDeptTenantId: activeDeptTenantId.value,
    members: visibleMembers.value.map((member) => ({
      user_id: member.user_id,
      seat_index: member.seat_index,
      job_category: member.job_category,
      seat_kind: member.seat_kind,
    })),
    skin: avatarSkin.value,
    brandVersion: brandVersion.value,
    roomsKey: campusRoomsKey(campusRooms.value),
  }),
)

function onPickMember(userId: string) {
  // 任务191/A102 复核返工（P1-2）：**点自己的工位 → 展开个人控制台**。
  //
  // 这是决策 2 明确要求的交互（"点击本人工位/头像展开浮层式个人控制台"）。
  // 原来的实现无论点谁都打开员工协同抽屉——点自己时那个抽屉没有意义
  // （没有"给自己发指令"这种事）。
  //
  // 显式按钮仍保留（键盘/移动端可达性），这里只是补上工位点击这条路径。
  if (userId && userId === authStore.user?.id) {
    consoleVisible.value = true
    return
  }
  // 任务183/A94：其他入口（3D 拾取 / 2D 卡片 / 列表行）都打开同一抽屉，
  // 并在 3D 模式下把镜头平滑移到该工位（参考图里"点谁就看谁"）。
  drawerUserId.value = userId
  drawerVisible.value = true
  onFocusMember(userId)
}

/**
 * 定位员工（任务186/187 复核返工 P1-5②）。
 *
 * 缺陷原貌：HUD「查找员工」在总览里搜到别的部门的人后，只对当前场景调
 * `focusMember()`——而总览没有工位网格、L2 又只有当前部门当前页的槽位，
 * 于是点了没反应（跨部门/跨页都断链）。
 *
 * 现在的策略：
 *   1. 若目标不在当前 L2 部门 → 先切入该成员所属部门（走 deptTenantId 链路，
 *      会重载数据并重建 SSE）；
 *   2. 再按稳定槽位算出它所在的页码并切过去；
 *   3. 等场景与数据就绪（nextTick + 结构同步）后再 `focusMember()`。
 *
 * 总览/L2 都适用：总览里点搜索结果同样会先飞进目标部门再定位。
 */
function onFocusMember(userId: string) {
  if (!userId) return
  const target = items.value.find((m) => m.user_id === userId)
  if (!target) {
    // 数据里已经没有这个人（刚离职/被移出范围）：只尝试就地在当前场景定位。
    if (effectiveMode.value === '3d') scene.value?.focusMember(userId)
    return
  }
  if (!focusInDepartment(target)) return
  void nextTick(() => {
    if (effectiveMode.value !== '3d') return
    scene.value?.focusMember(userId)
  })
}

/**
 * 把视图切到目标成员所在部门与页码。
 *
 * 返回 true 表示「切换完成后需要等一帧再定位」（同部门同页时 layoutSignature
 * 不变，可立即定位）。切换链路是异步的（reload + 重建场景），这里只负责
 * 把状态摆对，定位交给调用方的 nextTick。
 */
function focusInDepartment(target: (typeof items.value)[number]): boolean {
  const targetDept = target.dept_tenant_id || 0
  const needsDeptSwitch = campusView.value !== 'department' || targetDept !== activeDeptTenantId.value
  if (needsDeptSwitch && targetDept) {
    // 总览 → L2：先切模式再切部门（enterDepartment 内部只在部门变化时才重设）。
    enterDepartment(targetDept)
  }
  // 目标页：按「该部门成员 + 稳定槽位」算，不能用当前页的 visibleMembers。
  const deptMembers = targetDept
    ? items.value.filter((m) => m.dept_tenant_id === targetDept)
    : items.value
  const slots = assignCampusSeats(
    deptMembers.map((m) => ({ userId: m.user_id, seatIndex: m.seat_index })),
  )
  const slot = slots.get(target.user_id)
  if (slot === undefined) return false
  const page = campusPageOfSlot(slot)
  if (page !== activePage.value) activePage.value = page
  return true
}

/** 抽屉发令成功：立刻播一条本地流光信标（不等 SSE 回来，交互要跟手）。 */
function onDirectiveSent(directive: SupervisorDirective) {
  store.pushBeacon({
    key: `${directive.id}:sent`,
    directiveId: directive.id,
    targetUserId: directive.target_user_id,
    kind: 'sent',
    directiveType: directive.directive_type,
  })
}

function openLedger(userId?: string) {
  ledgerPresetUser.value = userId || ''
  ledgerVisible.value = true
}

function toggleSelect(userId: string) {
  const index = selectedIds.value.indexOf(userId)
  if (index >= 0) selectedIds.value.splice(index, 1)
  else selectedIds.value.push(userId)
}

function setSelection(userIds: string[]) {
  selectedIds.value = [...userIds]
}

/** 批量：以第一位选中员工打开抽屉（抽屉内展示批量提示），并标记批量模式。 */
function openBulkDrawer() {
  const first = selectedIds.value[0]
  if (!first) return
  batchMode.value = true
  drawerUserId.value = first
  drawerVisible.value = true
}

function onToggleSkin() {
  store.setSkin(store.avatarSkin === 'pets' ? 'humanoid' : 'pets')
  // 换肤改的是小人几何（造型不同），结构签名会随之变化并触发重建。
}

function onToggleSaver() {
  store.setScreenSaver(store.screenSaver === 'fun' ? 'business' : 'fun')
  scene.value?.setScreenSaver(store.screenSaver)
}

async function reload() {
  if (!tenantId.value) return
  await store.load(tenantId.value)
}

/**
 * 结构变化 → 重建；纯状态帧 → 增量。
 *
 * 这是 6d P1-4 的最终修复点：旧实现 watch(pagedMembers) 每次 SSE 都整场重建，
 * 相机飞行被打断、画面闪一下。现在只有 layoutSignature 变才动结构。
 */
const activeDeptTheme = computed(() => {
  const id = activeDeptTenantId.value
  const z = zones.value.find((item) => item.tenant_id === id)
  return {
    zoneColor: z?.zone_color || '#c29564',
    zoneStyle: resolveCampusZoneStyle({
      zone_style: z?.zone_style,
      is_hq: z?.is_hq,
      name: z?.name,
    }),
  }
})

async function syncSceneStructure() {
  if (effectiveMode.value !== '3d' || !scene.value) return
  if (campusView.value === 'overview') {
    scene.value.showOverview(campusRooms.value, activeFloor.value)
    return
  }
  scene.value.setDepartmentTheme(activeDeptTheme.value.zoneColor, activeDeptTheme.value.zoneStyle)
  scene.value.showDepartment(visibleMembers.value.map(toScreenState), avatarSkin.value)
}

watch(activeDeptTheme, (th) => {
  if (campusView.value === 'department') {
    scene.value?.setDepartmentTheme(th.zoneColor, th.zoneStyle)
  }
})

/**
 * 状态增量：只刷受影响的屏幕与铭牌。
 *
 * 走 `updateMember()` 而不是 rebuild：显示器贴图与铭牌 canvas 就地重绘，
 * 相机、飞行、房间一概不动。
 */
function syncSceneStates() {
  if (effectiveMode.value !== '3d' || !scene.value) return
  if (campusView.value === 'overview') {
    // 总览只更新门牌徽标（人数/工作中/AI 计数）。
    for (const room of campusRooms.value) scene.value.updateCampusRoom(room)
    return
  }
  for (const member of visibleMembers.value) {
    scene.value.updateMember(toScreenState(member))
  }
}

// 挂载 3D 场景
watch(effectiveMode, async (mode) => {
  if (mode === '3d') {
    await nextTick()
    await mountScene()
    await syncSceneStructure()
  } else {
    unmountScene()
  }
})

// 结构签名变化 → 重建（唯一的重建入口）
watch(layoutSignature, async () => {
  if (effectiveMode.value !== '3d' || !scene.value) return
  await syncSceneStructure()
})

// 纯状态变化（不含结构字段）→ 增量刷新，绝不重建
watch(
  () => items.value.map((m) => `${m.user_id}:${m.status}:${m.screen_badge}:${m.topic_label}:${m.pending_directive_count}:${m.online_state ?? ''}`).join('|'),
  () => {
    syncSceneStates()
  },
)

// 楼层切换只影响总览
watch(activeFloor, () => {
  if (campusView.value !== 'overview') return
  syncSceneStructure()
})

// 单个体状态变化 → 只刷那台屏幕与铭牌，不重建几何。
watch(
  () => store.directiveRevision,
  () => {
    if (effectiveMode.value !== '3d' || !scene.value) return
    for (const member of visibleMembers.value) {
      scene.value.updateMember(toScreenState(member))
    }
  },
)

// 3D 信标队列：每条播一次后从 store 队列移除。
watch(
  () => store.beacons,
  (list) => {
    if (effectiveMode.value !== '3d' || !scene.value) return
    for (const beacon of list) {
      scene.value.playBeacon(beacon)
      store.consumeBeacon(beacon.key)
    }
  },
  { deep: false },
)

// 屏保风格变化时同步给已有场景。
watch(screenSaver, (style) => {
  scene.value?.setScreenSaver(style)
})

// 昼夜天气、实时钟楼指针与双点蓝图测绘网格实时联动 3D 场景
watch(atmospherePalette, (pal) => {
  scene.value?.setAtmosphere(pal)
})
watch(
  () => [clockSnapshot.value.hourHandRad, clockSnapshot.value.minuteHandRad] as const,
  ([hRad, mRad]) => {
    scene.value?.setClockAngles(hRad, mRad)
  },
)
watch(architectVisible, (open) => {
  scene.value?.setBlueprintMode(open)
})

/**
 * 任务193/A104 返工 P1-2：把 `OfficeScene.setPaused()` 真正接上。
 *
 * 缺陷原貌：场景侧实现了 pause，但视图从不调用——办公室被大浮层/全屏挡住时
 * 仍在满帧渲染，白白吃 GPU（移动端直接烫手）。
 *
 * 触发条件（任一成立即暂停）：
 *   1. 内嵌业务面板打开（面板挡在右下角，用户在看列表而不是场景）；
 *   2. 员工协同抽屉 / 配置抽屉 / 台账弹窗打开（大浮层遮住整场）；
 *   3. 浏览器标签页不可见（`document.visibilitychange`）。
 *
 * 切到重型全屏路由时**不**依赖这里：`onBeforeUnmount` 会直接卸载场景并
 * 释放 WebGL 上下文（比暂停更彻底），返回时按 `effectiveMode` 重建。
 */
const sceneOccluded = computed(
  () =>
    businessPanelVisible.value ||
    drawerVisible.value ||
    configVisible.value ||
    ledgerVisible.value ||
    consoleVisible.value,
)

const pageHidden = ref(false)
function onDocumentVisibilityChange() {
  pageHidden.value = typeof document !== 'undefined' && document.visibilityState === 'hidden'
}

watch(
  [sceneOccluded, pageHidden],
  ([occluded, hidden]) => {
    scene.value?.setPaused(occluded || hidden)
  },
  { immediate: true },
)

// 抽屉关闭时退出批量模式（避免下次点击还带着上次的多选）。
watch(drawerVisible, (visible) => {
  if (!visible) {
    batchMode.value = false
    if (effectiveMode.value === '3d') scene.value?.focusMember(null)
  }
})

onMounted(async () => {
  // 任务193/A104：⌘K 的「展开个人控制台」用 ?console=1 落到办公室后自动展开。
  // 消费后立刻清掉 query，避免刷新/后退反复弹。
  if (route.query.console === '1') {
    consoleVisible.value = true
    const next = { ...route.query }
    delete next.console
    void router.replace({ path: route.path, query: next })
  }
  // 任务191/A102 复核返工（P1-4）：监听断点跨越。
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    mobileQuery = window.matchMedia(MOBILE_QUERY)
    mobileQuery.addEventListener('change', onMobileViewportChange)
  }
  // 任务193/A104 返工 P1-2：标签页切到后台时暂停 3D 渲染。
  if (typeof document !== 'undefined') {
    onDocumentVisibilityChange()
    document.addEventListener('visibilitychange', onDocumentVisibilityChange)
  }
  clockTimer = window.setInterval(() => {
    clockNow.value = new Date()
  }, 15000)
  await reload()
  // 部门管理员/员工没有全公司分区数据，直接落在本部门 L2。
  if (!canOverview.value) campusViewState.value = 'department'
  // 任务191/A102 定点返工（P1-2 残留）：无有效租户时**根本不开 SSE**。
  //
  // 后端对 /office/stream 回 409 TENANT_REQUIRED；即使 store 侧已把 409 当
  // 终态，也不该白打一次请求。隔离态页面的实时态势本就不存在。
  if (tenantId.value) store.startStream(tenantId.value, deptTenantId.value)
  // 任务187/A98：Logo 必须先于场景挂载解析好，否则首帧会落到兜底帆标。
  await refreshLogoBitmap()
  // 移动端**不初始化 3D**（effectiveMode 此时恒为 'list'）：
  // 既省掉 three 的下载，也避免在手机上创建 WebGL 上下文。
  if (effectiveMode.value === '3d') {
    await nextTick()
    await mountScene()
    await syncSceneStructure()
  }
})

onBeforeUnmount(() => {
  if (mobileQuery) {
    mobileQuery.removeEventListener('change', onMobileViewportChange)
    mobileQuery = null
  }
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', onDocumentVisibilityChange)
  }
  if (clockTimer !== null) {
    window.clearInterval(clockTimer)
    clockTimer = null
  }
  store.stopStream()
  unmountScene()
  // 任务186/187 复核返工 P1-4：位图由本组件持有，卸载时必须释放
  // （ImageBitmap 的解码结果不会被 GC 自动回收）。
  logoLoadToken += 1
  swapLogoBitmap(null)
})

// 角色可能异步就绪（authStore 从 localStorage 恢复），就绪后校正初始视图。
watch(canOverview, (overview) => {
  if (!overview && campusViewState.value === 'overview') campusViewState.value = 'department'
})

defineExpose({ backToOverview, enterDepartment })
</script>

<script lang="ts">
export default { name: 'OfficeCollaborationView' }
</script>

<style scoped>
/*
  任务190/A101（8-DEF-1）：办公室壳层 6 档层级栈。

  为什么需要它：`--z-popover` 是 3000，而 TDesign 抽屉是 2500——HUD 原来直接用
  `var(--z-popover)`，于是左上/右上两张毛玻璃卡压住了抽屉的标题、关闭钮与页签，
  以及列表视图的批量操作栏，点击被整块吞掉（实机走查 8-DEF-1）。

  修法不是"把 HUD 调小一点"（那只是把冲突挪到别处），而是**给办公室壳层建立
  自己的层叠上下文**（`isolation: isolate`），内部一律用这套 6 档局部令牌；
  抽屉/弹窗由 TDesign 传送到 body，自然落在整个壳层之上，互不干扰。

  档位语义（数值仅在本上下文内有效）：
    画布 0 ＜ 2D/列表 10 ＜ 顶部 HUD 20 ＜ 底部对话栏/右侧面板 30
          ＜ 抽屉与个人控制台 40 ＜ 弹窗与二次确认 50
*/
.office-view {
  --office-z-canvas: 0;
  --office-z-alt-view: 10;
  --office-z-hud: 20;
  --office-z-assistant: 30;
  --office-z-drawer: 40;
  --office-z-modal: 50;

  position: relative;
  /* 关键：建立层叠上下文，让上面这套小数值只在壳层内比较，
     整壳层仍位于 TDesign 抽屉（2500）与弹层（3000）之下。 */
  isolation: isolate;
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  container-type: inline-size;
  background: radial-gradient(circle at 50% 38%, #f7f0e4, #e5dac9 85%);
}

.office-view__stage {
  position: absolute;
  inset: 0;
  z-index: var(--office-z-canvas);
}

.office-view__stage.is-hidden {
  visibility: hidden;
  pointer-events: none;
}

.office-view__degrade {
  position: absolute;
  bottom: var(--app-space-4);
  left: 50%;
  transform: translateX(-50%);
  z-index: var(--office-z-hud);
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 16px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--td-component-stroke);
  background: color-mix(in srgb, var(--td-bg-color-container) 88%, transparent);
  backdrop-filter: blur(10px);
  box-shadow: 0 4px 16px color-mix(in srgb, var(--td-text-color-primary) 12%, transparent);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.office-view__loading,
.office-view__error {
  position: absolute;
  inset: 0;
  z-index: var(--office-z-modal);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  background: color-mix(in srgb, var(--td-bg-color-page) 82%, transparent);
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
}

/*
  模拟经营游戏风壳层底栏布局：
    左：3D 镜头快捷胶囊条
    中：全功能双层统一助手指令舱
    右：游戏徽章式「我的控制台」按钮
*/
.office-view__chatbar {
  position: absolute;
  left: 50%;
  bottom: var(--app-space-3);
  transform: translateX(-50%);
  width: min(760px, calc(100% - 420px));
}

.office-view__cam-bar {
  position: absolute;
  left: var(--app-space-4);
  bottom: var(--app-space-4);
  z-index: var(--office-z-hud, 20);
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 9px;
  border: 2px solid #c9ae8c;
  border-radius: var(--app-radius-xl);
  background: linear-gradient(
    180deg,
    rgba(255, 253, 248, 0.96) 0%,
    rgba(246, 235, 219, 0.95) 100%
  );
  backdrop-filter: blur(18px);
  box-shadow:
    inset 0 2px 0 rgba(255, 255, 255, 0.96),
    inset 0 -2px 0 rgba(210, 184, 150, 0.5),
    0 4px 0 #b3946e,
    0 14px 28px rgba(46, 30, 14, 0.18);
}

:root[theme-mode="dark"] .office-view__cam-bar {
  border-color: rgba(255, 255, 255, 0.14);
  background: rgba(30, 32, 36, 0.92);
  box-shadow: 0 12px 26px rgba(0, 0, 0, 0.42);
}

.office-view__cam-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 11px;
  border: 1.5px solid #cfb492;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #ffffff 0%, #f8efe2 100%);
  box-shadow:
    inset 0 1.5px 0 #ffffff,
    0 2.5px 0 #b89a74;
  color: #3a2a1b;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, color var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;
}

:root[theme-mode="dark"] .office-view__cam-btn {
  border-color: var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
  color: var(--td-text-color-primary);
}

.office-view__cam-btn:hover {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
  transform: translateY(-1px);
}

.office-view__console-trigger {
  position: absolute;
  right: var(--app-space-4);
  bottom: var(--app-space-4);
  z-index: var(--office-z-assistant, 30);
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  height: 44px;
  padding: 0 16px 0 8px;
  border: 2px solid #c9ae8c;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(
    180deg,
    rgba(255, 253, 248, 0.96) 0%,
    rgba(246, 235, 219, 0.95) 100%
  );
  backdrop-filter: blur(18px);
  box-shadow:
    inset 0 2px 0 rgba(255, 255, 255, 0.96),
    inset 0 -2px 0 rgba(210, 184, 150, 0.5),
    0 4px 0 #b3946e,
    0 14px 28px rgba(46, 30, 14, 0.2);
  color: #3a2a1b;
  font-family: inherit;
  font-size: var(--app-text-sm);
  font-weight: 800;
  white-space: nowrap;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

:root[theme-mode="dark"] .office-view__console-trigger {
  border-color: rgba(255, 255, 255, 0.14);
  background: rgba(30, 32, 36, 0.92);
  box-shadow: 0 12px 26px rgba(0, 0, 0, 0.42);
  color: var(--td-text-color-primary);
}

.office-view__console-trigger:hover {
  border-color: var(--td-brand-color);
  transform: translateY(-1px);
}

.office-view__console-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #ffba7a 0%, #e07a3c 100%);
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.55),
    0 2px 0 #b85c24;
  color: #ffffff;
}

@container (max-width: 1180px) {
  .office-view__cam-bar {
    bottom: 66px;
  }

  .office-view__chatbar {
    left: var(--app-space-4);
    right: 162px;
    width: auto;
    transform: none;
  }

  .office-view__chatbar:not(.is-panel-open) ~ .office-view__cam-bar,
  .office-view:has(.office-view__chatbar:not(.is-panel-open)) .office-view__cam-bar {
    bottom: 162px;
  }
}

@media (max-width: 1260px) {
  .office-view__cam-bar {
    bottom: 162px;
  }

  .office-view__chatbar {
    left: var(--app-space-4);
    right: 162px;
    width: auto;
    transform: none;
  }
}

@media (max-width: 767px) {
  .office-view__cam-bar {
    display: none;
  }

  .office-view__chatbar {
    left: var(--app-space-2);
    right: var(--app-space-2);
    bottom: max(var(--app-space-2), env(safe-area-inset-bottom));
    width: auto;
    transform: none;
  }

  .office-view__console-trigger {
    right: var(--app-space-2);
    bottom: 148px;
    height: 34px;
    padding: 0 12px 0 6px;
  }
}
</style>
