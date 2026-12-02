/**
 * 任务191/A102（决策 3）：会话历史的前端纯函数。
 *
 * 刻意与组件分离，便于单测（A102 要求"会话置顶/重命名/导出越权 403 负对照"
 * 之外，还要验证**日期分组、置顶优先、导出内容形状**这些纯逻辑）。
 *
 * 四条纪律（来自 spec 决策 3）：
 *  1. 置顶优先，且置顶内部按 pinned_at 倒序；
 *  2. 其余按 updated_at 倒序，并按「今天 / 昨天 / 近 7 天 / 近 30 天 / 更早」分组；
 *  3. **不做外链公开分享**——本模块只产出"下载到本机"的 Blob 文本；
 *  4. 导出只导出**当前调用者自己的单会话**（越权由服务端 403 兜底，
 *     前端不做"看起来能导"的入口）。
 */

import type { SessionSummary } from '@/api/chat'

/** 日期分组键（与 i18n `time.*` 的既有桶保持一致）。 */
export type SessionDateBucket =
  | 'today'
  | 'yesterday'
  | 'last7Days'
  | 'last30Days'
  | 'earlier'
  | 'pinned'

/** 一条参与分组的会话（含置顶信息）。 */
export interface SessionHistoryItem {
  id: string
  title?: string
  updated_at?: string
  created_at?: string
  is_pinned?: boolean
  pinned_at?: string | null
}

/** 分组结果：固定顺序，空组不返回。 */
export interface SessionHistoryGroup {
  bucket: SessionDateBucket
  items: SessionHistoryItem[]
}

/** 取会话的"排序时间"（updated_at 优先，缺失回退 created_at）。 */
function sortTime(item: SessionHistoryItem): number {
  const raw = item.updated_at || item.created_at || ''
  const ms = Date.parse(raw)
  return Number.isNaN(ms) ? 0 : ms
}

/**
 * 按 spec 规则排序：置顶优先（内部按 pinned_at 倒序），其余按更新时间倒序。
 */
export function sortSessionHistory(items: SessionHistoryItem[]): SessionHistoryItem[] {
  const pinTime = (item: SessionHistoryItem): number => {
    const raw = item.pinned_at || item.updated_at || item.created_at || ''
    const ms = Date.parse(raw)
    return Number.isNaN(ms) ? 0 : ms
  }
  const pinned = items.filter((item) => item.is_pinned === true)
  const rest = items.filter((item) => item.is_pinned !== true)
  pinned.sort((a, b) => pinTime(b) - pinTime(a))
  rest.sort((a, b) => sortTime(b) - sortTime(a))
  return [...pinned, ...rest]
}

/** 计算某时刻相对 `now` 落在哪个日期桶。 */
export function bucketOf(item: SessionHistoryItem, now: Date = new Date()): SessionDateBucket {
  const t = sortTime(item)
  if (!t) return 'earlier'
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  const dayMs = 24 * 60 * 60 * 1000
  if (t >= startOfToday) return 'today'
  if (t >= startOfToday - dayMs) return 'yesterday'
  if (t >= startOfToday - 7 * dayMs) return 'last7Days'
  if (t >= startOfToday - 30 * dayMs) return 'last30Days'
  return 'earlier'
}

/**
 * 分组：置顶会话单独成组（`pinned`），其余按日期桶。
 *
 * 组的顺序固定（pinned → today → yesterday → last7Days → last30Days → earlier），
 * 空组不返回——避免 UI 出现"今天（0）"这种空标题。
 */
export function groupSessionHistory(
  items: SessionHistoryItem[],
  now: Date = new Date(),
): SessionHistoryGroup[] {
  const sorted = sortSessionHistory(items)
  const buckets = new Map<SessionDateBucket, SessionHistoryItem[]>()
  for (const item of sorted) {
    const key: SessionDateBucket = item.is_pinned === true ? 'pinned' : bucketOf(item, now)
    const list = buckets.get(key)
    if (list) list.push(item)
    else buckets.set(key, [item])
  }
  const order: SessionDateBucket[] = [
    'pinned',
    'today',
    'yesterday',
    'last7Days',
    'last30Days',
    'earlier',
  ]
  const out: SessionHistoryGroup[] = []
  for (const bucket of order) {
    const grouped = buckets.get(bucket)
    if (grouped && grouped.length) out.push({ bucket, items: grouped })
  }
  return out
}

