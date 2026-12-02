<template>
  <div class="office-hud office-hud--tl">
    <!-- 左上角毛玻璃状态卡：风帆数字办公室 / 部门名 + N 位员工 · M 位工作中 -->
    <div class="office-hud__glass">
      <div class="office-hud__title-row">
        <span class="office-hud__mark" aria-hidden="true"></span>
        <div class="office-hud__titles">
          <div class="office-hud__title">{{ t('officeCollaboration.hud.title') }}</div>
          <!-- 任务186/A97：面包屑「园区总览 1F › 研发部」，点击上级可回退 -->
          <nav class="office-hud__crumbs" :aria-label="t('officeCollaboration.campus.breadcrumb')">
            <template v-if="showCampusNav">
              <button
                type="button"
                class="office-hud__crumb"
                :class="{ 'is-current': campusView === 'overview' }"
                @click="emit('update:campusView', 'overview')"
              >
                {{ t('officeCollaboration.campus.overview') }}
              </button>
              <span v-if="campusView === 'department'" class="office-hud__crumb-sep" aria-hidden="true">›</span>
              <span v-if="campusView === 'department'" class="office-hud__crumb is-current">
                {{ activeDeptName }}
              </span>
              <span v-if="campusView === 'overview' && floorCount > 1" class="office-hud__floor">
                {{ t('officeCollaboration.campus.floorLabel', { floor: activeFloor }) }}
              </span>
            </template>
            <span v-else class="office-hud__subtitle">{{ scopeLabel }}</span>
          </nav>
        </div>
      </div>

      <div class="office-hud__count">
        <strong class="office-hud__count-num">{{ workingMembers }}</strong>
        <span class="office-hud__count-label">{{
          t('officeCollaboration.hud.workingCount', { total: totalMembers, working: workingMembers })
        }}</span>
      </div>

      <!-- 楼层切换器：公司活跃部门超过 6 个（即需要 2F 起）才出现 -->
      <div v-if="showCampusNav && campusView === 'overview' && floorCount > 1" class="office-hud__floors">
        <t-radio-group
          :model-value="activeFloor"
          size="small"
          variant="default-filled"
          @update:model-value="onFloorChange"
        >
          <t-radio-button v-for="floor in floors" :key="floor" :value="floor">
            {{ t('officeCollaboration.campus.floorLabel', { floor }) }}
          </t-radio-button>
        </t-radio-group>
      </div>

      <!-- 园区总览下的部门快速跳转芯片 -->
      <div v-if="showCampusNav && campusView === 'overview' && rooms.length" class="office-hud__chips">
        <button
          v-for="room in rooms"
          :key="room.tenantId"
          type="button"
          class="office-hud__chip"
          :class="{ 'is-empty': room.isEmpty }"
          @click="emit('pick-room', room.tenantId)"
        >
          <span class="office-hud__chip-dot" :style="{ background: room.zoneColor }" aria-hidden="true"></span>
          <span class="office-hud__chip-name">{{ room.name }}</span>
          <span class="office-hud__chip-count">{{ room.totalMembers }}</span>
        </button>
      </div>

      <!-- 公司管理员可下钻部门；部门管理员与员工不显示 -->
      <div v-if="showDeptSwitcher && campusView === 'department'" class="office-hud__dept">
        <t-select
          :model-value="deptTenantId"
          size="small"
          :placeholder="t('officeCollaboration.hud.deptPlaceholder')"
          @update:model-value="onDeptChange"
        >
          <t-option :value="0" :label="t('officeCollaboration.hud.allDepartments')" />
          <t-option
            v-for="dept in departments"
            :key="dept.tenant_id"
            :value="dept.tenant_id"
            :label="`${dept.name} (${dept.working_count}/${dept.total_members})`"
          />
        </t-select>
      </div>

      <!-- 超 24 人的分组页签 -->
      <div v-if="pageCount > 1" class="office-hud__pages">
        <t-radio-group
          :model-value="activePage"
          size="small"
          variant="default-filled"
          @update:model-value="onPageChange"
        >
          <t-radio-button v-for="n in pageCount" :key="n" :value="n - 1">
            {{ t('officeCollaboration.hud.pageLabel', { n }) }}
          </t-radio-button>
        </t-radio-group>
      </div>
    </div>
  </div>

  <div class="office-hud office-hud--tr">
    <!-- 右上角悬浮工具栏：查找员工 / 视图切换 / 皮肤与屏保 / 追溯台账 -->
    <div class="office-hud__glass office-hud__glass--toolbar">
      <div class="office-hud__search">
        <t-input
          :model-value="searchKeyword"
          size="small"
          clearable
          :placeholder="t('officeCollaboration.hud.searchPlaceholder')"
          @update:model-value="onSearchInput"
        >
          <template #prefix-icon><t-icon name="search" /></template>
        </t-input>
        <ul v-if="searchResults.length" class="office-hud__results">
          <li
            v-for="item in searchResults"
            :key="item.user_id"
            class="office-hud__result"
            @click="emit('focus-member', item.user_id)"
          >
            <span class="office-hud__result-dot" :class="`is-${item.tone}`"></span>
            <span class="office-hud__result-name">{{ item.user_name }}</span>
            <span class="office-hud__result-dept">{{ item.dept_name }}</span>
          </li>
        </ul>
        <p v-else-if="searchKeyword.trim()" class="office-hud__no-result">
          {{ t('officeCollaboration.hud.searchEmpty') }}
        </p>
      </div>

      <!-- 任务191/A102 复核返工（P1-4）：移动端隐藏 3D/2D 切换胶囊。
           此时视图被强制为列表，留着切换器只会让用户点了没反应。 -->
      <t-radio-group
        v-if="showViewSwitcher"
        :model-value="viewMode"
        size="small"
        variant="default-filled"
        @update:model-value="(v: any) => emit('update:viewMode', v)"
      >
        <t-radio-button value="3d">{{ t('officeCollaboration.hud.view3d') }}</t-radio-button>
        <t-radio-button value="2d">{{ t('officeCollaboration.hud.view2d') }}</t-radio-button>
        <t-radio-button value="list">{{ t('officeCollaboration.hud.viewList') }}</t-radio-button>
      </t-radio-group>

      <t-button
        size="small"
        variant="outline"
        @click="emit('toggle-skin')"
      >
        {{ avatarSkin === 'pets'
          ? t('officeCollaboration.hud.skinHumanoid')
          : t('officeCollaboration.hud.skinPets') }}
      </t-button>

      <t-button size="small" variant="outline" @click="emit('toggle-saver')">
        {{ screenSaver === 'fun'
          ? t('officeCollaboration.hud.saverBusiness')
          : t('officeCollaboration.hud.saverFun') }}
      </t-button>

      <t-button
        v-if="canManage"
        size="small"
        variant="outline"
        @click="emit('open-config')"
      >
        {{ t('officeCollaboration.hud.open') }}
      </t-button>

      <t-button
        v-if="canAudit"
        size="small"
        variant="outline"
        @click="emit('open-ledger')"
      >
        {{ t('officeCollaboration.hud.ledger') }}
      </t-button>

      <span class="office-hud__stream" :class="{ 'is-live': streaming }">
        {{ streaming
          ? t('officeCollaboration.hud.live')
          : t('officeCollaboration.hud.offline') }}
      </span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import type { OfficeDepartmentRef, OfficePresenceItem } from '@/api/officeCollaboration'
