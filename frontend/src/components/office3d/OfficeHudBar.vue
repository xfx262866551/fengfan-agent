<template>
  <div class="office-hud-row">
  <div class="office-hud office-hud--tl">
    <!-- 左上角模拟经营游戏主铭牌：3D 珐琅徽章 + 面包屑 + 电梯楼层键 + 资源计数球 + 部门键帽 -->
    <div class="office-hud__glass office-hud__glass--hq">
      <div class="office-hud__head-inline">
        <div class="office-hud__title-row">
          <span class="office-hud__crest" aria-hidden="true">
            <svg viewBox="0 0 20 20" width="16" height="16" fill="none">
              <path
                d="M3 8.2L10 3l7 5.2V16a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V8.2Z"
                fill="currentColor"
                fill-opacity="0.24"
                stroke="currentColor"
                stroke-width="1.7"
                stroke-linejoin="round"
              />
              <path
                d="M7.5 17v-5h5v5M7 8.5h6"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
          </span>
          <div class="office-hud__titles">
            <div class="office-hud__title-line">
              <span class="office-hud__title">{{ t('officeCollaboration.hud.title') }}</span>
              <!-- 多楼层电梯快捷按键：无论总览还是单部门特写均可一键升降 1F/2F -->
              <div
                v-if="showCampusNav && floorCount > 1"
                class="office-hud__elevator"
                role="radiogroup"
                :aria-label="ui.hud.floorSwitchAria"
              >
                <button
                  v-for="floor in floors"
                  :key="floor"
                  type="button"
                  class="office-hud__floor-btn"
                  :class="{ 'is-active': activeFloor === floor }"
                  @click="onFloorChange(floor)"
                >
                  {{ t('officeCollaboration.campus.floorLabel', { floor }) }}
                </button>
              </div>
            </div>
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
          :title="ui.hud.atmosphereTriggerTitle"
        >
          <span class="office-hud__atmo-badge" aria-hidden="true">{{ weatherBadge }}</span>
          <strong class="office-hud__clock-num">{{ clockText }}</strong>
          <span class="office-hud__atmo-label">{{ atmosphereSummary }}</span>
        </button>
        <template #content>
          <div class="office-hud__popover">
            <div class="office-hud__pop-sec">
              <span class="office-hud__pop-title">{{ ui.hud.timeSectionTitle }}</span>
              <div class="office-hud__pop-grid">
                <button
                  v-for="tm in timeModeOptions"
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
              <span class="office-hud__pop-title">{{ ui.hud.weatherSectionTitle }}</span>
              <div class="office-hud__pop-grid">
                <button
                  v-for="wt in weatherOptions"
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
        :title="ui.hud.architectTitle"
        @click="emit('toggle-architect')"
      >
        <span class="office-hud__btn-dot is-sky">
          <t-icon name="view-module" size="13px" />
        </span>
        <span>{{ architectOpen ? ui.hud.architectExit : ui.hud.architectOpen }}</span>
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
          <span>{{ ui.hud.manageBtn }}</span>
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
                <span>{{ ui.hud.avatarDesc }}</span>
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
                <span>{{ ui.hud.screensaverDesc }}</span>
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
                <span>{{ ui.hud.brandDesc }}</span>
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
                <span>{{ ui.hud.ledgerDesc }}</span>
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
import { getOfficeUiCopy } from '@/i18n/officeUiCopy'
import { getTimeModeOptions, getWeatherOptions } from './officeAtmosphere'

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

const { t, locale } = useI18n()
const ui = computed(() => getOfficeUiCopy(locale.value))
const timeModeOptions = computed(() => getTimeModeOptions(locale.value))
const weatherOptions = computed(() => getWeatherOptions(locale.value))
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
const weatherBadge = computed(() => {
  const w = props.weather ?? 'clear'
  if (w === 'clear') {
    const summary = props.atmosphereSummary ?? ''
    const periods = ui.value.atmosphere.periods
    if (summary.endsWith(periods.night) || summary.endsWith('夜晚')) return '🌙'
    if (summary.endsWith(periods.dusk) || summary.endsWith('黄昏')) return '🌇'
  }
  return weatherOptions.value.find((opt) => opt.value === w)?.badge ?? '☀️'
})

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
  max-width: 450px;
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

