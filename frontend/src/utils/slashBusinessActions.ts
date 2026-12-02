/**
 * 任务191/A102 定点返工（P1-C）：`/` 菜单里「业务动作」的**共享**过滤与
 * 形状转换。
 *
 * 为什么必须共享：菜单由 SlashTemplateSelector 渲染，键盘（↑↓/Enter）由
 * Input-field 处理。两处若各自算一遍列表，只要过滤条件有一点点差异，
 * 就会出现"看到 A、回车选中 B"或"动作根本选不中"——本轮实测就是后者：
 * 业务动作渲染在菜单里，却不在 Input-field 的扁平可选列表里，键盘永远
 * 命不中。
 *
 * 这里保持零依赖（除类型），供两处调用，也便于单测。
 */

import type { BusinessAction } from './assistantMentions'

/** 文案取词器：由调用方注入 i18n，避免工具层绑定 vue-i18n。 */
export interface BusinessActionLabels {
  label: (action: BusinessAction) => string
  description: (action: BusinessAction) => string
}

/** 按关键词（不区分大小写）过滤动作：名字命中描述都算。 */
export function filterBusinessActions(
  actions: BusinessAction[],
  query: string,
  labels: BusinessActionLabels,
): BusinessAction[] {
  const needle = String(query || '').trim().toLowerCase()
  if (!needle) return actions
  return actions.filter((action) => {
    const label = labels.label(action).toLowerCase()
    const desc = labels.description(action).toLowerCase()
    return label.includes(needle) || desc.includes(needle)
  })
}

/** `/` 菜单里一个可选条目的最小形状（与 PromptTemplate 兼容）。 */
export interface SlashSelectableTemplate {
  id: string
  title: string
  body: string
  /** 与 PromptTemplate.scope 同一枚举，动作归入个人级（仅作展示分组）。 */
  scope: 'company' | 'department' | 'personal'
  variables: string[]
}

/**
 * 把业务动作转成「模板形状」，让上层用同一套"选中 → 预填正文"逻辑处理。
 *
 * id 前缀 `action:` 是唯一标记：键盘选中后上层据此判断来源，也避免与
 * 真实模板 id 撞车。
 */
export function actionToSlashTemplate(
  action: BusinessAction,
  labels: BusinessActionLabels,
): SlashSelectableTemplate {
  return {
    id: `action:${action.key}`,
    title: labels.label(action),
    body: labels.description(action),
    scope: 'personal',
    variables: [],
  }
}

/** 菜单从上到下的扁平可选列表：业务动作在前，提示词模板在后（与渲染一致）。 */
export function buildSlashSelectables<T extends { id: string }>(
  actions: BusinessAction[],
  actionLabels: BusinessActionLabels,
  templates: T[],
): Array<SlashSelectableTemplate | T> {
  return [
    ...actions.map((action) => actionToSlashTemplate(action, actionLabels)),
    ...templates,
  ]
}
