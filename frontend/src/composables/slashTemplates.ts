import { computed, ref, type Ref } from 'vue'
import type { PromptTemplate } from '@/api/prompt-template'

/**
 * 任务154/A80：`/` 快捷唤起提示词模板与 `{{变量}}` 填空。
 *
 * 为什么把解析单独拎出来：输入框里检测 `/`、提取触发位置、判断菜单该不该关
 * ——这三件事全都是纯字符串运算，塞在 Input-field.vue（4000+ 行）里既难测
 * 也容易被后续改动踩坏。这里保持无副作用，单测可以直接喂字符串。
 */

/** 变量占位符：允许中文名与首尾空格，与后端 ExtractPromptTemplateVariables 同口径。 */
const VARIABLE_RE = /\{\{\s*([^{}\s][^{}]*?)\s*\}\}/g

/**
 * detectSlashCommand 判断光标前是否刚触发一个 `/` 指令。
 *
 * 规则（与 `@` mention 不一致的地方要说清）：
 *  - 只有 `/` 出现在**行首或空白之后**才算触发。否则 `http://`、`1/2`、
 *    `2026/11/24` 这类日常输入会不断弹出模板菜单。
 *  - `/` 之后到光标之间不能有空白：一旦打了空格，说明在写正文，菜单该关。
 *
 * @returns 触发位置与已输入的关键词；未触发返回 null。
 */
export function detectSlashCommand(
  text: string,
  cursor: number,
): { start: number; query: string } | null {
  if (cursor < 0 || cursor > text.length) return null
  const before = text.slice(0, cursor)
  const slashIndex = before.lastIndexOf('/')
  if (slashIndex === -1) return null

  const charBefore = slashIndex > 0 ? before[slashIndex - 1] : ''
  // 行首，或前面是空白：才算指令。
  if (charBefore !== '' && !/\s/.test(charBefore)) return null

  const query = before.slice(slashIndex + 1)
  // 已经打了空格 → 在写正文，不是在选模板。
  if (/\s/.test(query)) return null
  return { start: slashIndex, query }
}

/** extractVariables 从正文里抽出变量名，去重保序（与后端一致）。 */
export function extractVariables(body: string): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  for (const m of body.matchAll(VARIABLE_RE)) {
    const name = m[1].trim()
    if (!name || seen.has(name)) continue
    seen.add(name)
    out.push(name)
  }
  return out
}

/**
 * renderTemplate 用给定取值替换 `{{变量}}`。
 *
 * 未提供取值的变量**原样保留**——刻意如此：静默留空会让发出的问题缺一个
 * 限定词却看不出来，用户至少能看到 `{{部门}}` 知道自己漏填了。
 */
export function renderTemplate(body: string, values: Record<string, string>): string {
  return body.replace(VARIABLE_RE, (match, rawName: string) => {
    const name = rawName.trim()
    if (!Object.prototype.hasOwnProperty.call(values, name)) return match
    return values[name]
  })
}

/** filterTemplates 按标题/正文/分组做大小写不敏感匹配。 */
export function filterTemplates(templates: PromptTemplate[], query: string): PromptTemplate[] {
  const q = query.trim().toLowerCase()
  if (!q) return templates
  return templates.filter((tpl) => {
    const haystack = `${tpl.title} ${tpl.group_name ?? ''} ${tpl.body}`.toLowerCase()
    return haystack.includes(q)
  })
}

/** groupTemplates 按 scope 分组，用于 `/` 面板分区展示（公司 → 部门 → 个人）。 */
export function groupTemplates(templates: PromptTemplate[]): Array<{
  scope: string
  items: PromptTemplate[]
}> {
  const order: Array<PromptTemplate['scope']> = ['company', 'department', 'personal']
  const buckets = new Map<string, PromptTemplate[]>()
  for (const tpl of templates) {
    const list = buckets.get(tpl.scope) ?? []
    list.push(tpl)
    buckets.set(tpl.scope, list)
  }
  return order
    .filter((scope) => (buckets.get(scope)?.length ?? 0) > 0)
    .map((scope) => ({ scope, items: buckets.get(scope) ?? [] }))
}

export const promptTemplatesVersion = ref(0)
export function notifyPromptTemplatesChanged() {
  promptTemplatesVersion.value += 1
}

export const scenarioCardsVersion = ref(0)
export function notifyScenarioCardsChanged() {
  scenarioCardsVersion.value += 1
}

/**
 * useSlashTemplates 把「模板列表 + 当前触发状态」收成一个组合式函数，
 * 供输入框挂菜单用。
 */
export function useSlashTemplates(source: Ref<PromptTemplate[]>) {
  const open = ref(false)
  const query = ref('')
  const start = ref(0)
  const activeIndex = ref(0)

  const rawFiltered = computed(() => filterTemplates(source.value, query.value))
  const groups = computed(() => groupTemplates(rawFiltered.value))
  // 扁平列表与分组顺序（company → department → personal）100% 对齐，
  // 保证 ArrowUp / ArrowDown / Enter 命中的是视觉上对应的条目。
  const filtered = computed(() => groups.value.flatMap((g) => g.items))

  function openAt(pos: number, q: string) {
    const queryChanged = query.value !== q
    open.value = true
    start.value = pos
    query.value = q
    if (queryChanged || activeIndex.value >= filtered.value.length) {
      activeIndex.value = 0
    }
  }

  function close() {
    open.value = false
    query.value = ''
    activeIndex.value = 0
  }

  function move(delta: number) {
    const len = filtered.value.length
    if (len === 0) return
    activeIndex.value = (activeIndex.value + delta + len) % len
  }

  return { open, query, start, activeIndex, filtered, groups, openAt, close, move }
}
