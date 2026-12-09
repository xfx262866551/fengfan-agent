/**
 * 浏览器本地项目文件夹（Chromium File System Access API）纯操作与安全沙箱层。
 *
 * 严格遵循《数字办公室首页化与统一助手-提案》§8 & §9 安全契约：
 *   1. 严格相对路径防越界（normalizeRelativeProjectPath）：拒绝 `..`、盘符、绝对路径与 `.git` 写操作；
 *   2. 所有读写删仅作用于发起人本人在浏览器中显式授权的 `FileSystemDirectoryHandle` 子树；
 *   3. 零宿主机绝对路径暴露：仅暴露文件夹显示名（`rootHandle.name`）与相对路径。
 */

import { fmtLocalProject, getLocalProjectCopy } from '../i18n/localProjectCopy.ts'

export interface MinimalFileHandle {
  kind: 'file'
  name: string
  getFile(): Promise<{
    text(): Promise<string>
    arrayBuffer?(): Promise<ArrayBuffer>
    size: number
  }>
  createWritable(): Promise<{ write(data: string | Uint8Array): Promise<void>; close(): Promise<void> }>
}

export interface MinimalDirectoryHandle {
  kind: 'directory'
  name: string
  values(): AsyncIterable<MinimalDirectoryHandle | MinimalFileHandle>
  getDirectoryHandle(name: string, options?: { create?: boolean }): Promise<MinimalDirectoryHandle>
  getFileHandle(name: string, options?: { create?: boolean }): Promise<MinimalFileHandle>
  removeEntry(name: string, options?: { recursive?: boolean }): Promise<void>
  queryPermission?(descriptor?: { mode?: 'read' | 'readwrite' }): Promise<'granted' | 'denied' | 'prompt'>
  requestPermission?(descriptor?: { mode?: 'read' | 'readwrite' }): Promise<'granted' | 'denied' | 'prompt'>
}

export interface LocalProjectEntry {
  path: string
  name: string
  kind: 'file' | 'directory'
  size?: number
}

const IGNORED_DIRS = new Set([
  '.git',
  'node_modules',
  '.next',
  'dist',
  'build',
  '__pycache__',
  '.venv',
  'venv',
  '.idea',
])

const MAX_READABLE_BYTES = 512 * 1024

/** 规整并校验项目内相对路径；任何越界企图（`..`、盘符、前导 `/`、控制字符）直接抛错。 */
export function normalizeRelativeProjectPath(raw: string, allowEmpty = false): string {
  let cleaned = String(raw ?? '')
    .trim()
    .replace(/\\/g, '/')
    .replace(/^(?:\.\/)+/, '')
    .replace(/\/+$/, '')

  if (!cleaned || cleaned === '.') {
    if (allowEmpty) return ''
    throw new Error(getLocalProjectCopy().fs.pathEmpty)
  }
  if (cleaned.startsWith('/') || cleaned.includes(':') || /[\x00\r\n]/.test(cleaned)) {
    throw new Error(getLocalProjectCopy().fs.absolutePathForbidden)
  }
  const segments = cleaned.split('/')
  for (const seg of segments) {
    if (!seg || seg === '.' || seg === '..') {
      throw new Error(getLocalProjectCopy().fs.traversalForbidden)
    }
  }
  return segments.join('/')
}

const PROTECTED_WRITE_DIRS = new Set(['.git', '.husky', '.vscode', '.idea'])

const SENSITIVE_FILE_PATTERNS: ReadonlyArray<RegExp> = [
  /^\.env(?:\..+)?$/i,
  /\.(?:pem|key|pfx|p12|kdbx|jks)$/i,
  /^id_(?:rsa|dsa|ecdsa|ed25519)(?:\..+)?$/i,
  /^\.(?:npmrc|pypirc|netrc|git-credentials|docker)$/i,
  /^credentials(?:\..+)?$/i,
]

