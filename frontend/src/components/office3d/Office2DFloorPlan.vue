<template>
  <!--
    模拟经营游戏风 2D 建筑测绘蓝图视图（Office2DFloorPlan）。
    与 3D 沙盘 100% 同源快照：完整呈现多楼层翼楼、差异化房间地砖主题、门洞弧线、
    共享前厅水吧连廊、微缩桌椅工位、AI 全息工位与离线熄屏语义。
  -->
  <div class="office-plan" :class="{ 'is-night': night }" role="list">
    <!-- L1 园区总览：双点式多楼层建筑平面沙盘 -->
    <div v-if="isOverview" class="office-campus">
      <section v-for="floor in groupedFloors" :key="floor.floorNo" class="office-campus__floor">
        <header class="office-campus__board-head">
          <div class="office-campus__floor-badge">
            <span class="office-campus__floor-emblem">{{ floor.floorNo }}F</span>
            <h3 class="office-campus__floor-title">
              {{ t('officeCollaboration.campus.floorLabel', { floor: floor.floorNo }) }}
              <span class="office-campus__floor-meta">
                {{ t('officeCollaboration.campus.floorRooms', { count: floor.rooms.length }) }}
              </span>
            </h3>
          </div>
          <div class="office-campus__compass" aria-hidden="true">
            <span>{{ ui.floorPlan.compassTitle }}</span>
          </div>
        </header>

        <div class="office-campus__rooms">
          <button
            v-for="room in floor.rooms"
            :key="room.tenantId"
            type="button"
            role="listitem"
            class="office-campus__room"
            :class="[
              `is-style-${room.zoneStyle}`,
              { 'is-empty': room.isEmpty, 'is-hq': room.isHq },
            ]"
            :style="{ '--room-accent': room.zoneColor }"
            @click="emit('pick-room', room.tenantId)"
          >
            <span class="office-campus__sign">
              <span class="office-campus__sign-crest" aria-hidden="true">
                {{ (room.name || ui.floorPlan.deptFallbackInitial).slice(0, 1) }}
              </span>
              <span class="office-campus__sign-main">
                <span class="office-campus__sign-row">
                  <span class="office-campus__sign-name">{{ room.name }}</span>
                  <span v-if="room.isHq" class="office-campus__hq">
                    {{ t('officeCollaboration.campus.hqBadge') }}
                  </span>
                </span>
                <span class="office-campus__style-tag">{{ styleLabelOf(room.zoneStyle) }}</span>
              </span>
            </span>

            <span v-if="room.isEmpty" class="office-campus__empty">
              {{ t('officeCollaboration.campus.roomEmpty') }}
            </span>
            <span v-else class="office-campus__stats">
              <span class="office-campus__stat">
                {{ t('officeCollaboration.campus.roomTotal', { count: room.totalMembers }) }}
              </span>
              <span class="office-campus__stat is-working">
                {{ t('officeCollaboration.campus.roomWorking', { count: room.workingMembers }) }}
              </span>
              <span v-if="room.aiSeatCount > 0" class="office-campus__stat is-ai">
                {{ t('officeCollaboration.campus.roomAI', { count: room.aiSeatCount }) }}
              </span>
            </span>

            <span v-if="room.overflow" class="office-campus__overflow">
              {{ t('officeCollaboration.campus.overflowBadge', { count: room.totalMembers }) }}
            </span>

            <!-- 微缩俯视工位组（桌面 + 显示器亮边 + 转椅圆垫） -->
            <span class="office-campus__desks" aria-hidden="true">
              <span
                v-for="n in overviewDeskCount(room)"
                :key="n"
                class="office-campus__desk-pod"
                :class="{ 'is-lit': !room.isEmpty && n <= room.workingMembers }"
              >
                <span class="office-campus__pod-screen"></span>
                <span class="office-campus__pod-table"></span>
                <span class="office-campus__pod-chair"></span>
              </span>
            </span>

            <!-- 建筑平面图经典门洞开启弧线示意 -->
            <span class="office-campus__doorway" aria-hidden="true"></span>
          </button>
        </div>

        <!-- 连通前厅与公共连廊区 -->
        <footer class="office-campus__atrium" aria-hidden="true">
          <span>{{ ui.floorPlan.loungeZone }}</span>
          <span>{{ ui.floorPlan.receptionCorridor }}</span>
          <span>{{ ui.floorPlan.teaCorner }}</span>
          <span>{{ ui.floorPlan.atriumWater }}</span>
        </footer>
      </section>

      <p v-if="!roomCount" class="office-plan__empty">
        {{ t('officeCollaboration.campus.emptyCampus') }}
      </p>
    </div>

    <!-- L2 单部门：游戏微缩室内俯视工位沙盘 -->
    <div v-else class="office-plan__room">
      <div class="office-plan__window-bar" aria-hidden="true">
        <span class="office-plan__corner-plant"></span>
        <div class="office-plan__window">
          <span v-for="n in 6" :key="n" class="office-plan__window-pane"></span>
        </div>
        <span class="office-plan__corner-plant"></span>
      </div>

      <div class="office-plan__amenities" aria-hidden="true">
        <span class="office-plan__amenity">{{ ui.floorPlan.amenityDiscussion }}</span>
        <span class="office-plan__amenity">{{ ui.floorPlan.amenityWhiteboard }}</span>
        <span class="office-plan__amenity">{{ ui.floorPlan.amenityPantry }}</span>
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
          <!-- 显示器看板：在线态亮屏，离线态熄屏微光 -->
          <span
            class="office-plan__monitor"
            :class="[
              `is-${statusTone(member)}`,
              member.online_state === 'offline' ? 'is-offline' : `is-saver-${screenSaver}`,
              { 'has-pending': member.pending_directive_count > 0 },
            ]"
          >
            <span class="office-plan__monitor-cam" aria-hidden="true"></span>
            <span class="office-plan__monitor-badge">{{ member.screen_badge }}</span>
            <span class="office-plan__monitor-topic">{{ member.topic_label || ui.floorPlan.standbyTopic }}</span>
            <span
              v-if="member.pending_directive_count > 0"
              class="office-plan__monitor-pending"
            >
              {{ member.pending_directive_count }}
            </span>
          </span>

          <!-- 原木桌面 + 键鼠点缀 -->
          <span class="office-plan__desk-surface" aria-hidden="true">
            <span class="office-plan__kbd"></span>
            <span class="office-plan__mouse"></span>
          </span>

          <!-- 立体珐琅角色铭牌 -->
          <t-tooltip :content="nameplateTooltip(member)" placement="top">
            <span class="office-plan__nameplate">
              <span
                class="office-plan__avatar-orb"
                :class="{ 'is-ai': (member.seat_kind ?? 'human') !== 'human' }"
                aria-hidden="true"
              >
                <t-icon
                  :name="(member.seat_kind ?? 'human') !== 'human' ? 'robot' : 'smile'"
                  size="14px"
                />
                <span
                  v-if="attentionLabel(member)"
                  class="office-plan__dot"
                  :class="`is-${statusTone(member)}`"
                  :title="attentionLabel(member)"
                ></span>
              </span>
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
import { getOfficeUiCopy } from '@/i18n/officeUiCopy'

