<template>
  <div
    v-if="isVisible"
    class="wk-watermark-overlay"
    data-watermark-active="true"
    :data-watermark-label="watermarkText"
    :style="overlayStyle"
    aria-hidden="true"
  />
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useWatermark } from '@/composables/useWatermark'
import { useAuthStore } from '@/stores/auth'

const props = withDefaults(
  defineProps<{
    enabledOverride?: boolean
    userLabelOverride?: string
    timestampOverride?: string
  }>(),
  {
    enabledOverride: undefined,
    userLabelOverride: '',
    timestampOverride: '',
  },
)

const { state, loadWatermarkSetting, resetWatermarkState } = useWatermark()
const authStore = useAuthStore()

const now = ref(new Date())
let timer: ReturnType<typeof setInterval> | null = null

function formatTimestamp(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function escapeXml(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;')
}

const isVisible = computed(() => {
  if (props.enabledOverride !== undefined) {
    return props.enabledOverride
  }
  return state.enabled
})

const userLabel = computed(() => {
  if (props.userLabelOverride) return props.userLabelOverride
  // Prioritize the current logged-in auth user; only fall back to state cache when ownerUserId matches.
  const activeIdentity =
    authStore.user?.username ||
    authStore.user?.email ||
    authStore.currentUserId
  if (activeIdentity) {
    return activeIdentity
  }
  if (!authStore.currentUserId || state.ownerUserId === authStore.currentUserId) {
    return state.displayName || state.email || 'FengFan'
  }
  return 'FengFan'
})

const watermarkText = computed(() => {
  const ts = props.timestampOverride || formatTimestamp(now.value)
  return `${userLabel.value}  ${ts}`
})

const overlayStyle = computed(() => {
  const safe = escapeXml(watermarkText.value)
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="200">` +
    `<g transform="translate(160,100) rotate(-24)">` +
    `<text x="0" y="0" text-anchor="middle" fill="rgba(100,116,139,0.18)" ` +
    `font-family="system-ui,-apple-system,sans-serif" font-size="13">${safe}</text>` +
    `</g></svg>`
  return {
    backgroundImage: `url("data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}")`,
  }
})

function refreshOnFocusOrVisible() {
  if (props.enabledOverride !== undefined) return
  if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return
  const uid = authStore.currentUserId || ''
  if (uid) {
    void loadWatermarkSetting(false, uid)
  }
}

watch(
  () => authStore.currentUserId,
  (nextUid, prevUid) => {
    if (nextUid !== prevUid) {
      resetWatermarkState()
      if (props.enabledOverride === undefined && nextUid) {
        void loadWatermarkSetting(true, nextUid)
      }
    }
  },
)

onMounted(() => {
  if (props.enabledOverride === undefined) {
    void loadWatermarkSetting(false, authStore.currentUserId || '')
  }
  if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
    window.addEventListener('focus', refreshOnFocusOrVisible)
  }
  if (typeof document !== 'undefined' && typeof document.addEventListener === 'function') {
    document.addEventListener('visibilitychange', refreshOnFocusOrVisible)
  }
  timer = setInterval(() => {
    now.value = new Date()
  }, 30000)
})

onUnmounted(() => {
  if (typeof window !== 'undefined' && typeof window.removeEventListener === 'function') {
    window.removeEventListener('focus', refreshOnFocusOrVisible)
  }
  if (typeof document !== 'undefined' && typeof document.removeEventListener === 'function') {
    document.removeEventListener('visibilitychange', refreshOnFocusOrVisible)
  }
  if (timer) {
    clearInterval(timer)
    timer = null
  }
})
</script>

<style scoped>
.wk-watermark-overlay {
  position: absolute;
  inset: 0;
  pointer-events: none;
  user-select: none;
  z-index: 40;
  background-repeat: repeat;
  background-position: 0 0;
  overflow: hidden;
}
</style>
