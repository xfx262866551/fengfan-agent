<template>
  <!--
    任务182/A93 + 任务186/A97：WebGL 不可用或初始化异常时的**无损降级**视图。
    与 3D 共用同一份 presence 快照：工位排布、状态色、待批示角标、姓名铭牌
    全部对齐，只是换成能稳跑在任意终端上的 DOM 布局。

    任务186 起支持两级：
      L1 园区总览 —— 按楼层分组的部门卡片（含 0 人空部门与总部专区、>24 人徽标）；
      L2 单部门   —— 4 列工位网格（原单房间视图）。
    两种模式的数据完全来自同一份 members / rooms，不会出现"3D 与 2D 数字不一致"。
  -->
  <div class="office-plan" role="list">
    <!-- L1 园区总览：部门卡片按楼层分组 -->
    <div v-if="isOverview" class="office-campus">
      <section v-for="floor in groupedFloors" :key="floor.floorNo" class="office-campus__floor">
        <h3 class="office-campus__floor-title">
          {{ t('officeCollaboration.campus.floorLabel', { floor: floor.floorNo }) }}
          <span class="office-campus__floor-meta">
            {{ t('officeCollaboration.campus.floorRooms', { count: floor.rooms.length }) }}
          </span>
        </h3>
        <div class="office-campus__rooms">
          <button
            v-for="room in floor.rooms"
            :key="room.tenantId"
            type="button"
            role="listitem"
            class="office-campus__room"
            :class="{ 'is-empty': room.isEmpty, 'is-hq': room.isHq }"
            :style="{ '--room-accent': room.zoneColor }"
            @click="emit('pick-room', room.tenantId)"
          >
            <span class="office-campus__sign">
              <span class="office-campus__sign-strip" aria-hidden="true"></span>
              <span class="office-campus__sign-name">{{ room.name }}</span>
              <span v-if="room.isHq" class="office-campus__hq">
                {{ t('officeCollaboration.campus.hqBadge') }}
              </span>
            </span>
            <span v-if="room.isEmpty" class="office-campus__empty">
              {{ t('officeCollaboration.campus.roomEmpty') }}
            </span>
            <span v-else class="office-campus__stats">
              <span class="office-campus__stat">
                {{ t('officeCollaboration.campus.roomTotal', { count: room.totalMembers }) }}
              </span>
              <span class="office-campus__stat">
                {{ t('officeCollaboration.campus.roomWorking', { count: room.workingMembers }) }}
              </span>
              <span v-if="room.aiSeatCount > 0" class="office-campus__stat is-ai">
                {{ t('officeCollaboration.campus.roomAI', { count: room.aiSeatCount }) }}
              </span>
            </span>
            <span v-if="room.overflow" class="office-campus__overflow">
              {{ t('officeCollaboration.campus.overflowBadge', { count: room.totalMembers }) }}
            </span>
            <!-- 概览小工位轮廓：给人「里面有座位」的直观感 -->
            <span class="office-campus__desks" aria-hidden="true">
              <span
                v-for="n in overviewDeskCount(room)"
                :key="n"
                class="office-campus__desk"
              ></span>
            </span>
          </button>
        </div>
      </section>
      <p v-if="!roomCount" class="office-plan__empty">
        {{ t('officeCollaboration.campus.emptyCampus') }}
      </p>
    </div>

    <!-- L2 单部门：原单房间工位网格 -->
    <div v-else class="office-plan__room">
      <!-- 后墙落地窗示意条：让 2D 版也保留"靠窗办公"的空间感 -->
      <div class="office-plan__window" aria-hidden="true">
        <span v-for="n in 6" :key="n" class="office-plan__window-pane"></span>
      </div>

      <div class="office-plan__grid">
        <button
          v-for="member in members"
          :key="member.user_id"
          type="button"
          role="listitem"
          class="office-plan__desk"
          :class="[
            `is-${statusTone(member)}`,
            {
              'is-selected': isSelected(member.user_id),
              'is-offline': member.online_state === 'offline',
              'is-ai-seat': (member.seat_kind ?? 'human') !== 'human',
            },
          ]"
          @click="onDeskClick(member.user_id)"
        >
          <!-- 显示器示意：状态下换底色，与 3D 屏幕同源；离线态熄屏 -->
          <span
            class="office-plan__monitor"
            :class="[
              `is-${statusTone(member)}`,
              member.online_state === 'offline' ? 'is-offline' : `is-saver-${screenSaver}`,
              { 'has-pending': member.pending_directive_count > 0 },
            ]"
          >
            <span class="office-plan__monitor-badge">{{ member.screen_badge }}</span>
            <span class="office-plan__monitor-topic">{{ member.topic_label }}</span>
            <span
              v-if="member.pending_directive_count > 0"
              class="office-plan__monitor-pending"
            >
              {{ member.pending_directive_count }}
            </span>
          </span>
          <span class="office-plan__desk-surface" aria-hidden="true"></span>
          <!-- 任务195/A106（8-DEF-5）：双行姓名 + Tooltip 完整显示，AI 徽标与岗位副标题分层不贴叠 -->
          <t-tooltip :content="nameplateTooltip(member)" placement="top">
            <span class="office-plan__nameplate">
              <span
                class="office-plan__dot"
                :class="member.online_state === 'offline' ? 'is-offline' : `is-${statusTone(member)}`"
              ></span>
              <span class="office-plan__meta">
                <span class="office-plan__name-row">
                  <span class="office-plan__name">{{ member.user_name }}</span>
                  <span v-if="(member.seat_kind ?? 'human') !== 'human'" class="office-plan__ai-badge">AI</span>
                </span>
                <span class="office-plan__dept">{{ member.job_title || member.dept_name }}</span>
              </span>
            </span>
          </t-tooltip>
          <span v-if="selectable" class="office-plan__check" :class="{ 'is-on': isSelected(member.user_id) }">
            <t-icon v-if="isSelected(member.user_id)" name="check" />
          </span>
        </button>
      </div>

      <p v-if="!members.length" class="office-plan__empty">
        {{ t('officeCollaboration.plan.empty') }}
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import type { OfficePresenceItem } from '@/api/officeCollaboration'
import { statusTone } from '@/components/office3d/officeSceneModel'
import {
  CAMPUS_OVERVIEW_SLOTS,
  type CampusFloorPlan,
  type CampusRoom,
  type CampusViewMode,
} from '@/components/office3d/officeCampusModel'

