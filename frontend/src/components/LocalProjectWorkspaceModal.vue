<template>
  <!--
    本地文件夹项目工作区管理器（LocalProjectWorkspaceModal）。
    采用陶土 3D（Claymorphism）视觉质感，提供：
      1. 浏览器原生文件夹授权（showDirectoryPicker）与三档权限切换（变更前确认 / 自主读写 / 完全访问）；
      2. 可视化本地目录浏览、新建文件、新建子目录、在线编辑保存、强制二次确认删除（完整本地增删查改 CRUD）；
      3. 一键把当前本地项目或指定文件交由会话助手分析、生成代码或重构。
  -->
  <t-dialog
    :visible="localProject.workspaceVisible"
    :header="lp.modal.header"
    :width="isMobile ? '358px' : '920px'"
    placement="center"
    attach="body"
    :footer="false"
    @close="localProject.workspaceVisible = false"
  >
    <div class="lp-modal">
      <!-- 未授权空态：引导选择本地文件夹创建会话项目 -->
      <div v-if="!localProject.hasProject" class="lp-empty">
        <div class="lp-empty__medallion">
          <t-icon name="folder-open" size="30px" />
        </div>
        <h3 class="lp-empty__title">{{ lp.modal.emptyTitle }}</h3>
        <p class="lp-empty__desc">
          {{ lp.modal.emptyDescPrefix }}<strong>{{ lp.modal.emptyDescStrong }}</strong>{{ lp.modal.emptyDescSuffix }}
        </p>
        <div class="lp-empty__actions">
          <button
            v-if="localProject.reconnectableProjectName"
            type="button"
            class="lp-clay-btn is-primary"
            @click="localProject.reconnectSavedFolder()"
          >
            <t-icon name="refresh" size="16px" />
            <span>{{ fmtLocalProject(lp.modal.reconnectBtn, { name: localProject.reconnectableProjectName }) }}</span>
          </button>
          <button type="button" class="lp-clay-btn is-primary" @click="onPickFolder">
            <t-icon name="folder-add" size="16px" />
            <span>{{ lp.modal.authorizeBtn }}</span>
          </button>
          <button type="button" class="lp-clay-pill" @click="triggerFolderUpload">
            <t-icon name="upload" size="14px" />
            <span>{{ lp.modal.importBtn }}</span>
          </button>
          <input
            ref="folderUploadRef"
            type="file"
            webkitdirectory
            multiple
            hidden
            @change="onFolderFilesSelected"
          />
        </div>
        <div class="lp-empty__quick-create">
          <input
            v-model="newProjectName"
            type="text"
            class="lp-input lp-empty__name-input"
            :placeholder="lp.modal.quickCreatePlaceholder"
            @keydown.enter.prevent="onCreateSessionProject"
          />
          <button type="button" class="lp-clay-pill is-accent" @click="onCreateSessionProject">
            <t-icon name="add" size="14px" />
            <span>{{ lp.modal.quickCreateBtn }}</span>
          </button>
        </div>
        <div class="lp-empty__rules">
          <span>{{ lp.modal.ruleConfirm }}</span>
          <span>{{ lp.modal.ruleDelete }}</span>
          <span>{{ lp.modal.ruleSandbox }}</span>
        </div>
      </div>

      <!-- 已授权工作区：顶栏档位切换 + 左树右编辑器完整 CRUD -->
      <template v-else>
        <div class="lp-toolbar">
          <div class="lp-toolbar__project">
            <span class="lp-toolbar__icon">
              <t-icon name="folder-open" size="18px" />
            </span>
            <div class="lp-toolbar__meta">
              <span class="lp-toolbar__name">{{ localProject.projectName }}</span>
              <span class="lp-toolbar__sub">{{ fmtLocalProject(lp.modal.boundSub, { count: localProject.entries.length }) }}</span>
            </div>
            <button type="button" class="lp-clay-pill" @click="localProject.exportProjectZip()">
              <t-icon name="download" size="13px" />
              <span>{{ lp.modal.exportZipBtn }}</span>
            </button>
            <button type="button" class="lp-clay-pill" @click="onPickFolder">{{ lp.modal.switchDirBtn }}</button>
            <button type="button" class="lp-clay-pill is-muted" @click="onDisconnect">{{ lp.modal.disconnectBtn }}</button>
          </div>

          <div class="lp-modes" role="radiogroup" :aria-label="lp.modal.modesAriaLabel">
            <button
              v-for="m in modeOptions"
              :key="m.value"
              type="button"
              role="radio"
              class="lp-mode-pill"
              :class="{ 'is-active': localProject.accessMode === m.value }"
              :aria-checked="localProject.accessMode === m.value"
              :title="m.desc"
              @click="localProject.setAccessMode(m.value)"
            >
              {{ m.label }}
            </button>
          </div>
        </div>

        <div class="lp-workbench">
          <!-- 左侧：目录树 + 新建文件/目录 + 搜索 -->
          <aside class="lp-sidebar">
            <div class="lp-sidebar__actions">
              <button
                type="button"
                class="lp-clay-pill is-accent"
                @click="openCreator('file')"
              >
                <t-icon name="file-add" size="14px" />
                <span>{{ lp.modal.newFileBtn }}</span>
              </button>
              <button
                type="button"
                class="lp-clay-pill"
                @click="openCreator('folder')"
              >
                <t-icon name="folder-add" size="14px" />
                <span>{{ lp.modal.newFolderBtn }}</span>
              </button>
              <button
                type="button"
                class="lp-clay-pill"
                :disabled="localProject.loadingEntries"
                @click="localProject.refreshEntries()"
              >
                <t-icon name="refresh" size="14px" />
              </button>
            </div>

            <div v-if="creatorMode" class="lp-creator">
              <input
                v-model="creatorPath"
                type="text"
                class="lp-input"
                :placeholder="creatorMode === 'file' ? lp.modal.filePathPlaceholder : lp.modal.folderPathPlaceholder"
                @keydown.enter.prevent="confirmCreate"
              />
              <div class="lp-creator__btns">
                <button type="button" class="lp-clay-pill is-accent" @click="confirmCreate">{{ lp.modal.createBtn }}</button>
                <button type="button" class="lp-clay-pill is-muted" @click="creatorMode = null">{{ lp.modal.cancelBtn }}</button>
              </div>
            </div>

            <input
              v-model="treeFilter"
              type="text"
              class="lp-input"
              :placeholder="lp.modal.filterPlaceholder"
            />

            <div class="lp-tree">
              <div
                v-for="item in filteredEntries"
                :key="`${item.kind}:${item.path}`"
                class="lp-tree__row"
                :class="{ 'is-active': activeFilePath === item.path }"
              >
                <button
                  type="button"
                  class="lp-tree__main"
                  @click="onSelectEntry(item)"
                >
                  <t-icon :name="item.kind === 'directory' ? 'folder' : 'file'" size="14px" />
                  <span class="lp-tree__path">{{ item.path }}</span>
                </button>
                <button
                  type="button"
                  class="lp-tree__del"
                  :title="lp.modal.deleteTitle"
                  :aria-label="lp.modal.deleteAriaLabel"
                  @click.stop="onDeleteEntry(item.path)"
                >
                  <t-icon name="delete" size="13px" />
                </button>
              </div>
              <p v-if="!filteredEntries.length" class="lp-tree__empty">
                {{ lp.modal.emptyDirHint }}
              </p>
            </div>
          </aside>

          <!-- 右侧：在线文件查看/编辑器 + 一键唤醒 AI 协同读写 -->
          <section class="lp-editor">
            <div class="lp-editor__head">
              <span class="lp-editor__file">
                {{ activeFilePath || lp.modal.selectFileHint }}
              </span>
              <div class="lp-editor__btns">
                <button
                  type="button"
                  class="lp-clay-pill"
                  @click="askAIAboutProject"
                >
                  {{ lp.modal.askAIBtn }}
                </button>
                <button
                  v-if="activeFilePath"
                  type="button"
                  class="lp-clay-btn is-primary is-sm"
                  :disabled="!editorDirty || savingFile"
                  @click="saveActiveFile"
                >
                  {{ savingFile ? lp.modal.savingBtn : lp.modal.saveBtn }}
                </button>
              </div>
            </div>

            <textarea
              v-if="activeFilePath"
              v-model="editorContent"
              class="lp-editor__textarea"
              spellcheck="false"
              @input="editorDirty = true"
            ></textarea>
            <div v-else class="lp-editor__placeholder">
              <p>{{ lp.modal.readyTitle }}</p>
              <ul>
                <li>{{ lp.modal.samplePrompt1Prefix }}<code>README.md</code>{{ lp.modal.samplePrompt1Suffix }}</li>
                <li>{{ lp.modal.samplePrompt2 }}</li>
                <li>{{ lp.modal.samplePrompt3Prefix }}<code>docs/</code>{{ lp.modal.samplePrompt3Suffix }}</li>
              </ul>
            </div>

            <div v-if="localProject.recentLogs.length" class="lp-logs">
              <span class="lp-logs__label">{{ lp.modal.recentLogsLabel }}</span>
              <span
                v-for="log in localProject.recentLogs.slice(0, 4)"
                :key="log.id"
                class="lp-logs__item"
              >
                [{{ log.actor === 'ai' ? 'AI' : lp.modal.actorManual }}·{{ log.op }}] {{ log.path }}
              </span>
            </div>
          </section>
        </div>
      </template>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'