import type { OfficePresenceItem } from '@/api/officeCollaboration'
import { attentionLabel, statusTone } from '@/components/office3d/officeSceneModel'
import {
  CAMPUS_OVERVIEW_SLOTS,
  type CampusFloorPlan,
  type CampusRoom,
  type CampusViewMode,
  type CampusZoneStyle,
} from '@/components/office3d/officeCampusModel'

const props = defineProps<{
  night?: boolean
  members: OfficePresenceItem[]
  screenSaver: 'fun' | 'business'
  selectedIds: string[]
  selectable: boolean
  campusView?: CampusViewMode
  activeFloor?: number
  floors?: number[]
  rooms?: CampusRoom[]
  roomsByFloor?: Record<number, CampusRoom[]>
}>()

const emit = defineEmits<{
  (e: 'pick', userId: string): void
  (e: 'pick-room', tenantId: number): void
}>()

const { t, locale } = useI18n()
const ui = computed(() => getOfficeUiCopy(locale.value))

const isOverview = computed(() => props.campusView === 'overview')

function styleLabelOf(style: CampusZoneStyle): string {
  return ui.value.floorPlan.styles[style] || ui.value.floorPlan.defaultStyle
}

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

const roomCount = computed(() =>
  groupedFloors.value.reduce((sum, floor) => sum + floor.rooms.length, 0),
)