function hasGitSegmentCaseInsensitive(cleanPath: string): boolean {
  if (!cleanPath) return false
  return cleanPath.split('/').some((seg) => seg.toLowerCase() === '.git')
}

/** 判断相对路径是否属于高敏凭据/私钥文件（AI 读取前强制二次确认，全文搜索自动跳过）。 */
export function isSensitiveCredentialProjectPath(raw: string): boolean {
  const clean = normalizeRelativeProjectPath(raw, true)
  if (!clean) return false
  if (hasGitSegmentCaseInsensitive(clean)) return true
  const parts = clean.split('/')
  const base = parts[parts.length - 1] || ''
  if (parts.some((seg) => seg.toLowerCase() === '.ssh' || seg.toLowerCase() === '.aws')) {
    return true
  }
  return SENSITIVE_FILE_PATTERNS.some((re) => re.test(base))
}

export function assertReadableProjectPath(raw: string): string {
  const clean = normalizeRelativeProjectPath(raw, false)
  if (hasGitSegmentCaseInsensitive(clean)) {
    throw new Error(getLocalProjectCopy().fs.gitReadForbidden)
  }
  return clean
}

export function assertWritableProjectPath(raw: string): string {
  const clean = normalizeRelativeProjectPath(raw, false)
  if (hasGitSegmentCaseInsensitive(clean)) {
    throw new Error(getLocalProjectCopy().fs.gitWriteForbidden)
  }
  for (const seg of clean.split('/')) {
    if (PROTECTED_WRITE_DIRS.has(seg.toLowerCase())) {
      throw new Error(fmtLocalProject(getLocalProjectCopy().fs.protectedDirForbidden, { seg }))
    }
  }
  return clean
}

async function resolveParentDir(
  root: MinimalDirectoryHandle,
  cleanPath: string,
  createDirs = false,
): Promise<{ parent: MinimalDirectoryHandle; baseName: string }> {
  const parts = cleanPath.split('/')
  const baseName = parts.pop()!
  let curr = root
  for (const dirName of parts) {
    curr = await curr.getDirectoryHandle(dirName, { create: createDirs })
  }
  return { parent: curr, baseName }
}

/** 列出授权文件夹下指定相对目录的文件与子目录清单。 */
export async function listProjectEntries(
  root: MinimalDirectoryHandle,
  rawDir = '',
  recursive = true,
  maxEntries = 200,
): Promise<LocalProjectEntry[]> {
  const cleanDir = normalizeRelativeProjectPath(rawDir, true)
  if (hasGitSegmentCaseInsensitive(cleanDir)) {
    throw new Error(getLocalProjectCopy().fs.gitReadForbidden)
  }
  let startDir = root
  if (cleanDir) {
    for (const seg of cleanDir.split('/')) {
      startDir = await startDir.getDirectoryHandle(seg, { create: false })
    }
  }

  const results: LocalProjectEntry[] = []
  async function walk(dir: MinimalDirectoryHandle, prefix: string, depth: number) {
    if (results.length >= maxEntries || depth > 8) return
    const batch: Array<MinimalDirectoryHandle | MinimalFileHandle> = []
    for await (const entry of dir.values()) {
      batch.push(entry)
    }
    batch.sort((a, b) => {
      if (a.kind !== b.kind) return a.kind === 'directory' ? -1 : 1
      return a.name.localeCompare(b.name)
    })

    for (const entry of batch) {
      if (results.length >= maxEntries) break
      if (entry.kind === 'directory' && IGNORED_DIRS.has(entry.name.toLowerCase())) continue
      const rel = prefix ? `${prefix}/${entry.name}` : entry.name
      if (entry.kind === 'directory') {
        results.push({ path: rel, name: entry.name, kind: 'directory' })
        if (recursive) {
          await walk(entry, rel, depth + 1)
        }
      } else {
        let size: number | undefined
        try {
          const f = await entry.getFile()
          size = f.size
        } catch {
          size = undefined
        }
        results.push({ path: rel, name: entry.name, kind: 'file', size })
      }
    }
  }

  await walk(startDir, cleanDir, 0)
  return results
}