import { fmtLocalProject, getLocalProjectCopy } from '@/i18n/localProjectCopy'
import { useAssistantStore } from '@/stores/assistant'
import {
  getLocalProjectModeOptions,
  useLocalProjectStore,
} from '@/stores/localProject'
import type { LocalProjectEntry } from '@/utils/localProjectFs'

const { locale } = useI18n()
const lp = computed(() => getLocalProjectCopy(locale.value))
const modeOptions = computed(() => getLocalProjectModeOptions(locale.value))
const localProject = useLocalProjectStore()
const assistant = useAssistantStore()

const isMobile = computed(
  () => typeof window !== 'undefined' && window.innerWidth < 768,
)

const treeFilter = ref('')
const creatorMode = ref<'file' | 'folder' | null>(null)
const creatorPath = ref('')
const activeFilePath = ref('')
const editorContent = ref('')
const editorDirty = ref(false)
const savingFile = ref(false)
const newProjectName = ref('')
const folderUploadRef = ref<HTMLInputElement | null>(null)

const filteredEntries = computed(() => {
  const q = treeFilter.value.trim().toLowerCase()
  if (!q) return localProject.entries
  return localProject.entries.filter((e) => e.path.toLowerCase().includes(q))
})

async function onPickFolder() {
  const ok = await localProject.authorizeFolder()
  if (ok) {
    activeFilePath.value = ''
    editorContent.value = ''
    editorDirty.value = false
  }
}

