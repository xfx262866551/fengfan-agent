<template>
  <div class="office-hud-row">
  <div class="office-hud office-hud--tl">
    <!-- 左上角陶土状态卡：标题面包屑与人数同行紧凑排布，物理避让后墙灯箱与右侧工具栏 -->
    <div class="office-hud__glass">
      <div class="office-hud__head-inline">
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

      <!-- 园区总览与单部门共用的陶土 3D 部门直切胶囊组（无需先退回总览即可一键跨部门切换！） -->
      <div v-if="showCampusNav && rooms && rooms.length" class="office-hud__chips">
        <button
          v-if="showDeptSwitcher"
          type="button"
          class="office-hud__chip"
          :class="{ 'is-active': campusView === 'overview' }"
          @click="emit('update:campusView', 'overview')"
        >
          <t-icon name="view-module" size="13px" />
          <span class="office-hud__chip-name">{{ t('officeCollaboration.campus.overview') }}</span>
        </button>
        <button
          v-for="room in rooms"
          :key="room.tenantId"
          type="button"
          class="office-hud__chip"
          :class="{
            'is-empty': room.isEmpty,
            'is-active': campusView === 'department' && deptTenantId === room.tenantId,
          }"
          @click="emit('pick-room', room.tenantId)"
        >
          <span class="office-hud__chip-dot" :style="{ background: room.zoneColor }" aria-hidden="true"></span>
          <span class="office-hud__chip-name">{{ room.name }}</span>
          <span class="office-hud__chip-count">{{ room.totalMembers }}</span>
        </button>
      </div>

      <!-- 超过 6 个部门的多楼层大型组织额外保留完整下拉快选 -->
      <div v-if="showDeptSwitcher && departments.length > 6" class="office-hud__dept">
        <t-select
          :model-value="campusView === 'overview' ? 0 : deptTenantId"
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
    <!-- 右上角磨砂精简工具栏：实时时钟天气舱 / 查找员工 / 视图切换 / 双点区域编排 / 外观管理抽屉菜单 -->
    <div class="office-hud__glass office-hud__glass--toolbar">
      <!-- 世界时钟 + 昼夜光影 + 动态天气控制器 -->
      <t-popup
        v-if="showViewSwitcher && clockText"
        v-model:visible="atmoMenuVisible"
        trigger="click"
        placement="bottom"
        overlay-class-name="wk-popover"
      >
        <button
          type="button"
          class="office-hud__clay-btn office-hud__atmo-btn"
          title="点击切换清晨/正午/黄昏/夜景光照与晴雨雪樱天气"
        >
          <span class="office-hud__atmo-badge" aria-hidden="true">{{ weatherBadge }}</span>
          <strong class="office-hud__clock-num">{{ clockText }}</strong>
          <span class="office-hud__atmo-label">{{ atmosphereSummary }}</span>
        </button>
        <template #content>
          <div class="office-hud__popover">
            <div class="office-hud__pop-sec">
              <span class="office-hud__pop-title">时间与昼夜光影（联动 3D 钟楼与暖灯）</span>
              <div class="office-hud__pop-grid">
                <button
                  v-for="tm in TIME_MODE_OPTIONS"
                  :key="tm.value"
                  type="button"
                  class="office-hud__pop-chip"
                  :class="{ 'is-active': timeMode === tm.value }"
                  :title="tm.hint"
                  @click="emit('update:timeMode', tm.value)"
                >
                  <span>{{ tm.label }}</span>
                </button>
              </div>
            </div>
            <div class="office-hud__pop-sec">
              <span class="office-hud__pop-title">园区天气氛围</span>
              <div class="office-hud__pop-grid">
                <button
                  v-for="wt in WEATHER_OPTIONS"
                  :key="wt.value"
                  type="button"
                  class="office-hud__pop-chip"
                  :class="{ 'is-active': weather === wt.value }"
                  :title="wt.hint"
                  @click="emit('update:weather', wt.value)"
                >
                  <span>{{ wt.badge }} {{ wt.label }}</span>
                </button>
              </div>
            </div>
          </div>
        </template>
      </t-popup>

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
           任务195/A106（8-DEF-4）：显式分段切换胶囊左右 padding ≥ 8px，避免 3D 选中态贴边。 -->
      <t-radio-group
        v-if="showViewSwitcher"
        class="office-hud__view-switch"
        :model-value="viewMode"
        size="small"
        variant="default-filled"
        @update:model-value="(v: any) => emit('update:viewMode', v)"
      >
        <t-radio-button value="3d">{{ t('officeCollaboration.hud.view3d') }}</t-radio-button>
        <t-radio-button value="2d">{{ t('officeCollaboration.hud.view2d') }}</t-radio-button>
        <t-radio-button value="list">{{ t('officeCollaboration.hud.viewList') }}</t-radio-button>
      </t-radio-group>

      <!-- 双点医院式「区域与人员编排」模式入口 -->
      <button
        v-if="canManage && showViewSwitcher"
        type="button"
        class="office-hud__clay-btn office-hud__arch-btn"
        :class="{ 'is-active': architectOpen }"
        title="开启蓝图测绘网格，直接在办公室新建/装潢部门区域、排布工位与派驻 AI 员工"
        @click="emit('toggle-architect')"
      >
        <span class="office-hud__btn-dot is-sky">
          <t-icon name="view-module" size="13px" />
        </span>
        <span>{{ architectOpen ? '退出编排' : '区域编排' }}</span>
      </button>

      <!-- 低频外观切换与管理台账收纳进磨砂抽屉菜单（附一句话说明，点击任意项立即自动收起） -->
      <t-popup
        v-if="showViewSwitcher || canManage || canAudit"
        v-model:visible="manageMenuVisible"
        trigger="click"
        placement="bottom-right"
        overlay-class-name="wk-popover"
      >
        <button type="button" class="office-hud__clay-btn">
          <span class="office-hud__btn-dot is-terra">
            <t-icon name="setting" size="13px" />
          </span>
          <span>外观与管理</span>
        </button>
        <template #content>
          <div class="office-hud__menu">
            <button
              v-if="showViewSwitcher"
              type="button"
              class="office-hud__menu-item"
              @click="runManageAction(() => emit('toggle-skin'))"
            >
              <span class="office-hud__btn-dot is-terra">
                <t-icon name="smile" size="13px" />
              </span>
              <div class="office-hud__menu-body">
                <strong>{{
                  avatarSkin === 'pets'
                    ? t('officeCollaboration.hud.skinHumanoid')
                    : t('officeCollaboration.hud.skinPets')
                }}</strong>
                <span>切换全员 3D 工位玩偶造型（萌宠雕塑 / Q 版人偶）</span>
              </div>
            </button>

            <button
              v-if="showViewSwitcher"
              type="button"
              class="office-hud__menu-item"
              @click="runManageAction(() => emit('toggle-saver'))"
            >
              <span class="office-hud__btn-dot is-amber">
                <t-icon name="desktop" size="13px" />
              </span>
              <div class="office-hud__menu-body">
                <strong>{{
                  screenSaver === 'fun'
                    ? t('officeCollaboration.hud.saverBusiness')
                    : t('officeCollaboration.hud.saverFun')
                }}</strong>
                <span>切换工位电脑显示器空闲待机画面风格</span>
              </div>
            </button>

            <button
              v-if="canManage"
              type="button"
              class="office-hud__menu-item"
              @click="runManageAction(() => emit('open-config'))"
            >
              <span class="office-hud__btn-dot is-sky">
                <t-icon name="palette" size="13px" />
              </span>
              <div class="office-hud__menu-body">
                <strong>{{ t('officeCollaboration.hud.open') }}</strong>
                <span>修改企业品牌名称、主色、Logo 与共享坐席</span>
              </div>
            </button>

            <button
              v-if="canAudit"
              type="button"
              class="office-hud__menu-item"
              @click="runManageAction(() => emit('open-ledger'))"
            >
              <span class="office-hud__btn-dot is-sage">
                <t-icon name="file" size="13px" />
              </span>
              <div class="office-hud__menu-body">
                <strong>{{ t('officeCollaboration.hud.ledger') }}</strong>
                <span>多条件检索并导出上级工作批示与状态流水</span>
              </div>
            </button>
          </div>
        </template>
      </t-popup>

      <span class="office-hud__stream" :class="{ 'is-live': streaming }">
        {{ streaming
          ? t('officeCollaboration.hud.live')
          : t('officeCollaboration.hud.offline') }}
      </span>
    </div>
  </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import type { OfficeDepartmentRef, OfficePresenceItem } from '@/api/officeCollaboration'