/** 置顶优先的前 N 条（个人控制台"最近对话"用，spec 要求前 4 条）。 */
export function topSessionHistory(
  items: SessionHistoryItem[],
  limit = 4,
): SessionHistoryItem[] {
  return sortSessionHistory(items).slice(0, Math.max(0, limit))
}

/**
 * 关键词过滤（本地兜底；服务端已支持 `keyword` 参数）。
 *
 * 大小写不敏感，只匹配标题——**不匹配消息正文**（那需要把正文拉到前端，
 * 与"最小暴露"原则冲突；正文检索走服务端）。
 *
 * 泛型保留调用方的具体类型（如 `SessionSummary`），避免调用处再断言回去。
 */
export function filterSessionHistory<T extends { title?: string }>(
  items: T[],
  keyword: string,
): T[] {
  const needle = String(keyword || '').trim().toLowerCase()
  if (!needle) return items
  return items.filter((item) => String(item.title || '').toLowerCase().includes(needle))
}

/** 导出的单条消息（白名单字段）。 */
export interface ExportableMessage {
  role: string
  content: string
  created_at?: string
}

/**
 * 生成单会话的 Markdown 文本（本人下载用）。
 *
 * 只包含角色与正文——**不含**内部 id、租户、模型名等元数据，
 * 避免用户把内部标识随导出文件外传。
 */
export function sessionToMarkdown(
  title: string,
  messages: ExportableMessage[],
): string {
  const safeTitle = String(title || 'untitled').trim() || 'untitled'
  const lines: string[] = [`# ${safeTitle}`, '']
  for (const msg of messages) {
    const role = String(msg.role || 'assistant').trim() || 'assistant'
    lines.push(`## ${role}`)
    if (msg.created_at) lines.push(`_${msg.created_at}_`)
    lines.push('')
    lines.push(String(msg.content ?? ''))
    lines.push('')
  }
  return lines.join('\n')
}

/**
 * 生成单会话的 JSON 文本（本人下载用）。
 *
 * 与 Markdown 同源同字段：只导角色/正文/时间，不导内部标识。
 */
export function sessionToJSON(
  title: string,
  messages: ExportableMessage[],
): string {
  return JSON.stringify(
    {
      title: String(title || 'untitled').trim() || 'untitled',
      messages: messages.map((msg) => ({
        role: String(msg.role || 'assistant').trim() || 'assistant',
        content: String(msg.content ?? ''),
        ...(msg.created_at ? { created_at: msg.created_at } : {}),
      })),
    },
    null,
    2,
  )
}

/** 导出文件名（去掉路径分隔符与 Windows 非法字符，防目录穿越）。 */
export function sessionExportFileName(title: string, ext: 'md' | 'json'): string {
  const base = String(title || 'session')
    .replace(/[\\/:*?"<>|\u0000-\u001f]/g, '_')
    .replace(/\.+$/, '')
    .trim()
  return `${base || 'session'}.${ext}`
}

/** 把标题规整成可提交的值（去首尾空白、限长 255，空则拒绝）。 */
export function normalizeSessionTitle(raw: unknown): string {
  const title = String(raw ?? '').replace(/[\r\n\t]/g, ' ').trim()
  return title.slice(0, 255)
}

/** 把 API 列表项映射成本模块的条目形状。 */
export function toHistoryItems(rows: SessionSummary[] | null | undefined): SessionHistoryItem[] {
  if (!Array.isArray(rows)) return []
  return rows.map((row) => ({
    id: String(row.id || ''),
    title: row.title,
    updated_at: row.updated_at,
    created_at: row.created_at,
    is_pinned: row.is_pinned === true,
    pinned_at: row.pinned_at ?? null,
  }))
}