function triggerFolderUpload() {
  folderUploadRef.value?.click()
}

async function onFolderFilesSelected(ev: Event) {
  const input = ev.target as HTMLInputElement | null
  if (!input?.files?.length) return
  const ok = await localProject.importDirectoryFiles(input.files)
  input.value = ''
  if (ok) {
    activeFilePath.value = ''
    editorContent.value = ''
    editorDirty.value = false
  }
}

async function onCreateSessionProject() {
  const ok = await localProject.createSessionProject(newProjectName.value.trim() || 'fengfan-local-demo')
  if (ok) {
    newProjectName.value = ''
    activeFilePath.value = 'README.md'
    editorContent.value = await localProject.userReadFile('README.md')
    editorDirty.value = false
  }
}

function onDisconnect() {
  localProject.disconnectProject()
  activeFilePath.value = ''
  editorContent.value = ''
  editorDirty.value = false
}

function openCreator(mode: 'file' | 'folder') {
  creatorMode.value = mode
  creatorPath.value = ''
}

async function confirmCreate() {
  const target = creatorPath.value.trim()
  if (!target) return
  try {
    if (creatorMode.value === 'folder') {
      await localProject.userCreateFolder(target)
      MessagePlugin.success(fmtLocalProject(lp.value.modal.createdDirToast, { path: target }))
    } else {
      const saved = await localProject.userSaveFile(target, '')
      activeFilePath.value = saved
      editorContent.value = ''
      editorDirty.value = false
      MessagePlugin.success(fmtLocalProject(lp.value.modal.createdFileToast, { path: saved }))
    }
    creatorMode.value = null
    creatorPath.value = ''
  } catch (err: any) {
    MessagePlugin.error(err?.message || lp.value.modal.createFailedToast)
  }
}