import type { CampusRoom, CampusViewMode } from '@/components/office3d/officeCampusModel'
import { matchMember, statusTone } from '@/components/office3d/officeSceneModel'

// 任务182/A93：左上角计数毛玻璃 HUD + 右上角「查找员工 / 视图切换 / 风格」工具栏。
//
// 纯展示 + 向上抛事件：所有数据来自 store，所有动作交给父视图。
// 这样 3D/2D/列表三套渲染共用同一个 HUD，切换视图时工具栏不闪。
//
// 任务186/A97：新增 L1/L2 导航（面包屑、楼层切换器、部门芯片）。

const props = defineProps<{
  totalMembers: number
  workingMembers: number
  scopeName: string
  departments: OfficeDepartmentRef[]
  deptTenantId: number
  showDeptSwitcher: boolean
  canAudit: boolean
  canManage: boolean
  viewMode: '3d' | '2d' | 'list'
  /** 任务191/A102（P1-4）：移动端隐藏视图切换胶囊（此时恒为列表）。 */
  showViewSwitcher?: boolean
  avatarSkin: 'pets' | 'humanoid'
  screenSaver: 'fun' | 'business'
  streaming: boolean
  members: OfficePresenceItem[]
  pageCount: number
  activePage: number
  searchKeyword: string
  /** 是否显示园区导航（3D/2D 视图且是公司管理员或部门视图时）。 */
  showCampusNav?: boolean
  /** 当前视图模式：园区总览 / 单部门。 */
  campusView?: CampusViewMode
  /** 可用楼层（升序）。 */
  floors?: number[]
  /** 当前楼层。 */
  activeFloor?: number
  /** 当前楼层房间（部门芯片与徽标）。 */
  rooms?: CampusRoom[]
  /** 当前部门名（面包屑末端）。 */
  activeDeptName?: string
}>()