const props = defineProps<{
  members: OfficePresenceItem[]
  screenSaver: 'fun' | 'business'
  selectedIds: string[]
  selectable: boolean
  /** 任务186/A97：L1 园区总览 / L2 单部门。 */
  campusView?: CampusViewMode
  /** 当前楼层（L1）。 */
  activeFloor?: number
  /** 全部楼层（L1 楼层分组用）。 */
  floors?: number[]
  /** 当前楼层房间（L2/兼容旧调用；多楼层请用 roomsByFloor）。 */
  rooms?: CampusRoom[]
  /**
   * 任务186/187 复核返工 P1-5③：全楼层房间映射（`floorNo → 该层房间`）。
   *
   * 缺陷原貌：2D 只拿 `campusPlanForFloor(zones, activeFloor)` 的单层房间，
   * 再按楼层过滤，导致非当前楼层永远显示「0 个房间」。
   * 传了本 prop 时以它为准；未传时退化为「只展示当前楼层」（与楼层切换器对齐，
   * 不再渲染出一排空楼层）。
   */
  roomsByFloor?: Record<number, CampusRoom[]>
}>()

const emit = defineEmits<{
  (e: 'pick', userId: string): void
  (e: 'pick-room', tenantId: number): void
}>()

const { t } = useI18n()