function onDeskClick(userId: string) {
  emit('pick', userId)
}

function nameplateTooltip(member: OfficePresenceItem): string {
  const subtitle = member.job_title || member.dept_name
  return subtitle ? `${member.user_name} · ${subtitle}` : member.user_name
}

function overviewDeskCount(room: CampusRoom): number {
  const cap = typeof room.capacity === 'number' && room.capacity > 0 ? room.capacity : 0
  if (cap > 0) {
    return Math.min(24, Math.max(4, Math.max(cap, room.totalMembers)))
  }
  if (room.isEmpty) return 4
  return Math.min(CAMPUS_OVERVIEW_SLOTS, Math.max(4, room.totalMembers + 2))
}
</script>

<style scoped>
.office-plan {
  position: absolute;
  inset: 0;
  z-index: var(--office-z-alt-view, 10);
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding: 24px 28px 36px;
  overflow: auto;
  background-color: #ebe3d6;
  /* 4A 建筑测绘双尺度坐标网格（16px 细格 + 80px 主轴线） */
  background-image:
    linear-gradient(rgba(138, 108, 76, 0.11) 1px, transparent 1px),
    linear-gradient(90deg, rgba(138, 108, 76, 0.11) 1px, transparent 1px),
    linear-gradient(rgba(138, 108, 76, 0.045) 1px, transparent 1px),
    linear-gradient(90deg, rgba(138, 108, 76, 0.045) 1px, transparent 1px);
  background-size: 80px 80px, 80px 80px, 16px 16px, 16px 16px;
}

.office-campus {
  width: min(1220px, 100%);
  display: flex;
  flex-direction: column;
  gap: 22px;
  margin: auto 0;
}