/* 模拟经营游戏双层包边立体铭牌 HUD（暖象牙羊皮底 + 胡桃木黄铜双倒角 + 立体厚底唇） */
.office-hud__glass {
  pointer-events: auto;
  padding: 9px 13px;
  border-radius: var(--app-radius-xl);
  border: 2px solid #c9ae8c;
  background: linear-gradient(
    180deg,
    rgba(255, 253, 248, 0.96) 0%,
    rgba(246, 235, 219, 0.94) 100%
  );
  backdrop-filter: blur(20px) saturate(1.4);
  -webkit-backdrop-filter: blur(20px) saturate(1.4);
  box-shadow:
    inset 0 2px 0 rgba(255, 255, 255, 0.96),
    inset 0 -2px 0 rgba(210, 184, 150, 0.52),
    0 4px 0 #b3946e,
    0 14px 28px rgba(46, 30, 14, 0.2);
}

:root[theme-mode="dark"] .office-hud__glass {
  border-color: rgba(255, 255, 255, 0.14);
  background: rgba(30, 32, 36, 0.92);
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.42);
}

/* 右上角游戏时钟与天气罗盘胶囊（深焙胡桃黑金高对比表盘） */
.office-hud__clay-btn.office-hud__atmo-btn {
  height: 32px;
  padding: 0 12px;
  gap: 6px;
  border: 1.5px solid #bfa07a;
  background: linear-gradient(180deg, #42352b 0%, #2a211a 100%);
  box-shadow:
    inset 0 1.5px 1px rgba(255, 242, 220, 0.24),
    0 3px 0 #1b140f,
    0 6px 12px rgba(32, 20, 10, 0.18);
  color: #fff6e6;
}

.office-hud__clay-btn.office-hud__atmo-btn:hover {
  border-color: #e5b879;
}

.office-hud__atmo-badge {
  font-size: var(--app-text-sm);
  line-height: 1;
}

.office-hud__clock-num {
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-sm);
  font-weight: 800;
  letter-spacing: 0.02em;
  color: #fff7e8;
}

.office-hud__atmo-label {
  padding-left: 5px;
  border-left: 1px solid rgba(255, 236, 204, 0.22);
  font-size: var(--app-text-2xs);
  font-weight: 600;
  color: #f5cd8b;
}

.office-hud__clay-btn.office-hud__arch-btn.is-active {
  border-color: #0369a1;
  background: linear-gradient(180deg, #38bdf8 0%, #0284c7 100%);
  color: #ffffff;
  box-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.48),
    0 3px 0 #075985;
}

