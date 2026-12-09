<template>
  <!--
    模拟经营游戏风「团队花名册与态势指挥板」（OfficeMemberList）。
    顶部配备 4 枚珐琅态势统计牌，下方按部门绶带分组渲染角色工位名牌卡，支持本部门批量发令。
  -->
  <div class="office-list" :class="{ 'is-night': night }">
    <div class="office-list__container">
      <!-- 顶部模拟经营游戏态势统计四联牌 -->
      <section class="office-list__kpis" :aria-label="ui.memberList.kpisAria">
        <div class="office-list__kpi">
          <span class="office-list__kpi-orb is-blue"><t-icon name="usergroup" size="18px" /></span>
          <div class="office-list__kpi-meta">
            <strong>{{ members.length }}</strong>
            <span>{{ ui.memberList.totalSeats }}</span>
          </div>
        </div>
        <div class="office-list__kpi">
          <span class="office-list__kpi-orb is-green"><t-icon name="play-circle" size="18px" /></span>
          <div class="office-list__kpi-meta">
            <strong>{{ workingCount }}</strong>
            <span>{{ ui.memberList.workingCount }}</span>
          </div>
        </div>
        <div class="office-list__kpi">
          <span class="office-list__kpi-orb is-cyan"><t-icon name="robot" size="18px" /></span>
          <div class="office-list__kpi-meta">
            <strong>{{ aiSeatCount }}</strong>
            <span>{{ ui.memberList.aiWorkers }}</span>
          </div>
        </div>
        <div class="office-list__kpi">
          <span class="office-list__kpi-orb is-amber"><t-icon name="notification" size="18px" /></span>
          <div class="office-list__kpi-meta">
            <strong>{{ pendingTotal }}</strong>
            <span>{{ ui.memberList.pendingDirectives }}</span>
          </div>
        </div>
      </section>

      <!-- 本部门多选批量发令控制板 -->
      <div v-if="selectable && members.length" class="office-list__bulkbar">
        <t-checkbox
          :checked="allSelected"
          :indeterminate="someSelected && !allSelected"
          @change="onToggleAll"
        >
          {{ t('officeCollaboration.list.selectAll') }}
        </t-checkbox>
        <span class="office-list__bulk-count">
          {{ t('officeCollaboration.list.selectedCount', { count: selectedIds.length }) }}
        </span>
        <t-button
          size="small"
          theme="primary"
          :disabled="!selectedIds.length"
          @click="emit('bulk-directive')"
        >
          {{ t('officeCollaboration.list.bulkDirective') }}
        </t-button>
      </div>

      <!-- 按部门绶带分栏的花名册卡片流 -->
      <ul class="office-list__items">
        <template v-for="group in groupedSections" :key="group.key">
          <li v-if="group.title" class="office-list__section">
            <span class="office-list__section-ribbon">
              <t-icon name="view-module" size="14px" />
              <span class="office-list__section-name">{{ group.title }}</span>
            </span>
            <span class="office-list__section-count">
              {{ t('officeCollaboration.campus.roomTotal', { count: group.members.length }) }}
            </span>
          </li>

          <li
            v-for="member in group.members"
            :key="member.user_id"
            class="office-list__item"
            :class="{
              'is-selected': isSelected(member.user_id),
              'is-ai': isAIMember(member),
            }"
          >
            <t-checkbox
              v-if="selectable"
              :checked="isSelected(member.user_id)"
              @change="() => emit('toggle-select', member.user_id)"
            />
            <button type="button" class="office-list__main" @click="emit('pick', member.user_id)">
              <!-- 3D 珐琅角色头像徽章 -->
              <span class="office-list__avatar" :class="{ 'is-ai': isAIMember(member) }">
                <t-icon v-if="isAIMember(member)" name="robot" size="18px" />
                <span v-else class="office-list__avatar-char">
                  {{ (member.user_name || '?').slice(0, 1) }}
                </span>
                <span
                  v-if="attentionLabel(member)"
                  class="office-list__dot"
                  :class="`is-${statusTone(member)}`"
                  :title="attentionLabel(member)"
                ></span>
              </span>

              <span class="office-list__identity">
                <span class="office-list__name-row">
                  <span class="office-list__name">{{ member.user_name }}</span>
                  <span v-if="isAIMember(member)" class="office-list__ai-pill">{{ ui.memberList.aiSeatPill }}</span>
                  <span v-else-if="member.seat_index" class="office-list__seat-pill">
                    {{ fmtOfficeUi(ui.memberList.seatNumber, { index: member.seat_index }) }}
                  </span>
                </span>
                <span class="office-list__dept">
                  {{ member.job_title || member.dept_name }}
                  <template v-if="member.job_title && member.dept_name"> · {{ member.dept_name }}</template>
                </span>
              </span>

              <!-- 迷你屏幕看板胶囊 -->
              <span class="office-list__status">
                <t-tag size="small" variant="light" :theme="tagTheme(member)">
                  {{ member.screen_badge }}
                </t-tag>
                <span class="office-list__topic">{{ member.topic_label || ui.memberList.standbyHint }}</span>
              </span>

              <span v-if="member.pending_directive_count > 0" class="office-list__pending">
                {{ t('officeCollaboration.list.pendingBadge', { count: member.pending_directive_count }) }}
              </span>

              <span class="office-list__duration">
                {{ t('officeCollaboration.list.sinceMinutes', { minutes: durationOf(member) }) }}
              </span>
            </button>
          </li>
        </template>
      </ul>

      <p v-if="!members.length" class="office-list__empty">
        {{ t('officeCollaboration.list.empty') }}
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { fmtOfficeUi, getOfficeUiCopy } from '@/i18n/officeUiCopy'

