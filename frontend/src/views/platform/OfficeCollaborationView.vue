<template>
  <div class="office-view">
    <!-- 3D 画布容器（仅在 3d 模式与 WebGL 可用时渲染） -->
    <div ref="sceneHost" class="office-view__stage" :class="{ 'is-hidden': effectiveMode !== '3d' }"></div>

    <!-- 2D 平面图 / 列表降级 -->
    <Office2DFloorPlan
      v-if="effectiveMode === '2d'"
      :members="pagedMembers"
      :screen-saver="screenSaver"
      :selected-ids="selectedIds"
      :selectable="canBatch"
      @pick="onPickMember"
    />
    <OfficeMemberList
      v-else-if="effectiveMode === 'list'"
      :members="pagedMembers"
      :selected-ids="selectedIds"
      :selectable="canBatch"
      @pick="onPickMember"
      @toggle-select="toggleSelect"
      @toggle-select-all="setSelection"
      @bulk-directive="openBulkDrawer"
    />

    <!-- HUD：左上计数与部门下钻 + 右上查找员工与视图切换 -->
    <OfficeHudBar
      v-model:dept-tenant-id="deptTenantId"
      v-model:view-mode="viewMode"
      v-model:active-page="activePage"
      v-model:search-keyword="searchKeyword"
      :total-members="totalMembers"
      :working-members="workingMembers"
      :scope-name="scopeName"
      :departments="departments"
      :show-dept-switcher="authStore.isCompanyAdmin"
      :can-audit="canAudit"
      :can-manage="canAudit"
      :avatar-skin="avatarSkin"
      :screen-saver="screenSaver"
      :streaming="streaming"
      :members="items"
      :page-count="pageCount"
      @focus-member="onFocusMember"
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

    <!-- 任务183/A94：指令追溯台账（多条件检索 + 安全导出） -->
    <DirectiveAuditLedgerModal
      v-model:visible="ledgerVisible"
      :tenant-id="tenantId"
      :preset-target-user-id="ledgerPresetUser"
    />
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
import OfficeHudBar from '@/components/office3d/OfficeHudBar.vue'
import Office2DFloorPlan from '@/components/office3d/Office2DFloorPlan.vue'
import OfficeMemberList from '@/components/office3d/OfficeMemberList.vue'
import EmployeeActivityDrawer from '@/components/office3d/EmployeeActivityDrawer.vue'
import DirectiveAuditLedgerModal from '@/components/office3d/DirectiveAuditLedgerModal.vue'
import OfficeConfigDrawer from '@/components/office3d/OfficeConfigDrawer.vue'
import type { OfficeSceneHandle } from '@/components/office3d/OfficeScene'
import type { SupervisorDirective } from '@/api/officeCollaboration'

// 任务182/A93：数字员工办公室主视图。
//
// **three 在这里才被 import**：本文件本身是 /platform/office 的懒加载路由组件，
// 加上下面这个 await import()，three 及其场景代码全部落在这个异步 chunk 里。
// 主对话/登录页的 bundle 里一个字节的 three 都不会有（构建后用脚本核验）。

const store = useOfficeCollaborationStore()
const authStore = useAuthStore()
const { t } = useI18n()

const sceneHost = ref<HTMLElement | null>(null)
const scene = ref<OfficeSceneHandle | null>(null)
const ledgerVisible = ref(false)
const ledgerPresetUser = ref('')

/** 协同抽屉：点工位/小人/显示器/2D/列表都落到这两个 ref 上。 */
const drawerVisible = ref(false)
const drawerUserId = ref('')
/** 批量模式选中的员工（本部门多选）。 */
const batchMode = ref(false)

/** 视图模式：3d 首选，WebGL 失败自动切 2d。 */
const viewMode = ref<'3d' | '2d' | 'list'>('3d')
/** WebGL 是否已降级。 */
const degraded = ref(false)

