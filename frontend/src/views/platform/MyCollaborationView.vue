<template>
  <div class="myco">
    <div class="myco__content">
      <header class="myco__header">
        <div>
          <h2>{{ t('officeCollaboration.myCollaboration.title') }}</h2>
          <p class="myco__desc">{{ t('officeCollaboration.myCollaboration.description') }}</p>
        </div>
        <t-button size="small" variant="outline" :loading="loading" @click="reload">
          {{ t('officeCollaboration.myCollaboration.refresh') }}
        </t-button>
      </header>

      <t-alert v-if="loadError" theme="error" :message="loadError" class="myco__alert" />
      <t-alert
        v-if="directiveMissing"
        theme="warning"
        :message="t('officeCollaboration.myCollaboration.directiveNotFound')"
        class="myco__alert"
      />

      <!-- 我当前正在推进 -->
      <section class="myco__card">
        <h3 class="myco__h3">{{ t('officeCollaboration.myCollaboration.currentTitle') }}</h3>
        <div v-if="current" class="myco__current" :class="`is-${currentTone}`">
          <span class="myco__dot" :class="`is-${currentTone}`"></span>
          <span class="myco__current-badge">{{ current.screen_badge }}</span>
          <span class="myco__current-topic">{{ current.topic_label }}</span>
          <span class="myco__current-duration">
            {{ t('officeCollaboration.drawer.currentDuration', { duration: currentDuration }) }}
          </span>
        </div>
        <p v-else class="myco__muted">{{ t('officeCollaboration.drawer.currentEmpty') }}</p>
      </section>

      <!-- 待我确认的批示 -->
      <section class="myco__card">
        <div class="myco__h3-row">
          <h3 class="myco__h3">{{ t('officeCollaboration.myCollaboration.inboxTitle') }}</h3>
          <t-tag v-if="pendingCount > 0" theme="warning" variant="light" size="small">
            {{ t('officeCollaboration.myCollaboration.pendingCount', { count: pendingCount }) }}
          </t-tag>
        </div>

        <ul v-if="inbox.length" class="myco__inbox">
          <li
            v-for="d in inbox"
            :id="`myco-directive-${d.id}`"
            :key="d.id"
            class="myco__directive"
            :class="{ 'is-highlighted': highlightedDirectiveId === d.id }"
          >
            <div class="myco__directive-head">
              <t-tag size="small" variant="light" :theme="statusTheme(d.status)">
                {{ t(`officeCollaboration.drawer.statusLabels.${d.status}`) }}
              </t-tag>
              <span class="myco__directive-type">
                {{ t(`officeCollaboration.drawer.types.${d.directive_type}`) }}
              </span>
              <span class="myco__directive-title">{{ d.title }}</span>
              <span class="myco__directive-time">{{ formatTime(d.sent_at) }}</span>
            </div>
            <p class="myco__directive-content">{{ d.content }}</p>
            <p v-if="d.reply_summary" class="myco__directive-reply">{{ d.reply_summary }}</p>
            <div class="myco__directive-actions">
              <t-button
                v-if="d.status === 'sent' || d.status === 'delivered'"
                size="small"
                variant="outline"
                @click="markRead(d.id)"
              >
                {{ t('officeCollaboration.myCollaboration.read') }}
              </t-button>
              <t-button
                v-if="canReplyToDirective(d)"
                size="small"
                theme="primary"
                @click="startReply(d.id)"
              >
                {{ t('officeCollaboration.myCollaboration.reply') }}
              </t-button>
            </div>
            <div v-if="replyFor === d.id && canReplyToDirective(d)" class="myco__reply">
              <t-textarea
                v-model="replyText"
                :autosize="{ minRows: 2, maxRows: 4 }"
                :placeholder="t('officeCollaboration.myCollaboration.replyPlaceholder')"
              />
              <t-button
                size="small"
                theme="primary"
                :loading="replying"
                :disabled="!replyText.trim()"
                @click="submitReply(d.id)"
              >
                {{ t('officeCollaboration.myCollaboration.replySubmit') }}
              </t-button>
            </div>
          </li>
        </ul>
        <p v-else class="myco__muted">{{ t('officeCollaboration.myCollaboration.inboxEmpty') }}</p>
      </section>

      <!-- 我近 7 日的推进 -->
      <section class="myco__card">
        <h3 class="myco__h3">{{ t('officeCollaboration.myCollaboration.timelineTitle') }}</h3>
        <ul v-if="events.length" class="myco__timeline">
          <li v-for="event in events" :key="event.id" class="myco__event">
            <span class="myco__event-kind" :class="`is-${event.kind}`"></span>
            <span class="myco__event-label">{{ event.label }}</span>
            <span class="myco__event-topic">{{ event.topic_label }}</span>
            <span class="myco__event-time">{{ formatTime(event.at) }}</span>
          </li>
        </ul>
        <p v-else class="myco__muted">{{ t('officeCollaboration.drawer.timelineEmpty') }}</p>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'

