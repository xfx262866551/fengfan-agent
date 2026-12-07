<template>
  <t-drawer
    :visible="visible"
    :header="drawerHeader"
    size="520px"
    placement="right"
    :close-btn="true"
    :footer="false"
    @close="emit('update:visible', false)"
  >
    <div class="emp-drawer">
      <!-- 抽屉顶部快速切换批示/查看对象（方便从顶栏一键进入后直接选人下发批示） -->
      <div
        v-if="!isBatch && canSwitchTarget && switchableMembers.length > 1"
        class="emp-drawer__switcher"
      >
        <label class="emp-drawer__switcher-label" for="emp-drawer-target-select">
          {{ polishCopy.drawer.currentTargetLabel }}
        </label>
        <select
          id="emp-drawer-target-select"
          class="emp-drawer__switcher-select"
          :aria-label="polishCopy.drawer.currentTargetLabel"
          :value="props.targetUserId"
          @change="onSwitchTargetChange"
        >
          <option v-for="m in switchableMembers" :key="m.user_id" :value="m.user_id">
            {{ m.dept_name ? `[${m.dept_name}] ` : '' }}{{ m.user_name }}{{ (m.seat_kind ?? 'human') !== 'human' ? polishCopy.drawer.aiSeatSuffix : '' }}{{ m.pending_directive_count > 0 ? fmtPolish(polishCopy.drawer.pendingCountSuffix, { count: m.pending_directive_count }) : '' }}
          </option>
        </select>
      </div>

      <!-- 陶土 3D 员工/AI 角色铭牌卡片 -->
      <div v-if="current" class="emp-drawer__hero" :class="{ 'is-ai': isAISeat }">
        <span class="emp-drawer__hero-medallion" :class="{ 'is-ai': isAISeat }" aria-hidden="true">
          <t-icon :name="isAISeat ? 'robot' : 'smile'" size="22px" />
        </span>
        <div class="emp-drawer__hero-meta">
          <div class="emp-drawer__hero-name-row">
            <strong class="emp-drawer__hero-name">{{ current.user_name || props.targetUserId }}</strong>
            <span v-if="current.dept_name" class="emp-drawer__hero-dept">{{ current.dept_name }}</span>
            <t-tag v-if="current.focus_mode" size="small" theme="warning" variant="light">
              {{ t('officeCollaboration.hud.focusBadge') }}
            </t-tag>
          </div>
          <p class="emp-drawer__hero-sub">
            {{ isAISeat ? aiSeatKindLabel : (current.job_title || current.screen_badge) }}
          </p>
        </div>
        <span class="emp-drawer__hero-status" :class="`is-${currentTone}`" role="status" aria-live="polite">
          <span class="emp-drawer__dot" :class="`is-${currentTone}`" aria-hidden="true"></span>
          <span>{{ current.screen_badge }}</span>
        </span>
      </div>

      <!-- AI 数字员工工位：只读脱敏运行抽屉（任务187/A98） -->
      <section v-if="isAISeat" class="emp-drawer__block">
        <t-alert theme="info" :message="t('officeCollaboration.drawer.aiSeat.notice')" />
        <div v-if="current" class="emp-drawer__current" :class="`is-${currentTone}`">
          <div class="emp-drawer__current-head">
            <span class="emp-drawer__dot" :class="`is-${currentTone}`"></span>
            <span class="emp-drawer__current-badge">{{ current.screen_badge }}</span>
            <span class="emp-drawer__current-duration">{{ aiSeatKindLabel }}</span>
          </div>
          <p class="emp-drawer__current-topic">{{ current.topic_label }}</p>
          <p class="emp-drawer__muted">
            {{ t('officeCollaboration.drawer.aiSeat.department', { dept: current.dept_name || '—' }) }}
          </p>
        </div>

        <!-- 任务220/A126 & 任务224/A130：最新运行脱敏步骤进度与产出摘要预览卡 -->
        <div
          v-if="
            aiActivities.length > 0 ||
            (current &&
              (current.status !== 'idle' ||
                (current.progress_pct ?? 0) > 0 ||
                Boolean(current.latest_output_summary)))
          "
          class="emp-drawer__ai-preview-card"
        >
          <div class="emp-drawer__ai-preview-head">
            <span class="emp-drawer__ai-preview-title">{{ t('officeCollaboration.drawer.knock.aiPreviewTitle') }}</span>
            <div class="emp-drawer__ai-preview-badges">
              <t-tag
                v-if="typeof current?.progress_pct === 'number' && current.progress_pct > 0"
                size="small"
                theme="primary"
                variant="outline"
              >
                {{ Math.min(100, Math.max(0, Math.round(current.progress_pct))) }}%
              </t-tag>
              <t-tag v-if="current && current.status !== 'idle'" size="small" theme="primary" variant="light">
                {{ current.screen_badge }}
              </t-tag>
              <t-tag v-else-if="aiActivities[0]" size="small" variant="light" :theme="aiActivities[0].outcome === 'success' ? 'success' : aiActivities[0].outcome === 'failed' ? 'danger' : 'warning'">
                {{ t(`officeCollaboration.aiOffice.outcome.${aiActivities[0].outcome}`) }}
              </t-tag>
            </div>
          </div>
          <t-progress
            v-if="typeof current?.progress_pct === 'number' && current.progress_pct > 0"
            :percentage="Math.min(100, Math.max(0, Math.round(current.progress_pct)))"
            size="small"
            class="emp-drawer__ai-progress-bar"
          />
          <p v-if="current?.latest_output_summary" class="emp-drawer__ai-preview-summary">
            {{ current.latest_output_summary }}
          </p>
          <p class="emp-drawer__ai-preview-body">
            {{ aiActivities[0] ? `${t(aiActivities[0].label)}（${formatAiTime(aiActivities[0].at)}）` : (current?.topic_label || '') }}
          </p>
        </div>

        <!-- 近 7 日成功/失败/AI 运行计数（脱敏元数据） -->
        <div class="emp-drawer__ai-counters">
          <div class="emp-drawer__ai-counter is-success">
            <strong>{{ aiActivity?.success_count ?? 0 }}</strong>
            <span>{{ t('officeCollaboration.aiOffice.successCount') }}</span>
          </div>
          <div class="emp-drawer__ai-counter is-failed">
            <strong>{{ aiActivity?.failed_count ?? 0 }}</strong>
            <span>{{ t('officeCollaboration.aiOffice.failedCount') }}</span>
          </div>
          <div class="emp-drawer__ai-counter is-running">
            <strong>{{ aiActivity?.running_count ?? 0 }}</strong>
            <span>{{ t('officeCollaboration.aiOffice.runningCount') }}</span>
          </div>
        </div>

        <h4 class="emp-drawer__section-title">
          {{ t('officeCollaboration.aiOffice.recentTitle', { days: aiActivity?.window_days ?? 7 }) }}
        </h4>
        <p v-if="aiActivityLoading" class="emp-drawer__muted">
          {{ t('officeCollaboration.aiOffice.loading') }}
        </p>
        <p v-else-if="aiActivityError" class="emp-drawer__muted">{{ aiActivityError }}</p>
        <p v-else-if="!aiActivities.length" class="emp-drawer__muted">
          {{ t('officeCollaboration.aiOffice.empty') }}
        </p>
        <ul v-else class="emp-drawer__timeline">
          <li v-for="activity in aiActivities" :key="activity.id" class="emp-drawer__event">
            <span class="emp-drawer__dot" :class="`is-${aiOutcomeTone(activity.outcome)}`"></span>
            <span class="emp-drawer__event-body">
              <span class="emp-drawer__event-label">{{ t(activity.label) }}</span>
              <span class="emp-drawer__event-meta">
                {{ formatAiTime(activity.at) }}
                <template v-if="activity.duration_ms > 0">
                  · {{ t('officeCollaboration.aiOffice.duration', { ms: activity.duration_ms }) }}
                </template>
              </span>
            </span>
            <span class="emp-drawer__event-outcome" :class="`is-${aiOutcomeTone(activity.outcome)}`">
              {{ t(`officeCollaboration.aiOffice.outcome.${activity.outcome}`) }}
            </span>
          </li>
        </ul>
        <p class="emp-drawer__muted">{{ t('officeCollaboration.drawer.aiSeat.privacy') }}</p>

        <!-- 任务194/A105：管理员对 AI 工位下发指令 -->
        <template v-if="canSendAIDirective">
          <h4 class="emp-drawer__section-title">
            {{ t('officeCollaboration.drawer.aiDirective.title') }}
          </h4>
          <t-form label-align="top" class="emp-drawer__form">
            <t-form-item :label="t('officeCollaboration.drawer.directiveTitleLabel')">
              <t-input
                v-model="aiForm.title"
                :maxlength="200"
                :placeholder="t('officeCollaboration.drawer.directiveTitlePlaceholder')"
              />
            </t-form-item>
            <t-form-item :label="t('officeCollaboration.drawer.directiveContent')">
              <t-textarea
                v-model="aiForm.content"
                :autosize="{ minRows: 3, maxRows: 6 }"
                :maxlength="4000"
                :placeholder="t('officeCollaboration.drawer.aiDirective.contentPlaceholder')"
              />
            </t-form-item>
            <t-button
              theme="primary"
              size="small"
              :loading="aiSending"
              :disabled="!aiForm.title.trim() || !aiForm.content.trim()"
              @click="sendAIDirective"
            >
              {{ t('officeCollaboration.drawer.aiDirective.send') }}
            </t-button>
          </t-form>

          <!-- AI 指令列表：仅发起人可见的待确认/执行中/已完成 -->
          <div v-if="aiDirectives.length" class="emp-drawer__directives">
            <div v-for="d in aiDirectives" :key="d.id" class="emp-drawer__directive">
              <div class="emp-drawer__directive-head">
                <t-tag size="small" variant="light" :theme="directiveTagTheme(d.status)">
                  {{ t(`officeCollaboration.drawer.statusLabels.${d.status}`) }}
                </t-tag>
                <span class="emp-drawer__directive-title">{{ d.title }}</span>
                <span class="emp-drawer__directive-time">{{ formatTime(d.sent_at) }}</span>
              </div>
              <p v-if="d.content" class="emp-drawer__directive-content">{{ d.content }}</p>
              <!-- 发起人本人在线确认执行 -->
              <t-button
                v-if="d.status === 'pending_confirmation' && d.sender_user_id === authStore.currentUserId"
                theme="warning"
                size="small"
                :loading="confirmingFor === d.id"
                @click="confirmAIExecution(d.id)"
              >
                {{ t('officeCollaboration.drawer.aiDirective.confirm') }}
              </t-button>
              <!-- 仅发起人可见的执行会话跳转 -->
              <t-button
                v-if="d.execution_session_id && d.sender_user_id === authStore.currentUserId && (d.status === 'executing' || d.status === 'completed')"
                theme="default"
                size="small"
                variant="outline"
                @click="jumpToSession(d.execution_session_id)"
              >
                {{ t('officeCollaboration.drawer.aiDirective.viewSession') }}
              </t-button>
            </div>
          </div>
        </template>
      </section>

      <!-- 以下为人类员工的完整协同抽屉 -->
      <template v-if="!isAISeat">
      <!-- 任务191/A102 复核返工（P1-2）：员工看同僚的白名单模式。
           时间轴与指令面板在此模式下不渲染——后端对员工查他人时间轴、
           对真人发令一律 403，前端先收范围，避免制造 403 噪音。 -->
      <t-alert
        v-if="peerMode"
        theme="info"
        :message="t('officeCollaboration.drawer.peerNotice')"
        :description="t('officeCollaboration.drawer.peerHint')"
      />
      <div v-if="peerMode" class="emp-drawer__peer-actions">
        <t-button
          theme="primary"
          block
          class="emp-drawer__peer-ask"
          @click="emit('knock-peer', props.targetUserId)"
        >
          {{ t('officeCollaboration.drawer.knock.btn') }}
        </t-button>
        <t-button
          theme="primary"
          variant="outline"
          block
          class="emp-drawer__peer-ask"
          @click="askAssistantAboutPeer"
        >
          {{ t('officeCollaboration.drawer.peerAskAssistant') }}
        </t-button>
      </div>
      <!-- 批量模式提示：本部门多选后下发同一内容 -->
      <t-alert
        v-if="isBatch"
        theme="warning"
        :message="t('officeCollaboration.drawer.batchTitle', { count: batchTargetCount })"
        :description="batchLimitExceeded
          ? t('officeCollaboration.drawer.batchLimit', { limit: MAX_BATCH_DIRECTIVE_TARGETS })
          : t('officeCollaboration.drawer.batchHint', { count: batchTargetCount })"
      />

      <!-- ① 当前正在推进（与 3D 显示器同源摘要） -->
      <section class="emp-drawer__block" role="region" :aria-label="t('officeCollaboration.drawer.currentTitle')">
        <h3 class="emp-drawer__h3">{{ t('officeCollaboration.drawer.currentTitle') }}</h3>
        <div v-if="current" class="emp-drawer__current" :class="`is-${currentTone}`" aria-live="polite">
          <div class="emp-drawer__current-head">
            <span class="emp-drawer__dot" :class="`is-${currentTone}`" aria-hidden="true"></span>
            <span class="emp-drawer__current-badge">{{ current.screen_badge }}</span>
            <span class="emp-drawer__current-duration">
              {{ t('officeCollaboration.drawer.currentDuration', { duration: currentDuration }) }}
            </span>
          </div>
          <p class="emp-drawer__current-topic">{{ current.topic_label }}</p>
          <p v-if="current.pending_directive_count > 0" class="emp-drawer__current-pending">
            {{ t('officeCollaboration.drawer.pendingCount', { count: current.pending_directive_count }) }}
          </p>
        </div>
        <p v-else class="emp-drawer__muted">
          {{ t('officeCollaboration.drawer.currentEmpty') }}
        </p>
      </section>

      <!-- ② 已经做了什么：今日 / 近 7 日脱敏时间轴 + 分类产出计数。
           员工看同僚（peerMode）时不渲染：查他人时间轴后端 403。 -->
      <section v-if="!peerMode" class="emp-drawer__block">
        <div class="emp-drawer__h3-row">
          <h3 class="emp-drawer__h3">{{ t('officeCollaboration.drawer.timelineTitle') }}</h3>
          <t-radio-group v-model="timelineRange" size="small" variant="default-filled">
            <t-radio-button value="today">
              {{ t('officeCollaboration.drawer.timelineToday') }}
            </t-radio-button>
            <t-radio-button value="week">
              {{ t('officeCollaboration.drawer.timelineWeek') }}
            </t-radio-button>
          </t-radio-group>
        </div>

        <div class="emp-drawer__counters">
          <div class="emp-drawer__counter">
            <span class="emp-drawer__counter-num">{{ counterEvents }}</span>
            <span class="emp-drawer__counter-label">{{ t('officeCollaboration.drawer.counterEvents') }}</span>
          </div>
          <div class="emp-drawer__counter">
            <span class="emp-drawer__counter-num">{{ counterSearches }}</span>
            <span class="emp-drawer__counter-label">{{ t('officeCollaboration.drawer.counterSearches') }}</span>
          </div>
          <div class="emp-drawer__counter">
            <span class="emp-drawer__counter-num">{{ counterDrafts }}</span>
            <span class="emp-drawer__counter-label">{{ t('officeCollaboration.drawer.counterDrafts') }}</span>
          </div>
          <div class="emp-drawer__counter">
            <span class="emp-drawer__counter-num">{{ counterQueries }}</span>
            <span class="emp-drawer__counter-label">{{ t('officeCollaboration.drawer.counterQueries') }}</span>
          </div>
          <div class="emp-drawer__counter">
            <span class="emp-drawer__counter-num">{{ counterImages }}</span>
            <span class="emp-drawer__counter-label">{{ t('officeCollaboration.drawer.counterImages') }}</span>
          </div>
          <div class="emp-drawer__counter">
            <span class="emp-drawer__counter-num">{{ counterApprovals }}</span>
            <span class="emp-drawer__counter-label">{{ t('officeCollaboration.drawer.counterApprovals') }}</span>
          </div>
        </div>

        <p v-if="timelineLoading" class="emp-drawer__muted">…</p>
        <ul v-else-if="visibleEvents.length" class="emp-drawer__timeline">
          <li v-for="event in visibleEvents" :key="event.id" class="emp-drawer__event">
            <span class="emp-drawer__event-kind" :class="`is-${event.kind}`"></span>
            <span class="emp-drawer__event-body">
              <span class="emp-drawer__event-label">{{ event.label }}</span>
              <span class="emp-drawer__event-topic">{{ event.topic_label }}</span>
            </span>
            <span class="emp-drawer__event-time">{{ formatTime(event.at) }}</span>
          </li>
        </ul>
        <p v-else class="emp-drawer__muted">
          {{ t('officeCollaboration.drawer.timelineEmpty') }}
        </p>
      </section>

      <!-- ③ 上级交互与追溯记录。员工看同僚（peerMode）时不渲染：
           对真人发令后端 403。 -->
      <section v-if="!peerMode" class="emp-drawer__block">
        <div class="emp-drawer__h3-row">
          <h3 class="emp-drawer__h3">{{ t('officeCollaboration.drawer.directiveTitle') }}</h3>
          <t-button
            size="small"
            variant="text"
            @click="emit('open-ledger', targetUserId)"
          >
            {{ t('officeCollaboration.hud.ledger') }}
          </t-button>
        </div>

        <!-- 发令表单：仅管理员可见（员工看到的是自己的回执区） -->
        <t-form v-if="canSend" label-align="top" class="emp-drawer__form">
          <t-form-item :label="t('officeCollaboration.drawer.directiveType')">
            <t-radio-group v-model="form.directive_type" size="small" variant="default-filled">
              <t-radio-button
                v-for="type in DIRECTIVE_TYPES"
                :key="type"
                :value="type"
              >
                {{ t(`officeCollaboration.drawer.types.${type}`) }}
              </t-radio-button>
            </t-radio-group>
          </t-form-item>
          <t-form-item :label="t('officeCollaboration.drawer.directiveTitleLabel')">
            <t-input
              v-model="form.title"
              :maxlength="200"
              :placeholder="t('officeCollaboration.drawer.directiveTitlePlaceholder')"
            />
          </t-form-item>
          <t-form-item :label="t('officeCollaboration.drawer.directiveContent')">
            <t-textarea
              v-model="form.content"
              :autosize="{ minRows: 3, maxRows: 6 }"
              :maxlength="4000"
              :placeholder="t('officeCollaboration.drawer.directiveContentPlaceholder')"
            />
          </t-form-item>
          <t-form-item v-if="current">
            <t-checkbox v-model="form.linkCurrent">
              {{ t('officeCollaboration.drawer.directiveRelated') }}
            </t-checkbox>
          </t-form-item>
          <t-button
            theme="primary"
            size="small"
            :loading="sending"
            :disabled="!form.title.trim() || !form.content.trim() || batchLimitExceeded"
            @click="send"
          >
            {{ t('officeCollaboration.drawer.directiveSend') }}
          </t-button>
        </t-form>

        <!-- 往来指令列表 + 事件流水 -->
        <p v-if="directivesLoading" class="emp-drawer__muted">…</p>
        <ul v-else-if="directives.length" class="emp-drawer__directives">
          <li v-for="d in directives" :key="d.id" class="emp-drawer__directive">
            <div class="emp-drawer__directive-head">
              <t-tag size="small" variant="light" :theme="directiveTagTheme(d.status)">
                {{ t(`officeCollaboration.drawer.statusLabels.${d.status}`) }}
              </t-tag>
              <span class="emp-drawer__directive-type">
                {{ t(`officeCollaboration.drawer.types.${d.directive_type}`) }}
              </span>
              <span class="emp-drawer__directive-title">{{ d.title }}</span>
              <span class="emp-drawer__directive-time">{{ formatTime(d.sent_at) }}</span>
            </div>
            <p class="emp-drawer__directive-content">{{ d.content }}</p>
            <p v-if="d.reply_summary" class="emp-drawer__directive-reply">
              {{ d.reply_summary }}
            </p>
            <div class="emp-drawer__directive-actions">
              <t-button
                size="small"
                variant="text"
                :aria-expanded="Boolean(expandedEvents[d.id])"
                :aria-controls="`dir-events-${d.id}`"
                @click="toggleEvents(d.id)"
              >
                {{ t('officeCollaboration.drawer.directiveEvents') }}
              </t-button>
              <!-- 员工侧回执：只有收件人本人看得到 -->
              <template v-if="isMyDirective(d)">
                <t-button
                  v-if="d.status === 'sent' || d.status === 'delivered'"
                  size="small"
                  variant="outline"
                  @click="ack(d.id, 'read')"
                >
                  {{ t('officeCollaboration.drawer.read') }}
                </t-button>
                <t-button
                  v-if="canReplyToDirective(d)"
                  size="small"
                  theme="primary"
                  @click="startReply(d.id)"
                >
                  {{ t('officeCollaboration.drawer.reply') }}
                </t-button>
              </template>
              <t-button
                v-if="canCompleteDirective(d)"
                size="small"
                variant="outline"
                theme="success"
                :loading="completingFor === d.id"
                @click="complete(d.id)"
              >
                {{ t('officeCollaboration.drawer.complete') }}
              </t-button>
            </div>

            <div v-if="replyFor === d.id && canReplyToDirective(d)" class="emp-drawer__reply">
              <t-textarea
                v-model="replyText"
                :autosize="{ minRows: 2, maxRows: 4 }"
                :placeholder="t('officeCollaboration.drawer.replyPlaceholder')"
              />
              <t-button
                size="small"
                theme="primary"
                :loading="replying"
                :disabled="!replyText.trim()"
                @click="submitReply(d.id)"
              >
                {{ t('officeCollaboration.drawer.replySubmit') }}
              </t-button>
            </div>

            <ul v-if="expandedEvents[d.id]" :id="`dir-events-${d.id}`" class="emp-drawer__events">
              <li v-for="ev in eventsById[d.id] || []" :key="ev.id" class="emp-drawer__event-row">
                <span class="emp-drawer__event-row-type">
                  {{ t(`officeCollaboration.drawer.events.${ev.event_type}`) }}
                </span>
                <span class="emp-drawer__event-row-channel">{{ ev.channel }}</span>
                <span class="emp-drawer__event-row-time">{{ formatTime(ev.created_at) }}</span>
              </li>
              <li v-if="!(eventsById[d.id] || []).length" class="emp-drawer__muted">
                {{ t('officeCollaboration.drawer.directiveEventsEmpty') }}
              </li>
            </ul>
          </li>
        </ul>
        <p v-else class="emp-drawer__muted">
          {{ t('officeCollaboration.drawer.directiveListEmpty') }}
        </p>
      </section>
      </template>
    </div>
  </t-drawer>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { fmtPolish, getS2S4PolishCopy } from '@/i18n/s2s4PolishCopy'