/** 读取完整文本文件内容（供本地工作区编辑器使用；拒绝 .git 与二进制文件）。 */
export async function readFullProjectFile(
  root: MinimalDirectoryHandle,
  rawPath: string,
): Promise<string> {
  const clean = assertReadableProjectPath(rawPath)
  const { parent, baseName } = await resolveParentDir(root, clean, false)
  const handle = await parent.getFileHandle(baseName, { create: false })
  const file = await handle.getFile()
  if (file.size > MAX_READABLE_BYTES) {
    throw new Error(fmtLocalProject(getLocalProjectCopy().fs.fileTooLarge, { kb: Math.round(file.size / 1024) }))
  }
  const text = await file.text()
  if (text.includes('\x00')) {
    throw new Error(getLocalProjectCopy().fs.binaryUnsupported)
  }
  return text
}

/** 读取原始二进制/大文件对象（供导出 ZIP 使用，不经 UTF-8 破坏且不限 512KB）。 */
export async function readRawProjectBlob(
  root: MinimalDirectoryHandle,
  rawPath: string,
): Promise<Uint8Array | string> {
  const clean = assertReadableProjectPath(rawPath)
  const { parent, baseName } = await resolveParentDir(root, clean, false)
  const handle = await parent.getFileHandle(baseName, { create: false })
  const file = await handle.getFile()
  if (typeof file.arrayBuffer === 'function') {
    const buf = await file.arrayBuffer()
    return new Uint8Array(buf)
  }
  return file.text()
}

/** 按行号切片读取文本文件（供 Agent local_project_read 工具使用）。 */
export async function readProjectFileSlice(
  root: MinimalDirectoryHandle,
  rawPath: string,
  startLine = 1,
  lineCount = 200,
): Promise<string> {
  const clean = normalizeRelativeProjectPath(rawPath, false)
  const text = await readFullProjectFile(root, clean)
  const lines = text.split(/\r?\n/)
  const startIdx = Math.max(0, startLine - 1)
  const endIdx = Math.min(lines.length, startIdx + Math.min(Math.max(1, lineCount), 400))
  const numbered = lines
    .slice(startIdx, endIdx)
    .map((line, i) => `${startIdx + i + 1}: ${line}`)
    .join('\n')
  return `File: ${clean} (lines ${startIdx + 1}-${endIdx} of ${lines.length})\n${numbered}`
}

/** 在授权文件夹内全文检索关键词。 */
export async function searchProjectText(
  root: MinimalDirectoryHandle,
  query: string,
  maxMatches = 40,
): Promise<string> {
  const needle = query.trim().toLowerCase()
  if (!needle) throw new Error(getLocalProjectCopy().fs.searchQueryEmpty)
  const entries = await listProjectEntries(root, '', true, 240)
  const hits: string[] = []
  for (const item of entries) {
    if (hits.length >= maxMatches) break
    if (
      item.kind !== 'file' ||
      (item.size !== undefined && item.size > MAX_READABLE_BYTES) ||
      isSensitiveCredentialProjectPath(item.path)
    ) {
      continue
    }
    try {
      const content = await readFullProjectFile(root, item.path)
      if (content.includes('\x00')) continue
      const lines = content.split(/\r?\n/)
      for (let idx = 0; idx < lines.length; idx += 1) {
        if (lines[idx]!.toLowerCase().includes(needle)) {
          hits.push(`${item.path}:${idx + 1}: ${lines[idx]!.slice(0, 180)}`)
          if (hits.length >= maxMatches) break
        }
      }
    } catch {
      // 忽略二进制或无权限单文件
    }
  }
  return hits.length
    ? `Found ${hits.length} match(es) for "${query}":\n${hits.join('\n')}`
    : `No matches found for "${query}".`
}