.office-hud__popover {
  width: 302px;
  padding: 13px 15px;
  display: flex;
  flex-direction: column;
  gap: 11px;
  background: linear-gradient(180deg, #fffefb 0%, #f6ede0 100%);
  border: 1.5px solid #cbb08e;
  border-radius: var(--app-radius-xl);
}

:root[theme-mode="dark"] .office-hud__popover {
  background: #222428;
  border-color: rgba(255, 255, 255, 0.14);
}

.office-hud__pop-sec {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.office-hud__pop-title {
  font-size: var(--app-text-2xs);
  font-weight: 800;
  color: #5b4631;
}

:root[theme-mode="dark"] .office-hud__pop-title {
  color: var(--td-text-color-secondary);
}

.office-hud__pop-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.office-hud__pop-chip {
  height: 27px;
  padding: 0 11px;
  border: 1.5px solid #cfb492;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #ffffff 0%, #f8efe2 100%);
  box-shadow: 0 1.5px 0 #bfa382;
  color: #3a2a1b;
  font-family: inherit;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  cursor: pointer;
}

:root[theme-mode="dark"] .office-hud__pop-chip {
  border-color: var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
  color: var(--td-text-color-primary);
}

.office-hud__pop-chip.is-active {
  border-color: #1d4ed8;
  background: linear-gradient(180deg, #4f86f7 0%, var(--td-brand-color) 100%);
  box-shadow: 0 1.5px 0 #1e3a8a;
  color: #ffffff;
}

.office-hud__menu {
  width: 286px;
  padding: 9px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  background: linear-gradient(180deg, #fffefb 0%, #f6ede0 100%);
  border: 1.5px solid #cbb08e;
  border-radius: var(--app-radius-xl);
}

:root[theme-mode="dark"] .office-hud__menu {
  background: #222428;
  border-color: rgba(255, 255, 255, 0.14);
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
  width: fit-content;
  max-width: 100%;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 7px;
  padding: 8px 12px;
}

.office-hud__clay-btn {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 12px 0 6px;
  border: 1.5px solid #cfb492;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #ffffff 0%, #f8efe2 100%);
  box-shadow:
    inset 0 2px 0 #ffffff,
    0 3px 0 #b89a74,
    0 5px 10px rgba(68, 44, 20, 0.1);
  color: #3a2a1b;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

:root[theme-mode="dark"] .office-hud__clay-btn {
  border-color: var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
  color: var(--td-text-color-primary);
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
  width: 22px;
  height: 22px;
  border-radius: var(--app-radius-pill);
  color: #ffffff;
  box-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.55),
    0 1.5px 0 rgba(52, 32, 14, 0.2);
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

.office-hud__crest {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border-radius: var(--app-radius-lg);
  border: 1.5px solid #fff7eb;
  background: linear-gradient(180deg, #f7a955 0%, #d96936 100%);
  color: #ffffff;
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.52),
    0 3px 0 #a64a20,
    0 5px 10px rgba(166, 74, 32, 0.24);
}

.office-hud__title-line {
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-hud__title {
  font-size: var(--app-text-lg);
  font-weight: 800;
  letter-spacing: 0.01em;
  color: var(--td-text-color-primary);
  line-height: 1.2;
}

/* 电梯楼层立体升降键（1F / 2F / 3F） */
.office-hud__elevator {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(186, 156, 120, 0.65);
  background: rgba(228, 212, 190, 0.72);
  box-shadow: inset 0 1.5px 3px rgba(86, 58, 32, 0.14);
}

.office-hud__floor-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 20px;
  min-width: 28px;
  padding: 0 7px;
  border: 0;
  border-radius: var(--app-radius-pill);
  background: transparent;
  color: #6b533b;
  font-family: inherit;
  font-size: var(--app-text-2xs);
  font-weight: 800;
  line-height: 1;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, background-color var(--app-motion-fast) ease;
}

.office-hud__floor-btn.is-active {
  background: linear-gradient(180deg, #f59e0b 0%, #d97706 100%);
  color: #ffffff;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.5),
    0 1.5px 0 #92400e;
}

.office-hud__subtitle {
  margin-top: 2px;
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.office-hud__crumbs {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-top: 2px;
}

.office-hud__crumb {
  padding: 0;
  border: none;
  background: none;
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: var(--td-brand-color);
  cursor: pointer;
}

.office-hud__crumb.is-current {
  color: var(--td-text-color-secondary);
  cursor: default;
}

.office-hud__crumb-sep {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.office-hud__chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
  padding-top: 7px;
  border-top: 1px dashed rgba(190, 162, 128, 0.55);
  max-width: 424px;
}

.office-hud__chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 27px;
  padding: 0 9px;
  border-radius: var(--app-radius-pill);
  border: 1.5px solid #d4bb9c;
  background: linear-gradient(180deg, #ffffff 0%, #f8efe2 100%);
  box-shadow:
    inset 0 1.5px 0 #ffffff,
    0 2.5px 0 #bfa382;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: #3a2a1b;
  line-height: 1;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

:root[theme-mode="dark"] .office-hud__chip {
  border-color: var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
  color: var(--td-text-color-primary);
}

.office-hud__chip:hover {
  border-color: var(--td-brand-color);
  transform: translateY(-1px);
}

.office-hud__chip.is-active {
  border-color: #1d4ed8;
  background: linear-gradient(180deg, #4f86f7 0%, var(--td-brand-color) 100%);
  color: var(--td-text-color-anti);
  box-shadow:
    inset 0 1.5px 0 rgba(255, 255, 255, 0.42),
    0 2.5px 0 #1e3a8a;
}

.office-hud__chip.is-active .office-hud__chip-count {
  background: rgba(255, 255, 255, 0.22);
  color: #ffffff;
}

.office-hud__chip.is-empty {
  color: var(--td-text-color-placeholder);
  border-style: dashed;
}

.office-hud__chip-dot {
  width: 9px;
  height: 9px;
  flex: none;
  border-radius: var(--app-radius-pill);
  border: 1.5px solid rgba(255, 255, 255, 0.92);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.2);
}

.office-hud__chip-count {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 16px;
  height: 16px;
  padding: 0 4px;
  border-radius: var(--app-radius-pill);
  background: rgba(186, 156, 120, 0.22);
  font-size: var(--app-text-2xs);
  font-weight: 800;
  color: #6f563d;
}

/* 模拟经营资源仪表槽（内凹羊皮底 + 珐琅宝石计数球） */
.office-hud__count {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  margin-top: 0;
  padding: 3px 10px 3px 4px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(188, 158, 122, 0.55);
  background: rgba(235, 221, 202, 0.65);
  box-shadow:
    inset 0 2px 3px rgba(86, 58, 32, 0.12),
    0 1px 0 rgba(255, 255, 255, 0.86);
  flex-shrink: 0;
}

:root[theme-mode="dark"] .office-hud__count {
  border-color: var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
}

.office-hud__count-num {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 26px;
  height: 24px;
  padding: 0 7px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #528bfa 0%, #2563eb 100%);
  box-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.5),
    0 2px 0 #1e40af;
  font-size: var(--app-text-sm);
  font-weight: 800;
  color: #ffffff;
  line-height: 1;
}

.office-hud__count-label {
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: #5b4631;
  white-space: nowrap;
}

:root[theme-mode="dark"] .office-hud__count-label {
  color: var(--td-text-color-secondary);
}

.office-hud__dept {
  margin-top: 8px;
  min-width: 200px;
}

.office-hud__pages {
  margin-top: 8px;
}

.office-hud__search {
  position: relative;
  width: 186px;
}

.office-hud__search :deep(.t-input) {
  height: 30px;
  border-radius: var(--app-radius-pill);
  border-color: #cbb08e;
  background: rgba(236, 223, 205, 0.62);
  box-shadow:
    inset 0 2px 4px rgba(86, 58, 32, 0.12),
    0 1px 0 rgba(255, 255, 255, 0.88);
}

:root[theme-mode="dark"] .office-hud__search :deep(.t-input) {
  border-color: var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: none;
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
  height: 28px;
  padding: 0 10px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(160, 148, 134, 0.35);
  background: rgba(236, 228, 216, 0.65);
  font-size: var(--app-text-2xs);
  font-weight: 800;
  color: var(--td-text-color-placeholder);
  white-space: nowrap;
}

.office-hud__stream::before {
  content: '';
  width: 7px;
  height: 7px;
  border-radius: var(--app-radius-pill);
  background: currentColor;
}

.office-hud__stream.is-live {
  border-color: rgba(16, 185, 129, 0.42);
  background: linear-gradient(180deg, #ecfdf5 0%, #d1fae5 100%);
  box-shadow:
    inset 0 1px 0 #ffffff,
    0 2px 0 rgba(16, 185, 129, 0.24);
  color: #047857;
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
  .office-hud__elevator,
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
