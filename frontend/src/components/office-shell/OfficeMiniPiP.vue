<template>
  <!--
    任务193/A104（D4）：重型管理页的悬浮迷你窗。

    全屏页打开时办公室缩成右下角一个小窗，点一下就能回到办公室。**功能骨架版**
    ——精细视觉留任务 195。

    三条纪律：
      1. 只做「返回办公室」这一个动作，不做内容预览（预览会带来隐私与性能问题）；
      2. 位置固定右下角，不遮挡页面主内容区（避开 TDesign 的固定按钮位）；
      3. 全屏期间 3D 渲染已暂停（见 OfficeScene.setPaused），迷你窗不重开渲染。
  -->
  <div class="office-mini-pip" role="complementary" :aria-label="label">
    <button type="button" class="office-mini-pip__button" @click="back">
      <span class="office-mini-pip__badge">{{ iconText }}</span>
      <span class="office-mini-pip__text">{{ label }}</span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

const { t, te } = useI18n()
const router = useRouter()

const label = computed(() =>
  te('officeShell.miniPip.backToOffice') ? t('officeShell.miniPip.backToOffice') : '返回办公室',
)
/**
 * 徽标用一个中性字，避免引入新图标资源。
 * 取品牌首字「帆」——与登录页、HUD 的品牌标识一致。
 */
const iconText = '帆'

function back() {
  // 回办公室首页：旧深链（当前全屏页）仍在浏览器历史里，后退即可回来。
  void router.push('/platform/office')
}
</script>

<style scoped>
.office-mini-pip {
  position: absolute;
  right: 24px;
  bottom: 24px;
  /* 与办公室壳层共用层级令牌；任务 190 建立的 40 档面向浮层。 */
  z-index: var(--z-office-overlay);
  pointer-events: auto;
}

.office-mini-pip__button {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-3);
  border: 1.5px solid var(--app-surface-stroke, var(--td-component-stroke));
  border-radius: var(--app-radius-pill);
  background: var(--app-surface-glass, var(--td-bg-color-container));
  backdrop-filter: blur(14px);
  box-shadow:
    0 2px 0 color-mix(in srgb, var(--td-text-color-primary) 7%, transparent),
    0 8px 24px color-mix(in srgb, var(--td-text-color-primary) 12%, transparent);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-sm);
  font-weight: 600;
  cursor: pointer;
  transition: transform var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;
}

.office-mini-pip__button:hover {
  transform: translateY(-2px);
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
}

.office-mini-pip__badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: var(--app-radius-pill);
  background: var(--td-brand-color);
  color: var(--td-text-color-anti);
  font-weight: 600;
  font-size: var(--app-text-xs);
}

.office-mini-pip__text {
  white-space: nowrap;
}
</style>