import {
  TIME_MODE_OPTIONS,
  WEATHER_OPTIONS,
  type TimeControlMode,
  type WeatherKind,
} from '@/components/office3d/officeAtmosphere'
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
  /** 实时世界时钟与天气状态。 */
  clockText?: string
  atmosphereSummary?: string
  timeMode?: TimeControlMode
  weather?: WeatherKind
  architectOpen?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:deptTenantId', value: number): void
  (e: 'update:viewMode', value: '3d' | '2d' | 'list'): void
  (e: 'update:activePage', value: number): void
  (e: 'update:searchKeyword', value: string): void
  (e: 'update:campusView', value: CampusViewMode): void
  (e: 'update:activeFloor', value: number): void
  (e: 'update:timeMode', value: TimeControlMode): void
  (e: 'update:weather', value: WeatherKind): void
  (e: 'toggle-architect'): void
  (e: 'pick-room', tenantId: number): void
  (e: 'focus-member', userId: string): void
  (e: 'toggle-skin'): void
  (e: 'toggle-saver'): void
  (e: 'open-ledger'): void
  (e: 'open-config'): void
}>()

const { t } = useI18n()
const atmoMenuVisible = ref(false)
const manageMenuVisible = ref(false)

function runManageAction(action: () => void) {
  manageMenuVisible.value = false
  action()
}