const isOverview = computed(() => props.campusView === 'overview')

/**
 * 按楼层分组的房间（任务186/187 复核返工 P1-5③）。
 *
 * 三种数据形态：
 *   1. 有 `roomsByFloor`（正常路径，视图传全楼层映射）→ 每层取自己的房间；
 *   2. 没有映射但有当前楼层 → 只展示当前楼层一层（与 HUD 楼层切换器对齐，
 *      绝不会出现「2F：0 个房间」这种空壳）；
 *   3. 什么都没有 → 空列表（模板显示"园区暂无部门"）。
 */
const groupedFloors = computed<CampusFloorPlan[]>(() => {
  const byFloor = props.roomsByFloor
  if (byFloor && Object.keys(byFloor).length) {
    const floors = props.floors ?? []
    const list = floors.length
      ? floors
      : Object.keys(byFloor)
          .map((key) => Number(key))
          .sort((a, b) => a - b)
    return list.map((floorNo) => ({
      floorNo,
      floors: list,
      rooms: byFloor[floorNo] ?? [],
    }))
  }
  const current = props.rooms ?? []
  const currentFloor = props.activeFloor ?? 1
  if (!current.length) return []
  return [{ floorNo: currentFloor, floors: [currentFloor], rooms: current }]
})

function isSelected(userId: string): boolean {
  return props.selectedIds.includes(userId)
}

/** 总览下的房间总数（空态判断用；多楼层时是所有楼层之和）。 */
const roomCount = computed(() =>
  groupedFloors.value.reduce((sum, floor) => sum + floor.rooms.length, 0),
)

function onDeskClick(userId: string) {
  emit('pick', userId)
}

/** 铭牌悬停完整提示（满足 8-DEF-5 长 AI 名称完整可读）。 */
function nameplateTooltip(member: OfficePresenceItem): string {
  const subtitle = member.job_title || member.dept_name
  return subtitle ? `${member.user_name} · ${subtitle}` : member.user_name
}

/** 概览卡片里画几个桌面轮廓：有人就按人数（上限），空部门只画 2 个虚线位。 */
function overviewDeskCount(room: CampusRoom): number {
  if (room.isEmpty) return 2
  return Math.min(CAMPUS_OVERVIEW_SLOTS, Math.max(2, Math.round(room.totalMembers / 2)))
}
</script>

<style scoped>
.office-plan {
  position: absolute;
  inset: 0;
  /* 任务190/A101（8-DEF-1）：2D 视图在 6 档栈里位于画布之上、HUD 之下。
     显式声明这一档，堆叠顺序就不再依赖 DOM 插入顺序。 */
  z-index: var(--office-z-alt-view, 10);
  display: flex;
  align-items: center;
  justify-content: center;
  /* 顶部留 132px 避开 HUD，底部留 104px 避开悬浮底部对话栏。 */
  padding: 132px 32px 104px;
  overflow: auto;
  background: var(--app-office-floor-bg);
}

.office-campus {
  width: min(1180px, 100%);
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.office-campus__floor-title {
  display: flex;
  align-items: baseline;
  gap: 10px;
  margin: 0 0 10px;
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.office-campus__floor-meta {
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--td-text-color-placeholder);
}

.office-campus__rooms {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

.office-campus__room {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px 16px 16px;
  min-height: 148px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--td-component-stroke);
  background: color-mix(in srgb, var(--room-accent) 16%, var(--td-bg-color-container));
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--td-text-color-primary) 5%, transparent);
  text-align: left;
  cursor: pointer;
  font: inherit;
}

.office-campus__room:hover {
  border-color: var(--room-accent);
}

.office-campus__room:focus-visible {
  outline: 2px solid var(--td-brand-color);
  outline-offset: 3px;
}