import {
  canReplyToDirective,
  getOfficeAISeatActivity,
  listDirectives,
  MAX_BATCH_DIRECTIVE_TARGETS,
  type DirectiveEvent,
  type DirectiveType,
  type OfficeAISeatActivity,
  type OfficeAIOutcome,
  type SupervisorDirective,
} from '@/api/officeCollaboration'
import { useOfficeCollaborationStore } from '@/stores/officeCollaboration'
import { useAuthStore } from '@/stores/auth'
// 任务191/A102 复核返工（P1-2）：员工在同僚抽屉里可以「向助手询问」
// （这是白名单态势之外唯一允许的交互——助手以发起人身份回答，
//  不会把同僚的时间轴/正文暴露给员工）。
import { useAssistantStore } from '@/stores/assistant'
import { durationMinutes, statusTone } from '@/components/office3d/officeSceneModel'

// 任务183/A94（R8.1）：点击工位滑出的「员工协同与指令」抽屉。
//
// 三块内容严格对应 R8.1 的三条：
//   ① 当前正在推进（状态 + 与显示器同源的脱敏摘要 + 持续时长）；
//   ② 今日/近 7 日脱敏时间轴 + 分类产出计数；
//   ③ 上级批示/催办/交办/反馈下发表单 + 往来指令与完整 status 流水。
//
// 数据来源全部是任务180/181 的端点，本组件不发明任何新字段，
// 也不把任何原文（prompt/answer/个人库名）带进 UI。