async function onSelectEntry(item: LocalProjectEntry) {
  if (item.kind === 'directory') return
  if (item.path === activeFilePath.value) return
  if (editorDirty.value && typeof window !== 'undefined') {
    const discard = window.confirm(fmtLocalProject(lp.value.modal.unsavedConfirm, { path: activeFilePath.value }))
    if (!discard) return
  }
  try {
    const content = await localProject.userReadFile(item.path)
    activeFilePath.value = item.path
    editorContent.value = content
    editorDirty.value = false
  } catch (err: any) {
    MessagePlugin.error(err?.message || lp.value.modal.readFailedToast)
  }
}

async function saveActiveFile() {
  if (!activeFilePath.value || savingFile.value) return
  savingFile.value = true
  try {
    await localProject.userSaveFile(activeFilePath.value, editorContent.value)
    editorDirty.value = false
    MessagePlugin.success(fmtLocalProject(lp.value.modal.savedToast, { path: activeFilePath.value }))
  } catch (err: any) {
    MessagePlugin.error(err?.message || lp.value.modal.saveFailedToast)
  } finally {
    savingFile.value = false
  }
}

async function onDeleteEntry(path: string) {
  try {
    const deleted = await localProject.userDeleteEntry(path)
    if (deleted) {
      if (activeFilePath.value === path) {
        activeFilePath.value = ''
        editorContent.value = ''
        editorDirty.value = false
      }
      MessagePlugin.success(fmtLocalProject(lp.value.modal.deletedToast, { path }))
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || lp.value.modal.deleteFailedToast)
  }
}

function askAIAboutProject() {
  const prompt = activeFilePath.value
    ? fmtLocalProject(lp.value.modal.askAIPromptWithFile, { project: localProject.projectName, file: activeFilePath.value })
    : fmtLocalProject(lp.value.modal.askAIPromptWorkspace, { project: localProject.projectName })
  localProject.workspaceVisible = false
  assistant.open({ query: prompt })
}
</script>

<style scoped>
.lp-modal {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);
}

.lp-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: var(--app-space-3);
  padding: var(--app-space-6) var(--app-space-4);
  border-radius: var(--app-radius-xl);
  background: linear-gradient(180deg, #fffdf9 0%, #f6ede0 100%);
  border: 1px solid #e6d5bf;
  box-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.92),
    inset 0 -3px 6px rgba(176, 140, 102, 0.14),
    0 5px 0 #dfd0bc;
}

.lp-empty__medallion {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 64px;
  height: 64px;
  border-radius: var(--app-radius-xl);
  background: linear-gradient(180deg, #ffb86c 0%, #e07a5f 100%);
  color: #ffffff;
  box-shadow:
    inset 0 3px 3px rgba(255, 255, 255, 0.5),
    0 5px 0 #b8563d,
    0 10px 20px rgba(184, 86, 61, 0.24);
}

.lp-empty__title {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.lp-empty__desc {
  margin: 0;
  max-width: 620px;
  font-size: var(--app-text-sm);
  line-height: 1.65;
  color: var(--td-text-color-secondary);
}

.lp-empty__rules {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: var(--app-space-3);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.lp-empty__actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
}

.lp-empty__quick-create {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  width: 100%;
  max-width: 540px;
}

.lp-empty__name-input {
  flex: 1 1 280px;
}

.lp-clay-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  height: 38px;
  padding: 0 var(--app-space-4);
  border: 0;
  border-radius: var(--app-radius-pill);
  font-family: inherit;
  font-size: var(--app-text-sm);
  font-weight: 700;
  cursor: pointer;
}

.lp-clay-btn.is-sm {
  height: 30px;
  padding: 0 var(--app-space-3);
  font-size: var(--app-text-xs);
}

.lp-clay-btn.is-primary {
  background: linear-gradient(180deg, #4f86f7 0%, #2563eb 100%);
  color: #ffffff;
  box-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.45),
    0 4px 0 #1d4ed8,
    0 8px 16px rgba(37, 99, 235, 0.24);
}

.lp-clay-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.lp-clay-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid #e2d3bf;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #ffffff 0%, #f6eee2 100%);
  box-shadow:
    inset 0 1px 1px rgba(255, 255, 255, 0.9),
    0 2px 0 #dfd0bc;
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}