import { canReplyToDirective, type SupervisorDirective } from '@/api/officeCollaboration'
import { useAuthStore } from '@/stores/auth'
import { useOfficeCollaborationStore } from '@/stores/officeCollaboration'
import { durationMinutes, statusTone } from '@/components/office3d/officeSceneModel'

// 任务183/A94（R8.3）：普通员工的「我的协同与批示」精简视图。
//
// 与管理员 3D 办公室的区别是**范围**：这里只有本人——
// 本人当前推进、本人收到的上级批示、本人近 7 日时间轴。
// 没有同事列表、没有部门切换、没有全公司计数，也就不存在越权面；
// 后端对员工调用 /presence 与 /timeline(本人) 本来就只返回本人。

const { t } = useI18n()
const route = useRoute()
const authStore = useAuthStore()
const store = useOfficeCollaborationStore()

const loading = ref(false)
const loadError = ref('')
const timeline = ref<Awaited<ReturnType<typeof store.loadTimeline>>>(null)
const inbox = ref<SupervisorDirective[]>([])
const pendingCount = ref(0)
const replyFor = ref('')
const replyText = ref('')
const replying = ref(false)
const highlightedDirectiveId = ref('')
const directiveMissing = ref(false)
const hasLoaded = ref(false)
let refreshTimer: number | null = null

const tenantId = computed(() => authStore.effectiveTenantId ?? 0)
const myUserId = computed(() => authStore.currentUserId)

const current = computed(() => timeline.value?.current ?? null)
const currentTone = computed(() => (current.value ? statusTone(current.value) : 'idle'))
const events = computed(() => timeline.value?.events ?? [])
const currentDuration = computed(() => {
  const since = current.value?.since
  return since ? String(durationMinutes(since)) : '0'
})

function formatTime(iso: string): string {
  const parsed = Date.parse(iso)
  if (!Number.isFinite(parsed)) return ''
  const date = new Date(parsed)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getMonth() + 1}/${date.getDate()} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function statusTheme(status: string) {
  if (status === 'completed') return 'success'
  if (status === 'replied') return 'primary'
  if (status === 'read') return 'warning'
  return 'default'
}

function syncDirectiveHighlight() {
  const raw = route.query.directive_id
  highlightedDirectiveId.value = Array.isArray(raw) ? String(raw[0] || '') : String(raw || '')
}

async function focusHighlightedDirective() {
  await nextTick()
  if (!highlightedDirectiveId.value) return
  document.getElementById(`myco-directive-${highlightedDirectiveId.value}`)?.scrollIntoView({
    behavior: 'smooth',
    block: 'center',
  })
}

function updateDirectiveMissing() {
  directiveMissing.value =
    hasLoaded.value &&
    !!highlightedDirectiveId.value &&
    !inbox.value.some((item) => item.id === highlightedDirectiveId.value)
}

/** SSE 帧可能高频到达，用一个尾随节流窗口刷新待办与时间轴。 */
function scheduleRefresh() {
  if (refreshTimer !== null) return
  refreshTimer = window.setTimeout(() => {
    refreshTimer = null
    void reload()
  }, 300)
}

watch(() => route.query.directive_id, syncDirectiveHighlight, { immediate: true })
watch(highlightedDirectiveId, () => {
  updateDirectiveMissing()
  void focusHighlightedDirective()
})
watch(inbox, () => {
  updateDirectiveMissing()
  if (highlightedDirectiveId.value) void focusHighlightedDirective()
})
watch(
  [() => store.directiveRevision, () => store.lastUpdatedAt],
  scheduleRefresh,
)

async function reload() {
  if (!tenantId.value || !myUserId.value) return
  loading.value = true
  loadError.value = ''
  try {
    const [tl, box] = await Promise.all([
      store.loadTimeline(tenantId.value, myUserId.value),
      store.loadInbox(tenantId.value, 500),
    ])
    timeline.value = tl
    inbox.value = box.items
    pendingCount.value = box.pendingCount
    hasLoaded.value = true
    updateDirectiveMissing()
  } catch (err: any) {
    loadError.value = err?.message || t('officeCollaboration.myCollaboration.loadFailed')
  } finally {
    loading.value = false
  }
}