const props = defineProps<{
  visible: boolean
  tenantId: number
  targetUserId: string
  /**
   * 批量模式：本部门多选后的员工 ID 列表。
   * 非空时抽屉顶部出现批量提示，发令会走 `broadcast` 之外的逐人下发。
   */
  batchUserIds?: string[]
  /**
   * 任务191/A102 复核返工（P1-2）：员工视角的同僚白名单模式。
   *
   * 普通员工能**看到**本部门同僚的态势（A101 的 department_peer），
   * 但不能查他人推进时间轴、也不能对真人发令（后端这两条都 403）。
   * 为 true 时抽屉只展示白名单字段摘要 + 「向助手询问」入口，
   * **不发** /timeline 与 /directives 请求——否则每次点同僚
   * 都在控制台刷两条 403。
   */
  peerMode?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'directive-sent', directive: SupervisorDirective): void
  (e: 'open-ledger', userId: string): void
  (e: 'switch-target', userId: string): void
  (e: 'knock-peer', userId: string): void
}>()

const { t, locale } = useI18n()
const polishCopy = computed(() => getS2S4PolishCopy(locale.value))
const store = useOfficeCollaborationStore()
const authStore = useAuthStore()
const assistant = useAssistantStore()

const DIRECTIVE_TYPES: DirectiveType[] = ['instruct', 'urge', 'assign', 'feedback']