const emit = defineEmits<{
  (e: 'update:deptTenantId', value: number): void
  (e: 'update:viewMode', value: '3d' | '2d' | 'list'): void
  (e: 'update:activePage', value: number): void
  (e: 'update:searchKeyword', value: string): void
  (e: 'update:campusView', value: CampusViewMode): void
  (e: 'update:activeFloor', value: number): void
  (e: 'pick-room', tenantId: number): void
  (e: 'focus-member', userId: string): void
  (e: 'toggle-skin'): void
  (e: 'toggle-saver'): void
  (e: 'open-ledger'): void
  (e: 'open-config'): void
}>()

const { t } = useI18n()

const scopeLabel = computed(() => props.scopeName || t('officeCollaboration.hud.allDepartments'))
const campusView = computed<CampusViewMode>(() => props.campusView ?? 'department')
const floors = computed(() => props.floors ?? [])
const floorCount = computed(() => floors.value.length)
const activeFloor = computed(() => props.activeFloor ?? 1)
const rooms = computed(() => props.rooms ?? [])

/** 搜索结果上限 6 条：再多会盖住办公室画面。 */
const searchResults = computed(() => {
  const keyword = props.searchKeyword.trim()
  if (!keyword) return []
  return props.members
    .filter((item) => matchMember(item, keyword))
    .slice(0, 6)
    .map((item) => ({
      user_id: item.user_id,
      user_name: item.user_name,
      dept_name: item.dept_name,
      tone: statusTone(item),
    }))
})

function onDeptChange(value: any) {
  emit('update:deptTenantId', Number(value) || 0)
}

function onPageChange(value: any) {
  emit('update:activePage', Number(value) || 0)
}

function onFloorChange(value: any) {
  emit('update:activeFloor', Number(value) || 1)
}

function onSearchInput(value: any) {
  emit('update:searchKeyword', String(value ?? ''))
}
</script>

<style scoped>
.office-hud {
  position: absolute;
  /* 任务190/A101（8-DEF-1）：用办公室壳层的局部层级令牌，不再借用
     全局 `--z-popover`（3000）。后者会压过 TDesign 抽屉（2500），
     把抽屉标题/关闭钮/页签与列表批量操作栏整块吞掉。
     令牌在 OfficeCollaborationView 的 `.office-view` 上声明；
     组件单独渲染（无父级）时回落到一个仍低于 2500 的安全值。 */
  z-index: var(--office-z-hud, 20);
  pointer-events: none;
}

.office-hud--tl {
  top: var(--app-space-4);
  left: var(--app-space-4);
}

.office-hud--tr {
  top: var(--app-space-4);
  right: var(--app-space-4);
  max-width: calc(100% - 380px);
}