/** 新建或覆写本地项目文件。 */
export async function writeProjectFile(
  root: MinimalDirectoryHandle,
  rawPath: string,
  content: string,
  createDirs = true,
): Promise<string> {
  const clean = assertWritableProjectPath(rawPath)
  const { parent, baseName } = await resolveParentDir(root, clean, createDirs)
  const handle = await parent.getFileHandle(baseName, { create: true })
  const writable = await handle.createWritable()
  await writable.write(content)
  await writable.close()
  return clean
}

/** 新建子目录。 */
export async function createProjectFolder(
  root: MinimalDirectoryHandle,
  rawPath: string,
): Promise<string> {
  const clean = assertWritableProjectPath(rawPath)
  let curr = root
  for (const seg of clean.split('/')) {
    curr = await curr.getDirectoryHandle(seg, { create: true })
  }
  return clean
}

/** 精确单处替换修改文件（防误伤多处重复文本）。 */
export async function editProjectFile(
  root: MinimalDirectoryHandle,
  rawPath: string,
  oldText: string,
  newText: string,
): Promise<string> {
  if (!oldText) throw new Error(getLocalProjectCopy().fs.oldTextEmpty)
  const clean = assertWritableProjectPath(rawPath)
  const current = await readFullProjectFile(root, clean)
  const firstIdx = current.indexOf(oldText)
  if (firstIdx === -1) {
    throw new Error(fmtLocalProject(getLocalProjectCopy().fs.oldTextNotFound, { path: clean }))
  }
  if (current.indexOf(oldText, firstIdx + oldText.length) !== -1) {
    throw new Error(fmtLocalProject(getLocalProjectCopy().fs.oldTextMultiple, { path: clean }))
  }
  const updated =
    current.slice(0, firstIdx) + newText + current.slice(firstIdx + oldText.length)
  await writeProjectFile(root, clean, updated, false)
  return clean
}

/** 删除文件或目录（调用方须先完成强制二次确认）。 */
export async function deleteProjectEntry(
  root: MinimalDirectoryHandle,
  rawPath: string,
  recursive = true,
): Promise<string> {
  const clean = assertWritableProjectPath(rawPath)
  const { parent, baseName } = await resolveParentDir(root, clean, false)
  await parent.removeEntry(baseName, { recursive })
  return clean
}

/**
 * 构造浏览器/沙箱通用的内存态项目目录句柄（兼容 `<input webkitdirectory>` 本地文件夹导入、
 * 非 HTTPS 局域网/内嵌 WebView 会话内直接新建项目与 ZIP 打包导出）。
 */
export function createInMemoryDirectoryHandle(name = 'my-project'): MinimalDirectoryHandle {
  const cleanRootName = String(name || 'my-project').trim().replace(/[\\/:\x00\r\n]+/g, '-') || 'my-project'
  const dirs = new Map<string, MinimalDirectoryHandle>()
  const files = new Map<string, Uint8Array>()
  const encoder = new TextEncoder()
  const decoder = new TextDecoder('utf-8')

  const makeFileHandle = (fileName: string): MinimalFileHandle => ({
    kind: 'file',
    name: fileName,
    async getFile() {
      const raw = files.get(fileName) ?? new Uint8Array(0)
      return {
        size: raw.byteLength,
        async text() {
          return decoder.decode(raw)
        },
        async arrayBuffer() {
          return raw.buffer.slice(raw.byteOffset, raw.byteOffset + raw.byteLength) as ArrayBuffer
        },
      }
    },
    async createWritable() {
      let nextBytes = new Uint8Array(0)
      return {
        async write(data: string | Uint8Array) {
          nextBytes = typeof data === 'string' ? encoder.encode(data) : new Uint8Array(data)
        },
        async close() {
          files.set(fileName, nextBytes)
        },
      }
    },
  })

  return {
    kind: 'directory',
    name: cleanRootName,
    async *values() {
      for (const d of dirs.values()) yield d
      for (const fName of files.keys()) yield makeFileHandle(fName)
    },
    async getDirectoryHandle(dirName: string, options?: { create?: boolean }) {
      const existing = dirs.get(dirName)
      if (existing) return existing
      if (options?.create) {
        const created = createInMemoryDirectoryHandle(dirName)
        dirs.set(dirName, created)
        return created
      }
      throw new Error(fmtLocalProject(getLocalProjectCopy().fs.dirNotFound, { name: dirName }))
    },
    async getFileHandle(fileName: string, options?: { create?: boolean }) {
      if (files.has(fileName)) return makeFileHandle(fileName)
      if (options?.create) {
        files.set(fileName, new Uint8Array(0))
        return makeFileHandle(fileName)
      }
      throw new Error(fmtLocalProject(getLocalProjectCopy().fs.fileNotFound, { name: fileName }))
    },
    async removeEntry(entryName: string) {
      if (files.delete(entryName)) return
      if (dirs.delete(entryName)) return
      throw new Error(fmtLocalProject(getLocalProjectCopy().fs.entryNotFound, { name: entryName }))
    },
  }
}