const timelineRange = ref<'today' | 'week'>('week')
const timelineLoading = ref(false)
const timeline = ref<Awaited<ReturnType<typeof store.loadTimeline>>>(null)
/** 分钟级重算触发器（持续时长显示）。 */
const durationRevision = ref(0)

const directives = ref<SupervisorDirective[]>([])
const directivesLoading = ref(false)
const expandedEvents = ref<Record<string, boolean>>({})
const eventsById = ref<Record<string, DirectiveEvent[]>>({})

const sending = ref(false)
const completingFor = ref('')
const replyFor = ref('')
const replyText = ref('')
const replying = ref(false)

const form = reactive({
  directive_type: 'instruct' as DirectiveType,
  title: '',
  content: '',
  linkCurrent: true,
})

/** AI 工位没有人类批示下发权：隐藏发令表单与往来指令。 */
const canSend = computed(
  () => !isAISeat.value && (authStore.isCompanyAdmin || authStore.isDepartmentAdmin),
)

const canSwitchTarget = computed(
  () => authStore.isCompanyAdmin || authStore.isDepartmentAdmin,
)

const switchableMembers = computed(() =>
  store.items.filter((m) => Boolean(m.user_id)),
)

function onSwitchTargetChange(ev: Event) {
  const nextId = (ev.target as HTMLSelectElement).value
  if (nextId && nextId !== props.targetUserId) {
    emit('switch-target', nextId)
  }
}