import type { OfficePresenceItem } from '@/api/officeCollaboration'
import { attentionLabel, durationMinutes, statusTone } from '@/components/office3d/officeSceneModel'

const props = defineProps<{
  night?: boolean
  members: OfficePresenceItem[]
  selectedIds: string[]
  selectable: boolean
}>()

const emit = defineEmits<{
  (e: 'pick', userId: string): void
  (e: 'toggle-select', userId: string): void
  (e: 'toggle-select-all', userIds: string[]): void
  (e: 'bulk-directive'): void
}>()

const { t, locale } = useI18n()
const ui = computed(() => getOfficeUiCopy(locale.value))

const allSelected = computed(
  () => props.members.length > 0 && props.members.every((m) => props.selectedIds.includes(m.user_id)),
)
const someSelected = computed(() => props.selectedIds.length > 0)

function isAIMember(member: OfficePresenceItem): boolean {
  return (member.seat_kind ?? 'human') !== 'human'
}

const workingCount = computed(
  () => props.members.filter((m) => m.status !== 'idle' && m.status !== 'error').length,
)
const aiSeatCount = computed(() => props.members.filter((m) => isAIMember(m)).length)
const pendingTotal = computed(
  () => props.members.reduce((sum, m) => sum + (m.pending_directive_count || 0), 0),
)

const groupedSections = computed(() => {
  const members = props.members
  const depts = new Set(members.map((member) => member.dept_tenant_id))
  if (depts.size <= 1) {
    return [{ key: 'all', title: '', members }]
  }
  const buckets = new Map<number, { key: string; title: string; members: OfficePresenceItem[] }>()
  for (const member of members) {
    const key = String(member.dept_tenant_id)
    const bucket = buckets.get(member.dept_tenant_id) ?? {
      key,
      title: member.dept_name || key,
      members: [],
    }
    bucket.members.push(member)
    buckets.set(member.dept_tenant_id, bucket)
  }
  return [...buckets.values()].sort((a, b) => a.key.localeCompare(b.key, undefined, { numeric: true }))
})

function isSelected(userId: string) {
  return props.selectedIds.includes(userId)
}

function onToggleAll() {
  emit(
    'toggle-select-all',
    allSelected.value ? [] : props.members.map((m) => m.user_id),
  )
}

function tagTheme(member: OfficePresenceItem) {
  const tone = statusTone(member)
  if (tone === 'blocked') return 'danger'
  if (tone === 'pending_directive' || tone === 'approval') return 'warning'
  if (tone === 'working') return 'success'
  return 'default'
}

function durationOf(member: OfficePresenceItem): number {
  return durationMinutes(member.since)
}
</script>

<style scoped>
.office-list {
  position: absolute;
  inset: 0;
  z-index: var(--office-z-alt-view, 10);
  padding: 24px 28px 36px;
  overflow-y: auto;
  background-color: #ebe3d6;
  background-image:
    radial-gradient(circle at 50% 20%, rgba(255, 252, 246, 0.65), transparent 72%),
    linear-gradient(rgba(138, 108, 76, 0.09) 1px, transparent 1px),
    linear-gradient(90deg, rgba(138, 108, 76, 0.09) 1px, transparent 1px),
    linear-gradient(rgba(138, 108, 76, 0.04) 1px, transparent 1px),
    linear-gradient(90deg, rgba(138, 108, 76, 0.04) 1px, transparent 1px);
  background-size: 100% 100%, 80px 80px, 80px 80px, 16px 16px, 16px 16px;
}

