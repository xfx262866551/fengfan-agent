import { computed, ref, shallowRef, watch } from 'vue'
import { defineStore } from 'pinia'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'

import { useAuthStore } from '@/stores/auth'
import i18n from '@/i18n'
import { fmtLocalProject, getLocalProjectCopy } from '@/i18n/localProjectCopy'
import {
  clearPersistedDirectoryHandle,
  createInMemoryDirectoryHandle,
  createProjectFolder,
  deleteProjectEntry,
  editProjectFile,
  isSensitiveCredentialProjectPath,
  listProjectEntries,
  loadPersistedDirectoryHandle,
  readFullProjectFile,
  readProjectFileSlice,
  readRawProjectBlob,
  savePersistedDirectoryHandle,
  searchProjectText,
  shouldSkipImportedRelativePath,
  writeProjectFile,
  type LocalProjectEntry,
  type MinimalDirectoryHandle,
} from '@/utils/localProjectFs'

/**
 * 提案 §9 三档本地项目权限（删除在任何档位一律强制二次确认）：
 *   - confirm：变更前确认（默认；读取/列表自动放行，新建/编辑弹出确认窗）
 *   - auto_edit：自主读写（读取/新建/编辑自动执行，删除仍二次确认）
 *   - full_access：完全访问（项目目录内批量读写建目录免确认，删除仍二次确认）
 */
export type LocalProjectAccessMode = 'confirm' | 'auto_edit' | 'full_access'

export interface LocalProjectOperationLog {
  id: string
  op: 'list' | 'read' | 'write' | 'edit' | 'delete' | 'mkdir'
  path: string
  actor: 'ai' | 'user'
  time: string
}

const MODE_STORAGE_KEY = 'weknora:local-project-access-mode:v1'

function readSavedMode(): LocalProjectAccessMode {
  try {
    const v = localStorage.getItem(MODE_STORAGE_KEY)
    if (v === 'confirm' || v === 'auto_edit' || v === 'full_access') return v
  } catch {
    // ignore
  }
  return 'confirm'
}

function lpCopy() {
  const loc = String((i18n?.global?.locale as any)?.value || 'zh-CN')
  return getLocalProjectCopy(loc)
}

export function getLocalProjectModeOptions(locale?: string): ReadonlyArray<{
  value: LocalProjectAccessMode
  label: string
  desc: string
}> {
  const modes = getLocalProjectCopy(locale).modes
  return [
    { value: 'confirm', label: modes.confirm.label, desc: modes.confirm.desc },
    { value: 'auto_edit', label: modes.auto_edit.label, desc: modes.auto_edit.desc },
    { value: 'full_access', label: modes.full_access.label, desc: modes.full_access.desc },
  ]
}

export const LOCAL_PROJECT_MODE_OPTIONS: ReadonlyArray<{
  value: LocalProjectAccessMode
  label: string
  desc: string
}> = getLocalProjectModeOptions('zh-CN')

function askBrowserConfirm(options: {
  header: string
  body: string
  confirmText: string
  danger?: boolean
}): Promise<boolean> {
  return new Promise((resolve) => {
    let settled = false
    const done = (ok: boolean) => {
      if (settled) return
      settled = true
      resolve(ok)
    }
    const inst = DialogPlugin.confirm({
      header: options.header,
      body: options.body,
      theme: options.danger ? 'danger' : 'warning',
      confirmBtn: {
        content: options.confirmText,
        theme: options.danger ? 'danger' : 'primary',
      },
      cancelBtn: lpCopy().store.cancelBtn,
      onConfirm: () => {
        inst.destroy()
        done(true)
      },
      onClose: () => {
        inst.destroy()
        done(false)
      },
    })
  })
}

