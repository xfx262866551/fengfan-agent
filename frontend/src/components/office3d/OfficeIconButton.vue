<template>
  <button
    ref="btnRef"
    type="button"
    class="office-icon-btn"
    :class="[`is-${variant}`, `is-${size}`]"
    :disabled="disabled"
    :aria-label="shortcut ? `${label} (${shortcut})` : label"
    @pointerenter="onPointerEnter"
    @pointerleave="hideTooltip"
    @pointerdown="hideTooltip"
    @focus="onPointerEnter"
    @blur="hideTooltip"
    @click="onClick"
  >
    <svg
      class="office-icon-btn__svg"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width="2.15"
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
    >
      <!-- 新增部门 / 加号 -->
      <template v-if="icon === 'plus'">
        <path d="M12 5v14M5 12h14" />
      </template>
      <!-- 新增员工 -->
      <template v-else-if="icon === 'user-plus'">
        <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
        <circle cx="9" cy="7" r="4" />
        <path d="M19 8v6M16 11h6" />
      </template>
      <!-- 编辑 -->
      <template v-else-if="icon === 'edit'">
        <path d="M12 20h9" />
        <path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z" />
      </template>
      <!-- 删除（危险操作） -->
      <template v-else-if="icon === 'trash'">
        <path d="M3 6h18" />
        <path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" />
        <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6" />
        <path d="M10 11v6M14 11v6" />
      </template>
      <!-- 调动部门 -->
      <template v-else-if="icon === 'transfer'">
        <path d="M17 3l4 4-4 4" />
        <path d="M3 7h18" />
        <path d="M7 21l-4-4 4-4" />
        <path d="M21 17H3" />
      </template>
      <!-- 重置等距视角 -->
      <template v-else-if="icon === 'reset'">
        <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
        <path d="M3 3v5h5" />
      </template>
      <!-- 聚焦选中目标 -->
      <template v-else-if="icon === 'focus'">
        <circle cx="12" cy="12" r="3" />
        <path d="M12 2v3M12 19v3M2 12h3M19 12h3" />
      </template>
      <!-- 日间光影 -->
      <template v-else-if="icon === 'sun'">
        <circle cx="12" cy="12" r="4" />
        <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" />
      </template>
      <!-- 夜间光影 -->
      <template v-else-if="icon === 'moon'">
        <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79Z" />
      </template>
      <!-- 3D 等距视图 -->
      <template v-else-if="icon === 'view-3d'">
        <path d="M12 3l8 4.5v9L12 21l-8-4.5v-9L12 3Z" />
        <path d="M12 12l8-4.5M12 12v9M12 12L4 7.5" />
      </template>
      <!-- 2D 平面蓝图 -->
      <template v-else-if="icon === 'view-2d'">
        <rect x="3" y="3" width="18" height="18" rx="2" />
        <path d="M3 9h18M9 9v12" />
      </template>
      <!-- 列表视图 -->
      <template v-else-if="icon === 'view-list'">
        <path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01" />
      </template>
      <!-- AI 统一助手 -->
      <template v-else-if="icon === 'sparkles'">
        <path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3Z" />
        <path d="M19 16l.8 2.2L22 19l-2.2.8L19 22l-.8-2.2L16 19l2.2-.8L19 16Z" />
      </template>
      <!-- 个人控制台 -->
      <template v-else-if="icon === 'console'">
        <circle cx="12" cy="8" r="4" />
        <path d="M4 20c1.8-3.6 5-5.5 8-5.5s6.2 1.9 8 5.5" />
      </template>
      <!-- 本地项目工作区 -->
      <template v-else-if="icon === 'folder'">
        <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2Z" />
      </template>
      <!-- 指令追溯台账 -->
      <template v-else-if="icon === 'ledger'">
        <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8Z" />
        <path d="M14 2v6h6M8 13h8M8 17h5" />
      </template>
      <!-- 左侧部门抽屉开关 -->
      <template v-else-if="icon === 'panel-left'">
        <rect x="3" y="3" width="18" height="18" rx="2" />
        <path d="M9 3v18" />
      </template>
      <!-- 右侧详情抽屉开关 -->
      <template v-else-if="icon === 'panel-right'">
        <rect x="3" y="3" width="18" height="18" rx="2" />
        <path d="M15 3v18" />
      </template>
      <!-- 状态：工作中 -->
      <template v-else-if="icon === 'working'">
        <rect x="3" y="4" width="18" height="12" rx="2" />
        <path d="M8 20h8M12 16v4" />
      </template>
      <!-- 状态：休息咖啡 -->
      <template v-else-if="icon === 'break'">
        <path d="M17 8h1a4 4 0 1 1 0 8h-1" />
        <path d="M3 8h14v7a4 4 0 0 1-4 4H7a4 4 0 0 1-4-4V8Z" />
        <path d="M6 2v3M10 2v3M14 2v3" />
      </template>
      <!-- 状态：会议讨论 -->
      <template v-else-if="icon === 'meeting'">
        <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2Z" />
      </template>
      <!-- 状态：离线 -->
      <template v-else-if="icon === 'offline'">
        <path d="M18.36 6.64a9 9 0 1 1-12.73 0" />
        <path d="M12 2v10" />
      </template>
      <!-- AI 数字员工（独立机器人图标） -->
      <template v-else-if="icon === 'bot'">
        <rect x="4" y="8" width="16" height="12" rx="4" />
        <path d="M12 3v5M9 3h6" />
        <circle cx="9.5" cy="14" r="1.3" fill="currentColor" />
        <circle cx="14.5" cy="14" r="1.3" fill="currentColor" />
        <path d="M2 13h2M20 13h2" />
      </template>
      <!-- 企业品牌外观配置 -->
      <template v-else-if="icon === 'palette'">
        <circle cx="13.5" cy="6.5" r=".5" fill="currentColor" />
        <circle cx="17.5" cy="10.5" r=".5" fill="currentColor" />
        <circle cx="8.5" cy="7.5" r=".5" fill="currentColor" />
        <circle cx="6.5" cy="12.5" r=".5" fill="currentColor" />
        <path d="M12 2C6.5 2 2 6.5 2 12s4.5 10 10 10c.93 0 1.65-.75 1.65-1.69 0-.43-.18-.84-.44-1.13-.29-.29-.44-.65-.44-1.13a1.65 1.65 0 0 1 1.67-1.67H16.5c3.05 0 5.5-2.45 5.5-5.5C22 6.05 17.5 2 12 2Z" />
      </template>
      <!-- 下发批示 / AI 派单交互 -->
      <template v-else-if="icon === 'directive'">
        <path d="M22 2L11 13" />
        <path d="M22 2l-7 20-4-9-9-4 20-7Z" />
      </template>
      <!-- 复制账号凭证 -->
      <template v-else-if="icon === 'copy'">
        <rect x="9" y="9" width="13" height="13" rx="2" />
        <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
      </template>
      <!-- 部门管理员权限盾牌 -->
      <template v-else-if="icon === 'shield'">
        <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10Z" />
        <path d="M9 12l2 2 4-4" />
      </template>
      <!-- 恢复启用已封存部门 -->
      <template v-else-if="icon === 'restore'">
        <path d="M3 7v6h6" />
        <path d="M21 17a9 9 0 0 0-15-6.7L3 13" />
      </template>
      <!-- 确认勾号 -->
      <template v-else-if="icon === 'check'">
        <path d="M20 6L9 17l-5-5" />
      </template>
      <!-- 关闭叉号 -->
      <template v-else>
        <path d="M18 6L6 18M6 6l12 12" />
      </template>
    </svg>
  </button>

  <Teleport to="body">
    <div
      v-if="tipVisible"
      class="office-dark-tooltip"
      :class="`is-${tipPlacement}`"
      :style="{ left: `${tipPos.x}px`, top: `${tipPos.y}px` }"
      role="tooltip"
    >
      <span class="office-dark-tooltip__text">{{ label }}</span>
      <kbd v-if="shortcut" class="office-dark-tooltip__kbd">{{ shortcut }}</kbd>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { onBeforeUnmount, reactive, ref } from 'vue'