/**
 * 员工在看同僚抽屉里「向助手询问」。
 *
 * 只把**白名单字段**（显示名 + 岗位 + 当前工作态）写进提问，
 * 绝不带时间轴事件、正文或个人库名——那正是员工本来无权看到的东西。
 */
function askAssistantAboutPeer() {
  const name = current.value?.user_name || t('officeCollaboration.drawer.peerFallbackName')
  const title = current.value?.job_title || ''
  const badge = current.value?.screen_badge || ''
  const query = t('officeCollaboration.drawer.peerAskTemplate', { name, title, badge })
  emit('update:visible', false)
  assistant.open({ query })
}

/** 批量目标：过滤空值、主目标与重复 ID，避免重复下发。 */
const batchIds = computed(() =>
  [...new Set((props.batchUserIds ?? []).filter((id) => id && id !== props.targetUserId))],
)
const batchTargets = computed(() => [...new Set([props.targetUserId, ...batchIds.value].filter(Boolean))])
const batchTargetCount = computed(() => batchTargets.value.length)
const batchLimitExceeded = computed(() => batchTargetCount.value > MAX_BATCH_DIRECTIVE_TARGETS)
const isBatch = computed(() => batchIds.value.length > 0)

const member = computed(() => store.items.find((m) => m.user_id === props.targetUserId) || null)

/**
 * 是否 AI 数字员工工位（任务184/185 复核返工 P2-1）。
 *
 * AI 工位 user_id 形如 `ai:ai_agent:<id>`，它没有人类时间轴与上级批示。
 * 直接请求 /timeline 会被后端正确拒绝并写 rbac.access_denied 审计，
 * 平白制造一条安全告警。完整只读 AI 抽屉归属任务 187，本批先做防护与占位。
 */
const isAISeat = computed(() => {
  if (member.value?.seat_kind && member.value.seat_kind !== 'human') return true
  return props.targetUserId.startsWith('ai:')
})

const aiSeatKindLabel = computed(() =>
  member.value?.seat_kind === 'ai_automation'
    ? t('officeCollaboration.drawer.aiSeat.kindAutomation')
    : t('officeCollaboration.drawer.aiSeat.kindAgent'),
)

const current = computed(() => timeline.value?.current ?? member.value)

const currentTone = computed(() => (current.value ? statusTone(current.value) : 'idle'))

const currentDuration = computed(() => {
  // 读 durationRevision 建立依赖：分钟级定时器递增它即可刷新显示。
  void durationRevision.value
  const since = current.value?.since
  if (!since) return '0'
  return String(durationMinutes(since))
})

const drawerHeader = computed(() => {
  const name = current.value?.user_name || props.targetUserId
  const dept = current.value?.dept_name || ''
  return dept ? `${name} · ${dept}` : name
})

/** 时间轴按今日/近 7 日过滤（后端默认返回近 7 日）。 */
const visibleEvents = computed(() => {
  const all = timeline.value?.events ?? []
  if (timelineRange.value === 'week') return all
  const start = new Date()
  start.setHours(0, 0, 0, 0)
  return all.filter((event) => {
    const at = Date.parse(event.at)
    return Number.isFinite(at) && at >= start.getTime()
  })
})

/** 计数取后端给的今日/近 7 日两组，不自己数事件（后端聚合更全）。 */
const counters = computed(() => timeline.value?.counters)
const counterEvents = computed(() =>
  timelineRange.value === 'today' ? counters.value?.today_events ?? 0 : counters.value?.week_events ?? 0,
)
const counterSearches = computed(() =>
  timelineRange.value === 'today' ? counters.value?.today_searches ?? 0 : counters.value?.week_searches ?? 0,
)
const counterDrafts = computed(() =>
  timelineRange.value === 'today' ? counters.value?.today_drafts ?? 0 : counters.value?.week_drafts ?? 0,
)
const counterQueries = computed(() =>
  timelineRange.value === 'today' ? counters.value?.today_queries ?? 0 : counters.value?.week_queries ?? 0,
)
const counterImages = computed(() =>
  timelineRange.value === 'today' ? counters.value?.today_images ?? 0 : counters.value?.week_images ?? 0,
)
const counterApprovals = computed(() =>
  timelineRange.value === 'today' ? counters.value?.today_approvals ?? 0 : counters.value?.week_approvals ?? 0,
)

function formatTime(iso: string): string {
  const parsed = Date.parse(iso)
  if (!Number.isFinite(parsed)) return ''
  const date = new Date(parsed)
  const hh = String(date.getHours()).padStart(2, '0')
  const mm = String(date.getMinutes()).padStart(2, '0')
  return `${date.getMonth() + 1}/${date.getDate()} ${hh}:${mm}`
}

function directiveTagTheme(status: string) {
  if (status === 'completed') return 'success'
  if (status === 'replied') return 'primary'
  if (status === 'read') return 'warning'
  // 任务194/A105：AI 指令状态配色。
  if (status === 'pending_confirmation') return 'warning'
  if (status === 'executing') return 'primary'
  if (status === 'failed') return 'danger'
  return 'default'
}

function isMyDirective(d: SupervisorDirective): boolean {
  return d.target_user_id === authStore.currentUserId
}