async function markRead(directiveId: string) {
  try {
    await store.ackDirective(tenantId.value, directiveId, 'read')
    await reload()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.myCollaboration.loadFailed'))
  }
}

function startReply(directiveId: string) {
  const directive = inbox.value.find((item) => item.id === directiveId)
  if (!directive || !canReplyToDirective(directive)) return
  replyFor.value = directiveId
  replyText.value = ''
}

async function submitReply(directiveId: string) {
  if (!replyText.value.trim()) return
  replying.value = true
  try {
    await store.ackDirective(tenantId.value, directiveId, 'reply', replyText.value.trim())
    MessagePlugin.success(t('officeCollaboration.myCollaboration.replied'))
    replyFor.value = ''
    replyText.value = ''
    await reload()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.myCollaboration.loadFailed'))
  } finally {
    replying.value = false
  }
}

// 员工本人也要收到「有新的批示」的实时更新：复用同一套 SSE（后端按本人裁剪）。
// 任务184/185 复核返工 P1-1：先取一次本人 presence 快照作为基线，
// 之后 SSE 帧才能做「pending 下降」对比；也避免首帧初始化后多触发一次刷新。
onMounted(async () => {
  store.setDept(0)
  await store.load(tenantId.value)
  await reload()
  await focusHighlightedDirective()
  store.startStream(tenantId.value, 0)
})

onBeforeUnmount(() => {
  if (refreshTimer !== null) {
    window.clearTimeout(refreshTimer)
    refreshTimer = null
  }
  store.stopStream()
})
</script>

<style scoped>
.myco {
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  overflow-y: auto;
  padding: var(--app-space-5) 28px var(--app-space-8);
  box-sizing: border-box;
  background: var(--app-surface-page, var(--td-bg-color-page));
}

.myco__content {
  max-width: 1180px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.myco__header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.myco__header h2 {
  margin: 0 0 6px;
  font-size: var(--app-text-4xl);
}

.myco__desc {
  margin: 0;
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
}

.myco__alert {
  margin: 0;
}

.myco__card {
  padding: 16px 18px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.myco__h3 {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.myco__h3-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.myco__muted {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.myco__current {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
}

.myco__current.is-pending_directive,
.myco__current.is-approval {
  background: color-mix(in srgb, var(--td-warning-color) 8%, var(--td-bg-color-container));
}

.myco__current.is-blocked {
  background: color-mix(in srgb, var(--td-error-color) 8%, var(--td-bg-color-container));
}

.myco__dot {
  width: 9px;
  height: 9px;
  flex: none;
  border-radius: var(--app-radius-pill);
  background: var(--td-text-color-placeholder);
}

.myco__dot.is-working {
  background: var(--td-success-color);
}

.myco__dot.is-approval,
.myco__dot.is-pending_directive {
  background: var(--td-warning-color);
}

.myco__dot.is-blocked {
  background: var(--td-error-color);
}

.myco__current-badge {
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.myco__current-topic {
  flex: 1;
  min-width: 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.myco__current-duration {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.myco__inbox {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.myco__directive {
  padding: 12px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
}

.myco__directive.is-highlighted {
  border-color: var(--td-brand-color);
  background: color-mix(in srgb, var(--td-brand-color) 8%, var(--td-bg-color-container));
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--td-brand-color) 16%, transparent);
}

.myco__directive-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.myco__directive-type {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.myco__directive-title {
  flex: 1;
  min-width: 0;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.myco__directive-time {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.myco__directive-content {
  margin: 8px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  white-space: pre-wrap;
  word-break: break-word;
}

.myco__directive-reply {
  margin: 8px 0 0;
  padding: 6px 10px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
}

.myco__directive-actions {
  display: flex;
  gap: 8px;
  margin-top: 8px;
}

.myco__reply {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 8px;
}

.myco__timeline {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 2px;
  max-height: 320px;
  overflow-y: auto;
}

.myco__event {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 6px;
  border-radius: var(--app-radius-sm);
}

.myco__event:hover {
  background: var(--td-bg-color-container-hover);
}

.myco__event-kind {
  width: 6px;
  height: 6px;
  flex: none;
  border-radius: var(--app-radius-pill);
  background: var(--td-brand-color);
}

.myco__event-kind.is-approval {
  background: var(--td-warning-color);
}

.myco__event-kind.is-image {
  background: var(--td-success-color);
}

.myco__event-label {
  flex: none;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
}

.myco__event-topic {
  flex: 1;
  min-width: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.myco__event-time {
  flex: none;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

@media (max-width: 1280px) {
  .myco {
    padding: 20px;
  }
}
</style>