export type OfficeIconName =
  | 'plus'
  | 'user-plus'
  | 'bot'
  | 'palette'
  | 'directive'
  | 'copy'
  | 'shield'
  | 'restore'
  | 'edit'
  | 'trash'
  | 'transfer'
  | 'reset'
  | 'focus'
  | 'sun'
  | 'moon'
  | 'view-3d'
  | 'view-2d'
  | 'view-list'
  | 'sparkles'
  | 'console'
  | 'folder'
  | 'ledger'
  | 'panel-left'
  | 'panel-right'
  | 'working'
  | 'break'
  | 'meeting'
  | 'offline'
  | 'check'
  | 'close'

const props = withDefaults(
  defineProps<{
    icon: OfficeIconName
    label: string
    shortcut?: string
    variant?: 'default' | 'primary' | 'danger' | 'active' | 'ghost'
    size?: 'sm' | 'md' | 'lg'
    disabled?: boolean
  }>(),
  {
    variant: 'default',
    size: 'md',
    disabled: false,
  },
)

const emit = defineEmits<{
  (e: 'click', ev: MouseEvent): void
}>()

const btnRef = ref<HTMLButtonElement | null>(null)
const tipVisible = ref(false)
const tipPlacement = ref<'top' | 'bottom'>('top')
const tipPos = reactive({ x: 0, y: 0 })
let hoverTimer: number | null = null