function canCompleteDirective(d: SupervisorDirective): boolean {
  return canSend.value && d.sender_user_id === authStore.currentUserId && d.status === 'replied'
}

let drawerLoadEpoch = 0

/** 拉取抽屉所需的全部数据（时间轴 + 该员工的往来指令）。 */
async function loadAll() {
  if (!props.visible || !props.tenantId || !props.targetUserId) return
  const epoch = ++drawerLoadEpoch
  const targetUser = props.targetUserId
  // AI 工位没有人类时间轴/真人指令：管理员拉只读脱敏运行摘要 + AI 指令；
  // 普通员工（peerMode）跳过管理员专属的 AI 运行摘要（免 403 噪音），仍拉取本人发出的 AI 指令（任务194/A105）。
  if (isAISeat.value) {
    timeline.value = null
    directives.value = []
    timelineLoading.value = false
    directivesLoading.value = false
    if (!props.peerMode) {
      await loadAIActivity(epoch, targetUser)
    } else {
      aiActivity.value = null
      aiActivityError.value = ''
    }
    if (epoch !== drawerLoadEpoch || props.targetUserId !== targetUser) return
    await loadAIDirectives()
    return
  }
  // 任务191/A102 复核返工（P1-2）：员工看人类同僚 → 只展示白名单摘要，
  // 不请求时间轴与真人指令（后端对员工查他人时间轴/发令一律 403，
  // 前端先收范围，避免制造 403 噪音）。
  if (props.peerMode) {
    timeline.value = null
    directives.value = []
    timelineLoading.value = false
    directivesLoading.value = false
    return
  }
  timelineLoading.value = true
  directivesLoading.value = true
  try {
    const [tl, listed] = await Promise.all([
      store.loadTimeline(props.tenantId, targetUser),
      listDirectives(props.tenantId, { target_user_id: targetUser, limit: 20 }),
    ])
    if (epoch !== drawerLoadEpoch || props.targetUserId !== targetUser) return
    timeline.value = tl
    directives.value = listed.data?.items ?? []
  } catch (err: any) {
    if (epoch !== drawerLoadEpoch) return
    MessagePlugin.error(err?.message || t('officeCollaboration.drawer.directiveFailed'))
  } finally {
    if (epoch === drawerLoadEpoch) {
      timelineLoading.value = false
      directivesLoading.value = false
    }
  }
}

/** AI 工位摘要（任务187/A98）：只含脱敏元数据，无提示词/正文。 */
const aiActivity = ref<OfficeAISeatActivity | null>(null)
const aiActivityLoading = ref(false)
const aiActivityError = ref('')

const aiActivities = computed(() => aiActivity.value?.activities ?? [])

/** 拉取 AI 工位近 7 日脱敏运行摘要。 */
async function loadAIActivity(epoch?: number, expectedUser?: string) {
  aiActivityLoading.value = true
  aiActivityError.value = ''
  try {
    const resp = await getOfficeAISeatActivity(
      props.tenantId,
      expectedUser || props.targetUserId,
      store.deptTenantId || undefined,
    )
    if (epoch !== undefined && epoch !== drawerLoadEpoch) return
    aiActivity.value = resp.data
  } catch (err: any) {
    if (epoch !== undefined && epoch !== drawerLoadEpoch) return
    aiActivity.value = null
    // 403 是权限边界（不是缺陷）：给一句明确说明而不是红色报错刷屏。
    const code = err?.status ?? err?.response?.status
    aiActivityError.value =
      code === 403
        ? t('officeCollaboration.aiOffice.forbidden')
        : t('officeCollaboration.aiOffice.loadFailed')
  } finally {
    if (epoch === undefined || epoch === drawerLoadEpoch) {
      aiActivityLoading.value = false
    }
  }
}

/** 活动结果 → 视觉基调（复用抽屉既有的圆点样式）。 */
function aiOutcomeTone(outcome: OfficeAIOutcome): string {
  switch (outcome) {
    case 'success':
      return 'working'
    case 'failed':
    case 'timeout':
      return 'blocked'
    case 'running':
    case 'pending':
      return 'pending_directive'
    default:
      return 'idle'
  }
}

/** 活动时间显示（本地时间，精确到分钟）。 */
function formatAiTime(iso: string): string {
  const parsed = Date.parse(iso)
  if (!Number.isFinite(parsed)) return ''
  return new Date(parsed).toLocaleString()
}

watch(
  () => props.targetUserId,
  () => {
    replyFor.value = ''
    replyText.value = ''
    expandedEvents.value = {}
  },
)

watch(
  () => [props.visible, props.targetUserId, props.tenantId, store.directiveRevision],
  () => {
    if (props.visible) void loadAll()
  },
  { immediate: true },
)

/**
 * 发令。
 *
 * 单发与批量走同一条后端接口：批量是「对每个目标各发一条」而不是
 * broadcast —— broadcast 语义是「整个部门」，而这里用户只勾了几个人，
 * 按勾选逐人下发才符合"我选的是这些人"。单条失败不影响其余，最后汇总提示。
 */
async function send() {
  if (!form.title.trim() || !form.content.trim()) return
  if (batchLimitExceeded.value) {
    MessagePlugin.warning(
      t('officeCollaboration.drawer.batchLimit', { limit: MAX_BATCH_DIRECTIVE_TARGETS }),
    )
    return
  }
  sending.value = true
  const targets = batchTargets.value
  const created: SupervisorDirective[] = []
  let failed = 0
  try {
    for (const target of targets) {
      try {
        const rows = await store.sendDirective(props.tenantId, {
          target_user_id: target,
          directive_type: form.directive_type,
          title: form.title.trim(),
          content: form.content.trim(),
          related_entity_type: form.linkCurrent && current.value ? 'presence' : '',
          related_entity_id: form.linkCurrent && current.value ? current.value.status : '',
        })
        created.push(...rows)
      } catch {
        failed += 1
      }
    }
    if (created.length) {
      MessagePlugin.success(t('officeCollaboration.drawer.directiveSent'))
      for (const row of created) emit('directive-sent', row)
    }
    if (failed) {
      MessagePlugin.error(t('officeCollaboration.drawer.directiveFailed'))
    }
    form.title = ''
    form.content = ''
    await loadAll()
  } finally {
    sending.value = false
  }
}

function toggleEvents(directiveId: string) {
  const next = !expandedEvents.value[directiveId]
  expandedEvents.value = { ...expandedEvents.value, [directiveId]: next }
  if (next && !eventsById.value[directiveId]) {
    void store.loadDirectiveEvents(props.tenantId, directiveId).then((events) => {
      eventsById.value = { ...eventsById.value, [directiveId]: events }
    })
  }
}