/** 判断相对路径是否命中忽略目录（供 `<input webkitdirectory>` 导入过滤）。 */
export function shouldSkipImportedRelativePath(relPath: string): boolean {
  const parts = relPath.replace(/\\/g, '/').split('/').filter(Boolean)
  return parts.some((seg) => IGNORED_DIRS.has(seg.toLowerCase()))
}

const IDB_NAME = 'weknora_local_project_v1'
const IDB_STORE = 'handles'

function openHandleDB(): Promise<IDBDatabase | null> {
  if (typeof indexedDB === 'undefined') return Promise.resolve(null)
  return new Promise((resolve) => {
    try {
      const req = indexedDB.open(IDB_NAME, 1)
      req.onupgradeneeded = () => {
        const db = req.result
        if (!db.objectStoreNames.contains(IDB_STORE)) {
          db.createObjectStore(IDB_STORE)
        }
      }
      req.onsuccess = () => resolve(req.result)
      req.onerror = () => resolve(null)
    } catch {
      resolve(null)
    }
  })
}

/** 任务207/A113：按当前登录用户 ID 隔离保存原生 FileSystemDirectoryHandle 至 IndexedDB。 */
export async function savePersistedDirectoryHandle(
  userScope: string,
  handle: MinimalDirectoryHandle,
): Promise<void> {
  if (!userScope) return
  const db = await openHandleDB()
  if (!db) return
  await new Promise<void>((resolve) => {
    try {
      const tx = db.transaction(IDB_STORE, 'readwrite')
      tx.objectStore(IDB_STORE).put(handle, `handle:${userScope}`)
      tx.oncomplete = () => {
        db.close()
        resolve()
      }
      tx.onerror = () => {
        db.close()
        resolve()
      }
    } catch {
      db.close()
      resolve()
    }
  })
}

export async function loadPersistedDirectoryHandle(
  userScope: string,
): Promise<MinimalDirectoryHandle | null> {
  if (!userScope) return null
  const db = await openHandleDB()
  if (!db) return null
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(IDB_STORE, 'readonly')
      const req = tx.objectStore(IDB_STORE).get(`handle:${userScope}`)
      req.onsuccess = () => {
        const val = req.result as MinimalDirectoryHandle | undefined
        db.close()
        resolve(val && val.kind === 'directory' ? val : null)
      }
      req.onerror = () => {
        db.close()
        resolve(null)
      }
    } catch {
      db.close()
      resolve(null)
    }
  })
}

export async function clearPersistedDirectoryHandle(userScope: string): Promise<void> {
  if (!userScope) return
  const db = await openHandleDB()
  if (!db) return
  await new Promise<void>((resolve) => {
    try {
      const tx = db.transaction(IDB_STORE, 'readwrite')
      tx.objectStore(IDB_STORE).delete(`handle:${userScope}`)
      tx.oncomplete = () => {
        db.close()
        resolve()
      }
      tx.onerror = () => {
        db.close()
        resolve()
      }
    } catch {
      db.close()
      resolve()
    }
  })
}