const scopeLabel = computed(() => props.scopeName || t('officeCollaboration.hud.allDepartments'))
const campusView = computed<CampusViewMode>(() => props.campusView ?? 'department')
const floors = computed(() => props.floors ?? [])
const floorCount = computed(() => floors.value.length)
const activeFloor = computed(() => props.activeFloor ?? 1)
const rooms = computed(() => props.rooms ?? [])
const weatherBadge = computed(
  () => WEATHER_OPTIONS.find((w) => w.value === props.weather)?.badge ?? '☀️',
)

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
.office-hud-row {
  position: absolute;
  top: var(--app-space-3);
  left: var(--app-space-4);
  right: var(--app-space-4);
  z-index: var(--office-z-hud, 20);
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--app-space-3);
  pointer-events: none;
}

.office-hud {
  /* 任务190/A101（8-DEF-1）：用办公室壳层的局部层级令牌，不再借用
     全局 `--z-popover`（3000）。后者会压过 TDesign 抽屉（2500），
     把抽屉标题/关闭钮/页签与列表批量操作栏整块吞掉。 */
  z-index: var(--office-z-hud, 20);
  pointer-events: none;
}

.office-hud--tl {
  flex: 0 0 auto;
  max-width: 400px;
}

.office-hud--tr {
  flex: 0 1 auto;
  min-width: 0;
  display: flex;
  justify-content: flex-end;
}

.office-hud__head-inline {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-3);
}

/* 陶土磨砂立体牌匾 HUD（轻透玻璃磨砂底 + 润白内高光） */
.office-hud__glass {
  pointer-events: auto;
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-xl);
  border: 1.5px solid rgba(255, 255, 255, 0.76);
  background: color-mix(in srgb, var(--td-bg-color-container) 78%, rgba(255, 250, 242, 0.75));
  backdrop-filter: blur(22px) saturate(1.45);
  -webkit-backdrop-filter: blur(22px) saturate(1.45);
  box-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.88),
    0 3px 0 rgba(190, 168, 142, 0.42),
    0 12px 26px rgba(42, 30, 18, 0.12);
}

.office-hud__atmo-btn {
  padding: 0 11px;
  gap: 5px;
}

.office-hud__atmo-badge {
  font-size: var(--app-text-sm);
}