function startReply(directiveId: string) {
  const directive = directives.value.find((item) => item.id === directiveId)
  if (!directive || !canReplyToDirective(directive)) return
  replyFor.value = directiveId
  replyText.value = ''
}

async function submitReply(directiveId: string) {
  if (!replyText.value.trim()) return
  replying.value = true
  try {
    await store.ackDirective(props.tenantId, directiveId, 'reply', replyText.value.trim())
    MessagePlugin.success(t('officeCollaboration.drawer.replied'))
    replyFor.value = ''
    replyText.value = ''
    await loadAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.drawer.directiveFailed'))
  } finally {
    replying.value = false
  }
}

async function ack(directiveId: string, action: 'read') {
  try {
    await store.ackDirective(props.tenantId, directiveId, action)
    await loadAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.drawer.directiveFailed'))
  }
}

async function complete(directiveId: string) {
  const directive = directives.value.find((item) => item.id === directiveId)
  if (!directive || !canCompleteDirective(directive) || completingFor.value) return
  completingFor.value = directiveId
  try {
    await store.completeDirective(props.tenantId, directiveId)
    MessagePlugin.success(t('officeCollaboration.drawer.completed'))
    await loadAll()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.drawer.directiveFailed'))
  } finally {
    completingFor.value = ''
  }
}

// 「已持续 N 分钟」每分钟刷新一次。用可见性判断避免抽屉关着还空转。
const durationTimer = window.setInterval(() => {
  if (!props.visible || !current.value) return
  // computed 读的是 Date.now()，替换引用即触发重算。
  durationRevision.value += 1
}, 60_000)

onBeforeUnmount(() => {
  window.clearInterval(durationTimer)
})

// 任务194/A105：AI 工位指令发送与确认逻辑。

/** 任意本部门成员可对本部门共享 AI 工位下发指令（无部门隔离态禁止，目标合法性由后端校验）。 */
const canSendAIDirective = computed(
  () => isAISeat.value && !!authStore.currentUserId && store.scope !== 'unassigned',
)

const aiForm = reactive({
  title: '',
  content: '',
})
const aiSending = ref(false)
const aiDirectives = ref<SupervisorDirective[]>([])
const confirmingFor = ref('')

function resolveAIEntityId(): string {
  if (member.value?.ai_entity_id) return member.value.ai_entity_id
  return props.targetUserId.replace(/^ai:(?:ai_agent|ai_automation):/, '')
}

async function sendAIDirective() {
  if (aiSending.value || !aiForm.title.trim() || !aiForm.content.trim()) return
  aiSending.value = true
  try {
    const seatKind = member.value?.seat_kind === 'ai_automation' ? 'ai_automation' : 'ai_agent'
    const entityId = resolveAIEntityId()
    await store.createAIDirective(props.tenantId, {
      target_kind: seatKind,
      target_entity_id: entityId,
      directive_type: 'instruct',
      title: aiForm.title,
      content: aiForm.content,
    })
    MessagePlugin.success(t('officeCollaboration.drawer.aiDirective.sent'))
    aiForm.title = ''
    aiForm.content = ''
    await loadAIDirectives()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.drawer.directiveFailed'))
  } finally {
    aiSending.value = false
  }
}

async function confirmAIExecution(directiveId: string) {
  if (confirmingFor.value) return
  confirmingFor.value = directiveId
  try {
    await store.confirmAIDirective(props.tenantId, directiveId)
    MessagePlugin.success(t('officeCollaboration.drawer.aiDirective.confirmed'))
    await loadAIDirectives()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.drawer.aiDirective.confirmFailed'))
  } finally {
    confirmingFor.value = ''
  }
}

function jumpToSession(sessionId: string) {
  emit('update:visible', false)
  assistant.setSession(sessionId)
  assistant.open()
}

async function loadAIDirectives() {
  if (!isAISeat.value || !canSendAIDirective.value) return
  try {
    const seatKind = member.value?.seat_kind === 'ai_automation' ? 'ai_automation' : 'ai_agent'
    const entityId = resolveAIEntityId()
    const { data } = await listDirectives(props.tenantId, {
      sender_user_id: authStore.currentUserId,
      target_kind: seatKind,
      target_entity_id: entityId,
      limit: 50,
    })
    aiDirectives.value = (data?.items ?? []).filter(
      (d) => d.target_kind && d.target_kind !== 'human' && d.target_entity_id === entityId,
    )
  } catch {
    aiDirectives.value = []
  }
}
</script>

