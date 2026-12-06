<template>
  <button
    type="button"
    class="lp-trigger"
    :class="{
      'is-bound': localProject.hasProject,
      'is-reconnect': !localProject.hasProject && Boolean(localProject.reconnectableProjectName),
    }"
    :title="
      localProject.hasProject
        ? `当前本地项目：${localProject.projectName}（点击管理本地文件增删查改与权限档位）`
        : localProject.reconnectableProjectName
          ? `点击一键恢复上次本地项目「${localProject.reconnectableProjectName}」读写授权`
          : '关联本地文件夹创建项目，支持在会话中直接对本地文件增删查改'
    "
    @mousedown.prevent
    @click="onTriggerClick"
  >
    <t-icon :name="localProject.hasProject ? 'folder-open' : 'folder-add'" size="14px" />
    <span class="lp-trigger__text">
      {{
        localProject.hasProject
          ? localProject.projectName
          : localProject.reconnectableProjectName
            ? `恢复 ${localProject.reconnectableProjectName}`
            : '本地项目'
      }}
    </span>
    <span v-if="localProject.hasProject" class="lp-trigger__dot" aria-hidden="true"></span>
  </button>
</template>

<script setup lang="ts">
import { useLocalProjectStore } from '@/stores/localProject'

const localProject = useLocalProjectStore()

async function onTriggerClick() {
  if (!localProject.hasProject && localProject.reconnectableProjectName) {
    const ok = await localProject.reconnectSavedFolder()
    if (!ok) localProject.openWorkspaceModal()
    return
  }
  localProject.openWorkspaceModal()
}
</script>

<style scoped>
.lp-trigger {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  max-width: 168px;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--app-motion-fast) ease,
    border-color var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;
}

.lp-trigger:hover {
  border-color: var(--td-brand-color);
  background: var(--td-bg-color-secondarycontainer-hover);
  color: var(--td-brand-color);
}

.lp-trigger.is-bound {
  border-color: color-mix(in srgb, var(--td-success-color) 42%, var(--td-component-border));
  background: color-mix(in srgb, var(--td-success-color) 12%, var(--td-bg-color-container));
  color: var(--td-text-color-primary);
}

.lp-trigger.is-reconnect {
  border-color: color-mix(in srgb, var(--td-warning-color) 45%, var(--td-component-border));
  background: color-mix(in srgb, var(--td-warning-color) 12%, var(--td-bg-color-container));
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