.office-campus__floor {
  padding: 18px 20px 14px;
  border-radius: var(--app-radius-xl);
  border: 2px solid #cbb08e;
  background: linear-gradient(180deg, #fffdf8 0%, #f5ebdc 100%);
  box-shadow:
    inset 0 2px 0 #ffffff,
    0 5px 0 #baa07e,
    0 18px 36px rgba(58, 38, 18, 0.14);
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.office-campus__board-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-bottom: 10px;
  border-bottom: 1.5px dashed #dcc8ae;
}

.office-campus__floor-badge {
  display: flex;
  align-items: center;
  gap: 10px;
}

.office-campus__floor-emblem {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 38px;
  height: 30px;
  padding: 0 10px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #f6bd60 0%, #d97724 100%);
  box-shadow: inset 0 1.5px 0 rgba(255, 255, 255, 0.55), 0 2px 0 #a85512;
  color: #ffffff;
  font-size: var(--app-text-sm);
  font-weight: 800;
}

.office-campus__floor-title {
  display: flex;
  align-items: baseline;
  gap: 8px;
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 800;
  color: var(--td-text-color-primary);
}

.office-campus__floor-meta {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.office-campus__compass {
  padding: 4px 12px;
  border-radius: var(--app-radius-pill);
  border: 1px solid #dfd0bc;
  background: #faf3e8;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  color: #7c644b;
}

.office-campus__rooms {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
}

.office-campus__room {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px 16px 20px;
  min-height: 178px;
  border-radius: var(--app-radius-xl);
  border: 3px solid color-mix(in srgb, var(--room-accent) 72%, #8c7358);
  background-color: color-mix(in srgb, var(--room-accent) 12%, #fffcf6);
  box-shadow:
    inset 0 2px 0 rgba(255, 255, 255, 0.9),
    0 4px 0 color-mix(in srgb, var(--room-accent) 42%, #bca386),
    0 8px 18px rgba(58, 38, 18, 0.08);
  text-align: left;
  cursor: pointer;
  font: inherit;
  transition: transform var(--app-motion-instant) ease, box-shadow var(--app-motion-fast) ease;
}

.office-campus__room.is-style-executive_oak {
  /* 人字拼胡桃木地板双向木纹 */
  background-image:
    repeating-linear-gradient(
      45deg,
      rgba(168, 118, 66, 0.09) 0px,
      rgba(168, 118, 66, 0.09) 6px,
      transparent 6px,
      transparent 14px
    ),
    repeating-linear-gradient(
      -45deg,
      rgba(132, 92, 52, 0.055) 0px,
      rgba(132, 92, 52, 0.055) 6px,
      transparent 6px,
      transparent 14px
    );
}

.office-campus__room.is-style-tech_lab {
  /* 精密工程双尺度蓝图网格 */
  background-image:
    linear-gradient(rgba(56, 130, 246, 0.11) 1px, transparent 1px),
    linear-gradient(90deg, rgba(56, 130, 246, 0.11) 1px, transparent 1px),
    linear-gradient(rgba(56, 189, 248, 0.045) 1px, transparent 1px),
    linear-gradient(90deg, rgba(56, 189, 248, 0.045) 1px, transparent 1px);
  background-size: 48px 48px, 48px 48px, 12px 12px, 12px 12px;
}

.office-campus__room.is-style-creative_terrazzo {
  /* 多色意大利水磨石骨料斑点纹理 */
  background-image:
    radial-gradient(rgba(212, 168, 96, 0.24) 1.6px, transparent 1.6px),
    radial-gradient(rgba(110, 122, 138, 0.18) 1.3px, transparent 1.3px),
    radial-gradient(rgba(205, 114, 88, 0.16) 1.4px, transparent 1.4px);
  background-size: 22px 22px, 17px 17px, 29px 29px;
  background-position: 0 0, 7px 9px, 13px 4px;
}

.office-campus__room.is-style-media_studio {
  background-image:
    radial-gradient(circle at 82% 22%, rgba(251, 146, 60, 0.16), transparent 46%),
    repeating-linear-gradient(90deg, rgba(71, 85, 105, 0.06) 0px, rgba(71, 85, 105, 0.06) 3px, transparent 3px, transparent 12px);
}

.office-campus__room.is-style-finance_vault {
  background-image:
    linear-gradient(rgba(22, 101, 52, 0.08) 1px, transparent 1px),
    linear-gradient(90deg, rgba(180, 136, 52, 0.08) 1px, transparent 1px);
  background-size: 28px 28px;
}

.office-campus__room.is-style-ops_command {
  background-image:
    radial-gradient(circle at 50% 24%, rgba(14, 165, 233, 0.15), transparent 52%),
    linear-gradient(rgba(14, 165, 233, 0.09) 1px, transparent 1px),
    linear-gradient(90deg, rgba(14, 165, 233, 0.09) 1px, transparent 1px);
  background-size: 100% 100%, 24px 24px, 24px 24px;
}

.office-campus__room.is-style-product_atelier {
  background-image:
    repeating-linear-gradient(0deg, rgba(217, 119, 6, 0.07) 0px, rgba(217, 119, 6, 0.07) 8px, transparent 8px, transparent 20px);
}

.office-campus__room.is-style-hr_bookcafe {
  background-image:
    radial-gradient(rgba(110, 158, 128, 0.18) 1.5px, transparent 1.5px),
    repeating-linear-gradient(90deg, rgba(180, 130, 86, 0.06) 0px, rgba(180, 130, 86, 0.06) 4px, transparent 4px, transparent 14px);
  background-size: 20px 20px, 100% 100%;
}

.office-campus__room.is-style-ops_carpet {
  /* 设计师羊毛编织地毯十字微纹 */
  background-image:
    repeating-linear-gradient(
      0deg,
      rgba(120, 108, 92, 0.055) 0px,
      rgba(120, 108, 92, 0.055) 2px,
      transparent 2px,
      transparent 6px
    ),
    repeating-linear-gradient(
      90deg,
      rgba(120, 108, 92, 0.055) 0px,
      rgba(120, 108, 92, 0.055) 2px,
      transparent 2px,
      transparent 6px
    );
}

.office-campus__room:hover {
  transform: translateY(-2px);
}

.office-campus__room.is-empty {
  background-color: #f4efe8;
  border-style: dashed;
}

.office-campus__sign {
  display: flex;
  align-items: center;
  gap: 10px;
}

.office-campus__sign-crest {
  flex: none;
  width: 34px;
  height: 34px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--app-radius-lg);
  background: var(--room-accent);
  color: #ffffff;
  font-size: var(--app-text-base);
  font-weight: 800;
  box-shadow: inset 0 1.5px 1px rgba(255, 255, 255, 0.5), 0 2px 0 rgba(0, 0, 0, 0.16);
}

.office-campus__sign-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.office-campus__sign-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.office-campus__sign-name {
  font-size: var(--app-text-base);
  font-weight: 800;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-campus__style-tag {
  font-size: var(--app-text-2xs);
  font-weight: 600;
  color: #7c654d;
}

.office-campus__hq {
  flex: none;
  padding: 1px 7px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #f6bd60 0%, #e07a3c 100%);
  color: #ffffff;
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-campus__stats {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.office-campus__stat {
  padding: 2px 8px;
  border-radius: var(--app-radius-pill);
  background: rgba(255, 255, 255, 0.82);
  border: 1px solid rgba(180, 155, 126, 0.35);
  font-size: var(--app-text-2xs);
  font-weight: 700;
  color: var(--td-text-color-secondary);
}

.office-campus__stat.is-working {
  color: var(--td-success-color);
}

.office-campus__stat.is-ai {
  color: #0284c7;
}

.office-campus__empty {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.office-campus__overflow {
  position: absolute;
  top: 12px;
  right: 12px;
  padding: 2px 8px;
  border-radius: var(--app-radius-pill);
  background: var(--room-accent);
  color: #ffffff;
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-campus__desks {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 8px;
  margin-top: auto;
  padding: 8px 10px;
  border-radius: var(--app-radius-md);
  background: color-mix(in srgb, var(--room-accent) 18%, rgba(255, 255, 255, 0.65));
}

.office-campus__desk-pod {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
}

.office-campus__pod-screen {
  width: 18px;
  height: 4px;
  border-radius: var(--app-radius-xs);
  background: #475569;
}

.office-campus__desk-pod.is-lit .office-campus__pod-screen {
  background: #10b981;
  box-shadow: 0 0 6px rgba(16, 185, 129, 0.6);
}

.office-campus__pod-table {
  width: 28px;
  height: 11px;
  border-radius: var(--app-radius-xs);
  background: #dfb888;
  border: 1px solid #bc9364;
}

.office-campus__pod-chair {
  width: 10px;
  height: 6px;
  border-radius: var(--app-radius-pill);
  background: var(--room-accent);
}

.office-campus__room.is-empty .office-campus__pod-table,
.office-campus__room.is-empty .office-campus__pod-chair {
  background: transparent;
  border: 1px dashed #b8ada0;
}

.office-campus__doorway {
  position: absolute;
  bottom: -4px;
  left: 50%;
  transform: translateX(-50%);
  width: 48px;
  height: 7px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(90deg, #c9a662 0%, #e7cc90 50%, #c9a662 100%);
  border: 1px solid #9e7c3e;
  box-shadow: 0 2px 6px rgba(58, 38, 18, 0.18);
}

/* 建筑平面图四分之一圆门扇开启弧线 */
.office-campus__doorway::after {
  content: '';
  position: absolute;
  bottom: 5px;
  left: 4px;
  width: 24px;
  height: 24px;
  border-top: 1.5px dashed rgba(164, 128, 72, 0.62);
  border-right: 1.5px dashed rgba(164, 128, 72, 0.62);
  border-top-right-radius: 100%;
  pointer-events: none;
}

.office-campus__atrium {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-around;
  gap: 10px;
  padding: 8px 14px;
  border-radius: var(--app-radius-lg);
  border: 1px dashed #cdb494;
  background: linear-gradient(90deg, #f8efe2 0%, #fffaf1 50%, #f8efe2 100%);
  font-size: var(--app-text-2xs);
  font-weight: 700;
  color: #7c6248;
}

/* ---------------- L2 单部门微缩建筑平面图 ---------------- */
.office-plan__room {
  position: relative;
  width: min(1120px, 100%);
  margin: auto 0;
  padding: 20px 28px 28px;
  border-radius: var(--app-radius-xl);
  border: 2.5px solid #c6ab88;
  background-color: #f4ece0;
  background-image:
    repeating-linear-gradient(
      45deg,
      rgba(164, 118, 72, 0.055) 0px,
      rgba(164, 118, 72, 0.055) 10px,
      transparent 10px,
      transparent 20px
    ),
    radial-gradient(circle at 50% 45%, rgba(255, 252, 246, 0.72) 0%, rgba(232, 218, 198, 0.78) 100%);
  box-shadow:
    inset 0 2px 0 #ffffff,
    0 6px 0 #b0936f,
    0 18px 40px rgba(58, 38, 18, 0.16);
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.office-plan__window-bar {
  display: flex;
  align-items: center;
  gap: 12px;
}

.office-plan__corner-plant {
  font-size: var(--app-text-xl);
}

.office-plan__window {
  flex: 1;
  display: flex;
  gap: 8px;
  height: 22px;
}

.office-plan__window-pane {
  flex: 1;
  border-radius: var(--app-radius-xs);
  border: 2px solid #2b3444;
  background: linear-gradient(160deg, #dbeefe 0%, #a9d6f2 55%, #cfe7f7 100%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.85);
}

.office-plan__amenities {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 12px;
  border-radius: var(--app-radius-pill);
  background: rgba(255, 252, 246, 0.78);
  border: 1px dashed #d3be9f;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  color: #7a6248;
}

.office-plan__grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 18px;
}

.office-plan__desk {
  box-sizing: border-box;
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 10px;
  border: 1.5px solid #dfceb7;
  border-radius: var(--app-radius-xl);
  background: linear-gradient(180deg, #fffdf9 0%, #f6ede0 100%);
  box-shadow:
    inset 0 1.5px 0 #ffffff,
    0 3px 0 #d5c1a7,
    0 8px 16px rgba(68, 46, 24, 0.08);
  cursor: pointer;
  font: inherit;
  transition: transform var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;
}

.office-plan__desk:hover {
  transform: translateY(-2px);
  border-color: var(--td-brand-color);
}

.office-plan__monitor {
  box-sizing: border-box;
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 3px;
  width: 100%;
  min-height: 70px;
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  background: linear-gradient(160deg, #164e78, #0c2e4a);
  border: 2.5px solid #2b3542;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.18);
  color: #f2f6fa;
  text-align: left;
  overflow: hidden;
}

.office-plan__monitor-cam {
  position: absolute;
  top: 3px;
  left: 50%;
  transform: translateX(-50%);
  width: 5px;
  height: 5px;
  border-radius: var(--app-radius-pill);
  background: rgba(255, 255, 255, 0.35);
}

.office-plan__monitor.has-pending {
  padding-right: 34px;
}

.office-plan__monitor.is-approval,
.office-plan__monitor.is-pending_directive {
  background: linear-gradient(160deg, #1e4b7a, #3b2d68);
}

.office-plan__monitor.is-blocked {
  background: linear-gradient(160deg, #5c1f2e, #33101b);
}

.office-plan__monitor.is-idle.is-saver-business {
  background: linear-gradient(160deg, #182536, #0d1622);
}

.office-plan__monitor.is-idle.is-saver-fun {
  background: linear-gradient(160deg, #1d3c63, #152c4a);
}

.office-plan__monitor.is-offline {
  background: linear-gradient(160deg, #1e2329, #111519);
  color: #94a3b8;
  border-color: #333942;
}

.office-plan__monitor-badge {
  font-size: var(--app-text-sm);
  font-weight: 700;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-plan__monitor-topic {
  font-size: var(--app-text-2xs);
  color: rgba(226, 238, 248, 0.84);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-plan__monitor-pending {
  position: absolute;
  top: 5px;
  right: 5px;
  min-width: 18px;
  padding: 0 5px;
  border-radius: var(--app-radius-pill);
  background: var(--td-warning-color);
  color: #241703;
  font-size: var(--app-text-2xs);
  font-weight: 800;
  text-align: center;
  line-height: 18px;
}

.office-plan__desk-surface {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  width: 96%;
  height: 18px;
  border-radius: var(--app-radius-sm);
  background-color: #c89d70;
  background-image:
    repeating-linear-gradient(
      90deg,
      rgba(96, 60, 26, 0.08) 0px,
      rgba(96, 60, 26, 0.08) 3px,
      transparent 3px,
      transparent 11px
    ),
    linear-gradient(180deg, #dfb88c 0%, #bd8d5c 100%);
  border: 1px solid #9e7246;
  box-shadow: 0 2.5px 0 #8a623a;
}

.office-plan__kbd {
  width: 40px;
  height: 8px;
  border-radius: var(--app-radius-xs);
  background: linear-gradient(180deg, #27303f 0%, #1b222e 100%);
  border: 1px solid rgba(255, 255, 255, 0.22);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.25);
}

.office-plan__mouse {
  width: 8px;
  height: 8px;
  border-radius: var(--app-radius-pill);
  background: #e2e8f0;
  border: 1px solid #64748b;
}

.office-plan__nameplate {
  box-sizing: border-box;
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 7px 10px;
  border-radius: var(--app-radius-lg);
  border: 1px solid #e2d2bc;
  background: #ffffff;
  text-align: left;
}

.office-plan__avatar-orb {
  position: relative;
  flex: none;
  width: 28px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--app-radius-md);
  background: linear-gradient(180deg, #ffb478 0%, #df763b 100%);
  color: #ffffff;
  box-shadow: 0 2px 0 #b35622;
}

.office-plan__avatar-orb.is-ai {
  background: linear-gradient(180deg, #56c2ff 0%, #2575fc 100%);
  box-shadow: 0 2px 0 #1b56bd;
}

.office-plan__dot {
  position: absolute;
  right: -2px;
  bottom: -2px;
  width: 9px;
  height: 9px;
  border-radius: var(--app-radius-pill);
  border: 1.5px solid #ffffff;
  background: var(--td-text-color-placeholder);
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

.office-plan__dot.is-offline {
  background: var(--td-text-color-placeholder);
}

.office-plan__meta {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  flex: 1 1 auto;
}

.office-plan__name-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-width: 0;
}

.office-plan__ai-badge {
  flex: none;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, #38bdf8 22%, transparent);
  color: #0369a1;
  font-size: var(--app-text-2xs);
  font-weight: 800;
}

.office-plan__desk.is-ai-seat {
  border-color: #7dd3fc;
  background: linear-gradient(180deg, #f5fbff 0%, #e6f4fe 100%);
}

.office-plan__desk.is-offline {
  opacity: 0.76;
}

.office-plan__name {
  font-size: var(--app-text-sm);
  font-weight: 700;
  color: var(--td-text-color-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-plan__dept {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-plan__desk.is-selected {
  border-color: var(--td-brand-color);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--td-brand-color) 28%, transparent);
}

.office-plan__check {
  position: absolute;
  top: 6px;
  left: 6px;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border-radius: var(--app-radius-pill);
  border: 1.5px solid #cbb497;
  background: #ffffff;
  color: transparent;
}

.office-plan__check.is-on {
  border-color: var(--td-brand-color);
  background: var(--td-brand-color);
  color: #ffffff;
}

.office-plan__empty {
  margin: 32px 0;
  text-align: center;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

@media (max-width: 1180px) {
  .office-campus__rooms {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .office-plan__grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

/* ==================== 手工陶土 2D 建筑蓝图夜间深色模式适配 ==================== */
.office-plan.is-night {
  background-color: #0e172a;
  background-image:
    linear-gradient(rgba(148, 163, 184, 0.1) 1px, transparent 1px),
    linear-gradient(90deg, rgba(148, 163, 184, 0.1) 1px, transparent 1px),
    linear-gradient(rgba(56, 189, 248, 0.04) 1px, transparent 1px),
    linear-gradient(90deg, rgba(56, 189, 248, 0.04) 1px, transparent 1px);
  color: #f1f5f9;
}

.office-plan.is-night .office-campus__floor,
.office-plan.is-night .office-plan__room {
  border-color: rgba(229, 194, 122, 0.28);
  background-color: #162137;
  background-image:
    repeating-linear-gradient(
      45deg,
      rgba(229, 194, 122, 0.03) 0px,
      rgba(229, 194, 122, 0.03) 10px,
      transparent 10px,
      transparent 20px
    ),
    linear-gradient(180deg, rgba(25, 36, 58, 0.96) 0%, rgba(16, 24, 42, 0.98) 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.1),
    0 6px 0 #090f1d,
    0 20px 44px rgba(2, 6, 23, 0.62);
}

.office-plan.is-night .office-campus__board-head {
  border-bottom-color: rgba(148, 163, 184, 0.22);
}

.office-plan.is-night .office-campus__floor-title,
.office-plan.is-night .office-campus__sign-name,
.office-plan.is-night .office-plan__name {
  color: #f8fafc;
}

.office-plan.is-night .office-campus__floor-meta,
.office-plan.is-night .office-campus__style-tag,
.office-plan.is-night .office-campus__empty,
.office-plan.is-night .office-plan__dept {
  color: #94a3b8;
}

.office-plan.is-night .office-campus__compass,
.office-plan.is-night .office-campus__atrium,
.office-plan.is-night .office-plan__amenities {
  border-color: rgba(148, 163, 184, 0.22);
  background: rgba(15, 23, 42, 0.72);
  color: #cbd5e1;
}

.office-plan.is-night .office-campus__room {
  border-color: color-mix(in srgb, var(--room-accent) 62%, rgba(229, 194, 122, 0.36));
  background-color: color-mix(in srgb, var(--room-accent) 11%, #1b2842);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.1),
    0 4px 0 #0b1120,
    0 10px 22px rgba(2, 6, 23, 0.45);
}

.office-plan.is-night .office-campus__room.is-empty {
  background-color: rgba(24, 34, 54, 0.78);
}

.office-plan.is-night .office-campus__stat {
  background: rgba(15, 23, 42, 0.72);
  border-color: rgba(148, 163, 184, 0.24);
  color: #cbd5e1;
}

.office-plan.is-night .office-campus__stat.is-working {
  color: #34d399;
}

.office-plan.is-night .office-campus__stat.is-ai {
  color: #7dd3fc;
}

.office-plan.is-night .office-campus__desks {
  background: rgba(11, 18, 32, 0.56);
  border: 1px solid rgba(148, 163, 184, 0.14);
}

.office-plan.is-night .office-plan__window-pane {
  border-color: #0f172a;
  background: linear-gradient(160deg, #1d3252 0%, #101f38 100%);
  box-shadow: inset 0 1px 0 rgba(125, 211, 252, 0.18);
}

.office-plan.is-night .office-plan__desk {
  border-color: rgba(148, 163, 184, 0.22);
  background: linear-gradient(180deg, #21304d 0%, #162137 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.08),
    0 3px 0 #0a101d,
    0 8px 18px rgba(2, 6, 23, 0.42);
}

.office-plan.is-night .office-plan__desk.is-ai-seat {
  border-color: rgba(56, 189, 248, 0.42);
  background: linear-gradient(180deg, #142c47 0%, #0f2036 100%);
}

.office-plan.is-night .office-plan__nameplate {
  border-color: rgba(148, 163, 184, 0.2);
  background: rgba(15, 23, 42, 0.78);
}

.office-plan.is-night .office-plan__ai-badge {
  background: rgba(56, 189, 248, 0.22);
  color: #7dd3fc;
}
</style>