function clearHoverTimer() {
  if (hoverTimer !== null) {
    window.clearTimeout(hoverTimer)
    hoverTimer = null
  }
}

function onPointerEnter() {
  if (props.disabled) return
  clearHoverTimer()
  hoverTimer = window.setTimeout(() => {
    const el = btnRef.value
    if (!el || !el.isConnected) return
    const rect = el.getBoundingClientRect()
    const placeBottom = rect.top < 56
    tipPlacement.value = placeBottom ? 'bottom' : 'top'
    tipPos.x = Math.min(window.innerWidth - 16, Math.max(16, rect.left + rect.width / 2))
    tipPos.y = placeBottom ? rect.bottom + 8 : rect.top - 8
    tipVisible.value = true
  }, 300)
}

function hideTooltip() {
  clearHoverTimer()
  tipVisible.value = false
}

function onClick(ev: MouseEvent) {
  hideTooltip()
  if (!props.disabled) {
    emit('click', ev)
  }
}

onBeforeUnmount(() => {
  hideTooltip()
})
</script>

<style scoped>
.office-icon-btn {
  position: relative;
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border-radius: var(--app-radius-lg);
  border: 1.5px solid var(--office-btn-border, #fffaf2);
  background: var(--office-btn-bg, linear-gradient(180deg, #ffffff 0%, #f6ebdc 52%, #e9d5bc 100%));
  color: var(--office-btn-fg, #3b2f24);
  box-shadow: var(
    --office-btn-shadow,
    inset 0 2.5px 1.5px rgba(255, 255, 255, 0.98),
    inset 0 -3.5px 5px rgba(154, 115, 74, 0.28),
    0 4.5px 0 #c2a582,
    0 9px 18px rgba(56, 34, 12, 0.2),
    0 3px 6px rgba(56, 34, 12, 0.12)
  );
  cursor: pointer;
  outline: none;
  overflow: hidden;
  transition:
    transform var(--app-motion-instant) ease,
    box-shadow var(--app-motion-fast) ease,
    border-color var(--app-motion-fast) ease,
    background var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;
}

/* 顶部柔和曲面高光罩，强化 3D 浮雕釉面/拉丝金属立体触感 */
.office-icon-btn::before {
  content: '';
  position: absolute;
  inset: 1px 2px auto 2px;
  height: 46%;
  border-radius: var(--app-radius-md) var(--app-radius-md) 50% 50%;
  background: var(
    --office-btn-sheen,
    linear-gradient(180deg, rgba(255, 255, 255, 0.72) 0%, rgba(255, 255, 255, 0) 100%)
  );
  pointer-events: none;
}

.office-icon-btn.is-sm {
  width: 38px;
  height: 38px;
  border-radius: var(--app-radius-lg);
}

.office-icon-btn.is-md {
  width: 44px;
  height: 44px;
  border-radius: var(--app-radius-xl);
}

.office-icon-btn.is-lg {
  width: 48px;
  height: 48px;
  border-radius: var(--app-radius-xl);
}

.office-icon-btn__svg {
  position: relative;
  z-index: 1;
  width: 22px;
  height: 22px;
  filter: var(--office-btn-icon-shadow, drop-shadow(0 1px 0 rgba(255, 255, 255, 0.65)));
  transition: transform var(--app-motion-fast) ease;
}

.office-icon-btn.is-sm .office-icon-btn__svg {
  width: 20px;
  height: 20px;
}

.office-icon-btn.is-lg .office-icon-btn__svg {
  width: 24px;
  height: 24px;
}

/* hover 立体微抬 + 图标放大 1.1 倍；active 实体键帽按压回弹 */
.office-icon-btn:hover:not(:disabled) {
  transform: translateY(-2px);
  border-color: var(--office-btn-hover-border, #ffffff);
  background: var(
    --office-btn-hover-bg,
    linear-gradient(180deg, #ffffff 0%, #fbf3e8 55%, #f0dfc8 100%)
  );
  color: var(--office-btn-hover-fg, #2563eb);
  box-shadow: var(
    --office-btn-hover-shadow,
    inset 0 2.5px 2px rgba(255, 255, 255, 0.99),
    inset 0 -3.5px 5px rgba(154, 115, 74, 0.24),
    0 5.5px 0 #bda07c,
    0 12px 22px rgba(59, 130, 246, 0.2),
    0 5px 10px rgba(56, 34, 12, 0.16)
  );
}

.office-icon-btn:hover:not(:disabled) .office-icon-btn__svg {
  transform: scale(1.1);
}

.office-icon-btn:active:not(:disabled) {
  transform: translateY(3px) scale(0.97);
  box-shadow: var(
    --office-btn-active-shadow,
    inset 0 2px 3px rgba(86, 58, 32, 0.22),
    0 1.5px 0 #c2a582,
    0 2px 5px rgba(56, 34, 12, 0.16)
  );
}

.office-icon-btn.is-primary {
  border-color: #93c5fd;
  background: linear-gradient(180deg, #82b8ff 0%, #4b8bf7 52%, #2e6de8 100%);
  color: #ffffff;
  box-shadow:
    inset 0 2.5px 1.5px rgba(255, 255, 255, 0.65),
    inset 0 -3.5px 5px rgba(24, 62, 178, 0.42),
    0 4.5px 0 #1e49b2,
    0 10px 20px rgba(37, 99, 235, 0.34);
}

.office-icon-btn.is-primary .office-icon-btn__svg {
  filter: drop-shadow(0 1px 1px rgba(15, 38, 110, 0.4));
}

.office-icon-btn.is-primary:hover:not(:disabled) {
  color: #ffffff;
  border-color: #bfdbfe;
  background: linear-gradient(180deg, #93c4ff 0%, #5694fb 52%, #2964df 100%);
  box-shadow:
    inset 0 2.5px 2px rgba(255, 255, 255, 0.72),
    inset 0 -3.5px 5px rgba(24, 62, 178, 0.44),
    0 5.5px 0 #193f9e,
    0 12px 24px rgba(37, 99, 235, 0.42);
}

.office-icon-btn.is-primary:active:not(:disabled) {
  box-shadow:
    inset 0 2px 3px rgba(20, 50, 140, 0.45),
    0 1.5px 0 #1e49b2,
    0 3px 8px rgba(37, 99, 235, 0.28);
}

.office-icon-btn.is-active {
  border-color: #93c5fd;
  background: linear-gradient(180deg, #f4f9ff 0%, #e0eeff 52%, #cfe3fe 100%);
  color: #1d4ed8;
  box-shadow:
    inset 0 2.5px 1.5px rgba(255, 255, 255, 0.94),
    inset 0 -3px 4px rgba(59, 130, 246, 0.24),
    0 4.5px 0 #8ab8f8,
    0 9px 18px rgba(37, 99, 235, 0.22);
}

.office-icon-btn.is-ghost {
  border-color: var(--office-btn-ghost-border, rgba(213, 191, 163, 0.58));
  background: var(
    --office-btn-ghost-bg,
    linear-gradient(180deg, rgba(255, 254, 251, 0.92) 0%, rgba(240, 224, 203, 0.92) 100%)
  );
  color: var(--office-btn-fg, #4a3b2c);
  box-shadow: var(
    --office-btn-ghost-shadow,
    inset 0 2px 1px rgba(255, 255, 255, 0.88),
    inset 0 -2.5px 4px rgba(154, 115, 74, 0.2),
    0 3.5px 0 rgba(196, 168, 134, 0.82),
    0 6px 12px rgba(56, 34, 12, 0.12)
  );
}

.office-icon-btn.is-ghost:hover:not(:disabled) {
  border-color: var(--office-btn-hover-border, #ffffff);
  background: var(
    --office-btn-hover-bg,
    linear-gradient(180deg, #ffffff 0%, #f4e6d4 100%)
  );
  color: var(--office-btn-hover-fg, #2563eb);
}

/* 危险操作（删除）：珊瑚陶土立体键帽 */
.office-icon-btn.is-danger {
  color: #dc2626;
  border-color: #fecdd3;
  background: linear-gradient(180deg, #fff7f7 0%, #ffe4e7 54%, #ffd0d5 100%);
  box-shadow:
    inset 0 2.5px 1.5px rgba(255, 255, 255, 0.94),
    inset 0 -3px 4px rgba(225, 29, 72, 0.2),
    0 4.5px 0 #df8c91,
    0 9px 18px rgba(185, 28, 28, 0.18);
}

.office-icon-btn.is-danger:hover:not(:disabled) {
  color: #b91c1c;
  border-color: #fda4af;
  background: linear-gradient(180deg, #ffecef 0%, #fecdd3 100%);
  box-shadow:
    inset 0 2.5px 1.5px rgba(255, 255, 255, 0.94),
    inset 0 -3px 4px rgba(225, 29, 72, 0.24),
    0 5.5px 0 #d57980,
    0 11px 22px rgba(220, 38, 38, 0.26);
}

.office-icon-btn:disabled {
  opacity: 0.42;
  cursor: not-allowed;
}

/* 规范 §6：黑色半透明圆角气泡，锚定按钮上方/下方 8px，绝不遮挡操作区 */
.office-dark-tooltip {
  position: fixed;
  z-index: var(--z-toast);
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  border-radius: var(--app-radius-md);
  background: rgba(15, 23, 42, 0.88);
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
  border: 1px solid rgba(255, 255, 255, 0.14);
  box-shadow: 0 8px 20px rgba(15, 23, 42, 0.28);
  color: #f8fafc;
  font-size: var(--app-text-xs);
  font-weight: 500;
  line-height: 1.2;
  white-space: nowrap;
  pointer-events: none;
}

.office-dark-tooltip.is-top {
  transform: translate(-50%, -100%);
}

.office-dark-tooltip.is-bottom {
  transform: translate(-50%, 0);
}

.office-dark-tooltip__kbd {
  padding: 2px 5px;
  border-radius: var(--app-radius-xs);
  background: rgba(255, 255, 255, 0.16);
  color: #e2e8f0;
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-2xs);
  line-height: 1;
}
</style>