/* 毛玻璃：半透明白 + 背景模糊，参考图左上那张卡就是这个质感 */
.office-hud__glass {
  pointer-events: auto;
  padding: 14px 16px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--td-component-stroke);
  background: color-mix(in srgb, var(--td-bg-color-container) 72%, transparent);
  backdrop-filter: blur(14px) saturate(1.4);
  box-shadow: 0 6px 24px color-mix(in srgb, var(--td-text-color-primary) 12%, transparent);
}

.office-hud__glass--toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
}

.office-hud__title-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.office-hud__mark {
  width: 8px;
  height: 22px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(
    180deg,
    var(--td-brand-color),
    color-mix(in srgb, var(--td-brand-color) 45%, transparent)
  );
}

.office-hud__title {
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--td-text-color-primary);
  line-height: 1.2;
}

.office-hud__subtitle {
  margin-top: 2px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.office-hud__crumbs {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 2px;
}

.office-hud__crumb {
  padding: 0;
  border: none;
  background: none;
  font-size: var(--app-text-sm);
  color: var(--td-brand-color);
  cursor: pointer;
}

.office-hud__crumb.is-current {
  color: var(--td-text-color-primary);
  cursor: default;
}

.office-hud__crumb-sep {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.office-hud__floor {
  padding: 0 6px;
  border-radius: var(--app-radius-xs);
  background: color-mix(in srgb, var(--td-brand-color) 12%, transparent);
  font-size: var(--app-text-2xs);
  color: var(--td-brand-color);
}

.office-hud__floors {
  margin-top: 8px;
}

.office-hud__chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
  max-width: 360px;
}

.office-hud__chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 9px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-primary);
  cursor: pointer;
}

.office-hud__chip:hover {
  border-color: var(--td-brand-color);
}

.office-hud__chip.is-empty {
  color: var(--td-text-color-placeholder);
  border-style: dashed;
}

.office-hud__chip-dot {
  width: 8px;
  height: 8px;
  flex: none;
  border-radius: var(--app-radius-pill);
}

.office-hud__chip-count {
  color: var(--td-text-color-placeholder);
}

.office-hud__count {
  display: flex;
  align-items: baseline;
  gap: 8px;
  margin-top: 10px;
}

.office-hud__count-num {
  font-size: var(--app-text-4xl);
  font-weight: 700;
  color: var(--td-brand-color);
  line-height: 1;
}

.office-hud__count-label {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.office-hud__dept {
  margin-top: 10px;
  min-width: 200px;
}

.office-hud__pages {
  margin-top: 8px;
}

.office-hud__search {
  position: relative;
  width: 200px;
}

.office-hud__results {
  position: absolute;
  top: calc(100% + 6px);
  left: 0;
  right: 0;
  margin: 0;
  padding: 6px;
  list-style: none;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  box-shadow: 0 8px 24px color-mix(in srgb, var(--td-text-color-primary) 14%, transparent);
}

.office-hud__result {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 8px;
  border-radius: var(--app-radius-sm);
  cursor: pointer;
}

.office-hud__result:hover {
  background: var(--td-bg-color-container-hover);
}

.office-hud__result-dot {
  width: 8px;
  height: 8px;
  border-radius: var(--app-radius-pill);
  flex: none;
  background: var(--td-text-color-placeholder);
}

.office-hud__result-dot.is-working {
  background: var(--td-success-color);
}

.office-hud__result-dot.is-approval,
.office-hud__result-dot.is-pending_directive {
  background: var(--td-warning-color);
}

.office-hud__result-dot.is-blocked {
  background: var(--td-error-color);
}

.office-hud__result-name {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
  white-space: nowrap;
}

.office-hud__result-dept {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-hud__no-result {
  position: absolute;
  top: calc(100% + 6px);
  left: 0;
  right: 0;
  margin: 0;
  padding: 8px 10px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.office-hud__stream {
  display: inline-flex;
  align-items: center;
  padding: 0 8px;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.office-hud__stream.is-live {
  color: var(--td-success-color);
}
</style>