.office-list__container {
  max-width: 1140px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.office-list__kpis {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.office-list__kpi {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  border-radius: var(--app-radius-xl);
  border: 2px solid #cbb08e;
  background: linear-gradient(180deg, #fffdf9 0%, #f5ebdc 100%);
  box-shadow:
    inset 0 2px 0 #ffffff,
    0 4px 0 #bda280,
    0 10px 20px rgba(58, 38, 18, 0.08);
}

.office-list__kpi-orb {
  flex: none;
  width: 38px;
  height: 38px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--app-radius-lg);
  color: #ffffff;
  box-shadow: inset 0 2px 1px rgba(255, 255, 255, 0.5);
}

.office-list__kpi-orb.is-blue {
  background: linear-gradient(180deg, #5691f5 0%, #2f66db 100%);
  box-shadow: inset 0 2px 1px rgba(255, 255, 255, 0.5), 0 2.5px 0 #1e46a3;
}

.office-list__kpi-orb.is-green {
  background: linear-gradient(180deg, #4ade80 0%, #16a34a 100%);
  box-shadow: inset 0 2px 1px rgba(255, 255, 255, 0.5), 0 2.5px 0 #15803d;
}

.office-list__kpi-orb.is-cyan {
  background: linear-gradient(180deg, #38bdf8 0%, #0284c7 100%);
  box-shadow: inset 0 2px 1px rgba(255, 255, 255, 0.5), 0 2.5px 0 #0369a1;
}

.office-list__kpi-orb.is-amber {
  background: linear-gradient(180deg, #fbbf24 0%, #d97706 100%);
  box-shadow: inset 0 2px 1px rgba(255, 255, 255, 0.5), 0 2.5px 0 #b45309;
}

.office-list__kpi-meta {
  display: flex;
  flex-direction: column;
}

.office-list__kpi-meta strong {
  font-size: var(--app-text-2xl);
  font-weight: 800;
  line-height: 1.1;
  color: var(--td-text-color-primary);
}

.office-list__kpi-meta span {
  font-size: var(--app-text-2xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.office-list__bulkbar {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 10px 16px;
  border-radius: var(--app-radius-xl);
  border: 2px solid #cbb08e;
  background: linear-gradient(180deg, #fffdf9 0%, #f5ebdc 100%);
  box-shadow: inset 0 1.5px 0 #ffffff, 0 3px 0 #bda280;
}

.office-list__bulk-count {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.office-list__items {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.office-list__section {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-top: 8px;
}

.office-list__section-ribbon {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 12px;
  border-radius: var(--app-radius-pill);
  border: 1.5px solid #cbb08e;
  background: linear-gradient(180deg, #fff9ee 0%, #eedec6 100%);
  box-shadow: 0 2px 0 #bfa382;
  color: #5c4329;
}

.office-list__section-name {
  font-size: var(--app-text-sm);
  font-weight: 800;
}

.office-list__section-count {
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: #7c6348;
}

.office-list__item {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 0 18px 0 14px;
  border-radius: var(--app-radius-xl);
  border: 2px solid #d8c3a8;
  background: linear-gradient(180deg, #ffffff 0%, #f8f0e4 100%);
  box-shadow:
    inset 0 2px 0 #ffffff,
    0 3.5px 0 #c6ae90,
    0 8px 18px rgba(58, 38, 18, 0.07);
  transition: transform var(--app-motion-instant) ease, border-color var(--app-motion-fast) ease;
}

.office-list__item:hover {
  transform: translateY(-1px);
  border-color: var(--td-brand-color);
}

.office-list__item.is-ai {
  border-color: #7dd3fc;
  background: linear-gradient(180deg, #f8fdff 0%, #eaf6fe 100%);
}

.office-list__item.is-selected {
  border-color: var(--td-brand-color);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--td-brand-color) 24%, transparent);
}

.office-list__main {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 14px;
  min-width: 0;
  padding: 12px 0;
  border: none;
  background: none;
  font: inherit;
  text-align: left;
  cursor: pointer;
}

.office-list__avatar {
  position: relative;
  flex: none;
  width: 38px;
  height: 38px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--app-radius-lg);
  background: linear-gradient(180deg, #f5a96e 0%, #d96f32 100%);
  box-shadow: inset 0 1.5px 1px rgba(255, 255, 255, 0.5), 0 2.5px 0 #ab4f1b;
  color: #ffffff;
}

.office-list__avatar.is-ai {
  background: linear-gradient(180deg, #38bdf8 0%, #0284c7 100%);
  box-shadow: inset 0 1.5px 1px rgba(255, 255, 255, 0.5), 0 2.5px 0 #0369a1;
}

.office-list__avatar-char {
  font-size: var(--app-text-base);
  font-weight: 800;
}

.office-list__dot {
  position: absolute;
  right: -3px;
  bottom: -3px;
  width: 11px;
  height: 11px;
  border-radius: var(--app-radius-pill);
  border: 2px solid #ffffff;
  background: var(--td-text-color-placeholder);
}

.office-list__dot.is-working {
  background: var(--td-success-color);
}

.office-list__dot.is-approval,
.office-list__dot.is-pending_directive {
  background: var(--td-warning-color);
}

.office-list__dot.is-blocked {
  background: var(--td-error-color);
}

.office-list__identity {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 164px;
}

.office-list__name-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.office-list__name {
  font-size: var(--app-text-base);
  font-weight: 800;
  color: var(--td-text-color-primary);
}

.office-list__seat-pill,
.office-list__ai-pill {
  padding: 1px 7px;
  border-radius: var(--app-radius-pill);
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-list__seat-pill {
  background: #f2e6d5;
  color: #7a5c3d;
}

.office-list__ai-pill {
  background: #e0f2fe;
  color: #0369a1;
}

.office-list__dept {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.office-list__status {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 10px;
  min-width: 0;
  padding: 6px 12px;
  border-radius: var(--app-radius-lg);
  background: rgba(244, 236, 224, 0.65);
  border: 1px solid #e5d6c1;
}

.office-list__topic {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-list__pending {
  flex: none;
  padding: 3px 10px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #fef3c7 0%, #fde68a 100%);
  border: 1px solid #f59e0b;
  color: #b45309;
  font-size: var(--app-text-xs);
  font-weight: 800;
}

.office-list__duration {
  flex: none;
  min-width: 72px;
  text-align: right;
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-placeholder);
}

.office-list__empty {
  margin: 40px auto 0;
  text-align: center;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

@media (max-width: 1180px) {
  .office-list__kpis {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .office-list__topic {
    display: none;
  }
}

@media (max-width: 767px) {
  .office-list {
    padding: 16px var(--app-space-2) 32px;
  }

  .office-list__kpis {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

/* ==================== 编队列表视图夜间深色模式适配 ==================== */
.office-list.is-night {
  background-color: #0e172a;
  background-image:
    radial-gradient(circle at 50% 20%, rgba(30, 58, 138, 0.18), transparent 72%),
    linear-gradient(rgba(148, 163, 184, 0.09) 1px, transparent 1px),
    linear-gradient(90deg, rgba(148, 163, 184, 0.09) 1px, transparent 1px),
    linear-gradient(rgba(56, 189, 248, 0.035) 1px, transparent 1px),
    linear-gradient(90deg, rgba(56, 189, 248, 0.035) 1px, transparent 1px);
  color: #f1f5f9;
}

.office-list.is-night .office-list__kpi,
.office-list.is-night .office-list__bulkbar,
.office-list.is-night .office-list__item {
  border-color: rgba(148, 163, 184, 0.22);
  background: linear-gradient(180deg, rgba(30, 43, 68, 0.94) 0%, rgba(19, 28, 46, 0.96) 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.1),
    0 4px 0 #090f1d,
    0 12px 24px rgba(2, 6, 23, 0.45);
}

.office-list.is-night .office-list__item.is-ai {
  border-color: rgba(56, 189, 248, 0.42);
  background: linear-gradient(180deg, rgba(16, 44, 72, 0.94) 0%, rgba(12, 30, 52, 0.96) 100%);
}

.office-list.is-night .office-list__kpi-meta strong,
.office-list.is-night .office-list__name {
  color: #f8fafc;
}

.office-list.is-night .office-list__kpi-meta span,
.office-list.is-night .office-list__bulk-count,
.office-list.is-night .office-list__dept,
.office-list.is-night .office-list__topic,
.office-list.is-night .office-list__duration {
  color: #94a3b8;
}

.office-list.is-night .office-list__section-ribbon {
  border-color: rgba(229, 194, 122, 0.32);
  background: linear-gradient(180deg, rgba(36, 49, 74, 0.95) 0%, rgba(22, 32, 52, 0.95) 100%);
  box-shadow: 0 2px 0 #090f1d;
  color: #f4dfab;
}

.office-list.is-night .office-list__section-count {
  color: #cbd5e1;
}

.office-list.is-night .office-list__seat-pill {
  background: rgba(148, 163, 184, 0.18);
  color: #e2e8f0;
}

.office-list.is-night .office-list__ai-pill {
  background: rgba(56, 189, 248, 0.22);
  color: #7dd3fc;
}

.office-list.is-night .office-list__status {
  background: rgba(15, 23, 42, 0.68);
  border-color: rgba(148, 163, 184, 0.2);
}
</style>
