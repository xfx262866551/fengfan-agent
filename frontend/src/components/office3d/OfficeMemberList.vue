<template>
  <!--
    任务182/A93：列表视图（与 3D / 2D 共用同一份 presence 快照）。
    这是最末一级降级：即使 2D 平面图因为极窄屏或样式问题不好用，
    列表也保证老板能把每个人"是谁、在干什么、有没有待批示"看全。
    同时它也是多选批量发令的入口（本部门内多选）。
  -->
  <div class="office-list">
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

    <ul class="office-list__items">
      <template v-for="group in groupedSections" :key="group.key">
        <li v-if="group.title" class="office-list__section">
          <span class="office-list__section-name">{{ group.title }}</span>
          <span class="office-list__section-count">
            {{ t('officeCollaboration.campus.roomTotal', { count: group.members.length }) }}
          </span>
        </li>
        <li
          v-for="member in group.members"
          :key="member.user_id"
          class="office-list__item"
          :class="{ 'is-selected': isSelected(member.user_id) }"
        >
          <t-checkbox
            v-if="selectable"
            :checked="isSelected(member.user_id)"
            @change="() => emit('toggle-select', member.user_id)"
          />
          <button type="button" class="office-list__main" @click="emit('pick', member.user_id)">
            <span class="office-list__dot" :class="`is-${statusTone(member)}`"></span>
            <span class="office-list__identity">
              <span class="office-list__name">{{ member.user_name }}</span>
              <!-- 任务187/A98：第二行优先展示岗位称谓（未配置回退部门名） -->
              <span class="office-list__dept">{{ member.job_title || member.dept_name }}</span>
            </span>
            <span class="office-list__status">
              <t-tag size="small" variant="light" :theme="tagTheme(member)">
                {{ member.screen_badge }}
              </t-tag>
              <span class="office-list__topic">{{ member.topic_label }}</span>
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
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import type { OfficePresenceItem } from '@/api/officeCollaboration'
import { durationMinutes, statusTone } from '@/components/office3d/officeSceneModel'

const props = defineProps<{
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

const { t } = useI18n()

const allSelected = computed(
  () => props.members.length > 0 && props.members.every((m) => props.selectedIds.includes(m.user_id)),
)
const someSelected = computed(() => props.selectedIds.length > 0)

/**
 * 任务186/A97：列表按部门分组。
 *
 * 只在「跨部门」数据里插分组标题——单部门视图（L2）插标题纯属噪音，
 * 所以部门数 ≤1 时返回一个无标题分组，DOM 结构与改动前一致。
 */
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
  /* 任务190/A101（8-DEF-1）：列表视图与 2D 同处第二档，位于画布之上、
     HUD 之下。显式声明后，批量操作栏不会再被其它浮层靠 DOM 顺序压住。 */
  z-index: var(--office-z-alt-view, 10);
  /* 顶部留 132px 避开 HUD，底部留 104px 避开悬浮底部对话栏。 */
  padding: 132px 32px 104px;
  overflow-y: auto;
  background: linear-gradient(180deg, #f6f1ea, #ebe2d7);
}

.office-list__bulkbar {
  display: flex;
  align-items: center;
  gap: 16px;
  max-width: 1100px;
  margin: 0 auto 12px;
  padding: 10px 16px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
}

.office-list__bulk-count {
  font-size: var(--app-text-sm);  color: var(--td-text-color-secondary);
}

.office-list__items {
  max-width: 1100px;
  margin: 0 auto;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.office-list__item {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 0 16px 0 12px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
}

/* 任务186/A97：跨部门分组标题（单部门视图不渲染） */
.office-list__section {
  display: flex;
  align-items: baseline;
  gap: 8px;
  margin-top: 6px;
  padding: 0 4px;
}

.office-list__section-name {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.office-list__section-count {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.office-list__item.is-selected {
  border-color: var(--td-brand-color);
  box-shadow: 0 0 0 1px var(--td-brand-color);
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

.office-list__dot {
  width: 10px;
  height: 10px;
  flex: none;
  border-radius: var(--app-radius-pill);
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
  min-width: 132px;
}

.office-list__name {
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.office-list__dept {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.office-list__status {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.office-list__topic {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-list__pending {
  flex: none;
  padding: 2px 10px;
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, var(--td-warning-color) 18%, transparent);
  color: var(--td-warning-color);
  font-size: var(--app-text-xs);
  font-weight: 600;
}

.office-list__duration {
  flex: none;
  min-width: 72px;
  text-align: right;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.office-list__empty {
  max-width: 1100px;
  margin: 40px auto 0;
  text-align: center;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

@media (max-width: 1280px) {
  .office-list {
    padding: 124px 20px 96px;
  }

  .office-list__topic {
    display: none;
  }
}

@media (max-width: 767px) {
  .office-list {
    padding: 144px var(--app-space-2) 124px;
  }

  .office-list__bulkbar {
    flex-wrap: wrap;
    gap: var(--app-space-2);
    padding: var(--app-space-2) var(--app-space-3);
  }

  .office-list__item {
    gap: var(--app-space-2);
    padding: 0 var(--app-space-3) 0 var(--app-space-2);
  }

  .office-list__main {
    gap: var(--app-space-2);
    padding: 10px 0;
  }

  .office-list__identity {
    min-width: 96px;
    flex: 1 1 auto;
  }

  .office-list__duration {
    min-width: auto;
  }
}
</style>
