/**
 * 浏览器本地项目文件夹（Chromium File System Access API）纯操作与安全沙箱层。
 *
 * 严格遵循《数字办公室首页化与统一助手-提案》§8 & §9 安全契约：
 *   1. 严格相对路径防越界（normalizeRelativeProjectPath）：拒绝 `..`、盘符、绝对路径与 `.git` 写操作；
 *   2. 所有读写删仅作用于发起人本人在浏览器中显式授权的 `FileSystemDirectoryHandle` 子树；
 *   3. 零宿主机绝对路径暴露：仅暴露文件夹显示名（`rootHandle.name`）与相对路径。
 */

export interface MinimalFileHandle {
  kind: 'file'
  name: string
  getFile(): Promise<{ text(): Promise<string>; size: number }>
  createWritable(): Promise<{ write(data: string): Promise<void>; close(): Promise<void> }>
}

export interface MinimalDirectoryHandle {
  kind: 'directory'
  name: string
  values(): AsyncIterable<MinimalDirectoryHandle | MinimalFileHandle>
  getDirectoryHandle(name: string, options?: { create?: boolean }): Promise<MinimalDirectoryHandle>
  getFileHandle(name: string, options?: { create?: boolean }): Promise<MinimalFileHandle>
  removeEntry(name: string, options?: { recursive?: boolean }): Promise<void>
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
    throw new Error('文件路径不能为空')
  }
  if (cleaned.startsWith('/') || cleaned.includes(':') || /[\x00\r\n]/.test(cleaned)) {
    throw new Error('禁止使用绝对路径或盘符路径，请使用相对于授权文件夹根目录的路径')
  }
  const segments = cleaned.split('/')
  for (const seg of segments) {
    if (!seg || seg === '.' || seg === '..') {
      throw new Error('禁止使用 .. 越界访问授权文件夹以外的目录')
    }
  }
  return segments.join('/')
}

export function assertWritableProjectPath(raw: string): string {
  const clean = normalizeRelativeProjectPath(raw, false)
  if (clean === '.git' || clean.startsWith('.git/')) {
    throw new Error('安全策略禁止直接修改或删除 .git 元数据目录')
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
      if (entry.kind === 'directory' && IGNORED_DIRS.has(entry.name)) continue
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

/** 读取完整文本文件内容（供本地工作区编辑器使用）。 */
export async function readFullProjectFile(
  root: MinimalDirectoryHandle,
  rawPath: string,
): Promise<string> {
  const clean = normalizeRelativeProjectPath(rawPath, false)
  const { parent, baseName } = await resolveParentDir(root, clean, false)
  const handle = await parent.getFileHandle(baseName, { create: false })
  const file = await handle.getFile()
  if (file.size > MAX_READABLE_BYTES) {
    throw new Error(`文件过大（${Math.round(file.size / 1024)} KB），仅支持读取 <= 512 KB 的文本文件`)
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
  if (!needle) throw new Error('搜索关键词不能为空')
  const entries = await listProjectEntries(root, '', true, 240)
  const hits: string[] = []
  for (const item of entries) {
    if (hits.length >= maxMatches) break
    if (item.kind !== 'file' || (item.size !== undefined && item.size > MAX_READABLE_BYTES)) continue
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
  if (!oldText) throw new Error('old_text 不能为空')
  const clean = assertWritableProjectPath(rawPath)
  const current = await readFullProjectFile(root, clean)
  const firstIdx = current.indexOf(oldText)
  if (firstIdx === -1) {
    throw new Error(`在 ${clean} 中未找到完全匹配的 old_text，请先重新读取最新内容`)
  }
  if (current.indexOf(oldText, firstIdx + oldText.length) !== -1) {
    throw new Error(`old_text 在 ${clean} 中出现多次，请附带更多上下文以确保唯一匹配`)
  }
  const updated =
    current.slice(0, firstIdx) + newText + current.slice(firstIdx + oldText.length)
  await writeProjectFile(root, clean, updated, false)
  return clean
}

/** 删除文件或空目录（调用方须先完成强制二次确认）。 */
export async function deleteProjectEntry(
  root: MinimalDirectoryHandle,
  rawPath: string,
): Promise<string> {
  const clean = assertWritableProjectPath(rawPath)
  const { parent, baseName } = await resolveParentDir(root, clean, false)
  await parent.removeEntry(baseName, { recursive: false })
  return clean
}

/**
 * 构造浏览器/沙箱通用的内存态项目目录句柄（兼容 `<input webkitdirectory>` 本地文件夹导入、
 * 非 HTTPS 局域网/内嵌 WebView 会话内直接新建项目与 ZIP 打包导出）。
 */
export function createInMemoryDirectoryHandle(name = 'my-project'): MinimalDirectoryHandle {
  const cleanRootName = String(name || 'my-project').trim().replace(/[\\/:\x00\r\n]+/g, '-') || 'my-project'
  const dirs = new Map<string, MinimalDirectoryHandle>()
  const files = new Map<string, string>()
  const encoder = new TextEncoder()

  const makeFileHandle = (fileName: string): MinimalFileHandle => ({
    kind: 'file',
    name: fileName,
    async getFile() {
      const text = files.get(fileName) ?? ''
      return {
        size: encoder.encode(text).byteLength,
        async text() {
          return text
        },
      }
    },
    async createWritable() {
      let buf = ''
      return {
        async write(data: string) {
          buf = data
        },
        async close() {
          files.set(fileName, buf)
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
      throw new Error(`目录不存在: ${dirName}`)
    },
    async getFileHandle(fileName: string, options?: { create?: boolean }) {
      if (files.has(fileName)) return makeFileHandle(fileName)
      if (options?.create) {
        files.set(fileName, '')
        return makeFileHandle(fileName)
      }
      throw new Error(`文件不存在: ${fileName}`)
    },
    async removeEntry(entryName: string) {
      if (files.delete(entryName)) return
      if (dirs.delete(entryName)) return
      throw new Error(`条目不存在: ${entryName}`)
    },
  }
}

/** 判断相对路径是否命中忽略目录（供 `<input webkitdirectory>` 导入过滤）。 */
export function shouldSkipImportedRelativePath(relPath: string): boolean {
  const parts = relPath.replace(/\\/g, '/').split('/').filter(Boolean)
  return parts.some((seg) => IGNORED_DIRS.has(seg))
}