.office-hud__clock-num {
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.office-hud__atmo-label {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.office-hud__arch-btn.is-active {
  border-color: #0284c7;
  background: linear-gradient(180deg, #38bdf8 0%, #0284c7 100%);
  color: #ffffff;
  box-shadow: 0 2px 0 #0369a1;
}

.office-hud__popover {
  width: 296px;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.office-hud__pop-sec {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.office-hud__pop-title {
  font-size: var(--app-text-2xs);
  font-weight: 600;
  color: var(--td-text-color-placeholder);
}

.office-hud__pop-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.office-hud__pop-chip {
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  cursor: pointer;
}

.office-hud__pop-chip.is-active {
  border-color: var(--td-brand-color);
  background: linear-gradient(180deg, #4f86f7 0%, var(--td-brand-color) 100%);
  color: #ffffff;
}

.office-hud__menu {
  width: 280px;
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.office-hud__menu-item {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 8px 10px;
  border: 0;
  border-radius: var(--app-radius-md);
  background: transparent;
  text-align: left;
  cursor: pointer;
}

.office-hud__menu-item:hover {
  background: var(--td-bg-color-container-hover);
}

.office-hud__menu-body {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.office-hud__menu-body strong {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);
}

.office-hud__menu-body span {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  line-height: 1.35;
}

.office-hud__glass--toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-3);
}

.office-hud__clay-btn {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 11px 0 6px;
  border: 1px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

.office-hud__clay-btn:hover {
  border-color: var(--td-brand-color);
  transform: translateY(-1px);
}

.office-hud__clay-btn:active {
  transform: translateY(1px);
}

.office-hud__btn-dot {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border-radius: var(--app-radius-pill);
  color: #ffffff;
  box-shadow: inset 0 1px 1px rgba(255, 255, 255, 0.55);
}

.office-hud__btn-dot.is-terra {
  background: linear-gradient(180deg, #f09273 0%, #d96b4b 100%);
}

.office-hud__btn-dot.is-amber {
  background: linear-gradient(180deg, #f6bd60 0%, #e09132 100%);
}

.office-hud__btn-dot.is-sky {
  background: linear-gradient(180deg, #63b3ed 0%, #3182ce 100%);
}

.office-hud__btn-dot.is-sage {
  background: linear-gradient(180deg, #7bc49a 0%, #48956d 100%);
}

/* 任务195/A106（8-DEF-4）：theme.css 把蓝底涂在内层 .t-radio-button__label 上，
   因此左右 padding 必须直接加在 label 自身，确保 3D/2D/列表 蓝色选中胶囊可视左右内边距均为 12px（>=8px）。 */
.office-hud__view-switch :deep(.t-radio-button),
.office-hud__floors :deep(.t-radio-button),
.office-hud__pages :deep(.t-radio-button) {
  padding: 0;
  white-space: nowrap;
}

.office-hud__view-switch :deep(.t-radio-button__label),
.office-hud__floors :deep(.t-radio-button__label),
.office-hud__pages :deep(.t-radio-button__label) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  padding: 0 var(--app-space-3);
  border-radius: var(--app-radius-xs);
  white-space: nowrap;
}

.office-hud__title-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.office-hud__mark {
  width: 8px;
  height: 24px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #c8643c, var(--td-brand-color));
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
  gap: 5px;
  margin-top: 6px;
  max-width: 380px;
}

.office-hud__chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: var(--td-text-color-primary);
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

.office-hud__chip:hover {
  border-color: var(--td-brand-color);
  transform: translateY(-1px);
}

.office-hud__chip.is-active {
  border-color: var(--td-brand-color);
  background: linear-gradient(180deg, #4f86f7 0%, var(--td-brand-color) 100%);
  color: var(--td-text-color-anti);
  box-shadow: 0 2px 0 var(--td-brand-color-active);
}

.office-hud__chip.is-active .office-hud__chip-count {
  color: rgba(255, 255, 255, 0.85);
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
  align-items: center;
  gap: 6px;
  margin-top: 0;
  flex-shrink: 0;
}

.office-hud__count-num {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 26px;
  padding: 2px 6px;
  border-radius: var(--app-radius-sm);
  background: color-mix(in srgb, var(--td-brand-color) 12%, transparent);
  font-size: var(--app-text-lg);
  font-weight: 700;
  color: var(--td-brand-color);
  line-height: 1.1;
}

.office-hud__count-label {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  white-space: nowrap;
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
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, var(--td-text-color-placeholder) 10%, transparent);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  white-space: nowrap;
}

.office-hud__stream::before {
  content: '';
  width: 6px;
  height: 6px;
  border-radius: var(--app-radius-pill);
  background: currentColor;
}

.office-hud__stream.is-live {
  background: color-mix(in srgb, var(--td-success-color) 12%, transparent);
  color: var(--td-success-color);
}

@media (max-width: 1280px) {
  .office-hud__search {
    width: 148px;
  }

  .office-hud__glass--toolbar {
    justify-content: flex-end;
    gap: 5px;
    padding: var(--app-space-2);
  }
}

@media (max-width: 767px) {
  .office-hud-row {
    top: var(--app-space-2);
    left: var(--app-space-2);
    right: var(--app-space-2);
    flex-direction: column;
    align-items: stretch;
    gap: var(--app-space-2);
  }

  .office-hud--tl,
  .office-hud--tr {
    max-width: none;
    justify-content: stretch;
  }

  .office-hud--tl .office-hud__glass {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--app-space-2);
    padding: var(--app-space-2) var(--app-space-3);
  }

  .office-hud__count {
    margin-top: 0;
    gap: 4px;
    flex-shrink: 0;
  }

  .office-hud__count-num {
    font-size: var(--app-text-xl);
  }

  .office-hud__chips,
  .office-hud__floors,
  .office-hud__dept {
    display: none;
  }

  .office-hud__glass--toolbar {
    flex-wrap: nowrap;
    overflow-x: auto;
    padding: var(--app-space-1) var(--app-space-2);
  }

  .office-hud__search {
    flex: 1 1 130px;
    min-width: 120px;
    width: auto;
  }
}
</style>