export const useLocalProjectStore = defineStore('localProject', () => {
  const rootHandle = shallowRef<MinimalDirectoryHandle | null>(null)
  const savedPendingHandle = shallowRef<MinimalDirectoryHandle | null>(null)
  const accessMode = ref<LocalProjectAccessMode>(readSavedMode())
  const entries = ref<LocalProjectEntry[]>([])
  const loadingEntries = ref(false)
  const workspaceVisible = ref(false)
  const recentLogs = ref<LocalProjectOperationLog[]>([])
  const authStore = useAuthStore()

  function currentUserScopeKey(): string {
    const uid = authStore.currentUserId || authStore.user?.id || ''
    const tid = authStore.effectiveTenantId || authStore.currentTenantId || 0
    return uid ? `${uid}:${tid}` : ''
  }

  const isSupportedBrowser = computed(
    () => typeof window !== 'undefined' && typeof (window as any).showDirectoryPicker === 'function',
  )
  const hasProject = computed(() => rootHandle.value !== null)
  /** 仅暴露文件夹名称（basename），绝不向状态流或审计暴露宿主机绝对路径。 */
  const projectName = computed(() => rootHandle.value?.name ?? '')
  /** 刷新页面后检测到 IndexedDB 中存在待一键恢复授权的上次目录名。 */
  const reconnectableProjectName = computed(() =>
    !rootHandle.value && savedPendingHandle.value ? savedPendingHandle.value.name : '',
  )

  function setAccessMode(mode: LocalProjectAccessMode) {
    accessMode.value = mode
    try {
      localStorage.setItem(MODE_STORAGE_KEY, mode)
    } catch {
      // ignore
    }
  }

  function pushLog(op: LocalProjectOperationLog['op'], path: string, actor: 'ai' | 'user') {
    const now = new Date()
    const hh = String(now.getHours()).padStart(2, '0')
    const mm = String(now.getMinutes()).padStart(2, '0')
    const ss = String(now.getSeconds()).padStart(2, '0')
    recentLogs.value = [
      {
        id: `${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
        op,
        path: path || '/',
        actor,
        time: `${hh}:${mm}:${ss}`,
      },
      ...recentLogs.value,
    ].slice(0, 30)
  }

  async function refreshEntries() {
    if (!rootHandle.value) {
      entries.value = []
      return
    }
    loadingEntries.value = true
    try {
      entries.value = await listProjectEntries(rootHandle.value, '', true, 240)
    } catch (err: any) {
      MessagePlugin.warning(err?.message || lpCopy().store.readEntriesFailed)
    } finally {
      loadingEntries.value = false
    }
  }

  /** 唤起 Chromium/Edge 原生本地文件夹读写授权选择器。 */
  async function authorizeFolder(): Promise<boolean> {
    if (!isSupportedBrowser.value) {
      MessagePlugin.warning(lpCopy().store.browserUnsupported)
      return false
    }
    try {
      const picked = (await (window as any).showDirectoryPicker({
        mode: 'readwrite',
      })) as MinimalDirectoryHandle
      rootHandle.value = picked
      savedPendingHandle.value = null
      void savePersistedDirectoryHandle(currentUserScopeKey(), picked)
      await refreshEntries()
      MessagePlugin.success(fmtLocalProject(lpCopy().store.boundSuccess, { name: picked.name }))
      return true
    } catch (err: any) {
      if (err?.name !== 'AbortError') {
        MessagePlugin.error(err?.message || lpCopy().store.bindFailed)
      }
      return false
    }
  }

  /** 仅供自动化测试或沙箱注入虚拟目录句柄使用。 */
  async function mountVirtualHandle(handle: MinimalDirectoryHandle) {
    rootHandle.value = handle
    await refreshEntries()
  }

  /** 在会话工作区中一键新建项目目录（兼容非 HTTPS 局域网 / 全浏览器 / 内嵌 WebView，支持导出 ZIP）。 */
  async function createSessionProject(rawName: string): Promise<boolean> {
    const cleanName = String(rawName || '').trim() || 'fengfan-project'
    const handle = createInMemoryDirectoryHandle(cleanName)
    await writeProjectFile(
      handle,
      'README.md',
      fmtLocalProject(lpCopy().store.readmeContent, { name: handle.name }),
      true,
    )
    rootHandle.value = handle
    pushLog('write', 'README.md', 'user')
    await refreshEntries()
    MessagePlugin.success(fmtLocalProject(lpCopy().store.createdSessionProject, { name: handle.name }))
    return true
  }

  const MAX_IMPORT_FILES = 400
  const MAX_ZIP_FILE_BYTES = 20 * 1024 * 1024

  /** 通过 `<input type="file" webkitdirectory>` 导入本地文件夹到会话项目工作区（全浏览器兼容）。 */
  async function importDirectoryFiles(files: FileList | File[]): Promise<boolean> {
    const arr = Array.from(files || [])
    if (!arr.length) return false
    const firstRel = String((arr[0] as any).webkitRelativePath || arr[0].name || 'imported-project')
    const folderName = firstRel.split('/')[0] || 'imported-project'
    const handle = createInMemoryDirectoryHandle(folderName)
    let importedCount = 0
    for (const f of arr) {
      if (importedCount >= MAX_IMPORT_FILES) break
      if (f.size > MAX_ZIP_FILE_BYTES) continue
      const rawRel = String((f as any).webkitRelativePath || f.name).replace(/\\/g, '/')
      if (shouldSkipImportedRelativePath(rawRel)) continue
      const slashIdx = rawRel.indexOf('/')
      const innerPath = slashIdx >= 0 ? rawRel.slice(slashIdx + 1) : rawRel
      if (!innerPath) continue
      try {
        const buf = new Uint8Array(await f.arrayBuffer())
        const { parent, baseName } = await (async () => {
          const parts = innerPath.split('/').filter(Boolean)
          const leaf = parts.pop()!
          let curr = handle
          for (const d of parts) {
            curr = await curr.getDirectoryHandle(d, { create: true })
          }
          return { parent: curr, baseName: leaf }
        })()
        const fh = await parent.getFileHandle(baseName, { create: true })
        const w = await fh.createWritable()
        await w.write(buf)
        await w.close()
        importedCount += 1
      } catch {
        // 忽略受保护目录或不可读文件
      }
    }
    rootHandle.value = handle
    await refreshEntries()
    MessagePlugin.success(fmtLocalProject(lpCopy().store.importedFolder, { name: handle.name, count: importedCount }))
    return true
  }

  /** 将当前项目工作区打包下载为 `.zip` 到本机（保留原始二进制字节流）。 */
  async function exportProjectZip(): Promise<void> {
    if (!rootHandle.value) return
    const { default: JSZip } = await import('jszip')
    const zip = new JSZip()
    const allEntries = await listProjectEntries(rootHandle.value, '', true, 1000)
    for (const entry of allEntries) {
      if (entry.kind === 'file') {
        if (entry.size !== undefined && entry.size > MAX_ZIP_FILE_BYTES) continue
        try {
          const raw = await readRawProjectBlob(rootHandle.value, entry.path)
          zip.file(entry.path, raw)
        } catch {
          // ignore unreadable entry
        }
      }
    }
    const blob = await zip.generateAsync({ type: 'blob' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${projectName.value || 'project'}.zip`
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
    MessagePlugin.success(fmtLocalProject(lpCopy().store.exportedZip, { name: projectName.value }))
  }

  function disconnectProject(forgetPersisted = true) {
    const scope = currentUserScopeKey()
    rootHandle.value = null
    entries.value = []
    recentLogs.value = []
    workspaceVisible.value = false
    if (forgetPersisted) {
      savedPendingHandle.value = null
      if (scope) void clearPersistedDirectoryHandle(scope)
    }
  }

  async function restoreSavedHandleForCurrentScope() {
    const scope = currentUserScopeKey()
    if (!scope || rootHandle.value) return
    const persisted = await loadPersistedDirectoryHandle(scope)
    if (!persisted) {
      savedPendingHandle.value = null
      return
    }
    try {
      const perm = (await persisted.queryPermission?.({ mode: 'readwrite' })) ?? 'granted'
      if (perm === 'granted') {
        rootHandle.value = persisted
        savedPendingHandle.value = null
        await refreshEntries()
      } else {
        savedPendingHandle.value = persisted
      }
    } catch {
      savedPendingHandle.value = persisted
    }
  }

  /** 用户点击一次即可恢复刷新前的原生目录读写授权，免重新浏览查找目录。 */
  async function reconnectSavedFolder(): Promise<boolean> {
    const pending = savedPendingHandle.value
    if (!pending) return false
    try {
      const perm = (await pending.requestPermission?.({ mode: 'readwrite' })) ?? 'granted'
      if (perm !== 'granted') {
        MessagePlugin.warning(lpCopy().store.permissionDenied)
        return false
      }
      rootHandle.value = pending
      savedPendingHandle.value = null
      await refreshEntries()
      MessagePlugin.success(fmtLocalProject(lpCopy().store.reconnectedSuccess, { name: pending.name }))
      return true
    } catch (err: any) {
      MessagePlugin.error(err?.message || lpCopy().store.reconnectFailed)
      return false
    }
  }

  /** 供 `@本地文件` 提及在发送前安全读取前 120 行有界参考上下文（拦截敏感凭据文件）。 */
  async function readBoundedMentionSnippet(path: string): Promise<string> {
    if (!rootHandle.value || !path) return ''
    if (isSensitiveCredentialProjectPath(path)) return ''
    try {
      const text = await readProjectFileSlice(rootHandle.value, path, 1, 120)
      pushLog('read', path, 'user')
      return text.length > 6000 ? `${text.slice(0, 6000)}\n...(truncated)` : text
    } catch {
      return ''
    }
  }

  // 任务203/R4-#23 & 任务207/A113：切换账号/租户空间时自动隔离并尝试恢复对应用户的持久化句柄。
  watch(
    () => `${authStore.currentUserId || authStore.user?.id || ''}:${authStore.effectiveTenantId || authStore.currentTenantId || ''}`,
    (nextKey, prevKey) => {
      if (prevKey && nextKey !== prevKey) {
        disconnectProject(false)
        savedPendingHandle.value = null
      }
      if (nextKey && nextKey !== ':') {
        void restoreSavedHandleForCurrentScope()
      }
    },
    { immediate: true },
  )

  function openWorkspaceModal() {
    workspaceVisible.value = true
    if (rootHandle.value) void refreshEntries()
  }

  // ---- 用户在可视化工作区弹窗内的手动增删查改 ----
  async function userReadFile(path: string): Promise<string> {
    if (!rootHandle.value) throw new Error(lpCopy().store.notBoundError)
    const content = await readFullProjectFile(rootHandle.value, path)
    pushLog('read', path, 'user')
    return content
  }

  async function userSaveFile(path: string, content: string): Promise<string> {
    if (!rootHandle.value) throw new Error(lpCopy().store.notBoundError)
    const saved = await writeProjectFile(rootHandle.value, path, content, true)
    pushLog('write', saved, 'user')
    await refreshEntries()
    return saved
  }

  async function userCreateFolder(path: string): Promise<string> {
    if (!rootHandle.value) throw new Error(lpCopy().store.notBoundError)
    const created = await createProjectFolder(rootHandle.value, path)
    pushLog('mkdir', created, 'user')
    await refreshEntries()
    return created
  }

  async function userDeleteEntry(path: string): Promise<boolean> {
    if (!rootHandle.value) throw new Error(lpCopy().store.notBoundError)
    const sc = lpCopy().store
    const confirmed = await askBrowserConfirm({
      header: sc.deleteConfirmHeader,
      body: fmtLocalProject(sc.deleteConfirmBody, { project: projectName.value, path }),
      confirmText: sc.deleteConfirmBtn,
      danger: true,
    })
    if (!confirmed) return false
    const deleted = await deleteProjectEntry(rootHandle.value, path)
    pushLog('delete', deleted, 'user')
    await refreshEntries()
    return true
  }

  // ---- 响应服务端 Agent 发来的 local_* 回调动作 ----
  async function executeAgentAction(request: {
    action?: string
    local_fs?: {
      path?: string
      query?: string
      recursive?: boolean
      start_line?: number
      line_count?: number
      content?: string
      old_text?: string
      new_text?: string
      create_dirs?: boolean
    }
  }): Promise<{ declined?: boolean; error?: string; location?: string; snapshot?: string }> {
    const handle = rootHandle.value
    if (!handle) {
      return {
        error: lpCopy().store.agentNotBoundError,
      }
    }
    const fsReq = request.local_fs || {}
    const loc = projectName.value

    try {
      switch (request.action) {
        case 'local_list': {
          const list = await listProjectEntries(
            handle,
            fsReq.path || '',
            fsReq.recursive !== false,
            200,
          )
          pushLog('list', fsReq.path || '/', 'ai')
          const lines = list.map((e) =>
            e.kind === 'directory'
              ? `[DIR]  ${e.path}/`
              : `[FILE] ${e.path}${e.size !== undefined ? ` (${e.size} B)` : ''}`,
          )
          return {
            location: loc,
            snapshot: lines.length ? lines.join('\n') : '(empty directory)',
          }
        }
        case 'local_read': {
          if (fsReq.query && !fsReq.path) {
            const out = await searchProjectText(handle, fsReq.query)
            pushLog('read', `search:${fsReq.query}`, 'ai')
            return { location: loc, snapshot: out }
          }
          const targetReadPath = fsReq.path || ''
          // 任务203/R1-#9：读取 .env* / 私钥 / 凭据文件时强制本人弹窗二次确认，防范提示词注入静默窃取本地密钥。
          if (isSensitiveCredentialProjectPath(targetReadPath)) {
            const sc = lpCopy().store
            const ok = await askBrowserConfirm({
              header: sc.sensitiveReadHeader,
              body: fmtLocalProject(sc.sensitiveReadBody, { project: loc, path: targetReadPath }),
              confirmText: sc.allowReadBtn,
              danger: true,
            })
            if (!ok) return { declined: true }
          }
          const out = await readProjectFileSlice(
            handle,
            targetReadPath,
            fsReq.start_line || 1,
            fsReq.line_count || 200,
          )
          pushLog('read', targetReadPath, 'ai')
          return { location: loc, snapshot: out }
        }
        case 'local_write': {
          const targetPath = fsReq.path || ''
          const sensitiveTarget = isSensitiveCredentialProjectPath(targetPath)
          if (accessMode.value === 'confirm' || sensitiveTarget) {
            const sc = lpCopy().store
            const contentStr = String(fsReq.content ?? '')
            const preview = contentStr.slice(0, 220) + (contentStr.length > 220 ? '…' : '')
            const ok = await askBrowserConfirm({
              header: sensitiveTarget ? sc.sensitiveWriteHeader : sc.normalWriteHeader,
              body: fmtLocalProject(
                sensitiveTarget ? sc.sensitiveWriteBody : sc.normalWriteBody,
                { project: loc, path: targetPath, length: contentStr.length, preview },
              ),
              confirmText: sc.allowWriteBtn,
              danger: sensitiveTarget,
            })
            if (!ok) return { declined: true }
          }
          const clean = await writeProjectFile(
            handle,
            targetPath,
            fsReq.content ?? '',
            fsReq.create_dirs !== false,
          )
          pushLog('write', clean, 'ai')
          await refreshEntries()
          return {
            location: loc,
            snapshot: `Successfully wrote ${clean} (${(fsReq.content ?? '').length} chars).`,
          }
        }
        case 'local_edit': {
          const targetPath = fsReq.path || ''
          const sensitiveTarget = isSensitiveCredentialProjectPath(targetPath)
          if (accessMode.value === 'confirm' || sensitiveTarget) {
            const sc = lpCopy().store
            const ok = await askBrowserConfirm({
              header: sensitiveTarget ? sc.sensitiveEditHeader : sc.normalEditHeader,
              body: fmtLocalProject(
                sensitiveTarget ? sc.sensitiveEditBody : sc.normalEditBody,
                {
                  project: loc,
                  path: targetPath,
                  oldLen: String(fsReq.old_text ?? '').length,
                  newLen: String(fsReq.new_text ?? '').length,
                },
              ),
              confirmText: sc.allowEditBtn,
              danger: sensitiveTarget,
            })
            if (!ok) return { declined: true }
          }
          const clean = await editProjectFile(
            handle,
            targetPath,
            fsReq.old_text ?? '',
            fsReq.new_text ?? '',
          )
          pushLog('edit', clean, 'ai')
          await refreshEntries()
          return {
            location: loc,
            snapshot: `Successfully edited ${clean}.`,
          }
        }
        case 'local_delete': {
          const targetPath = fsReq.path || ''
          // 铁律：任何档位下删除本地文件都必须经过本人二次确认！
          const sc = lpCopy().store
          const ok = await askBrowserConfirm({
            header: sc.agentDeleteHeader,
            body: fmtLocalProject(sc.agentDeleteBody, { project: loc, path: targetPath }),
            confirmText: sc.deleteConfirmBtn,
            danger: true,
          })
          if (!ok) return { declined: true }
          const clean = await deleteProjectEntry(handle, targetPath)
          pushLog('delete', clean, 'ai')
          await refreshEntries()
          return {
            location: loc,
            snapshot: `Deleted ${clean}.`,
          }
        }
        default:
          return { error: `unsupported local action: ${request.action}` }
      }
    } catch (err: any) {
      return { error: err?.message || lpCopy().store.operationFailed }
    }
  }

  return {
    rootHandle,
    accessMode,
    entries,
    loadingEntries,
    workspaceVisible,
    recentLogs,
    isSupportedBrowser,
    hasProject,
    projectName,
    reconnectableProjectName,
    setAccessMode,
    authorizeFolder,
    reconnectSavedFolder,
    readBoundedMentionSnippet,
    mountVirtualHandle,
    createSessionProject,
    importDirectoryFiles,
    exportProjectZip,
    disconnectProject,
    refreshEntries,
    openWorkspaceModal,
    userReadFile,
    userSaveFile,
    userCreateFolder,
    userDeleteEntry,
    executeAgentAction,
  }
})