<style scoped>
.emp-drawer__switcher {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 14px;
  margin-bottom: 12px;
  border-radius: var(--app-radius-xl);
  border: 1.5px solid #fff9f0;
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

.emp-drawer__switcher-label {
  flex: 0 0 auto;
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: #5c4632;
}

.emp-drawer__switcher-select {
  flex: 1 1 auto;
  min-width: 0;
  box-sizing: border-box;
  height: 34px;
  padding: 0 10px;
  border-radius: var(--app-radius-lg);
  border: 1.5px solid #d6c0a4;
  background: #fbf6ee;
  box-shadow: inset 0 1.5px 3px rgba(92, 60, 28, 0.1);
  color: #1e293b;
  font-family: inherit;
  font-size: var(--app-text-sm);
  line-height: 31px;
  cursor: pointer;
}

.emp-drawer {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.emp-drawer__hero {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  border-radius: var(--app-radius-xl);
  border: 1.5px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

.emp-drawer__hero.is-ai {
  background: linear-gradient(
    180deg,
    color-mix(in srgb, var(--app-accent-blue) 12%, var(--td-bg-color-container)) 0%,
    var(--td-bg-color-container) 100%
  );
}

.emp-drawer__hero-medallion {
  flex: none;
  width: 44px;
  height: 44px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--app-radius-lg);
  background: linear-gradient(180deg, #ffba7a 0%, #e07a3c 100%);
  color: #ffffff;
  box-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.55),
    0 3px 0 #b85c24,
    0 6px 12px rgba(184, 92, 36, 0.24);
}

.emp-drawer__hero-medallion.is-ai {
  background: linear-gradient(180deg, #56c2ff 0%, #2575fc 100%);
  box-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.55),
    0 3px 0 #1b56bd,
    0 6px 12px rgba(27, 86, 189, 0.24);
}

.emp-drawer__hero-meta {
  flex: 1;
  min-width: 0;
}

.emp-drawer__hero-name-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.emp-drawer__hero-name {
  font-size: var(--app-text-lg);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.emp-drawer__hero-dept {
  padding: 2px 8px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--app-surface-stroke);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-2xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.emp-drawer__hero-sub {
  margin: 3px 0 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.emp-drawer__hero-status {
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--app-surface-stroke);
  background: var(--td-bg-color-container);
  box-shadow: var(--app-clay-pill-shadow);
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.emp-drawer__block {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.emp-drawer__ai-preview-badges {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.emp-drawer__ai-progress-bar {
  margin: 6px 0 4px;
}

.emp-drawer__ai-preview-summary {
  margin: 4px 0 2px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
  line-height: 1.5;
  word-break: break-word;
}

.emp-drawer__h3 {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.emp-drawer__h3-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.emp-drawer__muted {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

/* 任务187/A98：AI 工位近 7 日成功/失败/执行中计数 */
.emp-drawer__ai-counters {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
  margin-top: 14px;
}

.emp-drawer__ai-counter {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 10px 12px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

.emp-drawer__ai-counter strong {
  font-size: var(--app-text-2xl);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.emp-drawer__ai-counter span {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.emp-drawer__ai-counter.is-success strong {
  color: var(--td-success-color);
}

.emp-drawer__ai-counter.is-failed strong {
  color: var(--td-error-color);
}

.emp-drawer__ai-counter.is-running strong {
  color: var(--td-warning-color);
}

/* AI 活动结果标签 */
.emp-drawer__event-outcome {
  flex: none;
  padding: 1px 8px;
  border-radius: var(--app-radius-pill);
  font-size: var(--app-text-2xs);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
}

.emp-drawer__event-outcome.is-working {
  background: var(--td-success-color-1);
  color: var(--td-success-color-7);
}

.emp-drawer__event-outcome.is-blocked {
  background: var(--td-error-color-1);
  color: var(--td-error-color-7);
}

.emp-drawer__event-outcome.is-pending_directive {
  background: var(--td-warning-color-1);
  color: var(--td-warning-color-7);
}

/* 当前推进卡片：陶土软浮雕圆角盒，底色跟状态基调联动 */
.emp-drawer__current {
  padding: 14px 16px;
  border-radius: var(--app-radius-lg);
  border: 1.5px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

.emp-drawer__current.is-pending_directive,
.emp-drawer__current.is-approval {
  border-color: color-mix(in srgb, var(--td-warning-color) 48%, transparent);
  background: linear-gradient(
    180deg,
    color-mix(in srgb, var(--td-warning-color) 12%, var(--td-bg-color-container)) 0%,
    color-mix(in srgb, var(--td-warning-color) 5%, var(--td-bg-color-container)) 100%
  );
}

.emp-drawer__current.is-blocked {
  border-color: color-mix(in srgb, var(--td-error-color) 48%, transparent);
  background: linear-gradient(
    180deg,
    color-mix(in srgb, var(--td-error-color) 12%, var(--td-bg-color-container)) 0%,
    color-mix(in srgb, var(--td-error-color) 5%, var(--td-bg-color-container)) 100%
  );
}

.emp-drawer__current-head {
  display: flex;
  align-items: center;
  gap: 10px;
}

.emp-drawer__dot {
  width: 9px;
  height: 9px;
  flex: none;
  border-radius: var(--app-radius-pill);
  background: var(--td-text-color-placeholder);
}

.emp-drawer__dot.is-working {
  background: var(--td-success-color);
}

.emp-drawer__dot.is-approval,
.emp-drawer__dot.is-pending_directive {
  background: var(--td-warning-color);
}

.emp-drawer__dot.is-blocked {
  background: var(--td-error-color);
}

.emp-drawer__current-badge {
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.emp-drawer__current-duration {
  margin-left: auto;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.emp-drawer__current-topic {
  margin: 8px 0 0;
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
  word-break: break-word;
}

.emp-drawer__current-pending {
  margin: 8px 0 0;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-warning-color);
}

/* 计数格子：圆润陶土凸起方块 */
.emp-drawer__counters {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 8px;
}

.emp-drawer__counter {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;
  padding: 10px 4px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

.emp-drawer__counter-num {
  font-size: var(--app-text-xl);
  font-weight: 700;
  color: var(--td-text-color-primary);
  line-height: 1.1;
}

.emp-drawer__counter-label {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  text-align: center;
}

/* 时间轴 */
.emp-drawer__timeline {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 2px;
  max-height: 260px;
  overflow-y: auto;
}

.emp-drawer__event {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 6px;
  border-radius: var(--app-radius-sm);
}

.emp-drawer__event:hover {
  background: var(--td-bg-color-container-hover);
}

.emp-drawer__event-kind {
  width: 6px;
  height: 6px;
  flex: none;
  border-radius: var(--app-radius-pill);
  background: var(--td-brand-color);
}

.emp-drawer__event-kind.is-approval {
  background: var(--td-warning-color);
}

.emp-drawer__event-kind.is-image {
  background: var(--td-success-color);
}

.emp-drawer__event-body {
  display: flex;
  flex: 1;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}

.emp-drawer__event-label {
  flex: none;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
}

.emp-drawer__event-topic {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.emp-drawer__event-time {
  flex: none;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

/* 发令表单 */
.emp-drawer__form {
  padding: 14px;
  border-radius: var(--app-radius-xl);
  border: 1.5px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

/* 往来指令 */
.emp-drawer__directives {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.emp-drawer__directive {
  padding: 14px;
  border-radius: var(--app-radius-lg);
  border: 1.5px solid var(--app-surface-stroke);
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

.emp-drawer__directive-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.emp-drawer__directive-type {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.emp-drawer__directive-title {
  flex: 1;
  min-width: 0;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.emp-drawer__directive-time {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.emp-drawer__directive-content {
  margin: 8px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  white-space: pre-wrap;
  word-break: break-word;
}

.emp-drawer__directive-reply {
  margin: 8px 0 0;
  padding: 6px 10px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
}

.emp-drawer__directive-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 8px;
  flex-wrap: wrap;
}

.emp-drawer__reply {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 8px;
}

.emp-drawer__events {
  margin: 8px 0 0;
  padding: 8px 0 0;
  list-style: none;
  border-top: 1px dashed var(--td-component-stroke);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.emp-drawer__event-row {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.emp-drawer__event-row-type {
  flex: none;
  color: var(--td-text-color-primary);
}

.emp-drawer__event-row-channel {
  flex: none;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-placeholder);
}

.emp-drawer__event-row-time {
  margin-left: auto;
  color: var(--td-text-color-placeholder);
}

@media (max-width: 1280px) {
  .emp-drawer__counters {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
</style>
