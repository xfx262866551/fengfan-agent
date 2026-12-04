<template>
  <button
    type="button"
    class="lp-trigger"
    :class="{ 'is-bound': localProject.hasProject }"
    :title="
      localProject.hasProject
        ? `当前本地项目：${localProject.projectName}（点击管理本地文件增删查改与权限档位）`
        : '关联本地文件夹创建项目，支持在会话中直接对本地文件增删查改'
    "
    @mousedown.prevent
    @click="localProject.openWorkspaceModal()"
  >
    <t-icon :name="localProject.hasProject ? 'folder-open' : 'folder-add'" size="14px" />
    <span class="lp-trigger__text">
      {{ localProject.hasProject ? localProject.projectName : '本地项目' }}
    </span>
    <span v-if="localProject.hasProject" class="lp-trigger__dot" aria-hidden="true"></span>
  </button>
</template>

<script setup lang="ts">
import { useLocalProjectStore } from '@/stores/localProject'

const localProject = useLocalProjectStore()
</script>

<style scoped>
.lp-trigger {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid #e2d3bf;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #ffffff 0%, #f6eee2 100%);
  box-shadow:
    inset 0 1px 1px rgba(255, 255, 255, 0.9),
    0 2px 0 #dfd0bc;
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  max-width: 168px;
  white-space: nowrap;
  cursor: pointer;
}

.lp-trigger:hover {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
}

.lp-trigger.is-bound {
  border-color: color-mix(in srgb, var(--td-success-color) 42%, #e2d3bf);
  background: color-mix(in srgb, var(--td-success-color) 10%, var(--td-bg-color-container));
  color: var(--td-text-color-primary);
}

.lp-trigger__text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lp-trigger__dot {
  flex: 0 0 auto;
  width: 6px;
  height: 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-success-color);
}
</style>