.office-campus__room.is-empty {
  background: color-mix(in srgb, var(--td-bg-color-container) 90%, #cfd6dc);
  border-style: dashed;
}

.office-campus__sign {
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-campus__sign-strip {
  width: 5px;
  height: 20px;
  flex: none;
  border-radius: var(--app-radius-pill);
  background: var(--room-accent);
}

.office-campus__sign-name {
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-campus__hq {
  padding: 1px 7px;
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, var(--td-brand-color) 14%, transparent);
  color: var(--td-brand-color);
  font-size: var(--app-text-2xs);
  font-weight: 600;
}

.office-campus__stats {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.office-campus__stat {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.office-campus__stat.is-ai {
  color: #38bdf8;
  font-weight: 600;
}

.office-campus__empty {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.office-campus__overflow {
  position: absolute;
  top: 12px;
  right: 12px;
  padding: 1px 8px;
  border-radius: var(--app-radius-pill);
  background: var(--room-accent);
  color: #ffffff;
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-campus__desks {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin-top: auto;
}

.office-campus__desk {
  width: 22px;
  height: 10px;
  border-radius: var(--app-radius-xs);
  background: color-mix(in srgb, var(--room-accent) 55%, #ffffff);
}

.office-campus__room.is-empty .office-campus__desk {
  background: transparent;
  border: 1px dashed color-mix(in srgb, var(--td-text-color-primary) 22%, transparent);
}

.office-plan__room {
  position: relative;
  width: min(1080px, 100%);
  padding: 56px 36px 36px;
  border-radius: var(--app-radius-xl);
  background: #d8cec1;
  box-shadow: inset 0 0 0 1px color-mix(in srgb, #5a3825 10%, transparent);
}

.office-plan__window {
  position: absolute;
  top: 12px;
  left: 40px;
  right: 40px;
  display: flex;
  gap: 6px;
  height: 28px;
}

.office-plan__window-pane {
  flex: 1;
  border-radius: var(--app-radius-sm) var(--app-radius-sm) 0 0;
  background: linear-gradient(180deg, #dcecf6, #c3dbea);
  box-shadow: inset 0 -1px 0 rgba(255, 255, 255, 0.7);
}

.office-plan__grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 22px 20px;
}

.office-plan__desk {
  box-sizing: border-box;
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
  padding: var(--app-space-2);
  border: none;
  border-radius: var(--app-radius-lg);
  background: color-mix(in srgb, #fffaf4 42%, transparent);
  cursor: pointer;
  font: inherit;
  transition: transform var(--app-motion-fast) ease, background var(--app-motion-fast) ease;
}

.office-plan__desk:hover {
  transform: translateY(-2px);
  background: color-mix(in srgb, #fffaf4 68%, transparent);
}

.office-plan__desk:focus-visible {
  outline: 2px solid var(--td-brand-color);
  outline-offset: 4px;
  border-radius: var(--app-radius-md);
}

.office-plan__monitor {
  box-sizing: border-box;
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 4px;
  width: 100%;
  min-height: 76px;
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  background: linear-gradient(160deg, #13476f, #0b2b46);
  border: 2px solid #2a3138;
  color: #f2f6fa;
  text-align: left;
  overflow: hidden;
}

.office-plan__monitor.has-pending {
  padding-right: 36px;
}

.office-plan__monitor.is-approval,
.office-plan__monitor.is-pending_directive {
  background: linear-gradient(160deg, #13476f, #2a2b5e);
}

.office-plan__monitor.is-blocked {
  background: linear-gradient(160deg, #4a1a26, #2a0f18);
}

.office-plan__monitor.is-idle {
  color: #d6e4ef;
}

.office-plan__monitor.is-idle.is-saver-business {
  background: linear-gradient(160deg, #101a26, #070d14);
}

.office-plan__monitor.is-idle.is-saver-fun {
  background: linear-gradient(160deg, #1d3557, #152a44);
}

/* 任务187/A98：离线员工熄屏微光（与在线 idle 的亮屏屏保明确区分） */
.office-plan__monitor.is-offline {
  background: linear-gradient(160deg, #171b1f, #0b0e11);
  color: #8f9aa4;
  border-color: #2a2f35;
}

.office-plan__monitor-badge {
  font-size: var(--app-text-md);
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-plan__monitor-topic {
  font-size: var(--app-text-2xs);
  color: color-mix(in srgb, #dbe9f3 82%, transparent);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-plan__monitor-pending {
  position: absolute;
  top: 4px;
  right: 4px;
  min-width: 18px;
  padding: 0 5px;
  border-radius: var(--app-radius-pill);
  background: var(--td-warning-color);
  color: #241703;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  text-align: center;
  line-height: 18px;
}

.office-plan__desk-surface {
  width: 94%;
  height: 12px;
  border-radius: var(--app-radius-xs);
  background: linear-gradient(180deg, #e7d5be, #d4bc9e);
  box-shadow: 0 3px 0 color-mix(in srgb, #5a3825 14%, transparent);
}

.office-plan__nameplate {
  box-sizing: border-box;
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-2);
  width: 100%;
  padding: var(--app-space-2) 10px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  text-align: left;
  box-shadow: 0 2px 10px color-mix(in srgb, var(--td-text-color-primary) 8%, transparent);
}

.office-plan__dot {
  width: 8px;
  height: 8px;
  margin-top: 5px;
  flex: none;
  border-radius: var(--app-radius-pill);
  background: var(--td-text-color-placeholder);
}

.office-plan__meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1 1 auto;
}

.office-plan__name-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 6px;
  min-width: 0;
}

.office-plan__ai-badge {
  flex: none;
  padding: 1px 6px;
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, #38bdf8 20%, transparent);
  color: #0369a1;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  line-height: 1.4;
}

.office-plan__dot.is-working {
  background: var(--td-success-color);
}

.office-plan__dot.is-approval,
.office-plan__dot.is-pending_directive {
  background: var(--td-warning-color);
}

.office-plan__dot.is-blocked {
  background: var(--td-error-color);
}

/* 任务187/A98：AI 工位卡片冰蓝描边（与 3D 全息底座同一语义） */
.office-plan__desk.is-ai-seat .office-plan__nameplate {
  box-shadow: 0 0 0 2px color-mix(in srgb, #38bdf8 55%, transparent);
}

/* 任务187/A98：离线圆点浅灰 */
.office-plan__dot.is-offline {
  background: var(--td-text-color-placeholder);
}

.office-plan__desk.is-offline .office-plan__name {
  color: var(--td-text-color-secondary);
}

.office-plan__name {
  font-size: var(--app-text-sm);
  font-weight: 600;
  line-height: 1.35;
  color: var(--td-text-color-primary);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-word;
}

.office-plan__dept {
  font-size: var(--app-text-2xs);
  line-height: 1.35;
  color: var(--td-text-color-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-plan__desk.is-selected .office-plan__monitor {
  box-shadow: 0 0 0 3px var(--td-brand-color);
}

/* 勾选钮置于左上角，与显示器右上角的橙色待确认角标左右分离零重叠 */
.office-plan__check {
  position: absolute;
  top: 4px;
  left: 4px;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  color: transparent;
  box-shadow: 0 1px 4px color-mix(in srgb, var(--td-text-color-primary) 16%, transparent);
}

.office-plan__check.is-on {
  border-color: var(--td-brand-color);
  background: var(--td-brand-color);
  color: #ffffff;
}

.office-plan__empty {
  margin: 40px 0 0;
  text-align: center;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

@media (max-width: 1280px) {
  .office-plan {
    padding: 124px 20px 96px;
  }

  .office-campus__rooms {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .office-plan__room {
    padding: 48px 24px 24px;
  }

  .office-plan__grid {
    gap: 16px 14px;
  }

  .office-plan__monitor {
    min-height: 64px;
    padding: 8px 10px;
  }
}
</style>
