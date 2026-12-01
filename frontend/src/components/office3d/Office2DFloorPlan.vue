<template>
  <!--
    任务182/A93：WebGL 不可用或初始化异常时的**无损降级** 2D 平面图。
    与 3D 共用同一份 presence 快照：工位排布、状态色、待批示角标、姓名铭牌
    全部对齐，只是换成能稳跑在任意终端上的 DOM 布局。
  -->
  <div class="office-plan" role="list">
    <div class="office-plan__room">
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
          :class="[`is-${statusTone(member)}`, { 'is-selected': isSelected(member.user_id) }]"
          @click="onDeskClick(member.user_id)"
        >
          <!-- 显示器示意：状态下换底色，与 3D 屏幕同源 -->
          <span class="office-plan__monitor" :class="[`is-${statusTone(member)}`, `is-saver-${screenSaver}`]">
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
          <!-- 白色圆角胶囊铭牌 -->
          <span class="office-plan__nameplate">
            <span class="office-plan__dot" :class="`is-${statusTone(member)}`"></span>
            <span class="office-plan__name">{{ member.user_name }}</span>
            <span class="office-plan__dept">{{ member.dept_name }}</span>
          </span>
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
import { useI18n } from 'vue-i18n'

import type { OfficePresenceItem } from '@/api/officeCollaboration'
import { statusTone } from '@/components/office3d/officeSceneModel'

const props = defineProps<{
  members: OfficePresenceItem[]
  screenSaver: 'fun' | 'business'
  selectedIds: string[]
  selectable: boolean
}>()

const emit = defineEmits<{
  (e: 'pick', userId: string): void
}>()

const { t } = useI18n()

function isSelected(userId: string): boolean {
  return props.selectedIds.includes(userId)
}

function onDeskClick(userId: string) {
  emit('pick', userId)
}
</script>

<style scoped>
.office-plan {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  /* 顶部留 128px：避开左上 HUD 卡与右上工具栏。 */
  padding: 132px 32px 32px;
  overflow: auto;
  background: linear-gradient(180deg, #f4f6f8, #e9ecef);
}

.office-plan__room {
  position: relative;
  width: min(1080px, 100%);
  padding: 56px 40px 40px;
  border-radius: var(--app-radius-xl);
  background: #cfc8bd;
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--td-text-color-primary) 8%, transparent);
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
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 0;
  border: none;
  background: none;
  cursor: pointer;
  font: inherit;
}

.office-plan__desk:focus-visible {
  outline: 2px solid var(--td-brand-color);
  outline-offset: 4px;
  border-radius: var(--app-radius-md);
}

.office-plan__monitor {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 3px;
  width: 100%;
  min-height: 74px;
  padding: 10px 12px;
  border-radius: var(--app-radius-sm);
  background: linear-gradient(160deg, #13476f, #0b2b46);
  border: 2px solid #20262c;
  color: #f2f6fa;
  text-align: left;
  overflow: hidden;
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
  width: 92%;
  height: 14px;
  border-radius: 0 0 var(--app-radius-sm) var(--app-radius-sm);
  background: #f0ede7;
  box-shadow: 0 3px 0 color-mix(in srgb, var(--td-text-color-primary) 10%, transparent);
}

.office-plan__nameplate {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 100%;
  padding: 3px 10px;
  border-radius: var(--app-radius-pill);
  background: #ffffff;
  box-shadow: 0 2px 8px color-mix(in srgb, var(--td-text-color-primary) 14%, transparent);
}

.office-plan__dot {
  width: 8px;
  height: 8px;
  flex: none;
  border-radius: var(--app-radius-pill);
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

.office-plan__name {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: #1f2933;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-plan__dept {
  font-size: var(--app-text-2xs);
  color: #6b7785;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-plan__desk.is-selected .office-plan__monitor {
  box-shadow: 0 0 0 3px var(--td-brand-color);
}

.office-plan__check {
  position: absolute;
  top: -6px;
  right: -6px;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  color: transparent;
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
    padding: 124px 20px 20px;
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
