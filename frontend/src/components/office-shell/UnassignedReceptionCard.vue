<template>
  <!--
    任务191/A102（决策 2 方案 A）：无部门用户的「临时接待工位」卡片。

    场景：用户被移出部门 / 部门被停用 / 新注册还没加入部门。此时办公室
    会返回 `scope: "unassigned"`（任务 190 的隔离态），页面上一个人都没有。
    这张卡负责解释"为什么空"并给出**申请加入部门**的入口（复用 8-42）。

    助手在同状态下会拒绝企业业务操作并说明原因（见 officeShell.welcome 文案）。
  -->
  <section class="reception" data-guide="office-unassigned-reception">
    <span class="reception__badge" aria-hidden="true">
      <t-icon name="user-add" size="26px" />
    </span>
    <h3 class="reception__title">{{ t('officeShell.reception.title') }}</h3>
    <p class="reception__hint">{{ t('officeShell.reception.hint') }}</p>
    <div class="reception__actions">
      <t-button theme="primary" :loading="applying" @click="openJoin">
        {{ t('officeShell.reception.join') }}
      </t-button>
      <t-button variant="outline" @click="startOnboardingChat">
        {{ ui.reception.startOnboardingBtn }}
      </t-button>
      <t-button variant="text" @click="openProfileSettings">
        {{ ui.reception.editProfileBtn }}
      </t-button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { openOnboardingDialogue } from '@/config/contextualGuides'
import { getOfficeUiCopy } from '@/i18n/officeUiCopy'

const { t, locale } = useI18n()
const ui = computed(() => getOfficeUiCopy(locale.value))
const router = useRouter()
const applying = ref(false)

/**
 * 入部申请：复用既有 8-42 的部门选择/申请页（`/onboarding/workspace`
 * 在无空间时承担该职责；已有空间但无部门的用户走「组织架构」页的
 * 入部申请入口）。这里直接跳到组织的加入页，不新造流程。
 */
function openJoin() {
  applying.value = true
  try {
    router.push('/onboarding/workspace')
  } finally {
    applying.value = false
  }
}

/** 开启针对待入驻新号的定制化 AI 助手入驻引导对话（含 3 步入驻清单）。 */
function startOnboardingChat() {
  openOnboardingDialogue()
}

function openProfileSettings() {
  router.push('/platform/settings?section=userprofile')
}
</script>

<style scoped>
/* 任务195/A106：暖陶土临时接待工位卡片，兼顾桌面端与 390×844 移动端。 */
.reception {
  position: absolute;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  z-index: var(--office-z-hud, 20);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--app-space-2);
  width: min(440px, calc(100vw - 32px));
  padding: var(--app-space-6) var(--app-space-5);
  text-align: center;
  border: 1px solid color-mix(in srgb, #c8643c 24%, var(--td-component-stroke));
  border-radius: var(--app-radius-xl);
  background: color-mix(in srgb, var(--td-bg-color-container) 92%, color-mix(in srgb, #e5c3a6 16%, transparent));
  backdrop-filter: blur(14px);
  box-shadow: 0 12px 32px color-mix(in srgb, #5a3825 14%, transparent);
}

.reception__badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 52px;
  height: 52px;
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, #c8643c 14%, var(--td-bg-color-secondarycontainer));
  color: #c8643c;
  margin-bottom: var(--app-space-1);
}

.reception__title {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.reception__hint {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  line-height: 1.65;
}

.reception__actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: var(--app-space-2);
  margin-top: var(--app-space-3);
}
</style>
