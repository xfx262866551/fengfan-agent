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
    header="本地文件夹项目工作区"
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
        <h3 class="lp-empty__title">授权本地文件夹，在会话中直接创建与读写项目</h3>
        <p class="lp-empty__desc">
          通过浏览器本地目录授权后，你可以在此直接对本地文件进行<strong>新建、读取、修改、删除</strong>，也可以在对话里让 AI 助手直接帮你生成项目骨架、修改代码或整理文档。文件夹路径与内容仅保留在你的本机浏览器，绝不上报公共办公室大屏。
        </p>
        <div class="lp-empty__actions">
          <button
            v-if="localProject.reconnectableProjectName"
            type="button"
            class="lp-clay-btn is-primary"
            @click="localProject.reconnectSavedFolder()"
          >
            <t-icon name="refresh" size="16px" />
            <span>一键恢复上次项目「{{ localProject.reconnectableProjectName }}」</span>
          </button>
          <button type="button" class="lp-clay-btn is-primary" @click="onPickFolder">
            <t-icon name="folder-add" size="16px" />
            <span>授权本地文件夹（直连读写）</span>
          </button>
          <button type="button" class="lp-clay-pill" @click="triggerFolderUpload">
            <t-icon name="upload" size="14px" />
            <span>导入本地文件夹</span>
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
            placeholder="或输入新项目名称（如 fengfan-demo），直接在会话中创建项目"
            @keydown.enter.prevent="onCreateSessionProject"
          />
          <button type="button" class="lp-clay-pill is-accent" @click="onCreateSessionProject">
            <t-icon name="add" size="14px" />
            <span>在会话中新建项目</span>
          </button>
        </div>
        <div class="lp-empty__rules">
          <span>默认开启「变更前确认」</span>
          <span>删除文件始终需要二次确认</span>
          <span>禁止访问项目目录之外的路径</span>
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
              <span class="lp-toolbar__sub">已授权读写 · 共 {{ localProject.entries.length }} 项</span>
            </div>
            <button type="button" class="lp-clay-pill" @click="localProject.exportProjectZip()">
              <t-icon name="download" size="13px" />
              <span>导出 ZIP</span>
            </button>
            <button type="button" class="lp-clay-pill" @click="onPickFolder">切换目录</button>
            <button type="button" class="lp-clay-pill is-muted" @click="onDisconnect">断开</button>
          </div>

          <div class="lp-modes" role="radiogroup" aria-label="本地项目权限档位">
            <button
              v-for="m in LOCAL_PROJECT_MODE_OPTIONS"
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
                <span>新建文件</span>
              </button>
              <button
                type="button"
                class="lp-clay-pill"
                @click="openCreator('folder')"
              >
                <t-icon name="folder-add" size="14px" />
                <span>新建目录</span>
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
                :placeholder="creatorMode === 'file' ? '相对路径，如 src/app.ts 或 README.md' : '相对目录，如 docs/design'"
                @keydown.enter.prevent="confirmCreate"
              />
              <div class="lp-creator__btns">
                <button type="button" class="lp-clay-pill is-accent" @click="confirmCreate">创建</button>
                <button type="button" class="lp-clay-pill is-muted" @click="creatorMode = null">取消</button>
              </div>
            </div>

            <input
              v-model="treeFilter"
              type="text"
              class="lp-input"
              placeholder="过滤文件名或路径…"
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
                  title="删除（需二次确认）"
                  aria-label="删除"
                  @click.stop="onDeleteEntry(item.path)"
                >
                  <t-icon name="delete" size="13px" />
                </button>
              </div>
              <p v-if="!filteredEntries.length" class="lp-tree__empty">
                目录为空，点击上方「新建文件」或让 AI 助手生成项目结构
              </p>
            </div>
          </aside>

          <!-- 右侧：在线文件查看/编辑器 + 一键唤醒 AI 协同读写 -->
          <section class="lp-editor">
            <div class="lp-editor__head">
              <span class="lp-editor__file">
                {{ activeFilePath || '选择左侧文件查看/编辑，或直接让 AI 助手操作整个项目' }}
              </span>
              <div class="lp-editor__btns">
                <button
                  type="button"
                  class="lp-clay-pill"
                  @click="askAIAboutProject"
                >
                  让助手读写此项目
                </button>
                <button
                  v-if="activeFilePath"
                  type="button"
                  class="lp-clay-btn is-primary is-sm"
                  :disabled="!editorDirty || savingFile"
                  @click="saveActiveFile"
                >
                  {{ savingFile ? '保存中…' : '保存修改' }}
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
              <p>已就绪！现在你可以在对话中直接发送例如：</p>
              <ul>
                <li>「浏览当前本地项目的目录结构，帮我创建一份 <code>README.md</code>」</li>
                <li>「读取项目里的配置文件并帮我补充注释」</li>
                <li>「在 <code>docs/</code> 下新建项目实施方案草稿」</li>
              </ul>
            </div>

            <div v-if="localProject.recentLogs.length" class="lp-logs">
              <span class="lp-logs__label">最近操作：</span>
              <span
                v-for="log in localProject.recentLogs.slice(0, 4)"
                :key="log.id"
                class="lp-logs__item"
              >
                [{{ log.actor === 'ai' ? 'AI' : '手动' }}·{{ log.op }}] {{ log.path }}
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
import { MessagePlugin } from 'tdesign-vue-next'

import { useAssistantStore } from '@/stores/assistant'
import {
  LOCAL_PROJECT_MODE_OPTIONS,
  useLocalProjectStore,
} from '@/stores/localProject'
import type { LocalProjectEntry } from '@/utils/localProjectFs'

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
      MessagePlugin.success(`已创建目录 ${target}`)
    } else {
      const saved = await localProject.userSaveFile(target, '')
      activeFilePath.value = saved
      editorContent.value = ''
      editorDirty.value = false
      MessagePlugin.success(`已新建文件 ${saved}`)
    }
    creatorMode.value = null
    creatorPath.value = ''
  } catch (err: any) {
    MessagePlugin.error(err?.message || '创建失败')
  }
}

async function onSelectEntry(item: LocalProjectEntry) {
  if (item.kind === 'directory') return
  if (item.path === activeFilePath.value) return
  if (editorDirty.value && typeof window !== 'undefined') {
    const discard = window.confirm(`当前文件「${activeFilePath.value}」有未保存的修改，切换文件将丢弃修改，是否继续？`)
    if (!discard) return
  }
  try {
    const content = await localProject.userReadFile(item.path)
    activeFilePath.value = item.path
    editorContent.value = content
    editorDirty.value = false
  } catch (err: any) {
    MessagePlugin.error(err?.message || '读取文件失败')
  }
}

async function saveActiveFile() {
  if (!activeFilePath.value || savingFile.value) return
  savingFile.value = true
  try {
    await localProject.userSaveFile(activeFilePath.value, editorContent.value)
    editorDirty.value = false
    MessagePlugin.success(`已保存 ${activeFilePath.value}`)
  } catch (err: any) {
    MessagePlugin.error(err?.message || '保存失败')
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
      MessagePlugin.success(`已删除 ${path}`)
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || '删除失败')
  }
}

function askAIAboutProject() {
  const prompt = activeFilePath.value
    ? `我已关联本地项目文件夹「${localProject.projectName}」，请使用 local_project_read 读取「${activeFilePath.value}」并给出分析或改进建议。`
    : `我已关联本地项目文件夹「${localProject.projectName}」，请先使用 local_project_list 查看项目目录结构，并询问我希望新建或修改哪些文件。`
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