.lp-clay-pill.is-accent {
  border-color: color-mix(in srgb, var(--td-brand-color) 35%, #e2d3bf);
  color: var(--td-brand-color);
}

.lp-clay-pill.is-muted {
  color: var(--td-text-color-secondary);
}

.lp-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--app-space-3);
  padding: var(--app-space-3);
  border-radius: var(--app-radius-xl);
  background: linear-gradient(180deg, #fffdf9 0%, #f6eee2 100%);
  border: 1px solid #e5d5c0;
  box-shadow: 0 3px 0 #dfd0bc;
}

.lp-toolbar__project {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.lp-toolbar__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border-radius: var(--app-radius-md);
  background: linear-gradient(180deg, #ffb86c 0%, #e07a5f 100%);
  color: #ffffff;
  box-shadow: 0 2px 0 #b8563d;
}

.lp-toolbar__meta {
  display: flex;
  flex-direction: column;
}

.lp-toolbar__name {
  font-size: var(--app-text-base);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.lp-toolbar__sub {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.lp-modes {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px;
  border-radius: var(--app-radius-pill);
  background: #ede3d4;
}

.lp-mode-pill {
  height: 26px;
  padding: 0 12px;
  border: 0;
  border-radius: var(--app-radius-pill);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  cursor: pointer;
}

.lp-mode-pill.is-active {
  background: linear-gradient(180deg, #4f86f7 0%, #2563eb 100%);
  color: #ffffff;
  box-shadow: 0 2px 0 #1d4ed8;
}

.lp-workbench {
  display: grid;
  grid-template-columns: 280px minmax(0, 1fr);
  gap: var(--app-space-3);
  min-height: 380px;
}

.lp-sidebar,
.lp-editor {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  padding: var(--app-space-3);
  border-radius: var(--app-radius-xl);
  border: 1px solid #e5d5c0;
  background: var(--td-bg-color-container);
  min-width: 0;
}

.lp-sidebar__actions,
.lp-creator__btns,
.lp-editor__btns {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.lp-creator {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: var(--app-space-2);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
}

.lp-input {
  width: 100%;
  height: 30px;
  padding: 0 var(--app-space-2);
  box-sizing: border-box;
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  outline: none;
}

.lp-input:focus {
  border-color: var(--td-brand-color);
}

.lp-tree {
  flex: 1 1 auto;
  max-height: 290px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.lp-tree__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px;
  padding: 2px 6px;
  border-radius: var(--app-radius-sm);
}

.lp-tree__row:hover,
.lp-tree__row.is-active {
  background: color-mix(in srgb, var(--td-brand-color) 10%, var(--td-bg-color-secondarycontainer));
}

.lp-tree__main {
  flex: 1 1 auto;
  min-width: 0;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 0;
  border: 0;
  background: transparent;
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  text-align: left;
  cursor: pointer;
}

.lp-tree__path {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lp-tree__del {
  flex: 0 0 auto;
  border: 0;
  background: transparent;
  color: var(--td-text-color-placeholder);
  cursor: pointer;
  padding: 2px 4px;
  border-radius: var(--app-radius-xs);
}

.lp-tree__del:hover {
  color: var(--td-error-color);
  background: color-mix(in srgb, var(--td-error-color) 12%, transparent);
}

.lp-tree__empty {
  margin: var(--app-space-4) 0;
  text-align: center;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.lp-editor__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
  padding-bottom: var(--app-space-2);
  border-bottom: 1px solid var(--td-component-stroke);
}

.lp-editor__file {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lp-editor__textarea {
  flex: 1 1 auto;
  width: 100%;
  min-height: 260px;
  padding: var(--app-space-2);
  box-sizing: border-box;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-primary);
  font-family: var(--td-font-family-mono);
  font-size: var(--app-text-xs);
  line-height: 1.55;
  resize: vertical;
  outline: none;
}

.lp-editor__placeholder {
  flex: 1 1 auto;
  display: flex;
  flex-direction: column;
  justify-content: center;
  padding: var(--app-space-4);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.lp-logs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.lp-logs__item {
  padding: 1px 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
}

@media (max-width: 767px) {
  .lp-workbench {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