const deptTenantId = computed({
  get: () => store.deptTenantId,
  set: (value: number) => {
    store.setDept(value)
    store.stopStream()
    activePage.value = 0
    selectedIds.value = []
    void reload()
    store.startStream(tenantId.value, value)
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

/** 单视图 ≤24 工位：超员时分页。 */
const pageSize = 24
const pageCount = computed(() => Math.max(1, Math.ceil(items.value.length / pageSize)))
const pagedMembers = computed(() => {
  const start = activePage.value * pageSize
  return items.value.slice(start, start + pageSize)
})

/** 生效的渲染模式：3d 但已降级时走 2d。 */
const effectiveMode = computed<'3d' | '2d' | 'list'>(() => {
  if (viewMode.value !== '3d') return viewMode.value
  return degraded.value ? '2d' : '3d'
})

const scopeName = computed(() => {
  const scope = store.scope
  if (scope === 'company') return t('officeCollaboration.hud.scopeCompany')
  if (scope === 'department') {
    return departments.value.find((d) => d.tenant_id === store.snapshot?.scope_tenant_id)?.name
      || t('officeCollaboration.hud.scopeDepartment')
  }
  if (scope === 'self') return t('officeCollaboration.hud.scopeSelf')
  return ''
})

/** 批量发令只对本部门多选开放（跨部门批量后端 403，前端先收范围）。 */
const canBatch = computed(() => authStore.isCompanyAdmin || authStore.isDepartmentAdmin)
/** 追溯台账仅管理员可导（导出本身也是管理员权限）。 */
const canAudit = computed(() => authStore.isCompanyAdmin || authStore.isDepartmentAdmin)

const tenantId = computed(() => authStore.effectiveTenantId ?? 0)
const configVisible = ref(false)

async function onConfigUpdated() {
  await reload()
  store.startStream(tenantId.value, deptTenantId.value)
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
  }
}

const avatarSkin = computed(() => store.avatarSkin)
const screenSaver = computed(() => store.screenSaver)

function deptNameOf(userId: string): string {
  return items.value.find((m) => m.user_id === userId)?.dept_name || ''
}

function preferredVariantOf(userId: string): string | undefined {
  return items.value.find((m) => m.user_id === userId)?.avatar_variant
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
      members: pagedMembers.value.map(toScreenState),
      deptNameOf,
      skin: avatarSkin.value,
      screenSaver: screenSaver.value,
      monitorText: monitorText.value,
      preferredVariantOf,
      onPick: onPickMember,
    })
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

function onPickMember(userId: string) {
  // 任务183/A94：任何入口（3D 拾取 / 2D 卡片 / 列表行）都打开同一抽屉，
  // 并在 3D 模式下把镜头平滑移到该工位（参考图里"点谁就看谁"）。
  drawerUserId.value = userId
  drawerVisible.value = true
  onFocusMember(userId)
}

function onFocusMember(userId: string) {
  if (effectiveMode.value === '3d') {
    scene.value?.focusMember(userId)
  }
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
  // 换肤需要重建小人几何（造型不同），整组重建。
  rebuildScene()
}

function onToggleSaver() {
  store.setScreenSaver(store.screenSaver === 'fun' ? 'business' : 'fun')
  scene.value?.setScreenSaver(store.screenSaver)
}

function rebuildScene() {
  scene.value?.rebuild({
    members: pagedMembers.value.map(toScreenState),
    skin: avatarSkin.value,
    deptNameOf,
  })
}

async function reload() {
  if (!tenantId.value) return
  await store.load(tenantId.value)
  if (effectiveMode.value === '3d') {
    rebuildScene()
  }
}

// 分页、皮肤、成员集合变化 → 重建工位。
watch([pagedMembers, avatarSkin], () => {
  if (effectiveMode.value === '3d' && scene.value) rebuildScene()
})

// 视图模式切换：进 3d 时才挂场景，离开时释放（防 WebGL context 泄漏）。
watch(effectiveMode, async (mode) => {
  if (mode === '3d') {
    await nextTick()
    await mountScene()
  } else {
    unmountScene()
  }
})

// 单个体状态变化 → 只刷那台屏幕与铭牌，不重建几何。
watch(
  () => store.directiveRevision,
  () => {
    if (effectiveMode.value !== '3d' || !scene.value) return
    for (const member of pagedMembers.value) {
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

// 抽屉关闭时退出批量模式（避免下次点击还带着上次的多选）。
watch(drawerVisible, (visible) => {
  if (!visible) {
    batchMode.value = false
    if (effectiveMode.value === '3d') scene.value?.focusMember(null)
  }
})

onMounted(async () => {
  await reload()
  store.startStream(tenantId.value, deptTenantId.value)
  if (effectiveMode.value === '3d') {
    await nextTick()
    await mountScene()
  }
})

onBeforeUnmount(() => {
  store.stopStream()
  unmountScene()
})
</script>

<script lang="ts">
export default { name: 'OfficeCollaborationView' }
</script>

<style scoped>
.office-view {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  background: linear-gradient(180deg, #f6f8fa, #e7ebee);
}

.office-view__stage {
  position: absolute;
  inset: 0;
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
  z-index: var(--z-popover);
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
  z-index: var(--z-sticky);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  background: color-mix(in srgb, var(--td-bg-color-page) 82%, transparent);
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
}
</style>
